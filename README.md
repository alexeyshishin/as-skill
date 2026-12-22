<p align="center">

  <img src="assets/banner.svg" width="100%" alt="as-skill — Skills, agents &amp; hooks for AI coding agents" />

</p>

# as-skill

🇷🇺 [Русская версия](README_RUS.md)

A repository of templates for agents, skills, rules and hooks for AI coding agents — Claude Code, Codex, Cursor, OpenCode — organized by domain.

## Table of contents

- [Domains](#domains)
- [Repository structure](#repository-structure)
- [Installation (the `as-skill` CLI)](#installation-the-as-skill-cli)
- [Platforms](#platforms)
- [Contributing and security](#contributing-and-security)
- [License](#license)

## Domains


| Domain                              | Requirements         | Description                                                                                                                                                                                                      |
| ----------------------------------- | -------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [**`obsidian`**](domains/obsidian/) | —                    | A PKB on Obsidian following PARA — ingesting sources into the vault, inbox triage, frontmatter enrichment, note critique, splitting large notes and lectures, untangling MOC hubs.                               |
| [**`git`**](domains/git/)           | —                    | Git workflow — Conventional Commits (subject only, no AI attribution), PR descriptions, semver releases with a tag and a GitHub release.                                                                         |
| [**`content`**](domains/content/)   | —                    | Content — a workspace with status folders for posts, Telegram posts, articles, post images, humanizing Russian-language text.                                                                                                |
| [**`code`**](domains/code/)         | —                    | The development loop: plan → build → review → debug. A portable mini-harness — installs into any other project.                                                                                                  |
| [**`core`**](domains/core/)         | —                    | Skills not tied to a specific area: an ultra-compressed communication mode (`caveman`), a project memory bank, memory bank defragmentation, fact-checking web search (`advanced-search`).                        |
| [**`devops`**](domains/devops/)     | —                    | Kubernetes, Helm, GitLab CI, ArgoCD — Consilium agents (architecture, security, SRE, diagnostics; read-only, advisory) and Executing agents (CI, Helm, K8s; write pipelines, charts and manifests).              |
| [**`resume`**](domains/resume/)     | —                    | Resume review and job search — ATS optimization, bullet rewrites, tailoring to a vacancy, cover letters, interview and salary prep. Skills adapted from ResumeSkills (MIT). |
| [**`university`**](domains/university/) | —                    | Graduation thesis (ВКР) — a writer agent, a reviewer agent, and a skill that turns a Markdown thesis into a GOST 7.32 `.docx` (title page, TOC, page numbers, figure and table captions) and checks it. |
| [**`docs`**](domains/docs/)         | —                    | README and licenses — `README.md` plus its Russian translation `README_RUS.md` written from the code, a license chosen and copied verbatim, third-party attribution, an AI-slop check of both READMEs, a humanizer for Russian text, and C4 architecture diagrams rendered to SVG from a JSON model; writer/reviewer agents and linters. |


`obsidian` is meant for the vault itself: run `as-skill add obsidian` from the vault root, because its skills reference rules relative to it.

## Repository structure

```text
as-skill/
├── presets/                 # install profiles (manifest.yaml per preset)
├── domains/                 # Single Source of Truth
│   ├── obsidian/
│   │   ├── manifest.yaml    # targets, requires_env
│   │   ├── rules/
│   │   ├── skills/<name>/{SKILL.md, README.md}
│   │   └── agents/
│   ├── git/     {manifest, rules, skills, agents}
│   ├── content/ {manifest, rules, skills, agents}
│   ├── code/    {manifest, skills, agents, hooks}
│   ├── core/    {manifest, skills, hooks}
│   ├── devops/  {manifest, agents}
│   ├── docs/    {manifest, rules, skills, agents}
│   ├── resume/  {manifest, skills}
│   └── university/ {manifest, rules, skills, agents}
│
├── tools/
│   ├── main.go             # as-skill CLI entry point, see tools/README.md
│   ├── internal/           # Command dispatcher and installer logic
│   └── README.md
│
├── install.sh              # Builds as-skill and puts it on the PATH of the current shell (source install.sh)
├── CLAUDE.md               # Entry point for AI agents
├── CONTRIBUTING.md         # How to edit the repository: adding domains/skills
├── SECURITY.md             # Threat model, what the installer does with data
├── LICENSE
└── README.md
```

## Installation (the `as-skill` CLI)

From the repository root (needs Go ≥ 1.25, on macOS `brew install go`; the first build downloads dependencies from the Go module proxy once, so a network connection is required):

```bash
source install.sh   # builds as-skill and adds it to PATH (current and new terminals)
```

Without the script: `go build -o as-skill ./tools`.

Quick start — in the project you are equipping:

```bash
as-skill
```

A menu opens: install a preset, install domains or skills, run doctor, or remove. The install dialog (also `as-skill add`) asks: project → preset or domains → platforms → mode → confirmation. All commands, flags and modes (`symlink` / `--copy`) are described in [`tools/README.md`](tools/README.md).

## Platforms

`-a claude|codex|cursor|opencode[,…]|all` (by default autodetected from existing platform directories, otherwise `claude`). The matrix is the output of `as-skill list platforms`:


| Platform | skills                  | agents                      | rules                                | Status                                                                                       |
| -------- | ----------------------- | --------------------------- | ------------------------------------ | -------------------------------------------------------------------------------------------- |
| claude   | `.claude/skills` (link) | `.claude/agents` (link)     | `.claude/rules` (link)               | verified 2026-10-27                                                                          |
| codex    | `.agents/skills` (link) | `.codex/agents` (render)    | `.agents/rules` + a block in `AGENTS.md` | verified 2026-11-17                                                                          |
| cursor   | `.agents/skills` (link) | `.cursor/agents` (render)   | `.cursor/rules` (render, `.mdc`)     | not verified — based on vendor documentation as of 2026-10-27, the real CLI was not run      |
| opencode | `.agents/skills` (link) | `.opencode/agents` (render) | `.agents/rules` + a block in `AGENTS.md` | not verified — based on vendor documentation as of 2026-10-27, the real CLI was not run      |


- **link vs render.** Skills and rules for claude are symlinks (or copies with `--copy`). Agents on non-claude platforms are generated in the native format. In a link install the generated file points at the source prompt, so body edits are picked up immediately and frontmatter edits are not; with `--copy` no edit is. `as-skill doctor` shows STALE after any change to the source file; re-render with `r` in `as-skill doctor --tui`, or reinstall.
- **Duplicate skills.** claude+codex together: skills are visible from two directories. Cursor and opencode read both `.claude/skills` and `.agents/skills`, so they see skills twice; `doctor` warns with DUPLICATE-SKILL. In `doctor --tui`, `f` removes a copy only from a directory that no installed platform needs; when every directory is needed (claude+codex+cursor), nothing is removed and it names the platforms that need each one.
- **Invocation:** `/code-plan` — Claude and Cursor, `$code-plan` — Codex. In OpenCode the agent picks up a skill by its description; `/` invocation is not described in its documentation.
- **Guard for link installs.** Symlink entries point to this copy of the repository: add `/.agents /.codex /.cursor /.opencode` (one per line) to the target project's `.gitignore`, or install with `--copy`.
- **Lockfile.** `as-skill` records what it installed in `<project>/.as-skill/lock.json` (any platform; an old `.claude/skills-lock.json` moves there on the next `add`/`remove`). It holds absolute paths — add `/.as-skill` to `.gitignore`. `remove` deletes the lockfile with its last entry, along with any directories it leaves empty.

## Contributing and security

- How to edit the repository and add domains and skills — [`CONTRIBUTING.md`](CONTRIBUTING.md).
- The threat model, what the installer does with data, and how to report a vulnerability — [`SECURITY.md`](SECURITY.md).

## License

MIT — see [`LICENSE`](LICENSE).
