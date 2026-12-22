package doctor

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
)

func put(t *testing.T, path, body string) string {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestStatusesWorstFlagPerRow(t *testing.T) {
	t.Parallel()

	project, harness := t.TempDir(), t.TempDir()
	at := func(n string) string { return filepath.Join(project, ".claude", "rules", n) }
	src := put(t, filepath.Join(harness, "src.md"), "new")
	sum := fsys.HashBytes([]byte("old"))

	put(t, at("ok.md"), "old")
	put(t, at("stale.md"), "old")
	put(t, at("drift.md"), "edited")
	put(t, at("both.md"), "edited")
	put(t, at("broken.md"), "old")
	put(t, at("cannot.md"), "edited")
	put(t, at("stray.md"), "x")

	if err := os.Symlink(filepath.Join(harness, "gone"), at("gone.md")); err != nil {
		t.Fatal(err)
	}

	row := func(name string, mode lockfile.Mode, source string) lockfile.Entry {
		return lockfile.Entry{Domain: "d", Kind: "rules", Name: name, Mode: mode, Path: at(name), Source: source}
	}
	render := func(name, srcSum string) lockfile.Entry {
		e := row(name, lockfile.ModeRender, src)
		e.SHA256, e.SrcSHA256 = sum, srcSum

		return e
	}
	cannot := lockfile.Entry{
		Domain: "d", Kind: "rules", Mode: lockfile.ModeCopy, Path: filepath.Dir(at("x")), SHA256: sum,
		Source: filepath.Join(harness, "nowhere"),
	}

	lock := &lockfile.Lockfile{Entries: []lockfile.Entry{
		render("ok.md", fsys.HashBytes([]byte("new"))),
		render("stale.md", sum),
		render("drift.md", fsys.HashBytes([]byte("new"))),
		render("both.md", sum),
		row("broken.md", lockfile.ModeLink, src),
		row("gone.md", lockfile.ModeLink, filepath.Join(harness, "gone")),
		row("missing.md", lockfile.ModeCopy, src),
		cannot,
	}}

	rep, err := Statuses(Input{ProjectRoot: project, HarnessRoot: harness, HarnessOK: true, Lock: lock, Entries: lock.Entries})
	if err != nil {
		t.Fatal(err)
	}

	want := []string{
		HealthOK, HealthStale, HealthDrifted, HealthDrifted, HealthBroken, HealthSourceGone, HealthMissing, CannotVerify,
	}
	for i, w := range want {
		if rep.Rows[i].Status != w {
			t.Errorf("row %d %s: status %s, want %s (%v)", i, rep.Rows[i].Path, rep.Rows[i].Status, w, rep.Rows[i].Flags)
		}
	}

	if both := rep.Rows[3]; !both.Has(HealthStale) || !both.Has(HealthDrifted) {
		t.Errorf("both flags must be listed: %v", both.Flags)
	}

	var untracked []string
	for _, r := range rep.Rows[len(want):] {
		untracked = append(untracked, r.Status+" "+filepath.Base(r.Path))
	}

	if !slices.Equal(untracked, []string{"UNTRACKED cannot.md", "UNTRACKED stray.md"}) {
		t.Errorf("untracked rows %v", untracked)
	}
}

func TestStatusesUntrackedDuplicatesAndNotes(t *testing.T) {
	t.Parallel()

	project := t.TempDir()
	for _, dir := range []string{".claude/skills", ".agents/skills", ".cursor/skills"} {
		put(t, filepath.Join(project, dir, "twice", "SKILL.md"), "x")
	}

	lock := &lockfile.Lockfile{Entries: []lockfile.Entry{{
		Domain: "d", Kind: "skills", Name: "twice", Mode: lockfile.ModeCopy,
		Path: filepath.Join(project, ".claude", "skills", "twice"), Platforms: []string{"claude", "cursor", "opencode"},
	}}}

	rep, err := Statuses(Input{ProjectRoot: project, Lock: lock, Entries: lock.Entries})
	if err != nil {
		t.Fatal(err)
	}

	var statuses []string
	for _, r := range rep.Rows {
		statuses = append(statuses, r.Status)
	}

	want := []string{HealthOK, HealthUntracked, DuplicateSkill}
	if !slices.Equal(statuses, want) {
		t.Fatalf("statuses %v, want %v", statuses, want)
	}

	dup := rep.Rows[2]
	if dup.Skill != "twice" || len(dup.Dirs) != 3 || !slices.Equal(dup.Platforms, []string{"cursor", "opencode"}) {
		t.Fatalf("duplicate row %+v", dup)
	}

	if len(rep.Notes) == 0 || rep.Notes[0].Code != Unverified {
		t.Fatalf("notes %+v", rep.Notes)
	}

	msgs := Duplicates(project, lock)
	if len(msgs) != 2 || msgs[0] != `skill "twice" is in .agents/skills and .cursor/skills and .claude/skills — cursor sees it twice` {
		t.Fatalf("Duplicates strings changed: %q", msgs)
	}
}
