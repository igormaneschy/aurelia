package main

import (
	"testing"

	"github.com/igormaneschy/aurelia/internal/runtime"
)

// The TUI pipeline must advertise the daemon executable, not the instance root,
// because the agent's cron CLI grant is built from this path.
func TestTUIPipelineConfigUsesDaemonExecutablePath(t *testing.T) {
	t.Setenv("AURELIA_HOME", t.TempDir())
	resolver, err := runtime.New()
	if err != nil {
		t.Fatal(err)
	}
	a := &app{resolver: resolver, exePath: "/usr/local/bin/aurelia"}
	cfg := tuiPipelineConfig(a, "run-1", nil)
	if cfg.ExePath != "/usr/local/bin/aurelia" {
		t.Fatalf("ExePath = %q, want the daemon executable /usr/local/bin/aurelia", cfg.ExePath)
	}
}
