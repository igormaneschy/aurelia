package memorycontext

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newContinuityMetricsTestScope(t *testing.T) (Scope, string) {
	t.Helper()
	project := t.TempDir()
	writeProjectMarker(t, project, "personal", "aurelia")
	scope, err := ResolveScope(project, 7, 42, 0, "")
	if err != nil {
		t.Fatalf("ResolveScope: %v", err)
	}
	return scope, project
}

func assertAggregateMetricsJSON(t *testing.T, metrics ContinuityScanMetrics, forbidden ...string) {
	t.Helper()
	encoded, err := json.Marshal(metrics)
	if err != nil {
		t.Fatalf("json.Marshal(metrics): %v", err)
	}
	text := string(encoded)
	for _, value := range forbidden {
		if strings.Contains(text, value) {
			t.Fatalf("metrics JSON leaked %q: %s", value, text)
		}
	}
	var fields map[string]any
	if err := json.Unmarshal(encoded, &fields); err != nil {
		t.Fatalf("unmarshal metrics: %v", err)
	}
	wantFields := []string{"duration_ms", "bytes_read", "entries_read", "truncated", "outcome", "errors"}
	if len(fields) != len(wantFields) {
		t.Fatalf("metrics JSON fields = %v, want exactly %v", fields, wantFields)
	}
	for _, key := range wantFields {
		if _, ok := fields[key]; !ok {
			t.Fatalf("metrics JSON missing %q: %s", key, text)
		}
	}
}

func TestReadHandoffConfirmationWithMetricsReportsOnlyAggregateScanData(t *testing.T) {
	scope, project := newContinuityMetricsTestScope(t)
	sessionFile := writeContinuitySession(t, project, "open-code")

	confirmation, found, err, metrics := ReadHandoffConfirmationWithMetrics(sessionFile, scope)
	if err != nil || !found {
		t.Fatalf("ReadHandoffConfirmationWithMetrics = %+v found=%v err=%v, want confirmed", confirmation, found, err)
	}
	if confirmation.Project != "personal/aurelia" || confirmation.Origin != "open-code" {
		t.Fatalf("confirmation = %+v, want project personal/aurelia origin open-code", confirmation)
	}
	if metrics.Outcome != "confirmed" || metrics.Truncated {
		t.Fatalf("Outcome/Truncated = %q/%v, want confirmed/false", metrics.Outcome, metrics.Truncated)
	}
	if metrics.EntriesRead <= 0 || metrics.BytesRead <= 0 {
		t.Fatalf("EntriesRead/BytesRead = %d/%d, want positive", metrics.EntriesRead, metrics.BytesRead)
	}
	if metrics.DurationMs < 0 {
		t.Fatalf("DurationMs = %d, want >= 0", metrics.DurationMs)
	}
	assertAggregateMetricsJSON(t, metrics,
		sessionFile, filepath.Dir(sessionFile), filepath.Base(sessionFile),
		project, "personal/aurelia", "private handoff body", "open-code",
		"session-1", "u1", "h1",
	)
}

func TestReadHandoffConfirmationWithMetricsTruncationIsUnknown(t *testing.T) {
	scope, project := newContinuityMetricsTestScope(t)
	header := fmt.Sprintf(`{"type":"session","id":"session-1","cwd":%q}`, project)

	assertTruncatedUnknown := func(t *testing.T, sessionFile string) ContinuityScanMetrics {
		t.Helper()
		confirmation, found, err, metrics := ReadHandoffConfirmationWithMetrics(sessionFile, scope)
		if err == nil || found {
			t.Fatalf("ReadHandoffConfirmationWithMetrics = %+v found=%v err=%v, want inconclusive error without confirmation", confirmation, found, err)
		}
		if confirmation.Project != "" || confirmation.Origin != "" {
			t.Fatalf("confirmation = %+v, want no confirmation metadata", confirmation)
		}
		if !metrics.Truncated || metrics.Outcome != "unknown" {
			t.Fatalf("Truncated/Outcome = %v/%q, want true/unknown", metrics.Truncated, metrics.Outcome)
		}
		if metrics.Errors != 1 {
			t.Fatalf("Errors = %d, want 1", metrics.Errors)
		}
		return metrics
	}

	t.Run("entries window", func(t *testing.T) {
		lines := []string{
			header,
			`{"type":"message","id":"u0","parentId":null,"message":{"role":"user"}}`,
		}
		parent := "u0"
		for i := 1; i <= continuityScanMaxEntries; i++ {
			id := fmt.Sprintf("u%d", i)
			lines = append(lines, fmt.Sprintf(`{"type":"message","id":"%s","parentId":"%s","message":{"role":"user"}}`, id, parent))
			parent = id
		}
		metrics := assertTruncatedUnknown(t, writeRawContinuitySession(t, lines...))
		if metrics.EntriesRead != continuityScanMaxEntries {
			t.Fatalf("EntriesRead = %d, want %d", metrics.EntriesRead, continuityScanMaxEntries)
		}
		if metrics.BytesRead <= 0 {
			t.Fatalf("BytesRead = %d, want positive", metrics.BytesRead)
		}
	})

	t.Run("bytes window", func(t *testing.T) {
		sessionFile := writeRawContinuitySession(t,
			header,
			fmt.Sprintf(`{"type":"message","id":"u1","parentId":null,"message":{"role":"user","content":"%s"}}`, strings.Repeat("x", continuityScanMaxBytes+1)),
		)
		metrics := assertTruncatedUnknown(t, sessionFile)
		if metrics.BytesRead <= 0 || metrics.BytesRead > continuityScanMaxBytes+1 {
			t.Fatalf("BytesRead = %d, want within read bound", metrics.BytesRead)
		}
	})
}

func assertUnknownScanError(t *testing.T, sessionFile string, scope Scope) ContinuityScanMetrics {
	t.Helper()
	confirmation, found, err, metrics := ReadHandoffConfirmationWithMetrics(sessionFile, scope)
	if err == nil || found || confirmation.Project != "" || confirmation.Origin != "" {
		t.Fatalf("ReadHandoffConfirmationWithMetrics = %+v found=%v err=%v, want inconclusive error", confirmation, found, err)
	}
	if metrics.Outcome != "unknown" || metrics.Errors != 1 {
		t.Fatalf("Outcome/Errors = %q/%d, want unknown/1", metrics.Outcome, metrics.Errors)
	}
	public, publicFound, publicErr := ReadHandoffConfirmation(sessionFile, scope)
	if publicErr == nil || publicFound || public.Project != "" || public.Origin != "" {
		t.Fatalf("ReadHandoffConfirmation = %+v found=%v err=%v, want same inconclusive error", public, publicFound, publicErr)
	}
	return metrics
}

func TestReadHandoffConfirmationWithMetricsKeepsPartialWindowOnErrors(t *testing.T) {
	scope, project := newContinuityMetricsTestScope(t)
	header := fmt.Sprintf(`{"type":"session","id":"session-1","cwd":%q}`, project)

	t.Run("decode invalid after entries", func(t *testing.T) {
		sessionFile := writeRawContinuitySession(t, header,
			`{"type":"message","id":"u1","parentId":null,"message":{"role":"user"}}`,
			`{"type":"message","id":"u2","parentId":"u1","message":{"role":"user"}}`,
			`{not-json`,
		)
		metrics := assertUnknownScanError(t, sessionFile, scope)
		if metrics.Truncated {
			t.Fatal("Truncated = true, want false")
		}
		if metrics.EntriesRead != 2 {
			t.Fatalf("EntriesRead = %d, want 2", metrics.EntriesRead)
		}
		if metrics.BytesRead <= 0 {
			t.Fatalf("BytesRead = %d, want positive", metrics.BytesRead)
		}
	})

	t.Run("header over 1 MiB", func(t *testing.T) {
		bigHeader := fmt.Sprintf(`{"type":"session","id":"session-1","cwd":%q,"pad":"%s"}`, project, strings.Repeat("x", continuityScanMaxBytes+1))
		sessionFile := writeRawContinuitySession(t, bigHeader)
		metrics := assertUnknownScanError(t, sessionFile, scope)
		if !metrics.Truncated {
			t.Fatal("Truncated = false, want true")
		}
		if metrics.EntriesRead != 0 {
			t.Fatalf("EntriesRead = %d, want 0", metrics.EntriesRead)
		}
		if metrics.BytesRead <= 0 || metrics.BytesRead > continuityScanMaxBytes+1 {
			t.Fatalf("BytesRead = %d, want within read bound", metrics.BytesRead)
		}
	})
}

func snapshotSessionFile(t *testing.T, path string) (os.FileInfo, []byte) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat session: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read session: %v", err)
	}
	return info, data
}

func assertOnlySessionInDir(t *testing.T, path string) {
	t.Helper()
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatalf("read session dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(path) {
		t.Fatalf("session dir entries = %v, want only %q", entries, filepath.Base(path))
	}
}

func assertSessionUnchanged(t *testing.T, path string, wantInfo os.FileInfo, wantBytes []byte) {
	t.Helper()
	info, data := snapshotSessionFile(t, path)
	if !bytes.Equal(wantBytes, data) {
		t.Fatal("scan modified session file bytes")
	}
	if info.Mode() != wantInfo.Mode() {
		t.Fatalf("mode changed %v -> %v", wantInfo.Mode(), info.Mode())
	}
	assertOnlySessionInDir(t, path)
}

func TestReadHandoffConfirmationWithMetricsIsReadOnlyAndUncached(t *testing.T) {
	scope, project := newContinuityMetricsTestScope(t)
	sessionFile := writeContinuitySession(t, project, "")
	infoBefore, bytesBefore := snapshotSessionFile(t, sessionFile)

	confirmation, found, err, metrics := ReadHandoffConfirmationWithMetrics(sessionFile, scope)
	if err != nil || found || confirmation.Project != "" || confirmation.Origin != "" {
		t.Fatalf("first scan = %+v found=%v err=%v, want no evidence", confirmation, found, err)
	}
	if metrics.Outcome != "none" || metrics.Truncated || metrics.Errors != 0 {
		t.Fatalf("first metrics = %+v, want outcome none without truncation/errors", metrics)
	}
	assertSessionUnchanged(t, sessionFile, infoBefore, bytesBefore)

	appendHandoffEntry(t, sessionFile)
	confirmation, found, err, metrics = ReadHandoffConfirmationWithMetrics(sessionFile, scope)
	if err != nil || !found || confirmation.Project != "personal/aurelia" || confirmation.Origin != "open-code" {
		t.Fatalf("second scan = %+v found=%v err=%v, want confirmed open-code", confirmation, found, err)
	}
	if metrics.Outcome != "confirmed" || metrics.Truncated {
		t.Fatalf("second metrics = %+v, want confirmed without truncation", metrics)
	}
	assertOnlySessionInDir(t, sessionFile)
}

func appendHandoffEntry(t *testing.T, sessionFile string) {
	t.Helper()
	entry := continuityHandoffEntryJSON(t, "h2", "u1", "open-code")
	file, err := os.OpenFile(sessionFile, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatalf("open session for append: %v", err)
	}
	if _, err := file.WriteString(entry + "\n"); err != nil {
		_ = file.Close()
		t.Fatalf("append handoff entry: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close session after append: %v", err)
	}
}
