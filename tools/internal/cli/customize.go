package cli

import (
	"errors"
	"maps"

	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

type skillDomain struct {
	name   string
	skills []harness.SkillInfo
}

func customizableDomains(harnessRoot string, reg *harness.Registry, sel selection) []skillDomain {
	var out []skillDomain

	for _, d := range sel.Domains {
		if m, ok := reg.Domains[d.Name]; !ok || gatedReason(m) != "" {
			continue
		}

		sk, err := harness.Skills(harnessRoot, d.Name)
		if err != nil || len(sk) == 0 {
			continue
		}

		out = append(out, skillDomain{d.Name, sk})
	}

	return out
}

var errNoSkills = errors.New("select at least one skill; to skip a domain's skills entirely, don't choose the domain")

func requireSkill(s []string) error {
	if len(s) == 0 {
		return errNoSkills
	}

	return nil
}

var errSkillsBack = errors.New("back to domains")

type skillDecorator func(domain string, cur map[string]bool, opts []prompt.Option)

func askSkillSelection(
	p prompt.Prompter, doms []skillDomain, prev map[string]bool, decorate skillDecorator,
) (map[string]bool, error) {
	cur := map[string]bool{}
	maps.Copy(cur, prev)

	for i := 0; i < len(doms); {
		d := doms[i]

		opts := skillOptions(d, cur)
		decorate(d.name, cur, opts)

		got, err := p.MultiSelect("skills:"+d.name, "Skills to install from "+d.name, opts, requireSkill)
		if errors.Is(err, prompt.ErrBack) {
			if i == 0 {
				return nil, errSkillsBack
			}

			i--

			continue
		}

		if err != nil {
			return nil, abortErr(err)
		}

		if err := requireSkill(got); err != nil {
			return nil, err
		}

		applySkillChoice(cur, d, got)

		i++
	}

	return skillExclusions(doms, cur), nil
}

func skillOptions(d skillDomain, cur map[string]bool) []prompt.Option {
	opts := make([]prompt.Option, len(d.skills))
	for j, s := range d.skills {
		opts[j] = prompt.Option{Value: s.Name, Label: s.Name, Hint: s.Description, Selected: !cur[d.name+"/"+s.Name]}
	}

	return opts
}

func applySkillChoice(cur map[string]bool, d skillDomain, got []string) {
	keep := map[string]bool{}
	for _, g := range got {
		keep[g] = true
	}

	for _, s := range d.skills {
		key := d.name + "/" + s.Name
		if keep[s.Name] {
			delete(cur, key)
		} else {
			cur[key] = true
		}
	}
}

func skillExclusions(doms []skillDomain, cur map[string]bool) map[string]bool {
	excl := map[string]bool{}

	for _, d := range doms {
		for _, s := range d.skills {
			if key := d.name + "/" + s.Name; cur[key] {
				excl[key] = true
			}
		}
	}

	return excl
}

type customizeState struct {
	on   bool
	excl map[string]bool
}

func askCustomize(
	p prompt.Prompter, doms []skillDomain, st *customizeState, decorate skillDecorator,
) (map[string]bool, error) {
	for {
		on, err := p.Confirm("customize", "Customize skills?",
			"Deselect individual skills inside the chosen domains; their rules, agents and hooks are still installed.", st.on)
		if err != nil {
			return nil, abortErr(err)
		}

		st.on = on
		if !on {
			return map[string]bool{}, nil
		}

		excl, err := askSkillSelection(p, doms, st.excl, decorate)
		if errors.Is(err, errSkillsBack) {
			continue
		}

		if err != nil {
			return nil, err
		}

		st.excl = excl

		return excl, nil
	}
}
