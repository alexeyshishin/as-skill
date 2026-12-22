package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/alexeyshishin/as-skill/tools/internal/harness"
	"github.com/alexeyshishin/as-skill/tools/internal/iostreams"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt"
	"github.com/alexeyshishin/as-skill/tools/internal/prompt/tui"
)

type Deps struct {
	IO          *iostreams.IOStreams
	Prompter    func() prompt.Prompter
	Interactive func() bool
	Locator     harness.Locator

	hub   bool
	state *hubState
}

func (d Deps) newPrompter() prompt.Prompter {
	if d.Prompter == nil {
		return tui.New()
	}

	return d.Prompter()
}

func (d Deps) interactive() bool {
	if d.Interactive == nil {
		return prompt.IsInteractive()
	}

	return d.Interactive()
}

func Run(args []string) error { return Main(args, iostreams.Std()) }

func Main(args []string, ios *iostreams.IOStreams) error { return Dispatch(args, Deps{IO: ios}) }

func runHelp(_ []string, d Deps) error {
	printUsage(d.IO.Stdout())

	return nil
}

func Dispatch(args []string, d Deps) error {
	if d.IO == nil {
		d.IO = iostreams.Std()
	}

	ios := d.IO
	if len(args) == 0 && d.interactive() {
		return runHub(d)
	}

	if len(args) == 0 {
		printUsage(ios.Stderr())

		return errors.New("no command given")
	}

	commands := map[string]func([]string, Deps) error{
		"add":    runAdd,
		"remove": runRemove,
		"list":   runList,
		"doctor": runDoctor,
		"hooks":  runHooks,
		"check":  runCheck,
		"help":   runHelp,
		"-h":     runHelp,
		"--help": runHelp,
	}

	if run, ok := commands[args[0]]; ok {
		return run(args[1:], d)
	}

	printUsage(ios.Stderr())

	return fmt.Errorf("unknown command %q", args[0])
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprint(w, `as-skill — add as-skill domains and skills to a project's platform dirs (default .claude/)

Usage:
  as-skill                               in a terminal: menu (add from a preset or by
                                         domain, doctor, remove)
  as-skill add <name...> -p <path> -y   add domains and/or skills (symlinks by default);
                                         a name is a domain, else a skill; `+"`all`"+` = every domain
  as-skill remove <name...> -p <path> -y
                                         remove what `+"`add`"+` placed (driven by .as-skill/lock.json)
  as-skill list [domains|skills|platforms]
                                         show what's installable; entries installed in -p are
                                         marked; `+"`platforms`"+` prints the platform x kind matrix
  as-skill doctor [-p <path>] [--tui]    entry table plus source-gone/hash-drift/untracked/stale
                                         checks; exits non-zero on any finding (CI gate);
                                         --tui: interactive table (d diff, r refresh, f dedupe)

Flags (add/remove):
  -a, --agent P    claude|codex|cursor|opencode|all, repeatable or comma-separated
                   (default: detected from the project, else claude)
  -p, --project P  target project root (default: current directory; not $HOME)
  --copy           add: copy a static snapshot instead of symlinking
  -y, --yes        take the defaults, no confirmation
  --dry-run        print what would happen, write nothing
  -h               this help

Advanced:
  as-skill hooks enable|disable [<name>...|all] [-d D[,D]] -a P [-p <path>] [--dry-run]
                                         register/unregister placed hook files
                                         (claude, codex, cursor; opencode: unsupported)
  as-skill check                         validate domains/*/manifest.yaml and skills/*/SKILL.md
                                         in this harness checkout

Examples:
  as-skill add code core -p ~/code/my-app -y
  as-skill add git -p . --copy -y
  as-skill add skill-name -a codex -p . -y
  as-skill remove git -p . -y
`)
}
