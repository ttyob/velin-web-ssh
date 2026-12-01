package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseCodexTranscriptKeepsUserProseAndFinalReply(t *testing.T) {
	lines := []string{
		`{"type":"response_item","payload":{"type":"message","role":"user","id":"user-1","content":[{"type":"input_text","text":"请检查编辑器"}]}}`,
		`{"type":"response_item","payload":{"type":"message","role":"developer","content":[{"type":"input_text","text":"internal"}]}}`,
		`{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>hidden</environment_context>"}]}}`,
		`{"type":"event_msg","payload":{"type":"task_complete","turn_id":"turn-1","last_agent_message":"## 完成\n- 已修复"}}`,
	}
	messages, err := parseAITranscript(strings.NewReader(strings.Join(lines, "\n")), "codex", 100, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 {
		t.Fatalf("got %d messages: %#v", len(messages), messages)
	}
	if messages[0].ID != "codex:user:user-1" || messages[0].Role != "user" || messages[0].Content != "请检查编辑器" {
		t.Fatalf("unexpected user message: %#v", messages[0])
	}
	if messages[1].ID != "codex:turn-1" || messages[1].Role != "assistant" || !strings.Contains(messages[1].Content, "## 完成") {
		t.Fatalf("unexpected assistant message: %#v", messages[1])
	}
}

func TestParseClaudeTranscriptFiltersToolsAndThinking(t *testing.T) {
	line := `{"type":"assistant","uuid":"assistant-1","message":{"role":"assistant","content":[{"type":"thinking","thinking":"secret"},{"type":"tool_use","name":"read"},{"type":"text","text":"Markdown reply"}]}}`
	messages, err := parseAITranscript(strings.NewReader(line), "claude", 100, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 || messages[0].Content != "Markdown reply" || messages[0].ID != "claude:assistant-1" {
		t.Fatalf("unexpected messages: %#v", messages)
	}
}

func TestResumeSessionIDUsesExplicitCLIArgument(t *testing.T) {
	if got := resumeSessionID([]string{"codex --resume abc-123"}); got != "abc-123" {
		t.Fatalf("resume id=%q", got)
	}
}

func TestTranscriptSignatureChangesWithMarkdown(t *testing.T) {
	first, _ := json.Marshal(aiTranscriptMessage{ID: "1", Role: "assistant", Content: "a"})
	second, _ := json.Marshal(aiTranscriptMessage{ID: "1", Role: "assistant", Content: "b"})
	if string(first) == string(second) || transcriptSignature([]aiTranscriptMessage{{ID: "1", Content: "a"}}) == transcriptSignature([]aiTranscriptMessage{{ID: "1", Content: "b"}}) {
		t.Fatal("signature did not change")
	}
}

func TestDetectAICLIRequiresKnownProcessMarker(t *testing.T) {
	tests := []struct {
		lines []string
		id    string
	}{
		{lines: []string{"bash"}, id: ""},
		{lines: []string{"codex"}, id: "codex"},
		{lines: []string{"node /usr/local/lib/claude-code/cli.js"}, id: "claude"},
		{lines: []string{"/usr/bin/opencode --model test"}, id: "opencode"},
		{lines: []string{"npm exec semantic-ui"}, id: ""},
		{lines: []string{"node /srv/codex/report.js"}, id: ""},
	}
	for _, test := range tests {
		id, _ := detectAICLI(test.lines)
		if id != test.id {
			t.Fatalf("lines=%q id=%q want=%q", test.lines, id, test.id)
		}
	}
}

func TestAIConversationCapabilityRejectsOrdinaryShell(t *testing.T) {
	// User-facing names are never passed here. Even if the user calls a session
	// "Codex 开发", a foreground bash remains unavailable.
	if id, _ := detectAICLI([]string{"bash"}); id != "" {
		t.Fatal("ordinary shell was treated as an AI CLI")
	}
}

func TestAIConversationInputRejectsEmptyMessage(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/api/sessions/missing/ai-conversation/input", strings.NewReader(`{"text":""}`))
	recorder := httptest.NewRecorder()
	(&API{}).sessionAIConversationInput(recorder, request)
	if recorder.Code != http.StatusBadRequest || !strings.Contains(recorder.Body.String(), "invalid_ai_input") {
		t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}
