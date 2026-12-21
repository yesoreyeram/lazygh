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
	mustPut(t, d, a, "  nit  ")
	if c, ok := d.Get(a); !ok || c.Body != "nit" {
		t.Fatalf("Get = %q, %v", c.Body, ok)
	}
	mustPut(t, d, a, "replaced")
	if d.Len() != 1 {
		t.Fatalf("Len = %d after replace", d.Len())
	}
	mustPut(t, d, a, "   ")
	if d.Len() != 0 {
		t.Fatal("blank body should remove the comment")
	}
	mustPut(t, d, a, "x")
	if !d.Remove(a) || d.Remove(a) {
		t.Fatal("Remove should report presence once")
	}
}

func TestCommentsAreOrdered(t *testing.T) {
	d := NewDraft("sha")
	mustPut(t, d, Anchor{"b.go", 1, github.SideRight}, "3")
	mustPut(t, d, Anchor{"a.go", 9, github.SideRight}, "2")
	mustPut(t, d, Anchor{"a.go", 2, github.SideRight}, "1")
	mustPut(t, d, Anchor{"a.go", 2, github.SideLeft}, "0")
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
			mustPut(t, d, Anchor{"a.go", 1, github.SideRight}, "c")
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

func mustPut(t *testing.T, d *Draft, a Anchor, body string) {
	t.Helper()
	if err := d.Put(a, Comment{Body: body}); err != nil {
		t.Fatal(err)
	}
}

func TestPutRange(t *testing.T) {
	right := func(line int) Anchor { return Anchor{Path: "a.go", Line: line, Side: github.SideRight} }
	left := func(line int) Anchor { return Anchor{Path: "a.go", Line: line, Side: github.SideLeft} }
	tests := []struct {
		name  string
		start Start
		end   Anchor
		ok    bool
	}{
		{name: "single line", end: right(4), ok: true},
		{name: "new lines", start: Start{2, github.SideRight}, end: right(4), ok: true},
		{name: "removed lines", start: Start{2, github.SideLeft}, end: left(4), ok: true},
		{name: "old to new", start: Start{9, github.SideLeft}, end: right(4), ok: true},
		{name: "new to old", start: Start{2, github.SideRight}, end: left(4)},
		{name: "start after end", start: Start{5, github.SideRight}, end: right(4)},
		{name: "start on end", start: Start{4, github.SideRight}, end: right(4)},
		{name: "start without line", start: Start{Side: github.SideRight}, end: right(4)},
		{name: "start without side", start: Start{Line: 2}, end: right(4)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := NewDraft("sha")
			err := d.Put(tt.end, Comment{Start: tt.start, Body: "b"})
			if tt.ok != (err == nil) {
				t.Fatalf("Put err = %v, want ok %v", err, tt.ok)
			}
			if !tt.ok {
				if !errors.Is(err, ErrInvalidRange) || d.Len() != 0 {
					t.Errorf("err = %v, Len = %d; want ErrInvalidRange and an unchanged draft", err, d.Len())
				}
				return
			}
			got := d.Comments()[0]
			if got.StartLine != tt.start.Line || got.StartSide != tt.start.Side || got.Line != tt.end.Line || got.Side != tt.end.Side {
				t.Errorf("comment = %+v", got)
			}
		})
	}
}
