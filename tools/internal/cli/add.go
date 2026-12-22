package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/install"
	"github.com/alexeyshishin/as-skill/tools/internal/iostreams"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
)

func runAdd(args []string, d Deps) error {
	ios := d.IO

	opts, err := parseAddArgs("add", args)
	if err != nil {
		return err
	}

	if opts.help {
		printUsage(ios.Stdout())

		return nil
	}

	return runAddOpts(opts, d)
}

func runAddOpts(opts addOpts, d Deps) error {
	ios := d.IO
	dlg := wantDialog(d, opts)

	err := checkGate(opts, dlg)
	if err != nil {
		return err
	}

	pl, err := planAdd(opts, d, dlg)
	if err != nil {
		return err
	}

	return executeAdd(opts, pl, ios)
}

func planAdd(opts addOpts, d Deps, dlg bool) (*addPlan, error) {
	if dlg {
		return addDialog(opts, d)
	}

	return planNonInteractive(opts, d)
}

func executeAdd(opts addOpts, pl *addPlan, ios *iostreams.IOStreams) error {
	in := pl.newInstaller(opts, ios)

	if err := guardLinkRoots(pl, in); err != nil {
		return err
	}

	if err := checkConflicts(pl, in); err != nil {
		return err
	}

	if err := checkPreflight(pl, in); err != nil {
		return err
	}

	if err := writeIgnores(opts, pl, ios); err != nil {
		return err
	}

	runErr := installAll(in, pl.reg, pl.sel)

	var pre *install.PreflightError
	if errors.As(runErr, &pre) {
		return runErr
	}

	return finishAdd(opts, pl, in, ios, runErr)
}

func checkPreflight(pl *addPlan, in *install.Installer) error {
	_, err := in.PlanInstall(pl.reg, domainReqs(pl.sel), pl.sel.Skills)

	var pre *install.PreflightError
	if errors.As(err, &pre) {
		return err
	}

	return nil
}

func checkConflicts(pl *addPlan, in *install.Installer) error {
	if pl.dialog {
		return nil
	}

	cs, err := collectConflicts(in, pl.reg, pl.sel)
	if err != nil {
		return err
	}

	if len(cs) > 0 {
		return conflictsError(cs)
	}

	return nil
}

func finishAdd(opts addOpts, pl *addPlan, in *install.Installer, ios *iostreams.IOStreams, runErr error) error {
	if !opts.dryRun {
		if err := saveAddLock(pl, ios); err != nil {
			if runErr != nil {
				return runErr
			}

			return err
		}
	}

	if runErr == nil {
		runErr = registerSelected(in, pl)
	}

	if runErr != nil {
		return runErr
	}

	for _, id := range pl.plats {
		_, _ = fmt.Fprintf(ios.Stdout(), "done -> %s\n", filepath.Join(pl.project, "."+string(id)))
	}

	return nil
}

func checkGate(opts addOpts, dlg bool) error {
	if !dlg && (len(opts.names) == 0 || (!opts.yes && !opts.dryRun)) {
		return gateError(opts)
	}

	return nil
}

func guardLinkRoots(pl *addPlan, in *install.Installer) error {
	if (!pl.detected && !pl.dialog) || pl.mode != lockfile.ModeLink {
		return nil
	}

	kinds := []lockfile.Kind{lockfile.KindSkills, lockfile.KindAgents, lockfile.KindRules, lockfile.KindHooks}
	if len(pl.sel.Domains) == 0 {
		kinds = []lockfile.Kind{lockfile.KindSkills}
	}

	if gerr := in.GuardRoots(kinds...); gerr != nil {
		return fmt.Errorf("%w\n(platforms: %s) pass -a claude to install for claude only, or --copy to install a snapshot",
			gerr, strings.Join(platformDirNames(pl.plats), ", "))
	}

	return nil
}

func saveAddLock(pl *addPlan, ios *iostreams.IOStreams) error {
	if err := pl.lock.Save(pl.project); err != nil {
		return fmt.Errorf("saving lockfile: %w", err)
	}

	if len(pl.lock.Entries) > 0 && !install.GitIgnored(pl.project, lockfile.Dir) {
		_, _ = fmt.Fprintf(ios.Stderr(),
			"as-skill: warning: %s/ is not git-ignored; the lockfile holds absolute paths, add %s/ to .gitignore\n",
			lockfile.Dir, lockfile.Dir)
	}

	return nil
}

func planNonInteractive(opts addOpts, d Deps) (*addPlan, error) {
	pl := &addPlan{mode: lockfile.ModeLink}

	if err := loadNonInteractive(pl, opts, d); err != nil {
		return nil, err
	}

	if err := chooseNonInteractivePlatforms(pl, opts, d.IO); err != nil {
		return nil, err
	}

	if opts.copy {
		pl.mode = lockfile.ModeCopy
	}

	return pl, nil
}

func loadNonInteractive(pl *addPlan, opts addOpts, d Deps) error {
	var err error
	if pl.project, err = resolveProject(opts.project); err != nil {
		return err
	}

	if pl.harness, err = d.Locator.Locate(opts.harnessRoot); err != nil {
		return err
	}

	if pl.reg, err = harness.LoadRegistry(pl.harness); err != nil {
		return err
	}

	if pl.sel, err = resolveNames(pl.harness, pl.reg, opts.names); err != nil {
		return err
	}

	if len(pl.sel.Domains) == 0 && len(pl.sel.Skills) == 0 {
		return errors.New("nothing to add")
	}

	pl.lock, err = lockfile.Load(pl.project)

	return err
}

func chooseNonInteractivePlatforms(pl *addPlan, opts addOpts, ios *iostreams.IOStreams) error {
	if len(opts.agents) > 0 {
		var err error

		pl.plats, err = platform.ParsePlatforms(opts.agents)

		return err
	}

	det := detectPlatforms(pl.project, pl.lock)
	pl.plats = det.ids

	pl.detected = len(det.src) > 0
	if pl.detected {
		_, _ = fmt.Fprintf(ios.Stdout(), "platforms: detected from %s\n", strings.Join(uniqStrings(det.src), ", "))
	} else {
		_, _ = fmt.Fprintln(ios.Stdout(), "platforms: default (claude)")
	}

	return nil
}
