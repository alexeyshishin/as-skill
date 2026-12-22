package install

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
)

const stagePattern = ".as-skill-stage-*"

type swap struct {
	dst, dir, staged, aside string
	had, placed             bool
}

func (s *swap) apply() error {
	_, err := os.Lstat(s.dst)

	switch {
	case err == nil:
		if mvErr := os.Rename(s.dst, s.aside); mvErr != nil {
			return mvErr
		}

		s.had = true
	case !errors.Is(err, os.ErrNotExist):
		return err
	}

	if err := os.Rename(s.staged, s.dst); err != nil {
		return err
	}

	s.placed = true

	return nil
}

func (s *swap) revert() error {
	if s.placed {
		if err := os.Rename(s.dst, s.staged); err != nil {
			return err
		}

		s.placed = false
	}

	if s.had {
		if err := os.Rename(s.aside, s.dst); err != nil {
			return err
		}

		s.had = false
	}

	return nil
}

func applySwaps(swaps []*swap) error {
	for i, s := range swaps {
		if err := s.apply(); err != nil {
			return errors.Join(err, revertSwaps(swaps[:i+1]))
		}
	}

	return nil
}

func revertSwaps(swaps []*swap) error {
	var bad []string

	for _, s := range slices.Backward(swaps) {
		if err := s.revert(); err != nil {
			bad = append(bad, fmt.Sprintf("%s (old copy kept at %s): %v", s.dst, s.aside, err))
			s.dir = ""
		}
	}

	if len(bad) > 0 {
		return fmt.Errorf("rollback failed: %s", strings.Join(bad, "; "))
	}

	return nil
}

func dropStages(swaps []*swap) {
	for _, s := range swaps {
		if s.dir != "" {
			_ = os.RemoveAll(s.dir)
		}
	}
}

func (in *Installer) stageSwap(kind lockfile.Kind, it rowItem) (*swap, error) {
	dir, err := os.MkdirTemp(filepath.Dir(it.dst), stagePattern)
	if err != nil {
		return nil, err
	}

	s := &swap{dst: it.dst, dir: dir, aside: filepath.Join(dir, "old")}

	s.staged, err = in.stageItem(kind, it, filepath.Join(dir, "new"))
	if err == nil {
		err = verifyStaged(it, s.staged)
	}

	if err != nil {
		dropStages([]*swap{s})

		return nil, err
	}

	return s, nil
}

func verifyStaged(it rowItem, staged string) error {
	got, err := leaves(staged)
	if err != nil {
		return err
	}

	have, err := leaves(it.dst)
	if err != nil {
		return err
	}

	if len(got) == 0 && len(have) > 0 {
		return fmt.Errorf("source %s is empty; nothing was replaced", it.src)
	}

	_, err = fsys.HashPath(staged)

	return err
}

func (in *Installer) stageChanged(kind lockfile.Kind, items []rowItem) ([]*swap, error) {
	var swaps []*swap

	for _, it := range items {
		s, err := in.stageSwap(kind, it)
		if err != nil {
			dropStages(swaps)

			return nil, err
		}

		changes, err := compareTrees(it, s.staged)
		if err != nil {
			dropStages(append(swaps, s))

			return nil, err
		}

		if len(changes) == 0 {
			dropStages([]*swap{s})

			continue
		}

		swaps = append(swaps, s)
	}

	return swaps, nil
}

func (in *Installer) Refresh(e lockfile.Entry) error {
	switch e.Mode {
	case lockfile.ModeRender:
		return in.refreshRender(e)
	case lockfile.ModeCopy:
		return in.refreshCopy(e)
	case lockfile.ModeLink, lockfile.ModeBlock:
	}

	return fmt.Errorf("%s rows are not refreshed", e.Mode)
}

func (in *Installer) refreshRender(e lockfile.Entry) error {
	fresh, err := in.Expected(e)
	if err != nil {
		return err
	}

	if fi, err := os.Lstat(e.Path); err == nil && !fi.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", e.Path)
	}

	in.Mode = fresh.Mode
	if err := in.guard(gitCache{}, e.Path); err != nil {
		return err
	}

	if err := fsys.WriteFileAtomic(e.Path, fresh.Out, managedFilePerm); err != nil {
		return err
	}

	e.SHA256, e.SrcSHA256, e.RenderMode = fsys.HashBytes(fresh.Out), fsys.HashBytes(fresh.Source), fresh.Mode
	in.Lock.Record(e)
	in.sayf("refreshed      %s", e.Path)

	return nil
}

func rowHash(e lockfile.Entry) (string, error) {
	if e.Name != "" {
		return fsys.HashPath(e.Path)
	}

	return fsys.HashNames(e.Path, e.Items)
}

func overlaps(row lockfile.Entry, paths map[string]bool) bool {
	if row.Name != "" {
		return paths[filepath.Clean(row.Path)]
	}

	return slices.ContainsFunc(row.Items, func(it string) bool { return paths[filepath.Join(row.Path, it)] })
}

func (in *Installer) cleanOverlaps(e lockfile.Entry, paths map[string]bool) []lockfile.Entry {
	var out []lockfile.Entry

	for i := range in.Lock.Entries {
		row := in.Lock.Entries[i]
		if !sameRow(row, e) && overlaps(row, paths) && cleanCopy(row) {
			out = append(out, row)
		}
	}

	return out
}

func sameRow(a, b lockfile.Entry) bool {
	return a.Domain == b.Domain && a.Kind == b.Kind && a.Name == b.Name &&
		filepath.Clean(a.Path) == filepath.Clean(b.Path)
}

func cleanCopy(row lockfile.Entry) bool {
	if row.Mode != lockfile.ModeCopy || row.Name == "" && len(row.Items) == 0 {
		return false
	}

	hash, err := rowHash(row)

	return err == nil && hash == row.SHA256
}

func (in *Installer) rehash(rows ...lockfile.Entry) error {
	for i := range rows {
		row := rows[i]

		hash, err := rowHash(row)
		if err != nil {
			return fmt.Errorf("hashing %s: %w", row.Path, err)
		}

		row.SHA256 = hash
		in.Lock.Record(row)
	}

	return nil
}

func (in *Installer) refreshCopy(e lockfile.Entry) error {
	items, err := in.guardedItems(e)
	if err != nil {
		return err
	}

	swaps, err := in.stageChanged(e.Kind, items)
	if err != nil {
		return err
	}
	defer dropStages(swaps)

	paths := map[string]bool{}
	for _, s := range swaps {
		paths[filepath.Clean(s.dst)] = true
	}

	shared := in.cleanOverlaps(e, paths)

	if err := applySwaps(swaps); err != nil {
		return err
	}

	for _, s := range swaps {
		in.sayf("refreshed      %s", s.dst)
	}

	return in.rehash(append([]lockfile.Entry{e}, shared...)...)
}
