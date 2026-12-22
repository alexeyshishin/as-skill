package inspect

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/harness"
)

func write(t *testing.T, path, body string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) Source {
	t.Helper()

	h := t.TempDir()
	d := filepath.Join(h, "domains", "demo")
	write(t, filepath.Join(d, "manifest.yaml"), "name: demo\ndescription: Demo.\nrequires_env:\n  - SET\n  - UNSET\n")
	write(t, filepath.Join(d, "README.md"), "# Demo\n\nFirst\nparagraph.\n\nSecond.\n")
	write(t, filepath.Join(d, "rules", "always.md"), strings.Repeat("a", 400))
	write(t, filepath.Join(d, "rules", "scoped.md"), "---\npaths:\n  - \"*.go\"\n---\n"+strings.Repeat("a", 400))
	write(t, filepath.Join(d, "skills", "sk", "SKILL.md"), "---\nname: sk\ndescription: abcdefghij\n---\nbody\n")
	write(t, filepath.Join(d, "agents", "ag.md"), "---\nname: ag\ndescription: abcdefghij\n---\nbody\n")
	write(t, filepath.Join(d, "hooks", "memory-bank-load.sh"), "#!/bin/sh\n# register: SessionStart startup\n")

	reg, err := harness.LoadRegistry(h)
	if err != nil {
		t.Fatal(err)
	}

	return Source{Harness: h, Registry: reg, Getenv: func(k string) string {
		if k == "SET" {
			return "1"
		}

		return ""
	}}
}

func TestDomainWeights(t *testing.T) {
	t.Parallel()

	d, err := fixture(t).Domain("demo")
	if err != nil {
		t.Fatal(err)
	}

	got := []int{Sum(d.Rules), Sum(d.Skills), Sum(d.Agents), d.Total()}
	want := []int{100, 3, 3, 106}

	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("weights %v, want %v", got, want)
		}
	}

	if !d.Rules[1].OnDemand || d.Readme != "First paragraph." {
		t.Fatalf("on demand %v, readme %q", d.Rules[1].OnDemand, d.Readme)
	}

	if len(d.Requires) != 2 || !d.Requires[0].Met || d.Requires[1].Met {
		t.Fatalf("requires %+v", d.Requires)
	}
}
