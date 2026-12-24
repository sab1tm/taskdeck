package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestPlanLifecycle(t *testing.T) {
	db, err := openDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	path := "/project"
	id, err := change(db, path, []string{"add", "Проверка"})
	if err != nil {
		t.Fatal(err)
	}
	key := fmt.Sprint(id)
	edit := func(ok bool, cmd string, extra ...string) {
		t.Helper()
		_, err := updatePlan(db, path, append([]string{cmd, key}, extra...))
		if ok != (err == nil) {
			t.Fatalf("%s %v: %v", cmd, extra, err)
		}
	}
	set := func(ok bool, state string) {
		t.Helper()
		_, err := change(db, path, []string{state, key, "Текст"})
		if ok != (err == nil) {
			t.Fatalf("%s: %v", state, err)
		}
	}
	load := func() task {
		t.Helper()
		data, err := read(db, path)
		if err != nil || len(data) != 1 {
			t.Fatal(data, err)
		}
		return data[0]
	}
	edit(true, "plan", "Обзор", "Тест")
	edit(false, "step", "2", "Рано")
	edit(true, "step", "1", "Готов первый этап")
	edit(true, "step", "1", "Готов первый этап")
	edit(false, "step", "1", "Повтор")
	edit(false, "plan", "Замена", " ")
	if load().steps[1].title != "Тест" {
		t.Fatal("lost plan after invalid edit")
	}
	if _, err := updatePlan(db, "/other", []string{"plan", key, "other"}); err == nil {
		t.Fatal("cross-project edit")
	}
	set(true, "ask")
	edit(true, "plan", "Доработка", "Тест")
	edit(false, "step", "2", "Нет")
	item := load()
	if item.note != "Текст" || item.state != "ask" || item.completed() != 1 || len(item.steps) != 3 || item.steps[0].result != "Готов первый этап" {
		t.Fatal(item)
	}
	set(true, "todo")
	set(true, "work")
	set(false, "done")
	edit(true, "step", "2", "Исправлено")
	edit(true, "step", "3", "Проверено")
	set(true, "done")
	edit(false, "plan", "Ещё")
	if item = load(); item.completed() != 3 || item.note != "Текст" {
		t.Fatal(item)
	}
	set(true, "work")
	edit(true, "plan", "Новое")
	edit(true, "plan", "--clear")
	if len(load().steps) != 3 {
		t.Fatal("completed steps lost")
	}
}

func TestPlanDisplay(t *testing.T) {
	item := task{state: "work", title: "Задача", steps: []step{{"Изучить", "Проверил реализацию"}, {"Правки", ""}, {"Проверить", ""}}}
	for _, width := range []int{13, 22, 40, 60} {
		m := model{tasks: []task{item}, w: width, h: 36}
		view := ansi.Strip(m.View())
		for _, symbol := range []string{"✓", "↳", "▶", "○", "1/3"} {
			if !strings.Contains(view, symbol) {
				t.Fatal(view)
			}
		}
		for _, s := range strings.Split(view, "\n") {
			if ansi.StringWidth(s) > width {
				t.Fatal(s)
			}
		}
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}})
		if v := next.View(); strings.Contains(v, "↳") || !strings.Contains(v, "▶") {
			t.Fatal(v)
		}
		m.tasks[0].state = "done"
		m.filter = 4
		if strings.Contains(m.View(), "↳") {
			t.Fatal("expanded by default")
		}
		m.plans = detailed
		if !strings.Contains(m.View(), "↳") {
			t.Fatal("missing history")
		}
	}
}

func TestPlanSkillUpgrade(t *testing.T) {
	home := t.TempDir()
	file := filepath.Join(home, ".codex/skills/taskdeck/SKILL.md")
	if err := setup(home, "Codex"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	old := string(data)
	if !strings.Contains(old, "--plan") || !strings.Contains(old, "--done") {
		t.Fatal("missing instructions")
	}
	if err := os.WriteFile(file, []byte(old+"custom"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := setup(home, "Codex"); err == nil {
		t.Fatal("overwrote custom skill")
	}
}

func TestCompactWorkflow(t *testing.T) {
	db, err := openDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	const path = "/project"
	if _, err := change(db, path, []string{"add", "Bad", "--plan", "ok", " "}); err == nil {
		t.Fatal("accepted empty step")
	}
	if tasks, err := read(db, path); err != nil || len(tasks) != 0 {
		t.Fatal("partial task", tasks, err)
	}
	for _, summary := range []string{"", "Overall result"} {
		id, err := change(db, path, []string{"add", "Goal", "-a", "Claude", "--plan", "First", "Second"})
		if err != nil {
			t.Fatal(err)
		}
		key := fmt.Sprint(id)
		if _, err := updatePlan(db, path, []string{"step", key, "1", "Early", "--done"}); err == nil {
			t.Fatal("closed early")
		}
		if _, err := updatePlan(db, path, []string{"step", key, "1", "Prior result"}); err != nil {
			t.Fatal(err)
		}
		if _, err := change(db, path, []string{"ask", key, "Question?"}); err != nil {
			t.Fatal(err)
		}
		out, err := activeSummary(db, path)
		if err != nil || out != "T-"+key+" ask Claude: Goal | step 2/2: Second | Question?\n" {
			t.Fatal(out, err)
		}
		if out, err := activeSummary(db, "/other"); err != nil || out != "" {
			t.Fatal(out, err)
		}
		if _, err := change(db, path, []string{"work", key, "Continue"}); err != nil {
			t.Fatal(err)
		}
		args := []string{"step", key, "2", "Last result", "--done"}
		if summary != "" {
			args = append(args, summary)
		} else {
			summary = "Last result"
		}
		for range 2 {
			if _, err := updatePlan(db, path, args); err != nil {
				t.Fatal(err)
			}
		}
		if out, err := activeSummary(db, path); err != nil || out != "" {
			t.Fatal(out, err)
		}
		rows, err := read(db, path)
		if err != nil || rows[0].state != "done" || rows[0].note != summary || rows[0].steps[1].result != "Last result" {
			t.Fatal(rows, err)
		}
	}
}

func TestSetupAfterBinaryMove(t *testing.T) {
	home := t.TempDir()
	if err := setup(home, "Claude"); err != nil {
		t.Fatal(err)
	}
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	files := []string{".claude/CLAUDE.md", ".claude/skills/taskdeck/SKILL.md"}
	for i, file := range files {
		path := filepath.Join(home, file)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ReplaceAll(string(data), bin, "/old/taskdeck")
		if i == 0 {
			text = "Keep my instructions.\n" + text
		}
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := setup(home, "Claude"); err != nil {
		t.Fatal(err)
	}
	for i, file := range files {
		data, err := os.ReadFile(filepath.Join(home, file))
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if !strings.Contains(text, bin) || strings.Contains(text, "/old/taskdeck") || i == 0 && !strings.HasPrefix(text, "Keep my instructions.") {
			t.Fatal(text)
		}
	}
}
