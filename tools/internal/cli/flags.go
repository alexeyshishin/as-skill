package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/pflag"

	"github.com/alexeyshishin/as-skill/tools/internal/platform"
)

type addOpts struct {
	verb        string
	names       []string
	agents      []string
	project     string
	projectSet  bool
	harnessRoot string
	copy        bool
	yes         bool
	dryRun      bool
	help        bool
	presetMode  string
}

type listValue struct{ p *[]string }

func (l listValue) String() string {
	if l.p == nil {
		return ""
	}

	return strings.Join(*l.p, ",")
}

func (l listValue) Set(v string) error {
	*l.p = append(*l.p, v)

	return nil
}

func (listValue) Type() string { return "string" }

func newFlagSet() *pflag.FlagSet {
	fs := pflag.NewFlagSet("as-skill", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	fs.SortFlags = false

	return fs
}

func parseFlags(fs *pflag.FlagSet, args []string) ([]string, error) {
	if err := fs.Parse(args); err != nil {
		return nil, flagError(args, err)
	}

	if fs.NArg() == 0 {
		return nil, nil
	}

	return fs.Args(), nil
}

func flagError(args []string, err error) error {
	var (
		notExist *pflag.NotExistError
		required *pflag.ValueRequiredError
		syntax   *pflag.InvalidSyntaxError
	)
	switch {
	case errors.Is(err, pflag.ErrHelp):
		return fmt.Errorf("unknown flag %q", findArg(args, func(a string) bool {
			return a == "-h" || a == "--help" || strings.HasPrefix(a, "--help=")
		}, "--help"))
	case errors.As(err, &notExist):
		short := notExist.GetSpecifiedShortnames()
		name := notExist.GetSpecifiedName()

		return fmt.Errorf("unknown flag %q", findArg(args, func(a string) bool {
			if short != "" {
				return a == "-"+short
			}

			return a == "--"+name || strings.HasPrefix(a, "--"+name+"=")
		}, flagLabel(name, short)))
	case errors.As(err, &required):
		return fmt.Errorf("%s needs a value", flagLabel(required.GetSpecifiedName(), required.GetSpecifiedShortnames()))
	case errors.As(err, &syntax):
		return fmt.Errorf("unknown flag %q", syntax.GetSpecifiedFlag())
	}

	return err
}

func flagLabel(name, short string) string {
	if short != "" {
		return "-" + name
	}

	return "--" + name
}

func findArg(args []string, match func(string) bool, fallback string) string {
	for _, a := range args {
		if match(a) {
			return a
		}
	}

	return fallback
}

func parseAddArgs(verb string, args []string) (addOpts, error) {
	opts := addOpts{verb: verb, project: "."}
	fs := newFlagSet()
	fs.VarP(listValue{&opts.agents}, "agent", "a", "")
	fs.StringVarP(&opts.project, "project", "p", ".", "")
	fs.StringVar(&opts.harnessRoot, "harness-root", "", "")
	_ = fs.MarkHidden("harness-root")
	fs.BoolVar(&opts.copy, "copy", false, "")
	fs.BoolVarP(&opts.yes, "yes", "y", false, "")
	fs.BoolVar(&opts.dryRun, "dry-run", false, "")
	fs.BoolVarP(&opts.help, "help", "h", false, "")

	names, err := parseFlags(fs, args)
	if err != nil {
		return opts, err
	}

	if verb == "remove" && fs.Changed("copy") {
		return opts, errors.New("--copy applies to add only")
	}

	opts.projectSet = fs.Changed("project")
	opts.names = names

	return opts, nil
}

func resolveProject(p string) (string, error) {
	abs, err := resolveProjectDir(p)
	if err != nil {
		return "", err
	}

	if err := refuseHome(abs); err != nil {
		return "", err
	}

	return abs, nil
}

func resolveProjectDir(p string) (string, error) {
	if p == "~" || strings.HasPrefix(p, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}

		p = filepath.Join(home, strings.TrimPrefix(p, "~"))
	}

	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}

	st, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("project %s: %w", abs, err)
	}

	if !st.IsDir() {
		return "", fmt.Errorf("project %s is not a directory", abs)
	}

	return abs, nil
}

func refuseHome(abs string) error {
	if home, err := os.UserHomeDir(); err == nil && sameDir(abs, home) {
		return fmt.Errorf("project %s is $HOME; global scope is not supported — pass a project directory with -p", abs)
	}

	return nil
}

func sameDir(a, b string) bool {
	if ra, err := filepath.EvalSymlinks(a); err == nil {
		a = ra
	}

	if rb, err := filepath.EvalSymlinks(b); err == nil {
		b = rb
	}

	return filepath.Clean(a) == filepath.Clean(b)
}

func gateError(o addOpts) error {
	var q []string
	if len(o.names) == 0 {
		q = append(q, "what: no domain or skill names given (default: none)")
	}

	if !o.projectSet {
		q = append(q, "project (-p): default current directory")
	}

	if len(o.agents) == 0 {
		q = append(q, "platforms (-a): default detected from the project, else claude")
	}

	if o.verb == "add" && !o.copy {
		q = append(q, "mode (--copy): default symlink")
	}

	q = append(q, "confirmation: pass -y to accept defaults, or --dry-run to preview")

	var b strings.Builder
	fmt.Fprintf(&b, "%s needs names and -y (or --dry-run); the interactive dialog needs a terminal. Unanswered:\n", o.verb)

	for _, s := range q {
		fmt.Fprintf(&b, "  - %s\n", s)
	}

	fmt.Fprintf(&b, "example: as-skill %s code core -p <path> -y", o.verb)

	return fmt.Errorf("%s", b.String())
}

type hooksOpts struct {
	project     string
	harnessRoot string
	dryRun      bool
	platforms   []string
	domains     []string
	harnessSet  bool
}

func parseHooksArgs(args []string) ([]string, hooksOpts, error) {
	opts := hooksOpts{project: ".", harnessRoot: "."}

	var domains []string

	fs := newFlagSet()
	fs.StringVarP(&opts.project, "project", "p", ".", "")
	fs.StringVar(&opts.harnessRoot, "harness-root", ".", "")
	fs.VarP(listValue{&opts.platforms}, "agent", "a", "")
	fs.VarP(listValue{&domains}, "domain", "d", "")
	fs.BoolVar(&opts.dryRun, "dry-run", false, "")

	positionals, err := parseFlags(fs, args)
	if err != nil {
		return nil, opts, err
	}

	opts.harnessSet = fs.Changed("harness-root")

	for _, v := range domains {
		for _, d := range strings.Split(v, ",") {
			if d = strings.TrimSpace(d); d != "" {
				opts.domains = append(opts.domains, d)
			}
		}
	}

	return positionals, opts, nil
}

type doctorOpts struct {
	project     string
	harnessRoot string
	platforms   []string
	tui         bool
}

func parseDoctorArgs(args []string) (doctorOpts, error) {
	opts := doctorOpts{project: "."}
	fs := newFlagSet()
	fs.StringVarP(&opts.project, "project", "p", ".", "")
	fs.StringVar(&opts.harnessRoot, "harness-root", "", "")
	fs.VarP(listValue{&opts.platforms}, "agent", "a", "")
	fs.BoolVar(&opts.tui, "tui", false, "")

	positionals, err := parseFlags(fs, args)
	if err != nil {
		return opts, err
	}

	if len(positionals) > 0 {
		return opts, fmt.Errorf("unknown flag %q", positionals[0])
	}

	return opts, nil
}

type listArgs struct {
	project     string
	harnessRoot string
	pos         []string
}

func parseListArgs(args []string) (listArgs, error) {
	var la listArgs

	fs := newFlagSet()
	fs.StringVarP(&la.project, "project", "p", ".", "")
	fs.StringVar(&la.harnessRoot, "harness-root", "", "")

	pos, err := parseFlags(fs, args)
	la.pos = pos

	return la, err
}

func platformFilter(vals []string) ([]string, error) {
	if len(vals) == 0 {
		return nil, nil
	}

	ids, err := platform.ParsePlatforms(vals)
	if err != nil {
		return nil, err
	}

	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = string(id)
	}

	return out, nil
}
