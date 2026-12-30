package config

import (
	"fmt"
	"time"
)

const (
	// DefaultSafetyCapMinutes applies when pipeline.safety_cap_minutes is absent.
	DefaultSafetyCapMinutes = 120
	MinSafetyCapMinutes     = 15
	MaxSafetyCapMinutes     = 480
)

// PipelineConfig holds run-execution limits; nil SafetyCapMinutes means absent (default).
type PipelineConfig struct {
	SafetyCapMinutes *int `json:"safety_cap_minutes,omitempty"`
}

func (c PipelineConfig) Validate() error {
	if c.SafetyCapMinutes == nil {
		return nil
	}
	v := *c.SafetyCapMinutes
	if v < MinSafetyCapMinutes || v > MaxSafetyCapMinutes {
		return fmt.Errorf("pipeline.safety_cap_minutes must be between %d and %d, got %d",
			MinSafetyCapMinutes, MaxSafetyCapMinutes, v)
	}
	return nil
}

func (c *AppConfig) SafetyCapDuration() time.Duration {
	if c == nil || c.Pipeline.SafetyCapMinutes == nil {
		return DefaultSafetyCapMinutes * time.Minute
	}
	return time.Duration(*c.Pipeline.SafetyCapMinutes) * time.Minute
}
