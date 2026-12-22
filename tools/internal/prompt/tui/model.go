package tui

import (
	tea "github.com/charmbracelet/bubbletea"
)

type app struct {
	th      theme
	cur     *screen
	crumbs  []crumb
	reply   chan result
	pending []tea.KeyMsg
	w, h    int
	last    string
	inspect int
}

const minMatchRows = 2

func (*app) Init() tea.Cmd { return nil }

func (a *app) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		a.w, a.h = m.Width, m.Height
		a.fit()
	case showMsg:
		a.cur, a.crumbs, a.reply = m.s, m.crumbs, m.reply
		a.fit()

		if m.s.kind == kindPage && m.s.page.Ask != "" {
			a.pending = nil
		}

		cmd := a.drain()

		return a, cmd
	case tea.KeyMsg:
		a.pending = append(a.pending, m)

		cmd := a.drain()

		return a, cmd
	}

	return a, nil
}

func (a *app) drain() tea.Cmd {
	var cmds []tea.Cmd

	for a.cur != nil && len(a.pending) > 0 {
		k := a.pending[0]

		a.pending = a.pending[1:]
		if c := a.key(k); c != nil {
			cmds = append(cmds, c)
		}
	}

	return tea.Batch(cmds...)
}

func (a *app) finish(r result) {
	a.last = a.render()
	a.reply <- r

	a.cur = nil
}

func (a *app) fit() {
	s := a.cur
	if s == nil {
		return
	}

	switch s.kind {
	case kindBoard:
		a.scrollBoard()

		return
	case kindPage:
		a.scrollPage(0)

		return
	case kindTree:
		s.off = scrollOff(s.off, s.cursor, len(s.tree.nodes), a.treeListRows())

		return
	case kindInput, kindMulti, kindSelect, kindConfirm:
	}

	if s.reader != nil {
		a.layoutReader()
	}

	a.dropStaleFocus()

	rows := a.rows()

	s.off = scrollOff(s.off, s.cursor, len(s.opts), rows)
	if s.open {
		mr := a.matchRows()
		if mr < minMatchRows {
			s.hideMatches()
		} else {
			s.moff = scrollOff(s.moff, s.msel, len(s.matches), mr)
		}
	}
}

func (a *app) dropStaleFocus() {
	if a.cur.focus && !a.drawerOpen() {
		a.cur.focus = false
	}
}

func (s *screen) hideMatches() {
	s.matches, s.open, s.msel, s.moff = nil, false, -1, 0
}

func (s *screen) setValue(v string) {
	s.input.SetValue(v)
	s.input.CursorEnd()
}

func (a *app) matchRows() int {
	return min(max(a.avail()-1, 0), maxListRows)
}

func (a *app) View() string {
	if a.cur == nil && a.last != "" {
		return a.last
	}

	return a.render()
}
