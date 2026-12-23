package tui

import (
	"errors"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
)

const maxListRows = 10

type kind int

const (
	kindInput kind = iota
	kindMulti
	kindSelect
	kindConfirm
	kindBoard
	kindPage
	kindTree
)

type crumb struct{ id, label, value string }

type result struct {
	values []string
	text   string
	yes    bool
	on     bool
	row    int
	back   bool
	abort  bool
}

type screen struct {
	kind     kind
	id       string
	title    string
	desc     string
	notice   string
	opts     []prompt.Option
	cursor   int
	off      int
	checked  []bool
	pre      bool
	vMulti   func([]string) error
	vInput   func(string) error
	input    textinput.Model
	complete bool
	matches  []string
	open     bool
	msel     int
	moff     int
	err      string
	toggle   *prompt.Toggle
	budget   *prompt.Budget
	focus    bool
	pick     int
	reader   *reader
	board    *prompt.Board
	page     *page
	tree     *treeState
	banner   *prompt.Banner
}

type showMsg struct {
	s      *screen
	crumbs []crumb
	reply  chan result
}

type tuiPrompter struct {
	in     io.Reader
	out    io.Writer
	prog   *tea.Program
	exited chan struct{}
	runErr error
	crumbs []crumb

	budgets map[string]prompt.Budget
	banners map[string]prompt.Banner
	notice  string
}

func New() prompt.Prompter { return &tuiPrompter{out: os.Stderr} }

func (p *tuiPrompter) writer() io.Writer {
	if p.out != nil {
		return p.out
	}

	return os.Stderr
}

func (p *tuiPrompter) start() {
	if p.prog != nil {
		return
	}

	m := &app{th: newTheme(lipgloss.NewRenderer(p.writer()))}

	opts := []tea.ProgramOption{tea.WithOutput(p.writer()), tea.WithAltScreen()}
	if p.in != nil {
		opts = append(opts, tea.WithInput(p.in))
	}

	prog := tea.NewProgram(m, opts...)
	exited := make(chan struct{})

	p.prog, p.exited, p.runErr = prog, exited, nil
	go func() {
		_, err := prog.Run()
		p.runErr = err

		close(exited)
	}()
}

func (p *tuiPrompter) Close() error {
	if p.prog == nil {
		return nil
	}

	p.prog.Quit()
	<-p.exited
	p.prog = nil
	p.crumbs = nil

	return nil
}

func (p *tuiPrompter) SetBudget(id string, b prompt.Budget) {
	if p.budgets == nil {
		p.budgets = map[string]prompt.Budget{}
	}

	p.budgets[id] = b
}

func (p *tuiPrompter) SetBanner(id string, b prompt.Banner) {
	if p.banners == nil {
		p.banners = map[string]prompt.Banner{}
	}

	p.banners[id] = b
}

func (p *tuiPrompter) truncate(id string) {
	for i, c := range p.crumbs {
		if c.id == id {
			p.crumbs = p.crumbs[:i]

			return
		}
	}
}

func (p *tuiPrompter) Notice(msg string) { p.notice = msg }

func (p *tuiPrompter) ask(s *screen) (result, error) {
	p.start()
	s.notice, p.notice = p.notice, ""
	p.truncate(s.id)

	reply := make(chan result, 1)
	p.prog.Send(showMsg{s: s, crumbs: append([]crumb(nil), p.crumbs...), reply: reply})

	var r result
	select {
	case r = <-reply:
	case <-p.exited:
		select {
		case r = <-reply:
		default:
			if p.runErr != nil && !errors.Is(p.runErr, tea.ErrProgramKilled) {
				return result{}, p.runErr
			}

			return result{}, prompt.ErrAborted
		}
	}

	switch {
	case r.back:
		return r, prompt.ErrBack
	case r.abort:
		return r, prompt.ErrAborted
	}

	return r, nil
}

func (p *tuiPrompter) record(id, value string) {
	if value == "" || strings.Contains(id, ":") {
		return
	}

	switch id {
	case "confirm", "customize", "overwrite":
		return
	}

	p.crumbs = append(p.crumbs, crumb{id: id, label: id, value: value})
}

func newInput(def string) textinput.Model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Cursor.SetMode(cursor.CursorStatic)
	ti.SetValue(def)
	ti.CursorEnd()
	ti.Focus()

	return ti
}

func (p *tuiPrompter) Input(id, title, def string, validate func(string) error) (string, error) {
	s := &screen{
		kind: kindInput, id: id, title: title, vInput: validate,
		complete: id == "project", msel: -1, input: newInput(def),
	}

	r, err := p.ask(s)
	if err != nil {
		return "", err
	}

	p.record(id, shortHome(r.text))

	return r.text, nil
}

func (p *tuiPrompter) MultiSelect(
	id, title string, opts []prompt.Option, validate func([]string) error,
) ([]string, error) {
	return p.multi(id, title, opts, validate, false)
}

func (p *tuiPrompter) MultiSelectOptional(id, title string, opts []prompt.Option) ([]string, error) {
	return p.multi(id, title, opts, nil, true)
}

func (p *tuiPrompter) multi(
	id, title string, opts []prompt.Option, validate func([]string) error, optional bool,
) ([]string, error) {
	s := &screen{
		kind: kindMulti, id: id, title: title, opts: opts, vMulti: validate,
		pre: optional, checked: make([]bool, len(opts)),
	}
	if b, ok := p.budgets[id]; ok {
		s.budget = &b
	}

	for i, o := range opts {
		s.checked[i] = o.Selected
		if o.Selected {
			s.pre = true
		}
	}

	r, err := p.ask(s)
	if err != nil {
		return nil, err
	}

	p.record(id, labelsOf(opts, r.values))

	return r.values, nil
}

func (p *tuiPrompter) Select(id, title string, opts []prompt.Option, def string) (string, error) {
	s := &screen{kind: kindSelect, id: id, title: title, opts: opts}
	if b, ok := p.banners[id]; ok {
		s.banner = &b
	}

	for i, o := range opts {
		if o.Value == def {
			s.cursor = i

			break
		}
	}

	r, err := p.ask(s)
	if err != nil {
		return "", err
	}

	p.record(id, labelsOf(opts, r.values))

	return r.values[0], nil
}

func (p *tuiPrompter) Confirm(id, title, desc string, def bool) (bool, error) {
	s := confirmScreen(id, title, desc)
	if !def {
		s.cursor = 1
	}

	r, err := p.ask(s)
	if err != nil {
		return false, err
	}

	return r.yes, nil
}

func confirmScreen(id, title, desc string) *screen {
	return &screen{
		kind: kindConfirm, id: id, title: title, desc: desc,
		opts: []prompt.Option{{Value: "yes", Label: "Yes"}, {Value: "no", Label: "No"}},
	}
}

func (p *tuiPrompter) ConfirmToggle(id, title, desc string, t prompt.Toggle) (prompt.Answer, error) {
	s := confirmScreen(id, title, desc)
	s.toggle = &t

	r, err := p.ask(s)

	return prompt.Answer{Yes: r.yes, On: r.on}, err
}

func (p *tuiPrompter) Board(id string, b prompt.Board) (prompt.BoardChoice, error) {
	s := &screen{kind: kindBoard, id: id, board: &b, cursor: max(min(b.Cursor, len(b.Rows)-1), 0)}

	r, err := p.ask(s)

	return prompt.BoardChoice{Key: r.text, Row: r.row}, err
}

func (p *tuiPrompter) Tree(id, title string, t prompt.Tree) ([]string, error) {
	r, err := p.ask(newTreeScreen(id, title, t))
	if err != nil {
		return nil, err
	}

	return r.values, nil
}

func (p *tuiPrompter) Page(id string, pg prompt.Page) (bool, error) {
	r, err := p.ask(&screen{kind: kindPage, id: id, page: &page{Page: pg}})

	return r.yes, err
}

func labelsOf(opts []prompt.Option, values []string) string {
	var out []string

	for _, v := range values {
		for _, o := range opts {
			if o.Value == v {
				out = append(out, o.Label)

				break
			}
		}
	}

	return strings.Join(out, ", ")
}

func shortHome(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}

	if path == home {
		return "~"
	}

	if strings.HasPrefix(path, home+string(os.PathSeparator)) {
		return "~" + path[len(home):]
	}

	return path
}
