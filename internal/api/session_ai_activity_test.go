package api

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/pkg/sftp"
)

func activityJSONL(lines ...string) []byte { return []byte(strings.Join(lines, "\n") + "\n") }

func TestAIActivityEmptyBundleStillFiltersLegacyCodexProgress(t *testing.T) {
	messages := []aiTranscriptMessage{
		{ID: "codex:user:u", Role: "user", Content: "question"},
		{ID: "codex:progress:legacy", Role: "assistant", Content: "progress"},
		{ID: "codex:t", Role: "assistant", Content: "answer"},
		{ID: "claude:old", Role: "assistant", Content: "legacy answer"},
	}
	got := filterFinalAITranscriptMessages(messages, aiTranscriptActivityBundle{})
	if len(got) != 3 || got[1].ID != "codex:t" || got[2].ID != "claude:old" {
		t.Fatalf("empty bundle fallback=%+v", got)
	}
}

func TestAIActivitySignatureStableAndIncludesAssociations(t *testing.T) {
	first := aiTranscriptActivityBundle{
		Activities:    []aiTranscriptActivity{{ID: "a", TurnID: "codex:t", Kind: "tool", Text: "go test", Timestamp: "stamp", MessageIDs: []string{"codex:t"}}},
		MessageTurns:  map[string]string{"b": "t2", "a": "t1"},
		MessagePhases: map[string]string{"b": "final", "a": "commentary"},
	}
	second := cloneAIActivityBundle(first)
	second.MessageTurns = map[string]string{"a": "t1", "b": "t2"}
	second.MessagePhases = map[string]string{"a": "commentary", "b": "final"}
	signature := activitySignature(first)
	if signature != activitySignature(second) || len(signature) != 64 {
		t.Fatal("signature depends on map insertion order")
	}
	for _, change := range []func(*aiTranscriptActivityBundle){
		func(b *aiTranscriptActivityBundle) { b.Activities[0].Text = "changed" },
		func(b *aiTranscriptActivityBundle) { b.Activities[0].MessageIDs[0] = "other" },
		func(b *aiTranscriptActivityBundle) { b.MessagePhases["a"] = "final" },
		func(b *aiTranscriptActivityBundle) { b.MessageTurns["a"] = "other" },
	} {
		changed := cloneAIActivityBundle(first)
		change(&changed)
		if activitySignature(changed) == signature {
			t.Fatal("bundle change did not invalidate signature")
		}
	}
}

func TestAIActivityCodexPublicOnlyAndFinalIdentity(t *testing.T) {
	data := activityJSONL(
		`{"type":"event_msg","payload":{"type":"task_started","turn_id":"t1"}}`,
		`{"timestamp":"s1","type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"公开摘要"},{"type":"thinking","text":"SECRET1"}],"content":[{"type":"reasoning_text","text":"SECRET2"}],"encrypted_content":"SECRET3"}}`,
		`{"timestamp":"s2","type":"event_msg","payload":{"type":"agent_reasoning","message":"SECRET4"}}`,
		`{"timestamp":"s3","type":"response_item","payload":{"type":"message","role":"assistant","phase":"commentary","content":[{"type":"output_text","text":"检查文件"}]}}`,
		`{"timestamp":"s3","type":"event_msg","payload":{"type":"agent_message","phase":"commentary","message":"检查文件"}}`,
		`{"timestamp":"s4","type":"response_item","payload":{"type":"function_call","name":"exec_command","call_id":"c1","arguments":"{\"cmd\":\"go test ./...\",\"reasoning\":\"SECRET5\"}"}}`,
		`{"timestamp":"s5","type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"SECRET6"}}`,
		`{"timestamp":"s6","type":"event_msg","payload":{"type":"item_completed","item":{"type":"Reasoning","summary_text":["公开摘要"],"raw_content":["SECRET7"]}}}`,
		`{"type":"response_item","payload":{"type":"message","role":"assistant","phase":"final_answer","id":"unrelated-response-id","content":[{"type":"output_text","text":"最终回答"}]}}`,
		`{"timestamp":"s7","type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","last_agent_message":"最终回答"}}`,
	)
	bundle := parseAITranscriptActivityBundle(data, "codex")
	if len(bundle.Activities) != 4 {
		t.Fatalf("activities=%+v", bundle.Activities)
	}
	for _, a := range bundle.Activities {
		if a.TurnID != "codex:t1" || !reflect.DeepEqual(a.MessageIDs, []string{"codex:t1"}) {
			t.Fatalf("identity=%+v", a)
		}
	}
	raw, _ := json.Marshal(bundle)
	if strings.Contains(string(raw), "SECRET") || strings.Contains(string(raw), "最终回答") {
		t.Fatalf("private/final text leaked: %s", raw)
	}
	if bundle.MessageTurns["codex:t1"] != "codex:t1" || bundle.MessagePhases["codex:t1"] != "final" {
		t.Fatalf("final=%+v", bundle)
	}
	id := aiActivityCodexCommentaryID("s3", "检查文件")
	if bundle.MessagePhases[id] != "commentary" {
		t.Fatal("legacy progress id not indexed")
	}
	messages := []aiTranscriptMessage{{ID: "user", Role: "user"}, {ID: id, Role: "assistant"}, {ID: "codex:t1", Role: "assistant"}}
	filtered := filterFinalAITranscriptMessages(messages, bundle)
	if len(filtered) != 2 || filtered[1].ID != "codex:t1" {
		t.Fatalf("main history=%+v", filtered)
	}
}

func TestAIActivityCodexBackfillsTurnsAndKeepsOnlyTheLatestCompletedTurn(t *testing.T) {
	data := activityJSONL(
		`{"type":"response_item","payload":{"type":"message","role":"user","id":"u1","content":[{"type":"input_text","text":"hello"}]}}`,
		`{"timestamp":"a","type":"event_msg","payload":{"type":"agent_message","phase":"commentary","message":"开始"}}`,
		`{"type":"event_msg","payload":{"type":"exec_command_begin","call_id":"c1","command":["go","test"]}}`,
		`{"type":"event_msg","payload":{"type":"exec_command_end","call_id":"c1","command":["go","test"],"exit_code":1,"aggregated_output":"SECRET"}}`,
		`{"type":"event_msg","payload":{"type":"item_completed","item":{"type":"CommandExecution","id":"c2","command":"pwd","status":"completed","exit_code":0,"aggregated_output":"SECRET"}}}`,
		`{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","last_agent_message":"done"}}`,
		`{"type":"event_msg","payload":{"type":"task_started","turn_id":"t2"}}`,
		`{"timestamp":"b","type":"event_msg","payload":{"type":"agent_message","phase":"commentary","message":"开始"}}`,
		`{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t2","last_agent_message":"done"}}`,
	)
	b := parseAITranscriptActivityBundle(data, "codex")
	if len(b.Activities) != 1 || b.Activities[0].TurnID != "codex:t2" ||
		!reflect.DeepEqual(b.Activities[0].MessageIDs, []string{"codex:t2"}) {
		t.Fatalf("activities=%+v", b.Activities)
	}
	if b.MessageTurns["codex:t1"] != "codex:t1" || b.MessagePhases["codex:t1"] != "final" ||
		b.MessageTurns["codex:t2"] != "codex:t2" || b.MessagePhases["codex:t2"] != "final" {
		t.Fatalf("turn backfill=%+v phases=%+v", b.MessageTurns, b.MessagePhases)
	}
}

func TestAIActivityCodexRunningTurnKeepsTaskStartedIdentity(t *testing.T) {
	b := parseAITranscriptActivityBundle(activityJSONL(
		`{"type":"event_msg","payload":{"type":"task_started","turn_id":"running"}}`,
		`{"type":"event_msg","payload":{"type":"user_message","message":"question"}}`,
		`{"type":"response_item","payload":{"type":"message","role":"user","id":"u","content":[{"type":"input_text","text":"question"}]}}`,
		`{"type":"event_msg","payload":{"type":"agent_message","phase":"commentary","message":"working"}}`,
	), "codex")
	if len(b.Activities) != 1 || b.Activities[0].TurnID != "codex:running" || len(b.Activities[0].MessageIDs) != 0 {
		t.Fatalf("live identity=%+v", b)
	}
}

func TestAIActivityClaudeToolsStreamingCommentaryAndFinal(t *testing.T) {
	data := activityJSONL(
		`{"type":"user","uuid":"u1","message":{"role":"user","content":"检查"}}`,
		`{"type":"assistant","uuid":"a1","parentUuid":"u1","message":{"id":"stream1","content":[{"type":"thinking","thinking":"先看依赖版本"},{"type":"text","text":"检查依赖"}]}}`,
		`{"type":"assistant","uuid":"a2","parentUuid":"a1","message":{"id":"stream1","stop_reason":"tool_use","content":[{"type":"tool_use","id":"tool1","name":"Bash","input":{"command":"go test ./...","thinking":"SECRET2"}}]}}`,
		`{"type":"user","uuid":"tool-result","parentUuid":"a2","message":{"content":[{"type":"tool_result","tool_use_id":"tool1","is_error":true,"content":"SECRET3"}]}}`,
		`{"type":"assistant","uuid":"final1","parentUuid":"tool-result","message":{"id":"stream2","stop_reason":"end_turn","content":[{"type":"text","text":"完成"}]}}`,
		`{"type":"assistant","uuid":"side","isSidechain":true,"message":{"stop_reason":"tool_use","content":[{"type":"text","text":"SECRET4"}]}}`,
		`{"type":"assistant","uuid":"meta","isMeta":true,"message":{"stop_reason":"tool_use","content":[{"type":"text","text":"SECRET5"}]}}`,
	)
	b := parseAITranscriptActivityBundle(data, "claude")
	if len(b.Activities) != 4 {
		t.Fatalf("activities=%+v", b.Activities)
	}
	if b.Activities[0].Kind != "summary" || b.Activities[0].Text != "先看依赖版本" {
		t.Fatalf("expected thinking summary first, got %+v", b.Activities[0])
	}
	for _, a := range b.Activities {
		if a.TurnID != "claude:u1" || !reflect.DeepEqual(a.MessageIDs, []string{"claude:final1"}) {
			t.Fatalf("mapping=%+v", a)
		}
	}
	if b.MessagePhases["claude:a1"] != "commentary" || b.MessagePhases["claude:final1"] != "final" {
		t.Fatalf("phases=%v", b.MessagePhases)
	}
	raw, _ := json.Marshal(b)
	if strings.Contains(string(raw), "SECRET") || strings.Contains(string(raw), "完成") {
		t.Fatalf("hidden/final text leaked: %s", raw)
	}
	filtered := filterFinalAITranscriptMessages([]aiTranscriptMessage{{ID: "claude:a1", Role: "assistant"}, {ID: "claude:final1", Role: "assistant"}, {ID: "legacy", Role: "assistant"}}, b)
	if len(filtered) != 2 || filtered[0].ID != "claude:final1" || filtered[1].ID != "legacy" {
		t.Fatalf("history=%+v", filtered)
	}
}

func TestAIActivityAntigravityThinkingAndTools(t *testing.T) {
	data := activityJSONL(
		`{"step_index":0,"type":"USER_INPUT","created_at":"2026-12-08T10:00:00Z","content":"帮我检查代码"}`,
		`{"step_index":1,"type":"PLANNER_RESPONSE","created_at":"2026-12-08T10:00:01Z","thinking":"先查看项目文件结构","tool_calls":[{"name":"run_command","args":{"toolSummary":"\"List files\""}}]}`,
		`{"step_index":2,"type":"PLANNER_RESPONSE","created_at":"2026-12-08T10:00:05Z","content":"检查完成"}`,
	)
	b := parseAITranscriptActivityBundle(data, "agy")
	if len(b.Activities) != 2 {
		t.Fatalf("expected 2 agy activities, got %+v", b.Activities)
	}
	if b.Activities[0].Kind != "summary" || b.Activities[0].Text != "先查看项目文件结构" {
		t.Fatalf("unexpected thinking activity: %+v", b.Activities[0])
	}
	if b.Activities[1].Kind != "tool" || b.Activities[1].Text != "run_command: List files" {
		t.Fatalf("unexpected tool activity: %+v", b.Activities[1])
	}
	for _, a := range b.Activities {
		if a.TurnID != "agy:0" || !reflect.DeepEqual(a.MessageIDs, []string{"agy:2"}) {
			t.Fatalf("unexpected agy mapping: %+v", a)
		}
	}
}

func TestAIActivityClaudeUnknownTextBeforeFinalBecomesCommentary(t *testing.T) {
	b := parseAITranscriptActivityBundle(activityJSONL(
		`{"type":"user","uuid":"u","message":{"content":"hi"}}`,
		`{"type":"assistant","uuid":"a","message":{"content":"working"}}`,
		`{"type":"assistant","uuid":"f","message":{"stop_reason":"end_turn","content":"done"}}`,
	), "claude")
	if len(b.Activities) != 1 || b.MessagePhases["claude:a"] != "commentary" || b.Activities[0].MessageIDs[0] != "claude:f" {
		t.Fatalf("bundle=%+v", b)
	}
	legacy := parseAITranscriptActivityBundle([]byte(`{"type":"assistant","uuid":"a","message":{"content":"old answer"}}`), "claude")
	if len(legacy.Activities) != 0 || legacy.MessagePhases["claude:a"] != "unknown" {
		t.Fatalf("legacy=%+v", legacy)
	}
}

func TestAIActivityClaudeSplitToolMessageAndLegacyAnswerAssociation(t *testing.T) {
	b := parseAITranscriptActivityBundle(activityJSONL(
		`{"type":"user","uuid":"u","message":{"content":"hi"}}`,
		`{"type":"assistant","uuid":"a","message":{"id":"separate-prose","content":"working"}}`,
		`{"type":"assistant","uuid":"tool","message":{"id":"separate-tool","content":[{"type":"tool_use","id":"c","name":"Read","input":{"file_path":"/src/main.go"}}]}}`,
		`{"type":"assistant","uuid":"legacy-final","message":{"content":"answer without stop reason"}}`,
	), "claude")
	if b.MessagePhases["claude:a"] != "commentary" || b.MessagePhases["claude:legacy-final"] != "unknown" {
		t.Fatalf("phases=%v", b.MessagePhases)
	}
	if len(b.Activities) != 2 {
		t.Fatalf("activity=%+v", b.Activities)
	}
	for _, a := range b.Activities {
		if !reflect.DeepEqual(a.MessageIDs, []string{"claude:legacy-final"}) {
			t.Fatalf("legacy association=%+v", a)
		}
	}
}

func TestAIActivityBoundsMalformedRecordsAndKeepsTheRunningTurn(t *testing.T) {
	var data strings.Builder
	data.WriteString("bad json\n")
	data.WriteString(strings.Repeat("x", aiActivityMaxLine+1) + "\n")
	for i := 0; i < 1000; i++ {
		fmt.Fprintf(&data, "{\"type\":\"event_msg\",\"payload\":{\"type\":\"task_started\",\"turn_id\":\"t%d\"}}\n", i)
		fmt.Fprintf(&data, "{\"timestamp\":\"%d\",\"type\":\"event_msg\",\"payload\":{\"type\":\"agent_message\",\"phase\":\"commentary\",\"message\":\"检查%d\"}}\n", i, i)
	}
	first := parseAITranscriptActivityBundle([]byte(data.String()), "codex")
	second := parseAITranscriptActivityBundle([]byte(data.String()), "codex")
	if len(first.Activities) != 1 || first.Activities[0].Text != "检查999" || len(first.MessageTurns) > aiActivityMaxMessages || !reflect.DeepEqual(first, second) {
		t.Fatalf("bounds/determinism: activities=%d turns=%d", len(first.Activities), len(first.MessageTurns))
	}
	text := strings.Repeat("文", 3000)
	line := fmt.Sprintf(`{"type":"event_msg","payload":{"type":"agent_message","phase":"commentary","message":%q}}`, text)
	got := parseAITranscriptActivity([]byte(line), "codex")
	if len(got) != 1 || len(got[0].Text) > aiActivityMaxText || !utf8.ValidString(got[0].Text) {
		t.Fatalf("UTF8 bounds=%+v", got)
	}
	if len(parseAITranscriptActivity([]byte(line), "unsupported")) != 0 {
		t.Fatal("unsupported CLI parsed")
	}
	if len(parseAITranscriptActivity([]byte(`{"type":"event_msg","payload":`), "codex")) != 0 {
		t.Fatal("partial record parsed")
	}
}

func TestAIActivityKeepsLatestFinalTurnAndTheRunningTurn(t *testing.T) {
	data := activityJSONL(
		`{"type":"event_msg","payload":{"type":"task_started","turn_id":"t1"}}`,
		`{"type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"old-one"}]}}`,
		`{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","last_agent_message":"done one"}}`,
		`{"type":"event_msg","payload":{"type":"task_started","turn_id":"t2"}}`,
		`{"type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"latest-one"}]}}`,
		`{"type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"latest-two"}]}}`,
		`{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t2","last_agent_message":"done two"}}`,
		`{"type":"event_msg","payload":{"type":"task_started","turn_id":"t3"}}`,
		`{"type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"current-one"}]}}`,
		`{"type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"current-two"}]}}`,
	)
	bundle := parseAITranscriptActivityBundle(data, "codex")
	if len(bundle.Activities) != 4 {
		t.Fatalf("activities=%+v", bundle.Activities)
	}
	for _, activity := range bundle.Activities[:2] {
		if activity.TurnID != "codex:t2" || !reflect.DeepEqual(activity.MessageIDs, []string{"codex:t2"}) {
			t.Fatalf("latest final activity=%+v", activity)
		}
	}
	for _, activity := range bundle.Activities[2:] {
		if activity.TurnID != "codex:t3" || len(activity.MessageIDs) != 0 {
			t.Fatalf("running activity=%+v", activity)
		}
	}
}

func TestAIActivityWithoutRunningTurnKeepsOnlyTheLatestFinalTurn(t *testing.T) {
	data := activityJSONL(
		`{"type":"event_msg","payload":{"type":"task_started","turn_id":"t1"}}`,
		`{"type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"old"}]}}`,
		`{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","last_agent_message":"done one"}}`,
		`{"type":"event_msg","payload":{"type":"task_started","turn_id":"t2"}}`,
		`{"type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"latest-one"}]}}`,
		`{"type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"latest-two"}]}}`,
		`{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t2","last_agent_message":"done two"}}`,
	)
	bundle := parseAITranscriptActivityBundle(data, "codex")
	if len(bundle.Activities) != 2 {
		t.Fatalf("activities=%+v", bundle.Activities)
	}
	for _, activity := range bundle.Activities {
		if activity.TurnID != "codex:t2" {
			t.Fatalf("old turn retained=%+v", activity)
		}
	}
}

func TestAIActivityRecentTurnsAreNotCappedAtTheOldWindowSize(t *testing.T) {
	lines := []string{`{"type":"event_msg","payload":{"type":"task_started","turn_id":"t1"}}`}
	for i := 0; i < 200; i++ {
		lines = append(lines, fmt.Sprintf(`{"type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"latest-%d"}]}}`, i))
	}
	lines = append(lines, `{"type":"event_msg","payload":{"type":"task_complete","turn_id":"t1","last_agent_message":"done one"}}`)
	lines = append(lines, `{"type":"event_msg","payload":{"type":"task_started","turn_id":"t2"}}`)
	for i := 0; i < 200; i++ {
		lines = append(lines, fmt.Sprintf(`{"type":"response_item","payload":{"type":"reasoning","summary":[{"type":"summary_text","text":"running-%d"}]}}`, i))
	}
	bundle := parseAITranscriptActivityBundle(activityJSONL(lines...), "codex")
	if len(bundle.Activities) != 400 {
		t.Fatalf("activity count=%d", len(bundle.Activities))
	}
}

func activitySFTPClient(t *testing.T) (*sftp.Client, string) {
	t.Helper()
	root := t.TempDir()
	left, right := net.Pipe()
	server, err := sftp.NewServer(right, sftp.WithServerWorkingDirectory(root))
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = server.Serve() }()
	client, err := sftp.NewClientPipe(left, left)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close(); _ = server.Close() })
	return client, root
}

func TestAIActivityReadCacheTailScopeAndClone(t *testing.T) {
	client, root := activitySFTPClient(t)
	path := filepath.Join(root, "session.jsonl")
	first := activityJSONL(`{"type":"event_msg","payload":{"type":"task_started","turn_id":"t"}}`, `{"type":"event_msg","payload":{"type":"agent_message","phase":"commentary","message":"first"}}`)
	if err := os.WriteFile(path, first, 0600); err != nil {
		t.Fatal(err)
	}
	b, err := readAITranscriptActivity(client, path, "codex", t.Name())
	if err != nil || len(b.Activities) != 1 {
		t.Fatalf("read=%+v err=%v", b, err)
	}
	b.Activities[0].Text = "mutated"
	b.MessageTurns["bad"] = "mutated"
	copy, err := readAITranscriptActivity(client, path, "codex", t.Name())
	if err != nil || copy.Activities[0].Text != "first" || copy.MessageTurns["bad"] != "" {
		t.Fatalf("cache mutated=%+v err=%v", copy, err)
	}
	appendLine := activityJSONL(`{"type":"event_msg","payload":{"type":"agent_message","phase":"commentary","message":"second"}}`)
	if err := os.WriteFile(path, append(first, appendLine...), 0600); err != nil {
		t.Fatal(err)
	}
	b, err = readAITranscriptActivity(client, path, "codex", t.Name())
	if err != nil || len(b.Activities) != 2 {
		t.Fatalf("append=%+v err=%v", b, err)
	}
	// An oversized/malformed first line cannot hide readable records after it.
	large := append([]byte(strings.Repeat("x", aiActivityTailBytes+200)+"\n"), first...)
	if err := os.WriteFile(path, large, 0600); err != nil {
		t.Fatal(err)
	}
	b, err = readAITranscriptActivity(client, path, "codex", t.Name())
	if err != nil || len(b.Activities) != 1 || b.Activities[0].Text != "first" {
		t.Fatalf("tail=%+v err=%v", b, err)
	}
	var wait sync.WaitGroup
	for i := 0; i < 6; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if _, err := readAITranscriptActivity(client, path, "codex", t.Name()); err != nil {
				t.Error(err)
			}
		}()
	}
	wait.Wait()
	if _, err := readAITranscriptActivity(client, path, "other", t.Name()); err == nil {
		t.Fatal("unsupported CLI accepted")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if _, err := readAITranscriptActivity(client, path, "codex", t.Name()); err == nil {
		t.Fatal("deleted file returned stale cache")
	}
}

func TestAIActivityReadInvalidatesSameSizeOnMtimeChange(t *testing.T) {
	client, root := activitySFTPClient(t)
	path := filepath.Join(root, "same-size.jsonl")
	line := `{"type":"event_msg","payload":{"type":"agent_message","phase":"commentary","message":"first"}}` + "\n"
	if err := os.WriteFile(path, []byte(line), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readAITranscriptActivity(client, path, "codex", t.Name()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.ReplaceAll(line, "first", "other")), 0600); err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	b, err := readAITranscriptActivity(client, path, "codex", t.Name())
	if err != nil || len(b.Activities) != 1 || b.Activities[0].Text != "other" {
		t.Fatalf("mtime=%+v err=%v", b, err)
	}
}
