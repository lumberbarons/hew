package gh

import (
	"bytes"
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
	"github.com/cli/go-gh/v2/pkg/auth"

	"github.com/lumberbarons/hew/internal/model"
)

// Nested connections don't paginate with the outer issues cursor, so they
// are capped; totals are carried so the read path can warn on truncation.
const (
	issuePageSize = 100
	subIssueCap   = 50
	blockerCap    = 20
	commentCap    = 5
	labelCap      = 50
	assigneeCap   = 10
	// searchCap bounds search results deliberately: search exists to answer
	// "does an issue for this already exist?", where best-match rank matters
	// and an exhaustive page-through does not.
	searchCap = 20
)

// Rate-limit retries. A secondary limit clears in seconds to a minute, so a
// handful of attempts rides one out; beyond that the refusal is the answer.
const (
	defaultMaxRetries = 3
	defaultRetryBase  = time.Second
	// maxRetryWait caps what the client will wait on the server's word.
	// Honouring an hour-long Retry-After would wedge the caller, and the next
	// attempt is refused anyway.
	maxRetryWait = 60 * time.Second
)

// GitHub implements Client against the real API via go-gh.
//
// One client serves a long-lived process, so it is safe for concurrent use:
// the node-ID cache, the viewer cache, the observed rate limit and the API
// clients themselves are all synchronized. The clients are replaced when the
// token behind them goes stale, which is why they are read through accessors
// rather than used directly.
type GitHub struct {
	repo Repo
	opts api.ClientOptions

	// tokenSource re-resolves credentials after an auth failure. go-gh reads
	// the token once, at construction, so a client that outlives its token has
	// to be rebuilt from a fresh one rather than keep using the dead one.
	tokenSource func() (string, error)

	maxRetries int
	retryBase  time.Duration
	sleep      func(context.Context, time.Duration) error

	clientsMu sync.RWMutex
	gql       *api.GraphQLClient
	rest      *api.RESTClient

	// nodeIDs memoizes issue number → GraphQL node ID for this repo. Node
	// IDs are immutable, so entries never invalidate.
	nodeIDsMu sync.Mutex
	nodeIDs   map[int]string
	// restIDs is the same cache for the numeric IDs REST wants, under the
	// same lock.
	restIDs map[int]int64

	// graphQLBlocked is set once a gateway has refused GraphQL, so the rest of
	// the client's life goes straight to REST instead of asking again.
	graphQLBlocked atomic.Bool

	// viewerMu serializes the viewer lookup so concurrent callers share one
	// request instead of racing to fill the cache.
	viewerMu sync.Mutex
	viewer   string
	// authGen counts client rebuilds; viewerGen is the generation the cached
	// login was resolved under. A refresh can switch accounts (gh auth
	// switch), so a login cached before one is not trusted after it.
	authGen   atomic.Uint64
	viewerGen atomic.Uint64

	rateMu    sync.Mutex
	rateLimit RateLimit
	rateKnown bool
}

// RateLimit is the API budget GitHub reported on the most recent list query:
// GraphQL points, or REST requests when GraphQL is unavailable. A long-lived
// caller reads it to slow down before it is refused, rather than discovering
// the limit by hitting it.
type RateLimit struct {
	Cost      int
	Remaining int
	ResetAt   time.Time
}

// RateLimit reports the budget captured from the last ListIssues query, and
// false when no list query has run on this client yet.
func (g *GitHub) RateLimit() (RateLimit, bool) {
	g.rateMu.Lock()
	defer g.rateMu.Unlock()
	return g.rateLimit, g.rateKnown
}

// New builds a client using gh's stored credentials and host config.
func New(repo Repo) (*GitHub, error) {
	return NewWithOptions(repo, api.ClientOptions{})
}

// NewWithTransport builds a client whose requests go through transport. It is
// the seam an in-process consumer uses to serve GitHub responses from an
// httptest server, with no network and no `gh` process; hew's own CLI leaves
// the transport nil and the default HTTP client is used.
func NewWithTransport(repo Repo, transport http.RoundTripper) (*GitHub, error) {
	if transport == nil {
		return New(repo)
	}
	return NewWithOptions(repo, api.ClientOptions{Transport: transport})
}

// NewWithOptions exists for tests, which inject a Transport, and is where the
// retry policy's defaults are installed.
func NewWithOptions(repo Repo, opts api.ClientOptions) (*GitHub, error) {
	gql, err := api.NewGraphQLClient(opts)
	if err != nil {
		return nil, &AuthError{Err: err}
	}
	rest, err := api.NewRESTClient(opts)
	if err != nil {
		return nil, &AuthError{Err: err}
	}
	return &GitHub{
		repo:        repo,
		opts:        opts,
		tokenSource: newTokenSource(opts),
		maxRetries:  defaultMaxRetries,
		retryBase:   defaultRetryBase,
		sleep:       sleepContext,
		gql:         gql,
		rest:        rest,
		nodeIDs:     map[int]string{},
		restIDs:     map[int]int64{},
	}, nil
}

// newTokenSource resolves credentials the way go-gh does, but on demand: the
// constructor pins the host, and every call re-reads whatever token gh
// currently holds for it. An explicitly supplied token is returned as-is —
// the caller owns refreshing it — which is also how the tests stay offline.
func newTokenSource(opts api.ClientOptions) func() (string, error) {
	if opts.AuthToken != "" {
		token := opts.AuthToken
		return func() (string, error) { return token, nil }
	}
	host := opts.Host
	if host == "" {
		host, _ = auth.DefaultHost()
	}
	return func() (string, error) {
		token, _ := auth.TokenForHost(host)
		if token == "" {
			return "", fmt.Errorf("no authentication token found for host %s", host)
		}
		return token, nil
	}
}

func (g *GitHub) graphql() *api.GraphQLClient {
	g.clientsMu.RLock()
	defer g.clientsMu.RUnlock()
	return g.gql
}

func (g *GitHub) restClient() *api.RESTClient {
	g.clientsMu.RLock()
	defer g.clientsMu.RUnlock()
	return g.rest
}

// refreshCredentials rebuilds both API clients from a freshly resolved token.
// Replacing them under the lock is enough: a request already in flight holds
// the client it started with, and each request carries its own token.
func (g *GitHub) refreshCredentials() error {
	token, err := g.tokenSource()
	if err != nil {
		return &AuthError{Err: err}
	}
	opts := g.opts
	opts.AuthToken = token
	gql, err := api.NewGraphQLClient(opts)
	if err != nil {
		return &AuthError{Err: err}
	}
	rest, err := api.NewRESTClient(opts)
	if err != nil {
		return &AuthError{Err: err}
	}
	g.clientsMu.Lock()
	g.gql, g.rest = gql, rest
	g.clientsMu.Unlock()
	g.authGen.Add(1)
	return nil
}

// gqlDo runs one GraphQL request under the client's retry and re-auth policy.
// It fails with errGraphQLUnavailable when a gateway refuses GraphQL, which
// callers answer by using REST (see orREST).
func (g *GitHub) gqlDo(ctx context.Context, query string, vars map[string]any, out any) error {
	if g.graphQLBlocked.Load() {
		return errGraphQLUnavailable
	}
	err := g.do(ctx, func() error {
		return wrapErr(g.graphql().DoWithContext(ctx, query, vars, out))
	})
	if graphQLRefusedByGateway(err) {
		g.graphQLBlocked.Store(true)
		return errGraphQLUnavailable
	}
	return err
}

// do runs one API call, retrying rate-limit refusals with backoff and, on an
// auth failure, rebuilding the clients from freshly resolved credentials and
// trying once more.
//
// Mutations go through this too: a rate-limit refusal is the server declining
// the request before it ran, so re-sending it cannot apply a change twice.
// Every other failure — a validation error, a 5xx, a timeout — surfaces on the
// first attempt, where re-sending could duplicate a write.
func (g *GitHub) do(ctx context.Context, fn func() error) error {
	err := g.retry(ctx, fn)
	var authErr *AuthError
	if err == nil || !errors.As(err, &authErr) {
		return err
	}
	// One refresh, then surface the failure: a token that is still refused is
	// a credential problem the caller has to fix, not something to loop on.
	if rerr := g.refreshCredentials(); rerr != nil {
		return err
	}
	return g.retry(ctx, fn)
}

// retry re-runs fn while the server keeps answering with a rate limit, up to
// maxRetries times.
func (g *GitHub) retry(ctx context.Context, fn func() error) error {
	for attempt := 0; ; attempt++ {
		err := fn()
		if err == nil {
			return nil
		}
		wait, limited := rateLimitWait(err, attempt, g.retryBase)
		if !limited || attempt >= g.maxRetries {
			return err
		}
		if serr := g.sleep(ctx, wait); serr != nil {
			return err
		}
	}
}

// rateLimitWait reports whether err is a rate-limit refusal and how long to
// wait before retrying it. GitHub answers a secondary rate limit with 429, or
// with 403 accompanied by Retry-After or an exhausted x-ratelimit-remaining;
// any other 403 is a permission failure, and retrying it only makes the
// eventual error slower to arrive.
func rateLimitWait(err error, attempt int, base time.Duration) (time.Duration, bool) {
	var httpErr *api.HTTPError
	if !errors.As(err, &httpErr) {
		return 0, false
	}
	switch httpErr.StatusCode {
	case http.StatusTooManyRequests:
	case http.StatusForbidden:
		if !secondaryRateLimited(httpErr) {
			return 0, false
		}
	default:
		return 0, false
	}
	if wait, ok := retryAfterHint(httpErr.Headers.Get("Retry-After")); ok {
		// A limit that will not clear within maxRetryWait cannot be waited
		// out: sleeping a capped slice of it and re-sending is refused again,
		// at the cost of blocking the caller for every attempt.
		if wait > maxRetryWait {
			return 0, false
		}
		return wait, true
	}
	return min(base<<attempt, maxRetryWait), true
}

// secondaryRateLimited distinguishes GitHub's rate-limit 403 from a plain
// permission 403, which carries none of these signals.
func secondaryRateLimited(e *api.HTTPError) bool {
	if e.Headers.Get("Retry-After") != "" {
		return true
	}
	if e.Headers.Get("X-RateLimit-Remaining") == "0" {
		return true
	}
	return strings.Contains(strings.ToLower(e.Message), "rate limit")
}

// parseRetryAfter reads a Retry-After header, which GitHub sends either as
// delta-seconds or as an HTTP date. Absent or unparseable means no hint, and
// the caller falls back to exponential backoff.
func parseRetryAfter(v string) (time.Duration, bool) {
	wait, ok := retryAfterHint(v)
	return min(wait, maxRetryWait), ok
}

// retryAfterHint is parseRetryAfter without the cap, so a caller can tell a
// wait it can take from one it cannot.
func retryAfterHint(v string) (time.Duration, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	if secs, err := strconv.Atoi(v); err == nil {
		return time.Duration(max(secs, 0)) * time.Second, true
	}
	if at, err := http.ParseTime(v); err == nil {
		return max(time.Until(at), 0), true
	}
	return 0, false
}

// sleepContext waits for d unless ctx ends first, so a cancelled caller stops
// the retry loop instead of outliving it.
func sleepContext(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// recordRateLimit stores the budget a list page reported.
func (g *GitHub) recordRateLimit(rl RateLimit) {
	g.rateMu.Lock()
	g.rateLimit, g.rateKnown = rl, true
	g.rateMu.Unlock()
}

// Viewer returns the authenticated login. It is resolved once and cached: it
// cannot change without a different token, and a long-lived caller asks for it
// on every command.
func (g *GitHub) Viewer(ctx context.Context) (string, error) {
	g.viewerMu.Lock()
	defer g.viewerMu.Unlock()
	// Read the generation before the request, not after: a refresh that lands
	// while this lookup is in flight may have switched accounts, and the
	// answer we get back cannot be attributed to the new credentials.
	gen := g.authGen.Load()
	if g.viewer != "" && g.viewerGen.Load() == gen {
		return g.viewer, nil
	}
	var resp struct {
		Viewer struct {
			Login string `json:"login"`
		} `json:"viewer"`
	}
	err := orREST(
		func() error { return g.gqlDo(ctx, `query { viewer { login } }`, nil, &resp) },
		func() (err error) {
			resp.Viewer.Login, err = g.restViewer(ctx)
			return err
		})
	if err != nil {
		return "", err
	}
	g.viewer = resp.Viewer.Login
	g.viewerGen.Store(gen)
	return g.viewer, nil
}

// issueFields is the shared GraphQL selection for both list and get. Body
// rides along everywhere: it's a scalar, so it adds no rate-limit cost, and
// list --bodies needs it without a second query per issue.
var issueFields = fmt.Sprintf(`
	id number title state stateReason createdAt body
	labels(first: %d) { nodes { name } }
	assignees(first: %d) { nodes { login } }
	parent { number state title }
	subIssues(first: %d) { totalCount nodes { number state } }
	subIssuesSummary { total completed }
	blockedBy(first: %d) { totalCount nodes { number state } }`,
	labelCap, assigneeCap, subIssueCap, blockerCap)

type issueNode struct {
	ID          string    `json:"id"`
	Number      int       `json:"number"`
	Title       string    `json:"title"`
	State       string    `json:"state"`
	StateReason string    `json:"stateReason"`
	CreatedAt   time.Time `json:"createdAt"`
	Body        string    `json:"body"`
	Labels      struct {
		Nodes []struct {
			Name string `json:"name"`
		} `json:"nodes"`
	} `json:"labels"`
	Assignees struct {
		Nodes []struct {
			Login string `json:"login"`
		} `json:"nodes"`
	} `json:"assignees"`
	Parent *struct {
		Number int    `json:"number"`
		State  string `json:"state"`
		Title  string `json:"title"`
	} `json:"parent"`
	SubIssues struct {
		TotalCount int       `json:"totalCount"`
		Nodes      []refNode `json:"nodes"`
	} `json:"subIssues"`
	SubIssuesSummary struct {
		Total     int `json:"total"`
		Completed int `json:"completed"`
	} `json:"subIssuesSummary"`
	BlockedBy struct {
		TotalCount int       `json:"totalCount"`
		Nodes      []refNode `json:"nodes"`
	} `json:"blockedBy"`
	Comments struct {
		TotalCount int `json:"totalCount"`
		Nodes      []struct {
			Author *struct {
				Login string `json:"login"`
			} `json:"author"`
			CreatedAt time.Time `json:"createdAt"`
			Body      string    `json:"body"`
		} `json:"nodes"`
	} `json:"comments"`
}

type refNode struct {
	Number int    `json:"number"`
	State  string `json:"state"`
}

func (n issueNode) toModel() model.Issue {
	i := model.Issue{
		ID:                 n.ID,
		Number:             n.Number,
		Title:              n.Title,
		Body:               n.Body,
		State:              n.State,
		StateReason:        n.StateReason,
		CreatedAt:          n.CreatedAt,
		SubIssuesTotal:     n.SubIssues.TotalCount,
		SubIssuesCompleted: n.SubIssuesSummary.Completed,
		BlockedByTotal:     n.BlockedBy.TotalCount,
		CommentsTotal:      n.Comments.TotalCount,
	}
	for _, l := range n.Labels.Nodes {
		i.Labels = append(i.Labels, l.Name)
	}
	for _, a := range n.Assignees.Nodes {
		i.Assignees = append(i.Assignees, a.Login)
	}
	if n.Parent != nil {
		i.Parent = &model.Ref{Number: n.Parent.Number, State: n.Parent.State}
		i.ParentTitle = n.Parent.Title
	}
	for _, s := range n.SubIssues.Nodes {
		i.SubIssues = append(i.SubIssues, model.Ref{Number: s.Number, State: s.State})
	}
	for _, b := range n.BlockedBy.Nodes {
		i.BlockedBy = append(i.BlockedBy, model.Ref{Number: b.Number, State: b.State})
	}
	for _, c := range n.Comments.Nodes {
		author := ""
		if c.Author != nil {
			author = c.Author.Login
		}
		i.Comments = append(i.Comments, model.Comment{Author: author, CreatedAt: c.CreatedAt, Body: c.Body})
	}
	return i
}

func (g *GitHub) ListIssues(ctx context.Context, states []IssueState) ([]model.Issue, error) {
	query := fmt.Sprintf(`
	query($owner: String!, $name: String!, $states: [IssueState!], $cursor: String) {
		rateLimit { cost remaining resetAt }
		repository(owner: $owner, name: $name) {
			issues(states: $states, first: %d, after: $cursor) {
				pageInfo { hasNextPage endCursor }
				nodes {%s}
			}
		}
	}`, issuePageSize, issueFields)

	var out []model.Issue
	var cursor *string
	for {
		var resp struct {
			// The budget rides along on the query the list commands already
			// make, so capturing it costs nothing. Nil means the server did
			// not report one, which must not read as an exhausted budget.
			RateLimit *struct {
				Cost      int       `json:"cost"`
				Remaining int       `json:"remaining"`
				ResetAt   time.Time `json:"resetAt"`
			} `json:"rateLimit"`
			Repository struct {
				Issues struct {
					PageInfo struct {
						HasNextPage bool   `json:"hasNextPage"`
						EndCursor   string `json:"endCursor"`
					} `json:"pageInfo"`
					Nodes []issueNode `json:"nodes"`
				} `json:"issues"`
			} `json:"repository"`
		}
		vars := map[string]any{
			"owner":  g.repo.Owner,
			"name":   g.repo.Name,
			"states": states,
			"cursor": cursor,
		}
		if err := g.gqlDo(ctx, query, vars, &resp); err != nil {
			if errors.Is(err, errGraphQLUnavailable) {
				return g.restListIssues(ctx, states)
			}
			return nil, err
		}
		if rl := resp.RateLimit; rl != nil {
			g.recordRateLimit(RateLimit{Cost: rl.Cost, Remaining: rl.Remaining, ResetAt: rl.ResetAt})
		}
		for _, n := range resp.Repository.Issues.Nodes {
			out = append(out, n.toModel())
		}
		if !resp.Repository.Issues.PageInfo.HasNextPage {
			return out, nil
		}
		c := resp.Repository.Issues.PageInfo.EndCursor
		cursor = &c
	}
}

func (g *GitHub) GetIssue(ctx context.Context, number int) (model.Issue, error) {
	query := fmt.Sprintf(`
	query($owner: String!, $name: String!, $number: Int!) {
		repository(owner: $owner, name: $name) {
			issue(number: $number) {%s
				comments(last: %d) { totalCount nodes { author { login } createdAt body } }
			}
		}
	}`, issueFields, commentCap)

	var resp struct {
		Repository struct {
			Issue *issueNode `json:"issue"`
		} `json:"repository"`
	}
	vars := map[string]any{"owner": g.repo.Owner, "name": g.repo.Name, "number": number}
	if err := g.gqlDo(ctx, query, vars, &resp); err != nil {
		if errors.Is(err, errGraphQLUnavailable) {
			return g.restGetIssue(ctx, number)
		}
		if nf := g.notFoundError(err, number); nf != nil {
			return model.Issue{}, nf
		}
		return model.Issue{}, err
	}
	if resp.Repository.Issue == nil {
		return model.Issue{}, &NotFoundError{Issue: number, Repo: g.repo}
	}
	return resp.Repository.Issue.toModel(), nil
}

func (g *GitHub) SearchIssues(ctx context.Context, terms string, states []IssueState) ([]model.Issue, int, error) {
	query := fmt.Sprintf(`
	query($q: String!) {
		search(type: ISSUE, query: $q, first: %d) {
			issueCount
			nodes { ... on Issue {%s} }
		}
	}`, searchCap, issueFields)

	var resp struct {
		Search struct {
			IssueCount int         `json:"issueCount"`
			Nodes      []issueNode `json:"nodes"`
		} `json:"search"`
	}
	// The repo scope and is:issue ride in the search string itself — the
	// search API has no structured equivalents. User terms follow, so
	// qualifiers like label:bug pass through.
	q := fmt.Sprintf("repo:%s/%s is:issue%s %s", g.repo.Owner, g.repo.Name, searchStateQualifier(states), terms)
	if err := g.gqlDo(ctx, query, map[string]any{"q": q}, &resp); err != nil {
		if errors.Is(err, errGraphQLUnavailable) {
			return g.restSearchIssues(ctx, q)
		}
		return nil, 0, err
	}
	var out []model.Issue
	for _, n := range resp.Search.Nodes {
		// The inline fragment leaves non-issue nodes (a pull request matched
		// via user-supplied qualifiers) empty; drop them.
		if n.Number == 0 {
			continue
		}
		out = append(out, n.toModel())
	}
	return out, resp.Search.IssueCount, nil
}

// searchStateQualifier is the is: qualifier that narrows a search to one
// state. Both states, or none named, add nothing: search spans open and closed
// by default.
func searchStateQualifier(states []IssueState) string {
	hasOpen, hasClosed := slices.Contains(states, StateOpen), slices.Contains(states, StateClosed)
	switch {
	case hasOpen && !hasClosed:
		return " is:open"
	case hasClosed && !hasOpen:
		return " is:closed"
	}
	return ""
}

// notFoundError classifies a GraphQL NOT_FOUND error by the field it points
// at, so a bad --repo reports the repository as the problem rather than
// blaming a missing issue. It returns nil when err isn't a NOT_FOUND we
// recognise, leaving the caller to return err as it came. Classification is
// on the structured Type/Path fields, not the server's prose, so a
// GitHub-side rewording can't silently break it.
func (g *GitHub) notFoundError(err error, number int) error {
	var gqlErr *api.GraphQLError
	if !errors.As(err, &gqlErr) {
		return nil
	}
	for _, e := range gqlErr.Errors {
		if e.Type != "NOT_FOUND" {
			continue
		}
		// The repository node fails to resolve at path ["repository"];
		// a missing issue fails deeper, at ["repository", "issue"].
		if len(e.Path) == 1 && pathSegment(e.Path[0]) == "repository" {
			return g.errRepoNotFound()
		}
		return &NotFoundError{Issue: number, Repo: g.repo}
	}
	return nil
}

func pathSegment(v any) string {
	s, _ := v.(string)
	return s
}

func (g *GitHub) CreateIssue(ctx context.Context, title, body string, labels []string) (model.Issue, error) {
	payload := map[string]any{"title": title, "labels": labels}
	if body != "" {
		payload["body"] = body
	}
	var resp struct {
		NodeID string `json:"node_id"`
		Number int    `json:"number"`
		Title  string `json:"title"`
	}
	if err := g.restDo(ctx, "POST", g.issuesPath(""), payload, &resp); err != nil {
		return model.Issue{}, err
	}
	return model.Issue{ID: resp.NodeID, Number: resp.Number, Title: resp.Title, State: "OPEN", Labels: labels}, nil
}

func (g *GitHub) EditTitle(ctx context.Context, number int, title string) error {
	return g.restDo(ctx, "PATCH", g.issuePath(number, ""), map[string]any{"title": title}, nil)
}

func (g *GitHub) EditBody(ctx context.Context, number int, body string) error {
	return g.restDo(ctx, "PATCH", g.issuePath(number, ""), map[string]any{"body": body}, nil)
}

func (g *GitHub) AddLabels(ctx context.Context, number int, labels []string) error {
	return g.restDo(ctx, "POST", g.issuePath(number, "/labels"), map[string]any{"labels": labels}, nil)
}

func (g *GitHub) RemoveLabel(ctx context.Context, number int, label string) error {
	err := g.restDo(ctx, "DELETE", g.issuePath(number, "/labels/"+url.PathEscape(label)), nil, nil)
	// Removing an absent label is a no-op, not an error.
	var httpErr *api.HTTPError
	if errors.As(err, &httpErr) && httpErr.StatusCode == 404 {
		return nil
	}
	return err
}

func (g *GitHub) AddAssignee(ctx context.Context, number int, login string) error {
	return g.restDo(ctx, "POST", g.issuePath(number, "/assignees"), map[string]any{"assignees": []string{login}}, nil)
}

func (g *GitHub) RemoveAssignees(ctx context.Context, number int, logins []string) error {
	return g.restDo(ctx, "DELETE", g.issuePath(number, "/assignees"), map[string]any{"assignees": logins}, nil)
}

func (g *GitHub) Comment(ctx context.Context, number int, body string) error {
	return g.restDo(ctx, "POST", g.issuePath(number, "/comments"), map[string]any{"body": body}, nil)
}

// nodeID resolves an issue number to its GraphQL node ID, which the mutation
// APIs need. It lets callers work purely in issue numbers. A missing issue or
// repository is classified the same way GetIssue does. Resolutions are
// memoized, so a command that mutates several edges sharing an endpoint
// (e.g. migrate wiring one parent to many children) pays one lookup per
// distinct issue, not per edge.
func (g *GitHub) nodeID(ctx context.Context, number int) (string, error) {
	g.nodeIDsMu.Lock()
	id, ok := g.nodeIDs[number]
	g.nodeIDsMu.Unlock()
	if ok {
		return id, nil
	}
	query := `
	query($owner: String!, $name: String!, $number: Int!) {
		repository(owner: $owner, name: $name) { issue(number: $number) { id } }
	}`
	var resp struct {
		Repository struct {
			Issue *struct {
				ID string `json:"id"`
			} `json:"issue"`
		} `json:"repository"`
	}
	vars := map[string]any{"owner": g.repo.Owner, "name": g.repo.Name, "number": number}
	if err := g.gqlDo(ctx, query, vars, &resp); err != nil {
		if nf := g.notFoundError(err, number); nf != nil {
			return "", nf
		}
		return "", err
	}
	if resp.Repository.Issue == nil {
		return "", &NotFoundError{Issue: number, Repo: g.repo}
	}
	// Two goroutines racing on the same uncached number resolve it twice and
	// store the same immutable ID. That is cheaper than holding the lock
	// across a request, and it keeps a slow lookup from serializing every
	// other mutation.
	g.nodeIDsMu.Lock()
	g.nodeIDs[number] = resp.Repository.Issue.ID
	g.nodeIDsMu.Unlock()
	return resp.Repository.Issue.ID, nil
}

func (g *GitHub) CloseIssue(ctx context.Context, number int, reason CloseReason) error {
	return orREST(
		func() error { return g.gqlCloseIssue(ctx, number, reason) },
		func() error { return g.restSetState(ctx, number, "closed", strings.ToLower(string(reason))) })
}

func (g *GitHub) gqlCloseIssue(ctx context.Context, number int, reason CloseReason) error {
	id, err := g.nodeID(ctx, number)
	if err != nil {
		return err
	}
	// The reason is passed as a typed GraphQL variable, not interpolated into
	// the query, so a bad value is a validation error naming the field rather
	// than an opaque parse error.
	query := `
	mutation($id: ID!, $reason: IssueClosedStateReason!) {
		closeIssue(input: {issueId: $id, stateReason: $reason}) { clientMutationId }
	}`
	vars := map[string]any{"id": id, "reason": string(reason)}
	return g.gqlDo(ctx, query, vars, &struct{}{})
}

func (g *GitHub) ReopenIssue(ctx context.Context, number int) error {
	return orREST(
		func() error { return g.gqlReopenIssue(ctx, number) },
		func() error { return g.restSetState(ctx, number, "open", "reopened") })
}

func (g *GitHub) gqlReopenIssue(ctx context.Context, number int) error {
	id, err := g.nodeID(ctx, number)
	if err != nil {
		return err
	}
	query := `
	mutation($id: ID!) {
		reopenIssue(input: {issueId: $id}) { clientMutationId }
	}`
	vars := map[string]any{"id": id}
	return g.gqlDo(ctx, query, vars, &struct{}{})
}

func (g *GitHub) AddBlockedBy(ctx context.Context, number, blockingNumber int) error {
	return orREST(
		func() error { return g.dependencyMutation(ctx, "addBlockedBy", number, blockingNumber) },
		func() error { return g.restAddBlockedBy(ctx, number, blockingNumber) })
}

func (g *GitHub) RemoveBlockedBy(ctx context.Context, number, blockingNumber int) error {
	return orREST(
		func() error { return g.dependencyMutation(ctx, "removeBlockedBy", number, blockingNumber) },
		func() error { return g.restRemoveBlockedBy(ctx, number, blockingNumber) })
}

func (g *GitHub) dependencyMutation(ctx context.Context, name string, number, blockingNumber int) error {
	id, err := g.nodeID(ctx, number)
	if err != nil {
		return err
	}
	blockingID, err := g.nodeID(ctx, blockingNumber)
	if err != nil {
		return err
	}
	query := fmt.Sprintf(`
	mutation($id: ID!, $blocking: ID!) {
		%s(input: {issueId: $id, blockingIssueId: $blocking}) { clientMutationId }
	}`, name)
	vars := map[string]any{"id": id, "blocking": blockingID}
	return g.gqlDo(ctx, query, vars, &struct{}{})
}

func (g *GitHub) AddSubIssue(ctx context.Context, parentNumber, childNumber int, replaceParent bool) error {
	return orREST(
		func() error { return g.gqlAddSubIssue(ctx, parentNumber, childNumber, replaceParent) },
		func() error { return g.restAddSubIssue(ctx, parentNumber, childNumber, replaceParent) })
}

func (g *GitHub) gqlAddSubIssue(ctx context.Context, parentNumber, childNumber int, replaceParent bool) error {
	parentID, err := g.nodeID(ctx, parentNumber)
	if err != nil {
		return err
	}
	childID, err := g.nodeID(ctx, childNumber)
	if err != nil {
		return err
	}
	query := `
	mutation($parent: ID!, $child: ID!, $replace: Boolean) {
		addSubIssue(input: {issueId: $parent, subIssueId: $child, replaceParent: $replace}) { clientMutationId }
	}`
	vars := map[string]any{"parent": parentID, "child": childID, "replace": replaceParent}
	return g.gqlDo(ctx, query, vars, &struct{}{})
}

func (g *GitHub) RemoveSubIssue(ctx context.Context, parentNumber, childNumber int) error {
	return orREST(
		func() error { return g.gqlRemoveSubIssue(ctx, parentNumber, childNumber) },
		func() error { return g.restRemoveSubIssue(ctx, parentNumber, childNumber) })
}

func (g *GitHub) gqlRemoveSubIssue(ctx context.Context, parentNumber, childNumber int) error {
	parentID, err := g.nodeID(ctx, parentNumber)
	if err != nil {
		return err
	}
	childID, err := g.nodeID(ctx, childNumber)
	if err != nil {
		return err
	}
	query := `
	mutation($parent: ID!, $child: ID!) {
		removeSubIssue(input: {issueId: $parent, subIssueId: $child}) { clientMutationId }
	}`
	vars := map[string]any{"parent": parentID, "child": childID}
	return g.gqlDo(ctx, query, vars, &struct{}{})
}

func (g *GitHub) ListLabels(ctx context.Context) ([]Label, error) {
	var out []Label
	page := 1
	for {
		var resp []struct {
			Name        string `json:"name"`
			Color       string `json:"color"`
			Description string `json:"description"`
		}
		path := fmt.Sprintf("repos/%s/%s/labels?per_page=100&page=%d", g.repo.Owner, g.repo.Name, page)
		if err := g.restDo(ctx, "GET", path, nil, &resp); err != nil {
			return nil, err
		}
		for _, l := range resp {
			out = append(out, Label{Name: l.Name, Color: l.Color, Description: l.Description})
		}
		if len(resp) < 100 {
			return out, nil
		}
		page++
	}
}

func (g *GitHub) CreateLabel(ctx context.Context, label Label) error {
	payload := map[string]any{"name": label.Name, "color": label.Color, "description": label.Description}
	return g.restDo(ctx, "POST", fmt.Sprintf("repos/%s/%s/labels", g.repo.Owner, g.repo.Name), payload, nil)
}

func (g *GitHub) PullRequestContext(ctx context.Context, head string) (PRContext, error) {
	// One query: the base branch and an open PR with this head name. The
	// count and head repository establish whether the sample can be safely
	// amended; headRefName alone also matches fork heads and multiple bases.
	query := `
	query($owner: String!, $name: String!, $head: String!) {
		repository(owner: $owner, name: $name) {
			defaultBranchRef { name }
			pullRequests(headRefName: $head, states: OPEN, first: 1) {
				totalCount
				nodes { number url isDraft title body baseRefName headRepository { nameWithOwner } }
			}
		}
	}`
	var resp struct {
		Repository struct {
			DefaultBranchRef *struct {
				Name string `json:"name"`
			} `json:"defaultBranchRef"`
			PullRequests struct {
				TotalCount int `json:"totalCount"`
				Nodes      []struct {
					Number         int    `json:"number"`
					URL            string `json:"url"`
					IsDraft        bool   `json:"isDraft"`
					Title          string `json:"title"`
					Body           string `json:"body"`
					BaseRefName    string `json:"baseRefName"`
					HeadRepository *struct {
						NameWithOwner string `json:"nameWithOwner"`
					} `json:"headRepository"`
				} `json:"nodes"`
			} `json:"pullRequests"`
		} `json:"repository"`
	}
	vars := map[string]any{"owner": g.repo.Owner, "name": g.repo.Name, "head": head}
	if err := g.gqlDo(ctx, query, vars, &resp); err != nil {
		if errors.Is(err, errGraphQLUnavailable) {
			return g.restPullRequestContext(ctx, head)
		}
		return PRContext{}, err
	}
	var out PRContext
	if ref := resp.Repository.DefaultBranchRef; ref != nil {
		out.DefaultBranch = ref.Name
	}
	out.OpenCount = resp.Repository.PullRequests.TotalCount
	if nodes := resp.Repository.PullRequests.Nodes; len(nodes) > 0 {
		out.Existing = &PullRequest{Number: nodes[0].Number, URL: nodes[0].URL, Draft: nodes[0].IsDraft, Title: nodes[0].Title, Body: nodes[0].Body, Base: nodes[0].BaseRefName}
		if repo := nodes[0].HeadRepository; repo != nil {
			out.Existing.HeadRepository = repo.NameWithOwner
		}
	}
	return out, nil
}

func (g *GitHub) CreatePullRequest(ctx context.Context, pr NewPullRequest) (PullRequest, error) {
	payload := map[string]any{
		"title": pr.Title, "body": pr.Body,
		"head": pr.Head, "base": pr.Base, "draft": pr.Draft,
	}
	var resp struct {
		Number  int    `json:"number"`
		HTMLURL string `json:"html_url"`
		Draft   bool   `json:"draft"`
	}
	path := fmt.Sprintf("repos/%s/%s/pulls", g.repo.Owner, g.repo.Name)
	if err := g.restDo(ctx, "POST", path, payload, &resp); err != nil {
		return PullRequest{}, err
	}
	return PullRequest{Number: resp.Number, URL: resp.HTMLURL, Draft: resp.Draft}, nil
}

func (g *GitHub) UpdatePullRequest(ctx context.Context, number int, title, body string) error {
	path := fmt.Sprintf("repos/%s/%s/pulls/%d", g.repo.Owner, g.repo.Name, number)
	return g.restDo(ctx, "PATCH", path, map[string]any{"title": title, "body": body}, nil)
}

func (g *GitHub) issuesPath(suffix string) string {
	return fmt.Sprintf("repos/%s/%s/issues%s", g.repo.Owner, g.repo.Name, suffix)
}

func (g *GitHub) issuePath(number int, suffix string) string {
	return fmt.Sprintf("repos/%s/%s/issues/%d%s", g.repo.Owner, g.repo.Name, number, suffix)
}

func (g *GitHub) restDo(ctx context.Context, method, path string, payload, resp any) error {
	var body []byte
	if payload != nil {
		var err error
		if body, err = json.Marshal(payload); err != nil {
			return err
		}
	}
	// A fresh reader per attempt: the first one is consumed by the request.
	return g.do(ctx, func() error {
		return wrapErr(g.restClient().DoWithContext(ctx, method, path, bytes.NewReader(body), resp))
	})
}
