package diff

import (
	"errors"
	"testing"

	"github.com/yesoreyeram/lazygh/internal/github"
)

func TestSpanAnchor(t *testing.T) {
	// rows: 0 @@, 1 ctx(old 10,new 10), 2 -del(old 11), 3 +add(new 11), 4 +add(new 12),
	// 5 ctx(old 12,new 13), 6 \ meta, 7 @@, 8 +add(new 40), 9 -del(old 40)
	patch := "@@ -10,3 +10,4 @@\n c\n-d\n+a\n+b\n e\n\\ No newline at end of file\n@@ -40 +40 @@\n+x\n-y"
	rows, _ := Parse(patch, 0)
	left, right := github.SideLeft, github.SideRight
	tests := []struct {
		name     string
		from, to int
		want     Span
		wantErr  error
	}{
		{name: "one row", from: 3, to: 3, want: Span{Line: 11, Side: right}},
		{name: "hunk header and one row", from: 0, to: 1, want: Span{Line: 10, Side: right}},
		{name: "new lines", from: 3, to: 4, want: Span{StartLine: 11, StartSide: right, Line: 12, Side: right}},
		{name: "reversed selection", from: 4, to: 3, want: Span{StartLine: 11, StartSide: right, Line: 12, Side: right}},
		{name: "removed to new", from: 2, to: 4, want: Span{StartLine: 11, StartSide: left, Line: 12, Side: right}},
		{name: "context to new", from: 1, to: 5, want: Span{StartLine: 10, StartSide: right, Line: 13, Side: right}},
		{name: "context to removed takes old side", from: 1, to: 2, want: Span{StartLine: 10, StartSide: left, Line: 11, Side: left}},
		{name: "trailing meta row skipped", from: 4, to: 6, want: Span{StartLine: 12, StartSide: right, Line: 13, Side: right}},
		{name: "new then removed", from: 8, to: 9, wantErr: ErrNewBeforeOld},
		{name: "across hunks", from: 5, to: 8, wantErr: ErrSpansHunks},
		{name: "only headers", from: 6, to: 7, wantErr: ErrNoCommentableRow},
		{name: "out of bounds clamps", from: -3, to: 1, want: Span{Line: 10, Side: right}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := SpanAnchor(rows, tt.from, tt.to)
			if !errors.Is(err, tt.wantErr) || got != tt.want {
				t.Errorf("SpanAnchor(%d, %d) = %+v, %v; want %+v, %v", tt.from, tt.to, got, err, tt.want, tt.wantErr)
			}
		})
	}
	if _, err := SpanAnchor(nil, 0, 3); !errors.Is(err, ErrNoCommentableRow) {
		t.Errorf("empty rows: err = %v", err)
	}
}
