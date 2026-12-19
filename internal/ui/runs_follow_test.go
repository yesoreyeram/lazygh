package ui

import (
	"errors"
	"strings"
	"testing"

	"github.com/yesoreyeram/lazygh/internal/github"
)

const prRunsCall = "WorkflowRuns o/r@abc1234def"

// openPRRuns opens the runs of PR 42's head commit, where CodeQL #7 is still running.
func openPRRuns(t *testing.T, f *github.Fake) *harness {
	t.Helper()
	h := newHarness(t, f)
	h.command("runs")
	return h
}

func (h *harness) runsModel() runsModel {
	return h.app.(App).runs
}

// pollRuns delivers the poll tick the runs list is waiting for.
func (h *harness) pollRuns() {
	h.t.Helper()
	m := h.runsModel()
	h.send(runsPollMsg{visit: m.visit, gen: m.pollGen})
}

// finishRun marks a run of the fake completed with the given conclusion.
func finishRun(f *github.Fake, id int64, c github.RunConclusion) {
	for i := range f.Runs {
		if f.Runs[i].ID == id {
			f.Runs[i].Status, f.Runs[i].Conclusion = github.RunCompleted, c
		}
	}
}

func TestPRRunsRefreshWhileRunning(t *testing.T) {
	f := runsFake()
	h := openPRRuns(t, f)
	h.assertView("Workflow runs · o/r#42 @abc1234 (2) · ● live, refreshing every 15s", "● running")
	if h.runsModel().pollGen == 0 {
		t.Fatal("a pull request with a running run isn't refreshed")
	}

	h.pollRuns()
	if n := countCalls(f.Calls, prRunsCall, true); n != 2 {
		t.Fatalf("%s calls = %d, want 2", prRunsCall, n)
	}
	if n := countCalls(f.Calls, "PullRequest", true); n != 1 {
		t.Errorf("PullRequest calls = %d: the resolved head commit is fetched again", n)
	}

	finishRun(f, 9000000002, github.ConclusionSuccess)
	h.pollRuns()
	h.assertView("all runs completed: 1 failed", "✓ success")
	if strings.Contains(h.view(), "● live") {
		t.Error("a list whose runs all completed still says live")
	}
	gen := h.runsModel().pollGen
	h.pollRuns() // a tick already on its way: one last fetch, no new tick
	if got := h.runsModel().pollGen; got != gen {
		t.Errorf("pollGen = %d after every run completed, want %d (no further polling)", got, gen)
	}
}

func TestRunsThatArentFollowed(t *testing.T) {
	t.Run("repository list", func(t *testing.T) {
		h := newHarness(t, runsFake())
		h.command("runs other/repo") // its only run is queued
		if got := h.runsModel().pollGen; got != 1 {
			t.Errorf("pollGen = %d, want 1: only the initial load, no poll", got)
		}
		if strings.Contains(h.view(), "● live") {
			t.Error("a repository's runs say live")
		}
	})
	t.Run("pull request whose runs completed", func(t *testing.T) {
		f := runsFake()
		finishRun(f, 9000000002, github.ConclusionSuccess)
		h := openPRRuns(t, f)
		if got := h.runsModel().pollGen; got != 1 {
			t.Errorf("pollGen = %d, want 1: completed runs aren't polled", got)
		}
		h.assertView("Workflow runs · o/r#42 @abc1234 (2)")
		if strings.Contains(h.view(), "all runs completed") {
			t.Error("the first load announced a completion it didn't see happen")
		}
	})
}

func TestRunsPollTicksThatDontCount(t *testing.T) {
	t.Run("stale tick", func(t *testing.T) {
		f := runsFake()
		h := openPRRuns(t, f)
		m := h.runsModel()
		before := countCalls(f.Calls, prRunsCall, true)
		h.send(runsPollMsg{visit: m.visit, gen: m.pollGen - 1})
		h.send(runsPollMsg{visit: m.visit - 1, gen: m.pollGen})
		if got := countCalls(f.Calls, prRunsCall, true); got != before {
			t.Errorf("stale ticks fetched runs: %d calls, want %d", got, before)
		}
	})
	t.Run("manual refresh cancels the waiting tick", func(t *testing.T) {
		f := runsFake()
		h := openPRRuns(t, f)
		waiting := h.runsModel()
		h.key("R")
		before := countCalls(f.Calls, prRunsCall, true)
		h.send(runsPollMsg{visit: waiting.visit, gen: waiting.pollGen})
		if got := countCalls(f.Calls, prRunsCall, true); got != before {
			t.Errorf("the tick R replaced fetched runs: %d calls, want %d", got, before)
		}
	})
	t.Run("list left for the inbox", func(t *testing.T) {
		f := runsFake()
		h := openPRRuns(t, f)
		m := h.runsModel()
		h.key("esc")
		before := countCalls(f.Calls, prRunsCall, true)
		h.send(runsPollMsg{visit: m.visit, gen: m.pollGen})
		if got := countCalls(f.Calls, prRunsCall, true); got != before {
			t.Errorf("a left runs list kept polling: %d calls, want %d", got, before)
		}
	})
}

func TestRunsResumeAfterJobs(t *testing.T) {
	f := runsFake()
	h := openPRRuns(t, f)
	h.key("enter") // the jobs of CI #42
	m := h.runsModel()
	before := countCalls(f.Calls, prRunsCall, true)
	h.send(runsPollMsg{visit: m.visit, gen: m.pollGen})
	if got := countCalls(f.Calls, prRunsCall, true); got != before {
		t.Fatalf("runs were polled behind the jobs screen: %d calls, want %d", got, before)
	}

	finishRun(f, 9000000002, github.ConclusionFailure)
	h.key("esc")
	if got := countCalls(f.Calls, prRunsCall, true); got != before+1 {
		t.Errorf("returning to a live list fetched %d times, want once", got-before)
	}
	h.assertView("all runs completed: 2 failed")

	h.key("enter")
	h.key("esc")
	if got := countCalls(f.Calls, prRunsCall, true); got != before+1 {
		t.Error("returning to a list whose runs completed fetched it again")
	}
}

func TestRunsDropSupersededReplies(t *testing.T) {
	f := runsFake()
	h := openPRRuns(t, f)
	m := h.runsModel()
	stale := runsLoadedMsg{visit: m.visit, gen: m.loadGen - 1, target: m.target, items: f.Runs[2:3]}
	h.send(stale)
	h.assertView("(2)", "CodeQL")
	if strings.Contains(h.view(), "Nightly") {
		t.Error("a superseded reply replaced the list")
	}
}

func TestRunsPollFailureKeepsListAndPolling(t *testing.T) {
	f := runsFake()
	h := openPRRuns(t, f)
	gen := h.runsModel().pollGen
	f.MethodErrs = map[string]error{"WorkflowRuns": errors.New("HTTP 502")}
	h.pollRuns()
	h.assertView("CodeQL", "refresh workflow runs:")
	if h.runsModel().pollGen == gen {
		t.Error("a failed refresh stopped following the runs")
	}
}
