package cron

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// approvalFingerprint identifies the stored job definition, not the effective
// tool permissions. Dispatch must also bind and verify those permissions.
func approvalFingerprint(job CronJob) (string, error) {
	mcpServers, err := normalizeMCPServers(job.MCPServers)
	if err != nil {
		return "", fmt.Errorf("normalize MCP servers for job %q: %w", job.ID, err)
	}
	definition := struct {
		Version          int        `json:"version"`
		ID               string     `json:"id"`
		OwnerUserID      string     `json:"owner_user_id"`
		TargetChatID     int64      `json:"target_chat_id"`
		TargetThreadID   int        `json:"target_thread_id"`
		AgentName        string     `json:"agent_name"`
		Cwd              string     `json:"cwd"`
		ScheduleType     string     `json:"schedule_type"`
		CronExpr         string     `json:"cron_expr"`
		RunAt            *time.Time `json:"run_at"`
		Prompt           string     `json:"prompt"`
		Timezone         string     `json:"timezone"`
		MCPServers       []string   `json:"mcp_servers"`
		AllowMemoryAdmin bool       `json:"allow_memory_admin"`
	}{
		Version: 2, ID: job.ID, OwnerUserID: job.OwnerUserID,
		TargetChatID: job.TargetChatID, TargetThreadID: job.TargetThreadID,
		AgentName: job.AgentName, Cwd: job.Cwd, ScheduleType: job.ScheduleType,
		CronExpr: job.CronExpr, RunAt: job.RunAt, Prompt: job.Prompt, Timezone: job.Timezone,
		MCPServers: mcpServers, AllowMemoryAdmin: job.AllowMemoryAdmin,
	}
	if definition.RunAt != nil {
		utc := definition.RunAt.UTC()
		definition.RunAt = &utc
	}
	encoded, err := json.Marshal(definition)
	if err != nil {
		return "", fmt.Errorf("encode approval definition for job %q: %w", job.ID, err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}
