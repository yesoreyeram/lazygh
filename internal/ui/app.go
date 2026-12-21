package ui

import (
	"errors"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yesoreyeram/lazygh/internal/auth"
	"github.com/yesoreyeram/lazygh/internal/github"
	"github.com/yesoreyeram/lazygh/internal/ui/theme"
)

type screenID int

const (
	screenInbox screenID = iota
	screenPRs
	screenReview
	screenRuns
	screenJobs
	screenLog
	screenCtx
)

const (
	minWidth  = 60
	minHeight = 15
)

var globalHints = []theme.Hint{{Key: ":", Desc: "command"}, {Key: "?", Desc: "help"}, {Key: "q", Desc: "quit"}}

// App is the root model: header, the active screen, footer, command bar and help overlay.
type App struct {
	deps    Deps
	version string
	width   int
	height  int
	login   string

	screen    screenID
	back      screenID
	inbox     inboxModel
	prs       prsModel
	review    reviewModel
	hasReview bool
	// reviewVisits counts opened reviews so replies meant for an earlier visit are ignored.
	reviewVisits int
	runs         runsModel
	runsBack     screenID
	jobs         jobsModel
	log          logModel
	ctx          ctxModel
	ctxBack      screenID
	// next is the context chosen with :ctx; the program quits so main can start it.
	next *Switch

	commandMode bool
	command     textinput.Model
	filterMode  bool
	filterInput textinput.Model
	showHelp    bool
	status      string
	statusErr   bool
}

// New builds the app. Call Init through tea.NewProgram.
func New(deps Deps, version string) App {
	cmd := textinput.New()
	cmd.Prompt = ":"
	cmd.Placeholder = "inbox, prs, runs [owner/repo], ctx [host], quit"
	cmd.CharLimit = 160
	filter := textinput.New()
	filter.Prompt = "/"
	filter.Placeholder = "words that must all appear in a row"
	filter.CharLimit = 100
	a := App{
		deps:        deps,
		version:     version,
		width:       100,
		height:      30,
		command:     cmd,
		filterInput: filter,
	}
	a.inbox = newInbox(deps).resize(a.bodyHeight())
	a.prs = newPRs(deps).resize(a.bodyHeight())
	a.ctx = newContexts(deps).resize(a.bodyHeight())
	return a
}

// Next returns the context chosen with :ctx when the program quit to switch to it.
func (a App) Next() (Switch, bool) {
	if a.next == nil {
		return Switch{}, false
	}
	return *a.next, true
}

func (a App) Init() tea.Cmd {
	return tea.Batch(a.loadViewer(), a.inbox.load())
}

func (a App) loadViewer() tea.Cmd {
	deps := a.deps
	return func() tea.Msg {
		ctx, cancel := deps.ctx()
		defer cancel()
		v, err := deps.Client.Viewer(ctx)
		return viewerLoadedMsg{viewer: v, err: err}
	}
}

func (a App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height
		a.command.SetWidth(max(a.width-14, 10))
		a.filterInput.SetWidth(max(a.width-14, 10))
		if a.hasReview {
			a.review = a.review.resize(a.width, a.bodyHeight())
		}
		a.inbox = a.inbox.resize(a.bodyHeight())
		a.prs = a.prs.resize(a.bodyHeight())
		a.runs = a.runs.resize(a.bodyHeight())
		a.jobs = a.jobs.resize(a.bodyHeight())
		a.log = a.log.resize(a.bodyHeight())
		a.ctx = a.ctx.resize(a.bodyHeight())
		return a, nil
	case viewerLoadedMsg:
		return a.handleViewer(msg)
	case statusMsg:
		a.status, a.statusErr = msg.text, msg.isErr
		return a, nil
	case inboxLoadedMsg, threadActionMsg:
		var cmd tea.Cmd
		a.inbox, cmd = a.inbox.Update(msg)
		return a, cmd
	case prsLoadedMsg:
		var cmd tea.Cmd
		a.prs, cmd = a.prs.Update(msg)
		return a, cmd
	case runsLoadedMsg:
		var cmd tea.Cmd
		a.runs, cmd = a.runs.Update(msg)
		return a, cmd
	case runsPollMsg:
		if a.screen != screenRuns {
			return a, nil // the runs list was left: esc back to it resumes refreshing
		}
		var cmd tea.Cmd
		a.runs, cmd = a.runs.Update(msg)
		return a, cmd
	case openJobsMsg:
		a.jobs = newJobs(a.deps, msg.run).resize(a.bodyHeight())
		a.screen, a.status = screenJobs, ""
		return a, a.jobs.load()
	case jobsLoadedMsg:
		var cmd tea.Cmd
		a.jobs, cmd = a.jobs.Update(msg)
		return a, cmd
	case openLogMsg:
		var cmd tea.Cmd
		a.log, cmd = newLog(a.deps, msg.run, msg.job, msg.step).resize(a.bodyHeight()).startLoad()
		a.screen, a.status = screenLog, ""
		return a, cmd
	case jobLogLoadedMsg:
		var cmd tea.Cmd
		a.log, cmd = a.log.Update(msg)
		return a, cmd
	case logPollMsg:
		if a.screen != screenLog {
			return a, nil // the log was left: stop following it
		}
		var cmd tea.Cmd
		a.log, cmd = a.log.Update(msg)
		return a, cmd
	case openReviewMsg:
		if a.hasReview {
			return a, nil // a second enter before the first review opened
		}
		a.reviewVisits++
		a.review = newReview(a.deps, msg.repo, msg.number, a.reviewVisits).resize(a.width, a.bodyHeight())
		a.hasReview, a.back, a.screen = true, a.screen, screenReview
		a.status = ""
		return a, a.review.load()
	case closeReviewMsg:
		return a.closeReview(msg)
	case ctxHostsMsg:
		var cmd tea.Cmd
		a.ctx, cmd = a.ctx.Update(msg)
		return a, cmd
	case ctxConnectedMsg:
		return a.handleConnected(msg)
	case rerunDoneMsg:
		return a.handleRerunDone(msg)
	case tea.KeyPressMsg:
		return a.handleKey(msg)
	}
	return a.routeOther(msg)
}

// routeOther delivers the remaining messages: paste goes to the field that has the keyboard,
// cursor blinks to the command bar (blink messages carry their field's id, so others ignore
// them), and review results to the open review.
func (a App) routeOther(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd
	_, isPaste := msg.(tea.PasteMsg)
	if a.commandMode {
		var cmd tea.Cmd
		a.command, cmd = a.command.Update(msg)
		cmds = append(cmds, cmd)
		if isPaste {
			return a, cmd
		}
	}
	if a.filterMode {
		var cmd tea.Cmd
		a.filterInput, cmd = a.filterInput.Update(msg)
		cmds = append(cmds, cmd)
		if isPaste {
			return a.setScreenFilter(a.filterInput.Value()), cmd
		}
	}
	if a.hasReview {
		var cmd tea.Cmd
		a.review, cmd = a.review.Update(msg)
		cmds = append(cmds, cmd)
	}
	return a, tea.Batch(cmds...)
}

// fineGrainedNote is shown when the token is a fine-grained PAT or a GitHub App token:
// pull requests work within its permissions, the inbox doesn't (AUTH-FR-08).
const fineGrainedNote = "Fine-grained or GitHub App token: the inbox needs a classic token (gh auth login)"

func (a App) handleViewer(msg viewerLoadedMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		a.status, a.statusErr = "Sign-in check failed: "+msg.err.Error(), true
		return a, nil
	}
	a.login = msg.viewer.Login
	granted := a.deps.Client.Scopes()
	a.prs.publicOnly = len(granted) > 0 && !auth.HasScope(granted, "repo")
	a.prs = a.prs.resize(a.bodyHeight()) // the scope note takes a row
	if missing := auth.MissingScopes(granted); len(missing) > 0 {
		a.status = fmt.Sprintf("Token is missing scopes: %s. Run gh auth refresh -s %s",
			strings.Join(missing, ", "), strings.Join(missing, ","))
		a.statusErr = true
	}
	if a.deps.Client.TokenKind() == github.TokenKindScopeless {
		a.status, a.statusErr = fineGrainedNote, true
	}
	return a, nil
}

// closeReview leaves the review the message names. A close from an earlier visit leaves the
// open review alone, but its refresh still runs: the submitted review changed the lists.
func (a App) closeReview(msg closeReviewMsg) (tea.Model, tea.Cmd) {
	if a.hasReview && msg.visit == a.review.visit {
		a.hasReview = false
		a.screen = a.back
	}
	if !msg.refresh {
		return a, nil
	}
	var inboxCmd tea.Cmd
	a.inbox, inboxCmd = a.inbox.refresh()
	return a, tea.Batch(inboxCmd, a.prs.load(a.prs.query))
}

func (a App) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if key == "ctrl+c" {
		return a, tea.Quit
	}
	if a.commandMode {
		return a.updateCommand(msg)
	}
	if a.filterMode {
		return a.updateFilter(msg)
	}
	if a.capturesInput() {
		return a.updateScreen(msg)
	}
	if a.showHelp {
		if key == "esc" || key == "?" || key == "q" {
			a.showHelp = false
		}
		return a, nil
	}
	switch key {
	case ":":
		a.commandMode = true
		a.command.Reset()
		return a, a.command.Focus()
	case "?":
		a.showHelp = true
		return a, nil
	case "/":
		if a.filterable() {
			return a.openFilter()
		}
	case "q":
		if a.screen == screenReview {
			break
		}
		if a.pendingDraft() {
			a.status, a.statusErr = pendingReviewStatus, true
			return a, nil
		}
		return a, tea.Quit
	case "esc":
		if a.screenFilter().active() {
			return a.setScreenFilter(""), nil // esc clears a filter before it goes back
		}
		switch a.screen {
		case screenRuns:
			return a.leaveRuns(), nil
		case screenJobs:
			a.screen = screenRuns
			var cmd tea.Cmd
			a.runs, cmd = a.runs.resume()
			return a, cmd
		case screenLog:
			a.screen = screenJobs
			return a, nil
		case screenCtx:
			a.screen = a.ctxBack
			return a, nil
		}
	}
	return a.updateScreen(msg)
}

// updateScreen hands a message to the model of the current screen.
func (a App) updateScreen(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch a.screen {
	case screenInbox:
		a.inbox, cmd = a.inbox.Update(msg)
	case screenPRs:
		a.prs, cmd = a.prs.Update(msg)
	case screenReview:
		a.review, cmd = a.review.Update(msg)
	case screenRuns:
		a.runs, cmd = a.runs.Update(msg)
	case screenJobs:
		a.jobs, cmd = a.jobs.Update(msg)
	case screenLog:
		a.log, cmd = a.log.Update(msg)
	case screenCtx:
		a.ctx, cmd = a.ctx.Update(msg)
	}
	return a, cmd
}

// capturesInput reports whether the current screen takes every key: a text field of the
// review, or a confirmation prompt.
func (a App) capturesInput() bool {
	if a.screen == screenReview {
		return a.review.CapturesInput()
	}
	_, ok := a.activePrompt()
	return ok
}

// activePrompt is the re-run prompt open on the current screen, if any.
func (a App) activePrompt() (rerunPrompt, bool) {
	switch a.screen {
	case screenRuns:
		return a.runs.prompt, a.runs.prompt.active()
	case screenJobs:
		return a.jobs.prompt, a.jobs.prompt.active()
	}
	return rerunPrompt{}, false
}

// handleRerunDone reports a re-run and reloads the runs and the jobs of the re-run run so the
// new attempt shows up (ACT-FR-04).
func (a App) handleRerunDone(msg rerunDoneMsg) (tea.Model, tea.Cmd) {
	if msg.err != nil {
		return a, errStatus(msg.err)
	}
	a.status, a.statusErr = "re-run requested: "+msg.req.label, false
	var runsCmd, jobsCmd tea.Cmd
	if a.runs.target.repo == msg.req.repo {
		a.runs, runsCmd = a.runs.refresh()
	}
	if a.jobs.run.ID == msg.req.runID {
		a.jobs, jobsCmd = a.jobs.refresh()
	}
	return a, tea.Batch(runsCmd, jobsCmd)
}

// pendingReviewStatus asks for an unsent review to be dealt with before leaving it.
const pendingReviewStatus = "submit (S) or discard (esc) your pending review first"

// pendingDraft reports whether an open review holds comments or a summary that leaving it would
// lose (REV-NFR-07).
func (a App) pendingDraft() bool {
	return a.hasReview && a.review.unsentWork() != ""
}

// onActionsScreen reports whether the runs, jobs or log screen is showing.
func (a App) onActionsScreen() bool {
	return a.screen == screenRuns || a.screen == screenJobs || a.screen == screenLog
}

// leaveRuns returns to the screen the runs list was opened from.
func (a App) leaveRuns() App {
	a.screen = a.runsBack
	if a.screen == screenReview && !a.hasReview {
		a.screen = screenInbox
	}
	return a
}

// filterable reports whether the current screen is a list that `/` filters (TUI-FR-05).
func (a App) filterable() bool {
	switch a.screen {
	case screenInbox, screenPRs, screenRuns, screenJobs:
		return true
	}
	return false
}

// screenFilter is the filter of the current screen; screens without one have none active.
func (a App) screenFilter() listFilter {
	switch a.screen {
	case screenInbox:
		return a.inbox.filter
	case screenPRs:
		return a.prs.filter
	case screenRuns:
		return a.runs.filter
	case screenJobs:
		return a.jobs.filter
	}
	return listFilter{}
}

// setScreenFilter narrows the current list to the rows matching query.
func (a App) setScreenFilter(query string) App {
	switch a.screen {
	case screenInbox:
		a.inbox = a.inbox.setFilter(query)
	case screenPRs:
		a.prs = a.prs.setFilter(query)
	case screenRuns:
		a.runs = a.runs.setFilter(query)
	case screenJobs:
		a.jobs = a.jobs.setFilter(query)
	}
	return a
}

// openFilter puts the filter field in the footer, holding the current query to edit.
func (a App) openFilter() (tea.Model, tea.Cmd) {
	a.filterMode = true
	a.filterInput.SetValue(a.screenFilter().query)
	a.filterInput.CursorEnd()
	return a, a.filterInput.Focus()
}

// updateFilter narrows the list as the query is typed: enter keeps the filter, esc clears it.
func (a App) updateFilter(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		a.filterMode = false
		a.filterInput.Blur()
		return a.setScreenFilter(""), nil
	case "enter":
		a.filterMode = false
		a.filterInput.Blur()
		if !a.screenFilter().active() {
			a = a.setScreenFilter("") // a query of only spaces is no filter
		}
		return a, nil
	}
	var cmd tea.Cmd
	a.filterInput, cmd = a.filterInput.Update(msg)
	return a.setScreenFilter(a.filterInput.Value()), cmd
}

func (a App) updateCommand(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		a.commandMode = false
		a.command.Blur()
		return a, nil
	case "enter":
		a.commandMode = false
		a.command.Blur()
		return a.runCommand(a.command.Value())
	}
	var cmd tea.Cmd
	a.command, cmd = a.command.Update(msg)
	return a, cmd
}

func (a App) runCommand(input string) (tea.Model, tea.Cmd) {
	name, arg, _ := strings.Cut(strings.TrimSpace(input), " ")
	name, arg = strings.ToLower(name), strings.TrimSpace(arg)
	switch name {
	case "q!", "quit!":
		return a, tea.Quit
	case "q", "quit", "exit":
		if a.pendingDraft() {
			a.status, a.statusErr = pendingReviewStatus+"; :q! quits anyway", true
			return a, nil
		}
		return a, tea.Quit
	case "help", "h":
		a.showHelp = true
		return a, nil
	case "":
		return a, nil
	case "runs", "actions":
		return a.openRuns(arg)
	case "ctx", "context", "contexts":
		return a.openContexts(arg)
	}
	target, ok := map[string]screenID{
		"inbox": screenInbox, "notifications": screenInbox, "notif": screenInbox, "n": screenInbox,
		"prs": screenPRs, "pr": screenPRs, "pulls": screenPRs, "p": screenPRs,
	}[name]
	if !ok {
		a.status, a.statusErr = fmt.Sprintf("unknown command %q; try inbox, prs, runs, ctx or quit", theme.Sanitize(name)), true
		return a, nil
	}
	if a.pendingDraft() {
		a.status, a.statusErr = pendingReviewStatus, true
		return a, nil
	}
	a.hasReview = false
	a.screen = target
	a.status = ""
	if target == screenPRs {
		return a, a.prs.ensureLoaded()
	}
	return a, nil
}

// openRuns shows workflow runs (ACT-FR-01) for "owner/repo", or, without an argument, for the
// selection of the current screen: a pull request's head commit, or a notification's repository.
// The review stays open underneath so esc returns to it with its draft.
func (a App) openRuns(arg string) (tea.Model, tea.Cmd) {
	target, err := a.runsTargetFor(arg)
	if err != nil {
		a.status, a.statusErr = err.Error(), true
		return a, nil
	}
	if !a.onActionsScreen() {
		a.runsBack = a.screen
	}
	var cmd tea.Cmd
	a.runs, cmd = newRuns(a.deps, target).resize(a.bodyHeight()).refresh()
	a.screen = screenRuns
	a.status = ""
	return a, cmd
}

func (a App) runsTargetFor(arg string) (runsTarget, error) {
	if arg != "" {
		repo, err := github.ParseRepo(arg)
		if err != nil {
			return runsTarget{}, fmt.Errorf("invalid repository %q; use :runs owner/repo", theme.Sanitize(arg))
		}
		return runsTarget{repo: repo}, nil
	}
	switch a.screen {
	case screenInbox:
		if n, ok := a.inbox.selected(); ok {
			if n.IsPullRequest() {
				return runsTarget{repo: n.Repo, pr: n.Number}, nil
			}
			return runsTarget{repo: n.Repo}, nil
		}
	case screenPRs:
		if pr, ok := a.prs.selected(); ok {
			return runsTarget{repo: pr.Repo, pr: pr.Number}, nil
		}
	case screenReview:
		return runsTarget{repo: a.review.repo, pr: a.review.number, headSHA: a.review.detail.HeadSHA}, nil
	case screenRuns, screenJobs, screenLog:
		return runsTarget{repo: a.runs.target.repo, pr: a.runs.target.pr}, nil
	}
	return runsTarget{}, errors.New("nothing selected; use :runs owner/repo")
}

// openContexts shows the hosts to switch to, or with a host argument switches to it right away
// (AUTH-FR-06). Switching restarts every screen, so an unsent review blocks it.
func (a App) openContexts(arg string) (tea.Model, tea.Cmd) {
	if a.deps.Contexts == nil {
		a.status, a.statusErr = "switching hosts isn't available", true
		return a, nil
	}
	if a.pendingDraft() {
		a.status, a.statusErr = pendingReviewStatus, true
		return a, nil
	}
	host, err := auth.ParseHost(arg)
	if err != nil {
		a.status, a.statusErr = err.Error()+"; use :ctx host", true
		return a, nil
	}
	if a.screen != screenCtx {
		a.ctxBack = a.screen
		if a.screen == screenReview {
			a.ctxBack = a.back
		}
	}
	a.hasReview, a.screen, a.status = false, screenCtx, ""
	cmds := []tea.Cmd{a.ctx.load()}
	switch host {
	case "":
	case a.deps.Host:
		cmds = append(cmds, infoStatus("already on "+host))
	default:
		var cmd tea.Cmd
		a.ctx, cmd = a.ctx.connect(host)
		cmds = append(cmds, cmd)
	}
	return a, tea.Batch(cmds...)
}

// handleConnected quits the program to start over on the chosen host, or reports why it
// couldn't be used. The resolution error names the host and the fix, never a token.
func (a App) handleConnected(msg ctxConnectedMsg) (tea.Model, tea.Cmd) {
	a.ctx, _ = a.ctx.Update(msg)
	if msg.err != nil {
		a.status, a.statusErr = "switch to "+msg.host+": "+errorText(msg.err), true
		return a, nil
	}
	if a.pendingDraft() {
		a.status, a.statusErr = pendingReviewStatus, true
		return a, nil
	}
	a.next = &Switch{Host: msg.host, Client: msg.client}
	return a, tea.Quit
}

// ---------- view ----------

func (a App) View() tea.View {
	v := tea.NewView(a.render())
	v.AltScreen = true
	v.WindowTitle = "lazygh"
	return v
}

func (a App) render() string {
	if a.width < minWidth || a.height < minHeight {
		return fmt.Sprintf("Terminal too small: %d×%d (need %d×%d)", a.width, a.height, minWidth, minHeight)
	}
	bodyHeight := a.bodyHeight()
	body := a.screenView(bodyHeight)
	if a.showHelp {
		body = a.helpView(bodyHeight)
	}
	return strings.Join([]string{a.headerLine(), a.hintsLine(), body, a.footerLine()}, "\n")
}

// bodyHeight is the screen area between the header and hint lines and the footer.
func (a App) bodyHeight() int {
	return a.height - 3
}

func (a App) screenView(height int) string {
	switch a.screen {
	case screenPRs:
		return a.prs.View(a.width, height)
	case screenReview:
		return a.review.View(a.width, height)
	case screenRuns:
		return a.runs.View(a.width, height)
	case screenJobs:
		return a.jobs.View(a.width, height)
	case screenLog:
		return a.log.View(a.width, height)
	case screenCtx:
		return a.ctx.View(a.width, height)
	default:
		return a.inbox.View(a.width, height)
	}
}

func (a App) currentHints() []theme.Hint {
	switch a.screen {
	case screenPRs:
		return a.prs.Hints()
	case screenReview:
		return a.review.Hints()
	case screenRuns:
		return a.runs.Hints()
	case screenJobs:
		return a.jobs.Hints()
	case screenLog:
		return a.log.Hints()
	case screenCtx:
		return a.ctx.Hints()
	default:
		return a.inbox.Hints()
	}
}

func (a App) headerLine() string {
	left := theme.Logo.Render("lazy") + theme.Accent.Bold(true).Render("gh") + "  " +
		theme.Muted.Render("ctx ") + theme.Info.Render(theme.Sanitize(a.deps.Host))
	if a.login != "" {
		left += theme.Muted.Render(" · ") + theme.Text.Render(theme.Sanitize(a.login))
	}
	right := theme.Muted.Render(a.version)
	if rl := a.deps.Client.RateLimit(); rl.Known {
		quota := theme.Good
		if rl.Limit > 0 && rl.Remaining*10 < rl.Limit {
			quota = theme.Bad
		}
		right = theme.Muted.Render("API ") + quota.Render(fmt.Sprintf("%d/%d", rl.Remaining, rl.Limit)) + "  " + right
	}
	return spread(left, right, a.width)
}

func (a App) hintsLine() string {
	if a.filterMode {
		return " " + theme.Hints([]theme.Hint{{Key: "enter", Desc: "keep filter"}, {Key: "esc", Desc: "clear filter"}}, a.width-1)
	}
	hints := a.currentHints()
	if !a.capturesInput() {
		hints = append(append([]theme.Hint{}, hints...), globalHints...)
	}
	return " " + theme.Hints(hints, a.width-1)
}

func (a App) footerLine() string {
	mode, style := "NORMAL", theme.Logo
	if a.screen == screenReview {
		mode, style = a.review.Mode(), theme.Key
	}
	if a.commandMode {
		mode, style = "COMMAND", theme.Accent
	}
	if a.filterMode {
		mode, style = "FILTER", theme.Accent
	}
	prompt, prompting := a.activePrompt()
	if prompting {
		mode, style = "CONFIRM", theme.Key
	}
	badge := theme.Badge(mode, style) + " "
	if a.commandMode {
		return badge + a.command.View()
	}
	if a.filterMode {
		return badge + a.filterInput.View()
	}
	crumb := theme.Muted.Render(a.breadcrumb())
	if prompting {
		crumb = theme.Bold.Render(prompt.Question())
	}
	right := ""
	if a.status != "" && !prompting { // an earlier status would read as the prompt's answer
		if a.statusErr {
			right = theme.Bad.Render("✗ " + theme.Sanitize(a.status))
		} else {
			right = theme.Good.Render("✓ ") + theme.Text.Render(theme.Sanitize(a.status))
		}
	}
	return spreadStatus(badge, crumb, right, a.width)
}

func (a App) breadcrumb() string {
	switch a.screen {
	case screenRuns, screenJobs, screenLog:
		crumb := a.crumbFor(a.runsBack) + " › <runs> " + theme.Sanitize(a.runs.target.String())
		if a.screen != screenRuns {
			crumb += " › <jobs> " + theme.Sanitize(a.jobs.runLabel())
		}
		if a.screen == screenLog {
			crumb += " › <log> " + theme.Sanitize(a.log.job.Name)
		}
		return crumb
	}
	return a.crumbFor(a.screen)
}

func (a App) crumbFor(screen screenID) string {
	switch screen {
	case screenPRs:
		return "<prs>"
	case screenCtx:
		return "<ctx>"
	case screenReview:
		parent := "<inbox>"
		if a.back == screenPRs {
			parent = "<prs>"
		}
		return parent + " › " + a.review.Title()
	default:
		return "<inbox>"
	}
}

func (a App) helpView(height int) string {
	lines := []string{" " + theme.Bold.Render("This screen"), ""}
	for _, h := range a.currentHints() {
		lines = append(lines, "   "+theme.Pad(theme.Key.Render(h.Key), 10)+theme.Text.Render(h.Desc))
	}
	lines = append(lines, "", " "+theme.Bold.Render("Everywhere"), "")
	for _, h := range []theme.Hint{
		{Key: ":inbox", Desc: "notifications"}, {Key: ":prs", Desc: "pull requests"}, {Key: ":runs", Desc: "workflow runs of the selection or owner/repo"},
		{Key: ":ctx", Desc: "switch GitHub host"},
		{Key: "/", Desc: "filter lists; esc clears"}, {Key: "j/k ↑/↓", Desc: "move"}, {Key: "g/G", Desc: "top/bottom"},
		{Key: "ctrl+d/u", Desc: "half page"}, {Key: "esc", Desc: "back"}, {Key: "?", Desc: "close help"}, {Key: "q :q", Desc: "quit (:q! even with a pending review)"}, {Key: "ctrl+c", Desc: "exit"},
	} {
		lines = append(lines, "   "+theme.Pad(theme.Key.Render(h.Key), 10)+theme.Text.Render(h.Desc))
	}
	return theme.Panel("Help", strings.Join(lines, "\n"), a.width, height, true)
}

// spread places left and right on one line of the given width.
// spreadStatus lays out the footer: the mode badge, then the breadcrumb or prompt, then the
// status on the right. When they don't fit, the status keeps its room and the breadcrumb is cut,
// so errors and refusals are read in full (TUI-NFR-06); a status wider than the line after the
// badge is cut itself. The badge is always shown.
func spreadStatus(badge, crumb, status string, width int) string {
	sw := ansi.StringWidth(status)
	if sw == 0 || ansi.StringWidth(badge)+ansi.StringWidth(crumb)+1+sw <= width {
		return spread(badge+crumb, status, width)
	}
	room := width - ansi.StringWidth(badge)
	if sw+1 >= room {
		return badge + theme.Truncate(status, room)
	}
	return badge + theme.Truncate(crumb, room-sw-1) + " " + status
}

func spread(left, right string, width int) string {
	gap := width - ansi.StringWidth(left) - ansi.StringWidth(right)
	if gap < 1 {
		return theme.Truncate(left+" "+right, width)
	}
	return left + strings.Repeat(" ", gap) + right
}
