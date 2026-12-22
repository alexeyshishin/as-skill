package tui

import (
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"

	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

const (
	margin      = "  "
	defaultRows = 12
	maxLabel    = 32
)

var keyedLine = regexp.MustCompile(`^([a-z]{3,10}):(\s+)(.*)$`)

func (a *app) width() int {
	if a.w <= 0 {
		return 80
	}
	return a.w
}

func (a *app) descLines() []string {
	s := a.cur
	if s == nil || strings.TrimSpace(s.desc) == "" {
		return nil
	}
	th := a.th
	limit := max(a.width()-2*len(margin), 20)
	var out []string
	for _, line := range strings.Split(s.desc, "\n") {
		if m := keyedLine.FindStringSubmatch(line); m != nil {
			keyW := len(m[1]) + 1 + len(m[2])
			keySt, valSt := th.dim, th.text
			if m[1] == "warning" {
				keySt, valSt = th.warn, th.warn
			}
			parts := strings.Split(ansi.Wrap(m[3], max(limit-keyW, 10), ""), "\n")
			for i, part := range parts {
				if i == 0 {
					out = append(out, margin+keySt.Render(m[1]+":"+m[2])+valSt.Render(part))
				} else {
					out = append(out, margin+strings.Repeat(" ", keyW)+valSt.Render(part))
				}
			}
			continue
		}
		for _, part := range strings.Split(ansi.Wrap(line, limit, ""), "\n") {
			out = append(out, margin+th.text.Render(part))
		}
	}
	return append(out, "")
}

func (a *app) avail() int {
	if a.h <= 0 {
		return defaultRows
	}
	return a.h - (4 + len(a.crumbs) + 2 + len(a.descLines()) + 1 + 2)
}

func (a *app) rows() int { return max(a.avail(), 3) }

func lowerFirst(s string) string {
	r := []rune(s)
	if len(r) > 1 && unicode.IsUpper(r[0]) && unicode.IsLower(r[1]) {
		r[0] = unicode.ToLower(r[0])
	}
	return string(r)
}

func (a *app) row(sel bool, mark string, markSt lipgloss.Style, label, hint, tag string, tone prompt.Tone, labelW int) string {
	th := a.th
	st := func(s lipgloss.Style) lipgloss.Style {
		if sel {
			return s.Background(th.rowBg)
		}
		return s
	}
	inner := max(a.width()-2*len(margin), 10)
	var b strings.Builder
	b.WriteString(margin)
	if sel {
		b.WriteString(st(th.accent).Render("▌"))
	} else {
		b.WriteString(" ")
	}
	b.WriteString(st(th.text).Render(" "))
	used := 2
	if mark != "" {
		b.WriteString(st(markSt).Render(mark))
		b.WriteString(st(th.text).Render(" "))
		used += 2
	}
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
		tagW = ansi.StringWidth(tag) + 2
	}
	if hint != "" {
		b.WriteString(st(th.text).Render(strings.Repeat(" ", labelW-labW)))
		used += labelW - labW
		if avail := inner - used - 2 - tagW; avail >= 4 {
			h := ansi.Truncate(hint, avail, "…")
			b.WriteString(st(th.text).Render("  "))
			b.WriteString(st(th.dim).Render(h))
			used += 2 + ansi.StringWidth(h)
		}
	}
	if tag != "" {
		gap := max(inner-used-ansi.StringWidth(tag), 2)
		b.WriteString(st(th.text).Render(strings.Repeat(" ", gap)))
		b.WriteString(st(th.tone(tone)).Render(tag))
	} else if sel && inner > used {
		b.WriteString(st(th.text).Render(strings.Repeat(" ", inner-used)))
	}
	return b.String()
}

func window(total, off, rows int) (start, end, hidden int) {
	if total <= rows || rows < 2 {
		return 0, total, 0
	}
	w := rows - 1
	start = min(max(off, 0), total-w)
	return start, start + w, total - w
}

func (a *app) hints() [][2]string {
	s := a.cur
	move := [2]string{"↑↓", "move"}
	back := [2]string{"shift+tab", "back"}
	switch s.kind {
	case kindInput:
		h := [][2]string{{"enter", "continue"}}
		if s.complete {
			h = append(h, [2]string{"tab", "complete"})
		}
		return append(h, back, [2]string{"ctrl+c", "quit"})
	case kindMulti:
		return [][2]string{move, {"space", "toggle"}, {"a", "all"}, {"enter", "confirm"}, back, {"q", "quit"}}
	case kindConfirm:
		return [][2]string{{"y", "yes"}, {"n", "no"}, {"enter", "confirm"}, back, {"q", "quit"}}
	}
	return [][2]string{move, {"enter", "select"}, back, {"q", "quit"}}
}

func (a *app) footer() string {
	th := a.th
	bar := func(s lipgloss.Style) lipgloss.Style { return s.Background(th.barBg) }
	b := strings.Builder{}
	b.WriteString(bar(th.text).Render(margin))
	for i, h := range a.hints() {
		if i > 0 {
			b.WriteString(bar(th.text).Render("   "))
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

func (a *app) render() string {
	th := a.th
	w := a.width()
	lines := []string{"", margin + th.bold.Render("as-skill")}
	labW := 0
	for _, c := range a.crumbs {
		labW = max(labW, ansi.StringWidth(c.label))
	}
	for _, c := range a.crumbs {
		val := ansi.Truncate(c.value, max(w-2*len(margin)-labW-3, 4), "…")
		lines = append(lines, margin+th.dim.Render(c.label+strings.Repeat(" ", labW-ansi.StringWidth(c.label)))+"   "+th.text.Render(val))
	}
	lines = append(lines, margin+th.rule.Render(strings.Repeat("─", max(w-2*len(margin), 0))), "")
	s := a.cur
	if s != nil {
		lines = append(lines, margin+th.dim.Render(lowerFirst(s.title)), "")
		lines = append(lines, a.descLines()...)
		lines = append(lines, a.body()...)
		if s.err != "" {
			lines = append(lines, margin+th.bad.Render("✗ "+s.err))
		}
	}
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, w, "")
	}
	if a.h <= 0 {
		if s != nil {
			lines = append(lines, "", a.footer())
		}
		return strings.Join(lines, "\n")
	}
	limit := a.h - 1
	if len(lines) > limit {
		lines = lines[:limit]
	}
	for len(lines) < limit {
		lines = append(lines, "")
	}
	foot := ""
	if s != nil {
		foot = a.footer()
	}
	return strings.Join(append(lines, foot), "\n")
}

func (a *app) body() []string {
	s := a.cur
	th := a.th
	if s.kind == kindInput {
		s.input.Width = max(a.width()-2*len(margin)-4, 8)
		out := []string{margin + th.accent.Render("▌") + " " + s.input.View()}
		if s.open {
			start, end, hidden := window(len(s.matches), s.moff, a.matchRows())
			for i := start; i < end; i++ {
				_, name := splitPath(strings.TrimSuffix(s.matches[i], "/"))
				out = append(out, a.row(i == s.msel, "", th.text, name+"/", "", "", prompt.ToneNone, maxLabel))
			}
			if hidden > 0 {
				out = append(out, margin+"  "+th.dim.Render("… "+strconv.Itoa(hidden)+" more"))
			}
		}
		return out
	}
	labelW := 0
	for _, o := range s.opts {
		labelW = max(labelW, ansi.StringWidth(o.Label))
	}
	labelW = min(labelW, maxLabel)
	start, end, hidden := window(len(s.opts), s.off, a.rows())
	var out []string
	for i := start; i < end; i++ {
		o := s.opts[i]
		mark, markSt := "", th.text
		if s.kind == kindMulti {
			mark, markSt = "○", th.dim
			if s.checked[i] {
				mark, markSt = "●", th.accent
			}
		}
		out = append(out, a.row(i == s.cursor, mark, markSt, o.Label, o.Hint, o.Tag, o.Tone, labelW))
	}
	if hidden > 0 {
		out = append(out, margin+"  "+th.dim.Render("… "+strconv.Itoa(hidden)+" more"))
	}
	return out
}
