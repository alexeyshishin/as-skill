package harness

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
)

type Preset struct {
	Name        string
	Description string
	Domains     []string
	Platforms   []string
	Mode        lockfile.Mode
	Hooks       []string
	HasHooks    bool
}

var presetNameRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

const (
	maxPresetNameLen = 64
	reservedPreset   = "manual"
)

func PresetsDir(harnessRoot string) string { return filepath.Join(harnessRoot, "presets") }

func PresetPath(harnessRoot, name string) string {
	return filepath.Join(PresetsDir(harnessRoot), name, manifestFile)
}

func validatePresetName(name string) error {
	switch {
	case !presetNameRe.MatchString(name) || len(name) > maxPresetNameLen:
		return fmt.Errorf("preset name %q must be lowercase letters, digits and single hyphens, up to %d characters",
			name, maxPresetNameLen)
	case name == reservedPreset:
		return fmt.Errorf("preset name %q is reserved", name)
	}

	return nil
}

func LoadPresets(harnessRoot string, reg *Registry) ([]Preset, error) {
	entries, err := os.ReadDir(PresetsDir(harnessRoot))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var out []Preset

	for _, e := range entries {
		path := PresetPath(harnessRoot, e.Name())
		if !e.IsDir() || !fileExists(path) {
			continue
		}

		p, err := LoadPreset(harnessRoot, reg, e.Name())
		if err != nil {
			return nil, err
		}

		out = append(out, p)
	}

	return out, nil
}

func LoadPreset(harnessRoot string, reg *Registry, name string) (Preset, error) {
	path := PresetPath(harnessRoot, name)

	p, err := parsePreset(path)
	if err == nil {
		err = p.validate(name, reg)
	}

	if err != nil {
		return Preset{}, fmt.Errorf("preset %s: %w", path, err)
	}

	return p, nil
}

func parsePreset(path string) (Preset, error) {
	var p Preset

	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return p, err
	}

	lines := strings.Split(string(data), "\n")

	for i := 0; i < len(lines); {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			i++

			continue
		}

		if i, err = p.parseKey(path, lines, i); err != nil {
			return p, err
		}
	}

	return p, nil
}

func (p *Preset) parseKey(path string, lines []string, i int) (int, error) {
	key, val, _ := strings.Cut(strings.TrimSpace(lines[i]), ":")
	val = strings.TrimSpace(val)

	switch key {
	case "name":
		p.Name = val
	case "description":
		p.Description = val
	case "mode":
		p.Mode = lockfile.Mode(val)
		if val == "symlink" {
			p.Mode = lockfile.ModeLink
		}
	case "domains", "platforms", "hooks":
		list, err := manifestList(path, lines, i, key)
		if err != nil {
			return 0, err
		}

		p.setList(key, list.items)

		return list.next, nil
	default:
		return 0, fmt.Errorf("unknown top-level key %q", key)
	}

	return i + 1, nil
}

func (p *Preset) setList(key string, items []string) {
	switch key {
	case "domains":
		p.Domains = items
	case "platforms":
		p.Platforms = items
	case "hooks":
		p.Hooks, p.HasHooks = items, true
	}
}

func (p *Preset) validate(dir string, reg *Registry) error {
	if err := validatePresetName(dir); err != nil {
		return err
	}

	if p.Name != dir {
		return fmt.Errorf("name %q does not match directory name %q", p.Name, dir)
	}

	if len(p.Domains) == 0 {
		return errors.New("domains must list at least one domain")
	}

	for _, d := range p.Domains {
		if _, ok := reg.Domains[d]; !ok {
			return fmt.Errorf("unknown domain %q", d)
		}
	}

	return p.validateTargets()
}

func (p *Preset) validateTargets() error {
	if len(p.Platforms) > 0 {
		if _, err := platform.ParsePlatforms(p.Platforms); err != nil {
			return err
		}
	}

	if p.Mode != "" && p.Mode != lockfile.ModeLink && p.Mode != lockfile.ModeCopy {
		return fmt.Errorf("mode must be symlink or copy, got %q", p.Mode)
	}

	return nil
}
