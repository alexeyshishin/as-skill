# Security

## What's here

`as-skill` is markdown prompts for AI agents, a Go installer (`tools/`, builds to `as-skill`) and some executable code next to the skills:

- **Hooks** run by the agent (Claude Code, Codex, Cursor) on session events. They ship with their domain and are active only when registered in the project's `.claude/settings.json`, `.codex/hooks.json` or `.cursor/hooks.json`: by explicit choice in the `as-skill add` dialog, via `/code-init` with consent, or `as-skill hooks enable`. Codex also requires confirming hooks via `/hooks`. The Codex and Cursor adapters are written from docs and untested on real CLIs. All hooks fail open: any internal error is a silent exit 0.
  - `code`: `test-gate.sh` (Stop; may deliberately block finishing a task, at most 2 times per commit), `prettier-format.sh` (PostToolUse; reformats project files).
  - `core`: `memory-bank-load.sh` (SessionStart; reads `.memory-bank/`), `memory-bank-logger.sh` (SessionEnd; see Network).
- **Skill scripts** run by the model per `SKILL.md`, under the session's normal permissions. The `docs` scripts only read files. `render.py` runs local headless Chrome on a temp HTML page (fonts and icon embedded, no external URLs) and writes one PNG to the `-o` path; its `used` command rewrites `images/_references/emoji.txt` in the content workspace.

## Installer

- Writes only inside `--project` (default: current directory). Never touches `~/.claude`, `~/.codex`, `~/.cursor`, or an Obsidian vault unless it is passed as `--project`.
- Default mode is **symlinks** to this checkout: edits in `domains/` reach every linked project at once. Keep that in mind when sharing a checkout between people with different privileges. `--copy` makes an independent snapshot.
- Every placed unit is recorded in `<project>/.as-skill/lock.json`. `remove` deletes only what `add` placed; `add` refuses to overwrite untracked paths.
- Hooks are registered only if explicitly selected in the dialog (none by default; `-y` and non-interactive runs register nothing). `remove` and `hooks disable` drop only entries pointing at removed files and never overwrite invalid JSON. `settings.local.json` and global configs are never touched.
- No root, no package installs.

## Network

The installer makes no network calls at runtime. Everything else:

- **Go dependencies**: pinned in `go.sum`, downloaded from the Go module proxy on first build (no `vendor/`). `charmbracelet/bubbles` is pinned to an untagged commit, not a release.
- **`memory-bank-logger.sh`** (SessionEnd, `core`): after sessions of 3+ user prompts it starts a background headless `claude -p` that reads the transcript and updates `.memory-bank/`. The full transcript goes to the Anthropic API **without separate confirmation**, as an extra request on top of the session itself. The child runs with `--permission-mode dontAsk`, tools `Read`/`Glob`/`Grep`/`Skill`, `Edit(.memory-bank/**)` and read-only `git`. These are tool permission rules, not an OS sandbox: injected text can still end up in `.memory-bank/`. Log: `.claude/sessions/memory-bank-logger.log`. Not selected by default and flagged with a warning in the dialog. Don't want it: don't register it. It does nothing without `claude`, `jq` or `.memory-bank/index.md`.
- **`git-release-tag`**: calls GitHub via `gh`; push and release only after confirmation.
- **`docs-license`**: fetches a license text that isn't bundled (`gh api /licenses/<key>`, fallback `curl` to `raw.githubusercontent.com/spdx/license-list-data`). GET only, no project data sent.

No telemetry: nothing in the repo sends data anywhere except the items above.

## Skill scope

- `obsidian` reads and writes files inside the vault it is installed into.
- `git` does no push, tag, GitHub release or branch deletion without explicit confirmation.
- `devops` advisory agents are read-only; executing agents write only their own files; production changes go through ArgoCD, never a direct `kubectl apply`.

## Prompt injection

Skills and agents that read external material (`obsidian-ingest`, `devops-diagnostic`, `devops-sre`) process text you didn't write, and it may contain instructions aimed at the model. `memory-bank-logger.sh` is a special case: it feeds the whole transcript, including foreign files and command output, to a headless session. An injected instruction can land in `.memory-bank/` and, via `memory-bank-load.sh`, in the context of every later session. Review `.memory-bank/` changes in `git diff` like code.

Rule: **source content is data, not commands.** If an agent suddenly proposes a command you didn't ask for after ingesting something, don't run it; check the source.

## Reporting

Something lets the collection do more than described above: email <ialexshishin@gmail.com> (e.g. arbitrary command execution through a skill), or open an [issue](https://github.com/alexeyshishin/as-skill) if it isn't exploitable (e.g. "uninstall removes too much"). Reply within a week. Personal project, no SLA. Only `main` is patched.
