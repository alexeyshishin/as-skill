package iostreams

import (
	"bytes"
	"io"
	"os"
	"testing"
)

func TestLazyWriterResolvesTargetOnEveryWrite(t *testing.T) {
	t.Parallel()

	var first, second bytes.Buffer

	current := &first
	w := lazyWriter{target: func() io.Writer { return current }}

	_, _ = w.Write([]byte("one"))
	current = &second
	_, _ = w.Write([]byte("two"))

	if first.String() != "one" || second.String() != "two" {
		t.Fatalf("first = %q, second = %q", first.String(), second.String())
	}
}

func TestStdAndZeroValueUseProcessStreams(t *testing.T) {
	t.Parallel()

	var (
		zero    IOStreams
		missing *IOStreams
	)

	for _, s := range []*IOStreams{Std(), &zero, missing} {
		out, ok := s.Stdout().(lazyWriter)
		if !ok || out.target() != os.Stdout {
			t.Fatalf("stdout = %#v", s.Stdout())
		}

		errw, ok := s.Stderr().(lazyWriter)
		if !ok || errw.target() != os.Stderr {
			t.Fatalf("stderr = %#v", s.Stderr())
		}

		if s.Stdin() == nil {
			t.Fatal("nil stdin")
		}
	}
}

func TestTestBuffersSeparate(t *testing.T) {
	t.Parallel()

	sBufs := Test()
	s, out, errb := sBufs.IO, sBufs.Out, sBufs.Err
	_, _ = s.Stdout().Write([]byte("o"))
	_, _ = s.Stderr().Write([]byte("e"))

	if out.String() != "o" || errb.String() != "e" {
		t.Fatalf("out=%q err=%q", out, errb)
	}
}
