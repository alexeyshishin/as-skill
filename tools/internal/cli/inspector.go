package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/inspect"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

const tokenLimit = 14000

type inspector struct {
	src   inspect.Source
	cache map[string]*inspect.Domain
}

func newInspector(src inspect.Source) *inspector {
	return &inspector{src: src, cache: map[string]*inspect.Domain{}}
}

func (i *inspector) domain(name string) (*inspect.Domain, error) {
	if d, ok := i.cache[name]; ok {
		return d, nil
	}

	d, err := i.src.Domain(name)
	if err != nil {
		return nil, err
	}

	i.cache[name] = d

	return d, nil
}

func (i *inspector) decorateDomains(p prompt.Prompter, opts []prompt.Option) {
	for j := range opts {
		d, err := i.domain(opts[j].Value)
		if err != nil {
			opts[j].Drawer = &prompt.Drawer{
				Details: []prompt.Detail{{Title: "unreadable", Text: err.Error(), Tone: prompt.ToneWarn}},
			}

			continue
		}

		opts[j].Weight = d.Total()
		opts[j].Drawer = &prompt.Drawer{
			Details:  domainDetails(d),
			Meta:     breakdown(d),
			Env:      requirementDetails(d.Requires),
			Sections: domainSections(d),
			Peeks:    append(peeks("agent", d.Agents), peeks("skill", d.Skills)...),
		}
	}

	prompt.SetBudget(p, "domains", prompt.Budget{Limit: tokenLimit})
}

func (i *inspector) decorateSkills(
	p prompt.Prompter, sel selection, current string, excluded map[string]bool, opts []prompt.Option,
) {
	base := 0

	for _, name := range sel.domainNames() {
		d, err := i.domain(name)
		if err != nil {
			continue
		}

		base += d.Total()

		for _, s := range d.Skills {
			if name == current || excluded[name+"/"+s.Name] {
				base -= s.Tokens
			}
		}
	}

	if d, err := i.domain(current); err == nil {
		weighSkills(d, opts)
	}

	prompt.SetBudget(p, "skills:"+current, prompt.Budget{Base: base, Limit: tokenLimit})
}

func weighSkills(d *inspect.Domain, opts []prompt.Option) {
	for j := range opts {
		k := slices.IndexFunc(d.Skills, func(s inspect.Item) bool { return s.Name == opts[j].Value })
		if k < 0 {
			continue
		}

		s := d.Skills[k]
		opts[j].Weight = s.Tokens
		opts[j].Drawer = &prompt.Drawer{
			Details: []prompt.Detail{{Text: s.Description}},
			Meta:    fmt.Sprintf("~%d tokens at start", s.Tokens),
			Peeks:   peeks("skill", []inspect.Item{s}),
		}
	}
}

func peeks(group string, items []inspect.Item) []prompt.Peek {
	out := make([]prompt.Peek, len(items))
	for j, it := range items {
		out[j] = prompt.Peek{Group: group, Name: it.Name, Path: it.Path}
	}

	return out
}

func domainDetails(d *inspect.Domain) []prompt.Detail {
	out := []prompt.Detail{{Text: d.Description}}
	if d.Readme != "" {
		out = append(out, prompt.Detail{Title: "readme", Text: d.Readme})
	}

	return out
}

func domainSections(d *inspect.Domain) []prompt.Section {
	var out []prompt.Section

	for _, c := range []struct {
		title string
		items []prompt.Entry
	}{
		{"agents", itemEntries(d.Agents)},
		{"skills", itemEntries(d.Skills)},
		{"hooks", hookEntries(d.Hooks)},
		{"rules", itemEntries(d.Rules)},
	} {
		if len(c.items) > 0 {
			out = append(out, prompt.Section{Title: c.title, Strip: d.Name, Items: c.items})
		}
	}

	return out
}

func breakdown(d *inspect.Domain) string {
	var parts []string

	for _, p := range []struct {
		kind  string
		items []inspect.Item
	}{{"rules", d.Rules}, {"skills", d.Skills}, {"agents", d.Agents}} {
		if n := inspect.Sum(p.items); n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", p.kind, n))
		}
	}

	if len(parts) == 0 {
		return "~0 tokens at start"
	}

	return fmt.Sprintf("~%d tokens at start · %s", d.Total(), strings.Join(parts, " · "))
}

func requirementDetails(reqs []inspect.Requirement) []prompt.Detail {
	if len(reqs) == 0 {
		return []prompt.Detail{{Text: "no requirements"}}
	}

	out := make([]prompt.Detail, len(reqs))

	for j, r := range reqs {
		name, yes, no := "$"+r.Name, "set", "not set"
		if r.Bin {
			name, yes, no = r.Name, "on $PATH", "not on $PATH"
		}

		out[j] = prompt.Detail{Text: "● " + name + " " + yes, Tone: prompt.ToneGood}
		if !r.Met {
			out[j] = prompt.Detail{Text: "○ " + name + " " + no, Tone: prompt.ToneWarn}
		}
	}

	return out
}

func itemEntries(items []inspect.Item) []prompt.Entry {
	out := make([]prompt.Entry, len(items))
	for j, it := range items {
		out[j] = prompt.Entry{Name: it.Name}
		if it.OnDemand {
			out[j].Note = "on demand"
		}
	}

	return out
}

func hookEntries(hooks []inspect.Hook) []prompt.Entry {
	out := make([]prompt.Entry, len(hooks))
	for j, h := range hooks {
		out[j] = prompt.Entry{Name: h.Name, Note: h.Event}
	}

	return out
}
