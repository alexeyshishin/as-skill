package cli

import (
	"errors"
	"slices"

	"github.com/alexeyshishin/as-skill/tools/internal/doctor"
	"github.com/alexeyshishin/as-skill/tools/internal/install"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func (t *doctorTUI) planDedupe(r doctor.Row) (install.DedupePlan, error) {
	if r.Status != doctor.DuplicateSkill {
		return install.DedupePlan{}, errors.New("f works on DUPLICATE-SKILL rows only")
	}

	return t.installer(nil).PlanDedupe(r.Skill, r.Dirs)
}

func (t *doctorTUI) confirmDedupe(r doctor.Row, plan install.DedupePlan) (bool, error) {
	var lines []prompt.PageLine

	for i := range plan.Remove {
		if c := &plan.Remove[i]; c.Dirty {
			lines = append(lines, prompt.PageLine{
				Text: "local edits will be lost: the recorded hash no longer matches " + sanitize(t.rel(c.Path)),
				Tone: prompt.ToneBad,
			})
		}
	}

	lines = append(lines, prompt.PageLine{Text: "files that will be deleted:"})

	for i := range plan.Remove {
		for _, f := range plan.Remove[i].Files {
			lines = append(lines, prompt.PageLine{Text: "  delete " + sanitize(t.rel(f)), Tone: prompt.ToneBad})
		}
	}

	for i := range plan.Keep {
		lines = append(lines, prompt.PageLine{Text: "kept: " + sanitize(t.rel(plan.Keep[i].Path)), Tone: prompt.ToneGood})
	}

	return t.confirm("doctor:dedupe", "remove duplicate "+rowLabel(r), "Delete these files?", lines)
}

func sameDedupe(a, b install.DedupePlan) bool {
	same := func(x, y install.SkillCopy) bool {
		return x.Path == y.Path && x.Dirty == y.Dirty && slices.Equal(x.Files, y.Files)
	}

	return slices.EqualFunc(a.Remove, b.Remove, same) && slices.EqualFunc(a.Keep, b.Keep, same)
}

func (t *doctorTUI) dedupe(r doctor.Row) error {
	plan, err := t.planDedupe(r)
	if err != nil {
		return err
	}

	yes, err := t.confirmDedupe(r, plan)
	if err != nil {
		return err
	}

	if !yes {
		t.status = []string{rowLabel(r) + ": nothing removed"}

		return nil
	}

	fresh, err := t.reread(r)
	if err != nil {
		return err
	}

	again, err := t.planDedupe(fresh)
	if err != nil {
		return err
	}

	if !sameDedupe(plan, again) {
		return errors.New("files changed while you were reading the list; press the key again")
	}

	return t.write(func(in *install.Installer) error { return in.Dedupe(again) })
}
