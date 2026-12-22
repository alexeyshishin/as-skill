package harness

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseManifestUnquotes(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "manifest.yaml")
	body := "name: \"x\"\ndescription: \"Dev loop: plan, build.\"\nrequires_env:\n  - 'A'\ntargets:\n  skills: \"${CLAUDE_HOME}/skills\"\n"

	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := ParseManifest(path)
	if err != nil {
		t.Fatal(err)
	}

	if m.Name != "x" || m.Description != "Dev loop: plan, build." {
		t.Fatalf("got %q %q", m.Name, m.Description)
	}

	if len(m.RequiresEnv) != 1 || m.RequiresEnv[0] != "A" || m.Targets["skills"] != "${CLAUDE_HOME}/skills" {
		t.Fatalf("got %v %v", m.RequiresEnv, m.Targets)
	}
}

func TestRepoManifestsQuoteColonValues(t *testing.T) {
	t.Parallel()

	root := filepath.Join("..", "..", "..")

	var paths []string

	for _, pattern := range []string{"domains/*/manifest.yaml", "presets/*/manifest.yaml"} {
		found, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			t.Fatal(err)
		}

		paths = append(paths, found...)
	}

	if len(paths) == 0 {
		t.Fatal("no manifests found")
	}

	for _, p := range paths {
		checkManifestColons(t, p)
	}
}

func checkManifestColons(t *testing.T, path string) {
	t.Helper()

	data, err := fs.ReadFile(os.DirFS(filepath.Dir(path)), filepath.Base(path))
	if err != nil {
		t.Fatal(err)
	}

	for i, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		_, val, ok := strings.Cut(strings.TrimPrefix(trimmed, "- "), ": ")
		if !ok {
			continue
		}

		val = strings.TrimSpace(val)
		quoted := val != "" && (val[0] == '"' || val[0] == '\'')

		if strings.Contains(val, ": ") && !quoted {
			t.Errorf("%s:%d: unquoted value contains \": \"", path, i+1)
		}
	}
}
