package api

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseAIControlStateCodex(t *testing.T) {
	data := []byte("{\"type\":\"turn_context\",\"payload\":{\"model\":\"gpt-5.6-luna\",\"effort\":\"high\"}}\n" +
		"{\"type\":\"event_msg\",\"payload\":{\"type\":\"token_count\",\"info\":{\"last_token_usage\":{\"input_tokens\":120,\"output_tokens\":30,\"total_tokens\":150},\"model_context_window\":950000}}}\n")
	state := parseAIControlState(data, "codex")
	if state.model != "gpt-5.6-luna" || state.effort != "high" {
		t.Fatalf("model/effort=%q/%q", state.model, state.effort)
	}
	if state.used != 150 || state.window != 950000 {
		t.Fatalf("used/window=%d/%d", state.used, state.window)
	}
}

func TestParseAIControlStateClaude(t *testing.T) {
	data := []byte("{\"type\":\"assistant\",\"effort\":\"high\",\"message\":{\"model\":\"claude-sonnet-5-5\",\"usage\":{\"input_tokens\":10,\"cache_creation_input_tokens\":20,\"cache_read_input_tokens\":30,\"output_tokens\":40}}}\n")
	state := parseAIControlState(data, "claude")
	if state.model != "claude-sonnet-5-5" {
		t.Fatalf("model=%q", state.model)
	}
	if state.used != 100 {
		t.Fatalf("used=%d", state.used)
	}
	if state.effort != "high" {
		t.Fatalf("effort=%q", state.effort)
	}
}

func TestParseAIControlStateAgy(t *testing.T) {
	data := []byte("{\"type\":\"PLANNER_RESPONSE\",\"model\":\"gemini-4-neon-high\",\"input_tokens\":9162,\"cache_read_tokens\":1000,\"output_tokens\":28}\n")
	state := parseAIControlState(data, "agy")
	if state.model != "gemini-4-neon-high" {
		t.Fatalf("model=%q", state.model)
	}
	if state.used != 10190 {
		t.Fatalf("used=%d", state.used)
	}
}

const codexCatalogFixture = `{"models":[
 {"slug":"gpt-5.6-sol","display_name":"GPT-5.6 Sol","description":"workhorse","visibility":"list","default_reasoning_level":"high","context_window":400000,"supported_reasoning_levels":[{"effort":"low"},{"effort":"high"},{"effort":"none"}]},
 {"slug":"internal-preview","display_name":"Preview","description":"hidden","visibility":"hidden","context_window":1000,"supported_reasoning_levels":[]},
 {"slug":"agy-cli/gemini-4-neon","display_name":"Neon","visibility":"list","context_window":1000000,"supported_reasoning_levels":[]},
 {"slug":"gpt-5.6-luna","display_name":"A Luna","description":"fast","visibility":"list","default_reasoning_level":"max","context_window":950000,"supported_reasoning_levels":[{"effort":"medium"},{"effort":"max"}]}
]}`

func TestCodexModelChoicesFromCatalog(t *testing.T) {
	models := codexModelChoicesFromCatalog([]byte(codexCatalogFixture))
	if len(models) != 3 {
		t.Fatalf("models=%d %+v", len(models), models)
	}
	if stringValue(models[0]["id"]) != "gpt-5.6-luna" ||
		stringValue(models[1]["id"]) != "gpt-5.6-sol" ||
		stringValue(models[2]["id"]) != "agy-cli/gemini-4-neon" {
		t.Fatalf("order=%q,%q,%q", stringValue(models[0]["id"]), stringValue(models[1]["id"]), stringValue(models[2]["id"]))
	}
	efforts := stringList(models[1]["efforts"])
	if len(efforts) != 2 || efforts[0] != "low" || efforts[1] != "high" {
		t.Fatalf("efforts=%v", efforts)
	}
	if got := codexModelEfforts(models, "gpt-5.6-sol"); len(got) != 2 || got[0] != "low" {
		t.Fatalf("model efforts=%v", got)
	}
	if got := codexModelEfforts(models, "unknown-model"); len(got) != len(aiAllEffortLevels) {
		t.Fatalf("fallback efforts=%v", got)
	}
}

func TestAIControlCommand(t *testing.T) {
	cases := []struct {
		cli, action, model, effort, want string
	}{
		{"codex", "model", "gpt-5.6-luna", "", "/model gpt-5.6-luna"},
		{"codex", "model", "gpt-5.6-luna", "low", "/model gpt-5.6-luna --reasoning=low"},
		{"codex", "effort", "gpt-5.6-luna", "high", "/model gpt-5.6-luna --reasoning=high"},
		{"codex", "compact", "", "", "/compact"},
		{"claude", "model", "sonnet", "", "/model sonnet"},
		{"claude", "effort", "", "xhigh", "/effort xhigh"},
		{"claude", "compact", "", "", "/compact"},
		{"agy", "model", "gemini-4-carbon-high", "", "/model gemini-4-carbon-high"},
		{"agy", "effort", "", "medium", "/effort medium"},
		{"agy", "compact", "", "", "/compact"},
		{"codex", "bogus", "gpt-5.6-luna", "", ""},
		{"vim", "model", "x", "", ""},
	}
	for _, item := range cases {
		if got := aiControlCommand(item.cli, item.action, item.model, item.effort); got != item.want {
			t.Fatalf("%s/%s got %q want %q", item.cli, item.action, got, item.want)
		}
	}
}

func TestAIControlValidation(t *testing.T) {
	for _, level := range []string{"low", "medium", "high", "xhigh", "max", "ultra"} {
		if !supportedAIEffort(level) {
			t.Fatalf("%q should be supported", level)
		}
	}
	for _, level := range []string{"", "none", "HIGH", "maximum"} {
		if supportedAIEffort(level) {
			t.Fatalf("%q should be rejected", level)
		}
	}
	for _, model := range []string{"gpt-5.6-luna", "claude-opus-5-5-low", "agy-cli/gemini-4-neon", "mistral-vibe/vibe[1]"} {
		if !aiModelIDPattern.MatchString(model) {
			t.Fatalf("%q should be accepted", model)
		}
	}
	for _, model := range []string{"", "--flag", "model;rm -rf /", "quote\"model"} {
		if aiModelIDPattern.MatchString(model) {
			t.Fatalf("%q should be rejected", model)
		}
	}
}

func TestAgyModelChoicesCollapse(t *testing.T) {
	fixture := strings.Join([]string{
		"gemini-4-neon-high\tGemini 4 Neon (High)",
		"gemini-4-neon-xhigh\tGemini 4 Neon (XHigh)",
		"gemini-4-neon-medium\tGemini 4 Neon (Medium)",
		"gemini-4-neon-low\tGemini 4 Neon (Low)",
		"gemini-4-carbon-high\tGemini 4 Carbon (High)",
		"gemini-4-carbon-low\tGemini 4 Carbon (Low)",
		"gemini-pro-orchestrator-neon\tOrchestrator (Neon)",
		"claude-opus-5-5-low\tClaude Opus 5.5 (Low)",
	}, "\n")
	models := agyModelChoicesFromCatalog(fixture)
	if len(models) != 4 {
		t.Fatalf("models=%d %+v", len(models), models)
	}
	neon := models[0]
	if stringValue(neon["id"]) != "gemini-4-neon" || stringValue(neon["name"]) != "Gemini 4 Neon" {
		t.Fatalf("neon=%+v", neon)
	}
	if got := stringList(neon["efforts"]); len(got) != 4 || got[0] != "low" || got[3] != "xhigh" {
		t.Fatalf("neon efforts=%v", got)
	}
	if stringValue(neon["defaultEffort"]) != "medium" {
		t.Fatalf("neon default=%q", stringValue(neon["defaultEffort"]))
	}
	carbon := models[1]
	if got := stringList(carbon["efforts"]); len(got) != 2 || got[0] != "low" || got[1] != "high" {
		t.Fatalf("carbon efforts=%v", got)
	}
	if stringValue(carbon["defaultEffort"]) != "low" {
		t.Fatalf("carbon default=%q", stringValue(carbon["defaultEffort"]))
	}
	if got := stringList(models[2]["efforts"]); len(got) != 0 {
		t.Fatalf("orchestrator efforts=%v", got)
	}
	if got := agyCatalogEfforts(models); len(got) != 4 || got[0] != "low" || got[3] != "xhigh" {
		t.Fatalf("catalog efforts=%v", got)
	}
	cases := []struct{ model, effort, want string }{
		{"gemini-4-neon", "high", "gemini-4-neon-high"},
		{"gemini-4-neon-high", "xhigh", "gemini-4-neon-xhigh"},
		{"gemini-4-neon", "max", "gemini-4-neon"},
		{"gemini-pro-orchestrator-neon", "medium", "gemini-pro-orchestrator-neon"},
	}
	for _, item := range cases {
		if got := agyModelVariant(models, item.model, item.effort); got != item.want {
			t.Fatalf("%s/%s got %q want %q", item.model, item.effort, got, item.want)
		}
	}
}

func claudeControlRow(text string) string {
	data, _ := json.Marshal(map[string]any{
		"type": "user", "message": map[string]any{"content": text},
	})
	return string(data) + "\n"
}

func claudeEffortCommandRow(level string) string {
	return claudeControlRow("<command-name>/effort</command-name>\n<command-message>effort</command-message>\n<command-args>" + level + "</command-args>")
}

func TestClaudeControlStateUsesSessionEvidence(t *testing.T) {
	old := `{"type":"assistant","effort":"low","message":{"model":"old-model","usage":{"input_tokens":10}}}` + "\n"
	ack := claudeControlRow("<local-command-stdout>Set effort level to max (session only)</local-command-stdout>")
	cases := []struct {
		name, tail, model, effort, source string
	}{
		{"session-only max", claudeEffortCommandRow("max") + ack, "old-model", "max", "cli_local_command"},
		{"new model without effort", `{"type":"assistant","message":{"model":"new-model","usage":{"input_tokens":20}}}` + "\n", "new-model", "", ""},
		{"model command invalidates old state", claudeControlRow("<command-name>/model</command-name><command-args>sonnet</command-args>"), "", "", ""},
		{"request alone is not confirmation", claudeEffortCommandRow("high"), "old-model", "", ""},
		{"environment wins", claudeEffortCommandRow("high") + claudeControlRow("<local-command-stdout>Not applied: CLAUDE_CODE_EFFORT_LEVEL=low overrides effort this session</local-command-stdout>"), "old-model", "", "cli_rejection"},
		{"next turn is authoritative", ack + `{"type":"assistant","effort":"low","message":{"model":"routed-model"}}` + "\n", "routed-model", "low", "last_turn"},
		{"sidechain cannot change current level", `{"type":"assistant","isSidechain":true,"effort":"high","message":{"model":"other-model"}}` + "\n", "old-model", "low", "last_turn"},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			state := parseAIControlState([]byte(old+item.tail), "claude")
			if state.model != item.model || state.effort != item.effort || state.effortSource != item.source {
				t.Fatalf("state=%+v want model=%q effort=%q source=%q", state, item.model, item.effort, item.source)
			}
		})
	}
}

func TestClaudeEffortReplyRejectsOverridesAndUnknownOutput(t *testing.T) {
	cases := []struct {
		text, level string
	}{
		{"Set effort level to high", "high"},
		{"Set effort level to \x1b[1mxhigh\x1b[22m (saved as your default for new sessions)", "xhigh"},
		{"Set effort level to max (session only)", "max"},
		{"Not applied: CLAUDE_CODE_EFFORT_LEVEL=low overrides effort this session", ""},
		{"Set effort level to high, but capped at low by your organization", ""},
		{"Couldn't set effort level: private-details-must-not-be-returned", ""},
		{"Unknown option: Usage: /effort <low|medium|high>", ""},
		{"Effort changed somehow", ""},
	}
	for _, item := range cases {
		level, reason, seen := claudeEffortReply("<local-command-stdout>" + item.text + "</local-command-stdout>")
		if !seen || level != item.level || (reason != "") != (item.level == "") {
			t.Fatalf("text=%q level=%q reason=%q seen=%v", item.text, level, reason, seen)
		}
		if strings.Contains(reason, "private-details") {
			t.Fatal("raw CLI output leaked into API error")
		}
	}
	for _, text := range []string{"Set effort level to high", "<local-command-stdout>Set effort level to high"} {
		if _, _, seen := claudeEffortReply(text); seen {
			t.Fatalf("ordinary or incomplete text must not confirm a local command: %q", text)
		}
	}
	_, reason, _ := claudeEffortReply("<local-command-stdout>Not applied: CLAUDE_CODE_EFFORT_LEVEL=low overrides effort this session</local-command-stdout>")
	if !strings.Contains(reason, "CLAUDE_CODE_EFFORT_LEVEL=low") || !strings.Contains(reason, "未应用") {
		t.Fatalf("known environment override needs an actionable cause: %q", reason)
	}
}

func TestClaudeEffortConfirmationRequiresMatchingCommand(t *testing.T) {
	ack := claudeControlRow("<local-command-stdout>Set effort level to high</local-command-stdout>")
	for _, data := range []string{
		ack,
		claudeEffortCommandRow("low") + ack,
		claudeEffortCommandRow("high") + claudeControlRow("<command-name>/model</command-name>") + ack,
	} {
		if level, _, seen := claudeEffortConfirmation([]byte(data), "high"); seen || level != "" {
			t.Fatalf("unrelated reply confirmed: %q", data)
		}
	}
	if level, reason, seen := claudeEffortConfirmation([]byte(claudeEffortCommandRow("high")+ack), "high"); level != "high" || reason != "" || !seen {
		t.Fatalf("level=%q reason=%q seen=%v", level, reason, seen)
	}
	if level, reason, seen := claudeEffortConfirmation([]byte(claudeEffortCommandRow("low")+ack), "low"); level != "" || reason == "" || !seen {
		t.Fatalf("mismatch level=%q reason=%q seen=%v", level, reason, seen)
	}
}

func TestWaitClaudeEffortConfirmationOnlyReadsNewCompleteRows(t *testing.T) {
	client, home := transcriptTestClient(t)
	name := filepath.Join(home, "controls.jsonl")
	old := claudeEffortCommandRow("high") + claudeControlRow("<local-command-stdout>Set effort level to high</local-command-stdout>")
	fresh := claudeEffortCommandRow("high") + claudeControlRow("<local-command-stdout>Not applied: CLAUDE_CODE_EFFORT_LEVEL=low overrides effort this session</local-command-stdout>")
	for _, item := range []struct {
		name, tail, wantLevel string
		wantReason            bool
	}{
		{"old acknowledgement", "", "", false},
		{"partial row", strings.TrimSuffix(fresh, "\n"), "", false},
		{"new rejection", fresh, "", true},
		{"new acknowledgement", old, "high", false},
	} {
		t.Run(item.name, func(t *testing.T) {
			if err := os.WriteFile(name, []byte(old+item.tail), 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			cancel() // One read suffices; don't wait for a CLI in this regression.
			level, reason := waitClaudeEffortConfirmation(ctx, client, name, int64(len(old)), "high")
			if level != item.wantLevel || (reason != "") != item.wantReason {
				t.Fatalf("level=%q reason=%q", level, reason)
			}
		})
	}
}

func TestClaudeControlResultDoesNotEchoRequestAsApplied(t *testing.T) {
	result := claudeControlResult("/effort high", "effort", "old-model", "high", "")
	if result["success"] != false || result["confirmed"] != false || result["submitted"] != true || result["model"] != "" || result["effort"] != "" {
		t.Fatalf("unconfirmed result=%v", result)
	}
	if result["requestedEffort"] != "high" || result["status"] != "submitted" {
		t.Fatalf("request metadata=%v", result)
	}
	result = claudeControlResult("/effort high", "effort", "old-model", "high", "high")
	if result["confirmed"] != true || result["effort"] != "high" || result["effectiveEffortConfirmed"] != false || result["model"] != "" {
		t.Fatalf("CLI confirmation must not claim upstream verification: %v", result)
	}
}

func TestSupportedAICLIEffort(t *testing.T) {
	if !supportedAICLIEffort("codex", "ultra") {
		t.Fatal("codex should accept ultra")
	}
	for _, cli := range []string{"claude", "agy"} {
		if supportedAICLIEffort(cli, "ultra") {
			t.Fatalf("%s must reject ultra", cli)
		}
		if !supportedAICLIEffort(cli, "max") {
			t.Fatalf("%s should accept max", cli)
		}
	}
}

func TestEffortFromAgyModel(t *testing.T) {
	cases := map[string]string{
		"gemini-4-neon-high":    "high",
		"gemini-4-carbon-xhigh": "xhigh",
		"claude-opus-5-5-low":   "low",
	}
	for model, want := range cases {
		if got := effortFromAgyModel(model, ""); got != want {
			t.Fatalf("%s got %q want %q", model, got, want)
		}
	}
	if got := effortFromAgyModel("plain-model", "max"); got != "max" {
		t.Fatalf("fallback got %q", got)
	}
}

func TestAIControlIdentityNeverExposesTranscriptPath(t *testing.T) {
	result := map[string]any{}
	addAIControlIdentity(result, "terminal-a", "/workspace/a", "/root/.codex/sessions/record-a.jsonl")
	if result["sessionId"] != "terminal-a" || result["directory"] != "/workspace/a" || result["record"] != "record-a.jsonl" {
		t.Fatalf("identity=%v", result)
	}
	addAIControlIdentity(result, "terminal-a", "/workspace/a", "")
	if result["record"] != "" {
		t.Fatalf("pending record=%v", result["record"])
	}
}

func TestCodexLiveModelComesFromImmediateTerminalStatus(t *testing.T) {
	models := []map[string]any{
		{"id": "gpt-6-sol", "name": "GPT-6-Sol"},
		{"id": "gpt-6.1-sol", "name": "GPT-6.1-Sol"},
	}
	cases := []struct {
		name, screen, model, effort string
	}{
		{
			name: "model change acknowledgement",
			screen: "• Model changed to gpt-6.1-sol medium for this session only\n" +
				"GPT-6.1-Sol medium fast · ~ · task",
			model: "gpt-6.1-sol", effort: "medium",
		},
		{
			name:   "live footer without command output",
			screen: "old response\nGPT-6.1-Sol high fast · /workspace · waiting",
			model:  "gpt-6.1-sol", effort: "high",
		},
		{
			name:   "task prose cannot become a model",
			screen: "Claude and Gemini were mentioned in the answer\n · status",
			model:  "", effort: "",
		},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			model, effort := codexSelectionFromTerminalScreen(item.screen, models)
			if model != item.model || effort != item.effort {
				t.Fatalf("model=%q effort=%q want %q/%q", model, effort, item.model, item.effort)
			}
		})
	}
}
