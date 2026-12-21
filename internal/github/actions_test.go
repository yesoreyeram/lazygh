package github

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestWorkflowJobs(t *testing.T) {
	jobs := `{"total_count":2,"jobs":[
		{"id":501,"run_id":9000000001,"name":"test (ubuntu)","status":"completed","conclusion":"failure",
		 "started_at":"2026-12-18T10:00:00Z","completed_at":"2026-12-18T10:03:30Z",
		 "html_url":"https://evil.example/ignored",
		 "steps":[
			{"number":1,"name":"Set up job","status":"completed","conclusion":"success",
			 "started_at":"2026-12-18T10:00:00Z","completed_at":"2026-12-18T10:00:05Z"},
			{"number":2,"name":"Run tests","status":"completed","conclusion":"failure",
			 "started_at":"2026-12-18T10:00:05Z","completed_at":"2026-12-18T10:03:25Z"}]},
		{"id":502,"run_id":9000000001,"name":"lint","status":"queued","conclusion":null,
		 "started_at":null,"completed_at":null,"steps":[]}
	]}`
	c, fake := newTestClient(t, map[string]string{"GET /repos/o/r/actions/runs/9000000001/jobs": jobs})
	got, err := c.WorkflowJobs(context.Background(), Repo{"o", "r"}, 9000000001)
	if err != nil {
		t.Fatal(err)
	}
	req := fake.last()
	query, _ := url.ParseQuery(req.Query)
	want := url.Values{"filter": {"latest"}, "per_page": {"100"}, "page": {"1"}}
	if req.Method != http.MethodGet || req.Path != "/repos/o/r/actions/runs/9000000001/jobs" || query.Encode() != want.Encode() {
		t.Errorf("request = %s %s?%s", req.Method, req.Path, req.Query)
	}
	if len(fake.requests) != 1 {
		t.Errorf("requests = %d, want 1", len(fake.requests))
	}
	if len(got) != 2 {
		t.Fatalf("jobs = %+v", got)
	}
	first := got[0]
	at := func(min, sec int) time.Time { return time.Date(2026, 12, 18, 10, min, sec, 0, time.UTC) }
	if first.ID != 501 || first.RunID != 9000000001 || first.Name != "test (ubuntu)" ||
		first.Status != RunCompleted || first.Conclusion != ConclusionFailure ||
		!first.StartedAt.Equal(at(0, 0)) || !first.CompletedAt.Equal(at(3, 30)) {
		t.Errorf("job = %+v", first)
	}
	wantStep := JobStep{Number: 2, Name: "Run tests", Status: RunCompleted, Conclusion: ConclusionFailure, StartedAt: at(0, 5), CompletedAt: at(3, 25)}
	if len(first.Steps) != 2 || !equalStep(first.Steps[1], wantStep) {
		t.Errorf("steps = %+v", first.Steps)
	}
	queued := got[1]
	if queued.Status != RunQueued || queued.Conclusion != "" || !queued.StartedAt.IsZero() || len(queued.Steps) != 0 {
		t.Errorf("queued job = %+v", queued)
	}
}

func equalStep(a, b JobStep) bool {
	return a.Number == b.Number && a.Name == b.Name && a.Status == b.Status && a.Conclusion == b.Conclusion &&
		a.StartedAt.Equal(b.StartedAt) && a.CompletedAt.Equal(b.CompletedAt)
}

func TestWorkflowJobsFollowsPages(t *testing.T) {
	page := func(from, n, total int) string {
		items := make([]string, n)
		for i := range items {
			items[i] = fmt.Sprintf(`{"id":%d,"name":"job %d","status":"completed","conclusion":"success"}`, from+i, from+i)
		}
		return fmt.Sprintf(`{"total_count":%d,"jobs":[%s]}`, total, strings.Join(items, ","))
	}
	base := "GET /repos/o/r/actions/runs/7/jobs?filter=latest&page=%d&per_page=100"
	c, fake := newTestClient(t, map[string]string{
		fmt.Sprintf(base, 1): page(1, 100, 101),
		fmt.Sprintf(base, 2): page(101, 1, 101),
	})
	got, err := c.WorkflowJobs(context.Background(), Repo{"o", "r"}, 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 101 || got[100].ID != 101 {
		t.Fatalf("got %d jobs", len(got))
	}
	if len(fake.requests) != 2 {
		t.Errorf("requests = %d, want 2", len(fake.requests))
	}
}

func TestWorkflowJobsWrapsErrors(t *testing.T) {
	c, _ := newTestClient(t, map[string]string{})
	_, err := c.WorkflowJobs(context.Background(), Repo{"o", "r"}, 7)
	if err == nil || !strings.Contains(err.Error(), "list jobs of run 7 in o/r") {
		t.Errorf("err = %v", err)
	}
}

func TestWorkflowJob(t *testing.T) {
	job := `{"id":501,"run_id":9000000001,"name":"test","status":"in_progress","conclusion":null,
		"started_at":"2026-12-18T10:00:00Z","completed_at":null,
		"steps":[{"number":1,"name":"Set up job","status":"in_progress","conclusion":null,
		 "started_at":"2026-12-18T10:00:00Z","completed_at":null}]}`
	c, fake := newTestClient(t, map[string]string{"GET /repos/o/r/actions/jobs/501": job})
	got, err := c.WorkflowJob(context.Background(), Repo{"o", "r"}, 501)
	if err != nil {
		t.Fatal(err)
	}
	if req := fake.last(); req.Method != http.MethodGet || req.Path != "/repos/o/r/actions/jobs/501" || req.Query != "" || req.Body != "" {
		t.Errorf("request = %s %s?%s body %q", req.Method, req.Path, req.Query, req.Body)
	}
	if got.ID != 501 || got.Status != RunInProgress || got.Conclusion != "" || !got.CompletedAt.IsZero() ||
		len(got.Steps) != 1 || got.Steps[0].Status != RunInProgress {
		t.Errorf("job = %+v", got)
	}
}

func TestWorkflowJobErrors(t *testing.T) {
	c, _ := newTestClient(t, map[string]string{}) // every request is a 404
	_, err := c.WorkflowJob(context.Background(), Repo{"o", "r"}, 7)
	if err == nil || !strings.Contains(err.Error(), "get job 7 in o/r") {
		t.Errorf("err = %v", err)
	}
	if !IsNotFound(err) {
		t.Errorf("IsNotFound(%v) = false", err)
	}
	if IsNotFound(fmt.Errorf("other")) {
		t.Error("IsNotFound(plain error) = true")
	}
}

func TestRerunWorkflowRun(t *testing.T) {
	for _, tc := range []struct {
		scope    RerunScope
		wantPath string
	}{
		{RerunFailedJobs, "/repos/o/r/actions/runs/9000000001/rerun-failed-jobs"},
		{RerunAllJobs, "/repos/o/r/actions/runs/9000000001/rerun"},
	} {
		t.Run(tc.scope.String(), func(t *testing.T) {
			// GitHub answers a re-run with 201 Created and no body.
			c, fake := newTestClient(t, map[string]string{"POST " + tc.wantPath: ""})
			fake.statuses = map[string]int{"POST " + tc.wantPath: http.StatusCreated}
			if err := c.RerunWorkflowRun(context.Background(), Repo{"o", "r"}, 9000000001, tc.scope); err != nil {
				t.Fatal(err)
			}
			req := fake.last()
			if req.Method != http.MethodPost || req.Path != tc.wantPath || req.Query != "" || req.Body != "" {
				t.Errorf("request = %s %s?%s body %q", req.Method, req.Path, req.Query, req.Body)
			}
			if len(fake.requests) != 1 {
				t.Errorf("requests = %d, want 1", len(fake.requests))
			}
		})
	}
}

func TestRerunJob(t *testing.T) {
	c, fake := newTestClient(t, map[string]string{"POST /repos/o/r/actions/jobs/502/rerun": ""})
	fake.statuses = map[string]int{"POST /repos/o/r/actions/jobs/502/rerun": http.StatusCreated}
	if err := c.RerunJob(context.Background(), Repo{"o", "r"}, 502); err != nil {
		t.Fatal(err)
	}
	if req := fake.last(); req.Method != http.MethodPost || req.Path != "/repos/o/r/actions/jobs/502/rerun" || req.Body != "" {
		t.Errorf("request = %s %s body %q", req.Method, req.Path, req.Body)
	}
}

func TestRerunErrorsNameTheRun(t *testing.T) {
	c, _ := newTestClient(t, map[string]string{}) // every request is a 404
	err := c.RerunWorkflowRun(context.Background(), Repo{"o", "r"}, 7, RerunFailedJobs)
	if err == nil || !strings.Contains(err.Error(), "re-run failed jobs of run 7 in o/r") {
		t.Errorf("err = %v", err)
	}
	if err := c.RerunJob(context.Background(), Repo{"o", "r"}, 8); err == nil || !strings.Contains(err.Error(), "re-run job 8 in o/r") {
		t.Errorf("err = %v", err)
	}
}
