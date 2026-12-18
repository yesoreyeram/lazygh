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
