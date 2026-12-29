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

// mcpShortSuffixPattern is the adapter's "short" prefix rule: a trailing "mcp" is dropped.
var mcpShortSuffixPattern = regexp.MustCompile(`(?i)-?mcp$`)

// maxMCPToolGrantLength keeps tool names under the adapter's 64-character display
// limit, where longer names are cut and suffixed with a hash.
const maxMCPToolGrantLength = 63

// reservedMCPNames are Object.prototype keys. A server with such a name could be
// looked up through the prototype chain, so the name is refused everywhere.
var reservedMCPNames = map[string]bool{
	"__proto__": true, "constructor": true, "prototype": true, "toString": true, "valueOf": true,
	"hasOwnProperty": true, "isPrototypeOf": true, "propertyIsEnumerable": true, "toLocaleString": true,
	"__defineGetter__": true, "__defineSetter__": true, "__lookupGetter__": true, "__lookupSetter__": true,
}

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
		if reservedMCPNames[entry] {
			return fmt.Errorf("MCP server name %q is reserved", entry)
		}
		return nil
	}
	server, tool, _ := strings.Cut(entry, "/")
	if !mcpServerGrantPattern.MatchString(server) || reservedMCPNames[server] {
		return fmt.Errorf("invalid MCP tool grant %q: server part must be letters, digits, '_' or '-' and not a reserved name", entry)
	}
	if !mcpToolNamePattern.MatchString(tool) {
		return fmt.Errorf("invalid MCP tool grant %q: tool part must be letters, digits, '_', '.' or '-', with one slash", entry)
	}
	if len(tool) > maxMCPToolGrantLength {
		return fmt.Errorf("invalid MCP tool grant %q: tool part is longer than %d characters", entry, maxMCPToolGrantLength)
	}
	if prefix, ok := displayPrefixOf(server, tool); ok {
		return fmt.Errorf("invalid MCP tool grant %q: tool part starts with %q, the display prefix of server %q; the adapter can resolve that name to another tool. Grant the tool by its name without the prefix", entry, prefix+"_", server)
	}
	return nil
}

// displayPrefixOf reports the adapter's display prefix of server that tool starts with.
// The prefix modes derivable from the server name are "server" (server name), "short"
// (name without a trailing mcp) and "mcp" ("mcp__" + server name). The "none" mode and
// a custom toolPrefix are outside this check; see the limits in the design.
func displayPrefixOf(server, tool string) (string, bool) {
	short := mcpShortSuffixPattern.ReplaceAllString(server, "")
	if short == "" {
		short = "mcp"
	}
	for _, prefix := range []string{server, short, "mcp__" + server} {
		if strings.HasPrefix(tool, prefix+"_") {
			return prefix, true
		}
	}
	return "", false
}

// normalizeJobMCPGrant normalizes a job's grant and applies the job-level rule that
// memory admin cannot be combined with per-tool grants.
func normalizeJobMCPGrant(job CronJob) ([]string, error) {
	servers, err := normalizeMCPServers(job.MCPServers)
	if err != nil {
		return nil, err
	}
	job.MCPServers = servers
	if err := checkToolGrantMemoryAdmin(job); err != nil {
		return nil, err
	}
	return servers, nil
}

// checkToolGrantMemoryAdmin refuses memory admin on a job with per-tool grants. Such a job
// runs only the mcp gateway, so the flag would have no effect and the card would show an
// admin right the job cannot use.
func checkToolGrantMemoryAdmin(job CronJob) error {
	if job.AllowMemoryAdmin && mcpGrantTools(job.MCPServers) != nil {
		return fmt.Errorf("--allow-memory-admin cannot be combined with a per-tool MCP grant: the job runs only the mcp gateway")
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
