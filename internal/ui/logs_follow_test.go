package ui

import (
	"net/http"
	"strings"
	"testing"

	"github.com/cli/go-gh/v2/pkg/api"

	"github.com/yesoreyeram/lazygh/internal/github"
)

// runningJobID is the "build" job of CI #42, still in progress in jobsFake.
const runningJobID = 503

func followFake(log string) *github.Fake {
	f := logsFake()
	f.Logs[runningJobID] = github.JobLog{Text: log}
	return f
}

// openRunningLog opens the whole log of the running "build" job.
func openRunningLog(t *testing.T, f *github.Fake) *harness {
	t.Helper()
	h := openJobs(t, f)
	h.key("j")
	h.key("j") // from the failed step to the "build" job row
	h.key("enter")
	return h
}

// poll delivers the poll tick the log is waiting for.
func (h *harness) poll() {
	h.t.Helper()
	m := h.logModel()
	h.send(logPollMsg{visit: m.visit, gen: m.pollGen})
}

func (h *harness) countCalls(call string) int {
	n := 0
	for _, c := range h.fake.Calls {
		if c == call {
			n++
		}
	}
	return n
}

func setJob(f *github.Fake, job github.WorkflowJob) {
	jobs := f.Jobs[9000000001]
	for i := range jobs {
		if jobs[i].ID == job.ID {
			jobs[i] = job
		}
	}
}

func TestLogFollowsRunningJob(t *testing.T) {
	f := followFake("one\ntwo\nthree\n")
	h := openRunningLog(t, f)
	if h.countCalls("WorkflowJob o/r/503") != 1 || h.countCalls("JobLog o/r/503") != 1 {
		t.Fatalf("calls = %v", f.Calls)
	}
	h.assertView("Log · build (3 lines · 0 errors) · ● live, following")
	if got := h.logModel().cursor.pos; got != 2 {
		t.Fatalf("cursor = %d, want the last line", got)
	}

	f.Logs[runningJobID] = github.JobLog{Text: "one\ntwo\nthree\nfour\nfive\n"}
	h.poll()
	if got := h.logModel().cursor.pos; got != 4 {
		t.Errorf("after a poll cursor = %d, want the new last line 4", got)
	}
	h.assertView("five", "(5 lines")

	h.key("k")
	h.assertView("● live, paused: G follows")
	f.Logs[runningJobID] = github.JobLog{Text: "one\ntwo\nthree\nfour\nfive\nsix\n"}
	h.poll()
	if got := h.logModel().cursor.pos; got != 3 {
		t.Errorf("a paused reader moved to %d, want 3", got)
	}
	h.key("G")
	h.assertView("● live, following")
}

func TestLogStopsFollowingWhenJobCompletes(t *testing.T) {
	f := followFake("one\n")
	h := openRunningLog(t, f)
	job := h.logModel().job
	job.Status, job.Conclusion = github.RunCompleted, github.ConclusionSuccess
	setJob(f, job)
	f.Logs[runningJobID] = github.JobLog{Text: "one\ntwo\n##[error]late failure\n"}
	h.poll()
	h.assertView("job completed: success", "(3 lines · 1 error)")
	if strings.Contains(h.view(), "● live") {
		t.Error("a completed job's log still says live")
	}
	if got := h.logModel().cursor.pos; got != 2 {
		t.Errorf("cursor = %d, want the final last line", got)
	}

	gen := h.logModel().pollGen
	h.poll() // a tick already on its way: one last fetch, no new tick
	if got := h.logModel().pollGen; got != gen {
		t.Errorf("pollGen = %d after completion, want %d (no further polling)", got, gen)
	}
	if n := h.countCalls("WorkflowJob o/r/503"); n != 2 {
		t.Errorf("WorkflowJob calls = %d, want 2: a completed job isn't fetched again", n)
	}
}

func TestLogPollTicksThatDontCount(t *testing.T) {
	t.Run("stale generation", func(t *testing.T) {
		h := openRunningLog(t, followFake("one\n"))
		m := h.logModel()
		before := h.countCalls("JobLog o/r/503")
		h.send(logPollMsg{visit: m.visit, gen: m.pollGen - 1})
		h.send(logPollMsg{visit: m.visit - 1, gen: m.pollGen})
		if got := h.countCalls("JobLog o/r/503"); got != before {
			t.Errorf("stale ticks fetched the log: %d calls, want %d", got, before)
		}
	})
	t.Run("log left", func(t *testing.T) {
		h := openRunningLog(t, followFake("one\n"))
		m := h.logModel()
		h.key("esc")
		before := h.countCalls("JobLog o/r/503")
		h.send(logPollMsg{visit: m.visit, gen: m.pollGen})
		if got := h.countCalls("JobLog o/r/503"); got != before {
			t.Errorf("a left log kept polling: %d calls, want %d", got, before)
		}
	})
	t.Run("completed job is never polled", func(t *testing.T) {
		h := openStepLog(t, logsFake())
		if got := h.logModel().pollGen; got != 0 {
			t.Errorf("pollGen = %d for a completed job, want 0", got)
		}
		if contains(h.fake.Calls, "WorkflowJob o/r/502") {
			t.Error("a completed job's state was fetched")
		}
	})
}

func TestLogWaitsForUnpublishedLog(t *testing.T) {
	notFound := &api.HTTPError{StatusCode: http.StatusNotFound}
	f := followFake("")
	f.MethodErrs = map[string]error{"JobLog": notFound}
	h := openRunningLog(t, f)
	h.assertView("hasn't published its log yet", "Checking again every 10s", "● live")
	if h.logModel().pollGen == 0 {
		t.Error("an unpublished log of a running job isn't polled")
	}

	f.MethodErrs = nil
	f.Logs[runningJobID] = github.JobLog{Text: "first\n"}
	h.poll()
	h.assertView("first", "(1 lines")

	t.Run("completed job's 404 is an error", func(t *testing.T) {
		f := logsFake()
		f.MethodErrs = map[string]error{"JobLog": notFound}
		h := openStepLog(t, f)
		h.assertView("Couldn't load the log")
	})
}

func TestLogEmptyWhileRunning(t *testing.T) {
	h := openRunningLog(t, followFake(""))
	h.assertView("Nothing logged yet: checking again every 10s.")
}

func TestLogPollFailureKeepsLog(t *testing.T) {
	f := followFake("one\n")
	h := openRunningLog(t, f)
	gen := h.logModel().pollGen
	f.MethodErrs = map[string]error{"WorkflowJob": &api.HTTPError{StatusCode: http.StatusBadGateway, Message: "bad gateway"}}
	h.poll()
	h.assertView("one", "refresh log:")
	if h.logModel().pollGen == gen {
		t.Error("a failed poll stopped following the job")
	}
}

func TestLogStepErrorsStayInStep(t *testing.T) {
	h := openJobs(t, logsFake())
	h.key("k") // "Set up job" of "test (ubuntu)", which has a warning and no error
	h.key("enter")
	h.assertView("Log · test (ubuntu) › Set up job")
	if got := h.logModel().cursor.pos; got != 0 {
		t.Errorf("cursor = %d, want 0: the step's start, not a later step's error", got)
	}
}

func TestLogJobCompletesBeforeItsLogIsPublished(t *testing.T) {
	notFound := &api.HTTPError{StatusCode: http.StatusNotFound}
	f := followFake("")
	f.MethodErrs = map[string]error{"JobLog": notFound}
	h := openRunningLog(t, f)

	job := h.logModel().job
	job.Status, job.Conclusion = github.RunCompleted, github.ConclusionFailure
	setJob(f, job)
	gen := h.logModel().pollGen
	h.poll()
	h.assertView("The job completed and GitHub hasn't published its log yet.", "Checking once more in 10s", "job completed: failure")
	if strings.Contains(h.view(), "The job is running") {
		t.Error("a completed job's unpublished log says the job is running")
	}
	if h.logModel().pollGen == gen {
		t.Fatal("the final log of a just-completed job isn't checked again")
	}

	h.poll()
	h.assertView("Couldn't load the log", "press R to retry")
	if n := h.countCalls("WorkflowJob o/r/503"); n != 2 {
		t.Errorf("WorkflowJob calls = %d, want 2: a completed job isn't fetched again", n)
	}
	gen = h.logModel().pollGen
	h.poll()
	if h.logModel().pollGen != gen {
		t.Error("a log still missing after the job completed is polled forever")
	}

	f.MethodErrs = nil
	f.Logs[runningJobID] = github.JobLog{Text: "final\n"}
	h.key("R")
	h.assertView("final", "(1 lines")
}

func TestLogDropsSupersededReplies(t *testing.T) {
	f := followFake("one\ntwo\n")
	h := openRunningLog(t, f)
	m := h.logModel()
	completed := m.job
	completed.Status = github.RunCompleted
	h.send(jobLogLoadedMsg{visit: m.visit, gen: m.loadGen - 1, job: &completed})
	if !h.logModel().live() {
		t.Error("an older reply turned the running job into a completed one")
	}
	h.assertView("(2 lines", "● live")

	t.Run("refresh cancels the waiting tick", func(t *testing.T) {
		waiting := h.logModel()
		h.key("R")
		before := h.countCalls("JobLog o/r/503")
		h.send(logPollMsg{visit: waiting.visit, gen: waiting.pollGen})
		if got := h.countCalls("JobLog o/r/503"); got != before {
			t.Errorf("the tick R replaced fetched the log: %d calls, want %d", got, before)
		}
	})
}
