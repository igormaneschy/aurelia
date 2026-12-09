package cron

import (
	"database/sql"
	"fmt"
	"log/slog"
)

func scanCronJob(scanner interface{ Scan(dest ...any) error }) (*CronJob, error) {
	var job CronJob
	var runAt, lastRunAt, nextRunAt sql.NullTime
	var mcpServers string
	var active, allowMemoryAdmin, approvalRecorded int
	err := scanner.Scan(
		&job.ID,
		&job.OwnerUserID,
		&job.TargetChatID,
		&job.TargetThreadID,
		&job.Cwd,
		&job.AgentName,
		&job.Timezone,
		&job.ScheduleType,
		&job.CronExpr,
		&runAt,
		&job.Prompt,
		&mcpServers,
		&allowMemoryAdmin,
		&active,
		&lastRunAt,
		&nextRunAt,
		&job.LastStatus,
		&job.LastError,
		&job.CreatedAt,
		&job.UpdatedAt,
		&job.definitionRevision,
		&job.reviewRevision,
		&approvalRecorded,
	)
	if err != nil {
		return nil, err
	}
	mcpServersDecoded, err := decodeMCPServers(mcpServers)
	if err != nil {
		// A corrupt grant must not fail the whole due batch. Treat the job as
		// having no MCP grant: the approval hash will then fail closed if the
		// job had been approved for MCP.
		slog.Warn("cron.store: invalid mcp_servers value; treating the job as having no MCP grant",
			"job_id", job.ID, "error", err)
		mcpServersDecoded = nil
	}
	job.Active = active == 1
	job.AllowMemoryAdmin = allowMemoryAdmin == 1
	job.ApprovalRecorded = approvalRecorded == 1
	job.MCPServers = mcpServersDecoded
	if runAt.Valid {
		ts := runAt.Time
		job.RunAt = &ts
	}
	if lastRunAt.Valid {
		ts := lastRunAt.Time
		job.LastRunAt = &ts
	}
	if nextRunAt.Valid {
		ts := nextRunAt.Time
		job.NextRunAt = &ts
	}
	return &job, nil
}

func scanCronJobs(rows *sql.Rows) ([]CronJob, error) {
	var jobs []CronJob
	for rows.Next() {
		job, err := scanCronJob(rows)
		if err != nil {
			return nil, fmt.Errorf("scan cron job row: %w", err)
		}
		jobs = append(jobs, *job)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("cron job rows: %w", err)
	}
	return jobs, nil
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
