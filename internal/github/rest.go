package github

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/yesoreyeram/lazygh/internal/auth"
)

const (
	pageSize = 100
	// maxFilePages bounds PR file listing (GitHub itself stops at 3,000 files).
	maxFilePages = 30
	// maxListItems bounds inbox and PR list sizes for the MVP.
	maxListItems = 100
)

// Options configures REST.
type Options struct {
	Host    string
	Token   auth.Token
	Timeout time.Duration
	// Transport is the base transport; nil means http.DefaultTransport. Tests use it to point
	// requests at an httptest server.
	Transport http.RoundTripper
}

// REST implements Client with go-gh's REST client. Every path is built here from trusted parts;
// URLs found in API payloads are never requested, so the token only goes to the configured host;
// the redirect to job log storage is followed without it (SEC-FR-09), other redirects only on
// the same origin (SEC-FR-13), and API response bodies are capped (SEC-FR-14). go-gh sanitizes
// every JSON answer except changed files, whose patches keep their bytes (SEC-FR-15).
type REST struct {
	api     *api.RESTClient
	logs    *api.RESTClient // follows log redirects without credentials (SEC-FR-09)
	headers *headerRecorder
	host    string // the configured host; SSO links elsewhere are dropped (AUTH-FR-07)
	// patchBudget bounds the patch bytes one PullRequestFiles call keeps (SEC-FR-17).
	patchBudget int
}

var _ Client = (*REST)(nil)

// NewREST builds a client for opts.Host authenticated with opts.Token.
func NewREST(opts Options) (*REST, error) {
	if opts.Host == "" || opts.Token.IsZero() {
		return nil, fmt.Errorf("github client: host and token are required")
	}
	base := opts.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	recorder := &headerRecorder{base: base}
	clientOpts := api.ClientOptions{
		Host:      opts.Host,
		AuthToken: opts.Token.Value(),
		Timeout:   opts.Timeout,
		// verbatimJSON sits beneath go-gh's sanitizer so patches can opt out of it (SEC-FR-15).
		Transport: verbatimJSON{base: limitedBodies{base: recorder, limit: MaxResponseBytes}},
		// go-gh authenticates every request to the host and its subdomains over any scheme,
		// so redirects must stay on the origin of the first request (SEC-FR-13).
		CheckRedirect: sameOriginRedirects,
		// go-gh otherwise honours GH_DEBUG and writes request logs, headers included, to
		// stderr underneath the TUI. lazygh never logs requests (SEC-FR-07).
		LogIgnoreEnv: true,
	}
	client, err := api.NewRESTClient(clientOpts)
	if err != nil {
		return nil, fmt.Errorf("github client: %w", err)
	}
	clientOpts.Transport = storageRedirects{api: recorder, storage: base}
	logs, err := api.NewRESTClient(clientOpts)
	if err != nil {
		return nil, fmt.Errorf("github log client: %w", err)
	}
	return &REST{api: client, logs: logs, headers: recorder, host: opts.Host, patchBudget: MaxPatchBytes}, nil
}

func (c *REST) Scopes() []string     { return c.headers.grantedScopes() }
func (c *REST) RateLimit() RateLimit { return c.headers.rateLimit() }

// TokenKind reports whether the token is classic, as seen on the last successful response.
func (c *REST) TokenKind() TokenKind { return c.headers.tokenKind() }

// classify turns refusals the UI explains differently into typed errors: SAML SSO enforcement
// (*SSOError) and missing OAuth scopes (*ScopeError).
func (c *REST) classify(err error) error {
	if err == nil {
		return nil
	}
	if sso, ok := asSSOError(err, c.host); ok {
		return sso
	}
	return classifyScopeError(err)
}

// do sends one request on the configured host and decodes the JSON answer into resp. A nil
// resp ignores the body: endpoints such as the re-runs answer 201 with no body at all, which
// go-gh would fail to decode. Refusals caused by a missing OAuth scope come back as
// *ScopeError, and refusals for SAML SSO as *SSOError, so the UI can degrade the feature with
// an actionable message.
func (c *REST) do(ctx context.Context, method, path string, body io.Reader, resp any) error {
	if resp != nil {
		return c.classify(c.api.DoWithContext(ctx, method, path, body, resp))
	}
	r, err := c.api.RequestWithContext(ctx, method, path, body)
	if err != nil {
		return c.classify(err)
	}
	defer func() { _ = r.Body.Close() }()
	drain(r.Body)
	return nil
}

// Viewer returns the signed-in user.
func (c *REST) Viewer(ctx context.Context) (Viewer, error) {
	var resp struct {
		Login string `json:"login"`
	}
	if err := c.do(ctx, http.MethodGet, "user", nil, &resp); err != nil {
		return Viewer{}, fmt.Errorf("get viewer: %w", err)
	}
	return Viewer(resp), nil
}

type notificationJSON struct {
	ID        string    `json:"id"`
	Reason    string    `json:"reason"`
	Unread    bool      `json:"unread"`
	UpdatedAt time.Time `json:"updated_at"`
	Subject   struct {
		Title string `json:"title"`
		URL   string `json:"url"`
		Type  string `json:"type"`
	} `json:"subject"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
}

// Notifications returns unread notification threads, newest first.
func (c *REST) Notifications(ctx context.Context) ([]Notification, error) {
	var resp []notificationJSON
	path := fmt.Sprintf("notifications?per_page=%d", maxListItems)
	if err := c.do(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return nil, fmt.Errorf("list notifications: %w", classifyClassicOnly(err))
	}
	out := make([]Notification, 0, len(resp))
	for _, n := range resp {
		repo, err := ParseRepo(n.Repository.FullName)
		if err != nil {
			continue
		}
		out = append(out, Notification{
			ID:        n.ID,
			Repo:      repo,
			Reason:    n.Reason,
			Type:      n.Subject.Type,
			Title:     n.Subject.Title,
			Number:    subjectNumber(n.Subject.Type, n.Subject.URL),
			Unread:    n.Unread,
			UpdatedAt: n.UpdatedAt,
		})
	}
	return out, nil
}

// MarkThreadRead marks a notification thread as read.
func (c *REST) MarkThreadRead(ctx context.Context, threadID string) error {
	path := "notifications/threads/" + url.PathEscape(threadID)
	if err := c.do(ctx, http.MethodPatch, path, nil, nil); err != nil {
		return fmt.Errorf("mark thread %s read: %w", threadID, classifyClassicOnly(err))
	}
	return nil
}

// MarkThreadDone marks a notification thread as done, removing it from the inbox.
func (c *REST) MarkThreadDone(ctx context.Context, threadID string) error {
	path := "notifications/threads/" + url.PathEscape(threadID)
	if err := c.do(ctx, http.MethodDelete, path, nil, nil); err != nil {
		return fmt.Errorf("mark thread %s done: %w", threadID, classifyClassicOnly(err))
	}
	return nil
}

type searchIssueJSON struct {
	Number        int       `json:"number"`
	Title         string    `json:"title"`
	Draft         bool      `json:"draft"`
	UpdatedAt     time.Time `json:"updated_at"`
	HTMLURL       string    `json:"html_url"`
	RepositoryURL string    `json:"repository_url"`
	User          struct {
		Login string `json:"login"`
	} `json:"user"`
}

// PullRequests lists open pull requests for the query, most recently updated first.
func (c *REST) PullRequests(ctx context.Context, query PRQuery) ([]PullRequest, error) {
	q := "is:pr is:open archived:false "
	switch query {
	case PRAuthored:
		q += "author:@me"
	default:
		q += "review-requested:@me"
	}
	params := url.Values{"q": {q}, "sort": {"updated"}, "order": {"desc"}, "per_page": {strconv.Itoa(maxListItems)}}
	var resp struct {
		Items []searchIssueJSON `json:"items"`
	}
	if err := c.do(ctx, http.MethodGet, "search/issues?"+params.Encode(), nil, &resp); err != nil {
		return nil, fmt.Errorf("search pull requests: %w", err)
	}
	out := make([]PullRequest, 0, len(resp.Items))
	for _, it := range resp.Items {
		repo, err := repoFromAPIURL(it.RepositoryURL)
		if err != nil {
			continue
		}
		out = append(out, PullRequest{
			Repo: repo, Number: it.Number, Title: it.Title, Author: it.User.Login,
			Draft: it.Draft, UpdatedAt: it.UpdatedAt, URL: it.HTMLURL,
		})
	}
	return out, nil
}

// PullRequest returns one pull request with its head commit.
func (c *REST) PullRequest(ctx context.Context, repo Repo, number int) (PullRequestDetail, error) {
	var resp struct {
		Number    int       `json:"number"`
		Title     string    `json:"title"`
		Body      string    `json:"body"`
		Draft     bool      `json:"draft"`
		HTMLURL   string    `json:"html_url"`
		UpdatedAt time.Time `json:"updated_at"`
		Additions int       `json:"additions"`
		Deletions int       `json:"deletions"`
		User      struct {
			Login string `json:"login"`
		} `json:"user"`
		Head struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	if err := c.do(ctx, http.MethodGet, pullPath(repo, number), nil, &resp); err != nil {
		return PullRequestDetail{}, fmt.Errorf("get %s#%d: %w", repo, number, err)
	}
	return PullRequestDetail{
		PullRequest: PullRequest{
			Repo: repo, Number: resp.Number, Title: resp.Title, Author: resp.User.Login,
			Draft: resp.Draft, UpdatedAt: resp.UpdatedAt, URL: resp.HTMLURL,
		},
		HeadSHA: resp.Head.SHA, Body: resp.Body, Additions: resp.Additions, Deletions: resp.Deletions,
	}, nil
}

// MaxPatchBytes bounds the patch text kept for one pull request (SEC-FR-17). Each page is
// already capped by MaxResponseBytes, but up to 30 pages are kept, so without a total a large
// pull request could hold close to a gigabyte of patches the review would never render.
const MaxPatchBytes = 64 << 20

// changedFileJSON is one entry of the changed-files answer.
type changedFileJSON struct {
	Filename  string `json:"filename"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Patch     string `json:"patch"`
}

// PullRequestFiles lists every changed file of a pull request, following pages. The answer is
// decoded verbatim (SEC-FR-15): go-gh's sanitizer would turn an escaped control byte in a patch
// into printable caret notation, so the reviewer would see, and a suggestion would send back,
// source that differs from the pull request. The UI renders patches with theme.SanitizeSource
// and file names with theme.Sanitize, and file names stay exact for comment anchors. Once the
// patches kept pass the patch budget, later files keep their names and counts but not their
// patches (SEC-FR-17).
func (c *REST) PullRequestFiles(ctx context.Context, repo Repo, number int) ([]ChangedFile, error) {
	ctx = withVerbatimJSON(ctx)
	var out []ChangedFile
	budget := c.patchBudget
	for page := 1; page <= maxFilePages; page++ {
		var resp []changedFileJSON
		path := fmt.Sprintf("%s/files?per_page=%d&page=%d", pullPath(repo, number), pageSize, page)
		if err := c.do(ctx, http.MethodGet, path, nil, &resp); err != nil {
			return nil, fmt.Errorf("list files of %s#%d: %w", repo, number, err)
		}
		for _, f := range resp {
			var file ChangedFile
			file, budget = keepWithinBudget(f, budget)
			out = append(out, file)
		}
		if len(resp) < pageSize {
			break
		}
	}
	return out, nil
}

// keepWithinBudget converts f, dropping its patch when it doesn't fit in the remaining budget,
// and returns what is left of the budget. A dropped patch empties the budget, so files after
// it never show a diff while an earlier, larger one is missing.
func keepWithinBudget(f changedFileJSON, budget int) (ChangedFile, int) {
	file := ChangedFile{Filename: f.Filename, Status: f.Status, Additions: f.Additions, Deletions: f.Deletions}
	switch {
	case f.Patch == "":
	case len(f.Patch) <= budget:
		file.Patch = f.Patch
		budget -= len(f.Patch)
	default:
		file.PatchOmitted = true
		budget = 0
	}
	return file, budget
}

// SubmitReview sends a complete review (verdict, summary and line comments) in one request.
func (c *REST) SubmitReview(ctx context.Context, repo Repo, number int, review ReviewSubmission) error {
	body, err := json.Marshal(review)
	if err != nil {
		return fmt.Errorf("encode review: %w", err)
	}
	path := pullPath(repo, number) + "/reviews"
	if err := c.do(ctx, http.MethodPost, path, bytes.NewReader(body), &struct{}{}); err != nil {
		return fmt.Errorf("submit review on %s#%d: %w", repo, number, err)
	}
	return nil
}

func pullPath(repo Repo, number int) string {
	return fmt.Sprintf("%s/pulls/%d", repoPath(repo), number)
}

// numberedSubjects are the notification subject types whose API URL ends in a number that is
// also the number shown on the web. Other subjects end in an ID (Release) or a SHA (Commit).
var numberedSubjects = map[string]bool{"Issue": true, "PullRequest": true, "Discussion": true}

// subjectNumber is the issue, pull request or discussion number of a notification subject, or 0.
func subjectNumber(subjectType, apiURL string) int {
	if !numberedSubjects[subjectType] {
		return 0
	}
	return trailingNumber(apiURL)
}

// trailingNumber returns the number at the end of an API URL such as
// https://api.github.com/repos/o/r/pulls/42, or 0.
func trailingNumber(apiURL string) int {
	i := strings.LastIndexByte(apiURL, '/')
	if i < 0 {
		return 0
	}
	n, err := strconv.Atoi(apiURL[i+1:])
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// repoFromAPIURL extracts owner/name from ".../repos/{owner}/{name}". The URL is parsed for
// display only and never requested.
func repoFromAPIURL(apiURL string) (Repo, error) {
	_, rest, ok := strings.Cut(apiURL, "/repos/")
	if !ok {
		return Repo{}, fmt.Errorf("no repository in %q", apiURL)
	}
	return ParseRepo(rest)
}
