package cli

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/install"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

const (
	hookPrefix    = "hook:"
	tagWithDomain = "with domain"
	treeTitle     = "Remove — uncheck to remove"
	treeToggle    = "uncheck to remove"
)

type hookRef struct{ domain, file string }

type removeTree struct {
	nodes []prompt.TreeNode
	hooks map[string]hookRef
}

func buildRemoveTree(lock *lockfile.Lockfile, reg *harness.Registry) removeTree {
	names := collectRemoveNames(lock)
	t := removeTree{hooks: map[string]hookRef{}}

	for _, d := range slices.Sorted(maps.Keys(names.domains)) {
		rows := domainLockRows(lock, d)
		t.nodes = append(t.nodes, prompt.TreeNode{Value: d, Label: d, Tag: "domain", Hint: rowsHint(rows)})
		t.addHooks(lock, reg, d)
	}

	for _, s := range slices.Sorted(maps.Keys(names.skills)) {
		if names.domains[s] {
			continue
		}

		t.nodes = append(t.nodes, prompt.TreeNode{Value: s, Label: s, Tag: "skill", Hint: rowsHint(skillLockRows(lock, s))})
	}

	return t
}

func domainLockRows(lock *lockfile.Lockfile, domain string) []lockfile.Entry {
	var out []lockfile.Entry

	for i := range lock.Entries {
		if e := &lock.Entries[i]; e.Domain == domain && !skipRemoveRow(e) {
			out = append(out, *e)
		}
	}

	return out
}

func skillLockRows(lock *lockfile.Lockfile, name string) []lockfile.Entry {
	var out []lockfile.Entry

	for i := range lock.Entries {
		if e := &lock.Entries[i]; e.Name == name && !skipRemoveRow(e) &&
			(e.Kind == lockfile.KindSkill || e.Kind == lockfile.KindSkills) {
			out = append(out, *e)
		}
	}

	return out
}

func kindLabel(k lockfile.Kind) string {
	if k == lockfile.KindSkill {
		return string(lockfile.KindSkills)
	}

	return string(k)
}

func rowItems(e *lockfile.Entry) int {
	if e.Name != "" {
		return 1
	}

	return max(len(e.CoveredPaths()), 1)
}

func rowsHint(rows []lockfile.Entry) string {
	counts := map[string]int{}
	plats := map[string]bool{}
	modes := map[string]bool{}

	for i := range rows {
		e := &rows[i]
		counts[kindLabel(e.Kind)] += rowItems(e)
		modes[string(e.Mode)] = true

		for _, p := range e.Platforms {
			plats[p] = true
		}
	}

	var kinds []string
	for _, k := range slices.Sorted(maps.Keys(counts)) {
		kinds = append(kinds, k+" "+strconv.Itoa(counts[k]))
	}

	return strings.Join(kinds, ", ") + " · " + strings.Join(slices.Sorted(maps.Keys(plats)), ", ") +
		" · " + strings.Join(slices.Sorted(maps.Keys(modes)), ", ")
}

func hookLockRows(lock *lockfile.Lockfile, domain string) map[string][]lockfile.Entry {
	out := map[string][]lockfile.Entry{}

	rows := domainLockRows(lock, domain)
	for i := range rows {
		e := rows[i]
		if e.Kind != lockfile.KindHooks {
			continue
		}

		if e.Name != "" {
			out[e.Name] = append(out[e.Name], e)

			continue
		}

		for _, p := range e.CoveredPaths() {
			out[filepath.Base(p)] = append(out[filepath.Base(p)], e)
		}
	}

	return out
}

func (t *removeTree) addHooks(lock *lockfile.Lockfile, reg *harness.Registry, domain string) {
	files := hookLockRows(lock, domain)

	var m *harness.Manifest
	if reg != nil {
		m = reg.Domains[domain]
	}

	for _, f := range slices.Sorted(maps.Keys(files)) {
		v := hookPrefix + domain + "/" + f
		n := prompt.TreeNode{Value: v, Label: f, Parent: domain, Hint: rowsHint(files[f])}

		if hookToggleable(m, f, files[f]) {
			t.hooks[v] = hookRef{domain: domain, file: f}
		} else {
			n.Fixed, n.Tag = true, tagWithDomain
		}

		t.nodes = append(t.nodes, n)
	}
}

func hookToggleable(m *harness.Manifest, file string, rows []lockfile.Entry) bool {
	if m == nil || slices.Contains(m.SupportHooks, file) {
		return false
	}

	for i := range rows {
		if r := &rows[i]; r.Name == "" || r.Mode != lockfile.ModeLink || !install.IsRegisteredHook(r.Source) {
			return false
		}
	}

	return true
}

func (t *removeTree) targets(
	lock *lockfile.Lockfile, project string, unchecked []string,
) ([]install.RemoveTarget, error) {
	var names []string

	var hooks []install.RemoveTarget

	for _, v := range unchecked {
		ref, ok := t.hooks[v]
		if !ok {
			names = append(names, v)

			continue
		}

		ht, err := install.ResolveHookTarget(lock, ref.domain, ref.file)
		if err != nil {
			return nil, err
		}

		hooks = append(hooks, ht)
	}

	named, err := install.ResolveRemoveTargets(lock, project, names)
	if err != nil {
		return nil, err
	}

	return append(named, hooks...), nil
}

func (r *removeRun) askTree() ([]string, error) {
	r.tree = buildRemoveTree(r.lock, r.reg)
	if len(r.tree.nodes) == 0 {
		return nil, fmt.Errorf("nothing installed in %s (see `as-skill doctor`)", r.projectRoot)
	}

	got, err := r.treer.Tree("remove", treeTitle, prompt.Tree{
		Nodes: r.tree.nodes, Unchecked: r.unchecked, Toggle: treeToggle,
		Preview: r.previewLines,
		Validate: func(u []string) error {
			if len(u) == 0 {
				return errors.New("uncheck at least one item")
			}

			return nil
		},
	})
	if err != nil {
		return nil, abortErr(err)
	}

	return got, nil
}

func (r *removeRun) stepTree() (bool, error) {
	got, err := r.askTree()
	if err != nil {
		return true, err
	}

	r.unchecked = got

	return true, nil
}

func (r *removeRun) stepTreeTargets() (bool, error) {
	var err error

	r.targets, err = r.tree.targets(r.lock, r.projectRoot, r.unchecked)

	return false, err
}

func (r *removeRun) stepLocate() (bool, error) {
	return false, r.locateHarness()
}
