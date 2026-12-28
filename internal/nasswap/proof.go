package nasswap

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

const (
	proofVersion  = 1
	proofResult   = "supported"
	maxProofBytes = 4096
)

var bootIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Proof is written by the explicit probe and read by swap. It binds the
// result to one boot, one kernel release, one build of this tool and the mount
// that holds the probe files.
type Proof struct {
	Version       int    `json:"version"`
	BootID        string `json:"boot_id"`
	KernelRelease string `json:"kernel_release"`
	ToolSHA256    string `json:"tool_sha256"`
	ProbeMount    uint64 `json:"probe_mount_id"`
	Result        string `json:"result"`
	CreatedUTC    string `json:"created_utc"`
}

// proofPath is the only proof location swap reads: the file name is derived
// from the kernel's boot id, never from caller text.
func proofPath(probeDir, bootID string) (string, error) {
	if !bootIDPattern.MatchString(bootID) {
		return "", fmt.Errorf("%w: boot id is not a UUID", ErrProofInvalid)
	}
	return filepath.Join(probeDir, "proof-"+bootID+".json"), nil
}

// checkProof fails closed: a missing file is ErrProofMissing; any other
// difference is ErrProofInvalid and names the field that differs.
func checkProof(req Request, k Kernel) error {
	bootID, err := k.BootID()
	if err != nil {
		return fmt.Errorf("read boot id: %w", err)
	}
	path, err := proofPath(req.ProbeDir, bootID)
	if err != nil {
		return err
	}
	raw, err := readBounded(path)
	if err != nil {
		return err
	}
	p, err := decodeProof(raw)
	if err != nil {
		return err
	}
	if err := compareProof(p, k, bootID); err != nil {
		return err
	}
	return checkMounts(p.ProbeMount, req, k)
}

func readBounded(path string) ([]byte, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: %s", ErrProofMissing, path)
	}
	if err != nil {
		return nil, fmt.Errorf("open proof: %w", err)
	}
	defer func() { _ = f.Close() }() // read-only handle
	raw, err := io.ReadAll(io.LimitReader(f, maxProofBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read proof: %w", err)
	}
	if len(raw) > maxProofBytes {
		return nil, fmt.Errorf("%w: larger than %d bytes", ErrProofInvalid, maxProofBytes)
	}
	return raw, nil
}

func decodeProof(raw []byte) (Proof, error) {
	var p Proof
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return Proof{}, fmt.Errorf("%w: %v", ErrProofInvalid, err)
	}
	// The document must end here: any further token, including a stray } or ], is trailing data.
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Proof{}, fmt.Errorf("%w: trailing data", ErrProofInvalid)
	}
	return p, nil
}

func compareProof(p Proof, k Kernel, bootID string) error {
	release, err := k.Release()
	if err != nil {
		return fmt.Errorf("read kernel release: %w", err)
	}
	tool, err := k.ToolSHA256()
	if err != nil {
		return fmt.Errorf("hash tool: %w", err)
	}
	switch {
	case p.Version != proofVersion:
		return invalid("version")
	case p.BootID != bootID:
		return invalid("boot_id")
	case p.KernelRelease != release:
		return invalid("kernel_release")
	case p.ToolSHA256 != tool:
		return invalid("tool_sha256")
	case p.Result != proofResult:
		return invalid("result")
	}
	return nil
}

func checkMounts(expected uint64, req Request, k Kernel) error {
	probeMount, err := k.MountID(req.ProbeDir)
	if err != nil {
		return fmt.Errorf("mount id of probe directory: %w", err)
	}
	slotMount, err := k.MountID(req.Slot)
	if err != nil {
		return fmt.Errorf("mount id of slot: %w", err)
	}
	targetMount, err := k.MountID(req.Target)
	if err != nil {
		return fmt.Errorf("mount id of target: %w", err)
	}
	switch {
	case expected != probeMount:
		return invalid("probe_mount_id")
	case probeMount != slotMount || slotMount != targetMount:
		return fmt.Errorf("%w: probe, slot and target mounts differ", ErrMountMismatch)
	}
	return nil
}

func invalid(field string) error {
	return fmt.Errorf("%w: field %s", ErrProofInvalid, field)
}
