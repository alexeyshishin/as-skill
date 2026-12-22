package install

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/hookcfg"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
)

const dirPerm = os.FileMode(0o755)

func (in *Installer) unregisterHooks(hookNames []string) {
	in.unregisterHooksFor(platform.Claude, hookNames)
}

func (in *Installer) unregisterHooksFor(p platform.ID, hookNames []string) {
	spec, ok := platform.Get(p)
	if !ok || len(hookNames) == 0 || spec.Hooks.ConfigFile == "" {
		return
	}

	path := filepath.Join(in.ProjectRoot, spec.Hooks.ConfigFile)

	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		if !os.IsNotExist(err) {
			in.warnf("skipping %s — %v", path, err)
		}

		return
	}

	out, removed, err := hookcfg.RemoveRegistrations(data, in.ProjectRoot, hookNameSet(hookNames), p)
	if err != nil {
		in.warnf("skipping %s — %v, hook entries left in place", path, err)

		return
	}

	if len(removed) == 0 {
		return
	}

	in.reportUnregistered(removed, path)

	if in.DryRun {
		return
	}

	in.writeHookConfig(path, out)
}

func hookNameSet(hookNames []string) map[string]bool {
	names := make(map[string]bool, len(hookNames))
	for _, n := range hookNames {
		names[n] = true
	}

	return names
}

func (in *Installer) writeHookConfig(path string, out []byte) {
	if err := fsys.WriteFileAtomic(path, out, managedFilePerm); err != nil {
		in.warnf("failed updating %s: %v", path, err)
	}
}

func (in *Installer) reportUnregistered(removed []hookcfg.Unregistered, path string) {
	verb := "unregistered  "
	if in.DryRun {
		verb = "would unregister"
	}

	for _, r := range removed {
		in.sayf("%s %s (%s) in %s", verb, r.Hook, r.Event, path)

		if in.DryRun {
			in.note(Removal{Kind: DropsHook, Path: path, Detail: r.Hook + " (" + r.Event + ")"})
		}
	}
}

func (in *Installer) EnableHooks(p platform.ID, names []string) error {
	spec, ok := platform.Get(p)
	if !ok {
		return fmt.Errorf("unknown platform %q", p)
	}

	if spec.Hooks.Schema == platform.HooksNone {
		in.sayf("hooks unsupported on %s", p)

		return nil
	}

	if err := in.registerHookFiles(p, names); err != nil {
		return err
	}

	switch p {
	case platform.Codex:
		in.sayf("Codex requires trusting project hooks: review in /hooks " +
			"(or --dangerously-bypass-hook-trust for one-off).")
	case platform.Cursor:
		in.sayf("UNVERIFIED: adapters follow vendor docs (2026-10-27), not run on a real CLI. " +
			"Cursor stop cannot block; it submits a followup_message (cap 2).")
	case platform.Claude, platform.OpenCode:
	}

	return nil
}

func (in *Installer) registerHookFiles(p platform.ID, names []string) error {
	spec, _ := platform.Get(p)
	if err := in.refuseGlobalSettings(p); err != nil {
		return err
	}

	regs, err := hookcfg.HookFiles(filepath.Join(in.ProjectRoot, spec.Hooks.Dir), names, p)
	if err != nil {
		return err
	}

	return in.applyRegs(p, regs)
}

func (in *Installer) refuseGlobalSettings(p platform.ID) error {
	if p == platform.Claude {
		if home, err := os.UserHomeDir(); err == nil && filepath.Clean(home) == filepath.Clean(in.ProjectRoot) {
			return fmt.Errorf("refusing: %s/.claude/settings.json is the global settings file", in.ProjectRoot)
		}
	}

	return nil
}

func (in *Installer) applyRegs(p platform.ID, regs []hookcfg.HookReg) error {
	spec, _ := platform.Get(p)
	path := filepath.Join(in.ProjectRoot, spec.Hooks.ConfigFile)

	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	var also []byte
	if p == platform.Claude {
		also, _ = os.ReadFile(filepath.Join(in.ProjectRoot, platform.ClaudeHome, "settings.local.json"))
	}

	out, results, err := hookcfg.AddRegistrations(data, p, regs, also)
	if err != nil {
		in.warnf("%s: %v — left untouched", path, err)

		return fmt.Errorf("%s: %w", path, err)
	}

	if !in.reportRegistered(results, path) || in.DryRun {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return err
	}

	return fsys.WriteFileAtomic(path, out, managedFilePerm)
}

func (in *Installer) reportRegistered(results []hookcfg.RegResult, path string) bool {
	added := false

	for _, r := range results {
		verb := "present"

		if r.Added {
			added = true

			verb = "registered"
			if in.DryRun {
				verb = "would register"
			}
		}

		in.sayf("%-15s %s (%s) in %s", verb, r.Name, r.Event, path)
	}

	return added
}

func (in *Installer) DisableHooks(p platform.ID, names []string) error {
	spec, ok := platform.Get(p)
	if !ok {
		return fmt.Errorf("unknown platform %q", p)
	}

	if spec.Hooks.Schema == platform.HooksNone {
		in.sayf("hooks unsupported on %s", p)

		return nil
	}

	list, err := hooksToDisable(filepath.Join(in.ProjectRoot, spec.Hooks.Dir), names)
	if err != nil {
		return err
	}

	in.unregisterHooksFor(p, list)

	return nil
}

func hooksToDisable(dir string, names []string) ([]string, error) {
	var list []string

	for _, n := range names {
		if n == "all" {
			return allHookScripts(dir)
		}

		if !strings.HasSuffix(n, ".sh") {
			n += ".sh"
		}

		list = append(list, n)
	}

	return list, nil
}

func allHookScripts(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("reading hooks dir: %w", err)
	}

	var list []string

	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".sh") {
			list = append(list, e.Name())
		}
	}

	return list, nil
}
