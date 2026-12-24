package main

import (
	"database/sql"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	lg "github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBoard(t *testing.T) {
	db, err := openDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	results := make(chan error, 14)
	for range 14 {
		go func() {
			_, err := change(db, "/a", []string{"add", "Название задачи", "-p", "Проект", "-a", "Codex"})
			results <- err
		}()
	}
	for range 14 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	update := func(state string, id int) {
		t.Helper()
		if _, err := change(db, "/a", []string{state, fmt.Sprint(id), "Какой проект?"}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 12; i > 0; i-- {
		update("done", i)
	}
	update("ask", 14)
	tasks, err := read(db, "/a")
	if err != nil || len(tasks) != 12 || tasks[0].id != 14 || tasks[1].id != 13 || tasks[2].id != 1 || tasks[11].id != 10 {
		t.Fatal(tasks, err)
	}
	for _, w := range []int{16, 24, 32, 52, 100} {
		m := model{w: w, h: 30, tasks: tasks}
		s := ansi.Strip(m.View())
		if !strings.Contains(s, "Какой") || !strings.Contains(s, "TaskDeck") || strings.Count(s, "\n") != 29 {
			t.Fatal(s)
		}
		for _, line := range strings.Split(s, "\n") {
			if ansi.StringWidth(line) > w {
				t.Fatal(line)
			}
		}
	}
	update("work", 14)
	tasks, err = read(db, "/a")
	if err != nil || tasks[0].id != 13 {
		t.Fatal(tasks, err)
	}
}
func TestSetup(t *testing.T) {
	home := t.TempDir()
	for range 2 {
		if err := setup(home, "Codex"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPathsAndMigration(t *testing.T) {
	dir := t.TempDir()
	old, err := sql.Open("sqlite", filepath.Join(dir, "board.sqlite3"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = old.Exec(`CREATE TABLE tasks(id INTEGER PRIMARY KEY,title TEXT,project TEXT,agent TEXT,state TEXT,note TEXT,updated INTEGER,revision INTEGER);
 INSERT INTO tasks VALUES(1,'old','api','Codex','done','',1,1)`)
	if err != nil {
		t.Fatal(err)
	}
	old.Close()
	db, err := openDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a, b := "/one/api", "/two/api"
	id, err := change(db, a, []string{"add", "Первая", "-p", "api"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = change(db, b, []string{"done", fmt.Sprint(id), "wrong"}); err == nil {
		t.Fatal("cross-project update")
	}
	if _, err = change(db, a, []string{"done", fmt.Sprint(id), "ok"}); err != nil {
		t.Fatal(err)
	}
	for range 12 {
		n, err := change(db, b, []string{"add", "Вторая"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = change(db, b, []string{"done", fmt.Sprint(n), "ok"}); err != nil {
			t.Fatal(err)
		}
	}
	for p, count := range map[string]int{a: 1, b: 10, a + "/sub": 0, "": 10} {
		rows, err := read(db, p)
		if err != nil || len(rows) != count {
			t.Fatal(p, rows, err)
		}
	}
	var title string
	if err = db.QueryRow("SELECT title FROM tasks WHERE project_path IS NULL").Scan(&title); err != nil || title != "old" {
		t.Fatal(title, err)
	}
}
func TestLocation(t *testing.T) {
	for _, w := range []int{20, 60} {
		m := model{path: "/Users/test/Projects/taskdeck", w: w, h: 20}
		if !strings.Contains(ansi.Strip(m.View()), "/taskdeck") {
			t.Fatal(m.View())
		}
	}
}

func TestPanelLifetime(t *testing.T) {
	d := t.TempDir()
	check := func(path string, want bool) {
		t.Helper()
		got, err := active(d, path)
		if err != nil || got != want {
			t.Fatal(got, err)
		}
	}
	check("/a", false)
	a, err := registerPanel(d, "/a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := registerPanel(d, "/a")
	if err != nil {
		t.Fatal(err)
	}
	check("/a", true)
	check("/b", false)
	a.Close()
	check("/a", true)
	b.Close()
	check("/a", false)
}

func TestDeferred(t *testing.T) {
	db, err := openDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	runCommand := func(args ...string) string {
		id, err := change(db, "/a", args)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(id)
	}
	render := func() string {
		tasks, err := read(db, "/a")
		if err != nil {
			t.Fatal(err)
		}
		return ansi.Strip(model{tasks: tasks, w: 70, h: 40, showCompleted: true}.View())
	}
	id := runCommand("add", "Проверка")
	runCommand("defer", id, "После релиза")
	for range 12 {
		runCommand("done", runCommand("add", "Тест"), "готово")
	}
	s := render()
	if !strings.Contains(s, "0 active") || !strings.Contains(s, "TODO (1)") || !strings.Contains(s, "После релиза") || strings.Index(s, "TODO") > strings.Index(s, "COMPLETED") {
		t.Fatal(s)
	}
	runCommand("work", id, "Продолжаю")
	if s = render(); strings.Contains(s, "TODO (1)") || !strings.Contains(s, "1 active") || !strings.Contains(s, "Продолжаю") {
		t.Fatal(s)
	}
}

func TestCategoryKeys(t *testing.T) {
	db, err := openDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i, state := range []string{"ask", "work", "todo", "done", "cancel"} {
		id, err := change(db, "/a", []string{"add", fmt.Sprintf("Item%d", i+1)})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := change(db, "/a", []string{state, fmt.Sprint(id), "Причина"}); err != nil {
			t.Fatal(err)
		}
	}
	tasks, err := read(db, "/a")
	if err != nil {
		t.Fatal(err)
	}
	m := model{path: "/a", tasks: tasks, w: 54, h: 30}
	original := m.View()
	if strings.Contains(original, "Item4") || strings.Contains(original, "Item5") || !strings.Contains(original, "Item3") {
		t.Fatal(original)
	}
	for key := '1'; key <= '5'; key++ {
		next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{key}})
		m = next.(model)
		if s := m.View(); strings.Count(s, "Item") != 1 || !strings.Contains(s, "Item"+string(key)) {
			t.Fatal(s)
		}
	}
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd != nil || next.View() != original {
		t.Fatal(next.View())
	}
	toggle := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}}
	next, _ = next.Update(toggle)
	if !strings.Contains(next.View(), "Item4") {
		t.Fatal(next.View())
	}
	next, _ = next.Update(toggle)
	if next.View() != original {
		t.Fatal(next.View())
	}
}

func TestEmptyBoard(t *testing.T) {
	for _, w := range []int{13, 24, 40, 80} {
		m := model{w: w, h: 25, path: "/tmp/demo"}
		view := ansi.Strip(m.View())
		if w >= 24 && !strings.Contains(view, "Watching for tasks") {
			t.Fatal(view)
		}
		for _, line := range strings.Split(view, "\n") {
			if ansi.StringWidth(line) > w {
				t.Fatal(w, line)
			}
		}
	}
}

func TestWrappedCardColors(t *testing.T) {
	old := lg.ColorProfile()
	lg.SetColorProfile(termenv.TrueColor)
	defer lg.SetColorProfile(old)
	m := model{path: "/project", w: 21, h: 30}
	for _, state := range []string{"done", "cancel", "ask", "work"} {
		item := task{id: 42, state: state, title: "Заголовок переносится", note: "Пояснение продолжается", agent: "Очень длинное имя агента"}
		lines := m.card(item, muted)
		title, note := panel.Bold(true), panel
		if state == "ask" {
			note = panel.Foreground(gold).Bold(true)
		}
		if state == "done" || state == "cancel" {
			title = panel.Foreground(muted)
			note = title
		}
		for _, want := range []string{title.Render("переносится"), note.Render("продолжается")} {
			if !strings.Contains(strings.Join(lines, "\n"), want) {
				t.Errorf("%s missing %q in %q", state, want, lines)
			}
		}
		for _, s := range lines {
			if ansi.StringWidth(s) > m.w {
				t.Fatal(s)
			}
		}
	}
	if !strings.Contains(m.View(), lg.NewStyle().Bold(true).Foreground(bg).Background(violet).Render("◈ TaskDeck")) {
		t.Fatalf("expected violet badge %q", strings.Split(m.View(), "\n")[0])
	}
}

func TestCardMetadata(t *testing.T) {
	for _, width := range []int{30, 54, 80} {
		m := model{path: "/repo", w: width}
		item := task{id: 16, state: "done", agent: "Codex", updated: time.Now().Unix(), title: "Название", note: "Пояснение"}
		lines := m.card(item, muted)
		header := ansi.Strip(lines[0])
		if len(lines) != 3 || !strings.Contains(header, "T-16  Codex") || !strings.HasSuffix(header, stamp(item.updated)) || ansi.StringWidth(header) != width {
			t.Fatal(lines)
		}
	}
}

func TestWaitingCard(t *testing.T) {
	old := lg.ColorProfile()
	lg.SetColorProfile(termenv.TrueColor)
	defer lg.SetColorProfile(old)
	item := task{id: 25, agent: "Claude", state: "ask", title: "Сверка очереди", note: "Какие задачи переносим в main?", steps: []step{
		{"Проверить конфликты и тесты для длинного названия шага", ""},
		{"Проверить исправление", ""}, {"Согласовать изменения", ""}, {"Обновить очередь", ""},
	}}
	for _, width := range []int{25, 40, 60} {
		m := model{tasks: []task{item}, path: "/repo", w: width, h: 28}
		raw := m.View()
		out := ansi.Strip(raw)
		for _, want := range []string{"NEEDS YOU (1)", "? Какие", "⏸ ", "░░░░", "0/4"} {
			if !strings.Contains(out, want) {
				t.Fatalf("missing %q in %s", want, out)
			}
		}
		for _, s := range strings.Split(raw, "\n") {
			if ansi.StringWidth(s) > width {
				t.Fatal(s)
			}
			if strings.Contains(s, "\x1b[0m ") {
				t.Fatalf("unpainted space: %q", s)
			}
		}
		m.plans = detailed
		if !strings.Contains(ansi.Strip(m.View()), "шага") {
			t.Fatal("step lost in detailed mode")
		}
	}
}

func TestStatusMarkers(t *testing.T) {
	for _, section := range sections {
		for _, width := range []int{16, 25, 54} {
			m := model{path: "/repo", w: width}
			lines := m.card(task{id: 42, state: section.state, title: "Задача", agent: "Codex"}, section.color)
			header := ansi.Strip(lines[0])
			icon := statusIcons[section.state]
			if ansi.StringWidth(icon) != 1 || !strings.HasPrefix(header, " "+icon+" T-42") || ansi.StringWidth(header) > width || !strings.HasPrefix(ansi.Strip(lines[1]), " │ ") {
				t.Fatal(header)
			}
		}
	}
}

func TestTaskReferences(t *testing.T) {
	for _, s := range []string{"30", "T-30", "t-30", "t30", "T30", "#30"} {
		id, err := parseTaskID(s)
		if err != nil || taskRef(id) != "T-30" {
			t.Fatal(s, id, err)
		}
	}
	for _, s := range []string{"", "t", "t0", "t+30", "-30", "tt30", "T--30", "JIRA-30", "t9223372036854775808"} {
		if _, err := parseTaskID(s); err == nil {
			t.Fatal(s)
		}
	}
	db, err := openDB(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = change(db, "/test", []string{"add", "JIRA-30", "--plan", "Check"}); err != nil {
		t.Fatal(err)
	}
	if _, err = change(db, "/test", []string{"work", "t1", "Review"}); err != nil {
		t.Fatal(err)
	}
	out, err := updatePlan(db, "/test", []string{"plan", "t1"})
	if err != nil || !strings.HasPrefix(out, "T-1 JIRA-30 ") {
		t.Fatal(out, err)
	}
	out, err = updatePlan(db, "/test", []string{"step", "T1", "1", "OK", "--done"})
	if err != nil || out != "T-1" {
		t.Fatal(out, err)
	}
}
