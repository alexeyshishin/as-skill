package tui

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

var (
	rightKey = tea.KeyMsg{Type: tea.KeyRight}
	leftKey  = tea.KeyMsg{Type: tea.KeyLeft}
)

func peekApp(t *testing.T, w, h int) *app {
	t.Helper()

	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}

		return p
	}

	var long strings.Builder

	long.WriteString("---\nname: planner\n---\n# Planner prompt\n\n")

	for i := range 60 {
		long.WriteString("- item " + strconv.Itoa(i) + "\n")
	}

	a := inspectApp(w, h)
	a.cur.opts[0].Drawer.Peeks = []prompt.Peek{
		{Group: "agent", Name: "planner", Path: write("planner.md", long.String())},
		{Group: "skill", Name: "plan", Path: write("SKILL.md", "# Plan skill\n")},
	}
	a.cur.opts[1].Drawer.Peeks = []prompt.Peek{{Group: "skill", Name: "gone", Path: filepath.Join(dir, "gone.md")}}

	return a
}

func TestPeekNeedsDrawer(t *testing.T) {
	t.Parallel()

	a := peekApp(t, 100, 30)
	press(a, typeRunes("p"))

	if a.cur.focus || a.cur.reader != nil {
		t.Fatalf("peek without drawer:\n%s", plain(a))
	}
}

func TestPeekOpensAgentAndSkill(t *testing.T) {
	t.Parallel()

	a := peekApp(t, 100, 30)
	press(a, tabKey)

	if v := plain(a); !strings.Contains(v, "alpha   → browse") || !strings.Contains(v, "→ peek") {
		t.Fatalf("drawer hint:\n%s", v)
	}

	press(a, rightKey)

	v := plain(a)
	if !a.cur.focus || !strings.Contains(v, "← alpha") || !strings.Contains(v, "▌ planner") {
		t.Fatalf("focused list:\n%s", v)
	}

	press(a, downKey, enterKey)

	if v := plain(a); !strings.Contains(v, "← alpha › skills › plan") ||
		!strings.Contains(v, "Plan skill") || len(a.reply) != 0 {
		t.Fatalf("skill reader:\n%s", v)
	}

	press(a, escKey)

	if v := plain(a); !strings.Contains(v, "▌ plan") || a.cur.reader != nil {
		t.Fatalf("back to list:\n%s", v)
	}

	press(a, leftKey)

	if a.cur.focus || !a.drawerOpen() {
		t.Fatalf("back to drawer:\n%s", plain(a))
	}

	press(a, enterKey)

	if _, ok := a.outcome(); !ok {
		t.Fatal("enter outside the panel must confirm the step")
	}
}

func TestPeekReaderSplitsWhenWide(t *testing.T) {
	t.Parallel()

	row := func(v, needle string) string {
		for _, l := range strings.Split(v, "\n") {
			if strings.Contains(l, needle) {
				return l
			}
		}

		return ""
	}

	a := peekApp(t, 100, 30)
	press(a, tabKey, rightKey, downKey, rightKey)

	if v := plain(a); strings.Count(row(v, "← alpha › skills › plan"), "│") != 2 || !strings.Contains(v, "planner") {
		t.Fatalf("three columns:\n%s", v)
	}

	press(a, tea.WindowSizeMsg{Width: 70, Height: 30})

	if v := plain(a); strings.Count(row(v, "← alpha › skills › plan"), "│") != 1 || strings.Contains(v, "beta") {
		t.Fatalf("two columns:\n%s", v)
	}

	press(a, tea.WindowSizeMsg{Width: 50, Height: 30})

	if v := plain(a); strings.Contains(v, "│") || !strings.Contains(v, "Plan skill") {
		t.Fatalf("full screen:\n%s", v)
	}
}

func TestPeekReaderScrolls(t *testing.T) {
	t.Parallel()

	a := peekApp(t, 80, 20)
	press(a, tabKey, typeRunes("p"), enterKey)

	v := plain(a)
	if !strings.Contains(v, "name: planner") || !strings.Contains(v, "item 0") || strings.Contains(v, "item 59") {
		t.Fatalf("top:\n%s", v)
	}

	if n := len(strings.Split(v, "\n")); n != 20 {
		t.Fatalf("%d lines:\n%s", n, v)
	}

	press(a, typeRunes("G"))

	if v := plain(a); !strings.Contains(v, "item 59") || strings.Contains(v, "name: planner") {
		t.Fatalf("bottom:\n%s", v)
	}

	press(a, typeRunes("g"), spaceKey)

	if a.cur.reader.off != a.readerRows() || a.cur.checked[0] {
		t.Fatalf("page down: off=%d checked=%v", a.cur.reader.off, a.cur.checked)
	}

	press(a, tea.WindowSizeMsg{Width: 40, Height: 20})

	if v := plain(a); a.cur.reader.width != 36 {
		t.Fatalf("resize width %d:\n%s", a.cur.reader.width, v)
	}
}

func TestHangingWrapKeepsIndent(t *testing.T) {
	t.Parallel()

	got := fitCode("  prose stays as it is\n~~~~yaml\n  alpha beta gamma delta\n~~~~", 14)
	want := "  prose stays as it is\n~~~~yaml\n  alpha beta\n  gamma delta\n~~~~"

	if got != want {
		t.Fatalf("got %q", got)
	}
}

func TestPeekSingleItemAndReadError(t *testing.T) {
	t.Parallel()

	a := peekApp(t, 100, 30)
	press(a, downKey, tabKey, typeRunes("p"))

	if v := plain(a); a.cur.reader != nil || !strings.Contains(v, "✗ open ") {
		t.Fatalf("missing file:\n%s", v)
	}
}
