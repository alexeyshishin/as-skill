package iostreams

import (
	"bytes"
	"io"
	"os"
)

type IOStreams struct {
	In  io.Reader
	Out io.Writer
	Err io.Writer
}

type lazyWriter struct{ target func() io.Writer }

func (w lazyWriter) Write(p []byte) (int, error) { return w.target().Write(p) }

func currentStdout() io.Writer { return os.Stdout }

func currentStderr() io.Writer { return os.Stderr }

type stdin struct{}

func (stdin) Read(p []byte) (int, error) { return os.Stdin.Read(p) }

func Std() *IOStreams {
	return &IOStreams{In: stdin{}, Out: lazyWriter{currentStdout}, Err: lazyWriter{currentStderr}}
}

type Buffers struct {
	IO  *IOStreams
	Out *bytes.Buffer
	Err *bytes.Buffer
}

func Test() Buffers {
	out, errb := &bytes.Buffer{}, &bytes.Buffer{}

	return Buffers{IO: &IOStreams{In: &bytes.Buffer{}, Out: out, Err: errb}, Out: out, Err: errb}
}

func (s *IOStreams) Stdout() io.Writer {
	if s == nil || s.Out == nil {
		return lazyWriter{currentStdout}
	}

	return s.Out
}

func (s *IOStreams) Stderr() io.Writer {
	if s == nil || s.Err == nil {
		return lazyWriter{currentStderr}
	}

	return s.Err
}

func (s *IOStreams) Stdin() io.Reader {
	if s == nil || s.In == nil {
		return stdin{}
	}

	return s.In
}
