package cli

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/install"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

type press struct {
	key  string
	on   []string
	yes  bool
	hook func()
}

type doctorFake struct {
	*fakePrompt
	steps  []press
	answer bool
	hook   func()
	boards []prompt.Board
	pages  []prompt.Page
}

func rowText(r prompt.BoardRow) string {
	out := []string{"|" + strings.Join(r.Cells, "|") + "|"}
	for _, d := range r.Detail {
		out = append(out, d.Text)
	}

	return strings.Join(out, " ")
}

func (f *doctorFake) Board(_ string, b prompt.Board) (prompt.BoardChoice, error) {
	f.boards = append(f.boards, b)
	if len(f.steps) == 0 {
		return prompt.BoardChoice{}, prompt.ErrAborted
	}

	step := f.steps[0]
	f.steps, f.answer, f.hook = f.steps[1:], step.yes, step.hook

	for i, r := range b.Rows {
		text := rowText(r)

		if !slices.ContainsFunc(step.on, func(s string) bool { return !strings.Contains(text, s) }) {
			return prompt.BoardChoice{Key: step.key, Row: i}, nil
		}
	}

	var all []string
	for _, r := range b.Rows {
		all = append(all, rowText(r))
	}

	f.t.Fatalf("no row with %q in:\n%s", step.on, strings.Join(all, "\n"))

	return prompt.BoardChoice{}, nil
}

func (f *doctorFake) Page(_ string, p prompt.Page) (bool, error) {
	f.pages = append(f.pages, p)
	if f.hook != nil {
		f.hook()
		f.hook = nil
	}

	return p.Ask != "" && f.answer, nil
}

func (f *doctorFake) status(i int) string { return strings.Join(f.boards[i].Status, "\n") }

func (f *doctorFake) last() string { return f.status(len(f.boards) - 1) }

func (f *doctorFake) shown() string {
	var out []string

	for _, p := range f.pages {
		out = append(out, p.Title, p.Ask)
		for _, l := range p.Lines {
			out = append(out, l.Text)
		}
	}

	return strings.Join(out, "\n")
}

func (f *doctorFake) row(on ...string) string {
	b := f.boards[len(f.boards)-1]
	for _, r := range b.Rows {
		text := rowText(r)
		if !slices.ContainsFunc(on, func(s string) bool { return !strings.Contains(text, s) }) {
			return r.Cells[0]
		}
	}

	return ""
}

func browse(t *testing.T, h, p string, steps ...press) (*doctorFake, string, error) {
	t.Helper()

	f := &doctorFake{fakePrompt: newFake(t, nil), steps: steps}
	d := Deps{Interactive: func() bool { return true }, Prompter: func() prompt.Prompter { return f }}
	out, err := runD(t, d, "doctor", "--tui", "-p", p, "--harness-root", h)

	if len(f.steps) != 0 {
		t.Fatalf("unused steps %+v\n%s", f.steps, out)
	}

	return f, out, err
}

func snapshot(t *testing.T, root string) map[string]string {
	t.Helper()

	out := map[string]string{}

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(root, path)

		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, _ := os.Readlink(path)
			out[rel] = "-> " + target
		case d.IsDir():
			out[rel] = "dir"
		default:
			out[rel] = readOr(path)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

func unchanged(t *testing.T, root string, before map[string]string) {
	t.Helper()

	after := snapshot(t, root)
	if maps.Equal(before, after) {
		return
	}

	for k, v := range before {
		if after[k] != v {
			t.Errorf("%s changed or removed", k)
		}
	}

	for k := range after {
		if _, ok := before[k]; !ok {
			t.Errorf("%s appeared", k)
		}
	}
}

type env struct {
	t    *testing.T
	h, p string
}

func newEnv(t *testing.T) env {
	t.Helper()

	return env{t: t, h: goldenHarness(t), p: t.TempDir()}
}

func (e env) add(args ...string) {
	e.t.Helper()

	all := append(append([]string{"add"}, args...), "-y", "-p", e.p, "--harness-root", e.h)
	if _, err := runArgs(e.t, all...); err != nil {
		e.t.Fatal(err)
	}
}

func (e env) remove(args ...string) {
	e.t.Helper()

	all := append(append([]string{"remove"}, args...), "-y", "-p", e.p, "--harness-root", e.h)
	if _, err := runArgs(e.t, all...); err != nil {
		e.t.Fatal(err)
	}
}

func (e env) at(rel string) string { return filepath.Join(e.p, filepath.FromSlash(rel)) }

func (e env) src(rel string) string { return filepath.Join(e.h, "domains", filepath.FromSlash(rel)) }

func (e env) lock() *lockfile.Lockfile {
	e.t.Helper()

	l, err := lockfile.Load(e.p)
	if err != nil {
		e.t.Fatal(err)
	}

	return l
}

func (e env) entry(kind lockfile.Kind, name, rel string) lockfile.Entry {
	e.t.Helper()

	l := e.lock()
	for i := range l.Entries {
		if x := l.Entries[i]; x.Kind == kind && x.Name == name && x.Path == e.at(rel) {
			return x
		}
	}

	e.t.Fatalf("no row %s %q %s in %+v", kind, name, rel, l.Entries)

	return lockfile.Entry{}
}

func (e env) editLock(edit func(*lockfile.Entry)) {
	e.t.Helper()

	l := e.lock()
	for i := range l.Entries {
		edit(&l.Entries[i])
	}

	if err := l.Save(e.p); err != nil {
		e.t.Fatal(err)
	}
}

const upstream = "---\nname: alpha-one\ndescription: upstream\n---\nnew body\n"

func kindRow(dir string) []string { return []string{"|alpha|skills||copy|", "|" + dir + "|"} }

func TestDoctorTUINeedsTerminal(t *testing.T) {
	t.Setenv("CI", "1")

	e := newEnv(t)
	e.add("alpha", "--copy")

	before := snapshot(t, e.p)

	for name, d := range map[string]Deps{"no tty": testDeps(), "CI": {}} {
		out, err := runIO(t, d, "doctor", "--tui", "-p", e.p, "--harness-root", e.h)
		if err == nil || err.Error() != "doctor: --tui needs an interactive terminal" || out.stdout != "" {
			t.Errorf("%s: err=%v stdout=%q", name, err, out.stdout)
		}
	}

	unchanged(t, e.p, before)
}

func TestDoctorTUIRefreshKindRow(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	e.add("alpha", "beta", "--copy")
	writeFile(t, e.at(".claude/skills/mine/SKILL.md"), "foreign")
	writeFile(t, e.at(".claude/skills/alpha-one/SKILL.md"), "hand edit\n")
	writeFile(t, e.at(".claude/skills/alpha-one/extra.md"), "extra")
	writeFile(t, e.src("alpha/skills/alpha-one/SKILL.md"), upstream)
	writeFile(t, e.src("alpha/skills/alpha-three/SKILL.md"), strings.Replace(upstream, "alpha-one", "alpha-three", 1))

	old := e.entry("skills", "", ".claude/skills")
	others := e.lock().Entries
	before := snapshot(t, e.p)
	row := kindRow(".claude/skills")

	f, out, err := browse(t, e.h, e.p, press{key: "r", on: row})
	unchanged(t, e.p, before)

	if err == nil || !strings.Contains(f.last(), "not refreshed") {
		t.Fatalf("declined refresh: %v %q\n%s", err, f.last(), out)
	}

	for _, want := range []string{
		"local edits will be lost", "modify .claude/skills/alpha-one/SKILL.md", "delete .claude/skills/alpha-one/extra.md",
		"Refresh this row?",
	} {
		if !strings.Contains(f.shown(), want) {
			t.Errorf("confirm page misses %q:\n%s", want, f.shown())
		}
	}

	if strings.Contains(f.shown(), "alpha-two") {
		t.Errorf("unchanged item listed:\n%s", f.shown())
	}

	f, out, err = browse(t, e.h, e.p, press{key: "r", on: row, yes: true})
	if err == nil {
		t.Fatalf("the foreign skill must still fail doctor: %v\n%s", err, out)
	}

	if f.row(row...) != "OK" || !strings.Contains(out, "1 failed") || !strings.HasPrefix(out, "doctor: ") {
		t.Fatalf("row %q\n%s", f.row(row...), out)
	}

	got := snapshot(t, e.p)
	if got[".claude/skills/alpha-one/SKILL.md"] != upstream || got[".claude/skills/mine/SKILL.md"] != "foreign" {
		t.Fatalf("content: %v", got)
	}

	for k := range got {
		if strings.Contains(k, "extra.md") || strings.Contains(k, "alpha-three") || strings.Contains(k, ".as-skill-stage") {
			t.Errorf("unexpected %s", k)
		}
	}

	now := e.entry("skills", "", ".claude/skills")
	if !now.InstalledAt.Equal(old.InstalledAt) || !slices.Equal(now.Items, old.Items) ||
		!slices.Equal(now.Platforms, old.Platforms) || now.SHA256 == old.SHA256 {
		t.Fatalf("row %+v was %+v", now, old)
	}

	for i, x := range e.lock().Entries {
		if x.Path != now.Path && x.SHA256 != others[i].SHA256 {
			t.Errorf("other row changed: %+v", x)
		}
	}
}

func TestDoctorTUIRefreshNamedRowAndSharedRow(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	e.add("alpha", "--copy")
	e.add("alpha-one", "--copy")
	writeFile(t, e.at(".claude/skills/alpha-one/SKILL.md"), "hand edit\n")

	named := []string{"|alpha|skill|alpha-one|copy|"}

	f, out, err := browse(t, e.h, e.p, press{key: "r", on: named, yes: true})
	if err != nil || f.row(named...) != "OK" || f.row(kindRow(".claude/skills")...) != "OK" {
		t.Fatalf("%v named=%q kind=%q\n%s", err, f.row(named...), f.row(kindRow(".claude/skills")...), out)
	}

	writeFile(t, e.src("alpha/skills/alpha-one/SKILL.md"), upstream)
	writeFile(t, e.at(".claude/skills/alpha-one/SKILL.md"), "hand edit\n")

	kind := kindRow(".claude/skills")

	f, out, err = browse(t, e.h, e.p, press{key: "r", on: named, yes: true})
	if err == nil || readOr(e.at(".claude/skills/alpha-one/SKILL.md")) != upstream || f.row(named...) != "OK" ||
		f.row(kind...) != "DRIFTED" {
		t.Fatalf("a row that was already dirty is not re-recorded: %v %q\n%s", err, f.row(kind...), out)
	}

	f, out, err = browse(t, e.h, e.p, press{key: "r", on: kind, yes: true})
	if err != nil || f.row(kind...) != "OK" || !strings.Contains(f.shown(), "only the lockfile record is updated") {
		t.Fatalf("%v %q\n%s", err, f.last(), out)
	}
}

func TestDoctorTUIRefreshKeepsCleanSharedRowClean(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	e.add("alpha", "--copy")
	writeFile(t, e.src("alpha/skills/alpha-one/SKILL.md"), upstream)
	e.add("alpha-one", "--copy")

	named, kind := []string{"|alpha|skill|alpha-one|copy|"}, kindRow(".claude/skills")

	writeFile(t, e.src("alpha/skills/alpha-one/SKILL.md"), upstream+"more\n")
	writeFile(t, e.at(".claude/skills/alpha-one/SKILL.md"), "hand edit\n")
	e.editLock(func(x *lockfile.Entry) {
		if x.Kind == "skills" {
			sum, err := fsys.HashNames(x.Path, x.Items)
			if err != nil {
				t.Fatal(err)
			}

			x.SHA256 = sum
		}
	})

	f, out, err := browse(t, e.h, e.p, press{key: "r", on: named, yes: true})
	if err != nil || f.row(named...) != "OK" || f.row(kind...) != "OK" {
		t.Fatalf("%v named=%q kind=%q\n%s", err, f.row(named...), f.row(kind...), out)
	}
}

func TestDoctorTUIRefreshRefusals(t *testing.T) {
	t.Parallel()

	row := kindRow(".claude/skills")

	for name, tc := range map[string]struct {
		breakIt func(t *testing.T, e env)
		reason  string
	}{
		"source gone": {func(t *testing.T, e env) {
			t.Helper()

			if err := os.RemoveAll(e.src("alpha/skills/alpha-one")); err != nil {
				t.Fatal(err)
			}
		}, "is gone"},
		"source symlink escapes harness": {func(t *testing.T, e env) {
			t.Helper()

			outside := filepath.Join(t.TempDir(), "secret")
			writeFile(t, outside, "secret")

			if err := os.Symlink(outside, e.src("alpha/skills/alpha-one/leak")); err != nil {
				t.Fatal(err)
			}
		}, "outside the harness root"},
		"source empty": {func(t *testing.T, e env) {
			t.Helper()

			for _, n := range []string{"SKILL.md", "README.md"} {
				if err := os.Remove(e.src("alpha/skills/alpha-one/" + n)); err != nil {
					t.Fatal(err)
				}
			}
		}, "is empty"},
		"source outside harness": {func(t *testing.T, e env) {
			t.Helper()

			other := t.TempDir()
			writeFile(t, filepath.Join(other, "alpha-one", "SKILL.md"), "planted")
			writeFile(t, filepath.Join(other, "alpha-two", "SKILL.md"), "planted")
			e.editLock(func(x *lockfile.Entry) {
				if x.Kind == "skills" {
					x.Source = other
				}
			})
		}, "outside the harness checkout"},
		"item escapes the row": {func(t *testing.T, e env) {
			t.Helper()

			e.editLock(func(x *lockfile.Entry) {
				if x.Kind == "skills" {
					x.Items = append(x.Items, "../rules")
				}
			})
		}, "not a plain name"},
		"no item list": {func(t *testing.T, e env) {
			t.Helper()

			e.editLock(func(x *lockfile.Entry) {
				if x.Kind == "skills" {
					x.Items = nil
				}
			})
		}, "no recorded item list"},
		"item replaced by a symlink": {func(t *testing.T, e env) {
			t.Helper()

			if err := os.RemoveAll(e.at(".claude/skills/alpha-two")); err != nil {
				t.Fatal(err)
			}

			if err := os.Symlink(t.TempDir(), e.at(".claude/skills/alpha-two")); err != nil {
				t.Fatal(err)
			}
		}, "is a symlink"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			e := newEnv(t)
			e.add("alpha", "--copy")
			writeFile(t, e.at(".claude/skills/alpha-one/SKILL.md"), "hand edit\n")
			tc.breakIt(t, e)

			before := snapshot(t, e.p)

			f, _, _ := browse(t, e.h, e.p, press{key: "r", on: row, yes: true})

			unchanged(t, e.p, before)

			if !strings.Contains(f.last(), tc.reason) {
				t.Fatalf("reason %q, want %q", f.last(), tc.reason)
			}
		})
	}
}

func TestDoctorTUIRefusesPathOutsideProject(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	e.add("alpha", "--copy")

	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "alpha-one", "SKILL.md"), "precious")
	writeFile(t, filepath.Join(outside, "alpha-two", "SKILL.md"), "precious")
	e.editLock(func(x *lockfile.Entry) {
		if x.Kind == "skills" {
			x.Path = outside
		}
	})

	project, away := snapshot(t, e.p), snapshot(t, outside)
	row := []string{"|alpha|skills||copy|"}

	f, _, _ := browse(t, e.h, e.p, press{key: "r", on: row, yes: true}, press{key: "d", on: row})

	unchanged(t, e.p, project)
	unchanged(t, outside, away)

	for _, i := range []int{1, 2} {
		if !strings.Contains(f.status(i), "outside the project") {
			t.Errorf("board %d: %q", i, f.status(i))
		}
	}

	if len(f.pages) != 0 {
		t.Errorf("no page expected:\n%s", f.shown())
	}
}

func TestDoctorTUIWithoutHarness(t *testing.T) {
	e := newEnv(t)
	e.add("alpha", "--copy")
	writeFile(t, e.at(".claude/skills/alpha-one/SKILL.md"), "hand edit\n")
	t.Chdir(t.TempDir())

	row := kindRow(".claude/skills")
	f := &doctorFake{fakePrompt: newFake(t, nil), steps: []press{{key: "r", on: row, yes: true}, {key: "d", on: row}}}
	d := noHarness(t)
	d.Interactive = func() bool { return true }
	d.Prompter = func() prompt.Prompter { return f }
	before := snapshot(t, e.p)

	if _, err := runD(t, d, "doctor", "--tui", "-p", e.p); err == nil {
		t.Fatal("drift must keep the exit code non-zero")
	}

	unchanged(t, e.p, before)

	if !strings.Contains(f.status(1), "harness checkout not found") || !strings.Contains(f.status(2), "harness checkout not found") {
		t.Fatalf("%q %q", f.status(1), f.status(2))
	}
}

func TestDoctorTUIRefreshChangedUnderTheList(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	e.add("alpha", "--copy")
	writeFile(t, e.at(".claude/skills/alpha-one/SKILL.md"), "hand edit\n")

	late := e.at(".claude/skills/alpha-one/late.md")

	f, _, _ := browse(t, e.h, e.p, press{
		key: "r", on: kindRow(".claude/skills"), yes: true, hook: func() { writeFile(t, late, "written while reading") },
	})

	if readOr(late) != "written while reading" || !strings.Contains(f.last(), "files changed") {
		t.Fatalf("late file must survive: %q", f.last())
	}
}

func TestDoctorTUIDisabledKeys(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	e.add("alpha", "--copy")
	e.add("beta")
	writeFile(t, e.at(".claude/skills/mine/SKILL.md"), "foreign")

	before := snapshot(t, e.p)
	steps := []press{
		{key: "d", on: []string{"|UNTRACKED|"}},
		{key: "r", on: []string{"|UNTRACKED|"}},
		{key: "r", on: kindRow(".claude/skills")},
		{key: "f", on: kindRow(".claude/skills")},
		{key: "d", on: []string{"|beta|", "|link|"}},
		{key: "r", on: []string{"|beta|", "|link|"}},
	}
	reasons := []string{"untracked", "untracked", "nothing to refresh", "DUPLICATE-SKILL rows only", "link row", "link row"}

	f, _, _ := browse(t, e.h, e.p, steps...)

	for i, want := range reasons {
		if got := f.status(i + 1); !strings.Contains(got, want) || strings.Contains(got, "\n") {
			t.Errorf("step %d: %q, want %q", i, got, want)
		}
	}

	unchanged(t, e.p, before)
}

func TestDoctorTUIDiff(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	e.add("alpha", "--copy")
	writeFile(t, e.at(".claude/skills/alpha-one/SKILL.md"), "local \x1b[31mred\x1b[0m\n")
	writeFile(t, e.at(".claude/skills/alpha-one/blob.bin"), "a\x00b")
	writeFile(t, e.at(".claude/skills/alpha-one/big.txt"), strings.Repeat("x\n", 200_000))
	writeFile(t, e.at(".claude/skills/mine/SKILL.md"), "foreign")

	if err := os.Symlink(t.TempDir(), e.at(".claude/skills/alpha-one/link")); err != nil {
		t.Fatal(err)
	}

	before := snapshot(t, e.p)

	f, _, _ := browse(t, e.h, e.p, press{key: "d", on: kindRow(".claude/skills")})

	unchanged(t, e.p, before)

	page := f.shown()
	for _, want := range []string{
		"--- project/.claude/skills/alpha-one/SKILL.md", "+++ harness/domains/alpha/skills/alpha-one/SKILL.md",
		"-local [31mred[0m", "+body one", "binary files differ", "too large to diff", "not followed",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("diff misses %q:\n%.3000s", want, page)
		}
	}

	if strings.Contains(page, "\x1b") || strings.Contains(page, "mine") || strings.Contains(page, "README.md") {
		t.Errorf("control chars, foreign or unchanged files in diff:\n%.3000s", page)
	}
}

func TestDoctorTUIRenderMatrix(t *testing.T) {
	t.Parallel()

	const (
		toml   = ".codex/agents/alpha-agent.toml"
		cursor = ".cursor/agents/alpha-agent.md"
		mdc    = ".cursor/rules/alpha-rule.mdc"
		stub   = "Read `.agents/prompts/alpha-agent.md` and follow it exactly"
	)

	type check struct{ path, want string }

	for name, tc := range map[string]struct {
		installs [][]string
		oldLock  bool
		checks   []check
	}{
		"codex link":  {[][]string{{"-a", "codex"}}, false, []check{{toml, stub}}},
		"codex copy":  {[][]string{{"-a", "codex", "--copy"}}, false, []check{{toml, "fresh body"}}},
		"cursor copy": {[][]string{{"-a", "cursor", "--copy"}}, false, []check{{cursor, "fresh body"}, {mdc, "# fresh rule"}}},
		"cursor link": {
			[][]string{{"-a", "cursor"}},
			false,
			[]check{{cursor, stub}, {mdc, "Follow the rule in `.agents/rules/alpha-rule.md`."}},
		},
		"old mixed rows": {
			[][]string{{"-a", "codex"}, {"-a", "cursor", "--copy"}},
			true,
			[]check{{toml, stub}, {cursor, "fresh body"}, {mdc, "# fresh rule"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			e := newEnv(t)
			for _, args := range tc.installs {
				e.add(append([]string{"alpha"}, args...)...)
			}

			if tc.oldLock {
				e.editLock(func(x *lockfile.Entry) { x.RenderMode = "" })
			}

			e.unchangedSinceAdd()

			writeFile(t, e.src("alpha/agents/alpha-agent.md"), "---\nname: alpha-agent\ndescription: changed\n---\nfresh body\n")
			writeFile(t, e.src("alpha/rules/alpha-rule.md"), "# fresh rule\n")

			for _, c := range tc.checks {
				row := []string{"|render|", "|" + c.path + "|"}
				old := e.entry(kindOf(c.path), sourceName(c.path), c.path)

				f, _, _ := browse(t, e.h, e.p, press{key: "r", on: row, yes: true})
				if f.row(row...) != "OK" || !strings.Contains(readOr(e.at(c.path)), c.want) {
					t.Fatalf("%s: %q status %q\n%s", c.path, f.last(), f.row(row...), readOr(e.at(c.path)))
				}

				now := e.entry(kindOf(c.path), sourceName(c.path), c.path)
				if !slices.Equal(now.Platforms, old.Platforms) || now.RenderMode == "" || !now.InstalledAt.Equal(old.InstalledAt) {
					t.Fatalf("row %+v was %+v", now, old)
				}
			}
		})
	}
}

func (e env) unchangedSinceAdd() {
	e.t.Helper()

	lock := e.lock()
	in := &install.Installer{HarnessRoot: e.h, ProjectRoot: e.p, Lock: lock}

	for i := range lock.Entries {
		x := lock.Entries[i]
		if x.Mode != lockfile.ModeRender && x.Mode != lockfile.ModeCopy {
			continue
		}

		changes, err := in.Changes(x)
		if err != nil || len(changes) != 0 {
			e.t.Errorf("%s right after add: %d changes, %v", x.Path, len(changes), err)
		}
	}
}

func kindOf(path string) lockfile.Kind {
	if strings.HasSuffix(path, ".mdc") {
		return lockfile.KindRules
	}

	return lockfile.KindAgents
}

func sourceName(path string) string {
	if strings.HasSuffix(path, ".mdc") {
		return "alpha-rule.md"
	}

	return "alpha-agent.md"
}

func TestDoctorTUIRenderDriftedAndRefused(t *testing.T) {
	t.Parallel()

	const toml = ".codex/agents/alpha-agent.toml"

	row := []string{"|render|", "|" + toml + "|"}

	e := newEnv(t)
	e.add("alpha", "-a", "codex", "--copy")

	original := readOr(e.at(toml))
	writeFile(t, e.at(toml), original+"# hand edit\n")

	f, out, _ := browse(t, e.h, e.p, press{key: "d", on: row}, press{key: "r", on: row, yes: true})
	if readOr(e.at(toml)) != original || !strings.Contains(f.shown(), "local edits will be lost") ||
		!strings.Contains(f.shown(), "-# hand edit") {
		t.Fatalf("%q\n%s\n%s", f.last(), f.shown(), out)
	}

	writeFile(t, e.at(toml), original+"# hand edit\n")
	writeFile(t, e.src("alpha/agents/alpha-agent.md"), "---\nname: other-name\ndescription: d\n---\nx\n")

	before := snapshot(t, e.p)
	f, _, _ = browse(t, e.h, e.p, press{key: "r", on: row, yes: true})

	unchanged(t, e.p, before)

	if !strings.Contains(f.last(), "renamed upstream") {
		t.Fatalf("%q", f.last())
	}

	if err := os.Remove(e.src("alpha/agents/alpha-agent.md")); err != nil {
		t.Fatal(err)
	}

	f, _, _ = browse(t, e.h, e.p, press{key: "r", on: row, yes: true})

	unchanged(t, e.p, before)

	if !strings.Contains(f.last(), "is gone") {
		t.Fatalf("%q", f.last())
	}
}

func TestDoctorTUIRefreshRefusesUnclearRenderMode(t *testing.T) {
	t.Parallel()

	const toml = ".codex/agents/alpha-agent.toml"

	e := newEnv(t)
	e.add("alpha", "-a", "codex")
	e.editLock(func(x *lockfile.Entry) {
		x.RenderMode = ""
		if x.Kind == lockfile.KindPrompts {
			x.Platforms = []string{"claude"}
		}
	})
	writeFile(t, e.src("alpha/agents/alpha-agent.md"), "---\nname: alpha-agent\ndescription: changed\n---\nx\n")

	before := snapshot(t, e.p)
	f, _, _ := browse(t, e.h, e.p, press{key: "r", on: []string{"|render|", "|" + toml + "|"}, yes: true})

	unchanged(t, e.p, before)

	if !strings.Contains(f.last(), "cannot tell") {
		t.Fatalf("%q", f.last())
	}
}

func skillDup(name string) []string { return []string{"|DUPLICATE-SKILL|", "|" + name + "|"} }

func TestDoctorTUIDedupeNamedCopy(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	e.add("alpha", "beta", "-a", "cursor", "--copy")
	e.add("alpha", "-a", "claude", "--copy")
	writeFile(t, e.at(".agents/skills/mine/SKILL.md"), "foreign")
	writeFile(t, e.at(".agents/skills/alpha-one/SKILL.md"), "hand edit\n")

	before := snapshot(t, e.p)

	f, _, _ := browse(t, e.h, e.p, press{key: "f", on: skillDup("alpha-one")})

	unchanged(t, e.p, before)

	if strings.Contains(f.shown(), "alpha-one.:") || strings.Contains(f.shown(), "duplicate alpha-one.") {
		t.Errorf("stray dot after the skill name:\n%s\n%s", f.shown(), f.last())
	}

	for _, want := range []string{
		"local edits will be lost", "delete .agents/skills/alpha-one/SKILL.md", "kept: .claude/skills/alpha-one",
		"Delete these files?",
	} {
		if !strings.Contains(f.shown(), want) {
			t.Errorf("confirm misses %q:\n%s", want, f.shown())
		}
	}

	f, out, _ := browse(t, e.h, e.p, press{key: "f", on: skillDup("alpha-one"), yes: true})

	got := snapshot(t, e.p)
	if _, still := got[".agents/skills/alpha-one"]; still {
		t.Fatalf("not removed: %q\n%s", f.last(), out)
	}

	for _, keep := range []string{
		".agents/skills/mine/SKILL.md", ".agents/skills/alpha-two/SKILL.md", ".agents/skills/beta-one/SKILL.md",
		".claude/skills/alpha-one/SKILL.md", ".claude/skills/alpha-two/SKILL.md",
	} {
		if got[keep] != before[keep] {
			t.Errorf("%s did not survive", keep)
		}
	}

	survivor := e.entry("skills", "", ".claude/skills")
	if !slices.Equal(survivor.Platforms, []string{"claude", "cursor"}) {
		t.Errorf("platforms not united: %v", survivor.Platforms)
	}
}

func TestDoctorTUIDedupeKindRow(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	e.add("alpha", "-a", "claude,cursor", "--copy")
	e.add("alpha", "-a", "codex", "--copy")
	e.remove("alpha", "-a", "claude")
	writeFile(t, e.at(".claude/skills/mine/SKILL.md"), "foreign")

	f, out, _ := browse(t, e.h, e.p, press{key: "f", on: skillDup("alpha-one"), yes: true})

	got := snapshot(t, e.p)
	if _, still := got[".claude/skills/alpha-one"]; still {
		t.Fatalf("not removed: %q\n%s", f.last(), out)
	}

	if got[".claude/skills/alpha-two/SKILL.md"] == "" || got[".claude/skills/mine/SKILL.md"] != "foreign" ||
		got[".agents/skills/alpha-one/SKILL.md"] == "" {
		t.Fatalf("collateral damage: %v", got)
	}

	row := e.entry("skills", "", ".claude/skills")
	if !slices.Equal(row.Items, []string{"alpha-two"}) || f.row(kindRow(".claude/skills")...) != "OK" {
		t.Fatalf("kind row %+v %q", row, f.row(kindRow(".claude/skills")...))
	}

	if _, out, err := browse(t, e.h, e.p, press{key: "f", on: skillDup("alpha-two"), yes: true}); exists(e.at(".claude/skills/alpha-two")) {
		t.Fatalf("second dedupe: %v\n%s", err, out)
	}

	for _, x := range e.lock().Entries {
		if x.Path == e.at(".claude/skills") {
			t.Errorf("empty kind row kept: %+v", x)
		}
	}

	if readOr(e.at(".claude/skills/mine/SKILL.md")) != "foreign" {
		t.Error("foreign skill lost")
	}
}

func TestDoctorTUIDedupeRefusals(t *testing.T) {
	t.Parallel()

	t.Run("every dir needed", func(t *testing.T) {
		t.Parallel()

		e := newEnv(t)
		e.add("alpha", "-a", "claude,codex,cursor", "--copy")

		before := snapshot(t, e.p)
		f, _, _ := browse(t, e.h, e.p, press{key: "f", on: skillDup("alpha-one"), yes: true})

		unchanged(t, e.p, before)

		for _, want := range []string{".agents/skills is needed by codex", ".claude/skills is needed by claude, cursor"} {
			if !strings.Contains(f.last(), want) {
				t.Errorf("reason %q misses %q", f.last(), want)
			}
		}
	})

	t.Run("foreign duplicate", func(t *testing.T) {
		t.Parallel()

		e := newEnv(t)
		e.add("alpha", "-a", "claude,cursor", "--copy")
		writeFile(t, e.at(".agents/skills/alpha-one/SKILL.md"), "foreign")

		before := snapshot(t, e.p)
		f, _, _ := browse(t, e.h, e.p, press{key: "f", on: skillDup("alpha-one"), yes: true})

		unchanged(t, e.p, before)

		if !strings.Contains(f.last(), "not tracked by as-skill") {
			t.Fatalf("%q", f.last())
		}
	})

	t.Run("survivor lost its SKILL.md", func(t *testing.T) {
		t.Parallel()

		e := newEnv(t)
		e.add("alpha", "-a", "cursor", "--copy")
		e.add("alpha", "-a", "claude", "--copy")

		if err := os.Remove(e.at(".claude/skills/alpha-one/SKILL.md")); err != nil {
			t.Fatal(err)
		}

		before := snapshot(t, e.p)
		f, _, _ := browse(t, e.h, e.p, press{key: "f", on: skillDup("alpha-one"), yes: true})

		unchanged(t, e.p, before)

		if !strings.Contains(f.last(), "has no SKILL.md") {
			t.Fatalf("%q", f.last())
		}
	})
}

func TestDoctorTUIDedupeLinks(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	e.add("alpha", "-a", "cursor")
	e.add("alpha", "-a", "claude")

	harness := snapshot(t, e.h)

	f, out, err := browse(t, e.h, e.p, press{key: "f", on: skillDup("alpha-one"), yes: true})

	unchanged(t, e.h, harness)

	if exists(e.at(".agents/skills/alpha-one")) || !isLink(e.at(".claude/skills/alpha-one")) {
		t.Fatalf("%v %q\n%s", err, f.last(), out)
	}
}

func TestDoctorTUIRefreshHooksRow(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	writeFile(t, e.src("alpha/hooks/README.md"), "docs")
	e.add("alpha", "--copy")

	if err := os.Chmod(e.src("alpha/hooks/gate.sh"), 0o644); err != nil {
		t.Fatal(err)
	}

	writeFile(t, e.at(".claude/hooks/gate.sh"), "hand edit\n")

	row := []string{"|alpha|hooks||copy|"}

	f, out, err := browse(t, e.h, e.p, press{key: "r", on: row, yes: true})

	fi, serr := os.Stat(e.at(".claude/hooks/gate.sh"))
	if err != nil || serr != nil || fi.Mode().Perm()&0o111 == 0 || f.row(row...) != "OK" {
		t.Fatalf("%v %v %q\n%s", err, serr, f.last(), out)
	}

	if exists(e.at(".claude/hooks/README.md")) {
		t.Fatal("README must stay skipped")
	}
}

func TestDoctorTUIRenderGuards(t *testing.T) {
	t.Parallel()

	const toml = ".codex/agents/alpha-agent.toml"

	row := []string{"|render|", "|" + toml + "|"}

	for name, tc := range map[string]struct {
		breakIt func(t *testing.T, e env, away string)
		reason  string
	}{
		"dir symlinked outside the project": {func(t *testing.T, e env, away string) {
			t.Helper()

			if err := os.Rename(e.at(".codex/agents"), filepath.Join(away, "agents")); err != nil {
				t.Fatal(err)
			}

			if err := os.Symlink(filepath.Join(away, "agents"), e.at(".codex/agents")); err != nil {
				t.Fatal(err)
			}
		}, "outside the project"},
		"source outside the harness": {func(t *testing.T, e env, away string) {
			t.Helper()

			planted := filepath.Join(away, "alpha-agent.md")
			writeFile(t, planted, "---\nname: alpha-agent\ndescription: planted\n---\nplanted\n")
			e.editLock(func(x *lockfile.Entry) {
				if x.Name == "alpha-agent.md" {
					x.Source = planted
				}
			})
		}, "outside the harness checkout"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			e, away := newEnv(t), t.TempDir()
			e.add("alpha", "-a", "codex", "--copy")
			writeFile(t, e.at(toml), "hand edit\n")
			tc.breakIt(t, e, away)

			project, outside := snapshot(t, e.p), snapshot(t, away)

			f, _, _ := browse(t, e.h, e.p, press{key: "r", on: row, yes: true}, press{key: "d", on: row})

			unchanged(t, e.p, project)
			unchanged(t, away, outside)

			if !strings.Contains(f.status(1), tc.reason) || !strings.Contains(f.status(2), tc.reason) {
				t.Fatalf("%q %q, want %q", f.status(1), f.status(2), tc.reason)
			}
		})
	}
}

func TestDoctorTUIPlatformFilterAndTones(t *testing.T) {
	t.Parallel()

	e := newEnv(t)
	e.add("alpha", "-a", "claude,codex,cursor", "--copy")
	writeFile(t, e.at(".claude/skills/alpha-one/SKILL.md"), "hand edit\n")

	tones := func(args ...string) (map[string]prompt.Tone, error) {
		f := &doctorFake{fakePrompt: newFake(t, nil)}
		d := Deps{Interactive: func() bool { return true }, Prompter: func() prompt.Prompter { return f }}

		all := append([]string{"doctor", "--tui", "-p", e.p, "--harness-root", e.h}, args...)
		_, err := runD(t, d, all...)

		out := map[string]prompt.Tone{}
		for _, r := range f.boards[0].Rows {
			out[r.Cells[0]+" "+r.Cells[len(r.Cells)-1]] = r.Tone
		}

		return out, err
	}

	all, err := tones()
	if err == nil {
		t.Fatal("drift must fail")
	}

	for row, tone := range map[string]prompt.Tone{
		"DRIFTED .claude/skills":                         prompt.ToneBad,
		"OK .claude/agents":                              prompt.ToneGood,
		"DUPLICATE-SKILL .agents/skills, .claude/skills": prompt.ToneWarn,
	} {
		if all[row] != tone {
			t.Errorf("%q: tone %v, want %v in %v", row, all[row], tone, all)
		}
	}

	codex, err := tones("-a", "codex")
	if err != nil || codex["OK .agents/skills/alpha-one"] != prompt.ToneGood {
		t.Fatalf("codex rows: %v %v", err, codex)
	}

	for row := range codex {
		if strings.HasPrefix(row, "OK .claude/") || strings.HasPrefix(row, "DRIFTED ") {
			t.Errorf("claude-only row shown under -a codex: %q", row)
		}
	}
}
