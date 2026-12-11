package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/pkg/sftp"
	"github.com/ttyob/velin-web-ssh/internal/terminal"
	"golang.org/x/crypto/ssh"
)

const (
	aiControlsTailBytes = 2 << 20
	aiCatalogReadLimit  = 4 << 20
)

var aiEffortLevels = []string{"low", "medium", "high", "xhigh", "max"}

// Codex also exposes "ultra" on its newest models; the other CLIs stop at max.
var aiAllEffortLevels = append(append([]string{}, aiEffortLevels...), "ultra")

var aiModelIDPattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._:/@\\[\\]()+ -]{0,119}$")

func supportedAIEffort(level string) bool {
	for _, item := range aiAllEffortLevels {
		if item == level {
			return true
		}
	}
	return false
}

// supportedAICLIEffort keeps "ultra" bound to Codex. Claude Code and agy
// reject it, so the API must not forward it even if a caller sends it.
func supportedAICLIEffort(cli, level string) bool {
	levels := aiEffortLevels
	if cli == "codex" {
		levels = aiAllEffortLevels
	}
	for _, item := range levels {
		if item == level {
			return true
		}
	}
	return false
}

// resolveLiveAITranscript finds the record owned by the CLI the terminal is
// showing. It mirrors the stream handler so both endpoints agree on identity.
func resolveLiveAITranscript(ctx context.Context, live *terminal.Session, client *ssh.Client, sftpClient *sftp.Client, lines []string, cli, directory, record string) (string, string, error) {
	if resumeSessionID(lines, cli) != "" && live.AIIdentityGeneration() == 0 {
		return directory, "", nil
	}
	panePID := ""
	meta := live.Meta()
	if meta.SessionMode != "normal" {
		command := "tmux -L " + shellQuote(meta.TmuxSocket) + " display-message -p -t " + shellQuote(meta.TmuxName) + " '#{pane_pid}'"
		out, err := runRemoteCommand(ctx, client, command, nil)
		if err != nil {
			return directory, "", errors.New("无法定位当前 tmux 前台进程，不会读取其他会话")
		}
		panePID = strings.TrimSpace(out)
		if panePID == "" {
			return directory, "", errors.New("当前 tmux pane 未提供进程身份")
		}
	}
	home, err := sftpClient.Getwd()
	if err != nil {
		return directory, "", errors.New("无法定位 CLI 会话目录")
	}
	if cwd, cwdErr := foregroundCLIDirectory(ctx, sftpClient, "/proc", panePID, cli); cwdErr == nil && cwd != "" {
		directory = cwd
	}
	processRecord, err := resolveAIProcessTranscriptForSession(ctx, sftpClient, "/proc", home, meta.ID, panePID, cli, directory, live, client)
	if err != nil {
		return directory, "", err
	}
	return directory, processRecord, nil
}

func readAIFile(client *sftp.Client, name string, limit int64) ([]byte, error) {
	file, err := client.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return io.ReadAll(io.LimitReader(file, limit))
}

// readAITail reads the newest bytes of a record; model and usage rows are
// appended at the end of files that can grow to tens of megabytes.
func readAITail(client *sftp.Client, name string, limit int64) ([]byte, error) {
	info, err := client.Stat(name)
	if err != nil {
		return nil, err
	}
	size := info.Size()
	start := size - limit
	if start < 0 {
		start = 0
	}
	file, err := client.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data := make([]byte, size-start)
	if _, err := file.ReadAt(data, start); err != nil && err != io.EOF {
		return nil, err
	}
	return data, nil
}

// ---- state parsing ----

type aiControlState struct {
	model        string
	effort       string
	effortSource string
	effortReason string
	used         int64
	window       int64
}

func parseAIControlState(data []byte, cli string) aiControlState {
	if cli == "claude" {
		return parseClaudeControlState(data)
	}
	state := aiControlState{}
	lines := strings.Split(string(data), "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		line := strings.TrimSpace(lines[index])
		if line == "" || line[0] != '{' {
			continue
		}
		var record map[string]any
		if json.Unmarshal([]byte(line), &record) != nil {
			continue
		}
		switch cli {
		case "codex":
			if stringValue(record["type"]) == "turn_context" {
				payload, _ := record["payload"].(map[string]any)
				if state.model == "" {
					state.model = stringValue(payload["model"])
				}
				if state.effort == "" {
					state.effort = stringValue(payload["effort"])
				}
			}
			if stringValue(record["type"]) == "event_msg" && state.used == 0 {
				payload, _ := record["payload"].(map[string]any)
				if stringValue(payload["type"]) == "token_count" {
					info, _ := payload["info"].(map[string]any)
					usage, _ := info["last_token_usage"].(map[string]any)
					state.used = int64(numberValue(usage["total_tokens"]))
					if state.used == 0 {
						state.used = int64(numberValue(usage["input_tokens"]) + numberValue(usage["output_tokens"]))
					}
					state.window = int64(numberValue(info["model_context_window"]))
				}
			}
		case "agy":
			if stringValue(record["type"]) == "PLANNER_RESPONSE" {
				if state.model == "" {
					state.model = stringValue(record["model"])
				}
				if state.used == 0 {
					state.used = int64(numberValue(record["input_tokens"]) +
						numberValue(record["cache_read_tokens"]) +
						numberValue(record["output_tokens"]))
				}
			}
		}
		if state.model != "" && state.used != 0 {
			break
		}
	}
	return state
}

func numberValue(value any) float64 {
	switch typed := value.(type) {
	case float64:
		return typed
	case json.Number:
		parsed, _ := typed.Float64()
		return parsed
	case string:
		parsed, _ := strconv.ParseFloat(typed, 64)
		return parsed
	}
	return 0
}

// ---- model catalogs ----

type codexCatalogModel struct {
	Slug                     string
	DisplayName              string
	Description              string
	DefaultReasoningLevel    string
	Visibility               string
	ContextWindow            int64
	SupportedReasoningLevels []struct {
		Effort string
	}
}

func (m *codexCatalogModel) unmarshal(raw map[string]any) {
	m.Slug = stringValue(raw["slug"])
	m.DisplayName = stringValue(raw["display_name"])
	m.Description = stringValue(raw["description"])
	m.DefaultReasoningLevel = stringValue(raw["default_reasoning_level"])
	m.Visibility = stringValue(raw["visibility"])
	m.ContextWindow = int64(numberValue(raw["context_window"]))
	levels, _ := raw["supported_reasoning_levels"].([]any)
	for _, item := range levels {
		level, _ := item.(map[string]any)
		m.SupportedReasoningLevels = append(m.SupportedReasoningLevels, struct{ Effort string }{Effort: stringValue(level["effort"])})
	}
}

type codexCatalogCacheEntry struct {
	at     time.Time
	models []map[string]any
}

var codexCatalogCache sync.Map

func codexModelChoices(ctx context.Context, sshClient *ssh.Client, client *sftp.Client, home, sessionID string) []map[string]any {
	if data, err := readAIFile(client, path.Join(home, ".codex/models_cache.json"), aiCatalogReadLimit); err == nil {
		if models := codexModelChoicesFromCatalog(data); len(models) > 0 {
			return models
		}
	}
	// Older installs ship no models_cache.json. The CLI renders the same
	// catalog itself, so ask it instead of showing a single fallback row.
	if cached, ok := codexCatalogCache.Load(sessionID); ok {
		entry := cached.(codexCatalogCacheEntry)
		if time.Since(entry.at) < 10*time.Minute && len(entry.models) > 0 {
			return entry.models
		}
	}
	out, err := runRemoteCommand(ctx, sshClient, "bash -lc 'codex debug models 2>/dev/null'", nil)
	if err != nil && out == "" {
		return nil
	}
	models := codexModelChoicesFromCatalog([]byte(out))
	if len(models) > 0 {
		codexCatalogCache.Store(sessionID, codexCatalogCacheEntry{at: time.Now(), models: models})
	}
	return models
}

func codexModelChoicesFromCatalog(data []byte) []map[string]any {
	var catalog map[string]any
	if json.Unmarshal(data, &catalog) != nil {
		return nil
	}
	entries, _ := catalog["models"].([]any)
	result := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		raw, _ := entry.(map[string]any)
		var model codexCatalogModel
		model.unmarshal(raw)
		if model.Slug == "" || (model.Visibility != "" && model.Visibility != "list") {
			continue
		}
		efforts := make([]string, 0, len(model.SupportedReasoningLevels))
		for _, level := range model.SupportedReasoningLevels {
			if level.Effort != "" && level.Effort != "none" {
				efforts = append(efforts, level.Effort)
			}
		}
		result = append(result, map[string]any{
			"id": model.Slug, "name": model.DisplayName, "detail": model.Description,
			"efforts": efforts, "defaultEffort": model.DefaultReasoningLevel,
			"contextWindow": model.ContextWindow,
		})
	}
	sort.SliceStable(result, func(i, j int) bool {
		return stringValue(result[i]["name"]) < stringValue(result[j]["name"])
	})
	return result
}

func codexModelEfforts(models []map[string]any, model string) []string {
	for _, item := range models {
		if stringValue(item["id"]) == model {
			if efforts := stringList(item["efforts"]); len(efforts) > 0 {
				return efforts
			}
		}
	}
	return append([]string{}, aiAllEffortLevels...)
}

func stringList(value any) []string {
	items, _ := value.([]string)
	if items != nil {
		return items
	}
	raw, _ := value.([]any)
	result := make([]string, 0, len(raw))
	for _, item := range raw {
		if text := stringValue(item); text != "" {
			result = append(result, text)
		}
	}
	return result
}

func codexConfigDefaults(client *sftp.Client, home string) (string, string) {
	data, err := readAIFile(client, path.Join(home, ".codex/config.toml"), 256<<10)
	if err != nil {
		return "", ""
	}
	model, effort := "", ""
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			continue
		}
		if value, ok := strings.CutPrefix(line, "model ="); ok {
			model = strings.Trim(strings.TrimSpace(value), "\"")
		}
		if value, ok := strings.CutPrefix(line, "model_reasoning_effort ="); ok {
			effort = strings.Trim(strings.TrimSpace(value), "\"")
		}
	}
	return model, effort
}

func claudeModelChoices(current string) []map[string]any {
	choices := []map[string]any{
		{"id": "sonnet", "name": "Sonnet 5.5", "detail": "日常编码与长任务", "contextWindow": 1000000},
		{"id": "opus", "name": "Opus 5.5", "detail": "最强推理，成本更高", "contextWindow": 1000000},
		{"id": "haiku", "name": "Haiku 4.5", "detail": "最快、最轻量", "contextWindow": 200000},
	}
	lower := strings.ToLower(current)
	if current != "" && !strings.Contains(lower, "sonnet") &&
		!strings.Contains(lower, "opus") && !strings.Contains(lower, "haiku") {
		choices = append(choices, map[string]any{"id": current, "name": current})
	}
	return choices
}

// Claude's saved settings are defaults, not evidence of the live selection:
// environment, --effort, project/managed settings, session-only max and model
// routing can all make ~/.claude/settings.json disagree with this process.
// Read only this session's CLI records, never another model's saved setting.
func parseClaudeControlState(data []byte) aiControlState {
	state := aiControlState{}
	for _, line := range strings.Split(string(data), "\n") {
		var record map[string]any
		if json.Unmarshal([]byte(line), &record) != nil || record["isSidechain"] == true {
			continue
		}
		if stringValue(record["type"]) == "assistant" {
			message, _ := record["message"].(map[string]any)
			state.model = stringValue(message["model"])
			// An absent level is unknown, not the preceding model/turn's level.
			state.effort, state.effortSource, state.effortReason = "", "", ""
			if level := stringValue(record["effort"]); supportedAICLIEffort("claude", level) {
				state.effort, state.effortSource = level, "last_turn"
			}
			if usage, ok := message["usage"].(map[string]any); ok {
				state.used = int64(numberValue(usage["input_tokens"]) +
					numberValue(usage["cache_creation_input_tokens"]) +
					numberValue(usage["cache_read_input_tokens"]) +
					numberValue(usage["output_tokens"]))
			}
			continue
		}
		text := claudeControlText(record)
		if strings.HasPrefix(text, "<command-name>/model</command-name>") {
			state.model, state.effort, state.effortSource, state.effortReason = "", "", "", ""
		}
		if strings.HasPrefix(text, "<command-name>/effort</command-name>") {
			state.effort, state.effortSource, state.effortReason = "", "", ""
		}
		if level, reason, seen := claudeEffortReply(text); seen {
			state.effort, state.effortSource, state.effortReason = level, "cli_rejection", reason
			if level != "" {
				state.effortSource = "cli_local_command"
			}
		}
	}
	return state
}

func claudeControlText(record map[string]any) string {
	if record["isSidechain"] == true || record["isMeta"] == true {
		return ""
	}
	switch stringValue(record["type"]) {
	case "user":
		message, _ := record["message"].(map[string]any)
		return strings.TrimSpace(transcriptText(message["content"], "user"))
	case "system":
		if stringValue(record["subtype"]) == "local_command" {
			return strings.TrimSpace(stringValue(record["content"]))
		}
	}
	return ""
}

var claudeEffortReplyPattern = regexp.MustCompile(`^Set effort level to (low|medium|high|xhigh|max)(?:$|[ .(])`)
var claudeEffortEnvPattern = regexp.MustCompile(`CLAUDE_CODE_EFFORT_LEVEL=(low|medium|high|xhigh|max|auto|unset)(?:$|[ .,(])`)

// Only recognize explicit local CLI acknowledgements. Errors/overrides take
// precedence even if their text quotes the desired level. Unknown output stays
// unconfirmed; it must never be converted into a successful setting change.
func claudeEffortReply(text string) (level, reason string, seen bool) {
	closing := "</local-command-stdout>"
	body, ok := strings.CutPrefix(text, "<local-command-stdout>")
	if !ok {
		body, ok = strings.CutPrefix(text, "<local-command-stderr>")
		closing = "</local-command-stderr>"
	}
	if !ok {
		return "", "", false
	}
	body, ok = strings.CutSuffix(body, closing)
	if !ok {
		return "", "", false
	}
	body = strings.TrimSpace(stripTerminalEscapes(body))
	lower := strings.ToLower(body)
	if !strings.Contains(lower, "effort") {
		return "", "", false
	}
	if strings.Contains(lower, "not applied") || strings.Contains(lower, "overrides") {
		if match := claudeEffortEnvPattern.FindStringSubmatch(body); len(match) == 2 {
			return "", "CLI 回执显示环境变量 CLAUDE_CODE_EFFORT_LEVEL=" + match[1] + " 优先于会话选择，本次推理强度未应用；请调整启动环境后重启该 CLI", true
		}
	}
	for _, marker := range []string{"not applied", "overrides", "couldn't", "cannot", "unknown", "usage:", "capped", "clamped", "maximum", "not supported", "doesn't support"} {
		if strings.Contains(lower, marker) {
			return "", "CLI 未确认应用该推理强度，可能受环境变量、模型支持范围或组织上限限制；请在终端查看 /effort status", true
		}
	}
	if match := claudeEffortReplyPattern.FindStringSubmatch(body); len(match) == 2 {
		return match[1], "", true
	}
	return "", "CLI 未返回可识别的推理强度确认；请在终端查看 /effort status", true
}

func claudeEffortConfirmation(data []byte, requested string) (level, reason string, seen bool) {
	matched := false
	for _, line := range strings.Split(string(data), "\n") {
		var record map[string]any
		if json.Unmarshal([]byte(line), &record) != nil {
			continue
		}
		text := claudeControlText(record)
		if strings.HasPrefix(text, "<command-name>") {
			matched = strings.HasPrefix(text, "<command-name>/effort</command-name>") &&
				strings.Contains(text, "<command-args>"+requested+"</command-args>")
			continue
		}
		if matched {
			if level, reason, seen = claudeEffortReply(text); seen {
				if level != "" && level != requested {
					return "", "CLI 确认的推理强度与请求不一致；请在终端查看 /effort status", true
				}
				return level, reason, true
			}
		}
	}
	return "", "", false
}

func waitClaudeEffortConfirmation(ctx context.Context, client *sftp.Client, transcript string, offset int64, requested string) (string, string) {
	if transcript == "" || offset < 0 {
		return "", ""
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		file, err := client.Open(transcript)
		if err != nil {
			return "", ""
		}
		_, err = file.Seek(offset, io.SeekStart)
		var data []byte
		if err == nil {
			data, err = io.ReadAll(io.LimitReader(file, aiControlsTailBytes))
		}
		file.Close()
		if err != nil {
			return "", ""
		}
		// A trailing partial JSON row is not an acknowledgement yet.
		if end := strings.LastIndexByte(string(data), '\n'); end >= 0 {
			if level, reason, seen := claudeEffortConfirmation(data[:end], requested); seen {
				return level, reason
			}
		}
		select {
		case <-ctx.Done():
			return "", ""
		case <-ticker.C:
		}
	}
}

type agyModelCacheEntry struct {
	at     time.Time
	models []map[string]any
}

var agyModelCache sync.Map

// agyModelBase drops the reasoning suffix from a tagged agy model id. The
// catalog publishes one id per level (gemini-4-neon-high, ...-low), while the
// picker presents the family once and lets the effort row choose the level.
func agyModelBase(model string) string {
	lower := strings.ToLower(model)
	for _, level := range []string{"xhigh", "max", "high", "medium", "low"} {
		if strings.HasSuffix(lower, "-"+level) {
			return model[:len(model)-len(level)-1]
		}
	}
	return model
}

func agyEffortSuffix(model string) string {
	lower := strings.ToLower(model)
	for _, level := range []string{"xhigh", "max", "high", "medium", "low"} {
		if strings.HasSuffix(lower, "-"+level) {
			return level
		}
	}
	return ""
}

func agyModelFamilyName(name string) string {
	lower := strings.ToLower(name)
	for _, level := range []string{"xhigh", "max", "high", "medium", "low"} {
		suffix := " (" + level + ")"
		if strings.HasSuffix(lower, suffix) {
			return strings.TrimSpace(name[:len(name)-len(suffix)])
		}
	}
	return name
}

func sortAIEfforts(efforts []string) {
	rank := func(level string) int {
		for index, item := range aiEffortLevels {
			if item == level {
				return index
			}
		}
		return len(aiEffortLevels)
	}
	sort.SliceStable(efforts, func(i, j int) bool { return rank(efforts[i]) < rank(efforts[j]) })
}

func agyDefaultEffort(efforts []string) string {
	for _, level := range efforts {
		if level == "medium" {
			return "medium"
		}
	}
	if len(efforts) > 0 {
		return efforts[0]
	}
	return ""
}

// agyModelChoicesFromCatalog collapses the raw CLI catalog into model families
// with the reasoning levels each family actually offers.
func agyModelChoicesFromCatalog(out string) []map[string]any {
	type family struct {
		id      string
		name    string
		efforts []string
	}
	families := make([]*family, 0, 16)
	index := make(map[string]*family, 16)
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.Contains(line, "Fetching") || !strings.Contains(line, "\t") {
			continue
		}
		parts := strings.SplitN(line, "\t", 2)
		id := strings.TrimSpace(parts[0])
		name := strings.TrimSpace(parts[1])
		if id == "" {
			continue
		}
		base := agyModelBase(id)
		item, ok := index[base]
		if !ok {
			item = &family{id: base, name: agyModelFamilyName(name)}
			index[base] = item
			families = append(families, item)
		}
		level := agyEffortSuffix(id)
		if level == "" {
			continue
		}
		duplicate := false
		for _, existing := range item.efforts {
			if existing == level {
				duplicate = true
				break
			}
		}
		if !duplicate {
			item.efforts = append(item.efforts, level)
		}
	}
	models := make([]map[string]any, 0, len(families))
	for _, item := range families {
		efforts := append([]string{}, item.efforts...)
		sortAIEfforts(efforts)
		models = append(models, map[string]any{
			"id": item.id, "name": item.name, "efforts": efforts,
			"defaultEffort": agyDefaultEffort(efforts),
			"contextWindow": windowForAIModel("agy", item.id),
		})
	}
	return models
}

// agyCatalogEfforts is the union of levels offered by the catalog, used by the
// effort row while no specific model is selected yet.
func agyCatalogEfforts(models []map[string]any) []string {
	seen := make(map[string]bool, len(aiEffortLevels))
	efforts := make([]string, 0, len(aiEffortLevels))
	for _, item := range models {
		for _, level := range stringList(item["efforts"]) {
			if supportedAIEffort(level) && !seen[level] {
				seen[level] = true
				efforts = append(efforts, level)
			}
		}
	}
	if len(efforts) == 0 {
		return append([]string{}, aiEffortLevels...)
	}
	sortAIEfforts(efforts)
	return efforts
}

// agyModelVariant maps a family plus level back to the concrete id the CLI
// accepts, e.g. gemini-4-neon + high -> gemini-4-neon-high. Families without
// that level (the orchestrators, for example) keep their plain id.
func agyModelVariant(models []map[string]any, model, effort string) string {
	base := agyModelBase(model)
	if effort == "" {
		return base
	}
	for _, item := range models {
		if stringValue(item["id"]) != base {
			continue
		}
		for _, level := range stringList(item["efforts"]) {
			if level == effort {
				return base + "-" + effort
			}
		}
		return base
	}
	return base
}

// agyModelChoices asks the CLI for its catalog. The command hits the network
// for a fresh list, so the answer is cached per terminal for ten minutes.
func agyModelChoices(ctx context.Context, client *ssh.Client, sessionID string) []map[string]any {
	if cached, ok := agyModelCache.Load(sessionID); ok {
		entry := cached.(agyModelCacheEntry)
		if time.Since(entry.at) < 10*time.Minute && len(entry.models) > 0 {
			return entry.models
		}
	}
	out, err := runRemoteCommand(ctx, client, "bash -lc 'agy models 2>/dev/null'", nil)
	if err != nil {
		return nil
	}
	models := agyModelChoicesFromCatalog(out)
	if len(models) > 0 {
		agyModelCache.Store(sessionID, agyModelCacheEntry{at: time.Now(), models: models})
	}
	return models
}

func effortFromAgyModel(model, fallback string) string {
	if level := agyEffortSuffix(model); level != "" {
		return level
	}
	if supportedAIEffort(fallback) {
		return fallback
	}
	return "medium"
}

func windowForAIModel(cli, model string) int64 {
	lower := strings.ToLower(model)
	switch cli {
	case "claude":
		if strings.Contains(lower, "5-5") || strings.Contains(lower, "sonnet-5") || strings.Contains(lower, "opus-5") {
			return 1000000
		}
		return 200000
	case "agy":
		if strings.Contains(lower, "opus-4-6") {
			return 250000
		}
		return 1000000
	}
	return 0
}

// ---- handlers ----

func (a *API) sessionAIConversationControls(w http.ResponseWriter, r *http.Request) {
	live, err := a.terminals.Get(currentUser(r).ID, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "session_not_attached", "终端当前未连接")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	lines, err := live.ForegroundCommandLines(ctx)
	cli, label := detectAICLI(lines)
	if err != nil || cli == "" {
		writeError(w, http.StatusConflict, "ai_cli_not_running", "当前会话没有运行受支持的 AI CLI")
		return
	}
	if cli != "codex" && cli != "claude" && cli != "agy" {
		writeError(w, http.StatusConflict, "ai_cli_unsupported", "当前 AI CLI 不支持切换模型")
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
	directory := ""
	if current, dirErr := live.BridgeDirectory(ctx); dirErr == nil {
		directory = strings.TrimSpace(current)
	}
	directory, processRecord, resolveErr := resolveLiveAITranscript(ctx, live, client, sftpClient, lines, cli, directory, "")
	pending := errors.Is(resolveErr, errAITranscriptPending)
	if resolveErr != nil && !pending {
		writeError(w, http.StatusNotFound, "transcript_not_found", resolveErr.Error())
		return
	}
	result := map[string]any{
		"cli": cli, "label": label, "modelSupported": true,
		"effortSupported": true, "compactSupported": true,
	}
	home, homeErr := sftpClient.Getwd()
	if homeErr != nil || home == "" {
		home = "/root"
	}
	state := aiControlState{}
	if !pending {
		transcript := aiTranscriptPathForControls(ctx, sftpClient, cli, directory, meta.ID, processRecord, lines)
		if transcript != "" {
			if data, readErr := readAITail(sftpClient, transcript, aiControlsTailBytes); readErr == nil {
				state = parseAIControlState(data, cli)
			}
		}
	}
	model := state.model
	effort := state.effort
	var models []map[string]any
	var efforts []string
	switch cli {
	case "codex":
		models = codexModelChoices(ctx, client, sftpClient, home, meta.ID)
		if model == "" {
			if configModel, configEffort := codexConfigDefaults(sftpClient, home); configModel != "" {
				model, effort = configModel, configEffort
			}
		}
		efforts = codexModelEfforts(models, model)
	case "claude":
		models = claudeModelChoices(model)
		efforts = append([]string{}, aiEffortLevels...)
		result["effortSource"] = state.effortSource
		result["effortConfirmed"] = state.effortSource == "cli_local_command"
		result["effectiveEffortConfirmed"] = false
		result["reason"] = "显示当前 CLI 的本地确认或最近一轮记录；环境变量、组织上限及代理可能覆盖推理强度，Magpie 实际请求等级尚未验证"
		if effort == "" {
			result["reason"] = "尚未读取到当前会话的推理强度确认；可提交设置并在终端查看 /effort status，不能从用户默认配置推断实际请求等级"
		}
		if state.effortReason != "" {
			result["reason"] = state.effortReason
		}
	case "agy":
		models = agyModelChoices(ctx, client, meta.ID)
		efforts = agyCatalogEfforts(models)
		if model != "" {
			effort = effortFromAgyModel(model, effort)
			model = agyModelBase(model)
		}
	}
	window := state.window
	if window == 0 {
		window = windowForAIModel(cli, model)
	}
	if models == nil {
		models = []map[string]any{}
	}
	if efforts == nil {
		efforts = []string{}
	}
	if len(models) == 0 && model != "" {
		// Catalogs live on the terminal host; when it has none (or only an
		// older cache) still expose the model the record reports so effort
		// switching remains reachable.
		models = []map[string]any{{
			"id": model, "name": model, "efforts": efforts,
			"defaultEffort": effort, "contextWindow": window,
		}}
	}
	result["model"], result["effort"], result["efforts"] = model, effort, efforts
	result["models"], result["used"], result["window"] = models, state.used, window
	if pending {
		result["reason"] = "这条会话还没有写入记录，发送第一条消息后即可读取模型与上下文"
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) sessionAIConversationControl(w http.ResponseWriter, r *http.Request) {
	var input map[string]any
	if !decode(w, r, &input) {
		return
	}
	action := strings.TrimSpace(stringValue(input["action"]))
	model := strings.TrimSpace(stringValue(input["model"]))
	effort := strings.TrimSpace(stringValue(input["effort"]))
	if effort != "" && !supportedAIEffort(effort) {
		writeError(w, http.StatusBadRequest, "invalid_ai_effort", "推理强度只能是 low、medium、high、xhigh、max")
		return
	}
	if model != "" && !aiModelIDPattern.MatchString(model) {
		writeError(w, http.StatusBadRequest, "invalid_ai_model", "模型标识不合法")
		return
	}
	switch action {
	case "model":
		if model == "" {
			writeError(w, http.StatusBadRequest, "invalid_ai_model", "请选择模型")
			return
		}
	case "effort":
		if effort == "" {
			writeError(w, http.StatusBadRequest, "invalid_ai_effort", "请选择推理强度")
			return
		}
	case "compact":
	default:
		writeError(w, http.StatusBadRequest, "invalid_ai_action", "不支持的操作")
		return
	}
	value, _ := a.sessionAgentLocks.LoadOrStore(currentUser(r).ID+"\x00"+chi.URLParam(r, "id"), new(sessionAgentLock))
	lock := value.(*sessionAgentLock)
	lock.Lock()
	defer lock.Unlock()
	live, err := a.terminals.Get(currentUser(r).ID, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "session_not_attached", "终端当前未连接")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	lines, err := live.ForegroundCommandLines(ctx)
	cli, _ := detectAICLI(lines)
	if err != nil || cli == "" {
		writeError(w, http.StatusConflict, "ai_cli_not_running", "当前会话没有运行受支持的 AI CLI")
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
	directory := ""
	if current, dirErr := live.BridgeDirectory(ctx); dirErr == nil {
		directory = strings.TrimSpace(current)
	}
	directory, processRecord, resolveErr := resolveLiveAITranscript(ctx, live, client, sftpClient, lines, cli, directory, "")
	pending := errors.Is(resolveErr, errAITranscriptPending)
	if resolveErr != nil && !pending {
		writeError(w, http.StatusNotFound, "transcript_not_found", resolveErr.Error())
		return
	}
	transcript := aiTranscriptPathForControls(ctx, sftpClient, cli, directory, meta.ID, processRecord, lines)
	if transcript != "" && aiTranscriptIsRunning(sftpClient, transcript, cli) {
		writeError(w, http.StatusConflict, "ai_turn_running", "任务正在执行，结束后再切换")
		return
	}
	if effort != "" && !supportedAICLIEffort(cli, effort) {
		writeError(w, http.StatusBadRequest, "invalid_ai_effort", "当前 CLI 不支持该推理强度")
		return
	}
	if cli == "claude" && action == "model" && effort != "" {
		writeError(w, http.StatusBadRequest, "invalid_ai_action", "Claude Code 的模型和推理强度需要分别设置，/model 不会应用 effort 参数")
		return
	}
	if action == "effort" && model == "" && cli != "claude" {
		model = aiCurrentModel(sftpClient, transcript, cli)
		if model == "" {
			writeError(w, http.StatusConflict, "ai_model_unknown", "无法确认当前模型，请先发送一条消息再切换推理强度")
			return
		}
	}
	sendModel := model
	if cli == "agy" && action == "model" {
		sendModel = agyModelVariant(agyModelChoices(ctx, client, meta.ID), model, effort)
	}
	command := aiControlCommand(cli, action, sendModel, effort)
	if command == "" {
		writeError(w, http.StatusBadRequest, "invalid_ai_action", "当前 CLI 不支持该操作")
		return
	}
	// Only records appended after submission can acknowledge this operation.
	confirmationOffset := int64(-1)
	if cli == "claude" && action == "effort" && transcript != "" {
		if info, err := sftpClient.Stat(transcript); err == nil {
			confirmationOffset = info.Size()
		}
	}
	// The TUI can treat a text+CR burst as a paste and keep the command in
	// the composer. Type the text first, then submit it on its own.
	if _, err := live.WriteExternal(ctx, []byte(command)); err != nil {
		writeError(w, http.StatusConflict, "ai_input_rejected", err.Error())
		return
	}
	time.Sleep(120 * time.Millisecond)
	if _, err := live.WriteExternal(ctx, []byte("\r")); err != nil {
		writeError(w, http.StatusConflict, "ai_input_rejected", err.Error())
		return
	}
	if cli == "claude" {
		confirmedEffort, reason := "", ""
		if action == "effort" {
			confirmedEffort, reason = waitClaudeEffortConfirmation(ctx, sftpClient, transcript, confirmationOffset, effort)
		}
		if reason != "" {
			writeError(w, http.StatusConflict, "ai_control_not_applied", reason)
			return
		}
		result := claudeControlResult(command, action, model, effort, confirmedEffort)
		status := http.StatusAccepted
		if confirmedEffort != "" {
			status = http.StatusOK
		}
		writeJSON(w, status, result)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success": true, "command": command, "cli": cli, "model": model, "effort": effort,
	})
}

func claudeControlResult(command, action, model, effort, confirmedEffort string) map[string]any {
	confirmed := action == "effort" && supportedAICLIEffort("claude", confirmedEffort) && confirmedEffort == effort
	if !confirmed {
		confirmedEffort = ""
	}
	result := map[string]any{
		"success": confirmed, "submitted": true, "confirmed": confirmed,
		"status": "submitted", "command": command, "cli": "claude",
		"requestedModel": model, "requestedEffort": effort,
		"model": "", "effort": confirmedEffort, "effectiveEffortConfirmed": false,
		"reason": "命令已写入终端，尚未收到当前 CLI 的应用确认；请查看终端，勿将提交视为已切换",
	}
	if confirmed {
		result["status"] = "cli_confirmed"
		result["confirmationSource"] = "cli_local_command"
		result["reason"] = "CLI 已确认选择该推理强度；组织上限或代理仍可能覆盖，Magpie 实际请求等级尚未验证"
	}
	return result
}

// aiControlCommand maps a control action to the CLI slash command that the
// terminal receives. Codex carries the reasoning level as a flag because
// "/model <slug> <effort>" is rejected by the CLI.
func aiControlCommand(cli, action, model, effort string) string {
	switch cli {
	case "codex":
		switch action {
		case "model":
			command := "/model " + model
			if effort != "" {
				command += " --reasoning=" + effort
			}
			return command
		case "effort":
			return "/model " + model + " --reasoning=" + effort
		case "compact":
			return "/compact"
		}
	case "claude", "agy":
		switch action {
		case "model":
			return "/model " + model
		case "effort":
			return "/effort " + effort
		case "compact":
			return "/compact"
		}
	}
	return ""
}

func aiTranscriptPathForControls(ctx context.Context, client *sftp.Client, cli, directory, sessionID, processRecord string, lines []string) string {
	_, selected, _, err := readAICLITranscript(ctx, client, cli, directory, sessionID+"\x00controls", "", lines, processRecord)
	if err != nil {
		return ""
	}
	return selected
}

func aiCurrentModel(client *sftp.Client, transcript, cli string) string {
	if transcript == "" {
		return ""
	}
	data, err := readAITail(client, transcript, aiControlsTailBytes)
	if err != nil {
		return ""
	}
	return parseAIControlState(data, cli).model
}

func aiTranscriptIsRunning(client *sftp.Client, transcript, cli string) bool {
	info, err := client.Stat(transcript)
	if err != nil {
		return false
	}
	return newestAITurnState(client, transcript, cli, info.Size(), 1<<20) == aiTurnRunning
}
