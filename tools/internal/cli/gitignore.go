package cli

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/install"
	"github.com/alexeyshishin/as-skill/tools/internal/iostreams"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

const ignoreLabel = "update .gitignore"

func ignoreEntries(opts addOpts, pl *addPlan, ios *iostreams.IOStreams) ([]string, error) {
	in := pl.newInstaller(opts, ios)
	roots := append(slices.Collect(maps.Keys(pl.willIgnore)), lockfile.Dir)

	if pl.mode == lockfile.ModeLink {
		plan, err := in.PlanInstall(pl.reg, domainReqs(pl.sel), pl.sel.Skills)
		if err != nil {
			return nil, err
		}

		roots = append(roots, in.WrittenRoots(plan)...)
	}

	return install.MissingIgnores(pl.project, roots), nil
}

func (r *addDialogRun) stepConfirm() (bool, error) {
	r.pl.ignore = nil

	entries, err := ignoreEntries(r.opts, r.pl, r.d.IO)
	if err != nil {
		return false, err
	}

	on := r.ignoreDefault()

	if r.opts.dryRun {
		if on {
			r.pl.ignore = entries
		}

		return false, nil
	}

	summary := r.summary()
	if len(entries) == 0 {
		return true, confirm(r.p, "Install?", summary)
	}

	got, err := r.p.ConfirmToggle("confirm", "Install?", summary, r.ignoreToggle(entries, on))
	r.ignoreChoice[r.pl.mode] = got.On

	if err != nil {
		return true, abortErr(err)
	}

	if !got.Yes {
		return true, errAborted
	}

	if got.On {
		r.pl.ignore = entries
	}

	return true, nil
}

func (r *addDialogRun) summary() string {
	s := addSummary(r.opts, r.pl, r.platSrc, r.d.Locator)
	if r.preset != nil {
		return "preset:    " + r.preset.Name + "\n" + s
	}

	return s
}

func (r *addDialogRun) ignoreDefault() bool {
	if len(r.pl.willIgnore) > 0 {
		return true
	}

	if on, ok := r.ignoreChoice[r.pl.mode]; ok {
		return on
	}

	return r.pl.mode == lockfile.ModeLink
}

func (r *addDialogRun) ignoreToggle(entries []string, on bool) prompt.Toggle {
	t := prompt.Toggle{Label: ignoreLabel, On: on}
	for _, e := range entries {
		t.Lines = append(t.Lines, "+ "+e)
	}

	if len(r.pl.willIgnore) > 0 {
		t.Required = fmt.Sprintf("symlinks need %s ignored: keep it on, or esc and choose another option",
			strings.Join(slices.Sorted(maps.Keys(r.pl.willIgnore)), ", "))
	}

	return t
}

func writeIgnores(opts addOpts, pl *addPlan, ios *iostreams.IOStreams) error {
	if len(pl.ignore) == 0 {
		return nil
	}

	verb := "updated"
	if opts.dryRun {
		verb = "would update"
	} else {
		if err := install.AppendIgnores(pl.project, pl.ignore); err != nil {
			return fmt.Errorf("updating .gitignore: %w", err)
		}

		pl.lock.RecordIgnores(pl.ignore)
	}

	_, _ = fmt.Fprintf(ios.Stdout(), "%s .gitignore: + %s\n", verb, strings.Join(pl.ignore, ", "))

	return nil
}
