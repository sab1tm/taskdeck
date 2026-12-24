package main

import (
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/term"
	_ "modernc.org/sqlite"
)

//go:embed rules.md
var rules string

//go:embed skills/taskdeck/SKILL.md
var skill string

var version = "dev"

const usage = `taskdeck [watch | active | all | list [--all|--active] | rex [--block ID]]
taskdeck add "Title" [-p project] [-a agent] [--plan "Step" ...]
taskdeck plan ID ["Current step" "Next step" ... | --clear]
taskdeck step ID NUMBER "Result" [--done ["Summary"]]
taskdeck work|ask|todo|defer|done|cancel ID "Text"
taskdeck import -a AGENT < issues.json
taskdeck setup [codex|claude|--all]
taskdeck version

Task IDs look like T-30. Numeric IDs are also accepted.`

func taskRef(id int64) string { return "T-" + strconv.FormatInt(id, 10) }

func parseTaskID(value string) (int64, error) {
	digits := value
	if strings.HasPrefix(value, "T-") || strings.HasPrefix(value, "t-") {
		digits = value[2:]
	} else if strings.HasPrefix(value, "t") || strings.HasPrefix(value, "T") || strings.HasPrefix(value, "#") {
		digits = value[1:]
	}
	id, err := strconv.ParseUint(digits, 10, 63)
	if err != nil || id == 0 {
		return 0, fmt.Errorf("Invalid TaskDeck ID %q (example: T-30)", value)
	}
	return int64(id), nil
}

type task struct {
	external                           externalIssue
	steps                              []step
	id, updated, revision              int64
	title, project, agent, state, note string
}

func openDB(dir string) (*sql.DB, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path, err := filepath.Abs(filepath.Join(dir, "board.sqlite3"))
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: path}
	db, err := sql.Open("sqlite", u.String()+"?_pragma=busy_timeout(10000)&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func migrate(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	_, err = tx.Exec(`CREATE TABLE IF NOT EXISTS tasks(
 id INTEGER PRIMARY KEY,title TEXT,project TEXT,agent TEXT,state TEXT,note TEXT,updated INTEGER,revision INTEGER, project_path TEXT)`)
	if err != nil {
		return err
	}
	var found int
	if err = tx.QueryRow("SELECT count(*) FROM pragma_table_info('tasks') WHERE name='project_path'").Scan(&found); err != nil {
		return err
	}
	if found == 0 {
		if _, err = tx.Exec("ALTER TABLE tasks ADD COLUMN project_path TEXT"); err != nil {
			return err
		}
	}
	if _, err = tx.Exec("CREATE INDEX IF NOT EXISTS tasks_path_state ON tasks(project_path,state,revision)"); err != nil {
		return err
	}
	if _, err = tx.Exec(createSteps); err != nil {
		return err
	}
	if err = migrateExternal(tx); err != nil {
		return err
	}
	return tx.Commit()
}

func launchDir() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(cwd)
}

func clean(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)), " ")
}

func change(db *sql.DB, path string, args []string) (int64, error) {
	const rev = "(SELECT COALESCE(MAX(revision),0)+1 FROM tasks)"
	now := time.Now().Unix()
	invalid := errors.New(usage)
	if args[0] == "add" {
		var titles []string

		project, agent, title := filepath.Base(path), "Me", ""
		for i := 1; i < len(args); i++ {
			if args[i] == "--plan" {
				titles = args[i+1:]
				if len(titles) == 0 {
					return 0, invalid
				}
				break
			}
			key, val, eq := strings.Cut(args[i], "=")
			switch key {
			case "-p", "--project", "-a", "--agent":
				if !eq {
					i++
					if i >= len(args) {
						return 0, invalid
					}
					val = args[i]
				}
				if key == "-p" || key == "--project" {
					project = clean(val)
				} else {
					agent = clean(val)
				}
			default:
				if title != "" {
					return 0, invalid
				}
				title = clean(args[i])
			}
		}
		if title == "" {
			return 0, invalid
		}
		tx, err := db.Begin()
		if err != nil {
			return 0, err
		}
		defer tx.Rollback()
		r, err := tx.Exec("INSERT INTO tasks(project_path,title,project,agent,state,note,updated,revision) VALUES(?,?,?,?,'work','',?,"+rev+")", path, title, project, agent, now)
		if err != nil {
			return 0, err
		}
		id, err := r.LastInsertId()
		if err != nil {
			return 0, err
		}
		if err = insertSteps(tx, id, 0, titles); err != nil {
			return 0, err
		}
		return id, tx.Commit()
	}
	if len(args) != 3 || clean(args[2]) == "" {
		return 0, invalid
	}
	id, err := parseTaskID(args[1])
	if err != nil {
		return 0, err
	}
	state := args[0]
	if state == "todo" {
		state = "defer"
	}
	r, err := db.Exec("UPDATE tasks SET state=?,note=?,updated=?,revision="+rev+" WHERE id=? AND project_path=? AND (?!='done' OR NOT EXISTS (SELECT 1 FROM steps WHERE task_id=tasks.id AND result=''))", state, clean(args[2]), now, id, path, state)
	if err != nil {
		return 0, err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return 0, err
	}
	if n == 0 {
		if state == "done" {
			var exists bool
			if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM tasks WHERE id=? AND project_path=?)", id, path).Scan(&exists); err != nil {
				return 0, err
			}
			if exists {
				return 0, fmt.Errorf("Finish or revise remaining steps first: taskdeck plan %s", taskRef(id))
			}
		}
		return 0, fmt.Errorf("No task %s in %s", taskRef(id), path)
	}
	return id, nil
}

func read(db *sql.DB, path string) ([]task, error) {
	rows, err := db.Query(`SELECT id,t.title,project,agent,state,note,updated,revision,coalesce(s.title,''),coalesce(s.result,''),
 coalesce(j.issue_key,''),coalesce(j.board_column,''),coalesce(j.priority,''),coalesce(j.url,'')
 FROM tasks t LEFT JOIN external_links j ON j.task_id=t.id LEFT JOIN steps s ON s.task_id=t.id
 WHERE (?1='' OR project_path=?1) AND (state!='done' OR id IN (SELECT id FROM tasks WHERE (?1='' OR project_path=?1) AND state='done' ORDER BY revision DESC LIMIT 10))
 ORDER BY CASE state WHEN 'ask' THEN 0 WHEN 'work' THEN 1 WHEN 'defer' THEN 2 WHEN 'done' THEN 3 ELSE 4 END,
 CASE WHEN state IN ('done','cancel') THEN -revision ELSE id END, s.position`, path)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tasks []task
	for rows.Next() {
		var t task
		var s step
		if err := rows.Scan(&t.id, &t.title, &t.project, &t.agent, &t.state, &t.note, &t.updated, &t.revision, &s.title, &s.result, &t.external.Key, &t.external.Column, &t.external.Priority, &t.external.URL); err != nil {
			return nil, err
		}
		t.external.Key, t.external.Column, t.external.Priority = clean(t.external.Key), clean(t.external.Column), clean(t.external.Priority)
		t.title, t.project, t.agent, t.note = clean(t.title), clean(t.project), clean(t.agent), clean(t.note)
		if len(tasks) == 0 || tasks[len(tasks)-1].id != t.id {
			tasks = append(tasks, t)
		}
		if s.title != "" {
			last := &tasks[len(tasks)-1]
			last.steps = append(last.steps, step{clean(s.title), clean(s.result)})
		}
	}
	return tasks, rows.Err()
}

func setup(home, agent string) error {
	file := map[string]string{"Codex": ".codex/AGENTS.md", "Claude": ".claude/CLAUDE.md"}[agent]
	if file == "" {
		return errors.New(usage)
	}
	path := filepath.Join(home, file)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	skillRoot := filepath.Join(filepath.Dir(file), "skills")
	skillFile := filepath.Join(home, skillRoot, "taskdeck", "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(skillFile), 0700); err != nil {
		return err
	}
	bin, err := os.Executable()
	if err != nil {
		return err
	}
	command := "'" + strings.ReplaceAll(bin, "'", "'\"'\"'") + "'"
	content := strings.ReplaceAll(skill, "~/.local/bin/taskdeck", command)
	content = strings.ReplaceAll(content, `"Codex"`, strconv.Quote(agent))
	existing, err := os.ReadFile(skillFile)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	// Homebrew resolves the executable to a different Caskroom path on each upgrade.
	// Only migrate an exact generated block and a known unmodified skill.
	template := strings.ReplaceAll(rules, "SKILL_PATH", skillRoot)
	rule := strings.ReplaceAll(template, "~/.local/bin/taskdeck", command)
	previousCommand := command
	updated := string(data)
	if !strings.Contains(updated, rule) {
		if strings.Contains(updated, "## TaskDeck") {
			before, after, _ := strings.Cut(template, "~/.local/bin/taskdeck")
			_, rest, ok := strings.Cut(updated, before)
			prior, _, found := strings.Cut(rest, after)
			if !ok || !found || !strings.HasPrefix(prior, "'") || !strings.HasSuffix(prior, "'") || strings.ContainsAny(prior, "\r\n") {
				return fmt.Errorf("Custom TaskDeck instructions found in %s", path)
			}
			previousCommand = prior
			updated = strings.Replace(updated, before+prior+after, rule, 1)
		} else {
			updated += rule
		}
	}
	if string(existing) != content {
		if err == nil {
			normalized := strings.ReplaceAll(string(existing), previousCommand, "~/.local/bin/taskdeck")
			normalized = strings.ReplaceAll(normalized, strconv.Quote(agent), `"Codex"`)
			digest := fmt.Sprintf("%x", sha256.Sum256([]byte(normalized)))
			if normalized != skill && digest != "1b893878174da10cf01d5666253e146839693f340b5f1fb9bdda28ab55e67f6d" && digest != "549d4fcee6327731241b60c8843247fac5dfd3a24a3d7de62529e0ceb4a01488" && digest != "8d5929b728427cb238e494ad73679b3185123d2b3493e57f3f4cd2130b8c9f03" && digest != "dbd69eda11839f6e4b4447004bb8776dd27a14a535ba31a9c0e31ed78b5e17cf" && digest != "0788e923f2793e3f0bbbd71d5cced41c04256e472a199e5fd46f7160188e5b7f" {
				return fmt.Errorf("Existing skill differs: %s", skillFile)
			}
		}
		if err = os.WriteFile(skillFile, []byte(content), 0600); err != nil {
			return err
		}
	}
	if updated != string(data) {
		if err = os.WriteFile(path, []byte(updated), 0600); err != nil {
			return err
		}
	}
	fmt.Println(skillFile)
	fmt.Println(path)
	return nil
}

func run(args []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	path, err := launchDir()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		args = []string{"watch"}
		if !term.IsTerminal(os.Stdout.Fd()) {
			args[0] = "list"
		}
	}
	switch args[0] {
	case "help", "--help", "-h":
		fmt.Println(usage)
		return nil
	case "version", "--version", "-v":
		fmt.Println("taskdeck", version)
		return nil
	case "setup":
		if len(args) > 2 {
			return errors.New(usage)
		}
		target := ""
		if len(args) == 2 {
			target = strings.ToLower(args[1])
			if target != "codex" && target != "claude" && target != "--all" {
				return errors.New(usage)
			}
		}
		installed := false
		for _, agent := range []string{"Codex", "Claude"} {
			name := strings.ToLower(agent)
			if target == "" {
				_, lookupErr := exec.LookPath(name)
				_, dirErr := os.Stat(filepath.Join(home, "."+name))
				if lookupErr != nil && dirErr != nil {
					continue
				}
			} else if target != "--all" && target != name {
				continue
			}
			if err := setup(home, agent); err != nil {
				return err
			}
			installed = true
		}
		if !installed {
			return errors.New("No agents detected. Run taskdeck setup codex or taskdeck setup claude.")
		}
		fmt.Println("Start a new agent session to load TaskDeck.")
		return nil
	case "rex":
		block := os.Getenv("REX_BLOCK")
		if len(args) == 3 && args[1] == "--block" {
			block = args[2]
		} else if len(args) != 1 {
			return errors.New(usage)
		}
		if block == "" {
			return errors.New("Run inside Rex or pass --block ID")
		}
		bin, err := os.Executable()
		if err != nil {
			return err
		}
		cmd := exec.Command("rex", "-s", block, "split", "-b", block, "-c", path, "--split=right", "--ratio", "30", "--focus=false", "--label", "TaskDeck", "--shell=none", "--", bin, "watch")
		cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
		return cmd.Run()
	}
	dir := os.Getenv("TASKDECK_HOME")
	if dir == "" {
		dir = filepath.Join(home, ".local/share/taskdeck")
	}
	if args[0] == "active" {
		ok, err := active(dir, path)
		if err != nil {
			return err
		}
		if ok {
			fmt.Println("active")
		} else {
			fmt.Println("inactive")
		}
		return nil
	}
	db, err := openDB(dir)
	if err != nil {
		return err
	}
	defer db.Close()
	switch args[0] {
	case "import", "jira":
		if len(args) == 2 && args[1] == "--help" {
			fmt.Println(importUsage)
			return nil
		}
		if len(args) != 3 || args[1] != "-a" {
			return errors.New(importUsage)
		}
		out, err := importExternal(db, path, args[2], os.Stdin, args[0] == "jira")
		if err == nil {
			fmt.Print(out)
		}
		return err
	case "plan", "step":
		out, err := updatePlan(db, path, args)
		if err == nil {
			fmt.Println(out)
		}
		return err
	case "add", "work", "ask", "todo", "defer", "done", "cancel":
		id, err := change(db, path, args)
		if err == nil {
			fmt.Println(taskRef(id))
		}
		return err
	case "list", "watch", "all":
		if args[0] == "list" && len(args) == 2 && args[1] == "--active" {
			out, err := activeSummary(db, path)
			if err == nil {
				fmt.Print(out)
			}
			return err
		}
		if args[0] == "all" || (args[0] == "list" && len(args) == 2 && args[1] == "--all") {
			path = ""
		} else if len(args) != 1 {
			return errors.New(usage)
		}
		tasks, err := read(db, path)
		if err != nil {
			return err
		}
		m := model{path: path, db: db, tasks: tasks, w: 80, h: 24}
		if args[0] == "list" || (args[0] == "all" && !term.IsTerminal(os.Stdout.Fd())) {
			m.showCompleted = true
			fmt.Println(m.location())
			fmt.Println(strings.Join(m.body(), "\n"))
			return nil
		}
		if path != "" {
			panel, err := registerPanel(dir, path)
			if err != nil {
				return err
			}
			defer panel.Close()
		}
		_, err = tea.NewProgram(m, tea.WithAltScreen()).Run()
		return err
	}
	return errors.New(usage)
}
func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
