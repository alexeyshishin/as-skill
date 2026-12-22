package install

import (
	"io"
	"path/filepath"

	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/iostreams"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
)

type RemovalKind string

const (
	RemovesLink   RemovalKind = "link"
	RemovesRender RemovalKind = "render"
	RemovesCopy   RemovalKind = "copy"
	KeepsRow      RemovalKind = "keep"
	DropsHook     RemovalKind = "unregister"
	UpdatesAgents RemovalKind = "agents"
	DropsIgnore   RemovalKind = "ignore"
)

type Removal struct {
	Kind   RemovalKind
	Path   string
	Detail string
}

func (in *Installer) note(r Removal) {
	if in.onNote != nil {
		in.onNote(r)
	}
}

func (in *Installer) wouldRemove(path string, mode lockfile.Mode) {
	in.sayf("would remove   %s", path)

	kind := RemovesCopy

	switch mode {
	case lockfile.ModeLink:
		kind = RemovesLink
	case lockfile.ModeRender:
		kind = RemovesRender
	case lockfile.ModeCopy, lockfile.ModeBlock:
	}

	in.note(Removal{Kind: kind, Path: path})
}

func (in *Installer) PreviewRemove(reg *harness.Registry, targets []RemoveTarget) ([]Removal, error) {
	var out []Removal

	probe := *in
	probe.DryRun = true
	probe.Lock = in.Lock.Clone()
	probe.Reporter = Reporter{IO: &iostreams.IOStreams{Out: io.Discard, Err: io.Discard}}
	probe.removed = nil
	probe.onNote = func(r Removal) { out = append(out, r) }

	plan, err := probe.RemovePlan(reg, targets)
	if err != nil {
		return nil, err
	}

	if err := plan.Validate(); err != nil {
		return nil, err
	}

	if err := probe.Apply(plan); err != nil {
		return nil, err
	}

	return append(out, ignoreRemovals(probe.ProjectRoot, probe.Lock, out, targets)...), nil
}

func ignoreRemovals(project string, lock *lockfile.Lockfile, rs []Removal, targets []RemoveTarget) []Removal {
	var removed, kept, rows []string

	for i := range targets {
		for j := range targets[i].Rows {
			rows = append(rows, targets[i].Rows[j].Path)
		}
	}

	for _, r := range rs {
		switch r.Kind {
		case RemovesLink, RemovesRender, RemovesCopy:
			removed = append(removed, r.Path)
		case KeepsRow:
			kept = append(kept, r.Path)
		case DropsHook, UpdatesAgents, DropsIgnore:
		}
	}

	var out []Removal

	left := PredictRemaining(lock, removed, kept, rows)

	for _, e := range IgnoreDrops(project, left, PredictGone(project, left, removed)) {
		out = append(out, Removal{Kind: DropsIgnore, Path: filepath.Join(project, gitIgnoreFile), Detail: e})
	}

	return out
}
