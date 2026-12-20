package github

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
)

// MaxJobLogBytes bounds how much of a job log is kept in memory (SEC-FR-09). Failures are
// reported at the end of a log, so a longer log keeps its last MaxJobLogBytes.
const MaxJobLogBytes = 4 << 20

// MaxLogErrorBytes bounds the body of an error answer to a log download (SEC-FR-16). go-gh reads
// a whole error body into memory to find its message, and GitHub's error messages are short.
const MaxLogErrorBytes = 1 << 20

// maxLogRedirects bounds the redirect chain of a log download: GitHub answers with one redirect
// to short-lived storage.
const maxLogRedirects = 2

// errInsecureRedirect refuses a log redirect that would leave https.
var errInsecureRedirect = errors.New("log redirect is not https")

// JobLog is the plain-text log of one workflow job. Truncated reports that earlier output was
// dropped to stay within MaxJobLogBytes.
type JobLog struct {
	Text      string
	Truncated bool
}

// JobLog downloads the log of one workflow job (ACT-FR-03). GitHub answers with a redirect to
// short-lived storage, which storageRedirects follows without credentials (SEC-FR-09).
func (c *REST) JobLog(ctx context.Context, repo Repo, jobID int64) (JobLog, error) {
	path := fmt.Sprintf("%s/actions/jobs/%d/logs", repoPath(repo), jobID)
	resp, err := c.logs.RequestWithContext(ctx, http.MethodGet, path, nil)
	if err != nil {
		return JobLog{}, fmt.Errorf("get log of job %d in %s: %w", jobID, repo, c.classify(err))
	}
	defer func() { _ = resp.Body.Close() }()
	text, truncated, err := readTail(resp.Body, MaxJobLogBytes)
	if err != nil {
		return JobLog{}, fmt.Errorf("read log of job %d in %s: %w", jobID, repo, err)
	}
	return JobLog{Text: text, Truncated: truncated}, nil
}

// storageRedirects is the transport of the log client. It sends the authenticated API request
// through api and follows the redirects that come back itself, through storage, with new
// requests that carry no header of the API request. http.Client can't be left to follow them:
// go-gh adds the token to every request for the configured host and its subdomains, so a
// storage host such as logs.ghe.example.com would receive it (SEC-FR-09). Redirects are
// followed only over https and at most maxLogRedirects times. The body of a final answer that
// isn't a success is capped at MaxLogErrorBytes (SEC-FR-16); a successful log is read through
// readTail.
type storageRedirects struct {
	api     http.RoundTripper
	storage http.RoundTripper
}

func (t storageRedirects) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.api.RoundTrip(req)
	for hops := 0; err == nil && isRedirect(resp.StatusCode); hops++ {
		var next *http.Request
		next, err = storageRequest(req.Context(), resp, hops)
		drainAndClose(resp.Body)
		if err != nil {
			return nil, err
		}
		resp, err = t.storage.RoundTrip(next)
	}
	if err != nil || isSuccess(resp.StatusCode) {
		return resp, err
	}
	return limitBody(resp, MaxLogErrorBytes)
}

func isSuccess(status int) bool { return status >= 200 && status < 300 }

// storageRequest builds the credential-free GET for the redirect in resp, the hops-th one.
func storageRequest(ctx context.Context, resp *http.Response, hops int) (*http.Request, error) {
	if hops >= maxLogRedirects {
		return nil, fmt.Errorf("log download: more than %d redirects", maxLogRedirects)
	}
	location, err := resp.Location()
	if err != nil {
		return nil, fmt.Errorf("log download: %w", err)
	}
	if location.Scheme != "https" {
		return nil, errInsecureRedirect
	}
	return http.NewRequestWithContext(ctx, http.MethodGet, location.String(), http.NoBody)
}

func isRedirect(status int) bool {
	switch status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther,
		http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	}
	return false
}

// drain reads a little of an unwanted body so its connection can be reused.
func drain(body io.Reader) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, 4<<10))
}

// drainAndClose drains body and closes it.
func drainAndClose(body io.ReadCloser) {
	drain(body)
	_ = body.Close()
}

// readTail reads r to the end and returns at most its last limit bytes. Memory stays below
// twice the limit however long the stream is.
func readTail(r io.Reader, limit int) (text string, truncated bool, err error) {
	buf := make([]byte, 0, min(limit, 64<<10))
	chunk := make([]byte, 32<<10)
	for {
		n, readErr := r.Read(chunk)
		buf = append(buf, chunk[:n]...)
		if len(buf) > 2*limit {
			buf = append(buf[:0], buf[len(buf)-limit:]...)
			truncated = true
		}
		if errors.Is(readErr, io.EOF) {
			break
		}
		if readErr != nil {
			return "", false, readErr
		}
	}
	if len(buf) > limit {
		buf, truncated = buf[len(buf)-limit:], true
	}
	if truncated {
		// The cut can fall inside a line or a character; start at the next whole line.
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			buf = buf[i+1:]
		}
	}
	return string(buf), truncated, nil
}
