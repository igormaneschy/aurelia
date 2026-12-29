package cron

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sort"
)

type mcpConfigFile struct {
	MCPServers map[string]json.RawMessage `json:"mcpServers"`
}

// loadMCPConfig reads the daemon's mcp.json. A job with an MCP grant fails
// closed when the file is missing or unreadable: approval without a verifiable
// configuration is not a grant.
func loadMCPConfig(configPath string) (map[string]json.RawMessage, error) {
	if configPath == "" {
		return nil, fmt.Errorf("MCP configuration path is not configured")
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		return nil, fmt.Errorf("read MCP configuration %q: %w", configPath, err)
	}
	var cfg mcpConfigFile
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse MCP configuration %q: %w", configPath, err)
	}
	if cfg.MCPServers == nil {
		return map[string]json.RawMessage{}, nil
	}
	return cfg.MCPServers, nil
}

// resolveMCPGrant expands the job's server grant against the current
// configuration and returns the effective server names plus a deterministic
// hash of their entries. The wildcard is exclusive and expands to every
// configured server.
func resolveMCPGrant(requested []string, available map[string]json.RawMessage) ([]string, string, error) {
	normalized, err := normalizeMCPServers(requested)
	if err != nil {
		return nil, "", fmt.Errorf("invalid MCP server grant: %w", err)
	}
	if len(normalized) == 0 {
		return nil, "", fmt.Errorf("MCP server grant is empty")
	}

	var names []string
	if normalized[0] == mcpServerWildcard {
		for name := range available {
			names = append(names, name)
		}
		sort.Strings(names)
		if len(names) == 0 {
			return nil, "", fmt.Errorf("MCP grant requests all servers but none are configured")
		}
	} else {
		names = mcpGrantServers(normalized)
		for _, name := range names {
			if _, ok := available[name]; !ok {
				return nil, "", fmt.Errorf("MCP server %q is not configured", name)
			}
		}
	}

	selected := make(map[string]any, len(names))
	for _, name := range names {
		var entry map[string]any
		if err := json.Unmarshal(available[name], &entry); err != nil {
			return nil, "", fmt.Errorf("parse MCP server %q configuration: %w", name, err)
		}
		if entry == nil {
			return nil, "", fmt.Errorf("MCP server %q configuration must be an object", name)
		}
		selected[name] = entry
	}

	payload, err := json.Marshal(struct {
		Version int            `json:"version"`
		Servers map[string]any `json:"servers"`
	}{Version: 1, Servers: selected})
	if err != nil {
		return nil, "", fmt.Errorf("encode MCP grant: %w", err)
	}
	sum := sha256.Sum256(payload)
	return names, hex.EncodeToString(sum[:]), nil
}
