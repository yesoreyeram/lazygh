package ui

import (
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/yesoreyeram/lazygh/internal/github"
	"github.com/yesoreyeram/lazygh/internal/ui/theme"
)

// reasonOrder is the order of inbox groups: what needs you first.
var reasonOrder = []string{"review_requested", "mention", "team_mention", "assign", "author", "ci_activity", "comment", "state_change", "subscribed"}

var reasonLabels = map[string]string{
	"review_requested": "review requested",
	"mention":          "mentioned",
	"team_mention":     "team mentioned",
	"assign":           "assigned",
	"author":           "your threads",
	"ci_activity":      "ci activity",
	"comment":          "comments",
	"state_change":     "state changes",
	"subscribed":       "subscribed",
}

type inboxModel struct {
	deps   Deps
	all    []github.Notification // sorted by group, then newest first
	items  []github.Notification // the ones the filter shows, in the same order
	filter listFilter
	// cursor.pos indexes items; cursor.offset counts lines, group headers included.
	cursor  listCursor
	height  int // rows of the screen body, set by resize
	loading bool
	loadGen int // the request whose reply counts; replies to superseded ones are dropped
	err     error
}

func newInbox(deps Deps) inboxModel {
	return inboxModel{deps: deps, loading: true}
}

// load fetches the notifications; only the reply to the latest request is applied.
func (m inboxModel) load() tea.Cmd {
	deps, msg := m.deps, inboxLoadedMsg{gen: m.loadGen}
	return func() tea.Msg {
		ctx, cancel := deps.ctx()
		defer cancel()
		msg.items, msg.err = deps.Client.Notifications(ctx)
		return msg
	}
}

// refresh fetches the notifications again, keeping them on screen meanwhile. It supersedes any
// request still on its way, so an older answer can't replace a newer one.
func (m inboxModel) refresh() (inboxModel, tea.Cmd) {
	m.loadGen++
	m.loading = true
	return m, m.load()
}

func (m inboxModel) threadAction(id string, done bool) tea.Cmd {
	deps := m.deps
	return func() tea.Msg {
		ctx, cancel := deps.ctx()
		defer cancel()
		var err error
		if done {
			err = deps.Client.MarkThreadDone(ctx, id)
		} else {
			err = deps.Client.MarkThreadRead(ctx, id)
		}
		return threadActionMsg{id: id, done: done, err: err}
	}
}

// resize records the body height so scrolling keeps its viewport between frames.
func (m inboxModel) resize(height int) inboxModel {
	m.height = height
	m.cursor.offset = m.windowStart(m.visibleRows())
	return m
}

// visibleRows is how many lines of the grouped list fit in the panel.
func (m inboxModel) visibleRows() int {
	return listRows(m.height, 0)
}

// selectedLine is the selected item's line in the grouped list and whether it is the first
// item of its group, right below the group's header.
func (m inboxModel) selectedLine() (line int, firstOfGroup bool) {
	if len(m.items) == 0 {
		return 0, false
	}
	headers, group := 0, ""
	for _, n := range m.items[:m.cursor.pos+1] {
		firstOfGroup = groupOf(n.Reason) != group
		if firstOfGroup {
			group = groupOf(n.Reason)
			headers++
		}
	}
	return m.cursor.pos + headers, firstOfGroup
}

// windowStart is the first line shown in rows lines: the selection stays visible, together
// with its group header when it is the group's first item.
func (m inboxModel) windowStart(rows int) int {
	line, firstOfGroup := m.selectedLine()
	offset := scrollOffset(m.cursor.offset, line, rows)
	if firstOfGroup && rows > 1 {
		offset = min(offset, line-1)
	}
	return offset
}

func (m inboxModel) Update(msg tea.Msg) (inboxModel, tea.Cmd) {
	m, cmd := m.update(msg)
	m.cursor.offset = m.windowStart(m.visibleRows())
	return m, cmd
}

func (m inboxModel) update(msg tea.Msg) (inboxModel, tea.Cmd) {
	switch msg := msg.(type) {
	case inboxLoadedMsg:
		if msg.gen != m.loadGen {
			return m, nil // a reply to a superseded request
		}
		m.loading, m.err = false, msg.err
		if msg.err != nil {
			// With items on screen the panel keeps them, so the failure goes to the footer.
			return m, refreshFailed("notifications", msg.err, len(m.all) > 0)
		}
		m.all = sortByGroup(msg.items)
		m.applyFilter()
		return m, nil
	case threadActionMsg:
		return m.applyThreadAction(msg)
	case tea.KeyPressMsg:
		return m.handleKey(msg.String())
	}
	return m, nil
}

// applyThreadAction shows a successful mark done or read. A refresh that was already on its way
// may have been answered before the action, so it is started again: its reply would otherwise
// bring the thread back.
func (m inboxModel) applyThreadAction(msg threadActionMsg) (inboxModel, tea.Cmd) {
	if msg.err != nil {
		return m, errStatus(msg.err)
	}
	var reload tea.Cmd
	if m.loading {
		m, reload = m.refresh()
	}
	m, status := m.markThread(msg)
	return m, tea.Batch(status, reload)
}

// markThread removes a thread marked done or shows it read.
func (m inboxModel) markThread(msg threadActionMsg) (inboxModel, tea.Cmd) {
	for i, n := range m.all {
		if n.ID != msg.id {
			continue
		}
		status := "marked read"
		if msg.done {
			m.all = append(m.all[:i:i], m.all[i+1:]...)
			status = "marked done"
		} else {
			m.all[i].Unread = false
		}
		m.applyFilter()
		return m, infoStatus(status)
	}
	return m, nil
}

// setFilter narrows the list to the notifications matching query and selects the first.
func (m inboxModel) setFilter(query string) inboxModel {
	if query == m.filter.query {
		return m
	}
	m.filter = newListFilter(query)
	m.cursor = listCursor{}
	m.applyFilter()
	return m
}

// applyFilter recomputes the shown notifications from all of them.
func (m *inboxModel) applyFilter() {
	m.items = filterItems(m.all, m.filter, notificationFields)
	m.cursor.clamp(len(m.items))
}

// notificationFields are the texts of a notification row the filter searches.
func notificationFields(n github.Notification) []string {
	number := ""
	if n.Number > 0 {
		number = fmt.Sprintf("#%d", n.Number)
	}
	return []string{n.Repo.String(), number, n.Title, label(groupOf(n.Reason)), n.Type}
}

func (m inboxModel) handleKey(key string) (inboxModel, tea.Cmd) {
	if m.cursor.handleKey(key, len(m.items), m.visibleRows()) {
		return m, nil
	}
	if key == "R" {
		return m.refresh()
	}
	n, ok := m.selected()
	if !ok {
		return m, nil
	}
	switch key {
	case "enter":
		if !n.IsPullRequest() {
			return m, infoStatus("only pull requests open in review; press o to open in the browser")
		}
		return m, func() tea.Msg { return openReviewMsg{repo: n.Repo, number: n.Number} }
	case "d":
		return m, m.threadAction(n.ID, true)
	case "r":
		return m, m.threadAction(n.ID, false)
	case "o":
		return m, m.deps.openURLCmd(m.deps.notificationURL(n))
	}
	return m, nil
}

func (m inboxModel) selected() (github.Notification, bool) {
	if len(m.items) == 0 {
		return github.Notification{}, false
	}
	return m.items[m.cursor.pos], true
}

func (m inboxModel) Title() string {
	unread := 0
	for _, n := range m.all {
		if n.Unread {
			unread++
		}
	}
	return fmt.Sprintf("Inbox (%d unread)", unread) + m.filter.titleSuffix(len(m.items), len(m.all))
}

func (m inboxModel) Hints() []theme.Hint {
	return []theme.Hint{{Key: "enter", Desc: "review"}, {Key: "d", Desc: "done"}, {Key: "r", Desc: "read"}, {Key: "o", Desc: "browser"}, filterHint, {Key: "R", Desc: "refresh"}}
}

// View draws the screen as one titled panel.
func (m inboxModel) View(width, height int) string {
	return theme.Panel(theme.Sanitize(m.Title()), m.content(width-2, height-2), width, height, true)
}

func (m inboxModel) content(width, height int) string {
	switch {
	case m.loading && len(m.all) == 0:
		return emptyState("Loading notifications…")
	case m.err != nil && len(m.all) == 0:
		return loadErrorState("notifications", m.err, "press R to retry")
	case len(m.all) == 0:
		return emptyState("Inbox zero. Nothing needs you right now.")
	case len(m.items) == 0:
		return m.filter.noMatches("notifications")
	}
	lines := m.renderLines(width)
	start := m.windowStart(height) // the offset is kept in Update; this only guards a stale height
	end := min(start+height, len(lines))
	out := make([]string, 0, end-start)
	for _, l := range lines[start:end] {
		out = append(out, l.text)
	}
	return strings.Join(out, "\n")
}

type inboxLine struct {
	text string
	item int // index into items, -1 for group headers
}

func (m inboxModel) renderLines(width int) []inboxLine {
	var lines []inboxLine
	group := ""
	now := m.deps.now()
	for i, n := range m.items {
		if g := groupOf(n.Reason); g != group {
			group = g
			lines = append(lines, inboxLine{text: theme.Key.Bold(true).Render("▾ " + label(g)), item: -1})
		}
		marker := theme.Muted.Render("○")
		if n.Unread {
			marker = theme.Accent.Render("●")
		}
		number := ""
		if n.Number > 0 {
			number = typeGlyph(n.Type) + fmt.Sprint(n.Number)
		}
		row := columns(width-2, []string{
			marker,
			theme.Sanitize(n.Repo.String()),
			theme.Good.Render(number),
			theme.Sanitize(n.Title),
			theme.Muted.Render(relTime(now, n.UpdatedAt)),
		}, []int{1, 26, 8, 0, 6})
		if i == m.cursor.pos {
			row = theme.Highlight(row, width-2)
		}
		lines = append(lines, inboxLine{text: " " + row, item: i})
	}
	return lines
}

func typeGlyph(t string) string {
	switch t {
	case "PullRequest":
		return "⇅"
	case "Issue":
		return "◎"
	default:
		return "#"
	}
}

func groupOf(reason string) string {
	if _, ok := reasonLabels[reason]; ok {
		return reason
	}
	return "other"
}

func label(group string) string {
	if l, ok := reasonLabels[group]; ok {
		return l
	}
	return "other"
}

func sortByGroup(items []github.Notification) []github.Notification {
	rank := func(reason string) int {
		for i, r := range reasonOrder {
			if r == reason {
				return i
			}
		}
		return len(reasonOrder)
	}
	out := append([]github.Notification(nil), items...)
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := rank(out[i].Reason), rank(out[j].Reason)
		if ri != rj {
			return ri < rj
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}
