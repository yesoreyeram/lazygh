package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/yesoreyeram/lazygh/internal/github"
	"github.com/yesoreyeram/lazygh/internal/ui/theme"
)

// runsTarget is what the runs screen lists: every recent run of a repository, or the runs of a
// pull request's head commit. A PR target whose head SHA is unknown resolves it when loading.
type runsTarget struct {
	repo    github.Repo
	pr      int
	headSHA string
}

func (t runsTarget) String() string {
	if t.pr > 0 {
		return fmt.Sprintf("%s#%d", t.repo, t.pr)
	}
	return t.repo.String()
}

// sameAs reports whether a loaded message belongs to this target (the head SHA may have been
// resolved meanwhile, so it doesn't take part).
func (t runsTarget) sameAs(o runsTarget) bool {
	return t.repo == o.repo && t.pr == o.pr
}

type runsModel struct {
	deps    Deps
	target  runsTarget
	items   []github.WorkflowRun
	cursor  listCursor
	height  int // rows of the screen body, set by resize
	prompt  rerunPrompt
	loading bool
	loaded  bool
	err     error
}

func newRuns(deps Deps, target runsTarget) runsModel {
	return runsModel{deps: deps, target: target, loading: true}
}

// load fetches the runs, first resolving a pull request's head commit when it isn't known.
func (m runsModel) load() tea.Cmd {
	deps, target := m.deps, m.target
	return func() tea.Msg {
		ctx, cancel := deps.ctx()
		defer cancel()
		if target.pr > 0 && target.headSHA == "" {
			pr, err := deps.Client.PullRequest(ctx, target.repo, target.pr)
			if err != nil {
				return runsLoadedMsg{target: target, err: err}
			}
			target.headSHA = pr.HeadSHA
		}
		items, err := deps.Client.WorkflowRuns(ctx, target.repo, github.RunFilter{HeadSHA: target.headSHA})
		return runsLoadedMsg{target: target, items: items, err: err}
	}
}

// resize records the body height so scrolling keeps its viewport between frames.
func (m runsModel) resize(height int) runsModel {
	m.height = height
	m.cursor.window(m.visibleRows())
	return m
}

// visibleRows is how many runs fit under the column header.
func (m runsModel) visibleRows() int {
	return listRows(m.height, 1)
}

func (m runsModel) Update(msg tea.Msg) (runsModel, tea.Cmd) {
	m, cmd := m.update(msg)
	m.cursor.window(m.visibleRows())
	return m, cmd
}

func (m runsModel) update(msg tea.Msg) (runsModel, tea.Cmd) {
	switch msg := msg.(type) {
	case runsLoadedMsg:
		if !m.target.sameAs(msg.target) {
			return m, nil // a reply for a screen that was replaced meanwhile
		}
		hadItems := len(m.items) > 0
		m.loading, m.loaded, m.err = false, true, msg.err
		if msg.err != nil {
			return m, refreshFailed("workflow runs", msg.err, hadItems)
		}
		m.target, m.items = msg.target, msg.items
		m.cursor.clamp(len(m.items))
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg.String())
	}
	return m, nil
}

// refresh reloads the runs, keeping the list on screen meanwhile.
func (m runsModel) refresh() (runsModel, tea.Cmd) {
	m.loading = true
	return m, m.load()
}

func (m runsModel) handleKey(key string) (runsModel, tea.Cmd) {
	if m.prompt.active() {
		var cmd tea.Cmd
		m.prompt, cmd = m.prompt.handleKey(key, m.deps)
		return m, cmd
	}
	if m.cursor.handleKey(key, len(m.items), m.visibleRows()) {
		return m, nil
	}
	switch key {
	case "R":
		return m.refresh()
	case "r":
		return m.askRerun()
	case "o":
		if run, ok := m.selected(); ok {
			return m, m.deps.openURLCmd(m.deps.runURL(run.Repo, run.ID))
		}
	case "enter":
		if run, ok := m.selected(); ok {
			return m, func() tea.Msg { return openJobsMsg{run: run} }
		}
	}
	return m, nil
}

// askRerun opens the re-run prompt for the selected run once it has completed (ACT-FR-04).
func (m runsModel) askRerun() (runsModel, tea.Cmd) {
	run, ok := m.selected()
	if !ok {
		return m, nil
	}
	if run.Status != github.RunCompleted {
		return m, stillRunning(run)
	}
	m.prompt = newRerunPrompt(run, rerunsFailed(run.Conclusion), nil)
	return m, nil
}

func (m runsModel) selected() (github.WorkflowRun, bool) {
	if len(m.items) == 0 {
		return github.WorkflowRun{}, false
	}
	return m.items[m.cursor.pos], true
}

func (m runsModel) Title() string {
	title := fmt.Sprintf("Workflow runs · %s", m.target)
	if m.target.headSHA != "" {
		title += " @" + shortSHA(m.target.headSHA)
	}
	return fmt.Sprintf("%s (%d)", title, len(m.items))
}

func (m runsModel) Hints() []theme.Hint {
	if m.prompt.active() {
		return m.prompt.Hints()
	}
	return []theme.Hint{{Key: "enter", Desc: "jobs"}, {Key: "r", Desc: "re-run"}, {Key: "o", Desc: "browser"}, {Key: "R", Desc: "refresh"}, {Key: "esc", Desc: "back"}}
}

// View draws the screen as one titled panel.
func (m runsModel) View(width, height int) string {
	return theme.Panel(theme.Sanitize(m.Title()), m.content(width-2, height-2), width, height, true)
}

func (m runsModel) content(width, height int) string {
	switch {
	case !m.loaded && m.err == nil:
		return emptyState("Loading workflow runs…")
	case m.err != nil && len(m.items) == 0:
		return loadErrorState("workflow runs", m.err, "press R to retry")
	case len(m.items) == 0:
		if m.target.pr > 0 {
			return emptyState("No workflow runs for this pull request's head commit.")
		}
		return emptyState("No workflow runs in this repository.")
	}
	titles, widths := runColumns(width - 2)
	lines := []string{" " + theme.Muted.Render(columns(width-2, titles, widths))}
	cursor := m.cursor // the offset is kept in Update; this only guards a stale height
	start := cursor.window(height - 1)
	end := min(start+height-1, len(m.items))
	for i := start; i < end; i++ {
		row := columns(width-2, m.runCells(m.items[i], len(titles)), widths)
		if i == m.cursor.pos {
			row = theme.Highlight(row, width-2)
		}
		lines = append(lines, " "+row)
	}
	return strings.Join(lines, "\n")
}

// wideRunsWidth is the inner width from which the EVENT column is shown.
const wideRunsWidth = 110

func runColumns(width int) (titles []string, widths []int) {
	if width >= wideRunsWidth {
		return []string{"STATE", "WORKFLOW", "TITLE", "BRANCH", "EVENT", "AGE"}, []int{11, 18, 0, 18, 14, 5}
	}
	return []string{"STATE", "WORKFLOW", "TITLE", "BRANCH", "AGE"}, []int{11, 14, 0, 14, 5}
}

func (m runsModel) runCells(run github.WorkflowRun, n int) []string {
	glyph, word, style := runState(run)
	workflow := theme.Sanitize(run.Workflow)
	if run.Number > 0 {
		workflow += theme.Muted.Render(fmt.Sprintf(" #%d", run.Number))
	}
	cells := []string{
		style.Render(glyph + " " + word), workflow, theme.Sanitize(run.Title), theme.Info.Render(theme.Sanitize(run.Branch)),
	}
	if n == 6 {
		cells = append(cells, theme.Muted.Render(theme.Sanitize(run.Event)))
	}
	return append(cells, theme.Muted.Render(relTime(m.deps.now(), run.CreatedAt)))
}

// runState pairs every status with a glyph and a word, so meaning never rests on colour alone.
func runState(run github.WorkflowRun) (glyph, word string, style lipgloss.Style) {
	return statusState(run.Status, run.Conclusion)
}

// statusState is the glyph, word and style of an Actions status, shared by runs, jobs and steps.
func statusState(status github.RunStatus, conclusion github.RunConclusion) (glyph, word string, style lipgloss.Style) {
	switch status {
	case github.RunCompleted:
		return conclusionState(conclusion)
	case github.RunInProgress:
		return "●", "running", theme.Info
	case github.RunQueued, github.RunWaiting, github.RunPending, github.RunRequested:
		return "○", string(status), theme.Muted
	}
	return "?", theme.Sanitize(string(status)), theme.Muted
}

// isFailure reports whether a completed run, job or step failed.
func isFailure(status github.RunStatus, conclusion github.RunConclusion) bool {
	if status != github.RunCompleted {
		return false
	}
	switch conclusion {
	case github.ConclusionFailure, github.ConclusionTimedOut, github.ConclusionStartupFailure:
		return true
	}
	return false
}

func conclusionState(c github.RunConclusion) (glyph, word string, style lipgloss.Style) {
	switch c {
	case github.ConclusionSuccess:
		return "✓", "success", theme.Good
	case github.ConclusionFailure, github.ConclusionStartupFailure:
		return "✗", "failure", theme.Bad
	case github.ConclusionTimedOut:
		return "✗", "timed out", theme.Bad
	case github.ConclusionActionRequired:
		return "!", "action req", theme.Key
	case github.ConclusionCancelled:
		return "⊘", "cancelled", theme.Muted
	case github.ConclusionSkipped, github.ConclusionNeutral, github.ConclusionStale:
		return "-", string(c), theme.Muted
	}
	return "?", "completed", theme.Muted
}
