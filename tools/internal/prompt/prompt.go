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
}

var ErrAborted = errors.New("aborted")

var ErrBack = errors.New("back")

var (
	isTerminal = func(fd uintptr) bool {
		return isatty.IsTerminal(fd) || isatty.IsCygwinTerminal(fd)
	}
	getenv = os.Getenv
)

func IsInteractive() bool {
	if getenv("CI") != "" || getenv("TERM") == "dumb" {
		return false
	}
	return isTerminal(os.Stdin.Fd()) && isTerminal(os.Stderr.Fd())
}
