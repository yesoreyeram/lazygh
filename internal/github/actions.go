package github

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

type workflowRunJSON struct {
	ID           int64         `json:"id"`
	Name         string        `json:"name"`
	DisplayTitle string        `json:"display_title"`
	HeadBranch   string        `json:"head_branch"`
	HeadSHA      string        `json:"head_sha"`
	Event        string        `json:"event"`
	Status       RunStatus     `json:"status"`
	Conclusion   RunConclusion `json:"conclusion"`
	RunNumber    int           `json:"run_number"`
	RunAttempt   int           `json:"run_attempt"`
	CreatedAt    time.Time     `json:"created_at"`
	UpdatedAt    time.Time     `json:"updated_at"`
	Actor        struct {
		Login string `json:"login"`
	} `json:"actor"`
}

// WorkflowRuns lists the most recent workflow runs of a repository, newest first, optionally
// only those of one commit (ACT-FR-01).
func (c *REST) WorkflowRuns(ctx context.Context, repo Repo, filter RunFilter) ([]WorkflowRun, error) {
	params := url.Values{"per_page": {strconv.Itoa(maxListItems)}}
	if filter.HeadSHA != "" {
		params.Set("head_sha", filter.HeadSHA)
	}
	var resp struct {
		WorkflowRuns []workflowRunJSON `json:"workflow_runs"`
	}
	path := repoPath(repo) + "/actions/runs?" + params.Encode()
	if err := c.do(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return nil, fmt.Errorf("list workflow runs of %s: %w", repo, err)
	}
	out := make([]WorkflowRun, 0, len(resp.WorkflowRuns))
	for _, r := range resp.WorkflowRuns {
		out = append(out, WorkflowRun{
			ID: r.ID, Repo: repo, Workflow: r.Name, Title: r.DisplayTitle, Branch: r.HeadBranch,
			Event: r.Event, Status: r.Status, Conclusion: r.Conclusion, HeadSHA: r.HeadSHA,
			Number: r.RunNumber, Attempt: r.RunAttempt, Actor: r.Actor.Login,
			CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		})
	}
	return out, nil
}

func repoPath(repo Repo) string {
	return "repos/" + url.PathEscape(repo.Owner) + "/" + url.PathEscape(repo.Name)
}

// maxJobPages bounds job listing: 1,000 jobs covers the largest matrices (GitHub caps a
// matrix at 256 jobs per workflow).
const maxJobPages = 10

type jobStepJSON struct {
	Number      int           `json:"number"`
	Name        string        `json:"name"`
	Status      RunStatus     `json:"status"`
	Conclusion  RunConclusion `json:"conclusion"`
	StartedAt   *time.Time    `json:"started_at"`
	CompletedAt *time.Time    `json:"completed_at"`
}

type workflowJobJSON struct {
	ID          int64         `json:"id"`
	RunID       int64         `json:"run_id"`
	Name        string        `json:"name"`
	Status      RunStatus     `json:"status"`
	Conclusion  RunConclusion `json:"conclusion"`
	StartedAt   *time.Time    `json:"started_at"`
	CompletedAt *time.Time    `json:"completed_at"`
	Steps       []jobStepJSON `json:"steps"`
}

// WorkflowJobs lists the jobs of a run's latest attempt with their steps, in the order GitHub
// returns them (ACT-FR-02).
func (c *REST) WorkflowJobs(ctx context.Context, repo Repo, runID int64) ([]WorkflowJob, error) {
	var out []WorkflowJob
	for page := 1; page <= maxJobPages; page++ {
		var resp struct {
			TotalCount int               `json:"total_count"`
			Jobs       []workflowJobJSON `json:"jobs"`
		}
		params := url.Values{"filter": {"latest"}, "per_page": {strconv.Itoa(pageSize)}, "page": {strconv.Itoa(page)}}
		path := fmt.Sprintf("%s/actions/runs/%d/jobs?%s", repoPath(repo), runID, params.Encode())
		if err := c.do(ctx, http.MethodGet, path, nil, &resp); err != nil {
			return nil, fmt.Errorf("list jobs of run %d in %s: %w", runID, repo, err)
		}
		for _, j := range resp.Jobs {
			out = append(out, j.toJob())
		}
		if len(resp.Jobs) < pageSize || len(out) >= resp.TotalCount {
			break
		}
	}
	return out, nil
}

// WorkflowJob gets one job with its steps, to follow its state while its log is open
// (ACT-FR-07).
func (c *REST) WorkflowJob(ctx context.Context, repo Repo, jobID int64) (WorkflowJob, error) {
	var resp workflowJobJSON
	path := fmt.Sprintf("%s/actions/jobs/%d", repoPath(repo), jobID)
	if err := c.do(ctx, http.MethodGet, path, nil, &resp); err != nil {
		return WorkflowJob{}, fmt.Errorf("get job %d in %s: %w", jobID, repo, err)
	}
	return resp.toJob(), nil
}

func (j workflowJobJSON) toJob() WorkflowJob {
	steps := make([]JobStep, 0, len(j.Steps))
	for _, s := range j.Steps {
		steps = append(steps, JobStep{
			Number: s.Number, Name: s.Name, Status: s.Status, Conclusion: s.Conclusion,
			StartedAt: timeOrZero(s.StartedAt), CompletedAt: timeOrZero(s.CompletedAt),
		})
	}
	return WorkflowJob{
		ID: j.ID, RunID: j.RunID, Name: j.Name, Status: j.Status, Conclusion: j.Conclusion,
		StartedAt: timeOrZero(j.StartedAt), CompletedAt: timeOrZero(j.CompletedAt), Steps: steps,
	}
}

// timeOrZero maps a JSON null timestamp to the zero time.
func timeOrZero(t *time.Time) time.Time {
	if t == nil {
		return time.Time{}
	}
	return *t
}

// RerunWorkflowRun starts a new attempt of a completed run with its failed jobs or all of its
// jobs (ACT-FR-04). GitHub refuses runs that are still in progress.
func (c *REST) RerunWorkflowRun(ctx context.Context, repo Repo, runID int64, scope RerunScope) error {
	endpoint := "rerun-failed-jobs"
	if scope == RerunAllJobs {
		endpoint = "rerun"
	}
	path := fmt.Sprintf("%s/actions/runs/%d/%s", repoPath(repo), runID, endpoint)
	if err := c.do(ctx, http.MethodPost, path, nil, nil); err != nil {
		return fmt.Errorf("re-run %s of run %d in %s: %w", scope, runID, repo, err)
	}
	return nil
}

// RerunJob re-runs one completed job and the jobs that depend on it (ACT-FR-04).
func (c *REST) RerunJob(ctx context.Context, repo Repo, jobID int64) error {
	path := fmt.Sprintf("%s/actions/jobs/%d/rerun", repoPath(repo), jobID)
	if err := c.do(ctx, http.MethodPost, path, nil, nil); err != nil {
		return fmt.Errorf("re-run job %d in %s: %w", jobID, repo, err)
	}
	return nil
}
