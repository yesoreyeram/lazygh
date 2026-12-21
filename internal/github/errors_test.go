package github

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/yesoreyeram/lazygh/internal/auth"
)

// refusingServer answers every request with status and the given scope headers.
func refusingServer(t *testing.T, status int, granted, accepted *string) *REST {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if granted != nil {
			w.Header().Set("X-OAuth-Scopes", *granted)
		}
		if accepted != nil {
			w.Header().Set("X-Accepted-OAuth-Scopes", *accepted)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"message":"refused"}`))
	}))
	t.Cleanup(srv.Close)
	target, _ := url.Parse(srv.URL)
	c, err := NewREST(Options{Host: "github.com", Token: auth.NewToken("test-token"), Timeout: 5 * time.Second, Transport: redirectTransport{target}})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func ptr(s string) *string { return &s }

func TestRequestsRefusedForMissingScopeReturnScopeError(t *testing.T) {
	tests := []struct {
		name     string
		status   int
		granted  *string
		accepted *string
		want     []string // nil: not a ScopeError
	}{
		{name: "403 without any accepted scope", status: 403, granted: ptr("gist"), accepted: ptr("notifications, repo"), want: []string{"notifications", "repo"}},
		{name: "404 on a private repo without repo", status: 404, granted: ptr("read:org"), accepted: ptr("repo"), want: []string{"repo"}},
		{name: "empty granted list is still classic", status: 403, granted: ptr(""), accepted: ptr("notifications"), want: []string{"notifications"}},
		{name: "granted a broader scope", status: 404, granted: ptr("repo"), accepted: ptr("public_repo"), want: nil},
		{name: "granted an accepted scope", status: 403, granted: ptr("repo, notifications"), accepted: ptr("notifications"), want: nil},
		{name: "fine-grained token reports no scopes", status: 403, granted: nil, accepted: ptr("notifications"), want: nil},
		{name: "endpoint accepts no scopes", status: 404, granted: ptr("repo"), accepted: ptr(""), want: nil},
		{name: "other statuses are not scope errors", status: 422, granted: ptr("gist"), accepted: ptr("repo"), want: nil},
		{name: "malformed scope names are dropped", status: 403, granted: ptr("gist"), accepted: ptr("repo, <b>x</b>, Bad Scope, a:b:c"), want: []string{"repo"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := refusingServer(t, tt.status, tt.granted, tt.accepted)
			_, err := c.Notifications(context.Background())
			if err == nil {
				t.Fatal("expected an error")
			}
			var scopeErr *ScopeError
			if !errors.As(err, &scopeErr) {
				if tt.want != nil {
					t.Fatalf("got %v, want a ScopeError for %v", err, tt.want)
				}
				return
			}
			if tt.want == nil {
				t.Fatalf("got ScopeError %v, want a plain error", scopeErr)
			}
			if strings.Join(scopeErr.Needed, ",") != strings.Join(tt.want, ",") {
				t.Errorf("Needed = %v, want %v", scopeErr.Needed, tt.want)
			}
			var httpErr *api.HTTPError
			if !errors.As(err, &httpErr) || httpErr.StatusCode != tt.status {
				t.Errorf("ScopeError should wrap the HTTP error, got %v", err)
			}
		})
	}
}

func TestEveryMethodClassifiesScopeErrors(t *testing.T) {
	c := refusingServer(t, http.StatusNotFound, ptr("read:org"), ptr("repo"))
	ctx := context.Background()
	repo := Repo{Owner: "o", Name: "r"}
	calls := map[string]func() error{
		"Viewer":           func() error { _, err := c.Viewer(ctx); return err },
		"MarkThreadRead":   func() error { return c.MarkThreadRead(ctx, "1") },
		"MarkThreadDone":   func() error { return c.MarkThreadDone(ctx, "1") },
		"PullRequests":     func() error { _, err := c.PullRequests(ctx, PRReviewRequested); return err },
		"PullRequest":      func() error { _, err := c.PullRequest(ctx, repo, 1); return err },
		"PullRequestFiles": func() error { _, err := c.PullRequestFiles(ctx, repo, 1); return err },
		"SubmitReview":     func() error { return c.SubmitReview(ctx, repo, 1, ReviewSubmission{Event: EventComment}) },
		"WorkflowRuns":     func() error { _, err := c.WorkflowRuns(ctx, repo, RunFilter{}); return err },
	}
	for name, call := range calls {
		var scopeErr *ScopeError
		if err := call(); !errors.As(err, &scopeErr) {
			t.Errorf("%s: got %v, want a ScopeError", name, err)
		}
	}
}

func TestScopeErrorMessage(t *testing.T) {
	err := &ScopeError{Needed: []string{"notifications", "repo"}, Err: errors.New("HTTP 403")}
	want := "token lacks the notifications or repo scope; run gh auth refresh -s notifications"
	if err.Error() != want {
		t.Errorf("Error() = %q, want %q", err.Error(), want)
	}
	if !errors.Is(err, err.Err) {
		t.Error("ScopeError should unwrap to its cause")
	}
}

func TestAcceptedScopesIsBounded(t *testing.T) {
	header := strings.Repeat("repo, ", 50)
	if got := len(acceptedScopes(header)); got != maxAcceptedScopes {
		t.Errorf("kept %d scopes, want at most %d", got, maxAcceptedScopes)
	}
}

func FuzzAcceptedScopes(f *testing.F) {
	for _, seed := range []string{"repo", "notifications, repo", "", " , ,", "read:org,admin:org", "a:b:c, <x>", strings.Repeat("repo,", 20)} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, header string) {
		got := acceptedScopes(header)
		if len(got) > maxAcceptedScopes {
			t.Fatalf("kept %d scopes", len(got))
		}
		for _, s := range got {
			if !scopeName.MatchString(s) {
				t.Fatalf("kept malformed scope %q", s)
			}
		}
	})
}
