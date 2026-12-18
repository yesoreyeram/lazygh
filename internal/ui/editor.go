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

// toEditor prepares a comment body for the editor.
func toEditor(body string) string {
	return strings.ReplaceAll(body, "\t", tabMarker)
}

// fromEditor turns the editor's value back into the comment body.
func fromEditor(value string) string {
	return strings.ReplaceAll(value, tabMarker, "\t")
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
