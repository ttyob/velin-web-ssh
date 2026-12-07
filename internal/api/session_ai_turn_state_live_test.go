package api

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const codexUserLine = "{\"type\":\"response_item\",\"payload\":{\"type\":\"message\",\"role\":\"user\",\"content\":[{\"type\":\"input_text\",\"text\":\"hello\"}]}}"

func writeRawCodexTranscript(t *testing.T, home, id string, lines []string) string {
	t.Helper()
	name := filepath.Join(home, ".codex/sessions/2026/12/07", "rollout-2026-12-07-"+id+".jsonl")
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(strings.Join(lines, "\n")+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	return name
}

func appendRawTranscript(t *testing.T, name string, lines []string) {
	t.Helper()
	file, err := os.OpenFile(name, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString(strings.Join(lines, "\n") + "\n"); err != nil {
		t.Fatal(err)
	}
}

// itemRecord builds one non-boundary Codex record of roughly size bytes, the
// way a running turn prints long command output.
func itemRecord(size int) string {
	return "{\"type\":\"event_msg\",\"payload\":{\"type\":\"item_completed\",\"turn_id\":\"t1\",\"item\":{\"type\":\"command_execution\",\"output\":\"" +
		strings.Repeat("x", size) + "\"}}}"
}

// A running turn that printed more than the message window must still report
// running: the state walk goes back past the window to task_started.
func TestAITranscriptTurnStateBeyondMessageWindow(t *testing.T) {
	client, home := transcriptTestClient(t)
	lines := []string{
		"{\"type\":\"session_meta\",\"payload\":{\"id\":\"window\",\"cwd\":\"/project\"}}",
		codexUserLine,
		"{\"type\":\"event_msg\",\"payload\":{\"type\":\"task_started\",\"turn_id\":\"t1\"}}",
	}
	for index := 0; index < 2200; index++ {
		lines = append(lines, itemRecord(600))
	}
	name := writeRawCodexTranscript(t, home, "window", lines)
	info, err := os.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() < aiTranscriptTailBytes {
		t.Fatalf("fixture %d bytes does not exceed the message window", info.Size())
	}
	_, _, state, err := readAICLITranscript(context.Background(), client, "codex", "/project", t.Name(), "", nil, name)
	if err != nil {
		t.Fatal(err)
	}
	if state != aiTurnRunning {
		t.Fatalf("state=%v want running", state)
	}
}

// Growth beyond the delta limit falls back to a tail read; that read must not
// erase a running state when the appended bytes carry no boundary record, and
// it must still notice the completion record that arrives afterwards.
func TestAITranscriptTailGrowthKeepsRunning(t *testing.T) {
	client, home := transcriptTestClient(t)
	name := writeRawCodexTranscript(t, home, "growth", []string{
		"{\"type\":\"session_meta\",\"payload\":{\"id\":\"growth\",\"cwd\":\"/project\"}}",
		codexUserLine,
		"{\"type\":\"event_msg\",\"payload\":{\"type\":\"task_started\",\"turn_id\":\"t1\"}}",
		"{\"type\":\"event_msg\",\"payload\":{\"type\":\"item_completed\",\"turn_id\":\"t1\",\"item\":{\"type\":\"agent_message\",\"text\":\"working\"}}}",
	})
	if _, _, state, err := readAICLITranscript(context.Background(), client, "codex", "/project", t.Name(), "", nil, name); err != nil || state != aiTurnRunning {
		t.Fatalf("first read state=%v err=%v", state, err)
	}
	big := make([]string, 0, 500)
	for index := 0; index < 500; index++ {
		big = append(big, itemRecord(800))
	}
	appendRawTranscript(t, name, big)
	if _, _, state, err := readAICLITranscript(context.Background(), client, "codex", "/project", t.Name(), "", nil, name); err != nil || state != aiTurnRunning {
		t.Fatalf("second read state=%v err=%v", state, err)
	}
	appendRawTranscript(t, name, []string{"{\"type\":\"event_msg\",\"payload\":{\"type\":\"task_complete\",\"turn_id\":\"t1\"}}"})
	if _, _, state, err := readAICLITranscript(context.Background(), client, "codex", "/project", t.Name(), "", nil, name); err != nil || state != aiTurnIdle {
		t.Fatalf("completed read state=%v err=%v", state, err)
	}
}
