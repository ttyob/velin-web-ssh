package api

import (
	"math"
	"strings"
	"testing"
)

func TestParseCodexSessionUsage(t *testing.T) {
	jsonl := strings.Join([]string{
		`{"type":"turn_context","payload":{"model":"gpt-5.4","effort":"high"}}`,
		`{"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":100000,"cached_input_tokens":20000,"cache_write_input_tokens":0,"output_tokens":5000,"reasoning_output_tokens":1000,"total_tokens":105000}}}}`,
	}, "\n")

	got := parseAISessionUsage(strings.NewReader(jsonl), "codex")
	if got.TotalTokens != 105000 || got.InputTokens != 100000 || got.CachedTokens != 20000 || got.OutputTokens != 5000 || got.ReasoningTokens != 1000 {
		t.Fatalf("unexpected codex tokens: %+v", got)
	}
	if !got.CostKnown || got.Currency != "USD" || !got.Estimated {
		t.Fatalf("expected estimated USD cost, got %+v", got)
	}
	// uncached 80k * 1.25/M = 0.10, cached 20k * 0.125/M = 0.0025, output 5k * 10/M = 0.05 => 0.1525
	if math.Abs(got.Cost-0.1525) > 1e-6 {
		t.Fatalf("expected cost 0.1525, got %v", got.Cost)
	}
}

func TestParseClaudeSessionUsageDeduplicatesByMessageID(t *testing.T) {
	jsonl := strings.Join([]string{
		`{"type":"assistant","uuid":"u1","message":{"id":"msg_1","model":"claude-sonnet-4-5","usage":{"input_tokens":1000,"cache_creation_input_tokens":500,"cache_read_input_tokens":2000,"output_tokens":100}}}`,
		`{"type":"assistant","uuid":"u2","message":{"id":"msg_1","model":"claude-sonnet-4-5","usage":{"input_tokens":1000,"cache_creation_input_tokens":500,"cache_read_input_tokens":2000,"output_tokens":250}}}`,
		`{"type":"assistant","uuid":"u3","message":{"id":"msg_2","model":"claude-sonnet-4-5","usage":{"input_tokens":2000,"cache_creation_input_tokens":0,"cache_read_input_tokens":3000,"output_tokens":500}}}`,
	}, "\n")

	got := parseAISessionUsage(strings.NewReader(jsonl), "claude")
	if got.InputTokens != 3000 || got.CacheWriteTokens != 500 || got.CachedTokens != 5000 || got.OutputTokens != 750 || got.TotalTokens != 9250 {
		t.Fatalf("unexpected claude usage: %+v", got)
	}
	if !got.CostKnown || got.Currency != "USD" {
		t.Fatalf("expected USD cost, got %+v", got)
	}
}

func TestParseAgySessionUsage(t *testing.T) {
	jsonl := strings.Join([]string{
		`{"type":"PLANNER_RESPONSE","step_index":1,"model":"gemini-4-neon-medium","input_tokens":10000,"cache_read_tokens":5000,"output_tokens":500}`,
		`{"type":"PLANNER_RESPONSE","step_index":2,"model":"gemini-4-neon-medium","input_tokens":20000,"cache_read_tokens":10000,"output_tokens":1000}`,
	}, "\n")

	got := parseAISessionUsage(strings.NewReader(jsonl), "agy")
	if got.InputTokens != 30000 || got.CachedTokens != 15000 || got.OutputTokens != 1500 || got.TotalTokens != 46500 {
		t.Fatalf("unexpected agy usage: %+v", got)
	}
	if !got.CostKnown || got.Currency != "USD" {
		t.Fatalf("expected USD cost, got %+v", got)
	}
}

func TestSplitThinkingTags(t *testing.T) {
	think, ans := splitThinkingTags("<think>先分析一下原因</think>\n\n最终结论是 A。")
	if think != "先分析一下原因" || ans != "最终结论是 A。" {
		t.Fatalf("unexpected split: think=%q ans=%q", think, ans)
	}
	think2, ans2 := splitThinkingTags("<think>还在推理中...")
	if think2 != "还在推理中..." || ans2 != "" {
		t.Fatalf("expected unclosed think to be hidden from answer: think=%q ans=%q", think2, ans2)
	}
}
