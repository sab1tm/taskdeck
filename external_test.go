package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

const exampleIssue = `[{"key":"APP-42","title":"Проверить отчёт","column":"Review","priority":"High","url":"https://example.atlassian.net/browse/APP-42"}]`

func TestJiraRefresh(t *testing.T) {
	db, err := openDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	write := func(path, data, want string) {
		t.Helper()
		got, err := importExternal(db, path, "Codex", strings.NewReader(data), true)
		if err != nil || got != want {
			t.Fatalf("%q %v", got, err)
		}
	}
	write("/repo", exampleIssue, "T-1 APP-42\n")
	write("/other", exampleIssue, "T-2 APP-42\n")
	if _, err := change(db, "/repo", []string{"ask", "T-1", "Вопрос?"}); err != nil {
		t.Fatal(err)
	}
	if _, err := updatePlan(db, "/repo", []string{"plan", "T-1", "Тесты"}); err != nil {
		t.Fatal(err)
	}
	revised := strings.NewReplacer("Review", "Test", "High", "Low", "отчёт", "сводку").Replace(exampleIssue)
	write("/repo", revised, "T-1 APP-42\n")
	for _, bad := range []string{"file:///tmp", "https://a.test/browse/APP-43", "https://a.test/browse/APP-42?x=1"} {
		invalid := strings.Replace(exampleIssue, "https://example.atlassian.net/browse/APP-42", bad, 1)
		if _, err = importExternal(db, "/repo", "A", strings.NewReader(exampleIssue[:len(exampleIssue)-1]+","+invalid[1:]), true); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	tasks, err := read(db, "/repo")
	if err != nil || len(tasks) != 1 {
		t.Fatalf("%v %v", tasks, err)
	}
	item := tasks[0]
	if item.state != "ask" || item.note != "Вопрос?" || item.title != "Проверить сводку" || len(item.steps) != 1 || item.external.Priority != "Low" || item.external.Column != "Test" {
		t.Fatalf("%+v", item)
	}
	summary, err := activeSummary(db, "/repo")
	if err != nil || !strings.Contains(summary, "APP-42") {
		t.Fatal(summary, err)
	}
	tasks, err = read(db, "/other")
	if err != nil || len(tasks) != 1 || tasks[0].external.Priority != "High" || tasks[0].state != "defer" {
		t.Fatal(tasks, err)
	}
}

func TestJiraClick(t *testing.T) {
	a := task{id: 1, state: "work", title: "Long title with a lot of text for wrapping"}
	b := task{id: 2, state: "defer", title: "Задача", external: externalIssue{Key: "APP-42", Column: "На проверке", Priority: "High", URL: "https://example.atlassian.net/browse/APP-42"}}
	for _, width := range []int{14, 15, 30, 70} {
		for _, filter := range []int{0, 3} {
			m := model{tasks: []task{a, b}, w: width, h: 20, filter: filter}
			if filter == 0 {
				m.offset = max(0, len(m.body())-m.page())
			}
			found := false
			for y, row := range strings.Split(ansi.Strip(m.View()), "\n") {
				if strings.Contains(row, "APP-42") {
					found = true
					if width >= 70 && !strings.Contains(row, "T-2 (APP-42 • На проверке • High)") {
						t.Fatal(row)
					}
					x := ansi.StringWidth(row[:strings.Index(row, "APP-42")])
					if m.linkAt(x, y) != b.external.URL || m.linkAt(x+5, y) != b.external.URL || m.linkAt(x-1, y) != "" || m.linkAt(x+6, y) != "" {
						t.Fatal(row, y)
					}
				} else if m.linkAt(3, y) != "" {
					t.Fatal("false hit", row)
				}
			}
			if !found {
				t.Fatal(m.View())
			}
		}
	}
}

func TestOpenJira(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"open", "xdg-open"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n[ \"$#\" = 1 ] && [ \"$1\" = https://example.atlassian.net/browse/APP-42 ]\n"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	if result := openIssue("https://example.atlassian.net/browse/APP-42"); result.err != nil {
		t.Fatal(result.err)
	}
	if result := openIssue("file:///tmp"); result.err == nil {
		t.Fatal("unsafe link")
	}
}

func TestExternalMigrationAndImport(t *testing.T) {
	db, err := openDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Recreate a database containing the legacy schema and existing task.
	_, err = db.Exec(`DROP TRIGGER jira_write; DROP VIEW jira_tasks; DROP VIEW jira_links;
 CREATE TABLE jira_links(task_id INTEGER PRIMARY KEY,path TEXT,site TEXT,issue_key TEXT,board_column TEXT,priority TEXT);
 INSERT INTO tasks(id,project_path,title,project,agent,state,note,updated,revision) VALUES(42,'/repo','Old','repo','Codex','ask','Question',1,1);
 INSERT INTO jira_links VALUES(42,'/repo','https://example.atlassian.net','APP-42','Review','High');`)
	if err != nil {
		t.Fatal(err)
	}
	if err = migrate(db); err != nil {
		t.Fatal(err)
	}
	if err = migrate(db); err != nil {
		t.Fatal(err)
	}
	got, err := importExternal(db, "/repo", "Codex", strings.NewReader(strings.Replace(exampleIssue, "{\"key\"", "{\"source\":\"jira\",\"key\"", 1)), false)
	if err != nil || got != "T-42 APP-42\n" {
		t.Fatal(got, err)
	}
	input := `[{"source":"github","key":"#1","title":"One","url":"https://github.com/a/b/issues/1"},{"source":"github","key":"#1","title":"Two","url":"https://github.com/a/c/issues/1"}]`
	for range 2 {
		if _, err = importExternal(db, "/repo", "Codex", strings.NewReader(input), false); err != nil {
			t.Fatal(err)
		}
	}
	tasks, err := read(db, "/repo")
	if err != nil || len(tasks) != 3 || tasks[0].id != 42 || tasks[0].note != "Question" {
		t.Fatal(tasks, err)
	}
}
