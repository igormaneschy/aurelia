package memorycontext

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveScopeFindsMarkerFromNestedDirectory(t *testing.T) {
	root := t.TempDir()
	marker := `workspace = "personal"
project = "aurelia"

[capture]
ignore_paths = []
`
	if err := os.WriteFile(filepath.Join(root, ".ai-memory.toml"), []byte(marker), 0600); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "topics", "finance")
	if err := os.MkdirAll(nested, 0700); err != nil {
		t.Fatal(err)
	}
	scope, err := ResolveScope(nested, 42, -1001234567890, 7, "session-1")
	if err != nil {
		t.Fatalf("ResolveScope: %v", err)
	}
	if scope.Workspace != "personal" || scope.Project != "aurelia" {
		t.Fatalf("scope = %+v, want personal/aurelia", scope)
	}
	if scope.CWD != nested {
		t.Fatalf("CWD = %q, want %q", scope.CWD, nested)
	}
	if !scope.HasProject() || scope.ProjectRef() != "personal/aurelia" {
		t.Fatalf("HasProject/ProjectRef = %v/%q", scope.HasProject(), scope.ProjectRef())
	}
	if tag := scope.ConversationTag(); tag != "chat:-1001234567890/thread:7" {
		t.Fatalf("ConversationTag = %q", tag)
	}
}

func TestResolveScopeWithoutMarkerUsesDefaultProject(t *testing.T) {
	dir := t.TempDir()
	scope, err := ResolveScope(dir, 0, 0, 0, "")
	if err != nil {
		t.Fatalf("ResolveScope: %v", err)
	}
	if !scope.HasProject() || scope.Workspace != "default" || scope.Project != filepath.Base(dir) {
		t.Fatalf("scope = %+v, want default/%s", scope, filepath.Base(dir))
	}
	if scope.CWD != dir {
		t.Fatalf("CWD = %q, want %q", scope.CWD, dir)
	}
	if tag := scope.ConversationTag(); tag != "" {
		t.Fatalf("implicit DM tag = %q, want empty", tag)
	}
}

func TestResolveScopeNoCwdDoesNotGuessProject(t *testing.T) {
	scope, err := ResolveScope("", 0, 0, 0, "")
	if err != nil {
		t.Fatalf("ResolveScope: %v", err)
	}
	if scope.HasProject() {
		t.Fatalf("empty cwd unexpectedly resolved project: %+v", scope)
	}
}

func TestReadMarkerRejectsInvalidOrPartialMarker(t *testing.T) {
	tests := map[string]string{
		"partial":   "workspace = \"personal\"\n",
		"invalid":   "workspace = \"personal\"\nproject = \"aurelia/other\"\n",
		"bad-space": "workspace = \"personal\"\nproject = \"aurelia project\"\n",
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, ".ai-memory.toml")
			if err := os.WriteFile(path, []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			if _, _, err := readMarker(path); err == nil {
				t.Fatal("expected marker error")
			}
		})
	}
}

func TestReadMarkerIgnoresCaptureSection(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, ".ai-memory.toml")
	body := strings.Join([]string{
		"# comment",
		`workspace = "personal"`,
		`project = "aurelia-group"`,
		"[capture]",
		`ignore_paths = ["~/.ssh/**"]`,
	}, "\n")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	workspace, project, err := readMarker(path)
	if err != nil {
		t.Fatalf("readMarker: %v", err)
	}
	if workspace != "personal" || project != "aurelia-group" {
		t.Fatalf("marker = %q/%q", workspace, project)
	}
}

func TestProjectRefForFindsMarker(t *testing.T) {
	root := t.TempDir()
	marker := `workspace = "personal"
project = "aurelia-homebrewing"
`
	if err := os.WriteFile(filepath.Join(root, ".ai-memory.toml"), []byte(marker), 0600); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "topics", "homebrewing")
	if err := os.MkdirAll(nested, 0700); err != nil {
		t.Fatal(err)
	}
	if got := ProjectRefFor(nested); got != "personal/aurelia-homebrewing" {
		t.Fatalf("ProjectRefFor = %q, want personal/aurelia-homebrewing", got)
	}
}

func TestProjectRefForEmptyCwd(t *testing.T) {
	if got := ProjectRefFor(""); got != "" {
		t.Fatalf("ProjectRefFor(empty) = %q, want empty", got)
	}
}

func writeContinuitySession(t *testing.T, cwd string, handoffOrigin string) string {
	t.Helper()
	sessionFile := filepath.Join(t.TempDir(), "session.jsonl")
	header := fmt.Sprintf("{\"type\":\"session\",\"version\":3,\"id\":\"session-1\",\"cwd\":%q}\n", cwd)
	body := header
	userEntry, err := json.Marshal(map[string]any{
		"type": "message", "id": "u1", "parentId": nil, "timestamp": "2026-12-15T12:00:00Z",
		"message": map[string]any{"role": "user", "content": "start"},
	})
	if err != nil {
		t.Fatal(err)
	}
	body += string(userEntry) + "\n"
	parentID := "u1"
	if handoffOrigin != "" {
		content := "> 📥 **ai-memory: pending handoff from previous session**\n> from `" + handoffOrigin + "` · created 2026-12-15T12:00:00Z\n\n**Summary**\nprivate handoff body"
		entry := map[string]any{
			"type":       "custom_message",
			"id":         "h1",
			"parentId":   parentID,
			"timestamp":  "2026-12-15T12:00:01Z",
			"customType": "ai-memory-handoff",
			"content":    content,
			"display":    false,
		}
		encoded, err := json.Marshal(entry)
		if err != nil {
			t.Fatal(err)
		}
		body += string(encoded) + "\n"
		parentID = "h1"
	}
	assistantEntry, err := json.Marshal(map[string]any{
		"type": "message", "id": "a1", "parentId": parentID, "timestamp": "2026-12-15T12:00:02Z",
		"message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "text", "text": "ok"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	body += string(assistantEntry) + "\n"
	if err := os.WriteFile(sessionFile, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return sessionFile
}

func writeProjectMarker(t *testing.T, dir, workspace, project string) {
	t.Helper()
	body := fmt.Sprintf("workspace = %q\nproject = %q\n", workspace, project)
	if err := os.WriteFile(filepath.Join(dir, ".ai-memory.toml"), []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestResolveContinuityConfirmedOnlyForMatchingProject(t *testing.T) {
	projectA := t.TempDir()
	writeProjectMarker(t, projectA, "personal", "aurelia")
	projectB := t.TempDir()
	writeProjectMarker(t, projectB, "personal", "other-project")

	sessionFile := writeContinuitySession(t, projectA, "open-code")
	scopeA, err := ResolveScope(projectA, 7, 42, 0, "")
	if err != nil {
		t.Fatalf("ResolveScope A: %v", err)
	}
	scopeB, err := ResolveScope(projectB, 7, 42, 0, "")
	if err != nil {
		t.Fatalf("ResolveScope B: %v", err)
	}
	status := Status{Available: true}

	confirmed := ResolveContinuity(scopeA, sessionFile, status)
	if confirmed.State != ContinuityConfirmed {
		t.Fatalf("same project state = %q, want %q", confirmed.State, ContinuityConfirmed)
	}
	if confirmed.Project != "personal/aurelia" || confirmed.Origin != "open-code" {
		t.Fatalf("confirmed = %+v, want project personal/aurelia origin open-code", confirmed)
	}

	other := ResolveContinuity(scopeB, sessionFile, status)
	if other.State == ContinuityConfirmed {
		t.Fatalf("different project received confirmation: %+v", other)
	}
	if other.Project != "personal/other-project" || other.Origin != "" {
		t.Fatalf("different project leaked evidence: %+v", other)
	}
	if _, found, err := ReadHandoffConfirmation(sessionFile, scopeB); err != nil || found {
		t.Fatalf("ReadHandoffConfirmation(different project) = found %v err %v, want false nil", found, err)
	}
}

func TestResolveContinuityUnlinkedScopeDoesNotReadOtherScope(t *testing.T) {
	projectA := t.TempDir()
	writeProjectMarker(t, projectA, "personal", "aurelia")
	sessionFile := writeContinuitySession(t, projectA, "pi")
	status := Status{Available: true, PendingHandoffs: 5}

	unlinked := ResolveContinuity(Scope{}, sessionFile, status)
	if unlinked.State != ContinuityNone {
		t.Fatalf("unlinked state = %q, want %q", unlinked.State, ContinuityNone)
	}
	if unlinked.Project != "" || unlinked.Origin != "" || unlinked.PendingHandoffs != 0 {
		t.Fatalf("unlinked scope received external context: %+v", unlinked)
	}
	if _, found, err := ReadHandoffConfirmation(sessionFile, Scope{}); err != nil || found {
		t.Fatalf("ReadHandoffConfirmation(unlinked) = found %v err %v, want false nil", found, err)
	}
}

func TestResolveContinuityIsolatesConversationsWithinProject(t *testing.T) {
	project := t.TempDir()
	writeProjectMarker(t, project, "personal", "aurelia")
	scope, err := ResolveScope(project, 7, 42, 0, "")
	if err != nil {
		t.Fatalf("ResolveScope: %v", err)
	}
	acceptedSession := writeContinuitySession(t, project, "pi")
	otherSession := writeContinuitySession(t, project, "")
	status := Status{Available: true}

	accepted := ResolveContinuity(scope, acceptedSession, status)
	if accepted.State != ContinuityConfirmed {
		t.Fatalf("accepted conversation state = %q, want %q", accepted.State, ContinuityConfirmed)
	}
	other := ResolveContinuity(scope, otherSession, status)
	if other.State != ContinuityNone {
		t.Fatalf("other conversation state = %q, want %q", other.State, ContinuityNone)
	}
	if other.Origin != "" {
		t.Fatalf("other conversation leaked origin: %+v", other)
	}
	pending := ResolveContinuity(scope, otherSession, Status{Available: true, PendingHandoffs: 1})
	if pending.State == ContinuityConfirmed {
		t.Fatalf("pending count treated as confirmation: %+v", pending)
	}
	if pending.PendingHandoffs != 1 || pending.Origin != "" {
		t.Fatalf("pending state = %+v, want count 1 and no origin", pending)
	}
}

func TestResolveContinuityUnavailableDoesNotDeclareResume(t *testing.T) {
	project := t.TempDir()
	writeProjectMarker(t, project, "personal", "aurelia")
	scope, err := ResolveScope(project, 7, 42, 0, "")
	if err != nil {
		t.Fatalf("ResolveScope: %v", err)
	}
	sessionFile := writeContinuitySession(t, project, "pi")

	unavailable := ResolveContinuity(scope, sessionFile, Status{Degraded: true})
	if unavailable.State != ContinuityUnavailable {
		t.Fatalf("degraded state = %q, want %q", unavailable.State, ContinuityUnavailable)
	}
	if unavailable.Origin != "" || unavailable.Project != "personal/aurelia" {
		t.Fatalf("degraded continuity = %+v, want project only", unavailable)
	}
	noSignal := ResolveContinuity(scope, sessionFile, Status{})
	if noSignal.State != ContinuityUnavailable {
		t.Fatalf("unavailable state = %q, want %q", noSignal.State, ContinuityUnavailable)
	}
}

func writeRawContinuitySession(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestResolveContinuityRejectsHistoricalAndInactiveBranchEvidence(t *testing.T) {
	project := t.TempDir()
	writeProjectMarker(t, project, "personal", "aurelia")
	scope, err := ResolveScope(project, 7, 42, 0, "")
	if err != nil {
		t.Fatalf("ResolveScope: %v", err)
	}
	header := fmt.Sprintf("{\"type\":\"session\",\"id\":\"s1\",\"cwd\":%q}", project)
	historical := writeRawContinuitySession(t, header,
		"{\"type\":\"message\",\"id\":\"u1\",\"parentId\":null,\"message\":{\"role\":\"user\"}}",
		"{\"type\":\"message\",\"id\":\"a1\",\"parentId\":\"u1\",\"message\":{\"role\":\"assistant\"}}",
		"{\"type\":\"custom_message\",\"id\":\"h-old\",\"parentId\":\"a1\",\"customType\":\"ai-memory-handoff\",\"content\":\"> from `pi`\"}",
		"{\"type\":\"message\",\"id\":\"a2\",\"parentId\":\"h-old\",\"message\":{\"role\":\"assistant\"}}",
	)
	if got := ResolveContinuity(scope, historical, Status{Available: true}); got.State != ContinuityNone || got.Origin != "" {
		t.Fatalf("historical handoff = %+v, want none", got)
	}
	branch := writeRawContinuitySession(t, header,
		"{\"type\":\"message\",\"id\":\"u1\",\"parentId\":null,\"message\":{\"role\":\"user\"}}",
		"{\"type\":\"custom_message\",\"id\":\"h-old\",\"parentId\":\"u1\",\"customType\":\"ai-memory-handoff\",\"content\":\"> from `pi`\"}",
		"{\"type\":\"message\",\"id\":\"a-old\",\"parentId\":\"h-old\",\"message\":{\"role\":\"assistant\"}}",
		"{\"type\":\"message\",\"id\":\"u2\",\"parentId\":\"u1\",\"message\":{\"role\":\"user\"}}",
		"{\"type\":\"message\",\"id\":\"a-new\",\"parentId\":\"u2\",\"message\":{\"role\":\"assistant\"}}",
	)
	if got := ResolveContinuity(scope, branch, Status{Available: true}); got.State != ContinuityNone || got.Origin != "" {
		t.Fatalf("inactive branch handoff = %+v, want none", got)
	}
}

func TestResolveContinuityUnknownForInvalidHeaderAndInconclusiveWindow(t *testing.T) {
	project := t.TempDir()
	writeProjectMarker(t, project, "personal", "aurelia")
	scope, err := ResolveScope(project, 7, 42, 0, "")
	if err != nil {
		t.Fatalf("ResolveScope: %v", err)
	}
	invalid := writeRawContinuitySession(t, "{not-json")
	if got := ResolveContinuity(scope, invalid, Status{Available: true}); got.State != ContinuityUnknown {
		t.Fatalf("invalid header state = %q, want unknown", got.State)
	}
	notSession := writeRawContinuitySession(t, fmt.Sprintf("{\"type\":\"message\",\"cwd\":%q}", project))
	if got := ResolveContinuity(scope, notSession, Status{Available: true}); got.State != ContinuityUnknown {
		t.Fatalf("missing session header state = %q, want unknown", got.State)
	}
	onlyHeader := writeRawContinuitySession(t, fmt.Sprintf("{\"type\":\"session\",\"cwd\":%q}", project))
	if got := ResolveContinuity(scope, onlyHeader, Status{Available: true}); got.State != ContinuityUnknown {
		t.Fatalf("inconclusive window state = %q, want unknown", got.State)
	}
}

func TestReadHandoffConfirmationUsesOriginOnlyFromHandoffHeader(t *testing.T) {
	project := t.TempDir()
	writeProjectMarker(t, project, "personal", "aurelia")
	scope, err := ResolveScope(project, 7, 42, 0, "")
	if err != nil {
		t.Fatalf("ResolveScope: %v", err)
	}
	header := fmt.Sprintf("{\"type\":\"session\",\"id\":\"s1\",\"cwd\":%q}", project)
	content := "> 📦 **other profile note**\n> from `spoofed`\n\n> 📥 **ai-memory: pending handoff from previous session**\n> from `open-code` · created now\n\n> from `body-spoof`\nprivate body"
	entry, err := json.Marshal(map[string]any{
		"type": "custom_message", "id": "h1", "parentId": "u1", "customType": "ai-memory-handoff", "content": content,
	})
	if err != nil {
		t.Fatal(err)
	}
	sessionFile := writeRawContinuitySession(t, header,
		"{\"type\":\"message\",\"id\":\"u1\",\"parentId\":null,\"message\":{\"role\":\"user\"}}",
		string(entry),
		"{\"type\":\"message\",\"id\":\"a1\",\"parentId\":\"h1\",\"message\":{\"role\":\"assistant\"}}",
	)
	confirmation, found, err := ReadHandoffConfirmation(sessionFile, scope)
	if err != nil || !found || confirmation.Origin != "open-code" {
		t.Fatalf("confirmation = %+v found=%v err=%v, want origin open-code", confirmation, found, err)
	}
}

func continuityHandoffEntryJSON(t *testing.T, id, parentID, origin string) string {
	t.Helper()
	content := "> 📥 **ai-memory: pending handoff from previous session**\n> from `" + origin + "` · created 2026-12-15T12:00:00Z"
	entry, err := json.Marshal(map[string]any{
		"type": "custom_message", "id": id, "parentId": parentID,
		"customType": "ai-memory-handoff", "content": content,
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(entry)
}

func continuityEntriesExceedingWindow(t *testing.T, header, handoff, assistant string) string {
	t.Helper()
	lines := []string{header,
		`{"type":"message","id":"u1","parentId":null,"message":{"role":"user"}}`,
		handoff, assistant,
	}
	parent := "a1"
	for i := 0; i < 62; i++ {
		id := fmt.Sprintf("f%d", i)
		lines = append(lines, fmt.Sprintf(`{"type":"message","id":"%s","parentId":"%s","message":{"role":"user"}}`, id, parent))
		parent = id
	}
	return writeRawContinuitySession(t, lines...)
}

func TestResolveContinuityUsesActiveBranchAssistantOrder(t *testing.T) {
	project := t.TempDir()
	writeProjectMarker(t, project, "personal", "aurelia")
	scope, err := ResolveScope(project, 7, 42, 0, "")
	if err != nil {
		t.Fatalf("ResolveScope: %v", err)
	}
	header := fmt.Sprintf(`{"type":"session","id":"s1","cwd":%q}`, project)
	confirmedSession := writeRawContinuitySession(t, header,
		`{"type":"message","id":"u1","parentId":null,"message":{"role":"user"}}`,
		`{"type":"message","id":"a-old","parentId":"u1","message":{"role":"assistant"}}`,
		continuityHandoffEntryJSON(t, "h-active", "u1", "active-origin"),
		`{"type":"message","id":"a-new","parentId":"h-active","message":{"role":"assistant"}}`,
	)
	confirmed := ResolveContinuity(scope, confirmedSession, Status{Available: true})
	if confirmed.State != ContinuityConfirmed || confirmed.Origin != "active-origin" {
		t.Fatalf("active branch confirmation = %+v, want confirmed origin active-origin", confirmed)
	}
	lateSession := writeRawContinuitySession(t, header,
		`{"type":"message","id":"u1","parentId":null,"message":{"role":"user"}}`,
		`{"type":"message","id":"a1","parentId":"u1","message":{"role":"assistant"}}`,
		continuityHandoffEntryJSON(t, "h-late", "a1", "late-origin"),
	)
	late := ResolveContinuity(scope, lateSession, Status{Available: true})
	if late.State == ContinuityConfirmed || late.Origin != "" {
		t.Fatalf("handoff after active assistant confirmed: %+v", late)
	}
}

func TestResolveContinuityTruncatedWindowIsInconclusive(t *testing.T) {
	project := t.TempDir()
	writeProjectMarker(t, project, "personal", "aurelia")
	scope, err := ResolveScope(project, 7, 42, 0, "")
	if err != nil {
		t.Fatalf("ResolveScope: %v", err)
	}
	header := fmt.Sprintf(`{"type":"session","id":"s1","cwd":%q}`, project)
	handoff := continuityHandoffEntryJSON(t, "h1", "u1", "pi")
	assistant := `{"type":"message","id":"a1","parentId":"h1","message":{"role":"assistant"}}`
	byEntries := continuityEntriesExceedingWindow(t, header, handoff, assistant)
	byBytes := writeRawContinuitySession(t, header,
		`{"type":"message","id":"u1","parentId":null,"message":{"role":"user"}}`,
		handoff, assistant,
		fmt.Sprintf(`{"type":"message","id":"big","parentId":"a1","message":{"role":"user","content":"%s"}}`, strings.Repeat("x", continuityScanMaxBytes)),
	)
	for name, sessionFile := range map[string]string{"entries": byEntries, "bytes": byBytes} {
		confirmation, found, err := ReadHandoffConfirmation(sessionFile, scope)
		if err == nil || found {
			t.Fatalf("%s: ReadHandoffConfirmation = %+v found=%v err=%v, want inconclusive error", name, confirmation, found, err)
		}
		if got := ResolveContinuity(scope, sessionFile, Status{Available: true}); got.State != ContinuityUnknown {
			t.Fatalf("%s: state = %q, want unknown", name, got.State)
		}
	}
}
