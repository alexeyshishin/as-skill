package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

type toggleFake struct {
	*treeFake
	off bool
}

func (f *toggleFake) Page(id string, pg prompt.Page) (bool, error) {
	if pg.Toggle != nil && f.off {
		pg.Toggle.On = false
	}

	return f.treeFake.Page(id, pg)
}

const ignoreBody = "node_modules\r\n/.claude\r\n# mine\r\n/.as-skill\r\n/.other\r\n"

type ignoreFixture struct {
	in      tempInstall
	domains []string
	path    string
}

func ignoreProject(t *testing.T, recorded ...string) ignoreFixture {
	t.Helper()

	in := codeLink(t)
	path := filepath.Join(in.p, ".gitignore")

	var domains []string

	if err := os.WriteFile(path, []byte(ignoreBody), 0o644); err != nil {
		t.Fatal(err)
	}

	lf, err := lockfile.Load(in.p)
	if err != nil {
		t.Fatal(err)
	}

	lf.RecordIgnores(recorded)

	if err := lf.Save(in.p); err != nil {
		t.Fatal(err)
	}

	for i := range lf.Entries {
		if d := lf.Entries[i].Domain; !slices.Contains(domains, d) {
			domains = append(domains, d)
		}
	}

	return ignoreFixture{in: in, domains: domains, path: path}
}

func removeAll(t *testing.T, in tempInstall, domains []string, off bool) *toggleFake {
	t.Helper()

	fp := &toggleFake{treeFake: newTreeFake(t, map[string]any{"project": in.p, "remove": domains, "confirm": true}), off: off}

	if _, err := runIO(t, treeDeps(fp), "remove", "--harness-root", in.h); err != nil {
		t.Fatal(err)
	}

	return fp
}

func TestRemoveTreeDropsRecordedIgnoreLinesOnly(t *testing.T) {
	t.Parallel()

	fx := ignoreProject(t, "/.claude", "/.as-skill", "/.gone")
	fp := removeAll(t, fx.in, fx.domains, false)

	got, err := os.ReadFile(fx.path)
	if err != nil {
		t.Fatal(err)
	}

	if want := "node_modules\r\n/.claude\r\n# mine\r\n/.other\r\n"; string(got) != want {
		t.Fatalf("got %q want %q", got, want)
	}

	pg := fp.pages["confirm"]
	if pg.Toggle == nil || !strings.Contains(strings.Join(pg.Toggle.Lines, "\n"), "- /.as-skill") {
		t.Fatalf("toggle = %+v", pg.Toggle)
	}
}

func TestRemoveTreeIgnoreToggleOffLeavesFile(t *testing.T) {
	t.Parallel()

	fx := ignoreProject(t, "/.claude", "/.as-skill")
	removeAll(t, fx.in, fx.domains, true)

	got, err := os.ReadFile(fx.path)
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != ignoreBody {
		t.Fatalf("file changed: %q", got)
	}
}

func TestRemoveTreeUnrecordedIgnoresStay(t *testing.T) {
	t.Parallel()

	fx := ignoreProject(t)
	fp := removeAll(t, fx.in, fx.domains, false)

	got, err := os.ReadFile(fx.path)
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != ignoreBody {
		t.Fatalf("file changed: %q", got)
	}

	if fp.pages["confirm"].Toggle != nil {
		t.Fatal("toggle offered with nothing recorded")
	}
}

func TestRemoveYesNeverEditsGitignore(t *testing.T) {
	t.Parallel()

	fx := ignoreProject(t, "/.claude", "/.as-skill")

	args := append([]string{"remove"}, fx.domains...)
	args = append(args, "-y", "-p", fx.in.p, "--harness-root", fx.in.h)

	if _, err := runArgs(t, args...); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(fx.path)
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != ignoreBody {
		t.Fatalf("file changed: %q", got)
	}
}

func TestRemoveTreePartialRemovalKeepsIgnores(t *testing.T) {
	t.Parallel()

	fx := ignoreProject(t, "/.claude", "/.as-skill")
	removeAll(t, fx.in, []string{"hook:code/test-gate.sh"}, false)

	got, err := os.ReadFile(fx.path)
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != ignoreBody {
		t.Fatalf("rows remain, file changed: %q", got)
	}
}

func TestRemoveTreeIgnorePreviewWritesNothing(t *testing.T) {
	t.Parallel()

	fx := ignoreProject(t, "/.claude", "/.as-skill")
	fp := newTreeFake(t, map[string]any{"project": fx.in.p, "remove": prompt.ErrAborted})

	if _, err := runIO(t, treeDeps(fp), "remove", "--harness-root", fx.in.h); !strings.Contains(err.Error(), "abort") {
		t.Fatalf("err = %v", err)
	}

	before := snapshotDir(t, fx.in.p)
	if _, ok := before[".gitignore"]; !ok {
		t.Fatal("fixture has no .gitignore")
	}

	var text strings.Builder

	for range 3 {
		for _, u := range [][]string{fx.domains, {"hook:code/test-gate.sh"}, nil} {
			for _, l := range fp.tree.Preview(u) {
				text.WriteString(l.Text + "\n")
			}
		}
	}

	if !strings.Contains(text.String(), ".gitignore lines dropped") || !strings.Contains(text.String(), "- /.as-skill") {
		t.Fatalf("preview misses the ignore group:\n%s", text.String())
	}

	if after := snapshotDir(t, fx.in.p); !reflect.DeepEqual(before, after) {
		t.Fatal("preview changed the project")
	}

	if got, _ := os.ReadFile(fx.path); string(got) != ignoreBody {
		t.Fatalf("gitignore changed: %q", got)
	}
}

func TestRemoveTreeDropsOnlyShownLinesWhenRowIsMissing(t *testing.T) {
	t.Parallel()

	fx := ignoreProject(t, "/.claude", "/.as-skill", "/.cursor")
	body := ignoreBody + "/.cursor\r\n"

	if err := os.WriteFile(fx.path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	skills, err := filepath.Glob(filepath.Join(fx.in.p, ".claude", "skills", "*"))
	if err != nil || len(skills) == 0 {
		t.Fatalf("no installed skill links: %v %v", skills, err)
	}

	if err = os.Remove(skills[0]); err != nil {
		t.Fatal(err)
	}

	fp := removeAll(t, fx.in, fx.domains, false)

	lines := fp.pages["confirm"].Toggle.Lines
	for _, want := range []string{"- /.as-skill", "- /.cursor"} {
		if !slices.Contains(lines, want) {
			t.Fatalf("toggle misses %q: %v", want, lines)
		}
	}

	got, err := os.ReadFile(fx.path)
	if err != nil {
		t.Fatal(err)
	}

	if want := "node_modules\r\n/.claude\r\n# mine\r\n/.other\r\n"; string(got) != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestDropRecordedIgnoresDropsOnlyShownLines(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	path := filepath.Join(project, ".gitignore")

	if err := os.WriteFile(path, []byte("/.cursor\n/.claude\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	lock := &lockfile.Lockfile{}
	lock.RecordIgnores([]string{"/.cursor", "/.claude"})

	r := &removeRun{
		d: testDeps(), dlg: true, dropIgnores: true, projectRoot: project, lock: lock,
		shownIgnores: []string{"/.cursor"},
	}

	if err := r.dropRecordedIgnores(); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != "/.claude\n" {
		t.Fatalf("got %q, a line that was never shown was dropped", got)
	}

	if !slices.Contains(lock.Ignores, "/.claude") || slices.Contains(lock.Ignores, "/.cursor") {
		t.Fatalf("lock ignores = %v", lock.Ignores)
	}
}

func TestRemoveTreeConfirmNamesHooksReadably(t *testing.T) {
	t.Parallel()

	fx := ignoreProject(t, "/.claude", "/.as-skill")
	fp := removeAll(t, fx.in, []string{"hook:code/test-gate.sh"}, false)

	var text []string
	for _, l := range fp.pages["confirm"].Lines {
		text = append(text, l.Text)
	}

	all := strings.Join(text, "\n")
	if !strings.Contains(all, "code/test-gate.sh (hook)") || strings.Contains(all, "hook:code") {
		t.Fatalf("confirm page:\n%s", all)
	}
}

func TestRemoveLegacyDialogDropsOnlyShownLinesWhenRowIsMissing(t *testing.T) {
	t.Parallel()

	fx := ignoreProject(t, "/.claude", "/.as-skill", "/.cursor")

	if err := os.WriteFile(fx.path, []byte(ignoreBody+"/.cursor\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	skills, err := filepath.Glob(filepath.Join(fx.in.p, ".claude", "skills", "*"))
	if err != nil || len(skills) == 0 {
		t.Fatalf("no installed skill links: %v %v", skills, err)
	}

	if err = os.Remove(skills[0]); err != nil {
		t.Fatal(err)
	}

	fp := newFake(t, map[string]any{"project": fx.in.p, "remove": fx.domains, "confirm": true})

	d := Deps{Interactive: func() bool { return true }, Prompter: func() prompt.Prompter { return fp }}
	if _, err = runIO(t, d, "remove", "--harness-root", fx.in.h); err != nil {
		t.Fatal(err)
	}

	if len(fp.toggles) != 1 || !slices.Contains(fp.toggles[0].Lines, "- /.as-skill") {
		t.Fatalf("toggles = %+v", fp.toggles)
	}

	got, err := os.ReadFile(fx.path)
	if err != nil {
		t.Fatal(err)
	}

	if want := "node_modules\r\n/.claude\r\n# mine\r\n/.other\r\n"; string(got) != want {
		t.Fatalf("got %q want %q", got, want)
	}
}
