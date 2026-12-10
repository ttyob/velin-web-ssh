package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/ttyob/velin-web-ssh/internal/agent"
	"github.com/ttyob/velin-web-ssh/internal/store"
)

func (a *API) registerQuickChatRoutes(r chi.Router) {
	r.Get("/api/ai/chats", a.listQuickChats)
	r.Post("/api/ai/chats", a.createQuickChat)
	r.Get("/api/ai/chats/{chatID}", a.getQuickChat)
	r.Patch("/api/ai/chats/{chatID}", a.renameQuickChat)
	r.Delete("/api/ai/chats/{chatID}", a.deleteQuickChat)
	r.Post("/api/ai/chats/{chatID}/stream", a.streamQuickChat)
	r.Get("/api/ai/chat", a.getQuickChat)
	r.Delete("/api/ai/chat", a.clearQuickChat)
	r.Post("/api/ai/chat/stream", a.streamQuickChat)
	r.Post("/api/ai/chat/images", a.uploadQuickChatImage)
	r.Get("/api/ai/chat/images/{imageID}", a.getQuickChatImage)
}
func quickChatLockKey(r *http.Request) string {
	userID := currentUser(r).ID
	id := chi.URLParam(r, "chatID")
	if id == "" || id == "legacy-"+userID {
		return userID
	}
	return userID + "\x00" + id
}
func (a *API) listQuickChats(w http.ResponseWriter, r *http.Request) {
	chats, err := a.store.QuickChats(currentUser(r).ID)
	if err != nil {
		writeError(w, 500, "chat_load", "无法读取会话列表")
		return
	}
	writeJSON(w, 200, map[string]any{"chats": chats, "configured": a.agents.AIConfig().Configured(), "defaultModel": a.agents.AIConfig().Model})
}
func (a *API) createQuickChat(w http.ResponseWriter, r *http.Request) {
	chat := store.QuickChat{ID: uuid.NewString(), Title: "新对话", Model: a.agents.AIConfig().Model, Messages: []store.QuickChatMessage{}}
	if err := a.store.SaveQuickChat(currentUser(r).ID, &chat); err != nil {
		writeError(w, 500, "chat_save", "无法新建会话")
		return
	}
	writeJSON(w, 201, chat)
}
func (a *API) renameQuickChat(w http.ResponseWriter, r *http.Request) {
	unlock, ok := a.lockQuickChat(w, r)
	if !ok {
		return
	}
	defer unlock()
	var request struct {
		Revision int64  `json:"revision"`
		Title    string `json:"title"`
	}
	if !decode(w, r, &request) {
		return
	}
	request.Title = strings.TrimSpace(request.Title)
	if request.Title == "" || len([]rune(request.Title)) > 80 || strings.ContainsAny(request.Title, "\x00\r\n") {
		writeError(w, 400, "chat_title", "名称需为 1–80 个字符")
		return
	}
	chat, err := a.store.QuickChat(currentUser(r).ID, chi.URLParam(r, "chatID"))
	if err != nil {
		writeError(w, 404, "chat_missing", "会话不存在")
		return
	}
	if chat.Revision != request.Revision {
		writeError(w, 409, "chat_changed", "会话已更新，请刷新后重试")
		return
	}
	chat.Title = request.Title
	if err = a.store.SaveQuickChat(currentUser(r).ID, &chat); err != nil {
		writeError(w, 409, "chat_changed", "会话已更新，请刷新后重试")
		return
	}
	writeJSON(w, 200, chat)
}
func (a *API) deleteQuickChat(w http.ResponseWriter, r *http.Request) {
	unlock, ok := a.lockQuickChat(w, r)
	if !ok {
		return
	}
	defer unlock()
	var request struct {
		Revision int64 `json:"revision"`
	}
	if !decode(w, r, &request) {
		return
	}
	id := chi.URLParam(r, "chatID")
	chat, err := a.store.QuickChat(currentUser(r).ID, id)
	if err != nil {
		writeError(w, 404, "chat_missing", "会话不存在")
		return
	}
	if chat.Revision != request.Revision {
		writeError(w, 409, "chat_changed", "会话已更新，请刷新后重试")
		return
	}
	if err = a.store.DeleteQuickChat(currentUser(r).ID, id, request.Revision); err != nil {
		writeError(w, 409, "chat_changed", "会话已更新，请刷新后重试")
		return
	}
	writeJSON(w, 200, map[string]bool{"deleted": true})
}
func (a *API) lockQuickChat(w http.ResponseWriter, r *http.Request) (func(), bool) {
	value, _ := a.quickChatLocks.LoadOrStore(quickChatLockKey(r), &sync.Mutex{})
	lock := value.(*sync.Mutex)
	if !lock.TryLock() {
		writeError(w, 409, "chat_busy", "对话正在生成，请稍后再试")
		return nil, false
	}
	return lock.Unlock, true
}
func (a *API) getQuickChat(w http.ResponseWriter, r *http.Request) {
	chat, err := a.store.QuickChat(currentUser(r).ID, chi.URLParam(r, "chatID"))
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, 404, "chat_missing", "会话不存在")
		return
	}
	if err != nil {
		writeError(w, 500, "chat_load", "无法读取对话")
		return
	}
	_, busy := a.quickChatLocks.Load(quickChatLockKey(r))
	// Persisted streaming messages are interrupted if the process stopped unexpectedly.
	if busy {
		v, _ := a.quickChatLocks.Load(quickChatLockKey(r))
		if v.(*sync.Mutex).TryLock() {
			v.(*sync.Mutex).Unlock()
			busy = false
		}
	}
	if !busy {
		for i := range chat.Messages {
			if chat.Messages[i].Status == "streaming" {
				chat.Messages[i].Status = "interrupted"
			}
		}
	}
	writeJSON(w, 200, map[string]any{"chat": chat, "configured": a.agents.AIConfig().Configured(), "defaultModel": a.agents.AIConfig().Model, "busy": busy})
}
func (a *API) clearQuickChat(w http.ResponseWriter, r *http.Request) {
	unlock, ok := a.lockQuickChat(w, r)
	if !ok {
		return
	}
	defer unlock()
	var request struct {
		Revision int64 `json:"revision"`
	}
	if !decode(w, r, &request) {
		return
	}
	chat, err := a.store.QuickChat(currentUser(r).ID, chi.URLParam(r, "chatID"))
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, 404, "chat_missing", "会话不存在")
		return
	}
	if err != nil {
		writeError(w, 500, "chat_load", "无法读取对话")
		return
	}
	if chat.Revision != request.Revision {
		writeError(w, 409, "chat_changed", "对话已在其他窗口更新，请刷新")
		return
	}
	chat.Messages = []store.QuickChatMessage{}
	if err = a.store.SaveQuickChat(currentUser(r).ID, &chat); err != nil {
		writeError(w, 500, "chat_save", "无法保存对话")
		return
	}
	writeJSON(w, 200, chat)
}
func (a *API) uploadQuickChatImage(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, (8<<20)+(64<<10))
	reader, err := r.MultipartReader()
	if err != nil {
		writeError(w, 400, "invalid_image", "请选择图片")
		return
	}
	part, err := reader.NextPart()
	if err != nil || part.FormName() != "image" {
		writeError(w, 400, "invalid_image", "请选择图片")
		return
	}
	defer part.Close()
	raw, err := io.ReadAll(io.LimitReader(part, (8<<20)+1))
	if err != nil || len(raw) > 8<<20 {
		writeError(w, 400, "image_size", "图片不能超过 8 MB")
		return
	}
	cfg, kind, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 20000000 {
		writeError(w, 400, "invalid_image", "请上传有效的 PNG、JPEG 或 GIF 图片（不超过两千万像素）")
		return
	}
	ext := map[string]string{"png": ".png", "jpeg": ".jpg", "gif": ".gif"}[kind]
	if ext == "" {
		writeError(w, 400, "invalid_image", "图片格式不支持")
		return
	}
	id := uuid.NewString()
	name := filepath.Base(part.FileName())
	if len(name) > 200 {
		name = "image" + ext
	}
	fileName := fmt.Sprintf("clipboard-%d-%s%s", time.Now().UnixMilli(), id, ext)
	path := filepath.Join("clipboard", fileName)
	if err = os.MkdirAll("clipboard", 0700); err != nil {
		writeError(w, 500, "image_store", "无法保存图片")
		return
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		writeError(w, 500, "image_store", "无法保存图片")
		return
	}
	_, err = file.Write(raw)
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	item := store.QuickChatImage{ID: id, Name: name, MIME: "image/" + kind}
	if err == nil {
		err = a.store.AddQuickChatImage(currentUser(r).ID, item, path)
	}
	if err != nil {
		_ = os.Remove(path)
		writeError(w, 500, "image_store", "无法保存图片")
		return
	}
	writeJSON(w, 200, item)
}
func (a *API) getQuickChatImage(w http.ResponseWriter, r *http.Request) {
	item, path, err := a.store.QuickChatImage(currentUser(r).ID, chi.URLParam(r, "imageID"))
	if err != nil {
		writeError(w, 404, "image_missing", "图片不存在")
		return
	}
	w.Header().Set("Content-Type", item.MIME)
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFile(w, r, path)
}
func (a *API) streamQuickChat(w http.ResponseWriter, r *http.Request) {
	unlock, ok := a.lockQuickChat(w, r)
	if !ok {
		return
	}
	defer unlock()
	var request struct {
		Revision        int64    `json:"revision"`
		Content         string   `json:"content"`
		ImageIDs        []string `json:"imageIDs"`
		Model           string   `json:"model"`
		ReasoningEffort string   `json:"reasoningEffort"`
		Retry           bool     `json:"retry"`
		EditID          string   `json:"editID"`
	}
	if !decode(w, r, &request) {
		return
	}
	if !a.agents.AIConfig().Configured() {
		writeError(w, 400, "ai_unconfigured", "请先在设置中配置 AI 模型服务")
		return
	}
	if len(request.Content) > 64000 || len(request.Model) > 256 || strings.ContainsRune(request.Model, 0) || len(request.ImageIDs) > 4 {
		writeError(w, 400, "chat_invalid", "消息过长或图片超过 4 张")
		return
	}
	switch request.ReasoningEffort {
	case "", "low", "medium", "high":
	default:
		writeError(w, 400, "chat_invalid", "推理强度无效")
		return
	}
	userID := currentUser(r).ID
	chat, err := a.store.QuickChat(userID, chi.URLParam(r, "chatID"))
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, 404, "chat_missing", "会话不存在")
		return
	}
	if err != nil {
		writeError(w, 500, "chat_load", "无法读取对话")
		return
	}
	if request.Revision != chat.Revision {
		writeError(w, 409, "chat_changed", "对话已在其他窗口更新，请刷新后重试")
		return
	}
	if request.EditID != "" {
		index := -1
		for i, m := range chat.Messages {
			if m.ID == request.EditID && m.Role == "user" {
				index = i
				break
			}
		}
		if index < 0 {
			writeError(w, 400, "chat_invalid", "找不到要编辑的消息")
			return
		}
		chat.Messages = chat.Messages[:index]
	}
	if request.Retry {
		if len(chat.Messages) > 0 && chat.Messages[len(chat.Messages)-1].Role == "assistant" {
			chat.Messages = chat.Messages[:len(chat.Messages)-1]
		}
		if len(chat.Messages) == 0 || chat.Messages[len(chat.Messages)-1].Role != "user" {
			writeError(w, 400, "chat_invalid", "没有可重新生成的提问")
			return
		}
	} else {
		if strings.TrimSpace(request.Content) == "" && len(request.ImageIDs) == 0 {
			writeError(w, 400, "chat_invalid", "请输入问题或添加图片")
			return
		}
		message := store.QuickChatMessage{ID: uuid.NewString(), Role: "user", Content: request.Content, Images: []store.QuickChatImage{}, Status: "complete"}
		for _, id := range request.ImageIDs {
			item, _, err := a.store.QuickChatImage(userID, id)
			if err != nil {
				writeError(w, 400, "image_missing", "图片不存在")
				return
			}
			message.Images = append(message.Images, item)
		}
		chat.Messages = append(chat.Messages, message)
	}
	if len(chat.Messages) > 200 {
		writeError(w, 400, "chat_limit", "当前对话已满，请新建对话")
		return
	}
	chat.Model = strings.TrimSpace(request.Model)
	if chat.Model == "" {
		chat.Model = a.agents.AIConfig().Model
	}
	chat.ReasoningEffort = request.ReasoningEffort
	if chat.Title == "" || chat.Title == "新对话" {
		title := []rune(strings.Join(strings.Fields(chat.Messages[0].Content), " "))
		if len(title) > 32 {
			title = title[:32]
		}
		chat.Title = string(title)
		if chat.Title == "" {
			chat.Title = "图片对话"
		}
	}
	history := make([]agent.GeneralMessage, 0, len(chat.Messages))
	total := 0
	for _, m := range chat.Messages {
		if m.Content == "" && len(m.Images) == 0 {
			continue
		}
		var content any = m.Content
		total += len(m.Content)
		if len(m.Images) > 0 {
			parts := []map[string]any{{"type": "text", "text": m.Content}}
			for _, item := range m.Images {
				_, path, err := a.store.QuickChatImage(userID, item.ID)
				if err != nil {
					writeError(w, 400, "image_missing", "历史图片不存在")
					return
				}
				file, err := os.Open(path)
				if err != nil {
					writeError(w, 400, "image_missing", "历史图片无法读取")
					return
				}
				raw, err := io.ReadAll(io.LimitReader(file, (8<<20)+1))
				file.Close()
				if err != nil || len(raw) > 8<<20 {
					writeError(w, 400, "image_missing", "历史图片无效")
					return
				}
				total += len(raw) * 4 / 3
				if total > 32<<20 {
					writeError(w, 400, "chat_limit", "对话图片过多，请新建对话")
					return
				}
				parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": "data:" + item.MIME + ";base64," + base64.StdEncoding.EncodeToString(raw)}})
			}
			content = parts
		}
		if total > 32<<20 {
			writeError(w, 400, "chat_limit", "对话过长，请新建对话")
			return
		}
		history = append(history, agent.GeneralMessage{Role: m.Role, Content: content})
	}
	chat.Messages = append(chat.Messages, store.QuickChatMessage{ID: uuid.NewString(), Role: "assistant", Images: []store.QuickChatImage{}, Status: "streaming"})
	if err = a.store.SaveQuickChat(userID, &chat); err != nil {
		writeError(w, 500, "chat_save", "无法保存对话")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	send := func(event string, value any) error {
		raw, err := json.Marshal(value)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, raw)
		if err != nil {
			return err
		}
		return http.NewResponseController(w).Flush()
	}
	assistant := &chat.Messages[len(chat.Messages)-1]
	if err = send("state", chat); err != nil {
		assistant.Status = "interrupted"
		_ = a.store.SaveQuickChat(userID, &chat)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	saved := time.Now()
	deltas := make(chan agent.GeneralDelta)
	finished := make(chan error, 1)
	go func() {
		finished <- a.agents.GeneralChatStream(ctx, history, agent.ChatOptions{Model: chat.Model, ReasoningEffort: chat.ReasoningEffort}, func(delta agent.GeneralDelta) error {
			select {
			case deltas <- delta:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	handleDelta := func(delta agent.GeneralDelta) error {
		assistant.Content += delta.Content
		assistant.Reasoning += delta.Reasoning
		if delta.TotalTokens > 0 {
			assistant.TotalTokens = delta.TotalTokens
		}
		if len(assistant.Content)+len(assistant.Reasoning) > 2<<20 {
			return errors.New("回复过长")
		}
		if time.Since(saved) > time.Second {
			if err := a.store.SaveQuickChat(userID, &chat); err != nil {
				return err
			}
			saved = time.Now()
		}
		return send("delta", delta)
	}
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
streamLoop:
	for {
		select {
		case delta := <-deltas:
			if err = handleDelta(delta); err != nil {
				break streamLoop
			}
		case err = <-finished:
			break streamLoop
		case <-heartbeat.C:
			if err = send("heartbeat", struct{}{}); err != nil {
				break streamLoop
			}
		case <-ctx.Done():
			err = ctx.Err()
			break streamLoop
		}
	}
	cancel()

	assistant.Status = "complete"
	if err != nil {
		assistant.Status = "interrupted"
	}
	if err == nil && assistant.Content == "" && assistant.Reasoning == "" {
		err = errors.New("AI 返回了空回复")
		assistant.Status = "interrupted"
	}
	if saveErr := a.store.SaveQuickChat(userID, &chat); saveErr != nil {
		_ = send("error", map[string]string{"message": "保存回复失败，请刷新确认"})
		return
	}
	if err != nil {
		_ = send("error", map[string]string{"message": err.Error()})
	}
	_ = send("done", chat)
}
