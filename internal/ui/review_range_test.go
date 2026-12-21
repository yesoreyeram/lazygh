package ui

import (
	"strings"
	"testing"

	"github.com/yesoreyeram/lazygh/internal/github"
)

// Rows of testPatch: 0 hunk, 1 context (1,1), 2 removed (old 2), 3 added (new 2),
// 4 added (new 3), 5 context (3,4). The review opens on row 1.

func submitApproval(t *testing.T, h *harness) github.ReviewSubmission {
	t.Helper()
	h.key("S")
	h.key("tab") // Comment → Approve: no summary needed
	h.key("ctrl+s")
	if len(h.fake.Submitted) != 1 {
		t.Fatalf("submitted %d reviews", len(h.fake.Submitted))
	}
	return h.fake.Submitted[0]
}

func TestReviewRangeComment(t *testing.T) {
	h := newHarness(t, sampleFake())
	h.key("enter")
	h.key("j") // removed line (old 2)
	h.key("v")
	h.key("j")
	h.key("j") // second added line (new 3)
	h.assertView("SELECT", "┃", "c comment lines", "esc cancel selection")
	h.key("c")
	h.assertView("Comment · main.go:2 (old) – 3 (new)")
	h.typeText("rename both")
	h.key("ctrl+s")
	h.assertView("REVIEW", "1 pending comment(s)", "│ on 2 (old) – 3 (new)", "│ rename both")

	// c on the range's last line edits the comment and keeps its range.
	h.key("c")
	h.assertView("Comment · main.go:2 (old) – 3 (new)")
	h.typeText("!")
	h.key("ctrl+s")

	got := submitApproval(t, h)
	want := github.ReviewComment{Path: "main.go", StartLine: 2, StartSide: github.SideLeft, Line: 3, Side: github.SideRight, Body: "rename both!"}
	if len(got.Comments) != 1 || got.Comments[0] != want {
		t.Errorf("comments = %+v, want %+v", got.Comments, want)
	}
}

func TestReviewRangeSuggestion(t *testing.T) {
	h := newHarness(t, sampleFake())
	h.key("enter")
	h.key("j")
	h.key("j") // first added line (new 2)
	h.key("v")
	h.key("j")
	h.key("s")
	h.assertView("Comment · main.go:2–3 (new)")
	h.key("ctrl+s")
	got := submitApproval(t, h)
	want := github.ReviewComment{
		Path: "main.go", StartLine: 2, StartSide: github.SideRight, Line: 3, Side: github.SideRight,
		Body: "```suggestion\nvar x = 2\nvar y = 3\n```",
	}
	if len(got.Comments) != 1 || got.Comments[0] != want {
		t.Errorf("comments = %+v, want %+v", got.Comments, want)
	}
}

func TestReviewSelectionGuards(t *testing.T) {
	newBeforeOld := sampleFake()
	newBeforeOld.Files[42][0].Patch = "@@ -1,2 +1,2 @@\n+a\n ctx\n-b"
	tests := []struct {
		name string
		fake *github.Fake
		keys []string
		want string
		mode string // a refused comment keeps the selection so it can be adjusted
	}{
		{name: "start on the hunk header", fake: sampleFake(), keys: []string{"g", "v"}, want: "start a selection on an added, removed or unchanged line", mode: "REVIEW"},
		{name: "suggest over removed lines", fake: sampleFake(), keys: []string{"j", "v", "j", "s"}, want: "suggestions replace new lines", mode: "SELECT"},
		{name: "new line before removed line", fake: newBeforeOld, keys: []string{"v", "j", "j", "c"}, want: "a selection can't start on a new line and end on a removed one", mode: "SELECT"},
		{name: "esc cancels and stays", fake: sampleFake(), keys: []string{"v", "j", "esc"}, want: "selection cancelled", mode: "REVIEW"},
		{name: "v again cancels", fake: sampleFake(), keys: []string{"v", "v"}, want: "selection cancelled", mode: "REVIEW"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t, tt.fake)
			h.key("enter")
			for _, k := range tt.keys {
				h.key(k)
			}
			h.assertView(tt.want, tt.mode, "o/r#42")
			if mode := h.app.(App).review.Mode(); mode != tt.mode {
				t.Errorf("mode = %s, want %s", mode, tt.mode)
			}
		})
	}
}

func TestReviewSelectionEndsWithFileChange(t *testing.T) {
	h := newHarness(t, sampleFake())
	h.key("enter")
	h.key("v")
	h.key("]")
	h.key("[")
	if h.app.(App).review.selecting {
		t.Error("the selection survived a file change")
	}
	h.key("esc")
	h.assertView("Inbox (2 unread)")
}

// TestReviewRangeStaysMarkedWhileEditing: the range shows while its comment is written, and
// esc in the editor returns to the selection rather than dropping it.
func TestReviewRangeStaysMarkedWhileEditing(t *testing.T) {
	h := newHarness(t, sampleFake())
	h.key("enter")
	h.key("v")
	h.key("j")
	h.key("c")
	h.assertView("COMMENT", "┃")
	h.key("esc")
	h.assertView("SELECT", "┃", "comment discarded")
	h.key("c")
	h.typeText("x")
	h.key("ctrl+s")
	h.assertView("REVIEW")
	if strings.Contains(h.view(), "┃") {
		t.Error("the range is still marked after its comment was saved")
	}
}
