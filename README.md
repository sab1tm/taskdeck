# TaskDeck

A terminal dashboard for tasks shared with coding agents on macOS and Linux. Keep it beside your editor to see what needs an answer, what’s running, and what just finished.

<p>
  <img src="assets/board.svg" alt="TaskDeck overview with questions, active tasks, ToDo and completed work" width="49%">
  <img src="assets/progress.svg" alt="In progress filter with the agent and update time on each card" width="49%">
</p>

TaskDeck stores tasks in a local SQLite database. Agents update it through the CLI. The dashboard does not read chats or send your data to a hosted service.

## Install

### Linux

TaskDeck supports x86-64 and ARM64. Choose one installation method and use the same method for updates.

#### Install without sudo

You need `curl`, `tar` and either `sha256sum` or `shasum`. On Debian and Ubuntu these are available in the `curl`, `tar` and `coreutils` packages.

```bash
curl -fsSL https://raw.githubusercontent.com/sab1tm/taskdeck/main/install.sh | TASKDECK_INSTALL_DIR="$HOME/.local/bin" sh
export PATH="$HOME/.local/bin:$PATH"
taskdeck --version
```

If your shell does not already include `~/.local/bin` in `PATH`, add the export line to `~/.bashrc` or `~/.zshrc`. Run `taskdeck setup` once to connect your agents.

#### Update without sudo

Run the installer again with the same directory. It downloads the latest release for your CPU, verifies its SHA-256 checksum and replaces the executable. Your task database stays in place.

```bash
curl -fsSL https://raw.githubusercontent.com/sab1tm/taskdeck/main/install.sh | TASKDECK_INSTALL_DIR="$HOME/.local/bin" sh
"$HOME/.local/bin/taskdeck" --version
```

If you previously installed to `/usr/local/bin`, omit the `TASKDECK_INSTALL_DIR` assignment for both installation and updates. The installer may ask for sudo in that directory.

#### Linux with Homebrew

```bash
# Install
brew install --cask sab1tm/tap/taskdeck

# Update
brew update
brew upgrade --cask taskdeck
taskdeck --version
```

After updating, close running panels with `q` and start `taskdeck` again from the project directory. If the version looks old, use `type -a taskdeck` to check for multiple installations.

### macOS

```bash
brew install --cask sab1tm/tap/taskdeck
```

Update with `brew upgrade --cask taskdeck`. Without Homebrew, run the following command to install or update in `/usr/local/bin`.

```bash
curl -fsSL https://raw.githubusercontent.com/sab1tm/taskdeck/main/install.sh | sh
```

Manual downloads for both platforms are available on the [Releases](https://github.com/sab1tm/taskdeck/releases) page.

## Usage

```bash
taskdeck setup       # Connect detected agents once
taskdeck             # Watch the current directory
taskdeck --version
```

### Connect an agent

Run `taskdeck setup` once to install skills for detected agents. It checks the commands on your PATH and the standard agent directories. To select an agent explicitly, use `taskdeck setup codex` or `taskdeck setup claude`. Use `taskdeck setup --all` for both.

Setup writes a skill to the agent’s home directory and adds a TaskDeck section to its global instructions. It records the executable path, so install the binary in its final location first.

| Agent | Instructions | Skill | Explicit invocation |
| --- | --- | --- | --- |
| Codex | `~/.codex/AGENTS.md` | `~/.codex/skills/taskdeck/SKILL.md` | `$taskdeck` |
| Claude Code | `~/.claude/CLAUDE.md` | `~/.claude/skills/taskdeck/SKILL.md` | `/taskdeck` |

Open a terminal in your project and run `taskdeck`. Start a new agent session in a second terminal in **the same directory**. The instructions ask the agent to check `taskdeck active` before starting work, then record tasks and questions in your language. Answer questions in the agent chat using the task number. Tracking depends on the agent following these instructions and having access to the database.

The board uses the absolute directory path after resolving symlinks. Subdirectories have separate boards. Closing the last panel stops automatic tracking of new tasks. To remove an integration, remove its TaskDeck section and its taskdeck skill directory.

## Controls

| Key | View |
| --- | --- |
| 1 | NEEDS YOU |
| 2 | IN PROGRESS |
| 3 | TODO |
| 4 | COMPLETED (last ten) |
| 5 | CANCELLED (hidden by default) |
| Esc | Return to the default view |
| d | Toggle completed tasks on the board (hidden by default) |
| p | Cycle plans between automatic, compact and detailed |
| ↑ ↓ / j k | Scroll |
| g / G | Jump to the top or bottom |
| ? / q | Toggle help / quit |

## Plans

Run `taskdeck setup` again after upgrading and start a fresh agent session. The updated skills ask agents to plan larger tasks before starting and keep short requests simple.

```sh
id=$(taskdeck add "Refactor authentication" -a Codex --plan "Trace login" "Refactor" "Test")
taskdeck step "$id" 1 "Found two token checks"
taskdeck plan "$id" "Share the check" "Test expiry" "Run the suite"
taskdeck plan "$id"
taskdeck step "$id" 2 "Both paths use the same check"
taskdeck step "$id" 3 "Expired tokens rejected"
taskdeck step "$id" 4 "All tests passed" --done "Removed duplicate validation"
```

Use `--plan` last. The final `--done` flag saves the step result and closes the task together. Omit the summary to reuse the step result.

The bar counts completed stages. ✓ shows a completed step with its result, ▶ marks the current step, and ○ marks upcoming work. When a question needs an answer, ⏸ marks the paused step. Press `p` until detailed mode to read long step titles in full. Each step number starts at 1 within its task. Repeating `plan` with titles replaces only the unfinished steps. Use `plan ID --clear` to drop remaining steps when the scope shrinks. Asking a question or postponing a task keeps its plan intact.

By default, active plans are open and completed plans are hidden. Press `p` once to see just progress and the current step, twice to inspect all results, and again to restore automatic mode. Use `taskdeck plan ID` to inspect a plan even after a task leaves the recent list.

## External issues through your agent

Ask an agent with access to your issue tracker (Jira, GitHub, GitLab, Linear, or another service) to import or refresh selected issues. Run the agent in the project directory. It reads the tracker and writes a batch to local SQLite.

```sh
taskdeck import -a Codex <<'JSON'
[
  {"source":"jira","key":"APP-42","title":"Check report","column":"Review","priority":"High","url":"https://example.atlassian.net/browse/APP-42"},
  {"source":"github","key":"#17","title":"Fix validation","column":"Open","url":"https://github.com/example/repo/issues/17"}
]
JSON
```

Source, key, title and canonical HTTPS issue URL are required. Column and priority are optional. Click the underlined issue key to open the issue in your default browser (macOS or Linux with `xdg-open`).

New cards start in TODO. The project directory, source and canonical URL identify a card, so issues with the same number in different repositories remain separate. Refreshing updates external fields while preserving local status, plan and notes. Invalid input rolls back the batch. The legacy `taskdeck jira` command and existing Jira cards remain supported.

Direct SQLite clients can insert into `external_tasks(project_path,project,agent,title,source,url,issue_key,board_column,priority)` using bound parameters and read back `task_ref`. Use the absolute physical project directory and canonical URL. The CLI validates links and resolves the directory automatically.

## CLI

TaskDeck IDs use the prefix `T-`, for example `T-30`. Use `taskdeck plan T-30` to inspect that task. Existing tasks keep their numbers, and commands still accept `30`, `t30` or `T30`. Scripts that parse numeric output should account for the new prefix. Step numbers stay numeric. Jira keys in task titles remain unchanged.

```sh
id=$(taskdeck add "Check the importer" -a Codex)
taskdeck ask "$id" "Which delimiter should we support?"
taskdeck todo "$id" "Resume after the review"
taskdeck work "$id" "Testing semicolon-separated files"
taskdeck done "$id" "Regression tests passed"
```

Use `taskdeck cancel ID "Reason"` to cancel a task. Use `work` to reopen it. The optional `-p` flag changes the display label only.

- `taskdeck list --active` prints one line per in-progress task or question in the current directory, including its current step.
- `taskdeck list` prints a snapshot. Add `--all` to include other projects.
- `taskdeck all` opens the combined dashboard without enabling automatic tracking.
- Set `TASKDECK_HOME` in both terminals to override `~/.local/share/taskdeck`. The database retains older completed entries.

## Rex

In [Rex](https://www.superlogical.com/rex), run `taskdeck rex` to open the board on the right without moving focus. Pass `--block ID` to choose a pane. If you already have a split, run `taskdeck` directly in it.

## Development

```sh
go test ./...
go vet ./...
CGO_ENABLED=0 go build -o taskdeck .
./scripts/build.sh
```

The build script uses GoReleaser v2 to produce four snapshot archives and `checksums.txt` in `dist/`. A `v*` tag triggers GitHub Actions to test the code, set the binary version from the tag, publish GitHub releases and update the Homebrew cask. The UI uses Bubble Tea and Lip Gloss. SQLite runs without a C toolchain.
