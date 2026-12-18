package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/yesoreyeram/lazygh/internal/auth"
)

// recordedRequest is what the fake GitHub server saw.
type recordedRequest struct {
	Method, Path, Query, Auth, Body string
}

// fakeGitHub serves canned responses by "METHOD path" and records requests.
type fakeGitHub struct {
	t         *testing.T
	responses map[string]string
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
	resp, ok := f.responses[r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery]
	if !ok {
		resp, ok = f.responses[r.Method+" "+r.URL.Path]
	}
	if !ok {
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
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
	h.record(http.Header{"X-Ratelimit-Remaining": {"4000"}, "X-Ratelimit-Limit": {"5000"}})
	h.record(http.Header{"X-Ratelimit-Remaining": {"29"}, "X-Ratelimit-Limit": {"30"}, "X-Ratelimit-Resource": {"search"}})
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

func TestSubmitReviewSendsOneRequest(t *testing.T) {
	c, fake := newTestClient(t, map[string]string{"POST /repos/o/r/pulls/9/reviews": `{"id":1}`})
	review := ReviewSubmission{
		CommitID: "abc", Event: EventRequestChanges, Body: "Please fix",
		Comments: []ReviewComment{{Path: "a.go", Line: 4, Side: SideRight, Body: "nit"}},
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
	comments, _ := sent["comments"].([]any)
	first, _ := comments[0].(map[string]any)
	if len(comments) != 1 || first["side"] != "RIGHT" || first["line"] != float64(4) {
		t.Errorf("comments = %v", sent["comments"])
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
	if _, err := ParseRepo("a/b/c"); err == nil {
		t.Error("ParseRepo accepted a/b/c")
	}
}
