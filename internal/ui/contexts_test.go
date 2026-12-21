package ui

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yesoreyeram/lazygh/internal/auth"
	"github.com/yesoreyeram/lazygh/internal/github"
)

// fakeContexts serves a fixed host list and a client per host with a token.
type fakeContexts struct {
	mu        sync.Mutex
	hosts     []string
	clients   map[string]github.Client
	connected []string
}

func (f *fakeContexts) Hosts(string) []string { return f.hosts }

func (f *fakeContexts) Connect(host string) (github.Client, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.connected = append(f.connected, host)
	if c, ok := f.clients[host]; ok {
		return c, nil
	}
	return nil, fmt.Errorf("%w for %s: run `gh auth login --hostname %s`", auth.ErrNoToken, host, host)
}

func newContextsHarness(t *testing.T, contexts *fakeContexts) *harness {
	t.Helper()
	return newHarness(t, sampleFake(), func(d *Deps) { d.Contexts = contexts })
}

func (h *harness) next() (Switch, bool) {
	return h.app.(App).Next()
}

func TestContextsListHostsAndMarkTheCurrentOne(t *testing.T) {
	h := newContextsHarness(t, &fakeContexts{hosts: []string{"ghe.example.com", "github.com"}})
	h.command("ctx")
	h.assertView("Contexts (2)", "ghe.example.com", "● github.com", "current", "enter switch host", "<ctx>")
	// The cursor starts on the current host; enter there doesn't reconnect.
	h.key("enter")
	h.assertView("already on github.com")
	if _, ok := h.next(); ok || h.quit {
		t.Error("enter on the current host switched")
	}
	h.key("esc")
	h.assertView("Inbox (2 unread)")
}

func TestContextsAddTheCurrentHostWhenGhDoesNotKnowIt(t *testing.T) {
	h := newContextsHarness(t, &fakeContexts{hosts: []string{"ghe.example.com"}})
	h.command("ctx")
	h.assertView("Contexts (2)", "● github.com")
}

func TestContextsSwitchQuitsToStartTheNewHost(t *testing.T) {
	ghe := &github.Fake{}
	contexts := &fakeContexts{hosts: []string{"ghe.example.com", "github.com"}, clients: map[string]github.Client{"ghe.example.com": ghe}}
	h := newContextsHarness(t, contexts)
	h.command("ctx")
	h.key("k")
	h.key("enter")
	next, ok := h.next()
	if !ok || !h.quit {
		t.Fatal("choosing another host did not end the program to switch")
	}
	if next.Host != "ghe.example.com" || next.Client != ghe {
		t.Errorf("next = %+v", next)
	}
}

func TestContextsCommandArgumentSwitchesDirectly(t *testing.T) {
	ghe := &github.Fake{}
	contexts := &fakeContexts{clients: map[string]github.Client{"ghe.example.com": ghe}}
	h := newContextsHarness(t, contexts)
	h.command("ctx https://GHE.example.com/")
	if next, ok := h.next(); !ok || next.Host != "ghe.example.com" {
		t.Errorf("next = %+v, %v; want ghe.example.com", next, ok)
	}
}

func TestContextsRejectInvalidHostArguments(t *testing.T) {
	contexts := &fakeContexts{}
	h := newContextsHarness(t, contexts)
	h.command("ctx github.com@evil.example")
	h.assertView("invalid GitHub host", "use :ctx host")
	if strings.Contains(h.view(), "evil.example") {
		t.Error("the refused host was echoed")
	}
	if len(contexts.connected) > 0 {
		t.Errorf("connected to %v", contexts.connected)
	}
}

func TestContextsReportAHostWithoutToken(t *testing.T) {
	h := newContextsHarness(t, &fakeContexts{hosts: []string{"ghe.example.com", "github.com"}})
	h.command("ctx")
	h.key("k")
	h.key("enter")
	if _, ok := h.next(); ok || h.quit {
		t.Fatal("switched to a host without a token")
	}
	h.assertView("switch to ghe.example.com", "gh auth login --hostname ghe.example.com")
	// The program keeps running on the current host and the list stays usable.
	h.assertView("● github.com", "Contexts (2)")
}

func TestContextsSecondEnterWaitsForTheFirstConnection(t *testing.T) {
	h := newContextsHarness(t, &fakeContexts{hosts: []string{"a.example.com", "github.com"}})
	h.command("ctx")
	a := h.app.(App)
	m, first := a.ctx.connect("a.example.com")
	if first == nil || m.connecting != "a.example.com" {
		t.Fatal("connect did not start")
	}
	if _, second := m.connect("b.example.com"); second != nil {
		t.Error("a second connect started while the first was running")
	}
	a.ctx = m
	h.app = a
	h.assertView("connecting…")
}

func TestContextsBlockedByPendingReview(t *testing.T) {
	contexts := &fakeContexts{clients: map[string]github.Client{"ghe.example.com": &github.Fake{}}}
	h := newContextsHarness(t, contexts)
	h.key("enter")
	h.key("j")
	h.key("c")
	h.typeText("note")
	h.key("ctrl+s")
	h.command("ctx ghe.example.com")
	h.assertView(pendingReviewStatus)
	if _, ok := h.next(); ok || len(contexts.connected) > 0 {
		t.Error(":ctx discarded a pending review")
	}
}

func TestContextsUnavailableWithoutSource(t *testing.T) {
	h := newHarness(t, sampleFake())
	h.command("ctx")
	h.assertView("switching hosts isn't available")
}

func TestContextsViewAtSmallAndLargeSizes(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {200, 50}} {
		h := newContextsHarness(t, &fakeContexts{hosts: []string{"ghe.example.com", "github.com"}})
		h.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		h.command("ctx")
		lines := strings.Split(h.view(), "\n")
		if len(lines) != size[1] {
			t.Errorf("%v: %d lines", size, len(lines))
		}
		h.assertView("Contexts (2)", "● github.com", "current", "<ctx>")
		if testing.Verbose() {
			t.Logf("%dx%d\n%s", size[0], size[1], h.view())
		}
	}
}
