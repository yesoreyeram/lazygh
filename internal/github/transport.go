package github

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// MaxResponseBytes bounds the body of one API response (SEC-FR-14). go-gh reads a whole body
// into memory before decoding it, so page sizes and the rendered-patch cap alone can't stop an
// oversized answer from exhausting memory. A page of 100 changed files with GitHub's largest
// patches stays well below the limit. Job logs are read through their own tail-keeping reader
// (SEC-FR-09) and are not subject to it.
const MaxResponseBytes = 32 << 20

// maxAPIRedirects bounds a same-origin redirect chain, such as GitHub's 301 for a renamed
// repository.
const maxAPIRedirects = 5

// ErrResponseTooLarge reports a response body over MaxResponseBytes.
var ErrResponseTooLarge = fmt.Errorf("response larger than %d MiB", MaxResponseBytes>>20)

// errRedirectLeavesOrigin refuses a redirect to another scheme, host or port (SEC-FR-13).
var errRedirectLeavesOrigin = errors.New("redirect leaves the API origin")

// errTooManyRedirects refuses a redirect chain longer than maxAPIRedirects.
var errTooManyRedirects = fmt.Errorf("more than %d redirects", maxAPIRedirects)

// sameOriginRedirects is the CheckRedirect policy of the API client (SEC-FR-13). go-gh adds the
// token to every request whose host is the configured host or one of its subdomains, whatever
// the scheme, so a redirect from https to http, or to a subdomain, would send the token
// somewhere it must not go. Only redirects that keep the scheme, host and port of the first
// request are followed.
func sameOriginRedirects(req *http.Request, via []*http.Request) error {
	if len(via) == 0 {
		return nil
	}
	if len(via) > maxAPIRedirects {
		return errTooManyRedirects
	}
	origin := via[0].URL
	if req.URL.Scheme != origin.Scheme || !strings.EqualFold(req.URL.Host, origin.Host) {
		return errRedirectLeavesOrigin
	}
	return nil
}

// limitedBodies is an http.RoundTripper that refuses response bodies larger than limit bytes
// (SEC-FR-14): a declared Content-Length over the limit fails before the body is read, and an
// undeclared or understated length fails with ErrResponseTooLarge once the limit is passed.
type limitedBodies struct {
	base  http.RoundTripper
	limit int64
}

func (t limitedBodies) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	if resp.ContentLength > t.limit {
		_ = resp.Body.Close()
		return nil, ErrResponseTooLarge
	}
	resp.Body = &limitedBody{
		r:     io.LimitReader(resp.Body, t.limit+1),
		c:     resp.Body,
		limit: t.limit,
	}
	return resp, nil
}

// limitedBody reads at most limit+1 bytes from r and fails once more than limit arrived.
type limitedBody struct {
	r     io.Reader
	c     io.Closer
	limit int64
	read  int64
}

func (b *limitedBody) Read(p []byte) (int, error) {
	n, err := b.r.Read(p)
	b.read += int64(n)
	if b.read > b.limit {
		return n - int(b.read-b.limit), ErrResponseTooLarge
	}
	return n, err
}

func (b *limitedBody) Close() error { return b.c.Close() }
