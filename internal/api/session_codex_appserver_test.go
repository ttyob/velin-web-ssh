package api

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/ttyob/velin-web-ssh/internal/codexapp"
)

type fakeCodexRPC struct {
	method  string
	params  any
	replies int
	err     error
}

func (f *fakeCodexRPC) Call(_ context.Context, method string, params any, _ any) error {
	f.method = method
	f.params = params
	return f.err
}
func (f *fakeCodexRPC) Reply(_ context.Context, _ json.RawMessage, _ any) error {
	f.replies++
	return f.err
}

func TestCodexTrialCommandsStayInSelectedThread(t *testing.T) {
	f := &fakeCodexRPC{}
	err := runCodexTrialCommand(context.Background(), f, "selected", codexTrialCommand{Type: "send", Text: " hello "}, nil)
	if err != nil || f.method != "turn/start" {
		t.Fatalf("send %v %s", err, f.method)
	}
	params := f.params.(map[string]any)
	if params["threadId"] != "selected" || params["input"].([]map[string]string)[0]["text"] != "hello" {
		t.Fatal(params)
	}
	if len(params) != 2 {
		t.Fatal("send changed sandbox, approval or model settings")
	}
	f.err = errors.New("uncertain transport")
	if err = runCodexTrialCommand(context.Background(), f, "selected", codexTrialCommand{Type: "send", Text: "hello"}, nil); err == nil {
		t.Fatal("uncertain send hidden")
	}
	for _, cmd := range []codexTrialCommand{{Type: "send", Text: " "}, {Type: "send", Text: "a\x00b"}, {Type: "interrupt"}, {Type: "arbitrary-rpc"}} {
		if runCodexTrialCommand(context.Background(), f, "selected", cmd, nil) == nil {
			t.Fatalf("accepted invalid command %+v", cmd)
		}
	}
}

func TestCodexTrialApprovalBoundToConnectionAndSupportedMethod(t *testing.T) {
	f := &fakeCodexRPC{}
	ctx := context.Background()
	pending := map[string]codexapp.Message{`"known"`: {ID: json.RawMessage(`"known"`), Method: "item/commandExecution/requestApproval"}, `1`: {ID: json.RawMessage(`1`), Method: "tool/requestUserInput"}}
	for _, cmd := range []codexTrialCommand{{Type: "approval", RequestID: `"other"`, Decision: "accept"}, {Type: "approval", RequestID: `1`, Decision: "accept"}, {Type: "approval", RequestID: `"known"`, Decision: "acceptForSession"}} {
		if runCodexTrialCommand(ctx, f, "selected", cmd, pending) == nil {
			t.Fatalf("accepted %+v", cmd)
		}
	}
	if f.replies != 0 {
		t.Fatal("unapproved reply sent")
	}
	cmd := codexTrialCommand{Type: "approval", RequestID: `"known"`, Decision: "decline"}
	if err := runCodexTrialCommand(ctx, f, "selected", cmd, pending); err != nil {
		t.Fatal(err)
	}
	if f.replies != 1 {
		t.Fatal(f.replies)
	}
	if runCodexTrialCommand(ctx, f, "selected", cmd, pending) == nil {
		t.Fatal("replayed consumed approval")
	}
}

func TestCodexEventsDoNotCrossThreads(t *testing.T) {
	for _, raw := range []string{`{"threadId":"other"}`, `{"thread":{"id":"other"}}`, `{}`, `null`, `invalid`} {
		if codexRequestInThread(codexapp.Message{Params: json.RawMessage(raw)}, "selected") {
			t.Fatal(raw)
		}
	}
	for _, raw := range []string{`{"threadId":"selected"}`, `{"thread":{"id":"selected"}}`} {
		if !codexRequestInThread(codexapp.Message{Params: json.RawMessage(raw)}, "selected") {
			t.Fatal(raw)
		}
	}
}

type fakeCodexHistory struct {
	calls    []string
	legacyID string
	firstErr error
}

func (f *fakeCodexHistory) CallAt(_ context.Context, method string, params any, result any) (uint64, error) {
	f.calls = append(f.calls, method)
	if params.(map[string]any)["threadId"] != "selected" {
		return 0, errors.New("thread changed")
	}
	if method == "thread/items/list" {
		return 1, f.firstErr
	}
	return 2, json.Unmarshal([]byte(`{"thread":{"id":"`+f.legacyID+`","turns":[{"id":"turn","items":[{"id":"message","type":"agentMessage","text":"hello"}]}]}}`), result)
}

func TestCodexLegacyHistoryFallbackRequiresExplicitUnsupportedError(t *testing.T) {
	ctx := context.Background()
	f := &fakeCodexHistory{legacyID: "selected", firstErr: &codexapp.RPCError{Code: -32601, Message: "not supported"}}
	page, seq, err := readCodexItems(ctx, f, "selected", "")
	if err != nil || seq != 2 || len(page.Data) != 1 || len(f.calls) != 2 {
		t.Fatalf("page=%+v seq=%d err=%v calls=%v", page, seq, err, f.calls)
	}
	f.legacyID = "other"
	if _, _, err = readCodexItems(ctx, f, "selected", ""); err == nil {
		t.Fatal("accepted a different legacy thread")
	}
	f.calls = nil
	f.firstErr = errors.New("connection lost")
	if _, _, err = readCodexItems(ctx, f, "selected", ""); err == nil || len(f.calls) != 1 {
		t.Fatal("transport error fell back")
	}
	f.calls = nil
	f.firstErr = &codexapp.RPCError{Code: -32601, Message: "not supported"}
	if _, _, err = readCodexItems(ctx, f, "selected", "opaque-page"); err == nil || len(f.calls) != 1 {
		t.Fatal("pagination silently restarted history")
	}
}
