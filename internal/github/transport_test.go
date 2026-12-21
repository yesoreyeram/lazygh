package github

import (
	"context"
	"errors"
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

// originServer answers GET /user with a redirect to location and records every request,
// including those that redirects lead to, with the Authorization header it received.
type originServer struct {
	location string

	mu   sync.Mutex
	seen []recordedRequest
}

func (s *originServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.seen = append(s.seen, recordedRequest{Method: r.Method, Path: r.Host + r.URL.Path, Auth: r.Header.Get("Authorization")})
	s.mu.Unlock()
	if r.URL.Path == "/user" {
		http.Redirect(w, r, s.location, http.StatusMovedPermanently)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"login":"octocat"}`)
}

func (s *originServer) requests() []recordedRequest {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]recordedRequest(nil), s.seen...)
}

// schemeTransport records the scheme of every request and sends it to the test server, so a
// downgrade from https to http is visible although the test server speaks only http.
type schemeTransport struct {
	hosts hostTransport

	mu      sync.Mutex
	schemes []string
}

func (s *schemeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	s.mu.Lock()
	s.schemes = append(s.schemes, req.URL.Scheme+"://"+req.URL.Host)
	s.mu.Unlock()
	return s.hosts.RoundTrip(req)
}

func TestAPIRedirectsStayOnOrigin(t *testing.T) {
	tests := []struct {
		name     string
		location string
		wantErr  bool
		wantSeen []string
	}{
		{"same origin is followed", "https://api.github.com/user/1",
			false, []string{"https://api.github.com", "https://api.github.com"}},
		{"relative location is followed", "/user/1",
			false, []string{"https://api.github.com", "https://api.github.com"}},
		{"https to http is refused", "http://api.github.com/user/1",
			true, []string{"https://api.github.com"}},
		{"subdomain is refused", "https://evil.api.github.com/user/1",
			true, []string{"https://api.github.com"}},
		{"other port is refused", "https://api.github.com:8443/user/1",
			true, []string{"https://api.github.com"}},
		{"other host is refused", "https://attacker.example/user/1",
			true, []string{"https://api.github.com"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			origin := &originServer{location: tt.location}
			srv := httptest.NewServer(origin)
			t.Cleanup(srv.Close)
			target, _ := url.Parse(srv.URL)
			transport := &schemeTransport{hosts: hostTransport{
				"api.github.com": target, "evil.api.github.com": target, "attacker.example": target,
			}}
			c, err := NewREST(Options{Host: "github.com", Token: auth.NewToken("test-token"), Timeout: 5 * time.Second, Transport: transport})
			if err != nil {
				t.Fatal(err)
			}
			v, err := c.Viewer(context.Background())
			if tt.wantErr {
				if !errors.Is(err, errRedirectLeavesOrigin) {
					t.Fatalf("Viewer error = %v, want errRedirectLeavesOrigin", err)
				}
			} else if err != nil || v.Login != "octocat" {
				t.Fatalf("Viewer = %+v, %v; want octocat", v, err)
			}
			transport.mu.Lock()
			got := strings.Join(transport.schemes, " ")
			transport.mu.Unlock()
			if want := strings.Join(tt.wantSeen, " "); got != want {
				t.Errorf("requests sent to %q, want %q", got, want)
			}
			if n := len(origin.requests()); n != len(tt.wantSeen) {
				t.Errorf("server saw %d requests, want %d", n, len(tt.wantSeen))
			}
		})
	}
}

func TestSameOriginRedirectsLimitsChain(t *testing.T) {
	origin, _ := http.NewRequest(http.MethodGet, "https://api.github.com/a", http.NoBody)
	next, _ := http.NewRequest(http.MethodGet, "https://api.github.com/b", http.NoBody)
	via := []*http.Request{origin}
	for range maxAPIRedirects - 1 {
		via = append(via, next)
	}
	if err := sameOriginRedirects(next, via); err != nil {
		t.Fatalf("redirect %d: %v", len(via), err)
	}
	via = append(via, next)
	if err := sameOriginRedirects(next, via); !errors.Is(err, errTooManyRedirects) {
		t.Fatalf("redirect %d: %v, want errTooManyRedirects", len(via), err)
	}
}

// bodyTransport answers every request with body and the given Content-Length.
type bodyTransport struct {
	body          func() io.Reader
	contentLength int64
	closed        *bool
}

func (b bodyTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode:    http.StatusOK,
		Header:        http.Header{"Content-Type": {"application/json"}},
		ContentLength: b.contentLength,
		Body:          closeRecorder{Reader: b.body(), closed: b.closed},
	}, nil
}

type closeRecorder struct {
	io.Reader
	closed *bool
}

func (c closeRecorder) Close() error {
	if c.closed != nil {
		*c.closed = true
	}
	return nil
}

func TestLimitedBodies(t *testing.T) {
	const limit = 16
	tests := []struct {
		name          string
		body          string
		contentLength int64
		wantErr       bool
	}{
		{"under the limit", "0123456789", 10, false},
		{"exactly the limit", "0123456789abcdef", 16, false},
		{"declared over the limit", "x", 17, true},
		{"undeclared over the limit", "0123456789abcdefg", -1, true},
		{"understated length", "0123456789abcdefghij", 4, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			closed := false
			rt := limitedBodies{
				base:  bodyTransport{body: func() io.Reader { return strings.NewReader(tt.body) }, contentLength: tt.contentLength, closed: &closed},
				limit: limit,
			}
			req, _ := http.NewRequest(http.MethodGet, "https://api.github.com/x", http.NoBody)
			resp, err := rt.RoundTrip(req)
			var got []byte
			if err == nil {
				got, err = io.ReadAll(resp.Body)
				_ = resp.Body.Close()
			}
			if tt.wantErr {
				if !errors.Is(err, ErrResponseTooLarge) {
					t.Fatalf("err = %v, want ErrResponseTooLarge", err)
				}
				if len(got) > limit {
					t.Errorf("read %d bytes past a limit of %d", len(got), limit)
				}
			} else if err != nil || string(got) != tt.body {
				t.Fatalf("body = %q, %v; want %q", got, err, tt.body)
			}
			if !closed {
				t.Error("body was not closed")
			}
		})
	}
}

func TestOversizedAPIResponseFails(t *testing.T) {
	tests := []struct {
		name          string
		contentLength int64
	}{
		{"declared", MaxResponseBytes + 1},
		{"streamed", -1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := func() io.Reader {
				prefix := strings.NewReader(`[{"filename":"a","patch":"`)
				return io.MultiReader(prefix, io.LimitReader(repeatReader('a'), MaxResponseBytes+1))
			}
			c, err := NewREST(Options{
				// No client timeout: the stream is finite, and slow CI runners can take longer
				// than a short timeout to push 32 MiB through go-gh's sanitizer under -race,
				// which would replace ErrResponseTooLarge with a timeout error.
				Host: "github.com", Token: auth.NewToken("test-token"),
				Transport: bodyTransport{body: body, contentLength: tt.contentLength},
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = c.PullRequestFiles(context.Background(), Repo{Owner: "o", Name: "r"}, 1)
			if !errors.Is(err, ErrResponseTooLarge) {
				t.Fatalf("PullRequestFiles error = %v, want ErrResponseTooLarge", err)
			}
		})
	}
}

// repeatReader is an endless stream of one byte.
type repeatReader byte

func (r repeatReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = byte(r)
	}
	return len(p), nil
}

// TestVerbatimJSON covers SEC-FR-15: only the successful JSON answer to a marked request is
// relabelled so go-gh's sanitizer passes it through; errors and unmarked requests are untouched.
func TestVerbatimJSON(t *testing.T) {
	tests := []struct {
		name        string
		marked      bool
		status      int
		contentType string
		want        string
	}{
		{"marked json", true, http.StatusOK, "application/json; charset=utf-8", verbatimContentType},
		{"marked vendor json", true, http.StatusOK, "application/vnd.github+json", verbatimContentType},
		{"marked text json", true, http.StatusOK, "text/json", verbatimContentType},
		{"marked created", true, http.StatusCreated, "application/json", verbatimContentType},
		{"marked error keeps type", true, http.StatusNotFound, "application/json", "application/json"},
		{"marked non-json", true, http.StatusOK, "text/plain", "text/plain"},
		{"marked unparsable", true, http.StatusOK, "application/json;;", "application/json;;"},
		{"unmarked json", false, http.StatusOK, "application/json", "application/json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			base := roundTripFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: tt.status,
					Header:     http.Header{"Content-Type": {tt.contentType}},
					Body:       io.NopCloser(strings.NewReader("{}")),
				}, nil
			})
			ctx := context.Background()
			if tt.marked {
				ctx = withVerbatimJSON(ctx)
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/x", nil)
			if err != nil {
				t.Fatal(err)
			}
			resp, err := verbatimJSON{base: base}.RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			if got := resp.Header.Get("Content-Type"); got != tt.want {
				t.Errorf("Content-Type = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestVerbatimJSONPassesErrors(t *testing.T) {
	failure := errors.New("dial failed")
	base := roundTripFunc(func(*http.Request) (*http.Response, error) { return nil, failure })
	req, _ := http.NewRequestWithContext(withVerbatimJSON(context.Background()), http.MethodGet, "https://api.github.com/x", nil)
	resp, err := verbatimJSON{base: base}.RoundTrip(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, failure) {
		t.Errorf("err = %v, want %v", err, failure)
	}
}

// roundTripFunc adapts a function to http.RoundTripper.
type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestTooLargeNamesTheLimit(t *testing.T) {
	tests := []struct {
		limit int64
		want  string
	}{
		{MaxResponseBytes, "response too large: over 32 MiB"},
		{MaxLogErrorBytes, "response too large: over 1 MiB"},
		{16, "response too large: over 16 bytes"},
	}
	for _, tt := range tests {
		err := tooLarge(tt.limit)
		if err.Error() != tt.want || !errors.Is(err, ErrResponseTooLarge) {
			t.Errorf("tooLarge(%d) = %q, want %q wrapping ErrResponseTooLarge", tt.limit, err, tt.want)
		}
	}
}
