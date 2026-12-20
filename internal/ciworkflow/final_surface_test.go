package ciworkflow

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func TestFinalWorkflowSurface(t *testing.T) {
	dir := filepath.Join(repoRoot(t), ".github", "workflows")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read workflows dir: %v", err)
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	want := []string{"ci.yml", "gitleaks.yml"}
	if strings.Join(names, "|") != strings.Join(want, "|") {
		t.Fatalf("workflow files = %v, want exactly %v", names, want)
	}
	ciWF, _ := loadWorkflow(t, "ci.yml")
	ciJobs := workflowJobs(t, ciWF)
	for _, legacyID := range []string{"golangci", "govulncheck", "tui-build"} {
		if _, ok := ciJobs[legacyID]; ok {
			t.Errorf("ci.yml must not define legacy dedicated job %q", legacyID)
		}
	}
	required, ok := ciJobs["ci-required"]
	if !ok {
		t.Fatal("ci.yml must preserve the ci-required aggregator job")
	}
	if name := asString(t, asMap(t, required, "ci-required")["name"], "ci-required.name"); name != "ci-required" {
		t.Errorf("ci-required visible name = %q, want ci-required", name)
	}
	gitleaksWF, _ := loadWorkflow(t, "gitleaks.yml")
	gitleaksJobs := workflowJobs(t, gitleaksWF)
	if len(gitleaksJobs) != 1 {
		t.Errorf("gitleaks.yml jobs = %v, want only scan", sortedKeys(gitleaksJobs))
	}
	if _, ok := gitleaksJobs["scan"]; !ok {
		t.Error("gitleaks.yml must define scan")
	}
	if _, ok := ciJobs["scan"]; ok {
		t.Error("ci.yml must not define scan")
	}
	for _, identity := range allWorkflowJobIdentities(t) {
		if strings.HasPrefix(identity.id, "next-") || strings.HasPrefix(identity.name, "next-") {
			t.Errorf("staging identity remains in final workflows: %+v", identity)
		}
	}
	assertUniqueWorkflowIdentities(t)
}

func assertFinalTUIRestrictedUpload(t *testing.T, id string, step map[string]any) {
	t.Helper()
	condition := asString(t, step["if"], id+".upload.if")
	for _, want := range []string{
		"github.event_name == 'release'",
		"github.event_name == 'workflow_dispatch'",
		"github.event_name == 'push'",
		"startsWith(github.ref, 'refs/tags/v')",
	} {
		if !strings.Contains(condition, want) {
			t.Errorf("%s upload condition %q missing %q", id, condition, want)
		}
	}
	uploadWith := asMap(t, step["with"], id+".upload.with")
	target := strings.TrimPrefix(id, "tui-")
	for key, wantValue := range map[string]string{
		"name":              "aurelia-tui-" + target,
		"path":              "dist/aurelia-tui-" + target,
		"if-no-files-found": "error",
	} {
		if got := asString(t, uploadWith[key], id+".upload."+key); got != wantValue {
			t.Errorf("%s upload %s = %q, want %q", id, key, got, wantValue)
		}
	}
}
