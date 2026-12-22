package cli

import (
	"cmp"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/alexeyshishin/as-skill/tools/internal/doctor"
	"github.com/alexeyshishin/as-skill/tools/internal/install"
	"github.com/alexeyshishin/as-skill/tools/internal/iostreams"
	"github.com/alexeyshishin/as-skill/tools/internal/lint"
	"github.com/alexeyshishin/as-skill/tools/internal/lockfile"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

const (
	keyDiff    = "d"
	keyRefresh = "r"
	keyDedupe  = "f"

	rankPath      = 1
	rankPlatforms = 2
	rankDomain    = 3
	rankKind      = 4
	rankMode      = 5
)

type doctorUI interface {
	prompt.Boarder
	prompt.Pager
}

type doctorTUI struct {
	ui     doctorUI
	setup  doctorSetup
	lint   []prompt.Detail
	notes  []prompt.Detail
	rows   []doctor.Row
	cursor int
	status []string

	backOut bool
}

func doctorDialog(pr prompt.Prompter, setup doctorSetup, backOut bool) error {
	ui, ok := pr.(doctorUI)
	if !ok {
		return errors.New("doctor: this prompter cannot show the table")
	}

	t := &doctorTUI{ui: ui, setup: setup, lint: lintNotes(setup), backOut: backOut}

	for {
		if err := t.load(); err != nil {
			return err
		}

		done, err := t.step()
		if done || err != nil {
			return err
		}
	}
}

func isQuit(err error) bool {
	return errors.Is(err, prompt.ErrAborted) || errors.Is(err, prompt.ErrBack)
}

func (t *doctorTUI) step() (bool, error) {
	choice, err := t.ui.Board("doctor", t.board())
	if t.backOut && errors.Is(err, prompt.ErrBack) {
		return false, err
	}

	if isQuit(err) {
		return true, nil
	}

	if err != nil || choice.Row < 0 || choice.Row >= len(t.rows) {
		return false, err
	}

	t.cursor = choice.Row

	err = t.act(choice.Key, t.rows[choice.Row])
	if isQuit(err) {
		return !errors.Is(err, prompt.ErrBack), nil
	}

	if err != nil {
		t.status = []string{sanitize(choice.Key + ": " + err.Error())}
	}

	return false, nil
}

func lintNotes(setup doctorSetup) []prompt.Detail {
	if setup.herr != nil {
		return []prompt.Detail{{
			Text: "harness checkout not found; SOURCE-GONE, lint, d and r are unavailable", Tone: prompt.ToneWarn,
		}}
	}

	var out []prompt.Detail

	for _, f := range lint.Harness(setup.harnessRoot).Findings {
		out = append(out, prompt.Detail{Title: "lint", Text: sanitize(f.String()), Tone: prompt.ToneWarn})
	}

	return out
}

func (t *doctorTUI) load() error {
	lock, err := lockfile.Load(t.setup.projectRoot)
	if err != nil {
		return err
	}

	t.setup.lock = lock
	t.setup.entries = doctor.FilterEntries(doctor.SortedEntries(lock), t.setup.filter)

	rep, err := doctor.Statuses(t.setup.input())
	if err != nil {
		return err
	}

	t.rows, t.notes = rep.Rows, nil

	for _, n := range rep.Notes {
		t.notes = append(t.notes, prompt.Detail{Title: n.Code, Text: sanitize(n.Msg), Tone: prompt.ToneWarn})
	}

	t.notes = append(t.notes, t.lint...)

	return nil
}

func (t *doctorTUI) board() prompt.Board {
	b := prompt.Board{
		Title: "doctor — " + sanitize(t.setup.projectRoot),
		Columns: []prompt.Column{
			{Title: "STATUS"},
			{Title: "DOMAIN", Rank: rankDomain},
			{Title: "KIND", Rank: rankKind},
			{Title: "NAME"},
			{Title: "MODE", Rank: rankMode},
			{Title: "PLATFORMS", Rank: rankPlatforms},
			{Title: "PATH", Rank: rankPath},
		},
		Notes: t.notes,
		Keys: []prompt.Hint{
			{Key: keyDiff, Label: "diff"}, {Key: keyRefresh, Label: "refresh"}, {Key: keyDedupe, Label: "dedupe"},
		},
		Cursor: t.cursor,
		Status: t.status,
		Back:   t.backOut,
	}

	for i := range t.rows {
		b.Rows = append(b.Rows, t.boardRow(t.rows[i]))
	}

	return b
}

func statusTone(status string) prompt.Tone {
	switch status {
	case doctor.HealthOK:
		return prompt.ToneGood
	case doctor.CannotVerify, doctor.DuplicateSkill:
		return prompt.ToneWarn
	}

	return prompt.ToneBad
}

func (t *doctorTUI) rel(path string) string {
	rel, err := filepath.Rel(t.setup.projectRoot, path)
	if err != nil {
		return path
	}

	return rel
}

func (t *doctorTUI) rowCells(r doctor.Row) []string {
	var domain, kind, name, mode, path string

	switch {
	case r.Entry != nil:
		domain, kind, name = r.Entry.Domain, string(r.Entry.Kind), r.Entry.Name
		mode, path = string(r.Entry.Mode), t.rel(r.Path)
	case r.Status == doctor.DuplicateSkill:
		kind, name, path = string(lockfile.KindSkills), r.Skill, strings.Join(r.Dirs, ", ")
	default:
		name, path = filepath.Base(r.Path), t.rel(r.Path)
	}

	cells := []string{r.Status, domain, kind, name, mode, strings.Join(r.Platforms, ","), path}
	for i := range cells {
		cells[i] = sanitize(cells[i])
	}

	return cells
}

func (t *doctorTUI) boardRow(r doctor.Row) prompt.BoardRow {
	detail := []prompt.Detail{{Title: "flags", Text: strings.Join(r.Flags, ", "), Tone: statusTone(r.Status)}}
	if len(r.Flags) == 0 {
		detail[0].Text = "none"
	}

	for _, m := range r.Messages {
		detail = append(detail, prompt.Detail{Text: sanitize(m)})
	}

	if r.Path != "" {
		detail = append(detail, prompt.Detail{Title: "path", Text: sanitize(r.Path)})
	}

	if r.Entry != nil && r.Entry.Mode != lockfile.ModeBlock && r.Entry.Source != "" {
		detail = append(detail, prompt.Detail{Title: "source", Text: sanitize(r.Entry.Source)})
	}

	return prompt.BoardRow{Cells: t.rowCells(r), Tone: statusTone(r.Status), Detail: detail}
}

func (t *doctorTUI) act(key string, picked doctor.Row) error {
	row, err := t.reread(picked)
	if err != nil {
		return err
	}

	t.status = nil

	switch key {
	case keyDiff:
		return t.diff(row)
	case keyRefresh:
		return t.refresh(row)
	case keyDedupe:
		return t.dedupe(row)
	}

	return nil
}

func findRow(rows []doctor.Row, want doctor.Row) (doctor.Row, bool) {
	for i := range rows {
		if rowID(rows[i]) == rowID(want) {
			return rows[i], true
		}
	}

	return doctor.Row{}, false
}

func rowID(r doctor.Row) string {
	if e := r.Entry; e != nil {
		return strings.Join([]string{e.Domain, string(e.Kind), e.Name, e.Path}, "\x00")
	}

	return r.Skill + "\x00" + r.Path
}

func rowLabel(r doctor.Row) string {
	if e := r.Entry; e != nil {
		return sanitize(fmt.Sprintf("%s/%s/%s", e.Domain, e.Kind, e.Name))
	}

	return sanitize(cmp.Or(r.Skill, filepath.Base(r.Path)))
}

func checkComparable(r doctor.Row) error {
	switch {
	case r.Status == doctor.DuplicateSkill:
		return errors.New("duplicate rows support only f")
	case r.Entry == nil:
		return errors.New("untracked path: there is no lockfile row for it")
	case r.Entry.Mode == lockfile.ModeLink:
		return errors.New("link row: the project file is the harness source itself")
	case r.Entry.Mode == lockfile.ModeBlock:
		return errors.New("managed AGENTS.md block: rerun add")
	}

	return nil
}

func (t *doctorTUI) installer(ios *iostreams.IOStreams) *install.Installer {
	root := t.setup.harnessRoot
	if t.setup.herr != nil {
		root = ""
	}

	return &install.Installer{
		HarnessRoot: root,
		ProjectRoot: t.setup.projectRoot,
		Lock:        t.setup.lock,
		Reporter:    install.Reporter{IO: ios},
	}
}

func (t *doctorTUI) diff(r doctor.Row) error {
	if err := checkComparable(r); err != nil {
		return err
	}

	changes, err := t.installer(nil).Changes(*r.Entry)
	if err != nil {
		return err
	}

	if len(changes) == 0 {
		t.status = []string{rowLabel(r) + ": no differences from the harness"}

		return nil
	}

	_, err = t.ui.Page("doctor:diff", prompt.Page{
		Title: "diff " + rowLabel(r), Lines: t.diffLines(changes),
	})
	if errors.Is(err, prompt.ErrBack) {
		return nil
	}

	return err
}
