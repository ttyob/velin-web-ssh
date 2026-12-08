package api

import (
	"strings"
	"testing"
)

func TestExtractAILiveDraftCodexStreaming(t *testing.T) {
	screen := strings.Join([]string{
		"╭──────────────────────────────────────────────╮",
		"│ >_ OpenAI Codex (v0.174.0)                   │",
		"╰──────────────────────────────────────────────╯",
		"",
		"› 帮我解释一下 Go 的 context 包",
		"",
		"• Ran rg context internal/",
		"  └ 12 matches",
		"",
		"• Go 的 `context` 包主要用于在 goroutine 之间传递：",
		"  1. 取消信号（Cancel）",
		"  2. 超时与截止时间（Timeout / Deadline）",
		"",
		"• Working (4s • esc to interrupt)",
		"────────────────────────────────────────────────",
		"› Ask Codex anything",
		"  gpt-5.4 high · 88% context left · ~/project",
	}, "\n")

	messages := []aiTranscriptMessage{
		{ID: "u1", Role: "user", Content: "帮我解释一下 Go 的 context 包"},
	}

	got := extractAILiveDraft("codex", screen, messages)
	want := "Go 的 `context` 包主要用于在 goroutine 之间传递：\n  1. 取消信号（Cancel）\n  2. 超时与截止时间（Timeout / Deadline）"
	if got != want {
		t.Fatalf("unexpected codex draft:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestExtractAILiveDraftDoesNotEchoPreviousTurn(t *testing.T) {
	screen := strings.Join([]string{
		"› 第一轮问题",
		"",
		"• 第一轮的完整回答内容。",
		"",
		"› 第二轮问题",
		"",
		"⠋ Thinking... (2s • esc to interrupt)",
		"────────────────────────────────────────────────",
		"❯ ",
		"  ? for shortcuts · esc to interrupt",
	}, "\n")

	messages := []aiTranscriptMessage{
		{ID: "u1", Role: "user", Content: "第一轮问题"},
		{ID: "a1", Role: "assistant", Content: "第一轮的完整回答内容。"},
		{ID: "u2", Role: "user", Content: "第二轮问题"},
	}

	if got := extractAILiveDraft("claude", screen, messages); got != "" {
		t.Fatalf("expected empty draft while only spinner is visible, got %q", got)
	}
}

func TestExtractAILiveDraftIgnoresConfirmationDialog(t *testing.T) {
	screen := strings.Join([]string{
		"Would you like to run the following command?",
		"  rm -rf /tmp/demo",
		"1. Yes, allow once",
		"2. No, deny",
		"Press Enter to confirm or Esc to cancel",
	}, "\n")

	messages := []aiTranscriptMessage{
		{ID: "u1", Role: "user", Content: "清理临时目录"},
	}

	if got := extractAILiveDraft("codex", screen, messages); got != "" {
		t.Fatalf("expected empty draft when confirmation dialog is active, got %q", got)
	}
}

func TestExtractAILiveDraftClaudeAfterPersistedToolStep(t *testing.T) {
	screen := strings.Join([]string{
		"❯ 检查配置",
		"⏺ 我先查看一下配置文件。",
		"⏺ Read(config.yaml)",
		"  ⎿ Read 42 lines",
		"⏺ 配置中发现两个问题：",
		"  - 端口未配置",
		"  - 超时时间偏短",
		"✻ Clanking… (esc to interrupt)",
		"──────────────────────────",
		"❯ ",
		"  shift+tab to cycle · esc to interrupt",
	}, "\n")

	messages := []aiTranscriptMessage{
		{ID: "u1", Role: "user", Content: "检查配置"},
		{ID: "a1", Role: "assistant", Content: "我先查看一下配置文件。"},
	}

	got := extractAILiveDraft("claude", screen, messages)
	want := "配置中发现两个问题：\n  - 端口未配置\n  - 超时时间偏短"
	if got != want {
		t.Fatalf("unexpected claude draft:\ngot:\n%q\nwant:\n%q", got, want)
	}
}

func TestExtractAILiveDraftDoesNotDuplicateAlreadyPersistedReply(t *testing.T) {
	screen := strings.Join([]string{
		"› 你好",
		"✦ 你好，有什么可以帮你的？",
		"──────────────────────────",
		"> ",
	}, "\n")

	messages := []aiTranscriptMessage{
		{ID: "u1", Role: "user", Content: "你好"},
		{ID: "a1", Role: "assistant", Content: "你好，有什么可以帮你的？"},
	}

	if got := extractAILiveDraft("agy", screen, messages); got != "" {
		t.Fatalf("expected empty draft when reply is already persisted, got %q", got)
	}
}
