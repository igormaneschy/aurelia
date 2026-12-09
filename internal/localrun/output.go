package localrun

import (
	"encoding/json"
	"sync"
	"time"

	"github.com/igormaneschy/aurelia/internal/ipc"
	"github.com/igormaneschy/aurelia/internal/pipeline"
	"github.com/igormaneschy/aurelia/internal/transport"
)

// Output adapts pipeline.Output to a buffered local run.
type Output struct {
	run *Run

	mu      sync.Mutex
	done    chan struct{}
	once    sync.Once
	errored bool
	errText string
}

func newOutput(run *Run) *Output {
	return &Output{run: run, done: make(chan struct{})}
}

// Done is closed when the pipeline produced a terminal output.
func (o *Output) Done() <-chan struct{} {
	return o.done
}

func (o *Output) markDone() {
	o.once.Do(func() { close(o.done) })
}

// Errored reports whether the pipeline emitted a terminal error.
func (o *Output) Errored() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.errored
}

// ErrorText returns the terminal error text, if any.
func (o *Output) ErrorText() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.errText
}

// Cancel marks the output as finished without adding a synthetic message.
func (o *Output) Cancel() {
	o.markDone()
}

// Fail emits a redacted terminal error.
func (o *Output) Fail(err error) {
	o.FailWith(err, true)
}

// FailWith marks the run failed and optionally surfaces the error event.
func (o *Output) FailWith(err error, surface bool) {
	text := pipeline.RedactSecrets(err.Error())
	o.mu.Lock()
	o.errored = true
	o.errText = text
	o.mu.Unlock()
	if surface {
		o.append(ipc.IPCEvent{Type: ipc.EventTypeError, Error: text})
	}
	o.markDone()
}

func (o *Output) append(event ipc.IPCEvent) {
	o.run.append(event)
}

func (o *Output) StartTyping(_ int64, _ int) func() {
	return func() {}
}

func (o *Output) NewProgress(_ int64, _ int) pipeline.ProgressReporter {
	return &progress{out: o, startTime: time.Now()}
}

func (o *Output) SendError(_ int64, _ int, text string) error {
	o.mu.Lock()
	o.errored = true
	o.errText = text
	o.mu.Unlock()
	o.append(ipc.IPCEvent{Type: ipc.EventTypeError, Error: text})
	o.markDone()
	return nil
}

func (o *Output) SendReply(_ int64, _ int, text string) (int64, error) {
	o.append(ipc.IPCEvent{Type: ipc.EventTypeMessage, Body: text})
	o.markDone()
	return 0, nil
}

func (o *Output) SendText(_ int64, _ int, text string) (transport.MessageHandle, error) {
	o.append(ipc.IPCEvent{Type: ipc.EventTypeStreamChunk, Body: text})
	return nil, nil
}

func (o *Output) DeleteMessage(_ transport.MessageHandle) {}

// ConfirmMessage marks done for local-handled paths that call SendText then
// ConfirmMessage without SendReply/SendError.
func (o *Output) ConfirmMessage(_ int64, _ int) {
	o.markDone()
}

type progress struct {
	out       *Output
	lastText  string
	startTime time.Time
}

func (p *progress) ReportText(text string) {
	if text == "" || text == p.lastText {
		return
	}
	if len(text) > len(p.lastText) && text[:len(p.lastText)] == p.lastText {
		p.out.append(ipc.IPCEvent{Type: ipc.EventTypeStreamChunk, Body: text[len(p.lastText):]})
	} else {
		p.out.append(ipc.IPCEvent{Type: ipc.EventTypeStreamChunk, Body: "\n" + text + "\n"})
	}
	p.lastText = text
}

func (p *progress) emit(payload ipc.ProgressPayload) {
	payload.ElapsedMs = time.Since(p.startTime).Milliseconds()
	body, err := json.Marshal(payload)
	if err != nil {
		return
	}
	p.out.append(ipc.IPCEvent{Type: ipc.EventTypeProgress, Body: string(body)})
}

func (p *progress) ReportTool(toolName, detail string) {
	p.emit(ipc.ProgressPayload{State: string(pipeline.ProgressStateWorking), ToolName: toolName, Detail: detail})
}

func (p *progress) ReportToolResult(_ string) {
	p.emit(ipc.ProgressPayload{State: string(pipeline.ProgressStateWorking), ToolDone: true})
}

func (p *progress) ReportState(state pipeline.ProgressState, detail string) {
	p.emit(ipc.ProgressPayload{State: string(state), Detail: detail})
}

func (p *progress) Delete() {}
