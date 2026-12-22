package install

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
)

const skillFile = "SKILL.md"

type SkillCopy struct {
	Dir   string
	Path  string
	Files []string
	Dirty bool

	named     []lockfile.Entry
	kinds     []lockfile.Entry
	platforms []string
}

type DedupePlan struct {
	Remove []SkillCopy
	Keep   []SkillCopy
}

func (in *Installer) neededSkillDirs() map[string][]platform.ID {
	seen := map[string]bool{}

	for i := range in.Lock.Entries {
		for _, p := range in.Lock.Entries[i].Platforms {
			seen[p] = true
		}
	}

	var ids []platform.ID

	for _, id := range platform.IDs() {
		if seen[string(id)] {
			ids = append(ids, id)
		}
	}

	locs, _ := platform.SkillLocations(ids)

	return locs
}

func (in *Installer) PlanDedupe(skill string, dirs []string) (DedupePlan, error) {
	var (
		plan DedupePlan
		why  []string
	)

	if !filepath.IsLocal(skill) || filepath.Base(skill) != skill || skill == "." {
		return plan, fmt.Errorf("%q is not a plain skill name", skill)
	}

	needed := in.neededSkillDirs()

	for _, dir := range dirs {
		c, err := in.ownedCopy(dir, skill)

		switch {
		case len(needed[dir]) > 0:
			why = append(why, dir+" is needed by "+strings.Join(strs(needed[dir]), ", "))

			if err == nil {
				plan.Keep = append(plan.Keep, c)
			}
		case err != nil:
			why = append(why, dir+": "+err.Error())
		default:
			plan.Remove = append(plan.Remove, c)
		}
	}

	if len(plan.Remove) == 0 {
		return plan, errors.New("nothing can be removed: " + strings.Join(why, "; "))
	}

	return plan, in.checkDedupe(skill, plan)
}

func (in *Installer) checkDedupe(skill string, plan DedupePlan) error {
	if len(plan.Keep) == 0 {
		return fmt.Errorf("no other as-skill copy of %s in a directory a platform needs", skill)
	}

	for i := range plan.Remove {
		c := &plan.Remove[i]
		if err := InsideRoots(in.ProjectRoot, c.Path); err != nil {
			return err
		}

		for _, p := range c.platforms {
			if !slices.ContainsFunc(plan.Keep, func(k SkillCopy) bool { return reads(p, k.Dir) }) {
				return fmt.Errorf("%s would lose %s if %s is removed", p, skill, c.Path)
			}
		}

		for j := range plan.Keep {
			if err := independent(c.Path, plan.Keep[j].Path); err != nil {
				return err
			}
		}
	}

	return nil
}

func reads(id, dir string) bool {
	p, ok := platform.Get(platform.ID(id))

	return ok && slices.Contains(p.SkillDirsRead, dir)
}

func independent(remove, keep string) error {
	if aliased(remove, keep) {
		return fmt.Errorf("%s depends on %s: removing it would break the remaining copy", keep, remove)
	}

	if fsys.PathExists(filepath.Join(remove, skillFile)) && !fsys.PathExists(filepath.Join(keep, skillFile)) {
		return fmt.Errorf("%s has no %s, so %s is not removed", keep, skillFile, remove)
	}

	return nil
}

func aliased(remove, keep string) bool {
	a, aerr := filepath.EvalSymlinks(filepath.Dir(remove))
	b, berr := filepath.EvalSymlinks(filepath.Dir(keep))

	if aerr != nil || berr != nil || a == b {
		return true
	}

	if fi, err := os.Lstat(remove); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return false
	}

	a, aerr = filepath.EvalSymlinks(remove)
	b, berr = filepath.EvalSymlinks(keep)

	return aerr != nil || berr != nil || fsys.Within(a, b)
}

func (in *Installer) ownedCopy(dir, skill string) (SkillCopy, error) {
	parent := filepath.Join(in.ProjectRoot, dir)
	c := SkillCopy{Dir: dir, Path: filepath.Join(parent, skill)}

	for i := range in.Lock.Entries {
		if err := c.claim(in.Lock.Entries[i], parent, skill); err != nil {
			return c, err
		}
	}

	rows := slices.Concat(c.named, c.kinds)
	if len(rows) == 0 {
		return c, errors.New("not tracked by as-skill, remove it by hand")
	}

	for i := range rows {
		if err := c.intact(rows[i]); err != nil {
			return c, err
		}

		c.platforms = unionPlats(c.platforms, rows[i].Platforms)
		c.Dirty = c.Dirty || rows[i].Mode == lockfile.ModeCopy && !cleanCopy(rows[i])
	}

	files, err := leaves(c.Path)
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		c.Files = append(c.Files, filepath.Join(c.Path, rel))
	}

	return c, err
}

func (c *SkillCopy) claim(e lockfile.Entry, parent, skill string) error {
	if !isSkillKind(e.Kind) {
		return nil
	}

	at := filepath.Clean(e.Path)

	switch {
	case e.Name == skill && at == c.Path:
		c.named = append(c.named, e)
	case e.Name != "" || at != parent:
	case slices.Contains(e.Items, skill):
		c.kinds = append(c.kinds, e)
	case len(e.Items) == 0 && coveredBySource(e, skill):
		return errors.New("no recorded item list; reinstall once with the current binary")
	}

	return nil
}

func coveredBySource(e lockfile.Entry, name string) bool {
	_, err := os.Lstat(filepath.Join(e.Source, name))

	return e.Source != "" && err == nil
}

func (c *SkillCopy) intact(e lockfile.Entry) error {
	fi, err := os.Lstat(c.Path)
	if err != nil {
		return errors.New("tracked but nothing on disk")
	}

	isLink := fi.Mode()&os.ModeSymlink != 0

	switch e.Mode {
	case lockfile.ModeLink:
		if !isLink || !c.pointsHome(e) {
			return errors.New("tracked as a link, but the link on disk is broken or was replaced")
		}
	case lockfile.ModeCopy:
		if isLink {
			return errors.New("tracked as a copy but is a symlink on disk")
		}
	case lockfile.ModeRender, lockfile.ModeBlock:
		return fmt.Errorf("unexpected %s row", e.Mode)
	}

	return nil
}

func (c *SkillCopy) pointsHome(e lockfile.Entry) bool {
	want := e.Source
	if e.Name == "" {
		want = filepath.Join(e.Source, filepath.Base(c.Path))
	}

	target, err := os.Readlink(c.Path)

	return err == nil && target == want && fsys.PathExists(c.Path)
}

func (in *Installer) Dedupe(plan DedupePlan) error {
	defer in.pruneEmptyDirs()

	for i := range plan.Remove {
		if err := in.removeCopy(&plan.Remove[i]); err != nil {
			return err
		}

		for j := range plan.Keep {
			in.takeOver(&plan.Keep[j], plan.Remove[i].platforms)
		}
	}

	return nil
}

func (in *Installer) removeCopy(c *SkillCopy) error {
	clean := make([]bool, len(c.kinds))
	for i := range c.kinds {
		clean[i] = cleanCopy(c.kinds[i])
	}

	if err := in.deleteCopy(c); err != nil {
		return err
	}

	in.Lock.RemoveAllAt(c.Path)

	for i := range c.kinds {
		if err := in.dropItem(c.kinds[i], filepath.Base(c.Path), clean[i]); err != nil {
			return err
		}
	}

	return nil
}

func (in *Installer) deleteCopy(c *SkillCopy) error {
	if err := InsideRoots(in.ProjectRoot, c.Path); err != nil {
		return err
	}

	if len(c.named) > 0 {
		if !in.removeEntry(&c.named[0]) {
			return fmt.Errorf("%s was not removed", c.Path)
		}

		return nil
	}

	fi, err := os.Lstat(c.Path)
	if err != nil {
		return err
	}

	if !in.removeTracked(c.Path, fi.Mode()&os.ModeSymlink == 0) {
		return fmt.Errorf("%s was not removed", c.Path)
	}

	in.sayf("uninstalled    %s", c.Path)

	return nil
}

func (in *Installer) dropItem(row lockfile.Entry, name string, clean bool) error {
	row.Items = slices.DeleteFunc(slices.Clone(row.Items), func(it string) bool { return it == name })
	if len(row.Items) == 0 {
		in.Lock.RemoveAt(row.Domain, row.Kind, row.Name, row.Path)

		return nil
	}

	in.Lock.Record(row)

	if !clean {
		return nil
	}

	return in.rehash(row)
}

func (in *Installer) takeOver(keep *SkillCopy, plats []string) {
	var served []string

	for _, p := range plats {
		if reads(p, keep.Dir) {
			served = append(served, p)
		}
	}

	rows := slices.Concat(keep.named, keep.kinds)
	for i := range rows {
		row := &rows[i]
		if now, ok := in.Lock.FindAt(row.Domain, row.Kind, row.Name, row.Path); ok {
			in.setEntryPlatforms(&now, unionPlats(now.Platforms, served))
		}
	}
}
