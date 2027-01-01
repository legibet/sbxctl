package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/legibet/sbxctl/internal/sbx"
)

func TestLogsLevelPauseLatestAndFilter(t *testing.T) {
	w := newLogs(newTheme(), newKeyMap(), nil)
	w.setSize(80, 21)
	w.setDefaultLevel(sbx.LevelDebug)
	for _, want := range []sbx.LogLevel{sbx.LevelInfo, sbx.LevelWarn, sbx.LevelError, sbx.LevelDebug} {
		w.handleKey(keyPress('L'))
		if w.level != want {
			t.Fatalf("level after cycle = %s, want %s", w.level, want)
		}
	}

	w.apply(sbx.LogBatch{Reset: true, Entries: []sbx.LogEntry{
		{Level: sbx.LevelInfo, Message: "\x1b[32mINFO[1]\x1b[0m ready"},
		{Level: sbx.LevelWarn, Message: "\x1b[33mWARN[2]\x1b[0m first Needle"},
	}})
	w.handleKey(keyPress(' '))
	w.apply(sbx.LogBatch{Entries: []sbx.LogEntry{
		{Level: sbx.LevelDebug, Message: "DEBUG[3] second needle"},
		{Level: sbx.LevelError, Message: "ERROR[4] failed"},
	}})
	if w.follow || w.unread != 2 {
		t.Fatalf("paused state = follow %v unread %d, want false and 2", w.follow, w.unread)
	}
	w.handleKey(keyPress('G'))
	if !w.follow || w.unread != 0 || w.cursor.index != len(w.rows)-1 {
		t.Fatalf("latest state = follow %v unread %d index %d", w.follow, w.unread, w.cursor.index)
	}

	w.setFilter("needle")
	view := w.view()
	if !strings.Contains(view, w.theme.accentText.Render("Needle")) {
		t.Fatalf("filtered view does not contain accent-styled match: %q", view)
	}
	stripped := ansi.Strip(view)
	for _, message := range []string{"WARN[2] first Needle", "DEBUG[3] second needle"} {
		if !strings.Contains(stripped, message) {
			t.Fatalf("filtered view does not contain %q", message)
		}
	}
}

func keyPress(code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code, Text: string(code)}
}

func TestHighlightMatchesUnicode(t *testing.T) {
	normal := lipgloss.NewStyle().Faint(true)
	match := lipgloss.NewStyle().Bold(true)

	tests := []struct {
		text, search, want string
	}{
		{"Ⱥfoo", "foo", normal.Render("Ⱥ") + match.Render("foo")},
		{"100K temp", "k", normal.Render("100") + match.Render("K") + normal.Render(" temp")},
		{"İstanbul info", "i", match.Render("İ") + normal.Render("stanbul ") + match.Render("i") + normal.Render("nfo")},
		{"kelvin", "K", match.Render("k") + normal.Render("elvin")},
		{"ȺaKaA", "a", normal.Render("Ⱥ") + match.Render("a") + normal.Render("K") + match.Render("a") + match.Render("A")},
		{"\xfffoo\xfe", "foo", normal.Render("\uFFFD") + match.Render("foo") + normal.Render("\uFFFD")},
		{"ȺKİ", "", normal.Render("ȺKİ")},
		{"ȺKİ", "zzz", normal.Render("ȺKİ")},
	}
	for _, tc := range tests {
		if got := highlightMatches(tc.text, tc.search, normal, match); got != tc.want {
			t.Errorf("highlightMatches(%q, %q) = %q, want %q", tc.text, tc.search, got, tc.want)
		}
	}

	w := newLogs(newTheme(), newKeyMap(), nil)
	w.setSize(80, 10)
	w.apply(sbx.LogBatch{Reset: true, Entries: []sbx.LogEntry{
		{Level: sbx.LevelInfo, Message: "Ⱥ hit K hit İ"},
		{Level: sbx.LevelInfo, Message: "\xff hit tail"},
	}})
	w.setFilter("hit")
	view := w.view()
	if !strings.Contains(view, w.theme.accentText.Render("hit")) || !strings.Contains(view, w.theme.accentText.Reverse(true).Render("hit")) {
		t.Fatalf("filtered view missing highlights: %q", view)
	}
}

func TestLogsViewTruncation(t *testing.T) {
	t.Run("unfiltered narrow ANSI-styled rows", func(t *testing.T) {
		w := newLogs(newTheme(), newKeyMap(), nil)
		w.setSize(10, 4)
		w.apply(sbx.LogBatch{Reset: true, Entries: []sbx.LogEntry{
			{Level: sbx.LevelInfo, Message: "\x1b[32mINFO[1] long styled message\x1b[0m"},
			{Level: sbx.LevelWarn, Message: "\x1b[33mWARN[2] focused long line\x1b[0m"},
		}})

		lines := strings.Split(w.view(), "\n")
		if len(lines) != 4 {
			t.Fatalf("line count = %d, want 4", len(lines))
		}
		for i, line := range lines {
			if got := lipgloss.Width(line); got != 10 {
				t.Errorf("line %d display width = %d, want 10 (line=%q)", i, got, line)
			}
		}

		// Row 1 is unfocused ANSI-styled row truncated to 10 columns.
		if got := ansi.Strip(lines[1]); got != "INFO[1] lo" {
			t.Errorf("unfocused row stripped = %q, want %q", got, "INFO[1] lo")
		}
		if !strings.Contains(lines[1], "\x1b[32m") || (!strings.Contains(lines[1], "\x1b[m") && !strings.Contains(lines[1], "\x1b[0m")) {
			t.Errorf("unfocused ANSI row missing style or reset: %q", lines[1])
		}

		// Row 2 is focused row (cursor follows latest entry).
		if got := lines[2]; got != w.theme.focusedRow.Render("WARN[2] fo") {
			t.Errorf("focused row = %q, want %q", got, w.theme.focusedRow.Render("WARN[2] fo"))
		}
	})

	t.Run("filtered narrow rows", func(t *testing.T) {
		w := newLogs(newTheme(), newKeyMap(), nil)
		w.setSize(10, 4)
		w.apply(sbx.LogBatch{Reset: true, Entries: []sbx.LogEntry{
			{Level: sbx.LevelInfo, Message: "\x1b[32mhit\x1b[0m first long line"},
			{Level: sbx.LevelWarn, Message: "ok \x1b[33mhit\x1b[0m"},
		}})
		w.setFilter("hit")

		lines := strings.Split(w.view(), "\n")
		if len(lines) != 4 {
			t.Fatalf("line count = %d, want 4", len(lines))
		}
		for i, line := range lines {
			if got := lipgloss.Width(line); got != 10 {
				t.Errorf("line %d display width = %d, want 10 (line=%q)", i, got, line)
			}
		}

		if got := ansi.Strip(lines[1]); got != "hit first " {
			t.Errorf("unfocused filtered row stripped = %q, want %q", got, "hit first ")
		}
		if !strings.Contains(lines[1], w.theme.accentText.Render("hit")) {
			t.Errorf("unfocused filtered row missing highlight: %q", lines[1])
		}

		// Short focused filtered row should be padded to full width with focusedRow style.
		wantFocused := w.theme.focusedRow.Render("ok ") +
			w.theme.accentText.Reverse(true).Render("hit") +
			w.theme.focusedRow.Render("    ")
		if got := lines[2]; got != wantFocused {
			t.Errorf("focused filtered row = %q, want %q", got, wantFocused)
		}
	})

	t.Run("zero width", func(t *testing.T) {
		for _, filter := range []string{"", "msg"} {
			w := newLogs(newTheme(), newKeyMap(), nil)
			w.setSize(0, 3)
			w.apply(sbx.LogBatch{Reset: true, Entries: []sbx.LogEntry{
				{Level: sbx.LevelInfo, Message: "\x1b[32mmsg one\x1b[0m"},
				{Level: sbx.LevelWarn, Message: "msg two"},
			}})
			w.setFilter(filter)

			lines := strings.Split(w.view(), "\n")
			if len(lines) != 3 {
				t.Fatalf("filter=%q line count = %d, want 3", filter, len(lines))
			}
			for i, line := range lines {
				if line != "" {
					t.Errorf("filter=%q line %d = %q, want empty string", filter, i, line)
				}
			}
		}
	})
}
