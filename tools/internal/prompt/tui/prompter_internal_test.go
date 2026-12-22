package tui

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func headless(t *testing.T, keys string) (*tuiPrompter, *bytes.Buffer) {
	t.Helper()

	out := &bytes.Buffer{}
	p := &tuiPrompter{in: strings.NewReader(keys), out: out}

	t.Cleanup(func() { _ = p.Close() })

	return p, out
}

func opts(spec ...string) []prompt.Option {
	var out []prompt.Option

	for _, s := range spec {
		sel := strings.HasSuffix(s, "+")
		v := strings.TrimSuffix(s, "+")
		out = append(out, prompt.Option{Value: v, Label: strings.ToUpper(v), Selected: sel})
	}

	return out
}

func nonEmpty(v []string) error {
	if len(v) == 0 {
		return errors.New("empty")
	}

	return nil
}

func TestConfirm(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, keys string
		def, want  bool
	}{
		{"default yes", "\r", true, true},
		{"default no", "\r", false, false},
		{"y answers yes", "y", false, true},
		{"n answers no", "n", true, false},
		{"down flips", "\x1b[B\r", true, false},
		{"up flips", "\x1b[A\r", false, true},
	} {
		p, out := headless(t, tc.keys)

		got, err := p.Confirm("go", "Proceed?", "summary", tc.def)
		if err != nil {
			t.Fatalf("%s: %v\n%s", tc.name, err, out)
		}

		if got != tc.want {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestAbortAndBack(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		keys string
		want error
	}{
		{"\x03", prompt.ErrAborted},
		{"q", prompt.ErrAborted},
		{"\x1b[Z", prompt.ErrBack},
	} {
		p, out := headless(t, tc.keys)
		if _, err := p.Confirm("go", "Proceed?", "", true); !errors.Is(err, tc.want) {
			t.Errorf("%q: got %v want %v\n%s", tc.keys, err, tc.want, out)
		}
	}
}

func TestAbortAndBackOnEveryKind(t *testing.T) {
	t.Parallel()

	calls := map[string]func(*tuiPrompter) error{
		"input": func(p *tuiPrompter) error {
			_, err := p.Input("i", "T", "x", nil)

			return err
		},
		"multi": func(p *tuiPrompter) error {
			_, err := p.MultiSelect("m", "T", opts("a"), nil)

			return err
		},
		"select": func(p *tuiPrompter) error {
			_, err := p.Select("s", "T", opts("a"), "")

			return err
		},
	}
	for name, call := range calls {
		p, _ := headless(t, "\x03")
		if err := call(p); !errors.Is(err, prompt.ErrAborted) {
			t.Errorf("%s ctrl+c: %v", name, err)
		}

		p, _ = headless(t, "\x1b[Z")
		if err := call(p); !errors.Is(err, prompt.ErrBack) {
			t.Errorf("%s shift+tab: %v", name, err)
		}
	}
}

func TestMultiSelectPreselection(t *testing.T) {
	t.Parallel()
	p, out := headless(t, "\r")

	got, err := p.MultiSelect("d", "Pick", opts("a+", "b", "c+"), nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	if !reflect.DeepEqual(got, []string{"a", "c"}) {
		t.Fatalf("got %v", got)
	}
}

func TestMultiSelectEnterTakesHovered(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		keys string
		want []string
	}{
		{"\r", []string{"a"}},
		{"\x1b[B\r", []string{"b"}},
		{" \x1b[B \r", []string{"a", "b"}},
		{"x\x1b[Bx\r", []string{"a", "b"}},
	} {
		p, out := headless(t, tc.keys)

		got, err := p.MultiSelect("d", "Pick", opts("a", "b", "c"), nonEmpty)
		if err != nil {
			t.Fatalf("%q: %v\n%s", tc.keys, err, out)
		}

		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: got %v want %v", tc.keys, got, tc.want)
		}
	}
}

func TestMultiSelectToggleAll(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		keys string
		want []string
	}{
		{"a\r", []string{"a", "b", "c"}},
		{"aa \r", []string{"a"}},
		{"\x1b[B \r", []string{"b"}},
	} {
		p, out := headless(t, tc.keys)

		got, err := p.MultiSelect("d", "Pick", opts("a", "b", "c"), nil)
		if err != nil {
			t.Fatalf("%q: %v\n%s", tc.keys, err, out)
		}

		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q: got %v want %v", tc.keys, got, tc.want)
		}
	}
}

func TestMultiSelectPreselectedUntickAllReachesValidator(t *testing.T) {
	t.Parallel()

	calls := 0
	validate := func(v []string) error {
		if len(v) == 0 {
			calls++
		}

		return nonEmpty(v)
	}
	p, out := headless(t, "\x1b[B \x1b[A \r\x1b[B \r")

	got, err := p.MultiSelect("d", "Pick", opts("a+", "b+"), validate)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	if !reflect.DeepEqual(got, []string{"b"}) {
		t.Fatalf("got %v", got)
	}

	if calls == 0 {
		t.Fatal("validator never saw the empty set")
	}
}

func TestMultiSelectPreselectedUntickAllReturnsEmpty(t *testing.T) {
	t.Parallel()
	p, out := headless(t, "\x1b[B \x1b[A \r")

	got, err := p.MultiSelect("d", "Pick", opts("a+", "b+"), nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	if len(got) != 0 {
		t.Fatalf("got %v want empty", got)
	}
}

func TestMultiSelectPreselectedUntickOneKeepsRest(t *testing.T) {
	t.Parallel()
	p, out := headless(t, " \r")

	got, err := p.MultiSelect("d", "Pick", opts("a+", "b+", "c+"), nonEmpty)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	if !reflect.DeepEqual(got, []string{"b", "c"}) {
		t.Fatalf("got %v", got)
	}
}

func TestMultiSelectOptional(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, keys string
		want       []string
		err        error
	}{
		{"enter with nothing toggled is none", "\r", nil, nil},
		{"toggle one", "\x1b[B \r", []string{"b"}, nil},
		{"shift+tab is back", "\x1b[Z", nil, prompt.ErrBack},
	} {
		p, out := headless(t, tc.keys)

		got, err := p.MultiSelectOptional("d", "Pick", opts("a", "b"))
		if !errors.Is(err, tc.err) {
			t.Fatalf("%s: err %v want %v\n%s", tc.name, err, tc.err, out)
		}

		if len(got) != len(tc.want) || (len(got) > 0 && !reflect.DeepEqual(got, tc.want)) {
			t.Errorf("%s: got %v want %v", tc.name, got, tc.want)
		}
	}
}

func TestSelect(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		keys, def, want string
	}{
		{"\r", "", "a"},
		{"\r", "b", "b"},
		{"\x1b[B\r", "", "b"},
		{"j\r", "", "b"},
		{"k\r", "", "c"},
		{"\x1b[B\x1b[B\x1b[B\r", "", "a"},
	} {
		p, out := headless(t, tc.keys)

		got, err := p.Select("m", "Mode", opts("a", "b", "c"), tc.def)
		if err != nil {
			t.Fatalf("%q: %v\n%s", tc.keys, err, out)
		}

		if got != tc.want {
			t.Errorf("%q def %q: got %q want %q", tc.keys, tc.def, got, tc.want)
		}
	}
}

func TestInput(t *testing.T) {
	t.Parallel()

	p, out := headless(t, "\r")
	if got, err := p.Input("name", "Name", "abc", nil); err != nil || got != "abc" {
		t.Fatalf("default: %q %v\n%s", got, err, out)
	}

	p, out = headless(t, "d\r")
	if got, err := p.Input("name", "Name", "abc", nil); err != nil || got != "abcd" {
		t.Fatalf("append: %q %v\n%s", got, err, out)
	}
}

func TestInputValidationBlocksThenAccepts(t *testing.T) {
	t.Parallel()

	validate := func(s string) error {
		if len(s) < 3 {
			return errors.New("too short")
		}

		return nil
	}
	p, out := headless(t, "\rcd\r")

	got, err := p.Input("name", "Name", "a", validate)
	if err != nil || got != "acd" {
		t.Fatalf("%q %v\n%s", got, err, out)
	}
}

func TestKeysBetweenPromptsAreReplayed(t *testing.T) {
	t.Parallel()
	p, out := headless(t, "\x1b[B\r\r")

	got, err := p.Select("s", "Pick", opts("a", "b"), "")
	if err != nil || got != "b" {
		t.Fatalf("select: %q %v\n%s", got, err, out)
	}

	ok, err := p.Confirm("c", "Go?", "", true)
	if err != nil || !ok {
		t.Fatalf("confirm: %v %v\n%s", ok, err, out)
	}
}

func TestCrumbsFollowAnswersAndTruncateOnReask(t *testing.T) {
	t.Parallel()

	p, out := headless(t, "\r\r\r")
	if _, err := p.Input("project", "Project directory", "/tmp/x", nil); err != nil {
		t.Fatal(err)
	}

	if _, err := p.MultiSelect("domains", "Domains", opts("git+", "code+"), nil); err != nil {
		t.Fatal(err)
	}

	if _, err := p.Select("mode", "Mode", opts("link"), "link"); err != nil {
		t.Fatal(err)
	}

	var ids []string
	for _, c := range p.crumbs {
		ids = append(ids, c.id+"="+c.value)
	}

	want := []string{"project=/tmp/x", "domains=GIT, CODE", "mode=LINK"}
	if !reflect.DeepEqual(ids, want) {
		t.Fatalf("crumbs %v want %v\n%s", ids, want, out)
	}

	p.truncate("domains")

	if len(p.crumbs) != 1 || p.crumbs[0].id != "project" {
		t.Fatalf("truncate: %v", p.crumbs)
	}
}

func TestCrumbsSkipConfirmsAndNestedIds(t *testing.T) {
	t.Parallel()

	p, _ := headless(t, "\r\r\r")
	if _, err := p.Confirm("customize", "Customize?", "", true); err != nil {
		t.Fatal(err)
	}

	if _, err := p.MultiSelect("skills:code", "Skills", opts("a+"), nil); err != nil {
		t.Fatal(err)
	}

	if _, err := p.Confirm("confirm", "Install?", "", true); err != nil {
		t.Fatal(err)
	}

	if len(p.crumbs) != 0 {
		t.Fatalf("crumbs %v", p.crumbs)
	}
}

func TestCloseIsIdempotentAndPrompterReusable(t *testing.T) {
	t.Parallel()

	p, _ := headless(t, "\r")
	if _, err := p.Confirm("c", "Go?", "", true); err != nil {
		t.Fatal(err)
	}

	if err := p.Close(); err != nil {
		t.Fatal(err)
	}

	if err := p.Close(); err != nil {
		t.Fatal(err)
	}

	p.in = strings.NewReader("\r")
	if _, err := p.Confirm("c", "Go?", "", true); err != nil {
		t.Fatalf("after close: %v", err)
	}
}

func TestShortHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	for _, tc := range []struct{ in, want string }{
		{home, "~"},
		{home + "/work/app", "~/work/app"},
		{home + "x", home + "x"},
		{"/opt/app", "/opt/app"},
	} {
		if got := shortHome(tc.in); got != tc.want {
			t.Errorf("shortHome(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
