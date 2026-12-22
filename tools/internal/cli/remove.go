package cli

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/install"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func recordedPlatforms(rows []lockfile.Entry) []platform.ID {
	seen := map[string]bool{}

	for i := range rows {
		e := &rows[i]
		for _, p := range e.Platforms {
			seen[p] = true
		}
	}

	var out []platform.ID

	for _, id := range platform.IDs() {
		if seen[string(id)] {
			out = append(out, id)
		}
	}

	if len(out) == 0 {
		return []platform.ID{platform.Claude}
	}

	return out
}

type removeRun struct {
	d            Deps
	opts         addOpts
	dlg          bool
	pr           prompt.Prompter
	nameArgs     bool
	projectRoot  string
	harnessRoot  string
	prevProj     string
	names        []string
	prevNames    []string
	prevPlats    []platform.ID
	lock         *lockfile.Lockfile
	targets      []install.RemoveTarget
	reg          *harness.Registry
	plats        []platform.ID
	tree         removeTree
	unchecked    []string
	useTree      bool
	treer        prompt.Treer
	dropIgnores  bool
	shownIgnores []string
}

func runRemove(args []string, d Deps) error {
	opts, err := parseAddArgs("remove", args)
	if err != nil {
		return err
	}

	if opts.help {
		printUsage(d.IO.Stdout())

		return nil
	}

	return runRemoveOpts(opts, d)
}

func runRemoveOpts(opts addOpts, d Deps) error {
	dlg := wantDialog(d, opts)
	if !dlg && (len(opts.names) == 0 || (!opts.yes && !opts.dryRun)) {
		return gateError(opts)
	}

	r := &removeRun{d: d, opts: opts, dlg: dlg, nameArgs: len(opts.names) > 0, names: opts.names}
	if dlg {
		r.pr = d.newPrompter()
	}

	err := runSteps(r.steps(), d.hub)

	releasePrompter(d, r.pr, err)

	if err != nil {
		return err
	}

	return r.apply()
}

func (r *removeRun) steps() []func() (bool, error) {
	if tr, ok := r.pr.(prompt.Treer); ok && r.dlg && !r.nameArgs {
		r.useTree, r.treer = true, tr

		return []func() (bool, error){
			r.stepProject, r.stepLoadLock, r.stepLocate, r.stepPlatforms,
			r.stepTree, r.stepTreeTargets, r.stepDrift, r.stepTreeConfirm,
		}
	}

	return []func() (bool, error){
		r.stepProject, r.stepLoadLock, r.stepNames, r.stepTargets, r.stepPlatforms, r.stepConfirm,
	}
}

func (r *removeRun) stepProject() (bool, error) {
	if !r.dlg {
		var err error

		r.projectRoot, err = resolveProject(r.opts.project)

		return false, err
	}

	var err error

	r.projectRoot, err = askProject(r.pr, r.opts, r.prevProj)
	if err == nil {
		r.prevProj = r.projectRoot
	}

	return !r.opts.projectSet, err
}

func (r *removeRun) stepLoadLock() (bool, error) {
	var err error

	r.lock, err = lockfile.Load(r.projectRoot)

	return false, err
}

func (r *removeRun) stepNames() (bool, error) {
	if !r.dlg || r.nameArgs {
		return false, nil
	}

	var err error
	if r.names, err = askRemoveNames(r.pr, r.lock, r.projectRoot, r.prevNames); err != nil {
		return true, err
	}

	r.prevNames = r.names

	return true, nil
}

func (r *removeRun) stepTargets() (bool, error) {
	var err error

	r.targets, err = install.ResolveRemoveTargets(r.lock, r.projectRoot, r.names)
	if err != nil {
		return false, err
	}

	return false, r.locateHarness()
}

func (r *removeRun) locateHarness() error {
	var herr error

	r.harnessRoot, herr = r.d.Locator.Locate(r.opts.harnessRoot)
	r.reg = nil

	if herr != nil {
		if r.opts.harnessRoot != "" {
			return fmt.Errorf("remove: --harness-root rejected: %w", herr)
		}

		return nil
	}

	reg, rerr := harness.LoadRegistry(r.harnessRoot)
	if rerr != nil {
		if r.opts.harnessRoot != "" {
			return fmt.Errorf("remove: --harness-root rejected: %w", rerr)
		}

		return nil
	}

	r.reg = reg

	return nil
}

func (r *removeRun) stepPlatforms() (bool, error) {
	allRows := r.platformRows()

	if len(r.opts.agents) > 0 {
		var err error

		r.plats, err = platform.ParsePlatforms(r.opts.agents)

		return false, err
	}

	r.plats = recordedPlatforms(allRows)

	if r.dlg && len(r.plats) > 1 {
		var err error
		if r.plats, err = askRemovePlatforms(r.pr, r.plats, r.prevPlats); err != nil {
			return true, err
		}

		r.prevPlats = r.plats

		return true, nil
	}

	return false, nil
}

func (r *removeRun) platformRows() []lockfile.Entry {
	var rows []lockfile.Entry

	if r.useTree {
		for i := range r.lock.Entries {
			if e := &r.lock.Entries[i]; !skipRemoveRow(e) {
				rows = append(rows, *e)
			}
		}

		return rows
	}

	for _, t := range r.targets {
		rows = append(rows, t.Rows...)
		rows = append(rows, t.Cover...)
	}

	return rows
}

func (r *removeRun) stepConfirm() (bool, error) {
	if !r.dlg || r.opts.dryRun {
		return false, nil
	}

	summary := removeSummary(r.projectRoot, r.names, r.plats)

	rs, err := r.installer(true).PreviewRemove(r.reg, r.targets)

	t := ignoreToggle(rs)
	if err != nil || t == nil {
		return true, confirm(r.pr, "Remove?", summary)
	}

	got, err := r.pr.ConfirmToggle("confirm", "Remove?", summary, *t)
	if err != nil {
		return true, abortErr(err)
	}

	if !got.Yes {
		return true, errAborted
	}

	r.dropIgnores = got.On
	r.shownIgnores = ignoreDetails(rs)

	return true, nil
}

func (r *removeRun) apply() error {
	ios := r.d.IO

	r.announce()

	in := r.installer(r.opts.dryRun)

	plan, err := in.RemovePlan(r.reg, r.targets)
	if err != nil {
		return err
	}

	if err := plan.Validate(); err != nil {
		return err
	}

	runErr := in.Apply(plan)

	if err := r.persistLock(runErr); err != nil {
		return err
	}

	if runErr != nil {
		return runErr
	}

	if err := r.dropRecordedIgnores(); err != nil {
		return err
	}

	r.announceIgnoreDry()

	if err := plan.Problems(); err != nil {
		return err
	}

	for _, id := range r.plats {
		_, _ = fmt.Fprintf(ios.Stdout(), "done -> %s\n", filepath.Join(r.projectRoot, "."+string(id)))
	}

	return nil
}

func (r *removeRun) announce() {
	ios := r.d.IO

	if r.reg == nil {
		_, _ = fmt.Fprintln(ios.Stderr(),
			"as-skill: note: harness checkout not found; removing files and lockfile rows only "+
				"(hook registrations and AGENTS.md blocks are left in place)")
	}

	_, _ = fmt.Fprintf(ios.Stdout(), "platforms: %s\n", strings.Join(platformDirNames(r.plats), ", "))
}

func (r *removeRun) persistLock(runErr error) error {
	if r.opts.dryRun {
		return nil
	}

	if err := r.lock.Save(r.projectRoot); err != nil {
		if runErr != nil {
			return runErr
		}

		return fmt.Errorf("saving lockfile: %w", err)
	}

	return nil
}
