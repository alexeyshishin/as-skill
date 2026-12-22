package cli

import (
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/inspect"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

type budgetRecorder struct {
	prompt.Prompter
	got map[string]prompt.Budget
}

func (r budgetRecorder) SetBudget(id string, b prompt.Budget) { r.got[id] = b }

func TestInspectorBudgets(t *testing.T) {
	t.Parallel()

	h, project := realHarness(t), t.TempDir()

	reg, err := harness.LoadRegistry(h)
	if err != nil {
		t.Fatal(err)
	}

	insp := newInspector(inspect.Source{Harness: h, Registry: reg})
	rec := budgetRecorder{got: map[string]prompt.Budget{}}

	lock, err := lockfile.Load(project)
	if err != nil {
		t.Fatal(err)
	}

	opts := domainOptions(h, reg, lock, nil)
	insp.decorateDomains(rec, opts)

	weights := map[string]int{}

	for _, o := range opts {
		if o.Drawer == nil || len(o.Drawer.Details) == 0 {
			t.Fatalf("%s: no details", o.Value)
		}

		weights[o.Value] = o.Weight
	}

	if b := rec.got["domains"]; b.Base != 0 || b.Limit != tokenLimit {
		t.Fatalf("domains budget %+v", b)
	}

	sel, err := resolveNames(h, reg, []string{"git", "core"})
	if err != nil {
		t.Fatal(err)
	}

	doms := customizableDomains(h, reg, sel)
	for _, d := range doms {
		if d.name != "git" {
			continue
		}

		skills := skillOptions(d, nil)
		insp.decorateSkills(rec, sel, d.name, map[string]bool{}, skills)

		total := rec.got["skills:git"].Base
		for _, o := range skills {
			total += o.Weight
		}

		if want := weights["git"] + weights["core"]; total != want {
			t.Fatalf("all skills checked: %d, want %d", total, want)
		}

		return
	}

	t.Fatal("git domain has no skills")
}
