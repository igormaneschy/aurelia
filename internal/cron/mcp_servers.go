package cron

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

const mcpServerWildcard = "*"

// NormalizeMCPServers exposes the grant normalization used by service and
// scheduled-agent registration.
func NormalizeMCPServers(servers []string) ([]string, error) {
	return normalizeMCPServers(servers)
}

// normalizeMCPServers trims, deduplicates and sorts a server grant. The
// wildcard is exclusive: either a job grants every configured server or it
// names specific servers, never both.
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
		if strings.ContainsAny(name, " \t\r\n,") {
			return nil, fmt.Errorf("invalid MCP server name %q", name)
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
	sort.Strings(names)
	return names, nil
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
