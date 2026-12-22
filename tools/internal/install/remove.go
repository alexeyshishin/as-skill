package install

import (
	"errors"
	"fmt"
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

type RemoveTarget struct {
	Name   string
	Domain bool
	Hook   string
	Rows   []lockfile.Entry
	Cover  []lockfile.Entry
}

type PartOfDomainError struct {
	Skill  string
	Domain string
	Mode   lockfile.Mode
}

func (e *PartOfDomainError) Error() string {
	return fmt.Sprintf("skill %q installed as part of domain %s (%s); remove the domain", e.Skill, e.Domain, e.Mode)
}

type removeUnit struct {
	target  RemoveTarget
	harness bool
}

type removeState struct {
	in      *Installer
	reg     *harness.Registry
	want    map[string]bool
	refused []string
	legacy  []string
}

func SkillLocPaths(projectRoot, name string) []string {
	locs, _ := platform.SkillLocations(platform.IDs())

	var out []string
	for l := range locs {
		out = append(out, filepath.Join(projectRoot, l, name))
	}

	sort.Strings(out)

	return out
}

func coverRows(lock *lockfile.Lockfile, projectRoot, name string) []lockfile.Entry {
	var out []lockfile.Entry

	for _, p := range SkillLocPaths(projectRoot, name) {
		if e, ok := lock.Covering(p); ok && e.Name == "" {
			out = append(out, e)
		}
	}

	return out
}

func ResolveRemoveTargets(lock *lockfile.Lockfile, projectRoot string, names []string) ([]RemoveTarget, error) {
	var out []RemoveTarget

	seen := map[string]bool{}
	for _, n := range names {
		if seen[n] {
			continue
		}

		seen[n] = true

		target, err := resolveRemoveTarget(lock, projectRoot, n)
		if err != nil {
			return nil, err
		}

		out = append(out, target)
	}

	return out, nil
}

func resolveRemoveTarget(lock *lockfile.Lockfile, projectRoot, n string) (RemoveTarget, error) {
	if rows := domainRows(lock, n); len(rows) > 0 {
		return RemoveTarget{Name: n, Domain: true, Rows: rows}, nil
	}

	if rows := namedSkillRows(lock, n); len(rows) > 0 {
		return RemoveTarget{Name: n, Rows: rows, Cover: coverRows(lock, projectRoot, n)}, nil
	}

	if cov := coverRows(lock, projectRoot, n); len(cov) > 0 {
		return RemoveTarget{}, &PartOfDomainError{Skill: n, Domain: cov[0].Domain, Mode: cov[0].Mode}
	}

	return RemoveTarget{}, fmt.Errorf("%q is not installed in this project (see `as-skill doctor`)", n)
}

func ResolveHookTarget(lock *lockfile.Lockfile, domain, file string) (RemoveTarget, error) {
	var rows []lockfile.Entry

	for i := range lock.Entries {
		if e := &lock.Entries[i]; e.Domain == domain && e.Kind == lockfile.KindHooks && e.Name == file {
			rows = append(rows, *e)
		}
	}

	if len(rows) == 0 {
		return RemoveTarget{}, fmt.Errorf("hook %s/%s is not installed as its own entry (see `as-skill doctor`)",
			domain, file)
	}

	return RemoveTarget{Name: file, Hook: domain, Rows: rows}, nil
}

func domainRows(lock *lockfile.Lockfile, n string) []lockfile.Entry {
	var out []lockfile.Entry

	for i := range lock.Entries {
		if e := &lock.Entries[i]; e.Domain == n && e.Domain != harnessDomain {
			out = append(out, *e)
		}
	}

	return out
}

func namedSkillRows(lock *lockfile.Lockfile, n string) []lockfile.Entry {
	var out []lockfile.Entry

	for i := range lock.Entries {
		if e := &lock.Entries[i]; e.Name == n && e.Domain != harnessDomain && isSkillKind(e.Kind) {
			out = append(out, *e)
		}
	}

	return out
}

func isSkillKind(kind lockfile.Kind) bool {
	return kind == lockfile.KindSkill || kind == lockfile.KindSkills
}

func skillMatches(e *lockfile.Entry, skill string) bool {
	return skill == "" || (e.Name == skill && isSkillKind(e.Kind))
}

func managedKinds() []lockfile.Kind {
	return []lockfile.Kind{
		lockfile.KindRules, lockfile.KindSkills, lockfile.KindSkill,
		lockfile.KindAgents, lockfile.KindHooks, lockfile.KindPrompts,
	}
}

func checkPartOfDomain(t RemoveTarget, plats []platform.ID) error {
	if t.Domain {
		return nil
	}

	for i := range t.Cover {
		c := &t.Cover[i]
		if sharesPlatform(c.Platforms, plats) && !ownsRow(t, c.Path) {
			return &PartOfDomainError{Skill: t.Name, Domain: c.Domain, Mode: c.Mode}
		}
	}

	return nil
}

func sharesPlatform(recorded []string, plats []platform.ID) bool {
	for _, id := range plats {
		if slices.Contains(recorded, string(id)) {
			return true
		}
	}

	return false
}

func ownsRow(t RemoveTarget, coverPath string) bool {
	want := filepath.Join(filepath.Clean(coverPath), t.Name)

	for i := range t.Rows {
		if filepath.Clean(t.Rows[i].Path) == want {
			return true
		}
	}

	return false
}

func (in *Installer) newRemovePlan(reg *harness.Registry) *Plan {
	st := &removeState{in: in, reg: reg, want: map[string]bool{}}
	for _, p := range in.plats() {
		st.want[string(p)] = true
	}

	return &Plan{rm: st}
}

func (in *Installer) RemovePlan(reg *harness.Registry, targets []RemoveTarget) (*Plan, error) {
	for _, t := range targets {
		if err := checkPartOfDomain(t, in.plats()); err != nil {
			return nil, err
		}
	}

	p := in.newRemovePlan(reg)

	for _, t := range targets {
		u := &removeUnit{target: t}
		if reg != nil && t.Hook == "" {
			if t.Domain {
				_, u.harness = reg.Domains[t.Name]
			} else {
				u.harness = reg.SkillOwner(in.HarnessRoot, t.Name) != ""
			}
		}

		p.Ops = append(p.Ops, Op{Type: OpRemove, Name: t.Name, rm: u})
	}

	return p, nil
}

func (p *Plan) Validate() error {
	if p.rm == nil {
		return nil
	}

	return p.rm.validate(p)
}

func (p *Plan) Problems() error {
	if p.rm == nil {
		return nil
	}

	return p.rm.problems()
}

func (st *removeState) validate(p *Plan) error {
	for i := range p.Ops {
		if err := st.preflight(p.Ops[i].rm.target.Rows); err != nil {
			return err
		}
	}

	for i := range p.Ops {
		op := &p.Ops[i]
		if !op.rm.harness {
			continue
		}

		if err := st.validateHarness(op.rm.target); err != nil {
			return err
		}
	}

	return nil
}

func (st *removeState) validateHarness(t RemoveTarget) error {
	in := st.in

	domain, skill := t.Name, ""
	if !t.Domain {
		domain, skill = st.reg.SkillOwner(in.HarnessRoot, t.Name), t.Name
	}

	return in.preflightUninstall(st.reg, domain, skill)
}

func (st *removeState) rowHit(e *lockfile.Entry) bool {
	if len(e.Platforms) == 0 {
		return true
	}

	for _, p := range e.Platforms {
		if st.want[p] {
			return true
		}
	}

	return false
}

func (st *removeState) preflight(rows []lockfile.Entry) error {
	var bad []string

	for i := range rows {
		bad = append(bad, st.outsidePaths(&rows[i])...)
	}

	if len(bad) > 0 {
		return fmt.Errorf("remove refused, nothing changed: lockfile rows point outside the project's platform dirs: %s",
			strings.Join(bad, ", "))
	}

	return nil
}

func (st *removeState) outsidePaths(e *lockfile.Entry) []string {
	if !st.rowHit(e) || e.Mode == lockfile.ModeBlock {
		return nil
	}

	var bad []string

	paths, _ := st.in.rowPaths(e)
	for _, p := range paths {
		if InsideRoots(st.in.ProjectRoot, p) != nil {
			bad = append(bad, p)
		}
	}

	return bad
}

func (st *removeState) problems() error {
	if len(st.refused) == 0 && len(st.legacy) == 0 {
		return nil
	}

	var msg []string
	if len(st.refused) > 0 {
		msg = append(msg, fmt.Sprintf("refused %d path(s) outside the project's platform dirs (rows kept): %s",
			len(st.refused), strings.Join(st.refused, ", ")))
	}

	if len(st.legacy) > 0 {
		msg = append(msg, fmt.Sprintf("%d legacy copy row(s) have no recorded item list and their source checkout is gone, "+
			"so nothing was removed for them (rows kept): %s; reinstall once with the current binary "+
			"(as-skill add ... --copy) and remove again, or delete the files manually",
			len(st.legacy), strings.Join(st.legacy, ", ")))
	}

	return fmt.Errorf("remove incomplete: %s", strings.Join(msg, "; "))
}

func (in *Installer) applyRemove(p *Plan) error {
	defer in.pruneEmptyDirs()

	st := p.rm
	for i := range p.Ops {
		u := p.Ops[i].rm
		if u.harness {
			if err := in.removeViaHarness(st.reg, u.target); err != nil {
				return err
			}
		}

		in.sweep(st, u.target.Rows, u.harness)
	}

	return nil
}

func (in *Installer) removeViaHarness(reg *harness.Registry, t RemoveTarget) error {
	if t.Domain {
		return in.removeDomain(reg, t.Name)
	}

	err := in.removeSkill(reg, t.Name)

	var pe *PartOfDomainError
	if errors.As(err, &pe) {
		return fmt.Errorf("%s", pe.Error())
	}

	return err
}

func (in *Installer) pruneEmptyDirs() {
	roots := PlatformRoots(in.ProjectRoot)

	for _, p := range in.removed {
		pruneUp(roots, filepath.Dir(p))
	}

	in.removed = nil
}

func pruneUp(roots []string, dir string) {
	for ; underAny(roots, dir); dir = filepath.Dir(dir) {
		fi, err := os.Lstat(dir)
		if err != nil || !fi.IsDir() || os.Remove(dir) != nil {
			return
		}
	}
}

func underAny(roots []string, dir string) bool {
	for _, r := range roots {
		if dir == r || fsys.StrictlyInside(r, dir) {
			return true
		}
	}

	return false
}

func (in *Installer) removeDomain(reg *harness.Registry, name string) error {
	if in.hasClaude() {
		if err := in.uninstallClaudeDomain(reg.Domains[name], name); err != nil {
			return err
		}
	}

	in.uninstallNonClaude(name, "")

	return nil
}

func (in *Installer) uninstallClaudeDomain(m *harness.Manifest, name string) error {
	for _, kind := range harness.DomainKinds() {
		if err := in.uninstallClaudeKind(m, name, kind); err != nil {
			return fmt.Errorf("domain %q: %w", name, err)
		}
	}

	return nil
}

func (in *Installer) uninstallClaudeKind(m *harness.Manifest, name string, kind lockfile.Kind) error {
	srcDir := harness.KindDir(in.HarnessRoot, name, kind)
	if !fsys.DirExists(srcDir) {
		return nil
	}

	destPath, err := in.resolveTarget(m, kind)
	if err != nil {
		return err
	}

	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return err
	}

	goneHooks := in.uninstallClaudeEntries(name, kind, destPath, entries)

	if kind == lockfile.KindHooks {
		in.unregisterHooks(goneHooks)
	}

	if parent, tracked := in.Lock.Find(name, kind, ""); tracked && len(minusPlats(parent.Platforms, in.plats())) == 0 {
		in.Lock.Remove(name, kind, "")
	}

	return nil
}

func (in *Installer) uninstallClaudeEntries(
	name string, kind lockfile.Kind, destPath string, entries []os.DirEntry,
) []string {
	var goneHooks []string

	for _, e := range entries {
		itemName := e.Name()
		if fsys.SkipTop(kind.SkipsReadme(), itemName) {
			continue
		}

		gone := in.uninstallOne(name, kind, filepath.Join(destPath, itemName))
		if gone && kind == lockfile.KindHooks {
			goneHooks = append(goneHooks, itemName)
		}
	}

	return goneHooks
}

func (in *Installer) removeSkill(reg *harness.Registry, name string) error {
	owner := reg.SkillOwner(in.HarnessRoot, name)

	if in.hasClaude() {
		if err := in.removeClaudeSkill(reg.Domains[owner], owner, name); err != nil {
			return err
		}
	}

	in.uninstallNonClaude(owner, name)

	return nil
}

func (in *Installer) removeClaudeSkill(m *harness.Manifest, owner, name string) error {
	destBase, err := in.resolveTarget(m, lockfile.KindSkills)
	if err != nil {
		return fmt.Errorf("skill %q: %w", name, err)
	}

	dst := filepath.Join(destBase, name)
	if err := in.refuseDomainMember(name, dst); err != nil {
		return err
	}

	in.uninstallOne(owner, lockfile.KindSkill, dst)

	return nil
}

func (in *Installer) refuseDomainMember(name, dst string) error {
	if _, owned := in.Lock.Owns(dst); owned {
		return nil
	}

	parent, ok := in.Lock.Covering(dst)
	if !ok || parent.Name != "" || missingPath(dst) {
		return nil
	}

	return &PartOfDomainError{Skill: name, Domain: parent.Domain, Mode: parent.Mode}
}

func missingPath(p string) bool {
	_, err := os.Lstat(p)

	return err != nil
}

func (in *Installer) warnf(format string, args ...any) {
	_, _ = fmt.Fprintf(in.Stderr(), "as-skill: warning: "+format+"\n", args...)
}

func (in *Installer) sayf(format string, args ...any) {
	_, _ = fmt.Fprintf(in.Stdout(), format+"\n", args...)
}

func (in *Installer) refuse(err error) {
	_, _ = fmt.Fprintf(in.Stderr(), "as-skill: error: refusing %v\n", err)
}

func (in *Installer) entryFor(domain string, kind lockfile.Kind, dst string) (lockfile.Entry, bool) {
	if entry, tracked := in.Lock.Covering(dst); tracked {
		return entry, true
	}

	if parent, ok := in.Lock.Find(domain, kind, ""); ok && len(parent.Items) == 0 {
		return parent, true
	}

	return lockfile.Entry{}, false
}

func (in *Installer) keepShared(path string, remaining []string, record func()) {
	users := strings.Join(remaining, ",")
	if in.DryRun {
		in.sayf("would keep     %s — still used by %s", path, users)
		in.note(Removal{Kind: KeepsRow, Path: path, Detail: users})

		return
	}

	record()
	in.sayf("kept           %s — still used by %s", path, users)
}

func (in *Installer) linkMismatch(path string, mode lockfile.Mode, isLink bool, copyLabel string) bool {
	switch {
	case mode == lockfile.ModeLink && !isLink:
		in.warnf("skipping %s — tracked as a link but not a symlink on disk", path)
	case (mode == lockfile.ModeCopy || mode == lockfile.ModeRender) && isLink:
		in.warnf("skipping %s — tracked as %s but is a symlink on disk", path, copyLabel)
	default:
		return false
	}

	return true
}

func (in *Installer) removeTracked(path string, recursive bool) bool {
	remove := os.Remove
	if recursive {
		remove = os.RemoveAll
	}

	if err := remove(path); err != nil {
		in.warnf("failed removing %s: %v", path, err)

		return false
	}

	in.removed = append(in.removed, path)

	return true
}

func (in *Installer) uninstallOne(domain string, kind lockfile.Kind, dst string) bool {
	entry, tracked := in.entryFor(domain, kind, dst)
	if !tracked {
		if _, err := os.Lstat(dst); !os.IsNotExist(err) {
			in.warnf("skipping %s — not tracked by as-skill", dst)
		}

		return false
	}

	fi, err := os.Lstat(dst)
	if err != nil {
		in.warnf("skipping %s — tracked but nothing on disk", dst)

		return os.IsNotExist(err)
	}

	remaining := minusPlats(entry.Platforms, in.plats())
	if len(entry.Platforms) > 0 && len(remaining) == len(entry.Platforms) {
		return false
	}

	if len(remaining) > 0 {
		in.keepShared(dst, remaining, func() { in.setEntryPlatforms(&entry, remaining) })

		return false
	}

	return in.removeOwned(&entry, dst, fi.Mode()&os.ModeSymlink != 0)
}

func (in *Installer) removeOwned(entry *lockfile.Entry, dst string, isLink bool) bool {
	if entry.Mode != lockfile.ModeLink && entry.Mode != lockfile.ModeCopy {
		in.warnf("skipping %s — unrecognized tracked mode %q", dst, entry.Mode)

		return false
	}

	if in.linkMismatch(dst, entry.Mode, isLink, "a copy") {
		return false
	}

	if in.DryRun {
		in.wouldRemove(dst, entry.Mode)

		return true
	}

	if !in.removeTracked(dst, entry.Mode != lockfile.ModeLink) {
		return false
	}

	in.Lock.RemoveAllAt(dst)
	in.sayf("uninstalled    %s", dst)

	return true
}

func (in *Installer) uninstallNonClaude(domain, skill string) {
	gone := map[platform.ID][]string{}

	snapshot := append([]lockfile.Entry(nil), in.Lock.Entries...)
	for i := range snapshot {
		e := &snapshot[i]
		if !in.releasable(e, domain, skill) || !in.releaseEntry(e) {
			continue
		}

		for _, id := range in.plats() {
			gone[id] = append(gone[id], e.Name)
		}
	}

	for id, names := range gone {
		if id != platform.Claude {
			in.unregisterHooksFor(id, names)
		}
	}

	if err := in.syncAgentsMD(); err != nil {
		in.warnf("updating %s: %v", agentsMD, err)
	}
}

func (in *Installer) releasable(e *lockfile.Entry, domain, skill string) bool {
	if e.Domain != domain || !slices.Contains(managedKinds(), e.Kind) || !skillMatches(e, skill) {
		return false
	}

	return !in.hasClaude() || !fsys.Within(filepath.Join(in.ProjectRoot, platform.ClaudeHome), e.Path)
}

func (in *Installer) releaseEntry(e *lockfile.Entry) bool {
	remaining := minusPlats(e.Platforms, in.plats())
	if len(remaining) == len(e.Platforms) {
		return false
	}

	if len(remaining) > 0 {
		in.keepShared(e.Path, remaining, func() { in.setEntryPlatforms(e, remaining) })

		return false
	}

	if e.Name != "" {
		return in.removeEntry(e) && e.Kind == lockfile.KindHooks
	}

	if !in.DryRun {
		in.Lock.RemoveAt(e.Domain, e.Kind, e.Name, e.Path)
	}

	return false
}

func (in *Installer) removeEntry(e *lockfile.Entry) bool {
	fi, err := os.Lstat(e.Path)
	if err != nil {
		in.warnf("skipping %s — tracked but nothing on disk", e.Path)

		return false
	}

	if e.Mode != lockfile.ModeLink && e.Mode != lockfile.ModeCopy && e.Mode != lockfile.ModeRender {
		in.warnf("skipping %s — unrecognized tracked mode %q", e.Path, e.Mode)

		return false
	}

	if in.linkMismatch(e.Path, e.Mode, fi.Mode()&os.ModeSymlink != 0, string(e.Mode)) {
		return false
	}

	if err := InsideRoots(in.ProjectRoot, e.Path); err != nil {
		in.refuse(err)

		return false
	}

	if in.DryRun {
		in.wouldRemove(e.Path, e.Mode)

		return true
	}

	if !in.removeTracked(e.Path, e.Mode == lockfile.ModeCopy) {
		return false
	}

	in.Lock.RemoveAt(e.Domain, e.Kind, e.Name, e.Path)
	in.sayf("uninstalled    %s", e.Path)

	return true
}

func (in *Installer) sweep(st *removeState, rows []lockfile.Entry, afterHarness bool) {
	for i := range rows {
		row := &rows[i]

		e, ok := in.Lock.FindAt(row.Domain, row.Kind, row.Name, row.Path)
		if !ok {
			continue
		}

		if afterHarness && in.DryRun && (e.Source == "" || e.Mode == lockfile.ModeCopy || fsys.PathExists(e.Source)) {
			continue
		}

		in.removeRow(st, &e)
	}
}

type rowRemoval struct {
	goneHooks []string
	dirty     bool
}

func (in *Installer) removeRow(st *removeState, e *lockfile.Entry) {
	if !st.rowHit(e) {
		return
	}

	if e.Mode == lockfile.ModeBlock {
		in.warnf("skipping %s — managed block needs the harness checkout", e.Path)

		return
	}

	if remaining := st.unwanted(e.Platforms); len(remaining) > 0 {
		in.keepShared(e.Path, remaining, func() {
			e.Platforms = remaining
			in.Lock.Record(*e)
		})

		return
	}

	paths, ok := in.rowPaths(e)
	if !ok {
		in.warnf("skipping %s — legacy copy row has no item list and its source is gone", e.Path)
		st.legacy = append(st.legacy, e.Path)

		return
	}

	var res rowRemoval
	for _, p := range paths {
		in.removeRowPath(st, e, p, &res)
	}

	in.finishRow(st, e, res)
}

func (st *removeState) unwanted(recorded []string) []string {
	var out []string

	for _, p := range recorded {
		if !st.want[p] {
			out = append(out, p)
		}
	}

	return out
}

func (in *Installer) removeRowPath(st *removeState, e *lockfile.Entry, p string, res *rowRemoval) {
	if err := InsideRoots(in.ProjectRoot, p); err != nil {
		in.refuse(err)

		st.refused = append(st.refused, p)
		res.dirty = true

		return
	}

	fi, err := os.Lstat(p)
	if err != nil {
		return
	}

	isLink := fi.Mode()&os.ModeSymlink != 0
	if in.linkMismatch(p, e.Mode, isLink, string(e.Mode)) {
		res.dirty = true

		return
	}

	if in.DryRun {
		in.wouldRemove(p, e.Mode)
	} else {
		if !in.removeTracked(p, !isLink) {
			res.dirty = true

			return
		}

		in.sayf("uninstalled    %s", p)
	}

	if e.Kind == lockfile.KindHooks {
		res.goneHooks = append(res.goneHooks, filepath.Base(p))
	}
}

func (in *Installer) finishRow(st *removeState, e *lockfile.Entry, res rowRemoval) {
	if len(res.goneHooks) > 0 {
		for _, id := range in.rowPlats(st, e) {
			in.unregisterHooksFor(id, res.goneHooks)
		}
	}

	if res.dirty || in.DryRun {
		return
	}

	if e.Name == "" {
		in.Lock.RemoveAt(e.Domain, e.Kind, "", e.Path)
	} else {
		in.Lock.RemoveAllAt(e.Path)
	}
}

func (in *Installer) rowPlats(st *removeState, e *lockfile.Entry) []platform.ID {
	if len(e.Platforms) == 0 {
		return in.plats()
	}

	var out []platform.ID

	for _, id := range platform.IDs() {
		if st.want[string(id)] && slices.Contains(e.Platforms, string(id)) {
			out = append(out, id)
		}
	}

	return out
}

func (in *Installer) rowPaths(e *lockfile.Entry) ([]string, bool) {
	switch {
	case e.Name != "":
		return []string{e.Path}, true
	case e.Mode == lockfile.ModeCopy && len(e.Items) > 0:
		return e.CoveredPaths(), true
	case e.Mode == lockfile.ModeCopy:
		return in.sourcePaths(e)
	}

	return []string{e.Path}, true
}

func (in *Installer) sourcePaths(e *lockfile.Entry) ([]string, bool) {
	names, err := fsys.TopNames(e.Source, e.Kind.SkipsReadme())
	if err != nil {
		return nil, false
	}

	var paths []string

	for _, n := range names {
		if p := filepath.Join(e.Path, n); in.Lock.Covers(p) {
			paths = append(paths, p)
		}
	}

	return paths, true
}
