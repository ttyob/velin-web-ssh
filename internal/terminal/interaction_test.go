package terminal

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestInteractionBytesManualKeysAndText(t *testing.T) {
	for _, key := range []struct{ action, want string }{
		{"up", "\x1b[A"}, {"down", "\x1b[B"}, {"left", "\x1b[D"}, {"right", "\x1b[C"},
		{"enter", "\r"}, {"escape", "\x1b"}, {"tab", "\t"}, {"space", " "}, {"3", "3"},
	} {
		got, err := InteractionBytes(key.action, "")
		if err != nil || string(got) != key.want {
			t.Fatalf("%s: %q %v", key.action, got, err)
		}
	}
	got, err := InteractionBytes("text", "Other 中文 answer")
	if err != nil || string(got) != "\x1b[200~Other 中文 answer\x1b[201~" {
		t.Fatalf("text paste must not contain automatic Enter: %q %v", got, err)
	}
	for _, input := range []struct{ action, text string }{
		{"yes", ""}, {"option", ""}, {"enter", "yes"}, {"text", ""}, {"text", "  "},
		{"text", "line\nnext"}, {"text", "\r"}, {"text", "\t"}, {"text", "\x00"},
		{"text", "\x1b[201~yes\r"}, {"text", "\x7f"}, {"text", "\u0085"},
		{"text", strings.Repeat("a", 4001)}, {"text", string([]byte{0xff})},
	} {
		if data, err := InteractionBytes(input.action, input.text); !errors.Is(err, ErrInteractionInvalid) || data != nil {
			t.Fatalf("invalid input accepted: %q %q", input.action, input.text)
		}
	}
}

func interactionFixture() (*Session, *bridgeWriter, func(context.Context) (InteractionObservation, error)) {
	writer := &bridgeWriter{}
	s := &Session{buffer: newRingBuffer(4096), stdin: writer, streamID: "stream", controller: "browser", gridRows: 30, gridCols: 120}
	s.broadcastOutput([]byte("\x1b[?2004h"))
	observe := func(context.Context) (InteractionObservation, error) {
		cursor := s.interactionCursor()
		raw, _ := s.buffer.Bytes()
		screen := BridgeSnapshot{StreamID: cursor.StreamID, Offset: cursor.Offset, Raw: raw, Rows: cursor.Rows, Cols: cursor.Cols}
		return InteractionObservation{Screen: screen, Foreground: []string{"claude"},
			Fingerprint: interactionFingerprint(screen, []string{"claude"}, cursor)}, nil
	}
	return s, writer, observe
}

func TestInteractionAllowsIdenticalRepaintButRejectsSelectionChange(t *testing.T) {
	s, writer, observe := interactionFixture()
	s.broadcastOutput([]byte("\x1b[H\x1b[2J\x1b[7mAllow\x1b[0m\r\nDeny"))
	initial, _ := observe(context.Background())
	s.broadcastOutput([]byte("\x1b[H\x1b[2J\x1b[7mAllow\x1b[0m\r\nDeny"))
	if _, err := s.writeInteraction(context.Background(), initial.Fingerprint, "enter", "", observe); err != nil {
		t.Fatalf("identical repaint rejected: %v", err)
	}
	if writer.String() != "\r" {
		t.Fatalf("unexpected keys: %q", writer.String())
	}
	current, _ := observe(context.Background())
	s.broadcastOutput([]byte("\x1b[H\x1b[2JAllow\r\n\x1b[7mDeny\x1b[0m"))
	if _, err := s.writeInteraction(context.Background(), current.Fingerprint, "enter", "", observe); !errors.Is(err, ErrInteractionStale) {
		t.Fatalf("changed highlight accepted: %v", err)
	}
}

func TestInteractionFingerprintRejectsOutputInputAndReconnection(t *testing.T) {
	for _, change := range []string{"output", "input", "stream", "geometry", "closed", "foreground", "screen", "history"} {
		t.Run(change, func(t *testing.T) {
			s, writer, observe := interactionFixture()
			initial, _ := observe(context.Background())
			switch change {
			case "output":
				s.broadcastOutput([]byte("new question"))
			case "input":
				s.recordInputActivity(1)
			case "stream":
				s.streamID = "other"
			case "geometry":
				s.gridCols = 50
			case "closed":
				s.closed = true
			case "history":
				s.tmuxHistoryMode = true
			case "foreground", "screen":
				previous := observe
				observe = func(ctx context.Context) (InteractionObservation, error) {
					current, err := previous(ctx)
					if change == "screen" {
						capture := "different choice"
						current.Screen.Capture = &capture
					} else {
						current.Foreground = []string{"bash"}
					}
					current.Fingerprint = interactionFingerprint(current.Screen, current.Foreground, s.interactionCursor())
					return current, err
				}
			}
			for _, action := range []string{"enter", "text"} {
				text := ""
				if action == "text" {
					text = "manual answer"
				}
				if n, err := s.writeInteraction(context.Background(), initial.Fingerprint, action, text, observe); n != 0 || !errors.Is(err, ErrInteractionStale) {
					t.Fatalf("stale %s/%s accepted: %d %v", change, action, n, err)
				}
			}
			if writer.Len() != 0 {
				t.Fatal("stale observation wrote input")
			}
		})
	}
}

func TestInteractionTextRequiresPasteModeAndDoesNotSubmit(t *testing.T) {
	s, writer, observe := interactionFixture()
	initial, _ := observe(context.Background())
	n, err := s.writeInteraction(context.Background(), initial.Fingerprint, "text", "manual answer", observe)
	if err != nil || n == 0 || writer.String() != "\x1b[200~manual answer\x1b[201~" || s.controller != "browser" {
		t.Fatalf("paste: n=%d err=%v written=%q controller=%q", n, err, writer.String(), s.controller)
	}
	// An already used screen becomes stale after input even without output.
	if _, err := s.writeInteraction(context.Background(), initial.Fingerprint, "enter", "", observe); !errors.Is(err, ErrInteractionStale) {
		t.Fatalf("reused observation accepted: %v", err)
	}
	s.broadcastOutput([]byte("\x1b[?2004l"))
	current, _ := observe(context.Background())
	before := writer.Len()
	if _, err := s.writeInteraction(context.Background(), current.Fingerprint, "text", "other", observe); !errors.Is(err, ErrInteractionTextUnavailable) || writer.Len() != before {
		t.Fatalf("unsafe text paste: %v", err)
	}
}

func TestInteractionRechecksAfterAcquiringInputLock(t *testing.T) {
	s, writer, observe := interactionFixture()
	initial, _ := observe(context.Background())
	s.inputMu.Lock()
	done := make(chan error, 1)
	go func() {
		_, err := s.writeInteraction(context.Background(), initial.Fingerprint, "enter", "", observe)
		done <- err
	}()
	s.recordInputActivity(1)
	s.inputMu.Unlock()
	if err := <-done; !errors.Is(err, ErrInteractionStale) || writer.Len() != 0 {
		t.Fatal("input race not guarded", err)
	}
}

func TestInteractionOnlyOneConcurrentReplyCanWrite(t *testing.T) {
	s, writer, observe := interactionFixture()
	initial, _ := observe(context.Background())
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = s.writeInteraction(context.Background(), initial.Fingerprint, "enter", "", observe)
		}()
	}
	wg.Wait()
	if writer.String() != "\r" {
		t.Fatalf("duplicate keys: %q", writer.String())
	}
}

func TestInteractionCancellationDoesNotRetryOrCloseTerminal(t *testing.T) {
	s, _, observe := interactionFixture()
	writer := &blockingBridgeWriter{started: make(chan struct{}), release: make(chan struct{})}
	s.stdin = writer
	initial, _ := observe(context.Background())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := s.writeInteraction(ctx, initial.Fingerprint, "enter", "", observe); done <- err }()
	<-writer.started
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("cancellation did not return")
	}
	close(writer.release)
	s.inputMu.Lock()
	s.inputMu.Unlock()
	if s.closed || s.controller != "browser" {
		t.Fatal("cancelled interaction altered terminal ownership")
	}
}

func TestQueuedAIPromptUsesObservedInputGuardAndNeverAddsShellControls(t *testing.T) {
	s, writer, observe := interactionFixture()
	initial, _ := observe(context.Background())
	payload := []byte("\x1b[200~first\nsecond\x1b[201~\r")
	if n, err := s.writeObserved(context.Background(), initial.Fingerprint, true, payload, observe); err != nil || n != len(payload) {
		t.Fatal(n, err)
	}
	if writer.String() != string(payload) {
		t.Fatal("prompt bytes changed")
	}
	if _, err := s.writeObserved(context.Background(), initial.Fingerprint, true, payload, observe); !errors.Is(err, ErrInteractionStale) {
		t.Fatal("intervening input not detected", err)
	}
	for _, text := range []string{"\x1b[201~exit\r", "bad\x00", ""} {
		if _, err := s.WriteAIPromptObserved(context.Background(), initial.Fingerprint, text); !errors.Is(err, ErrInteractionInvalid) {
			t.Fatal("terminal controls accepted", err)
		}
	}
}
