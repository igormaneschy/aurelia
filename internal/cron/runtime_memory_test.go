package cron

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/persona"
)

type cronMemoryFileSnapshot struct {
	data []byte
	mode os.FileMode
}

func newCronTestCanonicalPersona(t *testing.T, memoryDir string) *persona.CanonicalIdentityService {
	t.Helper()
	identityDir := t.TempDir()
	identityPath := filepath.Join(identityDir, "IDENTITY.md")
	soulPath := filepath.Join(identityDir, "SOUL.md")
	userPath := filepath.Join(identityDir, "USER.md")
	if err := os.WriteFile(identityPath, []byte("---\nname: \"Aurelia\"\nrole: \"Assistant\"\n---\nAURELIA_IDENTITY_BODY"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(soulPath, []byte("# Soul\nAURELIA_SOUL_BODY"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userPath, []byte("# User\nAURELIA_USER_BODY"), 0o640); err != nil {
		t.Fatal(err)
	}
	return persona.NewCanonicalIdentityService(
		identityPath,
		soulPath,
		userPath,
		filepath.Join(memoryDir, "OWNER_PLAYBOOK.md"),
		filepath.Join(memoryDir, "LESSONS_LEARNED.md"),
		"",
	)
}

func writeCronMemoryFixtures(t *testing.T, dir string, files map[string]string) map[string]cronMemoryFileSnapshot {
	t.Helper()
	before := make(map[string]cronMemoryFileSnapshot, len(files))
	for name, content := range files {
		full := filepath.Join(dir, name)
		if err := os.WriteFile(full, []byte(content), 0o640); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(full)
		if err != nil {
			t.Fatal(err)
		}
		before[name] = cronMemoryFileSnapshot{data: []byte(content), mode: info.Mode()}
	}
	return before
}

func assertCronMemoryFixturesUnchanged(t *testing.T, dir string, before map[string]cronMemoryFileSnapshot) {
	t.Helper()
	for name, snap := range before {
		full := filepath.Join(dir, name)
		data, err := os.ReadFile(full)
		if err != nil {
			t.Fatalf("memory file %s removed or unreadable: %v", name, err)
		}
		if string(data) != string(snap.data) {
			t.Fatalf("memory file %s changed: got %q, want %q", name, data, snap.data)
		}
		info, err := os.Stat(full)
		if err != nil {
			t.Fatalf("stat %s: %v", name, err)
		}
		if info.Mode() != snap.mode {
			t.Fatalf("memory file %s mode changed: got %v, want %v", name, info.Mode(), snap.mode)
		}
	}
}

func TestBridgeCronRuntime_ExcludesLegacyDurableMemoryFromPrompt(t *testing.T) {
	t.Parallel()

	memoryDir := t.TempDir()
	writeCronMemoryFixtures(t, memoryDir, map[string]string{
		"MEMORY.md": "LEGACY_MEMORY_MARKER",
		"notes.md":  "LEGACY_NOTES_MARKER",
	})

	runtime := NewBridgeCronRuntime(nil, &fakeRegistry{}, newCronTestCanonicalPersona(t, memoryDir), "", "")

	req, err := runtime.prepareJobRequest(context.Background(), CronJob{ID: "job-legacy-memory", Prompt: "run"})
	if err != nil {
		t.Fatalf("prepareJobRequest() error = %v", err)
	}
	for _, marker := range []string{"LEGACY_MEMORY_MARKER", "LEGACY_NOTES_MARKER"} {
		if strings.Contains(req.Options.SystemPrompt, marker) {
			t.Fatalf("system prompt contains legacy durable marker %q: %q", marker, req.Options.SystemPrompt)
		}
	}
	for _, want := range []string{"AURELIA_IDENTITY_BODY", "AURELIA_SOUL_BODY", "AURELIA_USER_BODY"} {
		if !strings.Contains(req.Options.SystemPrompt, want) {
			t.Fatalf("system prompt missing canonical persona content %q: %q", want, req.Options.SystemPrompt)
		}
	}
}

func TestBridgeCronRuntime_PreservesPersonaPlaybookAndMemoryFiles(t *testing.T) {
	t.Parallel()

	memoryDir := t.TempDir()
	before := writeCronMemoryFixtures(t, memoryDir, map[string]string{
		"OWNER_PLAYBOOK.md":  "INTENTIONAL_PLAYBOOK_MARKER",
		"LESSONS_LEARNED.md": "INTENTIONAL_LESSONS_MARKER",
		"MEMORY.md":          "LEGACY_MEMORY_MARKER",
		"other.md":           "LEGACY_OTHER_MARKER",
	})

	runtime := NewBridgeCronRuntime(nil, &fakeRegistry{}, newCronTestCanonicalPersona(t, memoryDir), "", "")

	req, err := runtime.prepareJobRequest(context.Background(), CronJob{ID: "job-playbook", Prompt: "run"})
	if err != nil {
		t.Fatalf("prepareJobRequest() error = %v", err)
	}
	for _, want := range []string{"AURELIA_IDENTITY_BODY", "INTENTIONAL_PLAYBOOK_MARKER", "INTENTIONAL_LESSONS_MARKER"} {
		if !strings.Contains(req.Options.SystemPrompt, want) {
			t.Fatalf("system prompt missing intentional content %q: %q", want, req.Options.SystemPrompt)
		}
	}
	for _, unwanted := range []string{"LEGACY_MEMORY_MARKER", "LEGACY_OTHER_MARKER"} {
		if strings.Contains(req.Options.SystemPrompt, unwanted) {
			t.Fatalf("system prompt contains legacy durable marker %q: %q", unwanted, req.Options.SystemPrompt)
		}
	}
	assertCronMemoryFixturesUnchanged(t, memoryDir, before)
}
