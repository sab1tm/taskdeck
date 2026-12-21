package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

const importUsage = `taskdeck import -a AGENT < issues.json
Input: [{"source":"github","key":"#42","title":"Fix report","column":"Review","priority":"High","url":"https://github.com/example/repo/issues/42"}]
Source, key, title and HTTPS URL are required. Column and priority are optional.
Repeating a source and URL updates its card in this directory.`

const createExternal = `
CREATE TABLE IF NOT EXISTS external_links(
 task_id INTEGER PRIMARY KEY REFERENCES tasks(id) ON DELETE CASCADE,
 path TEXT NOT NULL, source TEXT NOT NULL, url TEXT NOT NULL, issue_key TEXT NOT NULL,
 board_column TEXT NOT NULL, priority TEXT NOT NULL,
 UNIQUE(path,source,url)
);
CREATE VIEW IF NOT EXISTS external_tasks AS
 SELECT t.project_path,t.project,t.agent,t.title,j.source,j.url,j.issue_key,j.board_column,j.priority,
 'T-'||t.id AS task_ref,t.state
 FROM tasks t JOIN external_links j ON j.task_id=t.id;
CREATE TRIGGER IF NOT EXISTS external_write INSTEAD OF INSERT ON external_tasks BEGIN
 SELECT CASE WHEN coalesce(new.project_path,'') NOT LIKE '/%' OR
 coalesce(trim(new.title),'')='' OR coalesce(trim(new.agent),'')='' OR
 coalesce(trim(new.source),'')='' OR coalesce(trim(new.issue_key),'')='' OR
 coalesce(new.url,'') NOT GLOB 'https://*'
 THEN RAISE(ABORT,'Invalid external task fields') END;
 INSERT INTO tasks(project_path,project,agent,title,state,note,updated,revision)
 SELECT new.project_path,coalesce(new.project,new.project_path),new.agent,new.title,'defer','',
 cast(strftime('%s','now') AS INTEGER),coalesce((SELECT max(revision) FROM tasks),0)+1
 WHERE NOT EXISTS(SELECT 1 FROM external_links WHERE path=new.project_path AND source=lower(trim(new.source)) AND url=new.url);
 INSERT INTO external_links(task_id,path,source,url,issue_key,board_column,priority)
 SELECT last_insert_rowid(),new.project_path,lower(trim(new.source)),new.url,new.issue_key,coalesce(new.board_column,''),coalesce(new.priority,'') WHERE changes()=1;
 UPDATE external_links SET issue_key=new.issue_key,board_column=coalesce(new.board_column,''),priority=coalesce(new.priority,'')
 WHERE path=new.project_path AND source=lower(trim(new.source)) AND url=new.url;
 UPDATE tasks SET title=new.title WHERE id=(SELECT task_id FROM external_links
 WHERE path=new.project_path AND source=lower(trim(new.source)) AND url=new.url) AND title<>new.title;
END;`

// Migrate atomically, retaining IDs, plans, status, and the old SQL write interface.
func migrateExternal(tx *sql.Tx) error {
	if _, err := tx.Exec(createExternal); err != nil {
		return err
	}
	var old int
	if err := tx.QueryRow("SELECT count(*) FROM sqlite_master WHERE type='table' AND name='jira_links'").Scan(&old); err != nil {
		return err
	}
	if old != 0 {
		if _, err := tx.Exec(`INSERT INTO external_links(task_id,path,source,url,issue_key,board_column,priority)
 SELECT task_id,path,'jira',site||'/browse/'||issue_key,issue_key,board_column,priority FROM jira_links;
 DROP TRIGGER IF EXISTS jira_write;
 DROP VIEW IF EXISTS jira_tasks;
 DROP TABLE jira_links;`); err != nil {
			return err
		}
	}
	_, err := tx.Exec(`
 CREATE VIEW IF NOT EXISTS jira_links AS SELECT task_id,path,
 substr(url,1,length(url)-length('/browse/'||issue_key)) AS site,issue_key,board_column,priority
 FROM external_links WHERE source='jira';
 CREATE VIEW IF NOT EXISTS jira_tasks AS
 SELECT t.project_path,t.project,t.agent,t.title,j.site,j.issue_key,j.board_column,j.priority,
 'T-'||t.id AS task_ref,t.state FROM tasks t JOIN jira_links j ON j.task_id=t.id;
 CREATE TRIGGER IF NOT EXISTS jira_write INSTEAD OF INSERT ON jira_tasks BEGIN
 INSERT INTO external_tasks(project_path,project,agent,title,source,url,issue_key,board_column,priority)
 VALUES(new.project_path,new.project,new.agent,new.title,'jira',new.site||'/browse/'||new.issue_key,new.issue_key,new.board_column,new.priority);
 END;`)
	return err
}

type externalIssue struct {
	Source, Key, Title, Column, Priority, URL string
}

var jiraURL = regexp.MustCompile(`^(https://[a-zA-Z0-9][a-zA-Z0-9.-]*[a-zA-Z0-9](:[0-9]+)?)/browse/([A-Z][A-Z0-9_]*-[1-9][0-9]*)$`)

func validIssueURL(value string) bool {
	u, err := url.Parse(value)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Opaque == "" && !strings.ContainsAny(value, "\r\n\t ")
}

func importExternal(db *sql.DB, path, agent string, in io.Reader, legacy bool) (string, error) {
	var issues []externalIssue
	dec := json.NewDecoder(in)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&issues); err != nil {
		return "", fmt.Errorf("External task JSON: %w", err)
	}
	if len(issues) == 0 || dec.Decode(new(any)) != io.EOF || clean(agent) == "" {
		return "", errors.New(importUsage)
	}
	tx, err := db.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var out strings.Builder
	for i, j := range issues {
		j.Source = strings.ToLower(clean(j.Source))
		j.Key = clean(j.Key)
		if legacy || j.Source == "jira" {
			match := jiraURL.FindStringSubmatch(j.URL)
			if match == nil || match[3] != j.Key {
				return "", fmt.Errorf("invalid Jira link for issue %d", i+1)
			}
			j.Source = "jira"
			j.URL = strings.ToLower(match[1]) + "/browse/" + j.Key
		}
		if j.Source == "" || j.Key == "" || clean(j.Title) == "" || !validIssueURL(j.URL) {
			return "", fmt.Errorf("invalid external issue %d: source, key, title and HTTPS URL required", i+1)
		}
		_, err = tx.Exec(`INSERT INTO external_tasks(project_path,project,agent,title,source,url,issue_key,board_column,priority) VALUES(?,?,?,?,?,?,?,?,?)`, path, filepath.Base(path), clean(agent), clean(j.Title), j.Source, j.URL, j.Key, clean(j.Column), clean(j.Priority))
		if err != nil {
			return "", err
		}
		var ref int64
		if err = tx.QueryRow(`SELECT task_id FROM external_links WHERE path=? AND source=? AND url=?`, path, j.Source, j.URL).Scan(&ref); err != nil {
			return "", err
		}
		fmt.Fprintf(&out, "%s %s\n", taskRef(ref), j.Key)
	}
	return out.String(), tx.Commit()
}

type openResult struct{ err error }

func openIssue(link string) openResult {
	if !validIssueURL(link) {
		return openResult{errors.New("invalid external task link")}
	}
	opener := "xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "open"
	}
	return openResult{exec.Command(opener, link).Run()}
}
