package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGeneralChatStreamsReasoningWithoutTools(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		if _, ok := body["tools"]; ok {
			t.Error("general chat sent SSH tools")
		}
		messages := body["messages"].([]any)
		content := messages[1].(map[string]any)["content"].([]any)
		if content[1].(map[string]any)["type"] != "image_url" {
			t.Error("image lost")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"thinking\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"answer\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"total_tokens\":12}}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	manager := NewManager(nil, AIConfig{BaseURL: server.URL, Model: "vision"})
	var got GeneralDelta
	err := manager.GeneralChatStream(context.Background(), []GeneralMessage{{Role: "user", Content: []map[string]any{{"type": "text", "text": "describe"}, {"type": "image_url", "image_url": map[string]string{"url": "data:image/png;base64,eA=="}}}}}, ChatOptions{}, func(d GeneralDelta) error {
		got.Content += d.Content
		got.Reasoning += d.Reasoning
		got.TotalTokens += d.TotalTokens
		return nil
	})
	if err != nil || got.Content != "answer" || got.Reasoning != "thinking" || got.TotalTokens != 12 {
		t.Fatalf("delta=%+v err=%v", got, err)
	}
}
func TestGeneralChatRejectsTruncatedOrErrorStream(t *testing.T) {
	for _, body := range []string{"data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n", "data: {\"error\":{\"message\":\"upstream failed\"}}\n\n"} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, body)
		}))
		manager := NewManager(nil, AIConfig{BaseURL: server.URL, Model: "test"})
		err := manager.GeneralChatStream(context.Background(), []GeneralMessage{{Role: "user", Content: "hello"}}, ChatOptions{}, func(GeneralDelta) error { return nil })
		server.Close()
		if err == nil {
			t.Fatal("accepted incomplete or failed stream")
		}
	}
}
