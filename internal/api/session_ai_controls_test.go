package api

import (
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

func TestClaudeSettingsEffortPerModel(t *testing.T) {
	client, home := transcriptTestClient(t)
	name := filepath.Join(home, ".claude/settings.json")
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	body := `{"modelSettings":{"claude-sonnet-5-5":{"effortLevel":"high"},"claude-opus-5-5":{"effortLevel":"max"}}}`
	if err := os.WriteFile(name, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	if got := claudeSettingsEffort(client, home, "claude-sonnet-5-5"); got != "high" {
		t.Fatalf("per-model effort=%q", got)
	}
	if got := claudeSettingsEffort(client, home, "group/routed"); got != "" {
		t.Fatalf("unmatched effort=%q", got)
	}
	if err := os.WriteFile(name, []byte(`{"effortLevel":"low"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if got := claudeSettingsEffort(client, home, "sonnet"); got != "low" {
		t.Fatalf("top-level effort=%q", got)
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
