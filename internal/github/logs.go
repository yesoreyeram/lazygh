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

// JobLog downloads the log of one workflow job (ACT-FR-03). GitHub redirects the request to
// short-lived storage on another host. The redirect is followed only over https and at most
// maxLogRedirects times, and go-gh adds the token only to requests for the configured host, so
// the storage host never sees it (SEC-FR-09).
func (c *REST) JobLog(ctx context.Context, repo Repo, jobID int64) (JobLog, error) {
	path := fmt.Sprintf("%s/actions/jobs/%d/logs", repoPath(repo), jobID)
	resp, err := c.logs.RequestWithContext(ctx, http.MethodGet, path, nil)
	if err != nil {
		return JobLog{}, fmt.Errorf("get log of job %d in %s: %w", jobID, repo, classifyScopeError(err))
	}
	defer func() { _ = resp.Body.Close() }()
	text, truncated, err := readTail(resp.Body, MaxJobLogBytes)
	if err != nil {
		return JobLog{}, fmt.Errorf("read log of job %d in %s: %w", jobID, repo, err)
	}
	return JobLog{Text: text, Truncated: truncated}, nil
}

// checkLogRedirect allows a short chain of https redirects.
func checkLogRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > maxLogRedirects {
		return fmt.Errorf("log download: more than %d redirects", maxLogRedirects)
	}
	if req.URL.Scheme != "https" {
		return errInsecureRedirect
	}
	return nil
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
