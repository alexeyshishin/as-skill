package cli

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/install"
	"github.com/alexeyshishin/as-skill/tools/internal/iostreams"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func domainReqs(sel selection) []install.DomainReq {
	reqs := make([]install.DomainReq, len(sel.Domains))
	for i, d := range sel.Domains {
		reqs[i] = install.DomainReq{Name: d.Name, Strict: d.Strict}
	}

	return reqs
}

func installAll(in *install.Installer, reg *harness.Registry, sel selection) error {
	return in.InstallAll(reg, domainReqs(sel), sel.Skills)
}

func collectConflicts(in *install.Installer, reg *harness.Registry, sel selection) ([]install.ConflictError, error) {
	plan, err := in.PlanInstall(reg, domainReqs(sel), sel.Skills)

	return plan.Conflicts, err
}

func conflictsError(cs []install.ConflictError) error {
	var (
		lines          []string
		guard, foreign bool
	)

	for _, c := range cs {
		lines = append(lines, c.Error())
		if c.Reason == install.ReasonNotIgnored {
			guard = true
		} else {
			foreign = true
		}
	}

	var hints []string
	if guard {
		hints = append(hints,
			"pass -a claude to install for claude only, --copy to install a snapshot, or git-ignore the roots")
	}

	if foreign {
		hints = append(hints, "remove or move the untracked paths, or run the interactive dialog to overwrite them")
	}

	return fmt.Errorf("%s\nhint: %s (nothing written)", strings.Join(lines, "\n"), strings.Join(hints, "; "))
}

func (pl *addPlan) newInstaller(opts addOpts, ios *iostreams.IOStreams) *install.Installer {
	return &install.Installer{
		HarnessRoot: pl.harness, ProjectRoot: pl.project,
		DryRun: opts.dryRun, Mode: pl.mode, Lock: pl.lock, Platforms: pl.plats,
		ExcludeSkills: pl.exclude, Overwrite: pl.overwrite, WillIgnore: pl.willIgnore,
		Reporter: install.Reporter{IO: ios},
	}
}

func platformsTouching(root string, plats []platform.ID) []platform.ID {
	locs, _ := platform.SkillLocations(plats)

	var out []platform.ID

	for _, id := range plats {
		if id == platform.Claude {
			continue
		}

		if platformTouches(root, id, locs) {
			out = append(out, id)
		}
	}

	return out
}

func platformTouches(root string, id platform.ID, locs map[string][]platform.ID) bool {
	p, _ := platform.Get(id)

	if platformRootMatches(root, id, p) {
		return true
	}

	for loc, ids := range locs {
		if platform.RootOf(loc) == root && slices.Contains(ids, id) {
			return true
		}
	}

	return false
}

func platformRootMatches(root string, id platform.ID, p platform.Platform) bool {
	if root == "."+string(id) || root == platform.AgentsRoot {
		return true
	}

	if root == platform.RootOf(p.Agents.Dir) || root == platform.RootOf(p.Rules.Dir) {
		return true
	}

	return p.Hooks.Schema != platform.HooksNone && root == platform.RootOf(p.Hooks.Dir)
}

func pathList(project string, paths []string) string {
	lines := make([]string, len(paths))
	for i, p := range paths {
		lines[i] = p
		if rel, err := filepath.Rel(project, p); err == nil && !strings.HasPrefix(rel, "..") {
			lines[i] = rel
		}
	}

	return strings.Join(lines, "\n")
}

type conflictSplit struct {
	roots   []string
	foreign []string
}

func splitConflicts(cs []install.ConflictError) conflictSplit {
	var out conflictSplit

	for _, c := range cs {
		if c.Reason == install.ReasonNotIgnored {
			out.roots = append(out.roots, c.Path)
		} else {
			out.foreign = append(out.foreign, filepath.Clean(c.Path))
		}
	}

	return out
}

func resolveConflicts(p prompt.Prompter, opts addOpts, pl *addPlan, prev map[string]string,
	ios *iostreams.IOStreams,
) (bool, error) {
	asked, overwritten := false, false

	for {
		cs, err := collectConflicts(pl.newInstaller(opts, ios), pl.reg, pl.sel)
		if err != nil {
			return asked, err
		}

		split := splitConflicts(cs)

		switch {
		case len(split.roots) > 0:
			asked = true
			if err := resolveGuard(p, pl, split.roots, prev); err != nil {
				return asked, err
			}
		case len(split.foreign) > 0:
			if overwritten {
				return asked, fmt.Errorf("still conflicting after overwrite: %s", strings.Join(split.foreign, ", "))
			}

			asked = true

			if err := confirmOverwrite(p, pl, split.foreign); err != nil {
				return asked, err
			}

			overwritten = true
		default:
			return asked, nil
		}
	}
}

func confirmOverwrite(p prompt.Prompter, pl *addPlan, foreign []string) error {
	ok, err := p.Confirm("overwrite",
		fmt.Sprintf("Overwrite these %d paths?", len(foreign)), pathList(pl.project, foreign), false)
	if err != nil {
		return abortErr(err)
	}

	if !ok {
		return errAborted
	}

	pl.overwrite = map[string]bool{}
	for _, f := range foreign {
		pl.overwrite[f] = true
	}

	pl.adjust = append(pl.adjust,
		fmt.Sprintf("overwrite %d untracked path(s): %s", len(foreign),
			strings.ReplaceAll(pathList(pl.project, foreign), "\n", ", ")))

	return nil
}

type guardHit struct {
	target platform.ID
	mine   []string
}

func guardTarget(pl *addPlan, roots []string) guardHit {
	for _, id := range pl.plats {
		var hit []string

		for _, r := range roots {
			if slices.Contains(platformsTouching(r, pl.plats), id) {
				hit = append(hit, r)
			}
		}

		if len(hit) > 0 {
			return guardHit{target: id, mine: hit}
		}
	}

	return guardHit{}
}

func guardDefault(prev string) string {
	if prev != "" {
		return prev
	}

	return "ignore"
}

func resolveGuard(p prompt.Prompter, pl *addPlan, roots []string, prev map[string]string) error {
	hit := guardTarget(pl, roots)
	target, mine := hit.target, hit.mine

	if target == "" {
		return fmt.Errorf("%s not git-ignored; add to .gitignore or use --copy", strings.Join(roots, ", "))
	}

	def := guardDefault(prev[string(target)])

	choice, err := p.Select("guard:"+string(target),
		fmt.Sprintf("%s: %s not git-ignored, symlinks there would be committed", target, strings.Join(mine, ", ")),
		[]prompt.Option{
			{
				Value: "ignore", Label: "add to .gitignore",
				Hint: "keeps symlinks, the diff is shown before install", Selected: def == "ignore",
			},
			{Value: "drop", Label: "drop platform " + string(target), Selected: def == "drop"},
			{
				Value: "copy", Label: "switch ALL platforms to copy",
				Hint:     "one install mode per run — symlinks for the other platforms become copies too",
				Selected: def == "copy",
			},
			{Value: "abort", Label: "abort", Selected: def == "abort"},
		}, def)
	if err != nil {
		return abortErr(err)
	}

	prev[string(target)] = choice

	return applyGuardChoice(pl, choice, target, mine)
}

func applyGuardChoice(pl *addPlan, choice string, target platform.ID, mine []string) error {
	switch choice {
	case "ignore":
		if pl.willIgnore == nil {
			pl.willIgnore = map[string]bool{}
		}

		for _, r := range mine {
			pl.willIgnore[r] = true
		}

		return nil
	case "copy":
		pl.mode = lockfile.ModeCopy
		pl.adjust = append(pl.adjust,
			fmt.Sprintf("mode switched to copy for all platforms (%s not git-ignored)", strings.Join(mine, ", ")))

		return nil
	case "drop":
		var left []platform.ID

		for _, id := range pl.plats {
			if id != target {
				left = append(left, id)
			}
		}

		if len(left) == 0 {
			return errAborted
		}

		pl.plats = left
		pl.adjust = append(pl.adjust,
			fmt.Sprintf("dropped platform %s (%s not git-ignored)", target, strings.Join(mine, ", ")))

		return nil
	default:
		return errAborted
	}
}
