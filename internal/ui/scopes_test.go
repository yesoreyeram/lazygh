package ui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yesoreyeram/lazygh/internal/github"
)

func scopeErr(needed ...string) error {
	return &github.ScopeError{Needed: needed, Err: errors.New("HTTP 403: refused")}
}

func TestMissingScopeDegradesEachFeature(t *testing.T) {
	tests := []struct {
		name   string
		method string
		err    error
		keys   []string
		want   []string
	}{
		{
			name:   "inbox explains the scope and how to grant it",
			method: "Notifications",
			err:    scopeErr("notifications", "repo"),
			want: []string{
				"Can't show notifications: the token lacks the notifications or repo scope.",
				"Grant it with: gh auth refresh -s notifications",
				"Then press R to retry.",
			},
		},
		{
			name:   "pull request list",
			method: "PullRequests",
			err:    scopeErr("repo"),
			keys:   []string{":", "p", "r", "s", "enter"},
			want:   []string{"Can't show pull requests: the token lacks the repo scope.", "Grant it with: gh auth refresh -s repo"},
		},
		{
			name:   "pull request review",
			method: "PullRequest",
			err:    scopeErr("repo"),
			keys:   []string{"enter"},
			want:   []string{"Can't show the pull request: the token lacks the repo scope.", "Then press R to retry or esc to go back."},
		},
		{
			name:   "other errors keep their message",
			method: "Notifications",
			err:    errors.New("connection reset"),
			want:   []string{"Couldn't load notifications: connection reset  ·  press R to retry"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := sampleFake()
			if tt.method == "Notifications" {
				fake.Inbox = nil
			}
			fake.MethodErrs = map[string]error{tt.method: tt.err}
			h := newHarness(t, fake)
			for _, k := range tt.keys {
				h.key(k)
			}
			h.assertView(tt.want...)
			if strings.Contains(h.view(), "HTTP 403") {
				t.Error("the raw API error should be replaced by the scope message")
			}
		})
	}
}

func TestRefusedSubmitKeepsTheDraft(t *testing.T) {
	fake := sampleFake()
	fake.MethodErrs = map[string]error{"SubmitReview": scopeErr("repo")}
	h := newHarness(t, fake)
	h.key("enter")
	h.key("c")
	h.typeText("nit")
	h.key("ctrl+s")
	h.key("S")
	h.typeText("looks fine")
	h.key("ctrl+s")
	h.assertView("token lacks the repo scope; run gh auth refresh -s repo · your draft is kept", "1 pending comment(s)")

	fake.MethodErrs = nil
	h.key("ctrl+s")
	if len(fake.Submitted) != 1 || len(fake.Submitted[0].Comments) != 1 {
		t.Fatalf("retry after granting the scope should send the kept draft, got %+v", fake.Submitted)
	}
}

func TestRefusedThreadActionShowsScope(t *testing.T) {
	fake := sampleFake()
	fake.MethodErrs = map[string]error{"MarkThreadDone": scopeErr("notifications")}
	h := newHarness(t, fake)
	h.key("d")
	h.assertView("✗ token lacks the notifications scope; run gh auth refresh -s notifications")
}

func TestPRListNotesPublicOnlyWithoutRepoScope(t *testing.T) {
	tests := []struct {
		name    string
		granted []string
		note    bool
	}{
		{name: "public_repo only", granted: []string{"public_repo", "read:org", "notifications"}, note: true},
		{name: "repo granted", granted: []string{"repo", "read:org"}, note: false},
		{name: "fine-grained token reports no scopes", granted: nil, note: false},
	}
	const note = "Public repos only: token lacks the repo scope · gh auth refresh -s repo"
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := sampleFake()
			fake.GrantedScopes = tt.granted
			h := newHarness(t, fake)
			h.key(":")
			h.typeText("prs")
			h.key("enter")
			h.assertView("o/r", "Fix panel render")
			if got := strings.Contains(h.view(), note); got != tt.note {
				t.Errorf("note shown = %v, want %v:\n%s", got, tt.note, h.view())
			}
		})
	}
}

func TestScopeMessagesFitAt80x24(t *testing.T) {
	fake := sampleFake()
	fake.Inbox = nil
	fake.GrantedScopes = []string{"public_repo"}
	fake.MethodErrs = map[string]error{"Notifications": scopeErr("notifications", "repo")}
	h := newHarness(t, fake)
	h.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	assertFits(t, h, 80)
	h.assertView("Grant it with: gh auth refresh -s notifications")
	h.key(":")
	h.typeText("prs")
	h.key("enter")
	assertFits(t, h, 80)
	h.assertView("Public repos only: token lacks the repo scope · gh auth refresh -s repo", "Fix panel render")
}

func assertFits(t *testing.T, h *harness, width int) {
	t.Helper()
	for i, line := range strings.Split(h.view(), "\n") {
		if w := ansi.StringWidth(line); w > width {
			t.Errorf("line %d is %d cells wide, more than %d", i, w, width)
		}
	}
	if testing.Verbose() {
		t.Log("\n" + h.view())
	}
}
