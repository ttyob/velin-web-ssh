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

// InspectAIStatus serializes a bounded, non-model /status query with all
// browser/mobile input. The caller must first prove an idle, empty composer.
// Rechecking the observation under the input lock prevents overwriting a draft.
func (s *Session) InspectAIStatus(ctx context.Context, fingerprint string, inspect func(func([]byte) error) (string, error)) (string, error) {
	return s.inspectAIStatus(ctx, fingerprint, inspect, s.ObserveInteraction)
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
