package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textarea"
	tea "charm.land/bubbletea/v2"

	"github.com/yesoreyeram/lazygh/internal/diff"
	"github.com/yesoreyeram/lazygh/internal/github"
	"github.com/yesoreyeram/lazygh/internal/review"
	"github.com/yesoreyeram/lazygh/internal/ui/theme"
)

// maxRowsPerFile caps how much of one patch is parsed and rendered (SEC-FR-04).
const maxRowsPerFile = 5000

type reviewMode int

const (
	modeBrowse reviewMode = iota
	modeEdit
	modeSubmit
)

var verdicts = []struct {
	event github.ReviewEvent
	label string
	help  string
}{
	{github.EventApprove, "Approve", "Comments go out with your approval."},
	{github.EventRequestChanges, "Request changes", "Blocks merging until you approve."},
	{github.EventComment, "Comment", "Feedback only, no verdict."},
}

type parsedFile struct {
	rows      []diff.Row
	truncated bool
}

type reviewModel struct {
	deps   Deps
	repo   github.Repo
	number int
	visit  int // which opening of a review this is; replies to other visits are ignored

	loading bool
	err     error
	detail  github.PullRequestDetail
	files   []github.ChangedFile
	parsed  map[int]parsedFile

	fileIdx int
	cursor  listCursor
	draft   *review.Draft
	// selecting is true while `v` extends a range of rows from selectFrom to the cursor
	// (REV-FR-06).
	selecting  bool
	selectFrom int

	mode           reviewMode
	editor         textarea.Model
	editAnchor     review.Anchor
	editStart      review.Start // first line of a multi-line comment being edited
	verdict        int
	summary        textarea.Model
	submitting     bool
	submitErr      string
	confirmDiscard bool
}

func newReview(deps Deps, repo github.Repo, number, visit int) reviewModel {
	return reviewModel{
		deps: deps, repo: repo, number: number, visit: visit,
		loading: true,
		parsed:  map[int]parsedFile{},
		draft:   review.NewDraft(""),
		editor:  newTextarea("Write a comment (markdown)…"),
		summary: newTextarea("Summary (required for request changes and comment)…"),
	}
}

func newTextarea(placeholder string) textarea.Model {
	ta := textarea.New()
	ta.Placeholder = placeholder
	ta.ShowLineNumbers = false
	ta.Prompt = "  "
	ta.CharLimit = 65536
	return ta
}

func (m reviewModel) load() tea.Cmd {
	deps, repo, number, visit := m.deps, m.repo, m.number, m.visit
	return func() tea.Msg {
		ctx, cancel := deps.ctx()
		defer cancel()
		detail, files, err := loadPullRequest(ctx, deps.Client, repo, number)
		return prLoadedMsg{visit: visit, detail: detail, files: files, err: err}
	}
}

// maxLoadAttempts bounds how often a review load restarts because the head moved underneath it.
const maxLoadAttempts = 3

// errHeadMoving means new commits kept arriving while the pull request loaded.
var errHeadMoving = errors.New("new commits kept arriving while loading")

// loadPullRequest fetches a pull request and its files as one consistent snapshot. Details and
// files are separate calls, so a push between them would pin the review to a head whose diff the
// reviewer never saw; the head is checked again after the files and the load restarts if it
// moved (REV-NFR-02).
func loadPullRequest(ctx context.Context, client github.Client, repo github.Repo, number int) (github.PullRequestDetail, []github.ChangedFile, error) {
	detail, err := client.PullRequest(ctx, repo, number)
	if err != nil {
		return github.PullRequestDetail{}, nil, err
	}
	for range maxLoadAttempts {
		files, err := client.PullRequestFiles(ctx, repo, number)
		if err != nil {
			return github.PullRequestDetail{}, nil, err
		}
		after, err := client.PullRequest(ctx, repo, number)
		if err != nil {
			return github.PullRequestDetail{}, nil, err
		}
		if after.HeadSHA == detail.HeadSHA {
			return after, files, nil
		}
		detail = after
	}
	return github.PullRequestDetail{}, nil, errHeadMoving
}

func (m reviewModel) submit(sub github.ReviewSubmission) tea.Cmd {
	deps, repo, number, visit := m.deps, m.repo, m.number, m.visit
	return func() tea.Msg {
		ctx, cancel := deps.ctx()
		defer cancel()
		err := deps.Client.SubmitReview(ctx, repo, number, sub)
		return reviewSubmittedMsg{visit: visit, event: sub.Event, comments: len(sub.Comments), err: err}
	}
}

// CapturesInput reports whether keys should go to a text field rather than global bindings.
func (m reviewModel) CapturesInput() bool {
	return m.mode != modeBrowse
}

func (m reviewModel) Update(msg tea.Msg) (reviewModel, tea.Cmd) {
	switch msg := msg.(type) {
	case prLoadedMsg:
		if msg.visit != m.visit {
			return m, nil // the review was left and opened again while this loaded
		}
		m.loading, m.err = false, msg.err
		if msg.err == nil {
			m.detail, m.files = msg.detail, msg.files
			m.draft = review.NewDraft(msg.detail.HeadSHA)
			m = m.selectFile(0)
		}
		return m, nil
	case reviewSubmittedMsg:
		if msg.visit != m.visit {
			return m, nil
		}
		return m.handleSubmitted(msg)
	case tea.KeyPressMsg:
		switch m.mode {
		case modeEdit:
			return m.updateEditor(msg)
		case modeSubmit:
			return m.updateSubmit(msg)
		default:
			return m.updateBrowse(msg.String())
		}
	}
	return m.updateTextField(msg)
}

// updateTextField hands everything else (paste, cursor blink, clipboard replies) to the text area
// being edited, so pasted text isn't lost and the cursor blinks.
func (m reviewModel) updateTextField(msg tea.Msg) (reviewModel, tea.Cmd) {
	var cmd tea.Cmd
	switch m.mode {
	case modeEdit:
		if paste, ok := msg.(tea.PasteMsg); ok {
			msg = pasteForEditor(paste)
		}
		m.editor, cmd = m.editor.Update(msg)
	case modeSubmit:
		if !m.submitting {
			m.summary, cmd = m.summary.Update(msg)
		}
	}
	return m, cmd
}

// resize fits the stored text areas to a screen of the given size, so editing (cursor movement,
// wrapping, scrolling) works on the same layout the view shows.
func (m reviewModel) resize(width, height int) reviewModel {
	ew, eh := editorSize(width, editPanelHeight(height))
	m.editor.SetWidth(ew)
	m.editor.SetHeight(eh)
	sw, sh := summarySize(width, submitPanelHeight(height))
	m.summary.SetWidth(sw)
	m.summary.SetHeight(sh)
	return m
}

func (m reviewModel) handleSubmitted(msg reviewSubmittedMsg) (reviewModel, tea.Cmd) {
	m.submitting = false
	if msg.err != nil {
		m.submitErr = errorText(msg.err) + " · your draft is kept"
		return m, nil
	}
	text := fmt.Sprintf("%s on %s#%d", verdictDone(msg.event), m.repo, m.number)
	if msg.comments > 0 {
		text += fmt.Sprintf(" with %d comment(s)", msg.comments)
	}
	m.mode = modeBrowse
	return m, tea.Batch(infoStatus(text), m.closeCmd(true))
}

// closeCmd asks the app to leave this visit of the review.
func (m reviewModel) closeCmd(refresh bool) tea.Cmd {
	visit := m.visit
	return func() tea.Msg { return closeReviewMsg{visit: visit, refresh: refresh} }
}

func verdictDone(e github.ReviewEvent) string {
	switch e {
	case github.EventApprove:
		return "Approved"
	case github.EventRequestChanges:
		return "Requested changes"
	default:
		return "Commented"
	}
}

func (m reviewModel) updateBrowse(key string) (reviewModel, tea.Cmd) {
	if key != "esc" && key != "q" {
		m.confirmDiscard = false
	}
	if m.selecting && (key == "esc" || key == "v") {
		m.selecting = false
		return m, infoStatus("selection cancelled")
	}
	if m.loading || m.err != nil {
		switch {
		case key == "esc" || key == "q":
			return m, m.closeCmd(false)
		case key == "R" && !m.loading:
			m.loading, m.err = true, nil
			return m, m.load()
		}
		return m, nil
	}
	rows := m.rows()
	if m.cursor.handleKey(key, len(rows), 20) {
		return m, nil
	}
	switch key {
	case "]", "n":
		return m.selectFile(m.fileIdx + 1), nil
	case "[", "p":
		return m.selectFile(m.fileIdx - 1), nil
	case "v":
		return m.startSelection()
	case "c":
		return m.startEdit(false)
	case "s":
		return m.startEdit(true)
	case "x":
		if a, ok := m.anchor(); ok && m.draft.Remove(a) {
			return m, infoStatus("draft comment deleted")
		}
		return m, nil
	case "S":
		m.mode, m.submitErr = modeSubmit, ""
		if m.draft.Len() > 0 && m.verdict == 0 {
			m.verdict = 2 // drafts without a verdict usually mean "comment"
		}
		return m, m.summary.Focus()
	case "o":
		return m, m.deps.openURLCmd(m.deps.webURL(m.repo, "pull", m.number))
	case "esc", "q":
		if warning := m.unsentWork(); warning != "" && !m.confirmDiscard {
			m.confirmDiscard = true
			return m, infoStatus(warning + " will be discarded. Press esc again to leave, S to submit.")
		}
		return m, m.closeCmd(false)
	}
	return m, nil
}

// unsentWork describes the pending comments and review summary that leaving the review would
// discard (REV-NFR-07), or is empty when nothing is unsent.
func (m reviewModel) unsentWork() string {
	hasSummary := strings.TrimSpace(m.summary.Value()) != ""
	switch {
	case m.draft.Len() > 0 && hasSummary:
		return fmt.Sprintf("%d pending comment(s) and the review summary", m.draft.Len())
	case m.draft.Len() > 0:
		return fmt.Sprintf("%d pending comment(s)", m.draft.Len())
	case hasSummary:
		return "The review summary"
	}
	return ""
}

func (m reviewModel) selectFile(i int) reviewModel {
	if len(m.files) == 0 {
		return m
	}
	m.fileIdx = max(0, min(i, len(m.files)-1))
	m.cursor = listCursor{}
	m.selecting = false
	// Start on the first commentable row rather than the hunk header.
	for i, r := range m.rows() {
		if r.Commentable() {
			m.cursor.pos = i
			break
		}
	}
	return m
}

// startSelection begins a range of rows at the cursor for a multi-line comment (REV-FR-06).
func (m reviewModel) startSelection() (reviewModel, tea.Cmd) {
	if _, ok := m.anchor(); !ok {
		return m, infoStatus("start a selection on an added, removed or unchanged line")
	}
	m.selecting, m.selectFrom = true, m.cursor.pos
	return m, infoStatus("selecting lines: j/k extend · c comment · s suggest · esc cancel")
}

// selection is the range of rows between the selection's start and the cursor, in order.
func (m reviewModel) selection() (from, to int) {
	return min(m.selectFrom, m.cursor.pos), max(m.selectFrom, m.cursor.pos)
}

// target is where a comment started now goes: the selected range while selecting, otherwise
// the cursor line, keeping the range of a multi-line comment that already ends there.
func (m reviewModel) target() (review.Anchor, review.Start, error) {
	if !m.selecting {
		a, ok := m.anchor()
		if !ok {
			return review.Anchor{}, review.Start{}, errors.New("this line can't take a comment; move to an added, removed or unchanged line")
		}
		existing, _ := m.draft.Get(a)
		return a, existing.Start, nil
	}
	from, to := m.selection()
	span, err := diff.SpanAnchor(m.rows(), from, to)
	if err != nil {
		return review.Anchor{}, review.Start{}, err
	}
	a := review.Anchor{Path: m.files[m.fileIdx].Filename, Line: span.Line, Side: span.Side}
	return a, review.Start{Line: span.StartLine, Side: span.StartSide}, nil
}

func (m reviewModel) startEdit(suggestion bool) (reviewModel, tea.Cmd) {
	a, start, err := m.target()
	if err != nil {
		return m, infoStatus(err.Error())
	}
	existing, exists := m.draft.Get(a)
	body := existing.Body
	if suggestion && !exists {
		where := "on this line"
		if start.Line > 0 {
			where = "in these lines"
		}
		if a.Side != github.SideRight || (start.Line > 0 && start.Side != github.SideRight) {
			return m, infoStatus("suggestions replace new lines; use c to comment on removed lines")
		}
		code, ok := m.newLines(start, a)
		if !ok {
			return m, infoStatus("control characters " + where + "; use c to comment")
		}
		body = review.SuggestionBody(code)
	}
	// The selection stays marked while the comment is written; esc returns to it.
	m.mode, m.editAnchor, m.editStart = modeEdit, a, start
	m.editor.SetValue(toEditor(body))
	return m, m.editor.Focus()
}

// newLines is the head-side text a suggestion from start to a replaces, one line per row. The
// textarea renders its value as is, so remote patch text must be safe to print (SEC-FR-01). A
// line with control or hidden characters can't be both safe and unchanged, and a suggestion
// that silently drops them would rewrite code the reviewer never saw, so ok is false then
// (SEC-FR-12). Tabs are part of the code.
func (m reviewModel) newLines(start review.Start, a review.Anchor) (code string, ok bool) {
	first := a.Line
	if start.Line > 0 {
		first = start.Line
	}
	var lines []string
	for _, r := range m.rows() {
		if r.Kind == diff.KindDel || r.NewLine < first || r.NewLine > a.Line || !r.Commentable() {
			continue
		}
		if !theme.SanitizesCleanly(r.Text) {
			return "", false
		}
		lines = append(lines, r.Text)
	}
	return strings.Join(lines, "\n"), true
}

func (m reviewModel) updateEditor(msg tea.KeyPressMsg) (reviewModel, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = modeBrowse
		m.editor.Blur()
		return m, infoStatus("comment discarded")
	case "tab":
		m.editor.InsertString(tabMarker)
		return m, nil
	case "ctrl+s":
		if err := m.draft.Put(m.editAnchor, review.Comment{Start: m.editStart, Body: fromEditor(m.editor.Value())}); err != nil {
			return m, infoStatus(err.Error())
		}
		m.mode, m.selecting = modeBrowse, false
		m.editor.Blur()
		return m, infoStatus(fmt.Sprintf("%d pending comment(s) · S to submit", m.draft.Len()))
	}
	var cmd tea.Cmd
	m.editor, cmd = m.editor.Update(msg)
	return m, cmd
}

func (m reviewModel) updateSubmit(msg tea.KeyPressMsg) (reviewModel, tea.Cmd) {
	if m.submitting {
		return m, nil
	}
	switch msg.String() {
	case "esc":
		m.mode = modeBrowse
		m.summary.Blur()
		return m, nil
	case "tab":
		m.verdict = (m.verdict + 1) % len(verdicts)
		return m, nil
	case "shift+tab":
		m.verdict = (m.verdict + len(verdicts) - 1) % len(verdicts)
		return m, nil
	case "ctrl+s":
		sub, err := m.draft.Submission(verdicts[m.verdict].event, m.summary.Value())
		if err != nil {
			m.submitErr = err.Error()
			return m, nil
		}
		m.submitting, m.submitErr = true, ""
		return m, m.submit(sub)
	}
	var cmd tea.Cmd
	m.summary, cmd = m.summary.Update(msg)
	return m, cmd
}

// rows returns the parsed rows of the current file, parsing on first use.
func (m reviewModel) rows() []diff.Row {
	if len(m.files) == 0 {
		return nil
	}
	if p, ok := m.parsed[m.fileIdx]; ok {
		return p.rows
	}
	rows, truncated := diff.Parse(m.files[m.fileIdx].Patch, maxRowsPerFile)
	m.parsed[m.fileIdx] = parsedFile{rows: rows, truncated: truncated}
	return rows
}

// anchor is the comment anchor of the cursor row.
func (m reviewModel) anchor() (review.Anchor, bool) {
	rows := m.rows()
	if m.cursor.pos >= len(rows) {
		return review.Anchor{}, false
	}
	line, side, ok := rows[m.cursor.pos].Anchor()
	if !ok {
		return review.Anchor{}, false
	}
	return review.Anchor{Path: m.files[m.fileIdx].Filename, Line: line, Side: side}, true
}

func (m reviewModel) Title() string {
	return fmt.Sprintf("%s#%d", m.repo, m.number)
}

func (m reviewModel) Mode() string {
	switch m.mode {
	case modeEdit:
		return "COMMENT"
	case modeSubmit:
		return "SUBMIT"
	}
	if m.selecting {
		return "SELECT"
	}
	return "REVIEW"
}

func (m reviewModel) Hints() []theme.Hint {
	switch m.mode {
	case modeEdit:
		return []theme.Hint{{Key: "ctrl+s", Desc: "save draft"}, {Key: "tab", Desc: "insert tab " + tabMarker}, {Key: "esc", Desc: "cancel"}}
	case modeSubmit:
		return []theme.Hint{{Key: "tab", Desc: "verdict"}, {Key: "ctrl+s", Desc: "send review"}, {Key: "esc", Desc: "back"}}
	}
	if m.err != nil {
		return []theme.Hint{{Key: "R", Desc: "retry"}, {Key: "esc", Desc: "back"}}
	}
	if m.selecting {
		return []theme.Hint{{Key: "j/k", Desc: "extend"}, {Key: "c", Desc: "comment lines"}, {Key: "s", Desc: "suggest lines"}, {Key: "esc", Desc: "cancel selection"}}
	}
	return []theme.Hint{{Key: "c", Desc: "comment"}, {Key: "s", Desc: "suggest"}, {Key: "v", Desc: "select lines"}, {Key: "x", Desc: "delete draft"}, {Key: "]/[", Desc: "file"}, {Key: "S", Desc: "submit"}, {Key: "o", Desc: "browser"}, {Key: "esc", Desc: "back"}}
}

// ---------- view ----------

func (m reviewModel) View(width, height int) string {
	if m.loading {
		return theme.Panel(m.Title(), emptyState("Loading pull request…"), width, height, true)
	}
	if m.err != nil {
		return theme.Panel(m.Title(), loadErrorState("the pull request", m.err, "press R to retry or esc to go back"), width, height, true)
	}
	bottom := ""
	bottomHeight := 0
	switch m.mode {
	case modeEdit:
		bottomHeight = editPanelHeight(height)
		bottom = m.editorView(width, bottomHeight)
	case modeSubmit:
		bottomHeight = submitPanelHeight(height)
		bottom = m.submitView(width, bottomHeight)
	}
	top := m.browseView(width, height-bottomHeight)
	if bottom == "" {
		return top
	}
	return top + "\n" + bottom
}

func (m reviewModel) browseView(width, height int) string {
	filesWidth := 0
	if width >= 100 {
		filesWidth = min(40, width/4)
	}
	diffPanel := m.diffView(width-filesWidth, height)
	if filesWidth == 0 {
		return diffPanel
	}
	return joinColumns(m.filesView(filesWidth, height), diffPanel)
}

func (m reviewModel) filesView(width, height int) string {
	inner := width - 2
	lines := []string{
		" " + theme.Bold.Render(theme.Truncate(theme.Sanitize(m.detail.Title), inner-2)),
		" " + theme.Muted.Render("by ") + theme.Sanitize(m.detail.Author) + "  " +
			theme.Good.Render(fmt.Sprintf("+%d", m.detail.Additions)) + " " + theme.Bad.Render(fmt.Sprintf("−%d", m.detail.Deletions)),
		" " + theme.Key.Render(fmt.Sprintf("✎ %d pending", m.draft.Len())),
		"",
	}
	drafts := map[string]int{}
	for _, c := range m.draft.Comments() {
		drafts[c.Path]++
	}
	visible := max(height-2-len(lines), 1)
	start := max(0, m.fileIdx-visible+1)
	for i := start; i < min(start+visible, len(m.files)); i++ {
		f := m.files[i]
		marker := "  "
		if n := drafts[f.Filename]; n > 0 {
			marker = theme.Key.Render("✎ ")
		}
		row := marker + theme.Sanitize(shortPath(f.Filename, inner-14)) + " " +
			theme.Good.Render(fmt.Sprintf("+%d", f.Additions)) + theme.Bad.Render(fmt.Sprintf("−%d", f.Deletions))
		if i == m.fileIdx {
			row = theme.Highlight(row, inner-1)
		}
		lines = append(lines, " "+row)
	}
	return theme.Panel(fmt.Sprintf("Files %d", len(m.files)), strings.Join(lines, "\n"), width, height, false)
}

func (m reviewModel) diffView(width, height int) string {
	if len(m.files) == 0 {
		return theme.Panel(m.Title(), emptyState("This pull request has no changed files."), width, height, true)
	}
	f := m.files[m.fileIdx]
	title := fmt.Sprintf("%s · +%d −%d · file %d/%d", theme.Sanitize(f.Filename), f.Additions, f.Deletions, m.fileIdx+1, len(m.files))
	rows := m.rows()
	if f.PatchOmitted {
		return theme.Panel(title, emptyState(
			fmt.Sprintf("Diff not loaded: this pull request's diffs pass lazygh's %d MiB limit.", github.MaxPatchBytes>>20),
			"Press o to open it in the browser."), width, height, true)
	}
	if f.Patch == "" {
		return theme.Panel(title, emptyState("No diff to show: binary file or too large for GitHub to render. Press o to open in the browser."), width, height, true)
	}
	inner := width - 2
	lines, cursorLine := m.diffLines(f.Filename, rows, inner)
	if m.parsed[m.fileIdx].truncated {
		lines = append(lines, theme.Muted.Render(fmt.Sprintf(" … diff truncated at %d lines; press o to see it all", maxRowsPerFile)))
	}
	visible := height - 2
	start := 0
	if cursorLine >= visible {
		start = cursorLine - visible/2
	}
	end := min(start+visible, len(lines))
	return theme.Panel(title, strings.Join(lines[start:end], "\n"), width, height, true)
}

// diffLines renders rows plus drafted comments and returns the index of the cursor's line.
func (m reviewModel) diffLines(path string, rows []diff.Row, width int) ([]string, int) {
	lines := make([]string, 0, len(rows))
	cursorLine := 0
	for i, r := range rows {
		if i == m.cursor.pos {
			cursorLine = len(lines)
		}
		var c review.Comment
		var a review.Anchor
		var hasDraft bool
		if line, side, ok := r.Anchor(); ok {
			a = review.Anchor{Path: path, Line: line, Side: side}
			c, hasDraft = m.draft.Get(a)
		}
		lines = append(lines, m.diffRow(r, rowMarks{draft: hasDraft, cursor: i == m.cursor.pos, selected: m.inSelection(i)}, width))
		if !hasDraft {
			continue
		}
		preview := commentPreview(c.Body, 3)
		if c.Start.Line > 0 {
			preview = append([]string{"on " + lineLabel(a, c.Start)}, preview...)
		}
		for _, l := range preview {
			lines = append(lines, theme.Key.Render(theme.Truncate("            │ "+l, width)))
		}
	}
	return lines, cursorLine
}

// inSelection reports whether row i is inside the range being selected.
func (m reviewModel) inSelection(i int) bool {
	if !m.selecting {
		return false
	}
	from, to := m.selection()
	return i >= from && i <= to
}

// rowMarks are the states a diff row shows with a glyph, so none relies on colour alone.
type rowMarks struct {
	draft    bool // a drafted comment ends on this row (✎)
	cursor   bool // the cursor is on this row (highlighted)
	selected bool // the row is inside the range being selected (┃)
}

func (m reviewModel) diffRow(r diff.Row, marks rowMarks, width int) string {
	selMark := " "
	if marks.selected {
		selMark = "┃"
	}
	gutter := theme.Muted.Render(fmt.Sprintf("%4s %4s", lineNo(r.OldLine), lineNo(r.NewLine))) + theme.Key.Render(selMark)
	marker := " "
	if marks.draft {
		marker = "✎"
	}
	text := theme.SanitizeSource(r.Text) // show control bytes, never hide source (SEC-FR-12)
	var line string
	switch r.Kind {
	case diff.KindAdd:
		line = gutter + theme.Key.Render(marker) + theme.Added.Render(theme.Pad("+"+text, width-11))
	case diff.KindDel:
		line = gutter + theme.Key.Render(marker) + theme.Removed.Render(theme.Pad("-"+text, width-11))
	case diff.KindContext:
		line = gutter + theme.Key.Render(marker) + " " + text
	case diff.KindHunk:
		line = theme.Info.Render(text)
	default:
		line = theme.Muted.Render(text)
	}
	if marks.cursor {
		return theme.Highlight(line, width)
	}
	return theme.Truncate(line, width)
}

func (m reviewModel) editorView(width, height int) string {
	title := fmt.Sprintf("Comment · %s:%s", theme.Sanitize(m.editAnchor.Path), lineLabel(m.editAnchor, m.editStart))
	return theme.Panel(title, m.editor.View()+"\n"+" "+theme.Hints(m.Hints(), width-4), width, height, true)
}

func (m reviewModel) submitView(width, height int) string {
	lines := []string{" " + theme.Key.Render(fmt.Sprintf("✎ %d pending comment(s)", m.draft.Len())) + theme.Muted.Render(" · reviewing "+theme.Sanitize(shortSHA(m.draft.CommitID))), ""}
	for i, v := range verdicts {
		mark, style := "( )", theme.Text
		if i == m.verdict {
			mark, style = "(•)", theme.Good.Bold(true)
		}
		lines = append(lines, " "+style.Render(mark+" "+v.label)+"  "+theme.Muted.Render(v.help))
	}
	lines = append(lines, "", " "+theme.Muted.Render("Summary"), m.summary.View())
	switch {
	case m.submitting:
		lines = append(lines, " "+theme.Info.Render("Sending review…"))
	case m.submitErr != "":
		lines = append(lines, " "+theme.Bad.Render("✗ "+theme.Sanitize(m.submitErr)))
	default:
		lines = append(lines, "")
	}
	lines = append(lines, " "+theme.Hints(m.Hints(), width-4))
	return theme.Panel("Submit review · "+m.Title(), strings.Join(lines, "\n"), width, height, true)
}

// lineLabel names the lines a comment covers: "12 (new)", "10–12 (new)" or, for a range from
// removed to new lines, "10 (old) – 12 (new)".
func lineLabel(a review.Anchor, start review.Start) string {
	end := fmt.Sprintf("%d (%s)", a.Line, sideWord(a.Side))
	switch {
	case start.Line == 0:
		return end
	case start.Side == a.Side:
		return fmt.Sprintf("%d–%s", start.Line, end)
	default:
		return fmt.Sprintf("%d (%s) – %s", start.Line, sideWord(start.Side), end)
	}
}

func sideWord(s github.Side) string {
	if s == github.SideLeft {
		return "old"
	}
	return "new"
}

func commentPreview(body string, maxLines int) []string {
	lines := strings.Split(theme.SanitizeLines(body), "\n")
	if len(lines) > maxLines {
		lines = append(lines[:maxLines], "…")
	}
	return lines
}

func lineNo(n int) string {
	if n <= 0 {
		return ""
	}
	return fmt.Sprint(n)
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// shortPath keeps the end of a long path, which is the part that identifies the file.
func shortPath(p string, width int) string {
	if width <= 1 || len([]rune(p)) <= width {
		return p
	}
	r := []rune(p)
	return "…" + string(r[len(r)-width+1:])
}

// joinColumns places two equally tall blocks side by side.
func joinColumns(left, right string) string {
	l, r := strings.Split(left, "\n"), strings.Split(right, "\n")
	out := make([]string, max(len(l), len(r)))
	for i := range out {
		if i < len(l) {
			out[i] += l[i]
		}
		if i < len(r) {
			out[i] += r[i]
		}
	}
	return strings.Join(out, "\n")
}
