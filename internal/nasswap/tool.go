package nasswap

import (
	"fmt"
	"os"
)

// executableSHA256 hashes the running binary; it is the build identity in a proof.
func executableSHA256() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("locate executable: %w", err)
	}
	return fileSHA256(path)
}
