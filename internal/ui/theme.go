package ui

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// Reverse video uses the terminal background as ink. Keep the rest of
// the screen transparent outside the progress bar and focused controls.
type Theme struct {
	Text, Bold, Muted, Dim lipgloss.Style
	ActiveTab, Warning     lipgloss.Style
	Played, Unplayed, Edge lipgloss.Style
	foreground, background color.Color
}

var defaultTheme = Theme{
	Text:      lipgloss.NewStyle(),
	Bold:      lipgloss.NewStyle().Bold(true),
	Muted:     lipgloss.NewStyle().Faint(true),
	Dim:       lipgloss.NewStyle().Foreground(lipgloss.BrightBlack),
	ActiveTab: lipgloss.NewStyle().Reverse(true).Bold(true),
	Warning:   lipgloss.NewStyle().Underline(true).Bold(true),
	Played:    lipgloss.NewStyle().Reverse(true).Bold(true),
	Unplayed:  lipgloss.NewStyle().Background(lipgloss.BrightBlack).Bold(true),
	Edge:      lipgloss.NewStyle().Background(lipgloss.BrightBlack),
}

// Tint both halves from the terminal palette so the label keeps its
// contrast on light and dark themes. Otherwise retain the ANSI defaults.
func (t *Theme) updateProgressColors() {
	if t.foreground == nil || t.background == nil {
		return
	}
	tones := lipgloss.Blend1D(6, t.background, t.foreground)
	t.Played = t.Played.Foreground(tones[4])
	t.Unplayed = t.Unplayed.Background(tones[1])
	t.Edge = t.Edge.Foreground(tones[4]).Background(tones[1])
}
