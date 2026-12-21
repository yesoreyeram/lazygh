package ui

import (
	"fmt"
	"strings"

	"github.com/yesoreyeram/lazygh/internal/ui/theme"
)

// listFilter is the `/` filter of a list screen (TUI-FR-05). It matches case-insensitively,
// and every whitespace-separated term of the query must appear in at least one of a row's
// fields, so "ci fail" finds failed CI runs whichever columns the two words are in.
type listFilter struct {
	query string
	terms []string
}

func newListFilter(query string) listFilter {
	return listFilter{query: query, terms: strings.Fields(strings.ToLower(query))}
}

// active reports whether the filter hides anything: a query of only spaces doesn't.
func (f listFilter) active() bool {
	return len(f.terms) > 0
}

// matches reports whether every term appears in one of fields. Fields are compared as they
// are shown, after escape sequences are stripped, so hidden bytes can't make a row match.
func (f listFilter) matches(fields ...string) bool {
	if !f.active() {
		return true
	}
	text := make([]string, len(fields))
	for i, field := range fields {
		text[i] = strings.ToLower(theme.Sanitize(field))
	}
	for _, term := range f.terms {
		if !anyContains(text, term) {
			return false
		}
	}
	return true
}

func anyContains(fields []string, term string) bool {
	for _, field := range fields {
		if strings.Contains(field, term) {
			return true
		}
	}
	return false
}

// filterItems returns the items whose fields match f, in order. Without a filter it returns
// items itself.
func filterItems[T any](items []T, f listFilter, fields func(T) []string) []T {
	if !f.active() {
		return items
	}
	var out []T
	for _, item := range items {
		if f.matches(fields(item)...) {
			out = append(out, item)
		}
	}
	return out
}

// titleSuffix tells, in a panel title, that a filter narrows the list and how much it shows.
func (f listFilter) titleSuffix(shown, total int) string {
	if !f.active() {
		return ""
	}
	return fmt.Sprintf(" · filter %q: %d of %d", strings.TrimSpace(theme.Sanitize(f.query)), shown, total)
}

// noMatches is the empty state of a list whose filter hides every row.
func (f listFilter) noMatches(what string) string {
	return emptyState(fmt.Sprintf("No %s match %q.", what, strings.TrimSpace(theme.Sanitize(f.query))),
		"Press / to change the filter or esc to clear it.")
}

// filterHint is the key hint list screens show for `/`.
var filterHint = theme.Hint{Key: "/", Desc: "filter"}
