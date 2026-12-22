package install

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
)

const maxDiffBytes = 256 << 10

type ChangeKind string

const (
	ChangeAdd    ChangeKind = "add"
	ChangeModify ChangeKind = "modify"
	ChangeDelete ChangeKind = "delete"
)

type Change struct {
	Path     string
	Source   string
	Kind     ChangeKind
	Old, New []byte
	OldSize  int64
	NewSize  int64
	Binary   bool
	TooLarge bool
	Symlink  bool
}

type rowItem struct {
	src, dst   string
	skipReadme bool
}

func rowItems(e lockfile.Entry) ([]rowItem, error) {
	if e.Name != "" {
		return []rowItem{{e.Source, e.Path, e.Kind.SkipsReadme()}}, nil
	}

	if len(e.Items) == 0 {
		return nil, errors.New("no recorded item list; reinstall once with `as-skill add ... --copy`")
	}

	items := make([]rowItem, 0, len(e.Items))

	for _, name := range e.Items {
		if !filepath.IsLocal(name) || filepath.Base(name) != name || name == "." {
			return nil, fmt.Errorf("recorded item %q is not a plain name", name)
		}

		items = append(items, rowItem{filepath.Join(e.Source, name), filepath.Join(e.Path, name), false})
	}

	return items, nil
}

func (in *Installer) guardedItems(e lockfile.Entry) ([]rowItem, error) {
	if e.Mode != lockfile.ModeCopy {
		return nil, fmt.Errorf("%s is not a copy row", e.Path)
	}

	if err := InsideRoots(in.ProjectRoot, e.Path); err != nil {
		return nil, err
	}

	if err := in.guardSource(e.Source); err != nil {
		return nil, err
	}

	items, err := rowItems(e)
	if err != nil {
		return nil, err
	}

	for _, it := range items {
		if err := in.guardItem(it); err != nil {
			return nil, err
		}
	}

	return items, nil
}

func (in *Installer) guardItem(it rowItem) error {
	if err := InsideRoots(in.ProjectRoot, it.dst); err != nil {
		return err
	}

	if err := in.guardSource(it.src); err != nil {
		return err
	}

	if fi, err := os.Lstat(it.dst); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("tracked as a copy but %s is a symlink", it.dst)
	}

	return nil
}

func (in *Installer) stageItem(kind lockfile.Kind, it rowItem, dir string) (string, error) {
	staged := filepath.Join(dir, filepath.Base(it.dst))

	fi, err := os.Stat(it.src)
	if err != nil {
		return "", err
	}

	if mkErr := os.MkdirAll(dir, dirPerm); mkErr != nil {
		return "", mkErr
	}

	if fi.IsDir() {
		_, err = fsys.CopyTreeRoot(it.skipReadme, it.src, staged, in.HarnessRoot, false)
	} else {
		err = (&Installer{}).copyFile(it.src, staged, fi.Mode().Perm())
	}

	if err == nil && kind == lockfile.KindHooks {
		err = fsys.MakeShellScriptsExecutable(dir)
	}

	return staged, err
}

func (in *Installer) Changes(e lockfile.Entry) ([]Change, error) {
	switch e.Mode {
	case lockfile.ModeRender:
		return in.renderChanges(e)
	case lockfile.ModeCopy:
		return in.copyChanges(e)
	case lockfile.ModeLink, lockfile.ModeBlock:
	}

	return nil, fmt.Errorf("%s rows are not compared", e.Mode)
}

func (in *Installer) renderChanges(e lockfile.Entry) ([]Change, error) {
	fresh, err := in.Expected(e)
	if err != nil {
		return nil, err
	}

	c := Change{
		Path: e.Path, Source: e.Source, Kind: ChangeModify, New: fresh.Out, NewSize: int64(len(fresh.Out)),
	}

	fi, err := os.Lstat(e.Path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		c.Kind = ChangeAdd
	case err != nil:
		return nil, err
	case !fi.Mode().IsRegular():
		return nil, fmt.Errorf("%s is not a regular file", e.Path)
	default:
		if c.Old, err = os.ReadFile(filepath.Clean(e.Path)); err != nil {
			return nil, err
		}

		c.OldSize = fi.Size()
		if bytes.Equal(c.Old, c.New) {
			return nil, nil
		}
	}

	c.classify()

	return []Change{c}, nil
}

func (in *Installer) copyChanges(e lockfile.Entry) ([]Change, error) {
	items, err := in.guardedItems(e)
	if err != nil {
		return nil, err
	}

	tmp, err := os.MkdirTemp("", "as-skill-preview-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()

	var out []Change

	for i, it := range items {
		staged, err := in.stageItem(e.Kind, it, filepath.Join(tmp, strconv.Itoa(i)))
		if err != nil {
			return nil, err
		}

		found, err := compareTrees(it, staged)
		if err != nil {
			return nil, err
		}

		out = append(out, found...)
	}

	return out, nil
}

func leaves(root string) (map[string]fs.FileInfo, error) {
	out := map[string]fs.FileInfo{}

	if _, err := os.Lstat(root); errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}

		out[rel], err = d.Info()

		return err
	})

	return out, err
}

func compareTrees(it rowItem, staged string) ([]Change, error) {
	have, err := leaves(it.dst)
	if err != nil {
		return nil, err
	}

	want, err := leaves(staged)
	if err != nil {
		return nil, err
	}

	all := maps.Clone(have)
	maps.Copy(all, want)

	var out []Change

	for _, rel := range slices.Sorted(maps.Keys(all)) {
		c := Change{Path: filepath.Join(it.dst, rel), Source: filepath.Join(it.src, rel)}

		same, err := c.fill(have[rel], want[rel], filepath.Join(staged, rel))
		if err != nil {
			return nil, err
		}

		if !same {
			out = append(out, c)
		}
	}

	return out, nil
}

func (c *Change) fill(have, want fs.FileInfo, staged string) (bool, error) {
	c.Kind = ChangeModify

	switch {
	case have == nil:
		c.Kind = ChangeAdd
	case want == nil:
		c.Kind = ChangeDelete
	}

	if have != nil {
		c.OldSize, c.Symlink = have.Size(), !have.Mode().IsRegular()
	}

	if want != nil {
		c.NewSize = want.Size()
	}

	if c.Symlink {
		return false, nil
	}

	if c.OldSize > maxDiffBytes || c.NewSize > maxDiffBytes {
		c.TooLarge = true

		return c.sameHash(staged)
	}

	return c.load(staged)
}

func (c *Change) sameHash(staged string) (bool, error) {
	if c.Kind != ChangeModify {
		return false, nil
	}

	a, err := fsys.HashPath(c.Path)
	if err != nil {
		return false, err
	}

	b, err := fsys.HashPath(staged)

	return a == b, err
}

func (c *Change) load(staged string) (bool, error) {
	var err error

	if c.Kind != ChangeAdd {
		if c.Old, err = os.ReadFile(filepath.Clean(c.Path)); err != nil {
			return false, err
		}
	}

	if c.Kind != ChangeDelete {
		if c.New, err = os.ReadFile(filepath.Clean(staged)); err != nil {
			return false, err
		}
	}

	c.classify()

	return c.Kind == ChangeModify && bytes.Equal(c.Old, c.New), nil
}

func (c *Change) classify() {
	if len(c.Old) > maxDiffBytes || len(c.New) > maxDiffBytes {
		c.TooLarge = true

		return
	}

	for _, data := range [][]byte{c.Old, c.New} {
		if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			c.Binary = true
		}
	}
}
