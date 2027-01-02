package ui

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/legibet/sbxctl/internal/config"
	"github.com/legibet/sbxctl/internal/sbx"
)

func asApp(t *testing.T, model tea.Model) app {
	t.Helper()
	a, ok := model.(app)
	if !ok {
		t.Fatalf("model is %T, want app", model)
	}
	return a
}

func TestConfirmationRunsOnlyOnYes(t *testing.T) {
	a := newApp(sbx.Endpoint{}, "", nil, nil)
	a.overlay = overlayNone
	a.width = 80
	ran := false
	action := func() tea.Msg {
		ran = true
		return actionMsg{notice: "done"}
	}

	model, _ := a.Update(confirmMsg{question: "Proceed?", action: action})
	a = asApp(t, model)
	if !strings.Contains(ansi.Strip(a.footer()), "Proceed? (y/n)") {
		t.Fatalf("confirmation footer = %q", a.footer())
	}
	model, command := a.Update(keyPress('y'))
	a = asApp(t, model)
	if a.confirm != nil || command == nil {
		t.Fatalf("confirmed state = %#v, command nil = %v", a.confirm, command == nil)
	}
	command()
	if !ran {
		t.Fatal("confirmation action did not run")
	}

	ran = false
	model, _ = a.Update(confirmMsg{question: "Proceed?", action: action})
	a = asApp(t, model)
	model, command = a.Update(keyPress('n'))
	a = asApp(t, model)
	if a.confirm != nil || command != nil || ran {
		t.Fatalf("cancelled confirmation = %#v, command nil = %v, ran = %v", a.confirm, command == nil, ran)
	}
}

func TestSessionEventsRouteToWorkspaces(t *testing.T) {
	a := newApp(sbx.Endpoint{}, "", nil, nil)
	a.applySessionEvent(&sbx.ConnectionsEvent{Batch: sbx.ConnectionBatch{Reset: true, Events: []sbx.ConnectionEvent{
		newConnectionEvent(sbx.Connection{ID: "connection"}),
	}}})
	a.applySessionEvent(&sbx.LogsEvent{Batch: sbx.LogBatch{Reset: true, Entries: []sbx.LogEntry{{Level: sbx.LevelDebug, Message: "debug"}}}})
	if len(a.connections.rows) != 1 || len(a.logs.buffer.Entries()) != 1 {
		t.Fatalf("routed rows = connections %d, logs %d", len(a.connections.rows), len(a.logs.buffer.Entries()))
	}

	unavailable := errors.New("unsupported")
	a.applySessionEvent(&sbx.UnavailableEvent{Stream: sbx.StreamConnections, Err: unavailable})
	if !errors.Is(a.connections.unavailable, unavailable) {
		t.Fatalf("unavailable = %v", a.connections.unavailable)
	}
	a.applySessionEvent(&sbx.ConnEvent{State: sbx.StateConnected, Info: sbx.ServerInfo{DefaultLogLevel: sbx.LevelDebug}})
	if a.connections.unavailable != nil || a.logs.level != sbx.LevelDebug {
		t.Fatalf("connected state = unavailable %v, log level %s", a.connections.unavailable, a.logs.level)
	}
}

func TestUnicodeModeReportRepaintsScreen(t *testing.T) {
	a := newApp(sbx.Endpoint{}, "", nil, nil)
	_, command := a.Update(tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeReset})
	if command == nil {
		t.Fatal("mode 2027 report returned no command")
	}
	if command() != tea.ClearScreen() {
		t.Fatalf("mode 2027 report command = %#v, want tea.ClearScreen", command())
	}
	if _, command := a.Update(tea.ModeReportMsg{Mode: ansi.ModeSynchronizedOutput, Value: ansi.ModeReset}); command != nil {
		t.Fatal("unrelated mode report produced a command")
	}
}

func TestAppViewDimensions(t *testing.T) {
	sizes := []struct{ width, height int }{{46, 14}, {80, 24}, {140, 40}}
	for _, size := range sizes {
		t.Run(strconv.Itoa(size.width), func(t *testing.T) {
			a := newApp(sbx.Endpoint{URL: "http://127.0.0.1:9090"}, "home", &config.File{Servers: map[string]config.Server{}}, nil)
			a.overlay = overlayNone
			a.info = sbx.ServerInfo{Version: sbx.Version{Version: "1.14.0", APIVersion: 4}, StartedAt: time.Now().Add(-time.Hour)}
			a.connState = sbx.StateConnected
			a.status = sbx.Status{TrafficAvailable: true, Uplink: 1000, Downlink: 2000, ConnectionsIn: 3}
			a.mode = "rule"
			a.width, a.height = size.width, size.height
			a.resizeWorkspaces()
			for active := range 3 {
				a.active = active
				assertViewDimensions(t, a.View().Content, size.width, size.height)
			}

			a.proxies.setGroups([]sbx.Group{{
				Tag: "proxy", Type: "selector", Selectable: true, Selected: "hk-01",
				Items: []sbx.Outbound{{Tag: "hk-01", Type: "shadowsocks", Delay: 142, TestedAt: time.Now().Add(-time.Minute)}},
			}})
			now := time.Now()
			a.connections.apply(sbx.ConnectionBatch{Reset: true, Events: []sbx.ConnectionEvent{
				newConnectionEvent(sbx.Connection{
					ID: "0123456789abcdef", Inbound: "mixed-in", InboundType: "mixed", Network: "tcp",
					Source: "127.0.0.1:12345", Destination: "1.1.1.1:443", Domain: "example.com",
					Rule: "domain_suffix", Outbound: "proxy", OutboundType: "selector",
					CreatedAt: now.Add(-time.Minute), Uplink: 1000, Downlink: 2000,
					UplinkTotal: 3000, DownlinkTotal: 4000, Chain: []string{"proxy", "hk-01"},
				}),
			}})
			a.logs.apply(sbx.LogBatch{Reset: true, Entries: []sbx.LogEntry{{Level: sbx.LevelInfo, Message: "\x1b[32mINFO[1]\x1b[0m ready"}}})
			for active := range 3 {
				a.active = active
				assertViewDimensions(t, a.View().Content, size.width, size.height)
			}
			a.active = 1
			overlays := []struct {
				kind   overlayKind
				want   string
				absent string
			}{
				{kind: overlayNone, want: "example.com", absent: "╭─ Connection"},
				{kind: overlayConnection, want: "╭─ Connection"},
				{kind: overlayHelp, want: "╭─ Help", absent: "example.com"},
				{kind: overlayServers, want: "╭─ Servers", absent: "example.com"},
			}
			for _, overlay := range overlays {
				a.overlay = overlay.kind
				view := a.View().Content
				assertViewDimensions(t, view, size.width, size.height)
				plain := ansi.Strip(view)
				if !strings.Contains(plain, overlay.want) {
					t.Errorf("overlay %d view missing %q", overlay.kind, overlay.want)
				}
				if overlay.absent != "" && strings.Contains(plain, overlay.absent) {
					t.Errorf("overlay %d view unexpectedly contains %q", overlay.kind, overlay.absent)
				}
			}
		})
	}
}

// The help overlay is the only complete list of keys, so its hint has to
// survive however narrow the footer gets.
func TestFooterDropsHintsButKeepsHelp(t *testing.T) {
	a := newApp(sbx.Endpoint{URL: "http://127.0.0.1:9090"}, "home", nil, nil)
	a.overlay = overlayNone
	a.width, a.height = 46, 14
	a.resizeWorkspaces()
	for active := range 3 {
		a.active = active
		if footer := ansi.Strip(a.footer()); !strings.Contains(footer, "? help") {
			t.Errorf("workspace %d footer = %q, want it to keep ? help", active, footer)
		}
	}
	a.width, a.active = 140, 1
	if footer := ansi.Strip(a.footer()); !strings.Contains(footer, "x close") {
		t.Errorf("wide footer = %q, want the workspace keys kept", footer)
	}
}

func TestAppViewMultilineInput(t *testing.T) {
	sizes := []struct{ width, height int }{{80, 14}, {46, 14}}
	for _, size := range sizes {
		t.Run(strconv.Itoa(size.width)+"x"+strconv.Itoa(size.height), func(t *testing.T) {
			a := newApp(sbx.Endpoint{URL: "http://127.0.0.1:9090"}, "home", &config.File{Servers: map[string]config.Server{}}, nil)
			a.overlay = overlayNone
			a.info = sbx.ServerInfo{Version: sbx.Version{Version: "1.14.0\r\nextra", APIVersion: 4}, StartedAt: time.Now().Add(-time.Hour)}
			a.connState = sbx.StateConnected
			a.status = sbx.Status{TrafficAvailable: true, Uplink: 1000, Downlink: 2000, ConnectionsIn: 1}
			a.mode = "rule\nmode"
			a.width, a.height = size.width, size.height
			a.resizeWorkspaces()

			a.proxies.setGroups([]sbx.Group{{
				Tag: "proxy\r\ngroup", Type: "selector\ntype", Selectable: true, Selected: "hk-01\rnext",
				Items: []sbx.Outbound{{Tag: "hk-01\rnext", Type: "shadowsocks\nline", Delay: 142, TestedAt: time.Now().Add(-time.Minute)}},
			}})
			now := time.Now()
			a.connections.apply(sbx.ConnectionBatch{Reset: true, Events: []sbx.ConnectionEvent{
				newConnectionEvent(sbx.Connection{
					ID: "0123456789abcdef", Inbound: "mixed\nin", InboundType: "mixed", Network: "tcp",
					Source: "127.0.0.1:12345\r", Destination: "1.1.1.1:443", Domain: "example.com\r\nsecond",
					Rule: "domain_suffix\nrule", Outbound: "proxy\rout", OutboundType: "selector",
					CreatedAt: now.Add(-time.Minute), Uplink: 1000, Downlink: 2000,
					UplinkTotal: 3000, DownlinkTotal: 4000, Chain: []string{"proxy", "hk-01"},
				}),
			}})
			a.logs.apply(sbx.LogBatch{Reset: true, Entries: []sbx.LogEntry{
				{Level: sbx.LevelInfo, Message: "\x1b[32mINFO[1]\x1b[0m line one\r\nline two\rline three"},
			}})

			for active := range 3 {
				a.active = active
				view := a.View().Content
				assertViewDimensions(t, view, size.width, size.height)
				if strings.Contains(view, "\r") {
					t.Errorf("workspace %d view contains raw CR: %q", active, view)
				}
				if !strings.Contains(ansi.Strip(view), "? help") {
					t.Errorf("workspace %d view missing ? help footer", active)
				}
			}

			// Narrow-mode proxy right pane (outbounds) with multiline tags.
			a.active = 0
			a.proxies.focus = 1
			view := a.View().Content
			assertViewDimensions(t, view, size.width, size.height)
			if strings.Contains(view, "\r") {
				t.Errorf("proxies right pane view contains raw CR: %q", view)
			}
			if !strings.Contains(ansi.Strip(view), "? help") {
				t.Errorf("proxies right pane view missing ? help footer")
			}

			// Confirmation prompt must stay visible over multiline log entries.
			a.active = 2
			model, _ := a.Update(confirmMsg{question: "Clear logs?", action: nil})
			a = asApp(t, model)
			view = a.View().Content
			assertViewDimensions(t, view, size.width, size.height)
			if strings.Contains(view, "\r") {
				t.Errorf("confirm view contains raw CR: %q", view)
			}
			if !strings.Contains(ansi.Strip(view), "Clear logs? (y/n)") {
				t.Errorf("confirm view missing Clear logs? (y/n) footer")
			}
			a.confirm = nil

			// Multiline connErr in topBar and multiline notice in footer.
			a.connState = sbx.StateFailed
			a.connErr = errors.New("dial failed\r\nconnection refused\rretry")
			a.notice = notice{text: "action failed\r\nsecond line\rthird", danger: true}
			view = a.View().Content
			assertViewDimensions(t, view, size.width, size.height)
			if strings.Contains(view, "\r") {
				t.Errorf("error/notice view contains raw CR: %q", view)
			}
			if !strings.Contains(ansi.Strip(view), "? help") {
				t.Errorf("error/notice view missing ? help footer")
			}
		})
	}
}

func TestFocusedFilterMessageRouting(t *testing.T) {
	a := newApp(sbx.Endpoint{}, "", nil, nil)
	a.overlay = overlayNone
	a.active = 2
	styles := a.filter.Styles()
	styles.Cursor.BlinkSpeed = time.Millisecond
	a.filter.SetStyles(styles)
	a.logs.apply(sbx.LogBatch{Reset: true, Entries: []sbx.LogEntry{
		{Level: sbx.LevelInfo, Message: "INFO[1] ready"},
		{Level: sbx.LevelInfo, Message: "INFO[2] idle"},
	}})
	a.logs.follow = true
	a.logs.cursor.index = 0

	model, blinkCmd := a.Update(keyPress('/'))
	a = asApp(t, model)
	if !a.filter.Focused() || blinkCmd == nil {
		t.Fatalf("after '/': focused=%v, blinkCmd=%v", a.filter.Focused(), blinkCmd != nil)
	}
	model, _ = a.withNotice("copied", false)
	a = asApp(t, model)

	// Cursor blink routes to textinput without clearing notice or rebuilding rows.
	model, nextCmd := a.Update(blinkCmd())
	a = asApp(t, model)
	if nextCmd == nil || a.notice.text != "copied" || a.logs.cursor.index != 0 {
		t.Fatalf("after blink: nextCmd=%v notice=%q cursor=%d", nextCmd != nil, a.notice.text, a.logs.cursor.index)
	}
	nextBlink := nextCmd()

	// Confirmation and overlays take precedence over a focused filter.
	a.confirm = &confirmMsg{question: "Clear?"}
	if model, cmd := a.Update(tea.PasteMsg{Content: "ignored"}); cmd != nil || asApp(t, model).filter.Value() != "" {
		t.Fatal("paste reached filter during confirmation")
	}
	if _, cmd := a.Update(nextBlink); cmd != nil {
		t.Fatal("blink reached filter during confirmation")
	}
	model, _ = a.Update(keyPress('n'))
	a = asApp(t, model)
	if a.confirm != nil || a.filter.Value() != "" {
		t.Fatalf("confirmation did not consume key: confirm=%v value=%q", a.confirm, a.filter.Value())
	}

	a.overlay = overlayHelp
	if model, cmd := a.Update(tea.PasteMsg{Content: "ignored"}); cmd != nil || asApp(t, model).filter.Value() != "" {
		t.Fatal("paste reached filter during overlay")
	}
	if _, cmd := a.Update(nextBlink); cmd != nil {
		t.Fatal("blink reached filter during overlay")
	}
	model, _ = a.Update(keyPress('q'))
	a = asApp(t, model)
	if a.overlay != overlayNone || a.filter.Value() != "" {
		t.Fatalf("overlay did not consume key: overlay=%v value=%q", a.overlay, a.filter.Value())
	}

	// Paste updates the filter and active workspace; keypress clears any notice.
	model, _ = a.Update(tea.PasteMsg{Content: "read"})
	a = asApp(t, model)
	if a.filter.Value() != "read" || a.filters[2] != "read" || a.logs.filter != "read" || len(a.logs.rows) != 1 {
		t.Fatalf("after paste: value=%q filter=%q rows=%d", a.filter.Value(), a.logs.filter, len(a.logs.rows))
	}
	model, _ = a.withNotice("notice", false)
	a = asApp(t, model)
	model, _ = a.Update(keyPress('y'))
	a = asApp(t, model)
	if a.notice.text != "" || a.filter.Value() != "ready" || a.logs.filter != "ready" {
		t.Fatalf("after keypress: notice=%q value=%q logs.filter=%q", a.notice.text, a.filter.Value(), a.logs.filter)
	}

	// Unfocused filter drops paste and blink messages.
	model, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	a = asApp(t, model)
	model, blinkCmd = a.Update(keyPress('/'))
	a = asApp(t, model)
	model, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	a = asApp(t, model)
	model, cmd := a.Update(tea.PasteMsg{Content: "ignored"})
	a = asApp(t, model)
	if cmd != nil || a.filter.Value() != "" || a.filters[2] != "" {
		t.Fatalf("unfocused paste mutated state: cmd=%v value=%q", cmd != nil, a.filter.Value())
	}
	if _, cmd := a.Update(blinkCmd()); cmd != nil {
		t.Fatal("unfocused blink produced a command")
	}
}

func TestTickForwardsToAllWorkspaces(t *testing.T) {
	t0 := time.Date(2026, time.September, 4, 12, 0, 0, 0, time.UTC)
	a := newApp(sbx.Endpoint{}, "", nil, nil)
	a.overlay = overlayNone
	a.width, a.height = 120, 30
	a.resizeWorkspaces()
	a.proxies.tick(t0)
	a.connections.tick(t0)
	a.active = 2

	t1 := t0.Add(15 * time.Second)
	model, cmd := a.Update(tickMsg(t1))
	a = asApp(t, model)
	if cmd == nil {
		t.Fatal("tickMsg returned nil command")
	}
	if !a.proxies.now.Equal(t1) {
		t.Fatalf("proxies.now = %v, want %v", a.proxies.now, t1)
	}
	if !a.connections.now.Equal(t1) {
		t.Fatalf("connections.now = %v, want %v", a.connections.now, t1)
	}
}

func TestProxiesURLTestAcrossTabSwitches(t *testing.T) {
	t0 := time.Date(2026, time.September, 4, 12, 0, 0, 0, time.UTC)
	a := newApp(sbx.Endpoint{}, "", nil, nil)
	a.overlay = overlayNone
	a.width, a.height = 120, 30
	a.resizeWorkspaces()
	a.proxies.setClient(&sbx.Client{})
	a.proxies.tick(t0)
	a.proxies.setGroups([]sbx.Group{{
		Tag: "proxy", Type: "selector", Selectable: true, Selected: "hk-01",
		Items: []sbx.Outbound{
			{Tag: "hk-01", Type: "shadowsocks", Delay: 80, TestedAt: t0.Add(-time.Minute)},
		},
	}})

	// Spend more than 10 seconds on Logs, then return to Proxies and start a test.
	model, _ := a.Update(keyPress('3'))
	a = asApp(t, model)
	t1 := t0.Add(15 * time.Second)
	model, _ = a.Update(tickMsg(t1))
	a = asApp(t, model)

	model, _ = a.Update(keyPress('1'))
	a = asApp(t, model)
	model, cmd := a.Update(keyPress('T'))
	a = asApp(t, model)
	if cmd == nil {
		t.Fatal("triggering group URL test returned nil command")
	}

	// Next 1-second tick must keep the test pending within its 10s window.
	model, _ = a.Update(tickMsg(t1.Add(time.Second)))
	a = asApp(t, model)
	if !a.proxies.tests.Pending("hk-01") {
		t.Fatal("hk-01 test expired on the next tick after returning from another tab")
	}
	if view := ansi.Strip(a.proxies.view()); !strings.Contains(view, "testing") {
		t.Fatalf("proxies view missing testing indicator:\n%s", view)
	}

	// Switching away must still expire the pending test on schedule (at t1 + 10s).
	model, _ = a.Update(keyPress('3'))
	a = asApp(t, model)
	model, _ = a.Update(tickMsg(t1.Add(9 * time.Second)))
	a = asApp(t, model)
	if !a.proxies.tests.Pending("hk-01") {
		t.Fatal("hk-01 test expired before 10s deadline while on another tab")
	}
	model, _ = a.Update(tickMsg(t1.Add(10 * time.Second)))
	a = asApp(t, model)
	if a.proxies.tests.Pending("hk-01") {
		t.Fatal("hk-01 test remained pending after 10s deadline while on another tab")
	}
}

func TestConnectionsAgesAfterReturningFromAnotherTab(t *testing.T) {
	t0 := time.Date(2026, time.September, 4, 12, 0, 0, 0, time.UTC)
	a := newApp(sbx.Endpoint{}, "", nil, nil)
	a.overlay = overlayNone
	a.width, a.height = 120, 30
	a.resizeWorkspaces()
	a.connections.tick(t0)
	a.active = 0

	// Advance time while on Proxies and record a connection created 5s before now.
	t1 := t0.Add(20 * time.Second)
	model, _ := a.Update(tickMsg(t1))
	a = asApp(t, model)
	a.connections.apply(sbx.ConnectionBatch{Reset: true, Events: []sbx.ConnectionEvent{
		newConnectionEvent(sbx.Connection{
			ID: "conn-1", Inbound: "mixed-in", Network: "tcp",
			Source: "127.0.0.1:12345", Destination: "1.1.1.1:443", Domain: "example.com",
			Rule: "default", Outbound: "proxy", CreatedAt: t1.Add(-5 * time.Second),
		}),
	}})

	// Switch to Connections without sending another tick; both views should show 5s.
	model, _ = a.Update(keyPress('2'))
	a = asApp(t, model)
	tableView := ansi.Strip(a.connections.view())
	if !strings.Contains(tableView, "5s") {
		t.Fatalf("connections table view missing positive 5s age before next tick:\n%s", tableView)
	}
	detailView := ansi.Strip(a.connections.detailView(80, 30))
	if !strings.Contains(detailView, "duration        5s") {
		t.Fatalf("connections detailView missing positive 5s duration before next tick:\n%s", detailView)
	}
}

func assertViewDimensions(t *testing.T, view string, width, height int) {
	t.Helper()
	lines := strings.Split(view, "\n")
	if len(lines) != height {
		t.Fatalf("lines = %d, want %d", len(lines), height)
	}
	for i, line := range lines {
		if got := lipgloss.Width(line); got != width {
			t.Fatalf("line %d width = %d, want %d", i, got, width)
		}
	}
}
