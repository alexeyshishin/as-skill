package tui

import (
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const bannerTitleRows = 2

type artRow struct{ text, dark, light string }

func bannerArt() []artRow {
	return []artRow{
		{" █████╗ ███████╗      ███████╗██╗  ██╗██╗██╗     ██╗", "#FFFFFF", "#111111"},
		{"██╔══██╗██╔════╝      ██╔════╝██║ ██╔╝██║██║     ██║", "#FFFFFF", "#111111"},
		{"███████║███████╗█████╗███████╗█████╔╝ ██║██║     ██║", "#E4E4E4", "#2E2E2E"},
		{"██╔══██║╚════██║╚════╝╚════██║██╔═██╗ ██║██║     ██║", "#C4C4C4", "#4A4A4A"},
		{"██║  ██║███████║      ███████║██║  ██╗██║███████╗███████╗", "#909090", "#6B6B6B"},
		{"╚═╝  ╚═╝╚══════╝      ╚══════╝╚═╝  ╚═╝╚═╝╚══════╝╚══════╝", "#6B6B6B", "#8A8A8A"},
	}
}

func (a *app) screenHeader() []string {
	if lines := a.bannerLines(); lines != nil {
		return lines
	}

	return a.header(a.crumbLines(a.width()))
}

func (a *app) bannerLines() []string {
	s := a.cur
	if s == nil || s.banner == nil {
		return nil
	}

	th := &a.th
	lines := []string{"", a.titleLine(), ""}

	for _, row := range bannerArt() {
		if ansi.StringWidth(row.text)+len(margin) > a.width() {
			return nil
		}

		color := lipgloss.AdaptiveColor{Dark: row.dark, Light: row.light}
		lines = append(lines, margin+th.renderer.NewStyle().Foreground(color).Render(row.text))
	}

	lines = append(lines, "", margin+th.dim.Render(s.banner.Tagline), "")

	for _, c := range s.banner.Commands {
		lines = append(lines, margin+margin+th.dim.Render("$ ")+th.text.Render(c))
	}

	lines = append(lines, "", margin+th.dim.Render("try: ")+th.text.Render(s.banner.Try), "")

	need := len(lines) + bannerTitleRows + len(a.descLines()) + len(s.opts) + 1
	if a.h > 0 && need > a.h {
		return nil
	}

	return lines
}
