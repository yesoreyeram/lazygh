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

func runsFake() *github.Fake {
	f := sampleFake()
	repo := github.Repo{Owner: "o", Name: "r"}
	other := github.Repo{Owner: "other", Name: "repo"}
	f.Runs = []github.WorkflowRun{
		{
			ID: 9000000001, Repo: repo, Workflow: "CI", Title: "Fix panel \x1b]0;pwned\x07render", Branch: "fix-panel",
			Event: "pull_request", Status: github.RunCompleted, Conclusion: github.ConclusionFailure,
			HeadSHA: "abc1234def", Number: 42, CreatedAt: testNow.Add(-5 * time.Minute),
		},
		{
			ID: 9000000002, Repo: repo, Workflow: "CodeQL", Title: "Fix panel render", Branch: "fix-panel",
			Event: "pull_request", Status: github.RunInProgress, HeadSHA: "abc1234def", Number: 7,
		},
		{ID: 1, Repo: repo, Workflow: "Nightly", Title: "main", Branch: "main", Status: github.RunCompleted, Conclusion: github.ConclusionSuccess, HeadSHA: "fff"},
		{ID: 77, Repo: other, Workflow: "Release", Title: "v1.0.0", Branch: "main", Status: github.RunQueued, Number: 3},
	}
	return f
}

func (h *harness) command(text string) {
	h.t.Helper()
	h.key(":")
	h.typeText(text)
	h.key("enter")
}

// countCalls counts calls equal to name, or starting with it unless exact is set.
func countCalls(calls []string, name string, exact bool) int {
	n := 0
	for _, c := range calls {
		if c == name || !exact && strings.HasPrefix(c, name) {
			n++
		}
	}
	return n
}

func TestRunsForSelectedPullRequestResolveItsHeadCommit(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(h *harness)
		back  string
	}{
		{"inbox", func(*harness) {}, "Inbox (2 unread)"},
		{"pr list", func(h *harness) { h.command("prs") }, "Pull requests · review requested"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, runsFake())
			tc.setup(h)
			h.command("runs")
			if !contains(h.fake.Calls, "PullRequest") || !contains(h.fake.Calls, "WorkflowRuns o/r@abc1234def") {
				t.Fatalf("calls = %v", h.fake.Calls)
			}
			h.assertView("Workflow runs · o/r#42 @abc1234 (2)", "✗ failure", "● running", "CI #42", "fix-panel", "5m", "<runs> o/r#42", "o browser")
			if strings.Contains(h.view(), "Nightly") {
				t.Error("a run of another commit is listed")
			}
			if raw := h.app.View().Content; strings.Contains(raw, "\x1b]0;") || strings.Contains(raw, "pwned") {
				t.Error("terminal escape from a run title reached the screen")
			}
			h.key("esc")
			h.assertView(tc.back)
		})
	}
}

func TestRunsForRepositoryArgument(t *testing.T) {
	h := newHarness(t, runsFake())
	h.command("runs other/repo")
	if !contains(h.fake.Calls, "WorkflowRuns other/repo") || contains(h.fake.Calls, "PullRequest") {
		t.Fatalf("calls = %v", h.fake.Calls)
	}
	h.assertView("Workflow runs · other/repo (1)", "○ queued", "Release #3", "<inbox> › <runs> other/repo")
	h.key("o")
	if len(h.opened) != 1 || h.opened[0] != "https://github.com/other/repo/actions/runs/77" {
		t.Errorf("opened %v", h.opened)
	}
	h.command("actions o/r")
	h.assertView("Workflow runs · o/r (3)", "✓ success", "Nightly")
	h.key("esc")
	h.assertView("Inbox (2 unread)")
}

func TestRunsRejectsInvalidRepository(t *testing.T) {
	for _, arg := range []string{"../etc", "o/r?x=1", "only-owner", "o/r/actions"} {
		t.Run(arg, func(t *testing.T) {
			h := newHarness(t, runsFake())
			h.command("runs " + arg)
			h.assertView("Inbox (2 unread)", "use :runs owner/repo")
			if countCalls(h.fake.Calls, "WorkflowRuns", false) != 0 {
				t.Errorf("calls = %v", h.fake.Calls)
			}
		})
	}
}

func TestRunsWithNothingSelected(t *testing.T) {
	f := runsFake()
	f.Inbox = nil
	h := newHarness(t, f)
	h.command("runs")
	h.assertView("nothing selected; use :runs owner/repo", "<inbox>")
}

func TestRunsFromReviewKeepTheDraft(t *testing.T) {
	h := newHarness(t, runsFake())
	h.key("enter") // review PR 42
	h.key("c")
	h.typeText("nit")
	h.key("ctrl+s")
	h.assertView("1 pending comment(s)")
	prCalls := countCalls(h.fake.Calls, "PullRequest", true)

	h.command("runs")
	h.assertView("Workflow runs · o/r#42 @abc1234 (2)", "<inbox> › o/r#42 › <runs> o/r#42")
	if countCalls(h.fake.Calls, "PullRequest", true) != prCalls {
		t.Error("the head commit was fetched again although the review knows it")
	}
	h.command("inbox")
	h.assertView("Workflow runs", "submit (S) or discard (esc) your pending comments first")
	h.key("q")
	if h.quit {
		t.Fatal("q quit with pending comments")
	}
	h.key("esc")
	h.assertView("✎ 1 pending", "│ nit", "<inbox> › o/r#42")
}

func TestRunsLoadErrors(t *testing.T) {
	tests := []struct {
		name string
		errs map[string]error
		want string
	}{
		{"missing scope", map[string]error{"WorkflowRuns": scopeErr("repo")}, "Can't show workflow runs: the token lacks the repo scope."},
		{"api error", map[string]error{"WorkflowRuns": errors.New("HTTP 502")}, "Couldn't load workflow runs: HTTP 502"},
		{"head commit", map[string]error{"PullRequest": errors.New("HTTP 404")}, "Couldn't load workflow runs: HTTP 404"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := runsFake()
			f.MethodErrs = tt.errs
			h := newHarness(t, f)
			h.command("runs")
			h.assertView(tt.want, "press R to retry")
			f.MethodErrs = nil
			h.key("R")
			h.assertView("✗ failure")
		})
	}
}

func TestRunsIgnoreRepliesForAnotherTarget(t *testing.T) {
	h := newHarness(t, runsFake())
	h.command("runs other/repo")
	h.send(runsLoadedMsg{target: runsTarget{repo: github.Repo{Owner: "o", Name: "r"}}, items: runsFake().Runs[:1]})
	h.assertView("Workflow runs · other/repo (1)", "Release")
	if strings.Contains(h.view(), "CI #42") {
		t.Error("a stale reply replaced the list")
	}
}

func TestRunsEmptyStates(t *testing.T) {
	f := runsFake()
	f.Runs = nil
	h := newHarness(t, f)
	h.command("runs")
	h.assertView("No workflow runs for this pull request's head commit.")
	h.command("runs o/r")
	h.assertView("No workflow runs in this repository.")
}

func TestRunStateNeverReliesOnColourAlone(t *testing.T) {
	tests := []struct {
		status     github.RunStatus
		conclusion github.RunConclusion
		glyph      string
		word       string
	}{
		{github.RunCompleted, github.ConclusionSuccess, "✓", "success"},
		{github.RunCompleted, github.ConclusionFailure, "✗", "failure"},
		{github.RunCompleted, github.ConclusionStartupFailure, "✗", "failure"},
		{github.RunCompleted, github.ConclusionTimedOut, "✗", "timed out"},
		{github.RunCompleted, github.ConclusionActionRequired, "!", "action req"},
		{github.RunCompleted, github.ConclusionCancelled, "⊘", "cancelled"},
		{github.RunCompleted, github.ConclusionSkipped, "-", "skipped"},
		{github.RunCompleted, github.ConclusionNeutral, "-", "neutral"},
		{github.RunCompleted, github.ConclusionStale, "-", "stale"},
		{github.RunCompleted, "", "?", "completed"},
		{github.RunInProgress, "", "●", "running"},
		{github.RunQueued, "", "○", "queued"},
		{github.RunWaiting, "", "○", "waiting"},
		{github.RunPending, "", "○", "pending"},
		{github.RunRequested, "", "○", "requested"},
		{"brand_new\x1b[31m", "", "?", "brand_new"},
	}
	for _, tt := range tests {
		glyph, word, _ := runState(github.WorkflowRun{Status: tt.status, Conclusion: tt.conclusion})
		if glyph != tt.glyph || word != tt.word {
			t.Errorf("runState(%q, %q) = %q %q; want %q %q", tt.status, tt.conclusion, glyph, word, tt.glyph, tt.word)
		}
	}
}

func TestRunsFitSmallAndLargeTerminals(t *testing.T) {
	for _, size := range []struct{ w, h int }{{80, 24}, {180, 50}} {
		h := newHarness(t, runsFake())
		h.send(tea.WindowSizeMsg{Width: size.w, Height: size.h})
		h.command("runs o/r")
		lines := strings.Split(h.view(), "\n")
		if len(lines) != size.h {
			t.Errorf("%dx%d: %d lines", size.w, size.h, len(lines))
		}
		for i, line := range lines {
			if ansi.StringWidth(line) > size.w {
				t.Errorf("%dx%d: line %d is %d cells wide: %q", size.w, size.h, i, ansi.StringWidth(line), line)
			}
		}
		wantEvent := size.w >= wideRunsWidth+4
		if strings.Contains(h.view(), "EVENT") != wantEvent {
			t.Errorf("%dx%d: EVENT column shown = %v", size.w, size.h, !wantEvent)
		}
		if testing.Verbose() {
			t.Logf("%dx%d:\n%s", size.w, size.h, h.view())
		}
	}
}
