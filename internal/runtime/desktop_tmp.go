package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
)

// DesktopTempDir returns the per-session workspace used by local desktop
// sessions that have no project binding. It is created with owner-only
// permissions and is intentionally separate from project directories.
func DesktopTempDir(chatID int64) (string, error) {
	resolver, err := New()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(resolver.Root(), "tmp", "desktop", strconv.FormatInt(chatID, 10))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create desktop temp dir: %w", err)
	}
	return dir, nil
}
