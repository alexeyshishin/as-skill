package cli

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/install"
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
	dlg := wantDialog(d, opts)
	if !dlg && (len(opts.names) == 0 || !(opts.yes || opts.dryRun)) {
		return gateError(opts)
	}
	var pl *addPlan
	if dlg {
		pl, err = addDialog(opts, d)
	} else {
		pl, err = planNonInteractive(opts, d)
	}
	if err != nil {
		return err
	}
	projectRoot, reg, sel, lock, plats, mode := pl.project, pl.reg, pl.sel, pl.lock, pl.plats, pl.mode
	detected := pl.detected || pl.dialog
	in := pl.newInstaller(opts, ios)

	if detected && mode == lockfile.ModeLink {
		kinds := []lockfile.Kind{lockfile.KindSkills, lockfile.KindAgents, lockfile.KindRules, lockfile.KindHooks}
		if len(sel.Domains) == 0 {
			kinds = []lockfile.Kind{lockfile.KindSkills}
		}
		if gerr := in.GuardRoots(kinds...); gerr != nil {
			return fmt.Errorf("%w\n(platforms: %s) pass -a claude to install for claude only, or --copy to install a snapshot",
				gerr, strings.Join(platformDirNames(plats), ", "))
		}
	}

	if !pl.dialog {
		cs, cerr := collectConflicts(in, reg, sel)
		if cerr != nil {
			return cerr
		}
		if len(cs) > 0 {
			return conflictsError(cs)
		}
	}

	runErr := installAll(in, reg, sel)
	var pre *install.PreflightError
	if errors.As(runErr, &pre) {
		return runErr
	}
	if !opts.dryRun {
		if err := lock.Save(projectRoot); err != nil {
			if runErr != nil {
				return runErr
			}
			return fmt.Errorf("saving lockfile: %w", err)
		}
		if len(lock.Entries) > 0 && !install.GitIgnored(projectRoot, lockfile.Dir) {
			fmt.Fprintf(ios.Stderr(), "as-skill: warning: %s/ is not git-ignored; the lockfile holds absolute paths, add %s/ to .gitignore\n", lockfile.Dir, lockfile.Dir)
		}
	}
	if runErr == nil {
		runErr = registerSelected(in, pl)
	}
	if runErr != nil {
		return runErr
	}
	for _, id := range plats {
		fmt.Fprintf(ios.Stdout(), "done -> %s\n", filepath.Join(projectRoot, "."+string(id)))
	}
	return nil
}

func planNonInteractive(opts addOpts, d Deps) (*addPlan, error) {
	ios := d.IO
	pl := &addPlan{mode: lockfile.ModeLink}
	var err error
	if pl.project, err = resolveProject(opts.project); err != nil {
		return nil, err
	}
	if pl.harness, err = d.Locator.Locate(opts.harnessRoot); err != nil {
		return nil, err
	}
	if pl.reg, err = harness.LoadRegistry(pl.harness); err != nil {
		return nil, err
	}
	if pl.sel, err = resolveNames(pl.harness, pl.reg, opts.names); err != nil {
		return nil, err
	}
	if len(pl.sel.Domains) == 0 && len(pl.sel.Skills) == 0 {
		return nil, errors.New("nothing to add")
	}
	if pl.lock, err = lockfile.Load(pl.project); err != nil {
		return nil, err
	}
	if len(opts.agents) > 0 {
		if pl.plats, err = platform.ParsePlatforms(opts.agents); err != nil {
			return nil, err
		}
	} else {
		var src []string
		pl.plats, src = detectPlatforms(pl.project, pl.lock)
		pl.detected = len(src) > 0
		if pl.detected {
			fmt.Fprintf(ios.Stdout(), "platforms: detected from %s\n", strings.Join(uniqStrings(src), ", "))
		} else {
			fmt.Fprintln(ios.Stdout(), "platforms: default (claude)")
		}
	}
	if opts.copy {
		pl.mode = lockfile.ModeCopy
	}
	return pl, nil
}
