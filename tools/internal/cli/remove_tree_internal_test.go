package cli

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

type treeFake struct {
	*fakePrompt
	tree  prompt.Tree
	pages map[string]prompt.Page
}

func newTreeFake(t *testing.T, answers map[string]any) *treeFake {
	t.Helper()

	return &treeFake{fakePrompt: newFake(t, answers), pages: map[string]prompt.Page{}}
}

func (f *treeFake) Tree(id, title string, t prompt.Tree) ([]string, error) {
	a := f.answer(id)
	f.titles[id] = title
	f.tree = t

	if err, ok := a.(error); ok {
		return nil, err
	}

	return a.([]string), nil
}

func (f *treeFake) Page(id string, pg prompt.Page) (bool, error) {
	a := f.answer(id)
	f.pages[id] = pg

	if err, ok := a.(error); ok {
		return false, err
	}

	return a.(bool), nil
}

func treeDeps(fp prompt.Prompter) Deps {
	return Deps{Interactive: func() bool { return true }, Prompter: func() prompt.Prompter { return fp }}
}

func snapshotDir(t *testing.T, root string) map[string]string {
	t.Helper()

	out := map[string]string{}

	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		rel, _ := filepath.Rel(root, p)
		if d.Type()&fs.ModeSymlink != 0 {
			tg, _ := os.Readlink(p)
			out[rel] = "-> " + tg

			return nil
		}

		b, rerr := os.ReadFile(p)
		out[rel] = string(b)

		return rerr
	})
	if err != nil {
		t.Fatal(err)
	}

	return out
}

func codeLink(t *testing.T) tempInstall {
	t.Helper()

	in := installTemp(t, "link", []string{"code"})
	if _, err := runArgs(t, "hooks", "enable", "test-gate.sh", "prettier-format.sh", "-p", in.p); err != nil {
		t.Fatal(err)
	}

	return in
}

func nodeByValue(nodes []prompt.TreeNode, v string) (prompt.TreeNode, bool) {
	for _, n := range nodes {
		if n.Value == v {
			return n, true
		}
	}

	return prompt.TreeNode{}, false
}

func loadReg(t *testing.T, h string) *harness.Registry {
	t.Helper()

	reg, err := harness.LoadRegistry(h)
	if err != nil {
		t.Fatal(err)
	}

	return reg
}

func TestRemoveTreeHooksToggleability(t *testing.T) {
	t.Parallel()

	in := codeLink(t)

	lock, err := lockfile.Load(in.p)
	if err != nil {
		t.Fatal(err)
	}

	tr := buildRemoveTree(lock, loadReg(t, in.h))

	for _, tc := range []struct {
		file  string
		fixed bool
	}{
		{"test-gate.sh", false},
		{"prettier-format.sh", false},
		{"test-gate-record.sh", true},
		{"test-gate-lib.sh", true},
	} {
		n, ok := nodeByValue(tr.nodes, "hook:code/"+tc.file)
		if !ok || n.Parent != "code" || n.Fixed != tc.fixed || (tc.fixed && n.Tag != tagWithDomain) {
			t.Errorf("%s: node %+v ok=%v, want fixed=%v under code", tc.file, n, ok, tc.fixed)
		}
	}

	if d, ok := nodeByValue(tr.nodes, "code"); !ok || d.Tag != "domain" || d.Hint == "" {
		t.Fatalf("domain node %+v", d)
	}
}

func TestRemoveTreeAllHooksFixedWithoutHarness(t *testing.T) {
	t.Parallel()

	in := codeLink(t)

	lock, _ := lockfile.Load(in.p)

	tr := buildRemoveTree(lock, nil)
	for _, n := range tr.nodes {
		if n.Parent != "" && (!n.Fixed || n.Tag != tagWithDomain) {
			t.Errorf("%s toggleable without a harness checkout", n.Value)
		}
	}

	if len(tr.hooks) != 0 {
		t.Fatalf("hooks %v", tr.hooks)
	}
}

func TestRemoveTreeCopyModeHooksFixed(t *testing.T) {
	t.Parallel()

	in := installTemp(t, "copy", []string{"code"})
	lock, _ := lockfile.Load(in.p)

	tr := buildRemoveTree(lock, loadReg(t, in.h))
	if _, ok := nodeByValue(tr.nodes, "hook:code/test-gate.sh"); !ok {
		t.Fatalf("copy-mode hook rows not listed: %+v", tr.nodes)
	}

	for _, n := range tr.nodes {
		if n.Parent != "" && !n.Fixed {
			t.Errorf("%s toggleable in copy mode", n.Value)
		}
	}
}

func TestRemoveTreeDomainEqualsRemoveName(t *testing.T) {
	t.Parallel()

	viaTree := codeLink(t)
	viaName := codeLink(t)

	if _, err := runArgs(t, "remove", "code", "-y", "-p", viaName.p, "--harness-root", viaName.h); err != nil {
		t.Fatal(err)
	}

	fp := newTreeFake(t, map[string]any{"project": viaTree.p, "remove": []string{"code"}, "confirm": true})

	if _, err := runIO(t, treeDeps(fp), "remove", "--harness-root", viaTree.h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("project", "remove", "confirm")

	a, b := snapshotDir(t, viaTree.p), snapshotDir(t, viaName.p)
	if len(a) != len(b) {
		t.Fatalf("tree run left %v, named run left %v", a, b)
	}

	for k := range a {
		if !strings.Contains(k, "settings") {
			t.Errorf("leftover %s", k)
		}
	}

	if strings.Contains(a[filepath.Join(".claude", "settings.json")], "test-gate") {
		t.Fatalf("hook registrations survived:\n%s", a[filepath.Join(".claude", "settings.json")])
	}
}

func TestRemoveTreeUncheckingOneHookRemovesOnlyThatHook(t *testing.T) {
	t.Parallel()

	in := codeLink(t)
	fp := newTreeFake(t, map[string]any{
		"project": in.p, "remove": []string{"hook:code/test-gate.sh"}, "confirm": true,
	})

	if _, err := runIO(t, treeDeps(fp), "remove", "--harness-root", in.h); err != nil {
		t.Fatal(err)
	}

	hooks := filepath.Join(in.p, ".claude", "hooks")
	if exists(filepath.Join(hooks, "test-gate.sh")) || !exists(filepath.Join(hooks, "prettier-format.sh")) {
		t.Fatal("only test-gate.sh must go")
	}

	settings, err := os.ReadFile(filepath.Join(in.p, ".claude", "settings.json"))
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(settings), "test-gate.sh") || !strings.Contains(string(settings), "prettier-format.sh") {
		t.Fatalf("settings.json:\n%s", settings)
	}

	if !exists(filepath.Join(in.p, ".claude", "skills", "code-plan")) {
		t.Fatal("domain content must stay")
	}

	for _, r := range rowsFor(t, in.p, "code") {
		if r.Kind == lockfile.KindHooks && r.Name == "test-gate.sh" {
			t.Fatal("hook row survived")
		}
	}
}

func TestRemoveTreePreviewWritesNothing(t *testing.T) {
	t.Parallel()

	in := codeLink(t)
	fp := newTreeFake(t, map[string]any{"project": in.p, "remove": prompt.ErrAborted})

	if _, err := runIO(t, treeDeps(fp), "remove", "--harness-root", in.h); !errors.Is(err, errAborted) {
		t.Fatalf("err = %v", err)
	}

	before := snapshotDir(t, in.p)

	for _, u := range [][]string{{"code"}, {"hook:code/test-gate.sh"}, {"code", "hook:code/test-gate.sh"}} {
		lines := fp.tree.Preview(u)
		if len(lines) == 0 {
			t.Fatalf("empty preview for %v", u)
		}
	}

	if after := snapshotDir(t, in.p); !reflect.DeepEqual(before, after) {
		t.Fatal("preview changed the project")
	}
}

func TestRemoveTreePreviewGroupsAndNamesHookDrop(t *testing.T) {
	t.Parallel()

	in := codeLink(t)
	fp := newTreeFake(t, map[string]any{"project": in.p, "remove": prompt.ErrAborted})

	_, _ = runIO(t, treeDeps(fp), "remove", "--harness-root", in.h)

	var text []string
	for _, l := range fp.tree.Preview([]string{"hook:code/test-gate.sh"}) {
		text = append(text, l.Text)
	}

	joined := strings.Join(text, "\n")
	for _, want := range []string{"symlinks removed (1)", filepath.Join(".claude", "hooks", "test-gate.sh"), "hook registrations dropped (1)", "test-gate.sh (Stop)"} {
		if !strings.Contains(joined, want) {
			t.Errorf("preview lacks %q:\n%s", want, joined)
		}
	}

	if got := fp.tree.Preview(nil); len(got) != 1 || !strings.Contains(got[0].Text, "uncheck") {
		t.Fatalf("empty selection preview %v", got)
	}
}

func TestRemoveTreeEnterNeedsAnUncheckedItem(t *testing.T) {
	t.Parallel()

	in := codeLink(t)
	fp := newTreeFake(t, map[string]any{"project": in.p, "remove": prompt.ErrAborted})

	_, _ = runIO(t, treeDeps(fp), "remove", "--harness-root", in.h)

	err := fp.tree.Validate(nil)
	if err == nil || err.Error() != "uncheck at least one item" {
		t.Fatalf("Validate(nil) = %v", err)
	}

	if err := fp.tree.Validate([]string{"code"}); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(fp.titles["remove"], "uncheck to remove") || fp.tree.Toggle != "uncheck to remove" {
		t.Fatalf("title %q toggle %q", fp.titles["remove"], fp.tree.Toggle)
	}
}

func TestRemoveTreeEscGoesBackToProject(t *testing.T) {
	t.Parallel()

	in := codeLink(t)
	fp := newTreeFake(t, map[string]any{
		"project": seq{in.p, prompt.ErrAborted}, "remove": seq{prompt.ErrBack},
	})

	if _, err := runIO(t, treeDeps(fp), "remove", "--harness-root", in.h); !errors.Is(err, errAborted) {
		t.Fatalf("err = %v", err)
	}

	fp.wantAsked("project", "remove", "project")
}

func TestRemoveTreeDeclinedConfirmReturnsToTreeKeepingSelection(t *testing.T) {
	t.Parallel()

	in := codeLink(t)
	fp := newTreeFake(t, map[string]any{
		"project": in.p, "remove": seq{[]string{"code"}, []string{"hook:code/test-gate.sh"}},
		"confirm": seq{false, true},
	})

	if _, err := runIO(t, treeDeps(fp), "remove", "--harness-root", in.h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("project", "remove", "confirm", "remove", "confirm")

	if !exists(filepath.Join(in.p, ".claude", "skills", "code-plan")) {
		t.Fatal("second selection removed more than the hook")
	}
}

func TestRemoveTreeDriftedRenderNeedsOwnConfirm(t *testing.T) {
	t.Parallel()

	in := installTemp(t, "link", []string{"code"}, "-a", "codex")

	var rendered string

	for _, r := range rowsFor(t, in.p, "code") {
		if r.Mode == lockfile.ModeRender {
			rendered = r.Path

			break
		}
	}

	if rendered == "" {
		t.Fatal("no render row in the fixture")
	}

	if err := os.WriteFile(rendered, []byte("edited by hand\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	fp := newTreeFake(t, map[string]any{
		"project": in.p, "remove": []string{"code"}, "drift": seq{false, true}, "confirm": true,
	})

	fp.answers["remove"] = seq{[]string{"code"}, []string{"code"}}

	if _, err := runIO(t, treeDeps(fp), "remove", "--harness-root", in.h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("project", "remove", "drift", "remove", "drift", "confirm")

	pg := fp.pages["drift"]
	if pg.Ask == "" || !slices.ContainsFunc(pg.Lines, func(l prompt.PageLine) bool {
		return strings.Contains(l.Text, relPath(in.p, rendered))
	}) {
		t.Fatalf("drift page %+v", pg)
	}

	if exists(rendered) {
		t.Fatal("confirmed drift must delete the file")
	}
}

func TestRemoveTreeDriftedDeclinedKeepsFile(t *testing.T) {
	t.Parallel()

	in := installTemp(t, "link", []string{"code"}, "-a", "codex")

	var rendered string

	for _, r := range rowsFor(t, in.p, "code") {
		if r.Mode == lockfile.ModeRender {
			rendered = r.Path

			break
		}
	}

	if err := os.WriteFile(rendered, []byte("edited by hand\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	fp := newTreeFake(t, map[string]any{
		"project": in.p, "remove": seq{[]string{"code"}, prompt.ErrAborted}, "drift": false,
	})

	if _, err := runIO(t, treeDeps(fp), "remove", "--harness-root", in.h); !errors.Is(err, errAborted) {
		t.Fatalf("err = %v", err)
	}

	if !exists(rendered) {
		t.Fatal("declined drift confirm must keep the file")
	}
}

func TestRemoveNamesAndYesSkipTree(t *testing.T) {
	t.Parallel()

	in := codeLink(t)
	fp := newTreeFake(t, map[string]any{"confirm": true})

	d := treeDeps(fp)
	if _, err := runIO(t, d, "remove", "code", "-y", "-p", in.p, "--harness-root", in.h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked()
}

func TestRemoveTreeNoHarnessStillWorks(t *testing.T) {
	in := installTemp(t, "copy", []string{"code"})
	if err := os.RemoveAll(in.h); err != nil {
		t.Fatal(err)
	}

	t.Chdir(t.TempDir())

	d := noHarness(t)
	fp := newTreeFake(t, map[string]any{"project": in.p, "remove": []string{"code"}, "confirm": true})
	d.Interactive = func() bool { return true }
	d.Prompter = func() prompt.Prompter { return fp }

	if _, err := runIO(t, d, "remove"); err != nil {
		t.Fatal(err)
	}

	if lock, _ := lockfile.Load(in.p); len(lock.Entries) != 0 {
		t.Fatalf("rows left: %v", lock.Entries)
	}
}
