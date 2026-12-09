package cron

import (
	"os"
	"path/filepath"
	"testing"
)

func writeMCPConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mcp.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadMCPConfigAndResolveGrant(t *testing.T) {
	t.Parallel()

	path := writeMCPConfig(t, `{
		"mcpServers": {
			"notebooklm": {"command": "notebooklm-mcp", "args": ["serve"]},
			"vault": {"command": "vaultwarden-agent", "args": ["serve"]}
		}
	}`)
	available, err := loadMCPConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(available) != 2 {
		t.Fatalf("servers = %d, want 2", len(available))
	}

	names, hash, err := resolveMCPGrant([]string{"notebooklm"}, available)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 1 || names[0] != "notebooklm" {
		t.Fatalf("names = %v", names)
	}
	if len(hash) != 64 {
		t.Fatalf("hash = %q, want 64 hex chars", hash)
	}

	allNames, allHash, err := resolveMCPGrant([]string{"*"}, available)
	if err != nil {
		t.Fatal(err)
	}
	if len(allNames) != 2 {
		t.Fatalf("wildcard names = %v", allNames)
	}
	if allHash == hash {
		t.Fatal("wildcard and single-server grants produced the same hash")
	}

	if _, _, err := resolveMCPGrant([]string{"missing"}, available); err == nil {
		t.Fatal("missing server resolved")
	}
}

func TestMCPConfigHashChangesWithAllowedServerEntry(t *testing.T) {
	t.Parallel()

	path := writeMCPConfig(t, `{"mcpServers": {"notebooklm": {"command": "a"}, "vault": {"command": "b"}}}`)
	available, err := loadMCPConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	_, first, err := resolveMCPGrant([]string{"notebooklm"}, available)
	if err != nil {
		t.Fatal(err)
	}

	path = writeMCPConfig(t, `{"mcpServers": {"notebooklm": {"command": "a"}, "vault": {"command": "changed"}}}`)
	available, err = loadMCPConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	_, second, err := resolveMCPGrant([]string{"notebooklm"}, available)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatal("changing an unallowed server invalidated the allowed server hash")
	}

	path = writeMCPConfig(t, `{"mcpServers": {"notebooklm": {"command": "changed"}, "vault": {"command": "changed"}}}`)
	available, err = loadMCPConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	_, third, err := resolveMCPGrant([]string{"notebooklm"}, available)
	if err != nil {
		t.Fatal(err)
	}
	if first == third {
		t.Fatal("changing the allowed server entry did not change the hash")
	}
}

func TestLoadMCPConfigFailsClosed(t *testing.T) {
	t.Parallel()

	if _, err := loadMCPConfig(""); err == nil {
		t.Fatal("empty path succeeded")
	}
	if _, err := loadMCPConfig(filepath.Join(t.TempDir(), "missing.json")); err == nil {
		t.Fatal("missing file succeeded")
	}
	path := writeMCPConfig(t, `{"mcpServers": {"broken": "not-an-object"}}`)
	available, err := loadMCPConfig(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if _, _, err := resolveMCPGrant([]string{"broken"}, available); err == nil {
		t.Fatal("invalid server entry was accepted")
	}
}
