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
)

const (
	continuityScanMaxBytes   = 1 << 20
	continuityScanMaxEntries = 64
	handoffOriginLookahead   = 4
	handoffMarkerSubstring   = "pending handoff from previous session"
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

type handoffCandidate struct {
	id     string
	origin string
	order  int
}

// ReadHandoffConfirmation reads only the bounded start window of the PI
// session JSONL, keeps only handoff evidence on the active branch before the
// first assistant/tool result, and never claims, cancels, or rewrites a
// handoff. Invalid headers or inconclusive windows return an error so callers
// report unknown instead of absence.
func ReadHandoffConfirmation(sessionFile string, scope Scope) (HandoffConfirmation, bool, error) {
	if !scope.HasProject() || strings.TrimSpace(sessionFile) == "" {
		return HandoffConfirmation{}, false, nil
	}
	file, err := os.Open(sessionFile)
	if err != nil {
		return HandoffConfirmation{}, false, fmt.Errorf("open pi session: %w", err)
	}
	defer func() { _ = file.Close() }()

	limited := &io.LimitedReader{R: file, N: continuityScanMaxBytes + 1}
	reader := bufio.NewReader(limited)
	headerSeen := false
	entryCount := 0
	totalBytes := 0
	truncated := false
	firstAssistantOrder := -1
	parents := make(map[string]string)
	candidates := make([]handoffCandidate, 0, 1)
	lastEntryID := ""

	for {
		line, readErr := reader.ReadString('\n')
		if len(line) > 0 {
			totalBytes += len(line)
			if totalBytes > continuityScanMaxBytes {
				truncated = true
				break
			}
			trimmed := strings.TrimSpace(line)
			if trimmed != "" {
				if !headerSeen {
					var header sessionHeader
					if err := json.Unmarshal([]byte(trimmed), &header); err != nil {
						return HandoffConfirmation{}, false, fmt.Errorf("decode pi session header: %w", err)
					}
					if header.Type != "session" || strings.TrimSpace(header.CWD) == "" {
						return HandoffConfirmation{}, false, errors.New("pi session header missing cwd")
					}
					if ProjectRefFor(header.CWD) != scope.ProjectRef() {
						return HandoffConfirmation{}, false, nil
					}
					headerSeen = true
				} else {
					if entryCount >= continuityScanMaxEntries {
						truncated = true
						break
					}
					var entry sessionEntry
					if err := json.Unmarshal([]byte(trimmed), &entry); err != nil {
						return HandoffConfirmation{}, false, fmt.Errorf("decode pi session entry: %w", err)
					}
					entryCount++
					order := entryCount
					if entry.ID != "" {
						parents[entry.ID] = entry.ParentID
						lastEntryID = entry.ID
					}
					if entry.Type == "message" {
						role := entry.Message.Role
						if (role == "assistant" || role == "toolResult") && firstAssistantOrder == -1 {
							firstAssistantOrder = order
						}
					}
					if entry.Type == "custom_message" && entry.CustomType == "ai-memory-handoff" {
						candidates = append(candidates, handoffCandidate{
							id:     entry.ID,
							origin: extractHandoffOrigin(sessionContentText(entry.Content)),
							order:  order,
						})
					}
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return HandoffConfirmation{}, false, fmt.Errorf("read pi session: %w", readErr)
		}
	}
	if !headerSeen {
		return HandoffConfirmation{}, false, errors.New("pi session file has no header")
	}

	active := make(map[string]bool)
	for current := lastEntryID; current != ""; {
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
	chosen := handoffCandidate{}
	found := false
	for _, candidate := range candidates {
		if firstAssistantOrder >= 0 && candidate.order > firstAssistantOrder {
			continue
		}
		if candidate.id != "" && len(active) > 0 && !active[candidate.id] {
			continue
		}
		chosen = candidate
		found = true
	}
	if found {
		return HandoffConfirmation{Project: scope.ProjectRef(), Origin: chosen.origin}, true, nil
	}
	if firstAssistantOrder < 0 {
		if truncated {
			return HandoffConfirmation{}, false, errors.New("pi session start window truncated before evidence")
		}
		return HandoffConfirmation{}, false, errors.New("pi session start window has no conclusive turn evidence")
	}
	return HandoffConfirmation{}, false, nil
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
