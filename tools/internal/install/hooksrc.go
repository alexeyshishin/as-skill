package install

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/hookcfg"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
)

type HookInfo struct {
	Name      string
	Event     string
	Platforms []platform.ID
}

type srcHook struct {
	HookInfo
	reg hookcfg.HookReg
}

func IsRegisteredHook(sourcePath string) bool {
	_, ok := hookcfg.ReadRegisterHeader(sourcePath)

	return ok
}

func (in *Installer) sourceHooks(reg *harness.Registry, domains []string) ([]srcHook, error) {
	var out []srcHook

	seen := map[string]bool{}

	for _, d := range domains {
		if _, ok := reg.Domains[d]; !ok {
			return nil, fmt.Errorf("unknown domain %q", d)
		}

		dir := harness.KindDir(in.HarnessRoot, d, lockfile.KindHooks)

		names, err := hookScriptNames(dir)
		if err != nil {
			return nil, err
		}

		for _, n := range names {
			h, ok := readSrcHook(filepath.Join(dir, n), n)
			if !ok || seen[n] {
				continue
			}

			seen[n] = true

			out = append(out, h)
		}
	}

	return out, nil
}

func hookScriptNames(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}

		return nil, err
	}

	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sh") {
			names = append(names, e.Name())
		}
	}

	sort.Strings(names)

	return names, nil
}

func readSrcHook(path, name string) (srcHook, bool) {
	header, ok := hookcfg.ReadRegisterHeader(path)
	if !ok {
		return srcHook{}, false
	}

	h := srcHook{reg: hookcfg.HookReg{Name: name, Event: header.Event, Matcher: header.Matcher}}
	h.Name, h.Event = name, header.Event

	for _, id := range platform.IDs() {
		if spec, _ := platform.Get(id); spec.Hooks.Schema != platform.HooksNone && hookcfg.HookTargets(path, id) {
			h.Platforms = append(h.Platforms, id)
		}
	}

	return h, true
}

func (in *Installer) DomainHooks(reg *harness.Registry, domains []string) ([]HookInfo, error) {
	hs, err := in.sourceHooks(reg, domains)
	if err != nil {
		return nil, err
	}

	out := make([]HookInfo, len(hs))
	for i, h := range hs {
		out[i] = h.HookInfo
	}

	return out, nil
}

func (in *Installer) DomainHookNames(reg *harness.Registry, domains []string, p platform.ID) ([]string, error) {
	hs, err := in.DomainHooks(reg, domains)
	if err != nil {
		return nil, err
	}

	var out []string

	for _, h := range hs {
		for _, id := range h.Platforms {
			if id == p {
				out = append(out, h.Name)
			}
		}
	}

	return out, nil
}

func (in *Installer) RegisterHooks(reg *harness.Registry, domains []string, p platform.ID, names []string) error {
	if !in.DryRun {
		return in.EnableHooks(p, names)
	}

	spec, ok := platform.Get(p)
	if !ok {
		return fmt.Errorf("unknown platform %q", p)
	}

	if spec.Hooks.Schema == platform.HooksNone {
		in.sayf("hooks unsupported on %s", p)

		return nil
	}

	if err := in.refuseGlobalSettings(p); err != nil {
		return err
	}

	hs, err := in.sourceHooks(reg, domains)
	if err != nil {
		return err
	}

	return in.applyRegs(p, selectRegs(hs, p, names))
}

func selectRegs(hs []srcHook, p platform.ID, names []string) []hookcfg.HookReg {
	var regs []hookcfg.HookReg

	for _, h := range hs {
		if !slices.Contains(h.Platforms, p) {
			continue
		}

		for _, n := range names {
			if n == h.Name {
				regs = append(regs, h.reg)
			}
		}
	}

	return regs
}
