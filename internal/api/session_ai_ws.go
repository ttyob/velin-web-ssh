package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/gorilla/websocket"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

const (
	aiWSRunningPollInterval     = 200 * time.Millisecond
	aiWSIdlePollInterval        = 1000 * time.Millisecond
	aiWSMissingPollInterval     = 3000 * time.Millisecond
	aiWSForegroundRefreshTTL    = 6 * time.Second
	aiWSFastNudgeWindow         = 8 * time.Second
	aiWSInteractionFastInterval = 800 * time.Millisecond
	aiWSInteractionIdleInterval = 2500 * time.Millisecond
	aiWSInteractionRefreshTTL   = 20 * time.Second
	aiWSPingInterval            = 25 * time.Second
	aiWSReadWait                = 65 * time.Second
	aiWSWriteWait               = 10 * time.Second
)

var errAIUsageDeferred = errors.New("transcript catch-up in progress")

// writeAIConversationWSFrames sends the filtered body before reading cumulative
// usage, which can scan a large transcript on a cache miss. Both frames and the
// usage read stay on the caller's goroutine so SFTP use and cleanup stay serial.
func writeAIConversationWSFrames(payload map[string]any, sendBody bool, lastUsage *aiSessionUsage, readUsage func() (aiSessionUsage, error), writeJSON func(any) error) (*aiSessionUsage, error) {
	if sendBody {
		if err := writeJSON(payload); err != nil {
			return lastUsage, err
		}
	}
	usage, err := readUsage()
	if err != nil || (lastUsage != nil && usage.equal(*lastUsage)) {
		return lastUsage, nil
	}

	// Keep the body's signature, record and state, but never replay its delta or
	// replacement when only usage changed. Do not mutate the already sent map.
	usagePayload := make(map[string]any, len(payload)+1)
	for key, value := range payload {
		if key != "messages" && key != "activity" {
			usagePayload[key] = value
		}
	}
	usagePayload["changed"] = false
	usagePayload["replace"] = false
	usagePayload["usage"] = usage
	if err := writeJSON(usagePayload); err != nil {
		return lastUsage, err
	}
	return &usage, nil
}

// sessionAIConversationWS streams AI CLI conversation updates over WebSocket.
// Instead of opening a fresh SFTP channel and scanning /proc on every HTTP poll,
// one persistent SFTP client watches the bound transcript via lightweight Stat
// checks (250ms while running, 1s while idle) and pushes deltas immediately
// whenever the file grows or the turn state changes.
func (a *API) sessionAIConversationWS(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	if user.ID == "" || user.Disabled {
		writeError(w, http.StatusUnauthorized, "unauthorized", "请重新登录")
		return
	}
	id := chi.URLParam(r, "id")
	live, err := a.terminals.Get(user.ID, id)
	if err != nil {
		writeError(w, http.StatusConflict, "session_not_attached", "请先恢复会话")
		return
	}

	up := websocket.Upgrader{CheckOrigin: sameOrigin, ReadBufferSize: 4096, WriteBufferSize: 32768}
	conn, err := up.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	a.websockets.Add(1)
	a.wsTotal.Add(1)
	defer a.websockets.Add(-1)
	defer conn.Close()

	// Opening a conversation makes the server task center watch this session so
	// approvals and completions still reach Telegram after the app is gone.
	a.aiTasks.touch(user.ID, id)

	conn.SetReadLimit(16 * 1024)
	_ = conn.SetReadDeadline(time.Now().Add(aiWSReadWait))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(aiWSReadWait))
		return nil
	})

	var writeMu sync.Mutex
	writeJSON := func(value any) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(aiWSWriteWait))
		return conn.WriteJSON(value)
	}
	writePing := func() error {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = conn.SetWriteDeadline(time.Now().Add(aiWSWriteWait))
		return conn.WriteMessage(websocket.PingMessage, nil)
	}

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	// Client->server nudges ("sync" after sending input/control, "interaction" to refresh prompt, "ping" keepalive).
	nudgeCh := make(chan struct{}, 1)
	interactionCh := make(chan struct{}, 1)
	triggerNudge := func() {
		select {
		case nudgeCh <- struct{}{}:
		default:
		}
	}
	triggerInteraction := func() {
		select {
		case interactionCh <- struct{}{}:
		default:
		}
	}

	go func() {
		defer cancel()
		for {
			_, raw, readErr := conn.ReadMessage()
			if readErr != nil {
				return
			}
			_ = conn.SetReadDeadline(time.Now().Add(aiWSReadWait))
			var msg struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(raw, &msg) != nil {
				continue
			}
			switch msg.Type {
			case "ping":
				a.aiTasks.seen(user.ID, id)
				if writeJSON(map[string]any{"type": "pong"}) != nil {
					return
				}
			case "sync":
				a.aiTasks.seen(user.ID, id)
				triggerNudge()
			case "interaction":
				a.aiTasks.seen(user.ID, id)
				triggerInteraction()
			}
		}
	}()

	// Initial client cursors so reconnects only push unseen deltas.
	lastSig := strings.TrimSpace(r.URL.Query().Get("since"))
	lastAfter := strings.TrimSpace(r.URL.Query().Get("after"))
	lastRecord := strings.TrimSpace(r.URL.Query().Get("record"))
	lastGeneration := strings.TrimSpace(r.URL.Query().Get("generation"))
	lastBefore := ""
	lastWindowStart := int64(-1)
	lastHasMore, lastCatchingUp := false, false
	catchingUp := false
	lastActivitySig := strings.TrimSpace(r.URL.Query().Get("activitySince"))
	lastTurnState := ""
	lastPending := false
	lastStatusKey := ""
	sentInitial := false
	var lastUsage *aiSessionUsage

	// Persistent SSH/SFTP & foreground state reused across ticks.
	var (
		sshClient        *ssh.Client
		sftpClient       *sftp.Client
		cachedCLI        string
		cachedLabel      string
		cachedDir        string
		cachedLines      []string
		cachedProcRecord string
		cachedTranscript string
		lastMetaAt       time.Time
		lastStatSize     int64 = -1
		lastStatMod      int64 = -1
		fastUntil        time.Time
	)
	closeSFTP := func() {
		if sftpClient != nil {
			_ = sftpClient.Close()
			sftpClient = nil
		}
		sshClient = nil
	}
	defer closeSFTP()

	ensureSFTP := func() (*ssh.Client, *sftp.Client, error) {
		current := live.SSHClient()
		if current == nil {
			closeSFTP()
			return nil, nil, errors.New("终端当前未连接")
		}
		if sftpClient != nil && current == sshClient {
			return current, sftpClient, nil
		}
		closeSFTP()
		sc, sftpErr := sftp.NewClient(current)
		if sftpErr != nil {
			return nil, nil, sftpErr
		}
		sshClient = current
		sftpClient = sc
		return current, sc, nil
	}

	resolveForeground := func(opCtx context.Context, sc *sftp.Client, client *ssh.Client) (string, string, string, []string, string, error) {
		lines, processErr := live.ForegroundCommandLines(opCtx)
		if processErr != nil {
			return "", "", "", nil, "", processErr
		}
		cli, label := detectAICLI(lines)
		if cli != "codex" && cli != "claude" && cli != "agy" {
			return cli, label, "", lines, "", nil
		}
		directory, dirErr := live.BridgeDirectory(opCtx)
		if dirErr != nil {
			return cli, label, "", lines, "", dirErr
		}
		meta := live.Meta()
		processRecord := ""
		if resumeSessionID(lines, cli) == "" {
			panePID := ""
			if meta.SessionMode != "normal" {
				out, paneErr := runRemoteCommand(opCtx, client, "tmux -L "+shellQuote(meta.TmuxSocket)+" display-message -p -t "+shellQuote(meta.TmuxName)+" '#{pane_pid}'", nil)
				if paneErr != nil {
					return cli, label, directory, lines, "", errors.New("无法定位当前 tmux 前台进程，不会读取其他会话")
				}
				panePID = strings.TrimSpace(out)
				if panePID == "" {
					return cli, label, directory, lines, "", errors.New("当前 tmux pane 未提供进程身份")
				}
			}
			home, homeErr := sc.Getwd()
			if homeErr != nil {
				return cli, label, directory, lines, "", errors.New("无法定位 CLI 会话目录")
			}
			if cwd, cwdErr := foregroundCLIDirectory(opCtx, sc, "/proc", panePID, cli); cwdErr == nil && cwd != "" {
				directory = cwd
			}
			var resolveErr error
			processRecord, resolveErr = a.resolveAIRecord(opCtx, sc, home, meta, panePID, cli, directory, client)
			if resolveErr != nil {
				return cli, label, directory, lines, "", resolveErr
			}
		}
		return cli, label, directory, lines, processRecord, nil
	}

	sendStatus := func(cli, label, reason, directory string, needsChoice bool) error {
		key := cli + "\x00" + label + "\x00" + reason
		if key == lastStatusKey && sentInitial {
			return nil
		}
		lastStatusKey = key
		sentInitial = true
		return writeJSON(map[string]any{
			"type":                    "status",
			"available":               false,
			"cli":                     cli,
			"label":                   label,
			"reason":                  reason,
			"directory":               directory,
			"inputAvailable":          cli != "",
			"supportsFiles":           false,
			"recordSelectionRequired": needsChoice,
		})
	}

	sendPendingStream := func(cli, label, directory string) error {
		empty := aiTranscriptActivityBundle{Activities: []aiTranscriptActivity{}}
		sig := transcriptSignature(nil)
		actSig := activitySignature(empty)
		if sentInitial && lastPending && lastSig == sig && lastTurnState == aiTurnIdle.String() && lastStatusKey == "" {
			return nil
		}
		lastStatusKey = ""
		lastSig = sig
		lastAfter = ""
		lastRecord = ""
		lastGeneration, lastBefore = "", ""
		lastWindowStart, lastHasMore, lastCatchingUp, catchingUp = -1, false, false, false
		lastActivitySig = actSig
		lastTurnState = aiTurnIdle.String()
		lastPending = true
		lastUsage = nil
		sentInitial = true
		return writeJSON(map[string]any{
			"type":              "stream",
			"changed":           true,
			"signature":         sig,
			"cli":               cli,
			"replace":           true,
			"replaceScope":      "all",
			"generation":        "",
			"historyCursor":     "",
			"hasMoreHistory":    false,
			"catchingUp":        false,
			"pending":           true,
			"label":             label,
			"directory":         directory,
			"count":             0,
			"record":            "",
			"turnState":         aiTurnIdle.String(),
			"activitySignature": actSig,
			"messages":          []aiTranscriptMessage{},
			"activity":          []aiTranscriptActivity{},
		})
	}

	step := func(forceMeta bool) (time.Duration, error) {
		// Re-check terminal liveness in case the session was terminated/reattached.
		if currentLive, liveErr := a.terminals.Get(user.ID, id); liveErr != nil {
			_ = writeJSON(map[string]any{
				"type":    "error",
				"code":    "session_not_attached",
				"message": "终端当前未连接",
			})
			return 0, liveErr
		} else {
			live = currentLive
		}

		opCtx, opCancel := context.WithTimeout(ctx, 8*time.Second)
		defer opCancel()

		client, sc, sftpErr := ensureSFTP()
		if sftpErr != nil {
			if err := sendStatus("", "", "终端当前未连接", "", false); err != nil {
				return 0, err
			}
			return aiWSMissingPollInterval, nil
		}

		needMeta := forceMeta || cachedCLI == "" || cachedTranscript == "" || time.Since(lastMetaAt) >= aiWSForegroundRefreshTTL
		if needMeta {
			cli, label, dir, lines, procRec, metaErr := resolveForeground(opCtx, sc, client)
			lastMetaAt = time.Now()
			if errors.Is(metaErr, errAITranscriptPending) {
				cachedCLI, cachedLabel, cachedDir, cachedLines = cli, label, dir, lines
				cachedProcRecord, cachedTranscript = "", ""
				lastStatSize, lastStatMod = -1, -1
				if err := sendPendingStream(cli, label, dir); err != nil {
					return 0, err
				}
				return aiWSIdlePollInterval, nil
			}
			if metaErr != nil {
				cachedCLI, cachedProcRecord, cachedTranscript = "", "", ""
				lastStatSize, lastStatMod = -1, -1
				if err := sendStatus(cli, label, metaErr.Error(), dir, errors.Is(metaErr, errAIRecordChoiceRequired)); err != nil {
					return 0, err
				}
				return aiWSMissingPollInterval, nil
			}
			if cli != "codex" && cli != "claude" && cli != "agy" {
				cachedCLI, cachedLabel, cachedDir, cachedLines = cli, label, "", lines
				cachedProcRecord, cachedTranscript = "", ""
				lastStatSize, lastStatMod = -1, -1
				reason := "当前前台进程不是受支持的 AI CLI"
				if len(lines) == 0 {
					reason = "当前终端没有可识别的 AI CLI 进程"
				} else if cli != "" {
					reason = "AI 对话当前只读取 Codex、Claude Code 和 Antigravity 的会话记录"
				}
				if err := sendStatus(cli, label, reason, cachedDir, false); err != nil {
					return 0, err
				}
				return aiWSMissingPollInterval, nil
			}
			if procRec != cachedProcRecord || cli != cachedCLI {
				lastStatSize, lastStatMod = -1, -1
			}
			cachedCLI, cachedLabel, cachedDir, cachedLines, cachedProcRecord = cli, label, dir, lines, procRec
		}

		// Fast path: if we already know the transcript path and have sent the
		// initial frame, a single SFTP Stat tells us whether anything changed.
		// Antigravity quota errors only update the TUI, so still inspect its screen.
		if sentInitial && !forceMeta && cachedTranscript != "" && !catchingUp {
			info, statErr := sc.Stat(cachedTranscript)
			if statErr == nil && info.Size() == lastStatSize && info.ModTime().UnixNano() == lastStatMod && cachedCLI != "agy" {
				if lastTurnState == aiTurnRunning.String() || time.Now().Before(fastUntil) {
					return aiWSRunningPollInterval, nil
				}
				return aiWSIdlePollInterval, nil
			}
			if statErr != nil {
				// File rotated or SFTP channel broke; force full re-resolve next.
				closeSFTP()
				cachedTranscript = ""
				lastStatSize, lastStatMod = -1, -1
				return aiWSRunningPollInterval, nil
			}
			lastStatSize = info.Size()
			lastStatMod = info.ModTime().UnixNano()
		}

		meta := live.Meta()
		scope := strings.Join([]string{user.ID, meta.HostID, meta.ID, client.User(), client.RemoteAddr().String()}, "\x00")
		snapshot, readErr := readAICLITranscriptSnapshot(opCtx, sc, cachedCLI, cachedDir, scope, lastRecord, cachedLines, cachedProcRecord)
		if errors.Is(readErr, errAITranscriptPending) {
			cachedTranscript = ""
			lastStatSize, lastStatMod = -1, -1
			if err := sendPendingStream(cachedCLI, cachedLabel, cachedDir); err != nil {
				return 0, err
			}
			return aiWSIdlePollInterval, nil
		}
		if readErr != nil {
			cachedTranscript = ""
			lastStatSize, lastStatMod = -1, -1
			if err := sendStatus(cachedCLI, cachedLabel, readErr.Error(), cachedDir, false); err != nil {
				return 0, err
			}
			return aiWSMissingPollInterval, nil
		}
		messages, transcriptPath, turnState := snapshot.Messages, snapshot.Path, snapshot.State
		if messages == nil {
			messages = []aiTranscriptMessage{}
		}
		catchingUp = snapshot.CatchingUp
		cachedTranscript = transcriptPath
		// A post-read Stat may include records appended during the read. Only
		// acknowledge the size observed by the reader, so the next tick sees them.
		lastStatSize, lastStatMod = snapshot.sourceSize, snapshot.sourceModified

		activity, activityErr := readAITranscriptActivity(sc, transcriptPath, cachedCLI, scope)
		if activityErr != nil {
			activity = aiTranscriptActivityBundle{Activities: []aiTranscriptActivity{}}
		}
		messages = filterFinalAITranscriptMessages(messages, activity)
		activityVersion := activitySignature(activity)
		signature := transcriptSignature(messages)
		recordBase := filepath.Base(transcriptPath)
		turnStr := aiLiveTurnState(opCtx, live, cachedCLI, turnState).String()
		sameRecord := lastRecord == recordBase
		changed := signature != lastSig || !sameRecord || lastGeneration != snapshot.Generation
		windowChanged := lastBefore != snapshot.Before || lastWindowStart != snapshot.WindowStart ||
			lastHasMore != snapshot.HasMore || lastCatchingUp != snapshot.CatchingUp
		activityChanged := activityVersion != lastActivitySig
		turnChanged := turnStr != lastTurnState || lastPending || lastStatusKey != ""

		sendBody := !sentInitial || forceMeta || changed || activityChanged || turnChanged || windowChanged
		payload := map[string]any{
			"type":              "stream",
			"changed":           changed,
			"signature":         signature,
			"cli":               cachedCLI,
			"replace":           false,
			"pending":           false,
			"label":             cachedLabel,
			"directory":         cachedDir,
			"count":             len(messages),
			"record":            recordBase,
			"turnState":         turnStr,
			"activitySignature": activityVersion,
		}
		addAITranscriptWindow(payload, snapshot)
		if activityChanged {
			payload["activity"] = activity.Activities
		}
		if changed {
			replaceScope := aiTranscriptReplaceScope(snapshot, lastGeneration, sameRecord || lastRecord == "")
			canAppend := replaceScope != "all" && aiTranscriptCanAppend(messages, lastAfter, lastSig, sameRecord)
			payload["replaceScope"] = replaceScope
			payload["replace"] = !canAppend
			if replaceScope == "all" {
				payload["resetReason"] = "source_changed"
			}
			if canAppend {
				payload["messages"] = aiTranscriptDelta(messages, lastAfter, lastSig, true)
			} else {
				payload["messages"] = messages
			}
		}
		usage, writeErr := writeAIConversationWSFrames(payload, sendBody, lastUsage, func() (aiSessionUsage, error) {
			if catchingUp {
				// Drain the next bounded chunk before scanning cumulative usage.
				return aiSessionUsage{}, errAIUsageDeferred
			}
			return readAISessionUsage(sc, transcriptPath, cachedCLI, scope)
		}, writeJSON)
		if writeErr != nil {
			return 0, writeErr
		}
		lastUsage = usage
		if sendBody {
			lastSig = signature
			lastRecord = recordBase
			lastGeneration, lastBefore = snapshot.Generation, snapshot.Before
			lastWindowStart, lastHasMore, lastCatchingUp = snapshot.WindowStart, snapshot.HasMore, snapshot.CatchingUp
			if len(messages) > 0 {
				lastAfter = messages[len(messages)-1].ID
			} else {
				lastAfter = ""
			}
			lastActivitySig = activityVersion
			lastTurnState = turnStr
			lastPending = false
			lastStatusKey = ""
			sentInitial = true
		}

		if catchingUp || turnStr == aiTurnRunning.String() || time.Now().Before(fastUntil) {
			return aiWSRunningPollInterval, nil
		}
		return aiWSIdlePollInterval, nil
	}

	// Interaction confirmation push state.
	var (
		lastInteractionCheckAt time.Time
		lastInteractionSentAt  time.Time
		lastInteractionFP      string
		lastInteractionWaiting bool
	)

	maybePushInteraction := func(force bool) error {
		if cachedCLI != "agy" && cachedCLI != "codex" && cachedCLI != "claude" {
			return nil
		}
		now := time.Now()
		minInterval := aiWSInteractionIdleInterval
		if lastInteractionWaiting || lastTurnState == aiTurnRunning.String() || now.Before(fastUntil) {
			minInterval = aiWSInteractionFastInterval
		}
		if !force && !lastInteractionCheckAt.IsZero() && now.Sub(lastInteractionCheckAt) < minInterval {
			return nil
		}
		lastInteractionCheckAt = now
		opCtx, opCancel := context.WithTimeout(ctx, 5*time.Second)
		defer opCancel()
		payload, fp, awaiting, errStatus, _, _ := a.buildAIInteractionPayload(opCtx, user.ID, id, live)
		if errStatus != 0 {
			return nil
		}
		needRefresh := awaiting && !lastInteractionSentAt.IsZero() && now.Sub(lastInteractionSentAt) >= aiWSInteractionRefreshTTL
		changed := awaiting != lastInteractionWaiting || (awaiting && fp != lastInteractionFP)
		if force || changed || needRefresh {
			payload["type"] = "interaction"
			if err := writeJSON(payload); err != nil {
				return err
			}
			lastInteractionSentAt = now
			lastInteractionFP = fp
			lastInteractionWaiting = awaiting
		}
		return nil
	}

	// Send initial snapshot immediately upon connect.
	nextDelay, err := step(true)
	if err != nil {
		return
	}
	if err := maybePushInteraction(false); err != nil {
		return
	}

	timer := time.NewTimer(nextDelay)
	defer timer.Stop()
	pingTicker := time.NewTicker(aiWSPingInterval)
	defer pingTicker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-pingTicker.C:
			if writePing() != nil {
				return
			}
		case <-interactionCh:
			if maybePushInteraction(true) != nil {
				return
			}
		case <-nudgeCh:
			fastUntil = time.Now().Add(aiWSFastNudgeWindow)
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			nextDelay, err = step(true)
			if err != nil {
				return
			}
			if maybePushInteraction(false) != nil {
				return
			}
			timer.Reset(nextDelay)
		case <-timer.C:
			nextDelay, err = step(false)
			if err != nil {
				return
			}
			if maybePushInteraction(false) != nil {
				return
			}
			timer.Reset(nextDelay)
		}
	}
}
