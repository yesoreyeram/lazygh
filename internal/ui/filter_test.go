package ui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/yesoreyeram/lazygh/internal/github"
	"github.com/yesoreyeram/lazygh/internal/ui/theme"
)

func TestListFilterMatches(t *testing.T) {
	tests := []struct {
		name   string
		query  string
		fields []string
		want   bool
	}{
		{"no query matches everything", "", []string{"anything"}, true},
		{"only spaces is no filter", "   ", nil, true},
		{"case-insensitive substring", "PANEL", []string{"Fix panel render"}, true},
		{"every term must match", "fix alice", []string{"Fix panel", "alice"}, true},
		{"terms may sit in different fields", "o/r 42", []string{"o/r", "#42"}, true},
		{"a missing term fails", "fix bob", []string{"Fix panel", "alice"}, false},
		{"terms don't join across fields", "panelalice", []string{"Fix panel", "alice"}, false},
		{"unicode folds", "ÉTÉ", []string{"rapport d'été"}, true},
		{"escape bytes aren't searchable", "pwned", []string{"Fix \x1b]0;pwned\x07render"}, false},
		{"text around an escape still matches", "render", []string{"Fix \x1b]0;pwned\x07render"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := newListFilter(tt.query).matches(tt.fields...); got != tt.want {
				t.Errorf("matches(%q, %q) = %v, want %v", tt.query, tt.fields, got, tt.want)
			}
		})
	}
}

func TestFilterItemsKeepsOrderAndSharesWithoutFilter(t *testing.T) {
	items := []string{"alpha", "beta", "alphabet"}
	identity := func(s string) []string { return []string{s} }
	got := filterItems(items, newListFilter("alpha"), identity)
	if strings.Join(got, ",") != "alpha,alphabet" {
		t.Errorf("filtered = %v", got)
	}
	if all := filterItems(items, newListFilter(""), identity); len(all) != 3 || &all[0] != &items[0] {
		t.Error("without a filter the items should be returned as they are")
	}
}

// filterFake adds a third notification so a filter has something to hide.
func filterFake() *github.Fake {
	f := jobsFake()
	f.Inbox = append(f.Inbox, github.Notification{
		ID: "3", Repo: github.Repo{Owner: "acme", Name: "api"}, Reason: "review_requested", Type: "PullRequest",
		Title: "Bump deps", Number: 9, Unread: true, UpdatedAt: testNow.Add(-3 * time.Hour),
	})
	f.ReviewQueue = append(f.ReviewQueue, github.PullRequest{
		Repo: github.Repo{Owner: "acme", Name: "api"}, Number: 9, Title: "Bump deps", Author: "bob",
	})
	return f
}

func (h *harness) filter(text string) {
	h.t.Helper()
	h.key("/")
	h.typeText(text)
}

func TestInboxFilterNarrowsAsYouType(t *testing.T) {
	h := newHarness(t, filterFake())
	h.assertView("Inbox (3 unread)", "Bump deps", "Mentioned here")

	h.filter("acme")
	h.assertView("FILTER", "/acme", "enter keep filter", "esc clear filter",
		`Inbox (3 unread) · filter "acme": 1 of 3`, "Bump deps")
	for _, hidden := range []string{"Mentioned here", "Fix panel"} {
		if strings.Contains(h.view(), hidden) {
			t.Errorf("filter shows %q", hidden)
		}
	}

	h.key("enter") // keep the filter, back to normal keys
	h.assertView("NORMAL", `filter "acme": 1 of 3`)
	h.key("d") // acts on the filtered selection
	if !contains(h.fake.Calls, "MarkThreadDone 3") {
		t.Fatalf("calls = %v", h.fake.Calls)
	}
	h.assertView(`filter "acme": 0 of 2`, `No notifications match "acme".`, "esc to clear it")

	h.key("esc") // clears the filter
	h.assertView("Inbox (2 unread)", "Mentioned here", "Fix panel render")
	if strings.Contains(h.view(), `filter "`) {
		t.Error("esc left the filter in place")
	}
}

func TestFilterEditingKeys(t *testing.T) {
	t.Run("esc while typing clears", func(t *testing.T) {
		h := newHarness(t, filterFake())
		h.filter("acme")
		h.key("esc")
		h.assertView("NORMAL", "Inbox (3 unread)", "Mentioned here")
	})
	t.Run("slash edits the kept query", func(t *testing.T) {
		h := newHarness(t, filterFake())
		h.filter("mention")
		h.key("enter")
		h.key("/")
		h.assertView("/mention")
		h.send(tea.KeyPressMsg{Code: tea.KeyBackspace})
		h.assertView("/mentio")
	})
	t.Run("spaces only is no filter", func(t *testing.T) {
		h := newHarness(t, filterFake())
		h.filter("   ")
		h.key("enter")
		h.assertView("Inbox (3 unread)")
		if h.app.(App).inbox.filter.query != "" {
			t.Error("a blank query was kept")
		}
	})
	t.Run("paste filters", func(t *testing.T) {
		h := newHarness(t, filterFake())
		h.key("/")
		h.send(tea.PasteMsg{Content: "bump"})
		h.assertView(`filter "bump": 1 of 3`)
	})
	t.Run("keys go to the field, not the list", func(t *testing.T) {
		h := newHarness(t, filterFake())
		h.filter("dq")
		if contains(h.fake.Calls, "MarkThreadDone 2") {
			t.Error("d marked a thread done while typing a filter")
		}
		if h.quit {
			t.Error("q quit while typing a filter")
		}
	})
	t.Run("escape sequences in the query are not rendered", func(t *testing.T) {
		h := newHarness(t, filterFake())
		h.key("/")
		h.send(tea.PasteMsg{Content: "\x1b]0;pwned\x07"})
		h.key("enter")
		if raw := h.app.View().Content; strings.Contains(raw, "\x1b]0;") {
			t.Error("a pasted escape sequence reached the screen")
		}
	})
}

func TestFilterKeepsThroughRefresh(t *testing.T) {
	h := newHarness(t, filterFake())
	h.filter("acme")
	h.key("enter")
	h.key("R")
	h.assertView(`filter "acme": 1 of 3`, "Bump deps")
	if strings.Contains(h.view(), "Mentioned here") {
		t.Error("a refresh dropped the filter")
	}
}

func TestPRFilterAppliesToBothLists(t *testing.T) {
	h := newHarness(t, filterFake())
	h.command("prs")
	h.filter("alice")
	h.key("enter")
	h.assertView(`review requested (2) · filter "alice": 1 of 2`, "Fix panel render")
	if strings.Contains(h.view(), "Bump deps") {
		t.Error("filter shows bob's pull request")
	}
	h.key("tab")
	h.assertView(`authored by you (1) · filter "alice": 0 of 1`, `No pull requests match "alice".`)
	h.key("tab")
	h.key("enter") // opens the filtered selection
	h.assertView("o/r#42")
}

func TestPRFilterFindsDrafts(t *testing.T) {
	h := newHarness(t, filterFake())
	h.command("prs")
	h.key("tab")
	h.filter("draft")
	h.assertView(`filter "draft": 1 of 1`, "My change")
}

func TestRunsFilterAndEscOrder(t *testing.T) {
	h := newHarness(t, filterFake())
	h.command("runs o/r")
	h.filter("failure")
	h.key("enter")
	h.assertView(`filter "failure": 1 of`, "CI #42")
	if strings.Contains(h.view(), "CodeQL") {
		t.Error("filter shows a running run")
	}
	h.key("enter") // the filtered run's jobs
	h.assertView("Jobs · CI #42")
	h.key("esc")
	h.assertView("Workflow runs", `filter "failure"`) // the runs keep their filter

	h.key("esc") // first esc clears the filter
	h.assertView("Workflow runs", "CodeQL")
	h.key("esc") // second esc leaves the runs
	h.assertView("Inbox")
}

func TestRunsFilterKeepsFollowingHiddenRuns(t *testing.T) {
	h := openPRRuns(t, runsFake())
	h.filter("success")
	h.key("enter")
	if !h.runsModel().live() {
		t.Error("a filter that hides the running run stopped the list following it")
	}
}

func TestJobsFilterShowsMatchingStepsUnderTheirJob(t *testing.T) {
	h := openJobs(t, jobsFake())
	h.filter("coverage")
	h.key("enter")
	h.assertView(`filter "coverage": 1 of 3`, "test (ubuntu)", "└ 3 Upload coverage")
	for _, hidden := range []string{"Run tests", "lint", "Compile"} {
		if strings.Contains(h.view(), hidden) {
			t.Errorf("filter shows %q", hidden)
		}
	}

	h.key("/")
	h.send(tea.KeyPressMsg{Code: tea.KeyBackspace, Mod: tea.ModCtrl}) // clear the word
	h.typeText("lint")
	h.key("enter")
	h.assertView(`filter "lint": 1 of 3`, "lint", "└ 1 Set up job") // a matching job keeps its steps
}

func TestJobsFilterHidingEverything(t *testing.T) {
	h := openJobs(t, jobsFake())
	h.filter("nothing-matches")
	h.key("enter")
	h.assertView(`No jobs or steps match "nothing-matches".`)
	for _, k := range []string{"enter", "o", "f", "F", "j", "G"} {
		h.key(k) // none may index an empty tree
	}
	h.key("esc") // clears the filter
	h.key("esc") // back to the runs
	h.assertView("Workflow runs")
}

func TestJobsFilterThenRerunOffersTheRun(t *testing.T) {
	f := jobsFake()
	f.Jobs[9000000001][2].Status, f.Jobs[9000000001][2].Conclusion = github.RunCompleted, github.ConclusionSuccess
	f.Jobs[9000000001][2].Steps[0].Status = github.RunCompleted
	h := openJobs(t, f)
	h.filter("nothing-matches")
	h.key("enter")
	h.key("r")
	h.assertView("CONFIRM")
}

func TestSlashOnScreensWithoutAList(t *testing.T) {
	h := openJobs(t, jobsFake())
	h.key("enter") // the log
	h.key("/")
	if h.app.(App).filterMode {
		t.Error("/ opened a filter on the log screen")
	}
}

func TestFilterFitsSmallAndLargeTerminals(t *testing.T) {
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 200, Height: 50}} {
		h := newHarness(t, filterFake())
		h.send(size)
		h.filter("acme")
		for i, line := range strings.Split(h.view(), "\n") {
			if w := ansi.StringWidth(line); w > size.Width {
				t.Errorf("%dx%d: line %d is %d wide", size.Width, size.Height, i, w)
			}
		}
		if got := len(strings.Split(h.view(), "\n")); got != size.Height {
			t.Errorf("%dx%d: %d lines", size.Width, size.Height, got)
		}
		h.assertView("FILTER", `filter "acme": 1 of 3`)
	}
}

// FuzzListFilter checks that any query is safe to match and that a row always matches a query
// made of the text it shows.
func FuzzListFilter(f *testing.F) {
	for _, seed := range []string{"", "Fix panel", "ÉTÉ", "\x1b]0;pwned\x07", "a\u202eb", "İstanbul", "\x00\t\n"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, field string) {
		shown := theme.Sanitize(field)
		if !newListFilter(shown).matches(field) {
			t.Errorf("%q doesn't match its own text %q", field, shown)
		}
		newListFilter(field).matches(shown, field) // must not panic
	})
}

func TestJobsFilterFailureJumpsToAFailedJobWhoseFailedStepIsHidden(t *testing.T) {
	h := openJobs(t, jobsFake())
	h.filter("coverage") // keeps the failed job "test", hides its failed step "Run tests"
	h.key("enter")
	h.key("G")
	h.key("f")
	if got := h.app.(App).jobs.cursor.pos; got != 0 {
		t.Errorf("f moved to row %d, want 0 (the failed job)", got)
	}
	if strings.Contains(h.view(), "no failed jobs or steps") {
		t.Error("f reported no failures while a failed job is shown")
	}
}
