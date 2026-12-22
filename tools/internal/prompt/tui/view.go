package tui

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

const (
	margin      = "  "
	marginCols  = 2 * len(margin)
	defaultRows = 12
	maxLabel    = 32

	defaultWidth       = 80
	minDescWidth       = 20
	minKeyedWrapWidth  = 10
	minRowWidth        = 10
	minRows            = 3
	minHintWidth       = 4
	minTagGap          = 2
	minCrumbValueWidth = 4
	minInputWidth      = 8

	chromeRows = 9
	leadCols   = 2
	markCols   = 2
	tagPad     = 2
	clipExtra  = 2
	hintSep    = "  "
	crumbSep   = "   "
	inputPad   = 4
)

var keyedLine = regexp.MustCompile(`^([a-z]{3,10}):(\s+)(.*)$`)

func (a *app) width() int {
	if a.w <= 0 {
		return defaultWidth
	}

	return a.w
}

func (a *app) descLines() []string {
	s := a.cur
	if s == nil || (strings.TrimSpace(s.desc) == "" && s.notice == "") {
		return nil
	}

	limit := max(a.width()-marginCols, minDescWidth)

	var out []string

	if s.notice != "" {
		for _, part := range strings.Split(ansi.Wrap(s.notice, limit, ""), "\n") {
			out = append(out, margin+a.th.tone(prompt.ToneBad).Render(part))
		}

		out = append(out, "")
	}

	for _, line := range strings.Split(s.desc, "\n") {
		if m := keyedLine.FindStringSubmatch(line); m != nil {
			out = append(out, a.keyedLines(m, limit)...)

			continue
		}

		for _, part := range strings.Split(ansi.Wrap(line, limit, ""), "\n") {
			out = append(out, margin+a.th.text.Render(part))
		}
	}

	return append(out, "")
}

func (a *app) keyedLines(m []string, limit int) []string {
	th := &a.th
	keyW := len(m[1]) + 1 + len(m[2])

	keySt, valSt := th.dim, th.text
	if m[1] == "warning" {
		keySt, valSt = th.warn, th.warn
	}

	var out []string

	parts := strings.Split(ansi.Wrap(m[3], max(limit-keyW, minKeyedWrapWidth), ""), "\n")
	for i, part := range parts {
		if i == 0 {
			out = append(out, margin+keySt.Render(m[1]+":"+m[2])+valSt.Render(part))
		} else {
			out = append(out, margin+strings.Repeat(" ", keyW)+valSt.Render(part))
		}
	}

	return out
}

func (a *app) avail() int {
	if a.h <= 0 {
		return defaultRows
	}

	rows := a.h - (chromeRows + len(a.crumbs) + len(a.descLines()))
	if a.cur != nil && a.cur.budget != nil {
		rows--
	}

	return rows
}

func (a *app) rows() int { return max(a.avail(), minRows) }

func lowerFirst(s string) string {
	r := []rune(s)
	if len(r) > 1 && unicode.IsUpper(r[0]) && unicode.IsLower(r[1]) {
		r[0] = unicode.ToLower(r[0])
	}

	return string(r)
}

func rowStyler(th *theme, sel bool) func(lipgloss.Style) lipgloss.Style {
	return func(s lipgloss.Style) lipgloss.Style {
		if sel {
			return s.Background(th.rowBg)
		}

		return s
	}
}

func (a *app) row(
	sel bool, mark string, markSt lipgloss.Style, label, hint, tag string, tone prompt.Tone, labelW int,
) string {
	th := &a.th
	st := rowStyler(th, sel)
	inner := max(a.width()-marginCols, minRowWidth)

	var b strings.Builder

	used := writeRowLead(&b, st, th, sel, mark, markSt)

	labSt := th.text
	if sel {
		labSt = th.bold
	}

	lab := ansi.Truncate(label, labelW, "…")
	labW := ansi.StringWidth(lab)
	b.WriteString(st(labSt).Render(lab))

	used += labW

	tagW := 0
	if tag != "" {
		tagW = ansi.StringWidth(tag) + tagPad
	}

	if hint != "" {
		b.WriteString(st(th.text).Render(strings.Repeat(" ", labelW-labW)))

		used += labelW - labW
		used += writeRowHint(&b, st, th, hint, inner-used-len(hintSep)-tagW)
	}

	writeRowTail(&b, st, th, sel, tone, tag, inner, used)

	return b.String()
}

func writeRowTail(
	b *strings.Builder,
	st func(lipgloss.Style) lipgloss.Style,
	th *theme,
	sel bool,
	tone prompt.Tone,
	tag string,
	inner, used int,
) {
	if tag != "" {
		gap := max(inner-used-ansi.StringWidth(tag), minTagGap)
		b.WriteString(st(th.text).Render(strings.Repeat(" ", gap)))
		b.WriteString(st(th.tone(tone)).Render(tag))

		return
	}

	if sel && inner > used {
		b.WriteString(st(th.text).Render(strings.Repeat(" ", inner-used)))
	}
}

func writeRowLead(
	b *strings.Builder, st func(lipgloss.Style) lipgloss.Style, th *theme, sel bool, mark string, markSt lipgloss.Style,
) int {
	b.WriteString(margin)

	if sel {
		b.WriteString(st(th.accent).Render("▌"))
	} else {
		b.WriteString(" ")
	}

	b.WriteString(st(th.text).Render(" "))

	used := leadCols

	if mark != "" {
		b.WriteString(st(markSt).Render(mark))
		b.WriteString(st(th.text).Render(" "))

		used += markCols
	}

	return used
}

func writeRowHint(b *strings.Builder, st func(lipgloss.Style) lipgloss.Style, th *theme, hint string, avail int) int {
	if avail < minHintWidth {
		return 0
	}

	h := ansi.Truncate(hint, avail, "…")

	b.WriteString(st(th.text).Render(hintSep))
	b.WriteString(st(th.dim).Render(h))

	return len(hintSep) + ansi.StringWidth(h)
}

type span struct {
	start, end, hidden int
}

func window(total, off, rows int) span {
	if total <= rows || rows < 2 {
		return span{start: 0, end: total, hidden: 0}
	}

	w := rows - 1
	start := min(max(off, 0), total-w)

	return span{start: start, end: start + w, hidden: total - w}
}

func (a *app) multiHints(move, back [2]string) [][2]string {
	s := a.cur
	h := [][2]string{move, {"space", "toggle"}}

	switch {
	case a.drawerOpen():
		h = append(h, [2]string{"tab", "close"}, [2]string{"→", "peek"})
	case s.inspectable():
		h = append(h, [2]string{"a", "all"}, [2]string{"tab", "inspect"})
	default:
		h = append(h, [2]string{"a", "all"})
	}

	return append(h, [2]string{"enter", "confirm"}, back, [2]string{"q", "quit"})
}

func (a *app) hints() [][2]string {
	s := a.cur
	move := [2]string{"↑↓/jk", "move"}
	back := [2]string{"esc", "back"}

	if s.reader != nil {
		return [][2]string{{"↑↓/jk", "scroll"}, {"space/b", "page"}, {"g/G", "ends"}, {"←/esc", "back"}, {"q", "quit"}}
	}

	if s.focus {
		return [][2]string{move, {"→/enter", "open"}, {"←/esc", "back"}, {"q", "quit"}}
	}

	return a.kindHints(move, back)
}

func (a *app) kindHints(move, back [2]string) [][2]string {
	s := a.cur

	switch s.kind {
	case kindBoard:
		return a.boardHints()
	case kindPage:
		return a.pageHints()
	case kindInput:
		h := [][2]string{{"enter", "continue"}}
		if s.complete {
			h = append(h, [2]string{"tab", "complete"})
		}

		return append(h, back, [2]string{"ctrl+c", "quit"})
	case kindMulti:
		return a.multiHints(move, back)
	case kindConfirm:
		return s.confirmHints(back)
	case kindTree:
		return a.treeHints(back)
	case kindSelect:
	}

	return [][2]string{move, {"enter", "select"}, back, {"q", "quit"}}
}

func (s *screen) confirmHints(back [2]string) [][2]string {
	h := [][2]string{{"y", "yes"}, {"n", "no"}}
	if s.toggle != nil {
		h = append(h, [2]string{"space", ".gitignore"})
	}

	return append(h, [2]string{"enter", "confirm"}, back, [2]string{"q", "quit"})
}

func (a *app) footer() string {
	th := a.th
	bar := func(s lipgloss.Style) lipgloss.Style { return s.Background(th.barBg) }
	b := strings.Builder{}
	b.WriteString(bar(th.text).Render(margin))

	hints := a.hints()
	sep := footerSep(hints, a.width())

	for i, h := range hints {
		if i > 0 {
			b.WriteString(bar(th.text).Render(sep))
		}

		b.WriteString(bar(th.accent).Render(h[0]))
		b.WriteString(bar(th.text).Render(" " + h[1]))
	}

	line := ansi.Truncate(b.String(), a.width(), "")
	if gap := a.width() - ansi.StringWidth(line); gap > 0 {
		line += bar(th.text).Render(strings.Repeat(" ", gap))
	}

	return line
}

func footerSep(hints [][2]string, width int) string {
	used := len(margin) + len(crumbSep)*(len(hints)-1)
	for _, h := range hints {
		used += ansi.StringWidth(h[0]) + 1 + ansi.StringWidth(h[1])
	}

	if used > width {
		return hintSep
	}

	return crumbSep
}

func (a *app) crumbLines(w int) []string {
	th := a.th

	labW := 0
	for _, c := range a.crumbs {
		labW = max(labW, ansi.StringWidth(c.label))
	}

	var lines []string

	for _, c := range a.crumbs {
		val := ansi.Truncate(c.value, max(w-marginCols-labW-len(crumbSep), minCrumbValueWidth), "…")
		label := c.label + strings.Repeat(" ", labW-ansi.StringWidth(c.label))
		lines = append(lines, margin+th.dim.Render(label)+crumbSep+th.text.Render(val))
	}

	return lines
}

func (a *app) render() string {
	w := a.width()
	s := a.cur

	lines := a.frame()

	for i, l := range lines {
		lines[i] = ansi.Truncate(l, w, "")
	}

	if a.h <= 0 {
		if s != nil {
			lines = append(lines, "", a.footer())
		}

		return strings.Join(lines, "\n")
	}

	fitted := fitLines(lines, a.h)

	foot := ""
	if s != nil {
		foot = a.footer()
	}

	return strings.Join(append(fitted, foot), "\n")
}

func (a *app) frame() []string {
	s := a.cur

	switch {
	case s == nil:
		return a.screenLines()
	case s.kind == kindBoard:
		return a.boardLines()
	case s.kind == kindPage:
		return a.pageLines()
	case s.reader != nil && !a.splitFits():
		return a.readerLines()
	}

	return a.screenLines()
}

func (a *app) header(crumbs []string) []string {
	th := a.th
	lines := append([]string{"", a.titleLine()}, crumbs...)

	return append(lines, margin+th.rule.Render(strings.Repeat("─", max(a.width()-marginCols, 0))), "")
}

func (a *app) screenLines() []string {
	th := a.th
	lines := a.header(a.crumbLines(a.width()))

	s := a.cur
	if s == nil {
		return lines
	}

	title := []string{margin + th.dim.Render(lowerFirst(s.title)), ""}
	desc := a.descLines()

	body := a.body()
	if w := a.budgetWarning(); w != "" {
		body = append(body, w)
	}

	if s.err != "" {
		body = append(body, margin+th.bad.Render("✗ "+s.err))
	}

	over := func() int { return len(lines) + len(title) + len(desc) + len(body) - (a.h - 1) }

	if s.kind == kindConfirm && a.h > 0 && over() > 0 {
		lines = a.header(nil)
		desc = a.clipLines(desc, over())
	}

	return append(append(append(lines, title...), desc...), body...)
}

func (a *app) clipLines(desc []string, over int) []string {
	if over <= 0 || len(desc) == 0 {
		return desc
	}

	keep := max(len(desc)-over-clipExtra, 0)
	more := "… " + strconv.Itoa(len(desc)-1-keep) + " more lines, enlarge the terminal"

	return append(desc[:keep:keep], margin+a.th.warn.Render(more), "")
}

func fitLines(lines []string, h int) []string {
	limit := h - 1
	if len(lines) > limit {
		lines = lines[:limit]
	}

	for len(lines) < limit {
		lines = append(lines, "")
	}

	return lines
}

func (a *app) body() []string {
	s := a.cur
	if s.kind == kindInput {
		return a.inputBody()
	}

	if s.kind == kindTree {
		return a.treeBody()
	}

	if s.toggle != nil {
		return append(a.toggleBody(), a.optionBody()...)
	}

	if s.reader != nil {
		return a.splitBody()
	}

	if a.drawerOpen() {
		return a.drawerBody()
	}

	return a.optionBody()
}

func (a *app) toggleBody() []string {
	t := a.cur.toggle
	th := &a.th

	mark, markSt, lineSt := "○", th.dim, th.dim
	if t.On {
		mark, markSt, lineSt = "●", th.accent, th.good
	}

	out := []string{a.row(false, mark, markSt, t.Label, "", "", prompt.ToneNone, maxLabel)}
	for _, l := range t.Lines {
		out = append(out, margin+strings.Repeat(" ", leadCols+markCols)+lineSt.Render(l))
	}

	return append(out, "")
}

func (a *app) inputBody() []string {
	s := a.cur
	th := a.th

	s.input.Width = max(a.width()-marginCols-inputPad, minInputWidth)

	out := []string{margin + th.accent.Render("▌") + " " + s.input.View()}
	if s.open {
		sp := window(len(s.matches), s.moff, a.matchRows())
		for i := sp.start; i < sp.end; i++ {
			name := splitPath(strings.TrimSuffix(s.matches[i], "/")).base
			out = append(out, a.row(i == s.msel, "", th.text, name+"/", "", "", prompt.ToneNone, maxLabel))
		}

		if sp.hidden > 0 {
			out = append(out, margin+strings.Repeat(" ", leadCols)+th.dim.Render("… "+strconv.Itoa(sp.hidden)+" more"))
		}
	}

	return out
}

func (a *app) optionBody() []string {
	s := a.cur
	th := &a.th

	labelW := 0
	for _, o := range s.opts {
		labelW = max(labelW, ansi.StringWidth(o.Label))
	}

	labelW = min(labelW, maxLabel)
	sp := window(len(s.opts), s.off, a.rows())

	var out []string

	for i := sp.start; i < sp.end; i++ {
		o := s.opts[i]
		mark, markSt := multiMark(s, i, th)

		out = append(out, a.row(i == s.cursor, mark, markSt, o.Label, o.Hint, o.Tag, o.Tone, labelW))
	}

	if sp.hidden > 0 {
		out = append(out, margin+strings.Repeat(" ", leadCols)+th.dim.Render("… "+strconv.Itoa(sp.hidden)+" more"))
	}

	return out
}

func multiMark(s *screen, i int, th *theme) (string, lipgloss.Style) {
	if s.kind != kindMulti {
		return "", th.text
	}

	if s.checked[i] {
		return "●", th.accent
	}

	return "○", th.dim
}
