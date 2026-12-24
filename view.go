package main

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	lg "github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type model struct {
	plans         planMode
	path          string
	db            *sql.DB
	tasks         []task
	w, h, offset  int
	showCompleted bool
	help          bool
	filter        int
	savedOffset   int
	err           error
	openFailed    bool
}

type tick struct{}

func (m model) hasExternal() bool {
	for _, t := range m.tasks {
		if t.external.Key != "" {
			return true
		}
	}
	return false
}
func (m model) Init() tea.Cmd {
	if m.hasExternal() {
		return tea.Batch(nextTick(), tea.EnableMouseCellMotion)
	}
	return nextTick()
}
func nextTick() tea.Cmd {
	return tea.Tick(600*time.Millisecond, func(time.Time) tea.Msg { return tick{} })
}
func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch v := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = v.Width, v.Height
	case openResult:
		m.openFailed = v.err != nil
	case tea.MouseMsg:
		switch v.Button {
		case tea.MouseButtonWheelUp:
			m.offset -= 3
		case tea.MouseButtonWheelDown:
			m.offset += 3
		case tea.MouseButtonLeft:
			if v.Action == tea.MouseActionPress {
				if link := m.linkAt(v.X, v.Y); link != "" {
					return m, func() tea.Msg { return openIssue(link) }
				}
			}
		default:
			return m, nil
		}
	case tick:
		wasLinked := m.hasExternal()
		tasks, err := read(m.db, m.path)
		m.err = err
		if err == nil {
			var latest int64
			for _, t := range m.tasks {
				latest = max(latest, t.revision)
			}
			for _, t := range tasks {
				if t.state == "ask" && t.revision > latest && m.filter <= 1 {
					m.offset = 0
				}
			}
			m.tasks = tasks
		}
		cmd = nextTick()
		if wasLinked != m.hasExternal() {
			mouse := tea.Cmd(tea.EnableMouseCellMotion)
			if wasLinked {
				mouse = tea.DisableMouse
			}
			cmd = tea.Batch(cmd, mouse)
		}
	case tea.KeyMsg:
		m.openFailed = false
		switch v.String() {
		case "1", "2", "3", "4", "5":
			if m.filter == 0 {
				m.savedOffset = m.offset
			}
			m.filter = int(v.String()[0] - '0')
			m.offset = 0
		case "p", "з":
			m.plans = (m.plans + 1) % 3
		case "?":
			m.help = !m.help
		case "esc":
			m.help = false
			if m.filter != 0 {
				m.offset = m.savedOffset
				m.filter = 0
			}
		case "q", "й", "ctrl+c":
			return m, tea.Quit
		case "down", "j":
			m.offset++
		case "up", "k":
			m.offset--
		case "pgdown":
			m.offset += m.page()
		case "pgup":
			m.offset -= m.page()
		case "g", "home":
			m.offset = 0
		case "G", "end":
			m.offset = len(m.body())
		case "d", "в":
			if m.filter == 0 {
				m.showCompleted = !m.showCompleted
			}
		}
	}
	m.offset = max(0, min(m.offset, len(m.body())-m.page()))
	return m, cmd
}

const (
	bg     = lg.Color("#0E1117")
	mint   = lg.Color("#74DFBE")
	gold   = lg.Color("#FFC46B")
	violet = lg.Color("#B7A4FF")
	muted  = lg.Color("#94A3BD")
	line   = lg.Color("#394960")
)

var panel = lg.NewStyle().Background(bg).Foreground(lg.Color("#BCBEC4"))

func ink(c lg.TerminalColor, s string) string { return panel.Foreground(c).Render(s) }
func fit(s string, w int) string              { return ansi.Truncate(s, max(0, w), "…") }
func pair(left, right string, w int) string {
	gap := w - lg.Width(left) - lg.Width(right)
	if gap < 1 {
		return fit(left, w)
	}
	return left + panel.Render(strings.Repeat(" ", gap)) + right
}
func stamp(ts int64) string {
	t := time.Unix(ts, 0)
	if t.Format("20060102") == time.Now().Format("20060102") {
		return t.Format("15:04")
	}
	return t.Format("02 Jan 15:04")
}

var sections = []struct {
	state, label, short string
	color               lg.TerminalColor
}{
	{"ask", "NEEDS YOU", "Ask", gold},
	{"work", "IN PROGRESS", "Work", mint},
	{"defer", "TODO", "ToDo", violet},
	{"done", "COMPLETED", "Done", muted},
	{"cancel", "CANCELLED", "Cancelled", lg.Color("#FF8E9D")},
}

var statusIcons = map[string]string{
	"ask": "◆", "work": "▶", "defer": "○", "done": "✓", "cancel": "×",
}

func (m model) card(t task, c lg.TerminalColor) []string {
	return m.cardRows(t, c, nil, 0)
}

type externalHit struct {
	left, right int
	url         string
}

func (m model) cardRows(t task, c lg.TerminalColor, links map[int]externalHit, start int) []string {
	w := max(1, m.w-3)
	title, note := panel.Bold(true), panel
	subdued := panel.Foreground(muted)
	switch t.state {
	case "defer":
		note = subdued
	case "ask":
		note = panel.Foreground(gold).Bold(true)
	case "done", "cancel":
		title, note = subdued, subdued
	}
	// Keep metadata separate from wrapped task text.
	marker := panel.Foreground(c).Bold(true)
	id := marker.Render(taskRef(t.id))
	var separateKey, remainingMeta string
	if j := t.external; j.Key != "" {
		key := panel.Foreground(violet).Underline(true).Render(j.Key)
		meta := ""
		for _, field := range []string{j.Column, j.Priority} {
			if field != "" {
				meta += " • " + field
			}
		}
		meta += ")"
		label := subdued.Render("(") + key + subdued.Render(meta)
		if lg.Width(id)+1+lg.Width(label) > w {
			label = subdued.Render("(") + key
			remainingMeta = strings.TrimSpace(meta)
		}
		if lg.Width(id)+1+lg.Width(label) <= w {
			if links != nil {
				x := 3 + lg.Width(id) + 2
				links[start] = externalHit{x, x + lg.Width(key), j.URL}
			}
			id += panel.Render(" ") + label
		} else {
			separateKey = label
		}
	}
	clock := stamp(t.updated)
	grey := lg.Color("#7889A5")
	agent := t.agent
	if m.path == "" {
		agent += " · " + t.project
	}
	space := w - lg.Width(id) - lg.Width(clock) - 3
	var lines []string
	if space >= 5 {
		left := id + panel.Render("  ") + ink(muted, fit(agent, space))
		lines = []string{pair(left, ink(grey, clock), w)}
	} else if t.external.Key != "" && lg.Width(id)+3 > w {
		lines = []string{id, pair(ink(muted, fit(agent, max(1, w-lg.Width(clock)-1))), ink(grey, clock), w)}
	} else {
		lines = []string{fit(id+panel.Render("  ")+ink(muted, agent), w), ink(grey, clock)}
	}
	appendWrapped := func(text string, style lg.Style) {
		for _, part := range strings.Split(ansi.Wrap(text, w, ""), "\n") {
			lines = append(lines, style.Render(part))
		}
	}
	if j := t.external; j.Key != "" {
		if separateKey != "" {
			if links != nil {
				links[start+len(lines)] = externalHit{4, 4 + lg.Width(j.Key), j.URL}
			}
			lines = append(lines, fit(separateKey, w))
		}
		if remainingMeta != "" {
			appendWrapped(remainingMeta, subdued)
		}
	}
	appendWrapped(t.title, title)
	if t.note != "" {
		switch t.state {
		case "ask":
			lines = append(lines, "")
			question := strings.TrimPrefix(t.note, "? ")
			lines = append(lines, wrappedItem("? ", question, w, note, note)...)
			if len(t.steps) > 0 {
				lines = append(lines, "")
			}
		case "defer":
			if !strings.EqualFold(t.note, t.title) {
				lines = append(lines, wrappedItem("↳ ", t.note, w, subdued, subdued)...)
			}
		default:
			appendWrapped(t.note, note)
		}
	}
	lines = append(lines, planLines(t, w, m.plans)...)
	for i, s := range lines {
		prefix := " " + ink(line, "│")
		if i == 0 {
			prefix = " " + marker.Render(statusIcons[t.state])
		}
		lines[i] = prefix + panel.Render(" ") + s
	}
	return lines
}

func (m model) linkAt(x, y int) string {
	if m.help || m.w < 13 || m.h < 5 || y < 2 || y >= m.h-2 || x < 3 || x >= m.w {
		return ""
	}
	links := make(map[int]externalHit)
	rows := m.bodyRows(links)
	first := min(m.offset, max(0, len(rows)-m.page()))
	issue := links[first+y-2]
	if x < issue.left || x >= issue.right {
		return ""
	}
	return issue.url
}

func (m model) body() []string { return m.bodyRows(nil) }
func (m model) bodyRows(links map[int]externalHit) []string {
	var rows []string
	for i, section := range sections {
		if m.filter != 0 && m.filter != i+1 {
			continue
		}
		if m.filter == 0 && (section.state == "cancel" || !m.showCompleted && section.state == "done") {
			continue
		}
		var items []task
		for _, t := range m.tasks {
			if t.state == section.state {
				items = append(items, t)
			}
		}
		if len(items) == 0 && m.filter == 0 {
			continue
		}
		heading := fmt.Sprintf(" %s (%d) ", section.label, len(items))
		rows = append(rows, panel.Foreground(section.color).Bold(true).Render(heading)+ink(line, strings.Repeat("─", max(0, m.w-lg.Width(heading)-1))))
		if len(items) == 0 {
			rows = append(rows, ink(muted, "   No tasks"))
		}
		for _, t := range items {
			rows = append(rows, m.cardRows(t, section.color, links, len(rows))...)
		}
	}
	if len(rows) == 0 {
		return []string{"", "   No tasks"}
	}
	return rows
}

func (m model) shortcuts() string {
	var keys []string
	for i, s := range sections {
		label := s.short
		if m.w < 44 {
			label = statusIcons[s.state]
		}
		key := fmt.Sprintf("%d %s", i+1, label)
		if m.w < 25 {
			key = fmt.Sprint(i + 1)
		}
		if m.filter == i+1 {
			key = lg.NewStyle().Reverse(true).Render(key)
		}
		keys = append(keys, ink(s.color, key))
	}
	return " " + strings.Join(keys, panel.Render("  "))
}

func (m model) page() int { return max(1, m.h-4) }
func (m model) location() string {
	if m.path == "" {
		return "All projects"
	}
	return clean(m.path)
}

func (m model) View() string {
	if m.w < 13 || m.h < 5 {
		return fit("TaskDeck", m.w)
	}
	ask, work := 0, 0
	hasCompleted := false
	for _, t := range m.tasks {
		switch t.state {
		case "ask":
			ask++
		case "work":
			work++
		case "done":
			hasCompleted = true
		}
	}
	status := fmt.Sprintf("%d active", work)
	color := muted
	if ask > 0 {
		status = fmt.Sprintf("%d waiting", ask)
		color = gold
	}
	if m.openFailed {
		status = "Open failed"
		color = gold
	}
	if m.err != nil {
		status = "Offline"
		color = gold
	}
	badge := lg.NewStyle().Bold(true).Foreground(bg).Background(violet).Padding(0, 1).Render("◈ TaskDeck")
	bar := panel.Background(lg.Color("#1B2333")).Foreground(color)
	width := m.w - lg.Width(badge)
	header := badge + bar.Width(width).Render(fit("  "+status, width))
	rows := []string{header, ink(muted, " "+ansi.TruncateLeft(m.location(), lg.Width(m.location())-m.w+3, "…"))}
	body := m.body()
	empty := len(body) == 2 && strings.TrimSpace(ansi.Strip(body[1])) == "No tasks"
	if (empty || m.help) && m.page() >= 6 && m.w >= 24 {
		title, detail := "No tasks yet", "Watching for tasks"
		if m.filter > 0 {
			title = sections[m.filter-1].label
			detail = "No tasks here"
		}
		if hasCompleted && !m.showCompleted && m.filter == 0 {
			title = "No active tasks"
			detail = "d  Show completed"
		}
		if m.help {
			title = "TaskDeck keys"
			detail = "1–5  Filter tasks\nd  Toggle completed\np  Cycle plans\n↑↓  Scroll   q  Quit\nClick issue key to open\nEsc  Back"
		}
		box := panel.Border(lg.RoundedBorder()).BorderForeground(line).BorderBackground(bg).Padding(1, 2).Align(lg.Center)
		message := panel.Bold(true).Foreground(violet).Render(title) + "\n" + ink(muted, detail)
		card := box.Render(message)
		if lg.Width(card) <= m.w && lg.Height(card) <= m.page() {
			body = strings.Split(lg.Place(m.w, m.page(), lg.Center, lg.Center, card, lg.WithWhitespaceBackground(bg)), "\n")
		}
	}
	start := min(m.offset, max(0, len(body)-m.page()))
	end := min(len(body), start+m.page())
	rows = append(rows, body[start:end]...)
	for len(rows) < m.h-2 {
		rows = append(rows, "")
	}
	help := " Esc back  ↑↓ scroll  q quit"
	for _, t := range m.tasks {
		if len(t.steps) > 0 && t.state != "cancel" {
			help = " p plans  Esc back  q quit"
			if m.w >= 42 {
				help = " p plans: " + []string{"auto", "compact", "all"}[m.plans] + "  Esc back  q quit"
			}
			break
		}
	}
	if m.w < 30 {
		help = " p plan  Esc  q"
	}
	pos := ""
	if len(body) > m.page() {
		pos = fmt.Sprintf("%d/%d", end, len(body))
	}
	if empty && !m.help && m.filter == 0 && m.page() >= 6 && m.w >= 24 {
		rows = append(rows, "", pair("", ink(violet, "? "), m.w))
	} else {
		rows = append(rows, m.shortcuts(), pair(ink(muted, help), ink(muted, pos+" ?"), m.w-1))
	}
	for i, s := range rows {
		if i != 0 {
			rows[i] = panel.Width(m.w).Render(fit(s, m.w))
		}
	}
	return strings.Join(rows, "\n")
}
