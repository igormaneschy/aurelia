package onboarding

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/igormaneschy/aurelia/internal/config"
	"github.com/igormaneschy/aurelia/internal/runtime"
)

func stubValidateTokenFn(t *testing.T, fn func(context.Context, string) (string, error)) {
	t.Helper()
	previous := validateToken
	validateToken = fn
	t.Cleanup(func() { validateToken = previous })
}

func withTelegramBaseURL(t *testing.T, url string) {
	t.Helper()
	previous := telegramAPIBaseURL
	telegramAPIBaseURL = url
	t.Cleanup(func() { telegramAPIBaseURL = previous })
}

func withTelegramValidationTimeout(t *testing.T, d time.Duration) {
	t.Helper()
	previous := telegramValidationTimeout
	telegramValidationTimeout = d
	t.Cleanup(func() { telegramValidationTimeout = previous })
}

func assertTelegramErrorSanitized(t *testing.T, err error, token, baseURL string) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error")
	}
	msg := err.Error()
	if strings.Contains(msg, token) {
		t.Fatalf("error exposed token: %q", msg)
	}
	if strings.Contains(msg, "/bot"+token) {
		t.Fatalf("error exposed token URL: %q", msg)
	}
	if baseURL != "" && strings.Contains(msg, baseURL) {
		t.Fatalf("error exposed raw URL: %q", msg)
	}
}

func assertNoTokenExposed(t *testing.T, text, token string) {
	t.Helper()
	if token != "" && strings.Contains(text, token) {
		t.Fatalf("message exposed token value: %q", text)
	}
}

func receiveTokenValidationResult(t *testing.T, ui *onboardingUI) tokenValidationResult {
	t.Helper()
	resultCh, _ := ui.validationChannels()
	if resultCh == nil {
		t.Fatal("expected active validation")
	}
	select {
	case res := <-resultCh:
		return res
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for token validation result")
		return tokenValidationResult{}
	}
}

func TestOnboardingUI_TelegramTokenUnavailableAllowsRetry(t *testing.T) {
	t.Setenv("AURELIA_HOME", t.TempDir())
	resolver, err := runtime.New()
	if err != nil {
		t.Fatalf("runtime.New() error = %v", err)
	}

	cfg := config.EditableConfig{
		LLMProvider:            "kimi",
		LLMModel:               "kimi-k2-thinking",
		GroqAPIKey:             "groq-key",
		TelegramAllowedUserIDs: []int64{7},
		MaxIterations:          500,
	}
	ui := newOnboardingUI(cfg)
	ui.step = stepTelegramToken
	ui.input = "secret-bot-token"
	ui.validator = func(ctx context.Context, token string) (string, error) {
		return "", fmt.Errorf("%w: request failed", errTelegramUnavailable)
	}

	_, _, err = ui.HandleKey(keyEvent{code: keyEnter})
	if err != nil {
		t.Fatalf("HandleKey(Enter) error = %v", err)
	}
	if ui.activeValidation == nil {
		t.Fatal("expected async validation to be active")
	}
	view := ui.View(resolver)
	if !strings.Contains(view, "Validating token with Telegram...") {
		t.Fatalf("expected validating hint in view, got %q", view)
	}
	if !strings.Contains(view, "Ctrl+C") {
		t.Fatalf("expected cancel hint in view, got %q", view)
	}

	res := receiveTokenValidationResult(t, ui)
	ui.handleTokenValidationResult(res)

	if ui.activeValidation != nil {
		t.Fatal("expected active validation to be cleared")
	}
	if ui.step != stepTelegramToken {
		t.Fatalf("step = %v, want %v", ui.step, stepTelegramToken)
	}
	if ui.cfg.TelegramBotToken != "" {
		t.Fatalf("TelegramBotToken = %q, want empty", ui.cfg.TelegramBotToken)
	}
	if ui.input != "secret-bot-token" {
		t.Fatalf("input = %q, want preserved token", ui.input)
	}
	if ui.message != "Telegram is temporarily unavailable. Please try again." {
		t.Fatalf("message = %q", ui.message)
	}
	assertNoTokenExposed(t, ui.message, "secret-bot-token")

	// Form accepts edits again after failure.
	_, _, err = ui.HandleKey(keyEvent{code: keyRune, r: 'x'})
	if err != nil {
		t.Fatalf("HandleKey(rune) error = %v", err)
	}
	if ui.input != "secret-bot-tokenx" {
		t.Fatalf("input after edit = %q", ui.input)
	}
	_, _, err = ui.HandleKey(keyEvent{code: keyBackspace})
	if err != nil {
		t.Fatalf("HandleKey(backspace) error = %v", err)
	}
	if ui.input != "secret-bot-token" {
		t.Fatalf("input after backspace = %q", ui.input)
	}
}

func TestOnboardingUI_TelegramTokenEmptyInputRequiresToken(t *testing.T) {
	ui := newOnboardingUI(config.EditableConfig{LLMProvider: "kimi", LLMModel: "kimi-k2-thinking"})
	ui.step = stepTelegramToken
	ui.input = "   "

	_, _, err := ui.HandleKey(keyEvent{code: keyEnter})
	if err != nil {
		t.Fatalf("HandleKey(Enter) error = %v", err)
	}
	if ui.activeValidation != nil {
		t.Fatal("expected no validation for empty token")
	}
	if ui.message != "token is required" {
		t.Fatalf("message = %q", ui.message)
	}
}

func TestOnboardingUI_TelegramTokenRejectedIndicatesFieldWithoutValue(t *testing.T) {
	ui := newOnboardingUI(config.EditableConfig{LLMProvider: "kimi", LLMModel: "kimi-k2-thinking"})
	ui.step = stepTelegramToken
	ui.input = "my-secret-token"
	ui.validator = func(ctx context.Context, token string) (string, error) {
		return "", fmt.Errorf("%w: Unauthorized", errTelegramRejected)
	}

	_, _, err := ui.HandleKey(keyEvent{code: keyEnter})
	if err != nil {
		t.Fatalf("HandleKey(Enter) error = %v", err)
	}
	res := receiveTokenValidationResult(t, ui)
	ui.handleTokenValidationResult(res)

	if ui.activeValidation != nil {
		t.Fatal("expected active validation to be cleared")
	}
	if ui.step != stepTelegramToken {
		t.Fatalf("step = %v, want %v", ui.step, stepTelegramToken)
	}
	if ui.cfg.TelegramBotToken != "" {
		t.Fatalf("TelegramBotToken = %q, want empty", ui.cfg.TelegramBotToken)
	}
	if ui.input != "my-secret-token" {
		t.Fatalf("input = %q, want preserved token", ui.input)
	}
	if !strings.Contains(ui.message, "Telegram rejected the bot token") {
		t.Fatalf("expected rejection message, got %q", ui.message)
	}
	if !strings.Contains(ui.message, "Telegram bot token field") {
		t.Fatalf("expected field guidance, got %q", ui.message)
	}
	assertNoTokenExposed(t, ui.message, "my-secret-token")
}

func TestOnboardingUI_TelegramTokenCancelIgnoresLateResponse(t *testing.T) {
	t.Setenv("AURELIA_HOME", t.TempDir())
	resolver, err := runtime.New()
	if err != nil {
		t.Fatalf("runtime.New() error = %v", err)
	}

	started := make(chan struct{})
	release := make(chan struct{})
	ui := newOnboardingUI(config.EditableConfig{
		LLMProvider:            "kimi",
		LLMModel:               "kimi-k2-thinking",
		GroqAPIKey:             "groq-key",
		TelegramAllowedUserIDs: []int64{9},
		MaxIterations:          400,
	})
	ui.step = stepTelegramToken
	ui.input = "cancel-me-token"
	ui.validator = func(ctx context.Context, token string) (string, error) {
		close(started)
		<-release
		return "latebot", nil
	}

	_, _, err = ui.HandleKey(keyEvent{code: keyEnter})
	if err != nil {
		t.Fatalf("HandleKey(Enter) error = %v", err)
	}
	<-started
	firstID := ui.activeValidation.id
	resultCh, _ := ui.validationChannels()

	// Other keys are ignored while validation is active.
	_, _, err = ui.HandleKey(keyEvent{code: keyRune, r: 'z'})
	if err != nil {
		t.Fatalf("HandleKey(rune) error = %v", err)
	}
	_, _, err = ui.HandleKey(keyEvent{code: keyBackspace})
	if err != nil {
		t.Fatalf("HandleKey(backspace) error = %v", err)
	}
	if ui.input != "cancel-me-token" {
		t.Fatalf("input changed while validating: %q", ui.input)
	}

	view := ui.View(resolver)
	if !strings.Contains(view, "Validating token with Telegram...") {
		t.Fatalf("expected validating hint in view, got %q", view)
	}

	// Ctrl+C cancels validation only; it must not exit onboarding.
	saved, cancelled, err := ui.HandleKey(keyEvent{code: keyQuit})
	if err != nil {
		t.Fatalf("HandleKey(quit) error = %v", err)
	}
	if saved || cancelled {
		t.Fatalf("HandleKey(quit) during validation = saved:%v cancelled:%v", saved, cancelled)
	}
	if ui.activeValidation != nil {
		t.Fatal("expected active validation to be cleared on cancel")
	}
	if ui.input != "cancel-me-token" {
		t.Fatalf("input after cancel = %q", ui.input)
	}
	if ui.cfg.TelegramBotToken != "" {
		t.Fatalf("TelegramBotToken = %q, want empty", ui.cfg.TelegramBotToken)
	}
	if ui.message != "Validation canceled. Edit the token and press Enter to try again." {
		t.Fatalf("message = %q", ui.message)
	}
	if ui.nextValidationAttempt <= firstID {
		t.Fatalf("nextValidationAttempt = %d, want > %d", ui.nextValidationAttempt, firstID)
	}

	// Form accepts edits again after cancellation.
	_, _, err = ui.HandleKey(keyEvent{code: keyRune, r: '!'})
	if err != nil {
		t.Fatalf("HandleKey(rune) error = %v", err)
	}
	if ui.input != "cancel-me-token!" {
		t.Fatalf("input after edit = %q", ui.input)
	}
	messageBeforeLate := ui.message

	// Deliver the late response from the canceled attempt; it must be ignored.
	close(release)
	var late tokenValidationResult
	select {
	case late = <-resultCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for late validation response")
	}
	if late.attemptID != firstID {
		t.Fatalf("late attemptID = %d, want %d", late.attemptID, firstID)
	}
	ui.handleTokenValidationResult(late)

	if ui.step != stepTelegramToken {
		t.Fatalf("step = %v, want %v", ui.step, stepTelegramToken)
	}
	if ui.cfg.TelegramBotToken != "" {
		t.Fatalf("late response committed token %q", ui.cfg.TelegramBotToken)
	}
	if ui.input != "cancel-me-token!" {
		t.Fatalf("input after late response = %q", ui.input)
	}
	if ui.message != messageBeforeLate {
		t.Fatalf("message after late response = %q, want %q", ui.message, messageBeforeLate)
	}
	if ui.cfg.GroqAPIKey != "groq-key" || ui.cfg.MaxIterations != 400 || len(ui.cfg.TelegramAllowedUserIDs) != 1 || ui.cfg.TelegramAllowedUserIDs[0] != 9 {
		t.Fatalf("form fields changed: %+v", ui.cfg)
	}
}

func TestOnboardingUI_TelegramTokenRetryAfterFailurePreservesForm(t *testing.T) {
	cfg := config.EditableConfig{
		LLMProvider:            "kimi",
		LLMModel:               "kimi-k2-thinking",
		KimiAPIKey:             "kimi-key",
		GroqAPIKey:             "groq-key",
		TelegramAllowedUserIDs: []int64{11, 22},
		MaxIterations:          650,
	}
	ui := newOnboardingUI(cfg)
	ui.step = stepTelegramToken
	ui.input = "secret-retry-token"
	calls := 0
	ui.validator = func(ctx context.Context, token string) (string, error) {
		calls++
		if calls == 1 {
			return "", fmt.Errorf("%w: Unauthorized", errTelegramRejected)
		}
		return "goodbot", nil
	}

	_, _, err := ui.HandleKey(keyEvent{code: keyEnter})
	if err != nil {
		t.Fatalf("HandleKey(Enter) error = %v", err)
	}
	firstID := ui.activeValidation.id
	ui.handleTokenValidationResult(receiveTokenValidationResult(t, ui))

	if ui.step != stepTelegramToken {
		t.Fatalf("step after failure = %v, want %v", ui.step, stepTelegramToken)
	}
	if ui.input != "secret-retry-token" {
		t.Fatalf("input after failure = %q", ui.input)
	}
	if ui.cfg.TelegramBotToken != "" {
		t.Fatalf("TelegramBotToken after failure = %q, want empty", ui.cfg.TelegramBotToken)
	}

	// Retrying starts a fresh attempt.
	_, _, err = ui.HandleKey(keyEvent{code: keyEnter})
	if err != nil {
		t.Fatalf("HandleKey(Enter retry) error = %v", err)
	}
	if ui.activeValidation == nil || ui.activeValidation.id <= firstID {
		t.Fatalf("expected new attempt id > %d", firstID)
	}
	ui.handleTokenValidationResult(receiveTokenValidationResult(t, ui))

	if ui.cfg.TelegramBotToken != "secret-retry-token" {
		t.Fatalf("TelegramBotToken = %q", ui.cfg.TelegramBotToken)
	}
	if ui.message != "Token valid! Bot: @goodbot" {
		t.Fatalf("message = %q", ui.message)
	}
	if ui.step != stepTelegramUsers {
		t.Fatalf("step = %v, want %v", ui.step, stepTelegramUsers)
	}
	if ui.cfg.LLMProvider != "kimi" || ui.cfg.LLMModel != "kimi-k2-thinking" ||
		ui.cfg.KimiAPIKey != "kimi-key" || ui.cfg.GroqAPIKey != "groq-key" || ui.cfg.MaxIterations != 650 {
		t.Fatalf("other fields changed: %+v", ui.cfg)
	}
	if len(ui.cfg.TelegramAllowedUserIDs) != 2 || ui.cfg.TelegramAllowedUserIDs[0] != 11 || ui.cfg.TelegramAllowedUserIDs[1] != 22 {
		t.Fatalf("TelegramAllowedUserIDs = %v", ui.cfg.TelegramAllowedUserIDs)
	}
}

func TestOnboardingUI_TelegramTokenTimeoutReportsTemporaryUnavailability(t *testing.T) {
	withTelegramValidationTimeout(t, 20*time.Millisecond)

	ui := newOnboardingUI(config.EditableConfig{LLMProvider: "kimi", LLMModel: "kimi-k2-thinking"})
	ui.step = stepTelegramToken
	ui.input = "slow-token"
	ui.validator = func(ctx context.Context, token string) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	}

	_, _, err := ui.HandleKey(keyEvent{code: keyEnter})
	if err != nil {
		t.Fatalf("HandleKey(Enter) error = %v", err)
	}
	attemptID := ui.activeValidation.id
	_, doneCh := ui.validationChannels()
	select {
	case <-doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for validation deadline")
	}

	// Stale timeout notifications must not clear the active attempt.
	ui.handleTokenValidationTimeout(attemptID + 100)
	if ui.activeValidation == nil {
		t.Fatal("stale timeout cleared active validation")
	}
	ui.handleTokenValidationTimeout(attemptID)

	if ui.activeValidation != nil {
		t.Fatal("expected active validation to be cleared")
	}
	if ui.step != stepTelegramToken {
		t.Fatalf("step = %v, want %v", ui.step, stepTelegramToken)
	}
	if ui.input != "slow-token" {
		t.Fatalf("input = %q, want preserved token", ui.input)
	}
	if ui.message != "Telegram is temporarily unavailable. Please try again." {
		t.Fatalf("message = %q", ui.message)
	}
	assertNoTokenExposed(t, ui.message, "slow-token")
}

func TestValidationUserMessageNeverEmbedsRawError(t *testing.T) {
	secret := "123456:super-secret-token"
	err := fmt.Errorf("network call to https://api.telegram.org/bot%s/getMe failed", secret)

	message := validationUserMessage(err)
	assertNoTokenExposed(t, message, secret)
	assertNoTokenExposed(t, message, "api.telegram.org")
	if message != "Could not validate the bot token. Check the Telegram bot token field and try again." {
		t.Fatalf("message = %q", message)
	}
}

func TestRunOnboardPrompt_RetriesTelegramTokenValidationPreservingForm(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("AURELIA_HOME", tmpDir)

	stubValidateTokenFn(t, func(ctx context.Context, token string) (string, error) {
		switch token {
		case "bad-token":
			return "", fmt.Errorf("%w: Unauthorized", errTelegramRejected)
		case "good-token":
			return "testbot", nil
		default:
			return "", fmt.Errorf("%w: unexpected token", errTelegramRejected)
		}
	})

	input := strings.Join([]string{
		"",
		"kimi-key",
		"kimi-k2-thinking",
		"groq-key",
		"bad-token",
		"good-token",
		"101,202",
		"700",
		"",
	}, "\n")

	var out bytes.Buffer
	if err := RunOnboard(strings.NewReader(input), &out); err != nil {
		t.Fatalf("RunOnboard() error = %v", err)
	}

	resolver, err := runtime.New()
	if err != nil {
		t.Fatalf("runtime.New() error = %v", err)
	}
	cfg, err := config.Load(resolver)
	if err != nil {
		t.Fatalf("config.Load() error = %v", err)
	}
	if cfg.TelegramBotToken != "good-token" {
		t.Fatalf("TelegramBotToken = %q", cfg.TelegramBotToken)
	}
	if cfg.ProviderAPIKey("kimi") != "kimi-key" || cfg.ProviderAPIKey("groq") != "groq-key" {
		t.Fatalf("secrets not preserved: %+v", cfg)
	}
	if cfg.MaxIterations != 700 {
		t.Fatalf("MaxIterations = %d", cfg.MaxIterations)
	}
	if got, want := cfg.TelegramAllowedUserIDs, []int64{101, 202}; len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("TelegramAllowedUserIDs = %v", got)
	}
	text := out.String()
	if !strings.Contains(text, "Telegram bot token field") {
		t.Fatalf("expected rejection guidance in output: %q", text)
	}
	if strings.Contains(text, "bad-token") || strings.Contains(text, "good-token") {
		t.Fatalf("output exposed token value: %q", text)
	}
}

func TestValidateTelegramToken_Success(t *testing.T) {
	token := "123456:secret-token"
	var gotPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = w.Write([]byte("{\"ok\":true,\"result\":{\"username\":\"mybot\"}}"))
	}))
	defer server.Close()
	withTelegramBaseURL(t, server.URL)

	username, err := validateTelegramToken(context.Background(), token)
	if err != nil {
		t.Fatalf("validateTelegramToken() error = %v", err)
	}
	if username != "mybot" {
		t.Fatalf("username = %q, want mybot", username)
	}
	if want := "/bot" + token + "/getMe"; gotPath != want {
		t.Fatalf("request path = %q, want %q", gotPath, want)
	}
}

func TestValidateTelegramToken_RejectedStatuses(t *testing.T) {
	token := "123456:secret-token"
	for _, status := range []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound} {
		t.Run(fmt.Sprintf("status_%d", status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				_, _ = w.Write([]byte("{\"ok\":false,\"description\":\"Unauthorized\"}"))
			}))
			defer server.Close()
			withTelegramBaseURL(t, server.URL)

			_, err := validateTelegramToken(context.Background(), token)
			if !errors.Is(err, errTelegramRejected) {
				t.Fatalf("error = %v, want errTelegramRejected", err)
			}
			if errors.Is(err, errTelegramUnavailable) {
				t.Fatalf("error = %v, must not be unavailable", err)
			}
			assertTelegramErrorSanitized(t, err, token, server.URL)
		})
	}
}

func TestValidateTelegramToken_RejectedDescriptionSanitized(t *testing.T) {
	token := "123456:secret-token"
	longDescription := "invalid " + token + "\n" + strings.Repeat("x", 400)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload, _ := json.Marshal(map[string]any{
			"ok":          false,
			"description": longDescription,
		})
		_, _ = w.Write(payload)
	}))
	defer server.Close()
	withTelegramBaseURL(t, server.URL)

	_, err := validateTelegramToken(context.Background(), token)
	if !errors.Is(err, errTelegramRejected) {
		t.Fatalf("error = %v, want errTelegramRejected", err)
	}
	assertTelegramErrorSanitized(t, err, token, server.URL)
	msg := err.Error()
	if strings.ContainsAny(msg, "\n\r\t\x00") {
		t.Fatalf("description retained control characters: %q", msg)
	}
	if len([]rune(msg)) > 300 {
		t.Fatalf("description length = %d, want capped", len([]rune(msg)))
	}
}

func TestValidateTelegramToken_UnavailableResponses(t *testing.T) {
	token := "123456:secret-token"
	cases := []struct {
		name   string
		status int
		body   string
	}{
		{"server_error", http.StatusInternalServerError, "{\"ok\":false,\"description\":\"boom\"}"},
		{"too_many_requests", http.StatusTooManyRequests, "{\"ok\":false,\"description\":\"rate\"}"},
		{"empty_username", http.StatusOK, "{\"ok\":true,\"result\":{\"username\":\"\"}}"},
		{"decode_failure", http.StatusOK, "not-json"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			withTelegramBaseURL(t, server.URL)

			_, err := validateTelegramToken(context.Background(), token)
			if !errors.Is(err, errTelegramUnavailable) {
				t.Fatalf("error = %v, want errTelegramUnavailable", err)
			}
			if errors.Is(err, errTelegramRejected) {
				t.Fatalf("error = %v, must not be rejected", err)
			}
			assertTelegramErrorSanitized(t, err, token, server.URL)
		})
	}
}

func TestValidateTelegramToken_NetworkFailureUnavailable(t *testing.T) {
	token := "123456:secret-token"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	baseURL := server.URL
	server.Close()
	withTelegramBaseURL(t, baseURL)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := validateTelegramToken(ctx, token)
	if !errors.Is(err, errTelegramUnavailable) {
		t.Fatalf("error = %v, want errTelegramUnavailable", err)
	}
	assertTelegramErrorSanitized(t, err, token, baseURL)
}

func TestValidateTelegramToken_DeadlineUnavailable(t *testing.T) {
	token := "123456:secret-token"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(500 * time.Millisecond):
			_, _ = w.Write([]byte("{\"ok\":true,\"result\":{\"username\":\"latebot\"}}"))
		}
	}))
	defer server.Close()
	withTelegramBaseURL(t, server.URL)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := validateTelegramToken(ctx, token)
	if err == nil {
		t.Fatal("expected deadline error")
	}
	if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, errTelegramUnavailable) {
		t.Fatalf("error = %v, want DeadlineExceeded or unavailable", err)
	}
	assertTelegramErrorSanitized(t, err, token, server.URL)
}

func TestValidateTelegramToken_CanceledReturnsContextCanceled(t *testing.T) {
	token := "123456:secret-token"
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()
	withTelegramBaseURL(t, server.URL)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	errCh := make(chan error, 1)
	go func() {
		_, err := validateTelegramToken(ctx, token)
		errCh <- err
	}()
	<-started
	cancel()
	err := <-errCh
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	assertTelegramErrorSanitized(t, err, token, server.URL)
}
