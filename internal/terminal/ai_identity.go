package terminal

import (
	"context"
	"io"
	"strings"
)

// AIIdentityGeneration changes when a submitted slash command can switch the
// active conversation without restarting the foreground process.
func (s *Session) AIIdentityGeneration() uint64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.aiIdentityGeneration
}

// Called with s.mu held. Track only enough input to invalidate an observed
// identity; prompt contents are never persisted or exposed.
func (s *Session) noteAIIdentityInput(data []byte) {
	text := strings.ReplaceAll(strings.ReplaceAll(string(data), "\x1b[200~", ""), "\x1b[201~", "")
	for _, b := range []byte(text) {
		switch b {
		case '\r', '\n':
			command := strings.TrimSpace(string(s.aiIdentityInput))
			if strings.HasPrefix(command, "/") && !strings.HasPrefix(command, "/status") && !strings.HasPrefix(command, "/model ") && !strings.HasPrefix(command, "/effort ") && command != "/compact" {
				s.aiIdentityGeneration++
			}
			s.aiIdentityInput = nil
		case 3, 21:
			s.aiIdentityInput = nil
		case 8, 127:
			if len(s.aiIdentityInput) > 0 {
				s.aiIdentityInput = s.aiIdentityInput[:len(s.aiIdentityInput)-1]
			}
		default:
			if len(s.aiIdentityInput) < 4096 {
				s.aiIdentityInput = append(s.aiIdentityInput, b)
			}
		}
	}
}

// ObserveAIStatus preserves foreground and user-input checks while allowing
// assistant output to advance. A read-only /status query is valid mid-turn.
func (s *Session) ObserveAIStatus(ctx context.Context) (InteractionObservation, error) {
	return s.observeAIStatus(ctx, s.ForegroundCommandLines, s.BridgeScreenSnapshot)
}
func (s *Session) observeAIStatus(ctx context.Context, foreground func(context.Context) ([]string, error), capture func(context.Context) (BridgeSnapshot, error)) (InteractionObservation, error) {
	before := s.interactionCursor()
	if before.Closed || before.HistoryMode {
		return InteractionObservation{}, ErrInteractionStale
	}
	lines, err := foreground(ctx)
	if err != nil {
		return InteractionObservation{}, err
	}
	screen, err := capture(ctx)
	if err != nil {
		return InteractionObservation{}, err
	}
	after := s.interactionCursor()
	if !sameInteractionInput(before, after) {
		return InteractionObservation{}, ErrInteractionStale
	}
	empty := ""
	fingerprint := interactionFingerprint(BridgeSnapshot{Capture: &empty}, lines, after)
	return InteractionObservation{Screen: screen, Foreground: lines, Fingerprint: fingerprint}, nil
}

// InspectAIStatus serializes a read-only status query with browser/mobile input.
// The foreground, input generation and empty composer are rechecked under the
// input lock. Changes to the answer body do not invalidate a safe query.
func (s *Session) InspectAIStatus(ctx context.Context, fingerprint string, allow func(BridgeSnapshot) bool, inspect func(func([]byte) error) (string, error)) (string, error) {
	observe := func(ctx context.Context) (InteractionObservation, error) {
		observation, err := s.ObserveAIStatus(ctx)
		if err != nil {
			return observation, err
		}
		if !allow(observation.Screen) {
			return observation, ErrInteractionStale
		}
		return observation, nil
	}
	return s.inspectAIStatus(ctx, fingerprint, inspect, observe)
}
func (s *Session) inspectAIStatus(ctx context.Context, fingerprint string, inspect func(func([]byte) error) (string, error), observe func(context.Context) (InteractionObservation, error)) (string, error) {

	type result struct {
		id  string
		err error
	}
	done := make(chan result, 1)
	go func() {
		s.inputMu.Lock()
		defer s.inputMu.Unlock()
		if err := ctx.Err(); err != nil {
			done <- result{err: err}
			return
		}
		current, err := observe(ctx)
		if err != nil || current.Fingerprint != fingerprint {
			done <- result{err: ErrInteractionStale}
			return
		}
		s.mu.RLock()
		writer, closed := s.stdin, s.closed
		s.mu.RUnlock()
		if writer == nil || closed {
			done <- result{err: ErrInteractionStale}
			return
		}
		write := func(data []byte) error {
			n, err := writer.Write(data)
			if err == nil && n != len(data) {
				return io.ErrShortWrite
			}
			return err
		}
		id, err := inspect(write)
		done <- result{id, err}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case r := <-done:
		return r.id, r.err
	}
}
