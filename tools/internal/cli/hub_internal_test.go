package cli

import (
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/iostreams"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func hubValues(opts []prompt.Option) []string {
	var out []string
	for _, o := range opts {
		out = append(out, o.Value)
	}

	return out
}

func hubRun(t *testing.T, fp prompt.Prompter, args ...string) (ioOut, error) {
	t.Helper()

	d := Deps{Interactive: func() bool { return true }, Prompter: func() prompt.Prompter { return fp }}

	return runIO(t, d, args...)
}

func TestHubOpensOnBareInteractive(t *testing.T) {
	t.Parallel()

	fp := newFake(t, map[string]any{"hub": prompt.ErrAborted})

	_, err := hubRun(t, fp)
	if !errors.Is(err, errAborted) {
		t.Fatalf("err = %v", err)
	}

	fp.wantAsked("hub")

	want := []string{hubPreset, hubDomains, hubDoctor, hubRemove}
	if got := hubValues(fp.options["hub"]); !reflect.DeepEqual(got, want) {
		t.Fatalf("hub options %v, want %v", got, want)
	}
}

func TestHubQuitWritesNothing(t *testing.T) {
	t.Parallel()

	fp := newFake(t, map[string]any{"hub": prompt.ErrAborted})

	out, err := hubRun(t, fp)
	if !errors.Is(err, errAborted) || out.stdout != "" || out.stderr != "" {
		t.Fatalf("err=%v out=%q", err, out)
	}
}

func TestHubEscStaysOnHub(t *testing.T) {
	t.Parallel()

	fp := newFake(t, map[string]any{"hub": seq{prompt.ErrBack, prompt.ErrAborted}})

	if _, err := hubRun(t, fp); !errors.Is(err, errAborted) {
		t.Fatalf("err = %v", err)
	}

	fp.wantAsked("hub", "hub")
}

func TestHubMenuHidesInstallWithoutHarness(t *testing.T) {
	t.Parallel()

	scr := hubMenu("", errors.New("no checkout"))
	if got := hubValues(scr.opts); !reflect.DeepEqual(got, []string{hubDoctor, hubRemove}) {
		t.Fatalf("options %v", got)
	}

	if !strings.Contains(scr.title, "harness checkout not found") {
		t.Fatalf("title %q", scr.title)
	}
}

func TestHubMenuHidesPresetWithoutPresets(t *testing.T) {
	t.Parallel()

	h := tempHarness(t)

	scr := hubMenu(h, nil)
	if got := hubValues(scr.opts); !reflect.DeepEqual(got, []string{hubDomains, hubDoctor, hubRemove}) {
		t.Fatalf("options %v", got)
	}

	if scr.title != hubTitle {
		t.Fatalf("title %q", scr.title)
	}
}

func TestHubPresetModeListsNoManual(t *testing.T) {
	t.Parallel()

	fp := newFake(t, map[string]any{
		"hub":     seq{hubPreset, prompt.ErrAborted},
		"project": seq{t.TempDir(), prompt.ErrBack},
		"preset":  seq{prompt.ErrBack},
	})

	if _, err := hubRun(t, fp); !errors.Is(err, errAborted) {
		t.Fatalf("err = %v", err)
	}

	fp.wantAsked("hub", "project", "preset", "project", "hub")

	if slices.Contains(hubValues(fp.options["preset"]), "") {
		t.Fatalf("manual listed: %v", fp.options["preset"])
	}

	if len(fp.options["preset"]) == 0 {
		t.Fatal("no presets listed")
	}
}

func TestHubDomainsModeSkipsPresetAndInstalls(t *testing.T) {
	t.Parallel()

	p := t.TempDir()
	ans := fullAnswers(p)
	ans["hub"] = hubDomains
	fp := newFake(t, ans)

	out, err := hubRun(t, fp)
	if err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("hub", "project", "domains", "customize", "platforms", "mode", "hooks", "confirm")

	if !strings.Contains(out.stdout, "done -> "+filepath.Join(p, ".claude")) {
		t.Errorf("stdout %q", out.stdout)
	}

	if !exists(filepath.Join(p, ".claude", "skills", "git-release-tag")) {
		t.Error("not installed")
	}
}

func TestHubEscOnFirstStepReturnsToHub(t *testing.T) {
	t.Parallel()

	p := t.TempDir()
	fp := newFake(t, map[string]any{
		"hub":     seq{hubDomains, hubRemove, hubDoctor, prompt.ErrAborted},
		"project": seq{prompt.ErrBack, prompt.ErrBack, prompt.ErrBack},
	})

	_, err := hubRun(t, fp)
	if !errors.Is(err, errAborted) {
		t.Fatalf("err = %v", err)
	}

	fp.wantAsked("hub", "project", "hub", "project", "hub", "project", "hub")

	if exists(filepath.Join(p, ".as-skill")) {
		t.Error("something written")
	}
}

func TestHubRemoveMode(t *testing.T) {
	t.Parallel()

	in := installTemp(t, "copy", []string{"git"})
	fp := newFake(t, map[string]any{
		"hub": hubRemove, "project": in.p, "remove": []string{"git"}, "confirm": true,
	})

	out, err := hubRun(t, fp)
	if err != nil {
		t.Fatalf("%v\n%s", err, out.stdout)
	}

	fp.wantAsked("hub", "project", "remove", "confirm")

	lock, err := lockfile.Load(in.p)
	if err != nil || len(lock.Entries) != 0 {
		t.Fatalf("lock %v %v", lock.Entries, err)
	}
}

func TestHubDoctorBackChain(t *testing.T) {
	t.Parallel()

	in := installTemp(t, "copy", []string{"git"})
	f := &doctorFake{fakePrompt: newFake(t, map[string]any{
		"hub":     hubDoctor,
		"project": seq{in.p, in.p},
	})}

	d := Deps{Interactive: func() bool { return true }, Prompter: func() prompt.Prompter { return &boardBack{doctorFake: f} }}

	if _, err := runIO(t, d); err != nil {
		t.Fatalf("err = %v", err)
	}

	f.wantAsked("hub", "project", "project")
}

type boardBack struct {
	*doctorFake
	calls int
}

func (b *boardBack) Board(id string, bd prompt.Board) (prompt.BoardChoice, error) {
	b.calls++
	if b.calls == 1 {
		return prompt.BoardChoice{}, prompt.ErrBack
	}

	return b.doctorFake.Board(id, bd)
}

func TestHubDoctorQuitMatchesDoctorTUI(t *testing.T) {
	t.Parallel()

	in := installTemp(t, "copy", []string{"git"})
	f := &doctorFake{fakePrompt: newFake(t, map[string]any{"hub": hubDoctor, "project": in.p})}
	d := Deps{Interactive: func() bool { return true }, Prompter: func() prompt.Prompter { return f }}

	hubOut, hubErr := runIO(t, d)

	ref := &doctorFake{fakePrompt: newFake(t, nil)}
	rd := Deps{Interactive: func() bool { return true }, Prompter: func() prompt.Prompter { return ref }}

	refOut, refErr := runIO(t, rd, "doctor", "--tui", "-p", in.p, "--harness-root", in.h)

	if hubOut.stdout != refOut.stdout || (hubErr == nil) != (refErr == nil) {
		t.Fatalf("hub %q %v, doctor %q %v", hubOut.stdout, hubErr, refOut.stdout, refErr)
	}
}

type countingPrompter struct {
	*fakePrompt
	closes int
}

func (c *countingPrompter) Close() error {
	c.closes++

	return nil
}

func TestHubSharesOnePrompterInstance(t *testing.T) {
	t.Parallel()

	var made int

	fp := newFake(t, map[string]any{
		"hub":     seq{hubDomains, hubRemove, prompt.ErrAborted},
		"project": seq{prompt.ErrBack, prompt.ErrBack},
	})
	cp := &countingPrompter{fakePrompt: fp}

	d := Deps{Interactive: func() bool { return true }, Prompter: func() prompt.Prompter {
		made++

		return cp
	}}

	if _, err := runIO(t, d); !errors.Is(err, errAborted) {
		t.Fatalf("err = %v", err)
	}

	if made != 1 {
		t.Errorf("Prompter factory called %d times", made)
	}

	if cp.closes != 1 {
		t.Errorf("closed %d times, want once at hub exit", cp.closes)
	}
}

func TestStandaloneAddEscReasks(t *testing.T) {
	t.Parallel()

	p := t.TempDir()
	ans := fullAnswers(p)
	ans["project"] = seq{prompt.ErrBack, p}
	fp := newFake(t, ans)

	if _, err := runD(t, enableDialog(t, fp), "add"); err != nil {
		t.Fatal(err)
	}

	if got := fp.asked[:2]; !reflect.DeepEqual(got, []string{"project", "project"}) {
		t.Fatalf("asked %v", fp.asked)
	}
}

func TestBareNonInteractiveUnchanged(t *testing.T) {
	t.Parallel()

	iosBufs := iostreams.Test()
	err := Dispatch(nil, Deps{IO: iosBufs.IO, Interactive: func() bool { return false }})

	if err == nil || err.Error() != "no command given" || !strings.HasPrefix(iosBufs.Err.String(), "as-skill — ") {
		t.Fatalf("err=%v stderr=%q", err, iosBufs.Err)
	}
}

func TestHubModeErrorIsShownAndHubContinues(t *testing.T) {
	t.Parallel()

	fp := newFake(t, map[string]any{
		"hub":     seq{hubRemove, prompt.ErrAborted},
		"project": t.TempDir(),
	})

	out, err := hubRun(t, fp)
	if !errors.Is(err, errAborted) {
		t.Fatalf("err = %v", err)
	}

	if !strings.Contains(out.stderr, "nothing installed") {
		t.Fatalf("error not shown: %q", out.stderr)
	}

	if got := fp.asked; len(got) < 3 || got[0] != "hub" || got[len(got)-1] != "hub" {
		t.Fatalf("asked %v, hub must be asked again after the error", got)
	}
}

type noticeFake struct {
	*fakePrompt
	notices []string
}

func (n *noticeFake) Notice(msg string) { n.notices = append(n.notices, msg) }

func TestHubModeErrorGoesToNoticeNotStderr(t *testing.T) {
	t.Parallel()

	fp := &noticeFake{fakePrompt: newFake(t, map[string]any{
		"hub":     seq{hubRemove, prompt.ErrAborted},
		"project": t.TempDir(),
	})}

	out, err := hubRun(t, fp)
	if !errors.Is(err, errAborted) || out.stderr != "" {
		t.Fatalf("err=%v stderr=%q", err, out.stderr)
	}

	if len(fp.notices) != 1 || !strings.Contains(fp.notices[0], "nothing installed") {
		t.Fatalf("notices = %v", fp.notices)
	}
}

func TestHubApplyFailureAfterReleaseExitsWithError(t *testing.T) {
	t.Parallel()

	hd := Deps{hub: true, state: &hubState{}}
	releasePrompter(hd, newFake(t, nil), nil)

	if !hd.state.closed {
		t.Fatal("successful release must mark the prompter closed")
	}

	hd.state.closed = false
	releasePrompter(hd, newFake(t, nil), errors.New("boom"))

	if hd.state.closed {
		t.Fatal("a recoverable dialog error must keep the prompter open")
	}
}
