package cli

import (
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/doctor"
	"github.com/alexeyshishin/as-skill/tools/internal/install"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

const driftedMark = "  DRIFTED"

type removalGroup struct {
	kind  install.RemovalKind
	title string
}

func removalGroups() []removalGroup {
	return []removalGroup{
		{install.RemovesLink, "symlinks removed"},
		{install.RemovesRender, "rendered files removed"},
		{install.RemovesCopy, "copies removed"},
		{install.KeepsRow, "kept, still used by other platforms"},
		{install.DropsHook, "hook registrations dropped"},
		{install.UpdatesAgents, "AGENTS.md updated"},
		{install.DropsIgnore, ".gitignore lines dropped"},
	}
}

func (r *removeRun) installer(dry bool) *install.Installer {
	return &install.Installer{
		HarnessRoot: r.harnessRoot, ProjectRoot: r.projectRoot,
		DryRun: dry, Lock: r.lock, Platforms: r.plats,
		Reporter: install.Reporter{IO: r.d.IO},
	}
}

func (r *removeRun) previewRemovals(unchecked []string) ([]install.Removal, error) {
	targets, err := r.tree.targets(r.lock, r.projectRoot, unchecked)
	if err != nil {
		return nil, err
	}

	return r.installer(true).PreviewRemove(r.reg, targets)
}

func (r *removeRun) previewLines(unchecked []string) []prompt.PageLine {
	if len(unchecked) == 0 {
		return []prompt.PageLine{{Text: "nothing selected, uncheck what to remove"}}
	}

	rs, err := r.previewRemovals(unchecked)
	if err != nil {
		return []prompt.PageLine{{Text: "preview failed: " + err.Error(), Tone: prompt.ToneBad}}
	}

	return groupRemovals(r.projectRoot, rs, r.driftedPaths(rs))
}

func (r *removeRun) driftedPaths(rs []install.Removal) []string {
	var out []string

	for _, rm := range rs {
		if rm.Kind != install.RemovesRender && rm.Kind != install.RemovesCopy {
			continue
		}

		if e, ok := r.lock.Covering(rm.Path); ok && doctor.Drifted(r.lock, e) && !slices.Contains(out, rm.Path) {
			out = append(out, rm.Path)
		}
	}

	sort.Strings(out)

	return out
}

func relPath(project, p string) string {
	if rel, err := filepath.Rel(project, p); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}

	return p
}

func removalText(project string, rm install.Removal) string {
	rel := relPath(project, rm.Path)

	switch rm.Kind {
	case install.KeepsRow:
		return rel + " — " + rm.Detail
	case install.DropsHook:
		return rm.Detail + " in " + rel
	case install.DropsIgnore:
		return "- " + rm.Detail
	case install.RemovesLink, install.RemovesRender, install.RemovesCopy, install.UpdatesAgents:
	}

	return rel
}

func groupRemovals(project string, rs []install.Removal, drifted []string) []prompt.PageLine {
	if len(rs) == 0 {
		return []prompt.PageLine{{Text: "nothing would change"}}
	}

	var out []prompt.PageLine

	for _, g := range removalGroups() {
		out = append(out, groupLines(project, g.title, g.kind, rs, drifted)...)
	}

	return out
}

func groupLines(
	project, title string, kind install.RemovalKind, rs []install.Removal, drifted []string,
) []prompt.PageLine {
	var items []prompt.PageLine

	seen := map[string]bool{}

	for _, rm := range rs {
		text := removalText(project, rm)
		if rm.Kind != kind || seen[text] {
			continue
		}

		seen[text] = true
		line := prompt.PageLine{Text: "  " + text}

		if slices.Contains(drifted, rm.Path) {
			line.Text += driftedMark
			line.Tone = prompt.ToneWarn
		}

		items = append(items, line)
	}

	if len(items) == 0 {
		return nil
	}

	head := prompt.PageLine{Text: title + " (" + strconv.Itoa(len(items)) + ")", Tone: prompt.ToneGood}

	return append([]prompt.PageLine{head}, items...)
}

func (r *removeRun) stepDrift() (bool, error) {
	if r.opts.dryRun {
		return false, nil
	}

	rs, err := r.previewRemovals(r.unchecked)
	if err != nil {
		return false, err
	}

	paths := r.driftedPaths(rs)
	if len(paths) == 0 {
		return false, nil
	}

	ok, err := askDrift(r.pr, r.projectRoot, paths)
	if err != nil {
		return true, abortErr(err)
	}

	if !ok {
		return true, prompt.ErrBack
	}

	return true, nil
}

func askDrift(p prompt.Prompter, project string, paths []string) (bool, error) {
	lines := []prompt.PageLine{
		{Text: "These files changed after install (hand edits or a newer source). Removing deletes them as they are:"},
		{},
	}

	for _, path := range paths {
		lines = append(lines, prompt.PageLine{Text: "  " + relPath(project, path), Tone: prompt.ToneWarn})
	}

	return askPage(p, "drift", "Drifted files", "Delete drifted files too?", lines, false, nil)
}

func askPage(
	p prompt.Prompter, id, title, ask string, lines []prompt.PageLine, def bool, t *prompt.Toggle,
) (bool, error) {
	if pg, ok := p.(prompt.Pager); ok {
		return pg.Page(id, prompt.Page{Title: title, Lines: lines, Ask: ask, Toggle: t})
	}

	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Text + "\n")
	}

	desc := strings.TrimSpace(b.String())

	if t != nil {
		got, err := p.ConfirmToggle(id, ask, desc, *t)
		t.On = got.On

		return got.Yes, err
	}

	return p.Confirm(id, ask, desc, def)
}

func (r *removeRun) stepTreeConfirm() (bool, error) {
	if r.opts.dryRun {
		return false, nil
	}

	rs, err := r.previewRemovals(r.unchecked)
	if err != nil {
		return false, err
	}

	lines := []prompt.PageLine{
		{Text: "project:   " + r.projectRoot},
		{Text: "platforms: " + strings.Join(platformDirNames(r.plats), ", ")},
		{Text: "remove:    " + strings.Join(uncheckedLabels(r.unchecked), ", ")},
		{},
	}

	lines = append(lines, groupRemovals(r.projectRoot, rs, r.driftedPaths(rs))...)

	toggle := ignoreToggle(rs)

	ok, err := askPage(r.pr, "confirm", "Remove?", "Remove?", lines, true, toggle)
	if err != nil {
		return true, abortErr(err)
	}

	r.dropIgnores = ok && toggle != nil && toggle.On
	r.shownIgnores = ignoreDetails(rs)

	if !ok {
		return true, prompt.ErrBack
	}

	return true, nil
}

func ignoreDetails(rs []install.Removal) []string {
	var out []string

	for _, rm := range rs {
		if rm.Kind == install.DropsIgnore {
			out = append(out, rm.Detail)
		}
	}

	return out
}

func ignoreToggle(rs []install.Removal) *prompt.Toggle {
	t := &prompt.Toggle{Label: ignoreLabel, On: true}

	for _, d := range ignoreDetails(rs) {
		t.Lines = append(t.Lines, "- "+d)
	}

	if len(t.Lines) == 0 {
		return nil
	}

	return t
}

func (r *removeRun) dropRecordedIgnores() error {
	if !r.dlg || !r.dropIgnores || r.opts.dryRun {
		return nil
	}

	var drops []string

	for _, d := range install.IgnoreDrops(r.projectRoot, r.lock, install.DiskGone(r.projectRoot)) {
		if slices.Contains(r.shownIgnores, d) {
			drops = append(drops, d)
		}
	}

	if len(drops) == 0 {
		return nil
	}

	if err := install.DropIgnores(r.projectRoot, drops); err != nil {
		return fmt.Errorf("updating .gitignore: %w", err)
	}

	r.lock.ForgetIgnores(drops)

	_, _ = fmt.Fprintf(r.d.IO.Stdout(), "updated .gitignore: - %s\n", strings.Join(drops, ", "))

	if len(r.lock.Entries) == 0 {
		return nil
	}

	return r.lock.Save(r.projectRoot)
}

func (r *removeRun) announceIgnoreDry() {
	if !r.dlg || !r.opts.dryRun {
		return
	}

	rs, err := r.installer(true).PreviewRemove(r.reg, r.targets)
	if err != nil {
		return
	}

	drops := ignoreDetails(rs)

	if len(drops) > 0 {
		_, _ = fmt.Fprintf(r.d.IO.Stdout(), "would update .gitignore: - %s\n", strings.Join(drops, ", "))
	}
}

func uncheckedLabels(values []string) []string {
	out := make([]string, len(values))

	for i, v := range values {
		if name, ok := strings.CutPrefix(v, hookPrefix); ok {
			out[i] = name + " (hook)"
		} else {
			out[i] = v
		}
	}

	return out
}
