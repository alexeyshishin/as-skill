package doctor

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
)

const (
	HealthOK         = "OK"
	HealthMissing    = "MISSING"
	HealthBroken     = "BROKEN"
	HealthSourceGone = "SOURCE-GONE"
	HealthDrifted    = "DRIFTED"
	HealthUntracked  = "UNTRACKED"
	HealthStale      = "STALE"
	DuplicateSkill   = "DUPLICATE-SKILL"
	Unverified       = "UNVERIFIED"
)

func EntryHealth(e lockfile.Entry) string {
	fi, err := os.Lstat(e.Path)
	if err != nil {
		return HealthMissing
	}

	if e.Mode == lockfile.ModeLink {
		if fi.Mode()&os.ModeSymlink == 0 {
			return HealthBroken
		}

		target, err := os.Readlink(e.Path)
		if err != nil || target != e.Source {
			return HealthBroken
		}
	}

	return HealthOK
}

func Drifted(lock *lockfile.Lockfile, e lockfile.Entry) bool {
	if EntryHealth(e) == HealthMissing {
		return false
	}

	switch e.Mode {
	case lockfile.ModeRender:
		return RenderState(e).Drifted
	case lockfile.ModeCopy:
		if e.SHA256 == "" {
			return false
		}

		match, err := CopyMatchesIn(lock, e)

		return err == nil && !match
	case lockfile.ModeLink, lockfile.ModeBlock:
	}

	return false
}

func SortedEntries(lock *lockfile.Lockfile) []lockfile.Entry {
	entries := append([]lockfile.Entry(nil), lock.Entries...)
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Domain != entries[j].Domain {
			return entries[i].Domain < entries[j].Domain
		}

		if entries[i].Kind != entries[j].Kind {
			return entries[i].Kind < entries[j].Kind
		}

		if entries[i].Name != entries[j].Name {
			return entries[i].Name < entries[j].Name
		}

		return entries[i].Path < entries[j].Path
	})

	return entries
}

func FilterEntries(entries []lockfile.Entry, plats []string) []lockfile.Entry {
	if len(plats) == 0 {
		return entries
	}

	var out []lockfile.Entry

	for i := range entries {
		e := &entries[i]
		for _, p := range e.Platforms {
			if slices.Contains(plats, p) {
				out = append(out, *e)

				break
			}
		}
	}

	return out
}

func PrintEntryTable(w io.Writer, entries []lockfile.Entry, healthOf func(lockfile.Entry) string) {
	if len(entries) == 0 {
		_, _ = fmt.Fprintln(w, "no entries tracked in "+lockfile.Dir+"/"+lockfile.File)

		return
	}

	_, _ = fmt.Fprintf(w, "%-10s %-8s %-24s %-6s %-11s %-22s %s\n",
		"DOMAIN", "KIND", "NAME", "MODE", "HEALTH", "PLATFORMS", "PATH")

	for i := range entries {
		e := &entries[i]
		_, _ = fmt.Fprintf(w, "%-10s %-8s %-24s %-6s %-11s %-22s %s\n",
			e.Domain, e.Kind, e.Name, e.Mode, healthOf(*e), strings.Join(e.Platforms, ","), e.Path)
	}
}

func LockPlatforms(lock *lockfile.Lockfile) []platform.ID {
	seen := map[string]bool{string(platform.Claude): true}

	for i := range lock.Entries {
		for _, p := range lock.Entries[i].Platforms {
			seen[p] = true
		}
	}

	var out []platform.ID

	for _, id := range platform.IDs() {
		if seen[string(id)] {
			out = append(out, id)
		}
	}

	return out
}

type RenderStatus struct {
	Stale, Drifted bool
}

func RenderState(e lockfile.Entry) RenderStatus {
	if e.Mode != lockfile.ModeRender {
		return RenderStatus{}
	}

	var st RenderStatus

	if data, err := os.ReadFile(e.Source); err == nil && e.SrcSHA256 != "" && fsys.HashBytes(data) != e.SrcSHA256 {
		st.Stale = true
	}

	if out, err := os.ReadFile(e.Path); err == nil && e.SHA256 != "" && fsys.HashBytes(out) != e.SHA256 {
		st.Drifted = true
	}

	return st
}

func platformDirs(plats []platform.ID) []string {
	seen := map[string]bool{}

	var dirs []string

	add := func(d string) {
		if d != "" && !seen[d] {
			seen[d] = true
			dirs = append(dirs, d)
		}
	}
	for _, kind := range harness.DomainKinds() {
		add(platform.ClaudeHome + "/" + string(kind))
	}

	for _, id := range plats {
		p, ok := platform.Get(id)
		if !ok || id == platform.Claude {
			continue
		}

		locs, _ := platform.SkillLocations([]platform.ID{id})
		for loc := range locs {
			add(loc)
		}

		add(p.Agents.Dir)
		add(p.Rules.Dir)
		add(p.Hooks.Dir)
		add(platform.PromptsDir)
	}

	return dirs
}

func Duplicates(projectRoot string, lock *lockfile.Lockfile) []string {
	var out []string

	for _, d := range FindDuplicates(projectRoot, lock) {
		out = append(out, fmt.Sprintf("skill %q is in %s — %s sees it twice",
			d.Skill, strings.Join(d.Dirs, " and "), d.Platform))
	}

	return out
}

func skillWhere(projectRoot string, dirs []string) map[string][]string {
	where := map[string][]string{}

	for _, d := range dirs {
		entries, err := os.ReadDir(filepath.Join(projectRoot, d))
		if err != nil {
			continue
		}

		for _, e := range entries {
			if e.IsDir() || e.Type()&os.ModeSymlink != 0 {
				where[e.Name()] = append(where[e.Name()], d)
			}
		}
	}

	return where
}

func multiLocated(where map[string][]string) []string {
	var names []string

	for n, ds := range where {
		if len(ds) > 1 {
			names = append(names, n)
		}
	}

	sort.Strings(names)

	return names
}

func UnverifiedCaps(lock *lockfile.Lockfile) []string {
	var out []string

	for _, id := range LockPlatforms(lock) {
		p, _ := platform.Get(id)
		for _, capName := range []string{"skills", "agents", "rules", "hooks"} {
			if p.Verified[capName] == "" {
				out = append(out, fmt.Sprintf("%s %s capability is unverified", id, capName))
			}
		}
	}

	return out
}

func FindUntracked(projectRoot string, lock *lockfile.Lockfile) ([]string, error) {
	opaque := map[string]bool{}

	for i := range lock.Entries {
		e := &lock.Entries[i]
		if e.Name != "" || e.Source == "" && len(e.Items) == 0 {
			opaque[filepath.Clean(e.Path)] = true
		}
	}

	var untracked []string

	for _, rel := range platformDirs(LockPlatforms(lock)) {
		found, err := untrackedIn(projectRoot, rel, lock, opaque)
		if err != nil {
			return nil, err
		}

		untracked = append(untracked, found...)
	}

	sort.Strings(untracked)

	return untracked, nil
}

func untrackedIn(projectRoot, rel string, lock *lockfile.Lockfile, opaque map[string]bool) ([]string, error) {
	dir := filepath.Join(projectRoot, rel)

	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}

		return nil, err
	}

	var out []string

	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if lock.Covers(p) || opaque[filepath.Clean(dir)] && !hasSourcedRow(lock, dir) {
			continue
		}

		out = append(out, p)
	}

	return out, nil
}

var ErrCannotVerify = errors.New("cannot verify: row has no items and its source is gone")

func CopyMatches(e lockfile.Entry) (bool, error) {
	return CopyMatchesIn(nil, e)
}

func CopyMatchesIn(lock *lockfile.Lockfile, e lockfile.Entry) (bool, error) {
	if e.Name != "" || e.Kind == "" && e.Source == "" {
		return pathMatches(e.Path, e.SHA256)
	}

	if len(e.Items) > 0 {
		return namesMatch(e.Path, e.Items, e.SHA256)
	}

	return matchRecorded(lock, e)
}

func matchRecorded(lock *lockfile.Lockfile, e lockfile.Entry) (bool, error) {
	try := func(names []string) (bool, error) {
		return namesMatch(e.Path, names, e.SHA256)
	}

	own, srcKnown := sourceTopNames(e)
	if srcKnown {
		if ok, err := try(own); err != nil || ok {
			return ok, err
		}
	}

	if lock != nil {
		if ok, err := matchLocked(lock, e, own, srcKnown, try); err != nil || ok {
			return ok, err
		}
	}

	hash, err := fsys.HashPath(e.Path)
	if err != nil {
		return false, err
	}

	if hash == e.SHA256 {
		return true, nil
	}

	if !srcKnown {
		return false, ErrCannotVerify
	}

	return false, nil
}

func sourceTopNames(e lockfile.Entry) ([]string, bool) {
	if e.Source == "" {
		return nil, false
	}

	names, err := fsys.TopNames(e.Source, e.Kind.SkipsReadme())

	return names, err == nil
}

func pathMatches(path, sha string) (bool, error) {
	hash, err := fsys.HashPath(path)
	if err != nil {
		return false, err
	}

	return hash == sha, nil
}

func namesMatch(path string, names []string, sha string) (bool, error) {
	hash, err := fsys.HashNames(path, names)
	if err != nil {
		return false, err
	}

	return hash == sha, nil
}

func matchLocked(lock *lockfile.Lockfile, e lockfile.Entry, own []string, srcKnown bool,
	try func([]string) (bool, error),
) (bool, error) {
	set, complete := lockedNames(lock, e, own, srcKnown)
	if len(set) == 0 || !complete {
		return false, nil
	}

	all := make([]string, 0, len(set))
	for n := range set {
		all = append(all, n)
	}

	sort.Strings(all)

	return try(all)
}

func lockedNames(lock *lockfile.Lockfile, e lockfile.Entry, own []string, srcKnown bool) (map[string]bool, bool) {
	set := map[string]bool{}
	for _, n := range own {
		set[n] = true
	}

	complete := srcKnown

	for i := range lock.Entries {
		o := &lock.Entries[i]
		if o.Name != "" || filepath.Clean(o.Path) != filepath.Clean(e.Path) || !o.InstalledAt.Before(e.InstalledAt) {
			continue
		}

		names := o.Items
		if len(names) == 0 && o.Source != "" {
			names, _ = fsys.TopNames(o.Source, o.Kind.SkipsReadme())
		}

		if len(names) == 0 {
			complete = false
		}

		for _, n := range names {
			set[n] = true
		}
	}

	return set, complete
}

func hasSourcedRow(lock *lockfile.Lockfile, dir string) bool {
	clean := filepath.Clean(dir)

	for i := range lock.Entries {
		e := &lock.Entries[i]
		if e.Name == "" && (e.Source != "" || len(e.Items) > 0) && filepath.Clean(e.Path) == clean {
			return true
		}
	}

	return false
}
