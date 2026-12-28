//go:build linux

package nasswap

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

type linuxKernel struct{}

// NewKernel returns the syscall-backed implementation used on the NAS.
func NewKernel() Kernel { return linuxKernel{} }

// Exchange atomically swaps two names in one renameat2 call. Kernels or
// filesystems that refuse the flag are reported as ErrUnsupported.
func (linuxKernel) Exchange(a, b string) error {
	err := unix.Renameat2(unix.AT_FDCWD, a, unix.AT_FDCWD, b, unix.RENAME_EXCHANGE)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, unix.EINVAL), errors.Is(err, unix.ENOSYS), errors.Is(err, unix.ENOTSUP):
		return fmt.Errorf("%w: %v", ErrUnsupported, err)
	default:
		return fmt.Errorf("%w: %v", ErrExchange, err)
	}
}

// MountID returns the kernel mount ID (statx STATX_MNT_ID, Linux 5.8+).
func (linuxKernel) MountID(path string) (uint64, error) {
	var st unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, unix.AT_SYMLINK_NOFOLLOW, unix.STATX_MNT_ID, &st); err != nil {
		return 0, fmt.Errorf("statx %s: %w", path, err)
	}
	if st.Mask&unix.STATX_MNT_ID == 0 {
		return 0, fmt.Errorf("kernel did not return a mount id for %s", path)
	}
	return st.Mnt_id, nil
}

// BootID reads the kernel's per-boot UUID.
func (linuxKernel) BootID() (string, error) {
	raw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "", fmt.Errorf("read boot id: %w", err)
	}
	return strings.TrimSpace(string(raw)), nil
}

// Release returns the running kernel release string.
func (linuxKernel) Release() (string, error) {
	var u unix.Utsname
	if err := unix.Uname(&u); err != nil {
		return "", fmt.Errorf("uname: %w", err)
	}
	n := bytes.IndexByte(u.Release[:], 0)
	return string(u.Release[:n]), nil
}

// ToolSHA256 hashes the running executable so a proof is bound to this build.
func (linuxKernel) ToolSHA256() (string, error) { return executableSHA256() }
