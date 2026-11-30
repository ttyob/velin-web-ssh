package api

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/ttyob/velin-web-ssh/internal/sessionbridge"
)

// sessionAIConversation describes whether a live terminal currently has a
// supported interactive AI CLI in front. Detection uses process command lines,
// never the user-selected session name or model output.
type sessionAIConversation struct {
	Available       bool     `json:"available"`
	CLI             string   `json:"cli,omitempty"`
	Label           string   `json:"label,omitempty"`
	Reason          string   `json:"reason,omitempty"`
	Directory       string   `json:"directory,omitempty"`
	InputAvailable  bool     `json:"inputAvailable"`
	InputMethod     string   `json:"inputMethod,omitempty"`
	SupportsFiles   bool     `json:"supportsFiles"`
	SupportsModel   bool     `json:"supportsModel"`
	SupportsEffort  bool     `json:"supportsEffort"`
	Foreground      []string `json:"foreground,omitempty"`
	SessionDetected bool     `json:"sessionDetected"`
}

var supportedAICLIs = []struct {
	ID      string
	Label   string
	Markers []string
}{
	{ID: "codex", Label: "OpenAI Codex", Markers: []string{"codex"}},
	{ID: "claude", Label: "Claude Code", Markers: []string{"claude"}},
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
	result := sessionAIConversation{
		Available:       cli != "",
		CLI:             cli,
		Label:           label,
		InputAvailable:  cli != "",
		InputMethod:     "terminal-paste",
		SupportsFiles:   true,
		SessionDetected: cli != "",
		Foreground:      lines,
	}
	if directory, directoryErr := live.BridgeDirectory(ctx); directoryErr == nil {
		result.Directory = directory
	}
	if processErr != nil {
		result.Reason = "无法确认当前前台 AI CLI：" + processErr.Error()
	} else if !result.Available {
		if len(lines) == 0 {
			result.Reason = "当前终端没有可识别的 AI CLI 进程"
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
		writeError(w, http.StatusConflict, "ai_cli_not_running", "当前会话没有运行受支持的 AI CLI，请先回到 Codex 或 Claude 对话")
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
		text, _ = boundAIConversationText(*snapshot.Capture, maxLines)
	} else {
		text, _ = boundAIConversationText(sessionbridge.RenderText(snapshot.Raw, snapshot.Cols, snapshot.Rows, maxLines), maxLines)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"cli": cli, "label": label, "text": text, "source": snapshot.Source,
		"truncated": snapshot.Truncated, "rows": snapshot.Rows, "cols": snapshot.Cols,
	})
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
