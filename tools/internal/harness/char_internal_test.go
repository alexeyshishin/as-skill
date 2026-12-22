package harness

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

var updateChar = flag.Bool("update-char", false, "rewrite characterization golden")

var manifestSynthetic = map[string]string{
	"empty":           "",
	"name-only":       "name: x\n",
	"missing-name":    "description: d\n",
	"crlf":            "name: x\r\ndescription: d\r\nrequires_env:\r\n  - A\r\n  - B\r\ntargets:\r\n  rules: ${CLAUDE_HOME}/rules\r\n",
	"inline-list":     "name: x\nrequires_env: [A, B]\nrequires_bin: []\n",
	"block-list":      "name: x\nrequires_env:\n  - A\n  - B\nrequires_bin:\n  - git\n",
	"quoted":          "name: \"x\"\ndescription: 'it''s'\ntargets:\n  rules: \"${CLAUDE_HOME}/rules\"\n",
	"trailing-cmt":    "name: x # c\ndescription: d # c\n",
	"colon-desc":      "name: x\ndescription: a: b\n",
	"dup-key":         "name: x\nname: y\n",
	"tab-targets":     "name: x\ntargets:\n\trules: r\n",
	"targets-blank":   "name: x\ntargets:\n  rules: r\n\n  skills: s\n",
	"targets-nocolon": "name: x\ntargets:\n  junk\n  rules: r\n",
	"unknown-key":     "name: x\nfoo: bar\nbaz:\n  - 1\n",
	"block-scalar":    "name: x\ndescription: >\n  a\n  b\n",
	"indented-top":    "  name: x\n",
	"list-no-dash":    "name: x\nrequires_env:\n  A\n",
	"empty-name":      "name:\n",
	"comments-only":   "# c\n# d\n",
	"bad-line":        "name: x\n!!!\n",
	"nested-target":   "name: x\ntargets:\n  rules:\n    deep: v\n",
}

func charManifestResult(data []byte) string {
	f := filepath.Join(os.TempDir(), fmt.Sprintf("char-%d-manifest.yaml", os.Getpid()))
	defer func() { _ = os.Remove(f) }()

	if err := os.WriteFile(f, data, 0o644); err != nil {
		return "WRITE ERR " + err.Error()
	}

	m, err := ParseManifest(f)
	if err != nil {
		return "ERR " + strings.ReplaceAll(err.Error(), f, "<path>")
	}

	b, _ := json.Marshal(m)

	return string(b)
}

func TestParseManifestRealFiles(t *testing.T) {
	t.Parallel()

	manifests, _ := filepath.Glob("../../../domains/*/manifest.yaml")
	if len(manifests) == 0 {
		t.Fatal("no real manifests found")
	}

	for _, p := range manifests {
		m, err := ParseManifest(p)
		if err != nil {
			t.Errorf("%s: %v", p, err)

			continue
		}

		if dir := filepath.Base(filepath.Dir(p)); m.Name != dir {
			t.Errorf("%s: name %q != %q", p, m.Name, dir)
		}

		if len(m.Targets) == 0 {
			t.Errorf("%s: no targets", p)
		}
	}
}

func TestCharacterizeParseManifest(t *testing.T) {
	t.Parallel()

	got := map[string]string{}
	for k, v := range manifestSynthetic {
		got["syn:"+k] = charManifestResult([]byte(v))
	}

	keys := make([]string, 0, len(got))
	for k := range got {
		keys = append(keys, k)
	}

	sort.Strings(keys)

	var sb strings.Builder
	for _, k := range keys {
		sb.WriteString(k + "\t" + got[k] + "\n")
	}

	golden := filepath.Join("testdata", "manifest_char.golden")

	if *updateChar {
		_ = os.MkdirAll("testdata", 0o755)

		if err := os.WriteFile(golden, []byte(sb.String()), 0o644); err != nil {
			t.Fatal(err)
		}

		return
	}

	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}

	if string(want) != sb.String() {
		wl, gl := strings.Split(string(want), "\n"), strings.Split(sb.String(), "\n")
		for i := 0; i < len(wl) || i < len(gl); i++ {
			var w, g string
			if i < len(wl) {
				w = wl[i]
			}

			if i < len(gl) {
				g = gl[i]
			}

			if w != g {
				t.Errorf("delta:\n old: %s\n new: %s", w, g)
			}
		}
	}
}
