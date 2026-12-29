package main

import (
	"context"
	"log"
	"time"

	"github.com/igormaneschy/aurelia/internal/telegram"
)

// The activation-card dispatcher runs beside the cron scheduler. It exists only
// when Telegram and cron are both enabled, because cards are Telegram messages.

// cardDispatcherStopTimeout bounds how long shutdown waits for an in-flight poll.
var cardDispatcherStopTimeout = 5 * time.Second

// cardRunner is the dispatcher seam; *cron.ActivationCardDispatcher satisfies it.
type cardRunner interface {
	Run(ctx context.Context, interval time.Duration)
}

// startCronCardDispatcher wires and launches the dispatcher when both features are on.
func (a *app) startCronCardDispatcher(cronEnabled, telegramEnabled bool) {
	if !cronEnabled || !telegramEnabled || a.bot == nil || a.cronStore == nil {
		return
	}
	if notices := a.bot.NewCronApprovalNoticeDispatcher(a.cronStore); notices != nil {
		goSafe("approval notice dispatcher", func() { notices.Run(a.cronCtx, telegram.CronCardPollInterval) })
	}
	dispatcher := a.bot.NewCronCardDispatcher(a.cronStore)
	if dispatcher == nil {
		log.Printf("activation cards disabled: no approval review service")
		return
	}
	a.launchCardRunner(dispatcher)
}

// launchCardRunner runs r under the daemon's cron context. cardDone closes when
// Run returns, so shutdown can wait for a clean stop before the cron store closes.
func (a *app) launchCardRunner(r cardRunner) {
	done := make(chan struct{})
	a.cardDone = done
	goSafe("activation card dispatcher", func() {
		defer close(done)
		r.Run(a.cronCtx, telegram.CronCardPollInterval)
	})
}

// waitCronCardDispatcher blocks until the runner returns or the deadline passes.
func (a *app) waitCronCardDispatcher() {
	if a.cardDone == nil {
		return
	}
	select {
	case <-a.cardDone:
	case <-time.After(cardDispatcherStopTimeout):
		log.Printf("Warning: activation card dispatcher did not stop before shutdown deadline")
	}
}
