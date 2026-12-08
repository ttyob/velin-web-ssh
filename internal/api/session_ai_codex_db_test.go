package api

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestParseCodexSQLiteResult(t *testing.T) {
	home := "/root"
	valid := `{"path":"/root/.codex/sessions/2026/12/08/rollout-2026-12-08-abc.jsonl","source":"logs_pid"}`
	got, err := parseCodexSQLiteResult(valid, home)
	if err != nil || got != "/root/.codex/sessions/2026/12/08/rollout-2026-12-08-abc.jsonl" {
		t.Fatalf("unexpected valid result: got=%q err=%v", got, err)
	}

	if _, err := parseCodexSQLiteResult(`{"pending":true}`, home); !errors.Is(err, errAITranscriptPending) {
		t.Fatalf("expected errAITranscriptPending, got %v", err)
	}

	// Reject paths outside ~/.codex/sessions
	if _, err := parseCodexSQLiteResult(`{"path":"/etc/passwd"}`, home); err == nil {
		t.Fatal("expected error for path outside codex sessions")
	}
}

func TestCodexSQLiteResolverScriptLocally(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	home := t.TempDir()
	codexDir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(filepath.Join(codexDir, "sessions/2026/12/08"), 0o755); err != nil {
		t.Fatal(err)
	}
	rolloutA := filepath.Join(codexDir, "sessions/2026/12/08/rollout-a.jsonl")
	rolloutB := filepath.Join(codexDir, "sessions/2026/12/08/rollout-b.jsonl")

	// Seed state_5.sqlite and logs_2.sqlite via python3 sqlite3 module.
	setup := `
import os, sqlite3, sys
codex_dir, r_a, r_b = sys.argv[1], sys.argv[2], sys.argv[3]
sc = sqlite3.connect(os.path.join(codex_dir, "state_5.sqlite"))
sc.execute("CREATE TABLE threads (id TEXT PRIMARY KEY, rollout_path TEXT, created_at INTEGER, updated_at INTEGER, cwd TEXT, archived INTEGER DEFAULT 0)")
sc.execute("INSERT INTO threads VALUES ('tid-a', ?, 1000, 1010, '/proj', 0)", (r_a,))
sc.execute("INSERT INTO threads VALUES ('tid-b', ?, 2000, 2050, '/proj', 0)", (r_b,))
sc.commit()
sc.close()

lc = sqlite3.connect(os.path.join(codex_dir, "logs_2.sqlite"))
lc.execute("CREATE TABLE logs (id INTEGER PRIMARY KEY AUTOINCREMENT, ts INTEGER, thread_id TEXT, process_uuid TEXT)")
lc.execute("INSERT INTO logs (ts, thread_id, process_uuid) VALUES (1005, 'tid-a', 'pid:4242:uuid-1')")
lc.execute("INSERT INTO logs (ts, thread_id, process_uuid) VALUES (2001, NULL, 'pid:5353:uuid-2')")
lc.commit()
lc.close()
`
	if out, err := exec.Command("python3", "-c", setup, codexDir, rolloutA, rolloutB).CombinedOutput(); err != nil {
		t.Fatalf("seed sqlite failed: %v: %s", err, out)
	}

	runQuery := func(in codexSQLiteQueryInput) string {
		payload, _ := json.Marshal(in)
		cmd := exec.Command("python3", "-c", codexSQLiteResolverScript, string(payload))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("resolver script failed: %v: %s", err, out)
		}
		return string(out)
	}

	// Case 1: PID 4242 directly linked to tid-a via logs_2.sqlite even though tid-b is newer!
	outA := runQuery(codexSQLiteQueryInput{Home: home, CWD: "/proj", PIDs: []string{"4242"}, StartedUnix: 1000})
	gotA, err := parseCodexSQLiteResult(outA, home)
	if err != nil || gotA != rolloutA {
		t.Fatalf("expected rolloutA via PID log match, got=%q err=%v raw=%s", gotA, err, outA)
	}

	// Case 2: PID 5353 has NULL thread_id, matched to tid-b by startup timestamp proximity.
	outB := runQuery(codexSQLiteQueryInput{Home: home, CWD: "/proj", PIDs: []string{"5353"}, StartedUnix: 2000})
	gotB, err := parseCodexSQLiteResult(outB, home)
	if err != nil || gotB != rolloutB {
		t.Fatalf("expected rolloutB via startup timestamp match, got=%q err=%v raw=%s", gotB, err, outB)
	}
}
