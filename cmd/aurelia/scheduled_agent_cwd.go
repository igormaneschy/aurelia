package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// scheduledAgentCwd resolves an agent's cwd for registration. It drops the
// backticks, quotes and spaces that validateCronCwd also drops, and makes a
// relative path absolute from the daemon's working directory (filepath.Abs, as
// validateCronCwd does). It also expands "~" and "~/" to the home folder, which
// execution does NOT do: validateCronCwd only runs filepath.Abs, so a cwd still
// written as "~" at dispatch resolves under the daemon's directory. If that path
// does not exist the job runs without filesystem tools. An empty cwd stays empty.
// The cron service validates the result at creation.
func scheduledAgentCwd(raw string) (string, error) {
	cwd := strings.TrimSpace(strings.Trim(raw, "`\""))
	if cwd == "" {
		return "", nil
	}
	if cwd == "~" || strings.HasPrefix(cwd, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("expand ~ in cwd %q: %w", cwd, err)
		}
		cwd = filepath.Join(home, cwd[1:])
	}
	abs, err := filepath.Abs(cwd)
	if err != nil {
		return "", fmt.Errorf("resolve cwd %q: %w", cwd, err)
	}
	return abs, nil
}

// scheduledCwdUnchanged reports whether a stored job's cwd still matches the
// agent's definition, as written or as resolved. A re-sync keeps such a cwd
// exactly as stored, so an approved job is not redefined by this change.
func scheduledCwdUnchanged(stored, raw, resolved string) bool {
	return stored == raw || stored == resolved
}
