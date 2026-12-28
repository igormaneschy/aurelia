package nasswap

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	contentSlot   = "new-binary-bytes"
	contentTarget = "old-binary-bytes"
)

type fixture struct {
	slot, target, probe string
	req                 Request
	kernel              *fakeKernel
}

// newFixture builds slot, target and a probe directory inside one temp tree,
// and writes a valid proof for the fake kernel unless the test removes it.
func newFixture(t *testing.T) fixture {
	t.Helper()
	dir := t.TempDir()
	f := fixture{
		slot:   filepath.Join(dir, "slot"),
		target: filepath.Join(dir, "target"),
		probe:  filepath.Join(dir, "probe"),
		kernel: newFakeKernel(),
	}
	if err := os.Mkdir(f.probe, 0o700); err != nil {
		t.Fatal(err)
	}
	writeFile(t, f.slot, contentSlot)
	writeFile(t, f.target, contentTarget)
	writeProofFile(t, f.probe, f.kernel, proofFor(f.kernel))
	f.req = Request{
		Slot: f.slot, Target: f.target, ProbeDir: f.probe,
		SlotSHA256:   sha256Hex([]byte(contentSlot)),
		TargetSHA256: sha256Hex([]byte(contentTarget)),
	}
	return f
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func assertRefused(t *testing.T, k *fakeKernel, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("error = %v, want %v", err, want)
	}
	if k.calls != 0 {
		t.Fatalf("exchange called %d times on refusal; want 0", k.calls)
	}
}

func assertContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("%s content changed to %q", path, got)
	}
}

func TestSwapExchangesOnceWhenProofAndDigestsHold(t *testing.T) {
	f := newFixture(t)
	if err := Swap(f.req, f.kernel); err != nil {
		t.Fatalf("Swap: %v", err)
	}
	if f.kernel.calls != 1 {
		t.Fatalf("exchange calls = %d, want 1", f.kernel.calls)
	}
}

func TestSwapRefusesWithoutProofAndDoesNotExchange(t *testing.T) {
	f := newFixture(t)
	if err := os.Remove(filepath.Join(f.probe, "proof-"+f.kernel.bootID+".json")); err != nil {
		t.Fatal(err)
	}
	assertRefused(t, f.kernel, Swap(f.req, f.kernel), ErrProofMissing)
	if ExitCode(ErrProofMissing) != ExitProofMissing {
		t.Fatalf("exit code for missing proof is not %d", ExitProofMissing)
	}
}

func TestSwapRefusesInvalidProofVariants(t *testing.T) {
	cases := map[string]func(p *Proof){
		"boot id from another boot": func(p *Proof) { p.BootID = "11111111-2222-4333-8444-555555555555" },
		"other kernel release":      func(p *Proof) { p.KernelRelease = "5.15.0" },
		"other tool build":          func(p *Proof) { p.ToolSHA256 = "other" },
		"result not supported":      func(p *Proof) { p.Result = "unsupported" },
		"other schema version":      func(p *Proof) { p.Version = 2 },
		"probe mount differs":       func(p *Proof) { p.ProbeMount = 54 },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			p := proofFor(f.kernel)
			mutate(&p)
			writeProofFile(t, f.probe, f.kernel, p)
			assertRefused(t, f.kernel, Swap(f.req, f.kernel), ErrProofInvalid)
		})
	}
}

func TestSwapRefusesMalformedProofFiles(t *testing.T) {
	bodies := map[string]string{
		"not json":      "{not json",
		"unknown field": `{"version":1,"boot_id":"x","extra":true}`,
		"trailing data": `{"version":1}{"version":1}`,
		"oversized":     "{\"pad\":\"" + strings.Repeat("a", maxProofBytes) + "\"}",
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			path := filepath.Join(f.probe, "proof-"+f.kernel.bootID+".json")
			writeFile(t, path, body)
			assertRefused(t, f.kernel, Swap(f.req, f.kernel), ErrProofInvalid)
		})
	}
}

func TestSwapRefusesProofWhenBootIDIsNotAUUID(t *testing.T) {
	f := newFixture(t)
	f.kernel.bootID = "../../etc/passwd"
	assertRefused(t, f.kernel, Swap(f.req, f.kernel), ErrProofInvalid)
}

func TestSwapRejectsRelativeEmptyVariableAndTraversalPaths(t *testing.T) {
	bad := map[string]string{
		"relative": "slot/aurelia.slot",
		"empty":    "",
		"variable": "$HOME/backups/aurelia.slot",
		"dot-dot":  "/home/u/backups/../aurelia.slot",
		"space":    "/home/u/backups/a slot",
		"trailing": "/home/u/backups/slot/",
	}
	for name, path := range bad {
		t.Run("slot-"+name, func(t *testing.T) {
			f := newFixture(t)
			f.req.Slot = path
			assertRefused(t, f.kernel, Swap(f.req, f.kernel), ErrInvalidPath)
		})
		t.Run("probe-"+name, func(t *testing.T) {
			f := newFixture(t)
			f.req.ProbeDir = path
			assertRefused(t, f.kernel, Swap(f.req, f.kernel), ErrInvalidPath)
		})
	}
}

func TestSwapRefusesMalformedDigests(t *testing.T) {
	f := newFixture(t)
	f.req.SlotSHA256 = strings.ToUpper(f.req.SlotSHA256)
	assertRefused(t, f.kernel, Swap(f.req, f.kernel), ErrInvalidDigest)
}

func TestSwapRefusesMissingTargetWithoutExchange(t *testing.T) {
	f := newFixture(t)
	if err := os.Remove(f.target); err != nil {
		t.Fatal(err)
	}
	assertRefused(t, f.kernel, Swap(f.req, f.kernel), ErrTargetMissing)
}

func TestSwapRefusesSymlinkTarget(t *testing.T) {
	f := newFixture(t)
	real := f.target + ".real"
	writeFile(t, real, contentTarget)
	if err := os.Remove(f.target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, f.target); err != nil {
		t.Fatal(err)
	}
	assertRefused(t, f.kernel, Swap(f.req, f.kernel), ErrNotRegular)
}

func TestSwapRefusesDifferentMountsWithoutExchange(t *testing.T) {
	f := newFixture(t)
	f.kernel.targetMnt = 54
	assertRefused(t, f.kernel, Swap(f.req, f.kernel), ErrMountMismatch)
}

func TestSwapLeavesTargetIntactWhenSlotDigestDiffers(t *testing.T) {
	f := newFixture(t)
	f.req.SlotSHA256 = sha256Hex([]byte("other-bytes"))
	assertRefused(t, f.kernel, Swap(f.req, f.kernel), ErrDigestMismatch)
	assertContent(t, f.target, contentTarget)
}

func TestSwapLeavesTargetIntactWhenTargetDigestDiffers(t *testing.T) {
	f := newFixture(t)
	f.req.TargetSHA256 = sha256Hex([]byte("installed-differs"))
	assertRefused(t, f.kernel, Swap(f.req, f.kernel), ErrDigestMismatch)
	assertContent(t, f.target, contentTarget)
}

func TestSwapPropagatesUnsupportedExchangeWithItsExitCode(t *testing.T) {
	f := newFixture(t)
	f.kernel.exchangeErr = ErrUnsupported
	err := Swap(f.req, f.kernel)
	if !errors.Is(err, ErrUnsupported) || ExitCode(err) != ExitUnsupported {
		t.Fatalf("err = %v (exit %d), want ErrUnsupported with exit %d", err, ExitCode(err), ExitUnsupported)
	}
}

func TestSwapReportsKernelFailureAsExchangeError(t *testing.T) {
	f := newFixture(t)
	f.kernel.exchangeErr = errFake
	err := Swap(f.req, f.kernel)
	if ExitCode(err) != ExitExchangeFailed {
		t.Fatalf("exit = %d (%v), want %d", ExitCode(err), err, ExitExchangeFailed)
	}
}

func TestExitCodeIsZeroOnlyWithoutError(t *testing.T) {
	if got := ExitCode(nil); got != ExitOK {
		t.Fatalf("ExitCode(nil) = %d, want %d", got, ExitOK)
	}
}
