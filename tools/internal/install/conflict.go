package install

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
)

const (
	ReasonForeign    = "foreign"
	ReasonNotIgnored = "not-ignored"
)

type ConflictError struct {
	Path   string
	Reason string
}

func (e ConflictError) Error() string {
	if e.Reason == ReasonNotIgnored {
		return fmt.Sprintf("refusing: %s is not git-ignored; add %s to .gitignore or use --copy", e.Path, e.Path)
	}

	return (&fsys.ForeignError{Path: e.Path}).Error()
}

func (in *Installer) rootConflict(c gitCache, root string) *Conflict {
	if in.unignored(c, root) {
		return &Conflict{Path: root, Reason: ReasonNotIgnored}
	}

	return nil
}

func (in *Installer) guardConflict(c gitCache, dst string) *Conflict {
	if in.Mode != lockfile.ModeLink {
		return nil
	}

	root, ok := in.dstRoot(dst)
	if !ok {
		return nil
	}

	return in.rootConflict(c, root)
}

func (in *Installer) foreignConflict(dst string) *Conflict {
	if in.isForeign(dst) {
		return &Conflict{Path: dst, Reason: ReasonForeign}
	}

	return nil
}

func linkConflict(err error) *Conflict {
	var fe *fsys.ForeignError
	if errors.As(err, &fe) {
		return &Conflict{Path: fe.Path, Reason: ReasonForeign}
	}

	return nil
}

func (in *Installer) overwrites(dst string) bool {
	return in.Overwrite[filepath.Clean(dst)]
}

func (in *Installer) tracked(p string) (string, bool) {
	e, ok := in.Lock.Covering(p)

	return string(e.Mode), ok
}

func (in *Installer) linkOne(src, dst string) error {
	prior, err := fsys.LinkOne(src, dst, in.DryRun, in.overwrites(dst), in.tracked)
	if prior.Tracked && lockfile.Mode(prior.Mode) != lockfile.ModeLink {
		_, _ = fmt.Fprintf(in.Stderr(),
			"as-skill: warning: %s was installed via %q, replacing with a link — "+
				"mixed channels may cause confusion\n", dst, prior.Mode)
	}

	if c := linkConflict(err); c != nil {
		return c
	}

	return err
}

func (in *Installer) excluded(domain string, kind lockfile.Kind, name string) bool {
	return kind == lockfile.KindSkills && in.ExcludeSkills[domain+"/"+name]
}

func (in *Installer) hasExclusions(domain string) bool {
	prefix := domain + "/"
	for k, v := range in.ExcludeSkills {
		if v && strings.HasPrefix(k, prefix) {
			return true
		}
	}

	return false
}
