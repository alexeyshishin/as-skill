package cli

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/doctor"
	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/inspect"
	"github.com/alexeyshishin/as-skill/tools/internal/install"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

var errAborted = errors.New("aborted")

func abortErr(err error) error {
	if errors.Is(err, prompt.ErrAborted) {
		return errAborted
	}

	return err
}

func runSteps(steps []func() (bool, error), backOut bool) error {
	asked := make([]bool, len(steps))
	for i := 0; i < len(steps); {
		a, err := steps[i]()
		if errors.Is(err, prompt.ErrBack) {
			j := i - 1
			for j >= 0 && !asked[j] {
				j--
			}

			if j >= 0 {
				i = j
			} else if backOut {
				return prompt.ErrBack
			}

			continue
		}

		if err != nil {
			return err
		}

		asked[i] = a
		i++
	}

	return nil
}

func releasePrompter(d Deps, p prompt.Prompter, err error) {
	if d.hub && err != nil && !errors.Is(err, errAborted) && !errors.Is(err, prompt.ErrAborted) {
		return
	}

	if d.state != nil {
		d.state.closed = true
	}

	prompt.Close(p)
}

func wantDialog(d Deps, o addOpts) bool {
	if o.yes || (o.dryRun && len(o.names) > 0) {
		return false
	}

	return d.interactive()
}

func askProject(p prompt.Prompter, o addOpts, prev string) (string, error) {
	if o.projectSet {
		return resolveProject(o.project)
	}

	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}

	def := cwd
	if prev != "" {
		def = prev
	}

	v, err := p.Input("project", "Project directory", def, func(s string) error {
		_, rerr := resolveProject(s)

		return rerr
	})
	if err != nil {
		return "", abortErr(err)
	}

	if strings.TrimSpace(v) == "" {
		v = cwd
	}

	return resolveProject(v)
}

func gatedLabel(m *harness.Manifest) string {
	miss, gated := m.Gate()
	if !gated {
		return ""
	}

	if miss.Kind == harness.MissEnv {
		return "needs $" + miss.Name
	}

	return "needs " + miss.Name + " on $PATH"
}

func askDomains(p prompt.Prompter, harnessRoot string, reg *harness.Registry, lock *lockfile.Lockfile,
	prev []string, insp *inspector,
) ([]string, error) {
	validate := domainValidator(reg)
	opts := domainOptions(harnessRoot, reg, lock, prev)
	insp.decorateDomains(p, opts)

	got, err := p.MultiSelect("domains", "Domains to add", opts, validate)
	if err != nil {
		return nil, abortErr(err)
	}

	if err := validate(got); err != nil {
		return nil, err
	}

	return got, nil
}

func domainOptions(harnessRoot string, reg *harness.Registry, lock *lockfile.Lockfile, prev []string) []prompt.Option {
	var opts []prompt.Option

	for _, n := range reg.DomainNames() {
		m := reg.Domains[n]

		o := prompt.Option{Value: n, Label: n, Hint: m.Description, Selected: slices.Contains(prev, n)}
		if g := gatedLabel(m); g != "" {
			o.Tag, o.Tone = g, prompt.ToneWarn
		}

		switch st := domainState(lock, harnessRoot, n); st.State {
		case installFull:
			o.Tag, o.Tone = "installed", prompt.ToneGood
		case installPartial:
			o.Tag, o.Tone = fmt.Sprintf("partial %d/%d", st.Have, st.Total), prompt.ToneWarn
		case installNone:
		}

		opts = append(opts, o)
	}

	return opts
}

func domainValidator(reg *harness.Registry) func(sel []string) error {
	return func(sel []string) error {
		if len(sel) == 0 {
			return errors.New("select at least one domain")
		}

		for _, n := range sel {
			if m, ok := reg.Domains[n]; ok {
				if g := gatedLabel(m); g != "" {
					return fmt.Errorf("domain %q is gated (%s)", n, g)
				}
			}
		}

		return nil
	}
}

func allPlatformOptions(selected map[platform.ID]bool, note string, unignored map[platform.ID]string) []prompt.Option {
	var opts []prompt.Option

	for _, id := range platform.IDs() {
		o := prompt.Option{Value: string(id), Label: string(id), Selected: selected[id]}
		if selected[id] && note != "" {
			o.Hint = note
		}

		if r := unignored[id]; r != "" {
			o.Tag, o.Tone = r+" not git-ignored", prompt.ToneWarn
		}

		opts = append(opts, o)
	}

	return opts
}

func unignoredRoots(project string, copyMode bool) map[platform.ID]string {
	out := map[platform.ID]string{}
	if copyMode {
		return out
	}

	for _, id := range platform.IDs() {
		in := &install.Installer{ProjectRoot: project, Mode: lockfile.ModeLink, Platforms: []platform.ID{id}}

		var roots []string

		planRoots := in.PlanRoots(lockfile.KindSkills, lockfile.KindAgents, lockfile.KindRules, lockfile.KindHooks)
		for _, c := range planRoots.Conflicts {
			if c.Reason == install.ReasonNotIgnored {
				roots = append(roots, c.Path)
			}
		}

		if len(roots) > 0 {
			out[id] = strings.Join(roots, ", ")
		}
	}

	return out
}

func askPlatforms(p prompt.Prompter, project string, copyMode bool, detected []platform.ID, isReal bool,
	prev []platform.ID,
) ([]platform.ID, error) {
	sel := map[platform.ID]bool{}
	for _, id := range detected {
		sel[id] = true
	}

	if prev != nil {
		sel = map[platform.ID]bool{}
		for _, id := range prev {
			sel[id] = true
		}
	}

	note := ""
	if isReal {
		note = "detected"
	}

	got, err := p.MultiSelect("platforms", "Platforms",
		allPlatformOptions(sel, note, unignoredRoots(project, copyMode)), func(s []string) error {
			if len(s) == 0 {
				return errors.New("select at least one platform")
			}

			return nil
		})
	if err != nil {
		return nil, abortErr(err)
	}

	if len(got) == 0 {
		return nil, errors.New("no platform selected")
	}

	return platform.ParsePlatforms(got)
}

func askMode(p prompt.Prompter, prev lockfile.Mode) (lockfile.Mode, error) {
	if prev == "" {
		prev = lockfile.ModeLink
	}

	v, err := p.Select("mode", "Install mode", []prompt.Option{
		{
			Value: string(lockfile.ModeLink), Label: "symlink",
			Hint: "edits in the checkout show up immediately", Selected: prev == lockfile.ModeLink,
		},
		{
			Value: string(lockfile.ModeCopy), Label: "copy",
			Hint: "static snapshot, independent of the checkout", Selected: prev == lockfile.ModeCopy,
		},
	}, string(prev))
	if err != nil {
		return "", abortErr(err)
	}

	return lockfile.Mode(v), nil
}

func confirm(p prompt.Prompter, title, summary string) error {
	ok, err := p.Confirm("confirm", title, summary, true)
	if err != nil {
		return abortErr(err)
	}

	if !ok {
		return errAborted
	}

	return nil
}

type addPlan struct {
	project, harness string
	reg              *harness.Registry
	sel              selection
	lock             *lockfile.Lockfile
	plats            []platform.ID
	detected         bool
	dialog           bool
	mode             lockfile.Mode
	exclude          map[string]bool
	overwrite        map[string]bool
	adjust           []string
	hooks            []string
	willIgnore       map[string]bool
	ignore           []string
}

type addDialogRun struct {
	d         Deps
	opts      addOpts
	p         prompt.Prompter
	pl        *addPlan
	names     []string
	projRaw   string
	prevDoms  []string
	prevPlats []platform.ID
	prevMode  lockfile.Mode
	platSrc   string
	rawPlats  []platform.ID
	rawMode   lockfile.Mode
	custom    customizeState
	prevRes   map[string]string
	prevHooks []string
	insp      *inspector

	ignoreChoice map[lockfile.Mode]bool

	preset *harness.Preset
}

func addDialog(opts addOpts, d Deps) (*addPlan, error) {
	p := d.newPrompter()

	r := &addDialogRun{
		d: d, opts: opts, p: p, pl: &addPlan{dialog: true},
		names: opts.names, prevRes: map[string]string{}, ignoreChoice: map[lockfile.Mode]bool{},
	}

	err := runSteps([]func() (bool, error){
		r.stepProject, r.stepLoad, r.stepPreset, r.stepDomains, r.stepResolve, r.stepCustomize,
		r.stepPlatforms, r.stepMode, r.stepConflicts, r.stepHooks, r.stepConfirm,
	}, d.hub)

	releasePrompter(d, p, err)

	if err != nil {
		return nil, err
	}

	return r.pl, nil
}

func (r *addDialogRun) stepProject() (bool, error) {
	var err error

	r.pl.project, err = askProject(r.p, r.opts, r.projRaw)
	if err == nil {
		r.projRaw = r.pl.project
	}

	return !r.opts.projectSet, err
}

func (r *addDialogRun) stepLoad() (bool, error) {
	var err error
	if r.pl.harness, err = r.d.Locator.Locate(r.opts.harnessRoot); err != nil {
		return false, err
	}

	if r.pl.reg, err = harness.LoadRegistry(r.pl.harness); err != nil {
		return false, err
	}

	r.pl.lock, err = lockfile.Load(r.pl.project)
	r.insp = newInspector(inspect.Source{Harness: r.pl.harness, Registry: r.pl.reg})

	return false, err
}

func (r *addDialogRun) stepDomains() (bool, error) {
	if len(r.opts.names) > 0 {
		return false, nil
	}

	if r.preset != nil && domainValidator(r.pl.reg)(r.preset.Domains) == nil {
		r.names = r.preset.Domains

		return false, nil
	}

	var err error
	if r.names, err = askDomains(r.p, r.pl.harness, r.pl.reg, r.pl.lock, r.prevDoms, r.insp); err != nil {
		return true, err
	}

	r.prevDoms = r.names

	return true, nil
}

func (r *addDialogRun) stepResolve() (bool, error) {
	var err error
	if r.pl.sel, err = resolveNames(r.pl.harness, r.pl.reg, r.names); err != nil {
		return false, err
	}

	if len(r.pl.sel.Domains) == 0 && len(r.pl.sel.Skills) == 0 {
		return false, errors.New("nothing to add")
	}

	return false, nil
}

func (r *addDialogRun) stepCustomize() (bool, error) {
	r.pl.exclude = nil
	if r.preset != nil {
		return false, nil
	}

	doms := customizableDomains(r.pl.harness, r.pl.reg, r.pl.sel)
	if len(doms) == 0 {
		return false, nil
	}

	excl, err := askCustomize(r.p, doms, &r.custom, func(d string, cur map[string]bool, opts []prompt.Option) {
		r.insp.decorateSkills(r.p, r.pl.sel, d, cur, opts)
	})
	if len(excl) > 0 {
		r.pl.exclude = excl
	}

	return true, err
}

func (r *addDialogRun) stepPlatforms() (bool, error) {
	det := detectPlatforms(r.pl.project, r.pl.lock)

	r.platSrc = "default"
	if len(det.src) > 0 {
		r.platSrc = "detected from " + strings.Join(uniqStrings(det.src), ", ")
	}

	var err error

	if fixed := r.fixedPlatforms(); len(fixed.ids) > 0 {
		r.platSrc = fixed.src
		r.pl.plats, err = platform.ParsePlatforms(fixed.ids)
		r.rawPlats = r.pl.plats

		return false, err
	}

	if r.pl.plats, err = askPlatforms(r.p, r.pl.project, r.opts.copy, det.ids, len(det.src) > 0, r.prevPlats); err != nil {
		return true, err
	}

	r.prevPlats, r.rawPlats = r.pl.plats, r.pl.plats

	return true, nil
}

func (r *addDialogRun) stepMode() (bool, error) {
	r.pl.mode = lockfile.ModeLink
	if r.opts.copy {
		r.pl.mode = lockfile.ModeCopy
		r.rawMode = r.pl.mode

		return false, nil
	}

	if r.preset != nil && r.preset.Mode != "" {
		r.pl.mode, r.rawMode = r.preset.Mode, r.preset.Mode

		return false, nil
	}

	var err error
	if r.pl.mode, err = askMode(r.p, r.prevMode); err != nil {
		return true, err
	}

	r.prevMode, r.rawMode = r.pl.mode, r.pl.mode

	return true, nil
}

func (r *addDialogRun) stepConflicts() (bool, error) {
	r.pl.plats, r.pl.mode = append([]platform.ID(nil), r.rawPlats...), r.rawMode
	r.pl.overwrite, r.pl.adjust, r.pl.willIgnore = nil, nil, nil

	return resolveConflicts(r.p, r.opts, r.pl, r.prevRes, r.d.IO)
}

func (r *addDialogRun) stepHooks() (bool, error) {
	r.pl.hooks = nil

	hopts, err := hookOptions(r.pl, r.prevHooks)
	if err == nil && r.preset != nil && r.preset.HasHooks {
		r.applyPresetHooks(hopts)

		return false, nil
	}

	if err != nil || len(hopts) == 0 {
		return false, err
	}

	got, err := r.p.MultiSelectOptional("hooks", "Register hooks (default: none)", hopts)
	if err != nil {
		return true, abortErr(err)
	}

	r.prevHooks, r.pl.hooks = got, got

	return true, nil
}

func addSummary(opts addOpts, pl *addPlan, platSrc string, loc harness.Locator) string {
	var b strings.Builder
	fmt.Fprintf(&b, "harness:   %s\n", pl.harness)

	if opts.harnessRoot == "" {
		writeCheckoutWarning(&b, loc, pl.harness)
	}

	fmt.Fprintf(&b, "project:   %s\n", pl.project)

	if d := pl.sel.domainNames(); len(d) > 0 {
		fmt.Fprintf(&b, "domains:   %s\n", strings.Join(d, ", "))
	}

	if len(pl.sel.Skills) > 0 {
		fmt.Fprintf(&b, "skills:    %s\n", strings.Join(pl.sel.Skills, ", "))
	}

	writeDeselect(&b, pl)

	fmt.Fprintf(&b, "platforms: %s (%s)\n", strings.Join(platformDirNames(pl.plats), ", "), platSrc)

	for _, a := range pl.adjust {
		fmt.Fprintf(&b, "adjusted:  %s\n", a)
	}

	writePlatformWarnings(&b, pl)
	writeHookLines(&b, pl)

	mode := "symlink"
	if pl.mode == lockfile.ModeCopy {
		mode = "copy"
	}

	fmt.Fprintf(&b, "mode:      %s", mode)

	return b.String()
}

func writeCheckoutWarning(b *strings.Builder, loc harness.Locator, harnessPath string) {
	c, cok := loc.CwdRoot()

	e, eok := loc.ExecutableRoot()
	if cok && eok && !sameDir(c, e) {
		fmt.Fprintf(b, "warning:   cwd checkout %s differs from binary checkout %s; using %s\n", c, e, harnessPath)
	}
}

func writeDeselect(b *strings.Builder, pl *addPlan) {
	ex := slices.Sorted(maps.Keys(pl.exclude))
	if len(ex) == 0 {
		return
	}

	fmt.Fprintf(b, "deselect:  %s\n", strings.Join(ex, ", "))
	fmt.Fprintf(b, "warning:   agents may reference deselected skills\n")

	for _, k := range ex {
		if skillInstalled(pl.lock, pl.project, k[strings.Index(k, "/")+1:]) {
			fmt.Fprintf(b, "warning:   %s: already installed, deselected, kept — use remove\n", k)
		}
	}
}

func writePlatformWarnings(b *strings.Builder, pl *addPlan) {
	for _, id := range pl.plats {
		if g := platform.CapGap(id); g != "" {
			fmt.Fprintf(b, "warning:   %s: %s\n", id, g)
		}
	}

	for _, d := range doctor.Duplicates(pl.project, pl.lock) {
		fmt.Fprintf(b, "warning:   %s\n", d)
	}
}

func writeHookLines(b *strings.Builder, pl *addPlan) {
	if len(pl.hooks) == 0 {
		fmt.Fprintf(b, "hooks:     none\n")
	} else {
		fmt.Fprintf(b, "hooks:     %s\n", strings.Join(pl.hooks, ", "))
	}

	if slices.Contains(pl.hooks, loggerHook) {
		fmt.Fprintf(b, "warning:   %s\n", loggerWarning)
	}
}

type removeNames struct {
	domains map[string]bool
	skills  map[string]bool
}

func skipRemoveRow(e *lockfile.Entry) bool {
	return e.Domain == "as-skill" || e.Kind == lockfile.KindInstructions
}

func collectRemoveNames(lock *lockfile.Lockfile) removeNames {
	whole := map[string]bool{}

	for i := range lock.Entries {
		e := &lock.Entries[i]
		if skipRemoveRow(e) {
			continue
		}

		if (e.Kind != lockfile.KindSkill && e.Kind != lockfile.KindSkills) || e.Name == "" {
			whole[e.Domain] = true
		}
	}

	out := removeNames{domains: map[string]bool{}, skills: map[string]bool{}}

	for i := range lock.Entries {
		e := &lock.Entries[i]
		if skipRemoveRow(e) {
			continue
		}

		if whole[e.Domain] {
			out.domains[e.Domain] = true
		} else if e.Name != "" {
			out.skills[e.Name] = true
		}
	}

	return out
}

func removeChoices(lock *lockfile.Lockfile) []prompt.Option {
	names := collectRemoveNames(lock)

	var opts []prompt.Option
	for _, d := range slices.Sorted(maps.Keys(names.domains)) {
		opts = append(opts, prompt.Option{Value: d, Label: d, Tag: "domain"})
	}

	for _, s := range slices.Sorted(maps.Keys(names.skills)) {
		if names.domains[s] {
			continue
		}

		opts = append(opts, prompt.Option{Value: s, Label: s, Tag: "skill"})
	}

	return opts
}

func askRemoveNames(p prompt.Prompter, lock *lockfile.Lockfile, project string, prev []string) ([]string, error) {
	opts := removeChoices(lock)
	for i := range opts {
		opts[i].Selected = slices.Contains(prev, opts[i].Value)
	}

	if len(opts) == 0 {
		return nil, fmt.Errorf("nothing installed in %s (see `as-skill doctor`)", project)
	}

	got, err := p.MultiSelect("remove", "Remove", opts, func(s []string) error {
		if len(s) == 0 {
			return errors.New("select at least one item")
		}

		return nil
	})
	if err != nil {
		return nil, abortErr(err)
	}

	if len(got) == 0 {
		return nil, errors.New("nothing selected")
	}

	return got, nil
}

func askRemovePlatforms(p prompt.Prompter, recorded, prev []platform.ID) ([]platform.ID, error) {
	var opts []prompt.Option
	for _, id := range recorded {
		opts = append(opts, prompt.Option{
			Value: string(id), Label: string(id), Selected: prev == nil || slices.Contains(prev, id),
		})
	}

	got, err := p.MultiSelect("platforms", "Platforms to remove from", opts, func(s []string) error {
		if len(s) == 0 {
			return errors.New("select at least one platform")
		}

		return nil
	})
	if err != nil {
		return nil, abortErr(err)
	}

	if len(got) == 0 {
		return nil, errors.New("no platform selected")
	}

	return platform.ParsePlatforms(got)
}

func removeSummary(project string, names []string, plats []platform.ID) string {
	return fmt.Sprintf("project:   %s\nremove:    %s\nplatforms: %s", project,
		strings.Join(names, ", "), strings.Join(platformDirNames(plats), ", "))
}

const (
	loggerHook    = "memory-bank-logger.sh"
	loggerWarning = "memory-bank-logger.sh sends the session transcript to the API and spawns a detached dontAsk " +
		"`claude -p` session (edits only in .memory-bank/)"
)

func hookOptions(pl *addPlan, prev []string) ([]prompt.Option, error) {
	in := &install.Installer{HarnessRoot: pl.harness}

	infos, err := in.DomainHooks(pl.reg, pl.sel.domainNames())
	if err != nil {
		return nil, err
	}

	var opts []prompt.Option

	for _, h := range infos {
		var on []string

		for _, id := range pl.plats {
			if slices.Contains(h.Platforms, id) {
				on = append(on, string(id))
			}
		}

		if len(on) == 0 {
			continue
		}

		o := prompt.Option{
			Value: h.Name, Label: h.Name,
			Hint: fmt.Sprintf("%s (%s)", h.Event, strings.Join(on, ", ")), Selected: slices.Contains(prev, h.Name),
		}
		if h.Name == loggerHook {
			o.Hint += " — " + loggerWarning
			o.Tag, o.Tone = "SECURITY", prompt.ToneWarn
		}

		opts = append(opts, o)
	}

	return opts, nil
}

func registerSelected(in *install.Installer, pl *addPlan) error {
	if len(pl.hooks) == 0 {
		return nil
	}

	for _, id := range pl.plats {
		names, err := in.DomainHookNames(pl.reg, pl.sel.domainNames(), id)
		if err != nil {
			return err
		}

		var chosen []string

		for _, n := range names {
			if slices.Contains(pl.hooks, n) {
				chosen = append(chosen, n)
			}
		}

		if len(chosen) == 0 {
			continue
		}

		if err := in.RegisterHooks(pl.reg, pl.sel.domainNames(), id, chosen); err != nil {
			return err
		}
	}

	return nil
}
