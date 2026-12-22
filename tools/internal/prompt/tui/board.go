package tui

import (
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

const (
	boardHeader   = 6
	maxDetailRows = 4
	maxNoteRows   = 4
	maxStatusRows = 5
	minBoardRows  = 3
	minLastColumn = 12
	columnGap     = 2
)

type boardColumn struct {
	index, width, rank int
}

func (a *app) keyBoard(k tea.KeyMsg) {
	s := a.cur
	key := k.String()

	switch key {
	case "up", "k":
		a.moveBoard(wrapSel(s.cursor, -1, len(s.board.Rows)))
	case "down", "j":
		a.moveBoard(wrapSel(s.cursor, 1, len(s.board.Rows)))
	case "home", "g":
		a.moveBoard(0)
	case "end", "G":
		a.moveBoard(len(s.board.Rows) - 1)
	case "backspace":
		a.back()
	case "q":
		a.finish(result{abort: true})
	default:
		if len(s.board.Rows) > 0 && slices.ContainsFunc(s.board.Keys, func(h prompt.Hint) bool { return h.Key == key }) {
			a.finish(result{text: key, row: s.cursor})
		}
	}
}

func (a *app) moveBoard(to int) {
	if len(a.cur.board.Rows) == 0 {
		return
	}

	a.cur.cursor = to
	a.cur.board.Status = nil
	a.scrollBoard()
}

func (a *app) scrollBoard() {
	s := a.cur
	s.off = scrollOff(s.off, s.cursor, len(s.board.Rows), a.boardParts().rows)
}

type boardParts struct {
	rows                  int
	detail, notes, status []string
}

func (a *app) boardParts() boardParts {
	b := a.cur.board
	p := boardParts{status: a.boardStatus(), detail: a.boardDetail(), notes: a.spaced(b.Notes, maxNoteRows)}

	if a.h <= 0 {
		p.rows = defaultRows

		return p
	}

	free := func() int { return a.h - 1 - boardHeader - len(p.detail) - len(p.notes) - len(p.status) }

	for free() < minBoardRows && len(p.notes) > 0 {
		p.notes = p.notes[:len(p.notes)-1]
	}

	for free() < minBoardRows && len(p.detail) > 1 {
		p.detail = p.detail[:len(p.detail)-1]
	}

	p.rows = max(free(), minBoardRows)

	return p
}

func (a *app) boardStatus() []string {
	items := make([]prompt.Detail, len(a.cur.board.Status))
	for i, line := range a.cur.board.Status {
		items[i] = prompt.Detail{Text: line, Tone: prompt.ToneWarn}
	}

	return a.details(items, maxStatusRows)
}

func (a *app) wrap(line string) string {
	return ansi.Wrap(line, max(a.width()-marginCols, minDescWidth), "")
}

func (a *app) boardDetail() []string {
	s := a.cur
	if s.cursor >= len(s.board.Rows) {
		return nil
	}

	return a.spaced(s.board.Rows[s.cursor].Detail, maxDetailRows)
}

func (a *app) spaced(items []prompt.Detail, limit int) []string {
	out := a.details(items, limit)
	if len(out) == 0 {
		return nil
	}

	return append([]string{""}, out...)
}

func (a *app) details(items []prompt.Detail, limit int) []string {
	var out []string

	for _, d := range items {
		text := d.Text
		if d.Title != "" {
			text = d.Title + ": " + text
		}

		for _, part := range strings.Split(a.wrap(text), "\n") {
			out = append(out, margin+a.th.tone(d.Tone).Render(part))
		}
	}

	if len(out) > limit {
		more := "… " + strconv.Itoa(len(out)-limit+1) + " more lines"
		out = append(out[:limit-1], margin+a.th.dim.Render(more))
	}

	return out
}

func (a *app) boardColumns() []boardColumn {
	b := a.cur.board
	cols := make([]boardColumn, len(b.Columns))

	for i, c := range b.Columns {
		cols[i] = boardColumn{index: i, width: ansi.StringWidth(c.Title), rank: c.Rank}

		for _, r := range b.Rows {
			if i < len(r.Cells) {
				cols[i].width = max(cols[i].width, min(ansi.StringWidth(r.Cells[i]), maxLabel))
			}
		}
	}

	return a.fitColumns(cols)
}

func (a *app) fitColumns(cols []boardColumn) []boardColumn {
	room := a.width() - marginCols - leadCols

	for len(cols) > 1 {
		used := 0
		for _, c := range cols[:len(cols)-1] {
			used += c.width + columnGap
		}

		last := &cols[len(cols)-1]
		if rest := room - used; rest >= min(last.width, minLastColumn) {
			last.width = rest

			return cols
		}

		drop := 0
		for i, c := range cols {
			if c.rank > cols[drop].rank {
				drop = i
			}
		}

		if cols[drop].rank == 0 {
			return cols
		}

		cols = slices.Delete(cols, drop, drop+1)
	}

	return cols
}

func (a *app) boardRow(cols []boardColumn, cells []string, sel bool, toneSt, textSt lipgloss.Style) string {
	th := &a.th
	st := rowStyler(th, sel)

	var b strings.Builder

	writeRowLead(&b, st, th, sel, "", textSt)

	for i, c := range cols {
		cell := ""
		if c.index < len(cells) {
			cell = ansi.Truncate(cells[c.index], c.width, "…")
		}

		style := textSt
		if c.index == 0 {
			style = toneSt
		}

		b.WriteString(st(style).Render(cell))

		if i < len(cols)-1 {
			b.WriteString(st(th.text).Render(strings.Repeat(" ", c.width-ansi.StringWidth(cell)+columnGap)))
		}
	}

	return b.String()
}

func (a *app) boardLines() []string {
	th := &a.th
	s := a.cur
	b := s.board
	cols := a.boardColumns()
	parts := a.boardParts()

	titles := make([]string, len(b.Columns))
	for i, c := range b.Columns {
		titles[i] = c.Title
	}

	lines := append(a.header(nil), margin+th.dim.Render(b.Title))
	lines = append(lines, a.boardRow(cols, titles, false, th.dim, th.dim))

	if len(b.Rows) == 0 {
		lines = append(lines, margin+th.dim.Render("  nothing is tracked in this project"))
	}

	sp := window(len(b.Rows), s.off, parts.rows)
	for i := sp.start; i < sp.end; i++ {
		r := b.Rows[i]
		lines = append(lines, a.boardRow(cols, r.Cells, i == s.cursor, th.tone(r.Tone), th.text))
	}

	if sp.hidden > 0 {
		lines = append(lines, margin+strings.Repeat(" ", leadCols)+th.dim.Render("… "+strconv.Itoa(sp.hidden)+" more"))
	}

	lines = append(lines, parts.detail...)

	return append(append(lines, parts.notes...), parts.status...)
}

func (a *app) boardHints() [][2]string {
	out := [][2]string{{"↑↓/jk", "move"}}
	for _, h := range a.cur.board.Keys {
		out = append(out, [2]string{h.Key, h.Label})
	}

	if a.cur.board.Back {
		out = append(out, [2]string{"esc", "back"})
	}

	return append(out, [2]string{"q", "quit"})
}
