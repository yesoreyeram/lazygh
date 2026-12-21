// Package github is lazygh's only gateway to the GitHub API. The UI depends on the Client
// interface; REST implements it with go-gh and Fake implements it for tests.
package github

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Repo identifies a repository.
type Repo struct {
	Owner string
	Name  string
}

func (r Repo) String() string {
	return r.Owner + "/" + r.Name
}

// ParseRepo parses "owner/name". Both parts must be valid GitHub names (letters, digits, '-',
// '_' and '.', but not "." or ".."), so a parsed Repo is always safe to put in an API path.
func ParseRepo(s string) (Repo, error) {
	owner, name, ok := strings.Cut(s, "/")
	if !ok || !validRepoPart(owner) || !validRepoPart(name) {
		return Repo{}, fmt.Errorf("invalid repository %q, want owner/name", s)
	}
	return Repo{Owner: owner, Name: name}, nil
}

// maxRepoPartLen bounds owner and repository names (GitHub allows 39 and 100 characters).
const maxRepoPartLen = 100

func validRepoPart(s string) bool {
	if s == "" || s == "." || s == ".." || len(s) > maxRepoPartLen {
		return false
	}
	for _, r := range s {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.'
		if !ok {
			return false
		}
	}
	return true
}

// Notification is one inbox thread.
type Notification struct {
	ID        string
	Repo      Repo
	Reason    string // review_requested, mention, author, ci_activity, ...
	Type      string // PullRequest, Issue, CheckSuite, Release, Discussion, ...
	Title     string
	Number    int // PR or issue number, 0 when the subject has none
	Unread    bool
	UpdatedAt time.Time
}

// IsPullRequest reports whether the thread is about a pull request.
func (n Notification) IsPullRequest() bool {
	return n.Type == "PullRequest" && n.Number > 0
}

// PullRequest is a PR as shown in lists.
type PullRequest struct {
	Repo      Repo
	Number    int
	Title     string
	Author    string
	Draft     bool
	UpdatedAt time.Time
	URL       string // html_url, display and browser only
}

// PullRequestDetail adds what the review screen needs.
type PullRequestDetail struct {
	PullRequest
	HeadSHA   string
	Body      string
	Additions int
	Deletions int
}

// ChangedFile is one file in a PR. Patch is empty for binary or very large files.
type ChangedFile struct {
	Filename  string
	Status    string // added, removed, modified, renamed, ...
	Additions int
	Deletions int
	Patch     string
	// PatchOmitted means lazygh dropped the patch because the pull request's patches together
	// passed MaxPatchBytes (SEC-FR-17); an empty Patch without it is GitHub's own omission.
	PatchOmitted bool
}

// ReviewEvent is the verdict of a submitted review.
type ReviewEvent string

const (
	EventApprove        ReviewEvent = "APPROVE"
	EventRequestChanges ReviewEvent = "REQUEST_CHANGES"
	EventComment        ReviewEvent = "COMMENT"
)

// Side is the side of the diff a comment is anchored to.
type Side string

const (
	SideLeft  Side = "LEFT"  // removed lines, old file numbering
	SideRight Side = "RIGHT" // added and context lines, new file numbering
)

// ReviewComment is a line comment inside a review. A multi-line comment also names the first
// line of its range (StartLine, StartSide); Line and Side are then its last line.
type ReviewComment struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line,omitempty"`
	StartSide Side   `json:"start_side,omitempty"`
	Line      int    `json:"line"`
	Side      Side   `json:"side"`
	Body      string `json:"body"`
}

// ReviewSubmission is one review sent in a single request.
type ReviewSubmission struct {
	CommitID string          `json:"commit_id"`
	Event    ReviewEvent     `json:"event"`
	Body     string          `json:"body,omitempty"`
	Comments []ReviewComment `json:"comments,omitempty"`
}

// Viewer is the signed-in user.
type Viewer struct {
	Login string
}

// RateLimit is the latest quota GitHub reported.
type RateLimit struct {
	Limit     int
	Remaining int
	Known     bool
}

// RunStatus is where a workflow run is in its lifecycle.
type RunStatus string

const (
	RunQueued     RunStatus = "queued"
	RunInProgress RunStatus = "in_progress"
	RunCompleted  RunStatus = "completed"
	// RunWaiting, RunPending and RunRequested are queued variants (environments, concurrency).
	RunWaiting   RunStatus = "waiting"
	RunPending   RunStatus = "pending"
	RunRequested RunStatus = "requested"
)

// RunConclusion is the result of a completed workflow run.
type RunConclusion string

const (
	ConclusionSuccess        RunConclusion = "success"
	ConclusionFailure        RunConclusion = "failure"
	ConclusionCancelled      RunConclusion = "cancelled"
	ConclusionSkipped        RunConclusion = "skipped"
	ConclusionNeutral        RunConclusion = "neutral"
	ConclusionTimedOut       RunConclusion = "timed_out"
	ConclusionActionRequired RunConclusion = "action_required"
	ConclusionStartupFailure RunConclusion = "startup_failure"
	ConclusionStale          RunConclusion = "stale"
)

// WorkflowRun is one GitHub Actions run as shown in the runs list.
type WorkflowRun struct {
	ID         int64
	Repo       Repo
	Workflow   string // workflow name, e.g. "CI"
	Title      string // display_title: commit message or PR title
	Branch     string
	Event      string // push, pull_request, schedule, ...
	Status     RunStatus
	Conclusion RunConclusion // empty until the run completes
	HeadSHA    string
	Number     int // run_number within the workflow
	Attempt    int
	Actor      string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// RerunScope selects which jobs of a completed workflow run run again (ACT-FR-04).
type RerunScope int

const (
	RerunFailedJobs RerunScope = iota // failed and cancelled jobs, with the jobs that depend on them
	RerunAllJobs                      // every job of the run
)

func (s RerunScope) String() string {
	if s == RerunAllJobs {
		return "all jobs"
	}
	return "failed jobs"
}

// RunFilter narrows a repository's workflow runs. HeadSHA selects the runs of one commit,
// such as a pull request's head.
type RunFilter struct {
	HeadSHA string
}

// WorkflowJob is one job of a workflow run with its steps (ACT-FR-02). StartedAt and
// CompletedAt are zero until the job starts or completes.
type WorkflowJob struct {
	ID          int64
	RunID       int64
	Name        string
	Status      RunStatus
	Conclusion  RunConclusion
	StartedAt   time.Time
	CompletedAt time.Time
	Steps       []JobStep
}

// JobStep is one step of a workflow job.
type JobStep struct {
	Number      int
	Name        string
	Status      RunStatus
	Conclusion  RunConclusion
	StartedAt   time.Time
	CompletedAt time.Time
}

// PRQuery selects a pull request list.
type PRQuery int

const (
	PRReviewRequested PRQuery = iota // open PRs requesting the viewer's review
	PRAuthored                       // open PRs authored by the viewer
)

// Client is everything the UI needs from GitHub.
type Client interface {
	Viewer(ctx context.Context) (Viewer, error)
	Notifications(ctx context.Context) ([]Notification, error)
	MarkThreadRead(ctx context.Context, threadID string) error
	MarkThreadDone(ctx context.Context, threadID string) error
	PullRequests(ctx context.Context, query PRQuery) ([]PullRequest, error)
	PullRequest(ctx context.Context, repo Repo, number int) (PullRequestDetail, error)
	PullRequestFiles(ctx context.Context, repo Repo, number int) ([]ChangedFile, error)
	SubmitReview(ctx context.Context, repo Repo, number int, review ReviewSubmission) error
	WorkflowRuns(ctx context.Context, repo Repo, filter RunFilter) ([]WorkflowRun, error)
	WorkflowJobs(ctx context.Context, repo Repo, runID int64) ([]WorkflowJob, error)
	WorkflowJob(ctx context.Context, repo Repo, jobID int64) (WorkflowJob, error)
	JobLog(ctx context.Context, repo Repo, jobID int64) (JobLog, error)
	RerunWorkflowRun(ctx context.Context, repo Repo, runID int64, scope RerunScope) error
	RerunJob(ctx context.Context, repo Repo, jobID int64) error
	// Scopes are the OAuth scopes reported by the last response (empty for fine-grained tokens).
	Scopes() []string
	// TokenKind tells classic tokens from fine-grained PATs and GitHub App tokens (AUTH-FR-08).
	TokenKind() TokenKind
	RateLimit() RateLimit
}
