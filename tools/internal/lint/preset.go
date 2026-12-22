package lint

import (
	"fmt"
	"os"
	"slices"

	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
)

type presetCheck struct {
	count    int
	findings []Finding
}

func checkPresets(harnessRoot string) presetCheck {
	var out presetCheck

	entries, err := os.ReadDir(harness.PresetsDir(harnessRoot))
	if err != nil {
		return out
	}

	reg, err := harness.LoadRegistry(harnessRoot)
	if err != nil {
		return out
	}

	for _, e := range entries {
		if !e.IsDir() {
			continue
		}

		out.count++
		out.findings = append(out.findings, checkPreset(harnessRoot, reg, e.Name())...)
	}

	return out
}

func checkPreset(harnessRoot string, reg *harness.Registry, name string) []Finding {
	path := harness.PresetPath(harnessRoot, name)
	if !fsys.FileExists(path) {
		return []Finding{{path, "missing manifest.yaml"}}
	}

	p, err := harness.LoadPreset(harnessRoot, reg, name)
	if err != nil {
		return []Finding{{Msg: err.Error()}}
	}

	var out []Finding

	for _, h := range p.Hooks {
		has := func(domain string) bool {
			names, err := fsys.TopNames(harness.KindDir(harnessRoot, domain, lockfile.KindHooks), false)

			return err == nil && slices.Contains(names, h)
		}

		if !slices.ContainsFunc(p.Domains, has) {
			out = append(out, Finding{path, fmt.Sprintf("hook %q is not in any domain of the preset", h)})
		}
	}

	return out
}
