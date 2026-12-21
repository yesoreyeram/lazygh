package ui

import "testing"

func TestEditorRoundTrip(t *testing.T) {
	tests := []struct {
		name, body, editor string
	}{
		{"plain", "hello", "hello"},
		{"tab", "a\tb", "a⇥b"},
		{"literal marker and tab", "a⇥b\tc", "a⧵⇥b⇥c"},
		{"literal escape", "x⧵y", "x⧵⧵y"},
		{"escape before tab", "⧵\t", "⧵⧵⇥"},
		{"tab then literal marker", "\t⇥", "⇥⧵⇥"},
		{"empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := toEditor(tt.body); got != tt.editor {
				t.Fatalf("toEditor(%q) = %q, want %q", tt.body, got, tt.editor)
			}
			if got := fromEditor(tt.editor); got != tt.body {
				t.Fatalf("fromEditor(%q) = %q, want %q", tt.editor, got, tt.body)
			}
		})
	}
}

func TestFromEditorKeepsHandTypedEscape(t *testing.T) {
	if got := fromEditor("a⧵b"); got != "a⧵b" {
		t.Fatalf("fromEditor = %q, want the lone escape kept", got)
	}
	if got := fromEditor("a⧵"); got != "a⧵" {
		t.Fatalf("fromEditor = %q, want the trailing escape kept", got)
	}
}

func FuzzEditorRoundTrip(f *testing.F) {
	for _, seed := range []string{"a⇥b\tc", "⧵⇥\t⧵⧵", "\t\t", "plain"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, body string) {
		if got := fromEditor(toEditor(body)); got != body {
			t.Fatalf("round trip of %q gave %q", body, got)
		}
	})
}
