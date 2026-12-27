package telegram

import (
	"context"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/projectbinding"
)

const (
	defaultTopicReconcileInterval = 6 * time.Hour
	minTopicReconcileInterval     = time.Minute
	topicProbeTimeout             = 15 * time.Second
	defaultTopicProbeRetryDelay   = 5 * time.Second
)

// topicProber reports whether a Telegram topic still exists. The bot API has
// no getForumTopic method and never emits forum_topic_deleted, so the
// production implementation probes the topic's creation message.
type topicProber interface {
	TopicExists(ctx context.Context, chatID int64, threadID int) (bool, error)
}

// botTopicProber uses setMessageReaction with an empty reaction list on the
// topic creation message. message_thread_id always equals that message's ID.
// A live topic returns ok or REACTION_EMPTY (the message exists); a deleted
// topic returns "message to react not found".
type botTopicProber struct {
	bot *telebot.Bot
}

func (p botTopicProber) TopicExists(ctx context.Context, chatID int64, threadID int) (bool, error) {
	if p.bot == nil {
		return false, fmt.Errorf("topic prober: bot is nil")
	}
	type probeResult struct {
		alive bool
		err   error
	}
	resultCh := make(chan probeResult, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				resultCh <- probeResult{err: fmt.Errorf("topic prober panic: %v", r)}
			}
		}()
		payload := map[string]interface{}{
			"chat_id":    chatID,
			"message_id": threadID,
			"reaction":   []interface{}{},
		}
		_, err := p.bot.Raw("setMessageReaction", payload)
		if err != nil {
			err = SafeError(p.bot.Token, err)
		}
		resultCh <- probeResult{alive: err == nil, err: err}
	}()
	select {
	case <-ctx.Done():
		return false, ctx.Err()
	case result := <-resultCh:
		if result.err == nil {
			return true, nil
		}
		if isTopicAliveProbeError(result.err) {
			return true, nil
		}
		if isTopicDeletedProbeError(result.err) {
			return false, nil
		}
		return false, result.err
	}
}

func isTopicAliveProbeError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "reaction_empty") ||
		strings.Contains(msg, "can't be reacted to") ||
		strings.Contains(msg, "can't react")
}

func isTopicDeletedProbeError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "message to react not found") ||
		strings.Contains(msg, "message not found") ||
		strings.Contains(msg, "thread not found")
}

// startTopicReconciler launches the background sweep that detects deleted
// topics. Telegram never notifies topic deletion, so this is a best-effort
// probe of auto-provisioned topic bindings only. Legacy/manual bindings are
// never probed.
func (bc *BotController) startTopicReconciler() {
	if bc == nil || bc.offline || bc.bindings == nil || bc.bot == nil || bc.reconcilerStop == nil {
		return
	}
	interval := topicReconcileInterval()
	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("topic reconcile: panic: %v", r)
			}
		}()
		timer := time.NewTimer(interval)
		defer timer.Stop()
		for {
			select {
			case <-bc.reconcilerStop:
				return
			case <-timer.C:
				bc.reconcileTopics(context.Background())
				timer.Reset(interval)
			}
		}
	}()
}

func topicReconcileInterval() time.Duration {
	interval := defaultTopicReconcileInterval
	raw := strings.TrimSpace(os.Getenv("AURELIA_TOPIC_RECONCILE_INTERVAL"))
	if raw == "" {
		return interval
	}
	parsed, err := time.ParseDuration(raw)
	if err != nil || parsed < minTopicReconcileInterval {
		log.Printf("topic reconcile: invalid AURELIA_TOPIC_RECONCILE_INTERVAL=%q; using %s", raw, interval)
		return interval
	}
	return parsed
}

// reconcileTopics probes every auto-provisioned topic binding. A single
// failed probe is retried before cleanup so a transient Telegram error never
// unbinds a live topic.
func (bc *BotController) reconcileTopics(ctx context.Context) {
	if bc == nil || bc.bindings == nil {
		return
	}
	prober := bc.topicProber
	if prober == nil {
		prober = botTopicProber{bot: bc.bot}
	}
	bindings, err := bc.bindings.ListAutoTopics(ctx)
	if err != nil {
		log.Printf("topic reconcile: list auto topic bindings: %v", err)
		return
	}
	for _, binding := range bindings {
		bc.reconcileTopicBinding(ctx, prober, binding)
	}
}

func (bc *BotController) reconcileTopicBinding(ctx context.Context, prober topicProber, binding projectbinding.ProjectBinding) {
	alive, err := bc.probeTopic(ctx, prober, binding.Key)
	if err != nil {
		log.Printf("topic reconcile: probe chat=%d thread=%d: %v", binding.Key.ChatID, binding.Key.ThreadID, err)
		return
	}
	if alive {
		return
	}
	if !bc.waitTopicProbeRetry() {
		return
	}
	alive, err = bc.probeTopic(ctx, prober, binding.Key)
	if err != nil {
		log.Printf("topic reconcile: retry probe chat=%d thread=%d: %v", binding.Key.ChatID, binding.Key.ThreadID, err)
		return
	}
	if alive {
		return
	}
	bc.cleanupDeletedTopic(ctx, binding)
}

func (bc *BotController) probeTopic(ctx context.Context, prober topicProber, key projectbinding.ConversationKey) (bool, error) {
	probeCtx, cancel := context.WithTimeout(ctx, topicProbeTimeout)
	defer cancel()
	return prober.TopicExists(probeCtx, key.ChatID, key.ThreadID)
}

func (bc *BotController) waitTopicProbeRetry() bool {
	delay := bc.topicProbeRetry
	if delay <= 0 {
		delay = defaultTopicProbeRetryDelay
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	if bc.reconcilerStop == nil {
		<-timer.C
		return true
	}
	select {
	case <-bc.reconcilerStop:
		return false
	case <-timer.C:
		return true
	}
}

func (bc *BotController) cleanupDeletedTopic(ctx context.Context, binding projectbinding.ProjectBinding) {
	if err := bc.bindings.Delete(ctx, binding.Key); err != nil {
		log.Printf("topic reconcile: delete binding chat=%d thread=%d: %v", binding.Key.ChatID, binding.Key.ThreadID, err)
		return
	}
	bc.ResetSessionForProjectChange(binding.Key.ChatID, binding.Key.ThreadID, binding.CreatedBy)
	if bc.sessions != nil {
		bc.sessions.ClearCwd(binding.Key.ChatID, binding.Key.ThreadID)
	}
	log.Printf("topic reconcile: removed binding chat=%d thread=%d cwd=%q (directory preserved)", binding.Key.ChatID, binding.Key.ThreadID, binding.CWD)
	bc.notifyDeletedTopic(binding)
}

func (bc *BotController) notifyDeletedTopic(binding projectbinding.ProjectBinding) {
	if bc == nil || bc.offline {
		return
	}
	text := fmt.Sprintf("🧹 Tópico removido detectado (thread %d).\n\nBinding e sessão limpos; diretório preservado em `%s`.", binding.Key.ThreadID, binding.CWD)
	if err := bc.ChatSender().SendWithThread(binding.Key.ChatID, 0, text); err != nil {
		log.Printf("topic reconcile: notify chat=%d: %v", binding.Key.ChatID, err)
	}
}
