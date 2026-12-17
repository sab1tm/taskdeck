# ◈ TaskDeck

A terminal dashboard for tasks shared with coding agents on macOS and Linux. Keep it beside your editor to see what needs an answer, what’s running, and what just finished.

```text
 ◈ TaskDeck   1 waiting
 ~/Projects/atlas
 1 Needs your input  1 ──────────────────────────
   #8 Choose a release branch       Claude · 10:14
 │ Should the fix also go into 1.4?
 2 In progress  1 ───────────────────────────────
   #9 Check the CSV importer         Codex · 10:18
 │ Running the regression tests
 3 ToDo  1 ─────────────────────────────────────
   #7 Update the examples            Codex · 09:52
 4 Completed  1 ────────────────────────────────
   #6 Fix the date parser           Claude · 09:40
 │ Added a test for leap years
```

TaskDeck stores tasks in a local SQLite database. Agents update it through the CLI. The dashboard does not read chats or send your data to a hosted service.

## Install

Download the archive for your machine from [Releases](https://github.com/sab1tm/taskdeck/releases/latest).

| Platform | Archive |
| --- | --- |
| macOS · Apple Silicon | [darwin_arm64](https://github.com/sab1tm/taskdeck/releases/latest/download/taskdeck_darwin_arm64.tar.gz) |
| macOS · Intel | [darwin_amd64](https://github.com/sab1tm/taskdeck/releases/latest/download/taskdeck_darwin_amd64.tar.gz) |
| Linux · x86-64 | [linux_amd64](https://github.com/sab1tm/taskdeck/releases/latest/download/taskdeck_linux_amd64.tar.gz) |
| Linux · ARM64 | [linux_arm64](https://github.com/sab1tm/taskdeck/releases/latest/download/taskdeck_linux_arm64.tar.gz) |

Compare the archive’s SHA-256 digest with `SHA256SUMS` from the same release. Extract your archive and run these commands from the directory containing the executable.

```sh
mkdir -p "$HOME/.local/bin"
install -m 755 taskdeck "$HOME/.local/bin/taskdeck"
export PATH="$HOME/.local/bin:$PATH"
taskdeck version
```

Add the export to your shell profile if needed. You can also install from source with Go 1.25.5 or later.

```sh
go install github.com/sab1tm/taskdeck@latest
```

## Connect an agent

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
| 1 | Needs your input |
| 2 | In progress |
| 3 | ToDo |
| 4 | Last ten completed tasks |
| 5 | Cancelled tasks, hidden in the default view |
| Esc | Return to the default view |
| d | Toggle completed tasks |
| ↑ ↓ / j k | Scroll |
| g / G | Jump to the top or bottom |
| ? / q | Toggle help / quit |

## CLI

```sh
id=$(taskdeck add "Check the importer" -a Codex)
taskdeck ask "$id" "Which delimiter should we support?"
taskdeck todo "$id" "Resume after the review"
taskdeck work "$id" "Testing semicolon-separated files"
taskdeck done "$id" "Regression tests passed"
```

Use `taskdeck cancel ID "Reason"` to cancel a task. Use `work` to reopen it. The optional `-p` flag changes the display label only.

- `taskdeck list` prints a snapshot. Add `--all` to include other projects.
- `taskdeck all` opens the combined dashboard without enabling automatic tracking.
- `taskdeck rex` optionally opens a right split in Rex. Pass `--block ID` to select a pane explicitly.
- Set `TASKDECK_HOME` in both terminals to override `~/.local/share/taskdeck`. The database retains older completed entries.

## Development

```sh
go test ./...
go vet ./...
CGO_ENABLED=0 go build -o taskdeck .
./scripts/build.sh
```

The build script produces four archives and SHA-256 checksums in `dist/`. The UI uses Bubble Tea and Lip Gloss. SQLite runs without a C toolchain.
