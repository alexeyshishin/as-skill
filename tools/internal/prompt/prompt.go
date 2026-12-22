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
	Details []Detail
	Peeks   []Peek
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

func Close(p Prompter) {
	if c, ok := p.(io.Closer); ok {
		_ = c.Close()
	}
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
