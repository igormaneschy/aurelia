// Package commandresult defines the structured command payloads shared by the
// desktop IPC surface. The Text field is always a fallback for clients that do
// not render the typed Data payload.
package commandresult

import "encoding/json"

// Result is the JSON envelope for EventTypeCommandResult.
type Result struct {
	Kind string          `json:"kind"`
	Text string          `json:"text"`
	Data json.RawMessage `json:"data,omitempty"`
}

// New builds a result, marshaling data when present.
func New(kind, text string, data any) Result {
	result := Result{Kind: kind, Text: text}
	if data != nil {
		if encoded, err := json.Marshal(data); err == nil {
			result.Data = encoded
		}
	}
	return result
}

// Usage is the structured payload for /usage.
type Usage struct {
	ContextTokens   int     `json:"context_tokens"`
	ContextWindow   int     `json:"context_window"`
	ContextUsagePct float64 `json:"context_usage_pct"`
	InputTokens     int     `json:"input_tokens"`
	OutputTokens    int     `json:"output_tokens"`
	CostUSD         float64 `json:"cost_usd"`
	AssistantMsgs   int     `json:"assistant_messages"`
	TotalMessages   int     `json:"total_messages"`
}

// CronJob is one scheduled job in the /cron list payload.
type CronJob struct {
	ID               string `json:"id"`
	Schedule         string `json:"schedule"`
	Prompt           string `json:"prompt"`
	CWD              string `json:"cwd,omitempty"`
	Active           bool   `json:"active"`
	LastStatus       string `json:"last_status,omitempty"`
	NextRunAt        string `json:"next_run_at,omitempty"`
	ApprovalRecorded bool   `json:"approval_recorded,omitempty"`
}

// CronList is the structured payload for /cron list.
type CronList struct {
	Jobs []CronJob `json:"jobs"`
}

// CronReview is the structured payload for /cron review.
type CronReview struct {
	Job CronJob `json:"job"`
}

// Profile is one prompt profile in the /agents payload.
type Profile struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Active      bool   `json:"active"`
}

// Agents is the structured payload for /agents.
type Agents struct {
	Active   string    `json:"active"`
	Profiles []Profile `json:"profiles"`
}

// Stop is the structured payload for /stop.
type Stop struct {
	Cancelled bool `json:"cancelled"`
}
