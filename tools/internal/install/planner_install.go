package install

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
)

type DomainReq struct {
	Name   string
	Strict bool
}

type Planner struct {
	in        *Installer
	plan      *Plan
	collect   bool
	git       gitCache
	dupNoted  bool
	gapsNoted bool
}

func (in *Installer) newPlanner(collect bool) *Planner {
	g := gitCache{}

	return &Planner{in: in, plan: &Plan{git: g}, collect: collect, git: g}
}

func (pl *Planner) add(c Conflict) error {
	if !pl.collect {
		return &c
	}

	for _, x := range pl.plan.Conflicts {
		if x == c {
			return nil
		}
	}

	pl.plan.Conflicts = append(pl.plan.Conflicts, c)

	return nil
}

func (pl *Planner) guardRoot(root string) error {
	if c := pl.in.rootConflict(pl.git, root); c != nil {
		return pl.add(*c)
	}

	return nil
}

func (pl *Planner) guard(dst string) error {
	if c := pl.in.guardConflict(pl.git, dst); c != nil {
		return pl.add(*c)
	}

	return nil
}

func (pl *Planner) foreign(dst string) error {
	if c := pl.in.foreignConflict(dst); c != nil {
		return pl.add(*c)
	}

	return nil
}

func (pl *Planner) noteGaps() {
	pl.plan.merge(pl.planGaps())
}

func (pl *Planner) preflightRoots(kinds map[lockfile.Kind]bool) error {
	pl.noteGaps()

	for _, r := range pl.in.touchedRoots(kinds) {
		if err := pl.guardRoot(r); err != nil {
			return err
		}
	}

	return nil
}

func runnable(m *harness.Manifest) bool {
	_, gated := m.Gate()

	return !gated
}

func (pl *Planner) preflight(reg *harness.Registry, domains []string) error {
	for _, name := range domains {
		m, ok := reg.Domains[name]
		if !ok || !runnable(m) {
			continue
		}

		if err := pl.preflightDomain(name); err != nil {
			return err
		}
	}

	return nil
}

func (pl *Planner) preflightDomain(name string) error {
	in := pl.in
	kinds := map[lockfile.Kind]bool{}

	for _, kind := range harness.DomainKinds() {
		if fsys.DirExists(harness.KindDir(in.HarnessRoot, name, kind)) {
			kinds[kind] = true
		}
	}

	if kinds[lockfile.KindAgents] {
		if err := in.checkReserved(harness.KindDir(in.HarnessRoot, name, lockfile.KindAgents)); err != nil {
			return fmt.Errorf("domain %q: %w", name, err)
		}
	}

	if err := pl.preflightRoots(kinds); err != nil {
		return err
	}

	return pl.preflightForeign(name, kinds)
}

func (pl *Planner) preflightForeign(name string, kinds map[lockfile.Kind]bool) error {
	var paths []string

	for kind := range kinds {
		found, err := pl.candidates(name, kind)
		if err != nil {
			return err
		}

		paths = append(paths, found...)
	}

	for _, dst := range paths {
		if err := pl.foreign(dst); err != nil {
			return fmt.Errorf("domain %q: %w", name, err)
		}
	}

	return nil
}

func (pl *Planner) candidates(name string, kind lockfile.Kind) ([]string, error) {
	if kind == lockfile.KindSkills {
		return pl.skillCandidates(name), nil
	}

	var paths []string

	for _, id := range pl.in.plats() {
		if id == platform.Claude {
			continue
		}

		p, _ := platform.Get(id)

		found, err := pl.platformCandidates(name, kind, p)
		if err != nil {
			return nil, err
		}

		paths = append(paths, found...)
	}

	return paths, nil
}

func (pl *Planner) skillCandidates(name string) []string {
	in := pl.in
	if in.Mode == lockfile.ModeLink {
		return nil
	}

	srcDir := harness.KindDir(in.HarnessRoot, name, lockfile.KindSkills)

	var paths []string

	locs, _ := platform.SkillLocations(in.plats())
	for loc, plats := range locs {
		if loc != platform.ClaudeSkillsLoc || in.hasExclusions(name) {
			dstDir := filepath.Join(in.ProjectRoot, loc)
			paths = append(paths, pl.itemCandidates(name, lockfile.KindSkills, srcDir, dstDir, plats)...)
		}
	}

	return paths
}

func (pl *Planner) itemCandidates(
	name string, kind lockfile.Kind, srcDir, dstDir string, plats []platform.ID,
) []string {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return nil
	}

	var paths []string

	for _, e := range entries {
		if !skipItem(pl.in, name, kind, srcDir, e.Name(), plats) {
			paths = append(paths, filepath.Join(dstDir, e.Name()))
		}
	}

	return paths
}

func (pl *Planner) platformCandidates(name string, kind lockfile.Kind, p platform.Platform) ([]string, error) {
	in := pl.in
	srcDir := harness.KindDir(in.HarnessRoot, name, kind)

	if kind == lockfile.KindHooks {
		if p.Hooks.Schema == platform.HooksNone || in.Mode == lockfile.ModeLink {
			return nil, nil
		}

		dstDir := filepath.Join(in.ProjectRoot, p.Hooks.Dir)

		return pl.itemCandidates(name, kind, srcDir, dstDir, []platform.ID{p.ID}), nil
	}

	if kind == lockfile.KindAgents || kind == lockfile.KindRules {
		return pl.markdownCandidates(kind, srcDir, p)
	}

	return nil, nil
}

func (pl *Planner) markdownCandidates(kind lockfile.Kind, srcDir string, p platform.Platform) ([]string, error) {
	in := pl.in

	entries, err := mdItems(srcDir)
	if err != nil {
		return nil, err
	}

	var paths []string

	for _, e := range entries {
		stem := strings.TrimSuffix(e.Name(), ".md")

		switch {
		case kind == lockfile.KindAgents:
			data, err := os.ReadFile(filepath.Clean(filepath.Join(srcDir, e.Name())))
			if err != nil {
				return nil, err
			}

			paths = append(paths, filepath.Join(in.ProjectRoot, p.Agents.Dir, agentNameOf(data, stem)+p.Agents.Ext))
		case p.Rules.Mode == platform.RulesDirMDC:
			paths = append(paths, filepath.Join(in.ProjectRoot, p.Rules.Dir, stem+".mdc"))
		case in.Mode != lockfile.ModeLink:
			paths = append(paths, filepath.Join(in.ProjectRoot, p.Rules.Dir, e.Name()))
		}
	}

	return paths, nil
}

type PreflightError struct{ Err error }

func (e *PreflightError) Error() string { return e.Err.Error() }
func (e *PreflightError) Unwrap() error { return e.Err }

func (pl *Planner) build(reg *harness.Registry, domains []DomainReq, skills []string) error {
	if len(domains) > 0 {
		names := make([]string, len(domains))
		for i, d := range domains {
			names[i] = d.Name
		}

		if err := pl.preflight(reg, names); err != nil {
			return &PreflightError{Err: err}
		}
	}

	for _, d := range domains {
		if err := pl.buildDomain(reg, d); err != nil {
			return err
		}
	}

	for _, s := range skills {
		if err := pl.buildSkill(reg, s); err != nil {
			return err
		}
	}

	return nil
}

func (pl *Planner) buildDomain(reg *harness.Registry, d DomainReq) error {
	name := d.Name

	m, ok := reg.Domains[name]
	if !ok {
		return fmt.Errorf("unknown domain %q (available: %s)", name, strings.Join(reg.DomainNames(), ", "))
	}

	if miss, gated := m.Gate(); gated {
		return pl.skipGated(d, gateMessage(name, miss))
	}

	for _, kind := range harness.DomainKinds() {
		if err := pl.addKind(m, name, kind); err != nil {
			return err
		}
	}

	return nil
}

func gateMessage(name string, miss harness.Miss) string {
	if miss.Kind == harness.MissEnv {
		return fmt.Sprintf("domain %q requires $%s, which is not set", name, miss.Name)
	}

	return fmt.Sprintf("domain %q requires the %q binary, which is not on $PATH", name, miss.Name)
}

func (pl *Planner) skipGated(d DomainReq, msg string) error {
	if d.Strict {
		return errors.New(msg)
	}

	pl.plan.Warnings = append(pl.plan.Warnings, Warning{
		Text: "as-skill: skipping — " + msg, Stream: Stderr, Before: len(pl.plan.Ops),
	})

	return nil
}

func (pl *Planner) addKind(m *harness.Manifest, name string, kind lockfile.Kind) error {
	srcDir := harness.KindDir(pl.in.HarnessRoot, name, kind)
	if !fsys.DirExists(srcDir) {
		return nil
	}

	sub, perr := pl.planKind(m, name, kind, srcDir)
	if err := pl.addUnit(sub, name, kind); err != nil {
		return err
	}

	return perr
}

func (pl *Planner) addUnit(sub *Plan, unit string, kind lockfile.Kind) error {
	if sub == nil {
		sub = &Plan{}
	}

	for i := range sub.Ops {
		sub.Ops[i].unit, sub.Ops[i].unitKind = unit, kind
	}

	return pl.addChecked(sub)
}

func (pl *Planner) buildSkill(reg *harness.Registry, name string) error {
	in := pl.in

	owner := reg.SkillOwner(in.HarnessRoot, name)
	if owner == "" {
		return fmt.Errorf("unknown skill %q (see `as-skill list skills`)", name)
	}

	m := reg.Domains[owner]
	if miss, gated := m.Gate(); gated {
		if miss.Kind == harness.MissEnv {
			return fmt.Errorf("skill %q belongs to domain %q, which requires $%s (not set)", name, owner, miss.Name)
		}

		return fmt.Errorf(
			"skill %q belongs to domain %q, which requires the %q binary (not found on $PATH)",
			name, owner, miss.Name,
		)
	}

	src := harness.SkillDir(in.HarnessRoot, owner, name)

	if err := pl.preflightRoots(map[lockfile.Kind]bool{lockfile.KindSkills: true}); err != nil {
		return err
	}

	sub, perr := pl.planSkill(m, owner, name, src)
	if err := pl.addUnit(sub, name, lockfile.KindSkill); err != nil {
		return err
	}

	return perr
}

func (pl *Planner) addChecked(sub *Plan) error {
	pl.plan.merge(sub)

	if !pl.collect {
		return nil
	}

	for i := range sub.Ops {
		if err := pl.checkOp(sub.Ops[i]); err != nil {
			return wrapApplyErr(&OpError{sub.Ops[i], stagePlace, err})
		}
	}

	return nil
}

func (pl *Planner) checkOp(op Op) error {
	switch {
	case op.Item:
		return pl.checkItem(op)
	case op.Type == OpRender:
		return pl.checkRender(op)
	case op.Type == OpBlock || op.Type == OpHook:
		return nil
	case len(op.Exclude) > 0 && op.Type == OpCopy:
		return pl.checkExcluded(op)
	}

	return pl.checkTree(op)
}

func (pl *Planner) checkRender(op Op) error {
	if _, err := pl.in.renderOp(op); err != nil {
		return err
	}

	if err := pl.guard(op.Dst); err != nil {
		return err
	}

	return pl.foreign(op.Dst)
}

func (pl *Planner) checkExcluded(op Op) error {
	sub, err := pl.in.planItems(op.Domain, op.Kind, op.Src, op.Dst, op.Platforms)
	if err != nil {
		return err
	}

	for i := range sub.Ops {
		if err := pl.checkItem(sub.Ops[i]); err != nil {
			return err
		}
	}

	return nil
}

func (pl *Planner) checkTree(op Op) error {
	in := pl.in
	if in.Mode != lockfile.ModeLink {
		_, err := fsys.CopyTreeRoot(op.Kind.SkipsReadme(), op.Src, op.Dst, in.HarnessRoot, true)

		return err
	}

	if op.Kind == lockfile.KindSkill {
		return pl.checkLink(op.Src, op.Dst)
	}

	var skip func(string) bool
	if op.Kind == lockfile.KindSkills && in.hasExclusions(op.Domain) {
		skip = func(item string) bool { return in.excluded(op.Domain, op.Kind, item) }
	}

	_, err := fsys.LinkTreeWith(op.Kind.SkipsReadme(), op.Src, op.Dst, true, skip, pl.checkLink)

	return err
}

func (pl *Planner) checkLink(src, dst string) error {
	in := pl.in

	_, err := fsys.LinkOne(src, dst, true, in.overwrites(dst), in.tracked)
	if c := linkConflict(err); c != nil {
		return pl.add(*c)
	}

	return err
}

func (pl *Planner) checkItem(op Op) error {
	in := pl.in
	if err := pl.guard(op.Dst); err != nil {
		return err
	}

	if in.Mode == lockfile.ModeLink {
		return pl.checkLink(op.Src, op.Dst)
	}

	if err := pl.foreign(op.Dst); err != nil {
		return err
	}

	fi, err := os.Stat(op.Src)
	if err != nil {
		return err
	}

	if fi.IsDir() {
		if _, err := fsys.CopyTreeRoot(op.Kind.SkipsReadme(), op.Src, op.Dst, in.HarnessRoot, true); err != nil {
			return err
		}
	}

	return nil
}

func sortConflicts(cs []Conflict) {
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].Reason != cs[j].Reason {
			return cs[i].Reason < cs[j].Reason
		}

		return cs[i].Path < cs[j].Path
	})
}

func wrapApplyErr(err error) error {
	var oe *OpError
	if !errors.As(err, &oe) {
		return err
	}

	if oe.Op.unitKind == lockfile.KindSkill {
		return fmt.Errorf("skill %q: %w", oe.Op.unit, oe.Err)
	}

	return kindApplyErr(oe.Op.unit, oe.Op.unitKind, err)
}

func (in *Installer) PlanInstall(reg *harness.Registry, domains []DomainReq, skills []string) (*Plan, error) {
	pl := in.newPlanner(true)
	err := pl.build(reg, domains, skills)
	sortConflicts(pl.plan.Conflicts)

	return pl.plan, err
}

func (in *Installer) InstallAll(reg *harness.Registry, domains []DomainReq, skills []string) error {
	pl := in.newPlanner(false)

	perr := pl.build(reg, domains, skills)
	if err := in.Apply(pl.plan); err != nil {
		return wrapApplyErr(err)
	}

	return perr
}

func (in *Installer) PlanRoots(kinds ...lockfile.Kind) *Plan {
	pl := in.newPlanner(true)
	_ = pl.guardRoots(kinds)
	sortConflicts(pl.plan.Conflicts)

	return pl.plan
}

func (pl *Planner) guardRoots(kinds []lockfile.Kind) error {
	set := map[lockfile.Kind]bool{}
	for _, k := range kinds {
		set[k] = true
	}

	for _, r := range pl.in.touchedRoots(set) {
		if err := pl.guardRoot(r); err != nil {
			return err
		}
	}

	return nil
}

func (in *Installer) GuardRoots(kinds ...lockfile.Kind) error {
	return in.newPlanner(false).guardRoots(kinds)
}
