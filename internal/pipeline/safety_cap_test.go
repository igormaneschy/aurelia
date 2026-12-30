package pipeline

import (
	"strings"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/config"
)

func safetyCapConfig(minutes int) *config.AppConfig {
	return &config.AppConfig{Pipeline: config.PipelineConfig{SafetyCapMinutes: &minutes}}
}

// TestSafetyCap_UsesConfiguredValue: a non-default configured cap is the run ceiling.
func TestSafetyCap_UsesConfiguredValue(t *testing.T) {
	svc := &Service{config: safetyCapConfig(17)}
	if got := svc.safetyCap(); got != 17*time.Minute {
		t.Fatalf("safetyCap() = %s, want 17m0s", got)
	}
}

// Without config (nil) the run keeps the 120-minute default.
func TestSafetyCap_FallsBackToDefaultWithoutConfig(t *testing.T) {
	svc := &Service{}
	if got := svc.safetyCap(); got != 120*time.Minute {
		t.Fatalf("safetyCap() without config = %s, want 2h0m0s", got)
	}
}

// The idle watchdog window comes from session_lifecycle, not the cap (task 2.3).
func TestSafetyCap_LeavesIdleWatchdogWindowUnchanged(t *testing.T) {
	cfg := safetyCapConfig(480)
	cfg.SessionLifecycle = config.DefaultSessionLifecycleConfig()
	svc := &Service{config: cfg}
	if got := svc.getIdleTimeout(); got != 20*time.Minute {
		t.Fatalf("getIdleTimeout() = %s with cap 480m, want unchanged 20m0s", got)
	}
}

// The cap message names only the configured number: no paths, tokens or other data.
func TestSafetyCapMessage_NamesConfiguredLimitWithoutSensitiveData(t *testing.T) {
	msg := buildSafetyCapMessage(17)
	if !strings.Contains(msg, "17 min") {
		t.Fatalf("message %q does not name the configured limit", msg)
	}
	for _, leak := range []string{"/", "\\", "~", "token", "secret", "Users"} {
		if strings.Contains(msg, leak) {
			t.Fatalf("message %q leaks %q", msg, leak)
		}
	}
}

func TestTimeoutUserMessage_CapOriginUsesConfiguredMinutes(t *testing.T) {
	svc := &Service{config: safetyCapConfig(17)}
	if got := svc.timeoutUserMessage(timeoutOriginMaxExecution); !strings.Contains(got, "17 min") {
		t.Fatalf("cap message = %q, want the configured 17 min", got)
	}
	if got, want := svc.timeoutUserMessage(timeoutOriginIdleBridge), buildTimeoutMessage(timeoutOriginIdleBridge); got != want {
		t.Fatalf("idle message changed: got %q want %q", got, want)
	}
}
