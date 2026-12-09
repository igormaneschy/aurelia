package cron

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"

	"github.com/igormaneschy/aurelia/internal/bridge"
)

// approvalRequestPolicy is the security-relevant projection of a dispatch
// request that a human reviews. It deliberately excludes the assembled system
// prompt (persona, agent prompt, global memory): that content changes on its
// own and is not part of the authorized definition or effective permissions.
type approvalRequestPolicy struct {
	Version         int                    `json:"version"`
	Command         string                 `json:"command"`
	Prompt          string                 `json:"prompt"`
	Provider        string                 `json:"provider,omitempty"`
	Model           string                 `json:"model,omitempty"`
	Cwd             string                 `json:"cwd,omitempty"`
	AllowedTools    []string               `json:"allowed_tools"`
	DisallowedTools []string               `json:"disallowed_tools,omitempty"`
	Security        bridge.SecurityContext `json:"security"`
}

// approvalRequestFingerprint binds the dispatched prompt, model and effective
// permissions, not the changing behavior of external extensions, the
// filesystem, remote services, or daemon persona/memory.
func approvalRequestFingerprint(request bridge.Request) (string, error) {
	if request.Command != "query" || request.Options.Security == nil || !request.Options.Security.Enabled || len(request.Options.AllowedTools) == 0 {
		return "", fmt.Errorf("cron approval requires a query with enabled security and an explicit tool allowlist")
	}
	security := *request.Options.Security
	security.RequestID = ""
	policy := approvalRequestPolicy{
		Version:         2,
		Command:         request.Command,
		Prompt:          request.Prompt,
		Provider:        request.Options.Provider,
		Model:           request.Options.Model,
		Cwd:             request.Options.Cwd,
		AllowedTools:    append([]string(nil), request.Options.AllowedTools...),
		DisallowedTools: append([]string(nil), request.Options.DisallowedTools...),
		Security:        security,
	}
	encoded, err := json.Marshal(policy)
	if err != nil {
		return "", fmt.Errorf("encode cron approval request: %w", err)
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}
