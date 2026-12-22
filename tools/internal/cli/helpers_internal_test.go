package cli

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/iostreams"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func runArgs(t *testing.T, args ...string) (string, error) {
	t.Helper()

	return runD(t, testDeps(), args...)
}

func fakeHarnessWithSkill(t *testing.T) string {
	t.Helper()
	harnessRoot := t.TempDir()

	skillDir := filepath.Join(harnessRoot, "domains", "testdomain", "skills", "myskill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: myskill\ndescription: test\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(harnessRoot, "domains", "testdomain", "manifest.yaml"), []byte("name: testdomain\ndescription: test domain\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	markHarness(t, harnessRoot)

	return harnessRoot
}

const gateEnv = "AS_SKILL_TEST_GATE"

func gatedHarness(t *testing.T) string {
	t.Helper()

	root := fakeHarnessWithSkill(t)
	domain := filepath.Join(root, "domains", "gated")
	skill := filepath.Join(domain, "skills", "gated-skill")

	if err := os.MkdirAll(skill, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(skill, "SKILL.md"), []byte("---\nname: gated-skill\ndescription: test\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	manifest := "name: gated\ndescription: gated domain\nrequires_env:\n  - " + gateEnv + "\n"
	if err := os.WriteFile(filepath.Join(domain, "manifest.yaml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}

	return root
}

func markHarness(t *testing.T, root string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Join(root, "tools"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module github.com/alexeyshishin/as-skill\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, "tools", "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readOr(p string) string {
	b, _ := os.ReadFile(p)

	return string(b)
}

var (
	allGit  = []string{"git-conventional-commits", "git-pr-description", "git-release-tag"}
	allCore = []string{"advanced-search", "caveman", "memory-bank", "memory-bank-defrag"}
)

func without(l []string, drop ...string) []string {
	var out []string

	for _, s := range l {
		if !slices.Contains(drop, s) {
			out = append(out, s)
		}
	}

	return out
}

func isLink(p string) bool {
	fi, err := os.Lstat(p)

	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

func gitProject(t *testing.T, unignored ...string) string {
	t.Helper()
	p := t.TempDir()
	gitInitDir(t, p)

	for _, d := range unignored {
		writeFile(t, filepath.Join(p, d, "keep"), "x")
	}

	return p
}

func customAnswers(p, mode string, git, core []string) map[string]any {
	ans := fullAnswers(p)
	ans["mode"] = mode
	ans["customize"] = true
	ans["skills:git"] = git
	ans["skills:core"] = core

	return ans
}

func exists(p string) bool {
	_, err := os.Lstat(p)

	return err == nil
}

func fullAnswers(project string) map[string]any {
	return map[string]any{
		"project":   project,
		"domains":   []string{"git", "core"},
		"customize": false,
		"platforms": []string{"claude"},
		"mode":      "copy",
		"hooks":     []string{},
		"confirm":   true,
	}
}

func testDeps() Deps { return Deps{Interactive: func() bool { return false }} }

func runCLI(args []string) error { return Dispatch(args, testDeps()) }

type fakePrompt struct {
	t        *testing.T
	answers  map[string]any
	asked    []string
	options  map[string][]prompt.Option
	validate map[string]func([]string) error
	summary  string
	history  map[string][][]string
	descs    map[string]string
	confDef  map[string]bool
	selDef   map[string]string
	titles   map[string]string
	toggles  []prompt.Toggle
	flip     []any
}

func (f *fakePrompt) answer(id string) any {
	f.t.Helper()
	f.asked = append(f.asked, id)

	a, ok := f.answers[id]
	if !ok {
		f.t.Fatalf("unexpected prompt id %q (asked so far: %v)", id, f.asked)
	}

	if q, ok := a.(seq); ok {
		if len(q) == 0 {
			f.t.Fatalf("scripted answers for %q exhausted", id)
		}

		a = q[0]
		f.answers[id] = q[1:]
	}

	return a
}

func (f *fakePrompt) Input(id, title, _ string, _ func(string) error) (string, error) {
	a := f.answer(id)
	f.titles[id] = title

	if err, ok := a.(error); ok {
		return "", err
	}

	return a.(string), nil
}

func (f *fakePrompt) MultiSelect(id, title string, opts []prompt.Option, validate func([]string) error) ([]string, error) {
	a := f.answer(id)
	f.titles[id] = title
	f.options[id] = opts
	f.validate[id] = validate
	f.record(id, opts)

	if err, ok := a.(error); ok {
		return nil, err
	}

	return a.([]string), nil
}

func (f *fakePrompt) MultiSelectOptional(id, title string, opts []prompt.Option) ([]string, error) {
	return f.MultiSelect(id, title, opts, nil)
}

func (f *fakePrompt) Select(id, title string, opts []prompt.Option, def string) (string, error) {
	if _, scripted := f.answers[id]; !scripted && id == "preset" {
		return def, nil
	}

	a := f.answer(id)
	f.titles[id] = title
	f.options[id] = opts
	f.selDef[id] = def
	f.record(id, opts)

	if err, ok := a.(error); ok {
		return "", err
	}

	return a.(string), nil
}

func (f *fakePrompt) Confirm(id, title, desc string, def bool) (bool, error) {
	a := f.answer(id)
	f.titles[id] = title
	f.descs[id] = desc

	f.confDef[id] = def
	if id == "confirm" {
		f.summary = desc
	}

	if err, ok := a.(error); ok {
		return false, err
	}

	return a.(bool), nil
}

func (f *fakePrompt) ConfirmToggle(id, title, desc string, t prompt.Toggle) (prompt.Answer, error) {
	f.toggles = append(f.toggles, t)

	on := t.On

	if len(f.flip) > 0 {
		if v, set := f.flip[0].(bool); set {
			on = v
		}

		f.flip = f.flip[1:]
	}

	ok, err := f.Confirm(id, title, desc, true)

	return prompt.Answer{Yes: ok, On: on}, err
}

func (f *fakePrompt) wantAsked(want ...string) {
	f.t.Helper()

	if !reflect.DeepEqual(f.asked, want) {
		f.t.Fatalf("asked %v, want %v", f.asked, want)
	}
}

func (f *fakePrompt) labelOf(id, value string) string {
	for _, o := range f.options[id] {
		if o.Value == value {
			return o.Plain()
		}
	}

	return ""
}

func (f *fakePrompt) toneOf(id, value string) prompt.Tone {
	for _, o := range f.options[id] {
		if o.Value == value {
			return o.Tone
		}
	}

	return prompt.ToneNone
}

func (f *fakePrompt) selected(id string) []string {
	var out []string

	for _, o := range f.options[id] {
		if o.Selected {
			out = append(out, o.Value)
		}
	}

	return out
}

func (f *fakePrompt) record(id string, opts []prompt.Option) {
	if f.history == nil {
		f.history = map[string][][]string{}
	}

	var sel []string

	for _, o := range opts {
		if o.Selected {
			sel = append(sel, o.Value)
		}
	}

	f.history[id] = append(f.history[id], sel)
}

func newFake(t *testing.T, answers map[string]any) *fakePrompt {
	t.Helper()

	return &fakePrompt{
		t: t, answers: answers, options: map[string][]prompt.Option{}, validate: map[string]func([]string) error{},
		descs: map[string]string{}, confDef: map[string]bool{}, selDef: map[string]string{}, titles: map[string]string{},
	}
}

func enableDialog(t *testing.T, fp *fakePrompt) Deps {
	t.Helper()

	return Deps{Interactive: func() bool { return true }, Prompter: func() prompt.Prompter { return fp }}
}

type seq []any

func realHarness(t *testing.T) string {
	t.Helper()

	h, err := harness.ResolveHarnessRoot(".")
	if err != nil {
		t.Fatal(err)
	}

	return h
}

func gitInitDir(t *testing.T, dir string) {
	t.Helper()

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}

	if out, err := exec.CommandContext(context.Background(), "git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
}

type agentFixture struct {
	root, src string
}

func agentHarness(t *testing.T) agentFixture {
	t.Helper()
	hroot := fakeHarnessWithSkill(t)

	agentSrc := filepath.Join(hroot, "domains", "testdomain", "agents", "helper.md")
	if err := os.MkdirAll(filepath.Dir(agentSrc), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(agentSrc, []byte("---\nname: helper\ndescription: d\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	return agentFixture{root: hroot, src: agentSrc}
}

func installPlatforms(t *testing.T, hroot, project string, extra ...string) {
	t.Helper()

	args := append([]string{"add", "testdomain", "-y", "--harness-root", hroot, "--project", project}, extra...)
	if _, err := runArgs(t, args...); err != nil {
		t.Fatal(err)
	}
}

func doctorCmd(t *testing.T, hroot, project string, extra ...string) (string, error) {
	t.Helper()

	args := append([]string{"doctor", "--harness-root", hroot, "--project", project}, extra...)

	return runArgs(t, args...)
}

func copyFile(t *testing.T, src, dst string) {
	t.Helper()

	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(dst, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func tempHarness(t *testing.T) string {
	t.Helper()
	src := realHarness(t)
	h := filepath.Join(t.TempDir(), "harness")
	copyFile(t, filepath.Join(src, "go.mod"), filepath.Join(h, "go.mod"))
	copyFile(t, filepath.Join(src, "tools", "main.go"), filepath.Join(h, "tools", "main.go"))

	err := filepath.WalkDir(filepath.Join(src, "domains"), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(src, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(h, rel), 0o755)
		}

		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}

		copyFile(t, p, filepath.Join(h, rel))

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	return h
}

type tempInstall struct {
	h, p string
}

func installTemp(t *testing.T, mode string, names []string, extra ...string) tempInstall {
	t.Helper()
	h, p := tempHarness(t), t.TempDir()

	args := append([]string{"add"}, names...)

	args = append(args, "-y", "-p", p, "--harness-root", h)
	if mode == "copy" {
		args = append(args, "--copy")
	}

	if _, err := runArgs(t, append(args, extra...)...); err != nil {
		t.Fatal(err)
	}

	return tempInstall{h: h, p: p}
}

func noHarness(t *testing.T) Deps {
	t.Helper()

	d := testDeps()

	d.Locator = harness.Locator{Executable: func() (string, error) { return filepath.Join(t.TempDir(), "as-skill"), nil }}

	return d
}

func writeFile(t *testing.T, p, body string, mode ...os.FileMode) {
	t.Helper()

	m := os.FileMode(0o644)
	if len(mode) > 0 {
		m = mode[0]
	}

	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(p, []byte(body), m); err != nil {
		t.Fatal(err)
	}
}

type ioOut struct {
	stdout, stderr string
}

func runIO(t *testing.T, d Deps, args ...string) (ioOut, error) {
	t.Helper()

	iosBufs := iostreams.Test()
	ios, o, e := iosBufs.IO, iosBufs.Out, iosBufs.Err
	d.IO = ios
	err := Dispatch(args, d)

	return ioOut{stdout: o.String(), stderr: e.String()}, err
}

func runD(t *testing.T, d Deps, args ...string) (string, error) {
	t.Helper()
	out, err := runIO(t, d, args...)

	return out.stdout, err
}
