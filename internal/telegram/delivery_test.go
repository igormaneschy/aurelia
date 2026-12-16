package telegram

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"gopkg.in/telebot.v3"

	pipelinepkg "github.com/igormaneschy/aurelia/internal/pipeline"
	"github.com/igormaneschy/aurelia/internal/runlog"
)

type deliveryCallRecord struct {
	payload   string
	parseMode string
	threadID  int
}

type scriptedDeliverySender struct {
	mu      sync.Mutex
	calls   []deliveryCallRecord
	handler func(call deliveryCallRecord, index int) error
}

func (s *scriptedDeliverySender) Send(_ telebot.Recipient, what interface{}, opts ...interface{}) (*telebot.Message, error) {
	payload, _ := what.(string)
	call := deliveryCallRecord{payload: payload}
	if len(opts) > 0 {
		if options, ok := opts[0].(*telebot.SendOptions); ok && options != nil {
			call.parseMode = options.ParseMode
			call.threadID = options.ThreadID
		}
	}
	s.mu.Lock()
	s.calls = append(s.calls, call)
	index := len(s.calls)
	handler := s.handler
	s.mu.Unlock()
	if handler != nil {
		if err := handler(call, index); err != nil {
			return nil, err
		}
	}
	return &telebot.Message{ID: index}, nil
}

func (s *scriptedDeliverySender) callRecords() []deliveryCallRecord {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]deliveryCallRecord(nil), s.calls...)
}

func (s *scriptedDeliverySender) resetCalls() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = nil
}

func (s *scriptedDeliverySender) setHandler(handler func(call deliveryCallRecord, index int) error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.handler = handler
}

type recordingDelay struct {
	mu     sync.Mutex
	delays []time.Duration
	hook   func(context.Context, time.Duration) error
}

func (r *recordingDelay) wait(ctx context.Context, delay time.Duration) error {
	r.mu.Lock()
	r.delays = append(r.delays, delay)
	hook := r.hook
	r.mu.Unlock()
	if hook != nil {
		return hook(ctx, delay)
	}
	return ctx.Err()
}

func (r *recordingDelay) recorded() []time.Duration {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]time.Duration(nil), r.delays...)
}

type recordingDeliveryRunLog struct {
	*fakeRunLog
	mu      sync.Mutex
	updates []runlog.RunUpdate
}

func (r *recordingDeliveryRunLog) Update(_ context.Context, update runlog.RunUpdate) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.updates = append(r.updates, update)
	return nil
}

func (r *recordingDeliveryRunLog) recordedUpdates() []runlog.RunUpdate {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]runlog.RunUpdate(nil), r.updates...)
}

func multipartDeliveryText() string {
	return strings.Repeat("Parágrafo com **destaque** e texto suficiente para dividir.\n\n", 160)
}

func TestSendPartsWithContext_FloodWaitKeepsHTMLAndTopic(t *testing.T) {
	sender := &scriptedDeliverySender{}
	sender.setHandler(func(_ deliveryCallRecord, index int) error {
		if index == 1 {
			return telebot.FloodError{RetryAfter: 3}
		}
		return nil
	})
	delay := &recordingDelay{hook: func(context.Context, time.Duration) error { return nil }}
	chat := &telebot.Chat{ID: 42}

	result, pending, err := sendPartsWithContext(
		context.Background(), sender, chat, []string{"<b>Olá</b>"}, 1, 1, 77, delay.wait,
	)
	if err != nil {
		t.Fatalf("sendPartsWithContext error = %v", err)
	}
	if len(pending) != 0 || !result.Complete() || result.ConfirmedParts != 1 {
		t.Fatalf("result = %+v pending=%v, want delivered/1", result, pending)
	}
	calls := sender.callRecords()
	if len(calls) != 2 {
		t.Fatalf("send calls = %d, want 2 (flood retry)", len(calls))
	}
	for i, call := range calls {
		if call.parseMode != telebot.ModeHTML {
			t.Fatalf("call %d parseMode = %q, want HTML on retry", i, call.parseMode)
		}
		if call.threadID != 77 || call.payload != "<b>Olá</b>" {
			t.Fatalf("call %d = %+v, want thread 77 and original HTML", i, call)
		}
	}
	delays := delay.recorded()
	if len(delays) != 1 || delays[0] != 3*time.Second {
		t.Fatalf("retry waits = %v, want [3s]", delays)
	}
}

func TestSendPartsWithContext_FormattingRefusalFallsBackToReadableText(t *testing.T) {
	sender := &scriptedDeliverySender{}
	sender.setHandler(func(call deliveryCallRecord, index int) error {
		if index == 1 {
			return errors.New("telegram: Bad Request: can't parse entities: Unsupported start tag (400)")
		}
		return nil
	})
	chat := &telebot.Chat{ID: 42}
	text := "## Título\n\n**conteúdo**"
	htmlChunks := splitHTML(MarkdownToHTML(text), telegramMessageLimit)
	result, pending, err := sendPartsWithContext(
		context.Background(), sender, chat, htmlChunks, 1, len(htmlChunks), 9, nil,
	)
	if err != nil {
		t.Fatalf("sendPartsWithContext error = %v", err)
	}
	if !result.Complete() || len(pending) != 0 {
		t.Fatalf("result = %+v pending=%v, want complete", result, pending)
	}
	calls := sender.callRecords()
	if len(calls) != 2 {
		t.Fatalf("send calls = %d, want 2 (HTML then readable plain text)", len(calls))
	}
	if calls[0].parseMode != telebot.ModeHTML || calls[0].threadID != 9 {
		t.Fatalf("first call = %+v, want HTML/thread 9", calls[0])
	}
	if calls[1].parseMode != "" || calls[1].threadID != 9 {
		t.Fatalf("fallback call = %+v, want plain text/thread 9", calls[1])
	}
	if strings.Contains(calls[1].payload, "<") {
		t.Fatalf("plain fallback still contains markup: %q", calls[1].payload)
	}
	if !strings.Contains(calls[1].payload, "Título") || !strings.Contains(calls[1].payload, "conteúdo") {
		t.Fatalf("plain fallback lost human text: %q", calls[1].payload)
	}
}

func TestSendPartsWithContext_CancelDuringWaitStopsWithoutSuccess(t *testing.T) {
	sender := &scriptedDeliverySender{}
	sender.setHandler(func(deliveryCallRecord, int) error {
		return telebot.FloodError{RetryAfter: 5}
	})
	ctx, cancel := context.WithCancel(context.Background())
	delay := &recordingDelay{hook: func(ctx context.Context, _ time.Duration) error {
		cancel()
		return ctx.Err()
	}}
	result, pending, err := sendPartsWithContext(
		ctx, sender, &telebot.Chat{ID: 42}, []string{"<b>um</b>"}, 1, 1, 7, delay.wait,
	)
	if err == nil {
		t.Fatal("expected canceled wait error")
	}
	if result.Complete() || result.ConfirmedParts != 0 || result.State != pipelinepkg.DeliveryStateFailed {
		t.Fatalf("result = %+v, want failed/0 not complete", result)
	}
	if result.Reason != "canceled" || result.Uncertain {
		t.Fatalf("reason=%q uncertain=%v, want canceled/false", result.Reason, result.Uncertain)
	}
	if len(pending) != 1 {
		t.Fatalf("pending = %v, want the unsent part", pending)
	}
	if len(sender.callRecords()) != 1 {
		t.Fatalf("send calls = %d, want 1 (no retry after cancellation)", len(sender.callRecords()))
	}
}

func TestSendPartsWithContext_PartialAndUncertainClassification(t *testing.T) {
	parts := []string{"<b>um</b>", "<b>dois</b>", "<b>três</b>"}
	chat := &telebot.Chat{ID: 42}

	definite := &scriptedDeliverySender{}
	definite.setHandler(func(_ deliveryCallRecord, index int) error {
		if index == 2 {
			return errors.New("telegram: Bad Request: chat not found (400)")
		}
		return nil
	})
	result, pending, err := sendPartsWithContext(context.Background(), definite, chat, parts, 1, 3, 5, func(context.Context, time.Duration) error { return nil })
	if err == nil {
		t.Fatal("expected partial failure")
	}
	if result.State != pipelinepkg.DeliveryStatePartial || result.ConfirmedParts != 1 || result.Uncertain {
		t.Fatalf("definite result = %+v, want partial/1/not uncertain", result)
	}
	if result.Reason != deliveryReasonSendFailed || len(pending) != 2 || pending[0] != parts[1] {
		t.Fatalf("definite pending=%v reason=%q, want [%q %q]/send_failed", pending, result.Reason, parts[1], parts[2])
	}

	uncertain := &scriptedDeliverySender{}
	uncertain.setHandler(func(_ deliveryCallRecord, index int) error {
		if index == 2 {
			return errors.New("read tcp: connection reset by peer")
		}
		return nil
	})
	result, pending, err = sendPartsWithContext(context.Background(), uncertain, chat, parts, 1, 3, 5, func(context.Context, time.Duration) error { return nil })
	if err == nil {
		t.Fatal("expected uncertain failure")
	}
	if result.State != pipelinepkg.DeliveryStateUncertain || !result.Uncertain || result.ConfirmedParts != 1 {
		t.Fatalf("uncertain result = %+v, want uncertain/true/1", result)
	}
	if result.Reason != deliveryReasonNetwork || len(pending) != 2 {
		t.Fatalf("uncertain pending=%v reason=%q, want 2 pending/network_uncertain", pending, result.Reason)
	}
}

func TestPendingDeliveryStore_ScopeExpiryAndSizeLimit(t *testing.T) {
	store := newPendingDeliveryStore()
	now := time.Unix(1_700_000_000, 0)
	store.now = func() time.Time { return now }
	scope := deliveryScope{ChatID: 1, ThreadID: 2, UserID: 3}
	other := deliveryScope{ChatID: 1, ThreadID: 2, UserID: 4}

	store.put(scope, &pendingDelivery{Parts: []string{"a", "b"}, NextPart: 2, TotalParts: 3})
	item, expired := store.get(scope)
	if item == nil || expired || len(item.Parts) != 2 || item.NextPart != 2 || item.TotalParts != 3 {
		t.Fatalf("get = %+v expired=%v, want stored pending", item, expired)
	}
	if stored, _ := store.get(other); stored != nil {
		t.Fatal("pending delivery leaked to another user scope")
	}

	store.put(scope, &pendingDelivery{Parts: []string{"novo"}, NextPart: 1, TotalParts: 1})
	item, _ = store.get(scope)
	if item == nil || len(item.Parts) != 1 || item.Parts[0] != "novo" {
		t.Fatalf("scope must keep one pending response; got %+v", item)
	}

	now = now.Add(pendingDeliveryTTL + time.Second)
	item, expired = store.get(scope)
	if item != nil || !expired {
		t.Fatalf("expired get = %+v expired=%v, want nil/true", item, expired)
	}

	store.put(scope, &pendingDelivery{Parts: []string{"ok"}, NextPart: 1, TotalParts: 1})
	store.put(scope, &pendingDelivery{Parts: []string{strings.Repeat("x", maxPendingDeliveryBytes+1)}, NextPart: 1, TotalParts: 1})
	if item, _ := store.get(scope); item != nil {
		t.Fatal("oversized payload must not remain stored")
	}
}

func TestDeliveryRecovery_PartialFailureResendsOnlyPendingParts(t *testing.T) {
	sender := &scriptedDeliverySender{}
	text := multipartDeliveryText()
	chunks := splitHTML(MarkdownToHTML(text), telegramMessageLimit)
	if len(chunks) < 2 {
		t.Fatalf("test text produced %d chunk(s), want multiple", len(chunks))
	}
	sender.setHandler(func(_ deliveryCallRecord, index int) error {
		if index == 2 {
			return errors.New("telegram: Bad Request: chat not found (400)")
		}
		return nil
	})
	rl := &recordingDeliveryRunLog{fakeRunLog: &fakeRunLog{}}
	bc := &BotController{deliverySender: sender, runLog: rl}
	output := telegramPipelineOutput{bc: bc}

	result, err := output.SendReplyWithContext(context.Background(), pipelinepkg.DeliveryRequest{
		ChatID: 42, ThreadID: 7, UserID: 100, RunID: "run-partial", Text: text,
	})
	if err == nil {
		t.Fatal("expected initial delivery failure")
	}
	if result.State != pipelinepkg.DeliveryStatePartial || result.ConfirmedParts != 1 {
		t.Fatalf("result = %+v, want partial/1", result)
	}
	stored, _ := bc.deliveryStore().get(deliveryScope{ChatID: 42, ThreadID: 7, UserID: 100})
	if stored == nil || stored.NextPart != 2 || stored.TotalParts != len(chunks) || len(stored.Parts) != len(chunks)-1 {
		t.Fatalf("stored pending = %+v, want parts[1:] of %d chunks", stored, len(chunks))
	}

	sender.resetCalls()
	sender.setHandler(nil)
	reply, cmdErr := bc.cmdRecoverDelivery(42, 7, 100, "/recuperar")
	if cmdErr != nil {
		t.Fatalf("cmdRecoverDelivery error = %v", cmdErr)
	}
	if !strings.Contains(reply, "Entrega reenviada") {
		t.Fatalf("reply = %q, want success", reply)
	}
	calls := sender.callRecords()
	if len(calls) != len(chunks)-1 {
		t.Fatalf("recovery sent %d parts, want %d pending parts", len(calls), len(chunks)-1)
	}
	for i, call := range calls {
		if call.payload != chunks[i+1] {
			t.Fatalf("recovered part %d = %q, want original chunk %q", i, call.payload, chunks[i+1])
		}
		if call.threadID != 7 || call.parseMode != telebot.ModeHTML {
			t.Fatalf("recovered part %d = %+v, want same topic and HTML", i, call)
		}
	}
	if item, _ := bc.deliveryStore().get(deliveryScope{ChatID: 42, ThreadID: 7, UserID: 100}); item != nil {
		t.Fatalf("pending should be cleared after recovery: %+v", item)
	}
	updates := rl.recordedUpdates()
	if len(updates) == 0 || updates[len(updates)-1].DeliveryState == nil || *updates[len(updates)-1].DeliveryState != runlog.DeliveryStateDelivered {
		t.Fatalf("runlog updates = %+v, want final delivered state", updates)
	}
}

func TestDeliveryRecovery_UncertainRequiresConfirmation(t *testing.T) {
	sender := &scriptedDeliverySender{}
	text := multipartDeliveryText()
	chunks := splitHTML(MarkdownToHTML(text), telegramMessageLimit)
	sender.setHandler(func(_ deliveryCallRecord, index int) error {
		if index == 2 {
			return errors.New("read tcp: connection reset by peer")
		}
		return nil
	})
	bc := &BotController{deliverySender: sender}
	output := telegramPipelineOutput{bc: bc}
	result, err := output.SendReplyWithContext(context.Background(), pipelinepkg.DeliveryRequest{
		ChatID: 42, ThreadID: 7, UserID: 100, RunID: "run-uncertain", Text: text,
	})
	if err == nil || result.State != pipelinepkg.DeliveryStateUncertain || !result.Uncertain {
		t.Fatalf("result = %+v err=%v, want uncertain", result, err)
	}
	before := len(sender.callRecords())
	reply, cmdErr := bc.cmdRecoverDelivery(42, 7, 100, "/recuperar")
	if cmdErr != nil {
		t.Fatalf("cmdRecoverDelivery error = %v", cmdErr)
	}
	if !strings.Contains(reply, "incerta") || !strings.Contains(reply, "duplicidade") || !strings.Contains(reply, "/recuperar confirmar") {
		t.Fatalf("warning reply = %q, want duplication warning", reply)
	}
	if len(sender.callRecords()) != before {
		t.Fatal("uncertain recovery must not resend before confirmation")
	}

	sender.setHandler(nil)
	reply, cmdErr = bc.cmdRecoverDelivery(42, 7, 100, "/recuperar confirmar")
	if cmdErr != nil {
		t.Fatalf("confirmed recovery error = %v", cmdErr)
	}
	if !strings.Contains(reply, "Entrega reenviada") {
		t.Fatalf("confirmed reply = %q, want success", reply)
	}
	recovered := sender.callRecords()[before:]
	if len(recovered) != len(chunks)-1 {
		t.Fatalf("confirmed recovery sent %d parts, want %d", len(recovered), len(chunks)-1)
	}
	for i, call := range recovered {
		if call.payload != chunks[i+1] {
			t.Fatalf("confirmed recovered part %d = %q, want %q", i, call.payload, chunks[i+1])
		}
	}
}

func TestDeliveryRecovery_ScopeRefusalExpiryRestartResetAndStatus(t *testing.T) {
	scope := deliveryScope{ChatID: 42, ThreadID: 7, UserID: 100}
	newSender := func() *scriptedDeliverySender {
		sender := &scriptedDeliverySender{}
		sender.setHandler(nil)
		return sender
	}

	// Scope refusal: another user cannot recover this pending delivery.
	sender := newSender()
	rl := &recordingDeliveryRunLog{fakeRunLog: &fakeRunLog{latest: &runlog.RunRecord{
		ChatID: 42, ThreadID: 7, UserID: 100, DeliveryState: runlog.DeliveryStatePartial, DeliveryConfirmed: 1,
	}}}
	bc := &BotController{deliverySender: sender, runLog: rl}
	bc.deliveryStore().put(scope, &pendingDelivery{Parts: []string{"<b>dois</b>"}, NextPart: 2, TotalParts: 2})
	reply, err := bc.cmdRecoverDelivery(42, 7, 200, "/recuperar")
	if err != nil {
		t.Fatalf("scope refusal error = %v", err)
	}
	if !strings.Contains(strings.ToLower(reply), "escopo") && !strings.Contains(strings.ToLower(reply), "indisponível") {
		t.Fatalf("scope refusal reply = %q, want scope/unavailable message", reply)
	}
	if len(sender.callRecords()) != 0 {
		t.Fatal("another scope must not resend pending content")
	}

	// Expiry: the pending content is unavailable after 15 min.
	expiringSender := newSender()
	expiringBC := &BotController{deliverySender: expiringSender}
	now := time.Unix(1_700_000_000, 0)
	store := expiringBC.deliveryStore()
	store.now = func() time.Time { return now }
	store.put(scope, &pendingDelivery{Parts: []string{"<b>dois</b>"}, NextPart: 2, TotalParts: 2})
	now = now.Add(pendingDeliveryTTL + time.Second)
	reply, err = expiringBC.cmdRecoverDelivery(42, 7, 100, "/recuperar")
	if err != nil {
		t.Fatalf("expired recovery error = %v", err)
	}
	if !strings.Contains(reply, "expirou") && !strings.Contains(reply, "indisponível") {
		t.Fatalf("expired reply = %q, want expiry/unavailable", reply)
	}
	if len(expiringSender.callRecords()) != 0 {
		t.Fatal("expired content must not be resent")
	}

	// Restart: pending memory is gone, but the persisted runlog explains why.
	restartSender := newSender()
	restartRL := &recordingDeliveryRunLog{fakeRunLog: &fakeRunLog{latest: &runlog.RunRecord{
		ChatID: 42, ThreadID: 7, UserID: 100, DeliveryState: runlog.DeliveryStatePartial, DeliveryConfirmed: 1,
	}}}
	restartBC := &BotController{deliverySender: restartSender, runLog: restartRL}
	reply, err = restartBC.cmdRecoverDelivery(42, 7, 100, "/recuperar")
	if err != nil {
		t.Fatalf("restart recovery error = %v", err)
	}
	if !strings.Contains(reply, "indisponível") && !strings.Contains(reply, "reiniciou") {
		t.Fatalf("restart reply = %q, want unavailable after restart", reply)
	}
	if len(restartSender.callRecords()) != 0 {
		t.Fatal("after restart nothing may be resent")
	}

	// Reset discards pending delivery.
	resetSender := newSender()
	resetBC := &BotController{deliverySender: resetSender}
	resetBC.deliveryStore().put(scope, &pendingDelivery{Parts: []string{"<b>dois</b>"}, NextPart: 2, TotalParts: 2})
	resetBC.ResetSession(42, 7, 100, true, false)
	if item, _ := resetBC.deliveryStore().get(scope); item != nil {
		t.Fatalf("reset must discard pending delivery: %+v", item)
	}
	if _, err := resetBC.cmdRecoverDelivery(42, 7, 100, "/recuperar"); err != nil {
		t.Fatalf("recovery after reset error = %v", err)
	}
	if len(resetSender.callRecords()) != 0 {
		t.Fatal("reset must not leave resendable content")
	}

	// /status offers recovery for pending delivery and explains expiry.
	statusBC := &BotController{}
	statusStore := statusBC.deliveryStore()
	statusNow := time.Unix(1_700_000_000, 0)
	statusStore.now = func() time.Time { return statusNow }
	statusStore.put(scope, &pendingDelivery{Parts: []string{"<b>dois</b>"}, NextPart: 2, TotalParts: 3})
	status, err := statusBC.cmdStatus(42, 7, 100, false)
	if err != nil {
		t.Fatalf("cmdStatus error = %v", err)
	}
	if !strings.Contains(status, "/recuperar") {
		t.Fatalf("status = %q, want recovery hint", status)
	}
	statusNow = statusNow.Add(pendingDeliveryTTL + time.Second)
	status, err = statusBC.cmdStatus(42, 7, 100, false)
	if err != nil {
		t.Fatalf("cmdStatus expired error = %v", err)
	}
	if !strings.Contains(status, "expirada") && !strings.Contains(status, "expirou") && !strings.Contains(status, "indisponível") {
		t.Fatalf("expired status = %q, want expiry/unavailable hint", status)
	}
}

func TestMatchCommand_RecoverDelivery(t *testing.T) {
	for _, text := range []string{"/recuperar", "/recuperar confirmar", "recuperar entrega", "reenviar pendentes"} {
		got := MatchCommand(text)
		if got == nil || got.Type != CmdRecoverDelivery {
			t.Fatalf("MatchCommand(%q) = %+v, want CmdRecoverDelivery", text, got)
		}
	}
	if !isRecoveryConfirmationText("/recuperar confirmar") {
		t.Fatal("/recuperar confirmar must be recognized as confirmation")
	}
	if isRecoveryConfirmationText("/recuperar") {
		t.Fatal("/recuperar alone must not be treated as confirmation")
	}
}
