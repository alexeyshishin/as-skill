# Contributing

A personal collection, built to be forked. Rules that keep it tidy:

## Single source of truth

Edit only `domains/`. The root `.claude/` is gitignored: it is a symlink install of `domains/`, so edits show up there immediately. To recreate it:

```bash
rm -rf .claude
./as-skill add code git core -p . -y
```

`--copy` makes an independent snapshot instead, e.g. `as-skill add code core -p <path> --copy -y` for another project. Details: `CLAUDE.md`, `tools/README.md`.

## SKILL.md vs README.md

`SKILL.md` is the prompt for the model: imperative, with an algorithm, scope and a "don't" section. It is read in full on every trigger, so extra text costs money. `README.md` is for humans on GitHub: what it does, when it fires, before/after. Don't merge or copy one into the other.

## Git hooks

Enable once per clone: `git config core.hooksPath .githooks`. Needs `golangci-lint` v2.15.0. `pre-commit` checks staged Go changes; `pre-push` also runs `go vet`, `go test` and `govulncheck`.

## Adding a skill

1. `domains/<domain>/skills/<name>/SKILL.md` with `name` and `description` frontmatter. The directory name must equal `name` (checked by `as-skill check`) and carry the domain prefix.
2. A sibling `README.md`. Helpers go in `scripts/` and `references/`, linked by relative path.
3. Update the counts in the "Domains" table of the root `README.md`.
4. Run `go build -o as-skill ./tools && ./as-skill check && go test ./...`. To see a new skill in the root `.claude/`, rerun `./as-skill add code git core -p . -y` (symlinks are per entry).

`description` is all the model uses to decide whether to call a skill. Write trigger phrases in plain language; if two skills could match one phrase, tell them apart with cross-references.

## Adding a hook

1. `domains/<domain>/hooks/<name>.sh`, executable.
2. Header line `# register: <Event> [<matcher>]`. The `add` dialog and `/code-init` (`register-hooks.sh`) read it, so no script change is needed.
3. Fail open: `set -Eeuo pipefail` + `trap 'exit 0' ERR`; a missing binary or input means `exit 0`.
4. Shared logic goes in a `*-lib.sh` (no `# register:` line).
5. Document it in `domains/<domain>/hooks/README.md` and the "Hooks" table of the root `README.md`. If it uses the network or background processes, add it to `SECURITY.md`.

## Adding a domain

`domains/<name>/manifest.yaml` (`name`, `description`, `requires_env`, `targets`; `requires_bin` for an external CLI; `support_hooks` for hook files that other hooks depend on, so `remove` cannot drop them on their own) plus optional `rules/`, `skills/`, `agents/`, `hooks/`. Every component gets the `<name>-` prefix. Add a row to the "Domains" table.

An unmet `requires_env` makes `add all` skip the domain with a warning; an explicit `add <name>` fails.

## Non-negotiable

- Numbers come from real runs only. If a metric goes negative, say so.
- Hooks fail open. The only allowed block is intentional and bounded, like `test-gate` (max 2 per commit).
- Writes to predictable paths are symlink-safe: refuse if the target or its parent is a symlink.
- A skill that shortens output has an Auto-Clarity section saying when shortening turns off: security warnings, irreversible actions, multi-step sequences, a repeated question.
- A subagent's output contract is fixed and greppable: it is pasted verbatim into the main context.

## Third-party skills

Not vendored: `domains/` holds only our own. Install them their own way; `as-skill` doesn't track them (`doctor` shows `UNTRACKED`). Borrowed mechanics are fine, verbatim text isn't. Credit the source in the skill's `README.md`: "idea: <source>, <license>".

## Commits

Conventional Commits, a one-line subject, no body or trailers, no AI attribution. See `domains/git/rules/git-conventions.md`. Check a message with `domains/git/skills/git-conventional-commits/scripts/lint-commit-msg.py`.
