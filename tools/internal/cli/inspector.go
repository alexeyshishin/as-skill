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
			Details: domainDetails(d),
			Peeks:   append(peeks("agent", d.Agents), peeks("skill", d.Skills)...),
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
			Details: []prompt.Detail{
				{Text: s.Description},
				{Title: "tokens at start", Text: fmt.Sprintf("~%d", s.Tokens)},
			},
			Peeks: peeks("skill", []inspect.Item{s}),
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

	out = append(out, prompt.Detail{Title: "tokens at start", Text: breakdown(d)})

	out = append(out, requirementDetails(d.Requires)...)
	out = appendNames(out, "agents", itemNames(d.Agents))
	out = appendNames(out, "skills", itemNames(d.Skills))
	out = appendNames(out, "hooks", hookNames(d.Hooks))

	return appendNames(out, "rules", itemNames(d.Rules))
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
		return "~0"
	}

	return fmt.Sprintf("~%d: %s", d.Total(), strings.Join(parts, ", "))
}

func requirementDetails(reqs []inspect.Requirement) []prompt.Detail {
	if len(reqs) == 0 {
		return []prompt.Detail{{Title: "environment", Text: "no requirements"}}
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

	out[0].Title = "environment"

	return out
}

func appendNames(out []prompt.Detail, kind string, names []string) []prompt.Detail {
	if len(names) == 0 {
		return out
	}

	title := fmt.Sprintf("%s (%d)", kind, len(names))

	return append(out, prompt.Detail{Title: title, Text: strings.Join(names, ", ")})
}

func itemNames(items []inspect.Item) []string {
	out := make([]string, len(items))
	for j, it := range items {
		out[j] = it.Name
		if it.OnDemand {
			out[j] += " (on demand)"
		}
	}

	return out
}

func hookNames(hooks []inspect.Hook) []string {
	out := make([]string, len(hooks))
	for j, h := range hooks {
		out[j] = h.Name + " (" + h.Event + ")"
	}

	return out
}
