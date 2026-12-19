package ui

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"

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

// runsPollInterval is how often a pull request's runs are fetched again while one of them is
// queued or in progress: one request every 15s, only while the runs list is on screen.
const runsPollInterval = 15 * time.Second

// runsVisits numbers the times a runs list is opened, so replies and poll ticks meant for an
// earlier list are told apart from the current one.
var runsVisits atomic.Int64

// runsModel lists workflow runs (ACT-FR-01). The runs of a pull request's head commit refresh
// every runsPollInterval while any of them is queued or in progress (ACT-FR-05).
type runsModel struct {
	deps    Deps
	target  runsTarget
	visit   int64 // which opening of a runs list this is
	pollGen int   // the poll tick that counts; older ticks are ignored
	loadGen int   // the request whose reply counts; replies to superseded ones are dropped
	all     []github.WorkflowRun
	items   []github.WorkflowRun // the ones the filter shows
	filter  listFilter
	cursor  listCursor
	height  int // rows of the screen body, set by resize
	prompt  rerunPrompt
	loading bool
	loaded  bool
	err     error
}

func newRuns(deps Deps, target runsTarget) runsModel {
	return runsModel{deps: deps, target: target, visit: runsVisits.Add(1)}
}

// load fetches the runs, first resolving a pull request's head commit when it isn't known.
func (m runsModel) load() tea.Cmd {
	deps, target := m.deps, m.target
	msg := runsLoadedMsg{visit: m.visit, gen: m.loadGen, target: target}
	return func() tea.Msg {
		ctx, cancel := deps.ctx()
		defer cancel()
		if target.pr > 0 && target.headSHA == "" {
			pr, err := deps.Client.PullRequest(ctx, target.repo, target.pr)
			if err != nil {
				msg.err = err
				return msg
			}
			msg.target.headSHA = pr.HeadSHA
		}
		msg.items, msg.err = deps.Client.WorkflowRuns(ctx, target.repo, github.RunFilter{HeadSHA: msg.target.headSHA})
		return msg
	}
}

// live reports whether the list follows a pull request's head commit and one of its runs
// hasn't completed, so the list is still changing.
func (m runsModel) live() bool {
	if m.target.pr == 0 {
		return false
	}
	for _, run := range m.all {
		if run.Status != github.RunCompleted {
			return true
		}
	}
	return false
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
		if msg.visit != m.visit || msg.gen != m.loadGen {
			return m, nil // a reply for a replaced list or a superseded request
		}
		return m.applyLoaded(msg)
	case runsPollMsg:
		if msg.visit != m.visit || msg.gen != m.pollGen {
			return m, nil // a tick from an earlier list or an earlier poll chain
		}
		return m.startLoad()
	case tea.KeyPressMsg:
		return m.handleKey(msg.String())
	}
	return m, nil
}

// applyLoaded stores the runs, reports a failure or that every run completed, and schedules
// the next refresh while a pull request's run is still queued or in progress. A failed
// refresh keeps the list and keeps polling, so a network blip doesn't stop following.
func (m runsModel) applyLoaded(msg runsLoadedMsg) (runsModel, tea.Cmd) {
	wasLive, hadItems := m.live(), len(m.all) > 0
	m.loading, m.loaded, m.err = false, true, msg.err
	var cmds []tea.Cmd
	if msg.err != nil {
		cmds = append(cmds, refreshFailed("workflow runs", msg.err, hadItems))
	} else {
		m.target, m.all = msg.target, msg.items
		m.applyFilter()
		if wasLive && !m.live() {
			cmds = append(cmds, infoStatus(m.completedSummary()))
		}
	}
	if m.live() {
		m.pollGen++
		cmds = append(cmds, m.pollAfter(runsPollInterval))
	}
	return m, tea.Batch(cmds...)
}

// completedSummary says that every run finished and how many of them failed.
func (m runsModel) completedSummary() string {
	failed := 0
	for _, run := range m.all {
		if isFailure(run.Status, run.Conclusion) {
			failed++
		}
	}
	if failed == 0 {
		return "all runs completed"
	}
	return fmt.Sprintf("all runs completed: %d failed", failed)
}

// pollAfter fetches the runs again after d, unless a newer poll replaced this one.
func (m runsModel) pollAfter(d time.Duration) tea.Cmd {
	msg := runsPollMsg{visit: m.visit, gen: m.pollGen}
	return tea.Tick(d, func(time.Time) tea.Msg { return msg })
}

// startLoad fetches the runs, keeping the list on screen meanwhile. The reply of any request
// still on its way is dropped when it arrives, so an older answer can't replace a newer one.
func (m runsModel) startLoad() (runsModel, tea.Cmd) {
	m.loadGen++
	m.loading = true
	return m, m.load()
}

// refresh is a reload the reader or a re-run asked for: it also cancels the poll tick that is
// waiting, so only one chain of polls runs.
func (m runsModel) refresh() (runsModel, tea.Cmd) {
	m.pollGen++
	return m.startLoad()
}

// resume refreshes a list that was still changing when the reader opened a run's jobs: its
// polls stopped while it was hidden.
func (m runsModel) resume() (runsModel, tea.Cmd) {
	if !m.live() {
		return m, nil
	}
	return m.refresh()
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

// setFilter narrows the list to the runs matching query and selects the first.
func (m runsModel) setFilter(query string) runsModel {
	if query == m.filter.query {
		return m
	}
	m.filter = newListFilter(query)
	m.cursor = listCursor{}
	m.applyFilter()
	return m
}

// applyFilter recomputes the shown runs from all of them.
func (m *runsModel) applyFilter() {
	m.items = filterItems(m.all, m.filter, runFields)
	m.cursor.clamp(len(m.items))
}

// runFields are the texts of a run row the filter searches, its state word included.
func runFields(run github.WorkflowRun) []string {
	_, word, _ := runState(run)
	return []string{word, run.Workflow, fmt.Sprintf("#%d", run.Number), run.Title, run.Branch, run.Event}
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
	title = fmt.Sprintf("%s (%d)", title, len(m.all)) + m.filter.titleSuffix(len(m.items), len(m.all))
	if m.live() {
		title += fmt.Sprintf(" · ● live, refreshing every %s", runsPollInterval)
	}
	return title
}

func (m runsModel) Hints() []theme.Hint {
	if m.prompt.active() {
		return m.prompt.Hints()
	}
	return []theme.Hint{{Key: "enter", Desc: "jobs"}, {Key: "r", Desc: "re-run"}, {Key: "o", Desc: "browser"}, {Key: "R", Desc: "refresh"}, {Key: "esc", Desc: "back"}, filterHint}
}

// View draws the screen as one titled panel.
func (m runsModel) View(width, height int) string {
	return theme.Panel(theme.Sanitize(m.Title()), m.content(width-2, height-2), width, height, true)
}

func (m runsModel) content(width, height int) string {
	switch {
	case !m.loaded && m.err == nil:
		return emptyState("Loading workflow runs…")
	case m.err != nil && len(m.all) == 0:
		return loadErrorState("workflow runs", m.err, "press R to retry")
	case len(m.all) == 0:
		if m.target.pr > 0 {
			return emptyState("No workflow runs for this pull request's head commit.")
		}
		return emptyState("No workflow runs in this repository.")
	case len(m.items) == 0:
		return m.filter.noMatches("workflow runs")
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
