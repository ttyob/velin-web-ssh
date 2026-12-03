package api

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"path"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
)

type cachedAITranscript struct {
	path     string
	size     int64
	consumed int64
	modified int64
	checked  time.Time
	resolved time.Time
	messages []aiTranscriptMessage
	state    aiTurnState
}

var aiTranscriptCache sync.Map

const (
	aiTranscriptLimitLines = 600
	aiTranscriptLimitBytes = 2 << 20
	aiTranscriptCandidates = 24
	aiTranscriptTailBytes  = 1 << 20
	aiTranscriptDeltaBytes = 256 << 10
	aiTranscriptStickyAge  = 3 * time.Minute
)

type aiTranscriptMessage struct {
	ID        string `json:"id"`
	Role      string `json:"role"`
	Content   string `json:"content"`
	Timestamp string `json:"timestamp,omitempty"`
	Model     string `json:"model,omitempty"`
	Tokens    int    `json:"tokens,omitempty"`
}

// aiTurnState is the newest turn boundary a transcript record wrote. Codex and
// Claude append records while a turn is still running, so a brand new message
// does not mean the agent stopped. The newest boundary is what the phone needs
// to tell "still executing" from "finished".
type aiTurnState int

const (
	aiTurnUnknown aiTurnState = iota
	aiTurnIdle
	aiTurnRunning
)

func (state aiTurnState) String() string {
	switch state {
	case aiTurnRunning:
		return "running"
	case aiTurnIdle:
		return "idle"
	default:
		return "unknown"
	}
}

// readAICLITranscript reads the resume data owned by the CLI. Cursor and
// Anthropic store display-independent JSONL records under the remote account.
// Only user/assistant prose is returned; tools, reasoning and system context
// never enter the mobile transcript.
func readAICLITranscript(ctx context.Context, client *sftp.Client, cli, directory, scope, record string, foreground []string) ([]aiTranscriptMessage, string, aiTurnState, error) {
	if cli != "codex" && cli != "claude" {
		return nil, "", aiTurnUnknown, errors.New("当前版本仅支持从 Codex 和 Claude Code 的 resume 会话读取消息")
	}
	home, err := client.Getwd()
	if err != nil || home == "" {
		home = "/root"
	}
	resumeID := resumeSessionID(foreground)
	record = strings.TrimSpace(path.Base(record))
	if record != "" && !strings.HasSuffix(record, ".jsonl") {
		record += ".jsonl"
	}
	cacheKey := scope + "\x00" + cli + "\x00" + directory
	if cachedValue, ok := aiTranscriptCache.Load(cacheKey); ok {
		cached := cachedValue.(cachedAITranscript)
		sticky := record != "" && path.Base(cached.path) == record
		if cached.path != "" && (sticky || (record == "" && time.Since(cached.resolved) < aiTranscriptStickyAge)) {
			if refreshed, readErr := refreshAITranscript(ctx, client, cached, cli); readErr == nil {
				aiTranscriptCache.Store(cacheKey, refreshed)
				return refreshed.messages, refreshed.path, refreshed.state, nil
			}
		}
	}
	type candidate struct {
		path     string
		modified int64
	}
	candidates := []candidate{}
	add := func(root string, depth, maxFiles int) {
		count := 0
		_ = walkRemoteFiles(ctx, client, root, depth, func(name string, size, modified int64) bool {
			if count >= maxFiles || ctx.Err() != nil {
				return false
			}
			if size <= 0 || size > 512<<20 || !strings.HasSuffix(name, ".jsonl") {
				return true
			}
			count++
			candidates = append(candidates, candidate{name, modified})
			return true
		})
	}
	if cli == "codex" {
		add(path.Join(home, ".codex/sessions"), 3, 500)
	} else {
		add(path.Join(home, ".claude/projects"), 2, 500)
	}
	if len(candidates) == 0 {
		return nil, "", aiTurnUnknown, errors.New("没有找到当前目录对应的 CLI resume 会话记录")
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].modified > candidates[j].modified })
	if len(candidates) > aiTranscriptCandidates {
		candidates = candidates[:aiTranscriptCandidates]
	}
	// Prefer the session the CLI was resumed with, then the transcript the
	// client already displays, then the most recently written file. Without
	// this a second CLI started in the same directory replaces the view.
	order := make([]int, 0, len(candidates))
	queued := make([]bool, len(candidates))
	queue := func(index int) {
		if index < 0 || index >= len(candidates) || queued[index] {
			return
		}
		queued[index] = true
		order = append(order, index)
	}
	if resumeID != "" {
		for index := range candidates {
			if strings.TrimSuffix(path.Base(candidates[index].path), ".jsonl") == resumeID {
				queue(index)
			}
		}
	}
	if record != "" {
		for index := range candidates {
			if path.Base(candidates[index].path) == record {
				queue(index)
			}
		}
	}
	for index := range candidates {
		queue(index)
	}
	var lastErr error
	for _, index := range order {
		selected := candidates[index]
		file, openErr := client.Open(selected.path)
		if openErr != nil {
			lastErr = openErr
			continue
		}
		matched := false
		if cli == "codex" {
			matched = codexTranscriptMatches(file, directory)
		} else {
			matched = claudeTranscriptMatches(file, directory)
		}
		_ = file.Close()
		if !matched {
			continue
		}
		tail, readErr := readAITranscriptTail(client, selected.path, cli)
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if len(tail.messages) == 0 {
			continue
		}
		cached := cachedAITranscript{
			path: selected.path, size: tail.size, consumed: tail.consumed,
			modified: tail.modified, checked: time.Now(), resolved: time.Now(),
			messages: tail.messages, state: tail.state,
		}
		aiTranscriptCache.Store(cacheKey, cached)
		return tail.messages, selected.path, tail.state, nil
	}
	if lastErr != nil {
		return nil, "", aiTurnUnknown, lastErr
	}
	return nil, "", aiTurnUnknown, errors.New("CLI resume 会话中没有可读取的对话消息")
}

// refreshAITranscript re-reads the transcript the client is bound to. An
// unchanged file is served from cache, appended turns are read as a byte range,
// and a rewritten file falls back to the tail window.
func refreshAITranscript(ctx context.Context, client *sftp.Client, cached cachedAITranscript, cli string) (cachedAITranscript, error) {
	if err := ctx.Err(); err != nil {
		return cached, err
	}
	info, err := client.Stat(cached.path)
	if err != nil {
		return cached, err
	}
	size, modified := info.Size(), info.ModTime().UnixNano()
	if size == cached.size && modified == cached.modified && len(cached.messages) > 0 {
		cached.checked = time.Now()
		return cached, nil
	}
	if cached.consumed > 0 && size > cached.consumed && size-cached.size <= aiTranscriptDeltaBytes {
		delta, readErr := readAITranscriptWindow(client, cached.path, cached.consumed, size, cli)
		if readErr == nil {
			merged := make([]aiTranscriptMessage, 0, len(cached.messages)+len(delta.messages))
			merged = append(merged, cached.messages...)
			merged = append(merged, delta.messages...)
			if len(merged) > aiTranscriptLimitLines {
				merged = merged[len(merged)-aiTranscriptLimitLines:]
			}
			cached.messages, cached.size, cached.consumed = merged, size, delta.consumed
			if delta.state != aiTurnUnknown {
				cached.state = delta.state
			}
			cached.modified, cached.checked = modified, time.Now()
			return cached, nil
		}
	}
	tail, readErr := readAITranscriptTail(client, cached.path, cli)
	if readErr != nil {
		return cached, readErr
	}
	cached.messages, cached.size, cached.consumed = tail.messages, tail.size, tail.consumed
	cached.modified, cached.checked = tail.modified, time.Now()
	cached.state = tail.state
	cached.resolved = time.Now()
	return cached, nil
}

// aiTranscriptRead is one bounded read of a resume file: the visible messages,
// the byte offset consumed, and the newest turn boundary seen in the window.
type aiTranscriptRead struct {
	messages []aiTranscriptMessage
	consumed int64
	size     int64
	modified int64
	state    aiTurnState
}

// readAITranscriptTail reads the newest part of a transcript. Resume files grow
// to hundreds of megabytes, so the head of a file is the oldest conversation
// and must never drive the live view.
func readAITranscriptTail(client *sftp.Client, name, cli string) (aiTranscriptRead, error) {
	info, err := client.Stat(name)
	if err != nil {
		return aiTranscriptRead{}, err
	}
	size := info.Size()
	start := size - aiTranscriptTailBytes
	if start < 0 {
		start = 0
	}
	read, readErr := readAITranscriptWindow(client, name, start, size, cli)
	if readErr != nil {
		return aiTranscriptRead{size: size, modified: info.ModTime().UnixNano()}, readErr
	}
	if len(read.messages) > aiTranscriptLimitLines {
		read.messages = read.messages[len(read.messages)-aiTranscriptLimitLines:]
	}
	read.size, read.modified = size, info.ModTime().UnixNano()
	return read, nil
}

// readAITranscriptWindow parses complete JSONL records in [start, end) and
// returns the offset just past the last complete record, so a later read can
// resume from an exact line boundary.
func readAITranscriptWindow(client *sftp.Client, name string, start, end int64, cli string) (aiTranscriptRead, error) {
	read := aiTranscriptRead{consumed: start}
	file, err := client.Open(name)
	if err != nil {
		return read, err
	}
	defer file.Close()
	if _, err := file.Seek(start, io.SeekStart); err != nil {
		return read, err
	}
	reader := bufio.NewReaderSize(io.LimitReader(file, end-start), 64<<10)
	read.messages = make([]aiTranscriptMessage, 0, 128)
	for {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] == '\n' {
			read.consumed += int64(len(line))
			record := line[:len(line)-1]
			var parsed map[string]any
			if json.Unmarshal(record, &parsed) == nil {
				read.messages = append(read.messages, parseAITranscriptRecord(parsed, cli)...)
				if state := aiTurnStateForRecord(parsed, cli); state != aiTurnUnknown {
					read.state = state
				}
			}
		}
		if readErr != nil {
			break
		}
	}
	return read, nil
}

func resumeSessionID(foreground []string) string {
	for _, line := range foreground {
		tokens := strings.Fields(line)
		for index, token := range tokens {
			value := strings.Trim(token, `"'`)
			if value == "--resume" || value == "-r" || value == "--session-id" {
				if index+1 < len(tokens) {
					return strings.Trim(tokens[index+1], `"'`)
				}
			}
			for _, prefix := range []string{"--resume=", "--session-id="} {
				if strings.HasPrefix(value, prefix) {
					return strings.TrimPrefix(value, prefix)
				}
			}
		}
	}
	return ""
}

func codexTranscriptMatches(file io.ReadSeeker, directory string) bool {
	scanner := bufio.NewScanner(io.LimitReader(file, 256<<10))
	scanner.Buffer(make([]byte, 4096), 256<<10)
	for scanner.Scan() {
		var record struct {
			Type    string `json:"type"`
			Payload struct {
				CWD string `json:"cwd"`
			} `json:"payload"`
		}
		if json.Unmarshal(scanner.Bytes(), &record) == nil && record.Type == "session_meta" {
			return path.Clean(record.Payload.CWD) == path.Clean(directory)
		}
	}
	return false
}

func claudeTranscriptMatches(file io.ReadSeeker, directory string) bool {
	scanner := bufio.NewScanner(io.LimitReader(file, 512<<10))
	scanner.Buffer(make([]byte, 4096), 512<<10)
	for scanner.Scan() {
		var record struct {
			CWD string `json:"cwd"`
		}
		if json.Unmarshal(scanner.Bytes(), &record) == nil && record.CWD != "" {
			return path.Clean(record.CWD) == path.Clean(directory)
		}
	}
	return false
}

func walkRemoteFiles(ctx context.Context, client *sftp.Client, root string, depth int, visit func(string, int64, int64) bool) error {
	if depth < 0 || ctx.Err() != nil {
		return ctx.Err()
	}
	entries, err := client.ReadDir(root)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		name := path.Join(root, entry.Name())
		if entry.IsDir() {
			_ = walkRemoteFiles(ctx, client, name, depth-1, visit)
		} else if !visit(name, entry.Size(), entry.ModTime().UnixNano()) {
			return nil
		}
	}
	return nil
}

func parseAITranscript(reader io.Reader, cli string, maxLines, maxBytes int) ([]aiTranscriptMessage, error) {
	scanner := bufio.NewScanner(io.LimitReader(reader, int64(maxBytes)))
	scanner.Buffer(make([]byte, 32<<10), maxBytes)
	result := make([]aiTranscriptMessage, 0, 128)
	for scanner.Scan() {
		line := scanner.Bytes()
		messages := parseAITranscriptLine(line, cli)
		result = append(result, messages...)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(result) > maxLines {
		result = result[len(result)-maxLines:]
	}
	return result, nil
}

func parseAITranscriptLine(line []byte, cli string) []aiTranscriptMessage {
	var record map[string]any
	if json.Unmarshal(line, &record) != nil {
		return nil
	}
	return parseAITranscriptRecord(record, cli)
}

func parseAITranscriptRecord(record map[string]any, cli string) []aiTranscriptMessage {
	if cli == "codex" {
		payload, _ := record["payload"].(map[string]any)
		switch record["type"] {
		case "event_msg":
			// Commentary is displayable progress, unlike reasoning/tool data.
			// Final agent_message events also appear in task_complete, so leave
			// those to the turn boundary to avoid duplicate final replies.
			if payload["type"] == "agent_message" && payload["phase"] == "commentary" {
				text := stringValue(payload["message"])
				if strings.TrimSpace(text) == "" {
					return nil
				}
				stamp := stringValue(record["timestamp"])
				return []aiTranscriptMessage{{ID: "codex:progress:" + transcriptRecordID(stamp+"\x00"+text), Role: "assistant", Content: text, Timestamp: stamp}}
			}
			if payload["type"] != "task_complete" {
				return nil
			}
			text, _ := payload["last_agent_message"].(string)
			if strings.TrimSpace(text) == "" {
				return nil
			}
			return []aiTranscriptMessage{{ID: "codex:" + stringValue(payload["turn_id"]), Role: "assistant", Content: text, Timestamp: stringValue(record["timestamp"])}}
		case "response_item":
			if payload["type"] != "message" || payload["role"] != "user" {
				return nil
			}
			text := transcriptText(payload["content"], "user")
			if !visibleUserText(text) {
				return nil
			}
			id := stringValue(payload["id"])
			if id == "" {
				id = transcriptRecordID(text)
			}
			return []aiTranscriptMessage{{ID: "codex:user:" + id, Role: "user", Content: text, Timestamp: stringValue(record["timestamp"])}}
		default:
			return nil
		}
	}
	role, _ := record["type"].(string)
	if role != "user" && role != "assistant" {
		return nil
	}
	if flag, _ := record["isSidechain"].(bool); flag {
		return nil
	}
	if flag, _ := record["isMeta"].(bool); flag {
		return nil
	}
	if flag, _ := record["isCompactSummary"].(bool); flag {
		return nil
	}
	message, _ := record["message"].(map[string]any)
	content := message["content"]
	text := transcriptText(content, role)
	if !visibleUserText(text) {
		return nil
	}
	usage, _ := message["usage"].(map[string]any)
	tokens := 0
	for _, key := range []string{"input_tokens", "output_tokens", "cache_creation_input_tokens", "cache_read_input_tokens"} {
		if value, ok := usage[key].(float64); ok {
			tokens += int(value)
		}
	}
	return []aiTranscriptMessage{{ID: "claude:" + stringValue(record["uuid"]), Role: role, Content: text, Timestamp: stringValue(record["timestamp"]), Model: stringValue(message["model"]), Tokens: tokens}}
}

// aiTurnStateForRecord reports the newest turn boundary a single resume record
// wrote. Codex logs explicit task_started/task_complete events; Claude only
// closes a turn on an assistant message whose stop_reason is end_turn, while
// tool_use keeps the same turn running.
func aiTurnStateForRecord(record map[string]any, cli string) aiTurnState {
	if cli == "codex" {
		if stringValue(record["type"]) != "event_msg" {
			return aiTurnUnknown
		}
		payload, _ := record["payload"].(map[string]any)
		switch stringValue(payload["type"]) {
		case "task_started", "user_message", "agent_message":
			return aiTurnRunning
		case "task_complete", "turn_aborted", "error":
			return aiTurnIdle
		}
		return aiTurnUnknown
	}
	if cli != "claude" {
		return aiTurnUnknown
	}
	if flag, _ := record["isSidechain"].(bool); flag {
		return aiTurnUnknown
	}
	if flag, _ := record["isMeta"].(bool); flag {
		return aiTurnUnknown
	}
	switch stringValue(record["type"]) {
	case "assistant":
		message, _ := record["message"].(map[string]any)
		switch stringValue(message["stop_reason"]) {
		case "end_turn", "stop_sequence", "max_tokens":
			return aiTurnIdle
		case "":
			return aiTurnUnknown
		default:
			return aiTurnRunning
		}
	case "user":
		return aiTurnRunning
	}
	return aiTurnUnknown
}

// injectedUserText lists the wrappers Codex and Claude Code write around
// machine generated context. They arrive as user records but are not part of
// the conversation the terminal is showing.
var injectedUserText = []string{
	"<environment_context>",
	"<user_instructions>",
	"<turn_aborted>",
	"<local-command-",
	"<command-name>",
	"<command-message>",
	"<command-args>",
	"<ide_opened_file>",
	"<ide_selection>",
	"# AGENTS.md instructions",
	"# Context from my IDE setup",
	"Caveat: The messages below",
	"This session is being continued from a previous conversation",
	"[Request interrupted",
}

func visibleUserText(value string) bool {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return false
	}
	for _, prefix := range injectedUserText {
		if strings.HasPrefix(trimmed, prefix) {
			return false
		}
	}
	return true
}

func transcriptRecordID(value string) string {
	return fmt.Sprintf("%x", fnvHash(value))
}

func fnvHash(value string) uint64 {
	hash := fnv.New64a()
	_, _ = io.WriteString(hash, value)
	return hash.Sum64()
}

func transcriptText(value any, role string) string {
	switch content := value.(type) {
	case string:
		return content
	case []any:
		parts := make([]string, 0, len(content))
		for _, raw := range content {
			item, _ := raw.(map[string]any)
			kind, _ := item["type"].(string)
			if role == "user" && kind != "text" && kind != "input_text" {
				continue
			}
			if role == "assistant" && kind != "text" && kind != "output_text" {
				continue
			}
			text, _ := item["text"].(string)
			if strings.TrimSpace(text) != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "\n\n")
	}
	return ""
}

func stringValue(value any) string { text, _ := value.(string); return text }
