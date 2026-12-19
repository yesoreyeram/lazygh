package ui

import (
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/yesoreyeram/lazygh/internal/github"
	"github.com/yesoreyeram/lazygh/internal/ui/theme"
)

// jobRow is one line of the jobs tree: a job (step < 0) or one of its steps. last marks the
// final step shown under its job, which may not be the job's last when a filter hides some.
type jobRow struct {
	job  int
	step int
	last bool
}

func (r jobRow) isJob() bool { return r.step < 0 }

// jobsVisits numbers the times a jobs screen is opened, so replies meant for an earlier visit
// of the same run are told apart from the current one.
var jobsVisits atomic.Int64

// jobsModel shows the jobs of a workflow run with their steps, state and duration, and jumps
// between failures (ACT-FR-02).
type jobsModel struct {
	deps    Deps
	run     github.WorkflowRun
	visit   int64 // which opening of a jobs screen this is
	loadGen int   // the request whose reply counts; replies to superseded ones are dropped
	jobs    []github.WorkflowJob
	rows    []jobRow
	filter  listFilter
	cursor  listCursor
	height  int // rows of the screen body, set by resize
	prompt  rerunPrompt
	loading bool
	loaded  bool
	err     error
}

func newJobs(deps Deps, run github.WorkflowRun) jobsModel {
	return jobsModel{deps: deps, run: run, visit: jobsVisits.Add(1), loading: true}
}

// load fetches the jobs; only the reply to the latest request of this visit is applied.
func (m jobsModel) load() tea.Cmd {
	deps, run := m.deps, m.run
	msg := jobsLoadedMsg{visit: m.visit, gen: m.loadGen}
	return func() tea.Msg {
		ctx, cancel := deps.ctx()
		defer cancel()
		msg.jobs, msg.err = deps.Client.WorkflowJobs(ctx, run.Repo, run.ID)
		return msg
	}
}

// resize records the body height so scrolling keeps its viewport between frames.
func (m jobsModel) resize(height int) jobsModel {
	m.height = height
	m.cursor.window(m.visibleRows())
	return m
}

// visibleRows is how many job and step rows fit under the column header.
func (m jobsModel) visibleRows() int {
	return listRows(m.height, 1)
}

func (m jobsModel) Update(msg tea.Msg) (jobsModel, tea.Cmd) {
	m, cmd := m.update(msg)
	m.cursor.window(m.visibleRows())
	return m, cmd
}

func (m jobsModel) update(msg tea.Msg) (jobsModel, tea.Cmd) {
	switch msg := msg.(type) {
	case jobsLoadedMsg:
		if msg.visit != m.visit || msg.gen != m.loadGen {
			return m, nil // a reply for a replaced screen or a superseded request
		}
		hadJobs := len(m.jobs) > 0
		m = m.applyLoaded(msg)
		if msg.err != nil {
			return m, refreshFailed("jobs", msg.err, hadJobs)
		}
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg.String())
	}
	return m, nil
}

// applyLoaded stores the jobs. The first successful load puts the cursor on the first
// failure, also when it follows a failed one; a refresh keeps it on the same row when that row
// still exists.
func (m jobsModel) applyLoaded(msg jobsLoadedMsg) jobsModel {
	m.loading, m.err = false, msg.err
	if msg.err != nil {
		return m
	}
	firstLoad := !m.loaded
	m.loaded = true
	m.jobs, m.rows = msg.jobs, flattenJobs(msg.jobs, m.filter)
	if firstLoad {
		if i, ok := m.nextFailure(-1, 1); ok {
			m.cursor.pos = i
		}
	}
	m.cursor.clamp(len(m.rows))
	return m
}

// flattenJobs lays the jobs out as rows, each job followed by its steps. Under a filter a
// matching job keeps all its steps, and another job is shown only with its matching steps.
func flattenJobs(jobs []github.WorkflowJob, f listFilter) []jobRow {
	var rows []jobRow
	for j, job := range jobs {
		jobMatches := f.matches(jobFields(job.Name, job.Status, job.Conclusion)...)
		var steps []jobRow
		for s, step := range job.Steps {
			if jobMatches || f.matches(jobFields(step.Name, step.Status, step.Conclusion)...) {
				steps = append(steps, jobRow{job: j, step: s})
			}
		}
		if !jobMatches && len(steps) == 0 {
			continue
		}
		if len(steps) > 0 {
			steps[len(steps)-1].last = true
		}
		rows = append(append(rows, jobRow{job: j, step: -1}), steps...)
	}
	return rows
}

// jobFields are the texts of a job or step row the filter searches: its name and state word.
func jobFields(name string, status github.RunStatus, conclusion github.RunConclusion) []string {
	_, word, _ := statusState(status, conclusion)
	return []string{name, word}
}

// setFilter narrows the tree to the jobs and steps matching query and selects the first row.
func (m jobsModel) setFilter(query string) jobsModel {
	if query == m.filter.query {
		return m
	}
	m.filter = newListFilter(query)
	m.cursor = listCursor{}
	m.rows = flattenJobs(m.jobs, m.filter)
	m.cursor.clamp(len(m.rows))
	return m
}

// refresh reloads the jobs, keeping them on screen meanwhile. It supersedes any request still
// in flight, so a slower earlier reply can't put stale jobs back.
func (m jobsModel) refresh() (jobsModel, tea.Cmd) {
	m.loading = true
	m.loadGen++
	return m, m.load()
}

func (m jobsModel) handleKey(key string) (jobsModel, tea.Cmd) {
	if m.prompt.active() {
		var cmd tea.Cmd
		m.prompt, cmd = m.prompt.handleKey(key, m.deps)
		return m, cmd
	}
	if m.cursor.handleKey(key, len(m.rows), m.visibleRows()) {
		return m, nil
	}
	switch key {
	case "R":
		return m.refresh()
	case "r":
		return m.askRerun()
	case "f", "F":
		return m.jumpToFailure(key == "f")
	case "o":
		if url, ok := m.selectedURL(); ok {
			return m, m.deps.openURLCmd(url)
		}
	case "enter", "l":
		return m, m.openLog()
	}
	return m, nil
}

// openLog asks the app to show the selected job's log, at the selected step.
func (m jobsModel) openLog() tea.Cmd {
	if len(m.rows) == 0 {
		return nil
	}
	r := m.rows[m.cursor.pos]
	job := m.jobs[r.job]
	step := 0
	if !r.isJob() {
		step = job.Steps[r.step].Number
	}
	run := m.run
	return func() tea.Msg { return openLogMsg{run: run, job: job, step: step} }
}

// askRerun opens the re-run prompt once every job has completed, offering the selected job on
// its own besides the run's failed or all jobs (ACT-FR-04).
func (m jobsModel) askRerun() (jobsModel, tea.Cmd) {
	if !m.loaded || len(m.jobs) == 0 {
		return m, nil
	}
	failed := false
	for _, job := range m.jobs {
		if job.Status != github.RunCompleted {
			return m, stillRunning(m.run)
		}
		failed = failed || rerunsFailed(job.Conclusion)
	}
	m.prompt = newRerunPrompt(m.run, failed, m.selectedJob())
	return m, nil
}

// selectedJob is the job of the selected row, or nil when a filter hides every row.
func (m jobsModel) selectedJob() *github.WorkflowJob {
	if len(m.rows) == 0 {
		return nil
	}
	job := m.jobs[m.rows[m.cursor.pos].job]
	return &job
}

func (m jobsModel) jumpToFailure(forward bool) (jobsModel, tea.Cmd) {
	dir := 1
	if !forward {
		dir = -1
	}
	i, ok := m.nextFailure(m.cursor.pos, dir)
	if !ok {
		return m, infoStatus("no failed jobs or steps")
	}
	m.cursor.pos = i
	return m, nil
}

// nextFailure finds the failed row after from in direction dir, wrapping around. A failed job
// whose shown steps carry the failure is skipped so the cursor lands on the step that failed.
func (m jobsModel) nextFailure(from, dir int) (int, bool) {
	n := len(m.rows)
	for k := 1; k <= n; k++ {
		i := ((from+dir*k)%n + n) % n
		if m.isFailedTarget(i) {
			return i, true
		}
	}
	return 0, false
}

// isFailedTarget reports whether row i is where f/F stops: a failed step, or a failed job
// none of whose rows below it (the steps a filter leaves) failed.
func (m jobsModel) isFailedTarget(i int) bool {
	r := m.rows[i]
	if !r.isJob() {
		return m.stepFailed(r)
	}
	job := m.jobs[r.job]
	if !isFailure(job.Status, job.Conclusion) {
		return false
	}
	for _, below := range m.rows[i+1:] {
		if below.isJob() {
			break
		}
		if m.stepFailed(below) {
			return false
		}
	}
	return true
}

func (m jobsModel) stepFailed(r jobRow) bool {
	step := m.jobs[r.job].Steps[r.step]
	return isFailure(step.Status, step.Conclusion)
}

// selectedURL is the browser URL of the selected job, at the selected step.
func (m jobsModel) selectedURL() (string, bool) {
	if len(m.rows) == 0 {
		return "", false
	}
	r := m.rows[m.cursor.pos]
	job := m.jobs[r.job]
	step := 0
	if !r.isJob() {
		step = job.Steps[r.step].Number
	}
	return m.deps.jobURL(m.run.Repo, m.run.ID, job.ID, step), true
}

func (m jobsModel) Title() string {
	title := fmt.Sprintf("Jobs · %s · %s (%d)", m.runLabel(), m.run.Repo, len(m.jobs))
	return title + m.filter.titleSuffix(m.shownJobs(), len(m.jobs))
}

// shownJobs counts the jobs the filter leaves in the tree.
func (m jobsModel) shownJobs() int {
	n := 0
	for _, r := range m.rows {
		if r.isJob() {
			n++
		}
	}
	return n
}

// runLabel names the run, e.g. "CI #42".
func (m jobsModel) runLabel() string {
	return runLabel(m.run)
}

func (m jobsModel) Hints() []theme.Hint {
	if m.prompt.active() {
		return m.prompt.Hints()
	}
	return []theme.Hint{
		{Key: "enter", Desc: "log"}, {Key: "f/F", Desc: "next/prev failure"}, {Key: "r", Desc: "re-run"}, {Key: "o", Desc: "browser"},
		{Key: "R", Desc: "refresh"}, {Key: "esc", Desc: "runs"}, filterHint,
	}
}

// View draws the screen as one titled panel.
func (m jobsModel) View(width, height int) string {
	return theme.Panel(theme.Sanitize(m.Title()), m.content(width-2, height-2), width, height, true)
}

func (m jobsModel) content(width, height int) string {
	switch {
	case !m.loaded && m.err == nil:
		return emptyState("Loading jobs…")
	case m.err != nil && len(m.jobs) == 0:
		return loadErrorState("jobs", m.err, "press R to retry")
	case len(m.jobs) == 0:
		return emptyState("No jobs yet: the run hasn't started.")
	case len(m.rows) == 0:
		return m.filter.noMatches("jobs or steps")
	}
	titles, widths := []string{"STATE", "JOB / STEP", "DURATION"}, []int{11, 0, 8}
	lines := []string{" " + theme.Muted.Render(columns(width-2, titles, widths))}
	cursor := m.cursor // the offset is kept in Update; this only guards a stale height
	start := cursor.window(height - 1)
	end := min(start+height-1, len(m.rows))
	for i := start; i < end; i++ {
		row := columns(width-2, m.rowCells(m.rows[i]), widths)
		if i == m.cursor.pos {
			row = theme.Highlight(row, width-2)
		}
		lines = append(lines, " "+row)
	}
	return strings.Join(lines, "\n")
}

func (m jobsModel) rowCells(r jobRow) []string {
	job := m.jobs[r.job]
	if r.isJob() {
		glyph, word, style := statusState(job.Status, job.Conclusion)
		return []string{
			style.Render(glyph + " " + word), theme.Bold.Render(theme.Sanitize(job.Name)),
			theme.Muted.Render(elapsed(m.deps.now(), job.StartedAt, job.CompletedAt)),
		}
	}
	step := job.Steps[r.step]
	glyph, word, style := statusState(step.Status, step.Conclusion)
	branch := "├ "
	if r.last {
		branch = "└ "
	}
	name := theme.Muted.Render(fmt.Sprintf("%s%d ", branch, step.Number)) + theme.Sanitize(step.Name)
	return []string{
		style.Render(glyph + " " + word), "  " + name,
		theme.Muted.Render(elapsed(m.deps.now(), step.StartedAt, step.CompletedAt)),
	}
}

// elapsed is how long something ran: until it completed, or until now while it still runs.
// It is empty before it starts.
func elapsed(now, started, completed time.Time) string {
	if started.IsZero() {
		return ""
	}
	end := completed
	if end.IsZero() {
		end = now
	}
	return compactDuration(end.Sub(started))
}

// compactDuration renders a duration as "45s", "3m 30s" or "1h 5m".
func compactDuration(d time.Duration) string {
	d = max(d, 0).Round(time.Second)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm %ds", int(d.Minutes()), int(d.Seconds())%60)
	default:
		return fmt.Sprintf("%dh %dm", int(d.Hours()), int(d.Minutes())%60)
	}
}
