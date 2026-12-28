package nasswap

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type probeFixture struct {
	dir, a, b string
	kernel    *fakeKernel
}

func newProbeFixture(t *testing.T) probeFixture {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "probe")
	f := probeFixture{dir: dir, a: filepath.Join(dir, "a"), b: filepath.Join(dir, "b"), kernel: newFakeKernel()}
	f.kernel.realSwap = true
	if err := Prepare(dir, f.a, f.b); err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	return f
}

func TestPrepareCreatesTwoPermanentFiles(t *testing.T) {
	f := newProbeFixture(t)
	assertContent(t, f.a, "aurelia-swap probe file A\n")
	assertContent(t, f.b, "aurelia-swap probe file B\n")
}

func TestPrepareNeverOverwritesExistingFiles(t *testing.T) {
	f := newProbeFixture(t)
	assertContent(t, f.a, "aurelia-swap probe file A\n")
	if err := Prepare(f.dir, f.a, f.b); !errors.Is(err, ErrExists) {
		t.Fatalf("second Prepare error = %v, want ErrExists", err)
	}
	assertContent(t, f.a, "aurelia-swap probe file A\n")
}

func TestPrepareRejectsFilesOutsideTheProbeDirectory(t *testing.T) {
	f := newProbeFixture(t)
	outside := filepath.Join(filepath.Dir(f.dir), "a")
	if err := Prepare(f.dir, outside, f.b); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("error = %v, want ErrInvalidPath", err)
	}
}

func TestProbeExchangesRestoresAndWritesProofForThisBoot(t *testing.T) {
	f := newProbeFixture(t)
	p, err := Probe(f.dir, f.a, f.b, f.kernel)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if f.kernel.calls != 2 {
		t.Fatalf("exchange calls = %d, want 2 (swap and restore)", f.kernel.calls)
	}
	assertContent(t, f.a, "aurelia-swap probe file A\n")
	assertContent(t, f.b, "aurelia-swap probe file B\n")
	if p.Result != proofResult || p.BootID != f.kernel.bootID {
		t.Fatalf("proof = %+v, want supported proof for this boot", p)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "proof-"+f.kernel.bootID+".json")); err != nil {
		t.Fatalf("proof file missing: %v", err)
	}
}

func TestProbeRefusesSecondRunInSameBootWithoutTouchingFiles(t *testing.T) {
	f := newProbeFixture(t)
	if _, err := Probe(f.dir, f.a, f.b, f.kernel); err != nil {
		t.Fatalf("first Probe: %v", err)
	}
	calls := f.kernel.calls
	if _, err := Probe(f.dir, f.a, f.b, f.kernel); !errors.Is(err, ErrExists) {
		t.Fatalf("second Probe error = %v, want ErrExists", err)
	}
	if f.kernel.calls != calls {
		t.Fatal("second probe exchanged files before refusing")
	}
}

func TestProbeWithoutKernelSupportWritesNoProofAndKeepsFiles(t *testing.T) {
	f := newProbeFixture(t)
	f.kernel.exchangeErr = ErrUnsupported
	if _, err := Probe(f.dir, f.a, f.b, f.kernel); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("error = %v, want ErrUnsupported", err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "proof-"+f.kernel.bootID+".json")); !os.IsNotExist(err) {
		t.Fatalf("proof written for an unsupported kernel: %v", err)
	}
	assertContent(t, f.a, "aurelia-swap probe file A\n")
}

func TestProbeReportsUnknownStateWhenRestoreExchangeFails(t *testing.T) {
	f := newProbeFixture(t)
	f.kernel.failOnCall = 2
	f.kernel.exchangeErr = errFake
	if _, err := Probe(f.dir, f.a, f.b, f.kernel); !errors.Is(err, ErrProbeFailed) {
		t.Fatalf("error = %v, want ErrProbeFailed", err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "proof-"+f.kernel.bootID+".json")); !os.IsNotExist(err) {
		t.Fatal("proof written after a failed restore")
	}
}

func TestProbeThenSwapUsesTheProofForTheSameBoot(t *testing.T) {
	f := newProbeFixture(t)
	if _, err := Probe(f.dir, f.a, f.b, f.kernel); err != nil {
		t.Fatalf("Probe: %v", err)
	}
	root := filepath.Dir(f.dir)
	slot := filepath.Join(root, "slot")
	target := filepath.Join(root, "target")
	writeFile(t, slot, contentSlot)
	writeFile(t, target, contentTarget)
	req := Request{Slot: slot, Target: target, ProbeDir: f.dir,
		SlotSHA256: sha256Hex([]byte(contentSlot)), TargetSHA256: sha256Hex([]byte(contentTarget))}
	f.kernel.realSwap = false
	if err := Swap(req, f.kernel); err != nil {
		t.Fatalf("Swap with probe proof: %v", err)
	}
}
