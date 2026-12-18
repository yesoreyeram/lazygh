package theme

import (
	"strings"
	"unicode/utf8"
)

const (
	esc = 0x1b
	bel = 0x07
)

// Sanitize makes untrusted remote text safe to print in a terminal. It removes ANSI escape
// sequences (CSI, OSC including hyperlinks and clipboard writes, DCS/APC/PM/SOS strings, and
// two-byte escapes), C0 and C1 control characters and DEL, replaces invalid UTF-8, and turns
// tabs into spaces. Newlines are replaced by spaces; use SanitizeLines for multi-line text.
func Sanitize(s string) string {
	return sanitize(s, false)
}

// SanitizeLines is Sanitize but keeps newlines.
func SanitizeLines(s string) string {
	return sanitize(s, true)
}

func sanitize(s string, keepNewlines bool) string {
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
			b.WriteString("    ")
		case r == '\n':
			if keepNewlines {
				b.WriteByte('\n')
			} else {
				b.WriteByte(' ')
			}
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			// C0, DEL and C1 controls (C1 includes the 8-bit CSI 0x9b and OSC 0x9d).
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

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
