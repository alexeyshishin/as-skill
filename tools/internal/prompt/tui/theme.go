package tui

import (
	"github.com/charmbracelet/lipgloss"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

type theme struct {
	accent, text, bold, dim, rule, good, warn, bad lipgloss.Style
	rowBg, barBg                                   lipgloss.TerminalColor
	renderer                                       *lipgloss.Renderer
}

func newTheme(r *lipgloss.Renderer) theme {
	ad := func(dark, light string) lipgloss.AdaptiveColor {
		return lipgloss.AdaptiveColor{Dark: dark, Light: light}
	}
	fg := func(c lipgloss.TerminalColor) lipgloss.Style { return r.NewStyle().Foreground(c) }

	return theme{
		renderer: r,
		accent:   fg(ad("#E08F62", "#B85A2B")),
		text:     r.NewStyle(),
		bold:     r.NewStyle().Bold(true),
		dim:      fg(ad("#8B8B8B", "#6B6B6B")),
		rule:     fg(ad("#3A3A3A", "#CFCFCF")),
		good:     fg(ad("#9FCB86", "#3F7F2A")),
		warn:     fg(ad("#E6C76E", "#8A6D00")),
		bad:      fg(ad("#E06C75", "#B3261E")),
		rowBg:    ad("#262626", "#E8E8E8"),
		barBg:    ad("#2C2C2C", "#DEDEDE"),
	}
}

func (t *theme) dimmed() theme {
	d := *t
	d.text, d.accent, d.good, d.warn, d.bad = t.dim, t.dim, t.dim, t.dim, t.dim

	return d
}

func (t *theme) tone(tn prompt.Tone) lipgloss.Style {
	switch tn {
	case prompt.ToneGood:
		return t.good
	case prompt.ToneWarn:
		return t.warn
	case prompt.ToneBad:
		return t.bad
	case prompt.ToneNone:
	}

	return t.dim
}
