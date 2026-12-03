package api

import (
	"reflect"
	"testing"
)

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
