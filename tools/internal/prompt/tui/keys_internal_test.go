package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func TestEscAndBackspaceGoBackOnLists(t *testing.T) {
	t.Parallel()

	for _, k := range []tea.KeyMsg{{Type: tea.KeyEsc}, {Type: tea.KeyBackspace}} {
		a := multiApp([]prompt.Option{{Value: "a", Label: "a"}}, 80, 24)
		press(a, k)

		if r, done := a.outcome(); !done || !r.back {
			t.Errorf("%s: done=%v back=%v", k, done, r.back)
		}
	}
}

func TestBackspaceEditsTextInput(t *testing.T) {
	t.Parallel()

	a := projectApp("/tmp")
	press(a, tea.KeyMsg{Type: tea.KeyBackspace})

	if _, done := a.outcome(); done || a.value() != "/tm" {
		t.Fatalf("done=%v value=%q", done, a.value())
	}
}
