package theme

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSanitize(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"plain", "Fix panel render", "Fix panel render"},
		{"csi colour", "\x1b[31mred\x1b[0m", "red"},
		{"cursor movement", "a\x1b[2J\x1b[Hb", "ab"},
		{"osc title bel", "\x1b]0;pwned\x07title", "title"},
		{"osc 8 hyperlink", "\x1b]8;;https://evil.test\x1b\\click\x1b]8;;\x1b\\", "click"},
		{"osc 52 clipboard", "\x1b]52;c;cm0gLXJmIH4=\x07x", "x"},
		{"dcs", "\x1bPq#0;2;0;0;0\x1b\\ok", "ok"},
		{"two byte reset", "\x1bcok", "ok"},
		{"c1 csi", "a\u009b31mb", "ab"},
		{"c1 csi raw byte", "a\x9b31mb", "ab"},
		{"c1 osc ended by c1 st", "\u009d0;pwned\u009ctitle", "title"},
		{"c1 osc raw bytes", "\x9d8;;https://evil.test\x9cclick", "click"},
		{"c1 osc ended by bel", "\u009d52;c;eA==\x07x", "x"},
		{"esc osc ended by c1 st", "\x1b]0;t\u009cok", "ok"},
		{"c1 dcs apc pm sos", "\u0090q\u009ca\u009fx\u009cb\u009ey\u009cc\u0098z\u009cd", "abcd"},
		{"unterminated c1 osc", "abc\u009d0;t", "abc"},
		{"c1 st inside osc payload rune", "\x1b]0;\u015c\x07ok", "ok"},
		{"other c1 dropped alone", "a\u0085b\u009cc", "abc"},
		{"invalid bytes each replaced", "a\xff\xfeb", "a\uFFFD\uFFFDb"},
		{"c0 and del", "a\x00b\x08c\x7fd\re", "abcde"},
		{"tab", "a\tb", "a    b"},
		{"newline flattened", "a\nb", "a b"},
		{"invalid utf8", "a\xffb", "a\uFFFDb"},
		{"trailing esc", "abc\x1b", "abc"},
		{"unterminated csi", "abc\x1b[12;", "abc"},
		{"unicode kept", "✓ héllo 世界", "✓ héllo 世界"},
		{"bidi override shown", "access\u202e\u2066// admin\u2069\u2066", "access<U+202E><U+2066>// admin<U+2069><U+2066>"},
		{"zero width space shown", "is\u200bAdmin", "is<U+200B>Admin"},
		{"bom and marks shown", "\ufeffa\u200fb\u061c", "<U+FEFF>a<U+200F>b<U+061C>"},
		{"line separator flattened", "a\u2028b\u2029c", "a b c"},
		{"emoji joiner kept", "👩\u200d💻", "👩\u200d💻"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Sanitize(tt.in); got != tt.want {
				t.Errorf("Sanitize(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
	if got := SanitizeLines("a\nb\x1b[1m"); got != "a\nb" {
		t.Errorf("SanitizeLines = %q", got)
	}
	if got := SanitizeLines("a\u202eb\nc"); got != "a<U+202E>b\nc" {
		t.Errorf("SanitizeLines = %q, want bidi controls shown", got)
	}
	if got := SanitizeCode("\tif x\u202e {"); got != "\tif x<U+202E> {" {
		t.Errorf("SanitizeCode = %q, want bidi controls shown", got)
	}
	if got := SanitizeCode("\tall:\x1b]0;t\x07 x\ny"); got != "\tall: x y" {
		t.Errorf("SanitizeCode = %q, want tabs kept and controls removed", got)
	}
}

func TestSanitizeSource(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"plain code", "return x + 1", "return x + 1"},
		{"tab", "\tif x {", "    if x {"},
		{"osc payload shown", "a := 1 \x1b]0;evil()\x07// ok", "a := 1 ␛]0;evil()␇// ok"},
		{"unterminated osc keeps line", "x\x1b]8;;rest of line", "x␛]8;;rest of line"},
		{"csi shown", "\x1b[2Jclear", "␛[2Jclear"},
		{"c1 osc shown", "\u009d0;t\u009cy", "<U+009D>0;t<U+009C>y"},
		{"raw c1 byte replaced", "a\x9db", "a\uFFFDb"},
		{"c0 and del", "a\x00b\rc\x7fd", "a␀b␍c␡d"},
		{"newline pictured", "a\nb", "a␊b"},
		{"bidi shown", "x\u202ey", "x<U+202E>y"},
		{"line separator shown", "a\u2028b", "a<U+2028>b"},
		{"unicode kept", "✓ héllo 世界 👩\u200d💻", "✓ héllo 世界 👩\u200d💻"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SanitizeSource(tt.in); got != tt.want {
				t.Errorf("SanitizeSource(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestSanitizesCleanly(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"\treturn x", true},
		{"世界 👩\u200d💻", true},
		{"a\x1b]0;t\x07b", false},
		{"a\u202eb", false},
		{"a\u2028b", false},
		{"a\xffb", false},
		{"a\rb", false},
	}
	for _, tt := range tests {
		if got := SanitizesCleanly(tt.in); got != tt.want {
			t.Errorf("SanitizesCleanly(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func FuzzSanitizeSource(f *testing.F) {
	for _, s := range []string{"\x1b]0;evil()\x07x", "\x1b]8;;rest", "\u009dx\u009cy", "\x9dx", "a\tb\r\n", "\xff\xfe", "\u202e\u2028x"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		out := SanitizeSource(in)
		checkNoControls(t, in, out, "")
		checkKeepsText(t, in, out)
	})
}

// checkKeepsText fails unless every printable rune of in appears in out, in order: nothing a
// reviewer should see is removed.
func checkKeepsText(t *testing.T, in, out string) {
	t.Helper()
	rest := out
	for i := 0; i < len(in); {
		r, size := utf8.DecodeRuneInString(in[i:])
		i += size
		if (r == utf8.RuneError && size == 1) || r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) ||
			isHiddenFormat(r) || r == '\u2028' || r == '\u2029' {
			continue
		}
		at := strings.IndexRune(rest, r)
		if at < 0 {
			t.Fatalf("rune %U of %q missing or out of order in %q", r, in, out)
		}
		rest = rest[at+utf8.RuneLen(r):]
	}
}

func FuzzSanitize(f *testing.F) {
	for _, s := range []string{"\x1b[31mx", "\x1b]8;;u\x07y", "\u009b", "\x9b1m", "\u009dx\u009cy", "\x9dx\x9cy", "a\tb\n", "\xff\xfe", "\u202e\u2066x\u200b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, in string) {
		checkNoControls(t, in, Sanitize(in), "")
		checkNoControls(t, in, SanitizeLines(in), "\n")
		checkNoControls(t, in, SanitizeCode(in), "\t")
	})
}

// checkNoControls fails if out is invalid UTF-8 or holds a control rune other than allowed.
func checkNoControls(t *testing.T, in, out, allowed string) {
	t.Helper()
	if !utf8.ValidString(out) {
		t.Fatalf("invalid UTF-8 out of %q", in)
	}
	for _, r := range out {
		if strings.ContainsRune(allowed, r) {
			continue
		}
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			t.Fatalf("control rune %U survived in %q", r, out)
		}
		if isHiddenFormat(r) || r == '\u2028' || r == '\u2029' {
			t.Fatalf("hidden format rune %U survived in %q", r, out)
		}
	}
}
