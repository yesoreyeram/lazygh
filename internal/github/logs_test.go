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

// hostTransport sends each request to the test server registered for its host, keeping path
// and query, so redirects between hosts can be tested.
type hostTransport map[string]*url.URL

func (h hostTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	target, ok := h[req.URL.Hostname()]
	if !ok {
		return nil, errors.New("unexpected host " + req.URL.Hostname())
	}
	return redirectTransport{target}.RoundTrip(req)
}

// storage is a fake log storage host that records the Authorization header it receives and
// answers with body, or with a redirect to redirect when that is set.
type storage struct {
	mu       sync.Mutex
	auths    []string
	body     string
	redirect string
}

func (s *storage) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.auths = append(s.auths, r.Header.Get("Authorization"))
	s.mu.Unlock()
	if s.redirect != "" {
		http.Redirect(w, r, s.redirect, http.StatusFound)
		return
	}
	_, _ = io.WriteString(w, s.body)
}

func (s *storage) requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.auths...)
}

// newLogClient wires api.github.com to a server that redirects job 77's log to location, and
// both results.example and logs.github.com (a subdomain of the configured host, to which go-gh
// would add the token) to the storage server.
func newLogClient(t *testing.T, location string, store *storage) (*REST, *[]recordedRequest) {
	t.Helper()
	var mu sync.Mutex
	var seen []recordedRequest
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, recordedRequest{Method: r.Method, Path: r.URL.Path, Auth: r.Header.Get("Authorization")})
		mu.Unlock()
		if r.URL.Path != "/repos/o/r/actions/jobs/77/logs" {
			http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
			return
		}
		http.Redirect(w, r, location, http.StatusFound)
	}))
	t.Cleanup(api.Close)
	files := httptest.NewServer(store)
	t.Cleanup(files.Close)
	apiURL, _ := url.Parse(api.URL)
	filesURL, _ := url.Parse(files.URL)
	c, err := NewREST(Options{
		Host: "github.com", Token: auth.NewToken("test-token"), Timeout: 5 * time.Second,
		Transport: hostTransport{"api.github.com": apiURL, "results.example": filesURL, "logs.github.com": filesURL},
	})
	if err != nil {
		t.Fatal(err)
	}
	return c, &seen
}

func TestJobLogFollowsRedirectWithoutToken(t *testing.T) {
	tests := []struct{ name, location string }{
		{"other host", "https://results.example/logs/77.txt?sig=abc"},
		{"subdomain of the configured host", "https://logs.github.com/logs/77.txt?sig=abc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &storage{body: "2026-12-18T10:00:00.0000000Z ##[group]Run tests\nok\n"}
			c, seen := newLogClient(t, tt.location, store)

			got, err := c.JobLog(context.Background(), Repo{"o", "r"}, 77)
			if err != nil {
				t.Fatal(err)
			}
			if got.Text != store.body || got.Truncated {
				t.Errorf("log = %+v", got)
			}
			if len(*seen) != 1 || (*seen)[0].Method != http.MethodGet || (*seen)[0].Auth != "token test-token" {
				t.Errorf("API requests = %+v", *seen)
			}
			if auths := store.requests(); len(auths) != 1 || auths[0] != "" {
				t.Errorf("storage saw Authorization %q; the token must stay on the API request", auths)
			}
		})
	}
}

func TestJobLogRefusesInsecureRedirect(t *testing.T) {
	store := &storage{body: "secret"}
	c, _ := newLogClient(t, "http://results.example/logs/77.txt", store)
	_, err := c.JobLog(context.Background(), Repo{"o", "r"}, 77)
	if !errors.Is(err, errInsecureRedirect) {
		t.Fatalf("err = %v, want an insecure redirect error", err)
	}
	if len(store.requests()) != 0 {
		t.Error("an http redirect was followed")
	}
}

func TestJobLogLimitsRedirectChain(t *testing.T) {
	store := &storage{redirect: "https://results.example/again"}
	c, _ := newLogClient(t, "https://results.example/logs/77.txt", store)
	_, err := c.JobLog(context.Background(), Repo{"o", "r"}, 77)
	if err == nil || !strings.Contains(err.Error(), "redirects") {
		t.Fatalf("err = %v, want a redirect limit error", err)
	}
	if n := len(store.requests()); n != maxLogRedirects {
		t.Errorf("storage requests = %d, want %d", n, maxLogRedirects)
	}
}

func TestJobLogNotFound(t *testing.T) {
	c, _ := newLogClient(t, "https://results.example/x", &storage{})
	if _, err := c.JobLog(context.Background(), Repo{"o", "r"}, 78); err == nil || !strings.Contains(err.Error(), "job 78") {
		t.Fatalf("err = %v", err)
	}
}

func TestReadTail(t *testing.T) {
	tests := []struct {
		name          string
		in            string
		limit         int
		want          string
		wantTruncated bool
	}{
		{"short", "a\nb\n", 10, "a\nb\n", false},
		{"exact", "abcd", 4, "abcd", false},
		{"keeps last whole lines", "line1\nline2\nline3\n", 9, "line3\n", true},
		{"no newline in tail", "aaaaaaaaaa", 4, "aaaa", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, truncated, err := readTail(strings.NewReader(tt.in), tt.limit)
			if err != nil || got != tt.want || truncated != tt.wantTruncated {
				t.Errorf("readTail = %q, %v, %v; want %q, %v", got, truncated, err, tt.want, tt.wantTruncated)
			}
		})
	}
}

func TestReadTailBoundsLongStreams(t *testing.T) {
	long := strings.Repeat("0123456789abcdef\n", 200_000) // 3.4 MB
	got, truncated, err := readTail(strings.NewReader(long), 1<<16)
	if err != nil || !truncated {
		t.Fatalf("truncated = %v, err = %v", truncated, err)
	}
	if len(got) > 1<<16 || !strings.HasSuffix(got, "0123456789abcdef\n") || !strings.HasPrefix(got, "0123456789abcdef\n") {
		t.Errorf("tail of %d bytes is not whole lines", len(got))
	}
}

// statusTransport answers every request with status, a JSON body of n bytes and, when declare
// is set, its Content-Length.
type statusTransport struct {
	status  int
	n       int64
	declare bool
}

func (s statusTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	length := int64(-1)
	if s.declare {
		length = s.n
	}
	return &http.Response{
		StatusCode:    s.status,
		Header:        http.Header{"Content-Type": {"application/json"}},
		ContentLength: length,
		Body:          io.NopCloser(io.LimitReader(repeatReader('a'), s.n)),
		Request:       req,
	}, nil
}

// TestStorageRedirectsCapsErrorBodies covers SEC-FR-16: go-gh reads a whole error body to find
// its message, so error answers on the log client are capped, while successful logs are left
// to readTail whatever their size.
func TestStorageRedirectsCapsErrorBodies(t *testing.T) {
	tests := []struct {
		name     string
		answer   statusTransport
		wantErr  error // from RoundTrip
		wantRead error // from reading the body
	}{
		{"declared oversized error", statusTransport{http.StatusInternalServerError, MaxLogErrorBytes + 1, true}, ErrResponseTooLarge, nil},
		{"streamed oversized error", statusTransport{http.StatusForbidden, MaxLogErrorBytes + 1, false}, nil, ErrResponseTooLarge},
		{"error within the cap", statusTransport{http.StatusNotFound, MaxLogErrorBytes, true}, nil, nil},
		{"large successful log", statusTransport{http.StatusOK, 2 * MaxLogErrorBytes, false}, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://api.github.com/x", nil)
			resp, err := storageRedirects{api: tt.answer, storage: tt.answer}.RoundTrip(req)
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("RoundTrip err = %v, want %v", err, tt.wantErr)
			}
			if err != nil {
				return
			}
			defer func() { _ = resp.Body.Close() }()
			n, err := io.Copy(io.Discard, resp.Body)
			if !errors.Is(err, tt.wantRead) {
				t.Fatalf("read err = %v, want %v", err, tt.wantRead)
			}
			if tt.wantRead == nil && n != tt.answer.n {
				t.Errorf("read %d bytes, want %d", n, tt.answer.n)
			}
		})
	}
}

// TestJobLogOversizedErrorFails checks SEC-FR-16 end to end: a streamed error body over the cap
// from the API makes JobLog fail instead of being read whole by go-gh.
func TestJobLogOversizedErrorFails(t *testing.T) {
	c, err := NewREST(Options{
		Host: "github.com", Token: auth.NewToken("test-token"),
		Transport: statusTransport{status: http.StatusInternalServerError, n: 64 * MaxLogErrorBytes},
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.JobLog(context.Background(), Repo{"o", "r"}, 77)
	if err == nil || !strings.Contains(err.Error(), "response too large: over 1 MiB") {
		t.Fatalf("err = %v, want the response size error", err)
	}
}
