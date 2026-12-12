package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestChatReturnsCommandProposal(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Fatalf("unexpected model request: %s %s", r.URL.Path, r.Header.Get("Authorization"))
		}
		var request struct {
			Model           string `json:"model"`
			ReasoningEffort string `json:"reasoning_effort"`
			Messages        []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request.Model != "test-model" || request.ReasoningEffort != "high" {
			t.Fatalf("unexpected chat options: %#v", request)
		}
		if len(request.Messages) == 0 || !strings.Contains(request.Messages[0].Content, "Call run_ssh_command directly without first asking the user to approve") {
			t.Fatalf("system prompt does not suppress duplicate approval narration: %#v", request.Messages)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"我需要先查看磁盘。","tool_calls":[{"id":"call-1","type":"function","function":{"name":"run_ssh_command","arguments":"{\"command\":\"df -h\",\"reason\":\"查看磁盘空间\"}"}}]}}],"usage":{"prompt_tokens":123,"completion_tokens":45,"total_tokens":168}}`)
	}))
	defer server.Close()
	manager := NewManager(nil, AIConfig{BaseURL: server.URL, APIKey: "test-key", Model: "test-model"})
	result, err := manager.Chat(context.Background(), []ChatMessage{{Role: "user", Content: "检查磁盘"}}, "server-1 linux amd64", ChatOptions{ReasoningEffort: "high"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Model != "test-model" || result.TotalTokens != 168 || result.Message != "我需要先查看磁盘。" || len(result.Commands) != 1 || result.Commands[0].Command != "df -h" || result.Commands[0].RequiresApproval {
		t.Fatalf("unexpected chat result: %#v", result)
	}
}

func TestModelReasoningEffortsRequireProviderMetadata(t *testing.T) {
	if got := modelReasoningEfforts(map[string]any{"id": "plain"}); len(got) != 0 {
		t.Fatalf("plain model invented reasoning efforts: %v", got)
	}
	got := modelReasoningEfforts(map[string]any{
		"supported_reasoning_efforts": []any{"low", "HIGH", "invalid", "high"},
	})
	if strings.Join(got, ",") != "low,high" {
		t.Fatalf("reasoning efforts=%v, want low,high", got)
	}
}

func TestChatStreamReturnsDeltasAndReassemblesToolCalls(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Stream bool `json:"stream"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if !request.Stream {
			t.Fatalf("stream options=%+v", request)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"正在\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"检查\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call-1\",\"function\":{\"name\":\"run_ssh_command\",\"arguments\":\"{\\\"command\\\":\\\"df \"}}]}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"-h\\\",\\\"reason\\\":\\\"查看磁盘\\\"}\"}}]}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5,\"total_tokens\":15}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	manager := NewManager(nil, AIConfig{BaseURL: server.URL, Model: "stream-model"})
	var deltas strings.Builder
	result, err := manager.ChatStream(context.Background(), []ChatMessage{{Role: "user", Content: "检查磁盘"}}, "server", func(delta string) error {
		deltas.WriteString(delta)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if deltas.String() != "正在检查" || result.Message != "正在检查" || result.TotalTokens != 15 || len(result.Commands) != 1 || result.Commands[0].Command != "df -h" || result.Commands[0].RequiresApproval {
		t.Fatalf("deltas=%q result=%+v", deltas.String(), result)
	}
}

func TestChatStreamFallsBackToJSONResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"完成"}}],"usage":{"total_tokens":7}}`)
	}))
	defer server.Close()
	manager := NewManager(nil, AIConfig{BaseURL: server.URL, Model: "json-model"})
	var delta string
	result, err := manager.ChatStream(context.Background(), []ChatMessage{{Role: "user", Content: "hello"}}, "server", func(value string) error {
		delta += value
		return nil
	})
	if err != nil || delta != "完成" || result.Message != "完成" || result.TotalTokens != 7 {
		t.Fatalf("delta=%q result=%+v err=%v", delta, result, err)
	}
}

func TestModelsReturnsContextMetadata(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Fatalf("unexpected model list request: %s %s", r.URL.Path, r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"model-a","owned_by":"local","context_window":131072},{"id":"model-a"},{"id":"model-b","max_model_len":"32768"}]}`)
	}))
	defer server.Close()
	manager := NewManager(nil, AIConfig{BaseURL: server.URL, APIKey: "test-key", Model: "model-a"})
	models, err := manager.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 || models[0].ID != "model-a" || models[0].ContextWindow != 131072 || models[1].ContextWindow != 32768 {
		t.Fatalf("unexpected model metadata: %#v", models)
	}
}

func TestChatRequiresConfiguration(t *testing.T) {
	manager := NewManager(nil, AIConfig{})
	if _, err := manager.Chat(context.Background(), []ChatMessage{{Role: "user", Content: "hello"}}, "test host"); err == nil {
		t.Fatal("expected missing model configuration error")
	}
}

func TestChatNormalizesReusableHistory(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Messages []ChatMessage `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if len(request.Messages) != 4 {
			t.Fatalf("normalized messages=%#v", request.Messages)
		}
		for index, message := range request.Messages {
			if index > 0 && (message.Role != "user" && message.Role != "assistant") {
				t.Fatalf("invalid role at %d: %#v", index, message)
			}
			if !utf8.ValidString(message.Content) || len(message.Content) > maxAgentMessageBytes {
				t.Fatalf("invalid content at %d: bytes=%d", index, len(message.Content))
			}
		}
		if request.Messages[1].Role != "user" || request.Messages[2].Role != "assistant" || request.Messages[3].Role != "user" {
			t.Fatalf("roles=%#v", request.Messages)
		}
		if !strings.Contains(request.Messages[1].Content, "最新任务") || !strings.Contains(request.Messages[1].Content, "已截断") {
			t.Fatalf("oversized message lost its trailing instruction: %q", request.Messages[1].Content)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer server.Close()

	manager := NewManager(nil, AIConfig{BaseURL: server.URL, Model: "test-model"})
	history := []ChatMessage{
		{Role: "assistant", Content: "stale leading response"},
		{Role: "user", Content: "   "},
		{Role: "system", Content: "unsupported nested system message"},
		{Role: "user", Content: "检查旧配置。\n" + strings.Repeat("日志内容", 9000) + "\n最新任务"},
		{Role: "assistant", Content: "旧回答"},
		{Role: "user", Content: "继续处理"},
	}
	result, err := manager.Chat(context.Background(), history, "test host")
	if err != nil || result.Message != "ok" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestTaskControlToolsAndPinnedGoal(t *testing.T) {
	request, _, err := chatRequest(context.Background(), AIConfig{BaseURL: "https://example.invalid", Model: "model"}, []ChatMessage{{Role: "user", Content: "recent result"}}, "host", false, ChatOptions{TaskGoal: "original goal"})
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Messages []ChatMessage `json:"messages"`
		Tools    []struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tools"`
	}
	if err = json.NewDecoder(request.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body.Messages[0].Content, "original goal") || len(body.Tools) != 3 || body.Tools[1].Function.Name != "finish_task" || body.Tools[2].Function.Name != "ask_user" {
		t.Fatalf("request=%+v", body)
	}
	result, err := finishChatResponse("", []modelToolCall{{Name: "finish_task", Arguments: `{"message":"已完成","verification":"检查服务返回 healthy"}`}}, "model", chatUsage{})
	if err != nil || result.Task == nil || result.Task.State != "completed" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if _, err = finishChatResponse("", []modelToolCall{{Name: "finish_task", Arguments: `{"message":"完成"}`}}, "model", chatUsage{}); err == nil {
		t.Fatal("accepted finish without verification")
	}
	if _, err = finishChatResponse("", []modelToolCall{{Name: "finish_task", Arguments: `{"message":"完成","verification":"checked"}`}, {Name: "run_ssh_command", Arguments: `{"command":"pwd"}`}}, "model", chatUsage{}); err == nil {
		t.Fatal("accepted finish with outstanding commands")
	}
}

func TestInterruptedStreamDoesNotFinishTaskOrExecutePartialCommands(t *testing.T) {
	input := `data: {"choices":[{"delta":{"content":"接下来检查"}}]}` + "\n\n"
	if _, err := decodeChatStream(strings.NewReader(input), "model", nil); err == nil {
		t.Fatal("accepted a stream without a completion marker")
	}
	input += `data: {"choices":[{"finish_reason":"stop","delta":{}}]}` + "\n\n"
	if _, err := decodeChatStream(strings.NewReader(input), "model", nil); err != nil {
		t.Fatalf("provider finish_reason should terminate stream: %v", err)
	}
}
