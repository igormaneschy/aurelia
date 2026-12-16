package telegram

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/config"
	"github.com/igormaneschy/aurelia/internal/memorycontext"
	"github.com/igormaneschy/aurelia/internal/session"
)

func TestCmdStatusUsesPrivateDefaultCWD(t *testing.T) {
	t.Parallel()

	repoDir := writeTelegramContinuityProject(t)
	want, err := filepath.EvalSymlinks(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	store := newUserStoreWithDefaultCWD(t, repoDir)
	bc := &BotController{
		config:         &config.AppConfig{Providers: map[string]config.ProviderConfig{}},
		sessions:       session.NewStore(),
		userStore:      store,
		memoryProvider: continuityFakeProvider{status: memorycontext.Status{Available: true}},
	}

	status, err := bc.cmdStatus(42, 0, 1, true)
	if err != nil {
		t.Fatalf("cmdStatus() error = %v", err)
	}
	if !strings.Contains(status, want) {
		t.Fatalf("status missing DefaultCWD %q: %q", want, status)
	}
	if !strings.Contains(status, "personal/aurelia") {
		t.Fatalf("status missing DefaultCWD project: %q", status)
	}
	memory, err := bc.cmdMemoryStatus(42, 0, 1, true)
	if err != nil {
		t.Fatalf("cmdMemoryStatus() error = %v", err)
	}
	if !strings.Contains(memory, "personal/aurelia") {
		t.Fatalf("memory status missing project personal/aurelia: %q", memory)
	}
}

func TestCmdStatusIgnoresDefaultCWDInGroupOrTopic(t *testing.T) {
	t.Parallel()

	repoDir := writeTelegramContinuityProject(t)
	want, err := filepath.EvalSymlinks(repoDir)
	if err != nil {
		t.Fatal(err)
	}
	store := newUserStoreWithDefaultCWD(t, repoDir)
	cases := []struct {
		name          string
		threadID      int
		isPrivateChat bool
	}{
		{name: "group", threadID: 0, isPrivateChat: false},
		{name: "topic", threadID: 99, isPrivateChat: true},
	}
	for _, tc := range cases {
		bc := &BotController{
			config:         &config.AppConfig{Providers: map[string]config.ProviderConfig{}},
			sessions:       session.NewStore(),
			userStore:      store,
			memoryProvider: continuityFakeProvider{status: memorycontext.Status{Available: true}},
		}
		reply, err := bc.cmdStatus(42, tc.threadID, 1, tc.isPrivateChat)
		if err != nil {
			t.Fatalf("%s: cmdStatus() error = %v", tc.name, err)
		}
		for _, forbidden := range []string{want, repoDir, "personal/aurelia"} {
			if strings.Contains(reply, forbidden) {
				t.Fatalf("%s: status inherited DefaultCWD %q: %q", tc.name, forbidden, reply)
			}
		}
	}
}
