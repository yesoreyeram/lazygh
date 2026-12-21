package ui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yesoreyeram/lazygh/internal/github"
)

var testNow = time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

// harness drives the App like a terminal would: it sends messages to Update and runs the
// returned commands, feeding their messages back. Commands that don't finish quickly (cursor
// blink timers) are dropped.
type harness struct {
	t      *testing.T
	app    tea.Model
	fake   *github.Fake
	opened []string
	quit   bool
}

// newHarness starts the app on github.com with fake; options adjust its dependencies.
func newHarness(t *testing.T, fake *github.Fake, options ...func(*Deps)) *harness {
	t.Helper()
	h := &harness{t: t, fake: fake}
	deps := Deps{
		Client:  fake,
		Host:    "github.com",
		Now:     func() time.Time { return testNow },
		OpenURL: func(u string) error { h.opened = append(h.opened, u); return nil },
	}
	for _, option := range options {
		option(&deps)
	}
	app := New(deps, "test")
	h.app = app
	h.run(app.Init(), 0)
	h.send(tea.WindowSizeMsg{Width: 140, Height: 40})
	return h
}

func (h *harness) send(msg tea.Msg) {
	h.t.Helper()
	m, cmd := h.app.Update(msg)
	h.app = m
	h.run(cmd, 0)
}

func (h *harness) run(cmd tea.Cmd, depth int) {
	if cmd == nil || depth > 8 {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(100 * time.Millisecond):
		return
	}
	switch msg := msg.(type) {
	case nil:
	case tea.BatchMsg:
		for _, c := range msg {
			h.run(c, depth+1)
		}
	case tea.QuitMsg:
		h.quit = true
	default:
		m, next := h.app.Update(msg)
		h.app = m
		h.run(next, depth+1)
	}
}

func (h *harness) key(k string) {
	h.t.Helper()
	h.send(keyMsg(k))
}

func (h *harness) typeText(s string) {
	h.t.Helper()
	for _, r := range s {
		h.send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func keyMsg(k string) tea.KeyPressMsg {
	switch k {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "ctrl+s":
		return tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	}
	r := []rune(k)[0]
	return tea.KeyPressMsg{Code: r, Text: k}
}

func (h *harness) view() string {
	return ansi.Strip(h.app.View().Content)
}

func (h *harness) assertView(want ...string) {
	h.t.Helper()
	v := h.view()
	for _, w := range want {
		if !strings.Contains(v, w) {
			h.t.Errorf("view does not contain %q:\n%s", w, v)
		}
	}
}

const testPatch = "@@ -1,3 +1,4 @@\n package main\n-var x = 1\n+var x = 2\n+var y = 3\n func main() {}"

func sampleFake() *github.Fake {
	repo := github.Repo{Owner: "o", Name: "r"}
	return &github.Fake{
		ViewerResult:  github.Viewer{Login: "sriram"},
		GrantedScopes: []string{"repo", "read:org", "notifications"},
		Rate:          github.RateLimit{Limit: 5000, Remaining: 4812, Known: true},
		Inbox: []github.Notification{
			{ID: "1", Repo: repo, Reason: "mention", Type: "Issue", Title: "Mentioned here", Number: 7, Unread: true, UpdatedAt: testNow.Add(-time.Hour)},
			{ID: "2", Repo: repo, Reason: "review_requested", Type: "PullRequest", Title: "Fix panel \x1b]0;pwned\x07render", Number: 42, Unread: true, UpdatedAt: testNow.Add(-2 * time.Hour)},
		},
		ReviewQueue: []github.PullRequest{{Repo: repo, Number: 42, Title: "Fix panel render", Author: "alice", UpdatedAt: testNow.Add(-2 * time.Hour)}},
		Authored:    []github.PullRequest{{Repo: repo, Number: 50, Title: "My change", Author: "sriram", Draft: true}},
		Details: map[int]github.PullRequestDetail{42: {
			PullRequest: github.PullRequest{Repo: repo, Number: 42, Title: "Fix panel render", Author: "alice"},
			HeadSHA:     "abc1234def", Additions: 2, Deletions: 1,
		}},
		Files: map[int][]github.ChangedFile{42: {
			{Filename: "main.go", Status: "modified", Additions: 2, Deletions: 1, Patch: testPatch},
			{Filename: "logo.png", Status: "added"},
		}},
	}
}

func TestInboxGroupsAndSanitizes(t *testing.T) {
	h := newHarness(t, sampleFake())
	h.assertView("lazygh", "github.com · sriram", "API 4812/5000", "Inbox (2 unread)", "▾ review requested", "▾ mentioned", "Fix panel render")
	v := h.view()
	if strings.Index(v, "review requested") > strings.Index(v, "mentioned") {
		t.Error("review requests should be listed before mentions")
	}
	if raw := h.app.View().Content; strings.Contains(raw, "\x1b]0;") || strings.Contains(raw, "pwned") {
		t.Error("terminal escape from a remote title reached the screen")
	}
}

func TestInboxActions(t *testing.T) {
	h := newHarness(t, sampleFake())
	h.key("r") // first row: the review request (id 2)
	h.key("d")
	if !contains(h.fake.Calls, "MarkThreadRead 2") || !contains(h.fake.Calls, "MarkThreadDone 2") {
		t.Fatalf("calls = %v", h.fake.Calls)
	}
	h.assertView("Inbox (1 unread)", "marked done")
	if strings.Contains(h.view(), "Fix panel render") {
		t.Error("done thread is still listed")
	}
	h.key("o")
	if len(h.opened) != 1 || h.opened[0] != "https://github.com/o/r/issues/7" {
		t.Errorf("opened %v", h.opened)
	}
	h.key("enter")
	h.assertView("only pull requests open in review")
}

func TestReviewFlowSubmitsOneReview(t *testing.T) {
	h := newHarness(t, sampleFake())
	h.key("enter") // open PR 42 from the inbox
	h.assertView("o/r#42", "main.go · +2 −1 · file 1/2", "+var x = 2", "Files 2")

	// Cursor starts on the first commentable row (context line 1). Move to the removed line.
	h.key("j")
	h.key("c")
	h.typeText("why remove?")
	h.key("ctrl+s")
	// Next row: the first added line; suggest a change.
	h.key("j")
	h.key("s")
	h.key("ctrl+s")
	h.assertView("2 pending comment(s)", "│ why remove?")

	h.key("S")
	h.key("tab") // Comment → Approve (S preselects Comment when drafts exist)
	h.key("tab") // → Request changes
	h.key("ctrl+s")
	h.assertView("request changes needs a summary")
	if len(h.fake.Submitted) != 0 {
		t.Fatal("submitted without a summary")
	}
	h.typeText("Please keep x")
	h.key("ctrl+s")

	if len(h.fake.Submitted) != 1 {
		t.Fatalf("submitted %d reviews", len(h.fake.Submitted))
	}
	got := h.fake.Submitted[0]
	if got.Event != github.EventRequestChanges || got.CommitID != "abc1234def" || got.Body != "Please keep x" {
		t.Errorf("submission = %+v", got)
	}
	want := []github.ReviewComment{
		{Path: "main.go", Line: 2, Side: github.SideLeft, Body: "why remove?"},
		{Path: "main.go", Line: 2, Side: github.SideRight, Body: "```suggestion\nvar x = 2\n```"},
	}
	if len(got.Comments) != len(want) {
		t.Fatalf("comments = %+v", got.Comments)
	}
	for i := range want {
		if got.Comments[i] != want[i] {
			t.Errorf("comment %d = %+v, want %+v", i, got.Comments[i], want[i])
		}
	}
	h.assertView("Requested changes on o/r#42 with 2 comment(s)", "<inbox>")
}

func TestReviewGuards(t *testing.T) {
	h := newHarness(t, sampleFake())
	h.key("enter")
	h.key("g") // hunk header
	h.key("c")
	h.assertView("this line can't take a comment")

	h.key("j")
	h.key("c")
	h.typeText("note")
	h.key("ctrl+s")
	h.key("esc")
	h.assertView("1 pending comment(s) will be discarded")
	h.send(tea.KeyPressMsg{Code: ':', Text: ":"})
	h.typeText("prs")
	h.key("enter")
	h.assertView("submit (S) or discard (esc) your pending review first")

	h.key("x")
	h.key("esc")
	h.assertView("Inbox (2 unread)")

	h.key("enter")
	h.key("]")
	h.assertView("logo.png", "No diff to show: binary file or too large")
}

func TestPRListsAndCommands(t *testing.T) {
	h := newHarness(t, sampleFake())
	h.send(tea.KeyPressMsg{Code: ':', Text: ":"})
	h.typeText("prs")
	h.key("enter")
	h.assertView("review requested (1)", "alice", "<prs>")
	h.key("tab")
	h.assertView("authored by you (1)", "draft · My change")
	if !contains(h.fake.Calls, "PullRequests authored") {
		t.Errorf("calls = %v", h.fake.Calls)
	}
	h.key("o")
	if len(h.opened) != 1 || h.opened[0] != "https://github.com/o/r/pull/50" {
		t.Errorf("opened %v", h.opened)
	}

	h.send(tea.KeyPressMsg{Code: ':', Text: ":"})
	h.typeText("bogus")
	h.key("enter")
	h.assertView(`unknown command "bogus"`)

	h.key("?")
	h.assertView("Help", "This screen", "Everywhere")
	h.key("?")
	h.key("q")
	if !h.quit {
		t.Error("q should quit from a top-level screen")
	}
}

func TestMissingScopesAndErrors(t *testing.T) {
	fake := sampleFake()
	fake.GrantedScopes = []string{"repo"}
	h := newHarness(t, fake)
	h.assertView("Token is missing scopes: read:org")

	failing := sampleFake()
	failing.Err = errors.New("boom")
	h = newHarness(t, failing)
	h.assertView("Couldn't load notifications: boom", "Sign-in check failed: boom")
}

func TestSmallTerminal(t *testing.T) {
	h := newHarness(t, sampleFake())
	h.send(tea.WindowSizeMsg{Width: 40, Height: 10})
	h.assertView("Terminal too small")
	h.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	for i, line := range strings.Split(h.view(), "\n") {
		if w := ansi.StringWidth(line); w > 80 {
			t.Errorf("line %d is %d cells wide at 80×24", i, w)
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
