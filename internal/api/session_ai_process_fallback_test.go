package api

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A directory match cannot identify a process, even when only one record exists.
func TestAITranscriptDoesNotGuessRecordWithoutDescriptor(t *testing.T) {
	client, home := transcriptTestClient(t)
	proc := filepath.Join(home, "proc")
	writeTranscriptFixture(t, home, "codex", "other-session", time.Now())
	writeProcFixture(t, proc, "101", "terminal", "101", "11", "101", "")
	if selected, err := resolveAIProcessTranscript(context.Background(), client, proc, home, "terminal", "", "codex", "/project"); err == nil || selected != "" {
		t.Fatalf("unowned record accepted: %q %v", selected, err)
	}
}

// The fallback is only safe for a single foreground process: two CLIs in one
// pane mean the record cannot be attributed from the directory alone.
func TestAITranscriptFallbackRequiresSingleForegroundProcess(t *testing.T) {
	client, home := transcriptTestClient(t)
	proc := filepath.Join(home, "proc")
	writeTranscriptFixture(t, home, "codex", "first", time.Now())
	writeProcFixture(t, proc, "101", "terminal", "101", "11", "101", "")
	writeProcFixture(t, proc, "102", "terminal", "102", "11", "102", "")
	if selected, err := resolveAIProcessTranscript(context.Background(), client, proc, home, "terminal", "", "codex", "/project"); err == nil || selected != "" {
		t.Fatalf("two processes accepted: %q %v", selected, err)
	}
}

// Several sessions in one directory are only attributable while one of them is
// still being appended; otherwise the reader must ask for an explicit resume.
func TestAITranscriptFallbackRejectsStaleDuplicateSessions(t *testing.T) {
	client, home := transcriptTestClient(t)
	proc := filepath.Join(home, "proc")
	writeTranscriptFixture(t, home, "codex", "older", time.Now().Add(-time.Hour))
	writeTranscriptFixture(t, home, "codex", "newer", time.Now().Add(-30*time.Minute))
	writeProcFixture(t, proc, "101", "terminal", "101", "11", "101", "")
	if selected, err := resolveAIProcessTranscript(context.Background(), client, proc, home, "terminal", "", "codex", "/project"); err == nil || selected != "" {
		t.Fatalf("stale duplicate accepted: %q %v", selected, err)
	}
}

// Another terminal's fresh record does not belong to this idle terminal.
func TestAITranscriptRejectsLiveDuplicateWithoutOwnership(t *testing.T) {
	client, home := transcriptTestClient(t)
	proc := filepath.Join(home, "proc")
	writeTranscriptFixture(t, home, "codex", "older", time.Now().Add(-2*time.Hour))
	writeTranscriptFixture(t, home, "codex", "live", time.Now())
	writeProcFixture(t, proc, "101", "terminal", "101", "11", "101", "")
	if selected, err := resolveAIProcessTranscript(context.Background(), client, proc, home, "terminal", "", "codex", "/project"); err == nil || selected != "" {
		t.Fatalf("unowned live record accepted: %q %v", selected, err)
	}
}

// tmux reports the pane path, but a restored pane can lag behind the CLI that
// actually owns the resume record. The foreground process cwd is authoritative.
func TestForegroundCLIDirectoryUsesProcessCwd(t *testing.T) {
	client, home := transcriptTestClient(t)
	proc := filepath.Join(home, "proc")
	writeProcFixture(t, proc, "101", "terminal", "101", "11", "101", "")
	if err := os.Remove(filepath.Join(proc, "101/cwd")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "real-project"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(home, "real-project"), filepath.Join(proc, "101/cwd")); err != nil {
		t.Fatal(err)
	}
	directory, err := foregroundCLIDirectory(context.Background(), client, proc, "101", "codex")
	if err != nil || directory != filepath.Join(home, "real-project") {
		t.Fatalf("directory=%q err=%v", directory, err)
	}
}

// Without an exact identity, an unwritten Codex process is unbound rather than
// reading another session or claiming a verified empty conversation.
func TestAITranscriptUnwrittenCodexRequiresBinding(t *testing.T) {
	client, home := transcriptTestClient(t)
	proc := filepath.Join(home, "proc")
	writeProcFixture(t, proc, "101", "terminal", "101", "11", "101", "")
	selected, err := resolveAIProcessTranscript(context.Background(), client, proc, home, "terminal", "", "codex", "/project")
	if err == nil || errors.Is(err, errAITranscriptPending) || selected != "" {
		t.Fatalf("unverified conversation: %q %v", selected, err)
	}
}
