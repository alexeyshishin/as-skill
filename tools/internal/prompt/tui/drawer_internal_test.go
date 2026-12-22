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

func TestDrawerAutoOpensAndTabHoldsClose(t *testing.T) {
	t.Parallel()

	a := inspectApp(100, 30)
	if v := plain(a); !strings.Contains(v, "│ about alpha") || strings.Contains(v, "first") || !strings.Contains(v, "tab close") {
		t.Fatalf("auto open:\n%s", v)
	}

	press(a, downKey)

	if v := plain(a); !strings.Contains(v, "about beta") {
		t.Fatalf("cursor moved:\n%s", v)
	}

	press(a, tabKey, upKey, downKey)

	if v := plain(a); strings.Contains(v, "about") || !strings.Contains(v, "tab inspect") {
		t.Fatalf("closed must hold:\n%s", v)
	}

	press(a, tea.WindowSizeMsg{Width: 120, Height: 30})

	if v := plain(a); strings.Contains(v, "about") {
		t.Fatalf("closed must hold after resize:\n%s", v)
	}

	press(a, tabKey)

	if v := plain(a); !strings.Contains(v, "about beta") {
		t.Fatalf("reopen:\n%s", v)
	}
}

func TestDrawerKeysUnchangedWhenAutoOpen(t *testing.T) {
	t.Parallel()

	a := inspectApp(100, 30)
	press(a, spaceKey)

	if !a.cur.checked[0] || len(a.reply) != 0 {
		t.Fatalf("space must toggle only: %v", a.cur.checked)
	}

	press(a, escKey)

	if r, ok := a.outcome(); !ok || !r.back {
		t.Fatalf("one esc must go back, got %+v", r)
	}
}

func TestDrawerClosedChoiceSurvivesRevisit(t *testing.T) {
	t.Parallel()

	a := inspectApp(100, 30)
	press(a, tabKey)

	a.cur = &screen{kind: kindMulti, id: "domains", opts: a.cur.opts, checked: make([]bool, 2), msel: -1}
	a.fit()

	if a.drawerOpen() {
		t.Fatal("closed choice lost on revisit")
	}
}

func TestDrawerNarrowStaysManual(t *testing.T) {
	t.Parallel()

	a := inspectApp(36, 30)
	if v := plain(a); strings.Contains(v, "about alpha") {
		t.Fatalf("narrow must not auto-open:\n%s", v)
	}

	press(a, tabKey)

	v := plain(a)
	if !strings.Contains(v, "about alpha") || strings.Contains(v, "│") || strings.Contains(v, "beta") {
		t.Fatalf("narrow manual:\n%s", v)
	}

	press(a, escKey)

	if v := plain(a); strings.Contains(v, "about alpha") || len(a.reply) != 0 {
		t.Fatalf("esc closes manual narrow drawer:\n%s", v)
	}
}

func TestDrawerFollowsResize(t *testing.T) {
	t.Parallel()

	a := inspectApp(100, 30)
	press(a, tea.WindowSizeMsg{Width: 36, Height: 30})

	if a.drawerOpen() {
		t.Fatal("must close when it no longer fits")
	}

	press(a, tea.WindowSizeMsg{Width: 100, Height: 30})

	if !a.drawerOpen() {
		t.Fatal("must reopen when it fits again")
	}
}

func TestDrawerClipsToHeight(t *testing.T) {
	t.Parallel()

	a := inspectApp(100, 13)
	a.cur.opts[0].Drawer.Details = []prompt.Detail{{Text: strings.Repeat("line\n", 20)}}

	v := plain(a)
	if !strings.Contains(v, "more lines, enlarge the terminal") || len(strings.Split(v, "\n")) != 13 {
		t.Fatalf("clipped:\n%s", v)
	}
}
