package ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yesoreyeram/lazygh/internal/github"
	"github.com/yesoreyeram/lazygh/internal/joblog"
)

// testLog is job 502's log: "Set up job" from 11:50:00, "Run tests" (step 2) from 11:50:05.
const testLog = "\ufeff2026-12-18T11:50:00.0000000Z ##[group]Set up job\n" +
	"2026-12-18T11:50:01.0000000Z ##[warning]Node 16 is deprecated\n" +
	"2026-12-18T11:50:02.0000000Z ##[endgroup]\n" +
	"2026-12-18T11:50:05.0000000Z ##[group]Run go test ./...\n" +
	"2026-12-18T11:50:05.1000000Z ##[command]go test ./...\n" +
	"2026-12-18T11:50:10.0000000Z --- FAIL: TestPanel \x1b[31mred\x1b[0m \x1b]0;pwned\x07done\n" +
	"2026-12-18T11:53:20.0000000Z ##[error]Process completed with exit code 1.\n" +
	"2026-12-18T11:53:25.0000000Z ##[group]Run upload\n" +
	"2026-12-18T11:53:26.0000000Z ##[error]Upload failed\n"

func logsFake() *github.Fake {
	f := jobsFake()
	f.Logs = map[int64]github.JobLog{502: {Text: testLog}}
	return f
}

func (h *harness) logModel() logModel {
	h.t.Helper()
	return h.app.(App).log
}

// openStepLog opens the jobs of CI #42, where the cursor starts on the failed "Run tests" step,
// and opens that step's log.
func openStepLog(t *testing.T, f *github.Fake) *harness {
	t.Helper()
	h := openJobs(t, f)
	h.key("enter")
	return h
}

func TestLogOpensAtFirstErrorOfStep(t *testing.T) {
	h := openStepLog(t, logsFake())
	if !contains(h.fake.Calls, "JobLog o/r/502") {
		t.Fatalf("calls = %v", h.fake.Calls)
	}
	h.assertView(
		"Log · test (ubuntu) › Run tests (8 lines · 2 errors)",
		"▸ Run go test ./...", "$ go test ./...", "! Node 16 is deprecated",
		"✗ Process completed with exit code 1.", "--- FAIL: TestPanel red done",
		"<runs> o/r › <jobs> CI #42 › <log> test (ubuntu)", "n/N next/prev error",
	)
	if got := h.logModel().cursor.pos; got != 5 {
		t.Errorf("cursor = %d, want 5 (the first error of the step)", got)
	}
	if raw := h.app.View().Content; strings.Contains(raw, "\x1b]0;") || strings.Contains(raw, "pwned") || strings.Contains(raw, "\x1b[31m") {
		t.Error("terminal escapes from the log reached the screen")
	}
	if strings.Contains(h.view(), "endgroup") {
		t.Error("endgroup markers are shown")
	}
}

func TestLogErrorNavigation(t *testing.T) {
	h := openStepLog(t, logsFake())
	steps := []struct {
		key    string
		pos    int
		status string
	}{
		{"n", 7, "error 2 of 2"},
		{"n", 5, "error 1 of 2"},
		{"N", 7, "error 2 of 2"},
		{"N", 5, "error 1 of 2"},
	}
	for _, s := range steps {
		h.key(s.key)
		if got := h.logModel().cursor.pos; got != s.pos {
			t.Errorf("after %s cursor = %d, want %d", s.key, got, s.pos)
		}
		h.assertView(s.status)
	}
}

func TestLogOpenPositions(t *testing.T) {
	t.Run("whole job opens at its first error", func(t *testing.T) {
		h := openJobs(t, logsFake())
		h.key("k")
		h.key("k") // the job row of "test (ubuntu)"
		h.key("enter")
		h.assertView("Log · test (ubuntu) (8 lines")
		if got := h.logModel().cursor.pos; got != 5 {
			t.Errorf("cursor = %d, want 5", got)
		}
	})
	t.Run("log without errors opens at its end", func(t *testing.T) {
		f := logsFake()
		f.Logs[502] = github.JobLog{Text: "one\ntwo\nthree\n"}
		h := openStepLog(t, f)
		h.assertView("0 errors")
		if got := h.logModel().cursor.pos; got != 2 {
			t.Errorf("cursor = %d, want the last line", got)
		}
		h.key("n")
		h.assertView("no errors in this log")
	})
	t.Run("step without errors opens at its start", func(t *testing.T) {
		f := logsFake()
		f.Logs[502] = github.JobLog{Text: strings.ReplaceAll(testLog, "##[error]", "")}
		h := openStepLog(t, f)
		if got := h.logModel().cursor.pos; got != 2 {
			t.Errorf("cursor = %d, want 2 (Run go test)", got)
		}
	})
}

func TestLogBackAndBrowser(t *testing.T) {
	h := openStepLog(t, logsFake())
	h.key("o")
	if want := "https://github.com/o/r/actions/runs/9000000001/job/502#step:2:1"; len(h.opened) != 1 || h.opened[0] != want {
		t.Errorf("opened %v, want %s", h.opened, want)
	}
	h.key("esc")
	h.assertView("Jobs · CI #42", "enter log")
}

func TestLogLoadStates(t *testing.T) {
	t.Run("error then retry", func(t *testing.T) {
		f := logsFake()
		f.MethodErrs = map[string]error{"JobLog": errors.New("boom")}
		h := openStepLog(t, f)
		h.assertView("Couldn't load the log: boom", "press R to retry")
		f.MethodErrs = nil
		h.key("R")
		h.assertView("2 errors")
		if got := h.logModel().cursor.pos; got != 5 {
			t.Errorf("cursor after retry = %d, want the first error", got)
		}
	})
	t.Run("missing scope", func(t *testing.T) {
		f := logsFake()
		f.MethodErrs = map[string]error{"JobLog": &github.ScopeError{Needed: []string{"repo"}}}
		h := openStepLog(t, f)
		h.assertView("lacks the repo scope")
	})
	t.Run("refresh failure keeps the log", func(t *testing.T) {
		f := logsFake()
		h := openStepLog(t, f)
		f.MethodErrs = map[string]error{"JobLog": errors.New("boom")}
		h.key("R")
		h.assertView("Process completed", "refresh log: boom")
	})
	t.Run("empty and truncated", func(t *testing.T) {
		f := logsFake()
		f.Logs[502] = github.JobLog{}
		h := openStepLog(t, f)
		h.assertView("The log is empty")
		f.Logs[502] = github.JobLog{Text: testLog, Truncated: true}
		h.key("R")
		h.assertView("earlier output omitted: showing at most the last 4 MiB or 50000 lines")
	})
	t.Run("stale reply is ignored", func(t *testing.T) {
		h := openStepLog(t, logsFake())
		h.send(jobLogLoadedMsg{visit: h.logModel().visit - 1, lines: []joblog.Line{{Text: "other"}}})
		h.assertView("2 errors")
	})
}

func TestLogScrollKeepsViewport(t *testing.T) {
	f := logsFake()
	var b strings.Builder
	for i := 1; i <= 200; i++ {
		fmt.Fprintf(&b, "line %03d\n", i)
	}
	f.Logs[502] = github.JobLog{Text: b.String()}
	h := openStepLog(t, f)
	h.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	for range 5 {
		h.key("k")
	}
	// The cursor moved up inside the viewport: the last line is still on screen.
	h.assertView("line 195", "line 200")
	h.key("g")
	h.assertView("line 001")
	for _, line := range strings.Split(h.view(), "\n") {
		if w := ansi.StringWidth(line); w > 80 {
			t.Errorf("line wider than 80 cells (%d): %q", w, line)
		}
	}
}
