package tui

import (
	tea "github.com/charmbracelet/bubbletea"
)

func (a *app) key(k tea.KeyMsg) tea.Cmd {
	s := a.cur

	switch k.String() {
	case "ctrl+c":
		a.finish(result{abort: true})

		return nil
	case "shift+tab":
		a.goBack()

		return nil
	}

	if s.reader != nil {
		a.keyReader(k)

		return nil
	}

	if s.kind == kindPage {
		a.keyPage(k)

		return nil
	}

	if k.String() == "esc" {
		if s.open {
			s.hideMatches()

			return nil
		}

		a.back()

		return nil
	}

	s.err = ""

	return a.dispatch(k)
}

func (a *app) dispatch(k tea.KeyMsg) tea.Cmd {
	switch {
	case a.cur.kind == kindInput:
		return a.keyInput(k)
	case a.cur.kind == kindBoard:
		a.keyBoard(k)
	case a.cur.kind == kindTree:
		a.keyTree(k)
	case a.cur.focus:
		a.keyPeek(k)
	default:
		a.keyList(k)
	}

	return nil
}

func (a *app) goBack() {
	t := a.cur.toggle
	a.finish(result{back: true, on: t != nil && t.On})
}

func (a *app) back() {
	if a.cur.focus {
		a.cur.focus = false

		return
	}

	if a.drawerOpen() && !a.drawerFits() {
		a.inspect = inspectClosed

		return
	}

	a.goBack()
}

func (a *app) move(delta int) {
	s := a.cur
	if len(s.opts) == 0 {
		return
	}

	s.cursor = wrapSel(s.cursor, delta, len(s.opts))
	s.off = scrollOff(s.off, s.cursor, len(s.opts), a.rows())
}

func (a *app) keyList(k tea.KeyMsg) {
	switch k.String() {
	case "up", "k":
		a.move(-1)
	case "down", "j":
		a.move(1)
	case "tab", "p", "right", "l":
		a.drawerKey(k.String())
	case "backspace":
		a.back()
	case "q":
		a.finish(result{abort: true})
	case "enter":
		a.submitList()
	case " ", "x":
		a.toggleCurrent()
	case "a":
		a.toggleAll()
	case "y", "n":
		a.answerConfirm(k.String() == "y")
	}
}

func (a *app) drawerKey(key string) {
	if key == "tab" {
		a.toggleDrawer()

		return
	}

	a.peek()
}

func (a *app) toggleCurrent() {
	s := a.cur
	if s.toggle != nil {
		s.toggle.On = !s.toggle.On

		return
	}

	if s.kind == kindMulti && s.cursor >= 0 && s.cursor < len(s.checked) {
		s.checked[s.cursor] = !s.checked[s.cursor]
	}
}

func (a *app) toggleAll() {
	s := a.cur
	if s.kind != kindMulti {
		return
	}

	all := true
	for _, c := range s.checked {
		all = all && c
	}

	for i := range s.checked {
		s.checked[i] = !all
	}
}

func (a *app) answerConfirm(yes bool) {
	s := a.cur
	if s.kind != kindConfirm {
		return
	}

	t := s.toggle
	if yes && t != nil && !t.On && t.Required != "" {
		s.err = t.Required

		return
	}

	a.finish(result{yes: yes, on: t != nil && t.On})
}

func (a *app) submitList() {
	s := a.cur
	switch s.kind {
	case kindInput, kindBoard, kindPage, kindTree:
	case kindConfirm:
		a.answerConfirm(s.cursor == 0)
	case kindSelect:
		if s.cursor >= 0 && s.cursor < len(s.opts) {
			a.finish(result{values: []string{s.opts[s.cursor].Value}})
		}
	case kindMulti:
		a.submitMulti()
	}
}

func (a *app) submitMulti() {
	s := a.cur

	var vals []string

	for i, c := range s.checked {
		if c {
			vals = append(vals, s.opts[i].Value)
		}
	}

	if len(vals) == 0 && !s.pre && s.cursor >= 0 && s.cursor < len(s.opts) {
		vals = []string{s.opts[s.cursor].Value}
	}

	if s.vMulti != nil {
		if err := s.vMulti(vals); err != nil {
			s.err = err.Error()

			return
		}
	}

	a.finish(result{values: vals})
}

func (a *app) keyInput(k tea.KeyMsg) tea.Cmd {
	s := a.cur
	if s.complete && a.completionKey(k) {
		return nil
	}

	if k.Type == tea.KeyEnter {
		return a.submitInput()
	}

	before := s.input.Value()

	var cmd tea.Cmd

	s.input, cmd = s.input.Update(k)
	if s.input.Value() != before {
		s.hideMatches()
	}

	return cmd
}

func (a *app) completionKey(k tea.KeyMsg) bool {
	if k.Type == tea.KeyTab {
		a.tab()

		return true
	}

	if (k.Type == tea.KeyUp || k.Type == tea.KeyDown) && !k.Alt {
		if k.Type == tea.KeyDown {
			a.moveMatch(1)
		} else {
			a.moveMatch(-1)
		}

		return true
	}

	return false
}

func (a *app) submitInput() tea.Cmd {
	s := a.cur
	if s.open && s.msel >= 0 && s.msel < len(s.matches) {
		v := s.matches[s.msel]
		s.hideMatches()
		s.setValue(v)

		return nil
	}

	v := s.input.Value()
	if s.vInput != nil {
		if err := s.vInput(v); err != nil {
			s.err = err.Error()

			return nil
		}
	}

	a.finish(result{text: v})

	return nil
}

func (a *app) tab() {
	s := a.cur
	if s.open && len(s.matches) > 0 {
		a.moveMatch(1)

		return
	}

	value := s.input.Value()
	res := tabResult(value)
	next, matches := res.result, res.matches

	s.hideMatches()

	if next != value {
		s.setValue(next)
	}

	if len(matches) >= 2 && a.matchRows() >= 2 {
		s.matches, s.open = matches, true
	}
}

func (a *app) moveMatch(delta int) {
	s := a.cur
	if !s.open {
		return
	}

	s.msel = wrapSel(s.msel, delta, len(s.matches))
	s.moff = scrollOff(s.moff, s.msel, len(s.matches), a.matchRows())
}
