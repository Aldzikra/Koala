<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/logo/logo-full-dark.svg">
    <img src="docs/assets/logo/logo-full-light.svg" alt="koala" height="64">
  </picture>
</p>

<p align="center">
  An AI Git assistant for your terminal — it reads your changes, writes the commit message, and stages, commits, branches, pulls and pushes, asking before it changes anything.
</p>

<p align="center">
  <img alt="Go" src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white">
  <img alt="Bubble Tea" src="https://img.shields.io/badge/Bubble_Tea-1.3-E8A0A8">
  <img alt="Gin" src="https://img.shields.io/badge/Gin-1.12-008ECF">
  <img alt="SQLite" src="https://img.shields.io/badge/SQLite-003B57?logo=sqlite&logoColor=white">
  <img alt="License: MIT" src="https://img.shields.io/badge/License-MIT-7FD17F">
  <img alt="AI providers" src="https://img.shields.io/badge/AI_providers-10-C9A27E">
</p>

<p align="center">
  <img src="docs/assets/demo.svg" alt="Koala split layout: Git tool calls in colour, a permission card before committing, and a sidebar with branch, changes, plan and context" width="860">
</p>

---

## Features

- **Full Git workflow:** stage, commit, branch, stash, fetch, pull and push, in plain language or with slash commands.
- **Commit messages from your diff:** conventional commits, ready to approve or edit.
- **Smarter Git:** reviews a diff for risky files and leaked secrets, splits mixed changes into atomic commits, stages single hunks, inspects merge conflicts, and drafts PR summaries.
- **README from your code:** `/readme` scans the repository and writes a README from what it actually finds, with a diff preview first.
- **Refactor with a safety net:** `/refactor` measures file and function size, complexity, nesting, parameters and duplication, proposes a numbered plan, edits in small steps, and runs only the test/lint commands you saved.
- **Docs without code changes:** `/docs` finds undocumented exported symbols and related docs, then writes doc comments or `docs/*.md` and rejects any change that touches code.
- **Pull requests and CI:** open, inspect, and merge pull requests, watch checks, read failing Actions logs, and generate GitHub Actions workflows through your own `gh` login.
- **Secret protection:** audits the repository for secrets, blocks commits that would leak one, reminds you in the sidebar, and installs a pre-commit hook.
- **Branch cleanup:** deletes a branch, remote and local, once its pull request is merged.
- **Undo:** `/undo` reverts what Koala did (staging, commits, branches, stashes, file edits) after checking nothing changed since.
- **PR review:** `/review` reads a pull request, drafts inline comments checked against the diff, and posts them only after you approve.
- **Conflict help:** `/resolve` explains each merge, rebase, cherry-pick or revert conflict, proposes a result, and writes it only after you approve.
- **Live status:** the sidebar follows the working tree and the Git index as files change.
- **Any provider:** Gemini, OpenAI, Claude, OpenRouter, Groq, DeepSeek, Mistral, Grok, local Ollama, or any OpenAI-compatible server.
- **Set up once:** enter an API key one time and use it in every project; switch provider or model mid-chat.
- **Knows your repo:** lists, reads and searches files for context, respects `.gitignore`, and stays inside the repository.
- **You stay in control:** approve once, per tool, or everything; plan mode is read-only. Force push, rebase and arbitrary shell commands are not available.
- **Remembers:** one conversation per repository, stored locally and resumed automatically, even after a provider error.
- **Small file edits:** can write files too, with a diff preview first.
- **Split interface:** conversation on the left, a live sidebar with security reminders, branch, changes, pull request, the current plan and context use on the right; falls back to a plain inline view on narrow terminals.
- **Comfortable terminal:** streaming Markdown, history search, multi-line editing, and Tab completion for commands and files.

## Tech stack

| Layer | Tech |
|---|---|
| CLI | Go, [Cobra](https://github.com/spf13/cobra), [Viper](https://github.com/spf13/viper) |
| Terminal UI | [Bubble Tea](https://github.com/charmbracelet/bubbletea), [Bubbles](https://github.com/charmbracelet/bubbles), [Lip Gloss](https://github.com/charmbracelet/lipgloss) |
| AI | [Google Gen AI SDK](https://github.com/googleapis/go-genai), [Anthropic SDK](https://github.com/anthropics/anthropic-sdk-go), OpenAI-compatible client on `net/http` |
| HTTP API | [Gin](https://gin-gonic.com/) with Server-Sent Events |
| Storage | [SQLite](https://modernc.org/sqlite) (pure Go), [golang-migrate](https://github.com/golang-migrate/migrate) |
| Git | your own `git`, so SSH keys, credential helpers and hooks keep working |

## Project structure

```
koala/
├── cmd/
│   ├── koala/             # CLI entry point
│   └── api/               # HTTP API entry point
├── internal/
│   ├── assistant/         # chat turns and the tool loop
│   ├── cli/               # commands and terminal UI
│   ├── config/            # settings and provider list
│   ├── llm/               # picks the active provider
│   ├── prompt/            # system prompt rendering
│   ├── repository/        # sandboxed file access
│   ├── session/           # conversation history (SQLite)
│   └── tool/              # tools the model can call
├── pkg/
│   ├── gemini/            # Gemini client and shared model types
│   ├── anthropic/         # Claude client
│   ├── openai/            # OpenAI-compatible client
│   └── git/               # git wrapper with an allowlist
├── migrations/            # SQL migrations (up / down)
├── prompts/               # system prompt
└── docs/                  # architecture, API, scope, design assets
```

The backend modules follow the same layering: **handler** (HTTP) → **service** (business rules) → **repository** (SQL).

## Getting started

### Prerequisites

- Go 1.27+
- Git
- An API key from any supported provider, or [Ollama](https://ollama.com/) running locally
- Optional: the [GitHub CLI](https://cli.github.com/) (`gh auth login`) for pull requests and Actions

### 1. Install

#### Linux and macOS

Clone the repository and install:

```bash
git clone https://github.com/Aldzikra/Koala.git
cd Koala
make install
```

This builds Koala and puts it in `~/.local/bin`. To install somewhere else, set `PREFIX`; the binary goes in its `bin` folder:

```bash
make install PREFIX="$HOME/tools"
```

Without `make`, build it directly:

```bash
mkdir -p ~/.local/bin && go build -o ~/.local/bin/koala ./cmd/koala
```

If your shell cannot find `koala`, add the folder to your `PATH` and open a new terminal:

| Shell | Run once |
|---|---|
| zsh | `echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.zshrc` |
| bash | `echo 'export PATH="$HOME/.local/bin:$PATH"' >> ~/.bashrc` |
| fish | `fish_add_path ~/.local/bin` |

#### Windows

In PowerShell:

```powershell
git clone https://github.com/Aldzikra/Koala.git
cd Koala
$bin = "$env:LOCALAPPDATA\Programs\koala"
New-Item -ItemType Directory -Force $bin | Out-Null
go build -o "$bin\koala.exe" ./cmd/koala
[Environment]::SetEnvironmentVariable("Path", [Environment]::GetEnvironmentVariable("Path", "User") + ";$bin", "User")
```

Open a new terminal afterwards. To update later, run `git pull` in the `Koala` folder, then repeat the `$bin` and `go build` lines.

#### Check it

```bash
koala version
```

#### Update

From the `Koala` folder, pull the latest version and install again. Your keys, settings and history are kept.

```bash
git pull
make install
```

#### Uninstall

```bash
make uninstall
```

If you installed with a custom `PREFIX`, pass the same one. Settings, saved keys and history stay in `~/.koala`; delete that folder to remove them too.

#### Troubleshooting

| Problem | Fix |
|---|---|
| `koala: command not found` | Add the install folder to `PATH` (above) and open a new terminal |
| `go: command not found` | Install [Go](https://go.dev/dl/) 1.27 or newer |
| Asked for a key, or "API key … is not set" | Run `koala auth` |
| The provider rejects the key | Check `koala auth status`; an environment variable may override the saved key |
| It chats but never edits files | Choose a model with tool calling: `koala model` |
| `tab` moves focus in VS Code | Press `ctrl+m` to turn off "Tab Key Moves Focus" |
| The screen is scrambled after a dev server printed logs | Run logging servers in another terminal, or redirect their output to a file; press `ctrl+l` to redraw |

### 2. Connect a provider

Run Koala inside any project:

```bash
cd ~/code/my-project
koala
```

The first run asks for a provider, an API key and a model, then saves them for every project. The key is typed hidden and tested before it is stored.

### 3. Ask

```text
> what changed since the last commit?
> split my changes into separate commits
> commit everything and push to a new branch
```

## Providers

| ID | Service | API key |
|---|---|---|
| `gemini` | Google Gemini | [Get a key](https://aistudio.google.com/apikey) |
| `openai` | OpenAI | [Get a key](https://platform.openai.com/api-keys) |
| `anthropic` | Anthropic Claude | [Get a key](https://platform.claude.com/settings/keys) |
| `openrouter` | OpenRouter | [Get a key](https://openrouter.ai/keys) |
| `groq` | Groq | [Get a key](https://console.groq.com/keys) |
| `deepseek` | DeepSeek | [Get a key](https://platform.deepseek.com/api_keys) |
| `mistral` | Mistral | [Get a key](https://console.mistral.ai/api-keys) |
| `xai` | xAI Grok | [Get a key](https://console.x.ai) |
| `ollama` | Ollama | not needed |
| `custom` | Any OpenAI-compatible server | optional |

Several providers can be connected at once, each with its own key and model. Pick a model that supports tool calling, or Koala can only chat.

### Replacing an API key

1. Create a new key on the provider's site.
2. Run `koala auth` (or `/auth` in chat), choose the provider and enter the key. A key the provider rejects never replaces the old one.
3. Check the result with `koala auth status`.
4. **Revoke the old key on the provider's site.** Replacing it in Koala does not disable it.

## Interface

On a terminal at least 100 columns wide, Koala opens a full-screen split layout:

```text
 koala │ ! 1 │ main  A0 M2 U1 D0 │ gemini-2.5-pro │ ask          ctrl+b sidebar · ctrl+o output
 you › split my changes into clean commits                       │ BRANCH
                                                                  │ feat/refresh → origin
 koala › There are 3 groups of changes.                           │ ↑2 ↓0 · base main
   ├─ [git] ops analyze_diff                                      │ CHANGES  2 staged · 3 changed · 1 untracked
   │    4 files · +118 -14 · code                                 │   M internal/auth/refresh.go
   ├─ [git] ops split_commits                                     │  ±M docs/API.md
   │    3 commits planned                                         │ U  notes.txt
   └─ done in 3s · 2 tools                                        │ PR
                                                                  │ #12 open · checks ✓3
                                                                  │ PLAN
 [  =  ] Pruning branches… (4s · esc to interrupt)                │ [x] analyze diff
                                                                  │ [>] commit 1/3 feat(auth)
                                                                  │
                                                                  │ ──────────────────────────────
                                                                  │ SECURITY
                                                                  │ ! .env not ignored
                                                                  │ /security to fix
─────────────────────────────────────────────────────────────────────────────────────────────
│ > Ask koala something, e.g. "commit my changes" (tab)
  ? help · / commands · @ files · shift+tab mode · ctrl+b sidebar
```

- **Status bar:** branch with `A` added, `M` modified, `U` untracked and `D` deleted counts, the model, tokens used and the permission mode. The letters keep the same colours as the sidebar.
- **Conversation:** your messages after `you ›`, answers after `koala ›`, and every tool call as a branch of a tree, with its result underneath. The thinking line names what Koala is doing, such as reading files, committing or pushing.
- **Sidebar**, top to bottom:
  - `BRANCH`: upstream, ahead and behind.
  - `CHANGES`: files with their display letter.
  - `CONFLICT`: only while a merge, rebase or cherry-pick has conflicted files.
  - `PR`: the pull request for this branch and its check counts; after a merge it says `merged · /cleanup to delete branch`.
  - `PLAN`: the steps of the current task, ticked off as they finish.
  - `CONTEXT`: token use and `undo N · /undo`, the actions of this session that can still be undone.
  - `SECURITY`, last and only when there is something to fix or the last check is stale: up to three findings and `/security to fix`, or `last checked 2m ago · /security to recheck`. The status bar shows the total as a red `! N`. If the section does not fit, its last visible line becomes `! N security issue(s) · /security`.

  `ctrl+b` hides it.
- **File status:** `U` untracked, `M` modified, `A` added, `D` deleted, `R`/`C` renamed or copied, and `!` a merge conflict. `±` marks a file that is only partly staged, and a fully staged file has its letter underlined. A file whose status just changed is highlighted for two seconds. The sidebar, `git_status` and `analyze_diff` all use these letters.
- **Permission card:** anything that changes files or Git state opens a card with a preview or diff. Answer with `y` (allow), `t` (always for this tool), `a` (allow all) or `n` (no, and tell Koala what to do instead). A long card scrolls inside itself with `ctrl+u`/`ctrl+d` while the answer options stay pinned at the bottom.

The split layout uses the terminal's alternate screen, so scroll the conversation with `pgup`/`pgdn` or the mouse wheel; hold `shift` to select text with the mouse, or use `/copy`. Scrolling works while a permission card is open too: the card is brought into view once, then `pgup`/`pgdn`, `ctrl+↑`/`ctrl+↓`, `home` and `end` move the conversation without answering it. If the card scrolls out of view, a fixed line says `permission pending · y allow · n deny · end to show card`; `y` and `n` still answer and `end` returns to the card. In the inline layout, `ctrl+o` opens a temporary full-screen pager with the current turn and the whole card, and `q` or `esc` comes back without closing the card. When you exit, the last answer is printed back to your normal terminal. Narrow terminals and `ui.layout: inline` keep the conversation in your regular scrollback instead.

## Commands

| Shell | In chat | Description |
|---|---|---|
| `koala` | – | Start an interactive session |
| `koala "message"` | – | Ask once and exit |
| `koala commit [-a] [-m msg] [-y]` | `/commit [msg]` | Commit, with a message generated from the diff |
| `koala push [-y]` | `/push` | Push the current branch |
| `koala pull [-y]` | `/pull` | Pull the current branch |
| `koala auth` | `/auth` | Connect a provider or replace a key |
| `koala auth status` | – | Show connected providers |
| `koala auth remove` | – | Remove the active provider's saved key |
| `koala provider [id]` | `/provider [id]` | Switch provider |
| `koala model [name]` | `/model [name]` | Switch model |
| `koala config [show\|get\|set]` | – | View or change settings |
| – | `/permissions [reset]` | Show or reset what is allowed |
| – | `/readme [template]` | Generate or refresh `README.md` from the repository |
| – | `/refactor [path]` | Inspect, plan, edit in small steps, then run checks after each step |
| – | `/docs [path]` | Scan documentation gaps, then write doc comments or `docs/*.md` |
| – | `/pr [hint]` | Show the pull request for this branch, or open one |
| – | `/checks [branch]` | Summarize the latest workflow runs and explain failures |
| – | `/ci [hint]` | Scan, then generate GitHub Actions workflows |
| – | `/security` | Scan for secrets, including 500 commits of history, then offer fixes |
| `koala security [--history] [--json] [--staged]` | – | Audit the repository; exit status 1 on a critical finding |
| `koala security hook install [--force]` | – | Add a pre-commit hook that runs `koala security --staged` |
| `koala security hook uninstall` | – | Remove that hook, only if Koala wrote it |
| – | `/resolve [path]` | Resolve merge, rebase, cherry-pick or revert conflicts |
| – | `/review [number]` | Review a pull request and submit it after approval |
| – | `/cleanup [branch\|--all]` | Delete branches whose pull request is merged |
| – | `/undo [list\|<id>] [revert]` | Undo the last action or a chosen one, after approval |
| – | `/redo` | Reapply the last undo |
| – | `/reset [soft\|mixed\|hard\|keep] [target]` | Move `HEAD`, with a backup first. Without a mode Koala asks which one |
| `koala undo [list\|<id>] [--last] [--yes] [--revert]` | – | The same outside the chat |
| – | `/copy` | Copy the last answer to the clipboard |
| – | `/clear` | Archive the conversation and start fresh |
| – | `/help`, `/exit` | Help, leave |

Useful flags: `--file path` adds a file as context, `--layout auto|split|inline` chooses the interface, and `--provider` and `--model` apply to a single run.

## Pull request review

`/review [number]` (default: the current branch's pull request) reads the description, changed files, diff and CI checks through `gh`. The head commit is fetched and read with `git show`; nothing is checked out. Secrets are masked before anything reaches the model.

Lockfiles, generated, vendored, minified and binary files are only listed. A diff above 3000 changed lines is split into batches, riskiest files first, and the files left out are named.

Every inline comment must point at a line in the diff. The submit card always appears, even in "allow all": `y` submit, `e` send it back with an instruction, `c` change the event, `n` cancel. `APPROVE` needs your explicit request, and GitHub refuses it on your own pull request. `review.signature: true` adds "reviewed with koala" to inline comments. A submitted review cannot be undone from Koala.

## Conflict resolution

While files are in conflict the sidebar shows a **CONFLICT** section and the status bar a segment such as `rebase 3/7 2!`. `/resolve` walks through them. During a rebase "ours" is the upstream and "theirs" is your commit being replayed; both are named that way.

Only certain blocks are resolved without judgement: both sides equal, one side unchanged from the base, or trailing whitespace only. A block needs a known base: from diff3 markers, or recovered from the index when the surrounding lines place it uniquely. add/add has none. Everything else is proposed block by block with a reason. Every write shows a card, even in "allow all": `y` apply, `o` take ours, `t` take theirs, `e` send back with an instruction, `s` skip. Applied resolutions can be undone with `/undo` until you continue.

Other tools, and `/undo` of other actions, refuse to write a conflicted file or one that still holds markers, in every permission mode.

Binary, delete/modify and rename conflicts, and secret files, take a whole side or are removed. Configured checks run before `continue`. `abort` first saves the current files under `refs/koala/backup/`. Submodule and symlink conflicts must be resolved by hand.

## Undo

Koala journals every action it takes that changes something. `/undo list` shows the latest ten:

| Action | What undo does |
|--------|----------------|
| stage, stage hunks, unstage | restores the previous index entries |
| commit | moves the branch back one commit; the changes stay staged. Refused once pushed: `revert` adds a revert commit instead |
| switch, create or rename a branch | switches or renames back; a new branch is removed only if it has no new commits |
| delete a branch, local part of cleanup | recreates the branch at the same commit (its upstream setting is not restored) |
| stash push | pops it back |
| stash drop or pop | puts the entry back on the stash list; popped changes stay in the working tree, and the entry returns on top |
| write, edit, apply changes, docs, README, workflows, `.gitignore` | restores the previous file content |
| untrack | tracks the file again, only if `security.allow_paths` lists it |
| reset | moves the branch back or forward; a hard reset also restores the working tree and index from its backup |

**Cannot be undone:** push, pull, fetch, pull request create, ready, merge and comment, workflow reruns, remote branch deletion, and `stash apply`. They are listed with the manual step to take. `koala commit`, `koala push` and `koala pull` are not journalled.

Undo never uses `reset --hard`, `checkout -- .` or a force push. The one exception is undoing a hard reset: Koala restores exactly the backup it made, which is the only way back. It refuses when the repository no longer matches the state the action left behind, or when a newer action touched the same file, branch or stash. There is no force option.

### Reset

`git_ops` with `action=reset` and `/reset` accept `mode=soft|mixed|hard|keep`, optionally with `target` (default `HEAD`) and `paths`. Paths only unstage, which is always safe. Before moving `HEAD`, Koala saves a backup at `refs/koala/backup/<timestamp>-reset`; for `hard` it also snapshots the working tree and index, so `/undo` can bring the changes back. The card lists the commits that would be dropped, whether they are already pushed, the files a hard reset would discard, and the recovery path.

`soft`, `mixed`, `keep` and paths use the normal permission card. `hard` needs `git.allow_destructive: true`, asks even in allow-all, and requires typing the branch name. Koala refuses to drop commits that are already pushed (unless a soft or mixed reset is confirmed, with a force-push warning and a `git revert` suggestion), a `keep` target that is not an ancestor, a protected branch moving behind a remote commit, and any reset during an active merge or rebase (use `conflict_resolve` with `abort` first).

Previous file content is kept in `~/.koala/undo/` (mode 0600) and is never sent to the model. Content of sensitive files and files over 2 MB is not saved, so those actions cannot be undone. Koala keeps at most 200 entries per repository, none older than 30 days.

## Permissions

Reading never asks. Anything that changes a file or Git shows a preview first:

| Choice | Effect |
|---|---|
| Yes | This time only |
| Yes, and don't ask again for … | This tool, until you exit |
| Yes, allow all and don't ask again | Every tool, **including push**, until you exit |
| No | Refuse and stop, so you can redirect Koala |

`shift+tab` cycles between **ask**, **accept edits** and **plan** (read-only).

GitHub merges, workflow reruns and pull request comments always ask once more, even after **allow all**, unless `github.require_confirm_merge` is turned off. Branch cleanup always asks, whatever that setting says, and its card names the pull request and the branch tip.

The **security guard** is not a permission and no mode skips it. `git_add`, `git_commit`, `git_ops` `stage_hunks` and `semantic_commit`, `github_ops` `pr_create`, and creating a file with `write_file`, `edit_file` or `apply_changes` are refused while a secret file is exposed or a secret is staged. Only `security.allow_paths` lets a file through. Koala uses the `gh` login already on your machine and never stores a GitHub token.

## Keyboard

| Key | Action |
|---|---|
| `↑` `↓` | Move between lines, then through history |
| `ctrl+r` | Search history |
| `tab` | Complete a command or path, or take the suggestion |
| `@` `/` | Mention a file, open the command menu |
| `alt+enter`, `ctrl+j`, `\` + `enter` | New line |
| `alt+←` `alt+→`, `ctrl+←` `ctrl+→` | Move by word |
| `ctrl+a` `ctrl+e` | Start / end of line |
| `ctrl+u` `ctrl+k` `ctrl+w`, `ctrl+y` | Delete, paste back |
| `ctrl+_` | Undo |
| `esc` | Stop the answer; twice clears the input |
| `shift+tab` | Change permission mode |
| `ctrl+o` | Show full tool output; with a permission card open, show the whole turn and card in a pager |
| `ctrl+b` | Show or hide the sidebar (split layout) |
| `pgup` `pgdn`, `ctrl+↑` `ctrl+↓` | Scroll the conversation (split layout), including while a card is open |
| `home` `end` | Jump to the top or newest output; `end` also returns to an off-screen permission card |
| `ctrl+l`, `ctrl+z` | Redraw, suspend |
| `ctrl+c` or `ctrl+d` twice | Exit |

Messages sent while Koala is working are queued.

## Configuration

Priority, highest first: flags → environment → `~/.koala/config.yaml` → defaults. See [`config.example.yaml`](config.example.yaml).

| Variable | Default | Description |
|---|---|---|
| `KOALA_PROVIDER` | `gemini` | Active provider |
| `KOALA_MODEL` | – | Model, overrides the saved one |
| `KOALA_API_KEY` | – | API key, overrides the saved one |
| `KOALA_LLM_TIMEOUT` | `60s` | Timeout for every provider |
| `KOALA_LLM_MAX_RETRIES` | `3` | Retries for every provider |
| `KOALA_LLM_TEMPERATURE` | `0.7` | Sampling temperature for every provider |
| `KOALA_LLM_MAX_OUTPUT_TOKENS` | `8192` | Output limit for every provider |
| `KOALA_DB_PATH` | `~/.koala/koala.db` | Conversation history |
| `KOALA_PROMPTS_DIR` | built in | Folder with a custom `default.md` system prompt |
| `KOALA_UI_STATUS_LANG` | `en` | Thinking phrase language: `en`, `id`, or `mix` |
| `KOALA_UI_LAYOUT` | `auto` | Interface layout: `auto`, `split`, or `inline` |
| `KOALA_UI_WATCH` | `true` | Watch the repository and refresh the sidebar live |
| `KOALA_UI_WATCH_DEBOUNCE` | `300ms` | Debounce window for filesystem events |
| `KOALA_UI_WATCH_POLL` | `2s` | Polling interval when filesystem watching is unavailable |
| `KOALA_GITHUB_ENABLED` | `true` | Register `github_ops` and poll pull request checks |
| `KOALA_GITHUB_POLL_CHECKS` | `60s` | How often the sidebar refreshes running checks |
| `KOALA_GITHUB_DEFAULT_MERGE` | `squash` | Default merge method: `squash`, `merge`, or `rebase` |
| `KOALA_GITHUB_REQUIRE_CONFIRM_MERGE` | `true` | Always confirm merge, rerun and comment, even in allow-all mode |
| `KOALA_CHECKS_TEST` | – | Test command `run_checks` may run, split as argv; no shell |
| `KOALA_CHECKS_LINT` | – | Lint command `run_checks` may run |
| `KOALA_CHECKS_BUILD` | – | Build command `run_checks` may run |
| `KOALA_CHECKS_TIMEOUT` | `10m` | Timeout for one verification command |
| `KOALA_ENV_FILE` | – | Env file to load, for development |

For Gemini, `GEMINI_API_KEY` and `GOOGLE_API_KEY` also override the saved key.
The same settings are available in the config file as `ui.status_lang`, `ui.layout`, `ui.watch`, `ui.watch_debounce`, `ui.watch_poll` and `ui.repaint_interval`.

Other settings in the config file:

| Key | Default | Description |
|---|---|---|
| `ui.watch`, `ui.watch_debounce`, `ui.watch_poll`, `ui.repaint_interval` | `true`, `300ms`, `2s`, `2s` | Live sidebar and screen repaint |
| `github.enabled`, `github.poll_checks`, `github.default_merge`, `github.require_confirm_merge`, `github.timeout` | `true`, `60s`, `squash`, `true`, `30s` | GitHub integration |
| `checks.test`, `checks.lint`, `checks.build`, `checks.timeout` | empty, `10m` | The only commands `run_checks` may run |
| `refactor.limits.file`, `.function`, `.complexity`, `.nesting`, `.params` | 400, 60, 15, 4, 5 | `code_inspect` thresholds |
| `security.allow_paths` | empty | Files tracked on purpose, such as test fixtures: paths, `dir/` or patterns |

```yaml
security:
  allow_paths:
    - testdata/
```

GitHub settings live under `github.*`: `enabled` (default `true`), `poll_checks` (default `60s`), `default_merge` (`squash`, `merge`, or `rebase`), `require_confirm_merge` (default `true`) and `timeout` (default `30s`, the limit for one `gh` call). `gh pr create` never prompts: Koala passes the repository, fork owner, head, base and a private body file, and returns an existing open pull request for the branch instead of creating a duplicate. With `github.enabled: false`, Koala does not register the GitHub tools or poll the sidebar; the rest of Git still works. GitHub calls fail with a clear hint when `gh` is missing, not logged in, or the remote is not GitHub.

Shared model settings live under `llm.*` (or the `KOALA_LLM_*` variables above). Configs written before `llm.*` existed keep working: `gemini.timeout`, `gemini.max_retries`, `gemini.temperature` and `gemini.max_output_tokens` (and their `KOALA_GEMINI_*` variables) are used when the matching `llm.*` value is unset. Koala prints one `config: gemini.<key> is deprecated, use llm.<key>` warning per process. `koala config set` writes the new `llm.*` keys.

`ui.layout: auto` uses the split layout on a terminal at least 100 columns wide and the inline layout otherwise. `split` always uses the alternate screen, and `inline` keeps the conversation in your normal scrollback. One-shot runs (`koala "message"`) are always inline. If `split` is requested without a terminal, Koala falls back to inline with one warning. Narrowing a split terminal below 100 columns hides the sidebar but keeps the alternate screen.

`ui.watch: true` keeps the sidebar live: Koala watches the working tree and the Git index, so edits, external `git add` calls and branch switches show up without waiting for the next turn. Events are debounced by `ui.watch_debounce`. If the operating system runs out of file watches, Koala falls back to polling status every `ui.watch_poll` and logs one info line. Set `ui.watch: false` to refresh only at startup and after Git tools. One-shot runs do not start a watcher.

`ui.repaint_interval: 2s` redraws the whole TUI when the content changed, so output from another program that scribbles over the screen is repaired. Set it to `0` to disable the periodic repaint; `ctrl+l` always redraws on demand. A resize, returning focus to the terminal and closing a permission card also repaint immediately.

### Refactor and docs

`/refactor [path]` runs `code_inspect` first. Go files are parsed with `go/parser` for exact functions, methods, cyclomatic complexity, nesting, parameters and missing doc comments; JS/TS, Python, Rust, Java, Kotlin, C#, PHP and Ruby use conservative heuristics marked `approx`. Duplicate blocks are normalised lines (comments removed, literals equalised) repeated across or within files. Limits default to 400 lines per file, 60 per function, complexity 15, nesting 4 and 5 parameters, and can be overridden:

```yaml
refactor:
  limits:
    file: 400
    function: 60
    complexity: 15
    nesting: 4
    params: 5
```

`code_inspect` returns findings sorted by severity with a concrete suggestion, such as extracting a function, splitting a file per responsibility, using early returns, grouping parameters, or removing duplication. The model then proposes a numbered plan in the sidebar and applies one small step at a time with `edit_file` or `apply_changes`. `edit_file` replaces unique text only and reports how many times the old text occurred when it is ambiguous; `apply_changes` handles edits, creates, `git mv` renames and deletes as one all-or-nothing transaction, with an in-memory snapshot for rollback.

`run_checks` never uses a shell. It splits the saved command into argv, rejects `; | & > < $ \`` and shell interpreters, runs in the repository root with the inherited environment, reports the exit code, and keeps the last 200 output lines. With no `checks` configured it runs nothing and prints the commands `koala config set` can save. After a failed check the TUI offers `[r] rollback`, `[f] let koala fix` and `[k] keep`.

`/docs [path]` scans undocumented exported symbols plus related README/`docs/` files, then `docs_generate` in `mode=write` accepts only doc-comment edits and `.md` files under `docs/` or README. A Go edit is compared after parsing without comments, and non-Go edits are compared without comment lines, so any code change is rejected.

When `pr_create` is asked to open a pull request from a protected branch or from its own base, it refuses and returns a deterministic `<type>/<slug>` branch name derived from the dominant conventional commit (`feat`, `fix`, `docs`, `chore`, `refactor`) and the 3–5 word title, plus the unpushed local commits and uncommitted changes. Koala then offers to create and switch to that branch, commit pending work, move unpushed local commits onto it (a local reset of the protected branch is destructive and needs `git.allow_destructive` and explicit permission), push, and open the PR. Nothing runs until the developer agrees to the name.

## Security

Koala looks for secrets in four places:

- **Files:** `.env` and `.env.*` (not `.example`, `.sample`, `.template` or `.dist`), keys and keystores, `credentials.json`, service account files, Terraform state, `.aws/credentials`, and `.npmrc`/`.pypirc` holding a token. Both tracked files and files that `git add .` would pick up count.
- **Content:** staged changes, and with `--history` the last 500 commits, for cloud, GitHub, Slack and Stripe keys, JWTs, private keys, URLs with a password and assigned secrets.
- **Git settings:** credentials in remote URLs or `.git/config`.
- **`.gitignore`:** missing entries for your stack.

Findings show only the first four characters of a secret.

- **Fix:** `security_check` can add the missing `.gitignore` entries (`fix_gitignore`) or stop tracking a secret file without deleting it (`untrack`). Both show a preview first.
- **Guard:** commits and pull requests that would leak a secret are blocked, see [Permissions](#permissions).
- **Reminder:** a quick audit runs when Koala starts, every 60 seconds while the interface is open, and as files change, at most every 10 seconds. Editing `.gitignore` anywhere, `.git/info/exclude`, the global `core.excludesFile`, or `.koala.yaml` bypasses that limit and audits immediately, and refreshes the file list so ignored files disappear. `/security` and any `security_check` scan, `fix_gitignore` or `untrack` update the sidebar at once. If an audit fails, the last findings stay visible but the section says `last checked 2m ago · /security to recheck` and Koala retries shortly.
- **Hook and CI:** `koala security hook install` protects commits made outside Koala. `workflow_generate` with `security: true` adds a job that runs `koala security`, or gitleaks when Koala is not installed.

The checks match known shapes; they do not prove a repository is clean.

### A key already leaked

1. **Rotate or revoke it at the provider first.** Anything pushed must be treated as public, and removing it from Git does not make it safe.
2. Stop tracking the file (`security_check` `untrack`) and commit.
3. Only then, if you want it gone from history, use `git filter-repo`. It rewrites every later commit, needs a force push, and every collaborator must clone again. Koala never does this for you.

## Privacy

- Keys are stored in `~/.koala/config.yaml`, readable only by your user.
- GitHub access goes through your own `gh` CLI login; Koala never asks for or stores a GitHub token.
- Your messages, file context and tool results are sent to the active provider. History stays on your machine.
- Secret files such as `.env`, `*.pem` and `*.key` are refused by the file tools. Secrets already tracked by Git can still appear in a diff, though known key shapes are redacted.
- A project's `.env` is never loaded, so a repository cannot redirect your key or change what Git runs.
- Provider addresses must use HTTPS, except on local and private networks.

## API overview

Koala also ships an HTTP API, built as `bin/koala-api` by `make build`. Base URL: `http://127.0.0.1:8080`. It has no authentication, so keep it on localhost.

| Method | Endpoint | Description |
|---|---|---|
| GET | `/health` | Health check |
| GET | `/v1/session` | Current conversation of a repository |
| POST | `/v1/session/clear` | Archive it and start fresh |
| POST | `/v1/session/messages` | Send a message (JSON or SSE stream) |

Tools that change anything are always refused over HTTP. The full reference is in [`docs/API.md`](docs/API.md).

## Development

| Command | Description |
|---|---|
| `make build` | Build `bin/koala` and `bin/koala-api` |
| `make test` | Run all tests with the race detector |
| `make lint` | Run golangci-lint |
| `make golden` | Check the CLI/TUI golden transcripts |
| `make golden-update` | Rewrite golden transcripts after an intentional render change |
| `make coverage-check` | Require at least 72% total statement coverage |

Before committing, run `go test ./... -race`, `go vet ./...`, `make lint`,
`make golden`, and `make coverage-check`. See [CONTRIBUTING](docs/CONTRIBUTING.md)
for the full checklist, golden-update policy, and the enforced file/function
limits.

Read more: [architecture](docs/ARCHITECTURE.md), [clean architecture rules](docs/CLEAN_ARCHITECTURE.md), [libraries](docs/LIBRARIES.md), [product requirements](docs/PRD.md), [scope](docs/MVP_SCOPE.md).

## Design

The mascot is pixel art, drawn in the terminal by [`mascot.go`](internal/cli/mascot.go). The logo and icon are in [`docs/assets/logo`](docs/assets/logo), and the original prototype is in [`docs/mockup`](docs/mockup/README.md).

The interface uses the Night Fur palette, taken from the mascot: ear pink for accents, nose grey for the status bar, fur grey for secondary text and bark brown for tool labels. Green, yellow and red are kept for status only (staged, modified, deleted). Koala never paints the terminal background, so it follows your own terminal theme.

| Ear | Nose | Line | Bark | Fur | Text | Sprout | Honey | Ember |
|---|---|---|---|---|---|---|---|---|
| `#E8A0A8` | `#2B2F36` | `#2A2F36` | `#C9A27E` | `#9AA5B1` | `#E6E8EB` | `#8FCB7A` | `#E3B75A` | `#E7766B` |

The thinking line rotates through short phrases every three seconds. Set `ui.status_lang` to `en`, `id`, or `mix` to choose the voice.

## License

[MIT](LICENSE) © 2026 aldzikra
