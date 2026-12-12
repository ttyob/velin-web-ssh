package terminal

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAIIdentityGenerationTracksSwitchCommands(t *testing.T) {
	s, _, _ := interactionFixture()
	for _, text := range []string{"normal prompt\r", "/status\r", "/model gpt-6\r", "/effort high\r"} {
		s.recordInputActivity(len(text), []byte(text))
	}
	if got := s.AIIdentityGeneration(); got != 0 {
		t.Fatalf("ordinary input reset binding: %d", got)
	}
	for _, text := range []string{"/", "n", "e", "w", "\r"} {
		s.recordInputActivity(len(text), []byte(text))
	}
	if got := s.AIIdentityGeneration(); got != 1 {
		t.Fatalf("/new did not reset binding: %d", got)
	}
	s.recordInputActivity(5, []byte("/r\t\r"))
	if got := s.AIIdentityGeneration(); got != 2 {
		t.Fatalf("completed slash command did not reset binding: %d", got)
	}
}

func TestAIIdentityProbeRejectsChangedDraftBeforeWriting(t *testing.T) {
	s, writer, observe := interactionFixture()
	initial, _ := observe(context.Background())
	s.recordInputActivity(5, []byte("draft"))
	_, e := s.inspectAIStatus(context.Background(), initial.Fingerprint, func(write func([]byte) error) (string, error) { return "", write([]byte("/status")) }, observe)
	if !errors.Is(e, ErrInteractionStale) || writer.String() != "" {
		t.Fatalf("changed draft overwritten: %v %q", e, writer.String())
	}
}

func TestAIIdentityProbeSerializesStatusWithUserInput(t *testing.T) {
	s, writer, observe := interactionFixture()
	initial, _ := observe(context.Background())
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		_, e := s.inspectAIStatus(context.Background(), initial.Fingerprint, func(write func([]byte) error) (string, error) {
			if e := write([]byte("/status")); e != nil {
				return "", e
			}
			close(entered)
			<-release
			return "id", write([]byte("\r\x1b"))
		}, observe)
		done <- e
	}()
	<-entered
	userDone := make(chan error, 1)
	go func() { userDone <- s.WriteTask([]byte("user draft")) }()
	select {
	case e := <-userDone:
		t.Fatalf("user input interleaved: %v", e)
	case <-time.After(20 * time.Millisecond):
	}
	close(release)
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	if e := <-userDone; e != nil {
		t.Fatal(e)
	}
	if got := writer.String(); got != "/status\r\x1buser draft" {
		t.Fatalf("interleaved input: %q", got)
	}
}

func TestAIStatusObservationAllowsOutputButRejectsUserInput(t *testing.T) {
	s, _, _ := interactionFixture()
	foreground := func(context.Context) ([]string, error) { return []string{"codex"}, nil }
	capture := func(ctx context.Context) (BridgeSnapshot, error) { return s.BridgeScreenSnapshot(ctx) }
	initial, e := s.observeAIStatus(context.Background(), foreground, capture)
	if e != nil {
		t.Fatal(e)
	}
	s.broadcastOutput([]byte("\x1b[Hassistant continues streaming"))
	current, e := s.observeAIStatus(context.Background(), foreground, capture)
	if e != nil || current.Fingerprint != initial.Fingerprint {
		t.Fatalf("answer output invalidated status: %v", e)
	}
	s.recordInputActivity(5, []byte("draft"))
	changed, e := s.observeAIStatus(context.Background(), foreground, capture)
	if e != nil || changed.Fingerprint == initial.Fingerprint {
		t.Fatalf("draft input did not invalidate observation: %v", e)
	}
	racingForeground := func(context.Context) ([]string, error) {
		s.recordInputActivity(1, []byte("x"))
		return []string{"codex"}, nil
	}
	if _, e := s.observeAIStatus(context.Background(), racingForeground, capture); !errors.Is(e, ErrInteractionStale) {
		t.Fatalf("racing user input accepted: %v", e)
	}
}
