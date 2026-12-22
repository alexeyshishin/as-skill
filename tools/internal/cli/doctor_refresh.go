package cli

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/doctor"
	"github.com/alexeyshishin/as-skill/tools/internal/install"
	"github.com/alexeyshishin/as-skill/tools/internal/iostreams"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

func refreshable(r doctor.Row) error {
	switch {
	case r.Has(doctor.HealthDrifted) || r.Has(doctor.HealthStale):
		return nil
	case r.Has(doctor.HealthMissing):
		return errors.New("restoring a missing row is not supported; rerun add")
	}

	return errors.New("nothing to refresh: the row is " + r.Status)
}

func (t *doctorTUI) planRefresh(r doctor.Row) ([]install.Change, error) {
	if err := checkComparable(r); err != nil {
		return nil, err
	}

	changes, err := t.installer(nil).Changes(*r.Entry)
	if err != nil {
		return nil, err
	}

	return changes, refreshable(r)
}

func (t *doctorTUI) changeList(changes []install.Change) []prompt.PageLine {
	if len(changes) == 0 {
		return []prompt.PageLine{{Text: "no file content changes; only the lockfile record is updated"}}
	}

	out := []prompt.PageLine{{Text: "files that will change or be deleted:"}}

	for i := range changes {
		tone := prompt.ToneNone
		if changes[i].Kind == install.ChangeDelete {
			tone = prompt.ToneBad
		}

		text := fmt.Sprintf("  %-6s %s", changes[i].Kind, sanitize(t.rel(changes[i].Path)))
		out = append(out, prompt.PageLine{Text: text, Tone: tone})
	}

	return out
}

func (t *doctorTUI) confirm(id, title, ask string, lines []prompt.PageLine) (bool, error) {
	yes, err := t.ui.Page(id, prompt.Page{Title: title, Lines: lines, Ask: ask})
	if errors.Is(err, prompt.ErrBack) {
		return false, nil
	}

	return yes, err
}

func (t *doctorTUI) confirmRefresh(r doctor.Row, changes []install.Change) (bool, error) {
	var lines []prompt.PageLine

	if r.Has(doctor.HealthDrifted) {
		lines = append(lines, prompt.PageLine{
			Text: "local edits will be lost: the files on disk differ from the recorded hash", Tone: prompt.ToneBad,
		})
	}

	lines = append(lines, t.changeList(changes)...)

	return t.confirm("doctor:refresh", "refresh "+rowLabel(r), "Refresh this row?", lines)
}

func sameChanges(a, b []install.Change) bool {
	return slices.EqualFunc(a, b, func(x, y install.Change) bool {
		return x.Path == y.Path && x.Kind == y.Kind && x.OldSize == y.OldSize && x.NewSize == y.NewSize &&
			bytes.Equal(x.Old, y.Old) && bytes.Equal(x.New, y.New)
	})
}

func (t *doctorTUI) refresh(r doctor.Row) error {
	changes, err := t.planRefresh(r)
	if err != nil {
		return err
	}

	yes, err := t.confirmRefresh(r, changes)
	if err != nil {
		return err
	}

	if !yes {
		t.status = []string{rowLabel(r) + ": not refreshed"}

		return nil
	}

	fresh, err := t.reread(r)
	if err != nil {
		return err
	}

	again, err := t.planRefresh(fresh)
	if err != nil {
		return err
	}

	if !sameChanges(changes, again) || fresh.Has(doctor.HealthDrifted) != r.Has(doctor.HealthDrifted) {
		return errors.New("files changed while you were reading the list; press the key again")
	}

	return t.write(func(in *install.Installer) error { return in.Refresh(*fresh.Entry) })
}

func (t *doctorTUI) reread(r doctor.Row) (doctor.Row, error) {
	if err := t.load(); err != nil {
		return doctor.Row{}, err
	}

	row, ok := findRow(t.rows, r)
	if !ok {
		return doctor.Row{}, errors.New("the project changed since the table was drawn; try again")
	}

	return row, nil
}

func (t *doctorTUI) write(action func(*install.Installer) error) error {
	var out bytes.Buffer

	in := t.installer(&iostreams.IOStreams{In: strings.NewReader(""), Out: &out, Err: &out})

	before := slices.Clone(in.Lock.Entries)

	err := action(in)
	if err == nil || !reflect.DeepEqual(before, in.Lock.Entries) {
		err = errors.Join(err, in.Lock.Save(t.setup.projectRoot))
	}

	t.status = nil
	if err != nil {
		t.status = []string{sanitize(err.Error())}
	}

	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line != "" {
			t.status = append(t.status, sanitize(line))
		}
	}

	return nil
}
