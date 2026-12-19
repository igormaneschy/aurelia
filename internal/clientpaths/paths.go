// Package clientpaths resolves the macOS client filesystem layout for
// Aurelia. The daemon keeps ~/.aurelia on Linux/NAS; on macOS there is no
// local daemon, so the desktop and TUI clients use the standard Library
// directories and keep the Unix socket path short.
package clientpaths

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

const (
	socketEnv        = "AURELIA_IPC_SOCKET"
	defaultSocket    = "aurelia.sock"
	nasSocket        = "nas.sock"
	macAureliaFolder = "Aurelia"
)

// DefaultSocketPathFor returns the client socket path for a home directory
// and GOOS. macOS clients connect to the persistent NAS tunnel socket under
// ~/Library/Application Support/Aurelia (64 bytes for a typical home, below
// the ~104-byte sun_path limit) so Caches cleanup cannot break the tunnel;
// Linux/NAS keeps ~/.aurelia/aurelia.sock.
func DefaultSocketPathFor(home, goos string) string {
	if goos == "darwin" {
		return filepath.Join(home, "Library", "Application Support", macAureliaFolder, nasSocket)
	}
	return filepath.Join(home, ".aurelia", defaultSocket)
}

// SocketPath returns AURELIA_IPC_SOCKET when set, otherwise the platform
// default for the current user.
func SocketPath() (string, error) {
	if override := os.Getenv(socketEnv); override != "" {
		return override, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("get home dir: %w", err)
	}
	return DefaultSocketPathFor(home, runtime.GOOS), nil
}

// StateDirFor returns the directory for client preferences and history.
// macOS uses ~/Library/Application Support/Aurelia; other systems keep
// ~/.aurelia.
func StateDirFor(home, goos string) string {
	if goos == "darwin" {
		return filepath.Join(home, "Library", "Application Support", macAureliaFolder)
	}
	return filepath.Join(home, ".aurelia")
}

// StateDir returns StateDirFor for the current user and OS.
func StateDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("get home dir: %w", err)
	}
	return StateDirFor(home, runtime.GOOS), nil
}

// TempDirFor returns the Mac cache directory for temporary client files, or
// an empty string when the system temp directory should be used.
func TempDirFor(home, goos string) string {
	if goos == "darwin" {
		return filepath.Join(home, "Library", "Caches", macAureliaFolder)
	}
	return ""
}

// TempDir returns the directory for temporary client files. On macOS it is
// ~/Library/Caches/Aurelia, created with 0700 permissions; elsewhere it is
// the OS temp directory.
func TempDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("get home dir: %w", err)
	}
	dir := TempDirFor(home, runtime.GOOS)
	if dir == "" {
		return os.TempDir(), nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("create client cache dir: %w", err)
	}
	return dir, nil
}
