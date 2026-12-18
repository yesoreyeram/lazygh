// Package joblog parses GitHub Actions job logs: each line's timestamp and workflow command
// marker (##[error], ##[group], ...), so the UI can highlight errors and jump between them
// (ACT-FR-03). It never renders; callers sanitize Text before display.
package joblog

import (
	"strings"
	"time"
)

// Kind classifies a log line by its workflow command marker.
type Kind int

const (
	Plain   Kind = iota
	Group        // ##[group]: a collapsible section header, usually a step's "Run ..."
	Error        // ##[error]
	Warning      // ##[warning]
	Notice       // ##[notice]
	Command      // ##[command]: the command a step runs
	Debug        // ##[debug]
)

// Line is one log line without its timestamp and marker. Time is zero when the line has none.
type Line struct {
	Time time.Time
	Kind Kind
	Text string
}

var markers = []struct {
	prefix string
	kind   Kind
}{
	{"##[group]", Group},
	{"##[error]", Error},
	{"##[warning]", Warning},
	{"##[notice]", Notice},
	{"##[command]", Command},
	{"##[debug]", Debug},
	{"##[section]", Group},
}

// Parse splits a raw log into lines. "##[endgroup]" lines carry nothing to show and are
// dropped; carriage-return progress output keeps only its final state.
func Parse(raw string) []Line {
	raw = strings.TrimPrefix(raw, "\ufeff")
	raw = strings.TrimSuffix(raw, "\n")
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, "\n")
	lines := make([]Line, 0, len(parts))
	for _, part := range parts {
		line, keep := parseLine(part)
		if keep {
			lines = append(lines, line)
		}
	}
	return lines
}

func parseLine(s string) (Line, bool) {
	s = strings.TrimSuffix(s, "\r")
	if i := strings.LastIndexByte(s, '\r'); i >= 0 {
		s = s[i+1:]
	}
	var line Line
	line.Time, s = splitTimestamp(s)
	if strings.HasPrefix(s, "##[endgroup]") {
		return Line{}, false
	}
	line.Text = s
	for _, m := range markers {
		if rest, ok := strings.CutPrefix(s, m.prefix); ok {
			line.Kind, line.Text = m.kind, rest
			break
		}
	}
	return line, true
}

// splitTimestamp removes the RFC 3339 timestamp GitHub puts before every line.
func splitTimestamp(s string) (time.Time, string) {
	stamp, rest, ok := strings.Cut(s, " ")
	if !ok || len(stamp) < len("2006-01-02T15:04:05Z") || stamp[4] != '-' {
		return time.Time{}, s
	}
	t, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		return time.Time{}, s
	}
	return t, rest
}

// Errors returns the indexes of the error lines.
func Errors(lines []Line) []int {
	var out []int
	for i, l := range lines {
		if l.Kind == Error {
			out = append(out, i)
		}
	}
	return out
}

// FirstAt returns the index of the first line stamped at or after t, or false when no line is.
// Lines without a timestamp are skipped.
func FirstAt(lines []Line, t time.Time) (int, bool) {
	for i, l := range lines {
		if !l.Time.IsZero() && !l.Time.Before(t) {
			return i, true
		}
	}
	return 0, false
}
