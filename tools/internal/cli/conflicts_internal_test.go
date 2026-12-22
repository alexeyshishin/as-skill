package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func guardAnswers(p string, plats []string) map[string]any {
	ans := fullAnswers(p)
	ans["domains"] = []string{"git"}
	ans["platforms"] = plats
	ans["mode"] = "link"

	return ans
}

func guardValues(fp *fakePrompt, id string) []string {
	var vals []string
	for _, o := range fp.options[id] {
		vals = append(vals, o.Value)
	}

	return vals
}

func foreignCore(t *testing.T, p string) {
	t.Helper()

	for _, s := range []string{"caveman", "memory-bank"} {
		writeFile(t, filepath.Join(p, ".claude", "skills", s, "mine.txt"), s)
	}

	writeFile(t, filepath.Join(p, ".claude", "rules", "mine.md"), "rule")
}

func coreLinkAnswers(p string) map[string]any {
	ans := fullAnswers(p)
	ans["domains"] = []string{"core"}
	ans["mode"] = "link"
	ans["customize"] = false

	return ans
}

func TestDialogGuardSwitchToCopy(t *testing.T) {
	t.Parallel()
	h := realHarness(t)
	p := gitProject(t, ".cursor")
	ans := guardAnswers(p, []string{"claude", "cursor"})
	ans["guard:cursor"] = "copy"
	fp := newFake(t, ans)

	d := enableDialog(t, fp)
	if _, err := runD(t, d, "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("project", "domains", "customize", "platforms", "mode", "guard:cursor", "confirm")

	var vals []string
	for _, o := range fp.options["guard:cursor"] {
		vals = append(vals, o.Value)
	}

	if !reflect.DeepEqual(vals, []string{"ignore", "drop", "copy", "abort"}) || fp.selDef["guard:cursor"] != "ignore" {
		t.Fatalf("options %v default %q", vals, fp.selDef["guard:cursor"])
	}

	for _, w := range []string{"mode:      copy", "adjusted:  mode switched to copy for all platforms", "platforms: .claude, .cursor"} {
		if !strings.Contains(fp.summary, w) {
			t.Errorf("summary lacks %q:\n%s", w, fp.summary)
		}
	}

	if isLink(filepath.Join(p, ".claude", "skills", "git-conventional-commits")) || !exists(filepath.Join(p, ".claude", "skills", "git-conventional-commits")) {
		t.Error("expected a real copy on claude")
	}

	if !exists(filepath.Join(p, ".cursor", "agents", "git-flow.md")) {
		t.Error("cursor agent not installed")
	}
}

func TestDialogGuardDefaultsToIgnoreWithSeveralPlatforms(t *testing.T) {
	t.Parallel()
	h := realHarness(t)
	p := gitProject(t, ".cursor")
	ans := guardAnswers(p, []string{"claude", "cursor"})
	ans["guard:cursor"] = "drop"
	fp := newFake(t, ans)

	d := enableDialog(t, fp)
	if _, err := runD(t, d, "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	if fp.selDef["guard:cursor"] != "ignore" {
		t.Errorf("default %q, want ignore", fp.selDef["guard:cursor"])
	}

	if got := fp.history["guard:cursor"]; len(got) != 1 || !reflect.DeepEqual(got[0], []string{"ignore"}) {
		t.Errorf("preselected %v, want [[ignore]]", got)
	}
}

func TestDialogGuardDefaultsToIgnoreForOnlyPlatform(t *testing.T) {
	t.Parallel()
	h := realHarness(t)
	p := gitProject(t, ".cursor")
	ans := guardAnswers(p, []string{"cursor"})
	ans["guard:cursor"] = "copy"
	fp := newFake(t, ans)

	d := enableDialog(t, fp)
	if _, err := runD(t, d, "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	if fp.selDef["guard:cursor"] != "ignore" {
		t.Errorf("default %q, want ignore", fp.selDef["guard:cursor"])
	}

	if got := fp.history["guard:cursor"]; len(got) != 1 || !reflect.DeepEqual(got[0], []string{"ignore"}) {
		t.Errorf("preselected %v, want [[ignore]]", got)
	}

	if vals := guardValues(fp, "guard:cursor"); !reflect.DeepEqual(vals, []string{"ignore", "drop", "copy", "abort"}) {
		t.Errorf("options %v", vals)
	}
}

func TestDialogGuardCopyLabelNamesAllPlatforms(t *testing.T) {
	t.Parallel()
	h := realHarness(t)
	p := gitProject(t, ".cursor")
	ans := guardAnswers(p, []string{"claude", "cursor"})
	ans["guard:cursor"] = "drop"
	fp := newFake(t, ans)

	d := enableDialog(t, fp)
	if _, err := runD(t, d, "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	l := fp.labelOf("guard:cursor", "copy")
	for _, w := range []string{"ALL platforms", "one install mode per run", "other platforms become copies too"} {
		if !strings.Contains(l, w) {
			t.Errorf("copy label %q lacks %q", l, w)
		}
	}
}

func TestDialogGuardPreviousChoiceBeatsDefaultAfterBack(t *testing.T) {
	t.Parallel()
	h := realHarness(t)
	p := gitProject(t, ".cursor")
	ans := guardAnswers(p, []string{"claude", "cursor"})
	ans["guard:cursor"] = seq{"copy", "copy"}
	ans["confirm"] = seq{prompt.ErrBack, true}
	fp := newFake(t, ans)

	d := enableDialog(t, fp)
	if _, err := runD(t, d, "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	if got := fp.history["guard:cursor"]; len(got) != 2 || !reflect.DeepEqual(got[0], []string{"ignore"}) || !reflect.DeepEqual(got[1], []string{"copy"}) {
		t.Fatalf("preselection per ask %v, want [[ignore] [copy]]", got)
	}

	if fp.selDef["guard:cursor"] != "copy" {
		t.Errorf("re-asked default %q, want previous choice copy", fp.selDef["guard:cursor"])
	}
}

func TestDialogGuardDropPlatform(t *testing.T) {
	t.Parallel()
	h := realHarness(t)
	p := gitProject(t, ".cursor")
	ans := guardAnswers(p, []string{"claude", "cursor"})
	ans["guard:cursor"] = "drop"
	fp := newFake(t, ans)

	d := enableDialog(t, fp)
	if _, err := runD(t, d, "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("project", "domains", "customize", "platforms", "mode", "guard:cursor", "confirm")

	for _, w := range []string{"platforms: .claude (", "adjusted:  dropped platform cursor"} {
		if !strings.Contains(fp.summary, w) {
			t.Errorf("summary lacks %q:\n%s", w, fp.summary)
		}
	}

	if !isLink(filepath.Join(p, ".claude", "skills", "git-conventional-commits")) {
		t.Error("link mode must stay for the remaining platform")
	}

	if exists(filepath.Join(p, ".cursor", "agents")) || exists(filepath.Join(p, ".agents")) {
		t.Error("dropped platform was installed")
	}
}

func TestDialogGuardAbortWritesNothing(t *testing.T) {
	t.Parallel()
	h := realHarness(t)
	p := gitProject(t, ".cursor")
	ans := guardAnswers(p, []string{"claude", "cursor"})
	ans["guard:cursor"] = "abort"

	d := enableDialog(t, newFake(t, ans))
	if _, err := runD(t, d, "add", "--harness-root", h); err == nil || err.Error() != "aborted" {
		t.Fatalf("got %v", err)
	}

	for _, d := range []string{".claude", ".agents", ".cursor/agents", ".cursor/rules"} {
		if exists(filepath.Join(p, d)) {
			t.Errorf("%s written", d)
		}
	}
}

func TestDialogGuardDropLastPlatformAborts(t *testing.T) {
	t.Parallel()
	h := realHarness(t)
	p := gitProject(t, ".cursor")
	ans := guardAnswers(p, []string{"cursor"})
	ans["guard:cursor"] = "drop"

	d := enableDialog(t, newFake(t, ans))
	if _, err := runD(t, d, "add", "--harness-root", h); err == nil || err.Error() != "aborted" {
		t.Fatalf("got %v", err)
	}

	if exists(filepath.Join(p, ".agents")) || exists(filepath.Join(p, ".claude")) {
		t.Error("written")
	}
}

func TestDialogGuardRecollectsUntilClean(t *testing.T) {
	t.Parallel()
	h := realHarness(t)
	p := gitProject(t, ".cursor", ".codex")
	ans := guardAnswers(p, []string{"codex", "cursor"})
	ans["guard:codex"] = "drop"
	ans["guard:cursor"] = "copy"
	fp := newFake(t, ans)

	d := enableDialog(t, fp)
	if _, err := runD(t, d, "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("project", "domains", "customize", "platforms", "mode", "guard:codex", "guard:cursor", "confirm")

	if exists(filepath.Join(p, ".codex", "agents")) {
		t.Error("dropped codex installed")
	}

	if !exists(filepath.Join(p, ".agents", "skills", "git-conventional-commits")) || isLink(filepath.Join(p, ".agents", "skills", "git-conventional-commits")) {
		t.Error("cursor skills not copied to .agents/skills")
	}
}

func TestDialogBackFromGuardGoesToMode(t *testing.T) {
	t.Parallel()
	h := realHarness(t)
	p := gitProject(t, ".cursor")
	ans := guardAnswers(p, []string{"claude", "cursor"})
	ans["mode"] = seq{"link", "link"}
	ans["guard:cursor"] = seq{prompt.ErrBack, "drop"}
	fp := newFake(t, ans)

	d := enableDialog(t, fp)
	if _, err := runD(t, d, "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("project", "domains", "customize", "platforms", "mode", "guard:cursor", "mode", "guard:cursor", "confirm")

	if got := fp.history["mode"]; len(got) != 2 || !reflect.DeepEqual(got[1], []string{"link"}) {
		t.Fatalf("mode preselection %v", got)
	}
}

func TestDialogBackFromConfirmReasksGuardKeepingChoice(t *testing.T) {
	t.Parallel()
	h := realHarness(t)
	p := gitProject(t, ".cursor")
	ans := guardAnswers(p, []string{"claude", "cursor"})
	ans["guard:cursor"] = seq{"copy", "drop"}
	ans["confirm"] = seq{prompt.ErrBack, true}
	fp := newFake(t, ans)

	d := enableDialog(t, fp)
	if _, err := runD(t, d, "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("project", "domains", "customize", "platforms", "mode", "guard:cursor", "confirm", "guard:cursor", "confirm")

	if fp.selDef["guard:cursor"] != "copy" {
		t.Errorf("re-asked default %q, want previous choice copy", fp.selDef["guard:cursor"])
	}

	if !isLink(filepath.Join(p, ".claude", "skills", "git-conventional-commits")) || exists(filepath.Join(p, ".cursor", "agents")) {
		t.Error("final state must be link mode, cursor dropped")
	}
}

func TestDialogOverwriteYesWritesOnlyListedPaths(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), t.TempDir()
	foreignCore(t, p)
	writeFile(t, filepath.Join(p, ".claude", "skills", "advanced-search", "mine.txt"), "excluded")
	ans := coreLinkAnswers(p)
	ans["customize"] = true
	ans["skills:core"] = without(allCore, "advanced-search")
	ans["overwrite"] = true
	fp := newFake(t, ans)

	d := enableDialog(t, fp)
	if _, err := runD(t, d, "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("project", "domains", "customize", "skills:core", "platforms", "mode", "overwrite", "hooks", "confirm")

	if want := ".claude/skills/caveman\n.claude/skills/memory-bank"; fp.descs["overwrite"] != want {
		t.Fatalf("listed paths %q, want %q", fp.descs["overwrite"], want)
	}

	if fp.confDef["overwrite"] {
		t.Error("overwrite default must be No")
	}

	if !strings.Contains(fp.summary, "adjusted:  overwrite 2 untracked path(s)") {
		t.Errorf("summary:\n%s", fp.summary)
	}

	for _, s := range []string{"caveman", "memory-bank", "memory-bank-defrag"} {
		if !isLink(filepath.Join(p, ".claude", "skills", s)) {
			t.Errorf("%s not linked", s)
		}
	}

	for _, f := range []string{".claude/skills/advanced-search/mine.txt", ".claude/rules/mine.md"} {
		if !exists(filepath.Join(p, f)) {
			t.Errorf("unlisted %s was touched", f)
		}
	}

	if isLink(filepath.Join(p, ".claude", "skills", "advanced-search")) {
		t.Error("excluded foreign dir replaced")
	}
}

func TestDialogOverwriteNoAbortsWritingNothing(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), t.TempDir()
	foreignCore(t, p)
	ans := coreLinkAnswers(p)
	ans["overwrite"] = false
	fp := newFake(t, ans)

	d := enableDialog(t, fp)
	if _, err := runD(t, d, "add", "--harness-root", h); err == nil || err.Error() != "aborted" {
		t.Fatalf("got %v", err)
	}

	fp.wantAsked("project", "domains", "customize", "platforms", "mode", "overwrite")

	if exists(lockfile.Path(p)) {
		t.Error("lockfile written")
	}

	ents, _ := os.ReadDir(filepath.Join(p, ".claude", "skills"))
	if len(ents) != 2 {
		t.Errorf("skills dir changed: %v", ents)
	}

	for _, s := range []string{"caveman", "memory-bank"} {
		if isLink(filepath.Join(p, ".claude", "skills", s)) || !exists(filepath.Join(p, ".claude", "skills", s, "mine.txt")) {
			t.Errorf("foreign %s modified", s)
		}
	}

	if exists(filepath.Join(p, ".claude", "hooks")) {
		t.Error("hooks written")
	}
}

func TestDialogBackFromOverwriteGoesToMode(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), t.TempDir()
	foreignCore(t, p)
	ans := coreLinkAnswers(p)
	ans["mode"] = seq{"link", "copy"}
	ans["overwrite"] = seq{prompt.ErrBack}
	fp := newFake(t, ans)

	d := enableDialog(t, fp)
	if _, err := runD(t, d, "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("project", "domains", "customize", "platforms", "mode", "overwrite", "mode", "hooks", "confirm")

	if isLink(filepath.Join(p, ".claude", "skills", "advanced-search")) {
		t.Error("copy mode expected after going back")
	}
}

func TestDialogReservedAgentNameIsHardError(t *testing.T) {
	t.Parallel()

	af := agentHarness(t)

	h, src := af.root, af.src
	if err := os.WriteFile(src, []byte("---\nname: default\ndescription: d\n---\nbody\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	p := t.TempDir()
	fp := newFake(t, map[string]any{"customize": false, "confirm": true})
	d := enableDialog(t, fp)

	_, err := runD(t, d, "add", "testdomain", "-a", "codex", "--copy", "-p", p, "--harness-root", h)
	if err == nil || !strings.Contains(err.Error(), "reserved") {
		t.Fatalf("got %v", err)
	}

	fp.wantAsked("customize")

	if ents, _ := os.ReadDir(p); len(ents) != 0 {
		t.Errorf("project not empty: %v", ents)
	}
}

func TestYesGuardConflictFailsBeforeWrite(t *testing.T) {
	t.Parallel()

	h := realHarness(t)
	for _, agents := range []string{"cursor", "claude,cursor"} {
		t.Run(agents, func(t *testing.T) {
			t.Parallel()
			p := gitProject(t, ".cursor")

			_, err := runArgs(t, "add", "git", "-y", "-a", agents, "-p", p, "--harness-root", h)
			if err == nil {
				t.Fatal("want conflict error")
			}

			for _, w := range []string{".cursor is not git-ignored", "-a claude", "--copy"} {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error lacks %q: %v", w, err)
				}
			}

			for _, d := range []string{".claude", ".agents", ".cursor/agents"} {
				if exists(filepath.Join(p, d)) {
					t.Errorf("%s written", d)
				}
			}
		})
	}
}

func TestYesForeignConflictFailsBeforeWrite(t *testing.T) {
	t.Parallel()

	h := realHarness(t)
	for name, args := range map[string][]string{
		"domain": {"core"},
		"skills": {"advanced-search", "caveman", "memory-bank"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := t.TempDir()
			foreignCore(t, p)

			_, err := runArgs(t, append(append([]string{"add"}, args...), "-y", "-a", "claude", "-p", p, "--harness-root", h)...)
			if err == nil {
				t.Fatal("want conflict error")
			}

			for _, w := range []string{filepath.Join(p, ".claude", "skills", "caveman"), "not tracked by as-skill", "hint:", "nothing written"} {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error lacks %q: %v", w, err)
				}
			}

			if exists(filepath.Join(p, ".claude", "skills", "advanced-search")) || exists(lockfile.Path(p)) || exists(filepath.Join(p, ".claude", "hooks")) {
				t.Error("partial write before the conflict")
			}
		})
	}
}
