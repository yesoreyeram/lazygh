package ui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/yesoreyeram/lazygh/internal/github"
)

// submitComment saves the editor's draft and sends it as a "comment" review with a summary.
func (h *harness) submitComment() {
	h.t.Helper()
	h.key("ctrl+s")
	h.key("S")
	h.typeText("see inline")
	h.key("ctrl+s")
}

func TestPasteReachesTextFields(t *testing.T) {
	t.Run("comment editor keeps pasted tabs", func(t *testing.T) {
		fake := sampleFake()
		h := newHarness(t, fake)
		h.key("enter")
		h.key("c")
		h.send(tea.PasteMsg{Content: "pasted\ttext"})
		h.assertView("pasted" + tabMarker + "text")
		h.submitComment()
		if len(fake.Submitted) != 1 || fake.Submitted[0].Comments[0].Body != "pasted\ttext" {
			t.Fatalf("submitted %+v", fake.Submitted)
		}
	})
	t.Run("comment editor keeps literal tab markers", func(t *testing.T) {
		fake := sampleFake()
		h := newHarness(t, fake)
		h.key("enter")
		h.key("c")
		h.send(tea.PasteMsg{Content: "a⇥b\tc"})
		h.assertView("a" + markerEscape + tabMarker + "b" + tabMarker + "c")
		h.submitComment()
		if len(fake.Submitted) != 1 || fake.Submitted[0].Comments[0].Body != "a⇥b\tc" {
			t.Fatalf("submitted %+v", fake.Submitted)
		}
	})
	t.Run("review summary", func(t *testing.T) {
		fake := sampleFake()
		h := newHarness(t, fake)
		h.key("enter")
		h.key("S")
		h.key("tab") // Request changes
		h.send(tea.PasteMsg{Content: "Please split this PR"})
		h.key("ctrl+s")
		if len(fake.Submitted) != 1 || fake.Submitted[0].Body != "Please split this PR" {
			t.Fatalf("submitted %+v", fake.Submitted)
		}
	})
	t.Run("command bar", func(t *testing.T) {
		h := newHarness(t, sampleFake())
		h.key(":")
		h.send(tea.PasteMsg{Content: "prs"})
		h.key("enter")
		h.assertView("<prs>", "alice")
	})
	t.Run("ignored while browsing", func(t *testing.T) {
		fake := sampleFake()
		h := newHarness(t, fake)
		h.key("enter")
		h.send(tea.PasteMsg{Content: "x"})
		h.assertView("REVIEW", "main.go")
	})
}

// A review that finishes loading while the command bar is open must still reach the review.
func TestReviewLoadsWhileCommandBarOpen(t *testing.T) {
	h := newHarness(t, sampleFake())
	m, load := h.app.Update(openReviewMsg{repo: github.Repo{Owner: "o", Name: "r"}, number: 42})
	h.app = m
	h.key(":")
	h.send(load())
	h.key("esc")
	h.assertView("main.go · +2 −1 · file 1/2")
}

func TestSuggestionKeepsTabs(t *testing.T) {
	fake := sampleFake()
	fake.Files[42][0].Patch = "@@ -1,2 +1,2 @@\n build:\n-\tgo build\n+\tgo build -trimpath"
	h := newHarness(t, fake)
	h.key("enter")
	h.key("j")
	h.key("j") // the added recipe line
	h.key("s")
	h.assertView(tabMarker+"go build -trimpath", "tab insert tab "+tabMarker)
	h.submitComment()
	want := "```suggestion\n\tgo build -trimpath\n```"
	if len(fake.Submitted) != 1 || fake.Submitted[0].Comments[0].Body != want {
		t.Fatalf("submitted %+v, want body %q", fake.Submitted, want)
	}
}

func TestTabKeyInsertsTab(t *testing.T) {
	fake := sampleFake()
	h := newHarness(t, fake)
	h.key("enter")
	h.key("c")
	h.typeText("a")
	h.key("tab")
	h.typeText("b")
	h.submitComment()
	if len(fake.Submitted) != 1 || fake.Submitted[0].Comments[0].Body != "a\tb" {
		t.Fatalf("submitted %+v", fake.Submitted)
	}
}

func TestEditingDraftWithTabsRoundTrips(t *testing.T) {
	fake := sampleFake()
	h := newHarness(t, fake)
	h.key("enter")
	h.key("c")
	h.typeText("x")
	h.key("tab")
	h.typeText("y")
	h.key("ctrl+s")
	h.key("c") // reopen the same draft
	h.assertView("x" + tabMarker + "y")
	h.key("ctrl+s")
	h.key("S")
	h.typeText("s")
	h.key("ctrl+s")
	if len(fake.Submitted) != 1 || fake.Submitted[0].Comments[0].Body != "x\ty" {
		t.Fatalf("submitted %+v", fake.Submitted)
	}
}

func TestTextAreasFollowWindowSize(t *testing.T) {
	h := newHarness(t, sampleFake())
	h.key("enter")
	wide := h.app.(App).review
	h.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	narrow := h.app.(App).review
	if wide.editor.Width() <= narrow.editor.Width() || wide.summary.Width() <= narrow.summary.Width() {
		t.Fatalf("editor width %d→%d, summary width %d→%d: stored text areas did not resize",
			wide.editor.Width(), narrow.editor.Width(), wide.summary.Width(), narrow.summary.Width())
	}
	if got, want := narrow.editor.Height(), editPanelHeight(24-3)-3; got != want {
		t.Errorf("editor height = %d, want %d", got, want)
	}
}

func TestFileSidebarScrollsToSelection(t *testing.T) {
	fake := sampleFake()
	files := make([]github.ChangedFile, 30)
	for i := range files {
		files[i] = github.ChangedFile{Filename: fmt.Sprintf("pkg/f%02d.go", i), Additions: 1, Patch: "@@ -0,0 +1 @@\n+x"}
	}
	fake.Files[42] = files
	h := newHarness(t, fake)
	h.send(tea.WindowSizeMsg{Width: 120, Height: 24})
	h.key("enter")
	for range 29 {
		h.key("]")
	}
	v := h.view()
	if !strings.Contains(v, "file 30/30") || !strings.Contains(v, "pkg/f28.go") {
		t.Fatalf("selected file or its neighbour not visible:\n%s", v)
	}
	if strings.Contains(v, "pkg/f00.go") {
		t.Errorf("sidebar still starts at the first file:\n%s", v)
	}
}
