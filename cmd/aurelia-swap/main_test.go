package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/nasswap"
)

func runCapture(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestRunWithoutArgumentsPrintsUsageOnlyToStderr(t *testing.T) {
	code, out, errOut := runCapture()
	if code != nasswap.ExitUsage {
		t.Fatalf("exit = %d, want %d", code, nasswap.ExitUsage)
	}
	if out != "" || !strings.Contains(errOut, "usage:") {
		t.Fatalf("stdout = %q, stderr = %q; want empty stdout and usage on stderr", out, errOut)
	}
}

func TestRunRefusalPrintsNothingOnStdout(t *testing.T) {
	code, out, errOut := runCapture("prepare", "relative/dir", "relative/a", "relative/b")
	if code != nasswap.ExitUsage {
		t.Fatalf("exit = %d, want %d for a relative path", code, nasswap.ExitUsage)
	}
	if out != "" || !strings.Contains(errOut, "refused") {
		t.Fatalf("stdout = %q, stderr = %q; a refusal must not print success", out, errOut)
	}
}

func TestRunSwapWithMalformedDigestIsRefusedWithoutStdout(t *testing.T) {
	code, out, errOut := runCapture("swap", "/b/slot", "/b/target", "NOT-HEX", "NOT-HEX", "--probe-dir", "/c/probe")
	if code != nasswap.ExitUsage || out != "" || !strings.Contains(errOut, "refused") {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q; want refusal with exit %d and empty stdout", code, out, errOut, nasswap.ExitUsage)
	}
}

func TestRunPrepareSuccessPrintsOnlyOnStdout(t *testing.T) {
	dir := t.TempDir() + "/probe"
	code, out, errOut := runCapture("prepare", dir, dir+"/a", dir+"/b")
	if code != nasswap.ExitOK || errOut != "" || !strings.Contains(out, "prepared") {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q; want success on stdout only", code, out, errOut)
	}
}

func TestRunCheckWithMalformedDigestIsRefusedWithoutStdout(t *testing.T) {
	code, out, errOut := runCapture("check", "/b/slot", "/b/target", "NOT-HEX", "NOT-HEX", "--probe-dir", "/c/probe")
	if code != nasswap.ExitUsage || out != "" || !strings.Contains(errOut, "refused") {
		t.Fatalf("exit = %d, stdout = %q, stderr = %q; want refusal with empty stdout", code, out, errOut)
	}
}
