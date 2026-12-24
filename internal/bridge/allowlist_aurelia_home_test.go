package bridge

import "testing"

// The agent's cron CLI resolves its instance root from AURELIA_HOME. If the
// bridge drops it, a non-default daemon root splits the CLI and the daemon
// across two cron.db files.
func TestAllowlistEnvKeepsAureliaHomeForCronCLI(t *testing.T) {
	const want = "AURELIA_HOME=/srv/aurelia-staging"
	t.Setenv("AURELIA_HOME", "/srv/aurelia-staging")

	for _, kv := range AllowlistEnv("AURELIA_HOME") {
		if kv == want {
			return
		}
	}
	t.Fatalf("AllowlistEnv dropped %q", want)
}
