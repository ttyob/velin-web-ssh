package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/ttyob/velin-web-ssh/internal/agent"
	"github.com/ttyob/velin-web-ssh/internal/store"
)

func quickChatTestAPI(t *testing.T, upstream http.Handler) *API {
	t.Helper()
	database, err := store.Open(filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	for _, id := range []string{"alice", "bob"} {
		if err := database.CreateUser(id, id, "hash", "user"); err != nil {
			t.Fatal(err)
		}
	}
	server := httptest.NewServer(upstream)
	t.Cleanup(server.Close)
	return &API{store: database, agents: agent.NewManager(nil, agent.AIConfig{BaseURL: server.URL, Model: "test"})}
}
func quickChatRequest(body string) *http.Request {
	r := httptest.NewRequest("POST", "/api/ai/chat/stream", strings.NewReader(body))
	return r.WithContext(context.WithValue(r.Context(), userKey, store.User{ID: "alice"}))
}
func TestQuickChatPersistenceRetryEditAndConflict(t *testing.T) {
	calls := 0
	a := quickChatTestAPI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n\ndata: [DONE]\n\n")
	}))
	record := httptest.NewRecorder()
	a.streamQuickChat(record, quickChatRequest(`{"revision":0,"content":"hello"}`))
	if record.Code != 200 || !strings.Contains(record.Body.String(), "event: done") {
		t.Fatalf("stream: %d %s", record.Code, record.Body.String())
	}
	chat, err := a.store.QuickChat("alice")
	if err != nil || len(chat.Messages) != 2 || chat.Messages[1].Content != "answer" {
		t.Fatalf("saved: %+v %v", chat, err)
	}
	record = httptest.NewRecorder()
	a.streamQuickChat(record, quickChatRequest(`{"revision":0,"content":"stale"}`))
	if record.Code != 409 || calls != 1 {
		t.Fatal("stale conversation was sent upstream")
	}
	body, _ := json.Marshal(map[string]any{"revision": chat.Revision, "retry": true})
	record = httptest.NewRecorder()
	a.streamQuickChat(record, quickChatRequest(string(body)))
	chat, _ = a.store.QuickChat("alice")
	if len(chat.Messages) != 2 || chat.Messages[1].Content != "answer" || calls != 2 {
		t.Fatalf("retry: %+v", chat)
	}
	body, _ = json.Marshal(map[string]any{"revision": chat.Revision, "editID": chat.Messages[0].ID, "content": "edited"})
	record = httptest.NewRecorder()
	a.streamQuickChat(record, quickChatRequest(string(body)))
	chat, _ = a.store.QuickChat("alice")
	if len(chat.Messages) != 2 || chat.Messages[0].Content != "edited" {
		t.Fatalf("edit: %+v", chat)
	}
	other, _ := a.store.QuickChat("bob")
	if len(other.Messages) != 0 {
		t.Fatal("conversation leaked")
	}
	body, _ = json.Marshal(map[string]any{"revision": chat.Revision})
	record = httptest.NewRecorder()
	a.clearQuickChat(record, quickChatRequest(string(body)))
	chat, _ = a.store.QuickChat("alice")
	if record.Code != 200 || len(chat.Messages) != 0 {
		t.Fatalf("clear: %+v", chat)
	}
}
func TestQuickChatInterruptedPartialAndBusy(t *testing.T) {
	a := quickChatTestAPI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
	}))
	record := httptest.NewRecorder()
	a.streamQuickChat(record, quickChatRequest(`{"revision":0,"content":"question"}`))
	chat, _ := a.store.QuickChat("alice")
	if len(chat.Messages) != 2 || chat.Messages[1].Content != "partial" || chat.Messages[1].Status != "interrupted" {
		t.Fatalf("partial lost: %+v", chat)
	}
	lock := &sync.Mutex{}
	lock.Lock()
	a.quickChatLocks.Store("alice", lock)
	record = httptest.NewRecorder()
	a.clearQuickChat(record, quickChatRequest(`{"revision":0}`))
	if record.Code != 409 {
		t.Fatal("clear allowed while generating")
	}
	lock.Unlock()
}
func TestQuickChatRejectsForeignImages(t *testing.T) {
	a := quickChatTestAPI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("foreign image sent upstream") }))
	if err := a.store.AddQuickChatImage("bob", store.QuickChatImage{ID: "foreign", MIME: "image/png"}, "unread"); err != nil {
		t.Fatal(err)
	}
	record := httptest.NewRecorder()
	a.streamQuickChat(record, quickChatRequest(`{"revision":0,"content":"look","imageIDs":["foreign"]}`))
	if record.Code != 400 {
		t.Fatalf("foreign image accepted: %d", record.Code)
	}
}

type disconnectedQuickChatWriter struct {
	*httptest.ResponseRecorder
	writes int
}

func (w *disconnectedQuickChatWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes > 1 {
		return 0, fmt.Errorf("client disconnected")
	}
	return w.ResponseRecorder.Write(p)
}
func TestQuickChatDisconnectRetainsPartialReply(t *testing.T) {
	a := quickChatTestAPI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"retained\"}}]}\n\ndata: [DONE]\n\n")
	}))
	writer := &disconnectedQuickChatWriter{ResponseRecorder: httptest.NewRecorder()}
	a.streamQuickChat(writer, quickChatRequest(`{"revision":0,"content":"question"}`))
	chat, err := a.store.QuickChat("alice")
	if err != nil || len(chat.Messages) != 2 || chat.Messages[1].Content != "retained" || chat.Messages[1].Status != "interrupted" {
		t.Fatalf("disconnected reply: %+v %v", chat, err)
	}
}

func TestQuickChatMultipleRoutesAndIsolation(t *testing.T) {
	var histories [][]agent.GeneralMessage
	a := quickChatTestAPI(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []agent.GeneralMessage `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		histories = append(histories, body.Messages)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"answer\"}}]}\n\ndata: [DONE]\n\n")
	}))
	router := chi.NewRouter()
	a.registerQuickChatRoutes(router)
	request := func(user, method, path string, body any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		r := httptest.NewRequest(method, path, strings.NewReader(string(raw)))
		r = r.WithContext(context.WithValue(r.Context(), userKey, store.User{ID: user}))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	create := func() store.QuickChat {
		w := request("alice", "POST", "/api/ai/chats", nil)
		if w.Code != 201 {
			t.Fatalf("create: %d %s", w.Code, w.Body.String())
		}
		var chat store.QuickChat
		if err := json.Unmarshal(w.Body.Bytes(), &chat); err != nil {
			t.Fatal(err)
		}
		return chat
	}
	first, second := create(), create()
	for i, chat := range []store.QuickChat{first, second} {
		question := []string{"只属于第一条的上下文", "第二条的问题"}[i]
		w := request("alice", "POST", "/api/ai/chats/"+chat.ID+"/stream", map[string]any{"revision": chat.Revision, "content": question})
		if w.Code != 200 || !strings.Contains(w.Body.String(), "event: done") {
			t.Fatalf("stream: %d %s", w.Code, w.Body.String())
		}
	}
	if len(histories) != 2 || len(histories[1]) != 2 || histories[1][1].Content != "第二条的问题" {
		t.Fatalf("history leaked: %+v", histories)
	}
	first, _ = a.store.QuickChat("alice", first.ID)
	second, _ = a.store.QuickChat("alice", second.ID)
	if first.Title != "只属于第一条的上下文" || second.Title != "第二条的问题" {
		t.Fatal("first message did not name conversations")
	}
	w := request("alice", "PATCH", "/api/ai/chats/"+first.ID, map[string]any{"revision": first.Revision, "title": "项目讨论"})
	if w.Code != 200 {
		t.Fatalf("rename: %d %s", w.Code, w.Body.String())
	}
	first, _ = a.store.QuickChat("alice", first.ID)
	for _, method := range []string{"GET", "PATCH", "DELETE"} {
		body := map[string]any{"revision": first.Revision}
		if method == "PATCH" {
			body["title"] = "stolen"
		}
		w = request("bob", method, "/api/ai/chats/"+first.ID, body)
		if w.Code != 404 {
			t.Fatalf("foreign %s: %d %s", method, w.Code, w.Body.String())
		}
	}
	w = request("alice", "DELETE", "/api/ai/chats/"+first.ID, map[string]any{"revision": first.Revision})
	if w.Code != 200 {
		t.Fatalf("delete: %d %s", w.Code, w.Body.String())
	}
	w = request("alice", "GET", "/api/ai/chats/"+first.ID, nil)
	if w.Code != 404 {
		t.Fatal("deleted chat still accessible")
	}
	got, err := a.store.QuickChat("alice", second.ID)
	if err != nil || len(got.Messages) != 2 {
		t.Fatalf("other conversation damaged: %+v %v", got, err)
	}
	w = request("alice", "GET", "/api/ai/chats", nil)
	var result struct {
		Chats []store.QuickChatSummary `json:"chats"`
	}
	json.Unmarshal(w.Body.Bytes(), &result)
	if w.Code != 200 || len(result.Chats) != 1 || result.Chats[0].ID != second.ID {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	// A running conversation must not block a different conversation.
	lock := &sync.Mutex{}
	lock.Lock()
	a.quickChatLocks.Store("alice\x00"+first.ID, lock)
	w = request("alice", "POST", "/api/ai/chats/"+second.ID+"/stream", map[string]any{"revision": got.Revision, "content": "继续第二条"})
	lock.Unlock()
	if w.Code != 200 {
		t.Fatalf("unrelated generation blocked: %d %s", w.Code, w.Body.String())
	}
}
