package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/yesoreyeram/lazygh/internal/auth"
)

// recordedRequest is what the fake GitHub server saw.
type recordedRequest struct {
	Method, Path, Query, Auth, Body string
}

// fakeGitHub serves canned responses by "METHOD path" and records requests. A response is
// sent with 200, or 204 when it is empty, unless statuses names another code for its key.
type fakeGitHub struct {
	t         *testing.T
	responses map[string]string
	statuses  map[string]int
	headers   http.Header

	mu       sync.Mutex
	requests []recordedRequest
}

func (f *fakeGitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.requests = append(f.requests, recordedRequest{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), string(body)})
	f.mu.Unlock()
	for k, v := range f.headers {
		w.Header()[k] = v
	}
	key := r.Method + " " + r.URL.Path + "?" + r.URL.RawQuery
	resp, ok := f.responses[key]
	if !ok {
		key = r.Method + " " + r.URL.Path
		resp, ok = f.responses[key]
	}
	if !ok {
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
		return
	}
	if status, ok := f.statuses[key]; ok {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, resp)
		return
	}
	if resp == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, resp)
}

func (f *fakeGitHub) last() recordedRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) == 0 {
		f.t.Fatal("no request recorded")
	}
	return f.requests[len(f.requests)-1]
}

// redirectTransport sends every request to the test server, keeping path and query.
type redirectTransport struct{ target *url.URL }

func (r redirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.URL.Scheme = r.target.Scheme
	clone.URL.Host = r.target.Host
	clone.Host = r.target.Host
	return http.DefaultTransport.RoundTrip(clone)
}

func newTestClient(t *testing.T, responses map[string]string) (*REST, *fakeGitHub) {
	t.Helper()
	fake := &fakeGitHub{t: t, responses: responses, headers: http.Header{}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	target, _ := url.Parse(srv.URL)
	c, err := NewREST(Options{Host: "github.com", Token: auth.NewToken("test-token"), Timeout: 5 * time.Second, Transport: redirectTransport{target}})
	if err != nil {
		t.Fatal(err)
	}
	return c, fake
}

func TestNewRESTRequiresHostAndToken(t *testing.T) {
	if _, err := NewREST(Options{Host: "github.com"}); err == nil {
		t.Error("expected an error without a token")
	}
}

func TestViewerRecordsScopesAndRateLimit(t *testing.T) {
	c, fake := newTestClient(t, map[string]string{"GET /user": `{"login":"octocat"}`})
	fake.headers.Set("X-OAuth-Scopes", "repo, read:org,notifications")
	fake.headers.Set("X-RateLimit-Remaining", "4999")
	fake.headers.Set("X-RateLimit-Limit", "5000")

	v, err := c.Viewer(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if v.Login != "octocat" {
		t.Errorf("login = %q", v.Login)
	}
	if got := strings.Join(c.Scopes(), ","); got != "repo,read:org,notifications" {
		t.Errorf("scopes = %q", got)
	}
	if rl := c.RateLimit(); !rl.Known || rl.Remaining != 4999 || rl.Limit != 5000 {
		t.Errorf("rate limit = %+v", rl)
	}
	if req := fake.last(); req.Auth != "token test-token" {
		t.Errorf("authorization header = %q", req.Auth)
	}
}

func TestSearchRateLimitDoesNotOverwriteCore(t *testing.T) {
	h := &headerRecorder{}
	h.record(http.StatusOK, http.Header{"X-Ratelimit-Remaining": {"4000"}, "X-Ratelimit-Limit": {"5000"}})
	h.record(http.StatusOK, http.Header{"X-Ratelimit-Remaining": {"29"}, "X-Ratelimit-Limit": {"30"}, "X-Ratelimit-Resource": {"search"}})
	if rl := h.rateLimit(); rl.Remaining != 4000 {
		t.Errorf("remaining = %d, want the core quota", rl.Remaining)
	}
}

func TestNotifications(t *testing.T) {
	c, fake := newTestClient(t, map[string]string{"GET /notifications": `[
		{"id":"1","reason":"review_requested","unread":true,"updated_at":"2026-12-17T10:00:00Z",
		 "subject":{"title":"Fix panel","url":"https://api.github.com/repos/grafana/grafana/pulls/98231","type":"PullRequest"},
		 "repository":{"full_name":"grafana/grafana"}},
		{"id":"2","reason":"ci_activity","unread":true,"updated_at":"2026-12-17T09:00:00Z",
		 "subject":{"title":"CI failed","url":null,"type":"CheckSuite"},
		 "repository":{"full_name":"sriram/lazygh"}},
		{"id":"3","reason":"mention","subject":{"type":"Issue"},"repository":{"full_name":"broken"}}
	]`})
	got, err := c.Notifications(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d notifications, want 2 (malformed repo skipped)", len(got))
	}
	if !got[0].IsPullRequest() || got[0].Number != 98231 || got[0].Repo.String() != "grafana/grafana" {
		t.Errorf("first = %+v", got[0])
	}
	if got[1].IsPullRequest() || got[1].Number != 0 {
		t.Errorf("second = %+v", got[1])
	}
	if q := fake.last().Query; q != "per_page=100" {
		t.Errorf("query = %q", q)
	}
}

func TestMarkThread(t *testing.T) {
	c, fake := newTestClient(t, map[string]string{"PATCH /notifications/threads/7": "", "DELETE /notifications/threads/7": ""})
	if err := c.MarkThreadRead(context.Background(), "7"); err != nil {
		t.Fatal(err)
	}
	if m := fake.last().Method; m != http.MethodPatch {
		t.Errorf("read used %s", m)
	}
	if err := c.MarkThreadDone(context.Background(), "7"); err != nil {
		t.Fatal(err)
	}
	if m := fake.last().Method; m != http.MethodDelete {
		t.Errorf("done used %s", m)
	}
	if err := c.MarkThreadDone(context.Background(), "missing"); err == nil {
		t.Error("expected an error for a 404")
	}
}

func TestPullRequestsQueries(t *testing.T) {
	c, fake := newTestClient(t, map[string]string{"GET /search/issues": `{"items":[
		{"number":57,"title":"Cache","draft":false,"html_url":"https://github.com/sriram/dv/pull/57",
		 "repository_url":"https://api.github.com/repos/sriram/dv","user":{"login":"dmitri"}}]}`})
	tests := []struct {
		query PRQuery
		want  string
	}{
		{PRReviewRequested, "review-requested:@me"},
		{PRAuthored, "author:@me"},
	}
	for _, tt := range tests {
		got, err := c.PullRequests(context.Background(), tt.query)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 1 || got[0].Repo.String() != "sriram/dv" || got[0].Author != "dmitri" {
			t.Errorf("got %+v", got)
		}
		q, _ := url.ParseQuery(fake.last().Query)
		if !strings.Contains(q.Get("q"), tt.want) || !strings.Contains(q.Get("q"), "is:pr is:open") {
			t.Errorf("q = %q, want it to contain %q", q.Get("q"), tt.want)
		}
	}
}

func TestPullRequestFilesPaginates(t *testing.T) {
	page := make([]map[string]any, pageSize)
	for i := range page {
		page[i] = map[string]any{"filename": "f.go", "status": "modified", "patch": "@@ -1 +1 @@\n-a\n+b"}
	}
	full, _ := json.Marshal(page)
	const files = "GET /repos/o/r/pulls/3/files"
	c, fake := newTestClient(t, map[string]string{
		files + "?per_page=100&page=1": string(full),
		files + "?per_page=100&page=2": `[{"filename":"last.go","status":"added"}]`,
	})

	got, err := c.PullRequestFiles(context.Background(), Repo{"o", "r"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != pageSize+1 || got[pageSize].Filename != "last.go" {
		t.Errorf("got %d files", len(got))
	}
	if n := len(fake.requests); n != 2 {
		t.Errorf("made %d requests, want 2", n)
	}
}

// TestPullRequestFilesPatchBudget covers SEC-FR-17: patches are kept until their total would
// pass the budget, across pages; later files keep names and counts and are marked omitted.
func TestPullRequestFilesPatchBudget(t *testing.T) {
	const patch = "@@ -1 +1 @@\n-a\n+b" // 15 bytes once decoded
	page := make([]map[string]any, pageSize)
	for i := range page {
		page[i] = map[string]any{"filename": fmt.Sprintf("f%d.go", i), "status": "modified", "additions": 1, "deletions": 1, "patch": patch}
	}
	full, _ := json.Marshal(page)
	const files = "GET /repos/o/r/pulls/3/files"
	c, fake := newTestClient(t, map[string]string{
		files + "?per_page=100&page=1": string(full),
		files + "?per_page=100&page=2": `[{"filename":"bin.png","status":"added"},{"filename":"last.go","status":"added","additions":1,"patch":"@@ -0,0 +1 @@\n+x"}]`,
	})
	decoded := len("@@ -1 +1 @@\n-a\n+b")
	c.patchBudget = 99*decoded + decoded/2 // 99 patches fit, the 100th doesn't

	got, err := c.PullRequestFiles(context.Background(), Repo{"o", "r"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != pageSize+2 {
		t.Fatalf("got %d files, want %d", len(got), pageSize+2)
	}
	for i, f := range got[:99] {
		if f.Patch == "" || f.PatchOmitted {
			t.Fatalf("file %d lost its patch within the budget: %+v", i, f)
		}
	}
	wantOmitted := []ChangedFile{
		{Filename: "f99.go", Status: "modified", Additions: 1, Deletions: 1, PatchOmitted: true},
		{Filename: "bin.png", Status: "added"}, // GitHub sent no patch: not lazygh's omission
		{Filename: "last.go", Status: "added", Additions: 1, PatchOmitted: true},
	}
	for i, want := range wantOmitted {
		if got[99+i] != want {
			t.Errorf("file %d = %+v, want %+v", 99+i, got[99+i], want)
		}
	}
	if n := len(fake.requests); n != 2 {
		t.Errorf("made %d requests, want 2", n)
	}
}

func TestNewRESTUsesTheDefaultPatchBudget(t *testing.T) {
	c, _ := newTestClient(t, nil)
	if c.patchBudget != MaxPatchBytes {
		t.Errorf("patch budget = %d, want %d", c.patchBudget, MaxPatchBytes)
	}
}

// TestPullRequestFilesKeepsPatchBytes covers SEC-FR-15: escaped control bytes in a patch and
// a file name reach the caller as the bytes GitHub sent, not as go-gh's caret notation, so the
// diff shows exactly what the pull request changes and comment anchors match the file name.
func TestPullRequestFilesKeepsPatchBytes(t *testing.T) {
	const files = "GET /repos/o/r/pulls/3/files"
	c, fake := newTestClient(t, map[string]string{
		files: `[{"filename":"a\u001b[31m.go","status":"modified","additions":1,"deletions":1,` +
			`"patch":"@@ -1 +1 @@\n-x := \"\u001b]0;t\u0007\"\n+y := \"\u009b2J\\u001b\""}]`,
	})

	got, err := c.PullRequestFiles(context.Background(), Repo{"o", "r"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	want := ChangedFile{
		Filename: "a\x1b[31m.go", Status: "modified", Additions: 1, Deletions: 1,
		Patch: "@@ -1 +1 @@\n-x := \"\x1b]0;t\a\"\n+y := \"\u009b2J\\u001b\"",
	}
	if len(got) != 1 || got[0] != want {
		t.Errorf("files = %#v, want %#v", got, []ChangedFile{want})
	}
	if r := fake.last(); r.Method != http.MethodGet || r.Path != "/repos/o/r/pulls/3/files" || r.Query != "per_page=100&page=1" {
		t.Errorf("request = %+v", r)
	}
}

// TestOtherAnswersStaySanitized checks that SEC-FR-15 is scoped to changed files: every other
// JSON answer still goes through go-gh's sanitizer, and a refused files request still carries
// GitHub's message.
func TestOtherAnswersStaySanitized(t *testing.T) {
	c, _ := newTestClient(t, map[string]string{"GET /user": `{"login":"a\u001b]0;t\u0007b"}`})
	v, err := c.Viewer(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(v.Login, "\x1b\a") {
		t.Errorf("login = %q, want go-gh to have sanitized it", v.Login)
	}

	const missing = "GET /repos/o/r/pulls/404/files"
	c, fake := newTestClient(t, map[string]string{missing: `{"message":"Not \u001bFound"}`})
	fake.statuses = map[string]int{missing: http.StatusNotFound}
	fake.headers.Set("Content-Type", "application/json")
	_, err = c.PullRequestFiles(context.Background(), Repo{"o", "r"}, 404)
	var httpErr *api.HTTPError
	if !errors.As(err, &httpErr) || httpErr.Message != "Not ^[Found" {
		t.Errorf("err = %v, want GitHub's message, sanitized by go-gh", err)
	}
}

func TestSubmitReviewSendsOneRequest(t *testing.T) {
	c, fake := newTestClient(t, map[string]string{"POST /repos/o/r/pulls/9/reviews": `{"id":1}`})
	review := ReviewSubmission{
		CommitID: "abc", Event: EventRequestChanges, Body: "Please fix",
		Comments: []ReviewComment{
			{Path: "a.go", Line: 4, Side: SideRight, Body: "nit"},
			{Path: "a.go", StartLine: 2, StartSide: SideLeft, Line: 6, Side: SideRight, Body: "range"},
		},
	}
	if err := c.SubmitReview(context.Background(), Repo{"o", "r"}, 9, review); err != nil {
		t.Fatal(err)
	}
	var sent map[string]any
	if err := json.Unmarshal([]byte(fake.last().Body), &sent); err != nil {
		t.Fatal(err)
	}
	if sent["event"] != "REQUEST_CHANGES" || sent["commit_id"] != "abc" {
		t.Errorf("sent %v", sent)
	}
	if got := fake.last(); got.Method != http.MethodPost || got.Path != "/repos/o/r/pulls/9/reviews" {
		t.Errorf("request = %s %s", got.Method, got.Path)
	}
	comments, _ := sent["comments"].([]any)
	if len(comments) != 2 {
		t.Fatalf("comments = %v", sent["comments"])
	}
	single, _ := comments[0].(map[string]any)
	_, hasStart := single["start_line"]
	_, hasStartSide := single["start_side"]
	if single["side"] != "RIGHT" || single["line"] != float64(4) || hasStart || hasStartSide {
		t.Errorf("single-line comment = %v, want line and side only", single)
	}
	multi, _ := comments[1].(map[string]any)
	if multi["start_line"] != float64(2) || multi["start_side"] != "LEFT" || multi["line"] != float64(6) || multi["side"] != "RIGHT" {
		t.Errorf("multi-line comment = %v", multi)
	}
}

func TestPathSegmentsAreEscaped(t *testing.T) {
	if got := pullPath(Repo{"o", "r?x=1"}, 1); got != "repos/o/r%3Fx=1/pulls/1" {
		t.Errorf("pullPath = %q", got)
	}
}

func TestHelpers(t *testing.T) {
	if trailingNumber("https://api.github.com/repos/o/r/pulls/42") != 42 || trailingNumber("") != 0 || trailingNumber("x/-1") != 0 {
		t.Error("trailingNumber")
	}
	if _, err := repoFromAPIURL("https://example.com/nothing"); err == nil {
		t.Error("repoFromAPIURL accepted a URL without /repos/")
	}
}

func TestParseRepo(t *testing.T) {
	tests := []struct {
		in   string
		want Repo
		ok   bool
	}{
		{"cli/go-gh", Repo{"cli", "go-gh"}, true},
		{"o.k/r_e.p-o", Repo{"o.k", "r_e.p-o"}, true},
		{"a/b/c", Repo{}, false},
		{"a/", Repo{}, false},
		{"/b", Repo{}, false},
		{"ab", Repo{}, false},
		{"o/..", Repo{}, false},
		{"../r", Repo{}, false},
		{"o/r?x=1", Repo{}, false},
		{"o/r#1", Repo{}, false},
		{"o/r b", Repo{}, false},
		{"o/r\x1b[31m", Repo{}, false},
		{"o/" + strings.Repeat("r", maxRepoPartLen+1), Repo{}, false},
	}
	for _, tt := range tests {
		got, err := ParseRepo(tt.in)
		if (err == nil) != tt.ok || got != tt.want {
			t.Errorf("ParseRepo(%q) = %v, %v; want %v, ok=%v", tt.in, got, err, tt.want, tt.ok)
		}
	}
}

func TestWorkflowRuns(t *testing.T) {
	runs := `{"total_count":2,"workflow_runs":[
		{"id":9000000001,"name":"CI","display_title":"Fix parser","head_branch":"mvp","head_sha":"abc123",
		 "event":"pull_request","status":"completed","conclusion":"failure","run_number":42,"run_attempt":2,
		 "created_at":"2026-12-18T10:00:00Z","updated_at":"2026-12-18T10:05:00Z","actor":{"login":"octocat"},
		 "html_url":"https://evil.example/ignored"},
		{"id":7,"name":"CodeQL","head_branch":"mvp","head_sha":"abc123","event":"push","status":"in_progress","conclusion":null}
	]}`
	tests := []struct {
		name      string
		filter    RunFilter
		wantQuery url.Values
	}{
		{"repository", RunFilter{}, url.Values{"per_page": {"100"}}},
		{"head commit", RunFilter{HeadSHA: "abc123"}, url.Values{"per_page": {"100"}, "head_sha": {"abc123"}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, fake := newTestClient(t, map[string]string{"GET /repos/o/r/actions/runs": runs})
			got, err := c.WorkflowRuns(context.Background(), Repo{"o", "r"}, tt.filter)
			if err != nil {
				t.Fatal(err)
			}
			req := fake.last()
			query, _ := url.ParseQuery(req.Query)
			if req.Method != http.MethodGet || req.Path != "/repos/o/r/actions/runs" || query.Encode() != tt.wantQuery.Encode() {
				t.Errorf("request = %s %s?%s", req.Method, req.Path, req.Query)
			}
			want := WorkflowRun{
				ID: 9000000001, Repo: Repo{"o", "r"}, Workflow: "CI", Title: "Fix parser", Branch: "mvp",
				Event: "pull_request", Status: RunCompleted, Conclusion: ConclusionFailure, HeadSHA: "abc123",
				Number: 42, Attempt: 2, Actor: "octocat",
				CreatedAt: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC), UpdatedAt: time.Date(2026, 12, 18, 10, 5, 0, 0, time.UTC),
			}
			if len(got) != 2 || got[0] != want {
				t.Fatalf("runs = %+v", got)
			}
			if got[1].Status != RunInProgress || got[1].Conclusion != "" {
				t.Errorf("in-progress run = %+v", got[1])
			}
		})
	}
}

func TestWorkflowRunsWrapsErrors(t *testing.T) {
	c, _ := newTestClient(t, map[string]string{})
	_, err := c.WorkflowRuns(context.Background(), Repo{"o", "r"}, RunFilter{})
	if err == nil || !strings.Contains(err.Error(), "list workflow runs of o/r") {
		t.Errorf("err = %v", err)
	}
}

func TestSubjectNumber(t *testing.T) {
	tests := []struct {
		typ, url string
		want     int
	}{
		{"PullRequest", "https://api.github.com/repos/o/r/pulls/42", 42},
		{"Issue", "https://api.github.com/repos/o/r/issues/7", 7},
		{"Discussion", "https://api.github.com/repos/o/r/discussions/9", 9},
		{"Discussion", "", 0},
		{"Release", "https://api.github.com/repos/o/r/releases/123456", 0}, // an ID, not a number
		{"Commit", "https://api.github.com/repos/o/r/commits/1234567", 0},
		{"CheckSuite", "", 0},
	}
	for _, tt := range tests {
		if got := subjectNumber(tt.typ, tt.url); got != tt.want {
			t.Errorf("subjectNumber(%q, %q) = %d, want %d", tt.typ, tt.url, got, tt.want)
		}
	}
}

// go-gh writes request logs, headers included, to stderr when GH_DEBUG is set. Under the TUI
// that would print the Authorization header, so the client must ignore it (SEC-FR-07).
func TestGHDebugDoesNotLogRequests(t *testing.T) {
	t.Setenv("GH_DEBUG", "api")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stderr := os.Stderr
	os.Stderr = w
	t.Cleanup(func() { os.Stderr = stderr })

	c, _ := newTestClient(t, map[string]string{"GET /user": `{"login":"octocat"}`})
	_, callErr := c.Viewer(context.Background())
	os.Stderr = stderr
	_ = w.Close()
	logged, _ := io.ReadAll(r)
	if callErr != nil {
		t.Fatal(callErr)
	}
	if len(logged) > 0 {
		t.Errorf("client wrote %d bytes to stderr with GH_DEBUG set: %q", len(logged), redactForTest(string(logged)))
	}
}

func redactForTest(s string) string {
	return strings.ReplaceAll(s, "test-token", "<token>")
}
