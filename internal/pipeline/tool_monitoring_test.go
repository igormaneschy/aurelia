package pipeline

import (
	"fmt"
	"strings"
	"testing"
)

// ── detectConsecutiveRepeat tests ──────────────────────────────────────

func TestDetectConsecutiveRepeat(t *testing.T) {
	tests := []struct {
		name      string
		calls     []toolCallSnapshot
		threshold int
		want      bool
	}{
		{
			name:      "empty calls",
			calls:     []toolCallSnapshot{},
			threshold: 3,
			want:      false,
		},
		{
			name:      "fewer than threshold",
			calls:     []toolCallSnapshot{{name: "read", inputFp: "a"}, {name: "read", inputFp: "a"}},
			threshold: 3,
			want:      false,
		},
		{
			name: "exactly threshold consecutive",
			calls: []toolCallSnapshot{
				{name: "read", inputFp: "a"},
				{name: "read", inputFp: "a"},
				{name: "read", inputFp: "a"},
			},
			threshold: 3,
			want:      true,
		},
		{
			name: "more than threshold consecutive",
			calls: []toolCallSnapshot{
				{name: "read", inputFp: "a"},
				{name: "read", inputFp: "a"},
				{name: "read", inputFp: "a"},
				{name: "read", inputFp: "a"},
			},
			threshold: 3,
			want:      true,
		},
		{
			name: "non-consecutive — interrupted by different input",
			calls: []toolCallSnapshot{
				{name: "read", inputFp: "a"},
				{name: "read", inputFp: "b"},
				{name: "read", inputFp: "a"},
				{name: "read", inputFp: "a"},
			},
			threshold: 3,
			want:      false,
		},
		{
			name: "prefix of calls matches, newer ones differ",
			calls: []toolCallSnapshot{
				{name: "read", inputFp: "a"},
				{name: "read", inputFp: "a"},
				{name: "read", inputFp: "a"},
				{name: "write", inputFp: "x"},
			},
			threshold: 3,
			want:      false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := detectConsecutiveRepeat(tt.calls, tt.threshold)
			if got != tt.want {
				t.Errorf("detectConsecutiveRepeat() = %v, want %v", got, tt.want)
			}
		})
	}
}

// ── detectPingPong tests ───────────────────────────────────────────────

func TestDetectPingPong(t *testing.T) {
	readA := toolCallSnapshot{name: "read", inputFp: "fp_a"}
	readB := toolCallSnapshot{name: "read", inputFp: "fp_b"}
	writeC := toolCallSnapshot{name: "write", inputFp: "fp_c"}

	tests := []struct {
		name   string
		calls  []toolCallSnapshot
		length int
		want   bool
	}{
		{
			name:   "too few calls",
			calls:  []toolCallSnapshot{readA, readB, readA},
			length: 4,
			want:   false,
		},
		{
			name:   "A-B-A-B pattern with same tool but different inputs",
			calls:  []toolCallSnapshot{readA, readB, readA, readB},
			length: 4,
			want:   true,
		},
		{
			name:   "A-B-A-B with different tools",
			calls:  []toolCallSnapshot{readA, writeC, readA, writeC},
			length: 4,
			want:   true,
		},
		{
			name:   "not alternating — same tool repeats",
			calls:  []toolCallSnapshot{readA, readA, readB, readB},
			length: 4,
			want:   false,
		},
		{
			name:   "three tools in tail — not A-B-A-B",
			calls:  []toolCallSnapshot{readA, readB, writeC, readA},
			length: 4,
			want:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := detectPingPong(tt.calls, tt.length)
			if got != tt.want {
				t.Errorf("detectPingPong() = %v, want %v", got, tt.want)
			}
		})
	}
}

// ── detectToolSpiral tests ─────────────────────────────────────────────

func TestDetectToolSpiral(t *testing.T) {
	tests := []struct {
		name     string
		calls    []toolCallSnapshot
		toolName string
		minLen   int
		want     bool
	}{
		{
			name:     "not enough calls",
			calls:    []toolCallSnapshot{{name: "read"}, {name: "read"}, {name: "read"}},
			toolName: "read",
			minLen:   4,
			want:     false,
		},
		{
			name:     "exact match, exact count — exactly minLen same tools",
			calls:    []toolCallSnapshot{{name: "read"}, {name: "read"}, {name: "read"}, {name: "read"}},
			toolName: "read",
			minLen:   4,
			want:     true,
		},
		{
			name: "interleaved with other tool — not pure spiral",
			calls: []toolCallSnapshot{
				{name: "read"}, {name: "read"}, {name: "read"},
				{name: "write"}, {name: "read"}, {name: "read"},
			},
			toolName: "read",
			minLen:   4,
			want:     false,
		},
		{
			name: "case-insensitive: Read matches read",
			calls: []toolCallSnapshot{
				{name: "Read"}, {name: "read"}, {name: "Read"}, {name: "read"},
			},
			toolName: "read",
			minLen:   4,
			want:     true,
		},
		{
			name: "prefix match: ReadFile matches read",
			calls: []toolCallSnapshot{
				{name: "ReadFile"}, {name: "ReadFile"},
				{name: "ReadFile"}, {name: "ReadFile"},
				{name: "ReadFile"}, {name: "ReadFile"},
				{name: "ReadFile"}, {name: "ReadFile"},
			},
			toolName: "read",
			minLen:   8,
			want:     true,
		},
		{
			name: "prefix match partial failure: mixed in middle",
			calls: []toolCallSnapshot{
				{name: "ReadFile"}, {name: "ReadFile"}, {name: "ReadFile"},
				{name: "ReadFile"}, {name: "Write"}, {name: "ReadFile"},
				{name: "ReadFile"}, {name: "ReadFile"},
			},
			toolName: "read",
			minLen:   8,
			want:     false,
		},
		{
			name: "different case toolName — REad matches read",
			calls: []toolCallSnapshot{
				{name: "REad"}, {name: "read"}, {name: "Read"}, {name: "reAD"},
			},
			toolName: "read",
			minLen:   4,
			want:     true,
		},
		{
			name: "longer tail than minLen — only last minLen checked",
			calls: []toolCallSnapshot{
				{name: "write"}, {name: "read"}, {name: "read"},
				{name: "read"}, {name: "read"}, {name: "read"},
				{name: "read"}, {name: "read"}, {name: "read"},
			},
			toolName: "read",
			minLen:   8,
			want:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := detectToolSpiral(tt.calls, tt.toolName, tt.minLen)
			if got != tt.want {
				t.Errorf("detectToolSpiral() = %v, want %v", got, tt.want)
			}
		})
	}
}

// ── loopDetector.ResetForNewTurn test ──────────────────────────────────

func TestLoopDetector_ResetForNewTurn(t *testing.T) {
	d := newLoopDetector(1, 0, nil, func(s string) {})

	// Simulate that a loop was detected and the ring buffer has history.
	d.warned = true
	d.record("read", map[string]any{"path": "/a"})
	d.record("read", map[string]any{"path": "/a"})
	d.record("read", map[string]any{"path": "/a"})

	d.ResetForNewTurn()

	if d.warned {
		t.Error("ResetForNewTurn() did not reset warned flag")
	}
	if d.count != 0 {
		t.Errorf("ResetForNewTurn() did not reset count: got %d, want 0", d.count)
	}
	if d.next != 0 {
		t.Errorf("ResetForNewTurn() did not reset ring write position: got %d, want 0", d.next)
	}
	// Verify ring buffer is fresh (all zero-value snapshots).
	for i, snap := range d.ring {
		if snap.name != "" || snap.inputFp != "" {
			t.Errorf("ResetForNewTurn() did not clear ring buffer at index %d: %+v", i, snap)
		}
	}
}

func TestLoopDetector_ResetForNewTurn_Nil(t *testing.T) {
	var d *loopDetector
	// Should not panic
	d.ResetForNewTurn()
}

// TestToolCallTracker_SnapshotKeepsCount guards LT1: /status keeps the live
// tool count after 60 calls, read through the active-run snapshot.
func TestToolCallTracker_SnapshotKeepsCount(t *testing.T) {
	svc := &Service{}
	tracker := &toolCallTracker{}
	svc.SetActiveToolState(1, 0, 7, tracker, nil)
	for i := 0; i < 60; i++ {
		tracker.increment()
	}
	if snap := svc.GetActiveToolSnapshot(1, 0, 7); snap.ToolCount != 60 {
		t.Fatalf("snapshot ToolCount = %d, want 60", snap.ToolCount)
	}
}

func TestToolCallTracker_NilTracker(t *testing.T) {
	var tracker *toolCallTracker
	// Should not panic
	tracker.increment()
	if tracker.countLocked() != 0 {
		t.Error("nil tracker countLocked() should return 0")
	}
}

// ── GAP 2: Contextual steer tests ───────────────────────────────────

func TestLoopDetector_RecordReturnsPatternType(t *testing.T) {
	d := newLoopDetector(1, 0, nil, func(s string) {})

	// Fill ring buffer with repeated tool calls to trigger consecutive_repeat.
	for i := 0; i < loopRepeatThreshold+1; i++ {
		isLoop, pattern := d.record("read", map[string]any{"path": "/x"})
		if i == loopRepeatThreshold {
			if !isLoop {
				t.Error("expected loop detection after repeated calls")
			}
			if pattern != "consecutive_repeat" {
				t.Errorf("expected pattern 'consecutive_repeat', got %q", pattern)
			}
		}
	}
}

func TestRecentDistinctTools(t *testing.T) {
	d := newLoopDetector(1, 0, nil, nil)

	// Fill ring buffer with alternating tools.
	for i := 0; i < 12; i++ {
		if i%2 == 0 {
			d.record("Read", map[string]any{"path": "/a"})
		} else {
			d.record("Grep", map[string]any{"pattern": "x"})
		}
	}

	tools := d.recentDistinctTools(3)

	if len(tools) != 2 {
		t.Errorf("expected 2 distinct tools, got %d: %v", len(tools), tools)
	}
}

func TestSteerLoopIncludesToolContext(t *testing.T) {
	var steerMsg string
	d := newLoopDetector(1, 0, nil, func(s string) { steerMsg = s })

	// Fill buffer with alternating tools and trigger loop.
	for i := 0; i < loopPingPongLength; i++ {
		if i%2 == 0 {
			d.record("Read", map[string]any{"path": "/a"})
		} else {
			d.record("Write", map[string]any{"path": "/a"})
		}
	}

	if !strings.Contains(steerMsg, "Read") {
		t.Errorf("steer message should mention tool 'Read', got: %s", steerMsg)
	}
	if !strings.Contains(steerMsg, "→") {
		t.Errorf("steer message should include arrow-separated tool list, got: %s", steerMsg)
	}
}

// TestLoopDetector_DistinctReadsAreNotLoop guards LT3: legitimate reads of
// different files (and read/edit pairs across different files) never steer or
// warn. Identical repeats remain covered by the existing loop tests.
func TestLoopDetector_DistinctReadsAreNotLoop(t *testing.T) {
	out := &fakeOutput{}
	var steers []string
	d := newLoopDetector(1, 0, out, func(s string) { steers = append(steers, s) })

	for i := 0; i < loopOnlyReadLength+4; i++ {
		if isLoop, pattern := d.record("Read", map[string]any{"path": fmt.Sprintf("/repo/file-%02d.go", i)}); isLoop || pattern != "" {
			t.Fatalf("distinct read %d detected loop pattern %q", i, pattern)
		}
	}
	for i := 0; i < 6; i++ {
		path := fmt.Sprintf("/repo/edit-%02d.go", i)
		d.record("Read", map[string]any{"path": path})
		d.record("Edit", map[string]any{"path": path})
	}
	if len(steers) != 0 {
		t.Fatalf("distinct reads/edits steered the model: %q", steers)
	}
	if d.warned {
		t.Fatal("distinct reads/edits marked the detector as warned")
	}
	out.mu.Lock()
	defer out.mu.Unlock()
	if len(out.sentTexts) != 0 {
		t.Fatalf("distinct reads/edits messaged the user: %q", out.sentTexts)
	}
}

// TestFingerprintInput_LongPrefixDistinct guards the loop detector against
// collisions when inputs share a long prefix: the fingerprint must represent
// the full JSON via a bounded digest for long inputs without exposing data.
func TestFingerprintInput_LongPrefixDistinct(t *testing.T) {
	prefix := strings.Repeat("a", 300)
	one := fingerprintInput(map[string]any{"path": "/repo/" + prefix + "/one.go"})
	two := fingerprintInput(map[string]any{"path": "/repo/" + prefix + "/two.go"})
	if one == two {
		t.Fatal("long inputs differing after 200 runes produced the same fingerprint")
	}
	if len([]rune(one)) > 200 || len([]rune(two)) > 200 {
		t.Fatalf("long-input fingerprints must stay bounded, got %d and %d runes", len([]rune(one)), len([]rune(two)))
	}
	if strings.Contains(one, prefix) || strings.Contains(two, prefix) {
		t.Fatal("long-input fingerprint exposed the raw input data")
	}
	if !strings.HasPrefix(one, "sha256:") || !strings.HasPrefix(two, "sha256:") {
		t.Fatalf("long inputs must use the standard digest representation, got %q and %q", one, two)
	}
}

// TestLoopDetector_LongDistinctInputsAreNotLoop proves distinct long paths do
// not collide into a false consecutive_repeat, while the same long input
// repeated still triggers the real loop.
func TestLoopDetector_LongDistinctInputsAreNotLoop(t *testing.T) {
	prefix := strings.Repeat("b", 300)
	var steers []string
	d := newLoopDetector(1, 0, nil, func(s string) { steers = append(steers, s) })
	for i := 0; i < loopRepeatThreshold+2; i++ {
		if isLoop, pattern := d.record("Read", map[string]any{"path": "/repo/" + prefix + fmt.Sprintf("/distinct-%02d.go", i)}); isLoop || pattern != "" {
			t.Fatalf("distinct long path %d detected loop %q", i, pattern)
		}
	}
	if len(steers) != 0 {
		t.Fatalf("distinct long paths steered the model: %q", steers)
	}

	var loopSteers []string
	repeat := newLoopDetector(1, 0, nil, func(s string) { loopSteers = append(loopSteers, s) })
	same := map[string]any{"path": "/repo/" + prefix + "/same.go"}
	var detected bool
	for i := 0; i < loopRepeatThreshold+1; i++ {
		if isLoop, pattern := repeat.record("Read", same); isLoop {
			detected = true
			if pattern != "consecutive_repeat" {
				t.Fatalf("repeated long input pattern = %q, want consecutive_repeat", pattern)
			}
		}
	}
	if !detected || len(loopSteers) == 0 {
		t.Fatal("repeated identical long input must still trigger the loop detector")
	}
}
