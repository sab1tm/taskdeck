package main

import (
	"fmt"
	"strings"

	lg "github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type planMode int

const (
	automatic planMode = iota
	compact
	detailed
)

// Keep each continuation aligned and styled after a terminal line break.
func wrappedItem(icon, text string, width int, marker, body lg.Style) []string {
	indent := lg.Width(icon)
	parts := strings.Split(ansi.Wrap(text, max(1, width-indent), ""), "\n")
	for i, part := range parts {
		prefix := panel.Render(strings.Repeat(" ", indent))
		if i == 0 {
			prefix = marker.Render(icon)
		}
		parts[i] = prefix + body.Render(part)
	}
	return parts
}

func planLines(t task, w int, mode planMode) []string {
	total := len(t.steps)
	if total == 0 {
		return nil
	}
	completed := t.completed()
	active := t.state == "work" || t.state == "ask"
	expanded := mode == detailed || (mode == automatic && active)
	if mode != detailed && (t.state == "done" || t.state == "cancel") {
		return nil
	}
	count := fmt.Sprintf("%d/%d", completed, total)
	barWidth := min(16, max(0, w-lg.Width(count)-3))
	filled := barWidth * completed / total
	progress := ink(mint, strings.Repeat("█", filled)) + ink(lg.Color("#576982"), strings.Repeat("░", barWidth-filled)) + ink(muted, "  "+count)
	lines := []string{fit(progress, w)}
	appendLine := func(icon string, color lg.TerminalColor, text string, style lg.Style) {
		if t.state == "ask" && mode != detailed {
			text = fit(text, max(1, w-lg.Width(icon)))
		}
		lines = append(lines, wrappedItem(icon, text, w, panel.Foreground(color), style)...)
	}
	for i, s := range t.steps {
		switch {
		case i < completed:
			if !expanded {
				continue
			}
			appendLine("✓ ", mint, s.title, panel.Foreground(muted))
			appendLine("  ↳ ", line, s.result, panel.Foreground(lg.Color("#8495AD")))
		case i == completed && active:
			color := mint
			icon := "▶ "
			if t.state == "ask" {
				color = muted
				icon = "⏸ "
			}
			appendLine(icon, color, s.title, panel.Foreground(color).Bold(true))
		case expanded:
			appendLine("○ ", lg.Color("#7889A5"), s.title, panel.Foreground(muted))
		}
	}
	return lines
}
