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

func TestLogsMultilineMessages(t *testing.T) {
	w := newLogs(newTheme(), newKeyMap(), nil)
	w.setSize(60, 8)
	w.apply(sbx.LogBatch{Reset: true, Entries: []sbx.LogEntry{
		{Level: sbx.LevelInfo, Message: "\x1b[32mINFO[1]\x1b[0m alpha\r\nbeta"},
		{Level: sbx.LevelWarn, Message: "WARN[2] gamma\ndelta"},
		{Level: sbx.LevelError, Message: "ERROR[3] epsilon\rzeta"},
	}})

	// Unfiltered view: exact dimensions, no raw CR, flattened single-line messages.
	unfiltered := w.view()
	assertViewDimensions(t, unfiltered, 60, 8)
	if strings.Contains(unfiltered, "\r") {
		t.Fatalf("unfiltered logs view contains raw CR: %q", unfiltered)
	}
	plain := ansi.Strip(unfiltered)
	for _, want := range []string{"INFO[1] alpha beta", "WARN[2] gamma delta", "ERROR[3] epsilon zeta"} {
		if !strings.Contains(plain, want) {
			t.Errorf("unfiltered logs view missing %q in:\n%s", want, plain)
		}
	}

	// Filtered view: exact dimensions, no raw CR, flattened and highlighted matches.
	w.setFilter("beta")
	filtered := w.view()
	assertViewDimensions(t, filtered, 60, 8)
	if strings.Contains(filtered, "\r") {
		t.Fatalf("filtered logs view contains raw CR: %q", filtered)
	}
	if !strings.Contains(filtered, w.theme.accentText.Reverse(true).Render("beta")) {
		t.Errorf("filtered logs view missing highlighted match: %q", filtered)
	}
	if !strings.Contains(ansi.Strip(filtered), "INFO[1] alpha beta") {
		t.Errorf("filtered logs view missing flattened line: %q", ansi.Strip(filtered))
	}
}
