package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
)

var telegramValidationTimeout = 15 * time.Second
var telegramAPIBaseURL = "https://api.telegram.org"

var (
	errTelegramUnavailable = errors.New("telegram unavailable")
	errTelegramRejected    = errors.New("telegram rejected bot token")
)

type tokenValidationResult struct {
	attemptID int
	username  string
	err       error
}

type tokenValidationAttempt struct {
	id     int
	token  string
	ctx    context.Context
	cancel context.CancelFunc
	result chan tokenValidationResult
}

// validationUserMessage maps validation failures to sanitized user-facing text.
// It never embeds the raw error or the token value.
func validationUserMessage(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "Validation canceled. Edit the token and press Enter to try again."
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, errTelegramUnavailable):
		return "Telegram is temporarily unavailable. Please try again."
	case errors.Is(err, errTelegramRejected):
		return "Telegram rejected the bot token. Check the Telegram bot token field and try again."
	default:
		return "Could not validate the bot token. Check the Telegram bot token field and try again."
	}
}

func startTokenValidation(parent context.Context, attemptID int, token string, validator func(context.Context, string) (string, error), timeout time.Duration) *tokenValidationAttempt {
	if parent == nil {
		parent = context.Background()
	}
	if validator == nil {
		validator = validateToken
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	resultCh := make(chan tokenValidationResult, 1)
	attempt := &tokenValidationAttempt{
		id:     attemptID,
		token:  token,
		ctx:    ctx,
		cancel: cancel,
		result: resultCh,
	}
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				resultCh <- tokenValidationResult{
					attemptID: attemptID,
					err:       fmt.Errorf("%w: validation failed", errTelegramUnavailable),
				}
			}
		}()
		username, err := validator(ctx, token)
		resultCh <- tokenValidationResult{attemptID: attemptID, username: username, err: err}
	}()
	return attempt
}

func awaitTokenValidation(attempt *tokenValidationAttempt) tokenValidationResult {
	if attempt == nil {
		return tokenValidationResult{err: fmt.Errorf("%w: no validation attempt", errTelegramUnavailable)}
	}
	defer attempt.cancel()
	select {
	case res := <-attempt.result:
		if res.attemptID != attempt.id {
			return tokenValidationResult{
				attemptID: attempt.id,
				err:       fmt.Errorf("%w: stale validation response", errTelegramUnavailable),
			}
		}
		return res
	case <-attempt.ctx.Done():
		return tokenValidationResult{attemptID: attempt.id, err: attempt.ctx.Err()}
	}
}

// validateTelegramToken calls Telegram's getMe API to verify a bot token.
// Returns the bot's username on success, or a sanitized sentinel error.
func validateTelegramToken(ctx context.Context, token string) (string, error) {
	if token == "" {
		return "", telegramRejectedError("token is empty", token)
	}
	url := fmt.Sprintf("%s/bot%s/getMe", strings.TrimRight(telegramAPIBaseURL, "/"), token)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		// The raw request error may include the token URL; never return it.
		return "", fmt.Errorf("%w: invalid request", errTelegramUnavailable)
	}

	client := &http.Client{Timeout: telegramValidationTimeout}
	resp, err := client.Do(req)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return "", fmt.Errorf("%w: %w", errTelegramUnavailable, ctxErr)
		}
		if errors.Is(err, context.Canceled) {
			return "", fmt.Errorf("%w: %w", errTelegramUnavailable, context.Canceled)
		}
		if errors.Is(err, context.DeadlineExceeded) {
			return "", fmt.Errorf("%w: %w", errTelegramUnavailable, context.DeadlineExceeded)
		}
		// The raw network error may include the token URL; never return it.
		return "", fmt.Errorf("%w: request failed", errTelegramUnavailable)
	}
	defer func() { _ = resp.Body.Close() }()

	var result struct {
		OK     bool `json:"ok"`
		Result struct {
			Username string `json:"username"`
		} `json:"result"`
		Description string `json:"description"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result)

	switch {
	case resp.StatusCode == http.StatusBadRequest,
		resp.StatusCode == http.StatusUnauthorized,
		resp.StatusCode == http.StatusForbidden,
		resp.StatusCode == http.StatusNotFound:
		return "", telegramRejectedError(result.Description, token)
	case resp.StatusCode == http.StatusTooManyRequests, resp.StatusCode >= http.StatusInternalServerError:
		return "", fmt.Errorf("%w: telegram returned status %d", errTelegramUnavailable, resp.StatusCode)
	case resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices:
		return "", fmt.Errorf("%w: telegram returned status %d", errTelegramUnavailable, resp.StatusCode)
	case decodeErr != nil:
		return "", fmt.Errorf("%w: could not decode response", errTelegramUnavailable)
	case !result.OK:
		return "", telegramRejectedError(result.Description, token)
	}

	username := strings.TrimSpace(result.Result.Username)
	if username == "" {
		return "", fmt.Errorf("%w: empty username", errTelegramUnavailable)
	}
	return username, nil
}

func telegramRejectedError(description, token string) error {
	description = sanitizeTelegramDescription(description, token)
	if description == "" {
		return errTelegramRejected
	}
	return fmt.Errorf("%w: %s", errTelegramRejected, description)
}

func sanitizeTelegramDescription(description, token string) string {
	if token != "" {
		description = strings.ReplaceAll(description, token, "[redacted]")
	}
	description = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, description)
	description = strings.TrimSpace(description)
	const maxDescriptionRunes = 200
	if runes := []rune(description); len(runes) > maxDescriptionRunes {
		description = string(runes[:maxDescriptionRunes])
	}
	return description
}
