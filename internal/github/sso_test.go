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

	"github.com/yesoreyeram/lazygh/internal/auth"
)

// headerServer answers every request with status, body and the given headers, and records the
// requests it saw.
func headerServer(t *testing.T, status int, header http.Header, body string) (*REST, *[]string) {
	t.Helper()
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.URL.Path)
		for k, v := range header {
			w.Header()[k] = v
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	target, _ := url.Parse(srv.URL)
	c, err := NewREST(Options{Host: "github.com", Token: auth.NewToken("test-token"), Timeout: 5 * time.Second, Transport: redirectTransport{target}})
	if err != nil {
		t.Fatal(err)
	}
	return c, &seen
}

func TestTokenKindFromResponseHeaders(t *testing.T) {
	tests := []struct {
		name   string
		status int
		header http.Header
		want   TokenKind
	}{
		{name: "classic token with scopes", status: 200, header: http.Header{"X-Oauth-Scopes": {"repo, read:org"}}, want: TokenKindClassic},
		{name: "classic token without scopes", status: 200, header: http.Header{"X-Oauth-Scopes": {""}}, want: TokenKindClassic},
		{name: "fine-grained or app token", status: 200, header: http.Header{}, want: TokenKindScopeless},
		{name: "error responses say nothing", status: 502, header: http.Header{}, want: TokenKindUnknown},
		{name: "refusals say nothing", status: 401, header: http.Header{}, want: TokenKindUnknown},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := headerServer(t, tt.status, tt.header, `{"login":"octo"}`)
			if c.TokenKind() != TokenKindUnknown {
				t.Fatalf("TokenKind before any response = %v", c.TokenKind())
			}
			_, _ = c.Viewer(context.Background())
			if got := c.TokenKind(); got != tt.want {
				t.Errorf("TokenKind = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSSOEnforcementReturnsSSOError(t *testing.T) {
	const valid = "https://github.com/orgs/octo-org/sso?authorization_request=A1b2_C3-d"
	tests := []struct {
		name     string
		status   int
		sso      string
		wantSSO  bool
		wantLink string
	}{
		{name: "link to the org's SSO page", status: 403, sso: "required; url=" + valid, wantSSO: true, wantLink: valid},
		{name: "link without a request id", status: 403, sso: "required; url=https://github.com/orgs/octo/sso", wantSSO: true, wantLink: "https://github.com/orgs/octo/sso"},
		{name: "host compared case-insensitively", status: 403, sso: "required; url=https://GitHub.com/orgs/octo/sso", wantSSO: true, wantLink: "https://github.com/orgs/octo/sso"},
		{name: "no url", status: 403, sso: "required", wantSSO: true},
		{name: "another host", status: 403, sso: "required; url=https://github.com.evil.example/orgs/octo/sso", wantSSO: true},
		{name: "userinfo", status: 403, sso: "required; url=https://github.com@evil.example/orgs/octo/sso", wantSSO: true},
		{name: "plain http", status: 403, sso: "required; url=http://github.com/orgs/octo/sso", wantSSO: true},
		{name: "another path", status: 403, sso: "required; url=https://github.com/login/oauth/authorize", wantSSO: true},
		{name: "path traversal", status: 403, sso: "required; url=https://github.com/orgs/../sso", wantSSO: true},
		{name: "extra parameter", status: 403, sso: "required; url=https://github.com/orgs/octo/sso?authorization_request=a&return_to=https://evil.example", wantSSO: true},
		{name: "escape in request id", status: 403, sso: "required; url=https://github.com/orgs/octo/sso?authorization_request=%1B%5D8", wantSSO: true},
		{name: "fragment", status: 403, sso: "required; url=https://github.com/orgs/octo/sso#x", wantSSO: true},
		{name: "partial results are not a refusal", status: 403, sso: "partial-results; organizations=1,2", wantSSO: false},
		{name: "only 403s are SSO refusals", status: 404, sso: "required; url=" + valid, wantSSO: false},
		{name: "no header", status: 403, sso: "", wantSSO: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			header := http.Header{"X-Oauth-Scopes": {"repo"}}
			if tt.sso != "" {
				header.Set("X-GitHub-SSO", tt.sso)
			}
			c, _ := headerServer(t, tt.status, header, `{"message":"refused"}`)
			_, err := c.PullRequest(context.Background(), Repo{Owner: "octo-org", Name: "app"}, 1)
			var ssoErr *SSOError
			if got := errors.As(err, &ssoErr); got != tt.wantSSO {
				t.Fatalf("SSOError = %v, want %v (err %v)", got, tt.wantSSO, err)
			}
			if !tt.wantSSO {
				return
			}
			if ssoErr.URL != tt.wantLink {
				t.Errorf("URL = %q, want %q", ssoErr.URL, tt.wantLink)
			}
			if tt.wantLink == "" && strings.Contains(ssoErr.Error(), "http") {
				t.Errorf("a refused link reached the message: %q", ssoErr.Error())
			}
			if strings.Contains(err.Error(), "test-token") {
				t.Error("the token reached the error")
			}
		})
	}
}

func TestSSOLinkIsNeverRequested(t *testing.T) {
	c, seen := headerServer(t, 403, http.Header{"X-Github-Sso": {"required; url=https://github.com/orgs/octo/sso"}}, `{}`)
	_, _ = c.PullRequestFiles(context.Background(), Repo{Owner: "octo", Name: "app"}, 7)
	if len(*seen) != 1 || (*seen)[0] != "/repos/octo/app/pulls/7/files" {
		t.Fatalf("requests = %v, want only the files request", *seen)
	}
}

func TestSSOLinkMustBeOnTheConfiguredEnterpriseHost(t *testing.T) {
	tests := []struct {
		host, link, want string
	}{
		{host: "ghe.example.com", link: "https://ghe.example.com/orgs/octo/sso?authorization_request=x", want: "https://ghe.example.com/orgs/octo/sso?authorization_request=x"},
		{host: "ghe.example.com:8443", link: "https://ghe.example.com:8443/orgs/octo/sso", want: "https://ghe.example.com:8443/orgs/octo/sso"},
		{host: "ghe.example.com", link: "https://github.com/orgs/octo/sso", want: ""},
		{host: "ghe.example.com", link: "https://ghe.example.com:444/orgs/octo/sso", want: ""},
		{host: "", link: "https://github.com/orgs/octo/sso", want: ""},
	}
	for _, tt := range tests {
		link, required := parseSSOHeader("required; url="+tt.link, tt.host)
		if !required || link != tt.want {
			t.Errorf("parseSSOHeader(%q, %q) = %q, %v; want %q, true", tt.link, tt.host, link, required, tt.want)
		}
	}
	if _, required := parseSSOHeader("required; url="+strings.Repeat("a", maxSSOHeaderLen), "github.com"); required {
		t.Error("an oversized header was parsed")
	}
}

func TestNotificationsWithScopelessTokenReturnClassicTokenError(t *testing.T) {
	tests := []struct {
		name        string
		header      http.Header
		wantClassic bool
	}{
		{name: "no scopes header", header: http.Header{}, wantClassic: true},
		{name: "classic token refused for another reason", header: http.Header{"X-Oauth-Scopes": {"repo"}}, wantClassic: false},
		{name: "SSO refusal stays an SSO refusal", header: http.Header{"X-Github-Sso": {"required"}}, wantClassic: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := headerServer(t, 403, tt.header, `{"message":"Resource not accessible by personal access token"}`)
			calls := map[string]func() error{
				"Notifications":  func() error { _, err := c.Notifications(context.Background()); return err },
				"MarkThreadRead": func() error { return c.MarkThreadRead(context.Background(), "1") },
				"MarkThreadDone": func() error { return c.MarkThreadDone(context.Background(), "1") },
			}
			for name, call := range calls {
				var classicErr *ClassicTokenError
				if got := errors.As(call(), &classicErr); got != tt.wantClassic {
					t.Errorf("%s: ClassicTokenError = %v, want %v", name, got, tt.wantClassic)
				}
			}
		})
	}
}

func TestScopelessRefusalOutsideNotificationsIsAPermissionError(t *testing.T) {
	c, _ := headerServer(t, 403, http.Header{}, `{"message":"Resource not accessible by personal access token"}`)
	_, err := c.PullRequest(context.Background(), Repo{Owner: "o", Name: "r"}, 1)
	var classicErr *ClassicTokenError
	if err == nil || errors.As(err, &classicErr) {
		t.Fatalf("err = %v, want a plain permission error", err)
	}
}

// FuzzParseSSOHeader checks that any link parseSSOHeader keeps is an https link to an org's SSO
// page on the configured host, free of characters that could escape a terminal or a URL.
func FuzzParseSSOHeader(f *testing.F) {
	for _, seed := range []string{
		"required; url=https://github.com/orgs/octo/sso?authorization_request=AbC",
		"required; url=https://github.com@evil/orgs/o/sso",
		"required; url=https://github.com/orgs/o/sso?authorization_request=a%0Ab",
		"partial-results; organizations=1",
		"required;url=https://github.com/orgs/o/sso\x1b]8;;",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, value string) {
		link, _ := parseSSOHeader(value, "github.com")
		if link == "" {
			return
		}
		if !strings.HasPrefix(link, "https://github.com/orgs/") || strings.ContainsAny(link, "@#\\%\x1b\x07\n\r ") {
			t.Fatalf("unsafe link %q from %q", link, value)
		}
		if again, _ := parseSSOHeader("required; url="+link, "github.com"); again != link {
			t.Fatalf("link %q does not round-trip: %q", link, again)
		}
	})
}
