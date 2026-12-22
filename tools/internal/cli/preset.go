package cli

import (
	"slices"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

const (
	presetOnly = "only"
	presetSkip = "skip"
)

func (r *addDialogRun) stepPreset() (bool, error) {
	if len(r.opts.names) > 0 || r.opts.presetMode == presetSkip {
		return false, nil
	}

	presets, err := harness.LoadPresets(r.pl.harness, r.pl.reg)
	if err != nil || len(presets) == 0 {
		return false, err
	}

	def := ""
	if r.preset != nil {
		def = r.preset.Name
	}

	only := r.opts.presetMode == presetOnly
	if only && def == "" {
		def = presets[0].Name
	}

	got, err := r.p.Select("preset", "Preset", presetOptions(presets, def, !only), def)
	if err != nil {
		return true, abortErr(err)
	}

	r.preset = nil

	if i := slices.IndexFunc(presets, func(p harness.Preset) bool { return p.Name == got }); i >= 0 {
		r.preset, r.prevDoms = &presets[i], presets[i].Domains
	}

	return true, nil
}

func presetOptions(presets []harness.Preset, def string, withManual bool) []prompt.Option {
	var opts []prompt.Option
	if withManual {
		opts = append(opts, prompt.Option{Label: "manual", Hint: "pick domains yourself", Selected: def == ""})
	}

	for i := range presets {
		p := &presets[i]

		hint := strings.Join(p.Domains, " ")
		if p.Description != "" {
			hint = p.Description + ": " + hint
		}

		opts = append(opts, prompt.Option{Value: p.Name, Label: p.Name, Hint: hint, Selected: def == p.Name})
	}

	return opts
}

type platformChoice struct {
	ids []string
	src string
}

func (r *addDialogRun) fixedPlatforms() platformChoice {
	if len(r.opts.agents) > 0 {
		return platformChoice{ids: r.opts.agents, src: "-a"}
	}

	if r.preset != nil {
		return platformChoice{ids: r.preset.Platforms, src: "preset " + r.preset.Name}
	}

	return platformChoice{}
}

func (r *addDialogRun) applyPresetHooks(opts []prompt.Option) {
	var skipped []string

	for _, h := range r.preset.Hooks {
		if slices.ContainsFunc(opts, func(o prompt.Option) bool { return o.Value == h }) {
			r.pl.hooks = append(r.pl.hooks, h)
		} else {
			skipped = append(skipped, h)
		}
	}

	if len(skipped) > 0 {
		r.pl.adjust = append(r.pl.adjust,
			"preset hooks skipped, not available here: "+strings.Join(skipped, ", "))
	}
}
