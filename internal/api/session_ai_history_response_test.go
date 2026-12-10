package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
)

func TestAITranscriptWindowReplacementAndTrueReset(t *testing.T) {
	initial := []aiTranscriptMessage{
		{ID: "u1", Role: "user", Content: "question one", SourceOffset: 10},
		{ID: "a1", Role: "assistant", Content: "answer one", SourceOffset: 30},
		{ID: "u2", Role: "user", Content: "question two", SourceOffset: 50},
	}
	rolled := append(append([]aiTranscriptMessage{}, initial[1:]...), aiTranscriptMessage{
		ID: "a2", Role: "assistant", Content: "answer two", SourceOffset: 70,
	})
	for _, item := range []struct {
		name, generation, record, scope string
		messages                        []aiTranscriptMessage
		start                           int64
		changed, replace                bool
	}{
		{"unchanged", "g1", "session.jsonl", "", initial, 10, false, false},
		{"rolling bounded window", "g1", "session.jsonl", "window", rolled, 30, true, true},
		{"startup cache has generation but no acknowledgement", "g1", "", "window", rolled, 30, true, true},
		{"same content rewritten source", "g2", "session.jsonl", "all", initial, 10, true, true},
		{"record switched", "g1", "other.jsonl", "all", initial, 10, true, true},
		{"unknown initial generation", "", "session.jsonl", "all", initial, 10, true, true},
		{"empty covered range", "g1", "session.jsonl", "window", nil, 60, true, true},
	} {
		t.Run(item.name, func(t *testing.T) {
			query := url.Values{"since": {transcriptSignature(initial)}, "after": {"u2"},
				"record": {item.record}, "generation": {item.generation}}
			r := httptest.NewRequest(http.MethodGet, "/stream?"+query.Encode(), nil)
			w := httptest.NewRecorder()
			// g2 in the request represents the old client generation. Current
			// source remains g1, so even identical content requires a reset.
			snapshot := aiTranscriptSnapshot{Path: "/project/session.jsonl", Messages: item.messages,
				Generation: "g1", WindowStart: item.start, Before: "opaque-before", HasMore: true, CatchingUp: true}
			writeAITranscriptStream(w, r, item.messages, snapshot.Path, map[string]any{}, snapshot)
			var response struct {
				Changed        bool                  `json:"changed"`
				Replace        bool                  `json:"replace"`
				ReplaceScope   string                `json:"replaceScope"`
				Generation     string                `json:"generation"`
				WindowStart    int64                 `json:"windowStart"`
				HistoryCursor  string                `json:"historyCursor"`
				HasMoreHistory bool                  `json:"hasMoreHistory"`
				CatchingUp     bool                  `json:"catchingUp"`
				Messages       []aiTranscriptMessage `json:"messages"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if response.Changed != item.changed || response.Replace != item.replace || response.ReplaceScope != item.scope ||
				response.Generation != "g1" || response.WindowStart != item.start || response.HistoryCursor != "opaque-before" ||
				!response.HasMoreHistory || !response.CatchingUp {
				t.Fatalf("unexpected window contract: %s", w.Body.String())
			}
			if item.changed && response.Messages == nil {
				t.Fatal("an empty replacement must send [] rather than null")
			}
		})
	}
}

func TestAITranscriptSnapshotDoesNotAcknowledgeLaterAppend(t *testing.T) {
	client, home := transcriptTestClient(t)
	name := historyFixture(t, home, "read-watermark", historyUser(t, "first"))
	snapshot := historySnapshot(t, client, name, t.Name())
	observed, err := os.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.sourceSize != observed.Size() || snapshot.sourceModified == 0 {
		t.Fatal("snapshot omitted the file version observed by its reader")
	}

	// This record lands after the snapshot but before the WebSocket's next poll.
	// A fresh Stat must not be used to acknowledge it on the previous frame.
	appendRawTranscript(t, name, []string{historyAnswer("later", "arrived during send")})
	latest, err := os.Stat(name)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.sourceSize >= latest.Size() {
		t.Fatal("the previous snapshot acknowledged an unread append")
	}
	next := historySnapshot(t, client, name, t.Name())
	if next.sourceSize != latest.Size() || len(next.Messages) != 2 || next.Messages[1].Content != "arrived during send" {
		t.Fatalf("next snapshot lost the appended record: %+v", next)
	}
}

func TestAITranscriptSourceOffsetCorrectionInvalidatesSignature(t *testing.T) {
	messages := []aiTranscriptMessage{{ID: "same", Role: "assistant", Content: "same", SourceOffset: 20}}
	signature := transcriptSignature(messages)
	messages[0].SourceOffset = 30
	if signature == transcriptSignature(messages) {
		t.Fatal("source position change was not delivered")
	}
}

func TestAIHistoryEmptyPageKeepsCursorAndSource(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/stream?before=previous", nil)
	writeAITranscriptHistoryPage(w, r, aiTranscriptSnapshot{Path: "/private/session.jsonl", Generation: "g1",
		WindowStart: 100, Before: "next-earlier", HasMore: true})
	var response map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["generation"] != "g1" || response["record"] != "session.jsonl" || response["historyCursor"] != "next-earlier" || response["hasMoreHistory"] != true {
		t.Fatalf("empty reasoning page lost its cursor: %s", w.Body.String())
	}
	if messages, ok := response["messages"].([]any); !ok || len(messages) != 0 {
		t.Fatalf("messages=%v", response["messages"])
	}
	if _, exists := response["signature"]; exists {
		t.Fatal("history pages must not change the live stream acknowledgement")
	}
}

func TestAIHistoryRejectsChangedSourceAndPendingCLI(t *testing.T) {
	snapshot := aiTranscriptSnapshot{Path: "/project/session.jsonl", Generation: "current"}
	for _, query := range []string{"generation=old", "record=other.jsonl", "record=..%2Fsession.jsonl"} {
		r := httptest.NewRequest(http.MethodGet, "/stream?"+query, nil)
		if aiHistorySourceMatches(r, snapshot) {
			t.Fatalf("accepted stale source %s", query)
		}
	}
	r := httptest.NewRequest(http.MethodGet, "/stream?generation=current&record=session.jsonl", nil)
	if !aiHistorySourceMatches(r, snapshot) {
		t.Fatal("current source rejected")
	}
	w := httptest.NewRecorder()
	writeAIPendingStreamOrHistoryReset(w, httptest.NewRequest(http.MethodGet, "/stream?before=old", nil), "claude", "Claude Code", "/project")
	if w.Code != http.StatusConflict {
		t.Fatalf("history pending status=%d body=%s", w.Code, w.Body.String())
	}
}
