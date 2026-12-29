package ui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// theme maps roles onto the terminal's own 16-color palette so sbxctl follows
// whatever scheme the terminal is using. Text uses the default foreground.
type theme struct {
	accent color.Color
	rule   color.Color

	title       lipgloss.Style
	dimText     lipgloss.Style
	accentText  lipgloss.Style
	selectedRow lipgloss.Style
	focusedRow  lipgloss.Style
	badgeOK     lipgloss.Style
	badgeWarn   lipgloss.Style
	badgeBad    lipgloss.Style
}

func newTheme() theme {
	accent := lipgloss.Color("4")
	return theme{
		accent:      accent,
		rule:        lipgloss.Color("8"),
		title:       lipgloss.NewStyle().Bold(true),
		dimText:     lipgloss.NewStyle().Foreground(lipgloss.Color("8")),
		accentText:  lipgloss.NewStyle().Foreground(accent).Bold(true),
		selectedRow: lipgloss.NewStyle().Foreground(accent).Bold(true),
		focusedRow:  lipgloss.NewStyle().Reverse(true),
		badgeOK:     lipgloss.NewStyle().Foreground(lipgloss.Color("2")),
		badgeWarn:   lipgloss.NewStyle().Foreground(lipgloss.Color("3")),
		badgeBad:    lipgloss.NewStyle().Foreground(lipgloss.Color("1")),
	}
}
