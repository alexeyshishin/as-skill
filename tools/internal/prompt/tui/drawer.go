package tui

import (
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

const (
	inspectAuto = iota
	inspectOpen
	inspectClosed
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
		if o.Drawer != nil {
			return true
		}
	}

	return false
}

func (a *app) drawerOpen() bool {
	if a.cur == nil || a.cur.kind != kindMulti || !a.cur.inspectable() {
		return false
	}

	switch a.inspect {
	case inspectOpen:
		return true
	case inspectClosed:
		return false
	}

	return a.drawerFits()
}

func (a *app) drawerFits() bool {
	return a.width()-marginCols-a.compactWidth(true)-gutterCols >= minPanelWidth
}

func (a *app) toggleDrawer() {
	s := a.cur
	if s.kind != kindMulti || !s.inspectable() {
		return
	}

	if a.drawerOpen() {
		a.inspect = inspectClosed
	} else {
		a.inspect = inspectOpen
	}

	s.focus = false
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
	leftW := a.compactWidth(true)
	panelW := a.width() - marginCols - leftW - gutterCols

	if panelW < minPanelWidth {
		var out []string
		for _, l := range a.panelLines(max(a.width()-marginCols, minRowWidth)) {
			out = append(out, margin+l)
		}

		return out
	}

	left := a.compactList(leftW, true)
	panel := a.panelLines(panelW)

	edge := a.th.rule
	if a.cur.focus {
		edge = a.th.accent
	}

	return joinColumns(column{lines: left, width: leftW + len(margin)}, column{lines: panel, edge: edge})
}

type column struct {
	lines []string
	width int
	edge  lipgloss.Style
}

func joinColumns(first column, rest ...column) []string {
	out := first.lines
	width := first.width

	for n := range rest {
		c := &rest[n]
		gutter := " " + c.edge.Render("│") + " "
		joined := make([]string, max(len(out), len(c.lines)))

		for i := range joined {
			cell, side := "", ""
			if i < len(out) {
				cell = ansi.Truncate(out[i], width, "")
			}

			if i < len(c.lines) {
				side = c.lines[i]
			}

			joined[i] = cell + strings.Repeat(" ", max(width-ansi.StringWidth(cell), 0)) + gutter + side
		}

		out, width = joined, width+gutterCols+c.width
	}

	return out
}

func (a *app) compactWidth(tags bool) int {
	labelW, tagW := 0, 0

	for _, o := range a.cur.opts {
		labelW = max(labelW, ansi.StringWidth(o.Label))
		if tags && o.Tag != "" {
			tagW = max(tagW, ansi.StringWidth(o.Tag)+tagPad)
		}
	}

	return leadCols + markCols + min(labelW, maxLabel) + tagW
}

func (a *app) compactList(width int, tags bool) []string {
	s := a.cur

	narrow := *a
	narrow.w = width + marginCols

	if s.focus || s.reader != nil {
		narrow.th = a.th.dimmed()
	}

	sp := window(len(s.opts), s.off, a.rows())

	var out []string

	for i := sp.start; i < sp.end; i++ {
		o := s.opts[i]
		mark, markSt := multiMark(s, i, &narrow.th)

		tag := o.Tag
		if !tags {
			tag = ""
		}

		out = append(out, narrow.row(i == s.cursor, mark, markSt, o.Label, "", tag, o.Tone, maxLabel))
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

	if s.focus {
		return a.peekLines(width)
	}

	th := &a.th
	o := s.opts[s.cursor]
	rows := a.panelRows()
	out, cut := a.drawerLines(o, width, rows, true)

	if cut || len(out) > rows {
		out, _ = a.drawerLines(o, width, rows, false)
	}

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

	for _, part := range strings.Split(ansi.Wrap(d.Text, min(width, maxTextWidth), ""), "\n") {
		out = append(out, st.Render(part))
	}

	return out
}

func (a *app) panelRows() int {
	extra := 2
	if a.cur.budget != nil && a.cur.startTokens() > a.cur.budget.Limit {
		extra--
	}

	if a.h <= 0 {
		extra = 0
	}

	return a.rows() + extra
}

func (a *app) drawerLines(o prompt.Option, width, rows int, gap bool) ([]string, bool) {
	out := []string{a.panelTitle(o, width)}
	if o.Drawer == nil {
		return out, false
	}

	for _, d := range o.Drawer.Details {
		out = append(out, a.detailLines(d, width)...)
	}

	out = append(out, a.metaLines(o.Drawer, width, gap)...)
	sec, cut := a.sectionLines(o.Drawer.Sections, width, rows-len(out), gap)

	return append(out, sec...), cut
}
