package cli

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/install"
	"github.com/alexeyshishin/as-skill/tools/internal/iostreams"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
)

func runHooks(args []string, d Deps) error {
	if len(args) == 0 {
		return errors.New("hooks needs a verb: enable|disable")
	}

	verb := args[0]
	if verb != "enable" && verb != "disable" {
		return fmt.Errorf("unknown hooks verb %q (want enable|disable)", verb)
	}

	positionals, opts, err := parseHooksArgs(args[1:])
	if err != nil {
		return err
	}

	if len(positionals) == 0 && len(opts.domains) == 0 {
		return fmt.Errorf("hooks %s needs a hook name or \"all\"", verb)
	}

	plats, err := platform.ParsePlatforms(opts.platforms)
	if err != nil {
		return err
	}

	projectRoot, err := resolveProject(opts.project)
	if err != nil {
		return err
	}

	in := &install.Installer{
		ProjectRoot: projectRoot, DryRun: opts.dryRun,
		Lock: &lockfile.Lockfile{}, Reporter: install.Reporter{IO: d.IO},
	}
	if len(opts.domains) > 0 {
		return runHooksDomain(in, verb, positionals, opts, plats, d)
	}

	return toggleHooks(in, verb, plats, positionals, opts.dryRun)
}

func toggleHooks(in *install.Installer, verb string, plats []platform.ID, names []string, dryRun bool) error {
	for _, p := range plats {
		err := setHooks(in, verb, p, names)
		if err != nil {
			if dryRun && verb == "enable" && errors.Is(err, os.ErrNotExist) {
				err = fmt.Errorf("%w (pass --domain <name> to preview from the harness source)", err)
			}

			return err
		}
	}

	return nil
}

func setHooks(in *install.Installer, verb string, p platform.ID, names []string) error {
	if verb == "enable" {
		return in.EnableHooks(p, names)
	}

	return in.DisableHooks(p, names)
}

func runHooksDomain(in *install.Installer, verb string, names []string, opts hooksOpts,
	plats []platform.ID, d Deps,
) error {
	ios := d.IO

	root := ""
	if opts.harnessSet {
		root = opts.harnessRoot
	}

	hRoot, err := d.Locator.Locate(root)
	if err != nil {
		return err
	}

	reg, err := harness.LoadRegistry(hRoot)
	if err != nil {
		return err
	}

	if err := checkHookDomains(reg, opts.domains); err != nil {
		return err
	}

	in.HarnessRoot = hRoot

	for _, p := range plats {
		if err := applyDomainHooks(in, reg, verb, names, opts.domains, p, ios); err != nil {
			return err
		}
	}

	return nil
}

func applyDomainHooks(in *install.Installer, reg *harness.Registry, verb string, names, domains []string,
	p platform.ID, ios *iostreams.IOStreams,
) error {
	if spec, _ := platform.Get(p); spec.Hooks.Schema == platform.HooksNone {
		_, _ = fmt.Fprintf(ios.Stdout(), "hooks unsupported on %s\n", p)

		return nil
	}

	avail, err := in.DomainHookNames(reg, domains, p)
	if err != nil {
		return err
	}

	sel, err := selectHooks(names, avail, domains, p)
	if err != nil {
		return err
	}

	if len(sel) == 0 {
		_, _ = fmt.Fprintf(ios.Stdout(), "no registerable hooks in %s for %s\n",
			strings.Join(domains, ", "), p)

		return nil
	}

	if verb == "enable" {
		return in.RegisterHooks(reg, domains, p, sel)
	}

	return in.DisableHooks(p, sel)
}

func checkHookDomains(reg *harness.Registry, domains []string) error {
	for _, d := range domains {
		if _, ok := reg.Domains[d]; !ok {
			return fmt.Errorf("unknown domain %q (domains: %s)", d, strings.Join(reg.DomainNames(), ", "))
		}
	}

	return nil
}

func selectHooks(names, avail, domains []string, p platform.ID) ([]string, error) {
	all := len(names) == 0 || slices.Contains(names, "all")
	if all {
		return avail, nil
	}

	have := map[string]bool{}
	for _, a := range avail {
		have[a] = true
	}

	var sel []string

	for _, n := range names {
		if !strings.HasSuffix(n, ".sh") {
			n += ".sh"
		}

		if !have[n] {
			return nil, fmt.Errorf("hook %q is not registerable on %s from domain(s) %s", n, p, strings.Join(domains, ", "))
		}

		sel = append(sel, n)
	}

	return sel, nil
}
