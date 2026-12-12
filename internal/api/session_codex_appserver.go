package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/gorilla/websocket"
	"github.com/ttyob/velin-web-ssh/internal/codexapp"
	"golang.org/x/crypto/ssh"
)

// The trial connects only to an already running shared daemon, over SSH's Unix
// socket forwarding. No TCP listener, CLI startup, /status or rollout parsing.
func dialCodexAppServer(ctx context.Context, client *ssh.Client) (*codexapp.Client, error) {
	if client == nil {
		return nil, errors.New("终端当前未连接")
	}
	out, err := runRemoteCommand(ctx, client, "/bin/sh -lc "+shellQuote(`printf '%s' "${CODEX_HOME:-$HOME/.codex}/app-server-control/app-server-control.sock"`), nil)
	if err != nil {
		return nil, err
	}
	socket := strings.TrimSpace(out)
	if !path.IsAbs(socket) || strings.ContainsAny(socket, "\x00\r\n") {
		return nil, errors.New("Codex daemon socket 路径无效")
	}
	dialer := websocket.Dialer{HandshakeTimeout: 8 * time.Second, NetDialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		remote, err := client.DialContext(ctx, "unix", socket)
		if err != nil {
			return nil, err
		}
		// SSH channels do not implement net.Conn deadlines. A local pipe
		// supplies real deadlines for the WebSocket handshake and writes;
		// closing either side also releases both forwarding goroutines.
		local, relay := net.Pipe()
		forward := func(dst io.Writer, src io.Reader) { _, _ = io.Copy(dst, src); _ = relay.Close(); _ = remote.Close() }
		go forward(remote, relay)
		go forward(relay, remote)
		return local, nil
	}}
	conn, resp, err := dialer.DialContext(ctx, "ws://localhost/", nil)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		return nil, fmt.Errorf("无法连接共享 Codex app-server，请确认该 SSH 账号已运行新版 Codex daemon：%w", err)
	}
	return codexapp.New(ctx, conn)
}

func (a *API) sessionCodexThreads(w http.ResponseWriter, r *http.Request) {
	live, err := a.terminals.Get(currentUser(r).ID, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, 409, "session_not_attached", "请先恢复终端会话")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	client, err := dialCodexAppServer(ctx, live.SSHClient())
	if err != nil {
		writeError(w, 502, "codex_appserver_unavailable", err.Error())
		return
	}
	defer client.Close()
	params := map[string]any{"limit": 30, "sortKey": "updated_at", "modelProviders": []string{}}
	if cursor := r.URL.Query().Get("cursor"); cursor != "" {
		params["cursor"] = cursor
	}
	var result json.RawMessage
	if err = client.Call(ctx, "thread/list", params, &result); err != nil {
		writeError(w, 502, "codex_threads_failed", err.Error())
		return
	}
	writeJSON(w, 200, result)
}

type codexThread struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Preview string `json:"preview"`
	CWD     string `json:"cwd"`
	Status  struct {
		Type        string   `json:"type"`
		ActiveFlags []string `json:"activeFlags"`
	} `json:"status"`
}

type codexItemsPage struct {
	Data       []json.RawMessage `json:"data"`
	NextCursor *string           `json:"nextCursor"`
}

type codexHistoryRPC interface {
	CallAt(context.Context, string, any, any) (uint64, error)
}

func readCodexItems(ctx context.Context, client codexHistoryRPC, threadID, cursor string) (codexItemsPage, uint64, error) {
	params := map[string]any{"threadId": threadID, "sortDirection": "desc", "limit": 50}
	if cursor != "" {
		params["cursor"] = cursor
	}
	var page codexItemsPage
	sequence, err := client.CallAt(ctx, "thread/items/list", params, &page)
	if err == nil {
		slices.Reverse(page.Data)
		return page, sequence, nil
	}
	var rpcErr *codexapp.RPCError
	if cursor != "" || !errors.As(err, &rpcErr) || rpcErr.Code != -32601 {
		return page, sequence, err
	}
	// Some daemon versions use legacy history for new/ephemeral threads and
	// return method-not-supported for pagination. Ask the same official API
	// for legacy turns; never fall back to files or a different conversation.
	var legacy struct {
		Thread struct {
			ID    string `json:"id"`
			Turns []struct {
				ID    string            `json:"id"`
				Items []json.RawMessage `json:"items"`
			} `json:"turns"`
		} `json:"thread"`
	}
	sequence, err = client.CallAt(ctx, "thread/read", map[string]any{"threadId": threadID, "includeTurns": true}, &legacy)
	if err != nil {
		return page, sequence, err
	}
	if legacy.Thread.ID != threadID {
		return page, sequence, errors.New("Codex 历史会话身份不匹配")
	}
	for _, turn := range legacy.Thread.Turns {
		for _, item := range turn.Items {
			raw, e := json.Marshal(map[string]any{"turnId": turn.ID, "item": item})
			if e != nil {
				return page, sequence, e
			}
			page.Data = append(page.Data, raw)
		}
	}
	return page, sequence, nil
}

func codexRequestInThread(msg codexapp.Message, threadID string) bool {
	var params struct {
		ThreadID string       `json:"threadId"`
		Thread   *codexThread `json:"thread"`
	}
	if json.Unmarshal(msg.Params, &params) != nil {
		return false
	}
	return params.ThreadID == threadID || (params.Thread != nil && params.Thread.ID == threadID)
}

// sessionCodexAppServerWS deliberately has its own trial endpoint. Existing
// conversations and background queues keep their current transport until the
// shared-daemon path has been validated on users' hosts.
func (a *API) sessionCodexAppServerWS(w http.ResponseWriter, r *http.Request) {
	if !websocket.IsWebSocketUpgrade(r) {
		writeError(w, http.StatusBadRequest, "websocket_required", "请通过 WebSocket 连接")
		return
	}
	if !sameOrigin(r) {
		writeError(w, http.StatusForbidden, "invalid_origin", "WebSocket 来源无效")
		return
	}
	live, err := a.terminals.Get(currentUser(r).ID, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, 409, "session_not_attached", "请先恢复终端会话")
		return
	}
	threadID := r.URL.Query().Get("threadId")
	if threadID != "new" && !aiStatusID.MatchString(threadID) {
		writeError(w, 400, "invalid_thread_id", "请选择具体的 Codex 会话")
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	opCtx, opCancel := context.WithTimeout(ctx, 12*time.Second)
	client, err := dialCodexAppServer(opCtx, live.SSHClient())
	opCancel()
	if err != nil {
		writeError(w, 502, "codex_appserver_unavailable", err.Error())
		return
	}
	defer client.Close()
	// Resume on this SAME daemon subscribes to the existing runtime. Never
	// spawn a separate app-server to resume a live terminal's conversation.
	opCtx, opCancel = context.WithTimeout(ctx, 15*time.Second)
	var resumed struct {
		Thread codexThread `json:"thread"`
	}
	if threadID == "new" {
		directory, dirErr := live.BridgeDirectory(opCtx)
		if dirErr != nil || !path.IsAbs(strings.TrimSpace(directory)) {
			opCancel()
			writeError(w, 409, "codex_directory_unavailable", "无法确认当前终端的工作目录")
			return
		}
		err = client.Call(opCtx, "thread/start", map[string]any{"cwd": strings.TrimSpace(directory)}, &resumed)
		threadID = resumed.Thread.ID
	} else {
		err = client.Call(opCtx, "thread/resume", map[string]any{"threadId": threadID, "excludeTurns": true}, &resumed)
	}
	opCancel()
	if err != nil {
		writeError(w, 502, "codex_resume_failed", err.Error())
		return
	}
	if !aiStatusID.MatchString(threadID) || resumed.Thread.ID != threadID {
		writeError(w, 502, "codex_identity_mismatch", "Codex 返回了不同的会话身份")
		return
	}
	up := websocket.Upgrader{CheckOrigin: sameOrigin, ReadBufferSize: 4096, WriteBufferSize: 32768}
	conn, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	a.websockets.Add(1)
	a.wsTotal.Add(1)
	defer a.websockets.Add(-1)
	var writeMu sync.Mutex
	write := func(value any) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
		return conn.WriteJSON(value)
	}
	if write(map[string]any{"type": "ready", "thread": resumed.Thread}) != nil {
		return
	}
	commands := make(chan codexTrialCommand, 8)
	conn.SetReadLimit(64 << 10)
	_ = conn.SetReadDeadline(time.Now().Add(65 * time.Second))
	conn.SetPongHandler(func(string) error { _ = conn.SetReadDeadline(time.Now().Add(65 * time.Second)); return nil })
	go func() {
		defer cancel()
		for {
			var cmd codexTrialCommand
			if conn.ReadJSON(&cmd) != nil {
				return
			}
			_ = conn.SetReadDeadline(time.Now().Add(65 * time.Second))
			select {
			case commands <- cmd:
			case <-ctx.Done():
				return
			}
		}
	}()
	// Historical items are paginated by the agent's API, not by local files.
	var initialEventFloor uint64
	page := func(cursor string) error {
		callCtx, done := context.WithTimeout(ctx, 12*time.Second)
		defer done()
		items, sequence, err := readCodexItems(callCtx, client, threadID, cursor)
		if err != nil {
			return err
		}
		if cursor == "" {
			initialEventFloor = sequence
		}
		if items.Data == nil {
			items.Data = []json.RawMessage{}
		}
		return write(map[string]any{"type": "history", "items": items.Data, "nextCursor": items.NextCursor, "older": cursor != ""})
	}
	if err = page(""); err != nil {
		_ = write(map[string]any{"type": "error", "message": err.Error()})
		return
	}
	pending := map[string]codexapp.Message{}
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-client.Done():
			_ = write(map[string]any{"type": "error", "message": "Codex 连接已断开，请重新连接后同步；发送结果不确定时请勿重复发送"})
			return
		case <-ticker.C:
			writeMu.Lock()
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			err = conn.WriteMessage(websocket.PingMessage, nil)
			writeMu.Unlock()
			if err != nil {
				return
			}
		case event := <-client.Events():
			if !codexRequestInThread(event, threadID) {
				continue
			}
			if len(event.ID) == 0 && event.Sequence <= initialEventFloor && strings.HasPrefix(event.Method, "item/") {
				continue
			}
			if event.Method == "serverRequest/resolved" {
				var resolved struct {
					RequestID json.RawMessage `json:"requestId"`
				}
				if json.Unmarshal(event.Params, &resolved) == nil {
					delete(pending, string(resolved.RequestID))
				}
			}
			if len(event.ID) > 0 {
				// Keep raw IDs server-side: mobile can only answer a request that
				// arrived on this connection for this exact thread.
				if len(pending) >= 64 {
					_ = write(map[string]any{"type": "error", "message": "待确认请求过多，请回终端处理"})
					return
				}
				pending[string(event.ID)] = event
			}
			if write(map[string]any{"type": "event", "event": event}) != nil {
				return
			}
		case cmd := <-commands:
			if cmd.Type == "ping" {
				if write(map[string]string{"type": "pong"}) != nil {
					return
				}
				continue
			}
			if cmd.Type == "history" {
				err = page(cmd.Cursor)
			} else {
				callCtx, done := context.WithTimeout(ctx, 15*time.Second)
				err = runCodexTrialCommand(callCtx, client, threadID, cmd, pending)
				done()
			}
			if err != nil {
				if write(map[string]any{"type": "error", "message": err.Error(), "requestType": cmd.Type}) != nil {
					return
				}
			} else if cmd.Type != "history" {
				if write(map[string]any{"type": "ack", "requestType": cmd.Type}) != nil {
					return
				}
			}
		}
	}
}

type codexTrialCommand struct {
	Type      string `json:"type"`
	Text      string `json:"text"`
	TurnID    string `json:"turnId"`
	Cursor    string `json:"cursor"`
	RequestID string `json:"requestId"`
	Decision  string `json:"decision"`
}

type codexTrialRPC interface {
	Call(context.Context, string, any, any) error
	Reply(context.Context, json.RawMessage, any) error
}

func runCodexTrialCommand(ctx context.Context, client codexTrialRPC, threadID string, cmd codexTrialCommand, pending map[string]codexapp.Message) error {
	switch cmd.Type {
	case "send":
		text := strings.TrimSpace(cmd.Text)
		if text == "" || len(text) > 48<<10 || strings.ContainsRune(text, '\x00') {
			return errors.New("消息需为 1 到 48 KiB，且不能包含空字符")
		}
		// A transport error must never fall back to terminal-paste: the RPC
		// may already have accepted this input.
		return client.Call(ctx, "turn/start", map[string]any{"threadId": threadID, "input": []map[string]string{{"type": "text", "text": text}}}, nil)
	case "interrupt":
		if cmd.TurnID == "" || len(cmd.TurnID) > 128 {
			return errors.New("缺少当前执行轮次，请刷新后重试")
		}
		return client.Call(ctx, "turn/interrupt", map[string]string{"threadId": threadID, "turnId": cmd.TurnID}, nil)
	case "approval":
		req, ok := pending[cmd.RequestID]
		if !ok {
			return errors.New("确认请求已失效，请回终端查看")
		}
		if req.Method != "item/commandExecution/requestApproval" && req.Method != "item/fileChange/requestApproval" {
			return errors.New("此类交互请在终端处理")
		}
		if cmd.Decision != "accept" && cmd.Decision != "decline" {
			return errors.New("无效的确认选项")
		}
		delete(pending, cmd.RequestID)
		return client.Reply(ctx, req.ID, map[string]string{"decision": cmd.Decision})
	default:
		return errors.New("不支持的 Codex 操作")
	}
}
