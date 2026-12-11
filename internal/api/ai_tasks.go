package api

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/gorilla/websocket"
	"github.com/pkg/sftp"
	"github.com/ttyob/velin-web-ssh/internal/sessionbridge"
	"github.com/ttyob/velin-web-ssh/internal/telegram"
	"golang.org/x/crypto/ssh"
)

// Server-side AI task center. It watches the AI CLI sessions the user has
// opened, derives running / awaiting-approval / idle from the transcript and
// the live screen, and fans state changes out to WebSocket subscribers and
// Telegram. Polling is tiered: running sessions are checked every couple of
// seconds while idle or disconnected ones back off, so a phone that locked its
// screen still gets told when a task needs attention.
const (
	aiTaskStatePending     = "pending"
	aiTaskStateRunning     = "running"
	aiTaskStateAwaiting    = "awaiting_input"
	aiTaskStateIdle        = "idle"
	aiTaskStateUnavailable = "unavailable"
	aiTaskStateError       = "error"

	aiTaskPollRunning     = 2 * time.Second
	aiTaskPollIdle        = 15 * time.Second
	aiTaskPollUnavailable = 30 * time.Second
	aiTaskProbeTimeout    = 8 * time.Second
	aiTaskStateDebounce   = 1200 * time.Millisecond
	aiTaskRecheck         = 800 * time.Millisecond
	aiTaskMaxPerUser      = 8
	aiTaskMaxPerTick      = 6
	aiTaskWorkers         = 4
	aiTaskQuietWindow     = 45 * time.Second
	aiTaskRetention       = 24 * time.Hour
	aiTaskNoticeQueue     = 64
)

type aiTaskSnapshot struct {
	TranscriptSignature string    `json:"-"`
	SessionID           string    `json:"sessionID"`
	Name                string    `json:"name,omitempty"`
	HostID              string    `json:"hostID,omitempty"`
	HostName            string    `json:"hostName,omitempty"`
	CLI                 string    `json:"cli,omitempty"`
	Label               string    `json:"label,omitempty"`
	Directory           string    `json:"directory,omitempty"`
	State               string    `json:"state"`
	PendingTitle        string    `json:"pendingTitle,omitempty"`
	LastMessage         string    `json:"lastMessage,omitempty"`
	TurnStarted         time.Time `json:"turnStarted,omitempty"`
	LastSeconds         int64     `json:"lastTurnSeconds,omitempty"`
	UpdatedAt           time.Time `json:"updatedAt"`
	Detail              string    `json:"detail,omitempty"`
	Notify              bool      `json:"notifyTelegram"`
}

type aiTaskEvent struct {
	Type     string         `json:"type"`
	Task     aiTaskSnapshot `json:"task"`
	Previous string         `json:"previous,omitempty"`
	userID   string
}

func aiTaskEventOf(userID string, task aiTaskSnapshot, previous string) aiTaskEvent {
	return aiTaskEvent{Type: "task", Task: task, Previous: previous, userID: userID}
}

// aiTaskNotice is the subset the notifier needs. The API layer translates it
// into telegram.AITaskNotice so the task center stays transport agnostic.
type aiTaskNotice struct {
	userID   string
	task     aiTaskSnapshot
	previous string
	kind     string
	duration time.Duration
}

type aiTaskProbe struct {
	sshClient     *ssh.Client
	sftpClient    *sftp.Client
	record        string
	processRecord string
	processDir    string
}

func (p *aiTaskProbe) close() {
	if p.sftpClient != nil {
		_ = p.sftpClient.Close()
		p.sftpClient = nil
	}
	p.sshClient = nil
	p.record = ""
	p.processRecord = ""
	p.processDir = ""
}

type aiTaskWatch struct {
	mu           sync.Mutex
	userID       string
	sessionID    string
	notify       bool
	snapshot     aiTaskSnapshot
	probe        aiTaskProbe
	lastClientAt time.Time
	nextAt       time.Time
	inFlight     bool
	removed      bool
	pendingState string
	pendingSince time.Time
}

type aiTaskCenter struct {
	api         *API
	mu          sync.Mutex
	watches     map[string]*aiTaskWatch
	subscribers map[int64]aiTaskSubscriber
	nextSubID   int64
	notify      func(context.Context, aiTaskNotice)
	notices     chan aiTaskNotice
	stopCh      chan struct{}
	startOnce   sync.Once
	stopOnce    sync.Once
	wg          sync.WaitGroup
}

type aiTaskSubscriber struct {
	userID  string
	channel chan aiTaskEvent
}

func newAITaskCenter(api *API) *aiTaskCenter {
	return &aiTaskCenter{
		api:         api,
		watches:     make(map[string]*aiTaskWatch),
		subscribers: make(map[int64]aiTaskSubscriber),
		notices:     make(chan aiTaskNotice, aiTaskNoticeQueue),
		stopCh:      make(chan struct{}),
	}
}

func (c *aiTaskCenter) start() {
	c.startOnce.Do(func() {
		c.wg.Add(2)
		go func() { defer c.wg.Done(); c.loop() }()
		go func() { defer c.wg.Done(); c.noticeLoop() }()
	})
}

func (c *aiTaskCenter) stop() {
	c.stopOnce.Do(func() { close(c.stopCh) })
	done := make(chan struct{})
	go func() { c.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
	}
	c.mu.Lock()
	for _, watch := range c.watches {
		watch.mu.Lock()
		watch.removed = true
		if !watch.inFlight {
			watch.probe.close()
		}
		watch.mu.Unlock()
	}
	c.watches = map[string]*aiTaskWatch{}
	for id, subscriber := range c.subscribers {
		close(subscriber.channel)
		delete(c.subscribers, id)
	}
	c.mu.Unlock()
}

func aiTaskKey(userID, sessionID string) string { return userID + "\x00" + sessionID }

func aiTaskDelay(state string) time.Duration {
	switch state {
	case aiTaskStateRunning, aiTaskStateAwaiting:
		return aiTaskPollRunning
	case aiTaskStateIdle:
		return aiTaskPollIdle
	default:
		return aiTaskPollUnavailable
	}
}

// touch records that a client opened this conversation. It registers the
// session if it was not watched yet and refreshes the retention clock.
func (c *aiTaskCenter) touch(userID, sessionID string) {
	if c == nil || userID == "" || sessionID == "" {
		return
	}
	c.mu.Lock()
	watch := c.watches[aiTaskKey(userID, sessionID)]
	if watch == nil {
		count := 0
		for _, item := range c.watches {
			if item.userID == userID {
				count++
			}
		}
		if count >= aiTaskMaxPerUser {
			c.mu.Unlock()
			return
		}
		watch = c.newWatch(userID, sessionID, true)
		c.watches[watchKey(watch)] = watch
	}
	c.mu.Unlock()
	watch.mu.Lock()
	watch.lastClientAt = time.Now()
	watch.mu.Unlock()
}

func watchKey(watch *aiTaskWatch) string { return aiTaskKey(watch.userID, watch.sessionID) }

// seen refreshes the presence clock for an already-watched session. The client
// sends a keepalive every 25s while the conversation stays open, so the 45s
// Telegram quiet window keeps holding instead of expiring mid-conversation.
func (c *aiTaskCenter) seen(userID, sessionID string) {
	if c == nil || userID == "" || sessionID == "" {
		return
	}
	c.mu.Lock()
	watch := c.watches[aiTaskKey(userID, sessionID)]
	c.mu.Unlock()
	if watch == nil {
		return
	}
	watch.mu.Lock()
	watch.lastClientAt = time.Now()
	watch.mu.Unlock()
}

func (c *aiTaskCenter) newWatch(userID, sessionID string, notify bool) *aiTaskWatch {
	now := time.Now()
	snapshot := aiTaskSnapshot{
		SessionID: sessionID,
		State:     aiTaskStatePending,
		UpdatedAt: now.UTC(),
		Notify:    notify,
	}
	if c.api != nil && c.api.store != nil {
		if record, err := c.api.store.Terminal(userID, sessionID); err == nil {
			snapshot.Name = record.Name
			snapshot.HostID = record.HostID
			if host, hostErr := c.api.store.Host(userID, record.HostID); hostErr == nil {
				snapshot.HostName = host.Name
			}
		}
	}
	return &aiTaskWatch{
		userID:       userID,
		sessionID:    sessionID,
		notify:       notify,
		snapshot:     snapshot,
		lastClientAt: now,
		nextAt:       now,
	}
}

func (c *aiTaskCenter) watch(userID, sessionID string, notify bool) (aiTaskSnapshot, error) {
	if c == nil {
		return aiTaskSnapshot{}, errors.New("任务中心不可用")
	}
	if strings.TrimSpace(sessionID) == "" {
		return aiTaskSnapshot{}, errors.New("缺少会话 ID")
	}
	if c.api == nil || c.api.terminals == nil {
		return aiTaskSnapshot{}, errors.New("终端当前未连接")
	}
	if _, err := c.api.terminals.Get(userID, sessionID); err != nil {
		return aiTaskSnapshot{}, errors.New("终端当前未连接")
	}
	c.mu.Lock()
	key := aiTaskKey(userID, sessionID)
	if existing := c.watches[key]; existing != nil {
		existing.mu.Lock()
		existing.notify = notify
		snapshot := existing.snapshot
		snapshot.Notify = notify
		existing.snapshot.Notify = notify
		existing.lastClientAt = time.Now()
		existing.mu.Unlock()
		c.mu.Unlock()
		return snapshot, nil
	}
	count := 0
	for _, item := range c.watches {
		if item.userID == userID {
			count++
		}
	}
	if count >= aiTaskMaxPerUser {
		c.mu.Unlock()
		return aiTaskSnapshot{}, errors.New("最多同时监控 8 个 AI 会话，请先移除部分")
	}
	watch := c.newWatch(userID, sessionID, notify)
	c.watches[key] = watch
	snapshot := watch.snapshot
	c.mu.Unlock()
	c.publish(aiTaskEventOf(userID, snapshot, ""))
	return snapshot, nil
}

func (c *aiTaskCenter) unwatch(userID, sessionID string) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	key := aiTaskKey(userID, sessionID)
	watch := c.watches[key]
	if watch != nil {
		delete(c.watches, key)
	}
	c.mu.Unlock()
	if watch == nil {
		return false
	}
	watch.mu.Lock()
	watch.removed = true
	if !watch.inFlight {
		watch.probe.close()
	}
	watch.mu.Unlock()
	return true
}

func (c *aiTaskCenter) list(userID string) []aiTaskSnapshot {
	if c == nil {
		return []aiTaskSnapshot{}
	}
	c.mu.Lock()
	items := make([]aiTaskSnapshot, 0, len(c.watches))
	for _, watch := range c.watches {
		if watch.userID != userID {
			continue
		}
		watch.mu.Lock()
		items = append(items, watch.snapshot)
		watch.mu.Unlock()
	}
	c.mu.Unlock()
	sort.Slice(items, func(i, j int) bool {
		if items[i].State != items[j].State {
			return aiTaskStateRank(items[i].State) < aiTaskStateRank(items[j].State)
		}
		return items[i].UpdatedAt.After(items[j].UpdatedAt)
	})
	return items
}

func aiTaskStateRank(state string) int {
	switch state {
	case aiTaskStateAwaiting:
		return 0
	case aiTaskStateRunning:
		return 1
	case aiTaskStateError:
		return 2
	case aiTaskStatePending:
		return 3
	case aiTaskStateIdle:
		return 4
	default:
		return 5
	}
}

func (c *aiTaskCenter) subscribe(userID string) (int64, chan aiTaskEvent) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.nextSubID++
	id := c.nextSubID
	channel := make(chan aiTaskEvent, 32)
	c.subscribers[id] = aiTaskSubscriber{userID: userID, channel: channel}
	return id, channel
}

func (c *aiTaskCenter) unsubscribe(id int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if subscriber, ok := c.subscribers[id]; ok {
		delete(c.subscribers, id)
		close(subscriber.channel)
	}
}

func (c *aiTaskCenter) publish(event aiTaskEvent) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, subscriber := range c.subscribers {
		if subscriber.userID != event.userID {
			// Task state is per user; never fan a session out to another account.
			continue
		}
		// Send while holding c.mu so a concurrent unsubscribe (which closes the
		// channel under the same lock) can never race a write into a closed chan.
		select {
		case subscriber.channel <- event:
		default:
		}
	}
}

func (c *aiTaskCenter) loop() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-c.stopCh:
			return
		case now := <-ticker.C:
			c.sweep(now)
			c.tick(now)
		}
	}
}

func (c *aiTaskCenter) sweep(now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, watch := range c.watches {
		watch.mu.Lock()
		expired := now.Sub(watch.lastClientAt) > aiTaskRetention
		watch.mu.Unlock()
		stop := expired
		if !stop {
			if c.api == nil || c.api.store == nil {
				stop = true
			} else {
				record, err := c.api.store.Terminal(watch.userID, watch.sessionID)
				stop = err != nil || record.Status == "ended"
			}
		}
		if !stop {
			continue
		}
		delete(c.watches, key)
		watch.mu.Lock()
		watch.removed = true
		if !watch.inFlight {
			// An in-flight probe owns the connection; apply closes it afterwards.
			watch.probe.close()
		}
		watch.mu.Unlock()
	}
}

func (c *aiTaskCenter) tick(now time.Time) {
	due := c.dueWatches(now)
	if len(due) == 0 {
		return
	}
	sem := make(chan struct{}, aiTaskWorkers)
	var wg sync.WaitGroup
	for _, watch := range due {
		wg.Add(1)
		go func(watch *aiTaskWatch) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			ctx, cancel := context.WithTimeout(context.Background(), aiTaskProbeTimeout)
			defer cancel()
			snapshot := c.probeWatch(ctx, watch)
			c.apply(watch, snapshot, time.Now())
		}(watch)
	}
	wg.Wait()
}

// dueWatches claims up to aiTaskMaxPerTick due watches, oldest first.
func (c *aiTaskCenter) dueWatches(now time.Time) []*aiTaskWatch {
	type candidate struct {
		watch *aiTaskWatch
		at    time.Time
	}
	c.mu.Lock()
	ready := make([]candidate, 0, len(c.watches))
	for _, watch := range c.watches {
		watch.mu.Lock()
		if !watch.inFlight && !watch.removed && !now.Before(watch.nextAt) {
			ready = append(ready, candidate{watch: watch, at: watch.nextAt})
		}
		watch.mu.Unlock()
	}
	// Longest-waiting first, then cap the batch. Marking must happen only for the
	// chosen watches: a dropped watch left in flight would never be probed again.
	sort.Slice(ready, func(i, j int) bool { return ready[i].at.Before(ready[j].at) })
	if len(ready) > aiTaskMaxPerTick {
		ready = ready[:aiTaskMaxPerTick]
	}
	due := make([]*aiTaskWatch, 0, len(ready))
	for _, item := range ready {
		item.watch.mu.Lock()
		item.watch.inFlight = true
		item.watch.nextAt = now.Add(aiTaskPollRunning)
		item.watch.mu.Unlock()
		due = append(due, item.watch)
	}
	c.mu.Unlock()
	return due
}

func (c *aiTaskCenter) probeWatch(ctx context.Context, watch *aiTaskWatch) aiTaskSnapshot {
	watch.mu.Lock()
	base := watch.snapshot
	notify := watch.notify
	watch.mu.Unlock()
	snapshot := base
	snapshot.SessionID = watch.sessionID
	snapshot.Notify = notify
	snapshot.UpdatedAt = time.Now().UTC()
	snapshot.Detail = ""
	snapshot.PendingTitle = ""

	if c.api == nil || c.api.terminals == nil {
		snapshot.State = aiTaskStateUnavailable
		snapshot.Detail = "终端当前未连接"
		return snapshot
	}
	live, err := c.api.terminals.Get(watch.userID, watch.sessionID)
	if err != nil {
		snapshot.State = aiTaskStateUnavailable
		snapshot.Detail = "终端当前未连接"
		return snapshot
	}
	meta := live.Meta()
	snapshot.HostID = meta.HostID
	if snapshot.Name == "" {
		snapshot.Name = meta.Name
	}
	client := live.SSHClient()
	if client == nil {
		snapshot.State = aiTaskStateUnavailable
		snapshot.Detail = "终端当前未连接"
		return snapshot
	}
	probe := &watch.probe
	if probe.sftpClient == nil || probe.sshClient != client {
		probe.close()
		sc, sftpErr := sftp.NewClient(client)
		if sftpErr != nil {
			snapshot.State = aiTaskStateError
			snapshot.Detail = "无法读取远端会话记录"
			return snapshot
		}
		probe.sshClient = client
		probe.sftpClient = sc
	}
	lines, procErr := live.ForegroundCommandLines(ctx)
	if procErr != nil {
		snapshot.State = aiTaskStateUnavailable
		snapshot.Detail = "终端当前未连接"
		return snapshot
	}
	cli, label := detectAICLI(lines)
	if cli == "" {
		snapshot.State = aiTaskStateUnavailable
		snapshot.Detail = "前台没有运行 AI CLI"
		return snapshot
	}
	if cli != "codex" && cli != "claude" && cli != "agy" {
		snapshot.State = aiTaskStateUnavailable
		snapshot.Detail = label + " 暂不支持任务状态"
		return snapshot
	}
	snapshot.CLI = cli
	snapshot.Label = label
	directory, dirErr := live.BridgeDirectory(ctx)
	if dirErr != nil || strings.TrimSpace(directory) == "" {
		snapshot.State = aiTaskStateError
		snapshot.Detail = "无法读取 CLI 当前目录"
		return snapshot
	}
	snapshot.Directory = directory
	scope := strings.Join([]string{watch.userID, meta.HostID, meta.ID, client.User(), client.RemoteAddr().String()}, "\x00")
	probe.processRecord = ""
	probe.processDir = ""
	if resumeSessionID(lines, cli) == "" || live.AIIdentityGeneration() > 0 {
		panePID := ""
		if meta.SessionMode != "normal" {
			out, paneErr := runRemoteCommand(ctx, client, "tmux -L "+shellQuote(meta.TmuxSocket)+" display-message -p -t "+shellQuote(meta.TmuxName)+" '#{pane_pid}'", nil)
			if paneErr == nil {
				panePID = strings.TrimSpace(out)
			}
		}
		if home, homeErr := probe.sftpClient.Getwd(); homeErr == nil {
			if cwd, cwdErr := foregroundCLIDirectory(ctx, probe.sftpClient, "/proc", panePID, cli); cwdErr == nil && cwd != "" {
				directory = cwd
				snapshot.Directory = cwd
			}
			record, resolveErr := resolveAIProcessTranscriptForSession(ctx, probe.sftpClient, "/proc", home, meta.ID, panePID, cli, directory, live, client)
			if resolveErr != nil {
				probe.record = ""
				snapshot.State = aiTaskStateError
				if errors.Is(resolveErr, errAITranscriptPending) {
					snapshot.State = aiTaskStatePending
				}
				snapshot.Detail = resolveErr.Error()
				return snapshot
			}
			probe.processRecord = record
			probe.processDir = directory
		}
	}
	messages, transcriptPath, turn, readErr := readAICLITranscript(ctx, probe.sftpClient, cli, directory, scope, probe.record, lines, probe.processRecord)
	if errors.Is(readErr, errAITranscriptPending) {
		snapshot.State = aiTaskStatePending
		snapshot.Detail = "等待第一条消息"
		return snapshot
	}
	if readErr != nil {
		probe.close()
		snapshot.State = aiTaskStateError
		snapshot.Detail = readErr.Error()
		return snapshot
	}
	probe.record = filepath.Base(transcriptPath)
	snapshot.TranscriptSignature = transcriptSignature(messages)
	snapshot.LastMessage = aiTaskLastMessage(messages)
	if turn == aiTurnRunning {
		snapshot.State = aiTaskStateRunning
	} else {
		snapshot.State = aiTaskStateIdle
	}
	if snapshot.State == aiTaskStateRunning {
		if observation, observationErr := live.ObserveInteraction(ctx); observationErr == nil {
			text := ""
			if observation.Screen.Capture != nil {
				text = terminalPlainText(*observation.Screen.Capture)
			} else {
				text = terminalPlainText(sessionbridge.RenderText(observation.Screen.Raw, observation.Screen.Cols, observation.Screen.Rows, max(2, observation.Screen.Rows)))
			}
			if failure := aiTerminalTurnError(cli, text); failure != "" {
				snapshot.State = aiTaskStateError
				snapshot.Detail = failure
			} else if pending := detectTerminalConfirmation(cli, text); pending != nil {
				snapshot.State = aiTaskStateAwaiting
				snapshot.PendingTitle = pending.Title
			}
		}
	}
	return snapshot
}

// apply commits a probed snapshot after the state has been stable long enough
// to filter out transient capture errors, then emits the transition.
func (c *aiTaskCenter) apply(watch *aiTaskWatch, next aiTaskSnapshot, now time.Time) {
	watch.mu.Lock()
	if watch.removed {
		watch.inFlight = false
		watch.probe.close()
		watch.mu.Unlock()
		return
	}
	watch.inFlight = false
	base := watch.snapshot
	if base.State != "" && next.State != base.State {
		if watch.pendingState != next.State {
			watch.pendingState = next.State
			watch.pendingSince = now
			watch.nextAt = now.Add(aiTaskRecheck)
			watch.mu.Unlock()
			return
		}
		if now.Sub(watch.pendingSince) < aiTaskStateDebounce {
			watch.nextAt = now.Add(aiTaskRecheck)
			watch.mu.Unlock()
			return
		}
	}
	watch.pendingState = ""
	previous := base.State
	started := base.TurnStarted
	next.Name = firstNonEmpty(next.Name, base.Name)
	next.HostID = firstNonEmpty(next.HostID, base.HostID)
	next.HostName = firstNonEmpty(next.HostName, base.HostName)
	next.TurnStarted = base.TurnStarted
	next.LastSeconds = base.LastSeconds
	switch next.State {
	case aiTaskStateRunning:
		if previous != aiTaskStateRunning && previous != aiTaskStateAwaiting {
			next.TurnStarted = now
		}
		if next.TurnStarted.IsZero() {
			next.TurnStarted = now
		}
	case aiTaskStateAwaiting:
		if next.TurnStarted.IsZero() {
			next.TurnStarted = now
		}
	case aiTaskStateIdle:
		if !next.TurnStarted.IsZero() {
			next.LastSeconds = int64(now.Sub(next.TurnStarted).Seconds())
		}
		next.TurnStarted = time.Time{}
	}
	watch.snapshot = next
	watch.nextAt = now.Add(aiTaskDelay(next.State))
	changed := previous != next.State
	pendingChanged := next.State == aiTaskStateAwaiting && base.PendingTitle != next.PendingTitle
	kind := ""
	switch {
	case next.State == aiTaskStateAwaiting && previous != aiTaskStateAwaiting:
		kind = "awaiting"
	case next.State == aiTaskStateIdle && (previous == aiTaskStateRunning || previous == aiTaskStateAwaiting):
		kind = "finished"
	case next.State == aiTaskStateUnavailable && (previous == aiTaskStateRunning || previous == aiTaskStateAwaiting):
		kind = "exited"
	}
	var duration time.Duration
	if kind == "finished" && !started.IsZero() {
		duration = now.Sub(started)
		if duration < 0 {
			duration = 0
		}
	}
	notifyEnabled := watch.notify
	lastClientAt := watch.lastClientAt
	watch.mu.Unlock()

	if !changed && !pendingChanged {
		return
	}
	c.publish(aiTaskEventOf(watch.userID, next, previous))
	if kind == "" || !notifyEnabled || c.notify == nil {
		return
	}
	if now.Sub(lastClientAt) < aiTaskQuietWindow {
		// The conversation is open in front of the user; Telegram would be noise.
		return
	}
	notice := aiTaskNotice{userID: watch.userID, task: next, previous: previous, kind: kind, duration: duration}
	select {
	case c.notices <- notice:
	default:
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func (c *aiTaskCenter) noticeLoop() {
	for {
		select {
		case <-c.stopCh:
			return
		case notice := <-c.notices:
			if c.notify == nil {
				continue
			}
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			c.notify(ctx, notice)
			cancel()
		}
	}
}

func aiTaskLastMessage(messages []aiTranscriptMessage) string {
	for index := len(messages) - 1; index >= 0; index-- {
		if !strings.EqualFold(messages[index].Role, "assistant") {
			continue
		}
		_, answer := splitThinkingTags(messages[index].Content)
		value := strings.TrimSpace(answer)
		if value == "" {
			continue
		}
		value = strings.Join(strings.Fields(value), " ")
		runes := []rune(value)
		if len(runes) > 200 {
			value = string(runes[:200]) + "…"
		}
		return value
	}
	return ""
}

func (a *API) registerAITaskRoutes(r chi.Router) {
	if a.aiTasks == nil {
		return
	}
	r.Get("/api/ai/tasks", a.listAITasks)
	r.Post("/api/ai/tasks", a.watchAITask)
	r.Delete("/api/ai/tasks/{id}", a.unwatchAITask)
	r.Get("/ws/ai/tasks", a.aiTasksWS)
}

func (a *API) listAITasks(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]any{"tasks": a.aiTasks.list(currentUser(r).ID)})
}

func (a *API) watchAITask(w http.ResponseWriter, r *http.Request) {
	var input struct {
		SessionID      string `json:"sessionID"`
		NotifyTelegram *bool  `json:"notifyTelegram"`
	}
	if !decode(w, r, &input) {
		return
	}
	notify := true
	if input.NotifyTelegram != nil {
		notify = *input.NotifyTelegram
	}
	snapshot, err := a.aiTasks.watch(currentUser(r).ID, input.SessionID, notify)
	if err != nil {
		writeError(w, http.StatusConflict, "ai_task_watch_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, snapshot)
}

func (a *API) unwatchAITask(w http.ResponseWriter, r *http.Request) {
	if !a.aiTasks.unwatch(currentUser(r).ID, chi.URLParam(r, "id")) {
		writeError(w, http.StatusNotFound, "ai_task_not_found", "该会话不在任务中心")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *API) aiTasksWS(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	upgrader := websocket.Upgrader{CheckOrigin: sameOrigin, ReadBufferSize: 4096, WriteBufferSize: 32768}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	a.websockets.Add(1)
	a.wsTotal.Add(1)
	defer a.websockets.Add(-1)
	defer conn.Close()
	conn.SetReadLimit(4096)
	id, channel := a.aiTasks.subscribe(user.ID)
	defer a.aiTasks.unsubscribe(id)
	_ = conn.SetWriteDeadline(time.Now().Add(aiWSWriteWait))
	if err = conn.WriteJSON(map[string]any{"type": "tasks", "tasks": a.aiTasks.list(user.ID)}); err != nil {
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, _, readErr := conn.ReadMessage(); readErr != nil {
				return
			}
		}
	}()
	ping := time.NewTicker(aiWSPingInterval)
	defer ping.Stop()
	for {
		select {
		case <-done:
			return
		case <-r.Context().Done():
			return
		case event, ok := <-channel:
			if !ok {
				return
			}
			_ = conn.SetWriteDeadline(time.Now().Add(aiWSWriteWait))
			if err := conn.WriteJSON(event); err != nil {
				return
			}
		case <-ping.C:
			_ = conn.SetWriteDeadline(time.Now().Add(aiWSWriteWait))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

// aiTaskTelegramNotice converts an internal notice into the Telegram payload.
func aiTaskTelegramNotice(notice aiTaskNotice) telegram.AITaskNotice {
	return telegram.AITaskNotice{
		SessionID:    notice.task.SessionID,
		SessionName:  notice.task.Name,
		HostName:     notice.task.HostName,
		CLI:          notice.task.CLI,
		Label:        notice.task.Label,
		Directory:    notice.task.Directory,
		State:        notice.task.State,
		PendingTitle: notice.task.PendingTitle,
		LastMessage:  notice.task.LastMessage,
		TurnDuration: notice.duration,
	}
}
