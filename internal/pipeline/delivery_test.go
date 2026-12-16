package pipeline

import (
	"strings"
	"testing"

	"github.com/igormaneschy/aurelia/internal/bridge"
	"github.com/igormaneschy/aurelia/internal/runlog"
)

func TestHandleResultEvent_FullDeliveryConfirmsAndRecordsDelivered(t *testing.T) {
	fo := &deliveryFakeOutput{
		fakeOutput: &fakeOutput{},
		result: DeliveryResult{
			State:          DeliveryStateDelivered,
			TotalParts:     1,
			ConfirmedParts: 1,
		},
	}
	s, spy, ownership := newOwnedDeliveryResultService(t, fo)
	var assistant strings.Builder

	outcome := s.handleResultEvent(1, 0, 7, bridge.Event{Type: "result", Content: "answer"}, &assistant, "hello", 100, false, nil, ownership)

	if outcome != OutcomeSuccess {
		t.Fatalf("outcome = %v, want OutcomeSuccess", outcome)
	}
	if !fo.confirmCalled {
		t.Fatal("ConfirmMessage must be called after every part is confirmed")
	}
	if reqs := fo.deliveryCalls(); len(reqs) != 1 || reqs[0].Text != "answer" {
		t.Fatalf("delivery calls = %+v, want one request with the final answer", reqs)
	}
	comps := spy.recordedCompletions()
	if len(comps) != 1 {
		t.Fatalf("completions = %+v, want one completion", comps)
	}
	agg := comps[0].agg
	if agg.DeliveryState != runlog.DeliveryStateDelivered || agg.DeliveryConfirmed != 1 {
		t.Fatalf("delivery aggregate = state=%q confirmed=%d, want delivered/1", agg.DeliveryState, agg.DeliveryConfirmed)
	}
}
