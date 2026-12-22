package cli

import (
	"fmt"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
)

const listDescWidth = 60

func runList(args []string, d Deps) error {
	ios := d.IO
	what := "all"

	la, err := parseListArgs(args)
	if err != nil {
		return err
	}

	if len(la.pos) > 0 {
		what = la.pos[0]
	}

	if what == "platforms" {
		printPlatforms(ios.Stdout())

		return nil
	}

	if what != "all" && what != "domains" && what != "skills" {
		return fmt.Errorf("unknown list target %q (want domains|skills|platforms)", what)
	}

	harnessRoot, err := d.Locator.Locate(la.harnessRoot)
	if err != nil {
		return err
	}

	reg, err := harness.LoadRegistry(harnessRoot)
	if err != nil {
		return err
	}

	lp, err := loadListProject(la.project)
	if err != nil {
		return err
	}

	printListSections(ios.Stdout(), what, reg, harnessRoot, lp.lock, lp.root)

	return nil
}

func printListSections(w io.Writer, what string, reg *harness.Registry, harnessRoot string,
	lock *lockfile.Lockfile, projectRoot string,
) {
	if what == "all" || what == "domains" {
		printDomains(w, reg, harnessRoot, lock)
	}

	if what == "all" || what == "skills" {
		printSkills(w, reg, harnessRoot, lock, projectRoot)
	}
}

type listProject struct {
	lock *lockfile.Lockfile
	root string
}

func loadListProject(project string) (listProject, error) {
	resolve := resolveProject
	if project == "." {
		resolve = resolveProjectDir
	}

	p, err := resolve(project)
	if err != nil {
		return listProject{}, err
	}

	return loadListLock(p), nil
}

func loadListLock(p string) listProject {
	lk, err := lockfile.Load(p)
	if err != nil {
		return listProject{}
	}

	return listProject{lock: lk, root: p}
}

func installedMark(ok bool) string {
	if ok {
		return " installed"
	}

	return ""
}

func domainStatusText(m *harness.Manifest) string {
	miss, gated := m.Gate()
	if !gated {
		return "available"
	}

	if miss.Kind == harness.MissEnv {
		return "blocked — needs $" + miss.Name
	}

	return fmt.Sprintf("blocked — needs %q binary", miss.Name)
}

func printDomains(w io.Writer, reg *harness.Registry, harnessRoot string, lock *lockfile.Lockfile) {
	_, _ = fmt.Fprintln(w, "domains:")

	for _, name := range reg.DomainNames() {
		m := reg.Domains[name]
		_, _ = fmt.Fprintf(w, "  %-10s %-24s %s%s\n", name, "["+domainStatusText(m)+"]",
			shorten(m.Description, listDescWidth), installedMark(domainInstalled(lock, harnessRoot, name)))
	}
}

func printSkills(w io.Writer, reg *harness.Registry, harnessRoot string, lock *lockfile.Lockfile, projectRoot string) {
	_, _ = fmt.Fprintln(w, "skills:")

	for _, name := range reg.DomainNames() {
		skillsDir := harness.KindDir(harnessRoot, name, lockfile.KindSkills)

		entries, err := os.ReadDir(skillsDir)
		if err != nil {
			continue
		}

		for _, e := range entries {
			if e.IsDir() {
				installed := skillInstalled(lock, projectRoot, e.Name())
				_, _ = fmt.Fprintf(w, "  %-30s (%s)%s\n", e.Name(), name, installedMark(installed))
			}
		}
	}
}

func shorten(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}

	cut := string(r[:limit])
	if i := strings.LastIndex(cut, " "); i > 0 {
		cut = cut[:i]
	}

	return strings.TrimRight(cut, " ,;:-—") + "…"
}

func platformCaps(p platform.Platform) [][3]string {
	locs, _ := platform.SkillLocations([]platform.ID{p.ID})

	var skillLocs []string
	for l := range locs {
		skillLocs = append(skillLocs, l)
	}

	sort.Strings(skillLocs)

	agentMode := "render"
	if p.Agents.Format == platform.AgentClaudeLink {
		agentMode = "link"
	}

	rulesLoc, rulesMode := p.Rules.Dir, "link"
	switch p.Rules.Mode {
	case platform.RulesDirMD:
	case platform.RulesDirMDC:
		rulesMode = "render"
	case platform.RulesAgentsMDBlock:
		rulesLoc, rulesMode = p.Rules.Dir+" + "+p.InstructionFile, "block"
	}

	hooksLoc, hooksMode := p.Hooks.Dir+" -> "+p.Hooks.ConfigFile, "link"
	if p.Hooks.Schema == platform.HooksNone {
		hooksLoc, hooksMode = "-", "unsupported"
	}

	return [][3]string{
		{"skills", strings.Join(skillLocs, ","), "link"},
		{"agents", p.Agents.Dir, agentMode},
		{"rules", rulesLoc, rulesMode},
		{"hooks", hooksLoc, hooksMode},
	}
}

func platformVerified(p platform.Platform, kind, mode string) string {
	if mode == "unsupported" {
		if v := p.Verified[kind]; v != "" {
			return "verified " + v
		}

		return "-"
	}

	if v := p.Verified[kind]; v != "" {
		return "verified " + v
	}

	return "unverified"
}

func printPlatforms(w io.Writer) {
	_, _ = fmt.Fprintf(w, "%-9s %-7s %-34s %-12s %s\n", "PLATFORM", "KIND", "LOCATION", "MODE", "VERIFIED")

	for _, id := range platform.IDs() {
		p, _ := platform.Get(id)
		for _, c := range platformCaps(p) {
			_, _ = fmt.Fprintf(w, "%-9s %-7s %-34s %-12s %s\n", id, c[0], c[1], c[2], platformVerified(p, c[0], c[2]))
		}
	}
}
