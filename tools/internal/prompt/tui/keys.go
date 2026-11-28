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
		a.finish(result{back: true})
		return nil
	case "esc":
		if s.open {
			s.hideMatches()
			return nil
		}
		a.finish(result{back: true})
		return nil
	}
	s.err = ""
	if s.kind == kindInput {
		return a.keyInput(k)
	}
	return a.keyList(k)
}

func (a *app) move(delta int) {
	s := a.cur
	if len(s.opts) == 0 {
		return
	}
	s.cursor = wrapSel(s.cursor, delta, len(s.opts))
	s.off = scrollOff(s.off, s.cursor, len(s.opts), a.rows())
}

func (a *app) keyList(k tea.KeyMsg) tea.Cmd {
	s := a.cur
	switch k.String() {
	case "up", "k":
		a.move(-1)
	case "down", "j":
		a.move(1)
	case "q":
		a.finish(result{abort: true})
	case "enter":
		a.submitList()
	case " ", "x":
		if s.kind == kindMulti && s.cursor >= 0 && s.cursor < len(s.checked) {
			s.checked[s.cursor] = !s.checked[s.cursor]
		}
	case "a":
		if s.kind == kindMulti {
			all := true
			for _, c := range s.checked {
				all = all && c
			}
			for i := range s.checked {
				s.checked[i] = !all
			}
		}
	case "y":
		if s.kind == kindConfirm {
			a.finish(result{yes: true})
		}
	case "n":
		if s.kind == kindConfirm {
			a.finish(result{})
		}
	}
	return nil
}

func (a *app) submitList() {
	s := a.cur
	switch s.kind {
	case kindConfirm:
		a.finish(result{yes: s.cursor == 0})
	case kindSelect:
		if s.cursor >= 0 && s.cursor < len(s.opts) {
			a.finish(result{values: []string{s.opts[s.cursor].Value}})
		}
	case kindMulti:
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
}

func (a *app) keyInput(k tea.KeyMsg) tea.Cmd {
	s := a.cur
	if s.complete {
		switch k.Type {
		case tea.KeyTab:
			a.tab()
			return nil
		case tea.KeyUp, tea.KeyDown:
			if !k.Alt {
				if k.Type == tea.KeyDown {
					a.moveMatch(1)
				} else {
					a.moveMatch(-1)
				}
				return nil
			}
		}
	}
	if k.Type == tea.KeyEnter {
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
	before := s.input.Value()
	var cmd tea.Cmd
	s.input, cmd = s.input.Update(k)
	if s.input.Value() != before {
		s.hideMatches()
	}
	return cmd
}

func (a *app) tab() {
	s := a.cur
	if s.open && len(s.matches) > 0 {
		a.moveMatch(1)
		return
	}
	value := s.input.Value()
	next, matches := tabResult(value)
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
