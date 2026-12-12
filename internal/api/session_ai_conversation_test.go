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

func TestAITranscriptFiltersMachineEnvelopesAndKeepsUserQuotations(t *testing.T) {
	for _, test := range []struct {
		name, text string
		visible    bool
	}{
		{"task notification", "<task-notification>Worker result: implementation finished</task-notification>", false},
		{"subagent notification", "<subagent_notification>Assistant-generated result</subagent_notification>", false},
		{"system reminder", "<system-reminder>Assistant-generated summary</system-reminder>", false},
		{"environment", "<environment_context>known wrapper</environment_context>", false},
		{"developer context", "<developer_instructions>machine context</developer_instructions>", false},
		{"codex goal context", "<codex_internal_context source=\"goal\">\nContinue working toward the active thread goal.\nUse the current goal_objective context as the task to pursue.\n</codex_internal_context>", false},
		{"codex other internal context", "<codex_internal_context source=\"runtime\">internal state</codex_internal_context>", false},
		{"codex context with other envelopes", "<environment_context>environment</environment_context>\n<codex_internal_context source=\"goal\">Continue working</codex_internal_context>\n<system-reminder>context</system-reminder>", false},
		{"attributes", "<task-notification task-id=\"worker-1\">done</task-notification>", false},
		{"multiple envelopes", " \n<system-reminder>context</system-reminder>\n<subagent_notification>done</subagent_notification> ", false},
		{"local command", "<command-name>/model</command-name>\n<command-args>test</command-args>\n<local-command-stdout>done</local-command-stdout>", false},
		{"ordinary prompt", "继续", true},
		{"ordinary English prompt", "Continue working on the login page", true},
		{"quoted codex context", "请解释 <codex_internal_context source=\"goal\">Continue working</codex_internal_context>", true},
		{"fenced codex context", "```xml\n<codex_internal_context source=\"goal\">example</codex_internal_context>\n```", true},
		{"codex context then question", "<codex_internal_context source=\"goal\">example</codex_internal_context>\n这段英文是什么意思？", true},
		{"similar codex context tag", "<codex_internal_context_example>user example</codex_internal_context_example>", true},
		{"unclosed codex context example", "<codex_internal_context source=\"goal\">请补齐这个 XML 示例", true},
		{"inline quotation", "请解释 <task-notification>done</task-notification>", true},
		{"fenced quotation", "```xml\n<system-reminder>context</system-reminder>\n```", true},
		{"blockquote", "> <subagent_notification>done</subagent_notification>", true},
		{"wrapper then question", "<system-reminder>context</system-reminder>\n这段标签是什么意思？", true},
		{"environment then question", "<environment_context>example</environment_context>\n请解释这段上下文。", true},
		{"similar tag", "<system-reminder-example>user example</system-reminder-example>", true},
		{"unclosed example", "<system-reminder>请补齐这个 XML 示例", true},
	} {
		for _, cli := range []string{"codex", "claude"} {
			t.Run(cli+"/"+test.name, func(t *testing.T) {
				record := codexUserTranscriptRecord("t", "user", "", test.text)
				if cli == "claude" {
					record = map[string]any{"type": "user", "uuid": "user", "message": map[string]any{"content": test.text}}
				}
				messages := parseAITranscriptLine([]byte(transcriptRecordJSON(t, record)), cli)
				if !test.visible {
					if len(messages) != 0 {
						t.Fatalf("machine context exported as user: %+v", messages)
					}
				} else if len(messages) != 1 || messages[0].Role != "user" || messages[0].Content != test.text {
					t.Fatalf("user quotation was changed or lost: %+v", messages)
				}
				if cli == "codex" {
					record = map[string]any{"type": "event_msg", "payload": map[string]any{"type": "user_message", "message": test.text}}
				}
				wantState := aiTurnUnknown
				if test.visible {
					wantState = aiTurnRunning
				}
				if state := aiTurnStateForRecord(record, cli); state != wantState {
					t.Fatalf("state=%s want=%s", state, wantState)
				}
			})
		}
	}
	// Assistant prose that explains an envelope is still an assistant reply.
	for _, cli := range []string{"codex", "claude", "agy"} {
		t.Run(cli+"/assistant envelope", func(t *testing.T) {
			text := "<system-reminder>example</system-reminder>"
			record := map[string]any{"type": "event_msg", "payload": map[string]any{"type": "task_complete", "turn_id": "turn", "last_agent_message": text}}
			if cli == "claude" {
				record = map[string]any{"type": "assistant", "uuid": "reply", "message": map[string]any{"content": text}}
			} else if cli == "agy" {
				record = map[string]any{"type": "PLANNER_RESPONSE", "step_index": 1, "content": text}
			}
			messages := parseAITranscriptLine([]byte(transcriptRecordJSON(t, record)), cli)
			if len(messages) != 1 || messages[0].Role != "assistant" || messages[0].Content != text {
				t.Fatalf("assistant reply lost: %+v", messages)
			}
		})
	}
}

func TestAITranscriptContextFlagsSuppressMessagesAndTurnBoundaries(t *testing.T) {
	for _, flag := range []string{"isSidechain", "isMeta", "isCompactSummary"} {
		for _, test := range []struct {
			name, cli string
			record    string
		}{
			{"codex user", "codex", `{"type":"response_item","payload":{"type":"message","role":"user","content":"internal"}}`},
			{"codex completion", "codex", `{"type":"event_msg","payload":{"type":"task_complete","turn_id":"turn","last_agent_message":"internal"}}`},
			{"codex commentary", "codex", `{"type":"event_msg","payload":{"type":"agent_message","phase":"commentary","message":"internal"}}`},
			{"claude user", "claude", `{"type":"user","message":{"content":"internal"}}`},
			{"claude assistant", "claude", `{"type":"assistant","message":{"stop_reason":"end_turn","content":"internal"}}`},
		} {
			t.Run(test.name+"/"+flag, func(t *testing.T) {
				var record map[string]any
				if err := json.Unmarshal([]byte(test.record), &record); err != nil {
					t.Fatal(err)
				}
				record[flag] = true
				if messages := parseAITranscriptRecord(record, test.cli); len(messages) != 0 {
					t.Fatalf("flagged context exported: %+v", messages)
				}
				if state := aiTurnStateForRecord(record, test.cli); state != aiTurnUnknown {
					t.Fatalf("flagged context changed turn state: %s", state)
				}
				if test.cli == "codex" {
					delete(record, flag)
					payload := record["payload"].(map[string]any)
					payload[flag] = true
					if len(parseAITranscriptRecord(record, test.cli)) != 0 || aiTurnStateForRecord(record, test.cli) != aiTurnUnknown {
						t.Fatal("payload context flag was ignored")
					}
					payload[flag] = false
				} else {
					record[flag] = false
				}
				wantMessages := 1
				if test.name == "codex commentary" {
					wantMessages = 0 // Progress belongs only to the activity stream.
				}
				if messages := parseAITranscriptRecord(record, test.cli); len(messages) != wantMessages {
					t.Fatalf("false flag changed message visibility: %+v", messages)
				}
			})
		}
	}
}

func TestParseClaudeTranscriptFiltersToolsAndThinking(t *testing.T) {
	line := `{"type":"assistant","uuid":"assistant-1","message":{"role":"assistant","content":[{"type":"thinking","thinking":"secret"},{"type":"text","text":"Markdown reply"}]}}`
	messages, err := parseAITranscript(strings.NewReader(line), "claude", 100, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 1 || messages[0].Content != "Markdown reply" || messages[0].ID != "claude:assistant-1" {
		t.Fatalf("unexpected messages: %#v", messages)
	}
	for _, record := range []string{
		`{"type":"assistant","uuid":"process","message":{"stop_reason":"tool_use","content":"checking"}}`,
		`{"type":"assistant","uuid":"process","message":{"content":[{"type":"text","text":"checking"},{"type":"tool_use","name":"Read"}]}}`,
	} {
		if process := parseAITranscriptLine([]byte(record), "claude"); len(process) != 0 {
			t.Fatalf("tool progress entered main history: %+v", process)
		}
	}
}

func TestAITranscriptDeltaChecksPrefixBeforeSkippingHistory(t *testing.T) {
	initial := []aiTranscriptMessage{{ID: "1", Content: "first"}, {ID: "2", Content: "second"}}
	since := transcriptSignature(initial)
	appended := append(append([]aiTranscriptMessage{}, initial...), aiTranscriptMessage{ID: "3", Content: "new"})
	if got := aiTranscriptDelta(appended, "2", since, true); len(got) != 2 || got[0].ID != "2" {
		t.Fatalf("expected cursor plus new message, got %#v", got)
	}
	for _, test := range []struct {
		cursor     string
		sameRecord bool
	}{{"missing", true}, {"2", false}} {
		if got := aiTranscriptDelta(appended, test.cursor, since, test.sameRecord); len(got) != 3 {
			t.Fatalf("expected full fallback, got %#v", got)
		}
	}
	appended[0].Content = "rewritten"
	if got := aiTranscriptDelta(appended, "2", since, true); len(got) != 3 {
		t.Fatalf("earlier rewrite was lost: %#v", got)
	}
}

func TestClaudeTranscriptIncludesActualUsageAndModel(t *testing.T) {
	line := `{"type":"assistant","uuid":"a","message":{"model":"claude-test","usage":{"input_tokens":20,"output_tokens":10,"cache_read_input_tokens":5},"content":[{"type":"text","text":"done"}]}}`
	messages := parseAITranscriptLine([]byte(line), "claude")
	if len(messages) != 1 || messages[0].Model != "claude-test" || messages[0].Tokens != 35 {
		t.Fatalf("unexpected metadata: %#v", messages)
	}
	before := transcriptSignature(messages)
	messages[0].Tokens++
	if transcriptSignature(messages) == before {
		t.Fatal("usage-only changes must invalidate the signature")
	}
}

func TestCodexMainHistoryExcludesProgressReasoningAndDuplicateFinal(t *testing.T) {
	lines := []string{
		`{"timestamp":"2026-12-03T08:00:00Z","type":"event_msg","payload":{"type":"agent_message","phase":"commentary","message":"正在检查登录逻辑"}}`,
		`{"type":"event_msg","payload":{"type":"agent_reasoning","message":"private"}}`,
		`{"type":"event_msg","payload":{"type":"agent_message","phase":"final_answer","message":"完成"}}`,
		`{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","last_agent_message":"完成"}}`,
	}
	messages, err := parseAITranscript(strings.NewReader(strings.Join(lines, "\n")), "codex", 100, 1<<20)
	if err != nil || len(messages) != 1 || messages[0].Content != "完成" {
		t.Fatalf("unexpected progress transcript: %#v, %v", messages, err)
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

func TestAITurnStateFollowsTranscriptBoundaries(t *testing.T) {
	tests := []struct {
		cli    string
		record map[string]any
		want   aiTurnState
	}{
		{cli: "codex", record: map[string]any{"type": "event_msg", "payload": map[string]any{"type": "task_started"}}, want: aiTurnRunning},
		{cli: "codex", record: map[string]any{"type": "event_msg", "payload": map[string]any{"type": "task_complete"}}, want: aiTurnIdle},
		{cli: "codex", record: map[string]any{"type": "event_msg", "payload": map[string]any{"type": "turn_aborted"}}, want: aiTurnIdle},
		{cli: "codex", record: map[string]any{"type": "response_item", "payload": map[string]any{"type": "message"}}, want: aiTurnUnknown},
		{cli: "claude", record: map[string]any{"type": "assistant", "message": map[string]any{"stop_reason": "tool_use"}}, want: aiTurnRunning},
		{cli: "claude", record: map[string]any{"type": "assistant", "message": map[string]any{"stop_reason": "end_turn"}}, want: aiTurnIdle},
		{cli: "claude", record: map[string]any{"type": "assistant", "message": map[string]any{}}, want: aiTurnUnknown},
		{cli: "claude", record: map[string]any{"type": "user"}, want: aiTurnRunning},
		{cli: "claude", record: map[string]any{"type": "user", "message": map[string]any{"content": "继续修复"}}, want: aiTurnRunning},
		{cli: "claude", record: map[string]any{"type": "user", "message": map[string]any{"content": "<command-name>/effort</command-name>"}}, want: aiTurnUnknown},
		{cli: "claude", record: map[string]any{"type": "user", "message": map[string]any{"content": "<local-command-stdout>Set effort level to high</local-command-stdout>"}}, want: aiTurnUnknown},
		{cli: "claude", record: map[string]any{"type": "user", "isSidechain": true}, want: aiTurnUnknown},
	}
	for _, test := range tests {
		if got := aiTurnStateForRecord(test.record, test.cli); got != test.want {
			t.Fatalf("cli=%s record=%v state=%v want=%v", test.cli, test.record, got, test.want)
		}
	}
}

// Claude writes an assistant record for every tool call, so only the final
// end_turn record may release the mobile composer.
func TestClaudeTurnStateStaysRunningAcrossToolCalls(t *testing.T) {
	lines := []string{
		`{"type":"user","message":{"role":"user","content":[{"type":"text","text":"修复登录"}]}}`,
		`{"type":"assistant","message":{"role":"assistant","stop_reason":"tool_use","content":[{"type":"tool_use","name":"Read"}]}}`,
		`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"ok"}]}}`,
		`{"type":"assistant","message":{"role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"已修复"}]}}`,
	}
	state := aiTurnUnknown
	for _, line := range lines {
		var record map[string]any
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatal(err)
		}
		if next := aiTurnStateForRecord(record, "claude"); next != aiTurnUnknown {
			state = next
		}
		if state == aiTurnIdle && line != lines[len(lines)-1] {
			t.Fatalf("composer released before the turn ended: %s", line)
		}
	}
	if state != aiTurnIdle {
		t.Fatalf("state=%v after end_turn", state)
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
		{lines: []string{"agy --dangerously-skip-permissions"}, id: "agy"},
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
