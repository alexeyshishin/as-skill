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
	d           Deps
	opts        addOpts
	dlg         bool
	pr          prompt.Prompter
	nameArgs    bool
	projectRoot string
	harnessRoot string
	prevProj    string
	names       []string
	prevNames   []string
	prevPlats   []platform.ID
	lock        *lockfile.Lockfile
	targets     []install.RemoveTarget
	reg         *harness.Registry
	plats       []platform.ID
}

func runRemove(args []string, d Deps) error {
	ios := d.IO

	opts, err := parseAddArgs("remove", args)
	if err != nil {
		return err
	}

	if opts.help {
		printUsage(ios.Stdout())

		return nil
	}

	dlg := wantDialog(d, opts)
	if !dlg && (len(opts.names) == 0 || (!opts.yes && !opts.dryRun)) {
		return gateError(opts)
	}

	r := &removeRun{d: d, opts: opts, dlg: dlg, nameArgs: len(opts.names) > 0, names: opts.names}
	if dlg {
		r.pr = d.newPrompter()
	}

	err = runSteps([]func() (bool, error){
		r.stepProject, r.stepLoadLock, r.stepNames, r.stepTargets, r.stepPlatforms, r.stepConfirm,
	})

	prompt.Close(r.pr)

	if err != nil {
		return err
	}

	return r.apply()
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
	var allRows []lockfile.Entry

	for _, t := range r.targets {
		allRows = append(allRows, t.Rows...)
		allRows = append(allRows, t.Cover...)
	}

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

func (r *removeRun) stepConfirm() (bool, error) {
	if r.dlg && !r.opts.dryRun {
		return true, confirm(r.pr, "Remove?", removeSummary(r.projectRoot, r.names, r.plats))
	}

	return false, nil
}

func (r *removeRun) apply() error {
	ios := r.d.IO

	r.announce()

	in := &install.Installer{
		HarnessRoot: r.harnessRoot, ProjectRoot: r.projectRoot,
		DryRun: r.opts.dryRun, Lock: r.lock, Platforms: r.plats,
		Reporter: install.Reporter{IO: ios},
	}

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
