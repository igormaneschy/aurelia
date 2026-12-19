package tui

import (
	"os"
	"testing"
)

const liveIPCTestEnv = "AURELIA_LIVE_TEST"

// requireLiveIPC keeps automated tests off real client sockets unless a live
// run is explicitly requested. Live tests must never depend on ~/.../nas.sock
// or a running daemon during normal go test runs.
func requireLiveIPC(t *testing.T) {
	t.Helper()
	if os.Getenv(liveIPCTestEnv) != "1" {
		t.Skipf("live IPC test disabled; set %s=1 to enable", liveIPCTestEnv)
	}
}
