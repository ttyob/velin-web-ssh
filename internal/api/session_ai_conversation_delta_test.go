package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestAITranscriptStreamHTTPDeltaPrefixAndRoleChanges(t *testing.T) {
	// Two rounds intentionally repeat both prompts and replies. Neither user
	// messages nor task_complete records have source IDs or turn IDs.
	lines := []string{
		transcriptRecordJSON(t, codexUserTranscriptRecord("t0", "", "", "继续")),
		`{"type":"event_msg","timestamp":"t0","payload":{"type":"task_complete","last_agent_message":"完成"}}`,
		transcriptRecordJSON(t, codexUserTranscriptRecord("t1", "", "", "继续")),
		`{"type":"event_msg","timestamp":"t1","payload":{"type":"task_complete","last_agent_message":"完成"}}`,
	}
	all, err := parseAITranscript(strings.NewReader(strings.Join(lines, "\n")+"\n"), "codex", 100, 1<<20)
	if err != nil || len(all) != 4 {
		t.Fatalf("transcript=%+v err=%v", all, err)
	}
	if all[0].ID == all[2].ID || all[1].ID == all[3].ID {
		t.Fatalf("rounds share IDs: %+v", all)
	}
	initial := all[:2]
	since := transcriptSignature(initial)
	cursor := initial[1].ID
	withChange := func(index int, role, content string) []aiTranscriptMessage {
		messages := append([]aiTranscriptMessage{}, initial...)
		if role != "" {
			messages[index].Role = role
		}
		if content != "" {
			messages[index].Content = content
		}
		return messages
	}
	rolePrefix := withChange(0, "assistant", "")
	roleCursor := withChange(1, "user", "")
	rewritten := withChange(0, "", "edited")
	for _, test := range []struct {
		name, record, after string
		current, want       []aiTranscriptMessage
		changed, replace    bool
	}{
		{"unchanged", "session.jsonl", cursor, initial, nil, false, false},
		{"same text next round", "session.jsonl", cursor, all, all[1:], true, false},
		{"role corrected before cursor", "session.jsonl", cursor, rolePrefix, rolePrefix, true, true},
		{"role corrected at cursor", "session.jsonl", cursor, roleCursor, roleCursor, true, true},
		{"earlier text corrected", "session.jsonl", cursor, rewritten, rewritten, true, true},
		{"earlier message removed", "session.jsonl", cursor, all[1:], all[1:], true, true},
		{"cursor expired", "session.jsonl", cursor, all[2:], all[2:], true, true},
		{"missing cursor", "session.jsonl", "", all, all, true, true},
		{"record changed same content", "other.jsonl", cursor, initial, initial, true, true},
		{"empty replacement", "session.jsonl", cursor, []aiTranscriptMessage{}, []aiTranscriptMessage{}, true, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			query := url.Values{"record": {test.record}, "after": {test.after}, "since": {since}}
			request := httptest.NewRequest(http.MethodGet, "/ai-conversation/stream?"+query.Encode(), nil)
			recorder := httptest.NewRecorder()
			// This is the response writer used by sessionAIConversationStream;
			// no foreground process, SSH connection or database is needed.
			http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeAITranscriptStream(w, r, test.current, "/project/session.jsonl", map[string]any{"cli": "codex"})
			}).ServeHTTP(recorder, request)
			if recorder.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", recorder.Code, recorder.Body.String())
			}
			var response struct {
				Changed   bool                  `json:"changed"`
				Replace   bool                  `json:"replace"`
				Signature string                `json:"signature"`
				Record    string                `json:"record"`
				Count     int                   `json:"count"`
				Messages  []aiTranscriptMessage `json:"messages"`
			}
			if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
				t.Fatal(err)
			}
			if response.Changed != test.changed || response.Replace != test.replace || response.Count != len(test.current) ||
				response.Record != "session.jsonl" || response.Signature != transcriptSignature(test.current) || !reflect.DeepEqual(response.Messages, test.want) {
				t.Fatalf("unexpected HTTP delta: %s", recorder.Body.String())
			}
			if !test.changed && strings.Contains(recorder.Body.String(), `"messages"`) {
				t.Fatal("unchanged response resent transcript")
			}
		})
	}
}

func TestAITranscriptCanAppendRequiresUnchangedCursorPrefix(t *testing.T) {
	initial := []aiTranscriptMessage{{ID: "user", Role: "user", Content: "question"}, {ID: "answer", Role: "assistant", Content: "answer"}}
	current := append(append([]aiTranscriptMessage{}, initial...), aiTranscriptMessage{ID: "next", Role: "user", Content: "next question"})
	since := transcriptSignature(initial)
	for _, test := range []struct {
		name               string
		after, since       string
		sameRecord, append bool
	}{
		{"append", "answer", since, true, true},
		{"missing cursor", "gone", since, true, false},
		{"missing signature", "answer", "", true, false},
		{"missing cursor parameter", "", since, true, false},
		{"changed record identical content", "answer", since, false, false},
		{"bad signature", "answer", "stale", true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			canAppend := aiTranscriptCanAppend(current, test.after, test.since, test.sameRecord)
			if canAppend != test.append {
				t.Fatalf("canAppend=%v want=%v", canAppend, test.append)
			}
			want := current
			if test.append {
				want = current[1:]
			}
			if got := aiTranscriptDelta(current, test.after, test.since, test.sameRecord); !reflect.DeepEqual(got, want) {
				t.Fatalf("delta=%+v want=%+v", got, want)
			}
		})
	}
	for _, mutate := range []func([]aiTranscriptMessage){
		func(m []aiTranscriptMessage) { m[0].Content = "edited" },
		func(m []aiTranscriptMessage) { m[1].Tokens++ },
		func(m []aiTranscriptMessage) { m[1].Model = "other" },
		func(m []aiTranscriptMessage) { m[0].Role = "assistant" },
		func(m []aiTranscriptMessage) { m[1].Role = "user" },
	} {
		changed := append([]aiTranscriptMessage{}, current...)
		mutate(changed)
		if aiTranscriptCanAppend(changed, "answer", since, true) {
			t.Fatal("rewritten prefix was allowed to append")
		}
		if got := aiTranscriptDelta(changed, "answer", since, true); !reflect.DeepEqual(got, changed) {
			t.Fatal("rewrite did not return full replacement")
		}
	}
}

func TestAITranscriptCommentaryReclassificationRequiresReplacement(t *testing.T) {
	first := activityJSONL(
		`{"type":"user","uuid":"u","message":{"content":"question"}}`,
		`{"type":"assistant","uuid":"progress","message":{"id":"stream","content":"working"}}`,
	)
	oldBundle := parseAITranscriptActivityBundle(first, "claude")
	messages := []aiTranscriptMessage{{ID: "claude:u", Role: "user", Content: "question"}, {ID: "claude:progress", Role: "assistant", Content: "working"}}
	initial := filterFinalAITranscriptMessages(messages, oldBundle)
	if len(initial) != 2 {
		t.Fatal("legacy unknown answer should initially be retained")
	}
	since := transcriptSignature(initial)
	later := append(first, activityJSONL(
		`{"type":"assistant","uuid":"tool","message":{"id":"stream","stop_reason":"tool_use","content":[{"type":"tool_use","id":"c","name":"Read"}]}}`,
		`{"type":"assistant","uuid":"final","message":{"stop_reason":"end_turn","content":"done"}}`,
	)...)
	newBundle := parseAITranscriptActivityBundle(later, "claude")
	messages = append(messages, aiTranscriptMessage{ID: "claude:final", Role: "assistant", Content: "done"})
	current := filterFinalAITranscriptMessages(messages, newBundle)
	if len(current) != 2 || current[1].ID != "claude:final" {
		t.Fatalf("final-only history=%+v", current)
	}
	// Cursor removed by classification: client must delete the old progress row.
	if aiTranscriptCanAppend(current, "claude:progress", since, true) {
		t.Fatal("removed cursor allowed an additive merge")
	}
	if got := aiTranscriptDelta(current, "claude:progress", since, true); !reflect.DeepEqual(got, current) {
		t.Fatalf("replacement=%+v", got)
	}
	// A surviving cursor does not make an earlier filtered prefix safe either.
	oldWithCursor := append(append([]aiTranscriptMessage{}, initial...), aiTranscriptMessage{ID: "claude:final", Role: "assistant", Content: "done"})
	if aiTranscriptCanAppend(current, "claude:final", transcriptSignature(oldWithCursor), true) {
		t.Fatal("surviving cursor hid an earlier deletion")
	}
}

func TestAITranscriptDeltaEmptyAndDifferentRecordReplace(t *testing.T) {
	messages := []aiTranscriptMessage{{ID: "same", Role: "assistant", Content: "same"}}
	since := transcriptSignature(messages)
	if aiTranscriptCanAppend(messages, "same", since, false) {
		t.Fatal("different record must replace even with identical signature")
	}
	if got := aiTranscriptDelta(messages, "same", since, false); !reflect.DeepEqual(got, messages) {
		t.Fatal("record switch lost full history")
	}
	empty := []aiTranscriptMessage{}
	if aiTranscriptCanAppend(empty, "same", since, true) {
		t.Fatal("empty history must replace stale messages")
	}
	if got := aiTranscriptDelta(empty, "same", since, true); got == nil || len(got) != 0 {
		t.Fatalf("empty replacement=%+v", got)
	}
}
