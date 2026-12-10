package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestWorkspaceSSHStreamsBeforeExit(t *testing.T) {
	manager, _ := gitSSHFixture(t)
	conn, _ := manager.connection("user", "host")
	start := time.Now()
	first := time.Duration(0)
	count := 0
	diagnostic, err := StreamWorkspaceSSH(context.Background(), conn.client, "printf 'first\\n'; sleep 0.3; printf 'second\\n'; printf 'warning' >&2", func(line []byte) error {
		count++
		if count == 1 {
			first = time.Since(start)
		}
		return nil
	})
	if err != nil || count != 2 || diagnostic != "warning" || first > 200*time.Millisecond {
		t.Fatalf("stream first=%v count=%d diagnostic=%q err=%v", first, count, diagnostic, err)
	}
}
func TestWorkspaceSSHCancelAndConsumeError(t *testing.T) {
	manager, _ := gitSSHFixture(t)
	conn, _ := manager.connection("user", "host")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	start := time.Now()
	_, err := StreamWorkspaceSSH(ctx, conn.client, "printf 'first\\n'; sleep 1", func([]byte) error { cancel(); return nil })
	if !errors.Is(err, context.Canceled) || time.Since(start) > 500*time.Millisecond {
		t.Fatalf("cancel: %v", err)
	}
	expected := errors.New("stop")
	_, err = StreamWorkspaceSSH(context.Background(), conn.client, "printf 'first\\n'; sleep 1", func([]byte) error { return expected })
	if !errors.Is(err, expected) {
		t.Fatalf("consumer error: %v", err)
	}
	_, err = StreamWorkspaceSSH(context.Background(), conn.client, "exit 1", func([]byte) error { return nil })
	if err != nil {
		t.Fatal("no matches is successful", err)
	}
	message, err := StreamWorkspaceSSH(context.Background(), conn.client, "printf 'invalid regex' >&2; exit 2", func([]byte) error { return nil })
	// Fixture maps all nonzero statuses to 1; diagnostics must still remain separate.
	if !strings.Contains(message, "invalid regex") {
		t.Fatalf("lost diagnostic: %q %v", message, err)
	}
}
