package cli

import (
	"path/filepath"
	"reflect"
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func linkAnswers(p string, plats ...string) map[string]any {
	return guardAnswers(p, plats)
}

func TestDialogGitignoreDefaultOnForSymlink(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), gitProject(t)
	writeFile(t, filepath.Join(p, ".gitignore"), "bin/")
	fp := newFake(t, linkAnswers(p, "claude"))

	if _, err := runD(t, enableDialog(t, fp), "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	want := []prompt.Toggle{{Label: ignoreLabel, Lines: []string{"+ /.as-skill", "+ /.claude"}, On: true}}
	if !reflect.DeepEqual(fp.toggles, want) {
		t.Fatalf("toggles %+v", fp.toggles)
	}

	if got := readOr(filepath.Join(p, ".gitignore")); got != "bin/\n/.as-skill\n/.claude\n" {
		t.Errorf(".gitignore %q", got)
	}
}

func TestDialogGitignoreFiltersIgnoredEntries(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), gitProject(t)
	writeFile(t, filepath.Join(p, ".gitignore"), ".claude/\r\n")
	fp := newFake(t, linkAnswers(p, "claude"))

	if _, err := runD(t, enableDialog(t, fp), "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	if got := readOr(filepath.Join(p, ".gitignore")); got != ".claude/\r\n/.as-skill\r\n" {
		t.Errorf(".gitignore %q", got)
	}
}

func TestDialogGitignoreUncheckedWritesNothing(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), gitProject(t)
	fp := newFake(t, linkAnswers(p, "claude"))
	fp.flip = []any{false}

	if _, err := runD(t, enableDialog(t, fp), "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	if exists(filepath.Join(p, ".gitignore")) {
		t.Error(".gitignore written despite the box being off")
	}
}

func TestDialogGitignoreDefaultOffForCopy(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), gitProject(t)
	ans := linkAnswers(p, "claude")
	ans["mode"] = "copy"
	fp := newFake(t, ans)

	if _, err := runD(t, enableDialog(t, fp), "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	want := []prompt.Toggle{{Label: ignoreLabel, Lines: []string{"+ /.as-skill"}}}
	if !reflect.DeepEqual(fp.toggles, want) {
		t.Fatalf("toggles %+v", fp.toggles)
	}

	if exists(filepath.Join(p, ".gitignore")) {
		t.Error(".gitignore written in copy mode by default")
	}
}

func TestDialogGuardIgnoreKeepsSymlinks(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), gitProject(t)
	ans := linkAnswers(p, "claude", "codex")
	ans["guard:codex"] = "ignore"
	fp := newFake(t, ans)

	if _, err := runD(t, enableDialog(t, fp), "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	if len(fp.toggles) != 1 || fp.toggles[0].Required == "" {
		t.Fatalf("toggle must be required: %+v", fp.toggles)
	}

	want := "/.agents\n/.as-skill\n/.claude\n/.codex\n"
	if got := readOr(filepath.Join(p, ".gitignore")); got != want {
		t.Errorf(".gitignore %q, want %q", got, want)
	}

	if !isLink(filepath.Join(p, ".claude", "skills", "git-conventional-commits")) {
		t.Error("expected symlink install")
	}
}

func TestDialogGitignoreDryRunPreviewsOnly(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), gitProject(t)
	ans := linkAnswers(p, "claude", "codex")
	ans["guard:codex"] = "ignore"
	fp := newFake(t, ans)

	out, err := runD(t, enableDialog(t, fp), "add", "--dry-run", "--harness-root", h)
	if err != nil {
		t.Fatal(err)
	}

	if exists(filepath.Join(p, ".gitignore")) {
		t.Errorf("dry run wrote .gitignore: %s", out)
	}
}

func TestDialogGitignoreCreatedOutsideGit(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), t.TempDir()
	fp := newFake(t, linkAnswers(p, "claude"))

	if _, err := runD(t, enableDialog(t, fp), "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	if got := readOr(filepath.Join(p, ".gitignore")); got != "/.as-skill\n/.claude\n" {
		t.Errorf(".gitignore %q", got)
	}
}

func TestDialogGitignoreOutsideGitSkipsListedLines(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), t.TempDir()
	writeFile(t, filepath.Join(p, ".gitignore"), "# local\n.claude/\n")
	fp := newFake(t, linkAnswers(p, "claude"))

	if _, err := runD(t, enableDialog(t, fp), "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	if got := readOr(filepath.Join(p, ".gitignore")); got != "# local\n.claude/\n/.as-skill\n" {
		t.Errorf(".gitignore %q", got)
	}
}
