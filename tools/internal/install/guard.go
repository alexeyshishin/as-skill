package install

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
)

func PlatformRoots(project string) []string {
	seen := map[string]bool{}
	add := func(rel string) {
		if rel != "" {
			seen[strings.Split(filepath.ToSlash(rel), "/")[0]] = true
		}
	}

	for _, id := range platform.IDs() {
		p, _ := platform.Get(id)
		add("." + string(id))
		add(p.Agents.Dir)
		add(p.Rules.Dir)

		if p.Hooks.Schema != platform.HooksNone {
			add(p.Hooks.Dir)
		}
	}

	locs, _ := platform.SkillLocations(platform.IDs())
	for l := range locs {
		add(l)
	}

	var out []string
	for r := range seen {
		out = append(out, filepath.Join(project, r))
	}

	sort.Strings(out)

	return out
}

func InsideRoots(projectRoot, p string) error {
	p = filepath.Clean(p)

	matched := matchedRoot(projectRoot, p)
	if matched == "" {
		return fmt.Errorf("%s is outside the project's platform dirs", p)
	}

	rp, err := filepath.EvalSymlinks(projectRoot)
	if err != nil {
		return fmt.Errorf("%s resolves outside the project's platform dirs", p)
	}

	base := filepath.Join(rp, filepath.Base(matched))
	if missingPath(matched) {
		return nil
	}

	if rr, lerr := filepath.EvalSymlinks(matched); lerr != nil || rr != base {
		return fmt.Errorf("%s: platform root %s does not resolve to %s", p, matched, base)
	}

	parent, err := filepath.EvalSymlinks(existingAncestor(filepath.Dir(p)))
	if err == nil && fsys.Within(base, parent) {
		return nil
	}

	return fmt.Errorf("%s resolves outside the project's platform dirs", p)
}

func matchedRoot(projectRoot, p string) string {
	if !filepath.IsAbs(p) {
		return ""
	}

	for _, root := range PlatformRoots(projectRoot) {
		if fsys.StrictlyInside(root, p) {
			return root
		}
	}

	return ""
}

func existingAncestor(dir string) string {
	for missingPath(dir) {
		next := filepath.Dir(dir)
		if next == dir {
			break
		}

		dir = next
	}

	return dir
}

func (in *Installer) preflightUninstall(reg *harness.Registry, domain, skill string) error {
	paths := append(in.lockedPaths(domain, skill), in.sourceTargets(reg, domain, skill)...)

	var bad []string

	for _, p := range paths {
		if err := InsideRoots(in.ProjectRoot, p); err != nil {
			bad = append(bad, err.Error())
		}
	}

	if len(bad) > 0 {
		return fmt.Errorf("uninstall refused, nothing changed: %s", strings.Join(bad, "; "))
	}

	return nil
}

func (in *Installer) lockedPaths(domain, skill string) []string {
	var out []string

	for i := range in.Lock.Entries {
		e := &in.Lock.Entries[i]
		if e.Domain != domain || e.Mode == lockfile.ModeBlock ||
			!slices.Contains(managedKinds(), e.Kind) || !skillMatches(e, skill) {
			continue
		}

		out = append(out, e.Path)

		if e.Name == "" {
			out = append(out, e.CoveredPaths()...)
		}
	}

	return out
}

func (in *Installer) sourceTargets(reg *harness.Registry, domain, skill string) []string {
	m, ok := reg.Domains[domain]
	if !ok || !in.hasClaude() {
		return nil
	}

	kinds := harness.DomainKinds()
	if skill != "" {
		kinds = []lockfile.Kind{lockfile.KindSkills}
	}

	var out []string

	for _, kind := range kinds {
		destPath, err := in.resolveTarget(m, kind)
		if err != nil {
			continue
		}

		if skill != "" {
			out = append(out, filepath.Join(destPath, skill))

			continue
		}

		out = append(out, itemTargets(harness.KindDir(in.HarnessRoot, domain, kind), destPath, kind)...)
	}

	return out
}

func itemTargets(srcDir, destPath string, kind lockfile.Kind) []string {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return nil
	}

	var out []string

	for _, e := range entries {
		if !fsys.SkipTop(kind.SkipsReadme(), e.Name()) {
			out = append(out, filepath.Join(destPath, e.Name()))
		}
	}

	return out
}
