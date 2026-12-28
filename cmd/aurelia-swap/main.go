// Command aurelia-swap is the NAS-side atomic swap utility (design D13). It has
// three explicit operations: prepare and probe (operator-run only) and swap
// (refuses unless a probe proof for this boot, kernel, tool and mount exists).
// Success is written to stdout only; every refusal goes to stderr with its exit code.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/igormaneschy/aurelia/internal/nasswap"
)

const usage = "usage:\n" +
	"  aurelia-swap prepare <probe-dir> <probe-file-a> <probe-file-b>\n" +
	"  aurelia-swap probe <probe-dir> <probe-file-a> <probe-file-b>\n" +
	"  aurelia-swap check <slot-abs> <target-abs> <slot-sha256> <target-sha256> --probe-dir <probe-dir>\n" +
	"  aurelia-swap swap <slot-abs> <target-abs> <slot-sha256> <target-sha256> --probe-dir <probe-dir>"

var errUsage = errors.New("unknown or malformed arguments")

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	msg, err := dispatch(args, nasswap.NewKernel())
	if errors.Is(err, errUsage) {
		_, _ = fmt.Fprintln(stderr, usage)
		return nasswap.ExitUsage
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "aurelia-swap: refused: %v\n", err)
		return nasswap.ExitCode(err)
	}
	_, _ = fmt.Fprintln(stdout, msg)
	return nasswap.ExitOK
}

// dispatch runs one operation and returns its success message only when it succeeded.
func dispatch(args []string, kernel nasswap.Kernel) (string, error) {
	switch {
	case len(args) == 4 && args[0] == "prepare":
		if err := nasswap.Prepare(args[1], args[2], args[3]); err != nil {
			return "", err
		}
		return "aurelia-swap: probe files prepared (existing files were not touched)", nil
	case len(args) == 4 && args[0] == "probe":
		if _, err := nasswap.Probe(args[1], args[2], args[3], kernel); err != nil {
			return "", err
		}
		return "aurelia-swap: probe proof written for this boot", nil
	case len(args) == 7 && (args[0] == "swap" || args[0] == "check") && args[5] == "--probe-dir":
		req := nasswap.Request{Slot: args[1], Target: args[2], SlotSHA256: args[3], TargetSHA256: args[4], ProbeDir: args[6]}
		if args[0] == "check" {
			if err := nasswap.Verify(req, kernel); err != nil {
				return "", err
			}
			return "aurelia-swap: probe proof and digests verified; nothing exchanged", nil
		}
		if err := nasswap.Swap(req, kernel); err != nil {
			return "", err
		}
		return "aurelia-swap: exchanged slot and target", nil
	}
	return "", errUsage
}
