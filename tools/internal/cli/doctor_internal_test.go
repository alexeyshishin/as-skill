package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/lint"
)

func findingsText(fs []lint.Finding) string {
	var out []string
	for _, f := range fs {
		out = append(out, f.String())
	}

	return strings.Join(out, "\n")
}

func TestDoctorShowsTableNoDriftAfterMultiDomainCopy(t *testing.T) {
	t.Parallel()
	h := realHarness(t)

	p := t.TempDir()
	if _, err := runArgs(t, "add", "code", "git", "core", "--copy", "-y", "-p", p, "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	out, err := doctorCmd(t, h, p)
	if err != nil {
		t.Fatalf("doctor failed: %v\n%s", err, out)
	}

	if !strings.HasPrefix(out, "DOMAIN") {
		t.Fatalf("table must come first:\n%s", out)
	}

	if strings.Contains(out, "DRIFTED") {
		t.Fatalf("DRIFTED after multi-domain copy:\n%s", out)
	}

	if _, err := doctorCmd(t, h, p, "-a", "claude"); err != nil {
		t.Fatalf("doctor -a: %v", err)
	}
}

func TestDoctorBadExplicitHarnessRootErrors(t *testing.T) {
	t.Parallel()
	h := realHarness(t)

	p := t.TempDir()
	if _, err := runArgs(t, "add", "git", "-y", "-p", p, "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	out, err := runArgs(t, "doctor", "-p", p, "--harness-root", t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "--harness-root rejected") {
		t.Fatalf("want rejection error: %v\n%s", err, out)
	}
}

func TestDoctorWithoutHarness(t *testing.T) {
	h := realHarness(t)
	t.Chdir(t.TempDir())

	p := t.TempDir()
	if _, err := runArgs(t, "add", "git", "-y", "-p", p, "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	d := noHarness(t)

	out, err := runD(t, d, "doctor", "-p", p)
	if err != nil {
		t.Fatalf("doctor must not error without harness: %v\n%s", err, out)
	}

	if !strings.Contains(out, "harness checkout not found") {
		t.Fatalf("no note:\n%s", out)
	}
}

func TestDoctorStaleAndDrifted(t *testing.T) {
	t.Parallel()
	af := agentHarness(t)
	harness, agentSrc := af.root, af.src
	project := t.TempDir()
	installPlatforms(t, harness, project, "-a", "codex", "--copy")

	out, err := doctorCmd(t, harness, project)
	if err != nil {
		t.Fatalf("clean doctor failed: %v\n%s", err, out)
	}

	if err = os.WriteFile(agentSrc, []byte("---\nname: helper\ndescription: changed\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err = doctorCmd(t, harness, project)
	if err == nil || !strings.Contains(out, "STALE") {
		t.Fatalf("want STALE: %v\n%s", err, out)
	}

	toml := filepath.Join(project, ".codex", "agents", "helper.toml")

	data, _ := os.ReadFile(toml)
	if err = os.WriteFile(toml, append(data, []byte("# hand edit\n")...), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err = doctorCmd(t, harness, project)
	if err == nil || !strings.Contains(out, "DRIFTED") {
		t.Fatalf("want DRIFTED: %v\n%s", err, out)
	}
}

func TestDoctorDuplicateSkillIsWarningOnly(t *testing.T) {
	t.Parallel()
	harness := agentHarness(t).root
	project := t.TempDir()
	installPlatforms(t, harness, project, "-a", "claude,codex,cursor", "--copy")

	out, err := doctorCmd(t, harness, project)
	if err != nil {
		t.Fatalf("warnings must not fail doctor: %v\n%s", err, out)
	}

	if !strings.Contains(out, "DUPLICATE-SKILL") || !strings.Contains(out, `"myskill"`) || !strings.Contains(out, "cursor sees it twice") {
		t.Fatalf("missing duplicate warning:\n%s", out)
	}
}

func TestDoctorPlatformFilterAndColumn(t *testing.T) {
	t.Parallel()
	harness := agentHarness(t).root
	project := t.TempDir()
	installPlatforms(t, harness, project, "-a", "codex,cursor", "--copy")

	out, err := doctorCmd(t, harness, project)
	if err != nil || !strings.Contains(out, "PLATFORMS") || !strings.Contains(out, "codex,cursor") {
		t.Fatalf("doctor: %v\n%s", err, out)
	}

	out, err = doctorCmd(t, harness, project, "-a", "cursor")
	if err != nil || strings.Contains(out, ".codex/agents") || !strings.Contains(out, ".cursor/agents") {
		t.Fatalf("filtered doctor: %v\n%s", err, out)
	}
}

func TestLintAgentNames(t *testing.T) {
	t.Parallel()
	harness := agentHarness(t).root

	other := filepath.Join(harness, "domains", "testdomain", "agents", "dup.md")
	if err := os.WriteFile(other, []byte("---\nname: helper\ndescription: d\n---\nx\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	res := lint.Harness(harness)
	if !strings.Contains(findingsText(res.Findings), `agent name "helper" duplicates`) {
		t.Fatalf("no duplicate finding: %v", res.Findings)
	}

	if err := os.WriteFile(other, []byte("---\nname: explorer\ndescription: d\n---\nx\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(findingsText(lint.Harness(harness).Findings), `reserved on codex`) {
		t.Fatal("no reserved finding")
	}
}

func TestDoctorUnverifiedFiresForNonClaude(t *testing.T) {
	t.Parallel()
	harness := agentHarness(t).root
	project := t.TempDir()
	installPlatforms(t, harness, project, "-a", "cursor", "--copy")

	out, err := doctorCmd(t, harness, project)
	if err != nil {
		t.Fatalf("warnings must not fail doctor: %v\n%s", err, out)
	}

	if !strings.Contains(out, "UNVERIFIED") || !strings.Contains(out, "cursor hooks capability is unverified") {
		t.Fatalf("no UNVERIFIED warning:\n%s", out)
	}

	for _, args := range [][]string{{"--copy"}, {"-a", "codex", "--copy"}} {
		verified := t.TempDir()
		installPlatforms(t, harness, verified, args...)

		out, _ = doctorCmd(t, harness, verified)
		if strings.Contains(out, "UNVERIFIED") {
			t.Fatalf("%v must be verified:\n%s", args, out)
		}
	}
}

func TestDoctorCodexHooksTrustWarning(t *testing.T) {
	t.Parallel()
	harness := agentHarness(t).root
	project := t.TempDir()
	installPlatforms(t, harness, project, "-a", "codex", "--copy")

	out, _ := doctorCmd(t, harness, project)
	if strings.Contains(out, "need trust") {
		t.Fatalf("unexpected trust warning:\n%s", out)
	}

	cfg := filepath.Join(project, ".codex", "hooks.json")
	if err := os.WriteFile(cfg, []byte(`{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"./.codex/hooks/gate.sh"}]}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	out, err := doctorCmd(t, harness, project)
	if err != nil {
		t.Fatalf("warning must not fail doctor: %v\n%s", err, out)
	}

	if !strings.Contains(out, "codex hooks need trust: review in /hooks") {
		t.Fatalf("no trust warning:\n%s", out)
	}
}

func TestDoctorListRejectHomeProject(t *testing.T) {
	t.Parallel()

	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip()
	}

	for _, cmd := range [][]string{{"doctor", "-p", home}, {"list", "domains", "-p", home}, {"doctor", "-p", "/definitely/not/here"}} {
		if _, err := runArgs(t, cmd...); err == nil {
			t.Fatalf("%v must fail", cmd)
		}
	}
}
