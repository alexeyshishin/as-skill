package harness

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
)

func presetRegistry() *Registry {
	return &Registry{Domains: map[string]*Manifest{"git": {}, "core": {}}, Order: []string{"core", "git"}}
}

func writePreset(t *testing.T, root, name, body string) string {
	t.Helper()

	path := PresetPath(root, name)

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	return path
}

func TestLoadPresetReadsEveryKey(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		body string
		want Preset
	}{
		"domains-only": {
			body: "name: domains-only\ndomains:\n  - git\n",
			want: Preset{Name: "domains-only", Domains: []string{"git"}},
		},
		"full": {
			body: "# c\nname: full\ndescription: A / B: C\ndomains:\n  - git\n  - core\n" +
				"platforms:\n  - claude\n  - codex\nmode: symlink\nhooks:\n  - a.sh\n",
			want: Preset{
				Name: "full", Description: "A / B: C", Domains: []string{"git", "core"},
				Platforms: []string{"claude", "codex"}, Mode: lockfile.ModeLink,
				Hooks: []string{"a.sh"}, HasHooks: true,
			},
		},
		"no-hooks": {
			body: "name: no-hooks\ndomains:\n  - core\nmode: copy\nhooks: []\n",
			want: Preset{Name: "no-hooks", Domains: []string{"core"}, Mode: lockfile.ModeCopy, HasHooks: true},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			writePreset(t, root, name, tc.body)

			got, err := LoadPreset(root, presetRegistry(), name)
			if err != nil {
				t.Fatal(err)
			}

			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestLoadPresetRejectsBadNames(t *testing.T) {
	t.Parallel()

	for _, n := range []string{"A", "a_b", "-a", "manual", strings.Repeat("a", 65)} {
		root := t.TempDir()
		writePreset(t, root, n, "name: "+n+"\ndomains:\n  - git\n")

		if _, err := LoadPreset(root, presetRegistry(), n); err == nil {
			t.Errorf("name %q accepted", n)
		}
	}
}

func TestLoadPresetsRejectsBrokenManifests(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"name":     "name: other\ndomains:\n  - git\n",
		"domains":  "name: p\ndomains: []\n",
		"unknown":  "name: p\ndomains:\n  - nope\n",
		"platform": "name: p\ndomains:\n  - git\nplatforms:\n  - vim\n",
		"mode":     "name: p\ndomains:\n  - git\nmode: hardlink\n",
		"key":      "name: p\ndomain: git\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root := t.TempDir()
			path := writePreset(t, root, "p", body)

			if _, err := LoadPresets(root, presetRegistry()); err == nil || !strings.Contains(err.Error(), path) {
				t.Fatalf("err %v", err)
			}
		})
	}
}

func TestLoadPresetsWithoutDirectory(t *testing.T) {
	t.Parallel()

	got, err := LoadPresets(t.TempDir(), presetRegistry())
	if err != nil || got != nil {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestRepositoryPresetsLoad(t *testing.T) {
	t.Parallel()

	root, err := ResolveHarnessRoot(".")
	if err != nil {
		t.Fatal(err)
	}

	reg, err := LoadRegistry(root)
	if err != nil {
		t.Fatal(err)
	}

	presets, err := LoadPresets(root, reg)
	if err != nil {
		t.Fatal(err)
	}

	have := map[string]string{}
	for _, p := range presets {
		have[p.Name] = strings.Join(p.Domains, " ")
	}

	for name, domains := range map[string]string{
		"backend-devops": "code git devops core",
		"docs-content":   "docs content git",
		"academic-pkb":   "university obsidian core",
	} {
		if have[name] != domains {
			t.Errorf("%s: domains %q, want %q", name, have[name], domains)
		}
	}
}
