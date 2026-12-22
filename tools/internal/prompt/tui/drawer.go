package tui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

const (
	minPanelWidth = 30
	gutterCols    = 3
	thousand      = 1000
	hundred       = 100
	tenthsPerUnit = 10
)

func (s *screen) inspectable() bool {
	for _, o := range s.opts {
		if len(o.Details) > 0 {
			return true
		}
	}

	return false
}

func (a *app) drawerOpen() bool {
	return a.inspect && a.cur != nil && a.cur.kind == kindMulti && a.cur.inspectable()
}

func (a *app) toggleDrawer() {
	s := a.cur
	if s.kind == kindMulti && s.inspectable() {
		a.inspect = !a.inspect
	}
}

func formatTokens(n int) string {
	if n < thousand {
		return "~" + strconv.Itoa(n)
	}

	tenths := (n + hundred/2) / hundred

	return "~" + strconv.Itoa(tenths/tenthsPerUnit) + "." + strconv.Itoa(tenths%tenthsPerUnit) + "k"
}

func (s *screen) startTokens() int {
	total := s.budget.Base

	for i, c := range s.checked {
		if c {
			total += s.opts[i].Weight
		}
	}

	return total
}

func (a *app) titleLine() string {
	th := &a.th
	line := margin + th.bold.Render("as-skill")

	s := a.cur
	if s == nil || s.budget == nil {
		return line
	}

	total := s.startTokens()

	st := th.dim
	if total > s.budget.Limit {
		st = th.warn
	}

	text := formatTokens(total) + " tokens at start"
	gap := max(a.width()-ansi.StringWidth(line)-ansi.StringWidth(text)-len(margin), minTagGap)

	return line + strings.Repeat(" ", gap) + st.Render(text)
}

func (a *app) budgetWarning() string {
	s := a.cur
	if s.budget == nil {
		return ""
	}

	total := s.startTokens()
	if total <= s.budget.Limit {
		return ""
	}

	return margin + a.th.warn.Render("⚠ "+formatTokens(total)+" tokens at session start — keep 2–3 focused domains")
}

func (a *app) drawerBody() []string {
	leftW := a.compactWidth()
	panelW := a.width() - marginCols - leftW - gutterCols

	if panelW < minPanelWidth {
		var out []string
		for _, l := range a.panelLines(max(a.width()-marginCols, minRowWidth)) {
			out = append(out, margin+l)
		}

		return out
	}

	left := a.compactList(leftW)
	panel := a.panelLines(panelW)
	gutter := " " + a.th.rule.Render("│") + " "

	out := make([]string, max(len(left), len(panel)))
	for i := range out {
		cell, side := "", ""
		if i < len(left) {
			cell = ansi.Truncate(left[i], leftW+len(margin), "")
		}

		if i < len(panel) {
			side = panel[i]
		}

		pad := max(leftW+len(margin)-ansi.StringWidth(cell), 0)
		out[i] = cell + strings.Repeat(" ", pad) + gutter + side
	}

	return out
}

func (a *app) compactWidth() int {
	labelW, tagW := 0, 0

	for _, o := range a.cur.opts {
		labelW = max(labelW, ansi.StringWidth(o.Label))
		if o.Tag != "" {
			tagW = max(tagW, ansi.StringWidth(o.Tag)+tagPad)
		}
	}

	return leadCols + markCols + min(labelW, maxLabel) + tagW
}

func (a *app) compactList(width int) []string {
	s := a.cur

	narrow := *a
	narrow.w = width + marginCols

	sp := window(len(s.opts), s.off, a.rows())

	var out []string

	for i := sp.start; i < sp.end; i++ {
		o := s.opts[i]
		mark, markSt := multiMark(s, i, &a.th)

		out = append(out, narrow.row(i == s.cursor, mark, markSt, o.Label, "", o.Tag, o.Tone, maxLabel))
	}

	if sp.hidden > 0 {
		out = append(out, margin+strings.Repeat(" ", leadCols)+a.th.dim.Render("… "+strconv.Itoa(sp.hidden)+" more"))
	}

	return out
}

func (a *app) panelLines(width int) []string {
	s := a.cur
	if s.cursor < 0 || s.cursor >= len(s.opts) {
		return nil
	}

	th := &a.th
	o := s.opts[s.cursor]
	out := []string{th.bold.Render(ansi.Truncate(o.Label, width, "…"))}

	for _, d := range o.Details {
		out = append(out, a.detailLines(d, width)...)
	}

	rows := a.rows()
	if len(out) > rows {
		more := "… " + strconv.Itoa(len(out)-rows+1) + " more lines, enlarge the terminal"
		out = append(out[:rows-1], th.dim.Render(ansi.Truncate(more, width, "…")))
	}

	return out
}

func (a *app) detailLines(d prompt.Detail, width int) []string {
	th := &a.th

	st := th.text
	if d.Tone != prompt.ToneNone {
		st = th.tone(d.Tone)
	}

	var out []string
	if d.Title != "" {
		out = append(out, "", th.dim.Render(ansi.Truncate(d.Title, width, "…")))
	}

	for _, part := range strings.Split(ansi.Wrap(d.Text, width, ""), "\n") {
		out = append(out, st.Render(part))
	}

	return out
}
