package tui

import (
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

const pageChrome = 9

type page struct {
	prompt.Page
	lines []prompt.PageLine
	width int
}

func (a *app) layoutPage() {
	p := a.cur.page

	width := max(a.width()-marginCols, minDescWidth)
	if width == p.width {
		return
	}

	p.width, p.lines = width, nil

	for _, l := range p.Lines {
		for _, part := range strings.Split(ansi.Wrap(l.Text, width, ""), "\n") {
			p.lines = append(p.lines, prompt.PageLine{Text: part, Tone: l.Tone})
		}
	}
}

func (a *app) pageRows() int {
	if a.h <= 0 {
		return defaultRows
	}

	chrome := pageChrome
	if a.cur != nil && a.cur.page != nil && a.cur.page.Toggle != nil && a.cur.page.Ask != "" {
		chrome++
	}

	return max(a.h-chrome, minRows)
}

func (a *app) scrollPage(delta int) {
	a.layoutPage()

	s := a.cur
	s.off = max(min(s.off+delta, len(s.page.lines)-a.pageRows()), 0)
}

func (a *app) keyPage(k tea.KeyMsg) {
	key := k.String()

	switch key {
	case "esc", "backspace":
		a.finish(result{})
	case "y", "n", "enter":
		if a.cur.page.Ask != "" {
			a.finish(result{yes: key == "y"})
		}
	case "q":
		a.finish(result{abort: true})
	case "t":
		if t := a.cur.page.Toggle; t != nil && a.cur.page.Ask != "" {
			t.On = !t.On
		}
	default:
		a.moveOnPage(key)
	}
}

func (a *app) moveOnPage(key string) {
	switch key {
	case "up", "k":
		a.scrollPage(-1)
	case "down", "j":
		a.scrollPage(1)
	case "pgup", "b":
		a.scrollPage(-a.pageRows())
	case "pgdown", "f", " ":
		a.scrollPage(a.pageRows())
	case "home", "g":
		a.scrollPage(-len(a.cur.page.lines))
	case "end", "G":
		a.scrollPage(len(a.cur.page.lines))
	}
}

func (a *app) pageLines() []string {
	th := &a.th
	s := a.cur

	a.layoutPage()

	total := len(s.page.lines)
	end := min(s.off+a.pageRows(), total)
	pos := strconv.Itoa(min(s.off+1, end)) + "–" + strconv.Itoa(end) + "/" + strconv.Itoa(total)

	lines := append(a.header(nil), margin+th.bold.Render(s.page.Title)+th.dim.Render(crumbSep+pos), "")

	for _, l := range s.page.lines[s.off:end] {
		st := th.text
		if l.Tone != prompt.ToneNone {
			st = th.tone(l.Tone)
		}

		lines = append(lines, margin+st.Render(l.Text))
	}

	if s.page.Ask != "" {
		lines = append(lines, "", margin+th.accent.Render(s.page.Ask+" [y/N]"))
	}

	if t := s.page.Toggle; t != nil && s.page.Ask != "" {
		lines = append(lines, margin+th.dim.Render(toggleMark(t.On)+" "+t.Label))
	}

	return lines
}

func toggleMark(on bool) string {
	if on {
		return "●"
	}

	return "○"
}

func (a *app) pageHints() [][2]string {
	out := [][2]string{{"↑↓/jk", "scroll"}, {"space/b", "page"}}
	if a.cur.page.Toggle != nil && a.cur.page.Ask != "" {
		out = append(out, [2]string{"t", ".gitignore"})
	}

	if a.cur.page.Ask != "" {
		return append(out, [2]string{"y", "yes"}, [2]string{"n/enter/esc", "no"}, [2]string{"q", "quit"})
	}

	return append(out, [2]string{"esc", "close"}, [2]string{"q", "quit"})
}
