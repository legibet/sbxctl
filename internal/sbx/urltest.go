package sbx

import (
	"fmt"
	"time"
)

type TestState int

const (
	TestPending TestState = iota
	TestOK
	TestFailed
	TestTimeout
)

func (s TestState) MarshalText() ([]byte, error) {
	switch s {
	case TestPending:
		return []byte("pending"), nil
	case TestOK:
		return []byte("ok"), nil
	case TestFailed:
		return []byte("failed"), nil
	case TestTimeout:
		return []byte("timeout"), nil
	default:
		return nil, fmt.Errorf("invalid test state %d", s)
	}
}

type TestResult struct {
	Tag   string    `json:"tag"`
	State TestState `json:"state"`
	Delay int       `json:"delay,omitempty"`
}

type trackedTest struct {
	result   TestResult
	baseline time.Time
	deadline time.Time
}

type TestTracker struct {
	entries []trackedTest
	byTag   map[string]int
}

func NewTestTracker(tags []string, before map[string]Outbound, startedAt time.Time, timeout time.Duration) *TestTracker {
	tracker := &TestTracker{
		entries: make([]trackedTest, 0, len(tags)),
		byTag:   make(map[string]int, len(tags)),
	}
	for _, tag := range tags {
		tracker.Track(tag, before[tag].TestedAt, startedAt, timeout)
	}
	return tracker
}

func (t *TestTracker) Track(tag string, baseline, startedAt time.Time, timeout time.Duration) {
	entry := trackedTest{
		result:   TestResult{Tag: tag, State: TestPending},
		baseline: baseline,
		deadline: startedAt.Add(timeout),
	}
	if index, ok := t.byTag[tag]; ok {
		t.entries[index] = entry
		return
	}
	if t.byTag == nil {
		t.byTag = make(map[string]int)
	}
	t.byTag[tag] = len(t.entries)
	t.entries = append(t.entries, entry)
}

func (t *TestTracker) Observe(items []Outbound, now time.Time) {
	if t.Done() {
		return
	}
	byTag := make(map[string]Outbound, len(items))
	for _, item := range items {
		byTag[item.Tag] = item
	}
	for index := range t.entries {
		entry := &t.entries[index]
		if entry.result.State != TestPending {
			continue
		}
		if item, ok := byTag[entry.result.Tag]; ok {
			if !item.TestedAt.IsZero() && (entry.baseline.IsZero() || item.TestedAt.After(entry.baseline)) {
				entry.result.State = TestOK
				entry.result.Delay = item.Delay
				continue
			}
			if !entry.baseline.IsZero() && item.TestedAt.IsZero() {
				entry.result.State = TestFailed
				continue
			}
		}
		if !now.Before(entry.deadline) {
			entry.result.State = TestTimeout
		}
	}
}

func (t *TestTracker) Expire(now time.Time) {
	for index := range t.entries {
		entry := &t.entries[index]
		if entry.result.State == TestPending && !now.Before(entry.deadline) {
			entry.result.State = TestTimeout
		}
	}
}

func (t *TestTracker) Pending(tag string) bool {
	index, ok := t.byTag[tag]
	return ok && t.entries[index].result.State == TestPending
}

func (t *TestTracker) Reset() {
	t.entries = nil
	t.byTag = nil
}

func (t *TestTracker) Done() bool {
	for _, entry := range t.entries {
		if entry.result.State == TestPending {
			return false
		}
	}
	return true
}

func (t *TestTracker) Results() []TestResult {
	results := make([]TestResult, len(t.entries))
	for index, entry := range t.entries {
		results[index] = entry.result
	}
	return results
}
