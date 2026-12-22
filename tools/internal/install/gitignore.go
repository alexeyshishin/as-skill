package install

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
)

const gitIgnoreFile = ".gitignore"

func (in *Installer) WrittenRoots(p *Plan) []string {
	known := map[string]bool{}
	for _, r := range PlatformRoots(in.ProjectRoot) {
		known[filepath.Base(r)] = true
	}

	var out []string

	for i := range p.Ops {
		root, ok := in.dstRoot(p.Ops[i].Dst)
		if ok && known[root] && !slices.Contains(out, root) {
			out = append(out, root)
		}
	}

	return out
}

func MissingIgnores(project string, roots []string) []string {
	ignored := func(r string) bool { return GitIgnored(project, r) }

	if !inWorkTree(project) {
		listed := listedIgnores(project)
		ignored = func(r string) bool { return listed[r] }
	}

	var out []string

	for _, r := range slices.Compact(slices.Sorted(slices.Values(roots))) {
		if !ignored(r) {
			out = append(out, "/"+r)
		}
	}

	return out
}

func listedIgnores(project string) map[string]bool {
	out := map[string]bool{}

	data, err := os.ReadFile(filepath.Clean(filepath.Join(project, gitIgnoreFile)))
	if err != nil {
		return out
	}

	for line := range strings.Lines(string(data)) {
		name := strings.TrimPrefix(strings.TrimSpace(line), "/")
		for _, suffix := range []string{"/**", "/*", "/"} {
			name = strings.TrimSuffix(name, suffix)
		}

		out[name] = true
	}

	return out
}

func AppendIgnores(project string, entries []string) error {
	path := filepath.Join(project, gitIgnoreFile)

	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	eol := "\n"
	if bytes.Contains(data, []byte("\r\n")) {
		eol = "\r\n"
	}

	var b strings.Builder
	if len(data) > 0 && !bytes.HasSuffix(data, []byte("\n")) {
		b.WriteString(eol)
	}

	for _, e := range entries {
		b.WriteString(e + eol)
	}

	f, err := os.OpenFile(filepath.Clean(path), os.O_APPEND|os.O_CREATE|os.O_WRONLY, managedFilePerm)
	if err != nil {
		return err
	}

	_, werr := f.WriteString(b.String())

	return errors.Join(werr, f.Close())
}

func ignoreRoot(entry string) (string, bool) {
	root, ok := strings.CutPrefix(entry, "/")
	if !ok || root == "" || strings.Contains(root, "/") {
		return "", false
	}

	return root, true
}

func gitIgnoreLines(project string) []string {
	data, err := os.ReadFile(filepath.Clean(filepath.Join(project, gitIgnoreFile)))
	if err != nil {
		return nil
	}

	var out []string

	for line := range strings.Lines(string(data)) {
		out = append(out, strings.TrimRight(line, "\r\n"))
	}

	return out
}

func rowsUnder(lock *lockfile.Lockfile, dir string) bool {
	for i := range lock.Entries {
		rel, err := filepath.Rel(dir, lock.Entries[i].Path)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}

	return false
}

func IgnoreDrops(project string, lock *lockfile.Lockfile, gone func(root string) bool) []string {
	lines := gitIgnoreLines(project)

	var out []string

	for _, e := range lock.Ignores {
		root, ok := ignoreRoot(e)
		if !ok || slices.Contains(out, e) || !slices.Contains(lines, e) {
			continue
		}

		if !rowsUnder(lock, filepath.Join(project, root)) && gone(root) {
			out = append(out, e)
		}
	}

	return out
}

func DiskGone(project string) func(string) bool {
	return func(root string) bool {
		_, err := os.Lstat(filepath.Join(project, root))

		return errors.Is(err, fs.ErrNotExist)
	}
}

func goneSet(removed []string) map[string]bool {
	gone := map[string]bool{}
	for _, p := range removed {
		gone[filepath.Clean(p)] = true
	}

	return gone
}

func PredictRemaining(lock *lockfile.Lockfile, removed, kept, targetRows []string) *lockfile.Lockfile {
	gone := goneSet(removed)
	out := &lockfile.Lockfile{Ignores: lock.Ignores}

	for i := range lock.Entries {
		e := lock.Entries[i]
		_, err := os.Lstat(e.Path)
		missingKept := errors.Is(err, fs.ErrNotExist) && !slices.Contains(targetRows, e.Path)

		if slices.Contains(kept, e.Path) || missingKept || hasSurvivor(e.Path, gone) {
			out.Entries = append(out.Entries, e)
		}
	}

	return out
}

func PredictGone(project string, lock *lockfile.Lockfile, removed []string) func(string) bool {
	gone := goneSet(removed)

	if len(lock.Entries) == 0 {
		gone[lockfile.Path(project)] = true
	}

	return func(root string) bool {
		return !hasSurvivor(filepath.Join(project, root), gone)
	}
}

func hasSurvivor(dir string, gone map[string]bool) bool {
	survivor := false

	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			survivor = !errors.Is(err, fs.ErrNotExist)

			return filepath.SkipAll
		}

		if gone[filepath.Clean(path)] {
			if d.IsDir() {
				return filepath.SkipDir
			}

			return nil
		}

		if !d.IsDir() || (path != dir && emptyDir(path)) {
			survivor = true

			return filepath.SkipAll
		}

		return nil
	})

	return survivor
}

func emptyDir(path string) bool {
	entries, err := os.ReadDir(path)

	return err == nil && len(entries) == 0
}

func DropIgnores(project string, entries []string) error {
	path := filepath.Clean(filepath.Join(project, gitIgnoreFile))

	info, err := os.Stat(path)
	if err != nil {
		return err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	lines := slices.Collect(strings.SplitAfterSeq(string(data), "\n"))
	changed := false

	for _, e := range entries {
		for i := len(lines) - 1; i >= 0; i-- {
			if strings.TrimRight(lines[i], "\r\n") == e {
				lines = slices.Delete(lines, i, i+1)
				changed = true

				break
			}
		}
	}

	if !changed {
		return nil
	}

	return fsys.WriteFileAtomic(path, []byte(strings.Join(lines, "")), info.Mode().Perm())
}
