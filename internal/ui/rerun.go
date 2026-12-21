package ui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/yesoreyeram/lazygh/internal/github"
	"github.com/yesoreyeram/lazygh/internal/ui/theme"
)

// rerunRequest is one re-run the user confirmed (ACT-FR-04).
type rerunRequest struct {
	repo  github.Repo
	runID int64
	jobID int64 // when > 0 only this job and the jobs that depend on it run again
	scope github.RerunScope
	label string // what runs again, e.g. "CI #42 · failed jobs"; from the API, sanitize to render
}

type rerunDoneMsg struct {
	req rerunRequest
	err error
}

// rerunCmd sends a confirmed re-run without blocking Update.
func (d Deps) rerunCmd(req rerunRequest) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := d.ctx()
		defer cancel()
		var err error
		if req.jobID > 0 {
			err = d.Client.RerunJob(ctx, req.repo, req.jobID)
		} else {
			err = d.Client.RerunWorkflowRun(ctx, req.repo, req.runID, req.scope)
		}
		return rerunDoneMsg{req: req, err: err}
	}
}

type rerunOption struct {
	key, desc string
	req       rerunRequest
}

// rerunPrompt asks which jobs of a run to re-run. Re-running spends CI minutes, so nothing is
// sent until the user picks an option; esc cancels. The zero value is a closed prompt.
type rerunPrompt struct {
	subject string // the run, e.g. "CI #42"
	options []rerunOption
}

// newRerunPrompt offers the re-runs GitHub accepts for a completed run: its failed jobs when
// some failed or were cancelled, all of its jobs, and job on its own when it is given and has
// completed.
func newRerunPrompt(run github.WorkflowRun, failed bool, job *github.WorkflowJob) rerunPrompt {
	subject := runLabel(run)
	base := rerunRequest{repo: run.Repo, runID: run.ID}
	p := rerunPrompt{subject: subject}
	if failed {
		req := base
		req.scope, req.label = github.RerunFailedJobs, subject+" · failed jobs"
		p.options = append(p.options, rerunOption{key: "f", desc: "failed jobs", req: req})
	}
	all := base
	all.scope, all.label = github.RerunAllJobs, subject+" · all jobs"
	p.options = append(p.options, rerunOption{key: "a", desc: "all jobs", req: all})
	if job != nil && job.Status == github.RunCompleted {
		req := base
		req.jobID, req.label = job.ID, subject+" · job "+job.Name
		p.options = append(p.options, rerunOption{key: "j", desc: "job " + theme.Sanitize(job.Name), req: req})
	}
	return p
}

func (p rerunPrompt) active() bool {
	return len(p.options) > 0
}

// handleKey closes the prompt on esc or n, and on an option's key also returns the command that
// sends it. Other keys leave the prompt open.
func (p rerunPrompt) handleKey(key string, deps Deps) (rerunPrompt, tea.Cmd) {
	if key == "esc" || key == "n" {
		return rerunPrompt{}, infoStatus("re-run cancelled")
	}
	for _, o := range p.options {
		if o.key == key {
			return rerunPrompt{}, deps.rerunCmd(o.req)
		}
	}
	return p, nil
}

// Question is the footer text while the prompt is open.
func (p rerunPrompt) Question() string {
	return "Re-run " + theme.Sanitize(p.subject) + "?"
}

// Hints are the prompt's choices, shown instead of the screen's keys.
func (p rerunPrompt) Hints() []theme.Hint {
	hints := make([]theme.Hint, 0, len(p.options)+1)
	for _, o := range p.options {
		hints = append(hints, theme.Hint{Key: o.key, Desc: o.desc})
	}
	return append(hints, theme.Hint{Key: "esc", Desc: "cancel"})
}

// runLabel names a run, e.g. "CI #42".
func runLabel(run github.WorkflowRun) string {
	if run.Number > 0 {
		return fmt.Sprintf("%s #%d", run.Workflow, run.Number)
	}
	return run.Workflow
}

// rerunsFailed reports whether a run or job conclusion leaves jobs for "re-run failed jobs",
// which also re-runs cancelled jobs.
func rerunsFailed(conclusion github.RunConclusion) bool {
	switch conclusion {
	case github.ConclusionFailure, github.ConclusionTimedOut, github.ConclusionCancelled:
		return true
	}
	return false
}

// stillRunning is the footer note for a run GitHub won't re-run yet.
func stillRunning(run github.WorkflowRun) tea.Cmd {
	return infoStatus(runLabel(run) + " is still running; re-run it once it completes")
}
