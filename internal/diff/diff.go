// Package diff parses the unified patches GitHub returns for pull request files and works out
// which rows can carry a review comment, and with which line and side.
package diff

import (
	"strconv"
	"strings"

	"github.com/yesoreyeram/lazygh/internal/github"
)

// Kind is the type of a patch row.
type Kind int

const (
	KindMeta    Kind = iota // file headers, "\ No newline at end of file", anything unknown
	KindHunk                // @@ -a,b +c,d @@ header
	KindContext             // unchanged line
	KindAdd                 // added line
	KindDel                 // removed line
)

// Row is one rendered line of a patch.
type Row struct {
	Kind    Kind
	Text    string // the line without its +/-/space prefix (the full line for hunks and meta)
	OldLine int    // line in the base file, 0 when the row has none
	NewLine int    // line in the head file, 0 when the row has none
}

// Commentable reports whether GitHub accepts a review comment on this row.
func (r Row) Commentable() bool {
	switch r.Kind {
	case KindAdd, KindContext:
		return r.NewLine > 0
	case KindDel:
		return r.OldLine > 0
	default:
		return false
	}
}

// Anchor returns the line and side a review comment on this row must use: removed lines are
// addressed on the LEFT (base) side, added and context lines on the RIGHT (head) side.
// ok is false for rows that can't be commented on.
func (r Row) Anchor() (line int, side github.Side, ok bool) {
	if !r.Commentable() {
		return 0, "", false
	}
	if r.Kind == KindDel {
		return r.OldLine, github.SideLeft, true
	}
	return r.NewLine, github.SideRight, true
}

// Parse splits a patch into rows, stopping after maxRows (truncated is then true). Malformed
// input never panics: lines outside a valid hunk become non-commentable meta rows.
func Parse(patch string, maxRows int) (rows []Row, truncated bool) {
	if patch == "" {
		return nil, false
	}
	var oldLine, newLine int
	inHunk := false
	// SplitSeq yields lines lazily, so a huge patch costs no more than maxRows lines (SEC-FR-04).
	for line := range strings.SplitSeq(strings.TrimSuffix(patch, "\n"), "\n") {
		if maxRows > 0 && len(rows) >= maxRows {
			return rows, true
		}
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(line, "@@") {
			o, n, ok := parseHunkHeader(line)
			inHunk = ok
			oldLine, newLine = o, n
			kind := KindHunk
			if !ok {
				kind = KindMeta
			}
			rows = append(rows, Row{Kind: kind, Text: line})
			continue
		}
		if !inHunk {
			rows = append(rows, Row{Kind: KindMeta, Text: line})
			continue
		}
		rows = append(rows, hunkRow(line, &oldLine, &newLine))
	}
	return rows, false
}

// hunkRow classifies one line inside a hunk and advances the line counters.
func hunkRow(line string, oldLine, newLine *int) Row {
	if line == "" {
		// Some tools trim the single space of an empty context line.
		row := Row{Kind: KindContext, OldLine: *oldLine, NewLine: *newLine}
		*oldLine++
		*newLine++
		return row
	}
	switch line[0] {
	case '+':
		row := Row{Kind: KindAdd, Text: line[1:], NewLine: *newLine}
		*newLine++
		return row
	case '-':
		row := Row{Kind: KindDel, Text: line[1:], OldLine: *oldLine}
		*oldLine++
		return row
	case ' ':
		row := Row{Kind: KindContext, Text: line[1:], OldLine: *oldLine, NewLine: *newLine}
		*oldLine++
		*newLine++
		return row
	default:
		return Row{Kind: KindMeta, Text: line}
	}
}

// parseHunkHeader reads "@@ -oldStart[,oldCount] +newStart[,newCount] @@ ...".
func parseHunkHeader(line string) (oldStart, newStart int, ok bool) {
	fields := strings.Fields(line)
	if len(fields) < 4 || fields[0] != "@@" || fields[3] != "@@" {
		return 0, 0, false
	}
	oldStart, ok1 := rangeStart(fields[1], '-')
	newStart, ok2 := rangeStart(fields[2], '+')
	if !ok1 || !ok2 {
		return 0, 0, false
	}
	return oldStart, newStart, true
}

func rangeStart(field string, prefix byte) (int, bool) {
	if len(field) < 2 || field[0] != prefix {
		return 0, false
	}
	start, _, _ := strings.Cut(field[1:], ",")
	n, err := strconv.Atoi(start)
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}
