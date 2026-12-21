// Package review holds a pending review: line comments drafted locally and sent to GitHub as one
// review on submit. Nothing here talks to the network, so drafts are testable and, later,
// persistable.
package review

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/yesoreyeram/lazygh/internal/github"
)

// Anchor identifies the diff line a comment is attached to.
type Anchor struct {
	Path string
	Line int
	Side github.Side
}

// Start is the first line of a multi-line comment; the zero value means the comment covers
// only its anchor line.
type Start struct {
	Line int
	Side github.Side
}

// Comment is a drafted comment: its body and, for a multi-line comment, where its range starts.
// It is stored at the range's last line, where GitHub shows it.
type Comment struct {
	Start Start
	Body  string
}

// ErrEmptyReview is returned when a review would carry nothing GitHub accepts.
var ErrEmptyReview = errors.New("add a summary or at least one comment")

// ErrInvalidRange is returned for a multi-line comment GitHub would refuse: its start must come
// before its end on the same side, or be on the LEFT when the end is on the RIGHT.
var ErrInvalidRange = errors.New("the comment's first line must come before its last")

// Draft is a pending review for one pull request at one head commit.
type Draft struct {
	CommitID string
	comments map[Anchor]Comment
}

// NewDraft starts an empty draft pinned to the reviewed head commit.
func NewDraft(commitID string) *Draft {
	return &Draft{CommitID: commitID, comments: map[Anchor]Comment{}}
}

// Put adds or replaces the comment at a; an empty body removes it. A range GitHub would refuse
// is rejected and leaves the draft unchanged.
func (d *Draft) Put(a Anchor, c Comment) error {
	c.Body = strings.TrimSpace(c.Body)
	if c.Body == "" {
		delete(d.comments, a)
		return nil
	}
	if !validRange(c.Start, a) {
		return fmt.Errorf("comment on %s:%d: %w", a.Path, a.Line, ErrInvalidRange)
	}
	d.comments[a] = c
	return nil
}

// validRange reports whether GitHub accepts a comment from start to a.
func validRange(start Start, a Anchor) bool {
	switch {
	case start == Start{}:
		return true
	case start.Line <= 0:
		return false
	case start.Side == a.Side:
		return start.Line < a.Line
	default:
		return start.Side == github.SideLeft && a.Side == github.SideRight
	}
}

// Remove deletes the comment at a and reports whether one existed.
func (d *Draft) Remove(a Anchor) bool {
	_, ok := d.comments[a]
	delete(d.comments, a)
	return ok
}

// Get returns the comment at a.
func (d *Draft) Get(a Anchor) (Comment, bool) {
	c, ok := d.comments[a]
	return c, ok
}

// Len is the number of drafted comments.
func (d *Draft) Len() int {
	return len(d.comments)
}

// Comments returns the drafted comments ordered by file, then line, then side.
func (d *Draft) Comments() []github.ReviewComment {
	out := make([]github.ReviewComment, 0, len(d.comments))
	for a, c := range d.comments {
		out = append(out, github.ReviewComment{
			Path: a.Path, Line: a.Line, Side: a.Side, Body: c.Body,
			StartLine: c.Start.Line, StartSide: c.Start.Side,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		if out[i].Line != out[j].Line {
			return out[i].Line < out[j].Line
		}
		return out[i].Side < out[j].Side
	})
	return out
}

// Submission builds the request for GitHub. GitHub requires a summary for "request changes"
// and "comment" reviews; an approval may be empty.
func (d *Draft) Submission(event github.ReviewEvent, summary string) (github.ReviewSubmission, error) {
	summary = strings.TrimSpace(summary)
	switch event {
	case github.EventApprove:
	case github.EventRequestChanges, github.EventComment:
		if summary == "" {
			return github.ReviewSubmission{}, fmt.Errorf("%s needs a summary: %w", strings.ToLower(strings.ReplaceAll(string(event), "_", " ")), ErrEmptyReview)
		}
	default:
		return github.ReviewSubmission{}, fmt.Errorf("unknown review event %q", event)
	}
	if d.CommitID == "" {
		return github.ReviewSubmission{}, errors.New("the reviewed commit is unknown; reload the pull request")
	}
	return github.ReviewSubmission{CommitID: d.CommitID, Event: event, Body: summary, Comments: d.Comments()}, nil
}

// SuggestionBody returns a comment body proposing replacement for the commented line, in the
// fenced form GitHub renders as a one-click suggested change. The fence is one backtick longer
// than the longest backtick run in replacement, so code containing fences can't close it early.
func SuggestionBody(replacement string) string {
	fence := strings.Repeat("`", max(3, longestRun(replacement, '`')+1))
	return fence + "suggestion\n" + replacement + "\n" + fence
}

// longestRun is the length of the longest run of c in s, found in one pass.
func longestRun(s string, c byte) int {
	longest, run := 0, 0
	for i := range len(s) {
		if s[i] != c {
			run = 0
			continue
		}
		run++
		longest = max(longest, run)
	}
	return longest
}
