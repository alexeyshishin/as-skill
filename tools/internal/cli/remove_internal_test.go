package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
)

func normLock(t *testing.T, project string) string {
	t.Helper()

	lock, err := lockfile.Load(project)
	if err != nil {
		t.Fatal(err)
	}

	for i := range lock.Entries {
		lock.Entries[i].InstalledAt = zeroTime
	}

	b, _ := json.MarshalIndent(lock, "", "  ")

	return strings.ReplaceAll(string(b), project, "<P>")
}

var zeroTime time.Time

func rowsFor(t *testing.T, project, domain string) []lockfile.Entry {
	t.Helper()

	lock, err := lockfile.Load(project)
	if err != nil {
		t.Fatal(err)
	}

	var out []lockfile.Entry

	for i := range lock.Entries {
		e := &lock.Entries[i]
		if e.Domain == domain {
			out = append(out, *e)
		}
	}

	return out
}

func editLock(t *testing.T, p string, fn func(*lockfile.Lockfile)) {
	t.Helper()

	lock, err := lockfile.Load(p)
	if err != nil {
		t.Fatal(err)
	}

	fn(lock)

	if err := lock.Save(p); err != nil {
		t.Fatal(err)
	}
}

func TestRemoveCopyModeRemovesRealFiles(t *testing.T) {
	t.Parallel()
	harnessRoot := fakeHarnessWithSkill(t)
	projectRoot := t.TempDir()

	if err := runCLI([]string{"add", "myskill", "--copy", "-y", "--harness-root", harnessRoot, "--project", projectRoot}); err != nil {
		t.Fatalf("Run add --copy: %v", err)
	}

	dst := filepath.Join(projectRoot, ".claude", "skills", "myskill")
	if _, err := os.Lstat(dst); err != nil {
		t.Fatalf("precondition: copied dir should exist: %v", err)
	}

	if err := runCLI([]string{"remove", "myskill", "-y", "--harness-root", harnessRoot, "--project", projectRoot}); err != nil {
		t.Fatalf("Run remove: %v", err)
	}

	if _, err := os.Lstat(dst); !os.IsNotExist(err) {
		t.Fatalf("expected copy-mode remove to remove the real files, Lstat err = %v", err)
	}

	lock, err := lockfile.Load(projectRoot)
	if err != nil {
		t.Fatalf("lockfile.Load: %v", err)
	}

	if _, ok := lock.Owns(dst); ok {
		t.Fatal("expected lockfile entry to be dropped after remove")
	}
}

func TestRemoveDomainKeepsForeignExcludedSkill(t *testing.T) {
	t.Parallel()

	h := realHarness(t)
	for _, mode := range []string{"link", "copy"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			p := t.TempDir()
			writeFile(t, filepath.Join(p, ".claude", "skills", "caveman", "mine.txt"), "foreign")
			ans := fullAnswers(p)
			ans["domains"] = []string{"core"}
			ans["mode"] = mode
			ans["customize"] = true
			ans["skills:core"] = without(allCore, "caveman", "advanced-search")

			d := enableDialog(t, newFake(t, ans))
			if _, err := runD(t, d, "add", "--harness-root", h); err != nil {
				t.Fatal(err)
			}

			out, rmErr := runIO(t, testDeps(), "remove", "core", "-y", "-p", p, "--harness-root", h)
			if rmErr != nil {
				t.Fatal(rmErr)
			}

			b, err := os.ReadFile(filepath.Join(p, ".claude", "skills", "caveman", "mine.txt"))
			if err != nil || string(b) != "foreign" {
				t.Fatalf("foreign excluded skill touched: %v %q", err, b)
			}

			if strings.Contains(out.stderr, "advanced-search") {
				t.Errorf("warning for excluded absent skill:\n%s", out.stderr)
			}

			for _, s := range []string{"memory-bank", "memory-bank-defrag"} {
				if exists(filepath.Join(p, ".claude", "skills", s)) {
					t.Errorf("%s survived remove", s)
				}
			}

			lock, _ := lockfile.Load(p)
			for _, e := range lock.Entries {
				if e.Domain == "core" {
					t.Errorf("row survived: %+v", e)
				}
			}
		})
	}
}

func TestRemovePlatformFlag(t *testing.T) {
	t.Parallel()
	harness := agentHarness(t).root
	project := t.TempDir()
	installPlatforms(t, harness, project, "-a", "codex,cursor", "--copy")

	if _, err := runArgs(t, "remove", "testdomain", "-y", "--harness-root", harness, "--project", project, "-a", "cursor"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(project, ".agents", "skills", "myskill")); err != nil {
		t.Fatal("shared skill removed")
	}

	if _, err := os.Stat(filepath.Join(project, ".cursor", "agents", "helper.md")); err == nil {
		t.Fatal("cursor agent kept")
	}
}

func TestRemoveDomainLinkAndCopy(t *testing.T) {
	t.Parallel()

	h := realHarness(t)
	for _, mode := range []string{"link", "copy"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			p := t.TempDir()

			args := []string{"add", "git", "core", "-y", "-p", p, "--harness-root", h}
			if mode == "copy" {
				args = append(args, "--copy")
			}

			if _, err := runArgs(t, args...); err != nil {
				t.Fatal(err)
			}

			if _, err := runArgs(t, "remove", "git", "-y", "-p", p, "--harness-root", h); err != nil {
				t.Fatal(err)
			}

			if exists(filepath.Join(p, ".claude", "skills", "git-conventional-commits")) {
				t.Fatal("git skill still on disk")
			}

			if !exists(filepath.Join(p, ".claude", "skills", "caveman")) {
				t.Fatal("core removed too")
			}

			if rows := rowsFor(t, p, "git"); len(rows) != 0 {
				t.Fatalf("orphan rows: %+v", rows)
			}
		})
	}
}

func TestRemoveSkillUnderLinkedDomainNoOrphan(t *testing.T) {
	t.Parallel()
	h := realHarness(t)

	p := t.TempDir()
	if _, err := runArgs(t, "add", "core", "-y", "-p", p, "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	if _, err := runArgs(t, "remove", "caveman", "-y", "-p", p, "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	if exists(filepath.Join(p, ".claude", "skills", "caveman")) {
		t.Fatal("caveman still on disk")
	}

	for _, e := range rowsFor(t, p, "core") {
		if e.Name == "caveman" {
			t.Fatalf("orphan row %+v", e)
		}
	}
}

func TestRemoveDomainOverStandaloneSkillNoOrphan(t *testing.T) {
	t.Parallel()
	h := realHarness(t)

	p := t.TempDir()
	if _, err := runArgs(t, "add", "caveman", "-y", "-p", p, "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	if _, err := runArgs(t, "add", "core", "-y", "-p", p, "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	if _, err := runArgs(t, "remove", "core", "-y", "-p", p, "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	if rows := rowsFor(t, p, "core"); len(rows) != 0 {
		t.Fatalf("orphan rows: %+v", rows)
	}

	if exists(filepath.Join(p, ".claude", "skills", "caveman")) {
		t.Fatal("caveman still on disk")
	}
}

func TestRemoveSkillInsideCopiedDomainErrors(t *testing.T) {
	h := realHarness(t)
	t.Chdir(t.TempDir())

	p := t.TempDir()
	if _, err := runArgs(t, "add", "core", "--copy", "-y", "-p", p, "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	for name, root := range map[string]string{"with harness": h, "without harness": ""} {
		args := []string{"remove", "caveman", "-y", "-p", p}
		d := testDeps()

		if root != "" {
			args = append(args, "--harness-root", root)
		} else {
			d = noHarness(t)
		}

		_, err := runD(t, d, args...)
		if err == nil || !strings.Contains(err.Error(), "installed as part of domain core (copy); remove the domain") {
			t.Fatalf("%s: got %v", name, err)
		}
	}

	if !exists(filepath.Join(p, ".claude", "skills", "caveman")) {
		t.Fatal("caveman must survive the refused remove")
	}
}

func TestRemoveWorksWithoutHarness(t *testing.T) {
	h := realHarness(t)
	for _, mode := range []string{"link", "copy"} {
		t.Run(mode, func(t *testing.T) {
			p := t.TempDir()

			args := []string{"add", "git", "-y", "-p", p, "--harness-root", h}
			if mode == "copy" {
				args = append(args, "--copy")
			}

			if _, err := runArgs(t, args...); err != nil {
				t.Fatal(err)
			}

			t.Chdir(t.TempDir())

			d := noHarness(t)
			if _, err := runD(t, d, "remove", "git", "-y", "-p", p); err != nil {
				t.Fatal(err)
			}

			if exists(filepath.Join(p, ".claude", "skills", "git-conventional-commits")) {
				t.Fatal("skill still on disk")
			}

			if rows := rowsFor(t, p, "git"); len(rows) != 0 {
				t.Fatalf("orphan rows: %+v", rows)
			}
		})
	}
}

func TestRemoveDefaultsToAllRecordedPlatforms(t *testing.T) {
	t.Parallel()
	h := realHarness(t)

	p := t.TempDir()
	if _, err := runArgs(t, "add", "git", "--copy", "-y", "-a", "claude,codex", "-p", p, "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	out, err := runArgs(t, "remove", "git", "-y", "-p", p, "--harness-root", h)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out, "platforms: .claude, .codex") {
		t.Fatalf("platforms line:\n%s", out)
	}

	if exists(filepath.Join(p, ".agents", "skills", "git-conventional-commits")) || exists(filepath.Join(p, ".claude", "skills", "git-conventional-commits")) {
		t.Fatal("skills remain")
	}

	if rows := rowsFor(t, p, "git"); len(rows) != 0 {
		t.Fatalf("orphan rows: %+v", rows)
	}
}

func TestRemoveUnknownAndFlags(t *testing.T) {
	t.Parallel()
	h := realHarness(t)

	p := t.TempDir()
	if _, err := runArgs(t, "remove", "git", "-y", "-p", p, "--harness-root", h); err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("got %v", err)
	}

	if _, err := runArgs(t, "remove", "git", "--copy", "-y", "-p", p); err == nil {
		t.Fatal("--copy must be rejected on remove")
	}
}

func TestRemoveDryRunKeepsEverything(t *testing.T) {
	t.Parallel()
	h := realHarness(t)

	p := t.TempDir()
	if _, err := runArgs(t, "add", "git", "-y", "-p", p, "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	before := normLock(t, p)
	if _, err := runArgs(t, "remove", "git", "--dry-run", "-p", p, "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	if !exists(filepath.Join(p, ".claude", "skills", "git-conventional-commits")) || normLock(t, p) != before {
		t.Fatal("dry-run changed state")
	}
}

func TestRemoveNoHarnessDomainRowsFully(t *testing.T) {
	installs := map[string]tempInstall{}
	for _, mode := range []string{"copy", "link"} {
		installs[mode] = installTemp(t, mode, []string{"code", "core"})
	}

	for _, mode := range []string{"copy", "link"} {
		t.Run(mode, func(t *testing.T) {
			ti := installs[mode]
			h, p := ti.h, ti.p

			foreign := filepath.Join(p, ".claude", "hooks", "README.md")
			if err := os.WriteFile(foreign, []byte("mine"), 0o644); err != nil {
				t.Fatal(err)
			}

			if err := os.RemoveAll(h); err != nil {
				t.Fatal(err)
			}

			t.Chdir(t.TempDir())

			d := noHarness(t)
			if _, err := runD(t, d, "remove", "code", "core", "-y", "-p", p); err != nil {
				t.Fatal(err)
			}

			if !exists(foreign) {
				t.Fatal("foreign hooks/README.md was deleted")
			}

			ents, _ := os.ReadDir(filepath.Join(p, ".claude", "skills"))
			if len(ents) != 0 {
				t.Fatalf("skills left: %v", ents)
			}

			ents, _ = os.ReadDir(filepath.Join(p, ".claude", "agents"))
			if len(ents) != 0 {
				t.Fatalf("agents left: %v", ents)
			}

			ents, _ = os.ReadDir(filepath.Join(p, ".claude", "hooks"))
			if len(ents) != 1 {
				t.Fatalf("hooks left besides foreign README: %v", ents)
			}

			lock, _ := lockfile.Load(p)
			if len(lock.Entries) != 0 {
				t.Fatalf("rows left: %+v", lock.Entries)
			}
		})
	}
}

func TestRemoveRefusesRowOutsideProject(t *testing.T) {
	installs := map[string]tempInstall{}
	for _, harness := range []string{"with", "without"} {
		installs[harness] = installTemp(t, "copy", []string{"git"})
	}

	for _, harness := range []string{"with", "without"} {
		t.Run(harness, func(t *testing.T) {
			ti := installs[harness]
			h, p := ti.h, ti.p

			victim := filepath.Join(t.TempDir(), "victim")
			if err := os.MkdirAll(victim, 0o755); err != nil {
				t.Fatal(err)
			}

			data := filepath.Join(victim, "data")
			if err := os.WriteFile(data, []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}

			editLock(t, p, func(l *lockfile.Lockfile) {
				l.Entries = append(l.Entries,
					lockfile.Entry{Domain: "git", Kind: "skills", Name: "evil", Mode: "copy", Path: victim},
					lockfile.Entry{Domain: "git", Kind: "rules", Mode: "copy", Path: filepath.Join(p, ".claude", "rules", ".."), Items: []string{"..", "../../" + filepath.Base(victim)}},
					lockfile.Entry{Domain: "git", Kind: "agents", Mode: "copy", Path: filepath.Dir(victim), Items: []string{filepath.Base(victim)}},
				)
			})
			rmArgs := []string{"remove", "git", "-y", "-p", p, "--harness-root", h}
			d := testDeps()

			if harness == "without" {
				if err := os.RemoveAll(h); err != nil {
					t.Fatal(err)
				}

				t.Chdir(t.TempDir())
				d = noHarness(t)
				rmArgs = []string{"remove", "git", "-y", "-p", p}
			}

			_, err := runD(t, d, rmArgs...)
			if err == nil || !strings.Contains(err.Error(), "refus") {
				t.Fatalf("want refusal, got %v", err)
			}

			if !exists(data) {
				t.Fatal("outside path was deleted")
			}

			if !exists(filepath.Join(p, ".claude")) {
				t.Fatal(".claude was deleted")
			}
		})
	}
}

func TestRemoveLegacyRowWithoutSourceNotExpandable(t *testing.T) {
	ti := installTemp(t, "copy", []string{"core"})
	h, p := ti.h, ti.p
	editLock(t, p, func(l *lockfile.Lockfile) {
		for i := range l.Entries {
			l.Entries[i].Items = nil
		}
	})

	if err := os.RemoveAll(h); err != nil {
		t.Fatal(err)
	}

	t.Chdir(t.TempDir())
	d := noHarness(t)

	_, err := runD(t, d, "remove", "core", "-y", "-p", p)
	if err == nil || !strings.Contains(err.Error(), "reinstall") || !strings.Contains(err.Error(), filepath.Join(p, ".claude", "skills")) {
		t.Fatalf("want non-zero naming the row, got %v", err)
	}

	if !exists(filepath.Join(p, ".claude", "skills", "caveman")) {
		t.Fatal("legacy row must delete nothing")
	}

	if rows := rowsFor(t, p, "core"); len(rows) == 0 {
		t.Fatal("legacy row must be kept")
	}
}

func TestRemoveSharedLocationKeepsOtherPlatform(t *testing.T) {
	ti := installTemp(t, "copy", []string{"git"}, "-a", "codex,cursor")

	h, p := ti.h, ti.p
	if err := os.RemoveAll(h); err != nil {
		t.Fatal(err)
	}

	t.Chdir(t.TempDir())
	d := noHarness(t)

	skill := filepath.Join(p, ".agents", "skills", "git-conventional-commits")
	if !exists(skill) {
		t.Fatalf("setup: %s missing", skill)
	}

	if _, err := runD(t, d, "remove", "git", "-a", "codex", "-y", "-p", p); err != nil {
		t.Fatal(err)
	}

	if !exists(skill) {
		t.Fatal("cursor lost the skill")
	}

	for _, e := range rowsFor(t, p, "git") {
		if e.Path == skill && (len(e.Platforms) != 1 || e.Platforms[0] != "cursor") {
			t.Fatalf("row platforms: %v", e.Platforms)
		}
	}

	if _, err := runD(t, d, "remove", "git", "-a", "cursor", "-y", "-p", p); err != nil {
		t.Fatal(err)
	}

	if exists(skill) {
		t.Fatal("skill must go once no platform uses it")
	}
}

func TestRemoveSkillCountsClaudeCopyCoveredByDomainRow(t *testing.T) {
	ti := installTemp(t, "copy", []string{"core"}, "-a", "claude,codex")

	h, p := ti.h, ti.p
	if err := os.RemoveAll(h); err != nil {
		t.Fatal(err)
	}

	th := tempHarness(t)

	t.Chdir(t.TempDir())

	d := noHarness(t)
	if _, err := runD(t, d, "add", "caveman", "--copy", "-y", "-a", "codex", "-p", p, "--harness-root", th); err != nil {
		t.Fatal(err)
	}

	_, err := runD(t, d, "remove", "caveman", "-y", "-p", p)
	if err == nil || !strings.Contains(err.Error(), "installed as part of domain core (copy)") {
		t.Fatalf("got %v", err)
	}

	if !exists(filepath.Join(p, ".claude", "skills", "caveman")) || !exists(filepath.Join(p, ".agents", "skills", "caveman")) {
		t.Fatal("nothing may be removed on the refused call")
	}

	if _, err := runD(t, d, "remove", "caveman", "-a", "codex", "-y", "-p", p); err != nil {
		t.Fatal(err)
	}

	if exists(filepath.Join(p, ".agents", "skills", "caveman")) || !exists(filepath.Join(p, ".claude", "skills", "caveman")) {
		t.Fatal("-a codex must drop only the codex copy")
	}
}

func TestRemoveSweepsRowsWhoseSourceItemIsGone(t *testing.T) {
	t.Parallel()
	ti := installTemp(t, "link", []string{"git"})
	h, p := ti.h, ti.p

	gone := filepath.Join(h, "domains", "git", "skills", "git-release-tag")
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}

	dangling := filepath.Join(p, ".claude", "skills", "git-release-tag")
	if !exists(dangling) {
		t.Fatal("setup: link missing")
	}

	if _, err := runArgs(t, "remove", "git", "-y", "-p", p, "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	if exists(dangling) {
		t.Fatal("dangling link survived")
	}

	if rows := rowsFor(t, p, "git"); len(rows) != 0 {
		t.Fatalf("orphan rows: %+v", rows)
	}
}

func TestRemoveAddRejectBadExplicitHarnessRoot(t *testing.T) {
	t.Parallel()
	ti := installTemp(t, "copy", []string{"git"})
	h, p := ti.h, ti.p
	bad := t.TempDir()

	_, err := runArgs(t, "remove", "git", "-y", "-p", p, "--harness-root", bad)
	if err == nil || !strings.Contains(err.Error(), "remove: --harness-root rejected") {
		t.Fatalf("remove: got %v", err)
	}

	if !exists(filepath.Join(p, ".claude", "skills", "git-conventional-commits")) || len(rowsFor(t, p, "git")) == 0 {
		t.Fatal("remove changed state on rejected harness root")
	}

	if _, err := runArgs(t, "add", "core", "-y", "-p", t.TempDir(), "--harness-root", bad); err == nil {
		t.Fatal("add: want error for bad --harness-root")
	}

	_ = h
}

func TestRemoveRefusesSymlinkedPlatformRoot(t *testing.T) {
	t.Parallel()

	for _, root := range []string{".claude", ".agents"} {
		t.Run(root, func(t *testing.T) {
			t.Parallel()
			h := tempHarness(t)

			p, out := t.TempDir(), t.TempDir()
			if err := os.Symlink(out, filepath.Join(p, root)); err != nil {
				t.Fatal(err)
			}

			victim := filepath.Join(out, "skills", "victim")
			if err := os.MkdirAll(victim, 0o755); err != nil {
				t.Fatal(err)
			}

			editLock(t, p, func(l *lockfile.Lockfile) {
				l.Entries = append(l.Entries, lockfile.Entry{Domain: "git", Kind: "skills", Name: "victim", Mode: "copy", Path: filepath.Join(p, root, "skills", "victim"), Platforms: []string{"claude", "codex"}})
			})

			_, err := runArgs(t, "remove", "git", "-y", "-p", p, "--harness-root", h)
			if err == nil || !strings.Contains(err.Error(), "refus") {
				t.Fatalf("want refusal, got %v", err)
			}

			if !exists(victim) {
				t.Fatal("victim deleted")
			}

			if len(rowsFor(t, p, "git")) == 0 {
				t.Fatal("rows dropped")
			}
		})
	}
}

func TestRemoveWorksThroughSymlinkedProject(t *testing.T) {
	t.Parallel()
	h := tempHarness(t)
	src := t.TempDir()

	link := filepath.Join(t.TempDir(), "proj")
	if err := os.Symlink(src, link); err != nil {
		t.Fatal(err)
	}

	if _, err := runArgs(t, "add", "git", "--copy", "-y", "-p", link, "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	if _, err := runArgs(t, "remove", "git", "-y", "-p", link, "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	if exists(filepath.Join(src, ".claude", "skills", "git-conventional-commits")) {
		t.Fatal("skill still on disk")
	}
}
