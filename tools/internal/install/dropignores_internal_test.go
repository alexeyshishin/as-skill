package install

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()

	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return string(b)
}

func TestDropIgnoresKeepsForeignLinesAndCRLF(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	path := filepath.Join(project, ".gitignore")
	writeFile(t, path, "node_modules\r\n/.claude\r\n\r\n# keep\r\n/.as-skill\r\nlast")

	if err := DropIgnores(project, []string{"/.claude", "/.as-skill"}); err != nil {
		t.Fatal(err)
	}

	if got, want := readFile(t, path), "node_modules\r\n\r\n# keep\r\nlast"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestDropIgnoresDropsOnlyLastDuplicateAndSkipsAbsent(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	path := filepath.Join(project, ".gitignore")
	writeFile(t, path, "/.claude\nx\n/.claude\n")

	if err := DropIgnores(project, []string{"/.claude", "/.nothing"}); err != nil {
		t.Fatal(err)
	}

	if got, want := readFile(t, path), "/.claude\nx\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestDropIgnoresUntouchedWhenNothingMatches(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	path := filepath.Join(project, ".gitignore")
	writeFile(t, path, "a\n  /.claude\n")

	before, _ := os.Stat(path)

	if err := DropIgnores(project, []string{"/.claude"}); err != nil {
		t.Fatal(err)
	}

	after, _ := os.Stat(path)
	if got := readFile(t, path); got != "a\n  /.claude\n" || !after.ModTime().Equal(before.ModTime()) {
		t.Fatalf("file rewritten: %q", got)
	}
}

func TestIgnoreDropsRequiresRecordLineNoRowsAndGone(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	writeFile(t, filepath.Join(project, ".gitignore"), "/.claude\n/.as-skill\n/.codex\n/.cursor\n")

	lock := &lockfile.Lockfile{
		Entries: []lockfile.Entry{{Path: filepath.Join(project, ".cursor", "skills", "x")}},
		Ignores: []string{"/.claude", "/.codex", "/.cursor", "/.agents"},
	}
	gone := func(string) bool { return true }

	got := IgnoreDrops(project, lock, gone)
	if want := []string{"/.claude", "/.codex"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}

	if got := IgnoreDrops(project, lock, func(string) bool { return false }); len(got) != 0 {
		t.Fatalf("root still on disk, dropped %v", got)
	}
}

func TestPredictGoneForeignFileKeepsRoot(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	writeFile(t, filepath.Join(project, ".claude", "settings.local.json"), "{}")
	writeFile(t, filepath.Join(project, ".claude", "skills", "a", "SKILL.md"), "x")
	writeFile(t, filepath.Join(project, ".codex", "skills", "a", "SKILL.md"), "x")
	writeFile(t, filepath.Join(project, lockfile.Dir, lockfile.File), "{}")

	removed := []string{
		filepath.Join(project, ".claude", "skills", "a"),
		filepath.Join(project, ".codex", "skills", "a"),
	}
	gone := PredictGone(project, &lockfile.Lockfile{}, removed)

	if gone(".claude") {
		t.Error("settings.local.json is foreign, root must stay")
	}

	if !gone(".codex") {
		t.Error("everything under .codex is removed")
	}

	if !gone(lockfile.Dir) {
		t.Error("lockfile goes with the last row")
	}

	if !gone(".missing") {
		t.Error("absent root is gone")
	}

	rows := &lockfile.Lockfile{Entries: []lockfile.Entry{{Path: "x"}}}
	if PredictGone(project, rows, removed)(lockfile.Dir) {
		t.Error("lockfile stays while rows remain")
	}
}
