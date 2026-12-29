package sbx

import (
	"slices"
	"testing"
	"time"
)

func TestTestTracker(t *testing.T) {
	startedAt := time.Unix(100, 500_000_000)
	tracker := NewTestTracker(
		[]string{"same-second", "lagging", "untested", "failed", "timeout"},
		map[string]Outbound{
			"same-second": {Tag: "same-second", TestedAt: time.Unix(99, 0)},
			"lagging":     {Tag: "lagging", TestedAt: time.Unix(40, 0)},
			"failed":      {Tag: "failed", TestedAt: time.Unix(90, 0)},
		},
		startedAt,
		10*time.Second,
	)

	// Unchanged baselines keep entries pending.
	tracker.Observe([]Outbound{
		{Tag: "same-second", TestedAt: time.Unix(99, 0), Delay: 10},
		{Tag: "lagging", TestedAt: time.Unix(40, 0), Delay: 20},
		{Tag: "untested"},
		{Tag: "failed", TestedAt: time.Unix(90, 0), Delay: 30},
		{Tag: "timeout"},
	}, startedAt.Add(200*time.Millisecond))
	for _, tag := range []string{"same-second", "lagging", "untested", "failed", "timeout"} {
		if !tracker.Pending(tag) {
			t.Fatalf("Pending(%q) = false before updates", tag)
		}
	}

	// Same-second server timestamp (earlier than nanosecond startedAt), lagging
	// server clock, untested-to-tested transition, and vanished entry all resolve
	// immediately without waiting for timeout.
	tracker.Observe([]Outbound{
		{Tag: "same-second", TestedAt: time.Unix(100, 0), Delay: 42},
		{Tag: "lagging", TestedAt: time.Unix(41, 0), Delay: 55},
		{Tag: "untested", TestedAt: time.Unix(100, 0), Delay: 18},
		{Tag: "failed"},
		{Tag: "timeout"},
	}, startedAt.Add(300*time.Millisecond))
	if tracker.Done() {
		t.Fatal("Done() before timeout = true")
	}
	if !tracker.Pending("timeout") {
		t.Fatal("Pending(\"timeout\") = false before deadline")
	}

	tracker.Observe(nil, startedAt.Add(10*time.Second))
	want := []TestResult{
		{Tag: "same-second", State: TestOK, Delay: 42},
		{Tag: "lagging", State: TestOK, Delay: 55},
		{Tag: "untested", State: TestOK, Delay: 18},
		{Tag: "failed", State: TestFailed},
		{Tag: "timeout", State: TestTimeout},
	}
	if got := tracker.Results(); !slices.Equal(got, want) {
		t.Fatalf("Results() = %#v, want %#v", got, want)
	}
	if !tracker.Done() {
		t.Fatal("Done() after timeout = false")
	}
}

func TestTestTrackerIncrementalAndOverlapping(t *testing.T) {
	var tracker TestTracker
	t0 := time.Unix(100, 750_000_000)

	tracker.Track("a", time.Unix(90, 0), t0, 10*time.Second)
	tracker.Track("b", time.Time{}, t0.Add(4*time.Second), 10*time.Second)

	// At t0+10s, "a" expires while "b" still has 4s remaining.
	tracker.Expire(t0.Add(10 * time.Second))
	if tracker.Pending("a") {
		t.Fatal("Pending(\"a\") = true after its deadline")
	}
	if !tracker.Pending("b") {
		t.Fatal("Pending(\"b\") = false before its deadline")
	}

	// Re-tracking "a" refreshes its baseline and deadline.
	tracker.Track("a", time.Unix(90, 0), t0.Add(10*time.Second), 10*time.Second)
	if !tracker.Pending("a") {
		t.Fatal("Pending(\"a\") = false after re-tracking")
	}

	// "b" completes with a lagging server timestamp; "a" remains pending.
	tracker.Observe([]Outbound{
		{Tag: "b", TestedAt: time.Unix(50, 0), Delay: 33},
	}, t0.Add(11*time.Second))
	if tracker.Pending("b") {
		t.Fatal("Pending(\"b\") = true after lagging update")
	}
	if !tracker.Pending("a") {
		t.Fatal("Pending(\"a\") = false before its refreshed deadline")
	}

	tracker.Reset()
	if tracker.Pending("a") || !tracker.Done() || len(tracker.Results()) != 0 {
		t.Fatalf("Reset() left state: pendingA=%v done=%v results=%#v", tracker.Pending("a"), tracker.Done(), tracker.Results())
	}
}
