package api

import (
	"context"
	"testing"
	"time"

	"github.com/ttyob/jeex-terminal/internal/agent"
)

func TestAgentRunApprovalMatchesOnlyCurrentCommand(t *testing.T) {
	approval := &agentRunApproval{}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	announced := make(chan struct{})
	answer := make(chan bool, 1)
	go func() {
		allowed, err := approval.wait(ctx, agent.CommandProposal{ID: "step-1"}, func() error { close(announced); return nil })
		answer <- err == nil && allowed
	}()
	<-announced
	approval.decide("wrong-step", true)
	select {
	case <-answer:
		t.Fatal("approved a different command")
	default:
	}
	approval.decide("step-1", true)
	if !<-answer {
		t.Fatal("current command was not approved")
	}
	approval.decide("step-1", true) // stale approval must not affect a later step.
	approved, err := approval.wait(ctx, agent.CommandProposal{ID: "step-2"}, func() error { approval.decide("step-1", true); approval.decide("step-2", false); return nil })
	if err != nil || approved {
		t.Fatalf("approval=%v err=%v", approved, err)
	}
}

func TestAgentRunApprovalCancellationUnblocksWaiter(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	approval := &agentRunApproval{}
	_, err := approval.wait(ctx, agent.CommandProposal{ID: "step"}, func() error { cancel(); return nil })
	if err != context.Canceled {
		t.Fatalf("err=%v", err)
	}
	approval.mu.Lock()
	defer approval.mu.Unlock()
	if approval.answer != nil || approval.commandID != "" {
		t.Fatal("cancelled approval left a pending command")
	}
}
