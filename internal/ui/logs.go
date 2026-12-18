package ui

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yesoreyeram/lazygh/internal/github"
	"github.com/yesoreyeram/lazygh/internal/joblog"
	"github.com/yesoreyeram/lazygh/internal/ui/theme"
)

// logModel shows one job's log with errors highlighted, jumps between errors with n/N and
// opens at the selected step or the first error (ACT-FR-03).
type logModel struct {
	deps      Deps
	run       github.WorkflowRun
	job       github.WorkflowJob
	step      int // number of the step the log was opened at; 0 for the whole job
	lines     []joblog.Line
	errs      []int // indexes of error lines
	truncated bool
	cursor    listCursor
	height    int // rows of the screen body, set by resize
	loading   bool
	loaded    bool
	err       error
}

func newLog(deps Deps, run github.WorkflowRun, job github.WorkflowJob, step int) logModel {
	return logModel{deps: deps, run: run, job: job, step: step, loading: true}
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

func (m logModel) load() tea.Cmd {
	deps, repo, jobID := m.deps, m.run.Repo, m.job.ID
	return func() tea.Msg {
		ctx, cancel := deps.ctx()
		defer cancel()
		log, err := deps.Client.JobLog(ctx, repo, jobID)
		return jobLogLoadedMsg{jobID: jobID, log: log, err: err}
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
		if msg.jobID != m.job.ID {
			return m, nil // a reply for a log that was replaced meanwhile
		}
		hadLines := len(m.lines) > 0
		m = m.applyLoaded(msg)
		if msg.err != nil {
			return m, refreshFailed("log", msg.err, hadLines)
		}
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg.String())
	}
	return m, nil
}

// applyLoaded stores the parsed log. The first successful load places the cursor; a refresh
// keeps it where the reader left it.
func (m logModel) applyLoaded(msg jobLogLoadedMsg) logModel {
	m.loading, m.err = false, msg.err
	if msg.err != nil {
		return m
	}
	firstLoad := !m.loaded
	m.loaded = true
	m.lines, m.truncated = joblog.Parse(msg.log.Text), msg.log.Truncated
	m.errs = joblog.Errors(m.lines)
	if firstLoad {
		m.cursor.pos = m.initialLine()
	}
	m.cursor.clamp(len(m.lines))
	return m
}

// initialLine is where the log opens: the first error at or after the selected step's start,
// else that step's start; for the whole job, the first error, else the end of the log.
func (m logModel) initialLine() int {
	from, hasStep := m.stepStart()
	for _, i := range m.errs {
		if i >= from {
			return i
		}
	}
	if hasStep {
		return from
	}
	return len(m.lines) - 1
}

// stepStart is the first line of the selected step, found by the step's start time.
func (m logModel) stepStart() (int, bool) {
	for _, s := range m.job.Steps {
		if s.Number == m.step && !s.StartedAt.IsZero() {
			return joblog.FirstAt(m.lines, s.StartedAt)
		}
	}
	return 0, false
}

func (m logModel) handleKey(key string) (logModel, tea.Cmd) {
	if m.cursor.handleKey(key, len(m.lines), m.visibleRows()) {
		return m, nil
	}
	switch key {
	case "n", "N":
		return m.jumpToError(key == "n")
	case "R":
		m.loading = true
		return m, m.load()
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
	return title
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
	case !m.loaded && m.err == nil:
		return emptyState("Loading log…")
	case m.err != nil && !m.loaded:
		return loadErrorState("the log", m.err, "press R to retry")
	case len(m.lines) == 0:
		return emptyState("The log is empty: the job may not have started or its log expired.")
	}
	var lines []string
	if m.truncated {
		lines = append(lines, " "+theme.Muted.Render(fmt.Sprintf("… earlier output omitted: showing the last %d MiB", github.MaxJobLogBytes>>20)))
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
