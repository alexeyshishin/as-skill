package cli

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/iostreams"
)

var goldenDir string

var updateGolden = flag.Bool("update", false, "rewrite cli/testdata/golden/*.txt")

func goldenHarness(t *testing.T) string {
	t.Helper()
	h := t.TempDir()
	markHarness(t, h)

	d := func(p ...string) string { return filepath.Join(append([]string{h, "domains"}, p...)...) }
	manifest := func(name, extra string) string {
		return "name: " + name + "\ndescription: " + name + " domain\n" + extra + "\ntargets:\n  rules:  ${CLAUDE_HOME}/rules\n  skills: ${CLAUDE_HOME}/skills\n  agents: ${CLAUDE_HOME}/agents\n"
	}
	writeFile(t, d("alpha", "manifest.yaml"), manifest("alpha", "requires_env: []"), 0o644)
	writeFile(t, d("alpha", "skills", "alpha-one", "SKILL.md"), "---\nname: alpha-one\ndescription: first alpha skill\n---\nbody one\n", 0o644)
	writeFile(t, d("alpha", "skills", "alpha-one", "README.md"), "# alpha-one\n", 0o644)
	writeFile(t, d("alpha", "skills", "alpha-two", "SKILL.md"), "---\nname: alpha-two\ndescription: second alpha skill\n---\nbody two\n", 0o644)
	writeFile(t, d("alpha", "skills", "alpha-two", "README.md"), "# alpha-two\n", 0o644)
	writeFile(t, d("alpha", "agents", "alpha-agent.md"), "---\nname: alpha-agent\ndescription: alpha agent\n---\nagent body\n", 0o644)
	writeFile(t, d("alpha", "agents", "plain.md"), "---\ndescription: agent without name\n---\nplain body\n", 0o644)
	writeFile(t, d("alpha", "rules", "alpha-rule.md"), "# alpha rule\n", 0o644)
	writeFile(t, d("alpha", "hooks", "gate.sh"), "#!/usr/bin/env bash\n# register: Stop\n# platforms: claude,codex,cursor\nexit 0\n", 0o755)
	writeFile(t, d("alpha", "hooks", "claude-only.sh"), "#!/usr/bin/env bash\n# register: SessionEnd\n# platforms: claude\nexit 0\n", 0o755)
	writeFile(t, d("beta", "manifest.yaml"), manifest("beta", "requires_env: []"), 0o644)
	writeFile(t, d("beta", "skills", "beta-one", "SKILL.md"), "---\nname: beta-one\ndescription: beta skill\n---\nbeta body\n", 0o644)
	writeFile(t, d("beta", "agents", "beta-agent.md"), "---\nname: beta-agent\ndescription: beta agent\n---\nbeta agent body\n", 0o644)
	writeFile(t, d("gated", "manifest.yaml"), manifest("gated", "requires_env:\n  - GOLDEN_GATE_VAR"), 0o644)
	writeFile(t, d("gated", "skills", "gated-one", "SKILL.md"), "---\nname: gated-one\ndescription: gated skill\n---\ngated body\n", 0o644)

	return h
}

type gcase struct {
	t     *testing.T
	h, p  string
	out   strings.Builder
	steps int
	deps  Deps
}

func (c *gcase) norm(s string) string {
	home, _ := os.UserHomeDir()

	var pairs []string

	add := func(from, to string) {
		if from == "" {
			return
		}

		pairs = append(pairs, from, to)
		if r, err := filepath.EvalSymlinks(from); err == nil && r != from {
			pairs = append(pairs, r, to)
		}
	}
	add(c.p, "<P>")
	add(c.h, "<H>")
	add(home, "<HOME>")

	s = strings.NewReplacer(pairs...).Replace(s)
	s = reTime.ReplaceAllString(s, "<TIME>")

	return reHash.ReplaceAllString(s, "<SHA256>")
}

func (c *gcase) invoke(args ...string) {
	c.t.Helper()
	backup := c.t.TempDir()
	copyDir(c.t, c.p, backup)

	out, err := runIO(c.t, c.deps, args...)
	if e := os.RemoveAll(c.p); e != nil {
		c.t.Fatal(e)
	}

	if e := os.MkdirAll(c.p, 0o755); e != nil {
		c.t.Fatal(e)
	}

	copyDir(c.t, backup, c.p)

	comb, err2 := runCombined(c.t, c.deps, args...)
	if fmt.Sprint(err) != fmt.Sprint(err2) {
		c.t.Fatalf("passes disagree on result: %v vs %v", err, err2)
	}

	res := "ok"
	if err != nil {
		res = err.Error()
	}

	c.steps++
	fmt.Fprintf(&c.out, "### step %d: %s\n== stdout ==\n%s== stderr ==\n%s== result ==\n%s\n== combined ==\n%s\n",
		c.steps, c.norm(strings.Join(args, " ")), c.norm(out.stdout), c.norm(out.stderr), c.norm(res), c.norm(comb))
}

func (c *gcase) note(s string) {
	fmt.Fprintf(&c.out, "### note\n%s\n\n", c.norm(s))
}

func (c *gcase) std(args ...string) []string {
	return append(args, "-p", c.p, "--harness-root", c.h)
}

func walkable(err error) bool { return err == nil }

func (c *gcase) tree() {
	var lines []string

	_ = filepath.Walk(c.p, func(path string, fi os.FileInfo, err error) error {
		if path == c.p || !walkable(err) {
			return nil
		}

		rel, _ := filepath.Rel(c.p, path)
		if fi.Mode()&os.ModeSymlink != 0 {
			tgt, _ := os.Readlink(path)
			lines = append(lines, rel+" -> "+tgt)
		} else if !fi.IsDir() {
			lines = append(lines, rel)
		}

		return nil
	})
	fmt.Fprintf(&c.out, "### tree\n%s\n", c.norm(strings.Join(lines, "\n")))

	for _, f := range []string{".claude/settings.json", ".codex/hooks.json", ".cursor/hooks.json", ".as-skill/lock.json"} {
		if b, err := os.ReadFile(filepath.Join(c.p, f)); err == nil {
			fmt.Fprintf(&c.out, "### file %s\n%s\n", f, c.norm(string(b)))
		}
	}
}

var (
	reTime = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)`)
	reHash = regexp.MustCompile(`\b[0-9a-f]{64}\b`)
)

func copyDir(t *testing.T, src, dst string) {
	t.Helper()

	err := filepath.Walk(src, func(path string, fi os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		rel, _ := filepath.Rel(src, path)
		to := filepath.Join(dst, rel)

		switch {
		case fi.Mode()&os.ModeSymlink != 0:
			tgt, _ := os.Readlink(path)

			return os.Symlink(tgt, to)
		case fi.IsDir():
			return os.MkdirAll(to, fi.Mode().Perm())
		default:
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}

			return os.WriteFile(to, b, fi.Mode().Perm())
		}
	})
	if err != nil {
		t.Fatal(err)
	}
}

func goldenCase(t *testing.T, name string, body func(c *gcase)) {
	t.Helper()
	t.Run(name, func(t *testing.T) {
		t.Setenv("HOME", t.TempDir())
		t.Setenv("GOLDEN_GATE_VAR", "x")

		_ = os.Unsetenv("GOLDEN_GATE_VAR")

		t.Setenv("CI", "x")

		_ = os.Unsetenv("CI")

		t.Setenv("TERM", "xterm")
		c := &gcase{t: t, h: goldenHarness(t), p: t.TempDir(), deps: testDeps()}
		t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(c.p))
		t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
		t.Setenv("GIT_CONFIG_SYSTEM", os.DevNull)
		body(c)
		got := c.out.String()

		path := filepath.Join(goldenDir, name+".txt")
		if *updateGolden {
			if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}

			return
		}

		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%v (run with -update)", err)
		}

		if got != string(want) {
			t.Fatalf("golden %s differs (-update to rewrite):\n%s", path, lineDiff(string(want), got))
		}
	})
}

func lineDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")

	var b strings.Builder

	n := max(len(w), len(g))

	shown := 0
	for i := 0; i < n && shown < 40; i++ {
		var a, c string
		if i < len(w) {
			a = w[i]
		}

		if i < len(g) {
			c = g[i]
		}

		if a != c {
			fmt.Fprintf(&b, "line %d:\n- %s\n+ %s\n", i+1, a, c)

			shown++
		}
	}

	return b.String()
}

func runCombined(t *testing.T, d Deps, args ...string) (string, error) {
	t.Helper()

	var b bytes.Buffer

	d.IO = &iostreams.IOStreams{In: &bytes.Buffer{}, Out: &b, Err: &b}
	err := Dispatch(args, d)

	return b.String(), err
}

func TestGoldenCLI(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	var werr error

	goldenDir, werr = filepath.Abs(filepath.Join("testdata", "golden"))
	if werr != nil {
		t.Fatal(werr)
	}

	goldenCase(t, "add_all_platforms_link", func(c *gcase) {
		c.invoke(c.std("add", "alpha", "beta", "-y", "-a", "all")...)
		c.tree()
	})
	goldenCase(t, "add_dry_run_link", func(c *gcase) {
		c.invoke(c.std("add", "alpha", "beta", "--dry-run", "-a", "claude")...)
		c.invoke(c.std("add", "alpha", "--dry-run", "-a", "all")...)
		c.tree()
	})

	goldenCase(t, "remove_link", func(c *gcase) {
		c.invoke(c.std("add", "alpha", "beta", "-y")...)
		c.invoke(c.std("remove", "alpha", "-y")...)
		c.tree()
		c.invoke(c.std("remove", "beta", "-y", "--dry-run")...)
		c.invoke(c.std("remove", "beta", "-y")...)
		c.tree()
	})
	goldenCase(t, "remove_partial_platform", func(c *gcase) {
		c.invoke(c.std("add", "alpha", "-y", "-a", "claude,codex", "--copy")...)
		c.invoke(c.std("remove", "alpha", "-y", "-a", "codex")...)
		c.tree()
		c.invoke(c.std("remove", "alpha", "-y", "-a", "claude")...)
		c.tree()
	})
	goldenCase(t, "remove_no_harness", func(c *gcase) {
		c.invoke(c.std("add", "alpha", "-y")...)
		c.invoke("remove", "alpha", "-y", "-p", c.p, "--harness-root", filepath.Join(c.p, "nowhere"))
		c.t.Chdir(c.t.TempDir())
		c.deps = noHarness(c.t)
		c.invoke("remove", "alpha", "-y", "-p", c.p)
		c.tree()
	})
	goldenCase(t, "list", func(c *gcase) {
		for _, a := range [][]string{{"list"}, {"list", "domains"}, {"list", "skills"}, {"list", "platforms"}} {
			c.invoke(c.std(a...)...)
		}

		c.invoke(c.std("add", "alpha-one", "beta", "-y")...)

		for _, a := range [][]string{{"list"}, {"list", "domains"}, {"list", "skills"}} {
			c.invoke(c.std(a...)...)
		}

		c.invoke(c.std("list", "bogus")...)
	})

	goldenCase(t, "doctor_clean", func(c *gcase) {
		c.invoke(c.std("add", "alpha", "-y")...)
		c.invoke(c.std("add", "beta", "-y", "--copy")...)
		c.invoke(c.std("doctor")...)
	})
	goldenCase(t, "doctor_empty", func(c *gcase) {
		c.invoke(c.std("doctor")...)
	})
	goldenCase(t, "doctor_drifted", func(c *gcase) {
		c.invoke(c.std("add", "alpha", "-y", "--copy")...)
		writeFile(t, filepath.Join(c.p, ".claude", "skills", "alpha-one", "SKILL.md"), "hand edited\n", 0o644)
		c.invoke(c.std("doctor")...)
	})
	goldenCase(t, "check_clean", func(c *gcase) {
		c.t.Chdir(c.h)
		c.invoke("check")
	})
	goldenCase(t, "hooks_claude", func(c *gcase) {
		c.invoke(c.std("add", "alpha", "-y", "--copy")...)
		c.invoke(c.std("hooks", "enable", "all", "-a", "claude")...)
		c.invoke(c.std("hooks", "enable", "gate", "-a", "claude", "--dry-run")...)
		c.invoke(c.std("hooks", "disable", "gate", "-a", "claude")...)
		c.invoke(c.std("hooks", "enable", "-d", "alpha", "-a", "claude")...)
		c.invoke(c.std("hooks", "disable", "all", "-a", "claude")...)
		c.invoke(c.std("hooks", "enable", "claude-only", "-a", "codex")...)
		c.invoke(c.std("add", "alpha", "-y", "--copy", "-a", "codex")...)
		c.invoke(c.std("hooks", "enable", "all", "-a", "codex")...)
		c.invoke(c.std("hooks", "disable", "all", "-a", "codex")...)
		c.invoke(c.std("hooks", "bogus")...)
		c.tree()
	})

	goldenCase(t, "top_level", func(c *gcase) {
		c.invoke()
		c.invoke("help")
		c.invoke("-h")
		c.invoke("frobnicate")
	})

	goldenCase(t, "add_cursor_link_guard", func(c *gcase) {
		if out, err := exec.CommandContext(context.Background(), "git", "init", "-q", c.p).CombinedOutput(); err != nil {
			t.Skipf("git init: %v %s", err, out)
		}

		c.invoke(c.std("add", "alpha", "-y", "-a", "cursor")...)
		c.invoke(c.std("add", "alpha", "-y", "-a", "claude,cursor")...)
		c.invoke(c.std("add", "alpha", "-y", "-a", "cursor", "--copy")...)
		c.tree()
	})
	goldenCase(t, "hooks_cursor", func(c *gcase) {
		c.invoke(c.std("add", "alpha", "-y", "--copy", "-a", "cursor")...)
		c.invoke(c.std("hooks", "enable", "all", "-a", "cursor")...)
		c.invoke(c.std("hooks", "enable", "gate", "-a", "cursor", "--dry-run")...)
		c.tree()
		c.invoke(c.std("hooks", "disable", "gate", "-a", "cursor")...)
		c.invoke(c.std("hooks", "enable", "gate", "-a", "cursor")...)
		c.invoke(c.std("hooks", "disable", "all", "-a", "cursor")...)
		c.tree()
	})
	goldenCase(t, "gating_requires_bin", func(c *gcase) {
		writeFile(t, filepath.Join(c.h, "domains", "binned", "manifest.yaml"), "name: binned\ndescription: binned domain\nrequires_bin:\n  - golden-missing-bin-xyz\n\ntargets:\n  skills: ${CLAUDE_HOME}/skills\n", 0o644)
		writeFile(t, filepath.Join(c.h, "domains", "binned", "skills", "binned-one", "SKILL.md"), "---\nname: binned-one\ndescription: binned skill\n---\nb\n", 0o644)
		c.invoke(c.std("list", "domains")...)
		c.invoke(c.std("list", "skills")...)
		c.invoke(c.std("add", "binned", "-y")...)
		c.invoke(c.std("add", "binned-one", "-y")...)
		c.invoke(c.std("add", "all", "-y")...)
		fp := newFake(t, map[string]any{"project": c.p, "domains": []string{"alpha"}, "customize": false, "platforms": []string{"claude"}, "mode": "copy", "hooks": []string{}, "confirm": false})
		d := enableDialog(t, fp)
		_, err := runIO(t, d, "add", "--harness-root", c.h)

		var labels []string
		for _, o := range fp.options["domains"] {
			labels = append(labels, o.Plain())
		}

		c.note("dialog domain labels (err=" + fmt.Sprint(err) + "):\n" + strings.Join(labels, "\n"))
		c.tree()
	})
}
