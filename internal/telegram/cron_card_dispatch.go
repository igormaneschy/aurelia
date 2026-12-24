package telegram

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gopkg.in/telebot.v3"

	"github.com/igormaneschy/aurelia/internal/cron"
)

// The activation-card edge of Telegram: destination policy from the bot's
// allow lists, card rendering through the shared presenter, and transport
// with permanent-error classification. Ordering, retries and the single
// private-chat fallback live in cron.ActivationCardDispatcher.

// CronCardPollInterval is the daemon's existing scheduler cadence.
const CronCardPollInterval = 15 * time.Second

// NewCronCardDispatcher wires the card dispatcher to this bot. It returns nil
// when the bot has no activation review service or no API client.
func (bc *BotController) NewCronCardDispatcher(store cron.CardStore) *cron.ActivationCardDispatcher {
	reviews := bc.activationService()
	if reviews == nil || store == nil || bc.bot == nil {
		return nil
	}
	return cron.NewActivationCardDispatcher(cron.CardPorts{
		Store: store, Reviews: reviews,
		Sender: cronCardSender{bc: bc, send: bc.bot, token: bc.bot.Token},
		Policy: cronCardPolicy{bc: bc}, Clock: cronCardClock{},
	})
}

type cronCardClock struct{}

func (cronCardClock) Now() time.Time { return time.Now() }

// cronCardPolicy answers the dispatcher's destination questions from the
// bot's allow lists.
type cronCardPolicy struct{ bc *BotController }

func (p cronCardPolicy) OwnerAllowed(ownerID int64) bool { return p.bc.isAllowedUser(ownerID) }

func (p cronCardPolicy) GroupAllowed(chatID int64) bool { return p.bc.isAllowedGroup(chatID) }

// cronCardSender renders a card with the shared presenter and posts it.
// token is redacted from every error the sender returns.
type cronCardSender struct {
	bc    *BotController
	send  messageSender
	token string
}

// SendCard posts the card. Ativar appears only when the owner could act on
// it: not expired, group-safe, and the whole card fits the message budget.
// Any other card states why instead of truncating.
func (s cronCardSender) SendCard(ctx context.Context, msg cron.CardMessage) error {
	tzName, loc := s.bc.userTimezone(msg.OwnerID)
	notes := ""
	if msg.Expired {
		notes += "\nEste agendamento único já passou do horário; reagende-o para poder ativá-lo.\n"
	}
	if msg.Fallback {
		notes += "\nO chat original está indisponível ou não autorizado; o cartão foi enviado na sua conversa privada e a entrega passou para ela.\n"
	}
	v := cronViewData{
		Job: msg.Job, Review: msg.Review, InGroup: msg.ChatID < 0,
		Now: time.Now(), Loc: loc, TZName: tzName,
		HereChatID: msg.ChatID, HereThreadID: msg.ThreadID,
		SensitivePatterns: s.bc.sensitivePatterns(),
		State:             cronConfirmActivationCard, Notes: notes,
	}
	digest := ""
	if !msg.Expired && cronActivationOffered(msg.Job, v) && cronTaskFitsBudget(v, cronTelegramMessageLimit) {
		digest = msg.Review.Digest
	}
	text := renderCronConfirmationBudget(v, cronConfirmActivationCard, cronTelegramMessageLimit)
	markup := cronConfirmationMarkup(msg.Job, cronConfirmCreatedPending, digest)
	opts := &telebot.SendOptions{ThreadID: msg.ThreadID, ParseMode: telebot.ModeHTML}
	err := sendWithContext(ctx, func() error {
		_, err := s.send.Send(&telebot.Chat{ID: msg.ChatID}, text, opts, markup)
		return err
	})
	return classifyCardSendError(sanitizeTelegramError(s.token, err))
}

// cronCardGoneErrors are the typed API errors meaning the destination is gone
// for this bot: the bot was removed or blocked, is not a member, cannot
// initiate a conversation, or has no rights. telebot builds a new *Error per
// response, so matching compares code and description.
var cronCardGoneErrors = []*telebot.Error{
	telebot.ErrChatNotFound, telebot.ErrKickedFromGroup, telebot.ErrKickedFromSuperGroup,
	telebot.ErrKickedFromChannel, telebot.ErrBlockedByUser, telebot.ErrNoRightsToSend,
	telebot.ErrNotChannelMember, telebot.ErrNotStartedByUser,
}

// classifyCardSendError marks permanent destination errors so the dispatcher
// falls back once. Flood limits, network failures and server errors stay
// transient and are retried with bounded backoff.
func classifyCardSendError(err error) error {
	if err == nil || !isCardDestinationGone(err) {
		return err
	}
	return fmt.Errorf("%w: %w", cron.ErrCardDestinationGone, err)
}

// isCardDestinationGone matches the typed sentinels by code and text, then
// falls back to text: telebot returns descriptions it does not know as plain
// "telegram: <text> (<code>)" errors, so the thread and chat messages are
// matched there.
func isCardDestinationGone(err error) bool {
	var apiErr *telebot.Error
	if errors.As(err, &apiErr) && typedCardDestinationGone(apiErr) {
		return true
	}
	text := strings.ToLower(err.Error())
	return strings.Contains(text, "thread not found") || strings.Contains(text, "chat not found") ||
		strings.Contains(text, "bot is not a member")
}

// typedCardDestinationGone reads the text from both fields: telebot keeps a
// response's text in Message when Description is empty.
func typedCardDestinationGone(apiErr *telebot.Error) bool {
	text := strings.ToLower(apiErr.Description + " " + apiErr.Message)
	for _, gone := range cronCardGoneErrors {
		if apiErr.Code == gone.Code && strings.Contains(text, strings.ToLower(gone.Description)) {
			return true
		}
	}
	return false
}

// sendWithContext runs a blocking send and returns once ctx ends, so a stalled
// Telegram call cannot hold the dispatcher past its timeout. A context that is
// already done returns before the call starts. An abandoned call completes
// into a buffered channel.
func sendWithContext(ctx context.Context, call func() error) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("activation card send: %w", err)
	}
	done := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- fmt.Errorf("activation card send panic: %v", r)
			}
		}()
		done <- call()
	}()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return fmt.Errorf("activation card send: %w", ctx.Err())
	}
}
