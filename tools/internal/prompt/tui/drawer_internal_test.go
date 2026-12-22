package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func inspectApp(w, h int) *app {
	opts := []prompt.Option{
		{Value: "alpha", Label: "alpha", Hint: "first", Weight: 9000, Drawer: &prompt.Drawer{Details: []prompt.Detail{{Text: "about alpha"}}}},
		{Value: "beta", Label: "beta", Weight: 6000, Drawer: &prompt.Drawer{Details: []prompt.Detail{{Title: "env", Text: "about beta"}}}},
	}
	s := &screen{
		kind: kindMulti, id: "domains", title: "Domains", opts: opts, checked: make([]bool, len(opts)),
		budget: &prompt.Budget{Base: 500, Limit: 14000}, msel: -1,
	}
	a := newApp(s)
	press(a, tea.WindowSizeMsg{Width: w, Height: h})

	return a
}

func plain(a *app) string { return ansi.Strip(a.View()) }

var spaceKey = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}

func TestBudgetFollowsCheckboxes(t *testing.T) {
	t.Parallel()

	a := inspectApp(100, 30)
	if v := plain(a); !strings.Contains(v, "~500 tokens at start") || strings.Contains(v, "⚠") {
		t.Fatalf("empty selection:\n%s", v)
	}

	press(a, spaceKey)

	if v := plain(a); !strings.Contains(v, "~9.5k tokens at start") || strings.Contains(v, "⚠") {
		t.Fatalf("one domain:\n%s", v)
	}

	press(a, downKey, spaceKey)

	if v := plain(a); !strings.Contains(v, "⚠ ~15.5k tokens at session start") {
		t.Fatalf("over limit:\n%s", v)
	}
}

func TestDrawerTogglesAndFollowsCursor(t *testing.T) {
	t.Parallel()

	a := inspectApp(100, 30)
	if v := plain(a); strings.Contains(v, "about alpha") || !strings.Contains(v, "tab inspect") {
		t.Fatalf("closed:\n%s", v)
	}

	press(a, tabKey)

	if v := plain(a); !strings.Contains(v, "│ about alpha") || strings.Contains(v, "first") {
		t.Fatalf("open:\n%s", v)
	}

	press(a, downKey)

	if v := plain(a); !strings.Contains(v, "about beta") {
		t.Fatalf("cursor moved:\n%s", v)
	}

	press(a, escKey)

	if v := plain(a); strings.Contains(v, "about beta") || len(a.reply) != 0 {
		t.Fatalf("esc must close the drawer only:\n%s", v)
	}

	press(a, escKey)

	if r, ok := a.outcome(); !ok || !r.back {
		t.Fatalf("second esc result %+v", r)
	}
}

func TestDrawerReplacesListOnNarrowTerminal(t *testing.T) {
	t.Parallel()

	a := inspectApp(36, 30)
	press(a, tabKey)

	v := plain(a)
	if !strings.Contains(v, "about alpha") || strings.Contains(v, "│") || strings.Contains(v, "beta") {
		t.Fatalf("narrow:\n%s", v)
	}
}

func TestDrawerClipsToHeight(t *testing.T) {
	t.Parallel()

	a := inspectApp(100, 13)
	a.cur.opts[0].Drawer.Details = []prompt.Detail{{Text: strings.Repeat("line\n", 20)}}
	press(a, tabKey)

	v := plain(a)
	if !strings.Contains(v, "more lines, enlarge the terminal") || len(strings.Split(v, "\n")) != 13 {
		t.Fatalf("clipped:\n%s", v)
	}
}
