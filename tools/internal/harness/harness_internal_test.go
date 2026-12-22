package harness

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeHarness(t *testing.T, dir, module string) {
	t.Helper()

	for p, c := range map[string]string{
		"go.mod":                       "module " + module + "\n\ngo 1.22\n",
		"tools/main.go":                "package main\n",
		"domains/x/manifest.yaml":      "name: x\n",
		"domains/x/skills/s1/SKILL.md": "---\nname: s1\ndescription: does s1\n---\nbody\n",
		"domains/x/skills/nodoc/f":     "",
	} {
		full := filepath.Join(dir, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(full, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLocatorLocate(t *testing.T) {
	resolve := func(p string) string {
		r, err := filepath.EvalSymlinks(p)
		if err != nil {
			t.Fatal(err)
		}

		return r
	}
	good := resolve(t.TempDir())
	writeHarness(t, good, "github.com/alexeyshishin/as-skill")
	bad := resolve(t.TempDir())
	writeHarness(t, bad, "other")
	unrelated := resolve(t.TempDir())

	if err := os.WriteFile(filepath.Join(good, "as-skill"), nil, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(unrelated, "as-skill"), nil, 0o755); err != nil {
		t.Fatal(err)
	}

	loc := Locator{Executable: func() (string, error) { return filepath.Join(good, "as-skill"), nil }}

	t.Chdir(filepath.Join(good, "domains", "x"))

	if got, err := loc.Locate(""); err != nil || got != good {
		t.Fatalf("cwd walk-up: %q %v", got, err)
	}

	t.Chdir(unrelated)

	if got, err := loc.Locate(""); err != nil || got != good {
		t.Fatalf("exe fallback: %q %v", got, err)
	}

	t.Chdir(bad)

	if got, err := loc.Locate(""); err != nil || got != good {
		t.Fatalf("marker rejection should fall to exe: %q %v", got, err)
	}

	link := filepath.Join(unrelated, "bin")
	if err := os.Symlink(filepath.Join(good, "as-skill"), link); err != nil {
		t.Fatal(err)
	}

	loc = Locator{Executable: func() (string, error) { return link, nil }}
	if got, err := loc.Locate(""); err != nil || got != good {
		t.Fatalf("symlinked exe: %q %v", got, err)
	}

	loc = Locator{Executable: func() (string, error) { return filepath.Join(unrelated, "as-skill"), nil }}
	if _, err := loc.Locate(""); err == nil {
		t.Fatal("expected error with no valid harness")
	}

	if _, err := loc.Locate(bad); err == nil {
		t.Fatal("flag pointing at a non-harness dir must be rejected")
	}

	if got, err := loc.Locate(good); err != nil || got != good {
		t.Fatalf("valid flag: %q %v", got, err)
	}

	if got, err := ResolveHarnessRoot(bad); err != nil || got != bad {
		t.Fatalf("legacy resolver unchanged: %q %v", got, err)
	}
}

func TestSkills(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeHarness(t, dir, "github.com/alexeyshishin/as-skill")

	got, err := Skills(dir, "x")
	if err != nil || len(got) != 1 || got[0].Name != "s1" || got[0].Description != "does s1" {
		t.Fatalf("%+v %v", got, err)
	}

	if got, err := Skills(dir, "nope"); err != nil || got != nil {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestSkillOwnerRejectsPathLikeNames(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	writeHarness(t, dir, "github.com/alexeyshishin/as-skill")

	reg, err := LoadRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}

	if got := reg.SkillOwner(dir, "s1"); got != "x" {
		t.Fatalf("s1 owner %q", got)
	}

	for _, n := range []string{"", ".", "..", "s1/..", "../x/skills/s1", `s1\..`} {
		if got := reg.SkillOwner(dir, n); got != "" {
			t.Errorf("SkillOwner(%q) = %q, want empty", n, got)
		}
	}
}

func TestParseManifestStrict(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name, body, wantErr string
		env                 []string
	}{
		{"flow-env", "name: x\nrequires_env: [A, B]\n", "requires_env must be a dash list or []", nil},
		{"flow-bin", "name: x\nrequires_bin: [git]\n", "requires_bin must be a dash list or []", nil},
		{"empty-flow", "name: x\nrequires_env: []\nrequires_bin: []\n", "", nil},
		{"dash", "name: x\n# c\n\nrequires_env:\n  - A\n  - B\n", "", []string{"A", "B"}},
		{"unknown", "name: x\nrequires_envs: []\n", `unknown top-level key "requires_envs"`, nil},
	}
	for _, c := range cases {
		p := filepath.Join(t.TempDir(), "manifest.yaml")
		if err := os.WriteFile(p, []byte(c.body), 0o644); err != nil {
			t.Fatal(err)
		}

		m, err := ParseManifest(p)
		if c.wantErr != "" {
			if err == nil || !strings.Contains(err.Error(), c.wantErr) || !strings.Contains(err.Error(), p) {
				t.Errorf("%s: err = %v, want %q naming file", c.name, err, c.wantErr)
			}

			continue
		}

		if err != nil || !reflect.DeepEqual(m.RequiresEnv, c.env) {
			t.Errorf("%s: m=%+v err=%v", c.name, m, err)
		}
	}
}

func TestParseManifestSupportHooks(t *testing.T) {
	t.Parallel()

	p := filepath.Join(t.TempDir(), "manifest.yaml")
	if err := os.WriteFile(p, []byte("name: x\nsupport_hooks:\n  - a.sh\n  - b.sh\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := ParseManifest(p)
	if err != nil || !reflect.DeepEqual(m.SupportHooks, []string{"a.sh", "b.sh"}) {
		t.Fatalf("m=%+v err=%v", m, err)
	}
}
