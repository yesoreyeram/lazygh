package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// tabMarker stands for a tab inside the comment editor. The textarea turns every typed or pasted
// tab into spaces, which would silently change tab-indented code in a suggestion (a Makefile
// recipe stops working). The marker keeps tabs visible and editable, and becomes a tab again when
// the draft is saved.
const tabMarker = "⇥"

// markerEscape precedes a literal tabMarker or markerEscape in the editor, so text that really
// contains those characters survives the round trip (REV-NFR-06): "a⇥b<tab>c" is edited as
// "a⧵⇥b⇥c" and saved as it was.
const markerEscape = "⧵"

// toEditor prepares a comment body for the editor: tabs become markers and literal marker
// characters are escaped. It works on bytes so that any input, even invalid UTF-8, round-trips.
func toEditor(body string) string {
	var b strings.Builder
	b.Grow(len(body))
	for i := 0; i < len(body); {
		switch {
		case body[i] == '\t':
			b.WriteString(tabMarker)
			i++
		case escapableAt(body, i) != "":
			literal := escapableAt(body, i)
			b.WriteString(markerEscape + literal)
			i += len(literal)
		default:
			b.WriteByte(body[i])
			i++
		}
	}
	return b.String()
}

// fromEditor turns the editor's value back into the comment body. An escape followed by a marker
// or another escape is that literal character; an escape followed by anything else (typed by
// hand) is kept as it is.
func fromEditor(value string) string {
	var b strings.Builder
	b.Grow(len(value))
	for i := 0; i < len(value); {
		switch {
		case strings.HasPrefix(value[i:], markerEscape) && escapableAt(value, i+len(markerEscape)) != "":
			literal := escapableAt(value, i+len(markerEscape))
			b.WriteString(literal)
			i += len(markerEscape) + len(literal)
		case strings.HasPrefix(value[i:], tabMarker):
			b.WriteByte('\t')
			i += len(tabMarker)
		default:
			b.WriteByte(value[i])
			i++
		}
	}
	return b.String()
}

// escapableAt returns the marker or escape character starting at s[i], or "".
func escapableAt(s string, i int) string {
	for _, c := range []string{tabMarker, markerEscape} {
		if strings.HasPrefix(s[i:], c) {
			return c
		}
	}
	return ""
}

// pasteForEditor keeps the tabs of pasted text as markers.
func pasteForEditor(msg tea.PasteMsg) tea.PasteMsg {
	msg.Content = toEditor(msg.Content)
	return msg
}

// editorSize is the comment editor's text area inside a bottom panel of the given size.
func editorSize(width, panelHeight int) (w, h int) {
	return max(width-4, 1), max(panelHeight-3, 1)
}

// summaryChromeLines are the submit panel's lines other than the summary text area: borders,
// status line, verdicts, labels, error and hints.
const summaryChromeLines = 12

// summarySize is the review summary's text area inside a submit panel of the given size.
func summarySize(width, panelHeight int) (w, h int) {
	return max(width-4, 1), max(panelHeight-summaryChromeLines, 2)
}

// editPanelHeight and submitPanelHeight size the bottom panels within a screen of height rows.
func editPanelHeight(height int) int   { return min(9, height/2) }
func submitPanelHeight(height int) int { return min(14, height-6) }
