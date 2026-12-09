package telegram

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/projectbinding"
	"github.com/igormaneschy/aurelia/internal/runtime"
	"github.com/igormaneschy/aurelia/internal/session"
)

type fakeTopicProber struct {
	alive bool
	err   error
	calls int
}

func (f *fakeTopicProber) TopicExists(context.Context, int64, int) (bool, error) {
	f.calls++
	return f.alive, f.err
}

func TestTopicProbeErrorClassification(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		err     error
		alive   bool
		deleted bool
	}{
		{"reaction empty", errors.New("telegram: Bad Request: REACTION_EMPTY (400)"), true, false},
		{"cannot react", errors.New("telegram: Bad Request: message can't be reacted to (400)"), true, false},
		{"message missing", errors.New("telegram: Bad Request: message to react not found (400)"), false, true},
		{"thread missing", errors.New("telegram: Bad Request: message thread not found (400)"), false, true},
		{"chat missing", errors.New("telegram: Bad Request: chat not found (400)"), false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := isTopicAliveProbeError(tc.err); got != tc.alive {
				t.Fatalf("isTopicAliveProbeError = %v, want %v", got, tc.alive)
			}
			if got := isTopicDeletedProbeError(tc.err); got != tc.deleted {
				t.Fatalf("isTopicDeletedProbeError = %v, want %v", got, tc.deleted)
			}
		})
	}
}

func TestReconcileTopicsRemovesDeletedAutoBinding(t *testing.T) {
	base := realTempDir(t)
	dir := filepath.Join(base, groupsDirName, "igoreaurelia", topicsDirName, "finance")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, topicProjectMarkerName), []byte("workspace = \"personal\"\nproject = \"aurelia-igoreaurelia-finance\"\n"), 0600); err != nil {
		t.Fatal(err)
	}

	store := newBindingStore(t)
	key := projectbinding.ConversationKey{ChatID: -100, ThreadID: 42}
	if err := store.Set(context.Background(), projectbinding.ProjectBinding{
		Key:         key,
		CWD:         dir,
		ProjectSlug: runtime.ProjectSlug(dir),
		Source:      projectbinding.BindingAuto,
		CreatedBy:   7,
	}); err != nil {
		t.Fatal(err)
	}
	sessions := session.NewStore()
	sessions.SetCwd(key.ChatID, key.ThreadID, dir)
	sessions.SetSession(key.ChatID, key.ThreadID, 7, "/tmp/topic-session.jsonl")

	prober := &fakeTopicProber{alive: false}
	bc := &BotController{
		bindings:        store,
		sessions:        sessions,
		allowedUsers:    map[int64]struct{}{7: {}},
		topicProber:     prober,
		topicProbeRetry: time.Millisecond,
		offline:         true,
	}
	bc.reconcileTopics(context.Background())

	if binding, err := store.Get(context.Background(), key); err != nil || binding != nil {
		t.Fatalf("binding should be removed, got %+v err=%v", binding, err)
	}
	if cwd := sessions.GetCwd(key.ChatID, key.ThreadID); cwd != "" {
		t.Fatalf("cwd should be cleared, got %q", cwd)
	}
	if sid := sessions.GetSession(key.ChatID, key.ThreadID, 7); sid != "" {
		t.Fatalf("session should be cleared, got %q", sid)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatalf("directory must be preserved: %v", err)
	}
	if prober.calls != 2 {
		t.Fatalf("expected two probes before cleanup, got %d", prober.calls)
	}
}

func TestReconcileTopicsSkipsLiveAndManualBindings(t *testing.T) {
	base := realTempDir(t)
	store := newBindingStore(t)
	autoDir := filepath.Join(base, "auto-topic")
	manualDir := filepath.Join(base, "manual-topic")
	if err := os.MkdirAll(autoDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(manualDir, 0755); err != nil {
		t.Fatal(err)
	}
	autoKey := projectbinding.ConversationKey{ChatID: -100, ThreadID: 42}
	manualKey := projectbinding.ConversationKey{ChatID: -100, ThreadID: 43}
	if err := store.Set(context.Background(), projectbinding.ProjectBinding{
		Key: autoKey, CWD: autoDir, ProjectSlug: runtime.ProjectSlug(autoDir), Source: projectbinding.BindingAuto, CreatedBy: 7,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.Set(context.Background(), projectbinding.ProjectBinding{
		Key: manualKey, CWD: manualDir, ProjectSlug: runtime.ProjectSlug(manualDir), Source: projectbinding.BindingManual, CreatedBy: 7,
	}); err != nil {
		t.Fatal(err)
	}

	prober := &fakeTopicProber{alive: true}
	bc := &BotController{
		bindings:        store,
		allowedUsers:    map[int64]struct{}{7: {}},
		topicProber:     prober,
		topicProbeRetry: time.Millisecond,
		offline:         true,
	}
	bc.reconcileTopics(context.Background())

	if prober.calls != 1 {
		t.Fatalf("manual bindings must not be probed, calls=%d", prober.calls)
	}
	for _, key := range []projectbinding.ConversationKey{autoKey, manualKey} {
		if binding, err := store.Get(context.Background(), key); err != nil || binding == nil {
			t.Fatalf("binding %v should remain, got %+v err=%v", key, binding, err)
		}
	}
}

func TestTopicReconcileIntervalClampsInvalidEnv(t *testing.T) {
	t.Setenv("AURELIA_TOPIC_RECONCILE_INTERVAL", "nonsense")
	if got := topicReconcileInterval(); got != defaultTopicReconcileInterval {
		t.Fatalf("interval = %s, want %s", got, defaultTopicReconcileInterval)
	}
	t.Setenv("AURELIA_TOPIC_RECONCILE_INTERVAL", "1m")
	if got := topicReconcileInterval(); got != time.Minute {
		t.Fatalf("interval = %s, want 1m", got)
	}
}

type topicProbeResult struct {
	alive bool
	err   error
}

type scriptedTopicProber struct {
	results []topicProbeResult
	calls   int
}

func (p *scriptedTopicProber) TopicExists(context.Context, int64, int) (bool, error) {
	p.calls++
	index := p.calls - 1
	if index >= len(p.results) {
		return true, nil
	}
	return p.results[index].alive, p.results[index].err
}

func TestReconcileTopicsKeepsBindingWhenProbeFails(t *testing.T) {
	t.Parallel()
	store := newBindingStore(t)
	key := projectbinding.ConversationKey{ChatID: -100, ThreadID: 44}
	if err := store.Set(context.Background(), projectbinding.ProjectBinding{
		Key: key, CWD: "/tmp/auto-topic", ProjectSlug: "-tmp-auto-topic", Source: projectbinding.BindingAuto, CreatedBy: 7,
	}); err != nil {
		t.Fatal(err)
	}
	prober := &scriptedTopicProber{results: []topicProbeResult{{err: errors.New("temporary telegram failure")}}}
	bc := &BotController{bindings: store, topicProber: prober, topicProbeRetry: time.Millisecond, offline: true}
	bc.reconcileTopics(context.Background())

	if binding, err := store.Get(context.Background(), key); err != nil || binding == nil {
		t.Fatalf("inconclusive probe must keep the binding, got %+v err=%v", binding, err)
	}
	if prober.calls != 1 {
		t.Fatalf("expected one probe for an error result, got %d", prober.calls)
	}
}

func TestReconcileTopicsKeepsBindingWhenRetryFails(t *testing.T) {
	t.Parallel()
	store := newBindingStore(t)
	key := projectbinding.ConversationKey{ChatID: -100, ThreadID: 45}
	if err := store.Set(context.Background(), projectbinding.ProjectBinding{
		Key: key, CWD: "/tmp/auto-topic", ProjectSlug: "-tmp-auto-topic", Source: projectbinding.BindingAuto, CreatedBy: 7,
	}); err != nil {
		t.Fatal(err)
	}
	prober := &scriptedTopicProber{results: []topicProbeResult{
		{alive: false},
		{alive: false, err: errors.New("temporary telegram failure")},
	}}
	bc := &BotController{bindings: store, topicProber: prober, topicProbeRetry: time.Millisecond, offline: true}
	bc.reconcileTopics(context.Background())

	if binding, err := store.Get(context.Background(), key); err != nil || binding == nil {
		t.Fatalf("failed retry must keep the binding, got %+v err=%v", binding, err)
	}
	if prober.calls != 2 {
		t.Fatalf("expected two probes, got %d", prober.calls)
	}
}
