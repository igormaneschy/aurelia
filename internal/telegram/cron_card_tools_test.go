package telegram

import (
	"fmt"
	"strings"
	"testing"
	"time"

	telebot "gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/cron"
)

// toolGrantReview grants two tools of one server; the card must name each tool.
func toolGrantReview(job cron.CronJob) *cron.ApprovalReview {
	review := activationTestReview(job, "cccccccccccccccc", "tok-tools", "execute_safe")
	review.AllowedTools = []string{"mcp"}
	review.MCPServers = []string{"google"}
	review.MCPTools = map[string][]string{"google": {"calendar_get_event", "calendar_list_events"}}
	review.MCPConfigHash = strings.Repeat("a", 64)
	return review
}

func pendingToolCard(job cron.CronJob, review *cron.ApprovalReview, inGroup bool) string {
	v := cronViewData{Job: job, Review: review, InGroup: inGroup, Now: time.Now(), Loc: time.UTC,
		TZName: "UTC", HereChatID: 500, HereThreadID: 7}
	return renderCronConfirmation(v, cronConfirmCreatedPending)
}

func TestToolGrantCardListsEachToolWithoutHash(t *testing.T) {
	job := activationTestJob("job-tool-card")
	text := pendingToolCard(job, toolGrantReview(job), false)
	for _, want := range []string{"\n  - google/calendar_get_event", "\n  - google/calendar_list_events",
		"Somente as ferramentas listadas podem ser chamadas."} {
		if !strings.Contains(text, want) {
			t.Errorf("card missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "(config ") {
		t.Errorf("card shows the MCP config hash:\n%s", text)
	}
}

// Characterisation: a whole-server card keeps its permission block exactly.
func TestWholeServerCardKeepsPermissionBlock(t *testing.T) {
	job := activationTestJob("job-whole")
	review := activationTestReview(job, "dddddddddddddddd", "tok-whole", "execute_safe")
	review.MCPServers = []string{"notebooklm"}
	review.MCPConfigHash = strings.Repeat("a", 64)
	text := pendingToolCard(job, review, false)
	want := "Permissões:\nPerfil: execute_safe\nFerramentas: Read, Grep\nServidores MCP: notebooklm\nMemória admin: não"
	if !strings.Contains(text, want) {
		t.Errorf("whole-server permission block changed:\n%s", text)
	}
	if strings.Contains(text, "Somente as ferramentas") {
		t.Errorf("whole-server card states a tool-only rule:\n%s", text)
	}
}

func TestCardStartsCwdLineAfterPermissionBlock(t *testing.T) {
	job := activationTestJob("job-cwd-line")
	review := activationTestReview(job, "eeeeeeeeeeeeeeee", "tok-cwd", "execute_safe")
	text := pendingToolCard(job, review, false)
	if !strings.Contains(text, "Memória admin: não\nDiretório: ") {
		t.Errorf("Diretório is not on its own line after the permission block:\n%s", text)
	}
}

func TestMixedGrantCardNamesServerAndTools(t *testing.T) {
	job := activationTestJob("job-mixed")
	review := toolGrantReview(job)
	review.MCPServers = []string{"google", "notebooklm"}
	text := pendingToolCard(job, review, false)
	for _, want := range []string{"Servidores MCP: notebooklm\n  - google/calendar_get_event",
		"Servidores por ferramenta aceitam só as listadas"} {
		if !strings.Contains(text, want) {
			t.Errorf("mixed card missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Somente as ferramentas listadas podem ser chamadas.") {
		t.Errorf("mixed card claims a tool-only rule for whole servers too:\n%s", text)
	}
}

func TestToolNamesAreHTMLEscapedOnCard(t *testing.T) {
	job := activationTestJob("job-html")
	review := toolGrantReview(job)
	review.MCPTools = map[string][]string{"google": {"calendar<b>x</b>"}}
	text := pendingToolCard(job, review, false)
	if !strings.Contains(text, "google/calendar&lt;b&gt;x&lt;/b&gt;") || strings.Contains(text, "<b>x</b>") {
		t.Errorf("tool name not escaped:\n%s", text)
	}
}

// Ativar is withheld for a long list; the list itself is never cut.
func TestLongToolListWithholdsAtivarWithoutCuttingList(t *testing.T) {
	job := activationTestJob("job-long")
	review := toolGrantReview(job)
	tools := make([]string, 0, 200)
	for i := 0; i < 200; i++ {
		tools = append(tools, fmt.Sprintf("calendar_tool_%03d", i))
	}
	review.MCPTools = map[string][]string{"google": tools}
	v := cronViewData{Job: job, Review: review, Now: time.Now(), Loc: time.UTC, TZName: "UTC",
		HereChatID: 500, HereThreadID: 7, State: cronConfirmActivationCard}
	if cronTaskFitsBudget(v, cronTelegramMessageLimit) {
		t.Fatal("a list of 200 tools must withhold Ativar")
	}
	text := pendingToolCard(job, review, false)
	for _, tool := range tools {
		if !strings.Contains(text, "google/"+tool) {
			t.Fatalf("tool %s was cut from the card", tool)
		}
	}
}

func TestConfirmCronCreationShowsEachGrantedTool(t *testing.T) {
	job := activationTestJob("job-tool-flow")
	svc := &fakeCronCommandService{jobs: []cron.CronJob{job}}
	act := &fakeCronActivation{review: toolGrantReview(job)}
	bc := testActivationController(svc, act)
	c := newTestTelegramContext(500, 7, 100, "")
	c.chat.Type = telebot.ChatPrivate
	if err := bc.confirmCronCreation(c, job.ID, "100", false, true, "", time.UTC); err != nil {
		t.Fatal(err)
	}
	if len(c.sentTexts) != 1 || !strings.Contains(c.sentTexts[0], "\n  - google/calendar_list_events") {
		t.Fatalf("creation reply does not name the granted tools: %#v", c.sentTexts)
	}
}

func TestGroupCardShowsToolNamesWithoutHash(t *testing.T) {
	job := activationTestJob("job-group-tools")
	text := pendingToolCard(job, toolGrantReview(job), true)
	if !strings.Contains(text, "\n  - google/calendar_get_event") || strings.Contains(text, "(config ") {
		t.Errorf("group card must name tools and hide the hash:\n%s", text)
	}
}
