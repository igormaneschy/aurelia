package pipeline

import (
	"strings"
	"testing"
)

func TestBuildCronInstructionsMentionsApproval(t *testing.T) {
	service := &Service{exePath: "/opt/aurelia/bin/aurelia"}
	instructions := service.buildCronInstructions(4242, 123)

	for _, want := range []string{
		"/opt/aurelia/bin/aurelia cron add",
		"--chat-id 4242",
		"--owner-user-id 123",
		"/cron review <id>",
		"stay pending",
	} {
		if !strings.Contains(instructions, want) {
			t.Errorf("cron instructions missing %q:\n%s", want, instructions)
		}
	}
}
