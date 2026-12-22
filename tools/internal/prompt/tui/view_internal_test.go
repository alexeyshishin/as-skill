package tui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func multiApp(o []prompt.Option, w, h int) *app {
	s := &screen{kind: kindMulti, id: "domains", title: "Domains to add", opts: o, checked: make([]bool, len(o))}
	for i, op := range o {
		s.checked[i] = op.Selected
	}

	a := newApp(s)
	press(a, tea.WindowSizeMsg{Width: w, Height: h})

	return a
}

func lines(v string) []string { return strings.Split(v, "\n") }

func TestViewMultiRows(t *testing.T) {
	t.Parallel()

	a := multiApp([]prompt.Option{
		{Value: "git", Label: "git", Hint: "git workflow", Tag: "installed", Tone: prompt.ToneGood, Selected: true},
		{Value: "code", Label: "code", Hint: "dev loop"},
	}, 80, 24)

	v := a.View()
	for _, want := range []string{"as-skill", "domains to add", "▌ ● git", "git workflow", "installed", "○ code", "space toggle", "q quit"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q:\n%s", want, v)
		}
	}

	if strings.Count(v, "▌") != 1 {
		t.Errorf("exactly one cursor block expected:\n%s", v)
	}
}

func TestViewPinsFooterToLastLine(t *testing.T) {
	t.Parallel()

	a := multiApp([]prompt.Option{{Value: "a", Label: "a"}}, 80, 24)

	ls := lines(a.View())
	if len(ls) != 24 {
		t.Fatalf("got %d lines want 24", len(ls))
	}

	if !strings.Contains(ls[23], "enter confirm") {
		t.Fatalf("footer not on the last line: %q", ls[23])
	}
}

func TestViewNeverExceedsWidth(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("long description ", 20)

	a := multiApp([]prompt.Option{
		{Value: "a", Label: strings.Repeat("name", 20), Hint: long, Tag: "partial 1/2", Tone: prompt.ToneWarn},
		{Value: "b", Label: "b", Hint: long},
	}, 60, 20)
	for i, l := range lines(a.View()) {
		if w := len([]rune(l)); w > 60 {
			t.Errorf("line %d is %d cells wide: %q", i, w, l)
		}
	}
}

func TestViewScrollsLongLists(t *testing.T) {
	t.Parallel()

	var o []prompt.Option
	for _, n := range manyDirs(40) {
		o = append(o, prompt.Option{Value: n, Label: n})
	}

	a := multiApp(o, 80, 16)
	for range 25 {
		press(a, downKey)
	}

	v := a.View()
	if !strings.Contains(v, "▌ ○ d25") {
		t.Fatalf("cursor row not visible:\n%s", v)
	}

	if !strings.Contains(v, "more") {
		t.Fatalf("no overflow indicator:\n%s", v)
	}

	if n := len(lines(v)); n != 16 {
		t.Fatalf("view is %d lines, want 16", n)
	}
}

func TestViewShowsValidationError(t *testing.T) {
	t.Parallel()

	a := multiApp([]prompt.Option{{Value: "a", Label: "a", Selected: true}}, 80, 24)
	a.cur.vMulti = func([]string) error { return errors.New("select at least one") }
	press(a, typeRunes(" "), enterKey)

	if !strings.Contains(a.View(), "✗ select at least one") {
		t.Fatalf("error not shown:\n%s", a.View())
	}

	press(a, downKey)

	if strings.Contains(a.View(), "✗") {
		t.Fatalf("error not cleared by the next key:\n%s", a.View())
	}
}

func TestViewConfirmRendersKeyedSummaryAndWarnings(t *testing.T) {
	t.Parallel()

	s := &screen{
		kind: kindConfirm, id: "confirm", title: "Install?",
		desc: "project:   /tmp/app\nwarning:   something risky\nplain line",
		opts: []prompt.Option{{Value: "yes", Label: "Yes"}, {Value: "no", Label: "No"}},
	}
	a := newApp(s)
	press(a, tea.WindowSizeMsg{Width: 80, Height: 24})

	v := a.View()
	for _, want := range []string{"install?", "project:   /tmp/app", "warning:   something risky", "plain line", "y yes", "n no"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q:\n%s", want, v)
		}
	}
}

func TestViewWrapsLongSummaryValues(t *testing.T) {
	t.Parallel()

	s := &screen{
		kind: kindConfirm, id: "confirm", title: "Install?",
		desc: "warning:   " + strings.Repeat("word ", 40),
		opts: []prompt.Option{{Value: "yes", Label: "Yes"}, {Value: "no", Label: "No"}},
	}
	a := newApp(s)
	press(a, tea.WindowSizeMsg{Width: 50, Height: 30})

	for i, l := range lines(a.View()) {
		if w := len([]rune(l)); w > 50 {
			t.Errorf("line %d is %d cells wide: %q", i, w, l)
		}
	}

	if strings.Count(a.View(), "word") < 40 {
		t.Fatalf("wrapped text lost words:\n%s", a.View())
	}
}

func TestViewHeaderListsCrumbs(t *testing.T) {
	t.Parallel()

	a := multiApp([]prompt.Option{{Value: "a", Label: "a"}}, 80, 24)
	a.crumbs = []crumb{{id: "project", label: "project", value: "~/work/app"}, {id: "mode", label: "mode", value: "symlink"}}

	v := a.View()
	for _, want := range []string{"project", "~/work/app", "mode", "symlink"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q:\n%s", want, v)
		}
	}
}

func TestViewHeadlessWithoutSizeStillRenders(t *testing.T) {
	t.Parallel()

	a := multiApp([]prompt.Option{{Value: "a", Label: "a"}}, 0, 0)

	v := a.View()
	if !strings.Contains(v, "▌ ○ a") || !strings.Contains(v, "q quit") {
		t.Fatalf("headless view broken:\n%s", v)
	}
}

func TestViewKeepsLastFrameBetweenPrompts(t *testing.T) {
	t.Parallel()

	a := multiApp([]prompt.Option{{Value: "a", Label: "a"}}, 80, 24)
	before := a.View()
	press(a, enterKey)

	if _, done := a.outcome(); !done {
		t.Fatal("prompt not finished")
	}

	if a.View() != before {
		t.Fatal("frame between prompts must repeat the last one, not flash an empty body")
	}
}

func TestLowerFirst(t *testing.T) {
	t.Parallel()

	for in, want := range map[string]string{
		"Domains to add": "domains to add",
		"SECURITY":       "SECURITY",
		"Install?":       "install?",
		"x":              "x",
		"":               "",
		"~/Path":         "~/Path",
	} {
		if got := lowerFirst(in); got != want {
			t.Errorf("lowerFirst(%q) = %q, want %q", in, got, want)
		}
	}
}
