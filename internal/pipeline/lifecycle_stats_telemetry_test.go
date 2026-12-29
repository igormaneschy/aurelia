package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/config"
	"github.com/igormaneschy/aurelia/internal/observability"
	"github.com/igormaneschy/aurelia/internal/runlog"
	"github.com/igormaneschy/aurelia/internal/session"
	"github.com/igormaneschy/aurelia/pkg/idgen"
)

func newLifecycleStatsService(t *testing.T, statsFn func(context.Context, bridge.RequestOptions) (*bridge.SessionStats, error)) (*Service, *spyRunLogStore, runOwnership) {
	t.Helper()
	spy := &spyRunLogStore{}
	s := &Service{
		config:           &config.AppConfig{SessionLifecycle: config.DefaultSessionLifecycleConfig()},
		sessions:         session.NewStore(),
		output:           &fakeOutput{},
		runLog:           spy,
		runLogStates:     make(map[string]*runLogState),
		runLogMu:         sync.Mutex{},
		tokenGuard:       session.NewTokenGuard(),
		testSessionStats: statsFn,
	}
	runID := idgen.New()
	owner := newActiveRun()
	state := &runLogState{runID: runID, startedAt: time.Now(), owner: owner}
	owner.runLogState = state
	s.runLogStates[runLogKey(1, 2, 100)] = state
	s.sessions.SetSession(1, 2, 100, "/tmp/test.jsonl")
	return s, spy, runOwnership{owner: owner}
}

func lifecycleStatsMetadata(t *testing.T, spy *spyRunLogStore) map[string]any {
	t.Helper()
	for _, ev := range spy.recordedEvents() {
		if ev.Phase != string(observability.PhaseSessionLifecycle) {
			continue
		}
		var meta map[string]any
		if err := json.Unmarshal([]byte(ev.MetadataJSON), &meta); err != nil {
			continue
		}
		if _, ok := meta["stats_attempted"]; ok {
			return meta
		}
	}
	t.Fatal("missing lifecycle stats metadata in runlog")
	return nil
}

func TestApplyLifecycle_StatsSuccessRecordsBoundedMetadata(t *testing.T) {
	s, spy, ownership := newLifecycleStatsService(t, func(_ context.Context, _ bridge.RequestOptions) (*bridge.SessionStats, error) {
		return &bridge.SessionStats{ContextUsagePct: 50, InputTokens: 1000, TotalMessages: 4}, nil
	})
	req := &bridge.Request{Options: bridge.RequestOptions{Continue: true, Resume: "/tmp/test.jsonl"}}

	res := s.applyLifecycle(context.Background(), req, 1, 2, 100, ownership)
	if res.Decision.Action != session.ActionContinue {
		t.Fatalf("decision = %s, want continue", res.Decision.Action)
	}
	s.completeRunLog(1, 2, 100, runlog.RunCompleted, "", "")

	meta := lifecycleStatsMetadata(t, spy)
	if meta["stats_attempted"] != true || meta["stats_ok"] != true {
		t.Fatalf("stats metadata = %v, want attempted+ok", meta)
	}
	if _, ok := meta["stats_err"]; ok {
		t.Fatalf("unexpected stats_err on success: %v", meta)
	}
	ms, ok := meta["stats_ms"].(float64)
	if !ok || ms < 0 || ms > 15000 {
		t.Fatalf("stats_ms = %v, want bounded 0..15000", meta["stats_ms"])
	}
}

func TestApplyLifecycle_StatsFailureIsFailOpenAndRedacted(t *testing.T) {
	s, spy, ownership := newLifecycleStatsService(t, func(_ context.Context, _ bridge.RequestOptions) (*bridge.SessionStats, error) {
		return nil, errors.New("raw provider secret-token-xyz")
	})
	req := &bridge.Request{Options: bridge.RequestOptions{Continue: true, Resume: "/tmp/test.jsonl"}}

	res := s.applyLifecycle(context.Background(), req, 1, 2, 100, ownership)
	if res.Decision.Action != session.ActionContinue {
		t.Fatalf("decision = %s, want store-signal continue", res.Decision.Action)
	}
	s.completeRunLog(1, 2, 100, runlog.RunCompleted, "", "")

	meta := lifecycleStatsMetadata(t, spy)
	if meta["stats_attempted"] != true || meta["stats_ok"] != false {
		t.Fatalf("stats metadata = %v, want attempted+failed", meta)
	}
	if meta["stats_err"] != "bridge_error" {
		t.Fatalf("stats_err = %v, want bridge_error", meta["stats_err"])
	}
	if strings.Contains(fmt.Sprint(meta), "secret-token-xyz") {
		t.Fatalf("raw error leaked into metadata: %v", meta)
	}
}

func TestApplyLifecycle_StatsErrorClasses(t *testing.T) {
	tests := []struct {
		name string
		fn   func(context.Context, bridge.RequestOptions) (*bridge.SessionStats, error)
		want string
	}{
		{
			name: "timeout",
			fn: func(_ context.Context, _ bridge.RequestOptions) (*bridge.SessionStats, error) {
				return nil, context.DeadlineExceeded
			},
			want: "timeout",
		},
		{
			name: "missing session",
			fn: func(_ context.Context, _ bridge.RequestOptions) (*bridge.SessionStats, error) {
				return nil, &bridge.SessionStatsError{Kind: bridge.SessionStatsMissing, Err: fmt.Errorf("session file gone")}
			},
			want: "session_missing",
		},
		{
			name: "nil stats",
			fn: func(_ context.Context, _ bridge.RequestOptions) (*bridge.SessionStats, error) {
				return nil, nil
			},
			want: "nil",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, spy, ownership := newLifecycleStatsService(t, tt.fn)
			req := &bridge.Request{Options: bridge.RequestOptions{Continue: true, Resume: "/tmp/test.jsonl"}}
			s.applyLifecycle(context.Background(), req, 1, 2, 100, ownership)
			s.completeRunLog(1, 2, 100, runlog.RunCompleted, "", "")
			meta := lifecycleStatsMetadata(t, spy)
			if meta["stats_ok"] != false || meta["stats_err"] != tt.want {
				t.Fatalf("metadata = %v, want stats_ok=false stats_err=%s", meta, tt.want)
			}
		})
	}
}