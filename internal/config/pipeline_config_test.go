package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// loadPipelineConfig writes the raw app config JSON and loads it through Load.
func loadPipelineConfig(t *testing.T, body string) (*AppConfig, error) {
	t.Helper()
	r, cleanup := testRuntime(t)
	t.Cleanup(cleanup)
	path := r.AppConfig()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return Load(r)
}

func TestPipelineSafetyCap_AbsentDefaultsTo120Minutes(t *testing.T) {
	cfg, err := loadPipelineConfig(t, `{}`)
	if err != nil {
		t.Fatalf("Load() error: %v", err)
	}
	if got := cfg.SafetyCapDuration(); got != 120*time.Minute {
		t.Fatalf("SafetyCapDuration() = %s, want 2h0m0s", got)
	}
}

func TestPipelineSafetyCap_AcceptsInclusiveBoundariesAndExplicitValue(t *testing.T) {
	for _, minutes := range []int{15, 240, 480} {
		body := fmt.Sprintf(`{"pipeline":{"safety_cap_minutes":%d}}`, minutes)
		cfg, err := loadPipelineConfig(t, body)
		if err != nil {
			t.Fatalf("safety_cap_minutes=%d: Load() error: %v", minutes, err)
		}
		if got, want := cfg.SafetyCapDuration(), time.Duration(minutes)*time.Minute; got != want {
			t.Fatalf("safety_cap_minutes=%d: SafetyCapDuration() = %s, want %s", minutes, got, want)
		}
	}
}

// Explicit zero must be rejected, not treated as absent (absent defaults to 120).
func TestPipelineSafetyCap_RejectsOutOfRangeIncludingExplicitZero(t *testing.T) {
	for _, minutes := range []int{-1, 0, 14, 481} {
		body := fmt.Sprintf(`{"pipeline":{"safety_cap_minutes":%d}}`, minutes)
		_, err := loadPipelineConfig(t, body)
		if err == nil {
			t.Fatalf("safety_cap_minutes=%d: Load() accepted an out-of-range value", minutes)
		}
		if !strings.Contains(err.Error(), "pipeline.safety_cap_minutes") {
			t.Fatalf("safety_cap_minutes=%d: error %q does not name the key", minutes, err)
		}
		if !strings.Contains(err.Error(), fmt.Sprint(minutes)) {
			t.Fatalf("safety_cap_minutes=%d: error %q does not name the value", minutes, err)
		}
	}
}
