package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/install"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
)

type domainSel struct {
	Name   string
	Strict bool
}

type selection struct {
	Domains []domainSel
	Skills  []string
}

func gatedReason(m *harness.Manifest) string {
	miss, gated := m.Gate()
	if !gated {
		return ""
	}

	if miss.Kind == harness.MissEnv {
		return "$" + miss.Name + " is not set"
	}

	return fmt.Sprintf("the %q binary is not on $PATH", miss.Name)
}

type nameScan struct {
	explicit    map[string]bool
	all         bool
	skillOwners map[string]string
	skillOrder  []string
}

func scanNames(harnessRoot string, reg *harness.Registry, names []string) (nameScan, error) {
	ns := nameScan{explicit: map[string]bool{}, skillOwners: map[string]string{}}

	for _, n := range names {
		if n == "all" {
			ns.all = true

			continue
		}

		if m, ok := reg.Domains[n]; ok {
			if r := gatedReason(m); r != "" {
				return ns, fmt.Errorf("domain %q is gated: %s", n, r)
			}

			ns.explicit[n] = true

			continue
		}

		owner := reg.SkillOwner(harnessRoot, n)
		if owner == "" {
			return ns, fmt.Errorf("unknown name %q (domains: %s; see `as-skill list skills`)", n,
				strings.Join(reg.DomainNames(), ", "))
		}

		if r := gatedReason(reg.Domains[owner]); r != "" {
			return ns, fmt.Errorf("skill %q belongs to domain %q, which is gated: %s", n, owner, r)
		}

		if _, dup := ns.skillOwners[n]; !dup {
			ns.skillOwners[n] = owner
			ns.skillOrder = append(ns.skillOrder, n)
		}
	}

	return ns, nil
}

func resolveNames(harnessRoot string, reg *harness.Registry, names []string) (selection, error) {
	var sel selection

	ns, err := scanNames(harnessRoot, reg, names)
	if err != nil {
		return sel, err
	}

	seen := map[string]bool{}

	if ns.all {
		for _, d := range reg.DomainNames() {
			sel.Domains = append(sel.Domains, domainSel{d, ns.explicit[d]})
			seen[d] = true
		}
	}

	for _, n := range names {
		if ns.explicit[n] && !seen[n] {
			sel.Domains = append(sel.Domains, domainSel{n, true})
			seen[n] = true
		}
	}

	for _, s := range ns.skillOrder {
		if !seen[ns.skillOwners[s]] {
			sel.Skills = append(sel.Skills, s)
		}
	}

	return sel, nil
}

func (s selection) domainNames() []string {
	out := make([]string, len(s.Domains))
	for i, d := range s.Domains {
		out[i] = d.Name
	}

	return out
}

func dirPlatforms(project string) map[platform.ID]string {
	found := map[platform.ID]string{}

	for _, id := range platform.IDs() {
		dir := "." + string(id)
		if id == platform.Claude {
			if !claudeDirMeaningful(filepath.Join(project, dir)) {
				continue
			}
		} else if !fsys.DirExists(filepath.Join(project, dir)) {
			continue
		}

		found[id] = dir
	}

	return found
}

func lockPlatforms(lock *lockfile.Lockfile, found map[platform.ID]string) {
	if lock == nil {
		return
	}

	for i := range lock.Entries {
		e := &lock.Entries[i]
		for _, p := range e.Platforms {
			id := platform.ID(p)
			if _, ok := platform.Get(id); ok {
				if _, have := found[id]; !have {
					found[id] = "lockfile"
				}
			}
		}
	}
}

type platformDetection struct {
	ids []platform.ID
	src []string
}

func detectPlatforms(project string, lock *lockfile.Lockfile) platformDetection {
	found := dirPlatforms(project)
	lockPlatforms(lock, found)

	var (
		ids []platform.ID
		src []string
	)

	for _, id := range platform.IDs() {
		if s, ok := found[id]; ok {
			ids = append(ids, id)
			src = append(src, s)
		}
	}

	if len(ids) == 0 {
		return platformDetection{ids: []platform.ID{platform.Claude}}
	}

	return platformDetection{ids: ids, src: src}
}

func claudeDirMeaningful(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}

	for _, e := range entries {
		if e.Name() != "skills-lock.json" {
			return true
		}
	}

	return false
}

func uniqStrings(in []string) []string {
	seen := map[string]bool{}

	var out []string

	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}

	return out
}

func platformDirNames(ids []platform.ID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = "." + string(id)
	}

	return out
}

func skillInstalled(lock *lockfile.Lockfile, projectRoot, name string) bool {
	if lock == nil {
		return false
	}

	for i := range lock.Entries {
		e := &lock.Entries[i]
		if e.Domain != "as-skill" && e.Name == name && (e.Kind == lockfile.KindSkill || e.Kind == lockfile.KindSkills) {
			return true
		}
	}

	for _, p := range install.SkillLocPaths(projectRoot, name) {
		if lock.Covers(p) {
			return true
		}
	}

	return false
}

type installState int

const (
	installNone installState = iota
	installPartial
	installFull
)

type domainStatus struct {
	State       installState
	Have, Total int
}

func entryCovers(e *lockfile.Entry, kind lockfile.Kind, name string) bool {
	if e.Kind != kind && (kind != lockfile.KindSkills || e.Kind != lockfile.KindSkill) {
		return false
	}

	if e.Name != "" {
		return e.Name == name || e.Name == strings.TrimSuffix(name, filepath.Ext(name))
	}

	if len(e.Items) > 0 {
		return slices.Contains(e.Items, name)
	}

	if e.Source == "" {
		return true
	}

	_, err := os.Lstat(filepath.Join(e.Source, name))

	return err == nil
}

func rowsCover(rows []lockfile.Entry, kind lockfile.Kind, name string) bool {
	for i := range rows {
		if entryCovers(&rows[i], kind, name) {
			return true
		}
	}

	return false
}

func domainRows(lock *lockfile.Lockfile, domain string) []lockfile.Entry {
	var rows []lockfile.Entry

	for i := range lock.Entries {
		e := &lock.Entries[i]
		if e.Domain == domain {
			rows = append(rows, *e)
		}
	}

	return rows
}

func countDomainFiles(rows []lockfile.Entry, harnessRoot, domain string) domainStatus {
	var st domainStatus

	for _, kind := range harness.DomainKinds() {
		names, err := fsys.TopNames(harness.KindDir(harnessRoot, domain, kind), kind.SkipsReadme())
		if err != nil {
			continue
		}

		for _, n := range names {
			st.Total++
			if rowsCover(rows, kind, n) {
				st.Have++
			}
		}
	}

	return st
}

func stateFor(have, total int) installState {
	switch {
	case total == 0 || have == 0:
		return installNone
	case have == total:
		return installFull
	default:
		return installPartial
	}
}

func domainState(lock *lockfile.Lockfile, harnessRoot, domain string) domainStatus {
	if lock == nil {
		return domainStatus{}
	}

	rows := domainRows(lock, domain)
	if len(rows) == 0 {
		return domainStatus{}
	}

	st := countDomainFiles(rows, harnessRoot, domain)
	st.State = stateFor(st.Have, st.Total)

	return st
}

func domainInstalled(lock *lockfile.Lockfile, harnessRoot, domain string) bool {
	return domainState(lock, harnessRoot, domain).State == installFull
}
