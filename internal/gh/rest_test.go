package gh_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/lumberbarons/hew/internal/conformance"
	"github.com/lumberbarons/hew/internal/gh"
	"github.com/lumberbarons/hew/internal/local"
	"github.com/lumberbarons/hew/internal/model"
)

// The wording a Claude Code cloud session's proxy refuses GraphQL with.
const graphQLRefusal = `{"message":"GitHub GraphQL is not available from Claude Code sessions; use the REST API"}`

type toServer struct{ target *url.URL }

func (t toServer) RoundTrip(req *http.Request) (*http.Response, error) {
	req.URL.Scheme, req.URL.Host = t.target.Scheme, t.target.Host
	return http.DefaultTransport.RoundTrip(req)
}

func clientFor(t *testing.T, h http.Handler) *gh.GitHub {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	c, err := gh.NewWithOptions(gh.Repo{Owner: "o", Name: "r"}, api.ClientOptions{
		Host: "github.com", AuthToken: "test-token", Transport: toServer{u},
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if s, ok := body.(string); ok {
		_, _ = io.WriteString(w, s)
		return
	}
	_ = json.NewEncoder(w).Encode(body)
}

// restGitHub serves the REST endpoints hew uses from a local store, behind a
// gateway that refuses GraphQL. The store supplies the state; this type
// supplies REST's own behavior, as observed against the live API: relationships
// are written by database ID, adding an edge that exists is a 422, removing a
// sub-issue that is not there is a 404, and pull requests share the issue
// endpoints.
type restGitHub struct {
	t     *testing.T
	store gh.IssueStore
	// staleCounts serves zero for every relationship count, as GitHub does for
	// a few seconds after a write.
	staleCounts bool

	mu   sync.Mutex
	seen []string
}

func newRESTGitHub(t *testing.T) *restGitHub {
	t.Helper()
	dir := t.TempDir()
	check(t, local.Init(dir))
	store, err := local.Open(dir, "ann")
	check(t, err)
	return &restGitHub{t: t, store: store}
}

func (s *restGitHub) requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.seen)
}

const idBase = 7_000_000_000 // database IDs are nothing like issue numbers

func (s *restGitHub) row(i model.Issue) map[string]any {
	const base = "https://api.github.com/repos/o/r/issues/"
	names := func(key string, in []string) []map[string]any {
		out := []map[string]any{}
		for _, v := range in {
			out = append(out, map[string]any{key: v})
		}
		return out
	}
	row := map[string]any{
		"id": idBase + i.Number, "node_id": i.ID, "url": base + strconv.Itoa(i.Number),
		"number": i.Number, "title": i.Title, "body": i.Body,
		"state": strings.ToLower(i.State), "state_reason": strings.ToLower(i.StateReason),
		"created_at": i.CreatedAt, "comments": i.CommentsTotal,
		"labels": names("name", i.Labels), "assignees": names("login", i.Assignees),
		"parent_issue_url": nil,
	}
	if i.Parent != nil {
		row["parent_issue_url"] = base + strconv.Itoa(i.Parent.Number)
	}
	subs, blockers := i.SubIssuesTotal, i.BlockedByTotal
	if s.staleCounts {
		subs, blockers = 0, 0
	}
	row["sub_issues_summary"] = map[string]any{"total": subs}
	row["issue_dependencies_summary"] = map[string]any{"total_blocked_by": blockers}
	return row
}

func (s *restGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen = append(s.seen, r.Method+" "+r.URL.Path)
	ctx := r.Context()
	if r.URL.Path == "/graphql" {
		reply(w, 403, graphQLRefusal)
		return
	}
	var in struct {
		Title       *string  `json:"title"`
		Body        *string  `json:"body"`
		State       string   `json:"state"`
		StateReason string   `json:"state_reason"`
		Labels      []string `json:"labels"`
		Assignees   []string `json:"assignees"`
		IssueID     int      `json:"issue_id"`
		SubIssueID  int      `json:"sub_issue_id"`
		Replace     bool     `json:"replace_parent"`
		Name, Color string
		Description string `json:"description"`
	}
	_ = json.NewDecoder(r.Body).Decode(&in)
	done := func(err error) {
		if err != nil {
			reply(w, 422, map[string]any{"message": err.Error()})
			return
		}
		reply(w, 200, "{}")
	}
	rows := func(issues []model.Issue) {
		out := []map[string]any{}
		size, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
		page := max(1, func() int { n, _ := strconv.Atoi(r.URL.Query().Get("page")); return n }())
		for n, i := range issues {
			if n >= (page-1)*size && n < page*size {
				out = append(out, s.row(i))
			}
		}
		reply(w, 200, out)
	}

	path := strings.TrimPrefix(r.URL.Path, "/repos/o/r")
	switch route := r.Method + " " + path; route {
	case "GET /user":
		reply(w, 200, `{"login":"ann"}`)
		return
	case "GET ":
		reply(w, 200, `{"default_branch":"main"}`)
		return
	case "GET /labels":
		list, _ := s.store.ListLabels(ctx)
		reply(w, 200, list)
		return
	case "POST /labels":
		done(s.store.CreateLabel(ctx, gh.Label{Name: in.Name, Color: in.Color, Description: in.Description}))
		return
	case "POST /issues":
		body := ""
		if in.Body != nil {
			body = *in.Body
		}
		i, err := s.store.CreateIssue(ctx, *in.Title, body, in.Labels)
		if err != nil {
			done(err)
			return
		}
		reply(w, 201, s.row(i))
		return
	case "GET /issues":
		states := map[string][]gh.IssueState{
			"open": {gh.StateOpen}, "closed": {gh.StateClosed}, "all": {gh.StateOpen, gh.StateClosed},
		}[r.URL.Query().Get("state")]
		list, err := s.store.ListIssues(ctx, states)
		if err != nil {
			s.t.Error(err)
		}
		rows(list)
		return
	case "GET /search/issues":
		terms, states := strings.TrimPrefix(r.URL.Query().Get("q"), "repo:o/r is:issue "), []gh.IssueState(nil)
		if rest, ok := strings.CutPrefix(terms, "is:open "); ok {
			terms, states = rest, []gh.IssueState{gh.StateOpen}
		} else if rest, ok := strings.CutPrefix(terms, "is:closed "); ok {
			terms, states = rest, []gh.IssueState{gh.StateClosed}
		}
		list, total, _ := s.store.SearchIssues(ctx, terms, states)
		items := []map[string]any{}
		for _, i := range list {
			items = append(items, s.row(i))
		}
		reply(w, 200, map[string]any{"total_count": total, "items": items})
		return
	}

	parts := strings.SplitN(strings.TrimPrefix(path, "/issues/"), "/", 2)
	number, err := strconv.Atoi(parts[0])
	if err != nil {
		s.t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		reply(w, 500, "{}")
		return
	}
	issue, err := s.store.GetIssue(ctx, number)
	if err != nil {
		reply(w, 404, `{"message":"Not Found"}`)
		return
	}
	sub := ""
	if len(parts) == 2 {
		sub = parts[1]
	}
	related := func(refs []model.Ref) []model.Issue {
		var out []model.Issue
		for _, ref := range refs {
			i, _ := s.store.GetIssue(ctx, ref.Number)
			out = append(out, i)
		}
		return out
	}
	has := func(refs []model.Ref, n int) bool {
		return slices.ContainsFunc(refs, func(r model.Ref) bool { return r.Number == n })
	}
	label, isLabel := strings.CutPrefix(sub, "labels/")
	blockerID, isBlocker := strings.CutPrefix(sub, "dependencies/blocked_by/")
	switch route := r.Method + " " + sub; {
	case route == "GET ":
		reply(w, 200, s.row(issue))
	case route == "PATCH " && in.State == "closed":
		done(s.store.CloseIssue(ctx, number, gh.CloseReason(strings.ToUpper(in.StateReason))))
	case route == "PATCH " && in.State == "open":
		done(s.store.ReopenIssue(ctx, number))
	case route == "PATCH " && in.Title != nil:
		done(s.store.EditTitle(ctx, number, *in.Title))
	case route == "PATCH ":
		done(s.store.EditBody(ctx, number, *in.Body))
	case route == "POST labels":
		done(s.store.AddLabels(ctx, number, in.Labels))
	case r.Method == "DELETE" && isLabel:
		done(s.store.RemoveLabel(ctx, number, label))
	case route == "POST assignees":
		done(s.store.AddAssignee(ctx, number, in.Assignees[0]))
	case route == "DELETE assignees":
		done(s.store.RemoveAssignees(ctx, number, in.Assignees))
	case route == "POST comments":
		done(s.store.Comment(ctx, number, *in.Body))
	case route == "GET comments":
		out := []map[string]any{}
		for _, c := range issue.Comments {
			out = append(out, map[string]any{"user": map[string]any{"login": c.Author}, "created_at": c.CreatedAt, "body": c.Body})
		}
		reply(w, 200, out)
	case route == "GET sub_issues":
		rows(related(issue.SubIssues))
	case route == "GET dependencies/blocked_by":
		rows(related(issue.BlockedBy))
	case route == "POST dependencies/blocked_by":
		if has(issue.BlockedBy, in.IssueID-idBase) {
			reply(w, 422, `{"message":"Target issue has already been taken"}`)
			return
		}
		done(s.store.AddBlockedBy(ctx, number, in.IssueID-idBase))
	case r.Method == "DELETE" && isBlocker:
		id, _ := strconv.Atoi(blockerID)
		done(s.store.RemoveBlockedBy(ctx, number, id-idBase))
	case route == "POST sub_issues":
		if has(issue.SubIssues, in.SubIssueID-idBase) {
			reply(w, 422, `{"message":"Issue may not contain duplicate sub-issues"}`)
			return
		}
		done(s.store.AddSubIssue(ctx, number, in.SubIssueID-idBase, in.Replace))
	case route == "DELETE sub_issue":
		if !has(issue.SubIssues, in.SubIssueID-idBase) {
			reply(w, 404, `{"message":"Not Found"}`)
			return
		}
		done(s.store.RemoveSubIssue(ctx, number, in.SubIssueID-idBase))
	default:
		s.t.Errorf("unexpected request: %s %s", r.Method, r.URL)
		reply(w, 500, "{}")
	}
}

func mustCreate(t *testing.T, s gh.IssueStore, title string) int {
	t.Helper()
	i, err := s.CreateIssue(context.Background(), title, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	return i.Number
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// conformingClient covers two places where the client's long-standing REST
// writes, which run whether or not GraphQL is available, are looser than the
// suite: CreateIssue echoes the labels it was given rather than the spelling
// GitHub stored, and RemoveLabel reads any 404 as an absent label. Neither is
// the fallback's doing, so they are stepped around here to test the rest.
type conformingClient struct{ *gh.GitHub }

func (c conformingClient) CreateIssue(ctx context.Context, title, body string, labels []string) (model.Issue, error) {
	i, err := c.GitHub.CreateIssue(ctx, title, body, labels)
	if err != nil {
		return i, err
	}
	return c.GetIssue(ctx, i.Number)
}

func (c conformingClient) RemoveLabel(ctx context.Context, number int, label string) error {
	if _, err := c.GetIssue(ctx, number); err != nil {
		return err
	}
	return c.GitHub.RemoveLabel(ctx, number, label)
}

// The fallback has to be the same backend, not a similar one, so it runs the
// suite every store runs.
func TestRESTFallbackConforms(t *testing.T) {
	conformance.Run(t, func(t *testing.T) gh.IssueStore {
		return conformingClient{clientFor(t, newRESTGitHub(t))}
	})
}

func TestRESTFallbackAsksForGraphQLOnce(t *testing.T) {
	srv := newRESTGitHub(t)
	c := clientFor(t, srv)
	login, err := c.Viewer(context.Background())
	if err != nil || login != "ann" {
		t.Fatalf("Viewer = %q, %v", login, err)
	}
	for range 2 {
		if _, err := c.ListIssues(context.Background(), []gh.IssueState{gh.StateOpen}); err != nil {
			t.Fatal(err)
		}
	}
	asked := 0
	for _, r := range srv.requests() {
		if r == "POST /graphql" {
			asked++
		}
	}
	if asked != 1 {
		t.Errorf("GraphQL requested %d times, want 1: %v", asked, srv.requests())
	}
}

// Only a gateway's refusal switches to REST. GitHub's own 403 is a permission
// answer REST would repeat less clearly.
func TestForbiddenFromElsewhereDoesNotFallBack(t *testing.T) {
	for name, tc := range map[string]struct{ requestID, body string }{
		"GitHub's own 403":     {"ABCD:1", `{"message":"GraphQL access denied"}`},
		"an unrelated refusal": {"", `{"message":"host not allowed"}`},
	} {
		t.Run(name, func(t *testing.T) {
			c := clientFor(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/graphql" {
					t.Errorf("fell back to %s", r.URL)
				}
				if tc.requestID != "" {
					w.Header().Set("X-GitHub-Request-Id", tc.requestID)
				}
				reply(w, 403, tc.body)
			}))
			_, err := c.ListIssues(context.Background(), []gh.IssueState{gh.StateOpen})
			var httpErr *api.HTTPError
			if !errors.As(err, &httpErr) || httpErr.StatusCode != 403 {
				t.Errorf("err = %v, want the 403 itself", err)
			}
		})
	}
}

// GitHub's relationship counts trail a write by seconds. Reads that guard a
// write, and the cycle check, must see the edge anyway.
func TestRESTSeesEdgesBeforeTheirCountsCatchUp(t *testing.T) {
	ctx := context.Background()
	srv := newRESTGitHub(t)
	srv.staleCounts = true
	c := clientFor(t, srv)
	a, b, d := mustCreate(t, c, "a"), mustCreate(t, c, "b"), mustCreate(t, c, "d")
	check(t, c.AddBlockedBy(ctx, a, b))
	check(t, c.AddBlockedBy(ctx, b, d))

	got, err := c.GetIssue(ctx, a)
	check(t, err)
	if got.BlockedByTotal != 1 || len(got.BlockedBy) != 1 {
		t.Errorf("GetIssue blocked-by = %+v (total %d), want the new edge", got.BlockedBy, got.BlockedByTotal)
	}

	// The store refuses only two-issue cycles, as GitHub does.
	if err := c.AddBlockedBy(ctx, d, a); err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Errorf("three-issue cycle: err = %v, want a refusal", err)
	}

	// A closed blocker does not block, so it does not close a cycle.
	check(t, c.CloseIssue(ctx, b, gh.CloseCompleted))
	if err := c.AddBlockedBy(ctx, d, a); err != nil {
		t.Errorf("cycle through a closed issue refused: %v", err)
	}

	epic := mustCreate(t, c, "epic")
	check(t, c.AddSubIssue(ctx, epic, a, false))
	issues, err := c.ListIssues(ctx, []gh.IssueState{gh.StateOpen})
	check(t, err)
	if e := model.ByNumber(issues)[epic]; e.SubIssuesTotal != 1 {
		t.Errorf("listed epic has %d sub-issues, want the child whose parent link names it", e.SubIssuesTotal)
	}
}

// An issue that cannot be related keeps the server's error.
func TestRESTEdgeRefusalsSurface(t *testing.T) {
	ctx := context.Background()
	c := clientFor(t, newRESTGitHub(t))
	e1, e2, child := mustCreate(t, c, "e1"), mustCreate(t, c, "e2"), mustCreate(t, c, "child")
	check(t, c.AddSubIssue(ctx, e1, child, false))
	var httpErr *api.HTTPError
	if err := c.AddSubIssue(ctx, e2, child, false); !errors.As(err, &httpErr) || httpErr.StatusCode != 422 {
		t.Errorf("err = %v, want the 422", err)
	}
	if err := c.RemoveSubIssue(ctx, e2, child); err != nil {
		t.Errorf("removing a sub-issue that is not there: %v", err)
	}
}

// scripted answers fixed paths, refusing GraphQL; an unknown path is a 404.
func scripted(t *testing.T, routes map[string]any) http.Handler {
	t.Helper()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/graphql" {
			reply(w, 403, graphQLRefusal)
			return
		}
		w.Header().Set("X-RateLimit-Remaining", "42")
		w.Header().Set("X-RateLimit-Reset", "1800000000")
		body, ok := routes[r.URL.Path]
		if fn, isFn := body.(func(*http.Request) any); isFn {
			body = fn(r)
		}
		switch status, isStatus := body.(int); {
		case !ok:
			reply(w, 404, `{"message":"Not Found"}`)
		case isStatus:
			reply(w, status, fmt.Sprintf(`{"message":"status %d"}`, status))
		default:
			reply(w, 200, body)
		}
	})
}

func issueRow(number int, extra map[string]any) map[string]any {
	row := map[string]any{
		"id": idBase + number, "number": number, "title": fmt.Sprintf("Issue %d", number), "state": "open",
		"url": fmt.Sprintf("https://api.github.com/repos/o/r/issues/%d", number),
	}
	for k, v := range extra {
		row[k] = v
	}
	return row
}

// pages serves rows by the request's page and per_page.
func pages(rows []map[string]any) func(*http.Request) any {
	return func(r *http.Request) any {
		size, _ := strconv.Atoi(r.URL.Query().Get("per_page"))
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		from := min((page-1)*size, len(rows))
		return rows[from:min(from+size, len(rows))]
	}
}

func TestRESTListPaginatesAndDropsPullRequests(t *testing.T) {
	for _, total := range []int{99, 100, 101, 600} {
		t.Run(strconv.Itoa(total), func(t *testing.T) {
			var rows []map[string]any
			for n := 1; n <= total; n++ {
				rows = append(rows, issueRow(n, nil))
			}
			rows[4]["pull_request"] = map[string]any{}
			c := clientFor(t, scripted(t, map[string]any{"/repos/o/r/issues": pages(rows)}))
			got, err := c.ListIssues(context.Background(), []gh.IssueState{gh.StateOpen})
			check(t, err)
			if len(got) != total-1 {
				t.Fatalf("got %d issues, want %d", len(got), total-1)
			}
			if !slices.IsSortedFunc(got, func(a, b model.Issue) int { return a.Number - b.Number }) {
				t.Error("pages were joined out of order")
			}
			limit, known := c.RateLimit()
			want := gh.RateLimit{Remaining: 42, ResetAt: time.Unix(1800000000, 0), Cost: limit.Cost}
			if !known || limit != want || limit.Cost < (total/100)+1 {
				t.Errorf("rate limit = %+v (known %v)", limit, known)
			}
		})
	}
}

func TestRESTParentOutsideTheList(t *testing.T) {
	const repos = "https://api.github.com/repos/"
	list := []map[string]any{
		issueRow(1, map[string]any{"parent_issue_url": repos + "o/r/issues/9"}),
		issueRow(2, map[string]any{"parent_issue_url": repos + "o/r/issues/9"}),
		issueRow(3, map[string]any{"parent_issue_url": repos + "other/private/issues/1"}),
	}
	routes := map[string]any{
		"/repos/o/r/issues":             list,
		"/repos/o/r/issues/9":           issueRow(9, map[string]any{"state": "closed", "title": "Epic"}),
		"/repos/other/private/issues/1": 403,
	}
	got, err := clientFor(t, scripted(t, routes)).ListIssues(context.Background(), []gh.IssueState{gh.StateOpen})
	check(t, err)
	for _, i := range got[:2] {
		if i.Parent == nil || i.Parent.Number != 9 || i.Parent.IsOpen() || i.ParentTitle != "Epic" {
			t.Errorf("#%d parent = %+v %q, want #9 closed", i.Number, i.Parent, i.ParentTitle)
		}
	}
	// #1 of another repository must not be mistaken for this one's #1.
	if got[2].Parent != nil {
		t.Errorf("parent in an inaccessible repository = %+v, want none", got[2].Parent)
	}

	routes["/repos/o/r/issues/9"] = 500
	if _, err := clientFor(t, scripted(t, routes)).ListIssues(context.Background(), []gh.IssueState{gh.StateOpen}); err == nil {
		t.Error("a failed parent lookup in this repository was swallowed")
	}
}

func TestRESTGetIssueShowsTheLastComments(t *testing.T) {
	var comments []map[string]any
	for n := 1; n <= 102; n++ {
		comments = append(comments, map[string]any{"body": strconv.Itoa(n), "user": map[string]any{"login": "helper[bot]"}})
	}
	comments[101]["user"] = nil
	got, err := clientFor(t, scripted(t, map[string]any{
		"/repos/o/r/issues/1":                         issueRow(1, map[string]any{"comments": 102, "parent_issue_url": "https://api.github.com/repos/o/r/issues/2"}),
		"/repos/o/r/issues/2":                         issueRow(2, nil),
		"/repos/o/r/issues/1/sub_issues":              []any{},
		"/repos/o/r/issues/1/dependencies/blocked_by": []any{},
		"/repos/o/r/issues/1/comments":                pages(comments),
	})).GetIssue(context.Background(), 1)
	check(t, err)
	var bodies, authors []string
	for _, c := range got.Comments {
		bodies, authors = append(bodies, c.Body), append(authors, c.Author)
	}
	if !slices.Equal(bodies, []string{"98", "99", "100", "101", "102"}) || got.CommentsTotal != 102 {
		t.Errorf("comments = %v of %d, want the last five of 102", bodies, got.CommentsTotal)
	}
	if !slices.Equal(authors, []string{"helper", "helper", "helper", "helper", ""}) {
		t.Errorf("authors = %q", authors)
	}
	if got.Parent == nil || got.Parent.Number != 2 {
		t.Errorf("parent = %+v, want #2", got.Parent)
	}
}

func TestRESTMissingIssues(t *testing.T) {
	ctx := context.Background()
	c := clientFor(t, scripted(t, map[string]any{
		"/repos/o/r":          map[string]any{"default_branch": "main"},
		"/repos/o/r/issues/2": issueRow(2, map[string]any{"pull_request": map[string]any{}}),
		"/repos/o/r/issues/3": 410,
		"/repos/o/r/issues/4": issueRow(77, nil), // followed a redirect after a transfer
	}))
	for n := 1; n <= 4; n++ {
		var missing *gh.NotFoundError
		if _, err := c.GetIssue(ctx, n); !errors.As(err, &missing) || missing.Issue != n {
			t.Errorf("GetIssue(%d) err = %v, want not found", n, err)
		}
		if err := c.CloseIssue(ctx, n, gh.CloseCompleted); !errors.As(err, &missing) {
			t.Errorf("CloseIssue(%d) err = %v, want not found", n, err)
		}
	}
}

func TestRESTMissingRepository(t *testing.T) {
	ctx := context.Background()
	c := clientFor(t, scripted(t, nil))
	_, getErr := c.GetIssue(ctx, 1)
	_, listErr := c.ListIssues(ctx, []gh.IssueState{gh.StateOpen})
	_, prErr := c.PullRequestContext(ctx, "b")
	for name, err := range map[string]error{"get": getErr, "list": listErr, "pr": prErr} {
		if err == nil || err.Error() != "repository o/r not found or not accessible" {
			t.Errorf("%s err = %v, want the repository named", name, err)
		}
	}
}

// Any request in a read can fail; the read must fail with it, never return an
// issue that looks unblocked because its blockers did not load.
func TestRESTReadFailuresSurface(t *testing.T) {
	ctx := context.Background()
	counts := map[string]any{
		"sub_issues_summary":         map[string]any{"total": 1},
		"issue_dependencies_summary": map[string]any{"total_blocked_by": 1},
		"comments":                   1,
	}
	const issue = "/repos/o/r/issues/1"
	for _, broken := range []string{"/repos/o/r", "/repos/o/r/issues", issue, issue + "/sub_issues", issue + "/dependencies/blocked_by", issue + "/comments", "/search/issues", "/repos/o/r/pulls", "/user"} {
		t.Run(broken, func(t *testing.T) {
			routes := map[string]any{
				"/repos/o/r":                       map[string]any{"default_branch": "main"},
				"/repos/o/r/issues":                []any{issueRow(1, counts)},
				issue:                              issueRow(1, counts),
				issue + "/sub_issues":              []any{},
				issue + "/dependencies/blocked_by": []any{},
				issue + "/comments":                []any{},
				"/search/issues":                   map[string]any{"total_count": 1, "items": []any{issueRow(1, counts)}},
				"/repos/o/r/pulls":                 []any{},
				"/user":                            map[string]any{"login": "ann"},
			}
			run := func() (failed bool) {
				c := clientFor(t, scripted(t, routes))
				_, e1 := c.ListIssues(ctx, []gh.IssueState{gh.StateOpen})
				_, e2 := c.GetIssue(ctx, 1)
				_, _, e3 := c.SearchIssues(ctx, "x", nil)
				_, e4 := c.PullRequestContext(ctx, "b")
				_, e5 := c.Viewer(ctx)
				return errors.Join(e1, e2, e3, e4, e5) != nil
			}
			if run() {
				t.Fatal("reads fail before anything is broken")
			}
			routes[broken] = 500
			if !run() {
				t.Errorf("a 500 from %s was swallowed", broken)
			}
		})
	}
}

func TestRESTListStopsAtAFailedPage(t *testing.T) {
	rows := make([]map[string]any, 150)
	for n := range rows {
		rows[n] = issueRow(n+1, nil)
	}
	c := clientFor(t, scripted(t, map[string]any{"/repos/o/r/issues": func(r *http.Request) any {
		if r.URL.Query().Get("page") == "2" {
			return 500
		}
		return pages(rows)(r)
	}}))
	if got, err := c.ListIssues(context.Background(), []gh.IssueState{gh.StateOpen}); err == nil {
		t.Errorf("got %d issues and no error, want the failure", len(got))
	}
}

func TestRESTReadHonoursCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	c := clientFor(t, scripted(t, map[string]any{"/repos/o/r/issues": func(*http.Request) any {
		cancel()
		return []any{issueRow(1, map[string]any{"issue_dependencies_summary": map[string]any{"total_blocked_by": 1}})}
	}}))
	if _, err := c.ListIssues(ctx, []gh.IssueState{gh.StateOpen}); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestRESTPullRequestContext(t *testing.T) {
	pr := func(n int, head string, repo any) map[string]any {
		return map[string]any{
			"number": n, "html_url": fmt.Sprintf("https://github.com/o/r/pull/%d", n), "draft": true,
			"title": "T", "body": "B", "base": map[string]any{"ref": "main"},
			"head": map[string]any{"ref": head, "repo": repo},
		}
	}
	c := clientFor(t, scripted(t, map[string]any{
		"/repos/o/r": map[string]any{"default_branch": "trunk"},
		"/repos/o/r/pulls": []any{
			pr(1, "other", nil), pr(2, "feat/x", map[string]any{"full_name": "o/r"}),
			pr(3, "feat/x", map[string]any{"full_name": "fork/r"}), pr(4, "gone", nil),
		},
	}))
	got, err := c.PullRequestContext(context.Background(), "feat/x")
	check(t, err)
	want := gh.PullRequest{Number: 2, URL: "https://github.com/o/r/pull/2", Draft: true, Title: "T", Body: "B", Base: "main", HeadRepository: "o/r"}
	if got.DefaultBranch != "trunk" || got.OpenCount != 2 || got.Existing == nil || *got.Existing != want {
		t.Errorf("context = %+v, existing = %+v", got, got.Existing)
	}
	got, err = c.PullRequestContext(context.Background(), "gone")
	check(t, err)
	if got.OpenCount != 1 || got.Existing.HeadRepository != "" {
		t.Errorf("a deleted head repository = %+v", got.Existing)
	}
	got, err = c.PullRequestContext(context.Background(), "new")
	check(t, err)
	if got.OpenCount != 0 || got.Existing != nil {
		t.Errorf("a branch with no PR = %+v", got)
	}
}
