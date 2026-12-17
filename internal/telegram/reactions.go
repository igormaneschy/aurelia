package telegram

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"strings"
	"sync"

	"gopkg.in/telebot.v3"
)

const (
	// Telegram's setMessageReaction emoji allowlist contains 🎉; ✅ yields REACTION_INVALID.
	confirmationReactionEmoji    = "🎉"
	reactionQueueCapacity        = 64
	maxSuppressedReactionEntries = 256
)

type reactionJob struct {
	bot       *telebot.Bot
	chatID    int64
	messageID int
	emoji     string
}

type reactionKey struct {
	chatID int64
	emoji  string
}

type reactionSuppressor struct {
	mu   sync.Mutex
	keys []reactionKey
}

var (
	reactionQueue       = make(chan reactionJob, reactionQueueCapacity)
	reactionJobs        sync.WaitGroup
	reactionSuppression = &reactionSuppressor{}
)

func init() { go reactionWorker() }

func (s *reactionSuppressor) suppressed(key reactionKey) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.keys {
		if existing == key {
			return true
		}
	}
	return false
}

func (s *reactionSuppressor) mark(key reactionKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.keys {
		if existing == key {
			return
		}
	}
	if len(s.keys) >= maxSuppressedReactionEntries {
		s.keys = s.keys[1:]
	}
	s.keys = append(s.keys, key)
}

// enqueueReaction schedules optional feedback without blocking the handler.
func enqueueReaction(bot *telebot.Bot, chatID int64, messageID int, emoji string) bool {
	if bot == nil || chatID == 0 || messageID == 0 || emoji == "" {
		return false
	}
	if reactionSuppression.suppressed(reactionKey{chatID: chatID, emoji: emoji}) {
		return false
	}
	reactionJobs.Add(1)
	select {
	case reactionQueue <- reactionJob{bot: bot, chatID: chatID, messageID: messageID, emoji: emoji}:
		return true
	default:
		reactionJobs.Done()
		log.Printf("telegram reaction %q dropped: queue full", emoji)
		return false
	}
}

func reactionWorker() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("telegram reaction worker panic: %v", r)
		}
	}()
	for job := range reactionQueue {
		processReactionJob(job)
	}
}

func processReactionJob(job reactionJob) {
	defer reactionJobs.Done()
	defer func() {
		if r := recover(); r != nil {
			log.Printf("telegram reaction panic: %v", r)
		}
	}()
	key := reactionKey{chatID: job.chatID, emoji: job.emoji}
	if reactionSuppression.suppressed(key) {
		return
	}
	msg := &telebot.Message{ID: job.messageID, Chat: &telebot.Chat{ID: job.chatID}}
	err := job.bot.React(msg.Chat, msg, telebot.ReactionOptions{Reactions: []telebot.Reaction{{Type: "emoji", Emoji: job.emoji}}})
	if err == nil {
		return
	}
	if isReactionInvalidError(err) {
		reactionSuppression.mark(key)
		log.Printf("telegram reaction %q rejected for chat %d: REACTION_INVALID", job.emoji, job.chatID)
		return
	}
	log.Printf("telegram reaction %q error (chat=%d): %v", job.emoji, job.chatID, sanitizeReactionError(job.bot.Token, err))
}

func isReactionInvalidError(err error) bool {
	msg := strings.ToUpper(err.Error())
	return strings.Contains(msg, "REACTION_INVALID") && strings.Contains(msg, "(400)")
}

// sanitizeReactionError strips token-bearing URL wrappers and the known token.
func sanitizeReactionError(token string, err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	for _, sentinel := range []error{context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, sentinel) {
			return fmt.Errorf("telegram reaction failed: %w", sentinel)
		}
	}
	message := err.Error()
	if token != "" {
		message = strings.ReplaceAll(message, token, "[redacted]")
	}
	return fmt.Errorf("telegram reaction failed: %s", message)
}
