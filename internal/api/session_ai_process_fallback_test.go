package api

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Codex 0.174 appends a resume record with short-lived descriptors, so a
// running turn may own no open .jsonl at all. A pane with exactly one
// foreground CLI in one directory must still resolve its record.
func TestAITranscriptFallsBackToNewestRecordWithoutDescriptor(t *testing.T) {
	client, home := transcriptTestClient(t)
	proc := filepath.Join(home, "proc")
	record := writeTranscriptFixture(t, home, "codex", "no-fd", time.Now())
	writeProcFixture(t, proc, "101", "terminal", "101", "11", "101", "")
	selected, err := resolveAIProcessTranscript(context.Background(), client, proc, home, "terminal", "", "codex", "/project")
	if err != nil || selected != record {
		t.Fatalf("selected=%q err=%v", selected, err)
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

// A record that is still being appended is the one the running CLI owns.
func TestAITranscriptFallbackRequiresChoiceForLiveDuplicates(t *testing.T) {
	client, home := transcriptTestClient(t)
	proc := filepath.Join(home, "proc")
	writeTranscriptFixture(t, home, "codex", "older", time.Now().Add(-2*time.Hour))
	writeTranscriptFixture(t, home, "codex", "live", time.Now())
	writeProcFixture(t, proc, "101", "terminal", "101", "11", "101", "")
	selected, err := resolveAIProcessTranscript(context.Background(), client, proc, home, "terminal", "", "codex", "/project")
	if !errors.Is(err, errAIRecordChoiceRequired) || selected != "" {
		t.Fatalf("live duplicates must require a choice: selected=%q err=%v", selected, err)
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

// A freshly started CLI owns no record yet. That is a usable, empty
// conversation: the first prompt creates the record, so the phone must not see
// a "cannot identify" error and block the composer.
func TestAITranscriptFallbackReportsPendingWithoutRecords(t *testing.T) {
	client, home := transcriptTestClient(t)
	proc := filepath.Join(home, "proc")
	writeProcFixture(t, proc, "101", "terminal", "101", "11", "101", "")
	selected, err := resolveAIProcessTranscript(context.Background(), client, proc, home, "terminal", "", "codex", "/project")
	if !errors.Is(err, errAITranscriptPending) || selected != "" {
		t.Fatalf("selected=%q err=%v", selected, err)
	}
}

// Records that belong to other directories cannot be this pane's session, so a
// directory without its own record is pending instead of ambiguous.
func TestAITranscriptFallbackReportsPendingForUnwrittenDirectory(t *testing.T) {
	client, home := transcriptTestClient(t)
	writeTranscriptFixture(t, home, "codex", "elsewhere", time.Now())
	selected, err := newestDirectoryTranscript(context.Background(), client, home, "codex", "/other", time.Time{})
	if !errors.Is(err, errAITranscriptPending) || selected != "" {
		t.Fatalf("selected=%q err=%v", selected, err)
	}
}

// Codex runs as a node shim plus the native binary in one foreground group.
// That is one CLI, so a pane without a record is still a pending first turn.
func TestAITranscriptFallbackCountsProcessGroupsNotProcesses(t *testing.T) {
	client, home := transcriptTestClient(t)
	proc := filepath.Join(home, "proc")
	writeProcFixture(t, proc, "101", "terminal", "101", "11", "101", "")
	writeProcFixture(t, proc, "102", "terminal", "101", "11", "101", "")
	selected, err := resolveAIProcessTranscript(context.Background(), client, proc, home, "terminal", "", "codex", "/project")
	if !errors.Is(err, errAITranscriptPending) || selected != "" {
		t.Fatalf("selected=%q err=%v", selected, err)
	}
}

// Two idle sessions share a directory. Only the record created after this CLI
// process started can belong to it, so the start time resolves the ambiguity.
func TestNewestDirectoryTranscriptRejectsTimestampInference(t *testing.T) {
	client, home := transcriptTestClient(t)
	older := writeTranscriptFixture(t, home, "codex", "older", time.Now().Add(-2*time.Hour))
	writeTranscriptFixture(t, home, "codex", "live", time.Now().Add(-20*time.Minute))
	started := time.Now().Add(-30 * time.Minute)
	selected, err := newestDirectoryTranscript(context.Background(), client, home, "codex", "/project", started)
	if !errors.Is(err, errAIRecordChoiceRequired) || selected != "" {
		t.Fatalf("process start cannot distinguish same-directory threads: selected=%q err=%v", selected, err)
	}
	if _, err := newestDirectoryTranscript(context.Background(), client, home, "codex", "/project", time.Time{}); err == nil {
		t.Fatalf("ambiguous idle records accepted without a start time; older=%q", older)
	}
}
