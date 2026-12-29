package cron

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

const mcpServerWildcard = "*"

// mcpServerGrantPattern bounds the server part of a <server>/<tool> grant.
var mcpServerGrantPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// mcpToolNamePattern bounds a granted tool name. The bridge and the adapter
// match it exactly, so separators, wildcards and whitespace are not admitted.
var mcpToolNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// NormalizeMCPServers exposes the grant normalization used by service and
// scheduled-agent registration.
func NormalizeMCPServers(servers []string) ([]string, error) {
	return normalizeMCPServers(servers)
}

// normalizeMCPServers trims, deduplicates and sorts a grant. An entry is either
// a whole server (<server>) or one tool (<server>/<tool>). The wildcard is
// exclusive, and a server cannot be granted both whole and by tool.
func normalizeMCPServers(servers []string) ([]string, error) {
	if len(servers) == 0 {
		return []string{}, nil
	}
	seen := make(map[string]bool, len(servers))
	names := make([]string, 0, len(servers))
	wildcard := false
	for _, raw := range servers {
		name := strings.TrimSpace(raw)
		if name == "" {
			return nil, fmt.Errorf("MCP server name cannot be empty")
		}
		if name == mcpServerWildcard {
			wildcard = true
			continue
		}
		if err := validateMCPGrantEntry(name); err != nil {
			return nil, err
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	if wildcard {
		if len(names) > 0 {
			return nil, fmt.Errorf("MCP server wildcard cannot be combined with specific servers")
		}
		return []string{mcpServerWildcard}, nil
	}
	if err := rejectWholeAndToolGrant(names); err != nil {
		return nil, err
	}
	sort.Strings(names)
	return names, nil
}

// validateMCPGrantEntry accepts a whole-server name as before, or a
// <server>/<tool> grant whose two parts match the strict patterns.
func validateMCPGrantEntry(entry string) error {
	if !strings.Contains(entry, "/") {
		if strings.ContainsAny(entry, " \t\r\n,") {
			return fmt.Errorf("invalid MCP server name %q", entry)
		}
		return nil
	}
	server, tool, _ := strings.Cut(entry, "/")
	if !mcpServerGrantPattern.MatchString(server) {
		return fmt.Errorf("invalid MCP tool grant %q: server part must be letters, digits, '_' or '-'", entry)
	}
	if !mcpToolNamePattern.MatchString(tool) {
		return fmt.Errorf("invalid MCP tool grant %q: tool part must be letters, digits, '_', '.' or '-', with one slash", entry)
	}
	return nil
}

// rejectWholeAndToolGrant refuses a server that is granted both whole and by
// tool: the two grants would disagree about what the job may call.
func rejectWholeAndToolGrant(names []string) error {
	whole := make(map[string]bool, len(names))
	for _, name := range names {
		if !strings.Contains(name, "/") {
			whole[name] = true
		}
	}
	for _, name := range names {
		server, _, tooled := strings.Cut(name, "/")
		if tooled && whole[server] {
			return fmt.Errorf("MCP server %q is granted both whole and by tool", server)
		}
	}
	return nil
}

// mcpGrantServers returns the distinct servers a normalized grant reaches, in
// grant order. A grant without tool entries returns its input unchanged.
func mcpGrantServers(grants []string) []string {
	seen := make(map[string]bool, len(grants))
	servers := make([]string, 0, len(grants))
	for _, grant := range grants {
		server, _, _ := strings.Cut(grant, "/")
		if seen[server] {
			continue
		}
		seen[server] = true
		servers = append(servers, server)
	}
	return servers
}

// mcpGrantTools maps each server granted by tool to its exact tool names. It
// returns nil when the grant has no tool entries, so whole-server requests
// carry no per-tool field.
func mcpGrantTools(grants []string) map[string][]string {
	var tools map[string][]string
	for _, grant := range grants {
		server, tool, tooled := strings.Cut(grant, "/")
		if !tooled {
			continue
		}
		if tools == nil {
			tools = map[string][]string{}
		}
		tools[server] = append(tools[server], tool)
	}
	return tools
}

func encodeMCPServers(servers []string) string {
	normalized, err := normalizeMCPServers(servers)
	if err != nil {
		return "[]"
	}
	data, err := json.Marshal(normalized)
	if err != nil {
		return "[]"
	}
	return string(data)
}

func decodeMCPServers(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return nil, nil
	}
	var servers []string
	if err := json.Unmarshal([]byte(raw), &servers); err != nil {
		return nil, fmt.Errorf("decode MCP server grant: %w", err)
	}
	return normalizeMCPServers(servers)
}

// buildMCPToolInstructions names the exact server and tool pairs the bridge
// accepts for a job with per-tool grants, in grant order.
func buildMCPToolInstructions(job CronJob) string {
	var b strings.Builder
	b.WriteString("## MCP access\nThis job is approved for MCP tools only. Call the `mcp` tool with `server` and `tool` set to one of these exact pairs (`args` is optional):\n")
	for _, grant := range job.MCPServers {
		server, tool, tooled := strings.Cut(grant, "/")
		if tooled {
			b.WriteString("- server \"" + server + "\", tool \"" + tool + "\"\n")
		}
	}
	b.WriteString("Other tools are not available to this job. Calls with other names, fields or servers are blocked.")
	return b.String()
}
