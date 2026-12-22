package harness

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/frontmatter"
	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
)

func DomainKinds() []lockfile.Kind {
	return []lockfile.Kind{lockfile.KindRules, lockfile.KindSkills, lockfile.KindAgents, lockfile.KindHooks}
}

func dirExists(p string) bool {
	info, err := os.Stat(p)

	return err == nil && info.IsDir()
}

func fileExists(p string) bool {
	info, err := os.Stat(p)

	return err == nil && !info.IsDir()
}

type Manifest struct {
	Name         string
	Description  string
	RequiresEnv  []string
	RequiresBin  []string
	SupportHooks []string `json:",omitempty"`
	Targets      map[string]string
}

func unquote(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) < 2 || s[0] != s[len(s)-1] {
		return s
	}

	switch s[0] {
	case '"':
		if u, err := strconv.Unquote(s); err == nil {
			return u
		}
	case '\'':
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}

	return s
}

type manifestItems struct {
	items []string
	next  int
}

func manifestList(path string, lines []string, i int, key string) (manifestItems, error) {
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[i]), key+":"))

	i++
	if rest == "[]" {
		return manifestItems{next: i}, nil
	}

	if rest != "" {
		return manifestItems{next: i}, fmt.Errorf("%s: %s must be a dash list or [] — got %q", path, key, rest)
	}

	var out []string

	for i < len(lines) {
		t := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(t, "- ") {
			break
		}

		out = append(out, unquote(strings.TrimPrefix(t, "- ")))
		i++
	}

	return manifestItems{items: out, next: i}, nil
}

func ParseManifest(path string) (*Manifest, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return nil, err
	}

	m := &Manifest{Targets: map[string]string{}}
	lines := strings.Split(string(data), "\n")

	i := 0
	for i < len(lines) {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			i++

			continue
		}

		next, err := parseManifestKey(m, path, lines, i, trimmed)
		if err != nil {
			return nil, err
		}

		i = next
	}

	if m.Name == "" {
		return nil, fmt.Errorf("%s: missing top-level \"name:\"", path)
	}

	return m, nil
}

func parseManifestKey(m *Manifest, path string, lines []string, i int, trimmed string) (int, error) {
	switch {
	case strings.HasPrefix(trimmed, "name:"):
		m.Name = unquote(strings.TrimPrefix(trimmed, "name:"))

		return i + 1, nil
	case strings.HasPrefix(trimmed, "description:"):
		m.Description = unquote(strings.TrimPrefix(trimmed, "description:"))

		return i + 1, nil
	case strings.HasPrefix(trimmed, "targets:"):
		return parseTargets(m, lines, i+1), nil
	default:
		return parseManifestList(m, path, lines, i, trimmed)
	}
}

func (m *Manifest) listField(key string) *[]string {
	switch key {
	case "requires_env":
		return &m.RequiresEnv
	case "requires_bin":
		return &m.RequiresBin
	case "support_hooks":
		return &m.SupportHooks
	}

	return nil
}

func parseManifestList(m *Manifest, path string, lines []string, i int, trimmed string) (int, error) {
	key, _, hasColon := strings.Cut(trimmed, ":")

	dst := m.listField(key)
	if dst == nil || !hasColon {
		return 0, fmt.Errorf("%s: unknown top-level key %q", path, key)
	}

	list, err := manifestList(path, lines, i, key)
	if err != nil {
		return 0, err
	}

	*dst = append(*dst, list.items...)

	return list.next, nil
}

func parseTargets(m *Manifest, lines []string, i int) int {
	for i < len(lines) {
		raw := lines[i]

		t := strings.TrimSpace(raw)
		if t == "" {
			i++

			continue
		}

		if !strings.HasPrefix(raw, " ") && !strings.HasPrefix(raw, "\t") {
			break
		}

		key, val, ok := strings.Cut(t, ":")
		if ok {
			m.Targets[strings.TrimSpace(key)] = unquote(val)
		}

		i++
	}

	return i
}

type SkillFrontmatter struct {
	Name           string
	HasName        bool
	HasDescription bool
}

func ParseSkillFrontmatter(path string) (SkillFrontmatter, error) {
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return SkillFrontmatter{}, err
	}

	doc, err := frontmatter.Parse(data)
	if err != nil {
		return SkillFrontmatter{}, err
	}

	name, _ := doc.String("name")
	name = strings.TrimSpace(name)
	desc, _ := doc.String("description")

	return SkillFrontmatter{Name: name, HasName: name != "", HasDescription: strings.TrimSpace(desc) != ""}, nil
}

type Registry struct {
	Domains map[string]*Manifest
	Order   []string
}

func (r *Registry) DomainNames() []string { return r.Order }

func LoadRegistry(harnessRoot string) (*Registry, error) {
	reg := &Registry{Domains: map[string]*Manifest{}}

	domainsDir := DomainsDir(harnessRoot)

	entries, err := os.ReadDir(domainsDir)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", domainsDir, err)
	}

	for _, e := range entries {
		if !e.IsDir() {
			continue
		}

		manifestPath := filepath.Join(domainsDir, e.Name(), manifestFile)
		if !fileExists(manifestPath) {
			continue
		}

		m, err := ParseManifest(manifestPath)
		if err != nil {
			return nil, fmt.Errorf("parsing %s: %w", manifestPath, err)
		}

		reg.Domains[e.Name()] = m
		reg.Order = append(reg.Order, e.Name())
	}

	sort.Strings(reg.Order)

	if len(reg.Domains) == 0 {
		return nil, fmt.Errorf("no domains with manifest.yaml found under %s", domainsDir)
	}

	return reg, nil
}

func ResolveHarnessRoot(start string) (string, error) {
	abs, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}

	dir := abs
	for {
		if dirExists(DomainsDir(dir)) {
			return dir, nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf(
				"no as-skill checkout found at or above %q (looked for domains/) — pass --harness-root", abs)
		}

		dir = parent
	}
}

const (
	harnessModule     = "github.com/alexeyshishin/as-skill"
	harnessEntrypoint = "tools/main.go"
	manifestFile      = "manifest.yaml"
)

type Locator struct {
	Executable func() (string, error)
}

func (l Locator) executable() (string, error) {
	if l.Executable == nil {
		return os.Executable()
	}

	return l.Executable()
}

type SkillInfo struct {
	Name        string
	Description string
}

func Skills(harnessRoot, domain string) ([]SkillInfo, error) {
	dir := KindDir(harnessRoot, domain, lockfile.KindSkills)

	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}

		return nil, err
	}

	var out []SkillInfo

	for _, e := range entries {
		if !e.IsDir() {
			continue
		}

		data, err := os.ReadFile(filepath.Clean(filepath.Join(dir, e.Name(), "SKILL.md")))
		if err != nil {
			continue
		}

		info := SkillInfo{Name: e.Name()}

		if doc, err := frontmatter.Parse(data); err == nil {
			desc, _ := doc.String("description")
			info.Description = strings.TrimSpace(desc)
		}

		out = append(out, info)
	}

	return out, nil
}

func validHarnessRoot(dir string) bool {
	data, err := os.ReadFile(filepath.Clean(filepath.Join(dir, "go.mod")))
	if err != nil {
		return false
	}

	isHarness := false

	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == "module" && f[1] == harnessModule {
			isHarness = true

			break
		}
	}

	if !isHarness || !fileExists(filepath.Join(dir, filepath.FromSlash(harnessEntrypoint))) {
		return false
	}

	manifests, _ := filepath.Glob(filepath.Join(DomainDir(dir, "*"), manifestFile))

	return len(manifests) > 0
}

func walkUpHarness(start string) (string, bool) {
	for dir := start; ; {
		if validHarnessRoot(dir) {
			return dir, true
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}

		dir = parent
	}
}

func (l Locator) Locate(flag string) (string, error) {
	if flag != "" {
		root, err := ResolveHarnessRoot(flag)
		if err != nil {
			return "", err
		}

		if !validHarnessRoot(root) {
			return "", fmt.Errorf(
				"%s is not a as-skill checkout "+
					"(need go.mod module github.com/alexeyshishin/as-skill, tools/main.go, "+
					"domains/*/manifest.yaml) — pass --harness-root",
				root)
		}

		return root, nil
	}

	if cwd, err := os.Getwd(); err == nil {
		if root, ok := walkUpHarness(cwd); ok {
			return root, nil
		}
	}

	if exe, err := l.executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			if root, ok := walkUpHarness(filepath.Dir(resolved)); ok {
				return root, nil
			}
		}
	}

	return "", errors.New("no as-skill checkout found from the current directory or the as-skill binary " +
		"— pass --harness-root")
}

func (Locator) CwdRoot() (string, bool) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", false
	}

	return walkUpHarness(cwd)
}

func (l Locator) ExecutableRoot() (string, bool) {
	exe, err := l.executable()
	if err != nil {
		return "", false
	}

	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return "", false
	}

	return walkUpHarness(filepath.Dir(resolved))
}

func (r *Registry) SkillOwner(harnessRoot, name string) string {
	if !plainName(name) {
		return ""
	}

	for _, d := range r.DomainNames() {
		if fsys.DirExists(SkillDir(harnessRoot, d, name)) {
			return d
		}
	}

	return ""
}

func plainName(n string) bool {
	return n != "" && n != "." && n != ".." && !strings.ContainsAny(n, `/\`)
}

func DomainsDir(harnessRoot string) string { return filepath.Join(harnessRoot, "domains") }

func DomainDir(harnessRoot, domain string) string {
	return filepath.Join(DomainsDir(harnessRoot), domain)
}

func KindDir(harnessRoot, domain string, kind lockfile.Kind) string {
	return filepath.Join(DomainDir(harnessRoot, domain), string(kind))
}

func SkillDir(harnessRoot, domain, skill string) string {
	return filepath.Join(KindDir(harnessRoot, domain, lockfile.KindSkills), skill)
}
