package gh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/lumberbarons/hew/internal/model"
)

// This file is the REST half of the client: an equivalent for every GraphQL
// call, used when something between hew and GitHub refuses GraphQL outright.
// Claude Code cloud sessions are the case it was written for — their proxy
// serves the REST API and answers /graphql with a 403. GraphQL stays the
// default because one query replaces the several requests each read costs here.

const (
	restPageSize = 100
	// restPageWave is how many further pages are requested at once when a page
	// comes back full. The issues endpoint does not say how many pages there
	// are, so a wave trades a few empty requests for not reading serially.
	restPageWave = 4
	// restConcurrency bounds the per-issue requests a read has in flight, well
	// under the concurrency GitHub's secondary rate limit allows.
	restConcurrency = 16
)

// errGraphQLUnavailable marks a GraphQL request that a gateway refused before
// it reached GitHub.
var errGraphQLUnavailable = errors.New("GraphQL is unavailable")

// graphQLRefusedByGateway tells a gateway's blanket refusal of GraphQL from a
// 403 GitHub sent itself. GitHub stamps every response with a request ID; a
// gateway answering in its place does not. The message must also name GraphQL,
// so an unrelated proxy failure keeps its own error.
func graphQLRefusedByGateway(err error) bool {
	var httpErr *api.HTTPError
	return errors.As(err, &httpErr) &&
		httpErr.StatusCode == http.StatusForbidden &&
		httpErr.Headers.Get("X-GitHub-Request-Id") == "" &&
		strings.Contains(strings.ToLower(httpErr.Message), "graphql")
}

// orREST runs viaGraphQL and, if a gateway refuses GraphQL, viaREST instead.
// Falling back is safe for mutations too: the refused request never reached
// GitHub, so nothing can be applied twice.
func orREST(viaGraphQL, viaREST func() error) error {
	err := viaGraphQL()
	if errors.Is(err, errGraphQLUnavailable) {
		return viaREST()
	}
	return err
}

// restIssue is an issue as every REST endpoint returns one.
type restIssue struct {
	ID          int64     `json:"id"`
	NodeID      string    `json:"node_id"`
	URL         string    `json:"url"`
	Number      int       `json:"number"`
	Title       string    `json:"title"`
	Body        string    `json:"body"`
	State       string    `json:"state"`
	StateReason string    `json:"state_reason"`
	CreatedAt   time.Time `json:"created_at"`
	Comments    int       `json:"comments"`
	Labels      []struct {
		Name string `json:"name"`
	} `json:"labels"`
	Assignees []struct {
		Login string `json:"login"`
	} `json:"assignees"`
	// PullRequest is set on the pull requests REST lists among the issues.
	PullRequest      *struct{} `json:"pull_request"`
	ParentIssueURL   string    `json:"parent_issue_url"`
	SubIssuesSummary struct {
		Total int `json:"total"`
	} `json:"sub_issues_summary"`
	DependenciesSummary struct {
		TotalBlockedBy int `json:"total_blocked_by"`
	} `json:"issue_dependencies_summary"`
}

// path is the issue's API path relative to the host. Relationships and search
// results can reach into other repositories, so the path comes from the issue
// rather than from the client's repo.
func (r restIssue) path() string { return apiPath(r.URL) }

func (r restIssue) ref() model.Ref {
	return model.Ref{Number: r.Number, State: strings.ToUpper(r.State)}
}

func (r restIssue) toModel() model.Issue {
	i := model.Issue{
		ID:          r.NodeID,
		Number:      r.Number,
		Title:       r.Title,
		Body:        r.Body,
		State:       strings.ToUpper(r.State),
		StateReason: strings.ToUpper(r.StateReason),
		CreatedAt:   r.CreatedAt,
	}
	for _, l := range r.Labels {
		i.Labels = append(i.Labels, l.Name)
	}
	for _, a := range r.Assignees {
		i.Assignees = append(i.Assignees, a.Login)
	}
	return i
}

// apiPath strips the host from an API URL, leaving "repos/o/r/issues/1".
func apiPath(raw string) string {
	if i := strings.Index(raw, "/repos/"); i >= 0 {
		return raw[i+1:]
	}
	return raw
}

func refs(issues []restIssue) []model.Ref {
	var out []model.Ref
	for _, i := range issues {
		out = append(out, i.ref())
	}
	return out
}

// restReader runs the GETs of one read, tallying what they cost.
type restReader struct {
	g        *GitHub
	requests atomic.Int64

	mu     sync.Mutex
	budget RateLimit
	known  bool
}

func (r *restReader) get(ctx context.Context, path string, out any) error {
	return r.g.do(ctx, func() error {
		r.requests.Add(1)
		resp, err := r.g.restClient().RequestWithContext(ctx, http.MethodGet, path, nil)
		if err != nil {
			return wrapErr(err)
		}
		defer func() { _ = resp.Body.Close() }()
		r.observe(resp.Header)
		return json.NewDecoder(resp.Body).Decode(out)
	})
}

// observe keeps the lowest remaining budget seen: concurrent responses arrive
// out of order, and the lowest is the latest. A response without the headers
// says nothing, and must not read as an exhausted budget.
func (r *restReader) observe(h http.Header) {
	remaining, err := strconv.Atoi(h.Get("X-RateLimit-Remaining"))
	if err != nil {
		return
	}
	reset, _ := strconv.ParseInt(h.Get("X-RateLimit-Reset"), 10, 64)
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.known || remaining < r.budget.Remaining {
		r.budget, r.known = RateLimit{Remaining: remaining, ResetAt: time.Unix(reset, 0)}, true
	}
}

// record publishes the observed budget as the client's rate limit.
func (r *restReader) record() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.known {
		r.budget.Cost = int(r.requests.Load())
		r.g.recordRateLimit(r.budget)
	}
}

// restAll reads every page of a list endpoint, in order.
func restAll[T any](ctx context.Context, r *restReader, path string) ([]T, error) {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	page := func(ctx context.Context, n int) ([]T, error) {
		var items []T
		err := r.get(ctx, fmt.Sprintf("%s%sper_page=%d&page=%d", path, sep, restPageSize, n), &items)
		return items, err
	}
	out, err := page(ctx, 1)
	if err != nil || len(out) < restPageSize {
		return out, err
	}
	for next := 2; ; next += restPageWave {
		wave := make([][]T, restPageWave)
		err := concurrently(ctx, restPageWave, func(ctx context.Context, i int) (err error) {
			wave[i], err = page(ctx, next+i)
			return err
		})
		if err != nil {
			return nil, err
		}
		for _, items := range wave {
			out = append(out, items...)
			if len(items) < restPageSize {
				return out, nil
			}
		}
	}
}

// concurrently calls fn for every index below n, at most restConcurrency at a
// time, and returns the first failure after cancelling the rest.
func concurrently(ctx context.Context, n int, fn func(ctx context.Context, i int) error) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	slots := make(chan struct{}, restConcurrency)
	var wg sync.WaitGroup
	for i := range n {
		slots <- struct{}{}
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			defer func() { <-slots }()
			if err := fn(ctx, i); err != nil {
				cancel(err)
			}
		})
	}
	wg.Wait()
	return context.Cause(ctx)
}

func httpStatus(err error) int {
	var httpErr *api.HTTPError
	if errors.As(err, &httpErr) {
		return httpErr.StatusCode
	}
	return 0
}

func (g *GitHub) repoPath() string { return fmt.Sprintf("repos/%s/%s", g.repo.Owner, g.repo.Name) }

func (g *GitHub) errRepoNotFound() error {
	return fmt.Errorf("repository %s not found or not accessible", g.repo)
}

func (g *GitHub) restViewer(ctx context.Context) (string, error) {
	var user struct {
		Login string `json:"login"`
	}
	err := (&restReader{g: g}).get(ctx, "user", &user)
	return user.Login, err
}

func (g *GitHub) restListIssues(ctx context.Context, states []IssueState) ([]model.Issue, error) {
	state := "all"
	if len(states) == 1 {
		state = strings.ToLower(string(states[0]))
	}
	r := &restReader{g: g}
	defer r.record()
	rows, err := restAll[restIssue](ctx, r, g.issuesPath("?state="+state+"&sort=created&direction=asc"))
	if err != nil {
		if httpStatus(err) == http.StatusNotFound {
			return nil, g.errRepoNotFound()
		}
		return nil, err
	}
	return r.issues(ctx, dropPullRequests(rows))
}

func dropPullRequests(rows []restIssue) []restIssue {
	return slices.DeleteFunc(rows, func(r restIssue) bool { return r.PullRequest != nil })
}

// issues completes list rows with their relationships. A row carries its
// parent's URL and a count of its sub-issues and blockers, so only issues that
// have some cost a request.
//
// The counts trail a write by a few seconds. A parent link does not, so a
// brand-new epic is still recognised by the children naming it. A brand-new
// blocker can be missing from this view until its count catches up, which is
// why the reads that guard a write (restGetIssue, restWouldCycle) go to the
// edges themselves.
func (r *restReader) issues(ctx context.Context, rows []restIssue) ([]model.Issue, error) {
	if len(rows) == 0 {
		return nil, nil
	}
	byPath := make(map[string]restIssue, len(rows))
	isParent := map[string]bool{}
	for _, row := range rows {
		byPath[row.path()] = row
		if row.ParentIssueURL != "" {
			isParent[apiPath(row.ParentIssueURL)] = true
		}
	}

	out := make([]model.Issue, len(rows))
	var work []func(context.Context) error
	orphans := map[string][]int{} // parent path -> indexes of its children
	for n, row := range rows {
		issue := &out[n]
		*issue = row.toModel()
		if row.ParentIssueURL != "" {
			path := apiPath(row.ParentIssueURL)
			if parent, ok := byPath[path]; ok {
				setParent(issue, parent)
			} else {
				orphans[path] = append(orphans[path], n)
			}
		}
		if row.SubIssuesSummary.Total > 0 || isParent[row.path()] {
			work = append(work, func(ctx context.Context) error { return r.subIssues(ctx, row.path(), issue) })
		}
		if row.DependenciesSummary.TotalBlockedBy > 0 {
			work = append(work, func(ctx context.Context) error { return r.blockers(ctx, row.path(), issue) })
		}
	}
	for path, children := range orphans {
		work = append(work, func(ctx context.Context) error {
			parent, err := r.parent(ctx, path)
			if err != nil || parent == nil {
				return err
			}
			for _, n := range children {
				setParent(&out[n], *parent)
			}
			return nil
		})
	}
	err := concurrently(ctx, len(work), func(ctx context.Context, i int) error { return work[i](ctx) })
	if err != nil {
		return nil, err
	}
	return out, nil
}

func setParent(issue *model.Issue, parent restIssue) {
	ref := parent.ref()
	issue.Parent, issue.ParentTitle = &ref, parent.Title
}

// parent fetches a parent that is not among the listed issues. One in a
// repository this token cannot see is reported as no parent, as GraphQL does.
func (r *restReader) parent(ctx context.Context, path string) (*restIssue, error) {
	var parent restIssue
	err := r.get(ctx, path, &parent)
	if err == nil {
		return &parent, nil
	}
	if !strings.HasPrefix(path, r.g.repoPath()+"/") && slices.Contains([]int{http.StatusForbidden, http.StatusNotFound}, httpStatus(err)) {
		return nil, nil
	}
	return nil, err
}

func (r *restReader) subIssues(ctx context.Context, path string, issue *model.Issue) error {
	subs, err := restAll[restIssue](ctx, r, path+"/sub_issues")
	if err != nil {
		return err
	}
	issue.SubIssues = refs(subs)
	issue.SubIssuesTotal = len(subs)
	for _, s := range issue.SubIssues {
		if !s.IsOpen() {
			issue.SubIssuesCompleted++
		}
	}
	return nil
}

func (r *restReader) blockers(ctx context.Context, path string, issue *model.Issue) error {
	blockers, err := restAll[restIssue](ctx, r, path+"/dependencies/blocked_by")
	if err != nil {
		return err
	}
	issue.BlockedBy = refs(blockers)
	issue.BlockedByTotal = len(blockers)
	return nil
}

// restIssueRow fetches one issue, classifying a missing one the way the
// GraphQL path does: a pull request's number, a deleted issue and one that
// moved to another repository are all "not found".
func (g *GitHub) restIssueRow(ctx context.Context, r *restReader, number int) (restIssue, error) {
	var row restIssue
	err := r.get(ctx, g.issuePath(number, ""), &row)
	switch {
	case httpStatus(err) == http.StatusNotFound:
		if rerr := r.get(ctx, g.repoPath(), &struct{}{}); httpStatus(rerr) == http.StatusNotFound {
			return restIssue{}, g.errRepoNotFound()
		}
		return restIssue{}, &NotFoundError{Issue: number, Repo: g.repo}
	case httpStatus(err) == http.StatusGone:
		return restIssue{}, &NotFoundError{Issue: number, Repo: g.repo}
	case err != nil:
		return restIssue{}, err
	case row.PullRequest != nil || row.Number != number:
		return restIssue{}, &NotFoundError{Issue: number, Repo: g.repo}
	}
	return row, nil
}

// restGetIssue reads the relationships from their own endpoints whatever the
// row's counts say: the counts trail a write, and this is the read that guards
// a claim and reports a mutation.
func (g *GitHub) restGetIssue(ctx context.Context, number int) (model.Issue, error) {
	r := &restReader{g: g}
	row, err := g.restIssueRow(ctx, r, number)
	if err != nil {
		return model.Issue{}, err
	}
	issue := row.toModel()
	work := []func(context.Context) error{
		func(ctx context.Context) error { return r.subIssues(ctx, row.path(), &issue) },
		func(ctx context.Context) error { return r.blockers(ctx, row.path(), &issue) },
		func(ctx context.Context) error { return r.recentComments(ctx, row, &issue) },
	}
	if row.ParentIssueURL != "" {
		work = append(work, func(ctx context.Context) error {
			parent, err := r.parent(ctx, apiPath(row.ParentIssueURL))
			if err == nil && parent != nil {
				setParent(&issue, *parent)
			}
			return err
		})
	}
	err = concurrently(ctx, len(work), func(ctx context.Context, i int) error { return work[i](ctx) })
	if err != nil {
		return model.Issue{}, err
	}
	return issue, nil
}

// recentComments fetches the last commentCap comments. The endpoint is oldest
// first with no way to reverse it, so it reads back from the last page.
func (r *restReader) recentComments(ctx context.Context, row restIssue, issue *model.Issue) error {
	type comment struct {
		User *struct {
			Login string `json:"login"`
		} `json:"user"`
		CreatedAt time.Time `json:"created_at"`
		Body      string    `json:"body"`
	}
	issue.CommentsTotal = row.Comments
	var recent []comment
	for page := (row.Comments + restPageSize - 1) / restPageSize; page > 0 && len(recent) < commentCap; page-- {
		var items []comment
		if err := r.get(ctx, fmt.Sprintf("%s/comments?per_page=%d&page=%d", row.path(), restPageSize, page), &items); err != nil {
			return err
		}
		recent = append(items, recent...)
	}
	for _, c := range recent[max(0, len(recent)-commentCap):] {
		author := ""
		if c.User != nil {
			// GraphQL names an app without the suffix REST adds.
			author = strings.TrimSuffix(c.User.Login, "[bot]")
		}
		issue.Comments = append(issue.Comments, model.Comment{Author: author, CreatedAt: c.CreatedAt, Body: c.Body})
	}
	return nil
}

func (g *GitHub) restSearchIssues(ctx context.Context, query string) ([]model.Issue, int, error) {
	var resp struct {
		TotalCount int         `json:"total_count"`
		Items      []restIssue `json:"items"`
	}
	r := &restReader{g: g}
	path := fmt.Sprintf("search/issues?per_page=%d&q=%s", searchCap, url.QueryEscape(query))
	if err := r.get(ctx, path, &resp); err != nil {
		return nil, 0, err
	}
	issues, err := r.issues(ctx, dropPullRequests(resp.Items))
	if err != nil {
		return nil, 0, err
	}
	return issues, resp.TotalCount, nil
}

// restID resolves an issue number to the database ID the REST relationship
// endpoints take, memoized for the same reason nodeID is.
func (g *GitHub) restID(ctx context.Context, number int) (int64, error) {
	g.nodeIDsMu.Lock()
	id, ok := g.restIDs[number]
	g.nodeIDsMu.Unlock()
	if ok {
		return id, nil
	}
	row, err := g.restIssueRow(ctx, &restReader{g: g}, number)
	if err != nil {
		return 0, err
	}
	g.nodeIDsMu.Lock()
	g.restIDs[number] = row.ID
	g.nodeIDsMu.Unlock()
	return row.ID, nil
}

// restSetState closes or reopens an issue. Resolving the ID first refuses a
// pull request's number, which this endpoint would otherwise act on.
func (g *GitHub) restSetState(ctx context.Context, number int, state, reason string) error {
	if _, err := g.restID(ctx, number); err != nil {
		return err
	}
	payload := map[string]any{"state": state, "state_reason": reason}
	return g.restDo(ctx, http.MethodPatch, g.issuePath(number, ""), payload, nil)
}

func (g *GitHub) restAddBlockedBy(ctx context.Context, number, blockingNumber int) error {
	blockingID, err := g.restID(ctx, blockingNumber)
	if err != nil {
		return err
	}
	if _, err := g.restID(ctx, number); err != nil {
		return err
	}
	cycle, err := g.restWouldCycle(ctx, number, blockingNumber)
	if err != nil {
		return err
	}
	if cycle {
		return fmt.Errorf("#%d blocked by #%d would create a dependency cycle", number, blockingNumber)
	}
	err = g.restDo(ctx, http.MethodPost, g.issuePath(number, "/dependencies/blocked_by"), map[string]any{"issue_id": blockingID}, nil)
	return g.unlessRelated(ctx, err, http.StatusUnprocessableEntity, number, "/dependencies/blocked_by", blockingID, true)
}

// restWouldCycle reports whether number is already reachable from
// blockingNumber along open blocked-by edges. Callers check for cycles against
// ListIssues, whose blocker counts trail writes on this path; since GitHub
// accepts longer cycles, an edge added moments ago would let one through. This
// walk reads the edges themselves.
func (g *GitHub) restWouldCycle(ctx context.Context, number, blockingNumber int) (bool, error) {
	r := &restReader{g: g}
	target := g.issuePath(number, "")
	seen := map[string]bool{}
	for queue := []string{g.issuePath(blockingNumber, "")}; len(queue) > 0; queue = queue[1:] {
		path := queue[0]
		if strings.EqualFold(path, target) {
			return true, nil
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		blockers, err := restAll[restIssue](ctx, r, path+"/dependencies/blocked_by")
		if err != nil {
			return false, err
		}
		for _, b := range blockers {
			// Closed blockers do not block, and another repository's graph is
			// outside what hew tracks.
			if b.ref().IsOpen() && strings.HasPrefix(strings.ToLower(b.path()), strings.ToLower(g.repoPath())+"/") {
				queue = append(queue, b.path())
			}
		}
	}
	return false, nil
}

func (g *GitHub) restRemoveBlockedBy(ctx context.Context, number, blockingNumber int) error {
	blockingID, err := g.restID(ctx, blockingNumber)
	if err != nil {
		return err
	}
	if _, err := g.restID(ctx, number); err != nil {
		return err
	}
	err = g.restDo(ctx, http.MethodDelete, g.issuePath(number, fmt.Sprintf("/dependencies/blocked_by/%d", blockingID)), nil, nil)
	return g.unlessRelated(ctx, err, http.StatusNotFound, number, "/dependencies/blocked_by", blockingID, false)
}

func (g *GitHub) restAddSubIssue(ctx context.Context, parentNumber, childNumber int, replaceParent bool) error {
	childID, err := g.restID(ctx, childNumber)
	if err != nil {
		return err
	}
	if _, err := g.restID(ctx, parentNumber); err != nil {
		return err
	}
	payload := map[string]any{"sub_issue_id": childID, "replace_parent": replaceParent}
	err = g.restDo(ctx, http.MethodPost, g.issuePath(parentNumber, "/sub_issues"), payload, nil)
	return g.unlessRelated(ctx, err, http.StatusUnprocessableEntity, parentNumber, "/sub_issues", childID, true)
}

func (g *GitHub) restRemoveSubIssue(ctx context.Context, parentNumber, childNumber int) error {
	childID, err := g.restID(ctx, childNumber)
	if err != nil {
		return err
	}
	if _, err := g.restID(ctx, parentNumber); err != nil {
		return err
	}
	err = g.restDo(ctx, http.MethodDelete, g.issuePath(parentNumber, "/sub_issue"), map[string]any{"sub_issue_id": childID}, nil)
	return g.unlessRelated(ctx, err, http.StatusNotFound, parentNumber, "/sub_issues", childID, false)
}

// unlessRelated makes the edge writes idempotent, as the IssueStore contract
// has them. REST refuses to add an edge that exists or remove one that does
// not, using a status it also uses for real failures, so on that status the
// relationship is read back: err is dropped only if it is already as wanted.
func (g *GitHub) unlessRelated(ctx context.Context, err error, status, number int, relation string, otherID int64, want bool) error {
	if err == nil || httpStatus(err) != status {
		return err
	}
	related, rerr := restAll[restIssue](ctx, &restReader{g: g}, g.issuePath(number, relation))
	if rerr != nil {
		return err
	}
	if slices.ContainsFunc(related, func(i restIssue) bool { return i.ID == otherID }) == want {
		return nil
	}
	return err
}

func (g *GitHub) restPullRequestContext(ctx context.Context, head string) (PRContext, error) {
	r := &restReader{g: g}
	var repo struct {
		DefaultBranch string `json:"default_branch"`
	}
	if err := r.get(ctx, g.repoPath(), &repo); err != nil {
		if httpStatus(err) == http.StatusNotFound {
			return PRContext{}, g.errRepoNotFound()
		}
		return PRContext{}, err
	}
	// The endpoint's head filter needs an owner, so it would miss the fork
	// heads OpenCount has to include. Match the branch name here instead.
	prs, err := restAll[struct {
		Number  int    `json:"number"`
		HTMLURL string `json:"html_url"`
		Draft   bool   `json:"draft"`
		Title   string `json:"title"`
		Body    string `json:"body"`
		Base    struct {
			Ref string `json:"ref"`
		} `json:"base"`
		Head struct {
			Ref  string `json:"ref"`
			Repo *struct {
				FullName string `json:"full_name"`
			} `json:"repo"`
		} `json:"head"`
	}](ctx, r, g.repoPath()+"/pulls?state=open&sort=created&direction=asc")
	if err != nil {
		return PRContext{}, err
	}
	out := PRContext{DefaultBranch: repo.DefaultBranch}
	for _, p := range prs {
		if p.Head.Ref != head {
			continue
		}
		out.OpenCount++
		if out.Existing != nil {
			continue
		}
		out.Existing = &PullRequest{Number: p.Number, URL: p.HTMLURL, Draft: p.Draft, Title: p.Title, Body: p.Body, Base: p.Base.Ref}
		if p.Head.Repo != nil {
			out.Existing.HeadRepository = p.Head.Repo.FullName
		}
	}
	return out, nil
}
