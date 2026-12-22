package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func (s *screen) peeks() []prompt.Peek {
	if s.cursor < 0 || s.cursor >= len(s.opts) || s.opts[s.cursor].Drawer == nil {
		return nil
	}

	return s.opts[s.cursor].Drawer.Peeks
}

func (a *app) peek() {
	s := a.cur
	if !a.drawerOpen() {
		return
	}

	switch items := s.peeks(); len(items) {
	case 0:
	case 1:
		a.openReader(items[0])
	default:
		s.focus, s.pick = true, 0
	}
}

func (a *app) keyPeek(k tea.KeyMsg) {
	s := a.cur
	items := s.peeks()

	switch k.String() {
	case "up", "k":
		s.pick = wrapSel(s.pick, -1, len(items))
	case "down", "j":
		s.pick = wrapSel(s.pick, 1, len(items))
	case "enter", "p", "right", "l":
		a.openReader(items[s.pick])
	case "backspace", "left", "h":
		a.back()
	case "tab":
		a.toggleDrawer()
	case "q":
		a.finish(result{abort: true})
	}
}

func (a *app) panelTitle(o prompt.Option, width int) string {
	th := &a.th
	title := th.bold.Render(ansi.Truncate(o.Label, width, "…"))

	if o.Drawer == nil || len(o.Drawer.Peeks) == 0 {
		return title
	}

	verb := " browse"
	if len(o.Drawer.Peeks) == 1 {
		verb = " read"
	}

	return ansi.Truncate(title+crumbSep+th.accent.Render("→")+th.dim.Render(verb), width, "…")
}

func (a *app) peekWidth() int {
	s := a.cur
	width := leadCols + ansi.StringWidth(s.opts[s.cursor].Label)

	for _, p := range s.peeks() {
		width = max(width, leadCols+markCols+ansi.StringWidth(p.Name))
	}

	return min(width, maxLabel+leadCols+markCols)
}

func (a *app) peekRow(name string, sel bool, width int) string {
	th := &a.th
	room := max(width-leadCols-markCols, 1)
	name = ansi.Truncate(name, room, "…")

	if !sel {
		return strings.Repeat(" ", leadCols) + th.text.Render(name)
	}

	st := rowStyler(th, true)
	pad := strings.Repeat(" ", max(min(room, maxLabel)-ansi.StringWidth(name), 0))

	return st(th.accent).Render("▌") + st(th.text).Render(" ") + st(th.bold).Render(name+pad) +
		st(th.accent).Render(" →")
}

func (a *app) peekLines(width int) []string {
	s := a.cur
	th := &a.th

	var list []string

	group, at := "", 0

	for i, p := range s.peeks() {
		if p.Group != group {
			group = p.Group
			list = append(list, "", th.dim.Render(ansi.Truncate(group+"s", width, "…")))
		}

		if i == s.pick {
			at = len(list)
		}

		list = append(list, a.peekRow(p.Name, i == s.pick, width))
	}

	rows := a.rows() - 1
	start := min(max(at-rows/2, 0), max(len(list)-rows, 0))
	title := th.accent.Render("← ") + th.bold.Render(ansi.Truncate(s.opts[s.cursor].Label, max(width-leadCols, 1), "…"))

	return append([]string{title}, list[start:min(start+rows, len(list))]...)
}
