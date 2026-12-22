package fsys

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const dirPerm = os.FileMode(0o755)

const execBits fs.FileMode = 0o111

func SkipTop(skipReadme bool, name string) bool {
	return skipReadme && name == "README.md"
}

func CopyTreeRoot(skipReadme bool, src, dst, root string, dryRun bool) (int, error) {
	info, err := os.Stat(src)
	if err != nil {
		return 0, err
	}

	if !info.IsDir() {
		return 0, fmt.Errorf("%s is not a directory", src)
	}

	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return 0, err
	}

	realSrc, err := filepath.EvalSymlinks(src)
	if err != nil {
		return 0, err
	}

	return copyDir(skipReadme, src, dst, "", realRoot, map[string]bool{realSrc: true}, dryRun)
}

func copyDir(
	skipReadme bool, srcDir, dstDir, relBase, realRoot string, stack map[string]bool, dryRun bool,
) (int, error) {
	if !dryRun {
		if err := os.MkdirAll(dstDir, dirPerm); err != nil {
			return 0, err
		}
	}

	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return 0, err
	}

	count := 0

	for _, e := range entries {
		rel := filepath.Join(relBase, e.Name())
		if SkipTop(skipReadme, rel) {
			continue
		}

		n, err := copyEntry(skipReadme, srcDir, dstDir, rel, e, realRoot, stack, dryRun)

		count += n
		if err != nil {
			return count, err
		}
	}

	return count, nil
}

func copyEntry(
	skipReadme bool, srcDir, dstDir, rel string, e fs.DirEntry, realRoot string, stack map[string]bool, dryRun bool,
) (int, error) {
	path := filepath.Join(srcDir, e.Name())
	target := filepath.Join(dstDir, e.Name())
	isDir := e.IsDir()

	realPath := path
	if e.Type()&fs.ModeSymlink != 0 {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return 0, fmt.Errorf("resolving symlink %s: %w", path, err)
		}

		if !Within(realRoot, resolved) {
			return 0, fmt.Errorf("symlink %s resolves to %s, outside the harness root %s", path, resolved, realRoot)
		}

		st, err := os.Stat(resolved)
		if err != nil {
			return 0, err
		}

		realPath = resolved
		isDir = st.IsDir()
	}

	if isDir {
		return copyDirEntry(skipReadme, path, realPath, target, rel, realRoot, stack, dryRun)
	}

	if dryRun {
		return 1, nil
	}

	if err := copyFile(realPath, target); err != nil {
		return 1, err
	}

	return 1, nil
}

func copyDirEntry(
	skipReadme bool, path, realPath, target, rel, realRoot string, stack map[string]bool, dryRun bool,
) (int, error) {
	resolvedDir, err := filepath.EvalSymlinks(path)
	if err != nil {
		return 0, err
	}

	if stack[resolvedDir] {
		return 0, fmt.Errorf("symlink cycle at %s -> %s", path, resolvedDir)
	}

	stack[resolvedDir] = true
	n, err := copyDir(skipReadme, realPath, target, rel, realRoot, stack, dryRun)
	delete(stack, resolvedDir)

	return n, err
}

func copyFile(src, dst string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}

	in, err := os.Open(filepath.Clean(src))
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	out, err := os.OpenFile(filepath.Clean(dst), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()

	if _, err := io.Copy(out, in); err != nil {
		return err
	}

	return out.Chmod(info.Mode().Perm())
}

func MakeShellScriptsExecutable(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}

		return err
	}

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sh") {
			continue
		}

		p := filepath.Join(dir, e.Name())

		info, err := os.Stat(p)
		if err != nil {
			return err
		}

		if err := os.Chmod(p, info.Mode().Perm()|execBits); err != nil {
			return err
		}
	}

	return nil
}

func NonExecutableScripts(srcDir string) []string {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return nil
	}

	var out []string

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sh") {
			continue
		}

		info, err := e.Info()
		if err != nil || info.Mode().Perm()&0o111 != 0 {
			continue
		}

		out = append(out, filepath.Join(srcDir, e.Name()))
	}

	return out
}
