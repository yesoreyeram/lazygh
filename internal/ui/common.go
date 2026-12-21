// Package ui contains lazygh's Bubble Tea models. Update functions never do I/O: network calls
// run in tea.Cmds that return the typed messages defined here.
package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yesoreyeram/lazygh/internal/auth"
	"github.com/yesoreyeram/lazygh/internal/github"
	"github.com/yesoreyeram/lazygh/internal/joblog"
	"github.com/yesoreyeram/lazygh/internal/ui/theme"
)

// Deps are the app's injected dependencies.
type Deps struct {
	Client github.Client
	Host   string // web and API host, e.g. github.com or ghe.example.com
	// OpenURL opens a URL in the browser. Only URLs built by lazygh from Host are passed in.
	OpenURL func(url string) error
	// Now is the clock (time.Now in production).
	Now func() time.Time
	// RequestTimeout bounds every API call started by the UI.
	RequestTimeout time.Duration
	// Contexts lists and connects to the hosts :ctx switches between; nil disables :ctx.
	Contexts Contexts
}

func (d Deps) ctx() (context.Context, context.CancelFunc) {
	timeout := d.RequestTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	return context.WithTimeout(context.Background(), timeout)
}

func (d Deps) now() time.Time {
	if d.Now == nil {
		return time.Now()
	}
	return d.Now()
}

// webURL builds a browser URL on the configured host. Paths come from parsed, trusted parts.
func (d Deps) webURL(repo github.Repo, kind string, number int) string {
	base := fmt.Sprintf("https://%s/%s/%s", d.Host, repo.Owner, repo.Name)
	if number <= 0 {
		return base
	}
	return fmt.Sprintf("%s/%s/%d", base, kind, number)
}

// notificationURL is the browser page of a notification's subject, built from the subject type
// and number rather than from the payload's URLs (SEC-FR-03). Subjects without a page of their
// own open the matching repository section.
func (d Deps) notificationURL(n github.Notification) string {
	switch n.Type {
	case "PullRequest":
		return d.webURL(n.Repo, "pull", n.Number)
	case "Issue":
		return d.webURL(n.Repo, "issues", n.Number)
	case "Discussion":
		if n.Number <= 0 {
			return d.webURL(n.Repo, "", 0) + "/discussions"
		}
		return d.webURL(n.Repo, "discussions", n.Number)
	case "Release":
		return d.webURL(n.Repo, "", 0) + "/releases"
	case "CheckSuite", "WorkflowRun":
		return d.webURL(n.Repo, "", 0) + "/actions"
	case "Commit":
		return d.webURL(n.Repo, "", 0) + "/commits"
	default:
		return d.webURL(n.Repo, "", 0)
	}
}

// runURL is the browser URL of a workflow run on the configured host.
func (d Deps) runURL(repo github.Repo, runID int64) string {
	return fmt.Sprintf("%s/actions/runs/%d", d.webURL(repo, "", 0), runID)
}

// jobURL is the browser URL of a workflow job, at one step when step > 0.
func (d Deps) jobURL(repo github.Repo, runID, jobID int64, step int) string {
	u := fmt.Sprintf("%s/job/%d", d.runURL(repo, runID), jobID)
	if step > 0 {
		u += fmt.Sprintf("#step:%d:1", step)
	}
	return u
}

// openURLCmd opens url without blocking Update.
func (d Deps) openURLCmd(url string) tea.Cmd {
	return func() tea.Msg {
		if d.OpenURL == nil {
			return statusMsg{text: "no browser configured", isErr: true}
		}
		if err := d.OpenURL(url); err != nil {
			return statusMsg{text: fmt.Sprintf("open browser: %v", err), isErr: true}
		}
		return statusMsg{text: "opened in browser"}
	}
}

// ---------- messages ----------

type viewerLoadedMsg struct {
	viewer github.Viewer
	err    error
}

type inboxLoadedMsg struct {
	gen   int // the request this replies to
	items []github.Notification
	err   error
}

type threadActionMsg struct {
	id   string
	done bool // true: marked done, false: marked read
	err  error
}

type prsLoadedMsg struct {
	query github.PRQuery
	gen   int // the request of that list this replies to
	items []github.PullRequest
	err   error
}

// prLoadedMsg and reviewSubmittedMsg name the review visit that asked, because the same pull
// request can be left and opened again while a request is in flight.
type prLoadedMsg struct {
	visit  int
	detail github.PullRequestDetail
	files  []github.ChangedFile
	err    error
}

type reviewSubmittedMsg struct {
	visit    int
	event    github.ReviewEvent
	comments int
	err      error
}

type runsLoadedMsg struct {
	visit  int64
	gen    int        // the request this replies to
	target runsTarget // with the head SHA resolved for pull requests
	items  []github.WorkflowRun
	err    error
}

type jobsLoadedMsg struct {
	visit int64
	gen   int // the request this replies to
	jobs  []github.WorkflowJob
	err   error
}

// jobLogLoadedMsg carries a job's log, parsed off the UI goroutine, and the job's latest
// state when it was fetched for a running job.
type jobLogLoadedMsg struct {
	visit     int64
	gen       int                 // the request this replies to
	job       *github.WorkflowJob // nil when the job wasn't fetched
	lines     []joblog.Line
	errs      []int
	truncated bool
	pending   bool // the job was running and its log isn't published yet
	err       error
}

// runsPollMsg asks the runs list to fetch a pull request's runs again while some still run.
type runsPollMsg struct {
	visit int64
	gen   int
}

// logPollMsg asks the open log to fetch a running job's log again.
type logPollMsg struct {
	visit int64
	gen   int
}

// openLogMsg asks the app to open a job's log, at one step when step > 0.
type openLogMsg struct {
	run  github.WorkflowRun
	job  github.WorkflowJob
	step int
}

// openJobsMsg asks the app to open the jobs of a workflow run.
type openJobsMsg struct {
	run github.WorkflowRun
}

// openReviewMsg asks the app to open the diff review for a pull request.
type openReviewMsg struct {
	repo   github.Repo
	number int
}

// closeReviewMsg asks the app to leave the review screen; refresh reloads the lists. It names
// the review visit that asked, because the close is delivered asynchronously: a close from an
// earlier visit must not close a review opened since then (REV-NFR-08).
type closeReviewMsg struct {
	visit   int
	refresh bool
}

type statusMsg struct {
	text  string
	isErr bool
}

func errStatus(err error) tea.Cmd {
	return func() tea.Msg { return statusMsg{text: errorText(err), isErr: true} }
}

// errorText is the one-line message for a failed call. Refusals for a missing OAuth scope,
// SAML SSO or a fine-grained token are reduced to the cause and its fix (SEC-FR-05,
// AUTH-FR-07, AUTH-FR-08).
func errorText(err error) string {
	var (
		scopeErr   *github.ScopeError
		ssoErr     *github.SSOError
		classicErr *github.ClassicTokenError
	)
	switch {
	case errors.As(err, &ssoErr):
		return ssoErr.Error()
	case errors.As(err, &classicErr):
		return classicErr.Error()
	case errors.As(err, &scopeErr):
		return scopeErr.Error()
	default:
		return err.Error()
	}
}

// loadErrorState explains why what couldn't load and what to do next. A refusal caused by the
// token (missing scope, SAML SSO, fine-grained token) degrades the feature with the fix instead
// of a raw API error (SEC-FR-05, AUTH-FR-07, AUTH-FR-08).
func loadErrorState(what string, err error, next string) string {
	var (
		scopeErr   *github.ScopeError
		ssoErr     *github.SSOError
		classicErr *github.ClassicTokenError
	)
	switch {
	case errors.As(err, &ssoErr):
		return emptyState(ssoState(what, ssoErr, next)...)
	case errors.As(err, &classicErr):
		return emptyState(
			"Can't show "+what+": the notifications API needs a classic token.",
			"Fine-grained PATs and GitHub App tokens can't read notifications.",
			"Run gh auth login, or use a classic PAT with "+strings.Join(auth.RequiredScopes, ", ")+".",
			"Then "+next+".",
		)
	case errors.As(err, &scopeErr):
		return emptyState(
			fmt.Sprintf("Can't show %s: the token lacks the %s scope.", what, theme.Sanitize(scopeErr.Scopes())),
			"Grant it with: "+theme.Sanitize(scopeErr.FixCommand()),
			"Then "+next+".",
		)
	default:
		return emptyState("Couldn't load " + what + ": " + theme.Sanitize(err.Error()) + "  ·  " + next)
	}
}

// ssoState explains a SAML SSO refusal. The link has its own line so it stays whole and
// clickable in terminals that detect URLs.
func ssoState(what string, err *github.SSOError, next string) []string {
	lines := []string{"Can't show " + what + ": an organization enforces SAML SSO", "and this token isn't authorized for it."}
	if err.URL == "" {
		lines = append(lines, "Authorize it for the organization in your GitHub token settings.")
	} else {
		lines = append(lines, "Authorize it at:", theme.Sanitize(err.URL))
	}
	return append(lines, "Then "+next+".")
}

// refreshFailed reports a failed list load in the footer when the list still shows earlier
// items; an empty list explains the error in its own panel instead (REL-FR-02).
func refreshFailed(what string, err error, haveItems bool) tea.Cmd {
	if !haveItems {
		return nil
	}
	return func() tea.Msg {
		return statusMsg{text: "refresh " + what + ": " + errorText(err) + " · showing earlier results", isErr: true}
	}
}

func infoStatus(text string) tea.Cmd {
	return func() tea.Msg { return statusMsg{text: text} }
}

// ---------- shared helpers ----------

// listCursor tracks a selection and scroll offset in a list of n items.
type listCursor struct {
	pos, offset int
}

// handleKey moves the cursor for navigation keys and reports whether the key was used.
func (c *listCursor) handleKey(key string, n, page int) bool {
	switch key {
	case "j", "down":
		c.pos++
	case "k", "up":
		c.pos--
	case "g", "home":
		c.pos = 0
	case "G", "end":
		c.pos = n - 1
	case "ctrl+d", "pgdown":
		c.pos += max(page/2, 1)
	case "ctrl+u", "pgup":
		c.pos -= max(page/2, 1)
	default:
		return false
	}
	c.clamp(n)
	return true
}

func (c *listCursor) clamp(n int) {
	c.pos = max(0, min(c.pos, n-1))
}

// window scrolls so that pos stays within height rows and returns the first visible index.
// List models call it from Update so the offset is part of the model and survives between
// frames; View calls it on a copy only to guard against a height that changed meanwhile.
func (c *listCursor) window(height int) int {
	c.offset = scrollOffset(c.offset, c.pos, height)
	return c.offset
}

// scrollOffset moves offset as little as possible so that row is one of the height rows shown.
func scrollOffset(offset, row, height int) int {
	if height <= 0 {
		return 0
	}
	offset = min(offset, row)
	offset = max(offset, row-height+1)
	return max(offset, 0)
}

// listRows is how many list rows fit in a panel drawn in a screen body of bodyHeight rows:
// the body minus the panel borders and chrome lines such as a column header.
func listRows(bodyHeight, chrome int) int {
	return max(bodyHeight-2-chrome, 1)
}

// relTime renders a compact age such as "5m", "2h", "3d".
func relTime(now, t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	default:
		return t.Format("Jan 2")
	}
}

// columns lays cells out with fixed widths; the column with width 0 takes the remaining space.
func columns(total int, cells []string, widths []int) string {
	fixed, flex := 0, -1
	for i, w := range widths {
		if w == 0 {
			flex = i
			continue
		}
		fixed += w + 1
	}
	parts := make([]string, len(cells))
	for i, cell := range cells {
		w := widths[i]
		if i == flex {
			w = max(total-fixed-1, 1)
		}
		parts[i] = theme.Pad(cell, w)
	}
	return strings.Join(parts, " ")
}

// emptyState renders muted message lines, used for loading, errors and empty lists.
func emptyState(lines ...string) string {
	var b strings.Builder
	for _, line := range lines {
		b.WriteString("\n  " + theme.Muted.Render(line))
	}
	return b.String()
}
