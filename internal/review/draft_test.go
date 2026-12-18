package review

import (
	"errors"
	"testing"

	"github.com/yesoreyeram/lazygh/internal/github"
)

func TestDraftPutGetRemove(t *testing.T) {
	d := NewDraft("sha")
	a := Anchor{Path: "a.go", Line: 3, Side: github.SideRight}
	d.Put(a, "  nit  ")
	if body, ok := d.Get(a); !ok || body != "nit" {
		t.Fatalf("Get = %q, %v", body, ok)
	}
	d.Put(a, "replaced")
	if d.Len() != 1 {
		t.Fatalf("Len = %d after replace", d.Len())
	}
	d.Put(a, "   ")
	if d.Len() != 0 {
		t.Fatal("blank body should remove the comment")
	}
	d.Put(a, "x")
	if !d.Remove(a) || d.Remove(a) {
		t.Fatal("Remove should report presence once")
	}
}

func TestCommentsAreOrdered(t *testing.T) {
	d := NewDraft("sha")
	d.Put(Anchor{"b.go", 1, github.SideRight}, "3")
	d.Put(Anchor{"a.go", 9, github.SideRight}, "2")
	d.Put(Anchor{"a.go", 2, github.SideRight}, "1")
	d.Put(Anchor{"a.go", 2, github.SideLeft}, "0")
	var got string
	for _, c := range d.Comments() {
		got += c.Body
	}
	if got != "0123" {
		t.Errorf("order = %q", got)
	}
}

func TestSubmission(t *testing.T) {
	tests := []struct {
		name      string
		commit    string
		event     github.ReviewEvent
		summary   string
		wantErr   error
		wantError bool
	}{
		{name: "approve without summary", commit: "sha", event: github.EventApprove},
		{name: "request changes needs summary", commit: "sha", event: github.EventRequestChanges, wantErr: ErrEmptyReview},
		{name: "comment needs summary", commit: "sha", event: github.EventComment, summary: "  ", wantErr: ErrEmptyReview},
		{name: "comment with summary", commit: "sha", event: github.EventComment, summary: "looks good"},
		{name: "unknown event", commit: "sha", event: "MERGE", wantError: true},
		{name: "missing commit", event: github.EventApprove, wantError: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := NewDraft(tt.commit)
			d.Put(Anchor{"a.go", 1, github.SideRight}, "c")
			sub, err := d.Submission(tt.event, tt.summary)
			switch {
			case tt.wantErr != nil:
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
			case tt.wantError:
				if err == nil {
					t.Fatal("expected an error")
				}
			case err != nil:
				t.Fatal(err)
			default:
				if sub.CommitID != "sha" || sub.Event != tt.event || len(sub.Comments) != 1 {
					t.Errorf("submission = %+v", sub)
				}
			}
		})
	}
}

func TestSuggestionBody(t *testing.T) {
	if got := SuggestionBody("x := 1"); got != "```suggestion\nx := 1\n```" {
		t.Errorf("got %q", got)
	}
	if got := SuggestionBody("a ``` b"); got != "````suggestion\na ``` b\n````" {
		t.Errorf("fence not lengthened: %q", got)
	}
}
