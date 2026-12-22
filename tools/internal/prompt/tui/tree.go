package tui

import (
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

const (
	treeWide     = 100
	treeIndent   = "  "
	treeMinRows  = 3
	treeSplitDiv = 2
	treeStackGap = 1
	treeMoreRows = 1
)

type treeState struct {
	nodes   []prompt.TreeNode
	checked []bool
	preview func([]string) []prompt.PageLine
	valid   func([]string) error
	lines   []prompt.PageLine

	toggleLabel string
}

func newTreeScreen(id, title string, t prompt.Tree) *screen {
	st := &treeState{nodes: t.Nodes, checked: make([]bool, len(t.Nodes)), preview: t.Preview, valid: t.Validate}
	for i, n := range t.Nodes {
		st.checked[i] = !slices.Contains(t.Unchecked, n.Value)
	}

	for i, n := range t.Nodes {
		if p := st.index(n.Parent); n.Parent != "" && p >= 0 && !st.checked[p] {
			st.checked[i] = false
		}
	}

	st.toggleLabel = t.Toggle
	if st.toggleLabel == "" {
		st.toggleLabel = "toggle"
	}

	st.refresh()

	return &screen{kind: kindTree, id: id, title: title, tree: st}
}

func (t *treeState) refresh() {
	if t.preview != nil {
		t.lines = t.preview(t.unchecked())
	}
}

func (t *treeState) index(value string) int {
	for i, n := range t.nodes {
		if n.Value == value {
			return i
		}
	}

	return -1
}

func (t *treeState) unchecked() []string {
	var out []string

	for i, n := range t.nodes {
		if t.checked[i] {
			continue
		}

		if p := t.index(n.Parent); n.Parent != "" && p >= 0 && !t.checked[p] {
			continue
		}

		out = append(out, n.Value)
	}

	return out
}

func (t *treeState) toggle(i int) {
	n := t.nodes[i]
	if n.Fixed {
		return
	}

	if p := t.index(n.Parent); n.Parent != "" && p >= 0 && !t.checked[p] {
		return
	}

	t.checked[i] = !t.checked[i]

	for j, c := range t.nodes {
		if c.Parent == n.Value {
			t.checked[j] = t.checked[i]
		}
	}

	t.refresh()
}

func (a *app) treeListRows() int {
	if a.treeSplit() {
		return a.rows()
	}

	if a.cur == nil || a.cur.tree == nil {
		return treeMinRows
	}

	preview := len(a.cur.tree.lines) + treeStackGap

	return min(len(a.cur.tree.nodes), max(a.avail()-preview, a.avail()/treeSplitDiv, treeMinRows))
}

func (a *app) treeSplit() bool {
	return a.width() >= treeWide
}

func (a *app) keyTree(k tea.KeyMsg) {
	s := a.cur
	n := len(s.tree.nodes)

	switch k.String() {
	case "up", "k":
		s.cursor = wrapSel(s.cursor, -1, n)
	case "down", "j":
		s.cursor = wrapSel(s.cursor, 1, n)
	case " ", "x":
		if n > 0 {
			s.tree.toggle(s.cursor)
		}
	case "backspace":
		a.back()
	case "q":
		a.finish(result{abort: true})
	case "enter":
		a.submitTree()
	}

	s.off = scrollOff(s.off, s.cursor, n, a.treeListRows())
}

func (a *app) submitTree() {
	s := a.cur
	got := s.tree.unchecked()

	if s.tree.valid != nil {
		if err := s.tree.valid(got); err != nil {
			s.err = err.Error()

			return
		}
	}

	a.finish(result{values: got})
}

func (a *app) treeRow(narrow *app, i int, sel, hints bool) string {
	s := a.cur
	n := s.tree.nodes[i]
	th := &narrow.th

	mark, markSt := "○", th.dim
	if s.tree.checked[i] {
		mark, markSt = "●", th.accent
	}

	label := n.Label
	if n.Parent != "" {
		label = treeIndent + label
	}

	hint := ""
	if hints {
		hint = n.Hint
	}

	return narrow.row(sel, mark, markSt, label, hint, n.Tag, n.Tone, maxLabel)
}

func (a *app) treeLines(narrow *app, rows int, hints bool) []string {
	s := a.cur
	sp := window(len(s.tree.nodes), s.off, rows)

	var out []string

	for i := sp.start; i < sp.end; i++ {
		out = append(out, a.treeRow(narrow, i, i == s.cursor, hints))
	}

	if sp.hidden > 0 {
		out = append(out, margin+strings.Repeat(" ", leadCols)+a.th.dim.Render("… "+strconv.Itoa(sp.hidden)+" more"))
	}

	return out
}

func (a *app) treeLeftWidth() int {
	labelW, tagW := 0, 0

	for _, n := range a.cur.tree.nodes {
		w := ansi.StringWidth(n.Label)
		if n.Parent != "" {
			w += len(treeIndent)
		}

		labelW = max(labelW, w)

		if n.Tag != "" {
			tagW = max(tagW, ansi.StringWidth(n.Tag)+tagPad)
		}
	}

	return leadCols + markCols + min(labelW, maxLabel) + tagW
}

func (a *app) treePreview(width, rows int) []string {
	th := &a.th
	lines := a.cur.tree.lines

	var out []string

	for _, l := range lines {
		st := th.text
		if l.Tone != prompt.ToneNone {
			st = th.tone(l.Tone)
		}

		out = append(out, st.Render(ansi.Truncate(l.Text, width, "…")))
	}

	if len(out) > rows {
		more := "… " + strconv.Itoa(len(out)-rows+treeMoreRows) + " more lines, enlarge the terminal"
		out = append(out[:rows-treeMoreRows], th.dim.Render(ansi.Truncate(more, width, "…")))
	}

	return out
}

func (a *app) treeBody() []string {
	if a.treeSplit() {
		leftW := a.treeLeftWidth()
		panelW := a.width() - marginCols - leftW - gutterCols

		if panelW >= minPanelWidth {
			narrow := *a
			narrow.w = leftW + marginCols
			left := a.treeLines(&narrow, a.treeListRows(), false)

			return joinColumns(column{lines: left, width: leftW + len(margin)}, column{
				lines: a.treePreview(panelW, a.rows()), edge: a.th.rule,
			})
		}
	}

	out := a.treeLines(a, a.treeListRows(), true)
	out = append(out, "")

	room := max(a.avail()-a.treeListRows()-treeStackGap, treeMinRows)
	for _, l := range a.treePreview(max(a.width()-marginCols, minRowWidth), room) {
		out = append(out, margin+l)
	}

	return out
}

func (a *app) treeHints(back [2]string) [][2]string {
	return [][2]string{
		{"↑↓/jk", "move"}, {"space", a.cur.tree.toggleLabel}, {"enter", "apply"}, back, {"q", "quit"},
	}
}
