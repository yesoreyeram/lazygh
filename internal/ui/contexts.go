package ui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/yesoreyeram/lazygh/internal/github"
	"github.com/yesoreyeram/lazygh/internal/ui/theme"
)

// Contexts lists the hosts lazygh can switch to and connects to one (AUTH-FR-06). Both read
// gh's config and may read the OS keyring, so the UI only calls them inside tea.Cmds.
type Contexts interface {
	// Hosts returns the valid hosts gh has credentials for, current among them.
	Hosts(current string) []string
	// Connect resolves the token for host and returns a client for it. It never uses a
	// token meant for another host.
	Connect(host string) (github.Client, error)
}

// Switch is the context chosen with :ctx. The program ends and main starts a fresh one on it,
// so no reply from the previous host can reach the new session.
type Switch struct {
	Host   string
	Client github.Client
}

type ctxHostsMsg struct {
	hosts []string
}

type ctxConnectedMsg struct {
	host   string
	client github.Client
	err    error
}

// ctxModel is the :ctx screen: the hosts lazygh can switch to.
type ctxModel struct {
	deps   Deps
	hosts  []string
	cursor listCursor
	loaded bool
	// connecting is the host whose token is being resolved; further switches wait for it.
	connecting string
	height     int
}

func newContexts(deps Deps) ctxModel {
	return ctxModel{deps: deps}
}

// load reads the hosts off the UI goroutine.
func (m ctxModel) load() tea.Cmd {
	deps := m.deps
	return func() tea.Msg {
		return ctxHostsMsg{hosts: deps.Contexts.Hosts(deps.Host)}
	}
}

// connect resolves host's token and builds its client off the UI goroutine. The host has been
// validated by the caller.
func (m ctxModel) connect(host string) (ctxModel, tea.Cmd) {
	if m.connecting != "" {
		return m, nil
	}
	m.connecting = host
	contexts := m.deps.Contexts
	return m, func() tea.Msg {
		client, err := contexts.Connect(host)
		return ctxConnectedMsg{host: host, client: client, err: err}
	}
}

func (m ctxModel) resize(height int) ctxModel {
	m.height = height
	m.cursor.window(m.visibleRows())
	return m
}

func (m ctxModel) visibleRows() int {
	return listRows(m.height, 1)
}

func (m ctxModel) Update(msg tea.Msg) (ctxModel, tea.Cmd) {
	m, cmd := m.update(msg)
	m.cursor.window(m.visibleRows())
	return m, cmd
}

func (m ctxModel) update(msg tea.Msg) (ctxModel, tea.Cmd) {
	switch msg := msg.(type) {
	case ctxHostsMsg:
		m.hosts, m.loaded = msg.hosts, true
		if !slices.Contains(m.hosts, m.deps.Host) {
			m.hosts = append([]string{m.deps.Host}, m.hosts...)
		}
		m.cursor.pos = max(slices.Index(m.hosts, m.deps.Host), 0)
		return m, nil
	case ctxConnectedMsg:
		m.connecting = ""
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg.String())
	}
	return m, nil
}

func (m ctxModel) handleKey(key string) (ctxModel, tea.Cmd) {
	if m.cursor.handleKey(key, len(m.hosts), m.visibleRows()) {
		return m, nil
	}
	switch key {
	case "R":
		return m, m.load()
	case "enter":
		if len(m.hosts) == 0 {
			return m, nil
		}
		host := m.hosts[m.cursor.pos]
		if host == m.deps.Host {
			return m, infoStatus("already on " + theme.Sanitize(host))
		}
		return m.connect(host)
	}
	return m, nil
}

func (m ctxModel) Hints() []theme.Hint {
	return []theme.Hint{{Key: "enter", Desc: "switch host"}, {Key: "R", Desc: "refresh"}, {Key: "esc", Desc: "back"}}
}

func (m ctxModel) View(width, height int) string {
	title := "Contexts"
	if m.loaded {
		title += fmt.Sprintf(" (%d)", len(m.hosts))
	}
	return theme.Panel(title, m.content(width-2, height-2), width, height, true)
}

func (m ctxModel) content(width, height int) string {
	if !m.loaded {
		return emptyState("Loading hosts…")
	}
	widths := []int{1, 0, 14}
	lines := []string{" " + theme.Muted.Render(columns(width-2, []string{" ", "HOST", "STATE"}, widths))}
	cursor := m.cursor
	start := cursor.window(height - 1)
	end := min(start+height-1, len(m.hosts))
	for i := start; i < end; i++ {
		lines = append(lines, " "+m.row(i, width-2, widths))
	}
	return strings.Join(lines, "\n")
}

// row draws one host. The current and connecting hosts are named in words, not only by colour.
func (m ctxModel) row(i, width int, widths []int) string {
	host := m.hosts[i]
	marker, name, state := " ", theme.Text.Render(theme.Sanitize(host)), ""
	switch host {
	case m.deps.Host:
		marker, name, state = theme.Good.Render("●"), theme.Good.Render(theme.Sanitize(host)), theme.Good.Render("current")
	case m.connecting:
		state = theme.Key.Render("connecting…")
	}
	row := columns(width, []string{marker, name, state}, widths)
	if i == m.cursor.pos {
		row = theme.Highlight(row, width)
	}
	return row
}
