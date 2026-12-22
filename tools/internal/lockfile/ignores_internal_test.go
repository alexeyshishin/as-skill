package lockfile

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestIgnoresRoundTripAndOmitEmpty(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	lf := &Lockfile{Entries: []Entry{{Domain: "d", Kind: KindSkills, Name: "n", Mode: ModeLink, Path: "/x"}}}

	if err := lf.Save(dir); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(Path(dir))
	if err != nil {
		t.Fatal(err)
	}

	if strings.Contains(string(raw), "ignores") {
		t.Fatalf("empty ignores serialised:\n%s", raw)
	}

	lf.RecordIgnores([]string{"/.claude", "/.claude", "/.as-skill"})

	if err = lf.Save(dir); err != nil {
		t.Fatal(err)
	}

	got, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}

	if want := []string{"/.claude", "/.as-skill"}; !reflect.DeepEqual(got.Ignores, want) {
		t.Fatalf("got %v want %v", got.Ignores, want)
	}

	cl := got.Clone()
	got.ForgetIgnores([]string{"/.claude"})

	if len(cl.Ignores) != 2 || len(got.Ignores) != 1 {
		t.Fatalf("clone aliases the original: %v %v", cl.Ignores, got.Ignores)
	}
}
