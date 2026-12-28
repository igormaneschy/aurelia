package nasswap

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSwapRefusesProofWithAnyTokenAfterTheDocument(t *testing.T) {
	suffixes := map[string]string{"stray closing brace": "}", "stray closing bracket": "]", "second object": "{}"}
	for name, suffix := range suffixes {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			raw, err := json.Marshal(proofFor(f.kernel))
			if err != nil {
				t.Fatal(err)
			}
			writeFile(t, filepath.Join(f.probe, "proof-"+f.kernel.bootID+".json"), string(raw)+suffix)
			assertRefused(t, f.kernel, Swap(f.req, f.kernel), ErrProofInvalid)
		})
	}
}

func TestSwapAcceptsProofFollowedByWhitespaceOnly(t *testing.T) {
	f := newFixture(t)
	raw, err := json.Marshal(proofFor(f.kernel))
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(f.probe, "proof-"+f.kernel.bootID+".json"), string(raw)+"\n")
	if err := Swap(f.req, f.kernel); err != nil {
		t.Fatalf("Swap with a trailing newline: %v", err)
	}
}

func TestSwapRefusesProbeDirectoryEqualToSlotOrTargetDirectory(t *testing.T) {
	cases := map[string]func(f fixture) string{
		"slot directory":   func(f fixture) string { return filepath.Dir(f.slot) },
		"target directory": func(f fixture) string { return filepath.Dir(f.target) },
		"slot path":        func(f fixture) string { return f.slot },
	}
	for name, probeOf := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.req.ProbeDir = probeOf(f)
			assertRefused(t, f.kernel, Swap(f.req, f.kernel), ErrInvalidPath)
		})
	}
}

func TestVerifyChecksEverythingAndExchangesNothing(t *testing.T) {
	f := newFixture(t)
	if err := Verify(f.req, f.kernel); err != nil {
		t.Fatalf("Verify with a valid proof: %v", err)
	}
	if f.kernel.calls != 0 {
		t.Fatalf("Verify exchanged %d times; want 0", f.kernel.calls)
	}
	assertContent(t, f.target, contentTarget)
}

func TestVerifyRefusesMissingProofWithoutExchange(t *testing.T) {
	f := newFixture(t)
	if err := os.Remove(filepath.Join(f.probe, "proof-"+f.kernel.bootID+".json")); err != nil {
		t.Fatal(err)
	}
	assertRefused(t, f.kernel, Verify(f.req, f.kernel), ErrProofMissing)
}

func TestProbeReportsProbeFailedWhenExchangeDoesNotSwap(t *testing.T) {
	f := newProbeFixture(t)
	f.kernel.realSwap = false // Exchange reports success but moves nothing
	if _, err := Probe(f.dir, f.a, f.b, f.kernel); !errors.Is(err, ErrProbeFailed) {
		t.Fatalf("error = %v, want ErrProbeFailed", err)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "proof-"+f.kernel.bootID+".json")); !os.IsNotExist(err) {
		t.Fatal("proof written although the exchange did not swap the probe contents")
	}
	if ExitCode(ErrProbeFailed) != ExitProbeFailed {
		t.Fatalf("ErrProbeFailed exit code is not %d", ExitProbeFailed)
	}
}
