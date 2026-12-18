package theme

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	esc = 0x1b
	bel = 0x07
)

// Sanitize makes untrusted remote text safe to print in a terminal. It removes ANSI escape
// sequences (CSI, OSC including hyperlinks and clipboard writes, DCS/APC/PM/SOS strings, and
// two-byte escapes), C0 and C1 control characters and DEL, replaces invalid UTF-8, and turns
// tabs into spaces. Bidirectional controls and invisible format characters become a visible
// marker such as <U+202E>, so a diff can't hide or reorder code (Trojan Source, SEC-FR-10).
// Newlines are replaced by spaces; use SanitizeLines for multi-line text.
func Sanitize(s string) string {
	return sanitize(s)
}

// SanitizeLines is Sanitize but keeps newlines.
func SanitizeLines(s string) string {
	return sanitize(s, keepNewlines)
}

// SanitizeCode is Sanitize but keeps tabs, for source text that is edited and sent back rather
// than only displayed: a suggestion for a Makefile line must keep its tab indentation. The caller
// must not print the result as is; tabs are safe but move the cursor to the next tab stop.
func SanitizeCode(s string) string {
	return sanitize(s, keepTabs)
}

// sanitizeOpt selects the whitespace controls sanitize keeps.
type sanitizeOpt int

const (
	keepNewlines sanitizeOpt = 1 << iota
	keepTabs
)

func sanitize(s string, opts ...sanitizeOpt) string {
	var o sanitizeOpt
	for _, opt := range opts {
		o |= opt
	}
	s = strings.ToValidUTF8(s, "\uFFFD")
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == esc {
			i = skipEscape(s, i)
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		switch {
		case r == '\t':
			if o&keepTabs != 0 {
				b.WriteByte('\t')
			} else {
				b.WriteString("    ")
			}
		case r == '\n':
			if o&keepNewlines != 0 {
				b.WriteByte('\n')
			} else {
				b.WriteByte(' ')
			}
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			// C0, DEL and C1 controls (C1 includes the 8-bit CSI 0x9b and OSC 0x9d).
		case isHiddenFormat(r):
			fmt.Fprintf(&b, "<%U>", r)
		case r == '\u2028' || r == '\u2029':
			// Line and paragraph separators break lines in some terminals.
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// hiddenFormat holds the bidirectional controls and invisible characters that can make text
// read differently from what it is: the Arabic letter mark (U+061C), zero width space (U+200B),
// the directional marks (U+200E, U+200F), embeddings, pop and overrides (U+202A–U+202E, the
// CVE-2021-42574 set), word joiner and invisible operators (U+2060–U+2064), isolates
// (U+2066–U+2069) and the byte order mark (U+FEFF). Zero width (non-)joiners are kept: emoji
// and several scripts need them.
var hiddenFormat = &unicode.RangeTable{R16: []unicode.Range16{
	{Lo: 0x061c, Hi: 0x061c, Stride: 1},
	{Lo: 0x200b, Hi: 0x200b, Stride: 1},
	{Lo: 0x200e, Hi: 0x200f, Stride: 1},
	{Lo: 0x202a, Hi: 0x202e, Stride: 1},
	{Lo: 0x2060, Hi: 0x2064, Stride: 1},
	{Lo: 0x2066, Hi: 0x2069, Stride: 1},
	{Lo: 0xfeff, Hi: 0xfeff, Stride: 1},
}}

func isHiddenFormat(r rune) bool { return unicode.Is(hiddenFormat, r) }

// skipEscape returns the index just past the escape sequence starting at s[i] == ESC.
func skipEscape(s string, i int) int {
	i++ // ESC
	if i >= len(s) {
		return i
	}
	switch s[i] {
	case '[': // CSI: parameters and intermediates, then a final byte 0x40–0x7E
		for i++; i < len(s); i++ {
			if s[i] >= 0x40 && s[i] <= 0x7e {
				return i + 1
			}
		}
		return i
	case ']', 'P', '_', '^', 'X': // OSC, DCS, APC, PM, SOS: terminated by BEL or ESC \
		for i++; i < len(s); i++ {
			if s[i] == bel {
				return i + 1
			}
			if s[i] == esc && i+1 < len(s) && s[i+1] == '\\' {
				return i + 2
			}
		}
		return i
	default: // two-byte escape such as ESC c (reset) or ESC 7
		return i + 1
	}
}
