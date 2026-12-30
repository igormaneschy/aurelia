package pipeline

import (
	"context"
	"fmt"
	"time"

	"github.com/igormaneschy/aurelia/internal/bridge"
)

// runDeadlineGrace lets the run cap fire before the bridge proxy deadline.
const runDeadlineGrace = time.Minute

func (s *Service) safetyCap() time.Duration {
	return s.config.SafetyCapDuration()
}

func (s *Service) timeoutUserMessage(origin string) string {
	if origin == timeoutOriginMaxExecution {
		return buildSafetyCapMessage(int(s.safetyCap() / time.Minute))
	}
	return buildTimeoutMessage(origin)
}

func buildSafetyCapMessage(capMinutes int) string {
	return fmt.Sprintf("Tempo máximo de execução atingido (limite configurado: %d min).\n\n"+
		"A solicitação foi muito complexa. Tente dividir em partes menores.", capMinutes)
}

func (s *Service) newRunTimer(d time.Duration) (<-chan time.Time, func() bool) {
	if s.timerFactory != nil {
		return s.timerFactory(d)
	}
	t := time.NewTimer(d)
	return t.C, t.Stop
}

func (s *Service) runRequest(req bridge.Request) bridge.Request {
	req.ExecuteDeadline = s.safetyCap() + runDeadlineGrace
	return req
}

func (s *Service) runBridgeExecute(ctx context.Context, req bridge.Request) (<-chan bridge.Event, error) {
	return s.bridge.Execute(ctx, s.runRequest(req))
}
