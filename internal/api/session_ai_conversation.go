package api

import (
	"context"
	"errors"
	"hash/fnv"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/pkg/sftp"
	"github.com/ttyob/velin-web-ssh/internal/sessionbridge"
	"github.com/ttyob/velin-web-ssh/internal/store"
)

// sessionAIConversation describes whether a live terminal currently has a
// supported interactive AI CLI in front. Detection uses process command lines,
// never the user-selected session name or model output.
type sessionAIConversation struct {
	Available       bool                    `json:"available"`
	CLI             string                  `json:"cli,omitempty"`
	Label           string                  `json:"label,omitempty"`
	Reason          string                  `json:"reason,omitempty"`
	Directory       string                  `json:"directory,omitempty"`
	InputAvailable  bool                    `json:"inputAvailable"`
	InputMethod     string                  `json:"inputMethod,omitempty"`
	SupportsFiles   bool                    `json:"supportsFiles"`
	SupportsModel   bool                    `json:"supportsModel"`
	SupportsEffort  bool                    `json:"supportsEffort"`
	Foreground      []string                `json:"foreground,omitempty"`
	SessionDetected bool                    `json:"sessionDetected"`
	CodexThreadID   string                  `json:"codexThreadId,omitempty"`
	Context         agentChatContextSummary `json:"context"`
}

var supportedAICLIs = []struct {
	ID      string
	Label   string
	Markers []string
}{
	{ID: "codex", Label: "OpenAI Codex", Markers: []string{"codex"}},
	{ID: "claude", Label: "Claude Code", Markers: []string{"claude"}},
	{ID: "agy", Label: "Antigravity", Markers: []string{"agy", "antigravity"}},
	{ID: "opencode", Label: "OpenCode", Markers: []string{"opencode"}},
	{ID: "gemini", Label: "Gemini CLI", Markers: []string{"gemini"}},
	{ID: "aider", Label: "Aider", Markers: []string{"aider"}},
	{ID: "goose", Label: "Goose", Markers: []string{"goose"}},
	{ID: "cursor-agent", Label: "Cursor Agent", Markers: []string{"cursor-agent"}},
}

func detectAICLI(lines []string) (id, label string) {
	if len(lines) == 0 {
		return "", ""
	}
	for _, candidate := range supportedAICLIs {
		for _, line := range lines {
			normalized := strings.ToLower(strings.ReplaceAll(line, "\\", "/"))
			tokens := strings.Fields(normalized)
			for _, token := range tokens {
				base := filepath.Base(strings.Trim(token, `"'`))
				base = strings.TrimSuffix(base, ".exe")
				for _, marker := range candidate.Markers {
					if base == marker || strings.HasPrefix(base, marker+"-") {
						return candidate.ID, candidate.Label
					}
				}
			}
			// Package wrappers execute JavaScript files from the CLI's package
			// directory. Require both the marker component and a JavaScript entry
			// file so an unrelated project path such as /srv/codex/app remains
			// ordinary work rather than an AI conversation.
			if isJavaScriptWrapper(tokens) {
				for _, marker := range candidate.Markers {
					if hasCLIPackagePath(tokens, candidate.ID, marker) {
						return candidate.ID, candidate.Label
					}
				}
			}
		}
	}
	return "", ""
}

func isJavaScriptWrapper(tokens []string) bool {
	if len(tokens) < 2 {
		return false
	}
	runner := filepath.Base(strings.Trim(tokens[0], `"'`))
	runner = strings.TrimSuffix(runner, ".exe")
	return runner == "node" || runner == "nodejs" || runner == "bun" || runner == "deno"
}

func hasCLIPackagePath(tokens []string, cli, marker string) bool {
	packageMarkers := map[string][]string{
		"codex":        {"@openai/codex", "node_modules/codex/", "codex-cli"},
		"claude":       {"@anthropic-ai/claude-code", "node_modules/claude-code/", "claude-code/"},
		"opencode":     {"node_modules/opencode-ai/", "node_modules/opencode/", "opencode/bin/"},
		"gemini":       {"@google/gemini-cli", "node_modules/gemini-cli/", "gemini-cli/"},
		"cursor-agent": {"node_modules/cursor-agent/", "cursor-agent/"},
	}
	patterns := packageMarkers[cli]
	if len(patterns) == 0 {
		patterns = []string{"node_modules/" + marker + "/", marker + "/bin/"}
	}
	for _, token := range tokens[1:] {
		cleaned := strings.Trim(token, `"'`)
		base := filepath.Base(cleaned)
		if !strings.HasSuffix(base, ".js") && !strings.HasSuffix(base, ".cjs") && !strings.HasSuffix(base, ".mjs") {
			continue
		}
		normalized := strings.ToLower(strings.ReplaceAll(cleaned, "\\", "/"))
		for _, pattern := range patterns {
			if strings.Contains(normalized, pattern) {
				return true
			}
		}
	}
	return false
}

func (a *API) sessionAIConversationInfo(w http.ResponseWriter, r *http.Request) {
	live, err := a.terminals.Get(currentUser(r).ID, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "session_not_attached", "终端当前未连接")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	lines, processErr := live.ForegroundCommandLines(ctx)
	cli, label := detectAICLI(lines)
	transcriptSupported := cli == "codex" || cli == "claude" || cli == "agy"
	result := sessionAIConversation{
		Available:       transcriptSupported,
		CLI:             cli,
		Label:           label,
		InputAvailable:  cli != "",
		InputMethod:     "terminal-paste",
		SupportsFiles:   transcriptSupported,
		SessionDetected: transcriptSupported,
		Foreground:      lines,
	}
	// A startup resume ID is exact evidence only until a slash command can
	// switch the TUI in place. Never infer a thread from cwd or recency.
	if cli == "codex" && live.AIIdentityGeneration() == 0 {
		if id := resumeSessionID(lines, "codex"); aiStatusID.MatchString(id) {
			result.CodexThreadID = id
		}
	}
	if directory, directoryErr := live.BridgeDirectory(ctx); directoryErr == nil {
		result.Directory = strings.TrimSpace(directory)
	}
	// The tmux pane path follows the pane's shell and can be stale after a
	// restore. The foreground CLI's own cwd is where its resume record lives.
	if cli != "" {
		meta, client := live.Meta(), live.SSHClient()
		if client != nil && meta.SessionMode != "normal" {
			command := "tmux -L " + shellQuote(meta.TmuxSocket) + " display-message -p -t " + shellQuote(meta.TmuxName) + " '#{pane_pid}'"
			if panePID, paneErr := runRemoteCommand(ctx, client, command, nil); paneErr == nil {
				if sftpClient, sftpErr := sftp.NewClient(client); sftpErr == nil {
					if cwd, cwdErr := foregroundCLIDirectory(ctx, sftpClient, "/proc", strings.TrimSpace(panePID), cli); cwdErr == nil && cwd != "" {
						result.Directory = cwd
					}
					sftpClient.Close()
				}
			}
		}
	}
	if processErr != nil {
		result.Reason = "无法确认当前前台 AI CLI：" + processErr.Error()
	} else if !result.Available {
		if len(lines) == 0 {
			result.Reason = "当前终端没有可识别的 AI CLI 进程"
		} else if cli != "" {
			result.Reason = "AI 对话当前只读取 Codex、Claude Code 和 Antigravity 的会话记录"
		} else {
			result.Reason = "当前前台进程不是受支持的 AI CLI"
		}
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) sessionAIConversationInput(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Text string `json:"text"`
	}
	if !decode(w, r, &input) {
		return
	}
	input.Text = strings.TrimSpace(input.Text)
	if input.Text == "" || len(input.Text) > 48<<10 || strings.ContainsRune(input.Text, '\x00') {
		writeError(w, http.StatusBadRequest, "invalid_ai_input", "消息需为 1 到 48 KiB，且不能包含空字符")
		return
	}
	live, err := a.terminals.Get(currentUser(r).ID, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "session_not_attached", "终端当前未连接")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	lines, err := live.ForegroundCommandLines(ctx)
	cli, _ := detectAICLI(lines)
	if err != nil || cli == "" {
		writeError(w, http.StatusConflict, "ai_cli_not_running", "当前会话没有运行受支持的 AI CLI，请先回到 Codex、Claude Code 或 Antigravity 对话")
		return
	}
	data := []byte("\x1b[200~" + input.Text + "\x1b[201~\r")
	n, err := live.WriteExternal(ctx, data)
	if err != nil {
		writeError(w, http.StatusConflict, "ai_input_rejected", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"success": true, "bytes": n, "status": "written"})
}

// Escape cancels a turn in both supported CLIs without terminating the CLI.
func (a *API) sessionAIConversationInterrupt(w http.ResponseWriter, r *http.Request) {
	live, err := a.terminals.Get(currentUser(r).ID, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "session_not_attached", "终端当前未连接")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	lines, err := live.ForegroundCommandLines(ctx)
	cli, _ := detectAICLI(lines)
	if err != nil || (cli != "codex" && cli != "claude" && cli != "agy") {
		writeError(w, http.StatusConflict, "ai_cli_not_running", "当前会话没有运行受支持的 AI CLI")
		return
	}
	if _, err := a.store.ChangeAIQueue(currentUser(r).ID, chi.URLParam(r, "id"), -1, func(q *store.AIQueue) error {
		for _, task := range q.Tasks {
			if task.Pending() {
				q.Paused = true
				q.Message = "任务已中断，队列已暂停"
				break
			}
		}
		return nil
	}); err != nil {
		writeError(w, 500, "ai_queue_pause_failed", "无法暂停待投递任务，请重试")
		return
	}
	if _, err := live.WriteExternal(ctx, []byte("\x1b")); err != nil {
		writeError(w, http.StatusConflict, "ai_input_rejected", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

func (a *API) sessionAIConversationScreen(w http.ResponseWriter, r *http.Request) {
	live, err := a.terminals.Get(currentUser(r).ID, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "session_not_attached", "终端当前未连接")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	lines, err := live.ForegroundCommandLines(ctx)
	cli, label := detectAICLI(lines)
	if err != nil || cli == "" {
		writeError(w, http.StatusConflict, "ai_cli_not_running", "当前会话没有运行受支持的 AI CLI")
		return
	}
	snapshot, err := live.BridgeScreenSnapshot(ctx)
	if err != nil {
		writeError(w, http.StatusBadGateway, "screen_unavailable", "读取终端画面失败")
		return
	}
	maxLines := 160
	text := ""
	if snapshot.Capture != nil {
		plain, _ := boundAIConversationText(terminalPlainText(*snapshot.Capture), maxLines)
		text = terminalPlainText(plain)
	} else {
		plain, _ := boundAIConversationText(terminalPlainText(sessionbridge.RenderText(snapshot.Raw, snapshot.Cols, snapshot.Rows, maxLines)), maxLines)
		text = terminalPlainText(plain)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cli": cli, "label": label, "text": text, "source": snapshot.Source,
		"truncated": snapshot.Truncated, "rows": snapshot.Rows, "cols": snapshot.Cols,
	})
}

// sessionAIConversationStream returns the CLI's own resume transcript. The TUI
// is only a renderer; JSONL records contain the exact user/assistant Markdown.
func (a *API) sessionAIConversationStream(w http.ResponseWriter, r *http.Request) {
	live, err := a.terminals.Get(currentUser(r).ID, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "session_not_attached", "终端当前未连接")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	lines, err := live.ForegroundCommandLines(ctx)
	cli, label := detectAICLI(lines)
	if err != nil || cli == "" {
		writeError(w, http.StatusConflict, "ai_cli_not_running", "当前会话没有运行受支持的 AI CLI")
		return
	}
	directory, directoryErr := live.BridgeDirectory(ctx)
	if directoryErr != nil {
		writeError(w, http.StatusBadGateway, "directory_unavailable", "无法读取 CLI 当前目录")
		return
	}
	client := live.SSHClient()
	if client == nil {
		writeError(w, http.StatusNotFound, "session_not_attached", "终端当前未连接")
		return
	}
	sftpClient, err := sftp.NewClient(client)
	if err != nil {
		writeError(w, http.StatusBadGateway, "transcript_unavailable", "无法读取 CLI 会话记录")
		return
	}
	defer sftpClient.Close()
	meta := live.Meta()
	scope := strings.Join([]string{currentUser(r).ID, meta.HostID, meta.ID, client.User(), client.RemoteAddr().String()}, "\x00")
	record := strings.TrimSpace(r.URL.Query().Get("record"))
	processRecord := ""
	if resumeSessionID(lines, cli) == "" || live.AIIdentityGeneration() > 0 {
		panePID := ""
		if meta.SessionMode != "normal" {
			panePID, err = runRemoteCommand(ctx, client, "tmux -L "+shellQuote(meta.TmuxSocket)+" display-message -p -t "+shellQuote(meta.TmuxName)+" '#{pane_pid}'", nil)
			if err != nil {
				writeError(w, http.StatusNotFound, "transcript_not_found", "无法定位当前 tmux 前台进程，不会读取其他会话")
				return
			}
			panePID = strings.TrimSpace(panePID)
			if panePID == "" {
				writeError(w, http.StatusNotFound, "transcript_not_found", "当前 tmux pane 未提供进程身份")
				return
			}
		}
		home, homeErr := sftpClient.Getwd()
		if homeErr != nil {
			writeError(w, http.StatusNotFound, "transcript_not_found", "无法定位 CLI 会话目录")
			return
		}
		if cwd, cwdErr := foregroundCLIDirectory(ctx, sftpClient, "/proc", panePID, cli); cwdErr == nil && cwd != "" {
			directory = cwd
		}
		processRecord, err = resolveAIProcessTranscriptForSession(ctx, sftpClient, "/proc", home, meta.ID, panePID, cli, directory, live, client)
		if errors.Is(err, errAITranscriptPending) {
			writeAIPendingStreamOrHistoryReset(w, r, cli, label, directory)
			return
		}
		if err != nil {
			code := "transcript_not_found"
			if errors.Is(err, errAITranscriptUnbound) {
				code = "ai_binding_required"
			}
			writeError(w, http.StatusNotFound, code, err.Error())
			return
		}
	}
	snapshot, err := readAICLITranscriptSnapshot(ctx, sftpClient, cli, directory, scope, record, lines, processRecord)
	if errors.Is(err, errAITranscriptPending) {
		writeAIPendingStreamOrHistoryReset(w, r, cli, label, directory)
		return
	}
	if err != nil {
		writeError(w, http.StatusNotFound, "transcript_not_found", err.Error())
		return
	}
	if before := strings.TrimSpace(r.URL.Query().Get("before")); before != "" {
		if len(before) > 8192 {
			writeError(w, http.StatusBadRequest, "invalid_ai_history_cursor", "历史分页游标无效")
			return
		}
		if !aiHistorySourceMatches(r, snapshot) {
			writeError(w, http.StatusConflict, "ai_history_reset", "会话记录已更新，请重新同步后加载历史")
			return
		}
		page, pageErr := readAITranscriptHistory(ctx, sftpClient, snapshot.Path, cli, before, scope)
		if errors.Is(pageErr, errAIHistoryReset) || (pageErr == nil && page.Generation != snapshot.Generation) {
			writeError(w, http.StatusConflict, "ai_history_reset", "会话记录已更新，请重新同步后加载历史")
			return
		}
		if pageErr != nil {
			writeError(w, http.StatusBadGateway, "ai_history_unavailable", "读取更早消息失败，请重试")
			return
		}
		writeAITranscriptHistoryPage(w, r, page)
		return
	}
	messages, transcriptPath, turnState := snapshot.Messages, snapshot.Path, snapshot.State
	activity, activityErr := readAITranscriptActivity(sftpClient, transcriptPath, cli, scope)
	if activityErr != nil {
		activity = aiTranscriptActivityBundle{Activities: []aiTranscriptActivity{}}
	}
	messages = filterFinalAITranscriptMessages(messages, activity)
	activityVersion := activitySignature(activity)
	turnState = aiLiveTurnState(ctx, live, cli, turnState)
	response := map[string]any{
		"cli": cli, "label": label, "directory": directory,
		"turnState": turnState.String(), "activitySignature": activityVersion,
	}
	if activityVersion != strings.TrimSpace(r.URL.Query().Get("activitySince")) {
		response["activity"] = activity.Activities
	}
	if !snapshot.CatchingUp {
		if usage, usageErr := readAISessionUsage(sftpClient, transcriptPath, cli, scope); usageErr == nil && usage.TotalTokens > 0 {
			response["usage"] = usage
		}
	}
	writeAITranscriptStream(w, r, messages, transcriptPath, response, snapshot)
}

// writeAITranscriptStream applies the HTTP cursor contract to the visible history.
func writeAITranscriptStream(w http.ResponseWriter, r *http.Request, messages []aiTranscriptMessage, transcriptPath string, response map[string]any, windows ...aiTranscriptSnapshot) {
	if messages == nil {
		messages = []aiTranscriptMessage{}
	}
	since := strings.TrimSpace(r.URL.Query().Get("since"))
	signature := transcriptSignature(messages)
	record := filepath.Base(transcriptPath)
	sameRecord := strings.TrimSpace(r.URL.Query().Get("record")) == record
	changed := signature != since || !sameRecord
	generation := strings.TrimSpace(r.URL.Query().Get("generation"))
	if len(windows) > 0 {
		addAITranscriptWindow(response, windows[0])
		changed = changed || generation != windows[0].Generation
	}
	response["changed"], response["signature"] = changed, signature
	response["record"], response["count"], response["replace"] = record, len(messages), false
	// The client keeps its own history, so an unchanged transcript is
	// acknowledged without resending it on every poll.
	if changed {
		after := strings.TrimSpace(r.URL.Query().Get("after"))
		canAppend := aiTranscriptCanAppend(messages, after, since, sameRecord)
		if len(windows) > 0 {
			scope := aiTranscriptReplaceScope(windows[0], generation, sameRecord || strings.TrimSpace(r.URL.Query().Get("record")) == "")
			response["replaceScope"] = scope
			if scope == "all" {
				canAppend = false
				response["resetReason"] = "source_changed"
			}
		}
		response["replace"] = !canAppend
		if canAppend {
			response["messages"] = aiTranscriptDelta(messages, after, since, true)
		} else {
			response["messages"] = messages
		}
	}
	writeJSON(w, http.StatusOK, response)
}

// writeAIPendingStream answers a bound CLI that is running but has no resume
// record yet. An empty, successful transcript keeps the composer enabled so the
// first prompt can be sent from the phone.
func writeAIPendingStream(w http.ResponseWriter, cli, label, directory string) {
	empty := aiTranscriptActivityBundle{Activities: []aiTranscriptActivity{}}
	writeJSON(w, http.StatusOK, map[string]any{
		"changed": true, "signature": transcriptSignature(nil), "cli": cli,
		"replace": true, "replaceScope": "all", "pending": true,
		"generation": "", "historyCursor": "", "hasMoreHistory": false, "catchingUp": false,
		"label": label, "directory": directory, "count": 0, "record": "",
		"turnState": aiTurnIdle.String(), "activitySignature": activitySignature(empty),
		"messages": []aiTranscriptMessage{}, "activity": []aiTranscriptActivity{},
	})
}

// Include the cursor record itself: some CLIs append updates for the same
// message ID. A missing/expired cursor or changed file falls back to history.
func aiTranscriptDelta(messages []aiTranscriptMessage, after, since string, sameRecord bool) []aiTranscriptMessage {
	if aiTranscriptCanAppend(messages, after, since, sameRecord) {
		for index := len(messages) - 1; index >= 0; index-- {
			if messages[index].ID == after {
				return messages[index:]
			}
		}
	}
	return messages
}

// Appending is safe only when the client's entire acknowledged prefix still
// exists unchanged in the same record. Filtering commentary, truncation and
// rewrites must replace the client's transcript, including removed messages.
func aiTranscriptCanAppend(messages []aiTranscriptMessage, after, since string, sameRecord bool) bool {
	if !sameRecord || after == "" || since == "" {
		return false
	}
	for index := len(messages) - 1; index >= 0; index-- {
		if messages[index].ID == after {
			return transcriptSignature(messages[:index+1]) == since
		}
	}
	return false
}

func transcriptSignature(messages []aiTranscriptMessage) string {
	hash := fnv.New64a()
	for _, message := range messages {
		_, _ = io.WriteString(hash, message.ID)
		_, _ = io.WriteString(hash, "\x00")
		_, _ = io.WriteString(hash, message.Role)
		_, _ = io.WriteString(hash, "\x00")
		_, _ = io.WriteString(hash, message.Content)
		_, _ = io.WriteString(hash, "\x00")
		_, _ = io.WriteString(hash, message.Timestamp)
		_, _ = io.WriteString(hash, "\x00")
		_, _ = io.WriteString(hash, message.Model)
		_, _ = io.WriteString(hash, "\x00"+strconv.Itoa(message.Tokens)+"\x00")
		_, _ = io.WriteString(hash, strconv.FormatInt(message.SourceOffset, 10)+"\x00")
	}
	return strconv.FormatUint(hash.Sum64(), 10)
}

func boundAIConversationText(value string, maxLines int) (string, bool) {
	value = strings.TrimSpace(strings.ReplaceAll(value, "\r\n", "\n"))
	lines := strings.Split(value, "\n")
	truncated := len(lines) > maxLines
	if truncated {
		lines = lines[len(lines)-maxLines:]
	}
	value = strings.Join(lines, "\n")
	if len(value) > 96<<10 {
		value = value[len(value)-(96<<10):]
		truncated = true
	}
	return value, truncated
}
