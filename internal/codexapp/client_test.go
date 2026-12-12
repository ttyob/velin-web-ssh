package codexapp

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func testClient(t *testing.T, serve func(*websocket.Conn)) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var init Message
		if conn.ReadJSON(&init) != nil {
			return
		}
		if init.Method != "initialize" {
			t.Error("missing initialize")
			return
		}
		_ = conn.WriteJSON(Message{ID: init.ID, Result: json.RawMessage(`{}`)})
		if conn.ReadJSON(&init) != nil || init.Method != "initialized" {
			t.Error("missing initialized")
			return
		}
		serve(conn)
	}))
	t.Cleanup(srv.Close)
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	c, err := New(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestConcurrentResponsesAndInterleavedEvents(t *testing.T) {
	c := testClient(t, func(conn *websocket.Conn) {
		var first, second Message
		if conn.ReadJSON(&first) != nil || conn.ReadJSON(&second) != nil {
			return
		}
		_ = conn.WriteJSON(Message{Method: "item/agentMessage/delta", Params: json.RawMessage(`{"threadId":"one","delta":"hi"}`)})
		_ = conn.WriteJSON(Message{ID: second.ID, Result: second.Params})
		_ = conn.WriteJSON(Message{ID: first.ID, Result: first.Params})
		var msg Message
		_ = conn.ReadJSON(&msg)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	results := make(chan error, 2)
	for _, name := range []string{"one", "two"} {
		go func(name string) {
			var result string
			err := c.Call(ctx, "thread/read", name, &result)
			if err == nil && result != name {
				err = errors.New("response crossed requests")
			}
			results <- err
		}(name)
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	select {
	case event := <-c.Events():
		if event.Method != "item/agentMessage/delta" {
			t.Fatal(event.Method)
		}
	case <-ctx.Done():
		t.Fatal("missing event")
	}
}

func TestRPCErrorCancellationAndSnapshotSequence(t *testing.T) {
	c := testClient(t, func(conn *websocket.Conn) {
		for {
			var msg Message
			if conn.ReadJSON(&msg) != nil {
				return
			}
			switch msg.Method {
			case "fail":
				_ = conn.WriteJSON(Message{ID: msg.ID, Error: &RPCError{Code: -1, Message: "not found"}})
			case "snapshot":
				_ = conn.WriteJSON(Message{Method: "item/started", Params: json.RawMessage(`{}`)})
				_ = conn.WriteJSON(Message{ID: msg.ID, Result: json.RawMessage(`{}`)})
			}
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var rpcErr *RPCError
	if err := c.Call(ctx, "fail", nil, nil); !errors.As(err, &rpcErr) || rpcErr.Code != -1 {
		t.Fatalf("error: %v", err)
	}
	seq, err := c.CallAt(ctx, "snapshot", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-c.Events():
		if event.Sequence >= seq {
			t.Fatal("snapshot boundary out of order")
		}
	case <-ctx.Done():
		t.Fatal("missing snapshot event")
	}
	short, stop := context.WithTimeout(ctx, 20*time.Millisecond)
	defer stop()
	if err = c.Call(short, "wait", nil, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	c.Close()
	if err = c.Call(ctx, "wait", nil, nil); !errors.Is(err, ErrClosed) {
		t.Fatal(err)
	}
}

func TestServerRequestsAreNotAutomaticallyApproved(t *testing.T) {
	response := make(chan Message, 1)
	c := testClient(t, func(conn *websocket.Conn) {
		_ = conn.WriteJSON(Message{ID: json.RawMessage(`"approval-id"`), Method: "item/fileChange/requestApproval", Params: json.RawMessage(`{"threadId":"one"}`)})
		var msg Message
		if conn.ReadJSON(&msg) == nil {
			response <- msg
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	var request Message
	select {
	case request = <-c.Events():
	case <-ctx.Done():
		t.Fatal("missing approval")
	}
	select {
	case <-response:
		t.Fatal("automatically replied to approval")
	default:
	}
	if err := c.Reply(ctx, request.ID, map[string]string{"decision": "decline"}); err != nil {
		t.Fatal(err)
	}
	select {
	case msg := <-response:
		if string(msg.ID) != `"approval-id"` || !strings.Contains(string(msg.Result), "decline") {
			t.Fatalf("wrong approval reply: %+v", msg)
		}
	case <-ctx.Done():
		t.Fatal("missing reply")
	}
}
