package cron

import (
	"fmt"
	"strings"

	"github.com/igormaneschy/aurelia/internal/bridge"
)

// constrainCronTools denies dynamic MCP tools until their effects can be
// enumerated and reviewed; the bridge otherwise adds its MCP proxy implicitly.
func constrainCronTools(opts *bridge.RequestOptions) error {
	known := map[string]bool{
		"read": true, "write": true, "edit": true, "bash": true,
		"grep": true, "glob": true, "find": true, "ls": true, "list": true,
		"websearch": true, "websearchpremium": true, "webfetch": true,
		"web_search": true, "web_search_premium": true,
		"code_search": true, "fetch_content": true, "get_search_content": true,
	}
	for _, tool := range opts.AllowedTools {
		if !known[strings.ToLower(strings.TrimSpace(tool))] {
			return fmt.Errorf("cron tool %q cannot be reviewed: only built-in and web tools are supported", tool)
		}
	}
	opts.DisallowedTools = append(opts.DisallowedTools, "mcp", "mcpScript")
	return nil
}
