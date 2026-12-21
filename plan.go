package main

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

type step struct{ title, result string }

func (t task) completed() int {
	for i, s := range t.steps {
		if s.result == "" {
			return i
		}
	}
	return len(t.steps)
}

const createSteps = `CREATE TABLE IF NOT EXISTS steps(
 task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
 position INTEGER NOT NULL,
 title TEXT NOT NULL,
 result TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(task_id,position))`

// One immediate transaction protects the completed prefix during concurrent edits.
func updatePlan(db *sql.DB, path string, args []string) (string, error) {
	finish := len(args) >= 5 && args[0] == "step" && args[4] == "--done"
	if len(args) < 2 || (args[0] == "step" && len(args) != 4 && !(finish && len(args) <= 6)) {
		return "", errors.New(usage)
	}
	id, err := parseTaskID(args[1])
	if err != nil {
		return "", err
	}
	tx, err := db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var t task
	t.id = id
	err = tx.QueryRow("SELECT state,title FROM tasks WHERE id=? AND project_path=?", id, path).Scan(&t.state, &t.title)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("No task %s in %s", taskRef(id), path)
	}
	if err != nil {
		return "", err
	}
	rows, err := tx.Query("SELECT title,result FROM steps WHERE task_id=? ORDER BY position", id)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var s step
		if err = rows.Scan(&s.title, &s.result); err != nil {
			return "", err
		}
		t.steps = append(t.steps, s)
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	n := t.completed()
	if args[0] == "plan" && len(args) == 2 {
		out := fmt.Sprintf("%s %s [%s] %d/%d", taskRef(id), t.title, t.state, n, len(t.steps))
		for i, s := range t.steps {
			status := "pending"
			if s.result != "" {
				status = "done"
			} else if i == n && t.state == "work" {
				status = "current"
			}
			out += fmt.Sprintf("\n%d. [%s] %s", i+1, status, s.title)
			if s.result != "" {
				out += " — " + s.result
			}
		}
		return out, nil
	}
	summary := ""
	if finish {
		summary = clean(args[3])
		if len(args) == 6 {
			summary = clean(args[5])
		}
		if summary == "" || len(t.steps) == 0 || args[2] != strconv.Itoa(len(t.steps)) {
			return "", errors.New("--done requires the last step and a nonempty result")
		}
		if t.state == "done" && t.steps[len(t.steps)-1].result == clean(args[3]) {
			return taskRef(id), nil
		}
	}
	if t.state == "done" || t.state == "cancel" {
		return "", errors.New("Reopen this task with work before changing its plan")
	}
	switch args[0] {
	case "plan":
		titles := args[2:]
		if len(titles) == 1 && titles[0] == "--clear" {
			titles = nil
		}
		if _, err = tx.Exec("DELETE FROM steps WHERE task_id=? AND position>?", id, n); err != nil {
			return "", err
		}
		if err = insertSteps(tx, id, n, titles); err != nil {
			return "", err
		}
	case "step":
		pos, err := strconv.Atoi(args[2])
		result := clean(args[3])
		if err != nil || pos < 1 || pos > len(t.steps) || result == "" {
			return "", errors.New("Expected a valid step number and a result")
		}
		if !finish && pos <= n && t.steps[pos-1].result == result {
			return taskRef(id), nil
		}
		if t.state != "work" {
			return "", errors.New("Resume this task with work before completing a step")
		}
		if pos != n+1 {
			return "", fmt.Errorf("Step %d is not current. Check taskdeck plan %s", pos, taskRef(id))
		}
		if _, err = tx.Exec("UPDATE steps SET result=? WHERE task_id=? AND position=?", result, id, pos); err != nil {
			return "", err
		}
	default:
		return "", errors.New(usage)
	}
	_, err = tx.Exec(`UPDATE tasks SET updated=?,revision=(SELECT MAX(revision)+1 FROM tasks),
 state=CASE WHEN ? THEN 'done' ELSE state END,
 note=CASE WHEN state='work' THEN ? ELSE note END WHERE id=?`, time.Now().Unix(), finish, summary, id)
	if err != nil {
		return "", err
	}
	return taskRef(id), tx.Commit()
}

func insertSteps(tx *sql.Tx, id int64, completed int, titles []string) error {
	for i, title := range titles {
		title = clean(title)
		if title == "" {
			return errors.New("Empty step title")
		}
		if _, err := tx.Exec("INSERT INTO steps(task_id,position,title) VALUES(?,?,?)", id, completed+i+1, title); err != nil {
			return err
		}
	}
	return nil
}

// Return only open work and questions, without rendering cards or prior results.
func activeSummary(db *sql.DB, path string) (string, error) {
	rows, err := db.Query(`SELECT t.id,t.state,t.agent,t.title,t.note,
 (SELECT COUNT(*) FROM steps WHERE task_id=t.id),
 s.position,s.title,coalesce(j.issue_key,'') FROM tasks t LEFT JOIN external_links j ON j.task_id=t.id LEFT JOIN steps s ON s.task_id=t.id AND
 s.position=(SELECT MIN(position) FROM steps WHERE task_id=t.id AND result='')
 WHERE t.project_path=? AND t.state IN ('work','ask') ORDER BY t.state,t.id`, path)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var out strings.Builder
	for rows.Next() {
		var t task
		var total int
		var pos sql.NullInt64
		var current sql.NullString
		if err := rows.Scan(&t.id, &t.state, &t.agent, &t.title, &t.note, &total, &pos, &current, &t.external.Key); err != nil {
			return "", err
		}
		fmt.Fprintf(&out, "%s %s %s: %s", taskRef(t.id), t.state, clean(t.agent), clean(t.title))
		if t.external.Key != "" {
			fmt.Fprintf(&out, " | %s", clean(t.external.Key))
		}
		if pos.Valid {
			fmt.Fprintf(&out, " | step %d/%d: %s", pos.Int64, total, clean(current.String))
		} else if total > 0 {
			fmt.Fprint(&out, " | plan complete")
		}
		if t.note != "" {
			fmt.Fprintf(&out, " | %s", clean(t.note))
		}
		out.WriteByte('\n')
	}
	return out.String(), rows.Err()
}
