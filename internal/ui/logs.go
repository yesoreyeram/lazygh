package ui

import (
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yesoreyeram/lazygh/internal/github"
	"github.com/yesoreyeram/lazygh/internal/joblog"
	"github.com/yesoreyeram/lazygh/internal/ui/theme"
)

// logPollInterval is how often a running job's state and log are fetched while its log is
// open: two requests every 10s, 720 an hour, well inside the 5,000 an hour of a token.
const logPollInterval = 10 * time.Second

// logVisits numbers the times a log is opened, so replies and poll ticks meant for an earlier
// visit of the same job are told apart from the current one.
var logVisits atomic.Int64

// logModel shows one job's log with errors highlighted, jumps between errors with n/N and
// opens at the selected step or its first error (ACT-FR-03). While the job runs, the log is
// fetched again every logPollInterval and the view stays at its end unless the reader
// scrolled away (ACT-FR-07).
type logModel struct {
	deps      Deps
	run       github.WorkflowRun
	job       github.WorkflowJob
	step      int   // number of the step the log was opened at; 0 for the whole job
	visit     int64 // which opening of a log this is
	pollGen   int   // the poll tick that counts; older ticks are ignored
	loadGen   int   // the request whose reply counts; replies to superseded ones are dropped
	lines     []joblog.Line
	errs      []int // indexes of error lines
	truncated bool
	pending   bool // GitHub hasn't published the log of a job that was running yet
	cursor    listCursor
	height    int // rows of the screen body, set by resize
	loading   bool
	loaded    bool
	err       error
}

func newLog(deps Deps, run github.WorkflowRun, job github.WorkflowJob, step int) logModel {
	return logModel{deps: deps, run: run, job: job, step: step, visit: logVisits.Add(1)}
}

// resize records the body height so scrolling keeps its viewport between frames.
func (m logModel) resize(height int) logModel {
	m.height = height
	m.cursor.window(m.visibleRows())
	return m
}

// visibleRows is how many log lines fit in the panel.
func (m logModel) visibleRows() int {
	rows := m.height - 2 // panel borders
	if m.truncated {
		rows-- // the "earlier output omitted" line
	}
	return max(rows, 1)
}

// live reports whether the job hasn't completed, so its log still grows.
func (m logModel) live() bool {
	return m.job.Status != github.RunCompleted
}

// startLoad fetches the log again. The reply of any request still on its way is dropped when
// it arrives, so a slow, older answer can't replace a newer log or revive a completed job.
func (m logModel) startLoad() (logModel, tea.Cmd) {
	m.loadGen++
	m.loading = true
	return m, m.load()
}

// refreshNow is a reload the reader asked for: it also cancels the poll tick that is waiting,
// so only one chain of polls runs.
func (m logModel) refreshNow() (logModel, tea.Cmd) {
	m.pollGen++
	return m.startLoad()
}

// load fetches the log and parses it off the UI goroutine. For a running job it first fetches
// the job's state, so a log fetched after the job completed is known to be its final one.
// A 404 for a job that was running when the request started means GitHub hasn't published
// the log yet, even if the job completed meanwhile: its final log appears shortly after.
func (m logModel) load() tea.Cmd {
	deps, repo, jobID, live := m.deps, m.run.Repo, m.job.ID, m.live()
	visit, gen := m.visit, m.loadGen
	return func() tea.Msg {
		ctx, cancel := deps.ctx()
		defer cancel()
		msg := jobLogLoadedMsg{visit: visit, gen: gen}
		if live {
			job, err := deps.Client.WorkflowJob(ctx, repo, jobID)
			if err != nil {
				msg.err = err
				return msg
			}
			msg.job = &job
		}
		log, err := deps.Client.JobLog(ctx, repo, jobID)
		switch {
		case err != nil && live && github.IsNotFound(err):
			msg.pending = true
		case err != nil:
			msg.err = err
		default:
			var dropped bool
			msg.lines, dropped = joblog.Parse(log.Text)
			msg.errs = joblog.Errors(msg.lines)
			msg.truncated = log.Truncated || dropped
		}
		return msg
	}
}

func (m logModel) Update(msg tea.Msg) (logModel, tea.Cmd) {
	m, cmd := m.update(msg)
	m.cursor.window(m.visibleRows())
	return m, cmd
}

func (m logModel) update(msg tea.Msg) (logModel, tea.Cmd) {
	switch msg := msg.(type) {
	case jobLogLoadedMsg:
		if msg.visit != m.visit || msg.gen != m.loadGen {
			return m, nil // a reply for a replaced log or a superseded request
		}
		return m.applyLoaded(msg)
	case logPollMsg:
		if msg.visit != m.visit || msg.gen != m.pollGen {
			return m, nil // a tick from an earlier visit or an earlier poll chain
		}
		return m.startLoad()
	case tea.KeyPressMsg:
		return m.handleKey(msg.String())
	}
	return m, nil
}

// applyLoaded stores the job's state and the parsed log, reports a failure or the job's
// completion, and schedules the next poll while the job runs or its final log is unpublished.
// That last poll asks for the log of a completed job, so a second 404 is reported as an error
// instead of waiting forever.
func (m logModel) applyLoaded(msg jobLogLoadedMsg) (logModel, tea.Cmd) {
	wasLive, hadLines := m.live(), len(m.lines) > 0
	if msg.job != nil {
		m.job = *msg.job
	}
	m.loading, m.err, m.pending = false, msg.err, msg.pending
	var cmds []tea.Cmd
	switch {
	case msg.err != nil:
		cmds = append(cmds, refreshFailed("log", msg.err, hadLines))
	case !msg.pending:
		m = m.applyLines(msg)
	}
	if wasLive && !m.live() && msg.err == nil {
		_, word, _ := statusState(m.job.Status, m.job.Conclusion)
		cmds = append(cmds, infoStatus("job completed: "+word))
	}
	if m.live() || m.pending {
		m.pollGen++
		cmds = append(cmds, m.pollAfter(logPollInterval))
	}
	return m, tea.Batch(cmds...)
}

// applyLines replaces the log. The first load places the cursor; a later one keeps it where
// the reader left it, or at the new end when it was following the end.
func (m logModel) applyLines(msg jobLogLoadedMsg) logModel {
	following := m.atEnd()
	firstLoad := !m.loaded
	m.loaded = true
	m.lines, m.errs, m.truncated = msg.lines, msg.errs, msg.truncated
	switch {
	case firstLoad:
		m.cursor.pos = m.initialLine()
	case following:
		m.cursor.pos = len(m.lines) - 1
	}
	m.cursor.clamp(len(m.lines))
	return m
}

// atEnd reports whether the cursor is on the last line, where a running log is followed.
func (m logModel) atEnd() bool {
	return m.cursor.pos >= len(m.lines)-1
}

// pollAfter fetches the log again after d, unless a newer poll replaced this one.
func (m logModel) pollAfter(d time.Duration) tea.Cmd {
	msg := logPollMsg{visit: m.visit, gen: m.pollGen}
	return tea.Tick(d, func(time.Time) tea.Msg { return msg })
}

// initialLine is where the log opens: the first error of the selected step, else the end of
// a step that is still running, else that step's start. For the whole job it is the first
// error, else the end of the log.
func (m logModel) initialLine() int {
	from, to, hasStep := m.stepRange()
	for _, i := range m.errs {
		if i >= from && i < to {
			return i
		}
	}
	if hasStep && !m.stepRunning() {
		return from
	}
	return max(to-1, 0)
}

// stepRange is the lines [from, to) of the selected step, found by its start time and the
// start time of the next step that started. Without a step it is the whole log.
func (m logModel) stepRange() (from, to int, ok bool) {
	to = len(m.lines)
	for k, s := range m.job.Steps {
		if s.Number != m.step || s.StartedAt.IsZero() {
			continue
		}
		if from, ok = joblog.FirstAt(m.lines, s.StartedAt); !ok {
			return 0, to, false
		}
		for _, next := range m.job.Steps[k+1:] {
			if !next.StartedAt.IsZero() {
				if end, found := joblog.FirstAt(m.lines, next.StartedAt); found && end > from {
					to = end
				}
				break
			}
		}
		return from, to, true
	}
	return 0, to, false
}

// stepRunning reports whether the selected step hasn't completed yet.
func (m logModel) stepRunning() bool {
	for _, s := range m.job.Steps {
		if s.Number == m.step {
			return s.Status != github.RunCompleted
		}
	}
	return false
}

func (m logModel) handleKey(key string) (logModel, tea.Cmd) {
	if m.cursor.handleKey(key, len(m.lines), m.visibleRows()) {
		return m, nil
	}
	switch key {
	case "n", "N":
		return m.jumpToError(key == "n")
	case "R":
		return m.refreshNow()
	case "o":
		return m, m.deps.openURLCmd(m.deps.jobURL(m.run.Repo, m.run.ID, m.job.ID, m.step))
	}
	return m, nil
}

// jumpToError moves to the next (or previous) error line, wrapping around, and says which
// error of how many it is.
func (m logModel) jumpToError(forward bool) (logModel, tea.Cmd) {
	if len(m.errs) == 0 {
		return m, infoStatus("no errors in this log")
	}
	k := m.nextError(forward)
	m.cursor.pos = m.errs[k]
	return m, infoStatus(fmt.Sprintf("error %d of %d", k+1, len(m.errs)))
}

func (m logModel) nextError(forward bool) int {
	if forward {
		for k, i := range m.errs {
			if i > m.cursor.pos {
				return k
			}
		}
		return 0
	}
	for k := len(m.errs) - 1; k >= 0; k-- {
		if m.errs[k] < m.cursor.pos {
			return k
		}
	}
	return len(m.errs) - 1
}

func (m logModel) Title() string {
	title := "Log · " + m.job.Name
	if name := m.stepName(); name != "" {
		title += " › " + name
	}
	if m.loaded {
		title += fmt.Sprintf(" (%d lines · %s)", len(m.lines), plural(len(m.errs), "error"))
	}
	return title + m.liveLabel()
}

// liveLabel says that a running job's log refreshes, and whether the view follows its end.
func (m logModel) liveLabel() string {
	switch {
	case !m.live():
		return ""
	case !m.loaded || m.atEnd():
		return " · ● live, following"
	default:
		return " · ● live, paused: G follows"
	}
}

func (m logModel) stepName() string {
	for _, s := range m.job.Steps {
		if s.Number == m.step {
			return s.Name
		}
	}
	return ""
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

func (m logModel) Hints() []theme.Hint {
	return []theme.Hint{
		{Key: "n/N", Desc: "next/prev error"}, {Key: "g/G", Desc: "top/end"}, {Key: "o", Desc: "browser"},
		{Key: "R", Desc: "refresh"}, {Key: "esc", Desc: "jobs"},
	}
}

// View draws the log as one titled panel.
func (m logModel) View(width, height int) string {
	return theme.Panel(theme.Sanitize(m.Title()), m.content(width-2, height-2), width, height, true)
}

func (m logModel) content(width, height int) string {
	switch {
	case !m.loaded && m.pending && m.live():
		return emptyState(
			"The job is running and GitHub hasn't published its log yet.",
			fmt.Sprintf("Checking again every %s; press R to check now.", logPollInterval),
		)
	case !m.loaded && m.pending:
		return emptyState(
			"The job completed and GitHub hasn't published its log yet.",
			fmt.Sprintf("Checking once more in %s; press R to check now.", logPollInterval),
		)
	case !m.loaded && m.err == nil:
		return emptyState("Loading log…")
	case m.err != nil && !m.loaded:
		return loadErrorState("the log", m.err, "press R to retry")
	case len(m.lines) == 0 && m.live():
		return emptyState(fmt.Sprintf("Nothing logged yet: checking again every %s.", logPollInterval))
	case len(m.lines) == 0:
		return emptyState("The log is empty: the job may not have started or its log expired.")
	}
	var lines []string
	if m.truncated {
		lines = append(lines, " "+theme.Muted.Render(fmt.Sprintf("… earlier output omitted: showing at most the last %d MiB or %d lines",
			github.MaxJobLogBytes>>20, joblog.MaxLines)))
		height--
	}
	gutter := len(strconv.Itoa(len(m.lines)))
	cursor := m.cursor // the offset is kept in Update; this only guards a stale height
	start := cursor.window(height)
	end := min(start+height, len(m.lines))
	for i := start; i < end; i++ {
		row := m.renderLine(i, gutter)
		if i == m.cursor.pos {
			row = theme.Highlight(row, width-1)
		}
		lines = append(lines, " "+theme.Truncate(row, width-1))
	}
	return strings.Join(lines, "\n")
}

// renderLine draws a line number, a glyph for the line's kind (meaning never rests on colour
// alone) and the sanitized text.
func (m logModel) renderLine(i, gutter int) string {
	line := m.lines[i]
	glyph, style := lineStyle(line.Kind)
	number := theme.Muted.Render(fmt.Sprintf("%*d ", gutter, i+1))
	return number + style.Render(glyph+theme.Sanitize(line.Text))
}

func lineStyle(kind joblog.Kind) (glyph string, style lipgloss.Style) {
	switch kind {
	case joblog.Error:
		return "✗ ", theme.Bad
	case joblog.Warning:
		return "! ", theme.Key
	case joblog.Notice:
		return "i ", theme.Info
	case joblog.Group:
		return "▸ ", theme.Accent.Bold(true)
	case joblog.Command:
		return "$ ", theme.Info
	case joblog.Debug:
		return "  ", theme.Muted
	}
	return "  ", theme.Text
}
