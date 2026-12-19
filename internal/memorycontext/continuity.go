package memorycontext

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"
)

const (
	continuityScanMaxBytes   = 1 << 20
	continuityScanMaxEntries = 64
	handoffOriginLookahead   = 4
	handoffMarkerSubstring   = "pending handoff from previous session"

	continuityScanOutcomeConfirmed = "confirmed"
	continuityScanOutcomeNone      = "none"
	continuityScanOutcomeUnknown   = "unknown"
)

// handoffOriginLinePattern extracts the optional origin from the handoff
// header only ("from `pi`"). It is never applied to the handoff body.
var handoffOriginLinePattern = regexp.MustCompile("^>\\s*from\\s+`([A-Za-z0-9][A-Za-z0-9._-]{0,63})`")

// HandoffConfirmation is read-only evidence that the PI extension accepted a
// handoff into the session file for the resolved project. Project and Origin
// are safe presentation metadata; no handoff body is stored.
type HandoffConfirmation struct {
	Project string
	Origin  string
}

// ContinuityScanMetrics is the bounded aggregate telemetry for one pre-turn
// handoff confirmation scan. It carries no path, project, conversation
// identifier, prompt, or handoff content.
type ContinuityScanMetrics struct {
	DurationMs  int64  `json:"duration_ms"`
	BytesRead   int    `json:"bytes_read"`
	EntriesRead int    `json:"entries_read"`
	Truncated   bool   `json:"truncated"`
	Outcome     string `json:"outcome"`
	Errors      int    `json:"errors"`
}

type sessionHeader struct {
	Type string `json:"type"`
	CWD  string `json:"cwd"`
}

type sessionEntry struct {
	Type       string          `json:"type"`
	ID         string          `json:"id"`
	ParentID   string          `json:"parentId"`
	CustomType string          `json:"customType"`
	Content    json.RawMessage `json:"content"`
	Message    struct {
		Role string `json:"role"`
	} `json:"message"`
}

type handoffEntry struct {
	id        string
	parentID  string
	order     int
	assistant bool
	candidate bool
	origin    string
}

type handoffWindow struct {
	projectMatches bool
	truncated      bool
	entries        []handoffEntry
	bytesRead      int
}

// ReadHandoffConfirmation reads only the bounded start window of the PI
// session JSONL, keeps only handoff evidence on the active branch before the
// first assistant/tool result, and never claims, cancels, or rewrites a
// handoff. Invalid headers or inconclusive windows return an error so callers
// report unknown instead of absence.
func ReadHandoffConfirmation(sessionFile string, scope Scope) (HandoffConfirmation, bool, error) {
	confirmation, found, _, err := ReadHandoffConfirmationWithMetrics(sessionFile, scope)
	return confirmation, found, err
}

// ReadHandoffConfirmationWithMetrics performs the same read-only bounded scan
// and also returns aggregate telemetry without paths, identifiers, or content.
func ReadHandoffConfirmationWithMetrics(sessionFile string, scope Scope) (confirmation HandoffConfirmation, found bool, metrics ContinuityScanMetrics, err error) {
	started := time.Now()
	metrics.Outcome = continuityScanOutcomeUnknown
	defer func() {
		metrics.DurationMs = time.Since(started).Milliseconds()
	}()
	if !scope.HasProject() || strings.TrimSpace(sessionFile) == "" {
		metrics.Outcome = continuityScanOutcomeNone
		return HandoffConfirmation{}, false, metrics, nil
	}
	file, err := os.Open(sessionFile)
	if err != nil {
		metrics.Errors = 1
		return HandoffConfirmation{}, false, metrics, fmt.Errorf("open pi session: %w", err)
	}
	defer func() { _ = file.Close() }()
	window, err := readHandoffWindow(file, scope)
	metrics.BytesRead = window.bytesRead
	metrics.EntriesRead = len(window.entries)
	metrics.Truncated = window.truncated
	if err != nil {
		metrics.Errors = 1
		return HandoffConfirmation{}, false, metrics, err
	}
	if !window.projectMatches {
		metrics.Outcome = continuityScanOutcomeNone
		return HandoffConfirmation{}, false, metrics, nil
	}
	confirmation, found, err = evaluateHandoffWindow(window, scope)
	switch {
	case err != nil:
		metrics.Errors = 1
		metrics.Outcome = continuityScanOutcomeUnknown
	case found:
		metrics.Outcome = continuityScanOutcomeConfirmed
	default:
		metrics.Outcome = continuityScanOutcomeNone
	}
	return confirmation, found, metrics, err
}

func readHandoffWindow(file io.Reader, scope Scope) (window handoffWindow, err error) {
	limited := &io.LimitedReader{R: file, N: continuityScanMaxBytes + 1}
	reader := bufio.NewReader(limited)
	window = handoffWindow{projectMatches: true}
	totalBytes := 0
	defer func() { window.bytesRead = totalBytes }()
	headerSeen := false

	for {
		line, readErr := reader.ReadString('\n')
		if len(line) > 0 {
			totalBytes += len(line)
			if totalBytes > continuityScanMaxBytes {
				window.truncated = true
				break
			}
			trimmed := strings.TrimSpace(line)
			if trimmed != "" {
				if !headerSeen {
					matches, err := parseHandoffHeader(trimmed, scope)
					if err != nil {
						return window, err
					}
					window.projectMatches = matches
					if !matches {
						return window, nil
					}
					headerSeen = true
				} else {
					if len(window.entries) >= continuityScanMaxEntries {
						window.truncated = true
						break
					}
					entry, err := decodeHandoffEntry(trimmed, len(window.entries)+1)
					if err != nil {
						return window, err
					}
					window.entries = append(window.entries, entry)
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return window, fmt.Errorf("read pi session: %w", readErr)
		}
	}
	if !headerSeen {
		return window, errors.New("pi session file has no header")
	}
	return window, nil
}

func parseHandoffHeader(line string, scope Scope) (bool, error) {
	var header sessionHeader
	if err := json.Unmarshal([]byte(line), &header); err != nil {
		return false, fmt.Errorf("decode pi session header: %w", err)
	}
	if header.Type != "session" || strings.TrimSpace(header.CWD) == "" {
		return false, errors.New("pi session header missing cwd")
	}
	return ProjectRefFor(header.CWD) == scope.ProjectRef(), nil
}

func decodeHandoffEntry(line string, order int) (handoffEntry, error) {
	var raw sessionEntry
	if err := json.Unmarshal([]byte(line), &raw); err != nil {
		return handoffEntry{}, fmt.Errorf("decode pi session entry: %w", err)
	}
	entry := handoffEntry{id: raw.ID, parentID: raw.ParentID, order: order}
	if raw.Type == "message" && (raw.Message.Role == "assistant" || raw.Message.Role == "toolResult") {
		entry.assistant = true
	}
	if raw.Type == "custom_message" && raw.CustomType == "ai-memory-handoff" {
		entry.candidate = true
		entry.origin = extractHandoffOrigin(sessionContentText(raw.Content))
	}
	return entry, nil
}

func evaluateHandoffWindow(window handoffWindow, scope Scope) (HandoffConfirmation, bool, error) {
	if window.truncated {
		return HandoffConfirmation{}, false, errors.New("pi session start window truncated before evidence was conclusive")
	}
	active := activeHandoffBranch(window.entries)
	firstAssistant := firstActiveAssistantOrder(window.entries, active)
	chosen, found := activeHandoffCandidate(window.entries, active, firstAssistant)
	if found {
		return HandoffConfirmation{Project: scope.ProjectRef(), Origin: chosen.origin}, true, nil
	}
	if firstAssistant < 0 {
		return HandoffConfirmation{}, false, errors.New("pi session start window has no conclusive turn evidence")
	}
	return HandoffConfirmation{}, false, nil
}

func activeHandoffBranch(entries []handoffEntry) map[string]bool {
	parents := make(map[string]string, len(entries))
	lastID := ""
	for _, entry := range entries {
		if entry.id != "" {
			parents[entry.id] = entry.parentID
			lastID = entry.id
		}
	}
	active := make(map[string]bool)
	for current := lastID; current != ""; {
		if active[current] {
			break
		}
		active[current] = true
		parent, ok := parents[current]
		if !ok {
			break
		}
		current = parent
	}
	return active
}

func firstActiveAssistantOrder(entries []handoffEntry, active map[string]bool) int {
	first := -1
	for _, entry := range entries {
		if !entry.assistant || !active[entry.id] {
			continue
		}
		if first < 0 || entry.order < first {
			first = entry.order
		}
	}
	return first
}

func activeHandoffCandidate(entries []handoffEntry, active map[string]bool, firstAssistant int) (handoffEntry, bool) {
	chosen := handoffEntry{}
	found := false
	for _, entry := range entries {
		if !entry.candidate || !active[entry.id] {
			continue
		}
		if firstAssistant >= 0 && entry.order > firstAssistant {
			continue
		}
		chosen = entry
		found = true
	}
	return chosen, found
}

func sessionContentText(raw json.RawMessage) string {
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return text
	}
	var parts []struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err != nil {
		return ""
	}
	var b strings.Builder
	for _, part := range parts {
		if part.Text != "" {
			b.WriteString(part.Text)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func extractHandoffOrigin(content string) string {
	lines := strings.Split(content, "\n")
	start := -1
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, ">") && strings.Contains(trimmed, handoffMarkerSubstring) {
			start = i
			break
		}
	}
	if start < 0 {
		return ""
	}
	for i := start; i < len(lines) && i <= start+handoffOriginLookahead; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if i > start && !strings.HasPrefix(trimmed, ">") {
			break
		}
		if match := handoffOriginLinePattern.FindStringSubmatch(trimmed); len(match) == 2 {
			return match[1]
		}
	}
	return ""
}
