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
	modified int64
	checked  time.Time
	messages []aiTranscriptMessage
}

var aiTranscriptCache sync.Map

const (
	aiTranscriptLimitLines = 600
	aiTranscriptLimitBytes = 2 << 20
	aiTranscriptCandidates = 24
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
func readAICLITranscript(ctx context.Context, client *sftp.Client, cli, directory, scope string, foreground []string) ([]aiTranscriptMessage, string, error) {
	if cli != "codex" && cli != "claude" {
		return nil, "", errors.New("当前版本仅支持从 Codex 和 Claude Code 的 resume 会话读取消息")
	}
	home, err := client.Getwd()
	if err != nil || home == "" {
		home = "/root"
	}
	resumeID := resumeSessionID(foreground)
	cacheKey := scope + "\x00" + cli + "\x00" + directory
	if cachedValue, ok := aiTranscriptCache.Load(cacheKey); ok {
		cached := cachedValue.(cachedAITranscript)
		if time.Since(cached.checked) < 10*time.Second {
			if info, statErr := client.Stat(cached.path); statErr == nil && info.Size() == cached.size && info.ModTime().UnixNano() == cached.modified {
				return cached.messages, cached.path, nil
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
			if size <= 0 || size > 32<<20 || !strings.HasSuffix(name, ".jsonl") {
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
	for index := 0; index < len(candidates); index++ {
		selected := candidates[index]
		if resumeID != "" {
			exact := strings.TrimSuffix(path.Base(selected.path), ".jsonl") == resumeID
			if !exact && index < len(candidates)-1 {
				continue
			}
			if !exact {
				break
			}
		}
		file, openErr := client.Open(selected.path)
		if openErr != nil {
			continue
		}
		if cli == "codex" && !codexTranscriptMatches(file, directory) {
			_ = file.Close()
			continue
		}
		if cli == "claude" && !claudeTranscriptMatches(file, directory) {
			_ = file.Close()
			continue
		}
		if _, seekErr := file.Seek(0, io.SeekStart); seekErr != nil {
			_ = file.Close()
			continue
		}
		messages, parseErr := parseAITranscript(file, cli, aiTranscriptLimitLines, aiTranscriptLimitBytes)
		_ = file.Close()
		if parseErr == nil && len(messages) > 0 {
			cached := cachedAITranscript{path: selected.path, checked: time.Now(), messages: messages}
			if info, statErr := client.Stat(selected.path); statErr == nil {
				cached.size, cached.modified = info.Size(), info.ModTime().UnixNano()
			}
			aiTranscriptCache.Store(cacheKey, cached)
			return messages, selected.path, nil
		}
	}
	return nil, "", errors.New("CLI resume 会话中没有可读取的对话消息")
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
	message, _ := record["message"].(map[string]any)
	content := message["content"]
	text := transcriptText(content, role)
	if !visibleUserText(text) {
		return nil
	}
	return []aiTranscriptMessage{{ID: "claude:" + stringValue(record["uuid"]), Role: role, Content: text, Timestamp: stringValue(record["timestamp"])}}
}

func visibleUserText(value string) bool {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || strings.HasPrefix(trimmed, "<environment_context>") || strings.HasPrefix(trimmed, "<turn_aborted>") || strings.HasPrefix(trimmed, "<local-command-") {
		return false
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
