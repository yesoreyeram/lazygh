package ui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yesoreyeram/lazygh/internal/github"
)

// rerunCalls are the re-run requests the fake received.
func rerunCalls(calls []string) []string {
	var out []string
	for _, c := range calls {
		if strings.HasPrefix(c, "Rerun") {
			out = append(out, c)
		}
	}
	return out
}

func TestRunsRerunAsksBeforeSending(t *testing.T) {
	for _, tc := range []struct {
		name      string
		down      int // rows below the first run (CI #42 failed, CodeQL #7 running, Nightly passed)
		key       string
		wantCall  string
		wantLabel string
	}{
		{"failed jobs of a failed run", 0, "f", "RerunWorkflowRun o/r/9000000001 failed jobs", "CI #42 · failed jobs"},
		{"all jobs of a failed run", 0, "a", "RerunWorkflowRun o/r/9000000001 all jobs", "CI #42 · all jobs"},
		{"all jobs of a passed run", 2, "a", "RerunWorkflowRun o/r/1 all jobs", "Nightly · all jobs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t, runsFake())
			h.command("runs o/r")
			for range tc.down {
				h.key("j")
			}
			h.key("r")
			h.assertView("CONFIRM", "Re-run", "a all jobs", "esc cancel")
			if calls := rerunCalls(h.fake.Calls); len(calls) != 0 {
				t.Fatalf("re-run sent before confirming: %v", calls)
			}
			loads := countCalls(h.fake.Calls, "WorkflowRuns", false)
			h.key(tc.key)
			if calls := rerunCalls(h.fake.Calls); len(calls) != 1 || calls[0] != tc.wantCall {
				t.Fatalf("re-run calls = %v, want [%s]", calls, tc.wantCall)
			}
			h.assertView("re-run requested: "+tc.wantLabel, "NORMAL", "r re-run")
			if countCalls(h.fake.Calls, "WorkflowRuns", false) != loads+1 {
				t.Errorf("runs were not reloaded after the re-run: %v", h.fake.Calls)
			}
		})
	}
}

func TestRunsRerunPromptOffersOnlyWhatApplies(t *testing.T) {
	h := newHarness(t, runsFake())
	h.command("runs o/r")
	h.key("r")
	h.assertView("f failed jobs", "a all jobs")

	h.key("esc")
	h.assertView("re-run cancelled", "Workflow runs · o/r", "NORMAL")
	h.key("G") // Nightly passed: nothing failed to re-run
	h.key("r")
	if strings.Contains(h.view(), "failed jobs") {
		t.Errorf("a passed run offers to re-run failed jobs:\n%s", h.view())
	}
	h.key("f")
	h.key("j")
	h.key("q")
	h.assertView("CONFIRM") // other keys leave the prompt open and do nothing
	if calls := rerunCalls(h.fake.Calls); len(calls) != 0 || h.quit {
		t.Fatalf("calls = %v, quit = %v", calls, h.quit)
	}
	h.key("n")
	h.assertView("re-run cancelled", "NORMAL")
}

func TestRunsRerunRefusesRunningRun(t *testing.T) {
	h := newHarness(t, runsFake())
	h.command("runs o/r")
	h.key("j") // CodeQL #7 is in progress
	h.key("r")
	h.assertView("CodeQL #7 is still running; re-run it once it completes", "NORMAL")
	if calls := rerunCalls(h.fake.Calls); len(calls) != 0 {
		t.Errorf("calls = %v", calls)
	}
}

func TestRerunFailureIsReported(t *testing.T) {
	f := runsFake()
	f.MethodErrs = map[string]error{"RerunWorkflowRun": errors.New("re-run failed jobs of run 9000000001 in o/r: HTTP 403: Must have admin rights")}
	h := newHarness(t, f)
	h.command("runs o/r")
	h.key("r")
	h.key("f")
	h.assertView("✗ re-run failed jobs of run 9000000001 in o/r: HTTP 403", "NORMAL", "Workflow runs · o/r (3)")
}

// completedJobsFake finishes the running job of jobsFake so the run can be re-run.
func completedJobsFake() *github.Fake {
	f := jobsFake()
	jobs := f.Jobs[9000000001]
	jobs[2].Status, jobs[2].Conclusion = github.RunCompleted, github.ConclusionSuccess
	jobs[2].Steps[0].Status, jobs[2].Steps[0].Conclusion = github.RunCompleted, github.ConclusionSuccess
	return f
}

func TestJobsRerunSelectedJob(t *testing.T) {
	h := openJobs(t, completedJobsFake())
	h.key("r") // the cursor starts on the failed step of "test (ubuntu)"
	h.assertView("CONFIRM", "Re-run CI #42?", "f failed jobs", "a all jobs", "j job test (ubuntu)")
	if raw := h.app.View().Content; strings.Contains(raw, "\x1b]0;") || strings.Contains(raw, "pwned") {
		t.Error("terminal escape from a job name reached the prompt")
	}
	loads := countCalls(h.fake.Calls, "WorkflowJobs", false)
	h.key("j")
	if calls := rerunCalls(h.fake.Calls); len(calls) != 1 || calls[0] != "RerunJob o/r/502" {
		t.Fatalf("re-run calls = %v", calls)
	}
	h.assertView("re-run requested: CI #42 · job test (ubuntu)", "Jobs · CI #42")
	if raw := h.app.View().Content; strings.Contains(raw, "pwned") {
		t.Error("terminal escape from a job name reached the footer")
	}
	if countCalls(h.fake.Calls, "WorkflowJobs", false) != loads+1 {
		t.Errorf("jobs were not reloaded after the re-run: %v", h.fake.Calls)
	}
}

func TestJobsRerunWholeRunAndEscStaysOnJobs(t *testing.T) {
	h := openJobs(t, completedJobsFake())
	h.key("r")
	h.key("esc")
	h.assertView("re-run cancelled", "Jobs · CI #42") // esc closed the prompt, not the screen
	h.key("r")
	h.key("f")
	if calls := rerunCalls(h.fake.Calls); len(calls) != 1 || calls[0] != "RerunWorkflowRun o/r/9000000001 failed jobs" {
		t.Fatalf("re-run calls = %v", calls)
	}
}

func TestJobsRerunRefusesWhileAJobRuns(t *testing.T) {
	h := openJobs(t, jobsFake()) // "build" is still running
	h.key("r")
	h.assertView("CI #42 is still running; re-run it once it completes")
	if strings.Contains(h.view(), "CONFIRM") {
		t.Error("prompt opened for a running run")
	}
}

func TestRerunPromptFitsSmallAndLargeTerminals(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 200, Height: 50}} {
		h := openJobs(t, completedJobsFake())
		h.send(size)
		h.key("r")
		h.assertView("Re-run CI #42?", "esc cancel")
		assertFits(t, h, size.Width)
	}
}
