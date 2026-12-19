package ui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/yesoreyeram/lazygh/internal/github"
	"github.com/yesoreyeram/lazygh/internal/ui/theme"
)

type prList struct {
	all     []github.PullRequest
	items   []github.PullRequest // the ones the filter shows
	cursor  listCursor
	loading bool
	loaded  bool
	loadGen int // the request whose reply counts; replies to superseded ones are dropped
	err     error
}

type prsModel struct {
	deps  Deps
	query github.PRQuery
	lists map[github.PRQuery]*prList
	// filter applies to both lists, so tab compares them under the same query.
	filter listFilter
	// publicOnly is set when the token lacks the repo scope: search then only finds pull
	// requests in public repositories, and the list says so (SEC-FR-05).
	publicOnly bool
	height     int // rows of the screen body, set by resize
}

func newPRs(deps Deps) prsModel {
	return prsModel{
		deps:  deps,
		query: github.PRReviewRequested,
		lists: map[github.PRQuery]*prList{github.PRReviewRequested: {}, github.PRAuthored: {}},
	}
}

// load fetches list q again, superseding any request of that list still on its way, so an
// older answer (say, from before a review was submitted) can't replace a newer one. The lists
// are shared pointers, so the generation persists in the model.
func (m prsModel) load(q github.PRQuery) tea.Cmd {
	l := m.lists[q]
	l.loading = true
	l.loadGen++
	deps, msg := m.deps, prsLoadedMsg{query: q, gen: l.loadGen}
	return func() tea.Msg {
		ctx, cancel := deps.ctx()
		defer cancel()
		msg.items, msg.err = deps.Client.PullRequests(ctx, q)
		return msg
	}
}

// ensureLoaded starts loading the current list the first time it is shown.
func (m prsModel) ensureLoaded() tea.Cmd {
	l := m.lists[m.query]
	if l.loaded || l.loading {
		return nil
	}
	return m.load(m.query)
}

// resize records the body height so scrolling keeps its viewport between frames.
func (m prsModel) resize(height int) prsModel {
	m.height = height
	m.scroll()
	return m
}

// visibleRows is how many pull requests fit under the column header and the scope note.
func (m prsModel) visibleRows() int {
	chrome := 1
	if m.publicOnly {
		chrome++
	}
	return listRows(m.height, chrome)
}

// scroll keeps the selection of every list inside the viewport. The lists are shared pointers,
// so the offsets persist in the model.
func (m prsModel) scroll() {
	for _, l := range m.lists {
		l.cursor.window(m.visibleRows())
	}
}

func (m prsModel) Update(msg tea.Msg) (prsModel, tea.Cmd) {
	m, cmd := m.update(msg)
	m.scroll()
	return m, cmd
}

func (m prsModel) update(msg tea.Msg) (prsModel, tea.Cmd) {
	switch msg := msg.(type) {
	case prsLoadedMsg:
		l := m.lists[msg.query]
		if msg.gen != l.loadGen {
			return m, nil // a reply to a superseded request
		}
		l.loading, l.loaded, l.err = false, true, msg.err
		if msg.err != nil {
			return m, refreshFailed("pull requests", msg.err, len(l.all) > 0)
		}
		l.all = msg.items
		l.applyFilter(m.filter)
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg.String())
	}
	return m, nil
}

func (m prsModel) handleKey(key string) (prsModel, tea.Cmd) {
	l := m.lists[m.query]
	if l.cursor.handleKey(key, len(l.items), m.visibleRows()) {
		return m, nil
	}
	switch key {
	case "tab":
		if m.query == github.PRReviewRequested {
			m.query = github.PRAuthored
		} else {
			m.query = github.PRReviewRequested
		}
		return m, m.ensureLoaded()
	case "R":
		return m, m.load(m.query)
	}
	pr, ok := m.selected()
	if !ok {
		return m, nil
	}
	switch key {
	case "enter":
		return m, func() tea.Msg { return openReviewMsg{repo: pr.Repo, number: pr.Number} }
	case "o":
		return m, m.deps.openURLCmd(m.deps.webURL(pr.Repo, "pull", pr.Number))
	}
	return m, nil
}

// setFilter narrows both lists to the pull requests matching query and selects their first.
func (m prsModel) setFilter(query string) prsModel {
	if query == m.filter.query {
		return m
	}
	m.filter = newListFilter(query)
	for _, l := range m.lists {
		l.cursor = listCursor{}
		l.applyFilter(m.filter)
	}
	return m
}

// applyFilter recomputes the shown pull requests from all of them.
func (l *prList) applyFilter(f listFilter) {
	l.items = filterItems(l.all, f, prFields)
	l.cursor.clamp(len(l.items))
}

// prFields are the texts of a pull request row the filter searches.
func prFields(pr github.PullRequest) []string {
	fields := []string{pr.Repo.String(), fmt.Sprintf("#%d", pr.Number), pr.Title, pr.Author}
	if pr.Draft {
		fields = append(fields, "draft")
	}
	return fields
}

// selected returns the pull request under the cursor in the current list.
func (m prsModel) selected() (github.PullRequest, bool) {
	l := m.lists[m.query]
	if len(l.items) == 0 {
		return github.PullRequest{}, false
	}
	return l.items[l.cursor.pos], true
}

func (m prsModel) Title() string {
	l := m.lists[m.query]
	which := "review requested"
	if m.query == github.PRAuthored {
		which = "authored by you"
	}
	return fmt.Sprintf("Pull requests · %s (%d)", which, len(l.all)) + m.filter.titleSuffix(len(l.items), len(l.all))
}

func (m prsModel) Hints() []theme.Hint {
	return []theme.Hint{{Key: "enter", Desc: "review"}, {Key: "tab", Desc: "requested/authored"}, {Key: "o", Desc: "browser"}, filterHint, {Key: "R", Desc: "refresh"}}
}

// View draws the screen as one titled panel.
func (m prsModel) View(width, height int) string {
	return theme.Panel(theme.Sanitize(m.Title()), m.content(width-2, height-2), width, height, true)
}

func (m prsModel) content(width, height int) string {
	if !m.publicOnly {
		return m.listContent(width, height)
	}
	note := " " + theme.Key.Render("! ") + theme.Muted.Render("Public repos only: token lacks the repo scope · gh auth refresh -s repo")
	return theme.Truncate(note, width) + "\n" + m.listContent(width, height-1)
}

func (m prsModel) listContent(width, height int) string {
	l := m.lists[m.query]
	switch {
	case !l.loaded && l.err == nil:
		return emptyState("Loading pull requests…")
	case l.err != nil && len(l.all) == 0:
		return loadErrorState("pull requests", l.err, "press R to retry")
	case len(l.all) == 0:
		if m.query == github.PRAuthored {
			return emptyState("You have no open pull requests.")
		}
		return emptyState("No reviews waiting on you.")
	case len(l.items) == 0:
		return m.filter.noMatches("pull requests")
	}
	widths := []int{26, 7, 0, 14, 5}
	header := " " + theme.Muted.Render(columns(width-2, []string{"REPO", "#", "TITLE", "AUTHOR", "AGE"}, widths))
	lines := []string{header}
	cursor := l.cursor // the offset is kept in Update; this only guards a stale height
	start := cursor.window(height - 1)
	end := min(start+height-1, len(l.items))
	now := m.deps.now()
	for i := start; i < end; i++ {
		pr := l.items[i]
		number := theme.Good.Render(fmt.Sprint(pr.Number))
		title := theme.Sanitize(pr.Title)
		if pr.Draft {
			number = theme.Muted.Render(fmt.Sprint(pr.Number))
			title = theme.Muted.Render("draft · ") + title
		}
		row := columns(width-2, []string{
			theme.Sanitize(pr.Repo.String()), number, title,
			theme.Sanitize(pr.Author), theme.Muted.Render(relTime(now, pr.UpdatedAt)),
		}, widths)
		if i == l.cursor.pos {
			row = theme.Highlight(row, width-2)
		}
		lines = append(lines, " "+row)
	}
	return strings.Join(lines, "\n")
}
