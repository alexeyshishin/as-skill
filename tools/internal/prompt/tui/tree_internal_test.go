package tui

import (
	"io"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func sampleTree(preview func([]string) []prompt.PageLine, valid func([]string) error) prompt.Tree {
	return prompt.Tree{
		Nodes: []prompt.TreeNode{
			{Value: "code", Label: "code", Tag: "domain"},
			{Value: "hook:code/a.sh", Label: "a.sh", Parent: "code"},
			{Value: "hook:code/lib.sh", Label: "lib.sh", Parent: "code", Fixed: true, Tag: "with domain"},
			{Value: "git", Label: "git", Tag: "domain"},
		},
		Preview:  preview,
		Validate: valid,
	}
}

func treeApp(t prompt.Tree) *app {
	return newApp(newTreeScreen("remove", "Remove", t))
}

func TestTreeUncheckingDomainCoversChildren(t *testing.T) {
	t.Parallel()

	a := treeApp(sampleTree(nil, nil))
	press(a, spaceKey, enterKey)

	r, ok := a.outcome()
	if !ok || !reflect.DeepEqual(r.values, []string{"code"}) {
		t.Fatalf("got %+v ok=%v, want only the domain", r, ok)
	}
}

func TestTreeHookToggleAndFixedRow(t *testing.T) {
	t.Parallel()

	a := treeApp(sampleTree(nil, nil))
	press(a, downKey, spaceKey, downKey, spaceKey, enterKey)

	r, _ := a.outcome()
	if !reflect.DeepEqual(r.values, []string{"hook:code/a.sh"}) {
		t.Fatalf("got %v, want only the hook (fixed row must not toggle)", r.values)
	}
}

func TestTreeChildLockedWhileDomainUnchecked(t *testing.T) {
	t.Parallel()

	a := treeApp(sampleTree(nil, nil))
	press(a, spaceKey, downKey, spaceKey)

	if a.cur.tree.checked[1] {
		t.Fatal("child toggled back on while its domain is unchecked")
	}

	press(a, upKey, spaceKey)

	if !a.cur.tree.checked[1] || !a.cur.tree.checked[2] {
		t.Fatalf("rechecking the domain must restore children: %v", a.cur.tree.checked)
	}
}

func TestTreePreviewRunsOnEveryToggle(t *testing.T) {
	t.Parallel()

	var calls [][]string

	preview := func(u []string) []prompt.PageLine {
		calls = append(calls, append([]string(nil), u...))

		return []prompt.PageLine{{Text: "would remove " + strings.Join(u, ",")}}
	}

	a := treeApp(sampleTree(preview, nil))
	press(a, spaceKey, spaceKey)

	want := [][]string{nil, {"code"}, nil}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %v, want %v", calls, want)
	}
}

func TestTreeValidateBlocksEnter(t *testing.T) {
	t.Parallel()

	valid := func(u []string) error {
		if len(u) == 0 {
			return errString("uncheck at least one item")
		}

		return nil
	}

	a := treeApp(sampleTree(nil, valid))
	press(a, enterKey)

	if _, ok := a.outcome(); ok {
		t.Fatal("enter with nothing unchecked finished the screen")
	}

	if a.cur.err != "uncheck at least one item" {
		t.Fatalf("err = %q", a.cur.err)
	}

	press(a, downKey, downKey, downKey, spaceKey, enterKey)

	if r, ok := a.outcome(); !ok || !reflect.DeepEqual(r.values, []string{"git"}) {
		t.Fatalf("got %+v ok=%v", r, ok)
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func TestTreeEscBacksAndQAborts(t *testing.T) {
	t.Parallel()

	a := treeApp(sampleTree(nil, nil))
	press(a, escKey)

	if r, ok := a.outcome(); !ok || !r.back {
		t.Fatalf("esc: %+v ok=%v", r, ok)
	}

	b := treeApp(sampleTree(nil, nil))
	press(b, typeRunes("q"))

	if r, ok := b.outcome(); !ok || !r.abort {
		t.Fatalf("q: %+v ok=%v", r, ok)
	}
}

func TestTreeLayoutSplitsWhenWide(t *testing.T) {
	t.Parallel()

	preview := func([]string) []prompt.PageLine { return []prompt.PageLine{{Text: "PREVIEWLINE"}} }

	wide := treeApp(sampleTree(preview, nil))
	wide.w, wide.h = 140, 40
	wide.fit()

	narrow := treeApp(sampleTree(preview, nil))
	narrow.w, narrow.h = 60, 40
	narrow.fit()

	sideBySide := func(a *app) bool {
		for _, l := range strings.Split(a.render(), "\n") {
			if strings.Contains(l, "PREVIEWLINE") && strings.Contains(l, "code") {
				return true
			}
		}

		return false
	}

	if !sideBySide(wide) {
		t.Fatalf("wide layout did not put the preview beside the list:\n%s", wide.render())
	}

	if sideBySide(narrow) || !strings.Contains(narrow.render(), "PREVIEWLINE") {
		t.Fatalf("narrow layout must stack the preview below:\n%s", narrow.render())
	}
}

func TestTreeHintsAndSelectionFollowCursor(t *testing.T) {
	t.Parallel()

	a := treeApp(sampleTree(nil, nil))
	a.w, a.h = 80, 30

	hints := a.hints()
	if len(hints) == 0 || hints[1][0] != "space" {
		t.Fatalf("hints = %v", hints)
	}

	press(a, downKey, downKey)

	if a.cur.cursor != 2 {
		t.Fatalf("cursor = %d", a.cur.cursor)
	}
}

func TestTreePrompterReturnsUncheckedSet(t *testing.T) {
	t.Parallel()

	p, _ := headless(t, " \r")

	got, err := p.Tree("remove", "Remove", sampleTree(nil, nil))
	if err != nil || !reflect.DeepEqual(got, []string{"code"}) {
		t.Fatalf("got %v err=%v", got, err)
	}
}

func TestPageAskDropsKeysTypedBeforeIt(t *testing.T) {
	t.Parallel()

	a := &app{th: newTheme(lipgloss.NewRenderer(io.Discard)), reply: make(chan result, 1)}
	a.pending = append(a.pending, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})

	pg := &screen{kind: kindPage, id: "confirm", page: &page{Page: prompt.Page{Title: "t", Ask: "Remove?"}}}
	a.Update(showMsg{s: pg, reply: a.reply})

	if _, ok := a.outcome(); ok {
		t.Fatal("a key typed before the confirm page answered it")
	}

	press(a, typeRunes("y"))

	if r, ok := a.outcome(); !ok || !r.yes {
		t.Fatalf("y after the page appeared: %+v ok=%v", r, ok)
	}
}

func TestTreeStackedListSizedToContent(t *testing.T) {
	t.Parallel()

	var nodes []prompt.TreeNode

	for _, n := range []string{"alpha", "beta", "gamma", "delta", "epsilon", "zeta", "eta", "theta", "iota", "kappa"} {
		nodes = append(nodes, prompt.TreeNode{Value: n, Label: n})
	}

	preview := func([]string) []prompt.PageLine {
		return []prompt.PageLine{{Text: "line one"}, {Text: "line two"}, {Text: "line three"}}
	}

	a := treeApp(prompt.Tree{Nodes: nodes, Preview: preview})
	press(a, tea.WindowSizeMsg{Width: 80, Height: 24})

	v := plain(a)
	if !strings.Contains(v, "kappa") || strings.Contains(v, "more") || !strings.Contains(v, "line three") {
		t.Fatalf("list cut while room is free:\n%s", v)
	}
}
