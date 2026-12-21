package github

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// headerRecorder is an http.RoundTripper that remembers the rate limit and OAuth scopes from
// GitHub's response headers, so the UI can show quota without extra requests.
type headerRecorder struct {
	base http.RoundTripper

	mu     sync.Mutex
	rate   RateLimit
	scopes []string
	kind   TokenKind
}

func (h *headerRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := h.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	h.record(resp.StatusCode, resp.Header)
	return resp, nil
}

func (h *headerRecorder) record(status int, header http.Header) {
	h.mu.Lock()
	defer h.mu.Unlock()
	raw, hasScopes := header["X-Oauth-Scopes"]
	if kind := recordedKind(status, hasScopes); kind != TokenKindUnknown {
		h.kind = kind
	}
	if remaining, err := strconv.Atoi(header.Get("X-RateLimit-Remaining")); err == nil {
		limit, _ := strconv.Atoi(header.Get("X-RateLimit-Limit"))
		// Search has its own, much smaller quota; don't let it overwrite the core quota.
		if header.Get("X-RateLimit-Resource") != "search" {
			h.rate = RateLimit{Limit: limit, Remaining: remaining, Known: true}
		}
	}
	if hasScopes && len(raw) > 0 {
		h.scopes = splitScopes(raw[0])
	}
}

func (h *headerRecorder) rateLimit() RateLimit {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.rate
}

func (h *headerRecorder) tokenKind() TokenKind {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.kind
}

func (h *headerRecorder) grantedScopes() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.scopes...)
}

func splitScopes(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}
