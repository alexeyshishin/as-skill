package cli

import (
	"strings"
	"testing"
)

func TestListInstalledMarker(t *testing.T) {
	t.Parallel()
	h := realHarness(t)

	p := t.TempDir()
	if _, err := runArgs(t, "add", "git", "-y", "-p", p, "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	out, err := runArgs(t, "list", "-p", p)
	if err != nil {
		t.Fatal(err)
	}

	for _, line := range strings.Split(out, "\n") {
		marked := strings.HasSuffix(line, " installed")
		switch {
		case strings.HasPrefix(line, "  git "), strings.Contains(line, "git-conventional-commits"):
			if !marked {
				t.Errorf("want installed marker: %q", line)
			}
		case strings.HasPrefix(line, "  code "), strings.Contains(line, "code-plan"):
			if marked {
				t.Errorf("unexpected marker: %q", line)
			}
		}
	}

	d, err := runArgs(t, "list", "domains")
	if err != nil || !strings.Contains(d, "domains:") || strings.Contains(d, "skills:") {
		t.Fatalf("list domains form: %v\n%s", err, d)
	}
}

func TestListPlatformsMatrix(t *testing.T) {
	t.Parallel()

	out, err := runArgs(t, "list", "platforms")
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{"PLATFORM", "claude", "codex", "cursor", "opencode", ".agents/skills", ".cursor/rules", "render", "block", "unsupported", "verified 2026-10-27", "unverified"} {
		if !strings.Contains(out, want) {
			t.Errorf("list platforms missing %q:\n%s", want, out)
		}
	}

	if strings.Count(out, "\n") != 17 {
		t.Errorf("want header + 16 rows:\n%s", out)
	}
}

func TestListDoesNotMarkDomainForSingleSkill(t *testing.T) {
	t.Parallel()
	ti := installTemp(t, "link", []string{"caveman"})
	h, p := ti.h, ti.p

	out, err := runArgs(t, "list", "domains", "-p", p, "--harness-root", h)
	if err != nil {
		t.Fatal(err)
	}

	for _, line := range strings.Split(out, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "core ") && strings.HasSuffix(line, " installed") {
			t.Fatalf("core marked installed:\n%s", out)
		}
	}

	out, _ = runArgs(t, "list", "skills", "-p", p, "--harness-root", h)
	if !strings.Contains(out, "caveman") || !strings.Contains(out, "(core) installed") {
		t.Fatalf("caveman must be marked:\n%s", out)
	}
}
