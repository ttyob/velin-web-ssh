package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ttyob/velin-web-ssh/internal/security"
	"github.com/ttyob/velin-web-ssh/internal/sessionbridge"
	"github.com/ttyob/velin-web-ssh/internal/store"
)

const fixtureToken = "123456:abcdefghijklmnopqrstuvwxyz_123456789"

type fakeSessions struct {
	mu         sync.Mutex
	sessions   []sessionbridge.Session
	writes     [][]byte
	offset     uint64
	output     string
	last       time.Time
	lastInput  time.Time
	foreground []string
	captures   int
}

func (f *fakeSessions) Sessions(_ context.Context, user string) ([]sessionbridge.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if user != "owner" {
		return []sessionbridge.Session{{ID: "other-session", HostID: "other-host", Name: "Other"}}, nil
	}
	return append([]sessionbridge.Session{}, f.sessions...), nil
}
func (f *fakeSessions) Hosts(_ context.Context, user string) ([]sessionbridge.Host, error) {
	if user != "owner" {
		return []sessionbridge.Host{{ID: "other-host"}}, nil
	}
	return []sessionbridge.Host{{ID: "host", Name: "开发服务器"}}, nil
}
func (f *fakeSessions) Snapshot(_ context.Context, _, _ string, lines int) (sessionbridge.Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	value := f.output
	snapshot := sessionbridge.Snapshot{Cursor: sessionbridge.Cursor{StreamID: "stream", Offset: f.offset}, LastOutputAt: f.last, LastInputAt: f.lastInput, Source: "tmux-capture"}
	if lines > 0 {
		f.captures++
		snapshot.Capture = &value
	}
	return snapshot, nil
}
func (f *fakeSessions) Screen(_ context.Context, _, _ string) (sessionbridge.Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	value := f.output
	return sessionbridge.Snapshot{Cursor: sessionbridge.Cursor{StreamID: "stream", Offset: f.offset}, Raw: []byte("\x1b[32m" + value + "\x1b[0m"), Capture: &value, Rows: 8, Cols: 40, LastOutputAt: f.last, LastInputAt: f.lastInput, Source: "tmux-screen"}, nil
}
func (f *fakeSessions) ForegroundProcesses(context.Context, string, string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.foreground...), nil
}
func (f *fakeSessions) WriteInput(ctx context.Context, _, _ string, data []byte) (int, error) {
	if ctx.Err() != nil {
		return 0, ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.writes = append(f.writes, append([]byte{}, data...))
	return len(data), nil
}
func (f *fakeSessions) Create(_ context.Context, _, host, name, mode string) (sessionbridge.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	value := sessionbridge.Session{ID: "new-session", HostID: host, Name: name, Mode: mode, Attached: true}
	f.sessions = append(f.sessions, value)
	return value, nil
}
func (f *fakeSessions) Restore(context.Context, string, string) (sessionbridge.Session, error) {
	return sessionbridge.Session{}, nil
}
func (f *fakeSessions) Rename(_ context.Context, _, id, name string) (sessionbridge.Session, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.sessions {
		if f.sessions[i].ID == id {
			f.sessions[i].Name = name
			return f.sessions[i], nil
		}
	}
	return sessionbridge.Session{}, errors.New("missing")
}
func (f *fakeSessions) Terminate(context.Context, string, string) (sessionbridge.Termination, error) {
	return sessionbridge.Termination{OK: true, RemoteTerminated: true}, nil
}
func (f *fakeSessions) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.writes) }

type fakeFiles struct {
	mu      sync.Mutex
	uploads int
	body    []byte
}

type fakeAI struct {
	configured bool
	calls      int
	prompt     string
	result     string
	err        error
}

func (f *fakeAI) Configured() bool { return f.configured }
func (f *fakeAI) Complete(_ context.Context, _ string, prompt string) (string, error) {
	f.calls++
	f.prompt = prompt
	return f.result, f.err
}

func (f *fakeFiles) Upload(_ context.Context, _, _, _ string, body io.Reader) (string, error) {
	data, err := io.ReadAll(body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.body = data
	f.uploads++
	return "/project/clipboard/image.png", err
}
func (f *fakeFiles) Download(context.Context, string, string, string) (string, []byte, error) {
	return "build.log", []byte("build passed"), nil
}

type sent struct {
	Method string
	Chat   int64
	ID     int64
	Text   string
	Markup Keyboard
	Data   []byte
}
type fakeAPI struct {
	mu       sync.Mutex
	messages []sent
	next     int64
	updates  chan []Update
	webhook  string
	download []byte
	server   *httptest.Server
}

func newFakeAPI(t *testing.T) *fakeAPI {
	t.Helper()
	f := &fakeAPI{updates: make(chan []Update, 10), download: []byte("image-data")}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		result := any(true)
		w.Header().Set("Content-Type", "application/json")
		if strings.HasPrefix(r.URL.Path, "/file/") {
			_, _ = w.Write(f.download)
			return
		}
		switch method {
		case "getMe":
			result = Bot{ID: 123456, Username: "velin_fixture_bot", IsBot: true}
		case "getWebhookInfo":
			f.mu.Lock()
			result = map[string]string{"url": f.webhook}
			f.mu.Unlock()
		case "getUpdates":
			_, _ = io.Copy(io.Discard, r.Body)
			select {
			case updates := <-f.updates:
				result = updates
			case <-r.Context().Done():
				return
			case <-time.After(150 * time.Millisecond):
				result = []Update{}
			}
		case "getFile":
			result = File{Path: "photos/image.png", Size: int64(len(f.download))}
		case "sendMessage", "editMessageText":
			var body struct {
				Chat   int64           `json:"chat_id"`
				ID     int64           `json:"message_id"`
				Text   string          `json:"text"`
				Markup json.RawMessage `json:"reply_markup"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			if method == "editMessageText" && body.ID != 0 {
				f.mu.Lock()
				exists := false
				for _, item := range f.messages {
					if item.ID == body.ID {
						exists = true
						break
					}
				}
				f.mu.Unlock()
				if !exists {
					result = map[string]any{"ok": false, "error_code": 400, "description": "Bad Request: message to edit not found"}
					break
				}
			}
			var markup Keyboard
			_ = json.Unmarshal(body.Markup, &markup)
			f.mu.Lock()
			id := body.ID
			if id == 0 {
				f.next++
				id = f.next
			}
			f.messages = append(f.messages, sent{Method: method, Chat: body.Chat, ID: id, Text: body.Text, Markup: markup})
			f.mu.Unlock()
			result = Message{ID: id, Chat: Chat{ID: body.Chat, Type: "private"}}
		case "sendDocument":
			if err := r.ParseMultipartForm(MaxFileSize + 1024); err != nil {
				t.Error(err)
				return
			}
			file, _, err := r.FormFile("document")
			if err != nil {
				t.Error(err)
				return
			}
			data, _ := io.ReadAll(file)
			file.Close()
			var markup Keyboard
			_ = json.Unmarshal([]byte(r.FormValue("reply_markup")), &markup)
			f.mu.Lock()
			f.next++
			id := f.next
			f.messages = append(f.messages, sent{Method: method, ID: id, Text: r.FormValue("caption"), Markup: markup, Data: data})
			f.mu.Unlock()
			result = Message{ID: id}
		case "sendPhoto":
			if err := r.ParseMultipartForm(MaxFileSize + 1024); err != nil {
				t.Error(err)
				return
			}
			file, _, err := r.FormFile("photo")
			if err != nil {
				t.Error(err)
				return
			}
			data, _ := io.ReadAll(file)
			file.Close()
			var markup Keyboard
			_ = json.Unmarshal([]byte(r.FormValue("reply_markup")), &markup)
			f.mu.Lock()
			f.next++
			id := f.next
			f.messages = append(f.messages, sent{Method: method, Chat: atoi(r.FormValue("chat_id")), ID: id, Text: r.FormValue("caption"), Markup: markup, Data: data})
			f.mu.Unlock()
			result = Message{ID: id}
		case "editMessageMedia":
			if err := r.ParseMultipartForm(MaxFileSize + 1024); err != nil {
				t.Error(err)
				return
			}
			file, _, err := r.FormFile("photo")
			if err != nil {
				t.Error(err)
				return
			}
			data, _ := io.ReadAll(file)
			file.Close()
			var media struct {
				Caption string `json:"caption"`
			}
			_ = json.Unmarshal([]byte(r.FormValue("media")), &media)
			var markup Keyboard
			_ = json.Unmarshal([]byte(r.FormValue("reply_markup")), &markup)
			f.mu.Lock()
			f.messages = append(f.messages, sent{Method: method, Chat: atoi(r.FormValue("chat_id")), ID: atoi(r.FormValue("message_id")), Text: media.Caption, Markup: markup, Data: data})
			f.mu.Unlock()
			result = Message{ID: atoi(r.FormValue("message_id"))}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
	}))
	t.Cleanup(f.server.Close)
	return f
}
func atoi(value string) int64 {
	n, _ := strconv.ParseInt(value, 10, 64)
	return n
}
func (f *fakeAPI) all() []sent {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]sent{}, f.messages...)
}
func setup(t *testing.T) (*Module, *fakeSessions, *fakeAPI, Binding, sessionbridge.Token) {
	m, f, api, b, token, _ := setupWithAI(t, &fakeAI{configured: true, result: "整理后的需求"})
	return m, f, api, b, token
}

func setupWithAI(t *testing.T, ai *fakeAI) (*Module, *fakeSessions, *fakeAPI, Binding, sessionbridge.Token, *fakeAI) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "telegram.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, user := range []string{"owner", "other"} {
		if err = db.CreateUser(user, user, "unused", "user"); err != nil {
			t.Fatal(err)
		}
	}
	if err = db.SaveHost(store.Host{ID: "host", UserID: "owner", Name: "开发服务器", Address: "127.0.0.1", Port: 22, Username: "fixture"}); err != nil {
		t.Fatal(err)
	}
	if err = db.SaveHost(store.Host{ID: "other-host", UserID: "other", Name: "Other", Address: "127.0.0.1", Port: 22, Username: "fixture"}); err != nil {
		t.Fatal(err)
	}
	f := &fakeSessions{sessions: []sessionbridge.Session{{ID: "session-1", HostID: "host", HostName: "开发服务器", Name: "后端开发", Mode: "tmux", Status: "attached", Attached: true}, {ID: "session-2", HostID: "host", Name: "前端开发", Mode: "tmux", Status: "attached", Attached: true}}, offset: 1, output: "test passed\nready", last: time.Now()}
	bridge, err := sessionbridge.New(db, f)
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := bridge.CreateToken("owner", sessionbridge.TokenInput{Name: "Telegram", Permissions: []string{"read", "input", "create", "manage"}, HostIDs: []string{"host"}, Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	vault, err := security.LoadVault(filepath.Join(t.TempDir(), "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	api := newFakeAPI(t)
	m, err := New(db, vault, bridge, &fakeFiles{}, Options{APIBaseURL: api.server.URL, AI: ai})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	encrypted, _ := vault.Encrypt(fixtureToken)
	m.cfg = config{Enabled: true, Token: encrypted, Bot: Bot{ID: 123456, Username: "velin_fixture_bot", IsBot: true}, PublicURL: "https://ssh.example.com", IdleSeconds: 90}
	if err = m.SaveAccess("owner", token.ID, false); err != nil {
		t.Fatal(err)
	}
	pair, err := m.CreatePair("owner")
	if err != nil {
		t.Fatal(err)
	}
	code := strings.TrimPrefix(pair.Command, "/start ")
	b, err := m.pair(Message{From: Person{ID: 42, FirstName: "Owner"}, Chat: Chat{ID: 42, Type: "private"}}, code, m.cfg.Bot)
	if err != nil {
		t.Fatal(err)
	}
	return m, f, api, b, token, ai
}
func clientFor(t *testing.T, m *Module, api *fakeAPI) *Client {
	t.Helper()
	c, err := newClient(fixtureToken, "", api.server.URL)
	if err != nil {
		t.Fatal(err)
	}
	c.sendInterval = 0
	c.editInterval = 0
	t.Cleanup(c.close)
	return c
}
func callbackFor(b Binding, data string, id int64) Callback {
	return Callback{ID: "callback", From: Person{ID: b.TelegramUserID}, Message: &Message{ID: id, Chat: Chat{ID: b.ChatID, Type: "private"}}, Data: data}
}

func TestBindingExpiryIsolationAndRevocation(t *testing.T) {
	m, _, api, b, token := setup(t)
	ctx := context.Background()
	c := clientFor(t, m, api)
	pair, err := m.CreatePair(b.UserID)
	if err != nil {
		t.Fatal(err)
	}
	code := strings.TrimPrefix(pair.Command, "/start ")
	var stored string
	if err = m.store.DB.QueryRow("SELECT pair_hash FROM telegram_bindings WHERE user_id=?", b.UserID).Scan(&stored); err != nil || stored == code || stored != hash(code) {
		t.Fatal("pair secret was not hashed", err)
	}
	if _, err = m.pair(Message{From: Person{ID: 42}, Chat: Chat{ID: 42}}, code, m.cfg.Bot); err != nil {
		t.Fatal(err)
	}
	if _, err = m.pair(Message{From: Person{ID: 42}, Chat: Chat{ID: 42}}, code, m.cfg.Bot); err == nil {
		t.Fatal("pair reused")
	}
	pair, _ = m.CreatePair(b.UserID)
	_, _ = m.store.DB.Exec("UPDATE telegram_bindings SET pair_expires=? WHERE user_id=?", stamp(time.Now().Add(-time.Minute)), b.UserID)
	if _, err = m.pair(Message{From: Person{ID: 42}, Chat: Chat{ID: 42}}, strings.TrimPrefix(pair.Command, "/start "), m.cfg.Bot); err == nil {
		t.Fatal("expired pair accepted")
	}
	if _, _, err = m.authenticate(99, b.ChatID, m.cfg.Bot.ID); err == nil {
		t.Fatal("other Telegram user accepted")
	}
	if _, _, err = m.authenticate(b.TelegramUserID, b.ChatID, 999); err == nil {
		t.Fatal("binding leaked to different bot")
	}
	if err = m.card(ctx, c, m.cfg, b, token, "other-session", 0, false); err == nil {
		t.Fatal("cross-user session read")
	}
	_, err = m.bridge.UpdateToken(b.UserID, token.ID, sessionbridge.TokenInput{Name: "Telegram", Permissions: []string{"read"}, HostIDs: []string{"host"}, Enabled: false})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = m.authenticate(b.TelegramUserID, b.ChatID, m.cfg.Bot.ID); err == nil {
		t.Fatal("revoked token accepted")
	}
	if err = m.Unbind(b.UserID); err != nil {
		t.Fatal(err)
	}
	if _, err = m.Binding(b.UserID); !errors.Is(err, ErrNotBound) {
		t.Fatal("unbind did not remove binding")
	}
}
func TestReplyRoutingPendingSelectionAndExactlyOnceInput(t *testing.T) {
	m, f, api, b, token := setup(t)
	c := clientFor(t, m, api)
	ctx := context.Background()
	if err := m.card(ctx, c, m.cfg, b, token, "session-1", 0, false); err != nil {
		t.Fatal(err)
	}
	card := api.all()[0]
	msg := Message{ID: 50, From: Person{ID: 42}, Chat: Chat{ID: 42, Type: "private"}, Text: "继续修复登录", Reply: &Message{ID: card.ID}}
	if err := m.incoming(ctx, c, m.cfg, b, token, msg, 10); err != nil {
		t.Fatal(err)
	}
	if f.count() != 1 {
		t.Fatal("reply not forwarded")
	}
	if err := m.incoming(ctx, c, m.cfg, b, token, msg, 10); err != nil {
		t.Fatal(err)
	}
	if f.count() != 1 {
		t.Fatal("retried input duplicated")
	}
	msg.Reply = nil
	msg.Text = "sensitive private requirement"
	if err := m.incoming(ctx, c, m.cfg, b, token, msg, 11); err != nil {
		t.Fatal(err)
	}
	if f.count() != 1 {
		t.Fatal("unscoped message executed")
	}
	var id, payload string
	if err := m.store.DB.QueryRow("SELECT id,payload FROM telegram_actions").Scan(&id, &payload); err != nil || strings.Contains(payload, msg.Text) {
		t.Fatal("pending content was not encrypted", err)
	}
	cb := callbackFor(b, "a:"+id+":session-2", 0)
	if err := m.callback(ctx, c, m.cfg, b, token, cb, 12); err != nil {
		t.Fatal(err)
	}
	if f.count() != 2 {
		t.Fatal("selection not sent")
	}
	if err := m.callback(ctx, c, m.cfg, b, token, cb, 13); err == nil {
		t.Fatal("pending selection reused")
	}
	if f.count() != 2 {
		t.Fatal("selection duplicated")
	}
	msg.Text = "not authorized"
	msg.Reply = &Message{ID: card.ID}
	if _, err := m.store.DB.Exec("UPDATE session_bridge_tokens SET permissions='[\"read\"]' WHERE id=?", token.ID); err != nil {
		t.Fatal(err)
	}
	if err := m.incoming(ctx, c, m.cfg, b, token, msg, 14); err == nil {
		t.Fatal("revoked input permission ignored")
	}
	if f.count() != 2 {
		t.Fatal("input after revocation")
	}
	current, err := m.authorized(b)
	if err != nil {
		t.Fatal(err)
	}
	msg.Reply = nil
	if err = m.incoming(ctx, c, m.cfg, b, current, msg, 15); err == nil || !strings.Contains(err.Error(), "尚未授权") {
		t.Fatal("read-only user was offered a send target", err)
	}
}
func TestAIDelegateUsesAuthorizedSessionAndDoesNotLeakFailures(t *testing.T) {
	ai := &fakeAI{configured: true, result: "请检查登录接口，补充失败用例并运行相关测试。"}
	m, sessions, api, b, token, _ := setupWithAI(t, ai)
	c := clientFor(t, m, api)
	ctx := context.Background()
	m.cfg.AIDelegate = true
	if err := m.card(ctx, c, m.cfg, b, token, "session-1", 0, false); err != nil {
		t.Fatal(err)
	}
	card := api.all()[0]
	msg := Message{ID: 61, From: Person{ID: 42}, Chat: Chat{ID: 42, Type: "private"}, Text: "/ai 修复登录，补测试", Reply: &Message{ID: card.ID}}
	if err := m.aiDelegate(ctx, c, m.cfg, b, token, msg, 60); err != nil {
		t.Fatal(err)
	}
	if ai.calls != 1 || sessions.count() != 1 {
		t.Fatal("AI delegate did not call once or write once")
	}
	sessions.mu.Lock()
	written := string(sessions.writes[0])
	sessions.mu.Unlock()
	if written != ai.result+"\r" || strings.Contains(written, "/ai") {
		t.Fatalf("raw command was sent: %q", written)
	}
	last := api.all()[len(api.all())-1]
	if !strings.Contains(last.Text, "AI 已整理并发送") || !strings.Contains(last.Text, html.EscapeString(ai.result)) {
		t.Fatal("delegated input was not reflected in the terminal receipt", last)
	}

	ai.result = ""
	msg.ID = 62
	if err := m.aiDelegate(ctx, c, m.cfg, b, token, msg, 61); err == nil || !strings.Contains(err.Error(), "原始需求没有发送") {
		t.Fatal("empty model response did not fail safely", err)
	}
	if sessions.count() != 1 || ai.calls != 2 {
		t.Fatal("invalid model response reached terminal")
	}
	m.cfg.AIDelegate = false
	if err := m.aiDelegate(ctx, c, m.cfg, b, token, msg, 62); err == nil || !strings.Contains(err.Error(), "未启用") {
		t.Fatal("disabled delegate accepted", err)
	}
	token.Permissions = []string{sessionbridge.Read}
	m.cfg.AIDelegate = true
	if err := m.aiDelegate(ctx, c, m.cfg, b, token, msg, 63); err == nil || !strings.Contains(err.Error(), "发送需求") {
		t.Fatal("input permission bypassed", err)
	}
}
func TestFileTransferIsExplicitAndDoesNotSubmitPath(t *testing.T) {
	m, f, api, b, token := setup(t)
	c := clientFor(t, m, api)
	ctx := context.Background()
	if err := m.card(ctx, c, m.cfg, b, token, "session-1", 0, false); err != nil {
		t.Fatal(err)
	}
	card := api.all()[0]
	msg := Message{ID: 50, From: Person{ID: 42}, Chat: Chat{ID: 42, Type: "private"}, Document: &File{ID: "photo", Name: "image.png", Size: 10}, Reply: &Message{ID: card.ID}}
	if err := m.incoming(ctx, c, m.cfg, b, token, msg, 20); err == nil {
		t.Fatal("file permission ignored")
	}
	if err := m.SaveAccess(b.UserID, token.ID, true); err != nil {
		t.Fatal(err)
	}
	b, _ = m.Binding(b.UserID)
	if err := m.incoming(ctx, c, m.cfg, b, token, msg, 21); err != nil {
		t.Fatal(err)
	}
	if f.count() != 0 {
		t.Fatal("upload typed into CLI without clicking")
	}
	var id string
	if err := m.store.DB.QueryRow("SELECT id FROM telegram_actions").Scan(&id); err != nil {
		t.Fatal(err)
	}
	if err := m.callback(ctx, c, m.cfg, b, token, callbackFor(b, "a:"+id, 0), 22); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	data := string(f.writes[0])
	f.mu.Unlock()
	if data != "/project/clipboard/image.png" {
		t.Fatalf("path submitted or mangled: %q", data)
	}
	msg.Caption = "请参考这张图修复页面"
	if err := m.incoming(ctx, c, m.cfg, b, token, msg, 23); err != nil {
		t.Fatal(err)
	}
	last := api.all()[len(api.all())-1]
	if !strings.Contains(last.Text, msg.Caption) || last.Markup.Rows[0][0].Text != "粘贴说明和路径" {
		t.Fatal("file caption was lost", last)
	}
	if err := m.callback(ctx, c, m.cfg, b, token, callbackFor(b, last.Markup.Rows[0][0].Data, 0), 24); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	data = string(f.writes[1])
	f.mu.Unlock()
	if data != "\x1b[200~"+msg.Caption+"\n/project/clipboard/image.png\x1b[201~" {
		t.Fatalf("caption paste was submitted or mangled: %q", data)
	}
	if err := m.execute(ctx, c, m.cfg, b, token, action{Kind: "download", SessionID: "session-1", Text: "logs/build.log"}); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, sent := range api.all() {
		if string(sent.Data) == "build passed" {
			found = true
		}
	}
	if !found {
		t.Fatal("download missing")
	}
}
func TestTerminalScreenPhotoAndCompactCard(t *testing.T) {
	m, _, api, b, token := setup(t)
	ctx := context.Background()
	c := clientFor(t, m, api)
	if err := m.card(ctx, c, m.cfg, b, token, "session-1", 0, false); err != nil {
		t.Fatal(err)
	}
	card := api.all()[0]
	if len(card.Markup.Rows) > 3 || card.Markup.Rows[0][1].Text != "最近输出" || !strings.Contains(card.Text, "<blockquote expandable>") || !buttonPresent(card.Markup, "终端画面") {
		t.Fatal("default card hierarchy is not compact", card)
	}
	if err := m.callback(ctx, c, m.cfg, b, token, callbackFor(b, "o:session-1", card.ID), 29); err != nil {
		t.Fatal(err)
	}
	preview := api.all()[1]
	if preview.Method != "sendMessage" || !strings.Contains(preview.Text, "test passed") || !buttonPresent(preview.Markup, "下载完整日志") || !buttonPresent(preview.Markup, "回卡片") {
		t.Fatal("recent output did not open a readable preview", preview)
	}
	if err := m.callback(ctx, c, m.cfg, b, token, callbackFor(b, "d:session-1", preview.ID), 30); err != nil {
		t.Fatal(err)
	}
	full := api.all()[2]
	if full.Method != "sendDocument" || !strings.Contains(string(full.Data), "test passed") || !strings.Contains(full.Text, "后端开发") || !buttonPresent(full.Markup, "回卡片") {
		t.Fatal("complete output was not sent as a separate file", full)
	}
	if err := m.callback(ctx, c, m.cfg, b, token, callbackFor(b, "s:session-1", card.ID), 31); err != nil {
		t.Fatal(err)
	}
	messages := api.all()
	if len(messages) != 4 || messages[3].Method != "editMessageMedia" || messages[3].ID != card.ID || len(messages[3].Data) < 8 {
		t.Fatal("terminal image did not replace the current message", len(messages), messages[3].Method, messages[3].ID)
	}
	data := messages[3].Data
	if !bytes.Equal(data[:8], []byte("\x89PNG\r\n\x1a\n")) || !strings.Contains(messages[3].Text, "终端画面") {
		t.Fatal("terminal photo is not a PNG", data[:8])
	}
	if !buttonPresent(messages[3].Markup, "刷新画面") || !buttonPresent(messages[3].Markup, "最近输出") || !buttonPresent(messages[3].Markup, "回卡片") || !buttonPresent(messages[3].Markup, "打开终端") {
		t.Fatal("terminal image does not expose clear navigation", messages[3].Markup)
	}
	if err := m.callback(ctx, c, m.cfg, b, token, callbackFor(b, "s:session-1", messages[3].ID), 32); err != nil {
		t.Fatal(err)
	}
	refreshed := api.all()
	if len(refreshed) != 5 || refreshed[4].Method != "editMessageMedia" || refreshed[4].ID != card.ID {
		t.Fatal("terminal image refresh did not edit the current photo", refreshed)
	}
	if err := m.callback(ctx, c, m.cfg, b, token, callbackFor(b, "v:session-1", messages[3].ID), 33); err != nil {
		t.Fatal(err)
	}
	if after := api.all(); after[len(after)-1].Method != "editMessageText" || after[len(after)-1].ID != card.ID {
		t.Fatal("return to card did not edit the current message", after[len(after)-1])
	}
	config, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > terminalImageMaxCols*terminalImageCellWidth+terminalImageMargin*2 {
		t.Fatal("terminal PNG is not decodable or exceeds image bounds", config, err)
	}
}
func buttonPresent(keyboard Keyboard, label string) bool {
	for _, row := range keyboard.Rows {
		for _, button := range row {
			if button.Text == label {
				return true
			}
		}
	}
	return false
}
func TestSessionCardActionsFollowConnectionStateAndPermissions(t *testing.T) {
	m, sessions, api, b, token := setup(t)
	ctx := context.Background()
	c := clientFor(t, m, api)

	sessions.mu.Lock()
	sessions.sessions[0].Attached = false
	sessions.sessions[0].Status = "error"
	sessions.mu.Unlock()
	if err := m.card(ctx, c, m.cfg, b, token, "session-1", 0, false); err != nil {
		t.Fatal(err)
	}
	disconnected := api.all()[len(api.all())-1]
	if disconnected.Markup.Rows[0][0].Text != "恢复连接" || buttonPresent(disconnected.Markup, "发送需求") || buttonPresent(disconnected.Markup, "终端画面") {
		t.Fatal("disconnected tmux card has the wrong primary action", disconnected.Markup)
	}
	if err := m.card(ctx, c, m.cfg, b, token, "session-1", disconnected.ID, true); err != nil {
		t.Fatal(err)
	}
	more := api.all()[len(api.all())-1]
	if buttonPresent(more.Markup, "中断") || buttonPresent(more.Markup, "终端按键") || !buttonPresent(more.Markup, "回卡片") {
		t.Fatal("disconnected session exposed live terminal controls", more.Markup)
	}

	for _, status := range []string{"auth_required", "host_key_required"} {
		sessions.mu.Lock()
		sessions.sessions[0].Status = status
		sessions.mu.Unlock()
		if err := m.card(ctx, c, m.cfg, b, token, "session-1", 0, false); err != nil {
			t.Fatal(err)
		}
		card := api.all()[len(api.all())-1]
		if !buttonPresent(card.Markup, "去工作台处理") || buttonPresent(card.Markup, "恢复连接") || buttonPresent(card.Markup, "终端画面") {
			t.Fatalf("%s did not route to workspace handling", status)
		}
	}

	readOnly := token
	readOnly.Permissions = []string{sessionbridge.Read}
	sessions.mu.Lock()
	sessions.sessions[0].Attached = true
	sessions.sessions[0].Status = "attached"
	sessions.mu.Unlock()
	if err := m.card(ctx, c, m.cfg, b, readOnly, "session-1", 0, false); err != nil {
		t.Fatal(err)
	}
	readOnlyCard := api.all()[len(api.all())-1]
	if buttonPresent(readOnlyCard.Markup, "发送需求") {
		t.Fatal("read-only card exposed input")
	}
	recentActions := 0
	for _, row := range readOnlyCard.Markup.Rows {
		for _, button := range row {
			if strings.HasPrefix(button.Data, "o:") {
				recentActions++
			}
		}
	}
	if recentActions != 1 {
		t.Fatal("recent output action was duplicated", readOnlyCard.Markup)
	}
}
func TestSessionListFiltersCancelAndSecondaryPanels(t *testing.T) {
	m, sessions, api, b, token := setup(t)
	ctx := context.Background()
	c := clientFor(t, m, api)

	sessions.mu.Lock()
	sessions.sessions[0].Attached = false
	sessions.sessions[0].Status = "auth_required"
	sessions.mu.Unlock()
	if err := m.listFiltered(ctx, c, b, token, 0, "run", "", ""); err != nil {
		t.Fatal(err)
	}
	run := api.all()[len(api.all())-1]
	if !strings.Contains(run.Text, "运行中") || strings.Contains(run.Markup.Rows[0][0].Text, "后端开发") || !strings.Contains(run.Markup.Rows[0][0].Text, "正常") {
		t.Fatal("running filter did not hide or label status", run)
	}
	if err := m.listFiltered(ctx, c, b, token, 0, "attention", "", ""); err != nil {
		t.Fatal(err)
	}
	attention := api.all()[len(api.all())-1]
	if !strings.Contains(attention.Text, "需要处理") || !strings.Contains(attention.Markup.Rows[0][0].Text, "需鉴权") {
		t.Fatal("attention filter did not show the blocked session", attention)
	}

	pending, err := m.putAction(b, action{Kind: "input", Text: "not submitted", RequestID: "pending"})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.list(ctx, c, b, token, 0, pending, "选择目标"); err != nil {
		t.Fatal(err)
	}
	selection := api.all()[len(api.all())-1]
	if !buttonPresent(selection.Markup, "取消发送") {
		t.Fatal("pending selection has no cancel action", selection.Markup)
	}
	if err := m.callback(ctx, c, m.cfg, b, token, callbackFor(b, "z:"+pending+":cancel", selection.ID), 40); err != nil {
		t.Fatal(err)
	}
	if _, err := m.getAction(b, pending, false); err == nil {
		t.Fatal("cancelled input survived")
	}

	sessions.mu.Lock()
	sessions.sessions[0].Attached = true
	sessions.sessions[0].Status = "attached"
	sessions.mu.Unlock()
	if err := m.card(ctx, c, m.cfg, b, token, "session-1", 0, true); err != nil {
		t.Fatal(err)
	}
	more := api.all()[len(api.all())-1]
	for _, label := range []string{"终端按键", "会话管理"} {
		if !buttonPresent(more.Markup, label) {
			t.Fatalf("more page missing %s", label)
		}
	}
	if buttonPresent(more.Markup, "中断") || buttonPresent(more.Markup, "终止会话") {
		t.Fatal("dangerous controls were not moved to secondary pages", more.Markup)
	}
	if err := m.callback(ctx, c, m.cfg, b, token, callbackFor(b, "y:session-1", more.ID), 41); err != nil {
		t.Fatal(err)
	}
	keys := api.all()[len(api.all())-1]
	if keys.Method != "editMessageText" || keys.ID != more.ID || !buttonPresent(keys.Markup, "中断") || !buttonPresent(keys.Markup, "更多操作") {
		t.Fatal("terminal key panel did not replace the more page", keys)
	}
}
func TestNotificationTransitionsDoNotClaimCompletion(t *testing.T) {
	now := time.Now()
	session := sessionbridge.Session{Attached: true, Status: "attached"}
	initial := watchState{Connected: true, Status: "连接正常", Cursor: sessionbridge.Cursor{StreamID: "s", Offset: 1}, LastOutput: now.Add(-time.Minute), Phase: watchPhaseIdle}
	active, event := transition(initial, session, sessionbridge.Snapshot{Cursor: sessionbridge.Cursor{StreamID: "s", Offset: 2}, LastOutputAt: now}, now, 90*time.Second)
	if event != "started" || active.Phase != watchPhaseActive {
		t.Fatal("activity start was not detected", event, active)
	}
	active.NotificationMessageID = 12
	idle, event := transition(active, session, sessionbridge.Snapshot{Cursor: active.Cursor}, now.Add(91*time.Second), 90*time.Second)
	if event != "idle" || idle.Phase != watchPhaseIdle || idle.NotificationMessageID != 12 {
		t.Fatal("quiet period was not finalized", event, idle)
	}
	_, event = transition(idle, session, sessionbridge.Snapshot{Cursor: idle.Cursor}, now.Add(100*time.Second), 90*time.Second)
	if event != "" {
		t.Fatal("idle spammed")
	}
	resumed, event := transition(idle, session, sessionbridge.Snapshot{Cursor: sessionbridge.Cursor{StreamID: "s", Offset: 3}, LastOutputAt: now.Add(130 * time.Second)}, now.Add(130*time.Second), 90*time.Second)
	if event != "started" || resumed.NotificationMessageID != 0 {
		t.Fatal("resume not notified", event)
	}
	inputOnly, event := transition(initial, session, sessionbridge.Snapshot{Cursor: initial.Cursor, LastInputAt: now}, now, 90*time.Second)
	if event != "started" || inputOnly.Phase != watchPhaseActive {
		t.Fatal("input-only activity was not detected", event)
	}
	session.Attached = false
	session.Status = "error"
	disconnected, event := transition(active, session, sessionbridge.Snapshot{}, now.Add(140*time.Second), 90*time.Second)
	if event != "" || disconnected.Phase != watchPhaseIdle || disconnected.NotificationMessageID != 0 {
		t.Fatal("connection status created a noisy notification", event, disconnected)
	}
	message := notificationMessage(session, "idle", "build failed\n<unsafe>", "", idle, now)
	if !strings.Contains(message, "静默不代表任务完成") || !strings.Contains(message, "&lt;unsafe&gt;") {
		t.Fatal("idle content was not accurate or escaped", message)
	}
}
func TestAISummaryIncludesBoundedContextAndNotificationFallback(t *testing.T) {
	if got := summaryPrompt("", "后端开发", "开发服务器", "连接异常", "build failed", time.Unix(0, 0)); !strings.Contains(got, "后端开发") || !strings.Contains(got, "build failed") {
		t.Fatal("default summary prompt lost context", got)
	}
	if got := summaryPrompt("{session}|{host}|{status}|{output}|{time}", "s", "h", "ok", "o", time.Date(2026, 11, 30, 10, 20, 0, 0, time.Local)); !strings.Contains(got, "s|h|ok|o|2026-11-30 10:20:00") {
		t.Fatal("summary placeholders were not expanded", got)
	}
	ai := &fakeAI{configured: true, result: "当前连接异常，最近输出显示构建失败。"}
	m, _, api, _, token, _ := setupWithAI(t, ai)
	c := clientFor(t, m, api)
	ctx := context.Background()
	cfg := m.cfg
	cfg.AISummary = true
	cfg.AISummaryPrompt = "会话={session}\n主机={host}\n状态={status}\n输出={output}"
	s, err := m.bridge.CheckSession(ctx, token, "session-1", sessionbridge.Read)
	if err != nil {
		t.Fatal(err)
	}
	summary, err := m.summarizeTransition(ctx, cfg, token, s, "连接状态：连接异常")
	if err != nil || summary != ai.result {
		t.Fatal(summary, err)
	}
	if ai.calls != 1 || !strings.Contains(ai.prompt, "test passed") || !strings.Contains(ai.prompt, "会话=后端开发") {
		t.Fatal("summary context missing", ai.prompt)
	}
	ai.err = errors.New("model unavailable")
	if _, err = m.summarizeTransition(ctx, cfg, token, s, "连接状态：连接异常"); err == nil {
		t.Fatal("model failure was hidden")
	}
	message := summaryMessage(s, "连接状态：连接异常", "总结生成失败，已保留原始状态通知。")
	if !strings.Contains(message, "连接状态：连接异常") || !strings.Contains(message, "已保留原始状态通知") {
		t.Fatal("fallback notification lost the factual state", message)
	}
	if message := summaryMessage(s, "<状态>", "<script>alert(1)</script>"); strings.Contains(message, "<script>") || !strings.Contains(message, "&lt;状态&gt;") {
		t.Fatal("summary escaped unsafe model output", message)
	}
	_ = c
}
func waitFor(t *testing.T, predicate func() bool) {
	t.Helper()
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if predicate() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}
func TestPollingPersistsAdmissionAndStopsOnClose(t *testing.T) {
	m, f, api, b, _ := setup(t)
	c := clientFor(t, m, api)
	if err := m.route(b, 101, "session-1", "input"); err != nil {
		t.Fatal(err)
	}
	if err := m.store.SaveSystemSetting("telegram_bot", m.cfg); err != nil {
		t.Fatal(err)
	}
	m.Start()
	update := Update{ID: 100, Message: &Message{ID: 102, Date: time.Now().Unix(), From: Person{ID: 42}, Chat: Chat{ID: 42, Type: "private"}, Text: "continue", Reply: &Message{ID: 101}}}
	api.updates <- []Update{update, update}
	waitFor(t, func() bool { return f.count() == 1 })
	m.Close()
	restarted, err := New(m.store, m.vault, m.bridge, m.files, m.options)
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	restarted.Start()
	api.updates <- []Update{update}
	time.Sleep(100 * time.Millisecond)
	if f.count() != 1 {
		t.Fatal("update replayed after restart")
	}
	var offset int64
	if err = m.store.DB.QueryRow("SELECT next_update FROM telegram_runtime WHERE bot_id=?", m.cfg.Bot.ID).Scan(&offset); err != nil || offset != 101 {
		t.Fatal("admission not persisted", offset, err)
	}
	_ = c
}
func TestConfigEncryptionProxyAndSafeErrors(t *testing.T) {
	m, _, api, _, _ := setup(t)
	input := ConfigInput{BotToken: fixtureToken, PublicURL: "https://ssh.example.com", IdleSeconds: 90}
	if _, err := m.Configure(context.Background(), input); err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := m.store.DB.QueryRow("SELECT value_json FROM system_settings WHERE key='telegram_bot'").Scan(&stored); err != nil || strings.Contains(stored, fixtureToken) {
		t.Fatal("token leaked", err)
	}
	encoded, _ := json.Marshal(m.Status())
	if strings.Contains(string(encoded), fixtureToken) {
		t.Fatal("status leaks token")
	}
	for _, proxy := range []string{"file:///tmp/proxy", "https://proxy/x?secret=1", "socks5://127.0.0.1:999999"} {
		if _, err := newClient(fixtureToken, proxy, api.server.URL); err == nil {
			t.Fatal("invalid proxy accepted", proxy)
		}
	}
	client, err := newClient(fixtureToken, "", api.server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer client.close()
	if client.http.Transport.(*http.Transport).Proxy != nil {
		t.Fatal("Telegram inherited process proxy")
	}
	api.mu.Lock()
	api.webhook = "https://other.example/webhook"
	api.mu.Unlock()
	if _, err = m.Test(context.Background(), input); err == nil || !strings.Contains(err.Error(), "webhook") {
		t.Fatal("existing webhook silently replaced", err)
	}
	failing := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"ok":false,"error_code":401,"description":"`+fixtureToken+`"}`)
	}))
	defer failing.Close()
	bad, _ := newClient(fixtureToken, "", failing.URL)
	defer bad.close()
	_, err = bad.validate(context.Background())
	if err == nil || strings.Contains(err.Error(), fixtureToken) {
		t.Fatal("upstream error leaked secret", err)
	}
}

func TestTimeoutReportsWithoutRepeatingInputAndPaginationBounds(t *testing.T) {
	m, sessions, api, b, token := setup(t)
	client := clientFor(t, m, api)
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	m.report(ctx, client, b.ChatID, context.DeadlineExceeded)
	if messages := api.all(); len(messages) != 1 || !strings.Contains(messages[0].Text, "远端任务可能仍在执行") || sessions.count() != 0 {
		t.Fatal("timeout was silent or repeated a mutation", messages)
	}
	canceled, stop := context.WithCancel(context.Background())
	stop()
	m.report(canceled, client, b.ChatID, context.Canceled)
	if len(api.all()) != 1 {
		t.Fatal("shutdown sent another request")
	}
	if err := m.list(context.Background(), client, b, token, int(^uint(0)>>1), "", ""); err != nil {
		t.Fatal(err)
	}
	if err := m.hosts(context.Background(), client, b, token, "9223372036854775807"); err != nil {
		t.Fatal(err)
	}
}
