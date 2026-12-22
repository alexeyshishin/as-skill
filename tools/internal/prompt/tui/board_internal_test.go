package tui

import (
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func boardApp(w, h, rows int) *app {
	b := &prompt.Board{
		Title: "doctor",
		Columns: []prompt.Column{
			{Title: "STATUS"},
			{Title: "DOMAIN", Rank: 3},
			{Title: "KIND", Rank: 4},
			{Title: "NAME"},
			{Title: "MODE", Rank: 5},
			{Title: "PLATFORMS", Rank: 2},
			{Title: "PATH", Rank: 1},
		},
		Notes:  []prompt.Detail{{Title: "lint", Text: "something is off"}},
		Keys:   []prompt.Hint{{Key: "d", Label: "diff"}, {Key: "r", Label: "refresh"}},
		Status: []string{"r: nothing to refresh: the row is OK"},
	}

	for i := range rows {
		n := "item-" + strconv.Itoa(i)
		b.Rows = append(b.Rows, prompt.BoardRow{
			Cells:  []string{"DRIFTED", "alpha", "skills", n, "copy", "claude,cursor", ".claude/skills/" + n},
			Tone:   prompt.ToneBad,
			Detail: []prompt.Detail{{Title: "path", Text: "/a/long/project/path/.claude/skills/" + n}},
		})
	}

	a := newApp(&screen{kind: kindBoard, id: "doctor", board: b})
	press(a, tea.WindowSizeMsg{Width: w, Height: h})

	return a
}

func fits(t *testing.T, a *app, w, h int) string {
	t.Helper()

	v := plain(a)

	lines := strings.Split(v, "\n")
	if len(lines) > h {
		t.Errorf("%d lines in a %d line terminal:\n%s", len(lines), h, v)
	}

	for _, l := range lines {
		if ansi.StringWidth(l) > w {
			t.Errorf("line wider than %d: %q", w, l)
		}
	}

	return v
}

func TestBoardAtFixedSize(t *testing.T) {
	t.Parallel()

	v := fits(t, boardApp(120, 30, 40), 120, 30)
	for _, want := range []string{
		"STATUS", "DOMAIN", "KIND", "NAME", "MODE", "PLATFORMS", "PATH", "item-0", "… ", "more",
		"lint: something is off", "nothing to refresh", "d diff", "r refresh", "q quit",
	} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q:\n%s", want, v)
		}
	}
}

func TestBoardNarrowDropsColumns(t *testing.T) {
	t.Parallel()

	v := fits(t, boardApp(40, 20, 3), 40, 20)
	if !strings.Contains(v, "STATUS") || !strings.Contains(v, "NAME") || strings.Contains(v, "MODE") {
		t.Errorf("narrow board keeps STATUS and NAME and drops MODE:\n%s", v)
	}
}

func TestBoardSmallTerminalKeepsStatusLine(t *testing.T) {
	t.Parallel()

	v := fits(t, boardApp(80, 13, 30), 80, 13)
	if !strings.Contains(v, "nothing to refresh") || !strings.Contains(v, "item-0") {
		t.Errorf("status and rows must survive a short terminal:\n%s", v)
	}
}

func TestBoardKeys(t *testing.T) {
	t.Parallel()

	a := boardApp(100, 30, 3)
	press(a, downKey, typeRunes("x"))

	if _, done := a.outcome(); done {
		t.Fatal("unknown key must not leave the board")
	}

	press(a, typeRunes("r"))

	if r, done := a.outcome(); !done || r.text != "r" || r.row != 1 {
		t.Fatalf("outcome %+v %v", r, done)
	}

	a = boardApp(100, 30, 3)
	press(a, typeRunes("q"))

	if r, done := a.outcome(); !done || !r.abort {
		t.Fatalf("q: %+v %v", r, done)
	}

	a = boardApp(100, 30, 3)
	press(a, tea.KeyMsg{Type: tea.KeyEsc})

	if r, done := a.outcome(); !done || !r.back {
		t.Fatalf("esc: %+v %v", r, done)
	}

	a = boardApp(100, 30, 0)
	press(a, typeRunes("r"), downKey)

	if _, done := a.outcome(); done || !strings.Contains(plain(a), "nothing is tracked") {
		t.Fatalf("empty board:\n%s", plain(a))
	}
}

func pageApp(w, h int, ask string) *app {
	pg := prompt.Page{Title: "diff x", Ask: ask, Lines: []prompt.PageLine{{Text: "# not a heading"}, {Text: "**raw**"}}}
	for i := range 50 {
		pg.Lines = append(pg.Lines, prompt.PageLine{Text: "+line " + strconv.Itoa(i), Tone: prompt.ToneGood})
	}

	a := newApp(&screen{kind: kindPage, id: "p", page: &page{Page: pg}})
	press(a, tea.WindowSizeMsg{Width: w, Height: h})

	return a
}

func TestPageIsPlainTextAndCloses(t *testing.T) {
	t.Parallel()

	a := pageApp(80, 20, "")

	v := fits(t, a, 80, 20)
	if !strings.Contains(v, "# not a heading") || !strings.Contains(v, "**raw**") {
		t.Fatalf("no markdown rendering expected:\n%s", v)
	}

	press(a, typeRunes("G"))

	if v := plain(a); !strings.Contains(v, "+line 49") {
		t.Fatalf("end:\n%s", v)
	}

	press(a, typeRunes("y"), typeRunes("n"), enterKey)

	if _, done := a.outcome(); done {
		t.Fatal("y, n and enter do nothing without a question")
	}

	press(a, tea.KeyMsg{Type: tea.KeyEsc})

	if r, done := a.outcome(); !done || r.abort || r.yes {
		t.Fatalf("esc closes: %+v %v", r, done)
	}

	a = pageApp(80, 20, "")
	press(a, typeRunes("q"))

	if r, done := a.outcome(); !done || !r.abort {
		t.Fatalf("q quits: %+v %v", r, done)
	}
}

func TestPageQuestionDefaultsToNo(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		key tea.Msg
		yes bool
	}{{enterKey, false}, {typeRunes("n"), false}, {tea.KeyMsg{Type: tea.KeyEsc}, false}, {typeRunes("y"), true}} {
		a := pageApp(80, 14, "Refresh this row?")
		if v := fits(t, a, 80, 14); !strings.Contains(v, "Refresh this row? [y/N]") {
			t.Fatalf("question must stay visible:\n%s", v)
		}

		press(a, tc.key)

		if r, done := a.outcome(); !done || r.yes != tc.yes {
			t.Errorf("%v: %+v %v", tc.key, r, done)
		}
	}
}

func TestConfirmPageDropsKeysTypedBeforeIt(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		ask      string
		answered bool
	}{
		"confirm":  {"Refresh this row?", false},
		"readonly": {"", true},
	} {
		a := boardApp(120, 30, 1)
		press(a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})

		if _, ok := a.outcome(); !ok {
			t.Fatalf("%s: r did not leave the board", name)
		}

		key := "y"
		if tc.ask == "" {
			key = "q"
		}

		press(a, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})

		reply := make(chan result, 1)
		press(a, showMsg{s: &screen{kind: kindPage, id: "p", page: &page{Page: prompt.Page{Ask: tc.ask}}}, reply: reply})

		if got := len(reply) == 1; got != tc.answered {
			t.Errorf("%s: answered by a queued key = %v, want %v", name, got, tc.answered)
		}
	}
}

func TestConfirmPageToggleKeyFlipsAndDropsTypeAhead(t *testing.T) {
	t.Parallel()

	tg := &prompt.Toggle{Label: "update .gitignore", On: true}
	a := newApp(&screen{kind: kindPage, id: "p", page: &page{Page: prompt.Page{Ask: "Remove?", Toggle: tg}}})

	if v := fits(t, a, 80, 14); !strings.Contains(v, "update .gitignore") {
		t.Fatalf("toggle not shown:\n%s", v)
	}

	press(a, typeRunes("t"))

	if tg.On {
		t.Fatal("t did not switch the toggle off")
	}

	if _, done := a.outcome(); done {
		t.Fatal("t answered the page")
	}

	press(a, typeRunes("y"))

	if r, done := a.outcome(); !done || !r.yes || tg.On {
		t.Fatalf("%+v %v %v", r, done, tg.On)
	}
}

func TestReadOnlyPageIgnoresToggleKey(t *testing.T) {
	t.Parallel()

	tg := &prompt.Toggle{On: true}
	a := newApp(&screen{kind: kindPage, id: "p", page: &page{Page: prompt.Page{Toggle: tg}}})

	press(a, typeRunes("t"))

	if !tg.On {
		t.Fatal("read-only page flipped the toggle")
	}
}

func TestBoardBackHintOnlyWhenAsked(t *testing.T) {
	t.Parallel()

	a := boardApp(120, 30, 2)
	if strings.Contains(plain(a), "esc") {
		t.Fatal("esc hint without Back")
	}

	a.cur.board.Back = true

	if v := plain(a); !strings.Contains(v, "esc") || !strings.Contains(v, "back") {
		t.Fatalf("no esc back hint:\n%s", v)
	}
}

func TestScreenNoticeIsShownWrappedAndOnlyOnItsScreen(t *testing.T) {
	t.Parallel()

	msg := "error: nothing installed in /a/very/long/project/path/that/needs/wrapping/on/a/narrow/terminal (see `as-skill doctor`)"
	s := &screen{kind: kindSelect, id: "hub", title: "Menu", notice: msg, opts: []prompt.Option{{Value: "a", Label: "alpha"}}}
	a := newApp(s)
	press(a, tea.WindowSizeMsg{Width: 80, Height: 24})

	v := fits(t, a, 80, 24)
	if !strings.Contains(v, "nothing installed") || !strings.Contains(v, "doctor") {
		t.Fatalf("notice missing or cut:\n%s", v)
	}

	p := &tuiPrompter{}
	p.Notice("x")

	s2 := &screen{}
	s2.notice, p.notice = p.notice, ""

	if s2.notice != "x" || p.notice != "" {
		t.Fatal("notice must move to one screen and clear")
	}
}
