package tui

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

var (
	tabKey   = tea.KeyMsg{Type: tea.KeyTab}
	downKey  = tea.KeyMsg{Type: tea.KeyDown}
	upKey    = tea.KeyMsg{Type: tea.KeyUp}
	enterKey = tea.KeyMsg{Type: tea.KeyEnter}
	escKey   = tea.KeyMsg{Type: tea.KeyEsc}
)

func typeRunes(s string) tea.Msg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)} }

func newApp(s *screen) *app {
	a := &app{th: newTheme(lipgloss.NewRenderer(io.Discard)), cur: s, reply: make(chan result, 1)}
	a.fit()

	return a
}

func projectApp(def string) *app {
	return newApp(&screen{kind: kindInput, id: "project", title: "Project directory", complete: true, msel: -1, input: newInput(def)})
}

func press(a *app, msgs ...tea.Msg) {
	for _, m := range msgs {
		a.Update(m)
	}
}

func (a *app) value() string { return a.cur.input.Value() }

func (a *app) outcome() (result, bool) {
	select {
	case r := <-a.reply:
		return r, true
	default:
		return result{}, false
	}
}

func completionTree(t *testing.T, names ...string) string {
	t.Helper()

	tmp := t.TempDir()
	for _, n := range names {
		if err := os.MkdirAll(filepath.Join(tmp, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	return tmp
}

func manyDirs(n int) []string {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("d%02d", i)
	}

	return names
}

func TestNoListBeforeTab(t *testing.T) {
	t.Parallel()
	tmp := completionTree(t, "alpha1", "alpha2")
	a := projectApp(tmp + "/al")
	press(a, typeRunes("p"), typeRunes("h"))

	if a.cur.open || strings.Contains(a.View(), "alpha1/") {
		t.Fatalf("list while typing:\n%s", a.View())
	}
}

func TestTabSingleSubstringReplaces(t *testing.T) {
	t.Parallel()
	tmp := completionTree(t, "github", "gitlab", "digit", "docs")
	a := projectApp(tmp + "/hub")
	press(a, tea.WindowSizeMsg{Width: 400, Height: 50}, tabKey)

	if a.value() != tmp+"/github/" {
		t.Fatalf("value %q", a.value())
	}

	if a.cur.open || strings.Contains(a.View(), "gitlab/") {
		t.Fatalf("list shown:\n%s", a.View())
	}

	if _, done := a.outcome(); done {
		t.Fatal("tab must not finish the prompt")
	}

	if !strings.Contains(a.View(), tmp+"/github/") {
		t.Fatalf("input not rendered:\n%s", a.View())
	}
}

func TestTabCursorAtEndAfterReplacement(t *testing.T) {
	t.Parallel()
	tmp := completionTree(t, "github")
	a := projectApp(tmp + "/ithu")
	press(a, tabKey, typeRunes("x"))

	if a.value() != tmp+"/github/x" {
		t.Fatalf("got %q", a.value())
	}
}

func TestTabOpensListUnchanged(t *testing.T) {
	t.Parallel()
	tmp := completionTree(t, "github", "gitlab", "digit", "docs")
	a := projectApp(tmp + "/git")
	press(a, tabKey)

	if a.value() != tmp+"/git" || !a.cur.open || a.cur.msel != -1 {
		t.Fatalf("value %q open=%v sel=%d", a.value(), a.cur.open, a.cur.msel)
	}

	v := a.View()
	for _, want := range []string{"github/", "gitlab/", "digit/"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %s:\n%s", want, v)
		}
	}

	if strings.Contains(v, "docs/") || strings.Contains(v, "▌ github") {
		t.Fatalf("unexpected row or marker:\n%s", v)
	}
}

func TestTabCyclesMarker(t *testing.T) {
	t.Parallel()
	tmp := completionTree(t, "Users", "usr", "Volumes", "docs")
	a := projectApp(tmp + "/u")
	press(a, tabKey)

	if !a.cur.open || a.cur.msel != -1 {
		t.Fatalf("first tab: open=%v sel=%d", a.cur.open, a.cur.msel)
	}

	press(a, tabKey)

	if a.value() != tmp+"/u" || a.cur.msel != 0 || !strings.Contains(a.View(), "▌ Users/") {
		t.Fatalf("second tab: value %q sel=%d\n%s", a.value(), a.cur.msel, a.View())
	}

	press(a, downKey)

	if a.cur.msel != 1 {
		t.Fatalf("down: sel=%d", a.cur.msel)
	}

	press(a, tabKey)

	if a.cur.msel != 2 {
		t.Fatalf("third tab: sel=%d", a.cur.msel)
	}

	press(a, tabKey)

	if a.cur.msel != 0 || a.value() != tmp+"/u" {
		t.Fatalf("tab did not wrap: sel=%d value %q", a.cur.msel, a.value())
	}
}

func TestEnterAcceptsHighlighted(t *testing.T) {
	t.Parallel()
	tmp := completionTree(t, "Users", "usr", "Volumes")
	a := projectApp(tmp + "/u")
	press(a, tabKey, tabKey, enterKey)

	if a.value() != tmp+"/Users/" || a.cur.open || a.cur.msel != -1 {
		t.Fatalf("value %q open=%v sel=%d", a.value(), a.cur.open, a.cur.msel)
	}

	if _, done := a.outcome(); done {
		t.Fatal("accepting a candidate must not submit")
	}

	if strings.Contains(a.View(), "usr/") {
		t.Fatalf("list not hidden:\n%s", a.View())
	}
}

func TestEnterWithoutHighlightSubmitsTyped(t *testing.T) {
	t.Parallel()
	tmp := completionTree(t, "a1", "a2")
	a := projectApp(tmp + "/a")
	press(a, tabKey, enterKey)

	r, done := a.outcome()
	if !done || r.text != tmp+"/a" {
		t.Fatalf("done=%v text=%q", done, r.text)
	}
}

func TestTabExtendsCommonPrefixAndOpens(t *testing.T) {
	t.Parallel()
	tmp := completionTree(t, "alpha1", "alpha2", "beta")
	a := projectApp(tmp + "/al")
	press(a, tabKey)

	if a.value() != tmp+"/alpha" || !a.cur.open {
		t.Fatalf("value %q open=%v", a.value(), a.cur.open)
	}

	press(a, typeRunes("1"))

	if a.value() != tmp+"/alpha1" || a.cur.open {
		t.Fatalf("value %q open=%v", a.value(), a.cur.open)
	}
}

func TestNoMatchAndEmptyTabAreNoOps(t *testing.T) {
	t.Parallel()

	tmp := completionTree(t, "alpha1")
	for _, in := range []string{tmp + "/zzz", ""} {
		a := projectApp(in)
		press(a, tabKey)

		if a.value() != in || a.cur.open {
			t.Errorf("%q: value %q open=%v", in, a.value(), a.cur.open)
		}

		if _, done := a.outcome(); done {
			t.Errorf("%q: tab finished the prompt", in)
		}
	}
}

func TestSelectionWraps(t *testing.T) {
	t.Parallel()
	tmp := completionTree(t, "a1", "a2", "a3")
	a := projectApp(tmp + "/a")
	press(a, tabKey, upKey)

	if a.cur.msel != 2 {
		t.Fatalf("up from none: sel=%d", a.cur.msel)
	}

	press(a, downKey)

	if a.cur.msel != 0 {
		t.Fatalf("down wrap: sel=%d", a.cur.msel)
	}

	press(a, upKey)

	if a.cur.msel != 2 {
		t.Fatalf("up wrap: sel=%d", a.cur.msel)
	}
}

func TestEditHidesAndResets(t *testing.T) {
	t.Parallel()

	tmp := completionTree(t, "a1", "a2", "a3")
	for name, key := range map[string]tea.Msg{
		"type":      typeRunes("x"),
		"backspace": tea.KeyMsg{Type: tea.KeyBackspace},
		"ctrl+u":    tea.KeyMsg{Type: tea.KeyCtrlU},
	} {
		a := projectApp(tmp + "/a")
		press(a, tabKey, downKey, key)

		if a.cur.open || a.cur.msel != -1 || a.cur.moff != 0 {
			t.Errorf("%s: list not hidden: open=%v sel=%d", name, a.cur.open, a.cur.msel)
		}
	}
}

func TestCursorKeysKeepList(t *testing.T) {
	t.Parallel()
	tmp := completionTree(t, "a1", "a2")
	a := projectApp(tmp + "/a")
	press(a, tabKey, downKey)

	for _, k := range []tea.KeyType{tea.KeyLeft, tea.KeyRight, tea.KeyHome, tea.KeyEnd} {
		press(a, tea.KeyMsg{Type: k})

		if !a.cur.open || a.cur.msel != 0 {
			t.Fatalf("key %v hid the list", k)
		}
	}

	press(a, tea.WindowSizeMsg{Width: 80, Height: 40})

	if !a.cur.open {
		t.Fatal("window size hid the list")
	}
}

func TestEscClosesListThenGoesBack(t *testing.T) {
	t.Parallel()
	tmp := completionTree(t, "a1", "a2")
	a := projectApp(tmp + "/a")
	press(a, tabKey, escKey)

	if a.cur.open {
		t.Fatal("esc must close the list")
	}

	if _, done := a.outcome(); done {
		t.Fatal("first esc must not leave the prompt")
	}

	press(a, escKey)

	if r, done := a.outcome(); !done || !r.back {
		t.Fatalf("second esc: done=%v back=%v", done, r.back)
	}
}

func TestSecondTabOpensChildList(t *testing.T) {
	t.Parallel()
	tmp := completionTree(t, "docs/one", "docs/two", "docz")
	a := projectApp(tmp + "/doc")
	press(a, tabKey, downKey, enterKey)

	if a.value() != tmp+"/docs/" {
		t.Fatalf("value %q", a.value())
	}

	press(a, tabKey)

	if !a.cur.open || len(a.cur.matches) != 2 {
		t.Fatalf("child list: open=%v %v", a.cur.open, a.cur.matches)
	}
}

func TestListScrollFollowsSelection(t *testing.T) {
	t.Parallel()
	a := projectApp(completionTree(t, manyDirs(30)...) + "/d")
	press(a, tea.WindowSizeMsg{Width: 120, Height: 30}, tabKey, tabKey)

	for range 14 {
		press(a, downKey)
	}

	rows := a.matchRows()

	sp := window(len(a.cur.matches), a.cur.moff, rows)
	if a.cur.msel < sp.start || a.cur.msel >= sp.end {
		t.Fatalf("sel %d outside window [%d,%d) rows=%d", a.cur.msel, sp.start, sp.end, rows)
	}

	if !strings.Contains(a.View(), fmt.Sprintf("▌ d%02d/", a.cur.msel)) {
		t.Fatalf("selected row not visible:\n%s", a.View())
	}

	if !strings.Contains(a.View(), "more") {
		t.Fatalf("no overflow indicator:\n%s", a.View())
	}
}

func TestResizeClosesListWhenTooShort(t *testing.T) {
	t.Parallel()
	tmp := completionTree(t, "a1", "a2", "a3")
	a := projectApp(tmp + "/a")
	press(a, tea.WindowSizeMsg{Width: 120, Height: 40}, tabKey, tabKey)

	if !a.cur.open {
		t.Fatal("list not open")
	}

	press(a, tea.WindowSizeMsg{Width: 120, Height: 8})

	if a.cur.open {
		t.Fatalf("list survived a tiny terminal (rows=%d)", a.matchRows())
	}
}

func TestShortTerminalTabDoesValueWorkOnly(t *testing.T) {
	t.Parallel()
	tmp := completionTree(t, "alpha1", "alpha2")
	a := projectApp(tmp + "/al")
	press(a, tea.WindowSizeMsg{Width: 120, Height: 8}, tabKey)

	if a.value() != tmp+"/alpha" || a.cur.open {
		t.Fatalf("value %q open=%v", a.value(), a.cur.open)
	}
}

func TestBackAndAbortKeys(t *testing.T) {
	t.Parallel()

	a := projectApp("/tmp")
	press(a, tea.KeyMsg{Type: tea.KeyShiftTab})

	if r, done := a.outcome(); !done || !r.back {
		t.Fatalf("shift+tab: done=%v back=%v", done, r.back)
	}

	a = projectApp("/tmp")
	press(a, tea.KeyMsg{Type: tea.KeyCtrlC})

	if r, done := a.outcome(); !done || !r.abort {
		t.Fatalf("ctrl+c: done=%v abort=%v", done, r.abort)
	}
}

func TestNonProjectInputIgnoresCompletion(t *testing.T) {
	t.Parallel()
	tmp := completionTree(t, "alpha1", "alpha2")
	s := &screen{kind: kindInput, id: "name", title: "Name", msel: -1, input: newInput(tmp + "/al")}
	a := newApp(s)
	press(a, tabKey)

	if a.cur.open || a.value() != tmp+"/al" {
		t.Fatalf("completion active on a plain input: open=%v value %q", a.cur.open, a.value())
	}
}

func TestQuitKeyOnlyOnListScreens(t *testing.T) {
	t.Parallel()

	a := projectApp("")
	press(a, typeRunes("q"))

	if _, done := a.outcome(); done || a.value() != "q" {
		t.Fatalf("q must be text in an input: done=%v value %q", done, a.value())
	}
}
