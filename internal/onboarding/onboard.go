package onboarding

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"sync"

	"github.com/igormaneschy/aurelia/internal/config"
	"github.com/igormaneschy/aurelia/internal/deps"
	"github.com/igormaneschy/aurelia/internal/runtime"
	"golang.org/x/term"
)

const (
	colorBlue   = "\x1b[94m"
	colorGreen  = "\x1b[92m"
	colorYellow = "\x1b[93m"
	colorRed    = "\x1b[91m"
	colorReset  = "\x1b[0m"
)

type onboardStep int

const (
	stepDependencies onboardStep = iota
	stepLLMProvider
	stepAnthropicAuthMode
	stepLLMKey
	stepLLMModel
	stepSTTKey
	stepTelegramToken
	stepTelegramUsers
	stepRuntimeMaxIterations
	stepVisionModel
	stepReview
)

type keyCode int

const (
	keyUnknown keyCode = iota
	keyUp
	keyDown
	keyLeft
	keyRight
	keyEnter
	keyBackspace
	keyRune
	keyQuit
)

type keyEvent struct {
	code keyCode
	r    rune
}

type onboardingUI struct {
	cfg                   config.EditableConfig
	step                  onboardStep
	menuIndex             int
	scrollOffset          int
	termHeight            int
	input                 string
	message               string
	modelSource           string
	allModelOptions       []ModelOption
	modelOptions          []ModelOption
	modelFilter           string
	modelCapability       modelCapabilityFilter
	reviewOptions         []string
	pendingAction         string
	depsResult            *deps.CheckResult
	validator             func(context.Context, string) (string, error)
	activeValidation      *tokenValidationAttempt
	nextValidationAttempt int
}

type modelCapabilityFilter int

const (
	modelCapabilityAll modelCapabilityFilter = iota
	modelCapabilityVision
	modelCapabilityTools
	modelCapabilityFree
)

var llmModelCatalog = listModels
var validateToken func(context.Context, string) (string, error) = validateTelegramToken

func RunOnboard(stdin io.Reader, stdout io.Writer) error {
	resolver, err := runtime.New()
	if err != nil {
		return fmt.Errorf("resolve instance root: %w", err)
	}
	if err := runtime.Bootstrap(resolver); err != nil {
		return fmt.Errorf("bootstrap instance directory: %w", err)
	}

	editable, err := config.LoadEditable(resolver)
	if err != nil {
		return fmt.Errorf("carregar configuracao: %w", err)
	}

	if term, ok := stdout.(*os.File); ok && termFd(term) != -1 {
		return runOnboardTUI(os.Stdin, term, resolver, editable)
	}
	return RunOnboardPrompt(stdin, stdout, resolver, editable)
}

func RunOnboardPrompt(stdin io.Reader, stdout io.Writer, resolver *runtime.PathResolver, current *config.EditableConfig) error {
	reader := bufio.NewReader(stdin)

	if err := writeString(stdout, renderOnboardingHeader()); err != nil {
		return err
	}
	if err := writef(stdout, "Config file: %s\n", resolver.AppConfig()); err != nil {
		return err
	}

	// Dependency check (plain text, no ANSI colors).
	result := deps.CheckAll()
	if err := writeln(stdout, "Checking dependencies..."); err != nil {
		return err
	}
	for _, d := range result.Deps {
		if err := writef(stdout, "  %s\n", d.FormatStatus()); err != nil {
			return err
		}
	}
	if err := writeln(stdout, ""); err != nil {
		return err
	}
	if !result.AllOK {
		return fmt.Errorf("required dependencies are missing — install them and try again")
	}

	if err := writeln(stdout, "Note: The PI SDK (inference engine) will be installed automatically."); err != nil {
		return err
	}
	if err := writeln(stdout, "No need to install the PI CLI (pi) or run pi /login."); err != nil {
		return err
	}
	if err := writeln(stdout, ""); err != nil {
		return err
	}

	if err := writeln(stdout, "Press Enter to keep the current value."); err != nil {
		return err
	}
	if err := writeln(stdout, ""); err != nil {
		return err
	}

	current.LLMProvider, _ = promptChoice(reader, stdout, "LLM provider", current.LLMProvider, llmProviderChoices())
	if config.NormalizeProvider(current.LLMProvider) == "anthropic" {
		current.AnthropicAuthMode, _ = promptChoice(reader, stdout, "Anthropic auth mode", current.AnthropicAuthMode, []string{"api_key", "subscription"})
	}
	if usesAnthropicSubscription(*current) {
		if err := writef(stdout, "Anthropic auth mode: subscription (no API key needed).\n\n"); err != nil {
			return err
		}
	} else {
		currentKey := currentLLMKey(*current)
		currentKey, _ = promptString(reader, stdout, llmKeyLabel(current.LLMProvider), currentKey, true)
		setCurrentLLMKey(current, currentKey)
	}
	current.LLMModel, _ = promptLLMModel(reader, stdout, current)
	current.GroqAPIKey, _ = promptString(reader, stdout, "Groq API key", current.GroqAPIKey, true)
	if err := promptTelegramToken(reader, stdout, current); err != nil {
		return err
	}
	current.TelegramAllowedUserIDs, _ = promptInt64List(reader, stdout, "Telegram allowed user IDs (comma-separated)", current.TelegramAllowedUserIDs)
	current.MaxIterations, _ = promptInt(reader, stdout, "Max iterations", current.MaxIterations)

	// Vision fallback model (optional)
	defaultVision := current.VisionModel
	if current.VisionProvider != "" {
		defaultVision = current.VisionProvider + "/" + current.VisionModel
	}
	visionRaw, _ := promptString(reader, stdout, "Vision fallback model (optional, e.g. provider/model)", defaultVision, false)
	visionRaw = strings.TrimSpace(visionRaw)
	if visionRaw == "" {
		current.VisionModel = ""
		current.VisionProvider = ""
	} else if strings.Contains(visionRaw, "/") {
		parts := strings.SplitN(visionRaw, "/", 2)
		current.VisionProvider = strings.TrimSpace(parts[0])
		current.VisionModel = strings.TrimSpace(parts[1])
	} else {
		current.VisionModel = visionRaw
		current.VisionProvider = ""
	}

	current.STTProvider = "groq"

	if err := config.SaveEditable(resolver, *current); err != nil {
		return fmt.Errorf("save app config: %w", err)
	}

	return renderSavedSummary(stdout, resolver, current)
}

func promptTelegramToken(reader *bufio.Reader, stdout io.Writer, current *config.EditableConfig) error {
	defaultToken := current.TelegramBotToken
	attemptID := 0
	for {
		token, _ := promptString(reader, stdout, "Telegram bot token", defaultToken, true)
		if token == "" {
			if err := writeln(stdout, "Token is required."); err != nil {
				return err
			}
			continue
		}
		if err := writeln(stdout, "Validating token with Telegram..."); err != nil {
			return err
		}
		attemptID++
		result := validateTelegramTokenInteractive(attemptID, token)
		if result.err != nil {
			defaultToken = token
			if err := writef(stdout, "%s\n\n", validationUserMessage(result.err)); err != nil {
				return err
			}
			continue
		}
		current.TelegramBotToken = token
		if err := writef(stdout, "Token valid! Bot: @%s\n\n", result.username); err != nil {
			return err
		}
		return nil
	}
}

func validateTelegramTokenInteractive(attemptID int, token string) tokenValidationResult {
	signalCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stopSignals()
	attempt := startTokenValidation(signalCtx, attemptID, token, validateToken, telegramValidationTimeout)
	return awaitTokenValidation(attempt)
}

func runOnboardTUI(stdin *os.File, stdout *os.File, resolver *runtime.PathResolver, current *config.EditableConfig) error {
	oldState, err := term.MakeRaw(int(stdin.Fd()))
	if err != nil {
		return fmt.Errorf("enable raw terminal mode: %w", err)
	}
	defer func() { _ = term.Restore(int(stdin.Fd()), oldState) }()

	ui := newOnboardingUI(*current)
	reader := bufio.NewReader(stdin)
	keyEvents, stopKeyReader := startKeyReader(reader)
	defer stopKeyReader()

	render := func() error {
		_, h, _ := term.GetSize(int(stdout.Fd()))
		if h <= 0 {
			h = 24
		}
		ui.termHeight = h
		_, err := io.WriteString(stdout, rawTerminalFrame(ui.View(resolver)))
		return err
	}

	for {
		if err := render(); err != nil {
			return err
		}

		resultCh, doneCh := ui.validationChannels()
		timeoutAttemptID := 0
		if ui.activeValidation != nil {
			timeoutAttemptID = ui.activeValidation.id
		}

		select {
		case keyRes := <-keyEvents:
			if keyRes.err != nil {
				return keyRes.err
			}
			saved, cancelled, err := ui.HandleKey(keyRes.ev)
			if err != nil {
				return err
			}
			if cancelled {
				clearScreen(stdout)
				if err := writeln(stdout, "Onboarding canceled."); err != nil {
					return err
				}
				return nil
			}
			if saved {
				if err := config.SaveEditable(resolver, ui.cfg); err != nil {
					return fmt.Errorf("save app config: %w", err)
				}
				clearScreen(stdout)
				return renderSavedSummary(stdout, resolver, &ui.cfg)
			}
			if action := ui.consumePendingAction(); action != "" {
				_ = action
			}
		case res := <-resultCh:
			ui.handleTokenValidationResult(res)
		case <-doneCh:
			ui.handleTokenValidationTimeout(timeoutAttemptID)
		}
	}
}

type keyReadResult struct {
	ev  keyEvent
	err error
}

func startKeyReader(reader *bufio.Reader) (<-chan keyReadResult, func()) {
	events := make(chan keyReadResult)
	stop := make(chan struct{})
	go func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				select {
				case events <- keyReadResult{err: fmt.Errorf("key reader failed: %v", recovered)}:
				case <-stop:
				}
			}
		}()
		for {
			ev, err := readKey(reader)
			select {
			case <-stop:
				return
			default:
			}
			result := keyReadResult{ev: ev, err: err}
			select {
			case events <- result:
			case <-stop:
				return
			}
			if err != nil {
				return
			}
		}
	}()
	var once sync.Once
	stopReader := func() {
		once.Do(func() { close(stop) })
	}
	return events, stopReader
}

func newOnboardingUI(cfg config.EditableConfig) *onboardingUI {
	if cfg.LLMProvider == "" {
		cfg.LLMProvider = "kimi"
	}
	if cfg.LLMModel == "" {
		cfg.LLMModel = config.DefaultEditableConfig().LLMModel
	}
	if cfg.AnthropicAuthMode == "" {
		cfg.AnthropicAuthMode = "api_key"
	}
	if cfg.STTProvider == "" {
		cfg.STTProvider = "groq"
	}
	modelOptions, modelSource := resolveModelOptions(cfg)
	return &onboardingUI{
		cfg:             cfg,
		allModelOptions: append([]ModelOption(nil), modelOptions...),
		modelOptions:    append([]ModelOption(nil), modelOptions...),
		modelSource:     modelSource,
		step:            stepDependencies,
		reviewOptions:   []string{"Save config", "Back", "Cancel"},
	}
}

// termFd returns the file descriptor of a terminal, or -1 if not a terminal.
func termFd(f *os.File) int {
	if stat, err := f.Stat(); err == nil && (stat.Mode()&os.ModeCharDevice) != 0 {
		return int(f.Fd())
	}
	return -1
}
