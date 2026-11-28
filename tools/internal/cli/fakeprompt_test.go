package cli

import (
	"reflect"
	"testing"

	"claude-harness/tools/internal/prompt"
)

func testDeps() Deps { return Deps{Interactive: func() bool { return false }} }

func runCLI(args []string) error { return Dispatch(args, testDeps()) }

type fakePrompt struct {
	t        *testing.T
	answers  map[string]any
	asked    []string
	options  map[string][]prompt.Option
	validate map[string]func([]string) error
	summary  string
	history  map[string][][]string
	descs    map[string]string
	confDef  map[string]bool
	selDef   map[string]string
	titles   map[string]string
}

func newFake(t *testing.T, answers map[string]any) *fakePrompt {
	return &fakePrompt{
		t: t, answers: answers, options: map[string][]prompt.Option{}, validate: map[string]func([]string) error{},
		descs: map[string]string{}, confDef: map[string]bool{}, selDef: map[string]string{}, titles: map[string]string{},
	}
}

func enableDialog(t *testing.T, fp *fakePrompt) Deps {
	t.Helper()
	return Deps{Interactive: func() bool { return true }, Prompter: func() prompt.Prompter { return fp }}
}

type seq []any

func (f *fakePrompt) answer(id string) any {
	f.t.Helper()
	f.asked = append(f.asked, id)
	a, ok := f.answers[id]
	if !ok {
		f.t.Fatalf("unexpected prompt id %q (asked so far: %v)", id, f.asked)
	}
	if q, ok := a.(seq); ok {
		if len(q) == 0 {
			f.t.Fatalf("scripted answers for %q exhausted", id)
		}
		a = q[0]
		f.answers[id] = q[1:]
	}
	return a
}

func (f *fakePrompt) Input(id, title, def string, validate func(string) error) (string, error) {
	a := f.answer(id)
	f.titles[id] = title
	if err, ok := a.(error); ok {
		return "", err
	}
	return a.(string), nil
}

func (f *fakePrompt) MultiSelect(id, title string, opts []prompt.Option, validate func([]string) error) ([]string, error) {
	a := f.answer(id)
	f.titles[id] = title
	f.options[id] = opts
	f.validate[id] = validate
	f.record(id, opts)
	if err, ok := a.(error); ok {
		return nil, err
	}
	return a.([]string), nil
}

func (f *fakePrompt) MultiSelectOptional(id, title string, opts []prompt.Option) ([]string, error) {
	return f.MultiSelect(id, title, opts, nil)
}

func (f *fakePrompt) Select(id, title string, opts []prompt.Option, def string) (string, error) {
	a := f.answer(id)
	f.titles[id] = title
	f.options[id] = opts
	f.selDef[id] = def
	f.record(id, opts)
	if err, ok := a.(error); ok {
		return "", err
	}
	return a.(string), nil
}

func (f *fakePrompt) Confirm(id, title, desc string, def bool) (bool, error) {
	a := f.answer(id)
	f.titles[id] = title
	f.descs[id] = desc
	f.confDef[id] = def
	if id == "confirm" {
		f.summary = desc
	}
	if err, ok := a.(error); ok {
		return false, err
	}
	return a.(bool), nil
}

func (f *fakePrompt) wantAsked(want ...string) {
	f.t.Helper()
	if !reflect.DeepEqual(f.asked, want) {
		f.t.Fatalf("asked %v, want %v", f.asked, want)
	}
}

func (f *fakePrompt) labelOf(id, value string) string {
	for _, o := range f.options[id] {
		if o.Value == value {
			return o.Plain()
		}
	}
	return ""
}

func (f *fakePrompt) toneOf(id, value string) prompt.Tone {
	for _, o := range f.options[id] {
		if o.Value == value {
			return o.Tone
		}
	}
	return prompt.ToneNone
}

func (f *fakePrompt) selected(id string) []string {
	var out []string
	for _, o := range f.options[id] {
		if o.Selected {
			out = append(out, o.Value)
		}
	}
	return out
}

func (f *fakePrompt) record(id string, opts []prompt.Option) {
	if f.history == nil {
		f.history = map[string][][]string{}
	}
	var sel []string
	for _, o := range opts {
		if o.Selected {
			sel = append(sel, o.Value)
		}
	}
	f.history[id] = append(f.history[id], sel)
}
