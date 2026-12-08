package api

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const agyTestSession = "65630854-2c76-4b22-9aeb-9e10732edc23"

func agyTestLines() []string {
	return []string{
		"{\"step_index\":0,\"source\":\"USER_EXPLICIT\",\"type\":\"USER_INPUT\",\"status\":\"DONE\",\"created_at\":\"2026-12-07T09:46:07Z\",\"content\":\"<USER_REQUEST>\\nreply with the single word: apple\\n</USER_REQUEST>\\n<ADDITIONAL_METADATA>\\nThe current local time is: 2026-12-07T17:46:07+08:00.\\n</ADDITIONAL_METADATA>\"}",
		"{\"step_index\":1,\"source\":\"MODEL\",\"type\":\"PLANNER_RESPONSE\",\"status\":\"DONE\",\"created_at\":\"2026-12-07T09:46:07Z\",\"model\":\"gemini-4-neon-medium\",\"input_tokens\":9162,\"cache_read_tokens\":0,\"output_tokens\":28,\"content\":\"apple\"}",
	}
}

func TestAgyTranscriptParsesRequestAndReply(t *testing.T) {
	messages, err := parseAITranscript(strings.NewReader(strings.Join(agyTestLines(), "\n")), "agy", 100, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 {
		t.Fatalf("messages=%+v", messages)
	}
	if messages[0].Role != "user" || messages[0].Content != "reply with the single word: apple" {
		t.Fatalf("user=%+v", messages[0])
	}
	if messages[1].Role != "assistant" || messages[1].Content != "apple" || messages[1].Model != "gemini-4-neon-medium" {
		t.Fatalf("assistant=%+v", messages[1])
	}
	if messages[1].Tokens != 9190 {
		t.Fatalf("tokens=%d", messages[1].Tokens)
	}
}

func TestAgyTranscriptTurnState(t *testing.T) {
	cases := []struct {
		name   string
		record string
		want   aiTurnState
	}{
		{"user", `{"type":"USER_INPUT","status":"DONE"}`, aiTurnRunning},
		{"tool output", `{"type":"GENERIC","status":"DONE"}`, aiTurnRunning},
		{"tool running", `{"type":"GENERIC","status":"RUNNING"}`, aiTurnRunning},
		{"plan with tools", `{"type":"PLANNER_RESPONSE","status":"DONE","tool_calls":[{"name":"run_command"}]}`, aiTurnRunning},
		{"final reply", `{"type":"PLANNER_RESPONSE","status":"DONE","content":"done"}`, aiTurnIdle},
		{"checkpoint", `{"type":"CHECKPOINT","status":"DONE"}`, aiTurnUnknown},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			var record map[string]any
			if err := json.Unmarshal([]byte(test.record), &record); err != nil {
				t.Fatal(err)
			}
			if got := aiTurnStateForRecord(record, "agy"); got != test.want {
				t.Fatalf("state=%v want=%v", got, test.want)
			}
		})
	}
}

func TestAgyPresenceLockResolvesTranscript(t *testing.T) {
	client, home := transcriptTestClient(t)
	proc := filepath.Join(home, "proc")
	lock := filepath.Join(home, ".gemini/antigravity-cli/presence", agyTestSession+".lock")
	if err := os.MkdirAll(filepath.Dir(lock), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lock, nil, 0600); err != nil {
		t.Fatal(err)
	}
	record := agyTranscriptPath(home, agyTestSession)
	if err := os.MkdirAll(filepath.Dir(record), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(record, []byte(strings.Join(agyTestLines(), "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	writeAgyProcFixture(t, proc, "101", "terminal", "101", "11", "101", lock)

	selected, err := resolveAIProcessTranscript(context.Background(), client, proc, home, "terminal", "", "agy", "/project")
	if err != nil || selected != record {
		t.Fatalf("selected=%q want=%q err=%v", selected, record, err)
	}
	messages, path, state, err := readAICLITranscript(context.Background(), client, "agy", "/project", t.Name(), "", nil, selected)
	if err != nil || path != record || len(messages) != 2 {
		t.Fatalf("path=%q state=%v messages=%+v err=%v", path, state, messages, err)
	}
	if state != aiTurnIdle {
		t.Fatalf("state=%v", state)
	}
}

// A live Antigravity session exists before its first prompt writes the brain
// transcript. That must be an empty, usable conversation.
func TestAgyMissingTranscriptIsPending(t *testing.T) {
	client, home := transcriptTestClient(t)
	proc := filepath.Join(home, "proc")
	lock := filepath.Join(home, ".gemini/antigravity-cli/presence", agyTestSession+".lock")
	if err := os.MkdirAll(filepath.Dir(lock), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lock, nil, 0600); err != nil {
		t.Fatal(err)
	}
	writeAgyProcFixture(t, proc, "101", "terminal", "101", "11", "101", lock)
	selected, err := resolveAIProcessTranscript(context.Background(), client, proc, home, "terminal", "", "agy", "/project")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := readAICLITranscript(context.Background(), client, "agy", "/project", t.Name(), "", nil, selected); !errors.Is(err, errAITranscriptPending) {
		t.Fatalf("err=%v", err)
	}
}

func writeAgyProcFixture(t *testing.T, proc, pid, sessionID, group, tty, foreground, lock string) {
	t.Helper()
	root := filepath.Join(proc, pid)
	if err := os.MkdirAll(filepath.Join(root, "fd"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "fdinfo"), 0700); err != nil {
		t.Fatal(err)
	}
	fields := []string{"S", "1", group, "1", tty, foreground, "0", "0", "0", "0", "0", "0", "0", "0", "0", "0", "0", "0", "0", "12345"}
	for name, value := range map[string]string{
		"stat":    pid + " (agy) " + strings.Join(fields, " "),
		"cmdline": "agy\x00",
		"environ": "VELIN_SESSION_ID=" + sessionID + "\x00",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("/project", filepath.Join(root, "cwd")); err != nil {
		t.Fatal(err)
	}
	if lock == "" {
		return
	}
	if err := os.Symlink(lock, filepath.Join(root, "fd/9")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "fdinfo/9"), []byte("pos:\t0\nflags:\t0102002\n"), 0600); err != nil {
		t.Fatal(err)
	}
}

// A just-started Antigravity TUI has no presence lock yet: the first prompt
// creates the session. The phone must see an empty, usable conversation.
func TestAgyWithoutPresenceLockIsPending(t *testing.T) {
	client, home := transcriptTestClient(t)
	proc := filepath.Join(home, "proc")
	writeAgyProcFixture(t, proc, "101", "terminal", "101", "11", "101", "")
	selected, err := resolveAIProcessTranscript(context.Background(), client, proc, home, "terminal", "", "agy", "/project")
	if !errors.Is(err, errAITranscriptPending) || selected != "" {
		t.Fatalf("selected=%q err=%v", selected, err)
	}
}

func TestAgyManualCompactReleasesTurnState(t *testing.T) {
	client, home := transcriptTestClient(t)
	record := agyTranscriptPath(home, agyTestSession)
	if err := os.MkdirAll(filepath.Dir(record), 0700); err != nil {
		t.Fatal(err)
	}
	appendLine := func(line string) {
		f, err := os.OpenFile(record, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.WriteString(line + "\n"); err != nil {
			f.Close()
			t.Fatal(err)
		}
		f.Close()
	}
	for _, line := range agyTestLines() {
		appendLine(line)
	}
	scope := t.Name()
	// Warm the cache on an idle turn.
	if _, _, state, err := readAICLITranscript(context.Background(), client, "agy", "/project", scope, "", nil, record); err != nil || state != aiTurnIdle {
		t.Fatalf("initial state=%v err=%v", state, err)
	}
	// Step 1: /compact submitted -> running while compacting.
	appendLine(`{"step_index":2,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-12-08T03:45:11Z","content":"<USER_REQUEST>\n/compact\n</USER_REQUEST>\n<ADDITIONAL_METADATA>\nnow\n</ADDITIONAL_METADATA>"}`)
	if _, _, state, err := readAICLITranscript(context.Background(), client, "agy", "/project", scope, "", nil, record); err != nil || state != aiTurnRunning {
		t.Fatalf("during compact state=%v err=%v", state, err)
	}
	// Step 2: CHECKPOINT DONE lands in an incremental delta -> must return to idle.
	appendLine(`{"step_index":3,"source":"SYSTEM","type":"CHECKPOINT","status":"DONE","created_at":"2026-12-08T03:45:12Z","content":"# Resuming from a compaction"}`)
	if _, _, state, err := readAICLITranscript(context.Background(), client, "agy", "/project", scope, "", nil, record); err != nil || state != aiTurnIdle {
		t.Fatalf("after compact delta state=%v err=%v", state, err)
	}
	// Cold tail read and backward scan (used by controls) must also see idle.
	if _, _, state, err := readAICLITranscript(context.Background(), client, "agy", "/project", scope+"-cold", "", nil, record); err != nil || state != aiTurnIdle {
		t.Fatalf("after compact cold state=%v err=%v", state, err)
	}
	info, err := os.Stat(record)
	if err != nil {
		t.Fatal(err)
	}
	if state := newestAITurnState(client, record, "agy", info.Size(), 1<<20); state != aiTurnIdle {
		t.Fatalf("newestAITurnState after compact=%v want idle", state)
	}
	// Auto-compaction mid-turn (after GENERIC tool output) must stay running.
	appendLine(`{"step_index":4,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<USER_REQUEST>\nfix bug\n</USER_REQUEST>"}`)
	appendLine(`{"step_index":5,"source":"MODEL","type":"GENERIC","status":"DONE","content":"tool output"}`)
	appendLine(`{"step_index":6,"source":"SYSTEM","type":"CHECKPOINT","status":"DONE","content":"# Resuming from a compaction"}`)
	if _, _, state, err := readAICLITranscript(context.Background(), client, "agy", "/project", scope, "", nil, record); err != nil || state != aiTurnRunning {
		t.Fatalf("mid-turn auto-compact delta state=%v err=%v", state, err)
	}
	info, err = os.Stat(record)
	if err != nil {
		t.Fatal(err)
	}
	if state := newestAITurnState(client, record, "agy", info.Size(), 1<<20); state != aiTurnRunning {
		t.Fatalf("newestAITurnState mid-turn auto-compact=%v want running", state)
	}
}

func TestClaudeCompactSummaryDoesNotMarkRunning(t *testing.T) {
	record := map[string]any{
		"type":             "user",
		"isCompactSummary": true,
		"message":          map[string]any{"content": "This session is being continued from a previous conversation."},
	}
	if got := aiTurnStateForRecord(record, "claude"); got != aiTurnUnknown {
		t.Fatalf("claude compact summary state=%v want unknown", got)
	}
}
