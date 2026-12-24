package telegram

import (
	"context"
	"errors"
	"log"
	"time"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/cron"
	"github.com/igormaneschy/aurelia/internal/security"
)

// The activation flow owns Ativar: direct requests with default permissions
// are confirmed in-process at creation; everything else stays pending until
// the owner taps Ativar on the creation reply, card or menu detail.
// Ativar is stateless across restarts — a fresh Begin re-prepares from
// stored state — and a digest mismatch refreshes the surface instead of
// confirming. ReviewDigest is presentation-only and is never the tap
// comparison.

// cronActivationService is the review surface of the activation flow.
// *cron.ApprovalReviews satisfies it; tests supply a fake.
type cronActivationService interface {
	Begin(ctx context.Context, jobID, owner string) (*cron.ApprovalReview, error)
	Confirm(ctx context.Context, token, owner string) error
	ReviewDigest(ctx context.Context, jobID, owner string) (*cron.ApprovalReview, error)
}

// activationService resolves the review surface: the test seam first, then
// the production wiring.
func (bc *BotController) activationService() cronActivationService {
	if bc.cronActivation != nil {
		return bc.cronActivation
	}
	if bc.cronReviews != nil {
		return bc.cronReviews
	}
	return nil
}

// cronRequestIsDirect reports whether the live message carries the owner's
// own scheduling content, failing closed: a missing context, message or
// sender is not direct. Forwarded messages — text, voice or otherwise — are
// not direct (IsForwarded, Origin, AutomaticForward, via_bot and sender_chat
// all mark forwarding). Photo, document and caption text are not direct
// either: image-document captions reach the command matcher
// (handleImageDocument re-sends the caption through processInput), so
// caption text is never the sender's own command text. Replying to another
// message does not disqualify the sender's own text; quoted content never
// becomes part of c.Text().
func cronRequestIsDirect(c telebot.Context) bool {
	if c == nil {
		return false
	}
	msg := c.Message()
	if msg == nil || c.Sender() == nil {
		return false
	}
	if msg.IsForwarded() || msg.Origin != nil || msg.AutomaticForward || msg.Via != nil || msg.SenderChat != nil {
		return false
	}
	if msg.Photo != nil || msg.Document != nil || msg.Caption != "" {
		return false
	}
	return true
}

// cronDirectApprovalProfiles are the effective profiles a direct request
// may auto-approve under; privileged and anything broader stay pending.
var cronDirectApprovalProfiles = map[string]bool{
	string(security.ProfileObserve):     true,
	string(security.ProfileReadOnly):    true,
	string(security.ProfileEditProject): true,
	string(security.ProfileExecuteSafe): true,
}

// runDirectCronApproval prepares the review for a just-created job and
// confirms it when every direct-request condition holds: the request came
// from the owner's own live message, the extraction is complete, the stored
// MCP grant is empty, the stored memory-admin opt-in is off, and the
// prepared effective profile is at most execute_safe. Stored eligibility is
// checked before Begin so an ineligible request never allocates a token;
// the effective profile is checked after. The decision is never stored. It
// reports success only when Confirm returned nil; every failure leaves the
// job pending.
func runDirectCronApproval(ctx context.Context, svc cronActivationService, jobID, owner string, job cron.CronJob, direct, needsActivation bool) (*cron.ApprovalReview, bool) {
	if !direct || needsActivation || svc == nil {
		return nil, false
	}
	if len(job.MCPServers) > 0 || job.AllowMemoryAdmin {
		return nil, false
	}
	review, err := svc.Begin(ctx, jobID, owner)
	if err != nil {
		log.Printf("cron activation: direct review for job %s: %v", jobID, err)
		return nil, false
	}
	if !cronDirectApprovalEligible(review) {
		return review, false
	}
	if err := svc.Confirm(ctx, review.Token, owner); err != nil {
		log.Printf("cron activation: direct confirm for job %s: %v", jobID, err)
		return review, false
	}
	return review, true
}

// cronDirectApprovalEligible checks the stored definition and the prepared
// effective permissions against the default-permissions requirement.
func cronDirectApprovalEligible(review *cron.ApprovalReview) bool {
	if review == nil {
		return false
	}
	if len(review.Job.MCPServers) > 0 || len(review.MCPServers) > 0 {
		return false
	}
	if review.Job.AllowMemoryAdmin || review.AllowMemoryAdmin {
		return false
	}
	return cronDirectApprovalProfiles[review.Security.Profile]
}

const (
	cronCreationUnavailableMessage = "Agendamento criado. Abra /cron para ver os detalhes e gerenciar o job."
	cronExpiredOneShotMessage      = "Este agendamento pontual expirou e não pode mais ser aprovado. Crie um novo com /cron once."

	// cronActivationRefreshNote follows a refreshed activation card; it is
	// a fixed part of that surface's message budget.
	cronActivationRefreshNote = "\n\nO job mudou desde este cartão; toque em Ativar de novo para confirmar o estado atual."
)

// confirmCronCreation is the single reply path for created jobs — both
// /cron add|once and natural language end here: it attempts the direct
// approval, then sends exactly one confirmation in the originating thread.
// It never reports the job active unless Confirm returned nil.
func (bc *BotController) confirmCronCreation(c telebot.Context, jobID, owner string, direct, needsActivation bool, tzName string, loc *time.Location) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	job, err := bc.storedCronJob(ctx, owner, jobID)
	if err != nil || job == nil {
		log.Printf("cron confirmation: stored job %s unavailable for owner %s: %v", jobID, owner, err)
		return c.Send(cronCreationUnavailableMessage, &telebot.SendOptions{ThreadID: c.Message().ThreadID})
	}
	review, approved := runDirectCronApproval(ctx, bc.activationService(), jobID, owner, *job, direct, needsActivation)
	if review == nil {
		review = bc.pendingReviewForDisplay(ctx, jobID, owner)
	}
	state := cronConfirmCreatedPending
	if approved {
		state = cronConfirmCreatedActive
	}
	v := bc.cronViewForChat(c, *job)
	v.Review = review
	v.Loc, v.TZName = loc, tzName
	digest := ""
	if state == cronConfirmCreatedPending && review != nil &&
		cronActivationOffered(*job, v) && cronTaskFitsBudget(v, cronTelegramMessageLimit) {
		digest = review.Digest
	}
	text := renderCronConfirmation(v, state)
	markup := cronConfirmationMarkup(*job, state, digest)
	opts := &telebot.SendOptions{ThreadID: v.HereThreadID, ParseMode: telebot.ModeHTML}
	if err := c.Send(text, opts, markup); err != nil {
		log.Printf("cron confirmation: send for job %s: %v", jobID, err)
		return err
	}
	return nil
}

// pendingReviewForDisplay prepares presentation-only review data for a
// pending job. ReviewDigest allocates no token and is never used for the
// Ativar tap comparison.
func (bc *BotController) pendingReviewForDisplay(ctx context.Context, jobID, owner string) *cron.ApprovalReview {
	svc := bc.activationService()
	if svc == nil {
		return nil
	}
	review, err := svc.ReviewDigest(ctx, jobID, owner)
	if err != nil {
		log.Printf("cron confirmation: review digest for job %s: %v", jobID, err)
		return nil
	}
	return review
}

// storedCronJob fetches a created job from the owner's stored jobs.
func (bc *BotController) storedCronJob(ctx context.Context, owner, jobID string) (*cron.CronJob, error) {
	jobs, err := bc.cronHandler.service.ListJobsByOwner(ctx, owner)
	if err != nil {
		return nil, err
	}
	for i := range jobs {
		if jobs[i].ID == jobID {
			job := jobs[i]
			return &job, nil
		}
	}
	return nil, nil
}

// cronJobCanRun reports whether a job can still run: anything but a
// concluded one-shot (inactive, no next run). Concluded jobs are neither
// resumable nor activatable.
func cronJobCanRun(job cron.CronJob) bool {
	return job.Active || job.NextRunAt != nil || job.ScheduleType != "once"
}

// cronActivationOffered reports whether an Ativar button may be offered on
// a surface: the job is pending and can still run, and unsafe group content
// withholds both the task and the button (the private review remains). An
// active job is unaffected.
func cronActivationOffered(job cron.CronJob, v cronViewData) bool {
	if !cronPending(job) || !cronJobCanRun(job) {
		return false
	}
	if v.InGroup && (v.Review == nil || !cronTaskSafeForGroup(job, cronReviewSensitivePaths(v.Review))) {
		return false
	}
	return true
}

// cronOneShotExpired reports whether a one-shot's run time has passed: the
// approval transaction rejects it, so activation must not offer to approve.
func cronOneShotExpired(job cron.CronJob, now time.Time) bool {
	return job.ScheduleType == "once" && job.RunAt != nil && !job.RunAt.After(now)
}

// cronMenuActivate handles an Ativar tap on a creation reply, activation
// card or menu detail. It is owner-scoped (the job resolves only among the
// owner's jobs), harmless for already approved or deleted jobs, and
// stateless across restarts. The tap's digest is compared with the digest
// a fresh Begin returns — never with ReviewDigest — and only a nil Confirm
// is reported active.
func (bc *BotController) cronMenuActivate(c telebot.Context, owner, token, digest string) error {
	if bc.activationService() == nil {
		return c.Edit("Ativação indisponível no momento.")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	job, err := bc.resolveCronMenuJob(ctx, owner, token, c)
	if err != nil || job == nil {
		if err != nil {
			log.Printf("cron activation: resolve job token %s for owner %s: %v", token, owner, err)
		}
		return bc.cronJobGone(c)
	}
	if job.ApprovalRecorded {
		return c.Edit("Este job já está aprovado.")
	}
	if cronOneShotExpired(*job, time.Now()) {
		return c.Edit(cronExpiredOneShotMessage)
	}
	review, err := bc.activationService().Begin(ctx, job.ID, owner)
	if err != nil {
		log.Printf("cron activation: begin for job %s: %v", job.ID, err)
		return c.Edit("Não foi possível ativar agora; o job continua pendente. Tente novamente.")
	}
	if review.Digest != digest {
		return bc.refreshCronActivation(c, *job, review)
	}
	if err := bc.activationService().Confirm(ctx, review.Token, owner); err != nil {
		if errors.Is(err, cron.ErrOneShotRunAtReached) {
			return c.Edit(cronExpiredOneShotMessage)
		}
		// The confirmation may have landed despite the error (a retry
		// racing a lost response): re-read before reporting pending.
		if fresh, rerr := bc.resolveCronMenuJob(ctx, owner, token, c); rerr == nil && fresh != nil && fresh.ApprovalRecorded {
			return bc.renderCronActive(c, *fresh, review)
		}
		log.Printf("cron activation: confirm for job %s: %v", job.ID, err)
		return c.Edit("A confirmação não pôde ser concluída; o job continua pendente. Toque em Ativar de novo.")
	}
	return bc.renderCronActive(c, *job, review)
}

// refreshCronActivation re-renders the activation surface with current data
// after a digest mismatch and asks for another tap. The refreshed button
// carries the digest from this fresh preparation, so the next tap compares
// against its own Begin.
func (bc *BotController) refreshCronActivation(c telebot.Context, job cron.CronJob, review *cron.ApprovalReview) error {
	v := bc.cronViewForChat(c, review.Job)
	v.Review = review
	limit := cronTelegramMessageLimit - len(cronActivationRefreshNote)
	text := renderCronConfirmationBudget(v, cronConfirmCreatedPending, limit) + cronActivationRefreshNote
	digest := ""
	if cronActivationOffered(review.Job, v) && cronTaskFitsBudget(v, limit) {
		digest = review.Digest
	}
	markup := cronConfirmationMarkup(review.Job, cronConfirmCreatedPending, digest)
	return c.Edit(text, &telebot.SendOptions{ParseMode: telebot.ModeHTML}, markup)
}

// renderCronActive edits the tapped surface to the active state. Only
// reached when Confirm returned nil or a re-read shows the approval is
// recorded.
func (bc *BotController) renderCronActive(c telebot.Context, job cron.CronJob, review *cron.ApprovalReview) error {
	v := bc.cronViewForChat(c, job)
	v.Review = review
	text := renderCronConfirmation(v, cronConfirmActivated)
	markup := cronConfirmationMarkup(job, cronConfirmActivated, "")
	return c.Edit(text, &telebot.SendOptions{ParseMode: telebot.ModeHTML}, markup)
}
