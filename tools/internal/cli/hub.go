package cli

import (
	"errors"
	"fmt"

	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

const (
	hubPreset  = "preset"
	hubDomains = "domains"
	hubDoctor  = "doctor"
	hubRemove  = "remove"

	hubTitle        = "What do you want to do?"
	hubTitleNoCheck = "Harness checkout not found, install options hidden"
)

func hubBanner() prompt.Banner {
	return prompt.Banner{
		Tagline:  "Rules, skills, agents and hooks for AI coding tools",
		Commands: []string{"as-skill --help", "as-skill add [domain|skill]"},
		Try:      "as-skill add git core",
	}
}

func runHub(d Deps) error {
	p := d.newPrompter()
	defer prompt.Close(p)

	hd := d
	hd.hub = true
	hd.state = &hubState{}
	hd.Prompter = func() prompt.Prompter { return p }

	prompt.SetBanner(p, "hub", hubBanner())

	for {
		scr := hubOptions(hd)

		v, err := p.Select("hub", scr.title, scr.opts, "")
		if errors.Is(err, prompt.ErrBack) {
			continue
		}

		if err != nil {
			return abortErr(err)
		}

		hd.state.closed = false

		err = runHubMode(v, hd)
		if err == nil || errors.Is(err, errAborted) || hd.state.closed {
			return err
		}

		if !errors.Is(err, prompt.ErrBack) {
			showHubError(p, d, err)
		}
	}
}

type hubState struct{ closed bool }

func showHubError(p prompt.Prompter, d Deps, err error) {
	msg := "error: " + sanitize(err.Error())
	if !prompt.Notice(p, msg) {
		_, _ = fmt.Fprintf(d.IO.Stderr(), "as-skill: %s\n", msg)
	}
}

type hubScreen struct {
	title string
	opts  []prompt.Option
}

func hubOptions(d Deps) hubScreen {
	root, err := d.Locator.Locate("")

	return hubMenu(root, err)
}

func hubMenu(root string, locErr error) hubScreen {
	scr := hubScreen{title: hubTitle}

	if locErr == nil {
		scr.opts, locErr = installOptions(root)
	}

	if locErr != nil {
		scr.title, scr.opts = hubTitleNoCheck, nil
	}

	scr.opts = append(scr.opts,
		prompt.Option{Value: hubDoctor, Label: "Doctor", Hint: "check installed entries, diff, refresh, dedupe"},
		prompt.Option{Value: hubRemove, Label: "Remove", Hint: "remove what add placed"},
	)

	return scr
}

func installOptions(root string) ([]prompt.Option, error) {
	reg, err := harness.LoadRegistry(root)
	if err != nil {
		return nil, err
	}

	presets, err := harness.LoadPresets(root, reg)
	if err != nil {
		return nil, err
	}

	var opts []prompt.Option
	if len(presets) > 0 {
		opts = append(opts, prompt.Option{Value: hubPreset, Label: "Install a preset", Hint: "a ready set of domains"})
	}

	domains := prompt.Option{Value: hubDomains, Label: "Install domains / skills", Hint: "pick domains yourself"}

	return append(opts, domains), nil
}

func runHubMode(mode string, d Deps) error {
	switch mode {
	case hubPreset:
		return runAddOpts(addOpts{verb: "add", presetMode: presetOnly}, d)
	case hubDomains:
		return runAddOpts(addOpts{verb: "add", presetMode: presetSkip}, d)
	case hubDoctor:
		return runDoctorHub(d)
	case hubRemove:
		opts, err := parseAddArgs("remove", nil)
		if err != nil {
			return err
		}

		return runRemoveOpts(opts, d)
	}

	return errors.New("unknown hub mode " + mode)
}

type doctorHubRun struct {
	d     Deps
	pr    prompt.Prompter
	opts  doctorOpts
	prev  string
	setup doctorSetup
}

func runDoctorHub(d Deps) error {
	r := &doctorHubRun{d: d, pr: d.newPrompter(), opts: doctorOpts{project: ".", tui: true}}

	err := runSteps([]func() (bool, error){r.stepProject, r.stepBoard}, true)

	releasePrompter(d, r.pr, err)

	if err != nil {
		return err
	}

	setup, err := setupDoctor(r.opts, d)
	if err != nil {
		return err
	}

	return reportDoctor(d.IO.Stdout(), r.opts, setup)
}

func (r *doctorHubRun) stepProject() (bool, error) {
	proj, err := askProject(r.pr, addOpts{}, r.prev)
	if err != nil {
		return true, err
	}

	r.prev, r.opts.project = proj, proj

	r.setup, err = setupDoctor(r.opts, r.d)

	return true, err
}

func (r *doctorHubRun) stepBoard() (bool, error) {
	return true, doctorDialog(r.pr, r.setup, true)
}
