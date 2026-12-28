//go:build !linux

package nasswap

import "fmt"

type unsupportedKernel struct{}

// NewKernel on non-Linux hosts refuses every syscall-backed operation, so the
// RENAME_EXCHANGE syscall is never exercised here.
func NewKernel() Kernel { return unsupportedKernel{} }

func (unsupportedKernel) Exchange(string, string) error {
	return fmt.Errorf("%w: host is not Linux", ErrUnsupported)
}

func (unsupportedKernel) MountID(string) (uint64, error) {
	return 0, fmt.Errorf("mount ids need Linux: %w", ErrUnsupported)
}

func (unsupportedKernel) BootID() (string, error) {
	return "", fmt.Errorf("boot id needs Linux: %w", ErrUnsupported)
}

func (unsupportedKernel) Release() (string, error) {
	return "", fmt.Errorf("kernel release needs Linux: %w", ErrUnsupported)
}

func (unsupportedKernel) ToolSHA256() (string, error) { return executableSHA256() }
