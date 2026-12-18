// Package theme is the only place lazygh defines colours and box drawing. Every remote string
// must pass through Sanitize before it is styled.
package theme

import (
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Palette (Tokyo Night inspired). Meaning is always paired with a glyph, never colour alone.
var (
	ColorText    = lipgloss.Color("#c0caf5")
	ColorMuted   = lipgloss.Color("#8a93a8")
	ColorBorder  = lipgloss.Color("#3b4261")
	ColorAccent  = lipgloss.Color("#7aa2f7")
	ColorPurple  = lipgloss.Color("#bb9af7")
	ColorKey     = lipgloss.Color("#e0af68")
	ColorGreen   = lipgloss.Color("#9ece6a")
	ColorRed     = lipgloss.Color("#f7768e")
	ColorCyan    = lipgloss.Color("#7dcfff")
	ColorSelect  = lipgloss.Color("#283457")
	ColorAddBg   = lipgloss.Color("#1c2b22")
	ColorDelBg   = lipgloss.Color("#3a1d24")
	ColorOnBadge = lipgloss.Color("#1a1b26")
)

// Styles used across screens.
var (
	Text     = lipgloss.NewStyle().Foreground(ColorText)
	Muted    = lipgloss.NewStyle().Foreground(ColorMuted)
	Accent   = lipgloss.NewStyle().Foreground(ColorAccent)
	Key      = lipgloss.NewStyle().Foreground(ColorKey)
	Good     = lipgloss.NewStyle().Foreground(ColorGreen)
	Bad      = lipgloss.NewStyle().Foreground(ColorRed)
	Info     = lipgloss.NewStyle().Foreground(ColorCyan)
	Bold     = lipgloss.NewStyle().Bold(true)
	Selected = lipgloss.NewStyle().Background(ColorSelect).Foreground(ColorText)
	Added    = lipgloss.NewStyle().Background(ColorAddBg).Foreground(ColorGreen)
	Removed  = lipgloss.NewStyle().Background(ColorDelBg).Foreground(ColorRed)
	Logo     = lipgloss.NewStyle().Foreground(ColorPurple).Bold(true)
)

// Badge renders a filled label such as the mode indicator in the footer.
func Badge(label string, bg lipgloss.Style) string {
	return lipgloss.NewStyle().
		Background(bg.GetForeground()).
		Foreground(ColorOnBadge).
		Bold(true).
		Padding(0, 1).
		Render(label)
}

// Hint is a key and what it does, shown in headers, footers and help.
type Hint struct {
	Key  string
	Desc string
}

// Hints renders "key desc · key desc" truncated to width.
func Hints(hints []Hint, width int) string {
	parts := make([]string, 0, len(hints))
	for _, h := range hints {
		parts = append(parts, Key.Render(h.Key)+" "+Muted.Render(h.Desc))
	}
	return Truncate(strings.Join(parts, Muted.Render("  ")), width)
}

// Truncate cuts s (which may contain styling) to width cells, ending with "…".
func Truncate(s string, width int) string {
	if width <= 0 {
		return ""
	}
	return ansi.Truncate(s, width, "…")
}

// Pad truncates or right-pads s to exactly width cells.
func Pad(s string, width int) string {
	s = Truncate(s, width)
	if w := ansi.StringWidth(s); w < width {
		s += strings.Repeat(" ", width-w)
	}
	return s
}

// Panel draws a rounded box of exactly width×height with the title set into the top border,
// k9s style. Focused panels use the accent border colour.
func Panel(title, body string, width, height int, focused bool) string {
	if width < 4 || height < 2 {
		return ""
	}
	border := lipgloss.NewStyle().Foreground(ColorBorder)
	titleStyle := Muted.Bold(true)
	if focused {
		border = lipgloss.NewStyle().Foreground(ColorAccent)
		titleStyle = Accent.Bold(true)
	}
	inner := width - 2

	label := ""
	if title != "" {
		label = " " + titleStyle.Render(Truncate(title, inner-4)) + " "
	}
	fill := inner - 1 - ansi.StringWidth(label)
	if fill < 0 {
		fill = 0
	}
	lines := []string{border.Render("╭─") + label + border.Render(strings.Repeat("─", fill)+"╮")}

	content := strings.Split(body, "\n")
	for i := 0; i < height-2; i++ {
		line := ""
		if i < len(content) {
			line = content[i]
		}
		lines = append(lines, border.Render("│")+Pad(line, inner)+border.Render("│"))
	}
	lines = append(lines, border.Render("╰"+strings.Repeat("─", inner)+"╯"))
	return strings.Join(lines, "\n")
}

// Highlight renders a selected row: styling inside the row is dropped so the selection
// background stays continuous across cells.
func Highlight(row string, width int) string {
	return Selected.Render(Pad(ansi.Strip(row), width))
}
