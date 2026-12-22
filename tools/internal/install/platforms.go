package install

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/alexeyshishin/as-skill/tools/internal/frontmatter"
	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/hookcfg"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
	"github.com/alexeyshishin/as-skill/tools/internal/render"
)

const (
	agentsMD           = "AGENTS.md"
	harnessDomain      = "as-skill"
	agentsMDCreated    = "created"
	minSharedSkillDirs = 2
	managedFilePerm    = os.FileMode(0o644)
)

func (in *Installer) plats() []platform.ID {
	if len(in.Platforms) == 0 {
		return []platform.ID{platform.Claude}
	}

	return in.Platforms
}

func (in *Installer) hasClaude() bool {
	for _, p := range in.plats() {
		if p == platform.Claude {
			return true
		}
	}

	return false
}

func strs(ids []platform.ID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = string(id)
	}

	return out
}

func orderPlats(vals []string) []string {
	seen := map[string]bool{}
	for _, v := range vals {
		seen[v] = true
	}

	var out []string

	for _, id := range platform.IDs() {
		if seen[string(id)] {
			out = append(out, string(id))
			delete(seen, string(id))
		}
	}

	var rest []string
	for v := range seen {
		rest = append(rest, v)
	}

	sort.Strings(rest)

	return append(out, rest...)
}

func unionPlats(a, b []string) []string {
	return orderPlats(append(append([]string(nil), a...), b...))
}

func minusPlats(a []string, ids []platform.ID) []string {
	drop := map[string]bool{}
	for _, id := range ids {
		drop[string(id)] = true
	}

	var out []string

	for _, v := range a {
		if !drop[v] {
			out = append(out, v)
		}
	}

	return out
}

func (in *Installer) dupPlatforms(locs map[string][]platform.ID) []platform.ID {
	occupied := in.occupiedSkillDirs(locs)
	known := in.knownPlatforms()

	var dup []platform.ID

	for _, id := range []platform.ID{platform.Cursor, platform.OpenCode} {
		if known[string(id)] && readsOccupied(id, occupied) >= minSharedSkillDirs {
			dup = append(dup, id)
		}
	}

	return dup
}

func readsOccupied(id platform.ID, occupied map[string]bool) int {
	p, _ := platform.Get(id)
	n := 0

	for _, d := range p.SkillDirsRead {
		if occupied[d] {
			n++
		}
	}

	return n
}

func (in *Installer) knownPlatforms() map[string]bool {
	known := map[string]bool{}

	for i := range in.Lock.Entries {
		for _, pl := range in.Lock.Entries[i].Platforms {
			known[pl] = true
		}
	}

	for _, id := range in.plats() {
		known[string(id)] = true
	}

	return known
}

func (in *Installer) occupiedSkillDirs(locs map[string][]platform.ID) map[string]bool {
	occupied := map[string]bool{}
	for loc := range locs {
		occupied[loc] = true
	}

	for i := range in.Lock.Entries {
		e := &in.Lock.Entries[i]
		if !isSkillKind(e.Kind) {
			continue
		}

		for _, loc := range platform.AllSkillDirs() {
			if fsys.Within(filepath.Join(in.ProjectRoot, loc), e.Path) {
				occupied[loc] = true
			}
		}
	}

	return occupied
}

func (in *Installer) snapshotPlatforms(domain string, kind lockfile.Kind, dest string) map[string][]string {
	out := map[string][]string{}

	var all []string

	for i := range in.Lock.Entries {
		if e := &in.Lock.Entries[i]; e.Domain == domain && e.Kind == kind && fsys.Within(dest, e.Path) {
			out[filepath.Clean(e.Path)] = e.Platforms
			all = unionPlats(all, e.Platforms)
		}
	}

	out[filepath.Clean(dest)] = all

	return out
}

func (in *Installer) applyPlatforms(
	domain string, kind lockfile.Kind, dest string, plats []platform.ID, prior map[string][]string,
) {
	if in.DryRun {
		return
	}

	for i := range in.Lock.Entries {
		if e := &in.Lock.Entries[i]; e.Domain == domain && e.Kind == kind && fsys.Within(dest, e.Path) {
			p, ok := prior[filepath.Clean(e.Path)]
			if !ok {
				p = prior[filepath.Clean(dest)]
			}

			in.Lock.Entries[i].Platforms = unionPlats(p, strs(plats))
		}
	}
}

func (in *Installer) setEntryPlatforms(e *lockfile.Entry, plats []string) {
	for i := range in.Lock.Entries {
		x := &in.Lock.Entries[i]
		if x.Domain == e.Domain && x.Kind == e.Kind && x.Name == e.Name && filepath.Clean(x.Path) == filepath.Clean(e.Path) {
			x.Platforms = plats
		}
	}
}

type gitCache map[string]bool

func (in *Installer) unignored(c gitCache, root string) bool {
	if in.Mode != lockfile.ModeLink || !platform.IsLinkRoot(root) || in.WillIgnore[root] {
		return false
	}

	ok, done := c[root]
	if !done {
		ok = GitIgnored(in.ProjectRoot, root)
		c[root] = ok
	}

	return !ok
}

func (in *Installer) dstRoot(dst string) (string, bool) {
	rel, err := filepath.Rel(in.ProjectRoot, dst)
	if err != nil {
		return "", false
	}

	return strings.Split(filepath.ToSlash(rel), "/")[0], true
}

func (in *Installer) guard(c gitCache, dst string) error {
	if cf := in.guardConflict(c, dst); cf != nil {
		return cf
	}

	return nil
}

func inWorkTree(project string) bool {
	probe := exec.CommandContext(context.Background(), "git", "rev-parse", "--is-inside-work-tree")
	probe.Dir = project

	return probe.Run() == nil
}

func GitIgnored(project, root string) bool {
	if !inWorkTree(project) {
		return true
	}

	check := exec.CommandContext(context.Background(), "git", "check-ignore", "--stdin")
	check.Dir = project
	check.Stdin = strings.NewReader(root + "/x\n")

	err := check.Run()
	if err == nil {
		return true
	}

	var ee *exec.ExitError

	return !errors.As(err, &ee) || ee.ExitCode() != 1
}

func (in *Installer) touchedRoots(kinds map[lockfile.Kind]bool) []string {
	roots := map[string]bool{}

	if kinds[lockfile.KindSkills] {
		locs, _ := platform.SkillLocations(in.plats())
		for loc := range locs {
			roots[platform.RootOf(loc)] = true
		}
	}

	for _, id := range in.plats() {
		if id != platform.Claude {
			in.addPlatformRoots(roots, id, kinds)
		}
	}

	var out []string
	for r := range roots {
		out = append(out, r)
	}

	sort.Strings(out)

	return out
}

func (in *Installer) addPlatformRoots(roots map[string]bool, id platform.ID, kinds map[lockfile.Kind]bool) {
	p, _ := platform.Get(id)

	if kinds[lockfile.KindAgents] {
		roots[platform.RootOf(p.Agents.Dir)] = true
		if in.Mode == lockfile.ModeLink {
			roots[platform.RootOf(platform.PromptsDir)] = true
		}
	}

	if kinds[lockfile.KindRules] {
		roots[platform.RootOf(p.Rules.Dir)] = true
	}

	if kinds[lockfile.KindHooks] && p.Hooks.Schema != platform.HooksNone {
		roots[platform.RootOf(p.Hooks.Dir)] = true
	}
}

func hookWanted(kind lockfile.Kind, path string, plats []platform.ID) bool {
	if kind != lockfile.KindHooks {
		return true
	}

	for _, id := range plats {
		if hookcfg.HookTargets(path, id) {
			return true
		}
	}

	return false
}

func (in *Installer) checkReserved(srcDir string) error {
	entries, err := mdItems(srcDir)
	if err != nil {
		return err
	}

	for _, id := range in.plats() {
		p, _ := platform.Get(id)
		if id == platform.Claude || len(p.ReservedAgentNames) == 0 {
			continue
		}

		for _, e := range entries {
			data, err := os.ReadFile(filepath.Clean(filepath.Join(srcDir, e.Name())))
			if err != nil {
				return err
			}

			if err := reservedErr(p, agentNameOf(data, strings.TrimSuffix(e.Name(), ".md")), e.Name()); err != nil {
				return err
			}
		}
	}

	return nil
}

func kindApplyErr(name string, kind lockfile.Kind, err error) error {
	var oe *OpError
	if !errors.As(err, &oe) {
		return err
	}

	op := oe.Op

	claude := !op.Item && (op.Type == OpLink || op.Type == OpCopy)
	switch {
	case claude && oe.Stage == stageChmod:
		return fmt.Errorf("domain %q: chmod hooks: %w", name, oe.Err)
	case claude:
		return fmt.Errorf("domain %q: copying %s: %w", name, kind, oe.Err)
	case kind == lockfile.KindSkills:
		return fmt.Errorf("domain %q: %s: %w", name, kind, oe.Err)
	}

	return fmt.Errorf("domain %q: %s on %s: %w", name, kind, op.Platforms[0], oe.Err)
}

func skipItem(in *Installer, domain string, kind lockfile.Kind, srcDir, name string, plats []platform.ID) bool {
	if fsys.SkipTop(kind.SkipsReadme(), name) || in.excluded(domain, kind, name) {
		return true
	}

	return !hookWanted(kind, filepath.Join(srcDir, name), plats)
}

func (in *Installer) placeItems(
	c gitCache, domain string, kind lockfile.Kind, srcDir, dstDir string, plats []platform.ID,
) error {
	plan, err := in.planItems(domain, kind, srcDir, dstDir, plats)
	if err != nil {
		return err
	}

	plan.git = c
	if err := in.Apply(plan); err != nil {
		var oe *OpError
		if errors.As(err, &oe) {
			return oe.Err
		}

		return err
	}

	return nil
}

func (in *Installer) placeOne(
	c gitCache, domain string, kind lockfile.Kind, name, src, dst string, plats []platform.ID,
) error {
	if err := in.guard(c, dst); err != nil {
		return err
	}

	pl := strs(plats)
	if prior, ok := in.Lock.FindAt(domain, kind, name, dst); ok {
		pl = unionPlats(prior.Platforms, pl)
	}

	if err := in.mkdirParent(dst); err != nil {
		return err
	}

	entry := lockfile.Entry{Domain: domain, Kind: kind, Name: name, Path: dst, Source: src, Platforms: pl}
	if in.Mode == lockfile.ModeLink {
		return in.placeLink(&entry)
	}

	return in.placeCopy(&entry)
}

func (in *Installer) placeLink(entry *lockfile.Entry) error {
	if err := in.linkOne(entry.Source, entry.Path); err != nil {
		return err
	}

	entry.Mode, entry.InstalledAt = lockfile.ModeLink, time.Now()
	in.record(*entry)

	return nil
}

func (in *Installer) placeCopy(entry *lockfile.Entry) error {
	src, dst := entry.Source, entry.Path
	if err := in.refuseForeign(dst); err != nil {
		return err
	}

	if err := in.removeDst(dst); err != nil {
		return err
	}

	if err := in.copyAny(entry.Kind, src, dst); err != nil {
		return err
	}

	if in.DryRun {
		return nil
	}

	hash, err := fsys.HashPath(dst)
	if err != nil {
		return fmt.Errorf("hashing %s: %w", dst, err)
	}

	entry.Mode, entry.SHA256, entry.InstalledAt = lockfile.ModeCopy, hash, time.Now()
	in.Lock.Record(*entry)

	return nil
}

func (in *Installer) copyAny(kind lockfile.Kind, src, dst string) error {
	fi, err := os.Stat(src)
	if err != nil {
		return err
	}

	if !fi.IsDir() {
		return in.copyFile(src, dst, fi.Mode().Perm())
	}

	_, err = fsys.CopyTreeRoot(kind.SkipsReadme(), src, dst, in.HarnessRoot, in.DryRun)

	return err
}

func (in *Installer) removeDst(dst string) error {
	if in.DryRun {
		return nil
	}

	return os.RemoveAll(dst)
}

func (in *Installer) copyFile(src, dst string, perm os.FileMode) error {
	if in.DryRun {
		return nil
	}

	data, err := os.ReadFile(filepath.Clean(src))
	if err != nil {
		return err
	}

	return os.WriteFile(dst, data, perm)
}

func (in *Installer) isForeign(dst string) bool {
	if _, err := os.Lstat(dst); err != nil {
		return false
	}

	if _, ok := in.Lock.Covering(dst); ok || in.overwrites(dst) {
		return false
	}

	return true
}

func (in *Installer) refuseForeign(dst string) error {
	if cf := in.foreignConflict(dst); cf != nil {
		return cf
	}

	return nil
}

func (in *Installer) writeRendered(
	c gitCache, domain string, kind lockfile.Kind, name, src, dst string, srcData, out []byte, p platform.ID,
) error {
	if err := in.guard(c, dst); err != nil {
		return err
	}

	if err := in.refuseForeign(dst); err != nil {
		return err
	}

	pl := []string{string(p)}
	if prior, ok := in.Lock.FindAt(domain, kind, name, dst); ok {
		pl = unionPlats(prior.Platforms, pl)
	}

	if in.DryRun {
		return nil
	}

	if err := os.MkdirAll(filepath.Dir(dst), dirPerm); err != nil {
		return err
	}

	if fi, err := os.Lstat(dst); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		if err := os.Remove(dst); err != nil {
			return err
		}
	}

	if err := os.WriteFile(dst, out, managedFilePerm); err != nil {
		return err
	}

	in.Lock.Record(lockfile.Entry{
		Domain: domain, Kind: kind, Name: name, Mode: lockfile.ModeRender,
		Path: dst, Source: src, SHA256: fsys.HashBytes(out), SrcSHA256: fsys.HashBytes(srcData),
		Platforms: pl, RenderMode: in.Mode, InstalledAt: time.Now(),
	})

	return nil
}

func mdItems(srcDir string) ([]os.DirEntry, error) {
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return nil, err
	}

	var out []os.DirEntry

	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
			out = append(out, e)
		}
	}

	return out, nil
}

func agentNameOf(data []byte, stem string) string {
	if doc, err := frontmatter.Parse(data); err == nil {
		if v, ok := doc.String("name"); ok && v != "" {
			return v
		}
	}

	return stem
}

func reservedErr(p platform.Platform, agentName, file string) error {
	for _, r := range p.ReservedAgentNames {
		if agentName == r {
			return fmt.Errorf("agent name %q (%s) is reserved on %s", agentName, file, p.ID)
		}
	}

	return nil
}

func relToHarness(root, p string) string {
	r, err := filepath.Rel(root, p)
	if err != nil || strings.HasPrefix(r, "..") {
		return p
	}

	return r
}

type agentsRules struct {
	files []string
	plats []string
}

type agentsDoc struct {
	path     string
	existing []byte
	exists   bool
	prior    lockfile.Entry
	tracked  bool
}

func (in *Installer) syncAgentsMD() error {
	rules := in.agentsRuleRows()
	doc := in.readAgentsDoc()

	if len(rules.files) == 0 && !doc.tracked {
		return nil
	}

	if in.DryRun {
		in.sayf("would update   %s", doc.path)
		in.note(Removal{Kind: UpdatesAgents, Path: doc.path})

		return nil
	}

	if len(rules.files) == 0 {
		return in.dropAgentsBlock(&doc)
	}

	return in.writeAgentsBlock(&doc, rules)
}

func (in *Installer) agentsRuleRows() agentsRules {
	rulesRoot := filepath.Join(in.ProjectRoot, platform.AgentsRulesDir)

	var out agentsRules

	for i := range in.Lock.Entries {
		e := &in.Lock.Entries[i]
		if e.Kind != lockfile.KindRules || (e.Mode != lockfile.ModeLink && e.Mode != lockfile.ModeCopy) ||
			!fsys.Within(rulesRoot, e.Path) {
			continue
		}

		hit := blockPlatforms(e.Platforms)
		if len(hit) == 0 {
			continue
		}

		out.files = append(out.files, platform.AgentsRulesDir+"/"+filepath.Base(e.Path))
		out.plats = unionPlats(out.plats, hit)
	}

	sort.Strings(out.files)

	return out
}

func blockPlatforms(recorded []string) []string {
	var hit []string

	for _, pl := range recorded {
		if pl == string(platform.Codex) || pl == string(platform.OpenCode) {
			hit = append(hit, pl)
		}
	}

	return hit
}

func (in *Installer) readAgentsDoc() agentsDoc {
	doc := agentsDoc{path: filepath.Join(in.ProjectRoot, agentsMD)}

	existing, err := os.ReadFile(filepath.Clean(doc.path))
	doc.existing, doc.exists = existing, err == nil
	doc.prior, doc.tracked = in.Lock.FindAt(harnessDomain, lockfile.KindInstructions, agentsMD, doc.path)

	return doc
}

func (in *Installer) dropAgentsBlock(doc *agentsDoc) error {
	if doc.exists {
		if err := stripAgentsBlock(doc); err != nil {
			return err
		}
	}

	in.Lock.RemoveAt(harnessDomain, lockfile.KindInstructions, agentsMD, doc.path)

	return nil
}

func stripAgentsBlock(doc *agentsDoc) error {
	stripped, _ := render.RemoveBlock(doc.existing)
	if doc.prior.Source == agentsMDCreated && len(bytes.TrimSpace(stripped)) == 0 {
		return os.Remove(doc.path)
	}

	if bytes.Equal(stripped, doc.existing) {
		return nil
	}

	return os.WriteFile(doc.path, stripped, managedFilePerm)
}

func (in *Installer) writeAgentsBlock(doc *agentsDoc, rules agentsRules) error {
	out := render.UpsertBlock(doc.existing, render.AgentsBlockBody(rules.files))
	if !doc.exists || !bytes.Equal(out, doc.existing) {
		if err := os.WriteFile(doc.path, out, managedFilePerm); err != nil {
			return err
		}
	}

	src := agentsMDCreated
	if doc.tracked {
		src = doc.prior.Source
	} else if doc.exists {
		src = "existing"
	}

	in.Lock.Record(lockfile.Entry{
		Domain: harnessDomain, Kind: lockfile.KindInstructions, Name: agentsMD, Mode: lockfile.ModeBlock,
		Path: doc.path, Source: src, Platforms: rules.plats, InstalledAt: time.Now(),
	})

	return nil
}
