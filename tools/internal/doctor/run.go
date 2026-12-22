package doctor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/fsys"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/platform"
)

type Severity int

const (
	SeverityError Severity = iota
	SeverityWarning
)

const (
	CannotVerify = "CANNOT-VERIFY"
	HooksTrust   = "HOOKS-TRUST"
)

type Finding struct {
	Severity Severity
	Code     string
	Entry    string
	Msg      string
}

type Input struct {
	ProjectRoot string
	HarnessRoot string
	HarnessOK   bool
	Lock        *lockfile.Lockfile
	Entries     []lockfile.Entry
}

type Result struct {
	Findings []Finding
	Checked  int
	Failed   int
}

func entryLabel(e lockfile.Entry) string {
	return fmt.Sprintf("%s/%s/%s", e.Domain, e.Kind, e.Name)
}

func (r *Result) add(sev Severity, code, entry, msg string) {
	r.Findings = append(r.Findings, Finding{Severity: sev, Code: code, Entry: entry, Msg: msg})
}

func Run(in Input) (Result, error) {
	var res Result

	for i := range in.Entries {
		res.Checked++

		if checkEntry(in, in.Entries[i], &res) {
			res.Failed++
		}
	}

	untracked, err := FindUntracked(in.ProjectRoot, in.Lock)
	if err != nil {
		return res, err
	}

	for _, p := range untracked {
		res.add(SeverityError, HealthUntracked, p, "present on disk, no lockfile entry")
	}

	res.Checked += len(untracked)
	res.Failed += len(untracked)

	for _, d := range Duplicates(in.ProjectRoot, in.Lock) {
		res.add(SeverityWarning, DuplicateSkill, "", d)
	}

	for _, u := range UnverifiedCaps(in.Lock) {
		res.add(SeverityWarning, Unverified, "", u)
	}

	if CodexHooksNeedTrust(in.ProjectRoot, in.Lock) {
		res.add(SeverityWarning, HooksTrust, "", "codex hooks need trust: review in /hooks")
	}

	return res, nil
}

func checkEntry(in Input, e lockfile.Entry, res *Result) bool {
	label := entryLabel(e)
	h := EntryHealth(e)

	failed := h == HealthMissing || h == HealthBroken
	if failed {
		res.add(SeverityError, h, label, e.Path)
	}

	switch e.Mode {
	case lockfile.ModeLink:
		if checkLinkSource(in, e, label, res) {
			failed = true
		}
	case lockfile.ModeRender:
		if checkRender(e, h, label, res) {
			failed = true
		}
	case lockfile.ModeCopy:
		if checkCopy(in, e, h, label, res) {
			failed = true
		}
	case lockfile.ModeBlock:
	}

	return failed
}

func checkLinkSource(in Input, e lockfile.Entry, label string, res *Result) bool {
	if !in.HarnessOK || fsys.PathExists(e.Source) {
		return false
	}

	res.add(SeverityError, HealthSourceGone, label,
		fmt.Sprintf("source %s no longer exists under harness root %s", e.Source, in.HarnessRoot))

	return true
}

func checkRender(e lockfile.Entry, h, label string, res *Result) bool {
	if h == HealthMissing {
		return false
	}

	st := RenderState(e)
	failed := false

	if st.Stale {
		res.add(SeverityError, HealthStale, label,
			fmt.Sprintf("source %s changed since render; reinstall to refresh %s", e.Source, e.Path))

		failed = true
	}

	if st.Drifted {
		res.add(SeverityError, HealthDrifted, label,
			e.Path+" was edited after render (generated file, not meant for hand edits)")

		failed = true
	}

	return failed
}

func checkCopy(in Input, e lockfile.Entry, h, label string, res *Result) bool {
	if h == HealthMissing || e.SHA256 == "" {
		return false
	}

	match, merr := CopyMatchesIn(in.Lock, e)
	if errors.Is(merr, ErrCannotVerify) {
		res.add(SeverityWarning, CannotVerify, label,
			"no recorded item list and the source checkout is gone; reinstall once with the current binary to fix")

		return false
	}

	if merr != nil {
		res.add(SeverityWarning, "", label, fmt.Sprintf("could not hash %s: %v", e.Path, merr))

		return false
	}

	if match {
		return false
	}

	res.add(SeverityError, HealthDrifted, label,
		"recomputed hash differs from the recorded SHA256 "+
			"(ambiguous: the target may have been hand-edited, or the source in domains/ "+
			"may have moved on since install — not disambiguated)")

	return true
}

func CodexHooksNeedTrust(projectRoot string, lock *lockfile.Lockfile) bool {
	if !slices.Contains(LockPlatforms(lock), platform.Codex) {
		return false
	}

	spec, _ := platform.Get(platform.Codex)
	data, err := os.ReadFile(filepath.Clean(filepath.Join(projectRoot, spec.Hooks.ConfigFile)))

	return err == nil && strings.Contains(string(data), "./"+spec.Hooks.Dir+"/")
}
