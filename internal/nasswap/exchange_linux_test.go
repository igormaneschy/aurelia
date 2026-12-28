//go:build linux

package nasswap

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Real kernel exercise, Linux only: probe and swap on the local filesystem.
// It proves RENAME_EXCHANGE locally; it does not prove the NAS.
func TestLinuxKernelProbeThenSwapOnRealFiles(t *testing.T) {
	root := t.TempDir()
	probe := filepath.Join(root, "probe")
	a, b := filepath.Join(probe, "a"), filepath.Join(probe, "b")
	k := NewKernel()
	if err := Prepare(probe, a, b); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if _, err := Probe(probe, a, b, k); errors.Is(err, ErrUnsupported) {
		t.Skipf("local filesystem does not support RENAME_EXCHANGE: %v", err)
	} else if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	slot, target := filepath.Join(root, "slot"), filepath.Join(root, "target")
	writeFile(t, slot, contentSlot)
	writeFile(t, target, contentTarget)
	req := Request{Slot: slot, Target: target, ProbeDir: probe,
		SlotSHA256: sha256Hex([]byte(contentSlot)), TargetSHA256: sha256Hex([]byte(contentTarget))}
	if err := Swap(req, k); err != nil {
		t.Fatalf("Swap: %v", err)
	}
	assertContent(t, target, contentSlot)
	assertContent(t, slot, contentTarget)
	if _, err := os.Stat(a); err != nil {
		t.Fatalf("probe files must stay in place: %v", err)
	}
}
