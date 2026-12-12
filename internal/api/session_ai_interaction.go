package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/ttyob/velin-web-ssh/internal/sessionbridge"
	"github.com/ttyob/velin-web-ssh/internal/terminal"
)

const aiInteractionTTL = 30 * time.Second
const aiInteractionCapacity = 4096

type aiInteractionRequest struct {
	api                            *API
	userID, sessionID, fingerprint string
	live                           *terminal.Session
	expires                        time.Time
}

type aiInteractionRegistry struct {
	mu       sync.Mutex
	requests map[string]aiInteractionRequest
}

var aiInteractionRequests = aiInteractionRegistry{requests: make(map[string]aiInteractionRequest)}

func (registry *aiInteractionRegistry) issue(request aiInteractionRequest, now time.Time) (string, bool) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	for id, item := range registry.requests {
		if !now.Before(item.expires) {
			delete(registry.requests, id)
		}
	}
	if len(registry.requests) >= aiInteractionCapacity {
		return "", false
	}
	var token [32]byte
	if _, err := rand.Read(token[:]); err != nil {
		return "", false
	}
	id := hex.EncodeToString(token[:])
	registry.requests[id] = request
	return id, true
}

// A wrong owner cannot consume someone else's request. A valid claim is
// consumed BEFORE re-observation/write, including uncertain or stale results.
func (registry *aiInteractionRegistry) consume(id string, api *API, userID, sessionID, fingerprint string, now time.Time) (aiInteractionRequest, bool) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	item, ok := registry.requests[id]
	if !ok || item.api != api || item.userID != userID || item.sessionID != sessionID ||
		subtle.ConstantTimeCompare([]byte(item.fingerprint), []byte(fingerprint)) != 1 {
		return aiInteractionRequest{}, false
	}
	delete(registry.requests, id)
	return item, now.Before(item.expires)
}

func (a *API) registerAIInteractionRoutes(r chi.Router) {
	r.Get("/api/sessions/{id}/ai-conversation/interaction", a.sessionAIInteraction)
	r.Post("/api/sessions/{id}/ai-conversation/interaction", a.replyAIInteraction)
}

func (a *API) buildAIInteractionPayload(
	ctx context.Context,
	userID, sessionID string,
	live *terminal.Session,
) (payload map[string]any, fingerprint string, awaiting bool, errStatus int, errCode, errMsg string) {
	observation, err := live.ObserveInteraction(ctx)
	if err != nil {
		return nil, "", false, 409, "interaction_stale", "终端状态变化或画面暂不可用，请刷新"
	}
	cli, label := detectAICLI(observation.Foreground)
	if cli == "" {
		return nil, "", false, 409, "ai_cli_not_running", "当前前台不是受支持的 AI CLI"
	}
	now := time.Now().UTC()
	expires := now.Add(aiInteractionTTL)
	id, ok := aiInteractionRequests.issue(aiInteractionRequest{a, userID, sessionID, observation.Fingerprint, live, expires}, now)
	if !ok {
		return nil, "", false, 503, "interaction_busy", "交互请求过多，请稍后刷新"
	}
	screen := observation.Screen
	text := ""
	if screen.Capture != nil {
		text = terminalPlainText(*screen.Capture)
	} else {
		// Only inspect the visible viewport, not old prompts in scrollback.
		text = terminalPlainText(sessionbridge.RenderText(screen.Raw, screen.Cols, screen.Rows, max(2, screen.Rows)))
	}
	text, bounded := boundAIConversationText(text, 160)
	pending := detectTerminalConfirmation(cli, text)
	payload = map[string]any{
		"requestID": id, "fingerprint": observation.Fingerprint, "expiresAt": expires,
		"kind": "terminal", "structured": false, "pending": pending,
		"awaitingInput": pending != nil,
		"cli":           cli, "label": label, "text": text, "options": []any{},
		"actions": []string{"up", "down", "left", "right", "tab", "space", "enter", "escape", "1", "2", "3", "4", "5", "6", "7", "8", "9", "text"},
		"screen":  map[string]any{"text": text, "rows": screen.Rows, "cols": screen.Cols, "source": screen.Source, "truncated": screen.Truncated || bounded},
	}
	return payload, observation.Fingerprint, pending != nil, 0, "", ""
}

func (a *API) sessionAIInteraction(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	userID, sessionID := currentUser(r).ID, chi.URLParam(r, "id")
	live, err := a.terminals.Get(userID, sessionID)
	if err != nil {
		writeError(w, 404, "session_not_attached", "终端当前未连接")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	payload, _, _, errStatus, errCode, errMsg := a.buildAIInteractionPayload(ctx, userID, sessionID, live)
	if errStatus != 0 {
		writeError(w, errStatus, errCode, errMsg)
		return
	}
	writeJSON(w, 200, payload)
}

func (a *API) replyAIInteraction(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input struct {
		RequestID   string `json:"requestID"`
		Fingerprint string `json:"fingerprint"`
		Action      string `json:"action"`
		OptionID    string `json:"optionID,omitempty"`
		Text        string `json:"text,omitempty"`
	}
	if !decode(w, r, &input) {
		return
	}
	if _, err := terminal.InteractionBytes(input.Action, input.Text); err != nil || input.OptionID != "" {
		writeError(w, 400, "invalid_interaction", "仅支持单键或不含控制字符的 1～4000 字节正文；结构化选项暂不可用")
		return
	}
	if len(input.RequestID) != 64 || len(input.Fingerprint) != 64 {
		writeError(w, 409, "interaction_stale", "交互身份无效，请刷新")
		return
	}
	userID, sessionID := currentUser(r).ID, chi.URLParam(r, "id")
	request, ok := aiInteractionRequests.consume(input.RequestID, a, userID, sessionID, input.Fingerprint, time.Now())
	if !ok {
		writeError(w, 409, "interaction_stale", "画面身份过期或已使用，请刷新；不会自动重试")
		return
	}
	live, err := a.terminals.Get(userID, sessionID)
	if err != nil || live != request.live {
		writeError(w, 409, "interaction_stale", "终端连接已变化，请刷新")
		return
	}
	deadline := time.Now().Add(8 * time.Second)
	if request.expires.Before(deadline) {
		deadline = request.expires
	}
	ctx, cancel := context.WithDeadline(r.Context(), deadline)
	defer cancel()
	n, err := live.WriteInteraction(ctx, request.fingerprint, input.Action, input.Text)
	if err != nil {
		switch {
		case errors.Is(err, terminal.ErrInteractionStale):
			writeError(w, 409, "interaction_stale", "终端画面或输入状态已变化，请刷新")
		case errors.Is(err, terminal.ErrInteractionTextUnavailable):
			writeError(w, 409, "interaction_text_unavailable", "CLI 未启用粘贴保护，请在终端输入正文")
		default:
			writeError(w, 409, "interaction_uncertain", "按键写入结果未确认，请核对终端；不要自动重试")
		}
		return
	}
	writeJSON(w, 200, map[string]any{"success": true, "status": "written", "bytes": n, "refreshRequired": true})
}
