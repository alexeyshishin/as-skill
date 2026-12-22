package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func toggleApp(t prompt.Toggle, w, h int, desc string) *app {
	s := confirmScreen("confirm", "Install?", desc)
	s.toggle = &t

	a := newApp(s)
	press(a, tea.WindowSizeMsg{Width: w, Height: h})

	return a
}

func runeKey(r rune) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}} }

func TestToggleSpaceFlipsAndEnterReportsIt(t *testing.T) {
	t.Parallel()

	a := toggleApp(prompt.Toggle{Label: "update .gitignore", Lines: []string{"+ /.claude"}, On: true}, 80, 24, "mode: symlink")

	for _, want := range []string{"● update .gitignore", "+ /.claude", "space .gitignore", "esc back"} {
		if !strings.Contains(a.View(), want) {
			t.Errorf("missing %q:\n%s", want, a.View())
		}
	}

	press(a, runeKey(' '), tea.KeyMsg{Type: tea.KeyEnter})

	if r, done := a.outcome(); !done || !r.yes || r.on {
		t.Fatalf("done=%v result=%+v", done, r)
	}
}

func TestToggleRequiredBlocksYesNotNo(t *testing.T) {
	t.Parallel()

	a := toggleApp(prompt.Toggle{Label: "l", On: true, Required: "keep it on"}, 80, 24, "")
	press(a, runeKey(' '), runeKey('y'))

	if _, done := a.outcome(); done || !strings.Contains(a.View(), "keep it on") {
		t.Fatalf("yes must be refused: done=%v\n%s", done, a.View())
	}

	press(a, runeKey('n'))

	if r, done := a.outcome(); !done || r.yes {
		t.Fatalf("no: done=%v result=%+v", done, r)
	}
}

func TestToggleBackKeepsState(t *testing.T) {
	t.Parallel()

	a := toggleApp(prompt.Toggle{Label: "l", On: true}, 80, 24, "")
	press(a, tea.KeyMsg{Type: tea.KeyBackspace})

	if r, done := a.outcome(); !done || !r.back || !r.on {
		t.Fatalf("done=%v result=%+v", done, r)
	}
}

func TestToggleLongSummaryKeepsOptionsVisible(t *testing.T) {
	t.Parallel()

	lines := []string{"+ /.as-skill", "+ /.agents", "+ /.claude", "+ /.codex", "+ /.cursor", "+ /.opencode"}
	a := toggleApp(prompt.Toggle{Label: "l", Lines: lines, On: true}, 80, 20, strings.Repeat("row\n", 30))
	v := a.View()

	for _, want := range []string{"+ /.opencode", "Yes", "No", "more lines", "enter confirm"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q:\n%s", want, v)
		}
	}
}
