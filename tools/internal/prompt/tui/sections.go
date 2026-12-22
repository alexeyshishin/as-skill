package tui

import (
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

const (
	sectionIndent = 2
	cellGap       = 2
	maxGridCols   = 3
	maxTextWidth  = 72
	envLabel      = "env  "
	minSectionRow = 1
)

type grid struct {
	cells []string
	cols  int
	rows  int
}

type cellText struct {
	name, note string
}

func stripName(name, strip string) string {
	if strip != "" && strings.HasPrefix(name, strip+"-") {
		return strings.TrimPrefix(name, strip+"-")
	}

	return name
}

func (a *app) newGrid(sec prompt.Section, width int) grid {
	items := make([]cellText, len(sec.Items))
	nameW, noted := 0, false

	for i, e := range sec.Items {
		items[i] = cellText{stripName(e.Name, sec.Strip), e.Note}
		nameW = max(nameW, ansi.StringWidth(items[i].name))
		noted = noted || e.Note != ""
	}

	sort.SliceStable(items, func(x, y int) bool { return items[x].name < items[y].name })

	room := max(width-sectionIndent, 1)
	cells := make([]string, len(items))
	widest := 0

	for i, c := range items {
		text := c.name
		if c.note != "" {
			text = c.name + strings.Repeat(" ", nameW-ansi.StringWidth(c.name)+1) + a.th.dim.Render(c.note)
		}

		cells[i] = ansi.Truncate(text, room, "…")
		widest = max(widest, ansi.StringWidth(cells[i]))
	}

	cols := min(maxGridCols, max((room+cellGap)/(widest+cellGap), 1))
	if noted {
		cols = 1
	}

	cols = min(cols, max(len(cells), 1))

	return grid{cells: cells, cols: cols, rows: (len(cells) + cols - 1) / cols}
}

func (g grid) lines(rows int) []string {
	rows = min(rows, g.rows)
	colW := make([]int, g.cols)

	for i, c := range g.cells[:min(len(g.cells), rows*g.cols)] {
		colW[i/rows] = max(colW[i/rows], ansi.StringWidth(c))
	}

	out := make([]string, rows)

	for r := range out {
		var b strings.Builder

		b.WriteString(strings.Repeat(" ", sectionIndent))

		for c := range g.cols {
			i := c*rows + r
			if i >= len(g.cells) || c*rows >= len(g.cells) {
				break
			}

			cell := g.cells[i]
			b.WriteString(cell)

			if next := (c+1)*rows + r; c+1 < g.cols && next < len(g.cells) {
				b.WriteString(strings.Repeat(" ", colW[c]-ansi.StringWidth(cell)+cellGap))
			}
		}

		out[r] = strings.TrimRight(b.String(), " ")
	}

	return out
}

func (a *app) sectionHeader(sec prompt.Section, width, hidden int) string {
	th := &a.th
	count := strconv.Itoa(len(sec.Items))
	used := ansi.StringWidth(sec.Title) + 1 + len(count) + 1
	tail := ""

	if hidden > 0 {
		more := "+" + strconv.Itoa(hidden) + " more"
		tail = " " + th.dim.Render(more)
		used += 1 + len(more)
	}

	return th.accent.Bold(true).Render(sec.Title) + " " + th.dim.Render(count) + " " +
		th.dim.Render(strings.Repeat("─", max(width-used, 1))) + tail
}

func allocateRows(needs []int, budget int) []int {
	alloc := append([]int(nil), needs...)

	for sum(alloc) > budget {
		at := -1

		for i, v := range alloc {
			if v > min(needs[i], minSectionRow) && (at < 0 || v > alloc[at]) {
				at = i
			}
		}

		if at < 0 {
			break
		}

		alloc[at]--
	}

	return alloc
}

func sum(v []int) int {
	total := 0
	for _, n := range v {
		total += n
	}

	return total
}

func (a *app) sectionLines(secs []prompt.Section, width, room int, gap bool) ([]string, bool) {
	grids := make([]grid, len(secs))
	needs := make([]int, len(secs))

	for i, sec := range secs {
		grids[i] = a.newGrid(sec, width)
		needs[i] = grids[i].rows
	}

	fixed := len(secs)
	if gap {
		fixed *= 2
	}

	alloc := allocateRows(needs, room-fixed)

	var out []string

	cut := false

	for i, sec := range secs {
		g := grids[i]
		hidden := 0

		if alloc[i] < g.rows {
			g.cells = g.cells[:min(alloc[i]*g.cols, len(g.cells))]
			hidden = len(sec.Items) - len(g.cells)
			cut = true
		}

		if gap {
			out = append(out, "")
		}

		out = append(out, a.sectionHeader(sec, width, hidden))
		out = append(out, g.lines(min(alloc[i], g.rows))...)
	}

	return out, cut
}

func (a *app) metaLines(d *prompt.Drawer, width int, gap bool) []string {
	th := &a.th

	var out []string

	if d.Meta != "" {
		if gap {
			out = append(out, "")
		}

		out = append(out, th.dim.Render(ansi.Truncate(d.Meta, width, "…")))
	}

	for i, e := range d.Env {
		label := strings.Repeat(" ", len(envLabel))
		if i == 0 {
			label = th.dim.Render(envLabel)
		}

		st := th.text
		if e.Tone != prompt.ToneNone {
			st = th.tone(e.Tone)
		}

		out = append(out, label+st.Render(ansi.Truncate(e.Text, max(width-len(envLabel), 1), "…")))
	}

	return out
}
