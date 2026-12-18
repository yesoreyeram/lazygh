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
	deps    Deps
	items   []github.Notification // sorted by group, then newest first
	cursor  listCursor
	loading bool
	err     error
}

func newInbox(deps Deps) inboxModel {
	return inboxModel{deps: deps, loading: true}
}

func (m inboxModel) load() tea.Cmd {
	deps := m.deps
	return func() tea.Msg {
		ctx, cancel := deps.ctx()
		defer cancel()
		items, err := deps.Client.Notifications(ctx)
		return inboxLoadedMsg{items: items, err: err}
	}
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

func (m inboxModel) Update(msg tea.Msg) (inboxModel, tea.Cmd) {
	switch msg := msg.(type) {
	case inboxLoadedMsg:
		m.loading, m.err = false, msg.err
		if msg.err != nil {
			// With items on screen the panel keeps them, so the failure goes to the footer.
			return m, refreshFailed("notifications", msg.err, len(m.items) > 0)
		}
		m.items = sortByGroup(msg.items)
		m.cursor.clamp(len(m.items))
		return m, nil
	case threadActionMsg:
		return m.applyThreadAction(msg)
	case tea.KeyPressMsg:
		return m.handleKey(msg.String())
	}
	return m, nil
}

func (m inboxModel) applyThreadAction(msg threadActionMsg) (inboxModel, tea.Cmd) {
	if msg.err != nil {
		return m, errStatus(msg.err)
	}
	for i, n := range m.items {
		if n.ID != msg.id {
			continue
		}
		if msg.done {
			m.items = append(m.items[:i:i], m.items[i+1:]...)
			m.cursor.clamp(len(m.items))
			return m, infoStatus("marked done")
		}
		m.items[i].Unread = false
		return m, infoStatus("marked read")
	}
	return m, nil
}

func (m inboxModel) handleKey(key string) (inboxModel, tea.Cmd) {
	if m.cursor.handleKey(key, len(m.items), 10) {
		return m, nil
	}
	if key == "R" {
		m.loading = true
		return m, m.load()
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
	for _, n := range m.items {
		if n.Unread {
			unread++
		}
	}
	return fmt.Sprintf("Inbox (%d unread)", unread)
}

func (m inboxModel) Hints() []theme.Hint {
	return []theme.Hint{{Key: "enter", Desc: "review"}, {Key: "d", Desc: "done"}, {Key: "r", Desc: "read"}, {Key: "o", Desc: "browser"}, {Key: "R", Desc: "refresh"}}
}

// View draws the screen as one titled panel.
func (m inboxModel) View(width, height int) string {
	return theme.Panel(m.Title(), m.content(width-2, height-2), width, height, true)
}

func (m inboxModel) content(width, height int) string {
	switch {
	case m.loading && len(m.items) == 0:
		return emptyState("Loading notifications…")
	case m.err != nil && len(m.items) == 0:
		return loadErrorState("notifications", m.err, "press R to retry")
	case len(m.items) == 0:
		return emptyState("Inbox zero. Nothing needs you right now.")
	}
	lines := m.renderLines(width)
	// Keep the selected row visible: find its line and scroll a window of lines around it.
	selectedLine := 0
	for i, l := range lines {
		if l.item == m.cursor.pos {
			selectedLine = i
			break
		}
	}
	lc := listCursor{pos: selectedLine, offset: m.cursor.offset}
	start := lc.window(height)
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
