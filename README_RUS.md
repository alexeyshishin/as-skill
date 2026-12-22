<p align="center">

  <img src="assets/banner.svg" width="100%" alt="as-skill — Skills, agents &amp; hooks for AI coding agents" />

</p>

# as-skill

🇬🇧 [English version](README.md)

Репозиторий шаблонов агентов, скиллов, правил и хуков для AI-агентов для кода — Claude Code, Codex, Cursor, OpenCode, — разложенных по доменам.

## Оглавление

- [Домены](#домены)
- [Структура репозитория](#структура-репозитория)
- [Установка (CLI `as-skill`)](#установка-cli-as-skill)
- [Платформы](#платформы)
- [Контрибьютинг и безопасность](#контрибьютинг-и-безопасность)
- [Лицензия](#лицензия)

## Домены


| Домен                               | Требования           | Описание                                                                                                                                                                                     |
| ----------------------------------- | -------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| [**`obsidian`**](domains/obsidian/) | —                    | PKB на Obsidian по PARA — приём источников в базу, разбор inbox, обогащение фронтматтера, критика заметок, разбиение больших заметок и лекций, распутывание хабов-MOC.                       |
| [**`git`**](domains/git/)           | —                    | Git workflow — Conventional Commits (только subject, без AI-атрибуции), описания PR, semver-релизы с тегом и GitHub release.                                                                 |
| [**`content`**](domains/content/)   | —                    | Контент — рабочая папка со статусами постов, Telegram-посты, статьи, картинки для постов, очеловечивание русскоязычного текста.                                                                             |
| [**`code`**](domains/code/)         | —                    | Цикл разработки: план → билд → ревью → дебаг. Портативный мини-харнесс — ставится в любой другой проект.                                                                                     |
| [**`core`**](domains/core/)         | —                    | Скиллы, не завязанные на конкретную область: ультра-сжатый режим общения (`caveman`), project memory bank, дефрагментация memory bank, фактчекинг-поиск в вебе (`advanced-search`).          |
| [**`devops`**](domains/devops/)     | —                    | Kubernetes, Helm, GitLab CI, ArgoCD — Consilium-агенты (архитектура, security, SRE, диагностика; read-only, советуют) и Executing-агенты (CI, Helm, K8s; пишут пайплайны, чарты, манифесты). |
| [**`resume`**](domains/resume/)     | —                    | Резюме и поиск работы — оптимизация под ATS, переписывание буллетов, подгонка под вакансию, сопроводительные письма, подготовка к интервью и к разговору о зарплате. Скиллы адаптированы из ResumeSkills (MIT). |
| [**`university`**](domains/university/) | —                    | ВКР — агент-писатель, агент-рецензент и скилл, который превращает Markdown-работу в `.docx` по ГОСТ 7.32 (титульный лист, содержание, номера страниц, подписи к рисункам и таблицам) и проверяет его. |
| [**`docs`**](domains/docs/)         | —                    | README и лицензии — `README.md` и его русский перевод `README_RUS.md` по коду проекта, подбор лицензии и её дословный текст, атрибуция чужого кода, проверка обоих README на нейрослоп, очеловечивание русскоязычного текста и C4-диаграммы архитектуры, которые рендерятся в SVG из JSON-модели; агенты-писатели/ревьюеры и линтеры. |


`obsidian` предназначен для самого хранилища: запусти `as-skill add obsidian` из корня vault, потому что его скиллы ссылаются на rules относительно него.

## Структура репозитория

```text
as-skill/
├── presets/                 # профили установки (manifest.yaml на пресет)
├── domains/                 # Single Source of Truth
│   ├── obsidian/
│   │   ├── manifest.yaml    # targets, requires_env
│   │   ├── rules/
│   │   ├── skills/<имя>/{SKILL.md, README.md}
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
│   ├── main.go             # Точка входа CLI as-skill, см. tools/README_RUS.md
│   ├── internal/           # Диспетчер команд и логика инсталлятора
│   └── README.md
│
├── install.sh              # Собирает as-skill и кладёт в PATH текущей оболочки (source install.sh)
├── CLAUDE.md               # Точка входа для AI-агента
├── CONTRIBUTING.md         # Как править репозиторий: добавление доменов/скиллов
├── SECURITY.md             # Модель угроз, что делает инсталлятор с данными
├── LICENSE
└── README.md
```

## Установка (CLI `as-skill`)

Из корня репозитория (нужен Go ≥ 1.25, на macOS — `brew install go`; первая сборка один раз качает зависимости из Go module proxy, нужна сеть):

```bash
source install.sh   # соберёт as-skill и добавит в PATH (текущий и новые терминалы)
```

Без скрипта: `go build -o as-skill ./tools`.

Быстрый старт — в проекте, который оснащаете:

```bash
as-skill
```

Откроется меню: поставить пресет, поставить домены или скиллы, запустить doctor или снять установленное. Диалог установки (он же `as-skill add`) спрашивает: проект → пресет или домены → платформы → режим → подтверждение. Все команды, флаги и режимы (`symlink` / `--copy`) — в [`tools/README_RUS.md`](tools/README_RUS.md).

## Платформы

`-a claude|codex|cursor|opencode[,…]|all` (по умолчанию автоопределение по существующим каталогам платформ, иначе `claude`). Матрица — вывод `as-skill list platforms`:


| Платформа | skills                  | agents                      | rules                                | Статус                                                                            |
| --------- | ----------------------- | --------------------------- | ------------------------------------ | --------------------------------------------------------------------------------- |
| claude    | `.claude/skills` (link) | `.claude/agents` (link)     | `.claude/rules` (link)               | проверено 2026-10-27                                                              |
| codex     | `.agents/skills` (link) | `.codex/agents` (render)    | `.agents/rules` + блок в `AGENTS.md` | проверено 2026-11-17                                                              |
| cursor    | `.agents/skills` (link) | `.cursor/agents` (render)   | `.cursor/rules` (render, `.mdc`)     | не проверено — по документации вендоров на 2026-10-27, реальный CLI не запускался |
| opencode  | `.agents/skills` (link) | `.opencode/agents` (render) | `.agents/rules` + блок в `AGENTS.md` | не проверено — по документации вендоров на 2026-10-27, реальный CLI не запускался |


- **link vs render.** Скиллы и правила claude — symlink (или копия при `--copy`). Агенты на не-claude платформах генерируются в нативном формате. При link-установке сгенерированный файл ссылается на исходный prompt, поэтому правки тела подхватываются сразу, а правки frontmatter — нет; при `--copy` не подхватываются никакие. `as-skill doctor` показывает STALE после любого изменения файла-источника; перерендерите клавишей `r` в `as-skill doctor --tui` или переустановите.
- **Дубли скиллов.** claude+codex вместе: скиллы видны из двух каталогов. Cursor и opencode читают и `.claude/skills`, и `.agents/skills` — видят скиллы дважды; `doctor` предупреждает DUPLICATE-SKILL. В `doctor --tui` клавиша `f` удаляет копию только из каталога, который не нужен ни одной установленной платформе; если нужны все каталоги (claude+codex+cursor), ничего не удаляется и называется, какой платформе нужен каждый.
- **Вызов:** `/code-plan` — Claude и Cursor, `$code-plan` — Codex. В OpenCode скилл подхватывается агентом по описанию; `/`-вызов в его документации не описан.
- **Гард для link-установки.** Symlink-записи указывают на эту копию репозитория: добавьте в `.gitignore` целевого проекта `/.agents /.codex /.cursor /.opencode` (по строке) или ставьте с `--copy`.
- **Lockfile.** `as-skill` записывает поставленное в `<project>/.as-skill/lock.json` (для любой платформы; старый `.claude/skills-lock.json` переезжает туда при следующем `add`/`remove`). В нём абсолютные пути — добавьте `/.as-skill` в `.gitignore`. `remove` удаляет lockfile вместе с последней записью и все каталоги, которые после него опустели.

## Контрибьютинг и безопасность

- Как править репозиторий, добавлять домены и скиллы — [`CONTRIBUTING.md`](CONTRIBUTING.md).
- Модель угроз, что делает инсталлятор с данными, как сообщить об уязвимости — [`SECURITY.md`](SECURITY.md).

## Лицензия

MIT — см. [`LICENSE`](LICENSE).
