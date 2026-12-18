package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yesoreyeram/lazygh/internal/github"
)

// longListsFake has 60 items in every list so each screen scrolls at 80×24.
func longListsFake() *github.Fake {
	f := sampleFake()
	repo := github.Repo{Owner: "o", Name: "r"}
	f.Inbox, f.ReviewQueue, f.Runs = nil, nil, nil
	var steps []github.JobStep
	for i := 1; i <= 60; i++ {
		reason := "review_requested" // grouped first
		if i > 30 {
			reason = "mention" // a second group header inside the list
		}
		f.Inbox = append(f.Inbox, github.Notification{
			ID: fmt.Sprint(i), Repo: repo, Reason: reason, Type: "Issue", Number: i,
			Title: fmt.Sprintf("item %02d", i), UpdatedAt: testNow.Add(-time.Duration(i) * time.Minute),
		})
		f.ReviewQueue = append(f.ReviewQueue, github.PullRequest{Repo: repo, Number: i, Title: fmt.Sprintf("item %02d", i), Author: "alice"})
		f.Runs = append(f.Runs, github.WorkflowRun{
			ID: int64(i), Repo: repo, Workflow: "CI", Title: fmt.Sprintf("item %02d", i),
			Status: github.RunCompleted, Conclusion: github.ConclusionSuccess, Number: i,
		})
		steps = append(steps, github.JobStep{Number: i, Name: fmt.Sprintf("item %02d", i), Status: github.RunCompleted, Conclusion: github.ConclusionSuccess})
	}
	f.Jobs = map[int64][]github.WorkflowJob{1: {{ID: 1, Name: "build", Status: github.RunCompleted, Conclusion: github.ConclusionSuccess, Steps: steps}}}
	return f
}

// TestListsKeepScrollOffset is the regression test for #20: after scrolling to the end of a long
// list, moving up moves the selection inside the viewport instead of scrolling the rows.
func TestListsKeepScrollOffset(t *testing.T) {
	for _, tc := range []struct {
		name string
		open func(h *harness)
	}{
		{"inbox", func(*harness) {}},
		{"pull requests", func(h *harness) { h.command("prs") }},
		{"runs", func(h *harness) { h.command("runs o/r") }},
		{"jobs", func(h *harness) { h.command("runs o/r"); h.key("enter") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, longListsFake())
			h.send(tea.WindowSizeMsg{Width: 80, Height: 24})
			tc.open(h)
			h.key("G")
			for range 5 {
				h.key("k")
			}
			h.assertView("item 55", "item 60")
			assertSelectedRow(t, h.view(), "item 55")
			h.key("g")
			h.assertView("item 01")
		})
	}
}

// TestListsFollowWindowSize checks that a list scrolled to its end keeps the selection on screen
// when the terminal shrinks.
func TestListsFollowWindowSize(t *testing.T) {
	h := newHarness(t, longListsFake())
	h.key("G")
	h.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	h.assertView("item 60")
	for _, line := range strings.Split(h.view(), "\n") {
		if w := ansi.StringWidth(line); w > 80 {
			t.Errorf("line wider than 80 cells (%d): %q", w, line)
		}
	}
}

// assertSelectedRow checks that want is on screen and that the rows after it are too, so the
// selection isn't pinned to the bottom of the panel.
func assertSelectedRow(t *testing.T, view, want string) {
	t.Helper()
	lines := strings.Split(view, "\n")
	for i, l := range lines {
		if strings.Contains(l, want) {
			if i+5 >= len(lines) {
				t.Errorf("%q is on line %d of %d: the selection is pinned to the bottom", want, i, len(lines))
			}
			return
		}
	}
	t.Errorf("%q not on screen:\n%s", want, view)
}

func TestScrollOffset(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		offset, row, height, want int
	}{
		{"row inside the window stays put", 10, 15, 10, 10},
		{"row above the window scrolls up to it", 10, 4, 10, 4},
		{"row below the window scrolls down to it", 0, 25, 10, 16},
		{"never negative", -3, 0, 10, 0},
		{"no room", 7, 9, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := scrollOffset(tc.offset, tc.row, tc.height); got != tc.want {
				t.Errorf("scrollOffset(%d, %d, %d) = %d, want %d", tc.offset, tc.row, tc.height, got, tc.want)
			}
		})
	}
}

// TestInboxKeepsGroupHeaderOfFirstItem checks that scrolling up onto the first notification of
// a group also brings the group's header into view.
func TestInboxKeepsGroupHeaderOfFirstItem(t *testing.T) {
	h := newHarness(t, longListsFake())
	h.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	h.key("G")
	for range 29 {
		h.key("k")
	}
	h.assertView("▾ mentioned", "item 31")
	if strings.Contains(h.view(), "item 30") {
		t.Errorf("the window scrolled further than the group header:\n%s", h.view())
	}
}
