package nasswap

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeKernel answers every boot and mount question from fields, so each test
// can change one fact at a time. realSwap makes Exchange move file contents.
type fakeKernel struct {
	bootID, release, tool        string
	probeMnt, slotMnt, targetMnt uint64
	exchangeErr                  error
	failOnCall                   int
	calls                        int
	realSwap                     bool
}

func newFakeKernel() *fakeKernel {
	return &fakeKernel{
		bootID:   "0b1f7c2e-8a4d-4e2b-9c1a-3f5e6d7c8b9a",
		release:  "6.12.0-fake",
		tool:     "fake-tool-sha",
		probeMnt: 995, slotMnt: 995, targetMnt: 995,
	}
}

func (k *fakeKernel) MountID(path string) (uint64, error) {
	switch {
	case strings.HasSuffix(path, "/probe") || strings.Contains(path, "/probe/"):
		return k.probeMnt, nil
	case strings.HasSuffix(path, "/slot"):
		return k.slotMnt, nil
	default:
		return k.targetMnt, nil
	}
}

func (k *fakeKernel) Exchange(a, b string) error {
	k.calls++
	if k.failOnCall != 0 && k.calls == k.failOnCall {
		return k.exchangeErr
	}
	if k.exchangeErr != nil && k.failOnCall == 0 {
		return k.exchangeErr
	}
	if !k.realSwap {
		return nil
	}
	tmp := a + ".xchg"
	for _, step := range [][2]string{{a, tmp}, {b, a}, {tmp, b}} {
		if err := os.Rename(step[0], step[1]); err != nil {
			return err
		}
	}
	return nil
}

func (k *fakeKernel) BootID() (string, error)     { return k.bootID, nil }
func (k *fakeKernel) Release() (string, error)    { return k.release, nil }
func (k *fakeKernel) ToolSHA256() (string, error) { return k.tool, nil }

// proofFor returns the proof a healthy probe on this fake kernel would write.
func proofFor(k *fakeKernel) Proof {
	return Proof{
		Version: proofVersion, BootID: k.bootID, KernelRelease: k.release,
		ToolSHA256: k.tool, ProbeMount: k.probeMnt, Result: proofResult,
		CreatedUTC: "2026-12-28T10:00:00Z",
	}
}

func writeProofFile(t *testing.T, probeDir string, k *fakeKernel, p Proof) {
	t.Helper()
	path := filepath.Join(probeDir, "proof-"+k.bootID+".json")
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

var errFake = errors.New("fake failure")
