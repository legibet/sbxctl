package ui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/legibet/sbxctl/internal/sbx"
)

// Group tags are short and the outbounds they select are long, so the group
// column must not claim half the pane by default.
func TestGroupRowKeepsSelectedOutbound(t *testing.T) {
	w := newProxies(newTheme(), newKeyMap(), nil)
	w.setSize(46, 10)
	w.setGroups([]sbx.Group{{Tag: "auto", Type: "urltest", Selected: "hk-01-premium-tokyo"}})
	if view := ansi.Strip(w.view()); !strings.Contains(view, "hk-01-premium-tokyo") {
		t.Fatalf("group row truncated the selected outbound:\n%s", view)
	}
}

func TestProxiesSortingAndFiltering(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	w := newProxies(newTheme(), newKeyMap(), nil)
	w.setSize(120, 20)
	w.setGroups([]sbx.Group{
		{Tag: "select", Type: "selector", Items: []sbx.Outbound{
			{Tag: "zeta", Type: "vmess", Delay: 80, TestedAt: now},
			{Tag: "alpha", Type: "direct"},
			{Tag: "beta", Type: "trojan", Delay: 20, TestedAt: now},
		}},
		{Tag: "fallback", Type: "urltest"},
	})

	w.sort = sortName
	items := w.rightItems()
	if got := []string{items[0].Tag, items[1].Tag, items[2].Tag}; !slices.Equal(got, []string{"alpha", "beta", "zeta"}) {
		t.Fatalf("name order = %v", got)
	}
	w.sort = sortDelay
	items = w.rightItems()
	if got := []string{items[0].Tag, items[1].Tag, items[2].Tag}; !slices.Equal(got, []string{"beta", "zeta", "alpha"}) {
		t.Fatalf("delay order = %v", got)
	}
	w.reverse = true
	items = w.rightItems()
	if got := []string{items[0].Tag, items[1].Tag, items[2].Tag}; !slices.Equal(got, []string{"zeta", "beta", "alpha"}) {
		t.Fatalf("reverse delay order = %v", got)
	}

	w.focus = 1
	w.setFilter("tro")
	items = w.rightItems()
	if len(items) != 1 || items[0].Tag != "beta" {
		t.Fatalf("right filter = %#v", items)
	}
	w.focus = 0
	w.setFilter("fall")
	rows := w.leftRows()
	if len(rows) != 1 || rows[0] != 1 {
		t.Fatalf("left filter rows = %v", rows)
	}
}

func TestProxiesSortStabilityAndReverse(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	w := newProxies(newTheme(), newKeyMap(), nil)
	w.setSize(120, 20)
	w.setGroups([]sbx.Group{
		{Tag: "select", Type: "selector", Items: []sbx.Outbound{
			{Tag: "beta", Type: "vmess", Delay: 40, TestedAt: now},
			{Tag: "Untested-Z", Type: "direct"},
			{Tag: "alpha-2", Type: "trojan", Delay: 40, TestedAt: now},
			{Tag: "Alpha-1", Type: "trojan", Delay: 20, TestedAt: now},
			{Tag: "Untested-A", Type: "direct"},
			{Tag: "alpha-1", Type: "vmess", Delay: 60, TestedAt: now},
		}},
	})

	tags := func(items []sbx.Outbound) []string {
		out := make([]string, len(items))
		for i, item := range items {
			out[i] = item.Tag
		}
		return out
	}

	w.sort = sortUpstream
	w.reverse = true
	if got := tags(w.rightItems()); !slices.Equal(got, []string{"alpha-1", "Untested-A", "Alpha-1", "alpha-2", "Untested-Z", "beta"}) {
		t.Fatalf("reverse upstream order = %v", got)
	}

	w.sort = sortName
	w.reverse = false
	if got := tags(w.rightItems()); !slices.Equal(got, []string{"Alpha-1", "alpha-1", "alpha-2", "beta", "Untested-A", "Untested-Z"}) {
		t.Fatalf("name order = %v", got)
	}

	w.reverse = true
	if got := tags(w.rightItems()); !slices.Equal(got, []string{"Untested-Z", "Untested-A", "beta", "alpha-2", "Alpha-1", "alpha-1"}) {
		t.Fatalf("reverse name order = %v", got)
	}

	w.sort = sortDelay
	w.reverse = false
	if got := tags(w.rightItems()); !slices.Equal(got, []string{"Alpha-1", "beta", "alpha-2", "alpha-1", "Untested-Z", "Untested-A"}) {
		t.Fatalf("delay order = %v", got)
	}

	w.reverse = true
	if got := tags(w.rightItems()); !slices.Equal(got, []string{"alpha-1", "beta", "alpha-2", "Alpha-1", "Untested-Z", "Untested-A"}) {
		t.Fatalf("reverse delay order = %v", got)
	}
}

func TestProxiesURLTestTracking(t *testing.T) {
	t0 := time.Unix(1_700_000_100, 600_000_000)
	w := newProxies(newTheme(), newKeyMap(), &sbx.Client{})
	w.setSize(120, 20)
	w.tick(t0)
	w.setGroups([]sbx.Group{
		{Tag: "group-a", Type: "selector", Items: []sbx.Outbound{
			{Tag: "same-sec", Type: "vmess", Delay: 80, TestedAt: time.Unix(1_700_000_099, 0)},
			{Tag: "lagging", Type: "trojan", Delay: 60, TestedAt: time.Unix(1_700_000_040, 0)},
			{Tag: "vanished", Type: "ss", Delay: 50, TestedAt: time.Unix(1_700_000_090, 0)},
			{Tag: "silent", Type: "direct"},
		}},
		{Tag: "group-b", Type: "urltest", Items: []sbx.Outbound{
			{Tag: "later", Type: "vmess"},
		}},
	})

	// Trigger test for group-a at t0 (with nanosecond precision).
	if cmd := w.testCurrentGroup(); cmd == nil {
		t.Fatal("testCurrentGroup() returned nil cmd")
	}
	if view := ansi.Strip(w.view()); !strings.Contains(view, "testing") {
		t.Fatalf("expected testing indicator after triggering group test:\n%s", view)
	}

	// Overlapping trigger for group-b 4 seconds later.
	w.tick(t0.Add(4 * time.Second))
	w.left.index = 1
	if cmd := w.testCurrentGroup(); cmd == nil {
		t.Fatal("testCurrentGroup() for group-b returned nil cmd")
	}
	w.left.index = 0

	// Snapshot arrives with:
	// - same-sec: whole-second TestedAt equal to floor(t0) (< nanosecond t0, > baseline 099)
	// - lagging: server clock 59s behind client, but newer than baseline 040
	// - vanished: prior TestedAt cleared to zero (failed test)
	// - silent and later: still no server update
	w.setGroups([]sbx.Group{
		{Tag: "group-a", Type: "selector", Items: []sbx.Outbound{
			{Tag: "same-sec", Type: "vmess", Delay: 25, TestedAt: time.Unix(1_700_000_100, 0)},
			{Tag: "lagging", Type: "trojan", Delay: 35, TestedAt: time.Unix(1_700_000_041, 0)},
			{Tag: "vanished", Type: "ss"},
			{Tag: "silent", Type: "direct"},
		}},
		{Tag: "group-b", Type: "urltest", Items: []sbx.Outbound{
			{Tag: "later", Type: "vmess"},
		}},
	})

	for _, tag := range []string{"same-sec", "lagging", "vanished"} {
		if w.tests.Pending(tag) {
			t.Fatalf("Pending(%q) = true after resolving snapshot", tag)
		}
	}
	if !w.tests.Pending("silent") || !w.tests.Pending("later") {
		t.Fatalf("expected silent and later to stay pending: silent=%v later=%v", w.tests.Pending("silent"), w.tests.Pending("later"))
	}
	view := ansi.Strip(w.view())
	if !strings.Contains(view, "25ms") || !strings.Contains(view, "35ms") {
		t.Fatalf("expected updated delays in view:\n%s", view)
	}

	// At t0+10s, "silent" expires while overlapping "later" still has 4s left.
	w.tick(t0.Add(10 * time.Second))
	if w.tests.Pending("silent") {
		t.Fatal("Pending(\"silent\") = true after 10s expiry")
	}
	if !w.tests.Pending("later") {
		t.Fatal("Pending(\"later\") = false before its own 10s expiry")
	}

	// At t0+14s, "later" expires as well.
	w.tick(t0.Add(14 * time.Second))
	if w.tests.Pending("later") {
		t.Fatal("Pending(\"later\") = true after its 10s expiry")
	}

	// Single-outbound testFocused followed by reset clears pending state.
	w.focus = 1
	w.right.index = 0
	if cmd := w.testFocused(); cmd == nil {
		t.Fatal("testFocused() returned nil cmd")
	}
	if !w.tests.Pending("same-sec") {
		t.Fatal("Pending(\"same-sec\") = false after testFocused()")
	}
	w.reset()
	if w.tests.Pending("same-sec") {
		t.Fatal("Pending(\"same-sec\") = true after reset()")
	}
}
