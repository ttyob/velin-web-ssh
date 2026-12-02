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
}

var aiTranscriptCache sync.Map

const (
	aiTranscriptLimitLines  = 600
	aiTranscriptLimitBytes  = 2 << 20
	aiTranscriptCandidates  = 24
	aiTranscriptTailBytes   = 1 << 20
	aiTranscriptDeltaBytes  = 256 << 10
	aiTranscriptStickyAge   = 3 * time.Minute
)

type aiTranscriptMessage struct {
	ID        string `json:"id"`
	Role      string `json:"role"`
	Content   string `json:"content"`
	Timestamp string `json:"timestamp,omitempty"`
}

// readAICLITranscript reads the resume data owned by the CLI. Cursor and
// Anthropic store display-independent JSONL records under the remote account.
// Only user/assistant prose is returned; tools, reasoning and system context
// never enter the mobile transcript.
func readAICLITranscript(ctx context.Context, client *sftp.Client, cli, directory, scope, record string, foreground []string) ([]aiTranscriptMessage, string, error) {
	if cli != "codex" && cli != "claude" {
		return nil, "", errors.New("当前版本仅支持从 Codex 和 Claude Code 的 resume 会话读取消息")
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
				return refreshed.messages, refreshed.path, nil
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
		return nil, "", errors.New("没有找到当前目录对应的 CLI resume 会话记录")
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
		messages, consumed, size, modified, readErr := readAITranscriptTail(client, selected.path, cli)
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if len(messages) == 0 {
			continue
		}
		cached := cachedAITranscript{
			path: selected.path, size: size, consumed: consumed,
			modified: modified, checked: time.Now(), resolved: time.Now(),
			messages: messages,
		}
		aiTranscriptCache.Store(cacheKey, cached)
		return messages, selected.path, nil
	}
	if lastErr != nil {
		return nil, "", lastErr
	}
	return nil, "", errors.New("CLI resume 会话中没有可读取的对话消息")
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
		delta, consumed, readErr := readAITranscriptWindow(client, cached.path, cached.consumed, size, cli)
		if readErr == nil {
			merged := make([]aiTranscriptMessage, 0, len(cached.messages)+len(delta))
			merged = append(merged, cached.messages...)
			merged = append(merged, delta...)
			if len(merged) > aiTranscriptLimitLines {
				merged = merged[len(merged)-aiTranscriptLimitLines:]
			}
			cached.messages, cached.size, cached.consumed = merged, size, consumed
			cached.modified, cached.checked = modified, time.Now()
			return cached, nil
		}
	}
	messages, consumed, parsedSize, parsedModified, readErr := readAITranscriptTail(client, cached.path, cli)
	if readErr != nil {
		return cached, readErr
	}
	cached.messages, cached.size, cached.consumed = messages, parsedSize, consumed
	cached.modified, cached.checked = parsedModified, time.Now()
	cached.resolved = time.Now()
	return cached, nil
}

// readAITranscriptTail reads the newest part of a transcript. Resume files grow
// to hundreds of megabytes, so the head of a file is the oldest conversation
// and must never drive the live view.
func readAITranscriptTail(client *sftp.Client, name, cli string) ([]aiTranscriptMessage, int64, int64, int64, error) {
	info, err := client.Stat(name)
	if err != nil {
		return nil, 0, 0, 0, err
	}
	size := info.Size()
	start := size - aiTranscriptTailBytes
	if start < 0 {
		start = 0
	}
	messages, consumed, readErr := readAITranscriptWindow(client, name, start, size, cli)
	if readErr != nil {
		return nil, 0, size, info.ModTime().UnixNano(), readErr
	}
	if len(messages) > aiTranscriptLimitLines {
		messages = messages[len(messages)-aiTranscriptLimitLines:]
	}
	return messages, consumed, size, info.ModTime().UnixNano(), nil
}

// readAITranscriptWindow parses complete JSONL records in [start, end) and
// returns the offset just past the last complete record, so a later read can
// resume from an exact line boundary.
func readAITranscriptWindow(client *sftp.Client, name string, start, end int64, cli string) ([]aiTranscriptMessage, int64, error) {
	file, err := client.Open(name)
	if err != nil {
		return nil, start, err
	}
	defer file.Close()
	if _, err := file.Seek(start, io.SeekStart); err != nil {
		return nil, start, err
	}
	reader := bufio.NewReaderSize(io.LimitReader(file, end-start), 64<<10)
	messages := make([]aiTranscriptMessage, 0, 128)
	consumed := start
	for {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] == '\n' {
			consumed += int64(len(line))
			messages = append(messages, parseAITranscriptLine(line[:len(line)-1], cli)...)
		}
		if readErr != nil {
			break
		}
	}
	return messages, consumed, nil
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
	if cli == "codex" {
		payload, _ := record["payload"].(map[string]any)
		switch record["type"] {
		case "event_msg":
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
	return []aiTranscriptMessage{{ID: "claude:" + stringValue(record["uuid"]), Role: role, Content: text, Timestamp: stringValue(record["timestamp"])}}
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
