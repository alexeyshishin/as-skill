package lockfile

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLockfileRoundTrip(t *testing.T) {
	t.Parallel()
	projectRoot := t.TempDir()

	lock := &Lockfile{}
	entry := Entry{
		Domain:      "git",
		Kind:        "skill",
		Name:        "git-conventional-commits",
		Mode:        "link",
		Path:        filepath.Join(projectRoot, ".claude", "skills", "git-conventional-commits"),
		Source:      "/harness/domains/git/skills/git-conventional-commits",
		InstalledAt: time.Now(),
	}
	lock.Record(entry)

	if err := lock.Save(projectRoot); err != nil {
		t.Fatalf("save: %v", err)
	}

	loaded, err := Load(projectRoot)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if len(loaded.Entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(loaded.Entries))
	}

	got, ok := loaded.Owns(entry.Path)
	if !ok {
		t.Fatalf("Owns(%q) = false, want true", entry.Path)
	}

	if got.Domain != entry.Domain || got.Kind != entry.Kind || got.Name != entry.Name || got.Source != entry.Source {
		t.Fatalf("round-tripped entry = %+v, want %+v", got, entry)
	}

	if _, ok := loaded.Owns(filepath.Join(projectRoot, "nope")); ok {
		t.Fatal("Owns() found an entry for a path that was never recorded")
	}
}

func TestRealLockfileRoundTripsByteIdentical(t *testing.T) {
	t.Parallel()

	orig, err := os.ReadFile(filepath.Join("testdata", ".claude", "skills-lock.json"))
	if err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	if err = os.MkdirAll(filepath.Join(root, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err = os.WriteFile(filepath.Join(root, ".claude", "skills-lock.json"), orig, 0o644); err != nil {
		t.Fatal(err)
	}

	lf, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}

	for _, e := range lf.Entries {
		if len(e.Platforms) != 1 || e.Platforms[0] != "claude" {
			t.Fatalf("entry %s loaded with platforms %v, want [claude]", e.Name, e.Platforms)
		}
	}

	if err = lf.Save(root); err != nil {
		t.Fatal(err)
	}

	got, err := os.ReadFile(Path(root))
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(got, orig) {
		t.Fatal("re-saved lockfile differs from original bytes")
	}

	if _, err := os.Lstat(filepath.Join(root, ".claude")); !os.IsNotExist(err) {
		t.Fatalf("legacy .claude/ left behind: %v", err)
	}
}

func TestSaveKeepsNonEmptyLegacyDir(t *testing.T) {
	t.Parallel()
	root := t.TempDir()

	claude := filepath.Join(root, ".claude")
	if err := os.MkdirAll(filepath.Join(claude, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(legacyPath(root), []byte(`{"entries":[{"domain":"d","kind":"skills","name":"s","mode":"link","path":"/p/s","source":"/s","installed_at":"2024-01-01T00:00:00Z"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}

	lf, err := Load(root)
	if err != nil || len(lf.Entries) != 1 {
		t.Fatalf("legacy load: %+v %v", lf, err)
	}

	if err = lf.Save(root); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(legacyPath(root)); !os.IsNotExist(err) {
		t.Fatalf("legacy lockfile not removed: %v", err)
	}

	if _, err := os.Stat(filepath.Join(claude, "skills")); err != nil {
		t.Fatalf(".claude/ content lost: %v", err)
	}

	if _, err := os.Stat(Path(root)); err != nil {
		t.Fatal(err)
	}
}

func TestLoadPrefersNewPath(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	for p, name := range map[string]string{Path(root): "new", legacyPath(root): "old"} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(p, []byte(`{"entries":[{"domain":"d","kind":"skills","name":"`+name+`","mode":"link","path":"/p","source":"/s","installed_at":"2024-01-01T00:00:00Z"}]}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	lf, err := Load(root)
	if err != nil || len(lf.Entries) != 1 || lf.Entries[0].Name != "new" {
		t.Fatalf("Load = %+v %v, want the .as-skill entry", lf, err)
	}
}

func TestSaveEmptyRemovesLockfile(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	lf := &Lockfile{}
	lf.Record(Entry{Domain: "d", Kind: "skills", Name: "s", Mode: "link", Path: "/p/s"})

	if err := lf.Save(root); err != nil {
		t.Fatal(err)
	}

	lf.RemoveAllAt("/p/s")

	if err := lf.Save(root); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Lstat(filepath.Join(root, Dir)); !os.IsNotExist(err) {
		t.Fatalf("%s/ left after last entry removed: %v", Dir, err)
	}
}

func TestSameNameDifferentPathsDoNotCollide(t *testing.T) {
	t.Parallel()

	lf := &Lockfile{}
	a := Entry{Domain: "d", Kind: "skills", Name: "s", Mode: "link", Path: "/p/.claude/skills/s"}
	b := Entry{Domain: "d", Kind: "skills", Name: "s", Mode: "render", Path: "/p/.agents/skills/s", Platforms: []string{"codex"}, SrcSHA256: "abc"}

	lf.Record(a)
	lf.Record(b)

	if len(lf.Entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(lf.Entries))
	}

	lf.Record(a)

	if len(lf.Entries) != 2 {
		t.Fatalf("re-record duplicated: %d entries", len(lf.Entries))
	}

	if e, ok := lf.FindAt("d", "skills", "s", b.Path); !ok || e.Mode != "render" || e.SrcSHA256 != "abc" {
		t.Fatalf("FindAt = %+v, %v", e, ok)
	}

	if _, ok := lf.Find("d", "skills", "s"); !ok {
		t.Fatal("legacy Find lost")
	}

	lf.RemoveAt("d", "skills", "s", a.Path)

	if len(lf.Entries) != 1 || lf.Entries[0].Path != b.Path {
		t.Fatalf("RemoveAt wrong: %+v", lf.Entries)
	}

	root := t.TempDir()
	if err := lf.Save(root); err != nil {
		t.Fatal(err)
	}

	back, err := Load(root)
	if err != nil || len(back.Entries[0].Platforms) != 1 || back.Entries[0].Platforms[0] != "codex" {
		t.Fatalf("platforms not preserved: %+v %v", back, err)
	}
}

func TestCovers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	src := filepath.Join(dir, "src")
	if err := os.MkdirAll(filepath.Join(src, "a"), 0o755); err != nil {
		t.Fatal(err)
	}

	skills := filepath.Join(dir, ".claude", "skills")
	lf := &Lockfile{}
	lf.Record(Entry{Domain: "d", Kind: "skills", Name: "", Mode: "copy", Path: skills, Source: src})
	lf.Record(Entry{Domain: "d", Kind: "skill", Name: "x", Mode: "link", Path: filepath.Join(skills, "x"), Source: "/s"})

	for p, want := range map[string]bool{
		filepath.Join(skills, "a"):         true,
		filepath.Join(skills, "x"):         true,
		filepath.Join(skills, "b"):         false,
		filepath.Join(dir, "other", "a"):   false,
		filepath.Join(skills, "a", "deep"): false,
	} {
		if got := lf.Covers(p); got != want {
			t.Errorf("Covers(%s) = %v, want %v", p, got, want)
		}
	}
}

func TestRemoveAllAtIgnoresKind(t *testing.T) {
	t.Parallel()

	lf := &Lockfile{}
	lf.Record(Entry{Domain: "d", Kind: "skill", Name: "x", Path: "/p/x"})
	lf.Record(Entry{Domain: "d", Kind: "skills", Name: "x", Path: "/p/x"})
	lf.Record(Entry{Domain: "d", Kind: "skills", Name: "y", Path: "/p/y"})
	lf.RemoveAllAt("/p/x")

	if len(lf.Entries) != 1 || lf.Entries[0].Name != "y" {
		t.Fatalf("%+v", lf.Entries)
	}
}

func TestSaveAtomic(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	lock := &Lockfile{}
	lock.Record(Entry{Domain: "git", Kind: "skill", Name: "a", Mode: "link", Path: "/p/a"})

	if err := lock.Save(root); err != nil {
		t.Fatal(err)
	}

	lock.Record(Entry{Domain: "git", Kind: "skill", Name: "b", Mode: "link", Path: "/p/b"})

	if err := lock.Save(root); err != nil {
		t.Fatal(err)
	}

	loaded, err := Load(root)
	if err != nil || len(loaded.Entries) != 2 {
		t.Fatalf("load: %v %+v", err, loaded)
	}

	fi, err := os.Stat(Path(root))
	if err != nil || fi.Mode().Perm() != 0o644 {
		t.Fatalf("mode: %v %v", fi, err)
	}

	ents, _ := os.ReadDir(filepath.Dir(Path(root)))
	if len(ents) != 1 {
		t.Fatalf("leftover files: %v", ents)
	}
}

func TestCloneIsDeep(t *testing.T) {
	t.Parallel()

	lf := &Lockfile{Entries: []Entry{{
		Domain: "code", Kind: KindHooks, Path: "/p/a", Platforms: []string{"claude", "codex"}, Items: []string{"x", "y"},
	}}}

	cp := lf.Clone()
	cp.Entries[0].Platforms[0] = "changed"
	cp.Entries[0].Items[0] = "changed"
	cp.Entries[0].Path = "/p/b"
	cp.Entries = append(cp.Entries, Entry{Domain: "extra"})

	got := lf.Entries[0]
	if len(lf.Entries) != 1 || got.Path != "/p/a" || got.Platforms[0] != "claude" || got.Items[0] != "x" {
		t.Fatalf("original mutated through clone: %+v", lf.Entries)
	}
}
