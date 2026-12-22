package install

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
	"github.com/alexeyshishin/as-skill/tools/internal/render"
)

type Fresh struct {
	Out    []byte
	Source []byte
	Mode   lockfile.Mode
}

func (in *Installer) guardSource(src string) error {
	if in.HarnessRoot == "" {
		return errors.New("harness checkout not found")
	}

	if src == "" {
		return errors.New("the lockfile row records no source")
	}

	if _, err := os.Stat(src); err != nil {
		return fmt.Errorf("source %s is gone", src)
	}

	root, rerr := filepath.EvalSymlinks(in.HarnessRoot)
	resolved, serr := filepath.EvalSymlinks(src)

	if rerr != nil || serr != nil || !fsys.StrictlyInside(root, resolved) {
		return fmt.Errorf("source %s is outside the harness checkout %s", src, in.HarnessRoot)
	}

	return nil
}

func (in *Installer) Expected(e lockfile.Entry) (Fresh, error) {
	if e.Mode != lockfile.ModeRender {
		return Fresh{}, fmt.Errorf("%s is not a render row", e.Path)
	}

	if err := InsideRoots(in.ProjectRoot, e.Path); err != nil {
		return Fresh{}, err
	}

	if err := in.guardSource(e.Source); err != nil {
		return Fresh{}, err
	}

	pf, err := in.renderPlatform(e)
	if err != nil {
		return Fresh{}, err
	}

	mode, err := in.renderMode(e, pf)
	if err != nil {
		return Fresh{}, err
	}

	data, err := os.ReadFile(filepath.Clean(e.Source))
	if err != nil {
		return Fresh{}, err
	}

	out, err := in.renderFresh(e, pf, mode, data)

	return Fresh{Out: out, Source: data, Mode: mode}, err
}

func (in *Installer) renderPlatform(e lockfile.Entry) (platform.Platform, error) {
	dir := filepath.Dir(filepath.Clean(e.Path))

	for _, id := range platform.IDs() {
		p, _ := platform.Get(id)
		if id == platform.Claude {
			continue
		}

		agents := e.Kind == lockfile.KindAgents && dir == filepath.Join(in.ProjectRoot, p.Agents.Dir)
		mdc := e.Kind == lockfile.KindRules && p.Rules.Mode == platform.RulesDirMDC &&
			dir == filepath.Join(in.ProjectRoot, p.Rules.Dir)

		if agents || mdc {
			return p, nil
		}
	}

	return platform.Platform{}, fmt.Errorf("%s is not a known render location", e.Path)
}

func (in *Installer) renderFresh(
	e lockfile.Entry, pf platform.Platform, mode lockfile.Mode, data []byte,
) ([]byte, error) {
	stem := strings.TrimSuffix(e.Name, ".md")
	if e.Kind != lockfile.KindAgents {
		if filepath.Base(e.Path) != stem+".mdc" {
			return nil, errors.New("renamed upstream, rerun add")
		}

		return render.MDCStub(stem, platform.AgentsRulesDir+"/"+e.Name, string(data), mode), nil
	}

	name := agentNameOf(data, stem)
	if filepath.Join(in.ProjectRoot, pf.Agents.Dir, name+pf.Agents.Ext) != filepath.Clean(e.Path) {
		return nil, errors.New("renamed upstream, rerun add")
	}

	if err := reservedErr(pf, name, e.Name); err != nil {
		return nil, err
	}

	prompt := ""
	if mode == lockfile.ModeLink {
		prompt = platform.PromptsDir + "/" + e.Name
	}

	srcRel := filepath.ToSlash(relToHarness(in.HarnessRoot, e.Source))

	return render.RenderAgent(data, srcRel, stem, pf.Agents.Format, mode, prompt)
}

func (in *Installer) renderMode(e lockfile.Entry, pf platform.Platform) (lockfile.Mode, error) {
	switch e.RenderMode {
	case lockfile.ModeLink, lockfile.ModeCopy:
		return e.RenderMode, nil
	case lockfile.ModeRender, lockfile.ModeBlock:
		return "", fmt.Errorf("%s: unknown render_mode %q", e.Path, e.RenderMode)
	}

	kind, dir := lockfile.KindRules, platform.AgentsRulesDir
	if e.Kind == lockfile.KindAgents {
		kind, dir = lockfile.KindPrompts, platform.PromptsDir
	}

	mode := lockfile.ModeCopy
	if in.linkRow(e, kind, filepath.Join(in.ProjectRoot, dir, e.Name), pf.ID) {
		mode = lockfile.ModeLink
	}

	disk, err := os.ReadFile(filepath.Clean(e.Path))
	if err == nil && isLinkStub(e, disk, dir+"/"+e.Name) != (mode == lockfile.ModeLink) {
		return "", fmt.Errorf("cannot tell whether %s was installed as a link or a copy; rerun add", e.Path)
	}

	return mode, nil
}

func (in *Installer) linkRow(e lockfile.Entry, kind lockfile.Kind, path string, id platform.ID) bool {
	row, ok := in.Lock.FindAt(e.Domain, kind, e.Name, path)

	return ok && row.Mode == lockfile.ModeLink && slices.Contains(row.Platforms, string(id))
}

func isLinkStub(e lockfile.Entry, disk []byte, rel string) bool {
	if e.Kind == lockfile.KindAgents {
		stub := strings.TrimSuffix(render.LinkStub(rel), "\n")

		return bytes.Contains(disk, []byte("\n"+stub))
	}

	stem := strings.TrimSuffix(e.Name, ".md")

	return bytes.HasPrefix(disk, render.MDCStub(stem, rel, "", lockfile.ModeLink))
}
