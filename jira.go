package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

const jiraUsage = `taskdeck jira -a AGENT < issues.json
Input: [{"key":"APP-42","title":"Проверить отчёт","column":"Review","priority":"High","url":"https://example.atlassian.net/browse/APP-42"}]
Use the actual board column. Repeating a key on the same site updates its card in this directory.`

// jira_tasks is also a write interface for agents with direct SQLite access.
// Keep local state, notes, plan and completion order independent of Jira refreshes.
const createJira = `
CREATE TABLE IF NOT EXISTS jira_links(
 task_id INTEGER PRIMARY KEY REFERENCES tasks(id) ON DELETE CASCADE,
 path TEXT NOT NULL, site TEXT NOT NULL, issue_key TEXT NOT NULL,
 board_column TEXT NOT NULL, priority TEXT NOT NULL,
 UNIQUE(path,site,issue_key)
);
CREATE VIEW IF NOT EXISTS jira_tasks AS
 SELECT t.project_path,t.project,t.agent,t.title,j.site,j.issue_key,j.board_column,j.priority,
 'T-'||t.id AS task_ref,t.state
 FROM tasks t JOIN jira_links j ON j.task_id=t.id;
CREATE TRIGGER IF NOT EXISTS jira_write INSTEAD OF INSERT ON jira_tasks BEGIN
 SELECT CASE WHEN coalesce(new.project_path,'') NOT LIKE '/%' OR
 coalesce(trim(new.title),'')='' OR coalesce(trim(new.agent),'')='' OR
 coalesce(trim(new.board_column),'')='' OR coalesce(trim(new.priority),'')='' OR
 coalesce(new.site,'') NOT GLOB 'https://*' OR coalesce(new.issue_key,'') NOT GLOB '[A-Z]*-[0-9]*'
 THEN RAISE(ABORT,'Invalid Jira fields') END;
 INSERT INTO tasks(project_path,project,agent,title,state,note,updated,revision)
 SELECT new.project_path,coalesce(new.project,new.project_path),new.agent,new.title,'defer','',
 cast(strftime('%s','now') AS INTEGER),coalesce((SELECT max(revision) FROM tasks),0)+1
 WHERE NOT EXISTS(SELECT 1 FROM jira_links WHERE path=new.project_path AND site=new.site AND issue_key=new.issue_key);
 INSERT INTO jira_links(task_id,path,site,issue_key,board_column,priority)
 SELECT last_insert_rowid(),new.project_path,new.site,new.issue_key,new.board_column,new.priority WHERE changes()=1;
 UPDATE jira_links SET board_column=new.board_column,priority=new.priority
 WHERE path=new.project_path AND site=new.site AND issue_key=new.issue_key;
 UPDATE tasks SET title=new.title WHERE id=(SELECT task_id FROM jira_links
 WHERE path=new.project_path AND site=new.site AND issue_key=new.issue_key) AND title<>new.title;
END;`

type jiraIssue struct {
	Key, Title, Column, Priority, URL string
}

var jiraURL = regexp.MustCompile(`^(https://[a-zA-Z0-9][a-zA-Z0-9.-]*[a-zA-Z0-9](:[0-9]+)?)/browse/([A-Z][A-Z0-9_]*-[1-9][0-9]*)$`)

func importJira(db *sql.DB, path, agent string, in io.Reader) (string, error) {
	var issues []jiraIssue
	dec := json.NewDecoder(in)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&issues); err != nil {
		return "", fmt.Errorf("Jira JSON: %w", err)
	}
	if len(issues) == 0 || dec.Decode(new(any)) != io.EOF || clean(agent) == "" {
		return "", errors.New(jiraUsage)
	}
	tx, err := db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var out strings.Builder
	for i, j := range issues {
		match := jiraURL.FindStringSubmatch(j.URL)
		if match == nil || j.Key != match[3] || clean(j.Title) == "" || clean(j.Column) == "" || clean(j.Priority) == "" {
			return "", fmt.Errorf("invalid Jira issue %d: check title, column, priority and HTTPS /browse/KEY link", i+1)
		}
		site := strings.ToLower(match[1])
		_, err = tx.Exec(`INSERT INTO jira_tasks(project_path,project,agent,title,site,issue_key,board_column,priority) VALUES(?,?,?,?,?,?,?,?)`, path, filepath.Base(path), clean(agent), clean(j.Title), site, j.Key, clean(j.Column), clean(j.Priority))
		if err != nil {
			return "", err
		}
		var ref int64
		if err = tx.QueryRow(`SELECT task_id FROM jira_links WHERE path=? AND site=? AND issue_key=?`, path, site, j.Key).Scan(&ref); err != nil {
			return "", err
		}
		fmt.Fprintf(&out, "%s %s\n", taskRef(ref), j.Key)
	}
	return out.String(), tx.Commit()
}

type openResult struct{ err error }

func openIssue(link string) openResult {
	if !jiraURL.MatchString(link) {
		return openResult{errors.New("invalid Jira link")}
	}
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	return openResult{exec.Command(opener, link).Run()}
}
