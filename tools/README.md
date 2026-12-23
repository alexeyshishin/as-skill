# as-skill

🇷🇺 [Русская версия](README_RUS.md)

A CLI that installs `as-skill` domains and skills into the platform directories of a target project (`-a`, autodetected by default, otherwise `claude` → `.claude/`; see [Platforms](../README.md#platforms)).

## Build

Needs Go ≥ 1.25. The first build (`go build` or `install.sh`) downloads dependencies from the Go module proxy — a network connection is needed once; a clone without network and without a dependency cache will not build. From the repository root (`go.mod` lives there too, so that `domains/` is reachable):

```bash
go build -o as-skill ./tools
```

or run straight from source: `go run ./tools <command>`.

### `install.sh`

`source install.sh` from the repository root builds `as-skill`, adds it to the `PATH` of the current shell (sh/bash/zsh) and saves it for new terminals: the path is written to `~/.config/as-skill/env`, and a single guard line with no machine-specific path goes into the rc file (`~/.zshrc`; `~/.bash_profile` and `~/.bashrc`; otherwise `~/.profile`) — safe for dotfiles repositories. Open terminals pick up the PATH by running `source install.sh` again.

Without `source` (`./install.sh`) the binary is built but the parent shell's PATH does not change — the script will suggest running it via `source`.

### Platforms

`as-skill` is a plain Go binary with no platform-specific code: macOS, Linux, Windows.

- **Windows, `install.sh`** — this is an `sh` script: run it through Git Bash or WSL, or build directly: `go build -o as-skill.exe ./tools`.
- **Windows, symlink mode** — `os.Symlink` requires the `SeCreateSymbolicLinkPrivilege` privilege: you need **Developer Mode** enabled (Windows 10 1703+ / 11) or a terminal **run as administrator**. Otherwise the install fails with a permissions error — install with `--copy` (live edits from `domains/` are then not picked up; a reinstall is needed after changes).
- **fish** — `install.sh` edits only POSIX rc files and does not touch `config.fish`: it detects this from `$SHELL` and prints a hint. Add the PATH manually: `fish_add_path <path to the as-skill checkout>`.

## Usage

| Command | What it does |
|---------|--------------|
| `as-skill` | In a terminal, opens the [menu](#menu). Without a terminal, prints usage and exits 1 |
| `as-skill add <name...> [-a P] [-p PATH] [--copy] [-y] [--dry-run]` | Installs domains and/or skills. A name is a domain or a skill (a domain wins on a clash); `all` — all domains, those gated by `requires_env` are skipped with a warning. With no arguments in a terminal — a dialog; without a terminal, names and `-y` (or `--dry-run`) are required. Symlink by default, `--copy` — a snapshot |
| `as-skill remove [<name...>] [-a P] [-p PATH] [-y] [--dry-run]` | Removes what `add` installed, using lockfile records (a copy of the repository is not needed). Does not touch foreign or untracked content. Directories the removal leaves empty are deleted, up to and including the platform root (`.claude/`, `.agents/`, `.codex/`, ...); a directory with anything else in it stays. Removes the hook registrations of the removed domain from `.claude/settings.json`; `settings.local.json` is not touched. With no names in a terminal — a tree of what is installed, see [Remove dialog](#remove-dialog). A skill from a copy-domain is removed together with the domain. Without a copy of the repository, hook registrations and `AGENTS.md` blocks remain (with a warning). Old copy records without `items` cannot be removed — reinstall (`add --copy`) or delete the files manually. Paths outside platform directories are rejected |
| `as-skill list [domains\|skills\|platforms]` | What can be installed; what is installed in the `-p` project is marked `installed`; `platforms` — the platform matrix |
| `as-skill doctor [-p PATH] [-a P] [--tui]` | A table of lockfile records (mode, platforms, path, health OK/MISSING/BROKEN) and checks: SOURCE-GONE, DRIFTED, UNTRACKED, STALE. Warnings that do not affect the exit code: DUPLICATE-SKILL, UNVERIFIED, HOOKS-TRUST. A non-zero exit on any finding — suitable for CI. Without a copy of the repository, lint and SOURCE-GONE are skipped. `--tui` opens the interactive table, see below |

Examples:

```bash
as-skill add all -y                                  # all domains, symlink
as-skill add code core -p <path> --copy -y           # code into another project, snapshot
as-skill add git core -p <path> -a codex,cursor -y   # other platforms
as-skill list                                        # what can be installed
as-skill doctor -p <path>                            # what is installed and in what state
as-skill doctor --tui -p <path>                      # the same, interactive
as-skill remove code -p <path> -y                    # remove
```

### `doctor --tui`

Needs a terminal (stdin and stderr, no `CI`, `TERM` other than `dumb`). One row per lockfile record, plus UNTRACKED and DUPLICATE-SKILL rows. A record shows its worst status: MISSING > BROKEN > SOURCE-GONE > DRIFTED > STALE > CANNOT-VERIFY > OK. UNVERIFIED, HOOKS-TRUST and lint findings are listed under the table. On quit only the `doctor: N checks, …` summary line prints, with the same exit code as `doctor`.

| Key | What it does |
|-----|--------------|
| `d` | Unified diff, project against harness, for a copy or render row: `-` is what the project has, `+` is what a refresh would write. Binary files and files over 256 KiB are only summarised, symlinks are not followed |
| `r` | Refreshes a STALE or DRIFTED row: re-renders it or copies it again. Lists every file that will change or be deleted and asks first (default No). The new copy is staged next to the old one and swapped in. A copy row refreshes only its recorded items |
| `f` | On a DUPLICATE-SKILL row, deletes the as-skill copy in a directory no installed platform needs, after the same confirmation. Foreign skills are never deleted |

A key that does not apply shows the reason and writes nothing. Link rows are not diffed or refreshed, MISSING rows are not restored.

Modes: **symlink** (default) — edits in `domains/` are visible in the project immediately; this is how this repository's own root `.claude/` lives (see [`CONTRIBUTING.md`](../CONTRIBUTING.md)); **`--copy`** — a static snapshot that does not depend on the checkout.

Advanced:

| Command | What it does |
|---------|--------------|
| `as-skill hooks enable\|disable [<name>...\|all] [-d D[,D]] -a P` | Registers/removes hooks in `.claude/settings.json`, `.codex/hooks.json`, `.cursor/hooks.json`; does not touch foreign entries. With `--domain` the names come from the domain sources, and `enable --dry-run --domain` prints `would register`; without `--domain` — from the project's `.<platform>/hooks`. Codex is verified on a real CLI; cursor — per the documentation, not verified |
| `as-skill check` | Validates `domains/*/manifest.yaml` and `skills/*/SKILL.md`; skill names are unique across domains and are not equal to a domain name or `all`; validates `presets/*/manifest.yaml` |

The repository copy is found automatically: `--harness-root` → up from cwd → up from the binary's real path. A binary built in a checkout works from any project. `-p` is the project you are equipping.

### Menu

Bare `as-skill` in a terminal (the same test as for the [dialog](#dialog)) opens a menu.

| Mode | What it does |
|------|--------------|
| Install a preset | The `add` dialog with a preset list that has no `manual` entry; hidden when there are no presets |
| Install domains / skills | The `add` dialog without the preset step |
| Doctor | Asks for the project, then opens the [`doctor --tui`](#doctor---tui) table |
| Remove | The [remove dialog](#remove-dialog) |

If the harness checkout is not found, both install modes are hidden and the menu title says so. `esc` on the first step of a mode returns to the menu; on the menu itself it does nothing. `q` or `ctrl+c` quits without changes. An error in a mode (for example `nothing installed in …`) is printed and the menu opens again. The menu runs one mode: when it finishes, `as-skill` exits with that command's output and exit code. The menu takes no flags; use the commands for that.

### Dialog

It opens if stdin and stderr are terminals, `CI` is not set and `TERM` is not `dumb` (`add git | cat` opens it too). Otherwise names and `-y` (or `--dry-run`) are required, or it exits with a hint. Prompts are in English. `esc` or `backspace` (`shift+tab` works too) — a step back (steps answered in advance are skipped), earlier answers remain as defaults; in the project path field `backspace` deletes text. `↑↓` or `j`/`k` move, `space` toggles, `enter` confirms, `q` or `ctrl+c` quits without changes. The bottom bar lists the keys of the current screen.

Names and flags answer their question in advance (names — domains, `-a` — platforms, `-p` — project, `--copy` — mode); `-y` takes all defaults.

1. **Project directory** — cwd by default; `~` is expanded, the path must exist, `$HOME` is rejected.
2. **Preset** — `manual` (default) or one of `presets/<name>/manifest.yaml` from the checkout; skipped when names are given or there are no presets. A preset answers in advance everything it defines: domains (the skill customization is skipped too), and optionally platforms, mode and hooks; flags win over it. To start from a preset and change the domains, step back and choose `manual`: they stay selected. See [Presets](#presets).
3. **Domains to add** — multi-select with no preselection, at least one is required. Label `name — description (needs $VAR)` plus `[installed]` (green, every skill/agent/rule/hook is in the lockfile) or `[partial N/M]` (yellow, only some); not installed stays uncolored. Domains gated by `requires_env` are rejected until the variable is set.
   **Inspect drawer and token budget** (domains and skills steps): a right-hand panel for the highlighted row opens by itself when it fits beside the list — the full `description` from the domain's `manifest.yaml`, agents, skills, hooks, rules, `requires_env` / `requires_bin` set or not, the first paragraph of the domain's `README.md` if it has one; `tab` closes and reopens it, and the closed state holds for the rest of the dialog; `esc` still steps back. **Quick peek:** with the drawer open, `→` (or `p`) moves the cursor to the list of the domain's agents and skills, `enter` or `p` opens the agent file or `SKILL.md` in a pane to the right of the list, with Markdown highlighting (a narrow terminal first drops the domain column, then shows the file full screen; `↑↓`/`jk` scroll, `space`/`b` page, `g`/`G` ends), `←` or `esc` goes back one level; on the skills step `p` opens the highlighted skill right away. `q` quits the dialog from the reader too. On a narrow terminal the panel does not open by itself; `tab` opens it in place of the list and `esc` closes it. The title line shows the estimated session-start weight of the checked items (bytes / 4): rules without `paths:`, names and descriptions of skills and agents (hooks are not counted, neither are already installed domains that are not checked). Above 14k tokens a warning appears.
4. **Customize skills?** — Confirm, default No, if the selected domains have skills. Yes → multi-select "Skills to install from <domain>", all preselected; the domain's rules, agents and hooks are installed as usual. Dialog only: `-y` excludes nothing, separately named skills are not customized. An empty selection is rejected — to skip a domain's skills entirely, do not select the domain.
5. **Platforms** — all four; autodetected ones are preselected and marked `(detected)`, otherwise `claude` is preselected. A platform whose link directory is not in `.gitignore` is marked `[.cursor not git-ignored]` (it will be rejected in symlink mode); with `--copy` there is no mark.
6. **Install mode** — `symlink` (default) or `copy`.
7. **Conflicts** — the dialog does a dry run of the install (`Installer.PlanInstall`) and asks:
   - a directory not in `.gitignore` (link mode) — a Select per platform: `add to .gitignore` (default; the entries are written at the last step) / `drop platform <name>` (for a single platform it equals `abort`) / `switch ALL platforms to copy` (the mode is one per run; the summary will show `adjusted:`) / `abort`. After each decision the dry run is repeated;
   - foreign untracked paths — Confirm `Overwrite these N paths?`, default No. Yes → exactly these paths are overwritten, No → `aborted`.

   Reserved agent names and other errors are a hard error before anything is written.
8. **Hooks to register** (id `hooks`) — multi-select of the hooks of the selected domains, label `name — Event (platforms)`, **nothing by default**. A hook is `domains/<d>/hooks/*.sh` with a `# register:` line (`test-gate-lib.sh` is a library). The step is skipped if there are no such hooks or no platform supports them. Registration happens after the install and the lockfile write, on the platforms from the hook's `# platforms:` line (test-gate, prettier-format, memory-bank-load — claude/codex/cursor; test-gate-record — codex/cursor; memory-bank-logger — claude only). `memory-bank-logger` carries a warning: the session transcript goes to the API, and the background `claude -p` runs with dontAsk and edits limited to `.memory-bank/`. `-y` and a run without the dialog do **not** register hooks. With `--dry-run` the question is asked, then `would register <name> (<Event>) in <path>` is printed.
9. **Summary and "Install?"** (default Yes; for `remove` — "Remove?"). Lines: `harness:`, `project:`, `domains:`/`skills:`, `deselect:`, `platforms:`, `adjusted:`, `hooks:`, `mode:`, plus `warning:` — the checkout in cwd ≠ the binary's checkout; agents may reference deselected skills; a deselected skill is already installed and kept (`use remove`); platform capability gaps and duplicate skills; `memory-bank-logger`. Declining or Ctrl-C — nothing is written, `as-skill: error: aborted`, exit 1.

   Under the summary, `update .gitignore` (`space` toggles it) shows the lines to be appended: `/.as-skill` and, in symlink mode, every platform directory the install writes into. A missing `.gitignore` is created, also in a project that is not a git repository yet. Directories git already ignores are left out (outside a repository — those already listed in `.gitignore`), and the checkbox is hidden when nothing is missing. On by default for symlink, off for copy. It cannot be switched off after `add to .gitignore` was chosen at the conflict step. With `--dry-run` it prints `would update .gitignore`. `-y` and a run without the dialog never edit `.gitignore`. The appended lines are recorded in the lockfile (`ignores`), so that `remove` can drop them.

### Remove dialog

`as-skill remove` with no names in a terminal, or **Remove** in the menu: project directory → platforms (only if the lockfile has more than one) → tree → confirmation. `remove <name...>` without `-y` has no tree: platforms, summary, "Remove?".

The tree lists the installed domains with their hooks under them, then the separately installed skills. Everything starts checked: **checked means keep**, uncheck what to remove. `space` toggles; unchecking a domain unchecks its hooks. A single hook can be unchecked while its domain stays: its file and registration are removed. Rows tagged `with domain` go only with the domain: hook files without a `# register:` line, files listed in the domain manifest's `support_hooks`, hooks installed in copy mode or rendered for codex/cursor (only symlinked hooks can go alone), and every hook when the harness checkout is not found.

A preview beside the tree (below it in a terminal narrower than 100 columns) updates on every toggle: symlinks, rendered files and copies to be removed, entries kept because another platform uses them, hook registrations to be dropped, the `AGENTS.md` update, `.gitignore` lines to be dropped. The preview writes nothing. `enter` with everything checked is rejected.

Files that are DRIFTED (a generated file that was edited, or a copy that no longer matches its recorded hash) are marked and need a separate confirmation, default No. The confirmation page then repeats the preview; only `y` removes, while `n`, `enter` or `esc` return to the tree. With `--dry-run` both confirmations are skipped.

**`.gitignore` cleanup.** A line that the `add` dialog recorded is offered for removal once no lockfile entry is left under its directory and the directory is gone from disk (`/.as-skill` — when the lockfile is deleted). The lines offered are the ones the preview lists, with rows whose files were already deleted by hand counted as removed, and a directory kept because it still holds a foreign file or empty folder counted as present; only those lines are dropped, and only if they still qualify when the removal is applied. The `update .gitignore` toggle is on by default: `t` on the confirmation page after the tree, `space` in the `remove <name...>` dialog. Lines that `add` did not record stay, so an install made before `add` kept this record leaves `.gitignore` as it is. The record lives in the lockfile: once the last row is removed `lock.json` is deleted together with it, so lines left behind by an earlier partial cleanup are never dropped automatically, and a lockfile deleted by hand loses the record the same way. `-y` never edits `.gitignore`; `--dry-run` without names prints `would update .gitignore`.

### Presets

A preset is a directory in the checkout's `presets/` with a `manifest.yaml`:

```yaml
name: backend-devops          # equals the directory name; lowercase, digits, hyphens; not `manual`
description: Backend / DevOps
domains:                      # required
  - code
  - git
platforms:                    # optional, as are mode and hooks
  - claude
mode: symlink                 # symlink | copy
hooks:                        # `[]` registers none; without the key the dialog asks
  - test-gate.sh
```

To add your own preset, create the directory and its `manifest.yaml` by hand. `as-skill check` validates every preset; a broken one stops the dialog with its path.

### Hidden flag

Hidden from help: `--harness-root`. `hooks enable|disable` reject `-p` equal to `$HOME`, like `add`/`remove`.

## Platform notes

- **link vs render.** Skills and rules for claude are symlinks (or copies with `--copy`). Agents on non-claude platforms are generated in the native format. In a link install the generated file points at the source prompt, so body edits are picked up immediately and frontmatter edits are not; with `--copy` no edit is. `as-skill doctor` shows STALE after any change to the source file; re-render with `r` in `as-skill doctor --tui`, or reinstall.
- **Duplicate skills.** claude+codex together: skills are visible from two directories. Cursor and opencode read both `.claude/skills` and `.agents/skills`, so they see skills twice; `doctor` warns with DUPLICATE-SKILL. In `doctor --tui`, `f` removes a copy only from a directory that no installed platform needs; when every directory is needed (claude+codex+cursor), nothing is removed and it names the platforms that need each one.
- **Invocation:** `/code-plan` — Claude and Cursor, `$code-plan` — Codex. In OpenCode the agent picks up a skill by its description; `/` invocation is not described in its documentation.
- **Guard for link installs.** Symlink entries point to this copy of the repository: add `/.agents /.codex /.cursor /.opencode` (one per line) to the target project's `.gitignore`, or install with `--copy`.

## Packages

`internal/`: `cli` (dispatcher, flag parsing on `spf13/pflag`; imports `doctor`, `harness`, `install`, `lint`, `fsys`, `iostreams`, `lockfile`, `platform`, `prompt`, `prompt/tui` directly); `doctor`, `lint`, `install` build on `harness`; `install` also on `render` and `hookcfg`; `render` imports `lockfile` and `platform`, `hookcfg` — only `platform`; `harness` — `frontmatter`, `fsys`, `lockfile`; the leaves are `platform`, `lockfile`, `fsys`, `frontmatter`, `iostreams`; plus `hooktest` (hook tests). `cli` renders `doctor --tui` diffs with the external `go-udiff`.

## Flags

Shared by `add`/`remove` unless noted otherwise:

| Flag | What it does | Default |
|------|--------------|---------|
| `-p, --project PATH` | the target project root: `~` is expanded, the path must exist, `$HOME` is rejected | `.` |
| `-d, --domain D` | `hooks` only: domains (comma-separated or repeated) whose sources the hooks are taken from | — |
| `-a, --agent P` | `claude\|codex\|cursor\|opencode\|all`, comma-separated or repeated; also for `doctor`/`hooks` | autodetected (below) |
| `--copy` | `add` only: a snapshot copy instead of a symlink | off (symlink by default) |
| `-y` | accept the defaults: no questions or confirmations (required without a terminal unless `--dry-run`) | off |
| `--dry-run` | writes nothing, only prints the plan | off |

The default platform is determined from the existing `.codex/`, `.cursor/`, `.opencode/`, `.claude/` (unless it contains only a legacy `skills-lock.json`) and from the platforms in the lockfile; if there is nothing, it is `claude`. The output prints the source (`platforms: detected from ...`).

The lockfile is `<project>/.as-skill/lock.json`, whatever the platforms. It holds absolute paths, so keep `.as-skill/` git-ignored — `add` warns when it is not. A legacy `.claude/skills-lock.json` is read while the new file is missing and is moved on the next `add`/`remove` (a `.claude/` left empty is removed too); when the last entry is removed, the lockfile and `.as-skill/` are deleted.

Link mode for `.agents`, `.codex`, `.cursor`, `.opencode` inside a git repository requires the directory to be in `.gitignore` (`git check-ignore`); otherwise it is refused — add the directory or install with `--copy`. `add -y` does a dry run of the install first and on any conflict (including foreign untracked paths) fails with a hint (`-a claude`, `--copy` or remove the paths) without writing anything.

If a domain's `requires_env` names an unset variable, it is an error for an explicitly named domain/skill and a warning plus a skip for `all`. The mirror-image `requires_bin` is checked via `$PATH`. No domain declares either yet.
