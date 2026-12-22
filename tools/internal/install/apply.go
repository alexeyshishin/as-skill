package install

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
	"github.com/alexeyshishin/as-skill/tools/internal/render"
)

const (
	stagePlace = "place"
	stageChmod = "chmod"
)

type OpError struct {
	Op    Op
	Stage string
	Err   error
}

func (e *OpError) Error() string { return e.Err.Error() }
func (e *OpError) Unwrap() error { return e.Err }

func (in *Installer) Apply(p *Plan) error {
	if err := p.Validate(); err != nil {
		return err
	}

	if p.rm != nil {
		return in.applyRemove(p)
	}

	if err := in.ValidateInstall(p); err != nil {
		return err
	}

	if p.git == nil {
		p.git = gitCache{}
	}

	for i := range p.Ops {
		in.emitWarnings(p, i)

		if err := in.applyOp(p.git, p.Ops[i]); err != nil {
			return err
		}
	}

	in.emitWarnings(p, len(p.Ops))

	return nil
}

func (in *Installer) emitWarnings(p *Plan, before int) {
	for _, w := range p.Warnings {
		if w.Before != before || (w.WriteOnly && in.DryRun) {
			continue
		}

		if w.Stream == Stdout {
			_, _ = fmt.Fprintln(in.Stdout(), w.Text)
		} else {
			_, _ = fmt.Fprintln(in.Stderr(), w.Text)
		}
	}
}

func (in *Installer) applyOp(c gitCache, op Op) error {
	switch {
	case op.Item:
		return placeErr(op, in.placeOne(c, op.Domain, op.Kind, op.Name, op.Src, op.Dst, op.Platforms))
	case op.Type == OpRender:
		return placeErr(op, in.applyRender(c, op))
	case op.Type == OpBlock:
		return placeErr(op, in.syncAgentsMD())
	case op.Type == OpHook:
		if op.Mode == lockfile.ModeCopy {
			return in.chmodHooks(op)
		}

		return nil
	}

	return in.applyTree(c, op)
}

func placeErr(op Op, err error) error {
	if err == nil {
		return nil
	}

	return &OpError{op, stagePlace, err}
}

func (in *Installer) applyTree(c gitCache, op Op) error {
	prior := in.snapshotPlatforms(op.Domain, op.Kind, op.Dst)
	if op.Kind != lockfile.KindSkill {
		defer in.applyPlatforms(op.Domain, op.Kind, op.Dst, op.Platforms, prior)
	}

	if len(op.Exclude) > 0 && op.Type == OpCopy {
		return in.applyExcluded(c, op)
	}

	n, err := in.place(op.Domain, op.Kind, op.Name, op.Src, op.Dst)
	if err != nil {
		return &OpError{op, stagePlace, err}
	}

	if op.Kind == lockfile.KindSkill {
		in.applyPlatforms(op.Domain, op.Kind, op.Dst, op.Platforms, prior)
	}

	in.report(op.Domain, string(op.Kind), op.Dst, n)

	if op.Kind == lockfile.KindHooks && op.Type == OpCopy {
		return in.chmodHooks(op)
	}

	return nil
}

func (in *Installer) applyExcluded(c gitCache, op Op) error {
	if err := in.placeItems(c, op.Domain, op.Kind, op.Src, op.Dst, op.Platforms); err != nil {
		return &OpError{op, stagePlace, err}
	}

	in.keepExcluded(op.Domain, op.Kind, op.Dst, func(item string) bool { return in.excluded(op.Domain, op.Kind, item) })

	return nil
}

func (in *Installer) chmodHooks(op Op) error {
	if in.DryRun {
		return nil
	}

	if err := fsys.MakeShellScriptsExecutable(op.Dst); err != nil {
		return &OpError{op, stageChmod, err}
	}

	return nil
}

type rendered struct {
	data []byte
	out  []byte
	pf   platform.Platform
}

func (in *Installer) renderOp(op Op) (rendered, error) {
	data, err := os.ReadFile(filepath.Clean(op.Src))
	if err != nil {
		return rendered{}, err
	}

	pf, _ := platform.Get(op.Platforms[0])
	stem := strings.TrimSuffix(op.Name, ".md")

	if op.Kind != lockfile.KindAgents {
		return rendered{data, render.MDCStub(stem, platform.AgentsRulesDir+"/"+op.Name, string(data), in.Mode), pf}, nil
	}

	promptRel := ""
	if in.Mode == lockfile.ModeLink {
		promptRel = platform.PromptsDir + "/" + op.Name
	}

	srcRel := filepath.ToSlash(relToHarness(in.HarnessRoot, op.Src))

	out, err := render.RenderAgent(data, srcRel, stem, pf.Agents.Format, in.Mode, promptRel)
	if err != nil {
		return rendered{}, err
	}

	return rendered{data, out, pf}, nil
}

func (in *Installer) applyRender(c gitCache, op Op) error {
	r, err := in.renderOp(op)
	if err != nil {
		return err
	}

	return in.writeRendered(c, op.Domain, op.Kind, op.Name, op.Src, op.Dst, r.data, r.out, r.pf.ID)
}
