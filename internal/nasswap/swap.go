// Package nasswap performs the atomic binary swap used by the NAS deploy and
// rollback scripts. The swap only calls RENAME_EXCHANGE and refuses unless a
// probe proof for the current boot, kernel, tool and mount exists. There is no
// copy path and no remove path, and nothing is probed implicitly.
package nasswap

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

// Exit codes, one per refusal reason, so the calling scripts can report it.
const (
	ExitOK             = 0
	ExitUsage          = 2
	ExitUnsupported    = 3
	ExitMountMismatch  = 4
	ExitTargetMissing  = 5
	ExitDigestMismatch = 6
	ExitExchangeFailed = 7
	ExitNotRegular     = 8
	ExitProofMissing   = 9
	ExitProofInvalid   = 10
	ExitProbeFailed    = 11
	ExitExists         = 12
)

var (
	ErrInvalidPath    = errors.New("path must be absolute, literal and use the allowed charset")
	ErrInvalidDigest  = errors.New("expected SHA-256 must be 64 lowercase hex characters")
	ErrUnsupported    = errors.New("RENAME_EXCHANGE is not supported by this kernel or filesystem")
	ErrMountMismatch  = errors.New("slot, target and probe directory must be on the same mount")
	ErrTargetMissing  = errors.New("target does not exist; first install is refused")
	ErrNotRegular     = errors.New("slot and target must be regular files, not symlinks or directories")
	ErrDigestMismatch = errors.New("SHA-256 differs from the expected value")
	ErrExchange       = errors.New("renameat2(RENAME_EXCHANGE) failed")
	ErrProofMissing   = errors.New("probe proof for this boot is missing; run the explicit probe first")
	ErrProofInvalid   = errors.New("probe proof does not match this boot, kernel, tool or mount")
	ErrProbeFailed    = errors.New("probe left its test files in an unknown state")
	ErrExists         = errors.New("refusing to overwrite an existing file")
)

// Request names the two files to exchange, the expected digests and the
// directory that holds the probe proof.
type Request struct {
	Slot         string
	Target       string
	SlotSHA256   string
	TargetSHA256 string
	ProbeDir     string
}

// Kernel isolates the syscalls and boot facts so every check can be tested
// without a Linux NAS. The Linux implementation lives in exchange_linux.go.
type Kernel interface {
	MountID(path string) (uint64, error)
	// Exchange swaps the two names atomically. It returns ErrUnsupported when
	// the kernel or filesystem refuses the flag and ErrExchange otherwise.
	Exchange(a, b string) error
	BootID() (string, error)
	Release() (string, error)
	ToolSHA256() (string, error)
}

var (
	allowedPath   = regexp.MustCompile(`^/[A-Za-z0-9._+/-]+$`)
	sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Verify runs every precondition of Swap and changes nothing. The deploy and
// rollback scripts call it before they record a pending manifest.
func Verify(req Request, kernel Kernel) error {
	if err := validatePaths(req.Slot, req.Target, req.ProbeDir); err != nil {
		return err
	}
	if !sha256Pattern.MatchString(req.SlotSHA256) || !sha256Pattern.MatchString(req.TargetSHA256) {
		return ErrInvalidDigest
	}
	if err := requireRegular(req.Slot); err != nil {
		return err
	}
	if err := requireRegular(req.Target); err != nil {
		return err
	}
	if err := checkProbeSeparate(req.ProbeDir, req.Slot, req.Target); err != nil {
		return err
	}
	if err := checkProof(req, kernel); err != nil {
		return err
	}
	if err := checkDigest(req.Slot, req.SlotSHA256); err != nil {
		return err
	}
	if err := checkDigest(req.Target, req.TargetSHA256); err != nil {
		return err
	}
	return nil
}

// Swap verifies every precondition, then exchanges slot and target once.
// Nothing is written when it returns an error.
func Swap(req Request, kernel Kernel) error {
	if err := Verify(req, kernel); err != nil {
		return err
	}
	return kernel.Exchange(req.Slot, req.Target)
}

func validatePaths(paths ...string) error {
	for _, p := range paths {
		if !allowedPath.MatchString(p) || filepath.Clean(p) != p {
			return fmt.Errorf("%w: %q", ErrInvalidPath, p)
		}
	}
	return nil
}

func requireRegular(path string) error {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: %s", ErrTargetMissing, path)
	}
	if err != nil {
		return fmt.Errorf("stat %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: %s", ErrNotRegular, path)
	}
	return nil
}

func checkDigest(path, want string) error {
	got, err := fileSHA256(path)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("%w: %s", ErrDigestMismatch, path)
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", fmt.Errorf("open %s: %w", path, err)
	}
	defer func() { _ = f.Close() }() // read-only handle; a close error cannot change the digest
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", fmt.Errorf("hash %s: %w", path, err)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ExitCode maps an error from this package to the documented exit code.
func ExitCode(err error) int {
	switch {
	case err == nil:
		return ExitOK
	case errors.Is(err, ErrInvalidPath), errors.Is(err, ErrInvalidDigest):
		return ExitUsage
	case errors.Is(err, ErrUnsupported):
		return ExitUnsupported
	case errors.Is(err, ErrMountMismatch):
		return ExitMountMismatch
	case errors.Is(err, ErrTargetMissing):
		return ExitTargetMissing
	case errors.Is(err, ErrDigestMismatch):
		return ExitDigestMismatch
	case errors.Is(err, ErrNotRegular):
		return ExitNotRegular
	case errors.Is(err, ErrProofMissing):
		return ExitProofMissing
	case errors.Is(err, ErrProofInvalid):
		return ExitProofInvalid
	case errors.Is(err, ErrProbeFailed):
		return ExitProbeFailed
	case errors.Is(err, ErrExists):
		return ExitExists
	default:
		return ExitExchangeFailed
	}
}

// checkProbeSeparate refuses a probe directory that is the binary area itself
// (the slot or target path, or their parent directories). Probe files must not
// share a directory with the files they would help replace.
func checkProbeSeparate(probeDir, slot, target string) error {
	for _, area := range []string{slot, target, filepath.Dir(slot), filepath.Dir(target)} {
		if probeDir == area {
			return fmt.Errorf("%w: probe directory must not be the binary area %s", ErrInvalidPath, area)
		}
	}
	return nil
}
