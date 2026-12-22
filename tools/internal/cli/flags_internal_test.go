package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/alexeyshishin/as-skill/tools/internal/harness"
)

func TestProjectFlagRules(t *testing.T) {
	h := realHarness(t)
	home := t.TempDir()
	t.Setenv("HOME", home)

	proj := filepath.Join(home, "proj")
	if err := os.Mkdir(proj, 0o755); err != nil {
		t.Fatal(err)
	}

	file := filepath.Join(home, "f")

	_ = os.WriteFile(file, nil, 0o644)
	for name, p := range map[string]string{"missing": filepath.Join(home, "nope"), "file": file, "home": home, "tilde-home": "~"} {
		if _, err := runArgs(t, "add", "git", "-y", "-p", p, "--harness-root", h); err == nil {
			t.Errorf("%s: want error", name)
		}
	}

	if _, err := runArgs(t, "add", "git", "-y", "-p", "~/proj", "--harness-root", h); err != nil {
		t.Fatalf("~ expansion: %v", err)
	}

	if _, err := os.Lstat(filepath.Join(proj, ".claude", "skills", "git-conventional-commits")); err != nil {
		t.Fatal(err)
	}
}

func TestParseAddArgsTable(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		verb    string
		args    []string
		want    addOpts
		wantErr string
	}{
		{name: "interspersed", verb: "add", args: []string{"git", "-y", "core", "-p", "x"}, want: addOpts{verb: "add", names: []string{"git", "core"}, project: "x", projectSet: true, yes: true}},
		{name: "equals long", verb: "add", args: []string{"--project=x", "--agent=codex", "git"}, want: addOpts{verb: "add", names: []string{"git"}, project: "x", projectSet: true, agents: []string{"codex"}}},
		{name: "repeat agents raw", verb: "add", args: []string{"-a", "claude,codex", "-a", "cursor", "-a", "all"}, want: addOpts{verb: "add", project: ".", agents: []string{"claude,codex", "cursor", "all"}}},
		{name: "hidden flags", verb: "add", args: []string{"--harness-root", "h"}, want: addOpts{verb: "add", project: ".", harnessRoot: "h"}},
		{name: "platform removed", verb: "add", args: []string{"--platform", "x"}, wantErr: `unknown flag "--platform"`},
		{name: "force removed", verb: "add", args: []string{"--force"}, wantErr: `unknown flag "--force"`},
		{name: "help short", verb: "add", args: []string{"-h"}, want: addOpts{verb: "add", project: ".", help: true}},
		{name: "help long remove", verb: "remove", args: []string{"--help"}, want: addOpts{verb: "remove", project: ".", help: true}},
		{name: "dry run copy", verb: "add", args: []string{"--dry-run", "--copy", "x"}, want: addOpts{verb: "add", names: []string{"x"}, project: ".", dryRun: true, copy: true}},
		{name: "empty project value", verb: "add", args: []string{"--project="}, want: addOpts{verb: "add", project: "", projectSet: true}},
		{name: "value may start with dash", verb: "add", args: []string{"-p", "-x"}, want: addOpts{verb: "add", project: "-x", projectSet: true}},
		{name: "copy on remove", verb: "remove", args: []string{"--copy"}, wantErr: "--copy applies to add only"},
		{name: "unknown long", verb: "add", args: []string{"--bogus"}, wantErr: `unknown flag "--bogus"`},
		{name: "unknown long equals keeps raw arg", verb: "add", args: []string{"--bogus=1"}, wantErr: `unknown flag "--bogus=1"`},
		{name: "unknown short", verb: "add", args: []string{"-z"}, wantErr: `unknown flag "-z"`},
		{name: "no abbreviation", verb: "add", args: []string{"--proj", "x"}, wantErr: `unknown flag "--proj"`},
		{name: "bare dash positional", verb: "add", args: []string{"-"}, want: addOpts{verb: "add", names: []string{"-"}, project: "."}},
		{name: "bundled unknown short", verb: "add", args: []string{"-yx"}, wantErr: `unknown flag "-x"`},
		{name: "invalid bool", verb: "add", args: []string{"--dry-run=maybe"}, wantErr: `invalid argument "maybe" for "--dry-run" flag: strconv.ParseBool: parsing "maybe": invalid syntax`},
		{name: "missing short value", verb: "add", args: []string{"git", "-p"}, wantErr: "-p needs a value"},
		{name: "missing long value", verb: "add", args: []string{"--agent"}, wantErr: "--agent needs a value"},
		{name: "missing harness value", verb: "add", args: []string{"--harness-root"}, wantErr: "--harness-root needs a value"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			got, err := parseAddArgs(c.verb, c.args)
			if c.wantErr != "" {
				if err == nil || err.Error() != c.wantErr {
					t.Fatalf("err = %v, want %q", err, c.wantErr)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestParseHooksArgsTable(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		args    []string
		wantPos []string
		want    hooksOpts
		wantErr string
	}{
		{name: "defaults", args: []string{"code"}, wantPos: []string{"code"}, want: hooksOpts{project: ".", harnessRoot: "."}},
		{name: "interspersed", args: []string{"--dry-run", "code", "-p", "x", "git"}, wantPos: []string{"code", "git"}, want: hooksOpts{project: "x", harnessRoot: ".", dryRun: true}},
		{name: "domain lists", args: []string{"-d", "a, b,,c", "--domain=d"}, want: hooksOpts{project: ".", harnessRoot: ".", domains: []string{"a", "b", "c", "d"}}},
		{name: "harness root set", args: []string{"--harness-root", "h"}, want: hooksOpts{project: ".", harnessRoot: "h", harnessSet: true}},
		{name: "agent repeat", args: []string{"--agent=codex", "--agent", "cursor", "-a", "claude"}, want: hooksOpts{project: ".", harnessRoot: ".", platforms: []string{"codex", "cursor", "claude"}}},
		{name: "force removed", args: []string{"--force"}, wantErr: `unknown flag "--force"`},
		{name: "copy removed", args: []string{"--copy"}, wantErr: `unknown flag "--copy"`},
		{name: "platform removed", args: []string{"--platform", "x"}, wantErr: `unknown flag "--platform"`},
		{name: "agent all", args: []string{"-a", "all"}, want: hooksOpts{project: ".", harnessRoot: ".", platforms: []string{"all"}}},
		{name: "agent list raw", args: []string{"-a", "claude,codex"}, want: hooksOpts{project: ".", harnessRoot: ".", platforms: []string{"claude,codex"}}},
		{name: "yes is unknown", args: []string{"-y"}, wantErr: `unknown flag "-y"`},
		{name: "help is unknown", args: []string{"--help"}, wantErr: `unknown flag "--help"`},
		{name: "short help is unknown", args: []string{"x", "-h"}, wantErr: `unknown flag "-h"`},
		{name: "unknown equals", args: []string{"--nope=1"}, wantErr: `unknown flag "--nope=1"`},
		{name: "missing value", args: []string{"-d"}, wantErr: "-d needs a value"},
		{name: "missing long value", args: []string{"--project"}, wantErr: "--project needs a value"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			pos, got, err := parseHooksArgs(c.args)
			if c.wantErr != "" {
				if err == nil || err.Error() != c.wantErr {
					t.Fatalf("err = %v, want %q", err, c.wantErr)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if !reflect.DeepEqual(pos, c.wantPos) || !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %v %+v\nwant %v %+v", pos, got, c.wantPos, c.want)
			}
		})
	}
}

func TestParseDoctorArgsTable(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		args    []string
		want    doctorOpts
		wantErr string
	}{
		{name: "defaults", want: doctorOpts{project: "."}},
		{name: "all flags", args: []string{"-p", "x", "--harness-root=h", "-a", "codex", "-a", "cursor"}, want: doctorOpts{project: "x", harnessRoot: "h", platforms: []string{"codex", "cursor"}}},
		{name: "agent all", args: []string{"-a", "all"}, want: doctorOpts{project: ".", platforms: []string{"all"}}},
		{name: "agent list raw", args: []string{"-a", "claude,codex"}, want: doctorOpts{project: ".", platforms: []string{"claude,codex"}}},
		{name: "platform removed", args: []string{"--platform", "x"}, wantErr: `unknown flag "--platform"`},
		{name: "positional rejected", args: []string{"x"}, wantErr: `unknown flag "x"`},
		{name: "unknown", args: []string{"--dry-run"}, wantErr: `unknown flag "--dry-run"`},
		{name: "help unknown", args: []string{"-h"}, wantErr: `unknown flag "-h"`},
		{name: "missing value", args: []string{"--agent"}, wantErr: "--agent needs a value"},
		{name: "missing short value", args: []string{"-p"}, wantErr: "-p needs a value"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			got, err := parseDoctorArgs(c.args)
			if c.wantErr != "" {
				if err == nil || err.Error() != c.wantErr {
					t.Fatalf("err = %v, want %q", err, c.wantErr)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestParseListArgsTable(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		args        []string
		wantProject string
		wantHarness string
		wantPos     []string
		wantErr     string
	}{
		{name: "defaults", wantProject: "."},
		{name: "interspersed", args: []string{"skills", "-p", "x", "--harness-root", "h"}, wantProject: "x", wantHarness: "h", wantPos: []string{"skills"}},
		{name: "equals", args: []string{"--project=x", "domains"}, wantProject: "x", wantPos: []string{"domains"}},
		{name: "unknown", args: []string{"-y"}, wantErr: `unknown flag "-y"`},
		{name: "unknown equals", args: []string{"--x=1"}, wantErr: `unknown flag "--x=1"`},
		{name: "help unknown", args: []string{"--help"}, wantErr: `unknown flag "--help"`},
		{name: "missing value", args: []string{"-p"}, wantErr: "-p needs a value"},
		{name: "missing long value", args: []string{"--harness-root"}, wantErr: "--harness-root needs a value"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			la, err := parseListArgs(c.args)
			if c.wantErr != "" {
				if err == nil || err.Error() != c.wantErr {
					t.Fatalf("err = %v, want %q", err, c.wantErr)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if la.project != c.wantProject || la.harnessRoot != c.wantHarness || !reflect.DeepEqual(la.pos, c.wantPos) {
				t.Fatalf("got %q %q %v", la.project, la.harnessRoot, la.pos)
			}
		})
	}
}

func TestGateMessages(t *testing.T) {
	t.Setenv("AS_SKILL_GATE_X", "")
	t.Setenv("PATH", t.TempDir())

	env := &harness.Manifest{RequiresEnv: []string{"AS_SKILL_GATE_X"}}
	bin := &harness.Manifest{RequiresBin: []string{"nope-bin"}}

	ok := &harness.Manifest{}
	for _, c := range []struct {
		m             *harness.Manifest
		reason, label string
	}{
		{env, "$AS_SKILL_GATE_X is not set", "needs $AS_SKILL_GATE_X"},
		{bin, `the "nope-bin" binary is not on $PATH`, "needs nope-bin on $PATH"},
		{ok, "", ""},
	} {
		if got := gatedReason(c.m); got != c.reason {
			t.Errorf("gatedReason = %q, want %q", got, c.reason)
		}

		if got := gatedLabel(c.m); got != c.label {
			t.Errorf("gatedLabel = %q, want %q", got, c.label)
		}
	}
}

func TestHooksParseDomainFlag(t *testing.T) {
	t.Parallel()

	pos, o, err := parseHooksArgs([]string{"code", "--project", "x", "-a", "claude", "-d", "a,b"})
	if err != nil || len(pos) != 1 || o.project != "x" || len(o.domains) != 2 || o.harnessSet {
		t.Errorf("%v %v %+v", pos, err, o)
	}
}

func TestParseAddArgs(t *testing.T) {
	t.Parallel()

	o, err := parseAddArgs("add", []string{"git", "-a", "claude,codex", "--agent=cursor", "-a", "opencode", "-p", "x", "--copy", "-y", "--dry-run", "--harness-root", "h", "core"})
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(o.names, []string{"git", "core"}) || len(o.agents) != 3 || !o.projectSet || !o.copy || !o.yes || !o.dryRun || o.harnessRoot != "h" {
		t.Fatalf("%+v", o)
	}

	if _, err := parseAddArgs("add", []string{"--bogus"}); err == nil {
		t.Fatal("unknown flag accepted")
	}

	if _, err := parseAddArgs("add", []string{"-p"}); err == nil {
		t.Fatal("missing value accepted")
	}
}
