// Binary aurelia-tui is a terminal UI client for the Aurelia daemon.
// It connects to the daemon over a Unix socket and provides a chat-like
// interface for sending messages and commands, with streaming responses
// and markdown rendering.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/igormaneschy/aurelia/internal/clientpaths"
	"github.com/igormaneschy/aurelia/internal/tui"
)

func main() {
	prefs := tui.LoadTUIPrefs()
	// Dark is the default theme; "auto" remains available via --theme auto
	// or a saved preference.
	themeDefault := string(tui.ThemeDark)
	if prefs.Theme != "" {
		themeDefault = string(prefs.Theme)
	}
	themeFlag := flag.String("theme", themeDefault, "TUI theme: auto, light, or dark")
	transparentFlag := flag.Bool("transparent", prefs.Transparent, "Use transparent backgrounds (terminal must support it)")
	sessionFlag := flag.String("session", "", "Open this session on startup (e.g. work or tui:work; dm = default)")
	noAnimations := flag.Bool("no-animations", false, "Disable TUI animations")
	noMouse := flag.Bool("no-mouse", false, "Disable mouse interaction (Ctrl+O has no effect)")
	flag.Parse()

	startupSession := tui.ParseStartupSessionFlag(*sessionFlag)
	if startupSession != "" {
		if err := tui.ValidateStartupSessionName(startupSession); err != nil {
			fmt.Fprintf(os.Stderr, "Error: invalid --session %q: %v\n", startupSession, err)
			os.Exit(1)
		}
	}

	theme := tui.ParseTheme(*themeFlag)
	switch theme {
	case tui.ThemeAuto, tui.ThemeLight, tui.ThemeDark:
		// valid
	default:
		fmt.Fprintf(os.Stderr, "Error: --theme must be auto, light, or dark, got %q\n", *themeFlag)
		os.Exit(1)
	}

	// Determine client socket path (macOS NAS tunnel or AURELIA_IPC_SOCKET).
	socketPath, err := clientpaths.SocketPath()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: cannot determine IPC socket path: %v\n", err)
		fmt.Fprintf(os.Stderr, "Make sure the Aurelia daemon is running.\n")
		os.Exit(1)
	}

	// Create and start the Bubble Tea program. The UI itself owns daemon
	// reachability so startup stays visual even when the socket is missing.
	// Mouse capture is enabled by default so sidebar buttons and scroll work
	// out of the box. Ctrl+O toggles it off for native terminal text selection.
	m := tui.NewModelWithOptions(socketPath, theme, tui.ModelOptions{
		NoAnimations:   *noAnimations,
		NoMouse:        *noMouse,
		Transparent:    *transparentFlag,
		StartupSession: startupSession,
	})
	p := tea.NewProgram(m)

	finalModel, err := p.Run()
	if m, ok := finalModel.(tui.Model); ok {
		if err := m.SaveInputHistory(); err != nil {
			log.Printf("warning: failed to save input history: %v", err)
		}
	}
	if err != nil {
		log.Fatalf("Error running TUI: %v", err)
	}
}
