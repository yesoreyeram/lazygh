package github

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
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

// ErrResponseTooLarge reports a response body over its limit: MaxResponseBytes for API answers,
// MaxLogErrorBytes for error answers to log downloads. Errors wrapping it name the limit.
var ErrResponseTooLarge = errors.New("response too large")

// tooLarge wraps ErrResponseTooLarge with the limit that was passed.
func tooLarge(limit int64) error {
	if limit >= 1<<20 && limit%(1<<20) == 0 {
		return fmt.Errorf("%w: over %d MiB", ErrResponseTooLarge, limit>>20)
	}
	return fmt.Errorf("%w: over %d bytes", ErrResponseTooLarge, limit)
}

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
	return limitBody(resp, t.limit)
}

// limitBody caps the body of resp at limit bytes: a declared Content-Length over the limit
// closes the body and fails with ErrResponseTooLarge, and otherwise reading fails with it once
// more than limit bytes arrive.
func limitBody(resp *http.Response, limit int64) (*http.Response, error) {
	if resp.ContentLength > limit {
		_ = resp.Body.Close()
		return nil, tooLarge(limit)
	}
	resp.Body = &limitedBody{
		r:     io.LimitReader(resp.Body, limit+1),
		c:     resp.Body,
		limit: limit,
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
		return n - int(b.read-b.limit), tooLarge(b.limit)
	}
	return n, err
}

func (b *limitedBody) Close() error { return b.c.Close() }

// verbatimContentType relabels a successful JSON answer whose bytes must reach the decoder
// unchanged (SEC-FR-15). go-gh's response sanitizer only rewrites bodies whose Content-Type
// matches `[/+]json`, and its decoder ignores the type, so this label lets one such answer
// through untouched while every other response keeps go-gh's sanitizing.
const verbatimContentType = "application/x-lazygh-verbatim"

// verbatimKey marks a request context whose JSON answer is decoded verbatim.
type verbatimKey struct{}

// withVerbatimJSON marks ctx so the successful JSON answer to a request made with it is decoded
// with its original bytes. Only callers that render every decoded string themselves, through
// theme.SanitizeSource or theme.Sanitize, may use it: go-gh's sanitizer no longer protects them.
func withVerbatimJSON(ctx context.Context) context.Context {
	return context.WithValue(ctx, verbatimKey{}, true)
}

func wantsVerbatimJSON(ctx context.Context) bool {
	v, _ := ctx.Value(verbatimKey{}).(bool)
	return v
}

// verbatimJSON is an http.RoundTripper beneath go-gh's sanitizer. It relabels the successful
// JSON answer to a request marked by withVerbatimJSON, so that go-gh's sanitizer, which turns
// escaped control bytes into printable caret notation, passes it through: a patch then keeps
// the bytes GitHub sent and SEC-FR-12 shows them as markers. Error answers keep their type so
// go-gh still parses their message, and unmarked requests are never changed.
type verbatimJSON struct {
	base http.RoundTripper
}

func (t verbatimJSON) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err != nil || !wantsVerbatimJSON(req.Context()) {
		return resp, err
	}
	if isSuccess(resp.StatusCode) && isJSONType(resp.Header.Get("Content-Type")) {
		resp.Header.Set("Content-Type", verbatimContentType)
	}
	return resp, nil
}

// isJSONType reports whether a Content-Type is one go-gh's sanitizer rewrites: a media type
// whose subtype is json or ends in +json, with or without parameters. A type it can't parse is
// left alone, so go-gh's sanitizer still applies if it recognises it.
func isJSONType(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}
	_, subtype, ok := strings.Cut(mediaType, "/")
	return ok && (subtype == "json" || strings.HasSuffix(subtype, "+json"))
}
