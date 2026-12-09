package session

import "testing"

func TestTokenGuard_NoEscalationBelowWarnContext(t *testing.T) {
	g := NewTokenGuard()
	key := SessionKey{ChatID: 1, ThreadID: 2, UserID: 100}
	policy := DefaultLifecyclePolicy()

	dec, escalated := g.Evaluate(key, 50, policy) // 50% < warn 70%
	if escalated {
		t.Fatalf("unexpected escalation: %v", dec)
	}
}

func TestTokenGuard_UnknownContextNeverEscalates(t *testing.T) {
	g := NewTokenGuard()
	key := SessionKey{ChatID: 1, ThreadID: 2, UserID: 100}
	policy := DefaultLifecyclePolicy()

	for _, pct := range []float64{0, -1} {
		if dec, escalated := g.Evaluate(key, pct, policy); escalated {
			t.Fatalf("pct=%v: unexpected escalation: %v", pct, dec)
		}
	}
}

func TestTokenGuard_ImmediateRotateAtEmergencyCeiling(t *testing.T) {
	g := NewTokenGuard()
	key := SessionKey{ChatID: 1, ThreadID: 2, UserID: 100}
	policy := DefaultLifecyclePolicy()

	dec, escalated := g.Evaluate(key, 96, policy) // >= 95%
	if !escalated {
		t.Fatal("expected rotate escalation at emergency_rotate_context_pct")
	}
	if dec.Action != ActionRotate {
		t.Fatalf("expected rotate, got %s", dec.Action)
	}
	if dec.State != HealthDangerous {
		t.Fatalf("expected dangerous, got %s", dec.State)
	}
}

func TestTokenGuard_CompactAfterStallReadings(t *testing.T) {
	g := NewTokenGuard()
	key := SessionKey{ChatID: 1, ThreadID: 2, UserID: 100}
	policy := DefaultLifecyclePolicy()

	pcts := []float64{75, 80, 85}
	for i, pct := range pcts {
		dec, escalated := g.Evaluate(key, pct, policy)
		if i < len(pcts)-1 {
			if escalated {
				t.Fatalf("reading %d: unexpected escalation at %.0f%%", i+1, pct)
			}
			continue
		}
		if !escalated {
			t.Fatal("expected compact after 3 stall readings")
		}
		if dec.Action != ActionCompact {
			t.Fatalf("expected compact, got %s", dec.Action)
		}
	}
}

func TestTokenGuard_ResetOnMeaningfulContextReduction(t *testing.T) {
	g := NewTokenGuard()
	key := SessionKey{ChatID: 1, ThreadID: 2, UserID: 100}
	policy := DefaultLifecyclePolicy()

	g.Evaluate(key, 75, policy)
	g.Evaluate(key, 80, policy)
	// 25% drop — PI compacted successfully.
	if dec, escalated := g.Evaluate(key, 60, policy); escalated {
		t.Fatalf("unexpected escalation after reduction: %v", dec)
	}

	// Need 3 fresh stall readings after the reduction.
	for _, pct := range []float64{72, 74} {
		if _, escalated := g.Evaluate(key, pct, policy); escalated {
			t.Fatalf("unexpected escalation at %.0f%%", pct)
		}
	}
	dec, escalated := g.Evaluate(key, 76, policy)
	if !escalated || dec.Action != ActionCompact {
		t.Fatalf("expected compact after new stall cycle, got escalated=%v dec=%v", escalated, dec)
	}
}

func TestTokenGuard_ResetClearsState(t *testing.T) {
	g := NewTokenGuard()
	key := SessionKey{ChatID: 1, ThreadID: 2, UserID: 100}
	policy := DefaultLifecyclePolicy()

	g.Evaluate(key, 75, policy)
	g.Evaluate(key, 80, policy)
	g.Reset(key)

	if dec, escalated := g.Evaluate(key, 85, policy); escalated {
		t.Fatalf("expected no escalation after reset, got %v", dec)
	}
}

func TestTokenGuard_DropsBelowWarnResets(t *testing.T) {
	g := NewTokenGuard()
	key := SessionKey{ChatID: 1, ThreadID: 2, UserID: 100}
	policy := DefaultLifecyclePolicy()

	g.Evaluate(key, 75, policy)
	g.Evaluate(key, 80, policy)
	if _, escalated := g.Evaluate(key, 50, policy); escalated {
		t.Fatal("unexpected escalation when below warn threshold")
	}
}

func TestContextReduced(t *testing.T) {
	if !contextReduced(80, 60) {
		t.Fatal("expected 25% drop to count as reduced")
	}
	if contextReduced(80, 78) {
		t.Fatal("2.5% drop should not count as reduced")
	}
	if contextReduced(80, 80) {
		t.Fatal("flat context should not count as reduced")
	}
	if contextReduced(0, 50) {
		t.Fatal("zero previous should not count as reduced")
	}
}

func TestTokenGuard_EntriesStayBoundedWithoutReset(t *testing.T) {
	g := NewTokenGuard()
	policy := DefaultLifecyclePolicy()

	// Every distinct session above the warn threshold creates an entry. Without
	// a Reset for the old ones, the map must still stay bounded.
	keys := maxTokenGuardEntries + 50
	for i := 0; i < keys; i++ {
		key := SessionKey{ChatID: int64(i), ThreadID: 1, UserID: 100}
		g.Evaluate(key, 75, policy)
	}

	g.mu.Lock()
	size := len(g.entries)
	g.mu.Unlock()
	if size > maxTokenGuardEntries {
		t.Fatalf("entries grew to %d, want <= %d", size, maxTokenGuardEntries)
	}

	// The most recently used session must still be tracked: two stalled
	// readings follow it, so the third reading escalates to compact.
	newest := SessionKey{ChatID: int64(keys - 1), ThreadID: 1, UserID: 100}
	if _, escalated := g.Evaluate(newest, 76, policy); escalated {
		t.Fatal("unexpected escalation for the newest session")
	}
	dec, escalated := g.Evaluate(newest, 77, policy)
	if !escalated || dec.Action != ActionCompact {
		t.Fatalf("newest session lost its tracking: escalated=%v dec=%v", escalated, dec)
	}
}

func TestTokenGuard_PolicyControlsStallThreshold(t *testing.T) {
	key := SessionKey{ChatID: 1, ThreadID: 2, UserID: 100}

	t.Run("custom threshold", func(t *testing.T) {
		g := NewTokenGuard()
		policy := DefaultLifecyclePolicy()
		policy.LargeTurnsBeforeCompact = 2

		if _, escalated := g.Evaluate(key, 75, policy); escalated {
			t.Fatal("unexpected escalation on first stalled reading")
		}
		dec, escalated := g.Evaluate(key, 76, policy)
		if !escalated || dec.Action != ActionCompact {
			t.Fatalf("expected compact on second stalled reading, escalated=%v dec=%v", escalated, dec)
		}
	})

	t.Run("high threshold delays compact", func(t *testing.T) {
		g := NewTokenGuard()
		policy := DefaultLifecyclePolicy()
		policy.LargeTurnsBeforeCompact = 5

		for i := 0; i < 4; i++ {
			if _, escalated := g.Evaluate(key, 75+float64(i), policy); escalated {
				t.Fatalf("unexpected escalation on reading %d with threshold 5", i+1)
			}
		}
		dec, escalated := g.Evaluate(key, 79, policy)
		if !escalated || dec.Action != ActionCompact {
			t.Fatalf("expected compact on fifth stalled reading, escalated=%v dec=%v", escalated, dec)
		}
	})

	t.Run("zero policy falls back to default", func(t *testing.T) {
		g := NewTokenGuard()
		policy := DefaultLifecyclePolicy()
		policy.LargeTurnsBeforeCompact = 0

		for i := 0; i < DefaultLargeTurnsBeforeCompact-1; i++ {
			if _, escalated := g.Evaluate(key, 75+float64(i), policy); escalated {
				t.Fatalf("unexpected escalation before default threshold")
			}
		}
		dec, escalated := g.Evaluate(key, 78, policy)
		if !escalated || dec.Action != ActionCompact {
			t.Fatalf("expected compact at default threshold, escalated=%v dec=%v", escalated, dec)
		}
	})
}
