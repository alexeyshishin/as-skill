package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alexeyshishin/as-skill/tools/internal/iostreams"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
)

func TestHelpText(t *testing.T) {
	t.Parallel()

	out, err := runArgs(t, "help")
	if err != nil {
		t.Fatal(err)
	}

	for _, w := range []string{"add", "remove", "list", "doctor", "Advanced:", "--copy", "--dry-run", "-a, --agent", "hooks", "check"} {
		if !strings.Contains(out, w) {
			t.Errorf("help lacks %q", w)
		}
	}

	for _, w := range []string{"install domain", "--force", "--platform", "--harness-root", "uninstall", "status"} {
		if strings.Contains(out, w) {
			t.Errorf("help must not mention %q", w)
		}
	}
}

func TestCoreLockfileMigrationAddThenRemove(t *testing.T) {
	t.Parallel()
	harnessRoot := t.TempDir()

	skillDir := filepath.Join(harnessRoot, "domains", "core", "skills", "caveman")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: caveman\ndescription: test\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(harnessRoot, "domains", "core", "manifest.yaml"), []byte("name: core\ndescription: core skills\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	markHarness(t, harnessRoot)

	projectRoot := t.TempDir()

	dst := filepath.Join(projectRoot, ".claude", "skills", "caveman")
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(skillDir, dst); err != nil {
		t.Fatal(err)
	}

	seed := &lockfile.Lockfile{}
	seed.Record(lockfile.Entry{
		Domain: "core", Kind: "skill", Name: "caveman",
		Mode: "link", Path: dst, Source: skillDir,
		InstalledAt: time.Now(),
	})

	if err := seed.Save(projectRoot); err != nil {
		t.Fatal(err)
	}

	if err := runCLI([]string{"add", "core", "-y", "--harness-root", harnessRoot, "--project", projectRoot}); err != nil {
		t.Fatalf("Run add core: %v", err)
	}

	afterInstall, err := lockfile.Load(projectRoot)
	if err != nil {
		t.Fatalf("lockfile.Load after add: %v", err)
	}

	var caveman []lockfile.Entry

	for _, e := range afterInstall.Entries {
		if e.Domain == "core" && e.Name == "caveman" {
			caveman = append(caveman, e)
		}
	}

	if len(caveman) != 1 {
		t.Fatalf("expected exactly 1 lockfile row for core/caveman after reinstall (no duplicate), got %d: %+v", len(caveman), caveman)
	}

	if caveman[0].Kind != "skills" {
		t.Fatalf("expected migrated row to carry kind %q, got %q", "skills", caveman[0].Kind)
	}

	if err = runCLI([]string{"remove", "core", "-y", "--harness-root", harnessRoot, "--project", projectRoot}); err != nil {
		t.Fatalf("Run remove domain core: %v", err)
	}

	if _, err = os.Lstat(dst); !os.IsNotExist(err) {
		t.Fatalf("expected caveman to be removed from disk, Lstat err = %v", err)
	}

	final, err := lockfile.Load(projectRoot)
	if err != nil {
		t.Fatalf("lockfile.Load after remove: %v", err)
	}

	for _, e := range final.Entries {
		if e.Domain == "core" {
			t.Fatalf("expected no orphaned core lockfile rows after remove, found %+v", e)
		}
	}
}

func TestMainListPlatformsWritesStdout(t *testing.T) {
	t.Parallel()

	iosBufs := iostreams.Test()

	ios, out, errb := iosBufs.IO, iosBufs.Out, iosBufs.Err
	if err := Main([]string{"list", "platforms"}, ios); err != nil {
		t.Fatal(err)
	}

	if out.Len() == 0 || errb.Len() != 0 {
		t.Fatalf("out=%q err=%q", out, errb)
	}
}

func TestMainBareInvocationUsageOnStderr(t *testing.T) {
	t.Parallel()

	iosBufs := iostreams.Test()
	ios, out, errb := iosBufs.IO, iosBufs.Out, iosBufs.Err

	err := Dispatch(nil, Deps{IO: ios, Interactive: func() bool { return false }})
	if err == nil || err.Error() != "no command given" {
		t.Fatalf("err = %v", err)
	}

	if out.Len() != 0 || !strings.HasPrefix(errb.String(), "as-skill — ") {
		t.Fatalf("out=%q err=%q", out, errb)
	}
}
