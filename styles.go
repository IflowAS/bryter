package main

import "charm.land/lipgloss/v2"

var (
	cAccent = lipgloss.Color("#A78BFA")
	cDim    = lipgloss.Color("#6B7280")
	cGreen  = lipgloss.Color("#34D399")
	cRed    = lipgloss.Color("#F87171")
	cYellow = lipgloss.Color("#FBBF24")
	cBlue   = lipgloss.Color("#60A5FA")
	cBar    = lipgloss.Color("#1F2937") // status bar background
	cInk    = lipgloss.Color("#111827") // text on a filled segment

	stTitle      = lipgloss.NewStyle().Bold(true).Foreground(cAccent)
	stBold       = lipgloss.NewStyle().Bold(true)
	stDim        = lipgloss.NewStyle().Foreground(cDim)
	stSection    = lipgloss.NewStyle().Bold(true).Foreground(cDim)
	stSelected   = lipgloss.NewStyle().Bold(true).Foreground(cAccent)
	stGreen      = lipgloss.NewStyle().Foreground(cGreen)
	stRed        = lipgloss.NewStyle().Foreground(cRed)
	stYellow     = lipgloss.NewStyle().Foreground(cYellow)
	stExternal   = lipgloss.NewStyle().Foreground(cBlue)
	stURL        = lipgloss.NewStyle().Foreground(cBlue).Underline(true)
	stKey        = lipgloss.NewStyle().Bold(true).Foreground(cAccent)
	stHeaderCell = lipgloss.NewStyle().Bold(true).Foreground(cAccent)
	stCursor     = lipgloss.NewStyle().Reverse(true)

	// Status bar: every segment carries the bar background so the line reads as
	// one continuous bar rather than floating text.
	stBar      = lipgloss.NewStyle().Background(cBar).Foreground(cDim)
	stBarKey   = lipgloss.NewStyle().Background(cBar).Foreground(cAccent).Bold(true)
	stBarLabel = lipgloss.NewStyle().Background(cBar).Foreground(lipgloss.Color("#D1D5DB"))
	stBarMode  = lipgloss.NewStyle().Background(cAccent).Foreground(cInk).Bold(true)
	stBarFlash = lipgloss.NewStyle().Background(cYellow).Foreground(cInk).Bold(true)
	stBarBusy  = lipgloss.NewStyle().Background(cRed).Foreground(cInk).Bold(true)
)
