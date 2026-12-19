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

// jobsFake gives run 9000000001 (CI #42, failed) three jobs: one that passed, one whose
// second step failed and one still running.
func jobsFake() *github.Fake {
	f := runsFake()
	at := func(d time.Duration) time.Time { return testNow.Add(-10 * time.Minute).Add(d) }
	done := func(n int, name string, c github.RunConclusion, from, to time.Duration) github.JobStep {
		return github.JobStep{Number: n, Name: name, Status: github.RunCompleted, Conclusion: c, StartedAt: at(from), CompletedAt: at(to)}
	}
	f.Jobs = map[int64][]github.WorkflowJob{9000000001: {
		{
			ID: 501, Name: "lint", Status: github.RunCompleted, Conclusion: github.ConclusionSuccess,
			StartedAt: at(0), CompletedAt: at(45 * time.Second),
			Steps: []github.JobStep{done(1, "Set up job", github.ConclusionSuccess, 0, 2*time.Second)},
		},
		{
			ID: 502, Name: "test \x1b]0;pwned\x07(ubuntu)", Status: github.RunCompleted, Conclusion: github.ConclusionFailure,
			StartedAt: at(0), CompletedAt: at(3*time.Minute + 30*time.Second),
			Steps: []github.JobStep{
				done(1, "Set up job", github.ConclusionSuccess, 0, 5*time.Second),
				done(2, "Run tests", github.ConclusionFailure, 5*time.Second, 3*time.Minute+25*time.Second),
				done(3, "Upload coverage", github.ConclusionSkipped, 3*time.Minute+25*time.Second, 3*time.Minute+25*time.Second),
			},
		},
		{
			ID: 503, Name: "build", Status: github.RunInProgress, StartedAt: at(8 * time.Minute),
			Steps: []github.JobStep{{Number: 1, Name: "Compile", Status: github.RunInProgress, StartedAt: at(8 * time.Minute)}},
		},
	}}
	return f
}

func openJobs(t *testing.T, f *github.Fake) *harness {
	t.Helper()
	h := newHarness(t, f)
	h.command("runs o/r")
	h.key("enter")
	return h
}

func TestJobsShowStepsStateAndDuration(t *testing.T) {
	h := openJobs(t, jobsFake())
	if !contains(h.fake.Calls, "WorkflowJobs o/r/9000000001") {
		t.Fatalf("calls = %v", h.fake.Calls)
	}
	h.assertView(
		"Jobs · CI #42 · o/r (3)", "JOB / STEP", "DURATION",
		"✓ success", "lint", "45s",
		"✗ failure", "test (ubuntu)", "3m 30s",
		"├ 2 Run tests", "3m 20s", "└ 3 Upload coverage", "- skipped",
		"● running", "build", "2m 0s", "└ 1 Compile",
		"<inbox> › <runs> o/r › <jobs> CI #42", "f/F next/prev failure",
	)
	if raw := h.app.View().Content; strings.Contains(raw, "\x1b]0;") || strings.Contains(raw, "pwned") {
		t.Error("terminal escape from a job name reached the screen")
	}
}

func TestJobsCursorStartsOnFailedStepAndJumps(t *testing.T) {
	h := openJobs(t, jobsFake())
	h.key("o")
	want := "https://github.com/o/r/actions/runs/9000000001/job/502#step:2:1"
	if len(h.opened) != 1 || h.opened[0] != want {
		t.Fatalf("opened %v, want the failed step", h.opened)
	}
	h.key("g")
	h.key("o")
	if got := h.opened[len(h.opened)-1]; got != "https://github.com/o/r/actions/runs/9000000001/job/501" {
		t.Errorf("job row opened %q", got)
	}
	h.key("f")
	h.key("o")
	if got := h.opened[len(h.opened)-1]; got != want {
		t.Errorf("f jumped to %q", got)
	}
	h.key("F") // the only failure: wraps onto itself
	h.key("o")
	if got := h.opened[len(h.opened)-1]; got != want {
		t.Errorf("F jumped to %q", got)
	}
}

func TestJobsFailedJobWithoutFailedStep(t *testing.T) {
	f := jobsFake()
	f.Jobs[9000000001][0].Conclusion = github.ConclusionTimedOut // lint timed out; its steps passed
	h := openJobs(t, f)
	h.key("o")
	if got := h.opened[0]; got != "https://github.com/o/r/actions/runs/9000000001/job/501" {
		t.Fatalf("cursor started on %q, want the timed-out job", got)
	}
	h.key("f")
	h.key("o")
	if got := h.opened[1]; got != "https://github.com/o/r/actions/runs/9000000001/job/502#step:2:1" {
		t.Errorf("f jumped to %q", got)
	}
}

func TestJobsWithoutFailures(t *testing.T) {
	f := jobsFake()
	f.Jobs[9000000001] = f.Jobs[9000000001][:1]
	h := openJobs(t, f)
	h.key("f")
	h.assertView("no failed jobs or steps", "lint")
}

func TestJobsEscReturnsToRunsAndRefreshKeepsCursor(t *testing.T) {
	h := openJobs(t, jobsFake())
	h.key("j") // on "Upload coverage"
	h.key("R")
	if countCalls(h.fake.Calls, "WorkflowJobs", false) != 2 {
		t.Errorf("calls = %v", h.fake.Calls)
	}
	h.key("o")
	if got := h.opened[0]; !strings.HasSuffix(got, "/job/502#step:3:1") {
		t.Errorf("refresh moved the cursor: %q", got)
	}
	h.key("esc")
	h.assertView("Workflow runs · o/r (3)", "enter jobs")
	h.key("esc")
	h.assertView("Inbox (2 unread)")
}

func TestJobsLoadErrorsAndEmptyRun(t *testing.T) {
	tests := []struct {
		name string
		errs map[string]error
		want string
	}{
		{"missing scope", map[string]error{"WorkflowJobs": scopeErr("repo")}, "Can't show jobs: the token lacks the repo scope."},
		{"api error", map[string]error{"WorkflowJobs": errors.New("HTTP 502")}, "Couldn't load jobs: HTTP 502"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := jobsFake()
			f.MethodErrs = tt.errs
			h := openJobs(t, f)
			h.assertView(tt.want, "press R to retry")
			f.MethodErrs = nil
			h.key("R")
			h.assertView("Run tests")
			if got := h.app.(App).jobs.cursor.pos; got != 4 {
				t.Errorf("cursor after retry = %d, want 4 (the failed step)", got)
			}
		})
	}
	t.Run("no jobs", func(t *testing.T) {
		f := jobsFake()
		f.Jobs = nil
		h := openJobs(t, f)
		h.assertView("No jobs yet: the run hasn't started.")
	})
}

func TestJobsDropStaleReplies(t *testing.T) {
	stale := []github.WorkflowJob{{ID: 9, Name: "stale-job"}}
	tests := []struct {
		name string
		msg  func(m jobsModel) jobsLoadedMsg
	}{
		{"superseded request", func(m jobsModel) jobsLoadedMsg {
			return jobsLoadedMsg{visit: m.visit, gen: m.loadGen - 1, jobs: stale}
		}},
		{"earlier visit", func(m jobsModel) jobsLoadedMsg {
			return jobsLoadedMsg{visit: m.visit - 1, gen: m.loadGen, jobs: stale}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := openJobs(t, jobsFake())
			h.key("R") // the first request is now superseded
			h.send(tt.msg(h.app.(App).jobs))
			h.assertView("Run tests")
			if strings.Contains(h.view(), "stale-job") {
				t.Error("a stale reply replaced the jobs")
			}
		})
	}
}

func TestCompactDuration(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{-time.Second, "0s"}, {0, "0s"}, {1499 * time.Millisecond, "1s"}, {59 * time.Second, "59s"},
		{time.Minute, "1m 0s"}, {3*time.Minute + 30*time.Second, "3m 30s"},
		{time.Hour + 5*time.Minute + 59*time.Second, "1h 5m"},
	}
	for _, tt := range tests {
		if got := compactDuration(tt.d); got != tt.want {
			t.Errorf("compactDuration(%v) = %q, want %q", tt.d, got, tt.want)
		}
	}
	if got := elapsed(testNow, time.Time{}, time.Time{}); got != "" {
		t.Errorf("elapsed before start = %q", got)
	}
}

func TestJobsFitSmallAndLargeTerminals(t *testing.T) {
	for _, size := range []struct{ w, h int }{{80, 24}, {180, 50}} {
		h := openJobs(t, jobsFake())
		h.send(tea.WindowSizeMsg{Width: size.w, Height: size.h})
		lines := strings.Split(h.view(), "\n")
		if len(lines) != size.h {
			t.Errorf("%dx%d: %d lines", size.w, size.h, len(lines))
		}
		for i, line := range lines {
			if ansi.StringWidth(line) > size.w {
				t.Errorf("%dx%d: line %d is %d cells wide: %q", size.w, size.h, i, ansi.StringWidth(line), line)
			}
		}
		if testing.Verbose() {
			t.Logf("%dx%d:\n%s", size.w, size.h, h.view())
		}
	}
}
