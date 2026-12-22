package doctor

import (
	"slices"

	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
)

type Duplicate struct {
	Skill    string
	Platform platform.ID
	Dirs     []string
}

func FindDuplicates(projectRoot string, lock *lockfile.Lockfile) []Duplicate {
	var out []Duplicate

	for _, id := range LockPlatforms(lock) {
		p, _ := platform.Get(id)
		where := skillWhere(projectRoot, p.SkillDirsRead)

		for _, n := range multiLocated(where) {
			out = append(out, Duplicate{Skill: n, Platform: id, Dirs: where[n]})
		}
	}

	return out
}

type Row struct {
	Status    string
	Flags     []string
	Messages  []string
	Path      string
	Entry     *lockfile.Entry
	Skill     string
	Dirs      []string
	Platforms []string
}

func (r Row) Has(flag string) bool { return slices.Contains(r.Flags, flag) }

type Report struct {
	Rows  []Row
	Notes []Finding
}

func Statuses(in Input) (Report, error) {
	var rep Report

	for i := range in.Entries {
		rep.Rows = append(rep.Rows, entryRow(in, in.Entries[i]))
	}

	untracked, err := FindUntracked(in.ProjectRoot, in.Lock)
	if err != nil {
		return rep, err
	}

	for _, p := range untracked {
		rep.Rows = append(rep.Rows, Row{
			Status: HealthUntracked, Flags: []string{HealthUntracked}, Path: p,
			Messages: []string{"present on disk, no lockfile entry"},
		})
	}

	rep.Rows = append(rep.Rows, duplicateRows(in)...)
	rep.Notes = notes(in)

	return rep, nil
}

func notes(in Input) []Finding {
	var res Result

	for _, u := range UnverifiedCaps(in.Lock) {
		res.add(SeverityWarning, Unverified, "", u)
	}

	if CodexHooksNeedTrust(in.ProjectRoot, in.Lock) {
		res.add(SeverityWarning, HooksTrust, "", "codex hooks need trust: review in /hooks")
	}

	return res.Findings
}

func entryRow(in Input, e lockfile.Entry) Row {
	var res Result

	checkEntry(in, e, &res)

	row := Row{Entry: &e, Path: e.Path, Platforms: e.Platforms}

	for _, f := range res.Findings {
		code := f.Code
		if code == "" {
			code = CannotVerify
		}

		row.Flags = append(row.Flags, code)
		row.Messages = append(row.Messages, f.Msg)
	}

	row.Status = worst(row.Flags)

	return row
}

func worst(flags []string) string {
	for _, s := range []string{
		HealthMissing, HealthBroken, HealthSourceGone, HealthDrifted, HealthStale, CannotVerify,
	} {
		if slices.Contains(flags, s) {
			return s
		}
	}

	return HealthOK
}

func duplicateRows(in Input) []Row {
	var rows []Row

	at := map[string]int{}

	for _, d := range FindDuplicates(in.ProjectRoot, in.Lock) {
		i, ok := at[d.Skill]
		if !ok {
			i = len(rows)
			at[d.Skill] = i

			rows = append(rows, Row{Status: DuplicateSkill, Flags: []string{DuplicateSkill}, Skill: d.Skill})
		}

		addDuplicate(&rows[i], d)
	}

	return rows
}

func addDuplicate(r *Row, d Duplicate) {
	for _, dir := range d.Dirs {
		if !slices.Contains(r.Dirs, dir) {
			r.Dirs = append(r.Dirs, dir)
		}
	}

	r.Platforms = append(r.Platforms, string(d.Platform))
	r.Messages = append(r.Messages, string(d.Platform)+" sees it twice")
}
