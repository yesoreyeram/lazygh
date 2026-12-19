package github

import (
	"context"
	"fmt"
	"strings"
	"sync"
)

// Fake is an in-memory Client for tests. Set the fields to control responses; Calls and
// Submitted record what the code under test did.
type Fake struct {
	ViewerResult Viewer
	Inbox        []Notification
	ReviewQueue  []PullRequest
	Authored     []PullRequest
	Details      map[int]PullRequestDetail
	// DetailUpdates are returned by successive PullRequest calls before Details, to simulate
	// pushes while a pull request loads.
	DetailUpdates map[int][]PullRequestDetail
	Files         map[int][]ChangedFile
	Runs          []WorkflowRun           // WorkflowRuns returns those of the requested repo and head
	Jobs          map[int64][]WorkflowJob // WorkflowJobs returns those of the requested run
	Logs          map[int64]JobLog        // JobLog returns the log of the requested job
	GrantedScopes []string
	Kind          TokenKind
	Rate          RateLimit
	Err           error // returned by every call when set
	// MethodErrs fails single methods, keyed by name ("SubmitReview"); it takes precedence
	// over Err.
	MethodErrs map[string]error

	mu        sync.Mutex
	Calls     []string
	Submitted []ReviewSubmission
}

var _ Client = (*Fake)(nil)

func (f *Fake) record(call string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Calls = append(f.Calls, call)
	method, _, _ := strings.Cut(call, " ")
	if err, ok := f.MethodErrs[method]; ok {
		return err
	}
	return f.Err
}

func (f *Fake) Viewer(context.Context) (Viewer, error) {
	return f.ViewerResult, f.record("Viewer")
}

func (f *Fake) Notifications(context.Context) ([]Notification, error) {
	return f.Inbox, f.record("Notifications")
}

func (f *Fake) MarkThreadRead(_ context.Context, id string) error {
	return f.record("MarkThreadRead " + id)
}

func (f *Fake) MarkThreadDone(_ context.Context, id string) error {
	return f.record("MarkThreadDone " + id)
}

func (f *Fake) PullRequests(_ context.Context, q PRQuery) ([]PullRequest, error) {
	if q == PRAuthored {
		return f.Authored, f.record("PullRequests authored")
	}
	return f.ReviewQueue, f.record("PullRequests review-requested")
}

func (f *Fake) PullRequest(_ context.Context, _ Repo, n int) (PullRequestDetail, error) {
	err := f.record("PullRequest")
	f.mu.Lock()
	defer f.mu.Unlock()
	if updates := f.DetailUpdates[n]; len(updates) > 0 {
		f.DetailUpdates[n] = updates[1:]
		return updates[0], err
	}
	return f.Details[n], err
}

func (f *Fake) PullRequestFiles(_ context.Context, _ Repo, n int) ([]ChangedFile, error) {
	return f.Files[n], f.record("PullRequestFiles")
}

func (f *Fake) SubmitReview(_ context.Context, _ Repo, _ int, r ReviewSubmission) error {
	if err := f.record("SubmitReview"); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Submitted = append(f.Submitted, r)
	return nil
}

func (f *Fake) WorkflowRuns(_ context.Context, repo Repo, filter RunFilter) ([]WorkflowRun, error) {
	call := "WorkflowRuns " + repo.String()
	if filter.HeadSHA != "" {
		call += "@" + filter.HeadSHA
	}
	var out []WorkflowRun
	for _, r := range f.Runs {
		if r.Repo == repo && (filter.HeadSHA == "" || r.HeadSHA == filter.HeadSHA) {
			out = append(out, r)
		}
	}
	return out, f.record(call)
}

func (f *Fake) WorkflowJobs(_ context.Context, repo Repo, runID int64) ([]WorkflowJob, error) {
	return f.Jobs[runID], f.record(fmt.Sprintf("WorkflowJobs %s/%d", repo, runID))
}

// WorkflowJob returns the job with jobID from Jobs, or the zero job when there is none.
func (f *Fake) WorkflowJob(_ context.Context, repo Repo, jobID int64) (WorkflowJob, error) {
	var found WorkflowJob
	for _, jobs := range f.Jobs {
		for _, j := range jobs {
			if j.ID == jobID {
				found = j
			}
		}
	}
	return found, f.record(fmt.Sprintf("WorkflowJob %s/%d", repo, jobID))
}

func (f *Fake) JobLog(_ context.Context, repo Repo, jobID int64) (JobLog, error) {
	return f.Logs[jobID], f.record(fmt.Sprintf("JobLog %s/%d", repo, jobID))
}

func (f *Fake) RerunWorkflowRun(_ context.Context, repo Repo, runID int64, scope RerunScope) error {
	return f.record(fmt.Sprintf("RerunWorkflowRun %s/%d %s", repo, runID, scope))
}

func (f *Fake) RerunJob(_ context.Context, repo Repo, jobID int64) error {
	return f.record(fmt.Sprintf("RerunJob %s/%d", repo, jobID))
}

func (f *Fake) Scopes() []string     { return f.GrantedScopes }
func (f *Fake) RateLimit() RateLimit { return f.Rate }
func (f *Fake) TokenKind() TokenKind { return f.Kind }
