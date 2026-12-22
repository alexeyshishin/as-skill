package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func assertNoRows(t *testing.T, p, skill string) {
	t.Helper()

	lock, err := lockfile.Load(p)
	if err != nil {
		t.Fatal(err)
	}

	for i := range lock.Entries {
		e := &lock.Entries[i]
		if e.Name == skill || filepath.Base(e.Path) == skill || slices.Contains(e.Items, skill) {
			t.Errorf("lockfile row for excluded skill %s: %+v", skill, *e)
		}
	}
}

func TestDialogCustomizeAskedAfterDomainsDefaultNo(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), t.TempDir()
	ans := fullAnswers(p)
	ans["customize"] = false
	fp := newFake(t, ans)

	d := enableDialog(t, fp)
	if _, err := runD(t, d, "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("project", "domains", "customize", "platforms", "mode", "hooks", "confirm")

	if fp.confDef["customize"] {
		t.Error("customize default must be No")
	}

	if strings.Contains(fp.summary, "deselected") {
		t.Errorf("summary warns without exclusions:\n%s", fp.summary)
	}

	for _, s := range append(allGit, allCore...) {
		if !exists(filepath.Join(p, ".claude", "skills", s)) {
			t.Errorf("missing %s", s)
		}
	}
}

func TestDialogCustomizeIDsOrderAndPreselectionAllOn(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), t.TempDir()
	fp := newFake(t, customAnswers(p, "copy", allGit, allCore))

	d := enableDialog(t, fp)
	if _, err := runD(t, d, "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("project", "domains", "customize", "skills:git", "skills:core", "platforms", "mode", "hooks", "confirm")

	if got := fp.selected("skills:git"); !reflect.DeepEqual(got, allGit) {
		t.Errorf("git preselected %v", got)
	}

	if got := fp.selected("skills:core"); !reflect.DeepEqual(got, allCore) {
		t.Errorf("core preselected %v", got)
	}

	if strings.Contains(fp.summary, "deselected") {
		t.Errorf("nothing deselected, summary:\n%s", fp.summary)
	}
}

func TestDialogCustomizeBindsPerDomainAndReachesInstaller(t *testing.T) {
	t.Parallel()
	h := realHarness(t)

	cases := []struct {
		name, dom, skill string
		git, core        []string
	}{
		{"second domain only", "core", "caveman", allGit, without(allCore, "caveman")},
		{"first domain only", "git", "git-release-tag", without(allGit, "git-release-tag"), allCore},
	}
	for _, mode := range []string{"link", "copy"} {
		for _, c := range cases {
			t.Run(mode+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				p := t.TempDir()
				fp := newFake(t, customAnswers(p, mode, c.git, c.core))

				d := enableDialog(t, fp)
				if _, err := runD(t, d, "add", "--harness-root", h); err != nil {
					t.Fatal(err)
				}

				for _, s := range append(append([]string(nil), allGit...), allCore...) {
					got := exists(filepath.Join(p, ".claude", "skills", s))
					if want := s != c.skill; got != want {
						t.Errorf("%s present=%v want %v", s, got, want)
					}
				}

				assertNoRows(t, p, c.skill)

				for _, f := range []string{".claude/rules/git-conventions.md", ".claude/agents/git-flow.md", ".claude/hooks/memory-bank-load.sh"} {
					if !exists(filepath.Join(p, f)) {
						t.Errorf("domain part %s missing", f)
					}
				}

				if mode == "link" && !isLink(filepath.Join(p, ".claude", "skills", "memory-bank")) {
					t.Error("link mode: kept skill not a symlink")
				}

				for _, w := range []string{"deselect:  " + c.dom + "/" + c.skill, "warning:   agents may reference deselected skills"} {
					if !strings.Contains(fp.summary, w) {
						t.Errorf("summary lacks %q:\n%s", w, fp.summary)
					}
				}

				if strings.Contains(fp.summary, "already installed, deselected, kept") {
					t.Errorf("nothing was installed before:\n%s", fp.summary)
				}
			})
		}
	}
}

func TestDialogCustomizeNamesPreAnsweredStillAsks(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), t.TempDir()
	ans := fullAnswers(p)
	ans["customize"] = true
	ans["skills:git"] = without(allGit, "git-pr-description")
	fp := newFake(t, ans)

	d := enableDialog(t, fp)
	if _, err := runD(t, d, "add", "git", "-p", p, "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("customize", "skills:git", "platforms", "mode", "confirm")

	if exists(filepath.Join(p, ".claude", "skills", "git-pr-description")) || !exists(filepath.Join(p, ".claude", "skills", "git-release-tag")) {
		t.Error("exclusion not applied")
	}
}

func TestDialogCustomizeNotAskedForStandaloneSkills(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), t.TempDir()
	ans := fullAnswers(p)
	ans["customize"] = true
	fp := newFake(t, ans)

	d := enableDialog(t, fp)
	if _, err := runD(t, d, "add", "caveman", "-p", p, "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("platforms", "mode", "confirm")
}

func TestDialogYesExcludesNothing(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), t.TempDir()

	d := Deps{
		Interactive: func() bool { return true },
		Prompter: func() prompt.Prompter {
			t.Fatal("prompter constructed under -y")

			return nil
		},
	}
	if _, err := runD(t, d, "add", "core", "-y", "--copy", "-p", p, "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	for _, s := range allCore {
		if !exists(filepath.Join(p, ".claude", "skills", s)) {
			t.Errorf("missing %s", s)
		}
	}
}

func TestDialogBackWithinSkillSteps(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), t.TempDir()
	ans := customAnswers(p, "copy", nil, nil)
	noRelease := without(allGit, "git-release-tag")
	ans["skills:git"] = seq{noRelease, noRelease}
	ans["skills:core"] = seq{prompt.ErrBack, without(allCore, "caveman")}
	fp := newFake(t, ans)

	d := enableDialog(t, fp)
	if _, err := runD(t, d, "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("project", "domains", "customize", "skills:git", "skills:core", "skills:git", "skills:core", "platforms", "mode", "hooks", "confirm")

	if got := fp.history["skills:git"]; !reflect.DeepEqual(got, [][]string{allGit, noRelease}) {
		t.Fatalf("git preselection %v", got)
	}

	if exists(filepath.Join(p, ".claude", "skills", "git-release-tag")) || exists(filepath.Join(p, ".claude", "skills", "caveman")) {
		t.Error("exclusions lost")
	}
}

func TestDialogBackFromFirstSkillStepReasksCustomize(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), t.TempDir()
	ans := customAnswers(p, "copy", nil, nil)
	ans["customize"] = seq{true, false}
	ans["skills:git"] = seq{prompt.ErrBack}
	fp := newFake(t, ans)

	d := enableDialog(t, fp)
	if _, err := runD(t, d, "add", "--harness-root", h); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("project", "domains", "customize", "skills:git", "customize", "platforms", "mode", "hooks", "confirm")

	if !fp.confDef["customize"] {
		t.Error("re-asked customize must default to the previous answer (Yes)")
	}
}

func TestDialogBackFromCustomizeGoesToDomains(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), t.TempDir()
	ans := fullAnswers(p)
	ans["customize"] = seq{prompt.ErrBack, false}
	ans["domains"] = seq{[]string{"git"}, []string{"git"}}
	fp := newFake(t, ans)

	d := enableDialog(t, fp)
	if _, err := runD(t, d, "add", "--harness-root", h, "--dry-run"); err != nil {
		t.Fatal(err)
	}

	fp.wantAsked("project", "domains", "customize", "domains", "customize", "platforms", "mode")

	if got := fp.history["domains"]; !reflect.DeepEqual(got, [][]string{nil, {"git"}}) {
		t.Fatalf("domains preselection %v", got)
	}
}

func TestDialogCustomizeRejectsEmptySkillSelection(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), t.TempDir()
	ans := customAnswers(p, "copy", allGit, allCore)
	ans["confirm"] = false
	fp := newFake(t, ans)
	d := enableDialog(t, fp)
	_, _ = runD(t, d, "add", "--harness-root", h)

	v := fp.validate["skills:git"]
	if v == nil {
		t.Fatal("skills:git has no validator")
	}

	err := v(nil)
	if err == nil || !strings.Contains(err.Error(), "select at least one skill") || !strings.Contains(err.Error(), "don't choose the domain") {
		t.Errorf("empty accepted or unclear message: %v", err)
	}

	if err := v([]string{"git-release-tag"}); err != nil {
		t.Errorf("non-empty rejected: %v", err)
	}
}

func TestDialogCustomizeEmptyAnswerWritesNothing(t *testing.T) {
	t.Parallel()
	h, p := realHarness(t), t.TempDir()
	d := enableDialog(t, newFake(t, customAnswers(p, "copy", []string{}, allCore)))

	_, err := runD(t, d, "add", "--harness-root", h)
	if err == nil || !strings.Contains(err.Error(), "select at least one skill") {
		t.Fatalf("got %v", err)
	}

	if ents, _ := os.ReadDir(p); len(ents) != 0 {
		t.Fatalf("project not empty: %v", ents)
	}
}
