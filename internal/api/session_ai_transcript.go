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
	"strconv"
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
	aiTranscriptTailBytes  = 1 << 20
	aiTranscriptDeltaBytes = 256 << 10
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
func readAICLITranscript(ctx context.Context, client *sftp.Client, cli, directory, scope, record string, foreground []string, liveRecord ...string) ([]aiTranscriptMessage, string, aiTurnState, error) {
	if cli != "codex" && cli != "claude" {
		return nil, "", aiTurnUnknown, errors.New("当前版本仅支持从 Codex 和 Claude Code 的 resume 会话读取消息")
	}
	home, err := client.Getwd()
	if err != nil || home == "" {
		home = "/root"
	}
	resumeID := resumeSessionID(foreground, cli)
	record = strings.TrimSpace(record)
	if record != "" {
		record = path.Base(record)
	}
	if record != "" && !strings.HasSuffix(record, ".jsonl") {
		record += ".jsonl"
	}
	processRecord := ""
	if len(liveRecord) > 0 {
		processRecord = liveRecord[0]
	}
	// The client record is a cursor hint, never proof of foreground ownership.
	identity := ""
	if processRecord != "" {
		identity = processRecord
	}
	if resumeID != "" {
		identity = resumeID
	}
	if identity == "" {
		return nil, "", aiTurnUnknown, errors.New("无法确认当前终端的 CLI 记录身份，不会自动读取同目录其他会话；Codex 可用 codex resume <具体会话ID> 后重试")
	}
	cacheKey := scope + "\x00" + cli + "\x00" + directory + "\x00" + identity
	if cachedValue, ok := aiTranscriptCache.Load(cacheKey); ok {
		cached := cachedValue.(cachedAITranscript)
		sticky := resumeID != "" || (processRecord != "" && cached.path == processRecord) || (processRecord == "" && record != "" && path.Base(cached.path) == record)
		if cached.path != "" && sticky {
			matches, matchErr := aiTranscriptFileMatches(client, cached.path, cli, directory, resumeID)
			if matches && matchErr == nil {
				if refreshed, readErr := refreshAITranscript(ctx, client, cached, cli); readErr == nil {
					aiTranscriptCache.Store(cacheKey, refreshed)
					return refreshed.messages, refreshed.path, refreshed.state, nil
				}
			}
		}
	}
	type candidate struct {
		path     string
		modified int64
	}
	candidates := []candidate{}
	if resumeID == "" && processRecord != "" {
		candidates = append(candidates, candidate{path: processRecord})
	}
	add := func(root string, depth int) {
		_ = walkRemoteFiles(ctx, client, root, depth, func(name string, size, modified int64) bool {
			if ctx.Err() != nil {
				return false
			}
			if size <= 0 || size > 512<<20 || !strings.HasSuffix(name, ".jsonl") {
				return true
			}
			if resumeID != "" && !transcriptFilenameMatchesID(name, resumeID) {
				return true
			}
			if resumeID == "" && record != "" && path.Base(name) != record {
				return true
			}
			candidates = append(candidates, candidate{name, modified})
			return true
		})
	}
	// An open descriptor supplies an exact path. Otherwise search for the
	// explicit identity before applying any recency ordering; never truncate it.
	if len(candidates) == 0 {
		if cli == "codex" {
			add(path.Join(home, ".codex/sessions"), 3)
		} else {
			add(path.Join(home, ".claude/projects"), 2)
		}
	}
	if len(candidates) == 0 {
		return nil, "", aiTurnUnknown, errors.New("没有找到当前目录对应的 CLI resume 会话记录")
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].modified > candidates[j].modified })
	var lastErr error
	for _, selected := range candidates {
		matched, matchErr := aiTranscriptFileMatches(client, selected.path, cli, directory, resumeID)
		if matchErr != nil {
			lastErr = matchErr
			continue
		}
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

func aiTranscriptFileMatches(client *sftp.Client, name, cli, directory, resumeID string) (bool, error) {
	file, err := client.Open(name)
	if err != nil {
		return false, err
	}
	defer file.Close()
	matched := false
	if cli == "codex" {
		matched = codexTranscriptMatches(file, directory)
	} else {
		matched = claudeTranscriptMatches(file, directory)
	}
	if !matched || resumeID == "" {
		return matched, nil
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return false, err
	}
	return transcriptMetadataMatchesID(file, cli, resumeID), nil
}

func transcriptFilenameMatchesID(name, id string) bool {
	stem := strings.TrimSuffix(path.Base(name), ".jsonl")
	return stem == id || strings.HasSuffix(stem, "-"+id)
}

func transcriptMetadataMatchesID(file io.Reader, cli, id string) bool {
	scanner := bufio.NewScanner(io.LimitReader(file, 512<<10))
	scanner.Buffer(make([]byte, 4096), 512<<10)
	for scanner.Scan() {
		var record map[string]any
		if json.Unmarshal(scanner.Bytes(), &record) != nil {
			continue
		}
		if cli == "codex" && record["type"] == "session_meta" {
			payload, _ := record["payload"].(map[string]any)
			return stringValue(payload["id"]) == id
		}
		if cli == "claude" && stringValue(record["sessionId"]) != "" {
			return stringValue(record["sessionId"]) == id
		}
	}
	return false
}

// resolveAIProcessTranscript binds a record to a foreground CLI, never to cwd
// alone. Normal shells carry an exact session marker; tmux supplies pane_pid.
// cwd is only a consistency check. If the CLI closes its JSONL fd between
// writes, or several records are open, callers must report unknown identity.
func resolveAIProcessTranscript(ctx context.Context, client *sftp.Client, procRoot, home, sessionID, panePID, cli, directory string) (string, error) {
	read := func(name string, limit int64) (string, error) {
		file, err := client.Open(name)
		if err != nil {
			return "", err
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, limit+1))
		if int64(len(data)) > limit {
			return "", errors.New("process data exceeds limit")
		}
		return string(data), err
	}
	statFields := func(raw string) []string {
		index := strings.LastIndex(raw, ") ")
		if index < 0 {
			return nil
		}
		return strings.Fields(raw[index+2:])
	}
	var pane []string
	if panePID != "" {
		if _, err := strconv.ParseUint(panePID, 10, 32); err != nil {
			return "", errors.New("invalid pane process")
		}
		raw, err := read(path.Join(procRoot, panePID, "stat"), 4096)
		if err != nil {
			return "", err
		}
		pane = statFields(raw)
		if len(pane) < 20 {
			return "", errors.New("invalid pane process state")
		}
	}
	entries, err := client.ReadDir(procRoot)
	if err != nil {
		return "", err
	}
	records := map[string]bool{}
	for _, entry := range entries {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if _, err := strconv.ParseUint(entry.Name(), 10, 32); err != nil {
			continue
		}
		root := path.Join(procRoot, entry.Name())
		raw, err := read(path.Join(root, "stat"), 4096)
		fields := statFields(raw)
		if err != nil || len(fields) < 20 || fields[4] == "0" || fields[5] == "-1" || fields[2] != fields[5] {
			continue
		}
		if pane != nil && (fields[4] != pane[4] || fields[2] != pane[5]) {
			continue
		}
		command, err := read(path.Join(root, "cmdline"), 64<<10)
		processCLI, _ := transcriptCLIArgs(command)
		if err != nil || processCLI != cli {
			continue
		}
		if pane == nil {
			environment, err := read(path.Join(root, "environ"), 128<<10)
			if err != nil {
				continue
			}
			marked := false
			for _, value := range strings.Split(environment, "\x00") {
				if value == "VELIN_SESSION_ID="+sessionID {
					marked = true
				}
			}
			if !marked {
				continue
			}
		}
		cwd, err := client.ReadLink(path.Join(root, "cwd"))
		if err != nil || path.Clean(cwd) != path.Clean(directory) {
			continue
		}
		fds, err := client.ReadDir(path.Join(root, "fd"))
		if err != nil {
			continue
		}
		found := []string{}
		storage := path.Join(home, ".codex/sessions")
		if cli == "claude" {
			storage = path.Join(home, ".claude/projects")
		}
		for _, fd := range fds {
			target, err := client.ReadLink(path.Join(root, "fd", fd.Name()))
			if err == nil && strings.HasPrefix(target, storage+"/") && strings.HasSuffix(target, ".jsonl") && path.Clean(target) == target {
				info, infoErr := read(path.Join(root, "fdinfo", fd.Name()), 4096)
				if infoErr != nil || !transcriptFDWritable(info) {
					continue
				}
				// Check the descriptor still names the inspected file after fdinfo.
				if current, linkErr := client.ReadLink(path.Join(root, "fd", fd.Name())); linkErr == nil && current == target {
					found = append(found, target)
				}
			}
		}
		// A PID may have exited or exec'd while its descriptors were inspected.
		after, err := read(path.Join(root, "stat"), 4096)
		afterFields := statFields(after)
		if err != nil || len(afterFields) < 20 || afterFields[19] != fields[19] || afterFields[2] != fields[2] || afterFields[4] != fields[4] || afterFields[5] != fields[5] {
			continue
		}
		for _, name := range found {
			records[name] = true
		}
	}
	if len(records) != 1 {
		message := "无法唯一定位当前终端前台 CLI 打开的可写会话记录，不会读取其他会话"
		if cli == "codex" {
			message += "；可使用 codex resume <具体会话ID> 后重试"
		}
		return "", errors.New(message)
	}
	for name := range records {
		return name, nil
	}
	return "", errors.New("CLI record identity unavailable")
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

// transcriptCLIArgs only trusts argv[0], or the immediate script of a known
// node launcher. Never discover a CLI inside shell commands or prompt text.
// /proc preserves argv boundaries; the bridge's flattened lines do not, so
// identity parsing below stops at the first prompt and rejects unknown options.
func transcriptCLIArgs(command string) (string, []string) {
	var tokens []string
	if strings.ContainsRune(command, '\x00') {
		tokens = strings.Split(strings.TrimSuffix(command, "\x00"), "\x00")
	} else {
		tokens = strings.Fields(command)
	}
	if len(tokens) == 0 {
		return "", nil
	}
	for i := range tokens {
		tokens[i] = strings.Trim(tokens[i], `"'`)
	}
	base := strings.TrimSuffix(path.Base(tokens[0]), ".exe")
	if base == "codex" || base == "claude" {
		return base, tokens[1:]
	}
	if (base == "node" || base == "nodejs") && len(tokens) >= 2 && !strings.HasPrefix(tokens[1], "-") {
		for _, cli := range []string{"codex", "claude"} {
			if hasCLIPackagePath(tokens[:2], cli, cli) {
				return cli, tokens[2:]
			}
		}
	}
	return "", nil
}

func resumeSessionID(foreground []string, expectedCLI ...string) string {
	identity, selectedCLI := "", ""
	for _, line := range foreground {
		cli, args := transcriptCLIArgs(line)
		if cli == "" {
			continue
		}
		if len(expectedCLI) > 0 && cli != expectedCLI[0] {
			return ""
		}
		id := explicitTranscriptResumeID(cli, args)
		// A dynamic selector/fork or conflicting CLI is not evidence that a
		// different process's explicit parent ID owns this foreground group.
		if id == "" || (selectedCLI != "" && (cli != selectedCLI || id != identity)) {
			return ""
		}
		identity, selectedCLI = id, cli
	}
	return identity
}

func explicitTranscriptResumeID(cli string, args []string) string {
	identity := ""
	resume := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") {
			if cli == "codex" && !resume && identity == "" {
				if arg != "resume" { // Includes fork: its positional ID is a parent.
					return ""
				}
				resume = true
				continue
			}
			if cli == "codex" && resume && identity == "" {
				identity = arg
				continue
			}
			// The bridge flattened argv: do not infer options after a prompt,
			// including a possible fork selector. Require runtime ownership.
			return ""
		}
		option, value, assigned := strings.Cut(arg, "=")
		switch option {
		case "--last", "--continue", "--fork", "--fork-session", "--resume-session-at", "--fork-session-at", "--":
			return ""
		case "-c":
			if cli != "codex" { // Claude -c continues a dynamically selected session.
				return ""
			}
		}
		explicit := option == "--resume" || (cli == "claude" && (option == "-r" || option == "--session-id"))
		if explicit {
			if !assigned {
				if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
					return ""
				}
				i++
				value = args[i]
			}
			if value == "" || strings.HasPrefix(value, "-") || (identity != "" && identity != value) {
				return ""
			}
			identity = value
			continue
		}
		switch option {
		case "--model", "-m", "--config", "-c", "--profile", "-p", "--cd", "-C", "--sandbox", "-s", "--ask-for-approval", "-a", "--add-dir", "--image", "-i", "--permission-mode", "--settings", "--effort":
			if !assigned {
				if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
					return ""
				}
				i++
			}
		case "--full-auto", "--no-alt-screen", "--search", "--all", "--dangerously-bypass-approvals-and-sandbox", "--dangerously-skip-permissions", "--allow-dangerously-skip-permissions", "--verbose":
			if assigned {
				return ""
			}
		default:
			return "" // Unknown option grammar requires a live writable FD.
		}
	}
	return identity
}

func transcriptFDWritable(info string) bool {
	for _, line := range strings.Split(info, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "flags:" {
			flags, err := strconv.ParseUint(fields[1], 8, 64)
			return err == nil && (flags&3 == 1 || flags&3 == 2)
		}
	}
	return false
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
