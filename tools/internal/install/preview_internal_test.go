package install

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
)

func projectFiles(t *testing.T, root string) map[string]string {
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

func lockJSON(t *testing.T, lf *lockfile.Lockfile) string {
	t.Helper()

	b, err := json.Marshal(lf)
	if err != nil {
		t.Fatal(err)
	}

	return string(b)
}

func previewFixture(t *testing.T, mode string, plats ...platform.ID) (*Installer, harnessFixture, string) {
	t.Helper()

	fx := platHarness(t)
	project := t.TempDir()
	lock := &lockfile.Lockfile{}
	in := discardOutput(newInst(fx.root, project, mode, lock, plats...))

	if err := in.InstallDomain(fx.reg, "alpha", true); err != nil {
		t.Fatal(err)
	}

	for _, id := range plats {
		if err := in.EnableHooks(id, []string{"gate.sh", "fmt.sh"}); err != nil {
			t.Fatal(err)
		}
	}

	return in, fx, project
}

func previewIsPureAndMatchesReal(t *testing.T, in *Installer, fx harnessFixture, targets []RemoveTarget) {
	t.Helper()

	before := projectFiles(t, in.ProjectRoot)
	lockBefore := lockJSON(t, in.Lock)

	rs, err := in.PreviewRemove(fx.reg, targets)
	if err != nil {
		t.Fatal(err)
	}

	if after := projectFiles(t, in.ProjectRoot); !mapsEqual(before, after) {
		t.Fatalf("preview changed files:\nbefore %v\nafter  %v", before, after)
	}

	if lockJSON(t, in.Lock) != lockBefore {
		t.Fatal("preview changed the lock")
	}

	plan, err := in.RemovePlan(fx.reg, targets)
	if err != nil {
		t.Fatal(err)
	}

	if err := in.Apply(plan); err != nil {
		t.Fatal(err)
	}

	after := projectFiles(t, in.ProjectRoot)
	assertPreviewCoversRemoved(t, in.ProjectRoot, before, after, rs)
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}

	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}

	return true
}

func assertPreviewCoversRemoved(t *testing.T, root string, before, after map[string]string, rs []Removal) {
	t.Helper()

	var previewed []string

	for _, r := range rs {
		if r.Kind == RemovesLink || r.Kind == RemovesRender || r.Kind == RemovesCopy {
			rel, _ := filepath.Rel(root, r.Path)
			previewed = append(previewed, rel)
		}
	}

	for f := range before {
		if _, kept := after[f]; kept || strings.HasSuffix(f, "settings.json") || strings.HasSuffix(f, "hooks.json") ||
			f == "AGENTS.md" || strings.HasPrefix(f, lockfile.Dir) {
			continue
		}

		if !slices.ContainsFunc(previewed, func(p string) bool { return f == p || strings.HasPrefix(f, p+string(filepath.Separator)) }) {
			t.Errorf("really removed %s but the preview did not list it (listed %v)", f, previewed)
		}
	}

	for _, p := range previewed {
		if _, err := os.Lstat(filepath.Join(root, p)); err == nil {
			t.Errorf("preview listed %s but it still exists after the real run", p)
		}
	}
}

func domainTargets(t *testing.T, in *Installer, names ...string) []RemoveTarget {
	t.Helper()

	targets, err := ResolveRemoveTargets(in.Lock, in.ProjectRoot, names)
	if err != nil {
		t.Fatal(err)
	}

	return targets
}

func TestPreviewMatchesRealRemoveLinkClaude(t *testing.T) {
	t.Parallel()

	in, fx, _ := previewFixture(t, "link", platform.Claude)
	previewIsPureAndMatchesReal(t, in, fx, domainTargets(t, in, "alpha"))
}

func TestPreviewMatchesRealRemoveCopyClaude(t *testing.T) {
	t.Parallel()

	in, fx, _ := previewFixture(t, "copy", platform.Claude)
	previewIsPureAndMatchesReal(t, in, fx, domainTargets(t, in, "alpha"))
}

func TestPreviewMatchesRealRemoveCodexRender(t *testing.T) {
	t.Parallel()

	in, fx, _ := previewFixture(t, "link", platform.Codex)
	previewIsPureAndMatchesReal(t, in, fx, domainTargets(t, in, "alpha"))
}

func TestPreviewMatchesRealRemoveSharedCodexCursor(t *testing.T) {
	t.Parallel()

	in, fx, _ := previewFixture(t, "link", platform.Codex, platform.Cursor)
	in.Platforms = []platform.ID{platform.Codex}

	rs, err := in.PreviewRemove(fx.reg, domainTargets(t, in, "alpha"))
	if err != nil {
		t.Fatal(err)
	}

	if !slices.ContainsFunc(rs, func(r Removal) bool { return r.Kind == KeepsRow }) {
		t.Fatalf("no row reported as kept for the shared location: %v", rs)
	}

	previewIsPureAndMatchesReal(t, in, fx, domainTargets(t, in, "alpha"))
}

func TestPreviewMatchesRealRemoveSharedClaudeCodex(t *testing.T) {
	t.Parallel()

	in, fx, _ := previewFixture(t, "link", platform.Claude, platform.Codex)
	in.Platforms = []platform.ID{platform.Codex}

	previewIsPureAndMatchesReal(t, in, fx, domainTargets(t, in, "alpha"))
}

func recordRootIgnores(t *testing.T, in *Installer) {
	t.Helper()

	var lines []string

	for _, r := range PlatformRoots(in.ProjectRoot) {
		lines = append(lines, "/"+filepath.Base(r))
	}

	lines = append(lines, "/"+lockfile.Dir)

	if err := os.WriteFile(filepath.Join(in.ProjectRoot, ".gitignore"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	in.Lock.RecordIgnores(lines)

	if err := in.Lock.Save(in.ProjectRoot); err != nil {
		t.Fatal(err)
	}
}

func previewedIgnores(rs []Removal) []string {
	var out []string

	for _, r := range rs {
		if r.Kind == DropsIgnore {
			out = append(out, r.Detail)
		}
	}

	slices.Sort(out)

	return out
}

func assertIgnorePreviewMatchesReal(t *testing.T, in *Installer, fx harnessFixture, targets []RemoveTarget) []string {
	t.Helper()

	rs, err := in.PreviewRemove(fx.reg, targets)
	if err != nil {
		t.Fatal(err)
	}

	plan, err := in.RemovePlan(fx.reg, targets)
	if err != nil {
		t.Fatal(err)
	}

	if err := in.Apply(plan); err != nil {
		t.Fatal(err)
	}

	if err := in.Lock.Save(in.ProjectRoot); err != nil {
		t.Fatal(err)
	}

	dropped := IgnoreDrops(in.ProjectRoot, in.Lock, DiskGone(in.ProjectRoot))
	slices.Sort(dropped)

	if got := previewedIgnores(rs); !slices.Equal(got, dropped) {
		t.Fatalf("preview drops %v, real sweep drops %v", got, dropped)
	}

	return dropped
}

func TestPreviewIgnoreDropsCountMissingTargetRows(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		mode  string
		plats []platform.ID
	}{
		{"link", []platform.ID{platform.Claude}},
		{"copy", []platform.ID{platform.Claude}},
		{"link", []platform.ID{platform.Codex}},
	} {
		t.Run(tc.mode+string(tc.plats[0]), func(t *testing.T) {
			t.Parallel()

			in, fx, _ := previewFixture(t, tc.mode, tc.plats...)
			recordRootIgnores(t, in)

			gone := in.Lock.Entries[0].Path
			if err := os.RemoveAll(gone); err != nil {
				t.Fatal(err)
			}

			drops := assertIgnorePreviewMatchesReal(t, in, fx, domainTargets(t, in, "alpha"))
			if len(drops) == 0 {
				t.Fatal("scenario drops nothing, it proves nothing")
			}
		})
	}
}

func TestPreviewIgnoreKeepsRootWithForeignEmptyDir(t *testing.T) {
	t.Parallel()

	in, fx, project := previewFixture(t, "link", platform.Claude)
	recordRootIgnores(t, in)

	if err := os.MkdirAll(filepath.Join(project, ".claude", "commands"), 0o755); err != nil {
		t.Fatal(err)
	}

	drops := assertIgnorePreviewMatchesReal(t, in, fx, domainTargets(t, in, "alpha"))
	if slices.Contains(drops, "/.claude") {
		t.Fatalf("root with a foreign dir dropped: %v", drops)
	}
}

func TestPreviewReportsHookRegistrationDrop(t *testing.T) {
	t.Parallel()

	in, fx, _ := previewFixture(t, "link", platform.Claude)

	rs, err := in.PreviewRemove(fx.reg, domainTargets(t, in, "alpha"))
	if err != nil {
		t.Fatal(err)
	}

	var dropped []string

	for _, r := range rs {
		if r.Kind == DropsHook {
			dropped = append(dropped, r.Detail)
		}
	}

	slices.Sort(dropped)

	if len(dropped) != 2 || !strings.HasPrefix(dropped[0], "fmt.sh") || !strings.HasPrefix(dropped[1], "gate.sh") {
		t.Fatalf("dropped = %v", dropped)
	}
}

func TestRemoveOneHookUnregistersOnlyThatHook(t *testing.T) {
	t.Parallel()

	in, fx, project := previewFixture(t, "link", platform.Claude)

	target, err := ResolveHookTarget(in.Lock, "alpha", "gate.sh")
	if err != nil {
		t.Fatal(err)
	}

	previewIsPureAndMatchesReal(t, in, fx, []RemoveTarget{target})

	if exists(filepath.Join(project, ".claude", "hooks", "gate.sh")) || !exists(filepath.Join(project, ".claude", "hooks", "fmt.sh")) {
		t.Fatal("only gate.sh must go")
	}

	settings := readStr(t, filepath.Join(project, ".claude", "settings.json"))
	if strings.Contains(settings, "gate.sh") || !strings.Contains(settings, "fmt.sh") {
		t.Fatalf("settings.json:\n%s", settings)
	}

	if !exists(filepath.Join(project, ".claude", "skills", "sk")) {
		t.Fatal("domain content must stay")
	}

	if _, ok := in.Lock.FindAt("alpha", lockfile.KindHooks, "fmt.sh", filepath.Join(project, ".claude", "hooks", "fmt.sh")); !ok {
		t.Fatal("fmt.sh row dropped")
	}
}

func TestResolveHookTargetUnknown(t *testing.T) {
	t.Parallel()

	if _, err := ResolveHookTarget(&lockfile.Lockfile{}, "alpha", "gate.sh"); err == nil {
		t.Fatal("want error for a hook with no row")
	}
}

func TestIsRegisteredHook(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	reg := filepath.Join(dir, "a.sh")
	lib := filepath.Join(dir, "lib.sh")

	write(t, reg, "#!/bin/sh\n# register: Stop\n", 0o755)
	write(t, lib, "#!/bin/sh\necho\n", 0o755)

	if !IsRegisteredHook(reg) || IsRegisteredHook(lib) || IsRegisteredHook(filepath.Join(dir, "none.sh")) {
		t.Fatal("IsRegisteredHook must follow the # register: header")
	}
}

func TestHasSurvivorCountsForeignEmptyDir(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	file := filepath.Join(root, "sub", "f")

	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	if hasSurvivor(root, goneSet([]string{file})) {
		t.Fatal("dir emptied by the removal is not a survivor")
	}

	if err := os.Mkdir(filepath.Join(root, "commands"), 0o755); err != nil {
		t.Fatal(err)
	}

	if !hasSurvivor(root, goneSet([]string{file})) {
		t.Fatal("foreign empty dir keeps the root")
	}
}
