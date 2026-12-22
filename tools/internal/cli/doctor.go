package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/doctor"
	"github.com/alexeyshishin/as-skill/tools/internal/lint"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

type doctorSetup struct {
	harnessRoot string
	herr        error
	projectRoot string
	lock        *lockfile.Lockfile
	entries     []lockfile.Entry
	filter      []string
}

func (s doctorSetup) input() doctor.Input {
	return doctor.Input{
		ProjectRoot: s.projectRoot,
		HarnessRoot: s.harnessRoot,
		HarnessOK:   s.herr == nil,
		Lock:        s.lock,
		Entries:     s.entries,
	}
}

func runDoctor(args []string, d Deps) error {
	opts, err := parseDoctorArgs(args)
	if err != nil {
		return err
	}

	if opts.tui && !d.interactive() {
		return errors.New("doctor: --tui needs an interactive terminal")
	}

	setup, err := setupDoctor(opts, d)
	if err != nil {
		return err
	}

	if opts.tui {
		if setup, err = browseDoctor(opts, setup, d); err != nil {
			return err
		}
	}

	return reportDoctor(d.IO.Stdout(), opts, setup)
}

func browseDoctor(opts doctorOpts, setup doctorSetup, d Deps) (doctorSetup, error) {
	pr := d.newPrompter()
	err := doctorDialog(pr, setup, false)

	prompt.Close(pr)

	if err != nil {
		return setup, err
	}

	return setupDoctor(opts, d)
}

func reportDoctor(out io.Writer, opts doctorOpts, setup doctorSetup) error {
	w := out
	if opts.tui {
		w = io.Discard
	}

	doctor.PrintEntryTable(w, setup.entries, doctor.EntryHealth)

	if setup.herr != nil {
		printHarnessNote(w, opts.harnessRoot, setup.herr)
	}

	res, rerr := doctor.Run(setup.input())
	printDoctorFindings(w, res.Findings)

	if rerr != nil {
		return rerr
	}

	checked, failed := res.Checked, res.Failed

	if setup.herr == nil {
		lres := lint.Harness(setup.harnessRoot)
		printLintFindings(w, lres.Findings)

		checked += lres.Checked
		failed += lres.Failed
	}

	return doctorSummary(out, checked, failed)
}

func doctorSummary(w io.Writer, checked, failed int) error {
	_, _ = fmt.Fprintf(w, "doctor: %d checks, %d/%d ok, %d failed\n", checked, checked-failed, checked, failed)

	if failed > 0 {
		return fmt.Errorf("doctor: %d failed", failed)
	}

	return nil
}

func printDoctorFindings(w io.Writer, findings []doctor.Finding) {
	for _, f := range findings {
		_, _ = fmt.Fprintln(w, renderFinding(f))
	}
}

func printLintFindings(w io.Writer, findings []lint.Finding) {
	for _, f := range findings {
		_, _ = fmt.Fprintf(w, "as-skill: doctor: %-11s %s\n", "lint", f)
	}
}

func setupDoctor(opts doctorOpts, d Deps) (doctorSetup, error) {
	var s doctorSetup

	s.harnessRoot, s.herr = d.Locator.Locate(opts.harnessRoot)
	if s.herr != nil && opts.harnessRoot != "" {
		return s, fmt.Errorf("doctor: --harness-root rejected: %w", s.herr)
	}

	var err error

	s.projectRoot, err = resolveProject(opts.project)
	if err != nil {
		return s, err
	}

	s.lock, err = lockfile.Load(s.projectRoot)
	if err != nil {
		return s, err
	}

	s.filter, err = platformFilter(opts.platforms)
	if err != nil {
		return s, err
	}

	s.entries = doctor.FilterEntries(doctor.SortedEntries(s.lock), s.filter)

	return s, nil
}

func printHarnessNote(w io.Writer, harnessFlag string, herr error) {
	if harnessFlag != "" {
		_, _ = fmt.Fprintf(w,
			"as-skill: doctor: note: harness checkout not found (--harness-root rejected: %v); "+
				"skipping SOURCE-GONE and lint checks\n",
			herr)

		return
	}

	_, _ = fmt.Fprintln(w,
		"as-skill: doctor: note: harness checkout not found; skipping SOURCE-GONE and lint checks")
}

func renderFinding(f doctor.Finding) string {
	width := 11

	prefix := "as-skill: doctor: "
	if f.Severity == doctor.SeverityWarning {
		prefix += "warning: "

		width = 15
		if f.Code == doctor.CannotVerify {
			width = 13
		}
	}

	var b strings.Builder
	b.WriteString(prefix)

	if f.Code != "" {
		fmt.Fprintf(&b, "%-*s ", width, f.Code)
	}

	if f.Entry == "" {
		b.WriteString(f.Msg)

		return b.String()
	}

	b.WriteString(f.Entry)
	b.WriteString(" — ")
	b.WriteString(f.Msg)

	return b.String()
}
