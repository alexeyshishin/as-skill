package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/doctor"
	"github.com/alexeyshishin/as-skill/tools/internal/lint"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
)

type doctorSetup struct {
	harnessRoot string
	herr        error
	projectRoot string
	lock        *lockfile.Lockfile
	entries     []lockfile.Entry
}

func runDoctor(args []string, d Deps) error {
	ios := d.IO

	opts, err := parseDoctorArgs(args)
	if err != nil {
		return err
	}

	setup, err := setupDoctor(opts, d)
	if err != nil {
		return err
	}

	res, rerr := doctor.Run(doctor.Input{
		ProjectRoot: setup.projectRoot,
		HarnessRoot: setup.harnessRoot,
		HarnessOK:   setup.herr == nil,
		Lock:        setup.lock,
		Entries:     setup.entries,
	})
	printDoctorFindings(ios.Stdout(), res.Findings)

	if rerr != nil {
		return rerr
	}

	checked, failed := res.Checked, res.Failed

	if setup.herr == nil {
		lres := lint.Harness(setup.harnessRoot)
		printLintFindings(ios.Stdout(), lres.Findings)

		checked += lres.Checked
		failed += lres.Failed
	}

	return doctorSummary(ios.Stdout(), checked, failed)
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

	filter, err := platformFilter(opts.platforms)
	if err != nil {
		return s, err
	}

	s.entries = doctor.FilterEntries(doctor.SortedEntries(s.lock), filter)
	doctor.PrintEntryTable(d.IO.Stdout(), s.entries, doctor.EntryHealth)

	if s.herr != nil {
		printHarnessNote(d.IO.Stdout(), opts.harnessRoot, s.herr)
	}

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
