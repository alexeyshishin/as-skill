package install

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
