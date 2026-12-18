package review

import (
	"errors"
	"strings"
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
	tests := []struct{ in, want string }{
		{in: "x := 1", want: "```suggestion\nx := 1\n```"},
		{in: "a ` b", want: "```suggestion\na ` b\n```"},
		{in: "a ``` b", want: "````suggestion\na ``` b\n````"},
		{in: "`` a ````` b ``", want: "``````suggestion\n`` a ````` b ``\n``````"},
		{in: "\tcc -o $@ $<", want: "```suggestion\n\tcc -o $@ $<\n```"},
	}
	for _, tt := range tests {
		if got := SuggestionBody(tt.in); got != tt.want {
			t.Errorf("SuggestionBody(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// A long backtick run must not make fence building quadratic (it used to grow the fence one
// backtick at a time and rescan the text each time).
func TestSuggestionBodyLongBacktickRun(t *testing.T) {
	in := strings.Repeat("`", 200_000)
	got := SuggestionBody(in)
	fence := strings.Repeat("`", 200_001)
	if !strings.HasPrefix(got, fence+"suggestion\n") || !strings.HasSuffix(got, "\n"+fence) {
		t.Fatalf("fence is not one longer than the run")
	}
}
