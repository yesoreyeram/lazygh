package diff

import (
	"errors"

	"github.com/yesoreyeram/lazygh/internal/github"
)

// Errors returned by SpanAnchor for ranges GitHub would refuse.
var (
	ErrNoCommentableRow = errors.New("no line in the selection can take a comment")
	ErrSpansHunks       = errors.New("a selection must stay inside one hunk")
	ErrNewBeforeOld     = errors.New("a selection can't start on a new line and end on a removed one")
)

// Span is where a comment over a range of rows is anchored. Line and Side are its last line;
// StartLine and StartSide its first, or zero when the range holds one commentable row.
type Span struct {
	StartLine int
	StartSide github.Side
	Line      int
	Side      github.Side
}

// SpanAnchor works out the anchors of a multi-line comment over rows[from..to] (either order).
// Rows that can't take a comment at the ends are skipped. GitHub needs the range inside one hunk
// and accepts a start on the LEFT with an end on the RIGHT, but not the reverse; context rows
// take the side of the end so the range never runs from new back to old.
func SpanAnchor(rows []Row, from, to int) (Span, error) {
	if from > to {
		from, to = to, from
	}
	from, to = max(from, 0), min(to, len(rows)-1)
	first, last := -1, -1
	for i := from; i <= to; i++ {
		switch {
		case rows[i].Kind == KindHunk && first >= 0:
			return Span{}, ErrSpansHunks
		case rows[i].Commentable():
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return Span{}, ErrNoCommentableRow
	}
	line, side, _ := rows[last].Anchor()
	if first == last {
		return Span{Line: line, Side: side}, nil
	}
	startLine, startSide := startAnchor(rows[first], side)
	if startLine <= 0 {
		return Span{}, ErrNoCommentableRow // a context row with no old line, from a malformed hunk
	}
	if startSide == github.SideRight && side == github.SideLeft {
		return Span{}, ErrNewBeforeOld
	}
	return Span{StartLine: startLine, StartSide: startSide, Line: line, Side: side}, nil
}

// startAnchor anchors the first row of a range; a context row takes the side of the range's end.
func startAnchor(r Row, endSide github.Side) (int, github.Side) {
	if r.Kind == KindContext && endSide == github.SideLeft {
		return r.OldLine, github.SideLeft
	}
	line, side, _ := r.Anchor()
	return line, side
}
