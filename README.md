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
