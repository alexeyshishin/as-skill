package lockfile

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
)

const dirPerm = os.FileMode(0o755)

type Mode string

const (
	ModeLink   Mode = "link"
	ModeCopy   Mode = "copy"
	ModeRender Mode = "render"
	ModeBlock  Mode = "block"
)

type Kind string

const (
	KindRules        Kind = "rules"
	KindSkills       Kind = "skills"
	KindSkill        Kind = "skill"
	KindAgents       Kind = "agents"
	KindHooks        Kind = "hooks"
	KindPrompts      Kind = "prompts"
	KindInstructions Kind = "instructions"
)

func (k Kind) SkipsReadme() bool { return k == KindHooks }

const DefaultPlatform = "claude"

const lockPerm os.FileMode = 0o644

type Entry struct {
	Domain      string    `json:"domain"`
	Kind        Kind      `json:"kind"`
	Name        string    `json:"name"`
	Mode        Mode      `json:"mode"`
	Path        string    `json:"path"`
	Source      string    `json:"source"`
	SHA256      string    `json:"sha256,omitempty"`
	Platforms   []string  `json:"platforms,omitempty"`
	SrcSHA256   string    `json:"src_sha256,omitempty"`
	Items       []string  `json:"items,omitempty"`
	RenderMode  Mode      `json:"render_mode,omitempty"`
	InstalledAt time.Time `json:"installed_at"`
}

type Lockfile struct {
	Entries []Entry  `json:"entries"`
	Ignores []string `json:"ignores,omitempty"`
}

const (
	Dir  = ".as-skill"
	File = "lock.json"
)

func Path(projectRoot string) string {
	return filepath.Join(projectRoot, Dir, File)
}

func legacyPath(projectRoot string) string {
	return filepath.Join(projectRoot, ".claude", "skills-lock.json")
}

func Load(projectRoot string) (*Lockfile, error) {
	p := Path(projectRoot)

	data, err := os.ReadFile(filepath.Clean(p))
	if os.IsNotExist(err) {
		p = legacyPath(projectRoot)
		data, err = os.ReadFile(filepath.Clean(p))
	}

	if err != nil {
		if os.IsNotExist(err) {
			return &Lockfile{}, nil
		}

		return nil, err
	}

	lf := &Lockfile{}
	if err := json.Unmarshal(data, lf); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", p, err)
	}

	migrateCoreSkillKind(lf)
	migrateDefaultPlatform(lf)

	return lf, nil
}

func migrateDefaultPlatform(lf *Lockfile) {
	for i := range lf.Entries {
		if len(lf.Entries[i].Platforms) == 0 {
			lf.Entries[i].Platforms = []string{DefaultPlatform}
		}
	}
}

func claudeOnly(p []string) bool {
	return len(p) == 1 && p[0] == DefaultPlatform
}

func migrateCoreSkillKind(lf *Lockfile) {
	for i := range lf.Entries {
		if e := &lf.Entries[i]; e.Domain == "core" && e.Kind == KindSkill {
			lf.Entries[i].Kind = KindSkills
		}
	}
}

func (e Entry) clone() Entry {
	e.Platforms = slices.Clone(e.Platforms)
	e.Items = slices.Clone(e.Items)

	return e
}

func (lf *Lockfile) Clone() *Lockfile {
	out := &Lockfile{Entries: make([]Entry, len(lf.Entries)), Ignores: slices.Clone(lf.Ignores)}
	for i := range lf.Entries {
		out.Entries[i] = lf.Entries[i].clone()
	}

	return out
}

func (lf *Lockfile) RecordIgnores(entries []string) {
	for _, e := range entries {
		if !slices.Contains(lf.Ignores, e) {
			lf.Ignores = append(lf.Ignores, e)
		}
	}
}

func (lf *Lockfile) ForgetIgnores(entries []string) {
	lf.Ignores = slices.DeleteFunc(lf.Ignores, func(e string) bool { return slices.Contains(entries, e) })
}

func (lf *Lockfile) Owns(target string) (Entry, bool) {
	clean := filepath.Clean(target)
	for i := range lf.Entries {
		if e := &lf.Entries[i]; filepath.Clean(e.Path) == clean {
			return *e, true
		}
	}

	return Entry{}, false
}

func (lf *Lockfile) Covering(dst string) (Entry, bool) {
	if e, ok := lf.Owns(dst); ok {
		return e, true
	}

	clean := filepath.Clean(dst)
	dir := filepath.Dir(clean)
	base := filepath.Base(clean)

	for i := range lf.Entries {
		e := &lf.Entries[i]
		if e.Name != "" || filepath.Clean(e.Path) != dir {
			continue
		}

		if coveredBy(e, base) {
			return *e, true
		}
	}

	return Entry{}, false
}

func coveredBy(e *Entry, base string) bool {
	if len(e.Items) > 0 {
		return slices.Contains(e.Items, base)
	}

	if e.Source == "" {
		return false
	}

	_, err := os.Lstat(filepath.Join(e.Source, base))

	return err == nil
}

func (e Entry) CoveredPaths() []string {
	if e.Name != "" {
		return []string{e.Path}
	}

	if len(e.Items) > 0 {
		out := make([]string, 0, len(e.Items))
		for _, n := range e.Items {
			out = append(out, filepath.Join(e.Path, n))
		}

		return out
	}

	if e.Source == "" {
		return nil
	}

	ents, err := os.ReadDir(e.Source)
	if err != nil {
		return nil
	}

	var out []string
	for _, d := range ents {
		out = append(out, filepath.Join(e.Path, d.Name()))
	}

	return out
}

func (lf *Lockfile) Covers(dst string) bool {
	_, ok := lf.Covering(dst)

	return ok
}

func (lf *Lockfile) RemoveAllAt(path string) {
	clean := filepath.Clean(path)

	out := lf.Entries[:0:0]
	for i := range lf.Entries {
		e := &lf.Entries[i]
		if filepath.Clean(e.Path) == clean {
			continue
		}

		out = append(out, *e)
	}

	lf.Entries = out
}

func (lf *Lockfile) Find(domain string, kind Kind, name string) (Entry, bool) {
	for i := range lf.Entries {
		if e := &lf.Entries[i]; e.Domain == domain && e.Kind == kind && e.Name == name {
			return *e, true
		}
	}

	return Entry{}, false
}

func (lf *Lockfile) FindAt(domain string, kind Kind, name, path string) (Entry, bool) {
	clean := filepath.Clean(path)
	for i := range lf.Entries {
		if e := &lf.Entries[i]; e.Domain == domain && e.Kind == kind && e.Name == name && filepath.Clean(e.Path) == clean {
			return *e, true
		}
	}

	return Entry{}, false
}

func (lf *Lockfile) Record(entry Entry) {
	if len(entry.Platforms) == 0 {
		entry.Platforms = []string{DefaultPlatform}
	}

	clean := filepath.Clean(entry.Path)
	for i := range lf.Entries {
		if e := &lf.Entries[i]; e.Domain == entry.Domain && e.Kind == entry.Kind && e.Name == entry.Name &&
			filepath.Clean(e.Path) == clean {
			lf.Entries[i] = entry

			return
		}
	}

	lf.Entries = append(lf.Entries, entry)
}

func (lf *Lockfile) Remove(domain string, kind Kind, name string) {
	out := lf.Entries[:0:0]
	for i := range lf.Entries {
		e := &lf.Entries[i]
		if e.Domain == domain && e.Kind == kind && e.Name == name {
			continue
		}

		out = append(out, *e)
	}

	lf.Entries = out
}

func (lf *Lockfile) RemoveAt(domain string, kind Kind, name, path string) {
	clean := filepath.Clean(path)

	out := lf.Entries[:0:0]
	for i := range lf.Entries {
		e := &lf.Entries[i]
		if e.Domain == domain && e.Kind == kind && e.Name == name && filepath.Clean(e.Path) == clean {
			continue
		}

		out = append(out, *e)
	}

	lf.Entries = out
}

func (lf *Lockfile) Save(projectRoot string) error {
	if len(lf.Entries) == 0 {
		if err := removeWithDir(Path(projectRoot)); err != nil {
			return err
		}

		return removeWithDir(legacyPath(projectRoot))
	}

	if err := os.MkdirAll(filepath.Join(projectRoot, Dir), dirPerm); err != nil {
		return err
	}

	out := &Lockfile{Entries: make([]Entry, len(lf.Entries)), Ignores: lf.Ignores}
	copy(out.Entries, lf.Entries)

	for i := range out.Entries {
		if claudeOnly(out.Entries[i].Platforms) {
			out.Entries[i].Platforms = nil
		}
	}

	data, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}

	data = append(data, '\n')
	if err := fsys.WriteFileAtomic(Path(projectRoot), data, lockPerm); err != nil {
		return err
	}

	return removeWithDir(legacyPath(projectRoot))
}

func removeWithDir(p string) error {
	if err := os.Remove(p); err != nil {
		if os.IsNotExist(err) {
			return nil
		}

		return err
	}

	if fi, err := os.Lstat(filepath.Dir(p)); err == nil && fi.IsDir() {
		_ = os.Remove(filepath.Dir(p))
	}

	return nil
}
