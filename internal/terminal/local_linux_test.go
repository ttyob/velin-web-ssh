package terminal

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ttyob/velin-web-ssh/internal/store"
)

func TestLocalTerminalLifecycle(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "local.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.CreateUser("owner", "owner", "unused", "admin"); err != nil {
		t.Fatal(err)
	}
	m := NewManager(db, nil, "local-test")
	defer m.CloseAll()
	meta, err := m.CreateLocal(context.Background(), "owner", "")
	if err != nil {
		t.Fatal(err)
	}
	if meta.HostID != LocalHostID || meta.SessionMode != "normal" {
		t.Fatalf("invalid local metadata: %+v", meta)
	}
	if _, err = m.Get("other", meta.ID); err == nil {
		t.Fatal("another account obtained local terminal")
	}
	s, err := m.Get("owner", meta.ID)
	if err != nil {
		t.Fatal(err)
	}
	s.Subscribe("reader", "", 0)
	if err = s.Resize("reader", 31, 97); err != nil {
		t.Fatal(err)
	}
	if err = s.Write("reader", []byte("printf '\\nLOCAL_%s\\n' PTY; stty size\r")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.mu.RLock()
		out, _ := s.buffer.Bytes()
		s.mu.RUnlock()
		if strings.Contains(string(out), "LOCAL_PTY") && strings.Contains(string(out), "31 97") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("missing PTY result: %q", out)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err = m.Restore(context.Background(), "owner", meta.ID, "", "", ""); err != nil {
		t.Fatal(err)
	}
	result, err := m.Terminate(context.Background(), "owner", meta.ID, "", "")
	if err != nil || !result.RemoteTerminated {
		t.Fatalf("terminate: %+v %v", result, err)
	}
	if _, err = m.Get("owner", meta.ID); err == nil {
		t.Fatal("closed process still attached")
	}
	persisted, err := db.Terminal("owner", meta.ID)
	if err != nil || persisted.Status != "ended" {
		t.Fatalf("persisted: %+v %v", persisted, err)
	}
	if _, err = m.Restore(context.Background(), "owner", meta.ID, "", "", ""); err == nil {
		t.Fatal("ended local shell was silently restarted")
	}
}
