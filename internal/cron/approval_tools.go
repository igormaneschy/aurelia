package cron

import (
	"fmt"
	"slices"
	"strings"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/security"
)

// cronBuiltinTools is the closed set of built-in and web tool names a cron
// request may carry. Extension tools are checked separately through the
// canonical labels in package security.
var cronBuiltinTools = map[string]bool{
	"read": true, "write": true, "edit": true, "bash": true,
	"grep": true, "glob": true, "find": true, "ls": true, "list": true,
	"websearch": true, "websearchpremium": true, "webfetch": true,
	"web_search": true, "web_search_premium": true,
	"code_search": true, "fetch_content": true, "get_search_content": true,
	"mcp": true,
}

// applyCronCapabilityGrant applies the job's explicit, non-profile grant on
// top of the profile-resolved request. It must run after
// bridge.BuildSecurityContext so extension tools granted by the profile are
// already present.
func applyCronCapabilityGrant(opts *bridge.RequestOptions, job CronJob, mcpConfigPath string) error {
	if opts == nil || opts.Security == nil {
		return fmt.Errorf("cron request is missing a security context")
	}

	// The installed MCP adapter no longer registers mcpScript; script tools are
	// outside the cron grant in this phase. Remove the stale profile grant and
	// deny the name defensively.
	opts.AllowedTools = removeToolNames(opts.AllowedTools, "mcpScript")
	opts.DisallowedTools = appendToolNames(opts.DisallowedTools, "mcpScript")

	adminTools := security.MemoryAdminTools()
	if !job.AllowMemoryAdmin || opts.Security.Profile != string(security.ProfilePrivileged) {
		hadAdmin := anyToolName(opts.AllowedTools, adminTools...)
		opts.AllowedTools = removeToolNames(opts.AllowedTools, adminTools...)
		// Only surface the denial when admin was actually requested or the job
		// opted in. Adding six admin names to every review would bloat the text
		// and hide the tools that matter.
		if hadAdmin || job.AllowMemoryAdmin {
			opts.DisallowedTools = appendToolNames(opts.DisallowedTools, adminTools...)
		}
	}

	if len(job.MCPServers) == 0 {
		opts.AllowedTools = removeToolNames(opts.AllowedTools, "mcp")
		opts.DisallowedTools = appendToolNames(opts.DisallowedTools, "mcp")
	} else {
		if containsToolName(opts.DisallowedTools, "mcp") {
			return fmt.Errorf("job requests MCP servers but the agent disallows the mcp proxy")
		}
		if err := checkToolGrantMemoryAdmin(job); err != nil {
			return err
		}
		available, err := loadMCPConfig(mcpConfigPath)
		if err != nil {
			return fmt.Errorf("load MCP configuration: %w", err)
		}
		servers, hash, err := resolveMCPGrant(job.MCPServers, available)
		if err != nil {
			return err
		}
		opts.Security.AllowedMCPServers = servers
		opts.Security.MCPConfigHash = hash
		opts.AllowedTools = appendToolNames(opts.AllowedTools, "mcp")
		opts.Security.AllowedMCPTools = mcpGrantTools(job.MCPServers)
		if opts.Security.AllowedMCPTools != nil {
			// A job with a per-tool grant runs only the mcp gateway: no memory
			// reads, find, ls or other tools. Web tools are denied below.
			opts.AllowedTools = []string{"mcp"}
		}
	}

	// Without WebFetch the bridge would still add its web utility tools (network access) to the
	// allowlist, so deny them. The grant is unchanged when WebFetch is kept.
	if !containsToolName(opts.AllowedTools, "WebFetch") {
		opts.DisallowedTools = appendToolNames(opts.DisallowedTools, WebToolNames...)
	}

	return validateCronTools(opts.AllowedTools)
}

// WebToolNames are the bridge's web utility tools (EXTENSION_UTILITY_TOOLS without mcp). The
// bridge adds them to every allowlist unless denied, so a job without WebFetch denies them.
var WebToolNames = []string{"code_search", "fetch_content", "get_search_content"}

// validateCronTools rejects tool names that were not granted by the profile,
// the extension-tool map or the explicit MCP grant. This preserves the closed
// allowlist semantics of the PI SDK.
func validateCronTools(tools []string) error {
	for _, tool := range tools {
		name := strings.ToLower(strings.TrimSpace(tool))
		if name == "" {
			continue
		}
		if cronBuiltinTools[name] {
			continue
		}
		if label, ok := security.ExtensionToolLabel(name); ok && strings.ToLower(label) != "mcpscript" {
			continue
		}
		return fmt.Errorf("cron tool %q cannot be reviewed: only built-in, web and granted extension tools are supported", tool)
	}
	return nil
}

// removeToolNames returns tools without the named tools. It never writes into tools:
// the slice belongs to the agent or profile it came from.
func removeToolNames(tools []string, names ...string) []string {
	if len(tools) == 0 || len(names) == 0 {
		return tools
	}
	remove := make(map[string]bool, len(names))
	for _, name := range names {
		remove[strings.ToLower(strings.TrimSpace(name))] = true
	}
	out := make([]string, 0, len(tools))
	for _, tool := range tools {
		if remove[strings.ToLower(strings.TrimSpace(tool))] {
			continue
		}
		out = append(out, tool)
	}
	return out
}

// appendToolNames returns tools plus the names not already present. The added names go
// to a copy, so a slice shared with an agent or profile is never written past its length.
func appendToolNames(tools []string, names ...string) []string {
	existing := make(map[string]bool, len(tools)+len(names))
	for _, tool := range tools {
		existing[strings.ToLower(strings.TrimSpace(tool))] = true
	}
	var added []string
	for _, name := range names {
		key := strings.ToLower(strings.TrimSpace(name))
		if key == "" || existing[key] {
			continue
		}
		existing[key] = true
		added = append(added, name)
	}
	if len(added) == 0 {
		return tools
	}
	return append(slices.Clip(tools), added...)
}

func containsToolName(tools []string, name string) bool {
	key := strings.ToLower(strings.TrimSpace(name))
	for _, tool := range tools {
		if strings.ToLower(strings.TrimSpace(tool)) == key {
			return true
		}
	}
	return false
}

func anyToolName(tools []string, names ...string) bool {
	for _, name := range names {
		if containsToolName(tools, name) {
			return true
		}
	}
	return false
}
