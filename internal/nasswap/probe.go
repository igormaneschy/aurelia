package nasswap

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Prepare creates the permanent probe directory and the two test files once.
// It refuses to overwrite anything and never removes files.
func Prepare(dir, a, b string) error {
	if err := checkProbeLayout(dir, a, b); err != nil {
		return err
	}
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return fmt.Errorf("create probe directory: %w", err)
	}
	if err := createExclusive(a, "aurelia-swap probe file A\n"); err != nil {
		return err
	}
	return createExclusive(b, "aurelia-swap probe file B\n")
}

// Probe exchanges the two test files, verifies both directions, restores them
// and writes one proof for this boot. It runs only when an operator asks for it.
func Probe(dir, a, b string, k Kernel) (Proof, error) {
	if err := checkProbeLayout(dir, a, b); err != nil {
		return Proof{}, err
	}
	p, err := newProof(dir, k)
	if err != nil {
		return Proof{}, err
	}
	proofFile, err := proofPath(dir, p.BootID)
	if err != nil {
		return Proof{}, err
	}
	if _, err := os.Lstat(proofFile); err == nil {
		return Proof{}, fmt.Errorf("%w: %s", ErrExists, proofFile)
	}
	originalA, originalB, err := readPair(a, b)
	if err != nil {
		return Proof{}, err
	}
	if err := exchangeAndVerify(a, b, originalA, originalB, k); err != nil {
		return Proof{}, err
	}
	return p, writeProof(proofFile, p)
}

func newProof(dir string, k Kernel) (Proof, error) {
	bootID, err := k.BootID()
	if err != nil {
		return Proof{}, fmt.Errorf("read boot id: %w", err)
	}
	release, err := k.Release()
	if err != nil {
		return Proof{}, fmt.Errorf("read kernel release: %w", err)
	}
	tool, err := k.ToolSHA256()
	if err != nil {
		return Proof{}, fmt.Errorf("hash tool: %w", err)
	}
	mount, err := k.MountID(dir)
	if err != nil {
		return Proof{}, fmt.Errorf("mount id of probe directory: %w", err)
	}
	return Proof{
		Version:       proofVersion,
		BootID:        bootID,
		KernelRelease: release,
		ToolSHA256:    tool,
		ProbeMount:    mount,
		Result:        proofResult,
		CreatedUTC:    time.Now().UTC().Format(time.RFC3339),
	}, nil
}

// exchangeAndVerify exchanges, checks the swapped contents, exchanges back and
// checks the originals. A failure after the first exchange is ErrProbeFailed:
// the files may be left exchanged and nothing retries automatically.
func exchangeAndVerify(a, b string, originalA, originalB []byte, k Kernel) error {
	if err := k.Exchange(a, b); err != nil {
		return err
	}
	if err := expectPair(a, b, originalB, originalA); err != nil {
		return fmt.Errorf("%w: exchange did not swap the probe contents: %v", ErrProbeFailed, err)
	}
	if err := k.Exchange(a, b); err != nil {
		return fmt.Errorf("%w: restore exchange failed: %v", ErrProbeFailed, err)
	}
	if err := expectPair(a, b, originalA, originalB); err != nil {
		return fmt.Errorf("%w: %v", ErrProbeFailed, err)
	}
	return nil
}

func checkProbeLayout(dir, a, b string) error {
	if err := validatePaths(dir, a, b); err != nil {
		return err
	}
	if a == b || filepath.Dir(a) != dir || filepath.Dir(b) != dir {
		return fmt.Errorf("%w: probe files must be two distinct direct children of the probe directory", ErrInvalidPath)
	}
	return nil
}

func createExclusive(path, content string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%w: %s", ErrExists, path)
	}
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	if _, err := f.WriteString(content); err != nil {
		_ = f.Close()
		return fmt.Errorf("write %s: %w", path, err)
	}
	return f.Close()
}

func writeProof(path string, p Proof) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("%w: %s", ErrExists, path)
	}
	if err != nil {
		return fmt.Errorf("create proof: %w", err)
	}
	if err := json.NewEncoder(f).Encode(p); err != nil {
		_ = f.Close()
		return fmt.Errorf("write proof: %w", err)
	}
	return f.Close()
}

func readPair(a, b string) ([]byte, []byte, error) {
	ca, err := os.ReadFile(a)
	if err != nil {
		return nil, nil, fmt.Errorf("read probe file A: %w", err)
	}
	cb, err := os.ReadFile(b)
	if err != nil {
		return nil, nil, fmt.Errorf("read probe file B: %w", err)
	}
	return ca, cb, nil
}

func expectPair(a, b string, wantA, wantB []byte) error {
	gotA, gotB, err := readPair(a, b)
	if err != nil {
		return err
	}
	if string(gotA) != string(wantA) || string(gotB) != string(wantB) {
		return fmt.Errorf("probe file contents do not match the expected exchange state")
	}
	return nil
}
