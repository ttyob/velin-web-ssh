package terminal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	ErrInteractionStale           = errors.New("terminal interaction changed")
	ErrInteractionInvalid         = errors.New("invalid terminal interaction")
	ErrInteractionTextUnavailable = errors.New("terminal bracketed paste is not enabled")
)

// InteractionObservation is an observation, never evidence of a pending
// permission request. The caller must display the actual screen to the user.
type InteractionObservation struct {
	Screen      BridgeSnapshot
	Foreground  []string
	Fingerprint string
}

type interactionCursor struct {
	StreamID      string
	Offset        uint64
	Rows, Cols    int
	Geometry      uint64
	Input, Output time.Time
	Closed        bool
	HistoryMode   bool
	HistoryPos    int
}

func (s *Session) interactionCursor() interactionCursor {
	s.mu.RLock()
	defer s.mu.RUnlock()
	g := s.geometryLocked()
	return interactionCursor{s.streamID, s.buffer.End(), g.Rows, g.Cols,
		g.GeometryVersion, s.lastInputAt, s.lastOutputAt, s.closed, s.tmuxHistoryMode, s.tmuxHistoryPos}
}

func interactionFingerprint(screen BridgeSnapshot, foreground []string, cursor interactionCursor) string {
	data, _ := json.Marshal(struct {
		Screen     BridgeSnapshot
		Foreground []string
		Cursor     interactionCursor
	}{screen, foreground, cursor})
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

func (s *Session) ObserveInteraction(ctx context.Context) (InteractionObservation, error) {
	before := s.interactionCursor()
	if before.Closed || before.HistoryMode {
		return InteractionObservation{}, ErrInteractionStale
	}
	foreground, err := s.ForegroundCommandLines(ctx)
	if err != nil {
		return InteractionObservation{}, err
	}
	screen, err := s.BridgeScreenSnapshot(ctx)
	if err != nil {
		return InteractionObservation{}, err
	}
	after := s.interactionCursor()
	if before != after {
		return InteractionObservation{}, ErrInteractionStale
	}
	return InteractionObservation{screen, foreground, interactionFingerprint(screen, foreground, after)}, nil
}

// InteractionBytes accepts a single manual key, or one plain text paste with
// no Enter. In particular neither an approval word nor arbitrary escape bytes
// can be submitted as an action. Option IDs need a future live request provider.
func InteractionBytes(action, text string) ([]byte, error) {
	if action == "text" {
		if strings.TrimSpace(text) == "" || len(text) > 4000 || !utf8.ValidString(text) {
			return nil, ErrInteractionInvalid
		}
		for _, r := range text {
			if unicode.IsControl(r) {
				return nil, ErrInteractionInvalid
			}
		}
		return []byte("\x1b[200~" + text + "\x1b[201~"), nil
	}
	if text != "" {
		return nil, ErrInteractionInvalid
	}
	keys := map[string]string{
		"up": "\x1b[A", "down": "\x1b[B", "right": "\x1b[C", "left": "\x1b[D",
		"tab": "\t", "space": " ", "enter": "\r", "escape": "\x1b",
		"1": "1", "2": "2", "3": "3", "4": "4", "5": "5", "6": "6", "7": "7", "8": "8", "9": "9",
	}
	key, ok := keys[action]
	if !ok {
		return nil, ErrInteractionInvalid
	}
	return []byte(key), nil
}

// WriteInteraction rechecks the full observation inside the same input mutex
// as browser/mobile writes. Cancellation after a write starts is uncertain:
// the caller must consume its request ID and must never retry automatically.
func (s *Session) WriteInteraction(ctx context.Context, fingerprint, action, text string) (int, error) {
	return s.writeInteraction(ctx, fingerprint, action, text, s.ObserveInteraction)
}

func (s *Session) writeInteraction(ctx context.Context, fingerprint, action, text string,
	observe func(context.Context) (InteractionObservation, error)) (int, error) {
	data, err := InteractionBytes(action, text)
	if err != nil {
		return 0, err
	}
	if len(fingerprint) != 64 {
		return 0, ErrInteractionStale
	}
	type result struct {
		n   int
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
		before := s.interactionCursor()
		observation, err := observe(ctx)
		if err != nil {
			done <- result{err: err}
			return
		}
		if observation.Fingerprint != fingerprint || before != s.interactionCursor() {
			done <- result{err: ErrInteractionStale}
			return
		}
		s.mu.RLock()
		writer, closed := s.stdin, s.closed
		raw, _ := s.buffer.Bytes()
		paste := action != "text" || bridgePasteEnabled(raw)
		s.mu.RUnlock()
		if closed || writer == nil {
			done <- result{err: ErrInteractionStale}
			return
		}
		if !paste {
			done <- result{err: ErrInteractionTextUnavailable}
			return
		}
		// Do not leave tmux copy mode here: that would change the observed UI
		// before applying a key. The user must operate exactly what was shown.
		if err := ctx.Err(); err != nil {
			done <- result{err: err}
			return
		}
		n, err := writer.Write(data)
		if err == nil && n != len(data) {
			err = io.ErrShortWrite
		}
		s.recordInputActivity(n)
		done <- result{n, err}
	}()
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case result := <-done:
		return result.n, result.err
	}
}
