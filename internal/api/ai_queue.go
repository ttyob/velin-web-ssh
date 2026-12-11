package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/pkg/sftp"
	"github.com/ttyob/velin-web-ssh/internal/sessionbridge"
	"github.com/ttyob/velin-web-ssh/internal/store"
	"github.com/ttyob/velin-web-ssh/internal/terminal"
)

func (a *API) registerAIQueueRoutes(r chi.Router) {
	r.Get("/api/sessions/{id}/ai-queue", a.getAIQueue)
	r.Post("/api/sessions/{id}/ai-queue", a.enqueueAIQueue)
	r.Post("/api/sessions/{id}/ai-queue/control", a.controlAIQueue)
	r.Patch("/api/sessions/{id}/ai-queue/{taskID}", a.editAIQueue)
	r.Delete("/api/sessions/{id}/ai-queue/{taskID}", a.deleteAIQueue)
}
func (a *API) ownedAIQueue(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	user, id := currentUser(r).ID, chi.URLParam(r, "id")
	record, err := a.store.Terminal(user, id)
	if err != nil || record.Status == "ended" {
		writeError(w, 404, "session_unavailable", "会话不存在或已结束")
		return "", "", false
	}
	return user, id, true
}
func (a *API) queueResponse(w http.ResponseWriter, q store.AIQueue, err error) {
	if err != nil {
		status := 400
		if errors.Is(err, store.ErrAIQueueConflict) {
			status = 409
		}
		writeError(w, status, "ai_queue_conflict", err.Error())
		return
	}
	writeJSON(w, 200, q)
}
func (a *API) getAIQueue(w http.ResponseWriter, r *http.Request) {
	u, s, ok := a.ownedAIQueue(w, r)
	if !ok {
		return
	}
	q, e := a.store.AIQueue(u, s)
	a.queueResponse(w, q, e)
}
func validateAIPrompt(t *store.AIPromptTask) error {
	if len(t.ID) < 8 || len(t.ID) > 100 || strings.ContainsAny(t.ID, "/\\\x00") {
		return errors.New("任务 ID 无效")
	}
	t.Text = strings.TrimSpace(t.Text)
	if len(t.Attachments) > 20 || len(t.Text) > 48<<10 || !utf8.ValidString(t.Text) {
		return errors.New("任务内容或附件过多")
	}
	if t.Text == "" && len(t.Attachments) == 0 {
		return errors.New("任务不能为空")
	}
	for _, r := range t.Text {
		if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' {
			return errors.New("任务包含不支持的控制字符")
		}
	}
	if t.CLI != "codex" && t.CLI != "claude" && t.CLI != "agy" {
		return errors.New("仅支持 Codex、Claude Code 和 Antigravity 队列")
	}
	if !path.IsAbs(t.Directory) || path.Clean(t.Directory) != t.Directory || strings.ContainsRune(t.Directory, 0) || len(t.Directory) > 4096 {
		return errors.New("项目目录无效")
	}
	if len(t.Record) > 512 || strings.ContainsAny(t.Record, "/\\\x00") {
		return errors.New("会话记录无效")
	}
	for _, f := range t.Attachments {
		if !path.IsAbs(f.RemotePath) || path.Clean(f.RemotePath) != f.RemotePath || path.Dir(f.RemotePath) != path.Join(t.Directory, "clipboard") || !strings.HasPrefix(path.Base(f.RemotePath), "clipboard-") || strings.ContainsAny(f.RemotePath, "\x00\r\n\x1b") || len(f.RemotePath) > 4096 {
			return errors.New("附件必须位于当前项目 clipboard 目录")
		}
	}
	if len(aiPromptPayload(*t)) > 48<<10 {
		return errors.New("任务和附件路径合计不能超过 48 KiB")
	}
	return nil
}
func aiPromptPayload(t store.AIPromptTask) string {
	text := t.Text
	for _, f := range t.Attachments {
		if text != "" {
			text += "\n"
		}
		name := f.RemotePath
		if strings.ContainsAny(name, " \t\"\\") {
			name = "\"" + strings.NewReplacer("\\", "\\\\", "\"", "\\\"").Replace(name) + "\""
		}
		text += name
	}
	return text
}
func (a *API) enqueueAIQueue(w http.ResponseWriter, r *http.Request) {
	u, s, ok := a.ownedAIQueue(w, r)
	if !ok {
		return
	}
	var in struct {
		Task   store.AIPromptTask `json:"task"`
		Paused bool               `json:"paused"`
	}
	if !decode(w, r, &in) {
		return
	}
	if err := validateAIPrompt(&in.Task); err != nil {
		writeError(w, 400, "invalid_ai_task", err.Error())
		return
	}
	q, err := a.store.EnqueueAIPrompt(u, s, in.Task, in.Paused)
	a.queueResponse(w, q, err)
}
func (a *API) controlAIQueue(w http.ResponseWriter, r *http.Request) {
	u, s, ok := a.ownedAIQueue(w, r)
	if !ok {
		return
	}
	var in struct {
		Action   string `json:"action"`
		Revision int64  `json:"revision"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Revision < 0 {
		writeError(w, 400, "invalid_revision", "队列版本无效")
		return
	}
	q, e := a.store.ChangeAIQueue(u, s, in.Revision, func(q *store.AIQueue) error {
		switch in.Action {
		case "pause":
			q.Paused = true
			q.Message = "队列已暂停"
		case "resume":
			for _, t := range q.Tasks {
				if t.Status == "dispatching" || t.Status == "unknown" || t.Status == "failed" {
					return fmt.Errorf("%w：请先处理失败或结果未确认的任务", store.ErrAIQueueConflict)
				}
			}
			q.Paused = false
			q.Message = ""
			q.WaitingSignature = ""
			q.WaitingSince = 0
		case "clear":
			for _, t := range q.Tasks {
				if t.Status == "dispatching" {
					return store.ErrAIQueueConflict
				}
			}
			for i := range q.Tasks {
				if q.Tasks[i].Pending() {
					q.Tasks[i].Status = "canceled"
					q.Tasks[i].UpdatedAt = time.Now().UnixMilli()
				}
			}
			q.Paused = false
			q.Message = ""
			q.WaitingSignature = ""
			q.WaitingSince = 0
		default:
			return errors.New("不支持的队列操作")
		}
		return nil
	})
	a.queueResponse(w, q, e)
}
func (a *API) editAIQueue(w http.ResponseWriter, r *http.Request) {
	u, s, ok := a.ownedAIQueue(w, r)
	if !ok {
		return
	}
	var in struct {
		Action   string `json:"action"`
		Text     string `json:"text"`
		Revision int64  `json:"revision"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Revision < 0 {
		writeError(w, 400, "invalid_revision", "队列版本无效")
		return
	}
	q, e := a.store.ChangeAIQueue(u, s, in.Revision, func(q *store.AIQueue) error {
		for i, t := range q.Tasks {
			if t.ID != chi.URLParam(r, "taskID") {
				continue
			}
			if t.Status != "queued" && t.Status != "failed" {
				return store.ErrAIQueueConflict
			}
			switch in.Action {
			case "edit":
				t.Text = in.Text
				if err := validateAIPrompt(&t); err != nil {
					return err
				}
				t.Status = "queued"
				t.Error = ""
				t.UpdatedAt = time.Now().UnixMilli()
				q.Tasks[i] = t
			case "first", "send":
				if in.Action == "send" {
					t.Text = in.Text
					if err := validateAIPrompt(&t); err != nil {
						return err
					}
					if t.Status != "queued" {
						return store.ErrAIQueueConflict
					}
					q.Paused = false
					q.WaitingSince = 0
					q.WaitingSignature = ""
				}
				q.Tasks = append([]store.AIPromptTask{t}, append(q.Tasks[:i], q.Tasks[i+1:]...)...)
			default:
				return errors.New("不支持的任务操作")
			}
			return nil
		}
		return store.ErrAIQueueConflict
	})
	a.queueResponse(w, q, e)
}
func (a *API) deleteAIQueue(w http.ResponseWriter, r *http.Request) {
	u, s, ok := a.ownedAIQueue(w, r)
	if !ok {
		return
	}
	var in struct {
		Revision int64 `json:"revision"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Revision < 0 {
		writeError(w, 400, "invalid_revision", "队列版本无效")
		return
	}
	q, e := a.store.ChangeAIQueue(u, s, in.Revision, func(q *store.AIQueue) error {
		for i := range q.Tasks {
			t := &q.Tasks[i]
			if t.ID == chi.URLParam(r, "taskID") && t.Pending() {
				if t.Status == "dispatching" {
					return store.ErrAIQueueConflict
				}
				t.Status = "canceled"
				t.UpdatedAt = time.Now().UnixMilli()
				return nil
			}
		}
		return store.ErrAIQueueConflict
	})
	a.queueResponse(w, q, e)
}

type aiQueueObservation struct{ State, CLI, Directory, Record, Signature, Fingerprint string }
type aiQueueDispatcher struct {
	startOnce sync.Once
	api       *API
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
	mu        sync.Mutex
	entries   map[string]*aiQueueEntry
	probe     func(context.Context, store.AIQueue, *aiQueueEntry) (aiQueueObservation, error)
	send      func(context.Context, store.AIQueue, store.AIPromptTask, aiQueueObservation) (int, error)
}
type aiQueueEntry struct {
	busy      bool
	watch     *aiTaskWatch
	idleSince time.Time
	next      time.Time
}

func (a *API) initAIQueueDispatcher() {
	ctx, cancel := context.WithCancel(context.Background())
	d := &aiQueueDispatcher{api: a, ctx: ctx, cancel: cancel, entries: map[string]*aiQueueEntry{}}
	d.probe = d.probeLive
	d.send = d.sendLive
	a.aiQueue = d
}
func (d *aiQueueDispatcher) start() {
	d.startOnce.Do(func() {
		if err := d.api.store.RecoverAIQueues(); err != nil {
			slog.Error("recover AI prompt queues", "error", err)
			return
		}
		d.wg.Add(1)
		go d.loop()
	})
}
func (d *aiQueueDispatcher) stop() {
	d.cancel()
	done := make(chan struct{})
	go func() { d.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(15 * time.Second):
	}
}
func (d *aiQueueDispatcher) loop() {
	defer d.wg.Done()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	sem := make(chan struct{}, 4)
	for {
		select {
		case <-d.ctx.Done():
			return
		case <-ticker.C:
			queues, err := d.api.store.DueAIQueues(time.Now().UnixMilli())
			if err != nil {
				slog.Error("list AI prompt queues", "error", err)
				continue
			}
			for _, q := range queues {
				select {
				case sem <- struct{}{}:
				default:
					continue
				}
				key := aiTaskKey(q.UserID, q.SessionID)
				d.mu.Lock()
				entry := d.entries[key]
				if entry == nil {
					entry = &aiQueueEntry{}
					d.entries[key] = entry
				}
				if entry.busy {
					d.mu.Unlock()
					<-sem
					continue
				}
				entry.busy = true
				d.mu.Unlock()
				_ = d.api.store.ScheduleAIQueue(q.UserID, q.SessionID, time.Now().Add(4*time.Second).UnixMilli())
				d.wg.Add(1)
				go func(q store.AIQueue, e *aiQueueEntry) {
					defer d.wg.Done()
					defer func() { d.mu.Lock(); e.busy = false; d.mu.Unlock(); <-sem }()
					ctx, cancel := context.WithTimeout(d.ctx, 12*time.Second)
					defer cancel()
					d.step(ctx, q, e)
				}(q, entry)
			}
		}
	}
}
func (d *aiQueueDispatcher) notice(q store.AIQueue, message string, pause bool) {
	_, err := d.api.store.ChangeAIQueue(q.UserID, q.SessionID, -1, func(v *store.AIQueue) error {
		v.Message = message
		if pause {
			v.Paused = true
		}
		return nil
	})
	if err != nil {
		slog.Error("record AI queue status", "error", err)
	}
}
func (d *aiQueueDispatcher) step(ctx context.Context, q store.AIQueue, e *aiQueueEntry) {
	q, err := d.api.store.AIQueue(q.UserID, q.SessionID)
	if err != nil || q.Paused {
		return
	}
	var head *store.AIPromptTask
	for i := range q.Tasks {
		if q.Tasks[i].Pending() {
			head = &q.Tasks[i]
			break
		}
	}
	if head != nil && head.Status == "dispatching" && time.Since(time.UnixMilli(head.UpdatedAt)) > 30*time.Second {
		_, _ = d.api.store.ChangeAIQueue(q.UserID, q.SessionID, -1, func(v *store.AIQueue) error {
			v.Paused = true
			v.Message = "投递结果未确认，可能已发送，请核对终端后删除该记录再继续"
			for i := range v.Tasks {
				if v.Tasks[i].ID == head.ID && v.Tasks[i].Status == "dispatching" {
					v.Tasks[i].Status = "unknown"
					v.Tasks[i].Error = v.Message
				}
			}
			return nil
		})
		return
	}
	if head == nil || head.Status != "queued" {
		return
	}
	user, err := d.api.store.UserByID(q.UserID)
	if err != nil || user.Disabled {
		d.notice(q, "账号不可用，队列已暂停", true)
		return
	}
	record, err := d.api.store.Terminal(q.UserID, q.SessionID)
	if err != nil || record.Status == "ended" {
		d.notice(q, "会话已结束，队列已暂停", true)
		return
	}
	observation, err := d.probe(ctx, q, e)
	if err != nil {
		e.idleSince = time.Time{}
		d.notice(q, "等待终端或 AI 会话恢复", false)
		return
	}
	if head.Record != "" && observation.Record == "" {
		e.idleSince = time.Time{}
		d.notice(q, "等待确认当前 AI 会话记录", false)
		return
	}
	if head.CLI != observation.CLI || path.Clean(head.Directory) != path.Clean(observation.Directory) || (head.Record != "" && head.Record != observation.Record) {
		d.notice(q, "AI 会话或项目目录已变化，请核对后重新添加任务", true)
		return
	}
	if q.WaitingSince != 0 {
		if observation.State == aiTaskStateRunning || observation.State == aiTaskStateAwaiting || (observation.Signature != "" && observation.Signature != q.WaitingSignature) {
			q, err = d.api.store.ChangeAIQueue(q.UserID, q.SessionID, -1, func(v *store.AIQueue) error { v.WaitingSince = 0; v.WaitingSignature = ""; return nil })
			if err != nil {
				return
			}
		} else if time.Since(time.UnixMilli(q.WaitingSince)) > 45*time.Second {
			d.notice(q, "上一任务已写入，但尚未确认执行，请核对终端后继续队列", true)
			return
		} else {
			d.notice(q, "等待上一任务进入 AI", false)
			return
		}
	}
	if observation.State != aiTaskStateIdle && !(observation.State == aiTaskStatePending && head.Record == "") {
		e.idleSince = time.Time{}
		message := "等待 AI 完成当前任务"
		if observation.State == aiTaskStateAwaiting {
			message = "等待你处理终端确认"
		}
		d.notice(q, message, false)
		return
	}
	if e.idleSince.IsZero() {
		e.idleSince = time.Now()
		return
	}
	if time.Since(e.idleSince) < 1200*time.Millisecond {
		return
	}
	claimed, err := d.api.store.ChangeAIQueue(q.UserID, q.SessionID, q.Revision, func(v *store.AIQueue) error {
		if v.Paused {
			return store.ErrAIQueueConflict
		}
		for i := range v.Tasks {
			if v.Tasks[i].Pending() {
				if v.Tasks[i].ID != head.ID || v.Tasks[i].Status != "queued" {
					return store.ErrAIQueueConflict
				}
				v.Tasks[i].Status = "dispatching"
				v.Tasks[i].UpdatedAt = time.Now().UnixMilli()
				v.Message = "正在投递任务"
				return nil
			}
		}
		return store.ErrAIQueueConflict
	})
	if err != nil {
		return
	}
	n, sendErr := d.send(ctx, claimed, *head, observation)
	_, err = d.api.store.ChangeAIQueue(q.UserID, q.SessionID, -1, func(v *store.AIQueue) error {
		for i := range v.Tasks {
			t := &v.Tasks[i]
			if t.ID != head.ID || t.Status != "dispatching" {
				continue
			}
			t.UpdatedAt = time.Now().UnixMilli()
			if sendErr == nil {
				t.Status = "sent"
				t.Error = ""
				v.WaitingSince = t.UpdatedAt
				v.WaitingSignature = observation.Signature
				v.Message = "已投递，等待 AI 执行"
			} else if n == 0 && (errors.Is(sendErr, terminal.ErrInteractionStale) || errors.Is(sendErr, terminal.ErrInteractionTextUnavailable) || errors.Is(sendErr, store.ErrAIQueueConflict)) {
				t.Status = "queued"
				v.Message = "终端状态变化，等待安全投递"
			} else {
				t.Status = "unknown"
				if errors.Is(sendErr, errAIQueueAttachment) {
					t.Status = "failed"
				}
				t.Error = sendErr.Error()
				v.Paused = true
				v.Message = "投递结果未确认，可能已发送；请核对终端后删除该记录再继续"
				if t.Status == "failed" {
					v.Message = "任务附件无法读取，请删除或修正任务后继续"
				}
			}
		}
		return nil
	})
	if err != nil {
		slog.Error("persist AI prompt delivery outcome", "error", err)
	}
	e.idleSince = time.Time{}
}

var errAIQueueAttachment = errors.New("任务附件无法读取")

func (d *aiQueueDispatcher) probeLive(ctx context.Context, q store.AIQueue, e *aiQueueEntry) (aiQueueObservation, error) {
	live, err := d.api.terminals.Get(q.UserID, q.SessionID)
	if err != nil {
		return aiQueueObservation{}, err
	}
	client := live.SSHClient()
	if client == nil {
		return aiQueueObservation{}, errors.New("SSH unavailable")
	}
	channel, err := client.NewSession()
	if err != nil {
		return aiQueueObservation{}, err
	}
	defer channel.Close()
	stop := context.AfterFunc(ctx, func() { _ = channel.Close() })
	defer stop()
	stdin, err := channel.StdinPipe()
	if err != nil {
		return aiQueueObservation{}, err
	}
	stdout, err := channel.StdoutPipe()
	if err != nil {
		return aiQueueObservation{}, err
	}
	if err = channel.RequestSubsystem("sftp"); err != nil {
		return aiQueueObservation{}, err
	}
	files, err := sftp.NewClientPipe(stdout, stdin)
	if err != nil {
		return aiQueueObservation{}, err
	}
	defer files.Close()
	if e.watch == nil {
		e.watch = d.api.aiTasks.newWatch(q.UserID, q.SessionID, false)
	}
	// A terminal can restart an AI process without replacing its SSH transport.
	// Never use a previous process's cached record to authorize a queued write.
	e.watch.probe.record = ""
	e.watch.probe.processRecord = ""
	e.watch.probe.processDir = ""
	e.watch.probe.sftpClient = files
	e.watch.probe.sshClient = client
	defer func() { e.watch.probe.sftpClient = nil; e.watch.probe.sshClient = nil }()
	snapshot := d.api.aiTasks.probeWatch(ctx, e.watch)
	out := aiQueueObservation{State: snapshot.State, CLI: snapshot.CLI, Directory: snapshot.Directory, Record: e.watch.probe.record, Signature: snapshot.TranscriptSignature}
	if snapshot.State == aiTaskStateUnavailable || snapshot.State == aiTaskStateError {
		return out, errors.New(snapshot.Detail)
	}
	if snapshot.State == aiTaskStateIdle || snapshot.State == aiTaskStatePending {
		observation, err := live.ObserveInteraction(ctx)
		if err != nil {
			return out, err
		}
		if out.Record != "" && e.watch.probe.processRecord == "" && resumeSessionID(observation.Foreground, out.CLI) == "" {
			return out, errors.New("等待确认当前 AI 进程的会话记录")
		}
		cli, _ := detectAICLI(observation.Foreground)
		if cli != out.CLI {
			return out, terminal.ErrInteractionStale
		}
		text := ""
		if observation.Screen.Capture != nil {
			text = terminalPlainText(*observation.Screen.Capture)
		} else {
			text = terminalPlainText(sessionbridge.RenderText(observation.Screen.Raw, observation.Screen.Cols, observation.Screen.Rows, max(2, observation.Screen.Rows)))
		}
		if detectTerminalConfirmation(out.CLI, text) != nil {
			out.State = aiTaskStateAwaiting
			return out, nil
		}
		out.Fingerprint = observation.Fingerprint
	}
	return out, nil
}
func (d *aiQueueDispatcher) sendLive(ctx context.Context, q store.AIQueue, t store.AIPromptTask, o aiQueueObservation) (int, error) {
	live, err := d.api.terminals.Get(q.UserID, q.SessionID)
	if err != nil {
		return 0, store.ErrAIQueueConflict
	}
	latest, err := d.api.store.AIQueue(q.UserID, q.SessionID)
	if err != nil {
		return 0, err
	}
	if latest.Paused {
		return 0, store.ErrAIQueueConflict
	}
	if len(t.Attachments) > 0 {
		client := live.SSHClient()
		if client == nil {
			return 0, store.ErrAIQueueConflict
		}
		channel, err := client.NewSession()
		if err != nil {
			return 0, store.ErrAIQueueConflict
		}
		defer channel.Close()
		stop := context.AfterFunc(ctx, func() { _ = channel.Close() })
		defer stop()
		in, err := channel.StdinPipe()
		if err != nil {
			return 0, err
		}
		out, err := channel.StdoutPipe()
		if err != nil {
			return 0, err
		}
		if err = channel.RequestSubsystem("sftp"); err != nil {
			return 0, err
		}
		files, err := sftp.NewClientPipe(out, in)
		if err != nil {
			return 0, err
		}
		defer files.Close()
		for _, f := range t.Attachments {
			info, err := files.Lstat(f.RemotePath)
			if err != nil || !info.Mode().IsRegular() {
				return 0, fmt.Errorf("%w：%s", errAIQueueAttachment, f.Label)
			}
		}
	}
	return live.WriteAIPromptObserved(ctx, o.Fingerprint, aiPromptPayload(t))
}
