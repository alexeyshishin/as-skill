package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func skillEntries(prefix string, n int) []prompt.Entry {
	out := make([]prompt.Entry, n)
	for i := range out {
		out[i] = prompt.Entry{Name: fmt.Sprintf("%s-skill-%02d", prefix, i)}
	}

	return out
}

func sectionApp(w, h, skills int) *app {
	a := inspectApp(w, h)
	a.cur.opts[0].Label = "resume"
	a.cur.opts[0].Drawer = &prompt.Drawer{
		Details: []prompt.Detail{{Text: "Resume review, ATS optimization, tailoring, cover letters, interview prep."}},
		Meta:    "~596 tokens at start · skills 596",
		Env:     []prompt.Detail{{Text: "● $TOKEN set", Tone: prompt.ToneGood}, {Text: "○ $OTHER not set", Tone: prompt.ToneWarn}},
		Sections: []prompt.Section{
			{Title: "skills", Strip: "resume", Items: skillEntries("resume", skills)},
			{Title: "hooks", Items: []prompt.Entry{{Name: "test-gate", Note: "Stop"}}},
		},
	}

	return a
}

func TestSectionsGridFillsTopToBottomWithoutPrefix(t *testing.T) {
	t.Parallel()

	v := plain(sectionApp(105, 40, 4))
	for _, want := range []string{"skills 4 ─", "hooks 1 ─", "  skill-00", "test-gate Stop", "env  ● $TOKEN set", "     ○ $OTHER not set"} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q:\n%s", want, v)
		}
	}

	if strings.Contains(v, "resume-skill") || strings.Contains(v, "skill-00, ") {
		t.Fatalf("prefix kept or comma-joined:\n%s", v)
	}

	lines := strings.Split(v, "\n")
	for i, l := range lines {
		if strings.Contains(l, "skill-00") {
			if !strings.Contains(l, "skill-02") || !strings.Contains(lines[i+1], "skill-01") || !strings.Contains(lines[i+1], "skill-03") {
				t.Fatalf("not top-to-bottom, left-to-right:\n%s", v)
			}
		}
	}
}

func TestSectionsTruncateWithMoreAndKeepHeaders(t *testing.T) {
	t.Parallel()

	a := sectionApp(105, 24, 40)
	v := plain(a)

	if !strings.Contains(v, "skills 40 ─") || !strings.Contains(v, "hooks 1 ─") || !strings.Contains(v, "test-gate Stop") {
		t.Fatalf("headers lost:\n%s", v)
	}

	if !strings.Contains(v, " more") || strings.Contains(v, "enlarge the terminal") {
		t.Fatalf("expected +N more, no clip:\n%s", v)
	}

	if n := len(strings.Split(v, "\n")); n != 24 {
		t.Fatalf("height %d:\n%s", n, v)
	}
}

func TestSectionsNarrowIsSingleColumnNoBrokenNames(t *testing.T) {
	t.Parallel()

	a := sectionApp(40, 40, 3)
	a.cur.opts[0].Drawer.Sections[0].Items = []prompt.Entry{{Name: "very-long-skill-name-00"}, {Name: "very-long-skill-name-01"}, {Name: "very-long-skill-name-02"}}
	press(a, tabKey)

	v := plain(a)
	if !strings.Contains(v, "name-00\n") || !strings.Contains(v, "name-01\n") || !strings.Contains(v, "name-02\n") {
		t.Fatalf("narrow must be one column:\n%s", v)
	}
}

func TestStripOnlyWhenPrefixMatches(t *testing.T) {
	t.Parallel()

	a := inspectApp(100, 30)
	g := a.newGrid(prompt.Section{Strip: "git", Items: []prompt.Entry{{Name: "git-flow"}, {Name: "gitops"}, {Name: "other"}}}, 80)

	if g.cells[0] != "flow" || g.cells[1] != "gitops" || g.cells[2] != "other" {
		t.Fatalf("cells %v", g.cells)
	}
}

func TestGridSortsByDisplayedNameAndAlignsNotes(t *testing.T) {
	t.Parallel()

	a := inspectApp(100, 30)
	g := a.newGrid(prompt.Section{Strip: "x", Items: []prompt.Entry{{Name: "x-zeta"}, {Name: "alpha"}, {Name: "x-beta"}}}, 80)

	if g.cells[0] != "alpha" || g.cells[1] != "beta" || g.cells[2] != "zeta" {
		t.Fatalf("cells %v", g.cells)
	}

	h := a.newGrid(prompt.Section{Items: []prompt.Entry{{Name: "b", Note: "Stop"}, {Name: "long-name", Note: "Pre"}}}, 80)
	if h.cols != 1 || strings.Index(ansi.Strip(h.cells[0]), "Stop") != strings.Index(ansi.Strip(h.cells[1]), "Pre") {
		t.Fatalf("hooks %v cols %d", h.cells, h.cols)
	}
}
