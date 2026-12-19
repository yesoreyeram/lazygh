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
	// 8-bit C1 introducers and the string terminator (SEC-FR-11). A terminal may act on them
	// whether they arrive UTF-8 encoded (U+009B) or as a raw byte (0x9b).
	c1DCS = 0x90
	c1SOS = 0x98
	c1CSI = 0x9b
	c1ST  = 0x9c
	c1OSC = 0x9d
	c1PM  = 0x9e
	c1APC = 0x9f
)

// Sanitize makes untrusted remote text safe to print in a terminal. It removes ANSI escape
// sequences (CSI, OSC including hyperlinks and clipboard writes, DCS/APC/PM/SOS strings, and
// two-byte escapes) in both their ESC-prefixed and 8-bit C1 forms, other C0 and C1 control
// characters and DEL, replaces invalid UTF-8, and turns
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

// SanitizeSource makes source text under review safe to print without hiding any of it
// (SEC-FR-12). Where Sanitize removes an escape sequence whole, which is right for titles and
// logs, SanitizeSource replaces each control character with a visible marker and keeps every
// byte after it as text: a control string in a diff line can then neither hide its payload nor
// swallow the rest of the line. C0 controls and ESC become their Control Pictures symbol
// (␛, ␇, ␍), DEL becomes ␡, C1 controls, bidirectional and invisible format characters and line
// or paragraph separators become a marker such as <U+009D>, invalid UTF-8 bytes become U+FFFD
// and tabs become four spaces.
func SanitizeSource(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		switch {
		case r == utf8.RuneError && size == 1:
			b.WriteRune(utf8.RuneError)
		case r == '\t':
			b.WriteString("    ")
		case r < 0x20:
			b.WriteRune(controlPictures + r)
		case r == 0x7f:
			b.WriteRune(controlPictureDEL)
		case isC1(r) || isHiddenFormat(r) || r == '\u2028' || r == '\u2029':
			fmt.Fprintf(&b, "<%U>", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// SanitizesCleanly reports whether code holds nothing SanitizeCode would change: no control
// characters other than tabs, no hidden format characters and no invalid UTF-8. Code that does
// can't be offered as an editable suggestion without changing it (SEC-FR-12).
func SanitizesCleanly(code string) bool {
	return SanitizeCode(code) == code
}

const (
	// controlPictures is the Unicode block whose symbols U+2400–U+241F picture the C0 controls.
	controlPictures   = 0x2400
	controlPictureDEL = '\u2421'
)

func isC1(r rune) bool { return r >= 0x80 && r <= 0x9f }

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
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if next, ok := skipControlSequence(s, i); ok {
			i = next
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
		case r == utf8.RuneError && size == 1:
			b.WriteRune(utf8.RuneError) // invalid UTF-8 byte
		case r < 0x20 || r == 0x7f || isC1(r):
			// Remaining C0, DEL and C1 controls.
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

// skipControlSequence reports whether s[i] starts an escape sequence, ESC-prefixed or introduced
// by an 8-bit C1 code, and if so returns the index just past it.
func skipControlSequence(s string, i int) (int, bool) {
	if s[i] == esc {
		return skipEscape(s, i+1), true
	}
	code, size := c1At(s, i)
	switch code {
	case c1CSI:
		return skipCSI(s, i+size), true
	case c1OSC, c1DCS, c1SOS, c1PM, c1APC:
		return skipString(s, i+size), true
	default:
		return i, false
	}
}

// c1At returns the C1 code at s[i], as a raw byte or UTF-8 encoded (0xC2 0x80–0x9F), and its
// length in bytes; it returns 0, 0 when s[i] doesn't start a C1 code. A raw byte only counts
// when it isn't part of a valid UTF-8 rune, where 0x80–0xBF are continuation bytes.
func c1At(s string, i int) (code byte, size int) {
	if s[i] == 0xc2 && i+1 < len(s) && s[i+1] >= 0x80 && s[i+1] <= 0x9f {
		return s[i+1], 2
	}
	if s[i] >= 0x80 && s[i] <= 0x9f {
		return s[i], 1
	}
	return 0, 0
}

// skipEscape returns the index just past the escape sequence whose ESC precedes s[i].
func skipEscape(s string, i int) int {
	if i >= len(s) {
		return i
	}
	switch s[i] {
	case '[':
		return skipCSI(s, i+1)
	case ']', 'P', '_', '^', 'X': // OSC, DCS, APC, PM, SOS
		return skipString(s, i+1)
	default: // two-byte escape such as ESC c (reset) or ESC 7
		return i + 1
	}
}

// skipCSI returns the index just past a CSI body starting at s[i]: parameters and
// intermediates, then a final byte 0x40–0x7E.
func skipCSI(s string, i int) int {
	for ; i < len(s); i++ {
		if s[i] >= 0x40 && s[i] <= 0x7e {
			return i + 1
		}
	}
	return i
}

// skipString returns the index just past a control string (OSC, DCS, SOS, PM, APC) body
// starting at s[i]. It ends at BEL, ESC \ or ST (U+009C or a raw 0x9c byte), or at the end
// of s.
func skipString(s string, i int) int {
	for i < len(s) {
		switch {
		case s[i] == bel:
			return i + 1
		case s[i] == esc && i+1 < len(s) && s[i+1] == '\\':
			return i + 2
		}
		if code, size := c1At(s, i); code == c1ST {
			return i + size
		}
		_, size := utf8.DecodeRuneInString(s[i:])
		i += size
	}
	return i
}
