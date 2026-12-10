package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func aiWSStreamTestPayload(messages []aiTranscriptMessage, replace bool) map[string]any {
	return map[string]any{
		"type": "stream", "changed": true, "replace": replace, "pending": false,
		"signature": transcriptSignature(messages), "record": "session.jsonl",
		"cli": "claude", "label": "Claude Code", "directory": "/project",
		"count": len(messages), "turnState": aiTurnIdle.String(), "activitySignature": "activity-version",
		"generation": "source-generation", "windowStart": int64(128), "replaceScope": "window",
		"historyCursor": "older-page", "hasMoreHistory": true, "catchingUp": false,
		"messages": messages, "activity": []aiTranscriptActivity{{ID: "tool", Kind: "tool", Text: "Read"}},
	}
}

func assertAIWSUsageFrame(t *testing.T, frame, body map[string]any) {
	t.Helper()
	if frame["changed"] != false || frame["replace"] != false {
		t.Fatalf("usage frame changes the body: %+v", frame)
	}
	for _, key := range []string{"messages", "activity"} {
		if _, exists := frame[key]; exists {
			t.Fatalf("usage frame repeats %s: %+v", key, frame)
		}
	}
	if _, exists := frame["usage"]; !exists {
		t.Fatalf("missing usage: %+v", frame)
	}
	for key, value := range body {
		switch key {
		case "messages", "activity", "changed", "replace":
			continue
		}
		if !reflect.DeepEqual(frame[key], value) {
			t.Fatalf("usage frame changed %s: got=%+v want=%+v", key, frame[key], value)
		}
	}
}

func TestAIConversationWSBodyPrecedesBlockedUsage(t *testing.T) {
	payload := aiWSStreamTestPayload([]aiTranscriptMessage{{ID: "answer", Role: "assistant", Content: "done"}}, true)
	allowUsage := make(chan struct{})
	releaseUsage := sync.OnceFunc(func() { close(allowUsage) })
	done := make(chan error, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			done <- err
			return
		}
		defer conn.Close()
		_, err = writeAIConversationWSFrames(payload, true, nil, func() (aiSessionUsage, error) {
			// Only the test client receiving the body can unblock this read.
			<-allowUsage
			return aiSessionUsage{TotalTokens: 42}, nil
		}, conn.WriteJSON)
		done <- err
	}))
	defer server.Close()
	defer releaseUsage()

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	var body map[string]any
	if err := conn.ReadJSON(&body); err != nil {
		t.Fatalf("body was blocked by usage: %v", err)
	}
	if body["changed"] != true || body["replace"] != true || len(body["messages"].([]any)) != 1 || len(body["activity"].([]any)) != 1 {
		t.Fatalf("missing initial body/activity: %+v", body)
	}
	if _, exists := body["usage"]; exists {
		t.Fatalf("initial body waited for usage: %+v", body)
	}
	releaseUsage()
	var usageFrame map[string]any
	if err := conn.ReadJSON(&usageFrame); err != nil {
		t.Fatal(err)
	}
	assertAIWSUsageFrame(t, usageFrame, body)
	if usageFrame["usage"].(map[string]any)["totalTokens"] != float64(42) {
		t.Fatalf("usage=%+v", usageFrame["usage"])
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("frame writer did not finish")
	}
}

func TestAIConversationWSUsageDoesNotReplayDeltaOrReplacement(t *testing.T) {
	initial := []aiTranscriptMessage{{ID: "user", Role: "user", Content: "question"}, {ID: "answer", Role: "assistant", Content: "answer"}}
	appended := append(append([]aiTranscriptMessage{}, initial...), aiTranscriptMessage{ID: "next", Role: "user", Content: "next"})
	rewritten := append([]aiTranscriptMessage{}, initial...)
	rewritten[0].Content = "edited"
	for _, test := range []struct {
		name     string
		messages []aiTranscriptMessage
		replace  bool
	}{
		{"append", appended, false},
		{"rewritten prefix", rewritten, true},
		{"empty replacement", []aiTranscriptMessage{}, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			payload := aiWSStreamTestPayload(test.messages, test.replace)
			payload["messages"] = aiTranscriptDelta(test.messages, "answer", transcriptSignature(initial), true)
			var frames []map[string]any
			writeJSON := func(value any) error {
				frames = append(frames, value.(map[string]any))
				return nil
			}
			usage := aiSessionUsage{TotalTokens: 42}
			readUsage := func() (aiSessionUsage, error) { return usage, nil }
			lastUsage, err := writeAIConversationWSFrames(payload, true, nil, readUsage, writeJSON)
			if err != nil || lastUsage == nil || !lastUsage.equal(usage) || len(frames) != 2 {
				t.Fatalf("frames=%+v lastUsage=%+v err=%v", frames, lastUsage, err)
			}
			if frames[0]["replace"] != test.replace || frames[0]["changed"] != true || !reflect.DeepEqual(frames[0]["messages"], payload["messages"]) {
				t.Fatalf("body was mutated: %+v", frames[0])
			}
			assertAIWSUsageFrame(t, frames[1], payload)

			// A subsequent unchanged poll must not repeat either frame.
			_, err = writeAIConversationWSFrames(payload, false, lastUsage, readUsage, writeJSON)
			if err != nil || len(frames) != 2 {
				t.Fatalf("unchanged poll repeated frames: %+v err=%v", frames, err)
			}
			// A later usage-only change still carries no delta or activity.
			usage.TotalTokens++
			_, err = writeAIConversationWSFrames(payload, false, lastUsage, readUsage, writeJSON)
			if err != nil || len(frames) != 3 {
				t.Fatalf("usage-only poll frames=%+v err=%v", frames, err)
			}
			assertAIWSUsageFrame(t, frames[2], payload)
		})
	}
}

func TestAIConversationWSUsageReadFailurePreservesBodyAndUsage(t *testing.T) {
	for _, previous := range []*aiSessionUsage{nil, {TotalTokens: 41}} {
		payload := aiWSStreamTestPayload([]aiTranscriptMessage{{ID: "answer", Role: "assistant", Content: "done"}}, true)
		var frames []map[string]any
		writeJSON := func(value any) error {
			frames = append(frames, value.(map[string]any))
			return nil
		}
		lastUsage, err := writeAIConversationWSFrames(payload, true, previous, func() (aiSessionUsage, error) {
			if len(frames) != 1 {
				t.Fatal("usage read preceded body write")
			}
			return aiSessionUsage{}, errors.New("usage unavailable")
		}, writeJSON)
		if err != nil || lastUsage != previous || len(frames) != 1 || !reflect.DeepEqual(frames[0], payload) {
			t.Fatalf("usage failure changed displayed state: frames=%+v lastUsage=%+v err=%v", frames, lastUsage, err)
		}
		if _, exists := frames[0]["usage"]; exists {
			t.Fatal("usage failure sent zero usage")
		}
		// Recovery supplements the same body without sending it again.
		lastUsage, err = writeAIConversationWSFrames(payload, false, lastUsage, func() (aiSessionUsage, error) {
			return aiSessionUsage{TotalTokens: 42}, nil
		}, writeJSON)
		if err != nil || lastUsage == nil || lastUsage.TotalTokens != 42 || len(frames) != 2 {
			t.Fatalf("recovery frames=%+v lastUsage=%+v err=%v", frames, lastUsage, err)
		}
		assertAIWSUsageFrame(t, frames[1], payload)
	}
}

func TestAIConversationWSWriteFailureStopsAndPreservesUsage(t *testing.T) {
	for _, failAt := range []int{1, 2} {
		previous := &aiSessionUsage{TotalTokens: 41}
		writeErr := errors.New("connection closed")
		writes, reads := 0, 0
		lastUsage, err := writeAIConversationWSFrames(aiWSStreamTestPayload(nil, true), true, previous, func() (aiSessionUsage, error) {
			reads++
			return aiSessionUsage{TotalTokens: 42}, nil
		}, func(any) error {
			writes++
			if writes == failAt {
				return writeErr
			}
			return nil
		})
		if !errors.Is(err, writeErr) || writes != failAt || reads != failAt-1 || lastUsage != previous {
			t.Fatalf("failAt=%d writes=%d reads=%d lastUsage=%+v err=%v", failAt, writes, reads, lastUsage, err)
		}
	}
}
