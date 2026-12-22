package install

import (
	"io"

	"github.com/alexeyshishin/as-skill/tools/internal/iostreams"
)

type Reporter struct {
	IO *iostreams.IOStreams
}

func (r Reporter) Stdout() io.Writer { return r.IO.Stdout() }

func (r Reporter) Stderr() io.Writer { return r.IO.Stderr() }
