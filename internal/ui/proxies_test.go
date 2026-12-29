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
