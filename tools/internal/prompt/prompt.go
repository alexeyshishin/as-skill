package prompt

import (
	"errors"
	"io"
	"os"

	"github.com/mattn/go-isatty"
)

type Tone int

const (
	ToneNone Tone = iota
	ToneGood
	ToneWarn
	ToneBad
)

type Option struct {
	Value, Label string
	Hint, Tag    string
	Selected     bool
	Tone         Tone
	Weight       int
	Drawer       *Drawer
}

type Drawer struct {
	Details  []Detail
	Meta     string
	Env      []Detail
	Sections []Section
	Peeks    []Peek
}

type Section struct {
	Title, Strip string
	Items        []Entry
}

type Entry struct {
	Name, Note string
}

type Peek struct {
	Group, Name, Path string
}

type Detail struct {
	Title, Text string
	Tone        Tone
}

type Budget struct {
	Base, Limit int
}

type Budgeter interface {
	SetBudget(id string, b Budget)
}

func SetBudget(p Prompter, id string, b Budget) {
	if s, ok := p.(Budgeter); ok {
		s.SetBudget(id, b)
	}
}

type Banner struct {
	Tagline  string
	Commands []string
	Try      string
}

type Bannerer interface {
	SetBanner(id string, b Banner)
}

func SetBanner(p Prompter, id string, b Banner) {
	if s, ok := p.(Bannerer); ok {
		s.SetBanner(id, b)
	}
}

type Answer struct {
	Yes, On bool
}

type Toggle struct {
	Label    string
	Lines    []string
	On       bool
	Required string
}

func (o Option) Plain() string {
	s := o.Label
	if o.Hint != "" {
		s += " — " + o.Hint
	}

	if o.Tag != "" {
		s += " [" + o.Tag + "]"
	}

	return s
}

type Noticer interface {
	Notice(msg string)
}

func Notice(p Prompter, msg string) bool {
	n, ok := p.(Noticer)
	if ok {
		n.Notice(msg)
	}

	return ok
}

func Close(p Prompter) {
	if c, ok := p.(io.Closer); ok {
		_ = c.Close()
	}
}

type Column struct {
	Title string
	Rank  int
}

type BoardRow struct {
	Cells  []string
	Tone   Tone
	Detail []Detail
}

type Hint struct {
	Key, Label string
}

type Board struct {
	Title   string
	Columns []Column
	Rows    []BoardRow
	Notes   []Detail
	Keys    []Hint
	Cursor  int
	Status  []string
	Back    bool
}

type BoardChoice struct {
	Key string
	Row int
}

type Boarder interface {
	Board(id string, b Board) (BoardChoice, error)
}

type PageLine struct {
	Text string
	Tone Tone
}

type Page struct {
	Title  string
	Lines  []PageLine
	Ask    string
	Toggle *Toggle
}

type TreeNode struct {
	Value, Label string
	Hint, Tag    string
	Parent       string
	Fixed        bool
	Tone         Tone
}

type Tree struct {
	Nodes     []TreeNode
	Unchecked []string
	Toggle    string
	Preview   func(unchecked []string) []PageLine
	Validate  func(unchecked []string) error
}

type Treer interface {
	Tree(id, title string, t Tree) ([]string, error)
}

type Pager interface {
	Page(id string, p Page) (bool, error)
}

type Prompter interface {
	Input(id, title, def string, validate func(string) error) (string, error)
	MultiSelect(id, title string, opts []Option, validate func([]string) error) ([]string, error)
	MultiSelectOptional(id, title string, opts []Option) ([]string, error)
	Select(id, title string, opts []Option, def string) (string, error)
	Confirm(id, title, desc string, def bool) (bool, error)
	ConfirmToggle(id, title, desc string, t Toggle) (Answer, error)
}

var ErrAborted = errors.New("aborted")

var ErrBack = errors.New("back")

type terminalEnv struct {
	isTerminal func(fd uintptr) bool
	getenv     func(string) string
}

func isTTY(fd uintptr) bool {
	return isatty.IsTerminal(fd) || isatty.IsCygwinTerminal(fd)
}

func IsInteractive() bool {
	return interactive(terminalEnv{isTerminal: isTTY, getenv: os.Getenv})
}

func interactive(e terminalEnv) bool {
	if e.getenv("CI") != "" || e.getenv("TERM") == "dumb" {
		return false
	}

	return e.isTerminal(os.Stdin.Fd()) && e.isTerminal(os.Stderr.Fd())
}
