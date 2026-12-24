package telegram

import (
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/cron"
)

// groupLeakCwd is a real-looking directory: a group view must never show it,
// while the private view must.
const groupLeakCwd = "/Users/igor/projetos/aurelia"

func groupCwdView(inGroup bool) (cron.CronJob, cronViewData) {
	job := activationTestJob("job-cwd")
	job.Cwd = groupLeakCwd
	review := activationTestReview(job, "abababababababab", "tok-cwd", "execute_safe")
	review.Security.Cwd = groupLeakCwd
	return job, cronViewData{Job: job, Review: review, InGroup: inGroup}
}

func TestGroupViewsNeverShowTheDirectory(t *testing.T) {
	renders := map[string]func(cron.CronJob, cronViewData) string{
		"creation reply": func(_ cron.CronJob, v cronViewData) string {
			return renderCronConfirmation(v, cronConfirmCreatedPending)
		},
		"activation card": func(_ cron.CronJob, v cronViewData) string {
			return renderCronConfirmation(v, cronConfirmActivationCard)
		},
		"refreshed card": func(_ cron.CronJob, v cronViewData) string {
			return renderCronConfirmationBudget(v, cronConfirmCreatedPending, cronTelegramMessageLimit)
		},
		"dispatcher card": func(_ cron.CronJob, v cronViewData) string {
			return renderCronConfirmationBudget(v, cronConfirmActivationCard, cronTelegramMessageLimit)
		},
		"job detail": func(job cron.CronJob, v cronViewData) string {
			return formatCronJobDetail(job, v)
		},
	}
	for name, render := range renders {
		t.Run(name, func(t *testing.T) {
			job, group := groupCwdView(true)
			if got := render(job, group); strings.Contains(got, groupLeakCwd) {
				t.Fatalf("group %s shows the directory:\n%s", name, got)
			}
		})
	}
}

func TestPrivateViewsShowTheDirectory(t *testing.T) {
	job, private := groupCwdView(false)
	if got := renderCronConfirmation(private, cronConfirmActivationCard); !strings.Contains(got, "Diretório: "+groupLeakCwd) {
		t.Fatalf("private activation card must show the directory:\n%s", got)
	}
	if got := formatCronJobDetail(job, private); !strings.Contains(got, "Diretório: "+groupLeakCwd) {
		t.Fatalf("private job detail must show the directory:\n%s", got)
	}
}
