package cli

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/lint"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func presetHarness(t *testing.T, name, body string) string {
	t.Helper()
	h := tempHarness(t)
	writeFile(t, filepath.Join(h, "presets", name, "manifest.yaml"), body)

	return h
}

const gitOnly = "name: mine\ndescription: Mine\ndomains:\n  - git\n"

func TestDialogPresetSkipsDomainsAndCustomize(t *testing.T) {
	t.Parallel()
	h, p := presetHarness(t, "mine", gitOnly), t.TempDir()
	ans := fullAnswers(p)
	ans["preset"] = "mine"
	fp := newFake(t, ans)

	if _, err := runD(t, enableDialog(t, fp), "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("project", "preset", "platforms", "mode", "confirm")

	if got := fp.labelOf("preset", "mine"); got != "mine — Mine: git" {
		t.Errorf("option %q", got)
	}

	if !strings.Contains(fp.summary, "preset:    mine") || !strings.Contains(fp.summary, "domains:   git\n") {
		t.Errorf("summary:\n%s", fp.summary)
	}

	if !exists(filepath.Join(p, ".claude", "skills", "git-release-tag")) {
		t.Error("preset domain not installed")
	}
}

func TestDialogPresetPreAnswersTargets(t *testing.T) {
	t.Parallel()

	body := "name: mine\ndomains:\n  - core\nplatforms:\n  - claude\nmode: copy\n" +
		"hooks:\n  - memory-bank-load.sh\n  - test-gate.sh\n"
	h, p := presetHarness(t, "mine", body), t.TempDir()
	fp := newFake(t, map[string]any{"project": p, "preset": "mine", "confirm": true})

	if _, err := runD(t, enableDialog(t, fp), "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("project", "preset", "confirm")

	for _, w := range []string{
		"platforms: .claude (preset mine)", "mode:      copy", "hooks:     memory-bank-load.sh\n",
		"preset hooks skipped, not available here: test-gate.sh",
	} {
		if !strings.Contains(fp.summary, w) {
			t.Errorf("summary lacks %q:\n%s", w, fp.summary)
		}
	}

	if !strings.Contains(readOr(filepath.Join(p, ".claude", "settings.json")), "memory-bank-load.sh") {
		t.Error("preset hook not registered")
	}
}

func TestDialogFlagsOverridePreset(t *testing.T) {
	t.Parallel()

	body := "name: mine\ndomains:\n  - git\nplatforms:\n  - codex\nmode: symlink\n"
	h, p := presetHarness(t, "mine", body), t.TempDir()
	fp := newFake(t, map[string]any{"preset": "mine", "confirm": true})

	_, err := runD(t, enableDialog(t, fp), "add", "--harness-root", h, "-p", p, "-a", "claude", "--copy")
	if err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(fp.summary, "platforms: .claude (-a)") || !strings.Contains(fp.summary, "mode:      copy") {
		t.Errorf("summary:\n%s", fp.summary)
	}
}

func TestDialogBackToManualKeepsPresetDomains(t *testing.T) {
	t.Parallel()
	h, p := presetHarness(t, "mine", gitOnly), t.TempDir()
	ans := fullAnswers(p)
	ans["preset"] = seq{"mine", ""}
	ans["platforms"] = seq{prompt.ErrBack, []string{"claude"}}
	ans["domains"] = []string{"git"}
	fp := newFake(t, ans)

	if _, err := runD(t, enableDialog(t, fp), "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("project", "preset", "platforms", "preset", "domains", "customize", "platforms", "mode", "confirm")

	if got := fp.selected("domains"); !reflect.DeepEqual(got, []string{"git"}) {
		t.Errorf("preselected %v", got)
	}

	if strings.Contains(fp.summary, "preset:") {
		t.Errorf("manual run reports a preset:\n%s", fp.summary)
	}
}

func TestCheckReportsBrokenPreset(t *testing.T) {
	t.Parallel()
	h := presetHarness(t, "mine", "name: mine\ndomains:\n  - git\nhooks:\n  - nope.sh\n")

	res, err := lint.Check(h)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.ContainsFunc(res.Findings, func(f lint.Finding) bool {
		return f.Msg == `hook "nope.sh" is not in any domain of the preset`
	}) {
		t.Errorf("findings: %v", res.Findings)
	}
}
