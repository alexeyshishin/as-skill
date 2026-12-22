package inspect

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/frontmatter"
	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/install"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
)

const bytesPerToken = 4

type Item struct {
	Name, Description string
	Path              string
	Tokens            int
	OnDemand          bool
}

type Hook struct {
	Name, Event string
}

type Requirement struct {
	Name string
	Bin  bool
	Met  bool
}

type Domain struct {
	Name, Description, Readme string
	Rules, Skills, Agents     []Item
	Hooks                     []Hook
	Requires                  []Requirement
}

type Source struct {
	Harness  string
	Registry *harness.Registry
	Getenv   func(string) string
}

func Tokens(bytes int) int { return (bytes + bytesPerToken - 1) / bytesPerToken }

func Sum(items []Item) int {
	total := 0
	for _, it := range items {
		total += it.Tokens
	}

	return total
}

func (d *Domain) Total() int {
	return Sum(d.Rules) + Sum(d.Skills) + Sum(d.Agents)
}

func (s Source) Domain(name string) (*Domain, error) {
	d := &Domain{Name: name, Readme: readme(harness.DomainDir(s.Harness, name))}

	if m, ok := s.Registry.Domains[name]; ok {
		d.Description = m.Description
		d.Requires = s.requirements(m)
	}

	var err error
	if d.Rules, err = rules(harness.KindDir(s.Harness, name, lockfile.KindRules)); err != nil {
		return nil, err
	}

	if d.Skills, err = s.skills(name); err != nil {
		return nil, err
	}

	if d.Agents, err = agents(harness.KindDir(s.Harness, name, lockfile.KindAgents)); err != nil {
		return nil, err
	}

	if d.Hooks, err = s.hooks(name); err != nil {
		return nil, err
	}

	return d, nil
}

func (s Source) requirements(m *harness.Manifest) []Requirement {
	getenv := s.Getenv
	if getenv == nil {
		getenv = os.Getenv
	}

	var out []Requirement
	for _, n := range m.RequiresEnv {
		out = append(out, Requirement{Name: n, Met: getenv(n) != ""})
	}

	for _, n := range m.RequiresBin {
		out = append(out, Requirement{Name: n, Bin: true, Met: fsys.HasBin(n)})
	}

	return out
}

func (s Source) skills(domain string) ([]Item, error) {
	infos, err := harness.Skills(s.Harness, domain)
	if err != nil {
		return nil, err
	}

	dir := harness.KindDir(s.Harness, domain, lockfile.KindSkills)

	out := make([]Item, len(infos))
	for i, sk := range infos {
		out[i] = Item{
			Name: sk.Name, Description: sk.Description, Path: filepath.Join(dir, sk.Name, "SKILL.md"),
			Tokens: Tokens(len(sk.Name) + len(sk.Description)),
		}
	}

	return out, nil
}

func (s Source) hooks(domain string) ([]Hook, error) {
	in := &install.Installer{HarnessRoot: s.Harness}

	infos, err := in.DomainHooks(s.Registry, []string{domain})
	if err != nil {
		return nil, err
	}

	out := make([]Hook, len(infos))
	for i, h := range infos {
		out[i] = Hook{Name: h.Name, Event: h.Event}
	}

	return out, nil
}

func markdownDir(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}

		return nil, err
	}

	var out []string

	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") && e.Name() != "README.md" {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}

	return out, nil
}

func rules(dir string) ([]Item, error) {
	paths, err := markdownDir(dir)
	if err != nil {
		return nil, err
	}

	var out []Item

	for _, p := range paths {
		data, err := os.ReadFile(filepath.Clean(p))
		if err != nil {
			return nil, err
		}

		it := Item{Name: strings.TrimSuffix(filepath.Base(p), ".md"), Tokens: Tokens(len(data))}
		if doc, err := frontmatter.Parse(data); err == nil && doc.Has("paths") {
			it.OnDemand, it.Tokens = true, 0
		}

		out = append(out, it)
	}

	return out, nil
}

func agents(dir string) ([]Item, error) {
	paths, err := markdownDir(dir)
	if err != nil {
		return nil, err
	}

	var out []Item

	for _, p := range paths {
		data, err := os.ReadFile(filepath.Clean(p))
		if err != nil {
			return nil, err
		}

		it := Item{Name: strings.TrimSuffix(filepath.Base(p), ".md"), Path: p}

		if doc, err := frontmatter.Parse(data); err == nil {
			desc, _ := doc.String("description")
			it.Description = strings.TrimSpace(desc)
		}

		it.Tokens = Tokens(len(it.Name) + len(it.Description))
		out = append(out, it)
	}

	return out, nil
}

func readme(dir string) string {
	data, err := os.ReadFile(filepath.Clean(filepath.Join(dir, "README.md")))
	if err != nil {
		return ""
	}

	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	for _, block := range strings.Split(text, "\n\n") {
		block = strings.TrimSpace(block)
		if block != "" && !strings.HasPrefix(block, "#") {
			return strings.Join(strings.Fields(block), " ")
		}
	}

	return ""
}
