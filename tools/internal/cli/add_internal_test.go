package cli

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func sameContent(t *testing.T, got, want string) {
	t.Helper()

	g, err := os.ReadFile(got)
	if err != nil {
		t.Fatal(err)
	}

	w, err := os.ReadFile(want)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(g, w) {
		t.Fatalf("%s differs from %s", got, want)
	}
}

func TestAddAllSkipsGated(t *testing.T) {
	h := gatedHarness(t)
	t.Setenv(gateEnv, "")

	p := t.TempDir()
	if _, err := runArgs(t, "add", "all", "-y", "-p", p, "--harness-root", h, "--copy"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Lstat(filepath.Join(p, ".claude", "skills", "gated-skill")); err == nil {
		t.Fatal("gated domain installed")
	}

	if _, err := os.Lstat(filepath.Join(p, ".claude", "skills", "myskill")); err != nil {
		t.Fatal(err)
	}
}

func TestAddGateWritesNothing(t *testing.T) {
	t.Parallel()

	h := realHarness(t)
	for _, verb := range []string{"add", "remove"} {
		for _, args := range [][]string{
			{verb, "git", "--harness-root", h},
			{verb, "-y", "--harness-root", h},
			{verb, "--harness-root", h},
		} {
			p := t.TempDir()

			_, err := runArgs(t, append(args, "-p", p)...)
			if err == nil {
				t.Fatalf("%v: want gate error", args)
			}

			if !strings.Contains(err.Error(), "as-skill "+verb+" code core -p <path> -y") || !strings.Contains(err.Error(), "default") {
				t.Errorf("%v: weak gate message: %v", args, err)
			}

			if ents, _ := os.ReadDir(p); len(ents) != 0 {
				t.Errorf("%v: wrote %d entries", args, len(ents))
			}
		}
	}
}

func TestAddDryRunPassesGateAndWritesNothing(t *testing.T) {
	t.Parallel()
	h := realHarness(t)
	p := t.TempDir()

	out, err := runArgs(t, "add", "git", "--dry-run", "-p", p, "--harness-root", h)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out, "would install") {
		t.Fatalf("no dry-run output:\n%s", out)
	}

	if ents, _ := os.ReadDir(p); len(ents) != 0 {
		t.Fatal("dry run wrote files")
	}
}

func TestAddAgentAliasAndDetected(t *testing.T) {
	t.Parallel()
	h := realHarness(t)

	p := t.TempDir()
	if err := os.Mkdir(filepath.Join(p, ".codex"), 0o755); err != nil {
		t.Fatal(err)
	}

	out, err := runArgs(t, "add", "git", "-y", "--copy", "-p", p, "--harness-root", h)
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out, "platforms: detected from .codex") {
		t.Fatalf("no detection line:\n%s", out)
	}

	if _, err = os.Stat(filepath.Join(p, ".agents", "skills", "git-conventional-commits")); err != nil {
		t.Fatalf("codex skill not placed: %v", err)
	}

	q := t.TempDir()

	out, err = runArgs(t, "add", "git", "-y", "--copy", "-a", "claude", "-p", q, "--harness-root", h)
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(out, "platforms:") {
		t.Fatalf("detection line with -a:\n%s", out)
	}

	r := t.TempDir()

	out, _ = runArgs(t, "add", "git", "-y", "--copy", "-p", r, "--harness-root", h)
	if !strings.Contains(out, "platforms: default (claude)") {
		t.Fatalf("no default line:\n%s", out)
	}
}

func TestAddDetectedUnignoredRootFailsBeforeWrite(t *testing.T) {
	t.Parallel()
	h := realHarness(t)
	p := t.TempDir()
	gitInitDir(t, p)

	if err := os.Mkdir(filepath.Join(p, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(p, ".cursor", "keep"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, c := range [][]string{{"add", "-A"}, {"-c", "user.email=a@b.c", "-c", "user.name=n", "commit", "-qm", "x"}} {
		if out, err := exec.CommandContext(context.Background(), "git", append([]string{"-C", p}, c...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", c, err, out)
		}
	}

	_, err := runArgs(t, "add", "git", "code", "-y", "-p", p, "--harness-root", h)
	if err == nil {
		t.Fatal("want guard failure")
	}

	if !strings.Contains(err.Error(), "-a claude") || !strings.Contains(err.Error(), "--copy") {
		t.Fatalf("message must name -a claude and --copy: %v", err)
	}

	if _, serr := os.Stat(filepath.Join(p, ".claude")); serr == nil {
		t.Fatal("wrote .claude before failing")
	}

	if _, serr := os.Stat(filepath.Join(p, ".agents")); serr == nil {
		t.Fatal("wrote .agents before failing")
	}

	if _, err := runArgs(t, "add", "git", "-y", "-a", "claude", "-p", p, "--harness-root", h); err != nil {
		t.Fatalf("-a claude should work: %v", err)
	}

	q := t.TempDir()
	gitInitDir(t, q)

	_ = os.Mkdir(filepath.Join(q, ".cursor"), 0o755)
	if _, err := runArgs(t, "add", "git", "-y", "--copy", "-p", q, "--harness-root", h); err != nil {
		t.Fatalf("--copy should work: %v", err)
	}
}

func TestAddUnknownName(t *testing.T) {
	t.Parallel()
	h := realHarness(t)

	_, err := runArgs(t, "add", "nonsense", "-y", "-p", t.TempDir(), "--harness-root", h)
	if err == nil || !strings.Contains(err.Error(), "as-skill list skills") || !strings.Contains(err.Error(), "git") {
		t.Fatalf("got %v", err)
	}
}

func TestAddDefaultsToSymlink(t *testing.T) {
	t.Parallel()
	harnessRoot := fakeHarnessWithSkill(t)
	projectRoot := t.TempDir()

	if err := runCLI([]string{"add", "myskill", "-y", "--harness-root", harnessRoot, "--project", projectRoot}); err != nil {
		t.Fatalf("Run add: %v", err)
	}

	dst := filepath.Join(projectRoot, ".claude", "skills", "myskill")

	fi, err := os.Lstat(dst)
	if err != nil {
		t.Fatalf("Lstat(dst): %v", err)
	}

	if fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected `add` with no flag to symlink, mode=%v", fi.Mode())
	}
}

func TestAddCopyFlagProducesRealFiles(t *testing.T) {
	t.Parallel()
	harnessRoot := fakeHarnessWithSkill(t)
	projectRoot := t.TempDir()

	if err := runCLI([]string{"add", "myskill", "--copy", "-y", "--harness-root", harnessRoot, "--project", projectRoot}); err != nil {
		t.Fatalf("Run add --copy: %v", err)
	}

	dst := filepath.Join(projectRoot, ".claude", "skills", "myskill")

	fi, err := os.Lstat(dst)
	if err != nil {
		t.Fatalf("Lstat(dst): %v", err)
	}

	if fi.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("expected `add --copy` to produce a real dir, got a symlink")
	}

	data, err := os.ReadFile(filepath.Join(dst, "SKILL.md"))
	if err != nil {
		t.Fatalf("expected copied SKILL.md to exist: %v", err)
	}

	if string(data) != "---\nname: myskill\ndescription: test\n---\n" {
		t.Fatalf("copied SKILL.md content mismatch: %q", data)
	}
}

func TestAddAllCopyAllPlatforms(t *testing.T) {
	t.Parallel()
	harness := realHarness(t)
	project := t.TempDir()

	args := []string{"add", "all", "--copy", "-y", "-a", "claude,codex,cursor,opencode", "--harness-root", harness, "--project", project}
	if _, err := runArgs(t, args...); err != nil {
		t.Fatal(err)
	}

	err := filepath.WalkDir(project, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.Type()&fs.ModeSymlink != 0 {
			t.Errorf("symlink remains: %s", p)
		}

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	skills := filepath.Join(project, ".claude", "skills")
	for _, c := range []struct{ skill, domain, rule, agent string }{
		{"git-conventional-commits", "git", "git-conventions", ""},
		{"code-plan", "code", "", "code-planner"},
	} {
		ref := filepath.Join(skills, c.skill, "references")

		src := filepath.Join(harness, "domains", c.domain)
		if c.rule != "" {
			f := filepath.Join(ref, "rules", c.rule+".md")
			if st, err := os.Lstat(f); err != nil || !st.Mode().IsRegular() {
				t.Fatalf("%s not a regular file: %v", f, err)
			}

			sameContent(t, f, filepath.Join(src, "rules", c.rule+".md"))
		}

		if c.agent != "" {
			f := filepath.Join(ref, "agents", c.agent+".md")
			if st, err := os.Lstat(f); err != nil || !st.Mode().IsRegular() {
				t.Fatalf("%s not a regular file: %v", f, err)
			}

			sameContent(t, f, filepath.Join(src, "agents", c.agent+".md"))
		}
	}

	out, _ := doctorCmd(t, harness, project)
	for _, line := range strings.Split(out, "\n") {
		if !strings.HasPrefix(line, "as-skill: doctor:") || strings.Contains(line, "warning:") {
			continue
		}

		if !strings.Contains(line, "DRIFTED") || !strings.Contains(line, "/ — recomputed hash") {
			t.Errorf("unexpected doctor failure: %s", line)
		}
	}
}

func TestAddLinkReferencesResolve(t *testing.T) {
	t.Parallel()
	harness := realHarness(t)
	project := t.TempDir()
	gitInitDir(t, project)

	if err := os.WriteFile(filepath.Join(project, ".gitignore"), []byte(".agents\n.codex\n.cursor\n.opencode\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	args := []string{"add", "git", "code", "-y", "-a", "claude,codex", "--harness-root", harness, "--project", project}
	if _, err := runArgs(t, args...); err != nil {
		t.Fatal(err)
	}

	skill := filepath.Join(project, ".claude", "skills", "git-conventional-commits")
	if st, err := os.Lstat(skill); err != nil || st.Mode()&fs.ModeSymlink == 0 {
		t.Fatalf("skill not a symlink: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(skill, "references", "rules", "git-conventions.md"))
	if err != nil {
		t.Fatal(err)
	}

	want, _ := os.ReadFile(filepath.Join(harness, "domains", "git", "rules", "git-conventions.md"))
	if !bytes.Equal(got, want) {
		t.Fatal("rule content mismatch through symlinked skill")
	}

	if _, err := os.ReadFile(filepath.Join(project, ".claude", "skills", "code-plan", "references", "agents", "code-planner.md")); err != nil {
		t.Fatal(err)
	}
}

func TestUnknownPlatformFailsListingValid(t *testing.T) {
	t.Parallel()

	err := runCLI([]string{"add", "all", "-y", "-a", "vim", "--project", t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "claude, codex, cursor, opencode") {
		t.Fatalf("got %v", err)
	}
}
