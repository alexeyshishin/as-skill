package install

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestApplySwapsRestoresEveryDestinationOnFailure(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	write := func(path, body string) {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	var swaps []*swap

	for i := range 3 {
		dir, err := os.MkdirTemp(root, stagePattern)
		if err != nil {
			t.Fatal(err)
		}

		s := &swap{
			dst:    filepath.Join(root, strconv.Itoa(i)),
			dir:    dir,
			staged: filepath.Join(dir, "new"),
			aside:  filepath.Join(dir, "old"),
		}
		write(s.dst, "old")

		if i != 1 {
			write(s.staged, "new")
		}

		swaps = append(swaps, s)
	}

	if err := applySwaps(swaps); err == nil {
		t.Fatal("a missing staged file must fail the swap")
	}

	dropStages(swaps)

	for _, s := range swaps {
		if got, err := os.ReadFile(s.dst); err != nil || string(got) != "old" {
			t.Errorf("%s not restored: %q %v", s.dst, got, err)
		}
	}

	if left, err := filepath.Glob(filepath.Join(root, stagePattern)); err != nil || len(left) != 0 {
		t.Errorf("stage dirs left: %v %v", left, err)
	}
}
