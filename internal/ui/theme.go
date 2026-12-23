package ui

import "charm.land/lipgloss/v2"

// Keep backgrounds transparent. Reverse video uses the user's own background
// as ink, including on light terminals. Focus also has a non-color cue.
type Theme struct {
	Text, Bold, Muted, Dim lipgloss.Style
	ActiveTab, Warning     lipgloss.Style
}

var defaultTheme = Theme{
	Text:      lipgloss.NewStyle(),
	Bold:      lipgloss.NewStyle().Bold(true),
	Muted:     lipgloss.NewStyle().Faint(true),
	Dim:       lipgloss.NewStyle().Foreground(lipgloss.BrightBlack),
	ActiveTab: lipgloss.NewStyle().Reverse(true).Bold(true),
	Warning:   lipgloss.NewStyle().Underline(true).Bold(true),
}
