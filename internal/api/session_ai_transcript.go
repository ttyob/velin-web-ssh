package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type cachedAITranscript struct {
	path        string
	scope       string
	size        int64
	consumed    int64
	modified    int64
	checked     time.Time
	resolved    time.Time
	messages    []aiTranscriptMessage
	state       aiTurnState
	compacting  bool
	generation  string
	windowStart int64
	before      string
	catchingUp  bool
	pending     []byte
}

var aiTranscriptCache sync.Map
var aiTranscriptCacheLocks sync.Map

// errAITranscriptPending reports a trusted CLI in this pane that has not
// written its first resume record yet. The conversation is still usable: the
// first prompt creates the record, so the phone shows an empty transcript
// instead of an error and the user can start typing right away.
var errAITranscriptPending = errors.New("当前 CLI 还没有写入会话记录，发送第一条消息后即可同步")

const (
	aiTranscriptLimitLines = 600
	aiTranscriptLimitBytes = 2 << 20
	aiTranscriptTailBytes  = 1 << 20
	aiTranscriptDeltaBytes = 256 << 10
	// A turn can print megabytes without writing a new boundary record. The
	// live state therefore walks back past the message window to the newest
	// task_started / task_complete / turn_aborted line.
	aiTranscriptStateScanBytes     = 4 << 20
	aiTranscriptColdStateScanBytes = 8 << 20
)

type aiTranscriptMessage struct {
	ID           string `json:"id"`
	Role         string `json:"role"`
	Content      string `json:"content"`
	Timestamp    string `json:"timestamp,omitempty"`
	Model        string `json:"model,omitempty"`
	Tokens       int    `json:"tokens,omitempty"`
	SourceOffset int64  `json:"sourceOffset"`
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
	snapshot, err := readAICLITranscriptSnapshot(ctx, client, cli, directory, scope, record, foreground, liveRecord...)
	return snapshot.Messages, snapshot.Path, snapshot.State, err
}

func readAICLITranscriptSnapshot(ctx context.Context, client *sftp.Client, cli, directory, scope, record string, foreground []string, liveRecord ...string) (aiTranscriptSnapshot, error) {
	if cli != "codex" && cli != "claude" && cli != "agy" {
		return aiTranscriptSnapshot{}, errors.New("当前版本仅支持从 Codex、Claude Code 和 Antigravity 的会话记录读取消息")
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
	if record != "" && cli != "agy" && !strings.HasSuffix(record, ".jsonl") {
		record += ".jsonl"
	}
	if cli == "agy" {
		// Every Antigravity session writes transcript.jsonl, so the basename
		// cannot identify a session. The presence lock path is the identity.
		record = ""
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
		return aiTranscriptSnapshot{}, errors.New("无法确认当前终端的 CLI 记录身份，不会自动读取同目录其他会话；Codex 可用 codex resume <具体会话ID> 后重试")
	}
	cacheKey := scope + "\x00" + cli + "\x00" + directory + "\x00" + identity
	lockValue, _ := aiTranscriptCacheLocks.LoadOrStore(cacheKey, &sync.Mutex{})
	cacheLock := lockValue.(*sync.Mutex)
	cacheLock.Lock()
	defer cacheLock.Unlock()
	if err := ctx.Err(); err != nil {
		return aiTranscriptSnapshot{}, err
	}
	if cachedValue, ok := aiTranscriptCache.Load(cacheKey); ok {
		cached := cachedValue.(cachedAITranscript)
		sticky := resumeID != "" || (processRecord != "" && cached.path == processRecord) || (processRecord == "" && record != "" && path.Base(cached.path) == record)
		if cached.path != "" && sticky {
			matches, matchErr := aiTranscriptFileMatches(client, cached.path, cli, directory, resumeID)
			if matches && matchErr == nil {
				refreshed, readErr := refreshAITranscript(ctx, client, cached, cli)
				if readErr != nil {
					// A transient range read failure must not discard an already
					// confirmed history window by falling back to a fresh tail.
					return aiTranscriptSnapshot{}, readErr
				}
				aiTranscriptCache.Store(cacheKey, refreshed)
				return aiTranscriptSnapshotForCached(refreshed), nil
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
		return aiTranscriptSnapshot{}, errors.New("没有找到当前目录对应的 CLI resume 会话记录")
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].modified > candidates[j].modified })
	var lastErr error
	for _, selected := range candidates {
		// A process-owned file can be empty (or not created yet) before the
		// first prompt. Its identity is known even without transcript metadata.
		if selected.path == processRecord {
			info, statErr := client.Stat(selected.path)
			if os.IsNotExist(statErr) || (statErr == nil && info.Size() == 0) {
				return aiTranscriptSnapshot{}, errAITranscriptPending
			}
		}
		matched, matchErr := aiTranscriptFileMatches(client, selected.path, cli, directory, resumeID)
		if matchErr != nil {
			lastErr = matchErr
			continue
		}
		if !matched {
			continue
		}
		if cli == "agy" {
			// A live session exists before its first prompt creates the brain
			// transcript; that is a pending conversation, not a failure.
			if _, statErr := client.Stat(selected.path); statErr != nil {
				return aiTranscriptSnapshot{}, errAITranscriptPending
			}
		}
		tail, readErr := readAITranscriptTailContext(ctx, client, selected.path, cli, aiTranscriptColdStateScanBytes, scope)
		if readErr != nil {
			lastErr = readErr
			continue
		}
		if len(tail.messages) == 0 && tail.windowStart == 0 && tail.consumed == tail.size && cli != "agy" {
			return aiTranscriptSnapshot{}, errAITranscriptPending
		}
		cached := cachedAITranscript{
			path: selected.path, scope: scope, size: tail.size, consumed: tail.consumed,
			modified: tail.modified, checked: time.Now(), resolved: time.Now(),
			messages: tail.messages, state: tail.state, compacting: tail.compacting,
			generation: tail.generation, windowStart: tail.windowStart, before: tail.before,
			catchingUp: tail.catchingUp,
		}
		aiTranscriptCache.Store(cacheKey, cached)
		return aiTranscriptSnapshotForCached(cached), nil
	}
	if lastErr != nil {
		return aiTranscriptSnapshot{}, lastErr
	}
	return aiTranscriptSnapshot{}, errors.New("CLI resume 会话中没有可读取的对话消息")
}

func aiTranscriptFileMatches(client *sftp.Client, name, cli, directory, resumeID string) (bool, error) {
	if cli == "agy" {
		if path.Base(name) != "transcript.jsonl" || !strings.Contains(name, "/.gemini/antigravity-cli/brain/") {
			return false, nil
		}
		id := agySessionIDFromTranscript(name)
		if id == "" || (resumeID != "" && id != resumeID) {
			return false, nil
		}
		return true, nil
	}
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

// agyTranscriptPath is the JSONL Antigravity appends for one session. The
// presence lock names the session; the brain directory holds its record.
func agyTranscriptPath(home, sessionID string) string {
	return path.Join(home, ".gemini/antigravity-cli/brain", sessionID, ".system_generated/logs/transcript.jsonl")
}

func agySessionIDFromTranscript(name string) string {
	const marker = "/.system_generated/logs/transcript.jsonl"
	if !strings.HasSuffix(name, marker) {
		return ""
	}
	return path.Base(strings.TrimSuffix(name, marker))
}

// agyUserText unwraps the request envelope Antigravity writes around a prompt.
func agyUserText(content string) string {
	const open, closeTag = "<USER_REQUEST>", "</USER_REQUEST>"
	if start := strings.Index(content, open); start >= 0 {
		rest := content[start+len(open):]
		if end := strings.Index(rest, closeTag); end >= 0 {
			rest = rest[:end]
		}
		content = rest
	}
	return strings.TrimSpace(content)
}

// transcriptFDTarget narrows the descriptor suffix per CLI: resume records for
// Codex/Claude, the presence lock for Antigravity.
func transcriptFDTarget(target, cli string) bool {
	if cli == "agy" {
		return strings.HasSuffix(target, ".lock")
	}
	return strings.HasSuffix(target, ".jsonl")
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

// foregroundCLIDirectory returns the working directory owned by the CLI
// process that currently drives a tmux pane. The pane path can lag behind a
// restarted shell, so the process cwd is what the resume record was written
// for.
func foregroundCLIDirectory(ctx context.Context, client *sftp.Client, procRoot, panePID, cli string) (string, error) {
	if panePID == "" {
		return "", errors.New("missing foreground pane")
	}
	if _, err := strconv.ParseUint(panePID, 10, 32); err != nil {
		return "", errors.New("invalid pane process")
	}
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
	raw, err := read(path.Join(procRoot, panePID, "stat"), 4096)
	if err != nil {
		return "", err
	}
	pane := statFields(raw)
	if len(pane) < 20 {
		return "", errors.New("invalid pane process state")
	}
	entries, err := client.ReadDir(procRoot)
	if err != nil {
		return "", err
	}
	directories := map[string]bool{}
	for _, entry := range entries {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		if _, err := strconv.ParseUint(entry.Name(), 10, 32); err != nil {
			continue
		}
		root := path.Join(procRoot, entry.Name())
		stat, err := read(path.Join(root, "stat"), 4096)
		fields := statFields(stat)
		if err != nil || len(fields) < 20 || fields[4] != pane[4] || fields[2] != pane[5] {
			continue
		}
		command, err := read(path.Join(root, "cmdline"), 64<<10)
		processCLI, _ := transcriptCLIArgs(command)
		if err != nil || processCLI != cli {
			continue
		}
		cwd, err := client.ReadLink(path.Join(root, "cwd"))
		if err != nil || !path.IsAbs(cwd) {
			continue
		}
		directories[path.Clean(cwd)] = true
	}
	if len(directories) != 1 {
		return "", errors.New("foreground CLI directory unavailable")
	}
	for directory := range directories {
		return directory, nil
	}
	return "", errors.New("foreground CLI directory unavailable")
}

// newestDirectoryTranscript picks the resume record a foreground CLI is
// writing when its descriptors cannot be inspected. Callers may only use it
// after proving this pane runs exactly one such CLI in that directory.
func newestDirectoryTranscript(ctx context.Context, client *sftp.Client, home, cli, directory string, started time.Time) (string, error) {
	if cli != "codex" && cli != "claude" {
		return "", errors.New("CLI 会话目录回退仅适用于 Codex 与 Claude Code")
	}
	root, depth := path.Join(home, ".codex/sessions"), 3
	if cli == "claude" {
		root, depth = path.Join(home, ".claude/projects"), 2
	}
	type candidate struct {
		path     string
		modified int64
	}
	found := []candidate{}
	_ = walkRemoteFiles(ctx, client, root, depth, func(name string, size, modified int64) bool {
		if ctx.Err() != nil {
			return false
		}
		if size <= 0 || !strings.HasSuffix(name, ".jsonl") {
			return true
		}
		found = append(found, candidate{name, modified})
		return true
	})
	if len(found) == 0 {
		return "", errAITranscriptPending
	}
	sort.Slice(found, func(i, j int) bool { return found[i].modified > found[j].modified })
	// Cap the number of SFTP file inspections so large historical session
	// archives cannot blow the 8s WS foreground probe deadline.
	const maxInspect = 40
	if len(found) > maxInspect {
		found = found[:maxInspect]
	}
	matched := []candidate{}
	unreadable := false
	for _, item := range found {
		if ctx.Err() != nil {
			break
		}
		ok, err := aiTranscriptFileMatches(client, item.path, cli, directory, "")
		if err != nil {
			unreadable = true
		}
		if err == nil && ok {
			matched = append(matched, item)
			// Once we already have the newest live record updated after process
			// start, no older archive can beat it.
			if cli != "codex" && !started.IsZero() && !time.Unix(0, item.modified).Before(started.Add(-2*time.Minute)) {
				break
			}
		}
	}
	if len(matched) == 0 {
		// A freshly started CLI has no record for this directory yet; the
		// first prompt creates it. A record that could not be parsed keeps the
		// ambiguity error so a half-read identity is never read out.
		if !unreadable {
			return "", errAITranscriptPending
		}
		return "", errors.New("CLI 会话记录与当前目录不匹配")
	}
	if len(matched) == 1 {
		return matched[0].path, nil
	}
	if cli == "codex" {
		return "", errAIRecordChoiceRequired
	}
	// Several sessions share one directory. A record updated after this CLI
	// process started belongs to it; pick the newest one even if the session
	// later went idle for >15m or rotated within the same process.
	if !started.IsZero() {
		for _, item := range matched {
			if !time.Unix(0, item.modified).Before(started.Add(-2 * time.Minute)) {
				return item.path, nil
			}
		}
	}
	// Without a start time, only a record still being appended right now is
	// attributable to the running CLI.
	if time.Since(time.Unix(0, matched[0].modified)) < 15*time.Minute {
		return matched[0].path, nil
	}
	return "", errors.New("当前目录有多个 CLI 会话记录，请先 resume 到具体会话")
}

// resolveAIProcessTranscript binds a record to a foreground CLI, never to cwd
// alone. Normal shells carry an exact session marker; tmux supplies pane_pid.
// cwd is only a consistency check. If the CLI closes its JSONL fd between
// writes, or several records are open, callers must report unknown identity.
func resolveAIProcessTranscript(ctx context.Context, client *sftp.Client, procRoot, home, sessionID, panePID, cli, directory string, sshClients ...*ssh.Client) (string, error) {
	return resolveAIProcessTranscriptChoosing(ctx, client, procRoot, home, sessionID, panePID, cli, directory, nil, sshClients...)
}

func resolveAIProcessTranscriptChoosing(ctx context.Context, client *sftp.Client, procRoot, home, sessionID, panePID, cli, directory string, choose func(string) (string, error), sshClients ...*ssh.Client) (string, error) {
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
	// One CLI can be a process tree (node shim plus the native binary). They
	// share the pane's foreground process group, which is the job the terminal
	// is showing, so count groups rather than individual processes.
	foregroundGroups := map[string]bool{}
	foreground := 0
	foregroundPIDs := []string{}
	processIDs := []string{}
	// /proc/<pid> carries the process start time in its inode timestamps.
	// The newest start in the foreground group is when the CLI was launched.
	var started time.Time
	// A CLI that holds a resume file open read-only is not the writer; the
	// fallback below must stay off so that ambiguity is still reported.
	described := 0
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
		if !foregroundGroups[fields[2]] {
			foregroundGroups[fields[2]] = true
			foreground++
		}
		foregroundPIDs = append(foregroundPIDs, entry.Name())
		processIDs = append(processIDs, entry.Name()+":"+fields[19])
		if info, statErr := client.Stat(root); statErr == nil && info.ModTime().After(started) {
			started = info.ModTime()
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
		if cli == "agy" {
			// Antigravity keeps an exclusive presence lock per live session.
			// The lock path is the exact session identity, unlike its shared
			// transcript file name.
			storage = path.Join(home, ".gemini/antigravity-cli/presence")
		}
		for _, fd := range fds {
			target, err := client.ReadLink(path.Join(root, "fd", fd.Name()))
			if err == nil && strings.HasPrefix(target, storage+"/") && path.Clean(target) == target && transcriptFDTarget(target, cli) {
				described++
				info, infoErr := read(path.Join(root, "fdinfo", fd.Name()), 4096)
				if infoErr != nil || !transcriptFDWritable(info) {
					continue
				}
				// Check the descriptor still names the inspected file after fdinfo.
				if current, linkErr := client.ReadLink(path.Join(root, "fd", fd.Name())); linkErr == nil && current == target {
					if cli == "agy" {
						found = append(found, agyTranscriptPath(home, strings.TrimSuffix(path.Base(target), ".lock")))
					} else {
						found = append(found, target)
					}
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
	var chosenPath string
	var chosenErr error = errAIRecordChoiceAbsent
	if cli == "codex" && choose != nil && foreground == 1 {
		sort.Strings(processIDs)
		boot, _ := read(path.Join(procRoot, "sys/kernel/random/boot_id"), 128)
		chosenPath, chosenErr = choose(strings.TrimSpace(boot) + "|" + strings.Join(processIDs, ","))
	}
	// Codex 0.174 appends resume records with short-lived descriptors, so a
	// running turn can own no open .jsonl at all. One CLI in this pane does
	// not rule out another CLI in a different pane using the same directory.
	// Codex therefore needs exact PID evidence or a per-process user choice.
	if len(records) == 0 && foreground == 1 && described == 0 {
		if cli == "agy" {
			// A fresh Antigravity TUI holds no presence lock until its first
			// prompt creates the session. That is an empty conversation, not an
			// unknown identity.
			return "", errAITranscriptPending
		}
		if cli == "codex" && len(sshClients) > 0 && sshClients[0] != nil {
			if dbPath, dbErr := resolveCodexTranscriptFromSQLite(ctx, sshClients[0], home, directory, foregroundPIDs, started); dbErr == nil {
				return dbPath, nil
			} else if errors.Is(dbErr, errAITranscriptPending) {
				return "", errAITranscriptPending
			}
		}
		if cli == "codex" && choose != nil && !errors.Is(chosenErr, errAIRecordChoiceAbsent) {
			return chosenPath, chosenErr
		}
		name, pickErr := newestDirectoryTranscript(ctx, client, home, cli, directory, started)
		if pickErr == nil {
			return name, nil
		}
		// No record in this directory is a pending first prompt, not ambiguity.
		if errors.Is(pickErr, errAITranscriptPending) || errors.Is(pickErr, errAIRecordChoiceRequired) {
			return "", pickErr
		}
	}
	if len(records) != 1 {
		message := "无法唯一定位当前终端前台 CLI 打开的可写会话记录，不会读取其他会话"
		if cli == "codex" {
			message += "；可使用 codex resume <具体会话ID> 后重试"
		}
		if cli == "agy" {
			message = "无法确认当前终端里 Antigravity 的会话身份，不会读取其他会话"
		}
		return "", errors.New(message)
	}
	for name := range records {
		return name, nil
	}
	return "", errors.New("CLI record identity unavailable")
}

// refreshAITranscript continues from consumed even for a large append. Only a
// verified generation change may replace known history with a cold window.
func refreshAITranscript(ctx context.Context, client *sftp.Client, cached cachedAITranscript, cli string) (cachedAITranscript, error) {
	return refreshAITranscriptBounded(ctx, client, cached, cli)
}

// aiTranscriptRead is one bounded read of a resume file: the visible messages,
// the byte offset consumed, and the newest turn boundary seen in the window.
type aiTranscriptRead struct {
	messages    []aiTranscriptMessage
	consumed    int64
	size        int64
	modified    int64
	state       aiTurnState
	compacting  bool
	generation  string
	windowStart int64
	before      string
	catchingUp  bool
}

// readAITranscriptTail reads the newest part of a transcript. Resume files grow
// to hundreds of megabytes, so the head of a file is the oldest conversation
// and must never drive the live view.
func readAITranscriptTail(client *sftp.Client, name, cli string, stateScan int64) (aiTranscriptRead, error) {
	return readAITranscriptTailContext(context.Background(), client, name, cli, stateScan)
}

// newestAITurnState walks backwards from the end of the file to the newest
// turn boundary a CLI wrote, spending at most limit bytes. It is what makes the
// reported state live: a running turn stays "running" even after it printed
// more than the message window, and a finished turn returns "idle" as soon as
// its completion record lands.
func newestAITurnState(client *sftp.Client, name, cli string, size, limit int64) aiTurnState {
	if size <= 0 {
		return aiTurnUnknown
	}
	file, err := client.Open(name)
	if err != nil {
		return aiTurnUnknown
	}
	defer file.Close()
	const chunk = 256 << 10
	end, scanned := size, int64(0)
	sawDoneCheckpoint := false
	for end > 0 && scanned < limit {
		start := end - chunk
		if start < 0 {
			start = 0
		}
		if scanned+end-start > limit {
			start = end - (limit - scanned)
		}
		scanned += end - start
		data := make([]byte, end-start)
		if _, err := file.ReadAt(data, start); err != nil && err != io.EOF {
			return aiTurnUnknown
		}
		lines := bytes.Split(data, []byte("\n"))
		if start > 0 {
			// The first slice continues a record that began before start.
			lines = lines[1:]
		}
		for index := len(lines) - 1; index >= 0; index-- {
			if len(lines[index]) == 0 {
				continue
			}
			var parsed map[string]any
			if json.Unmarshal(lines[index], &parsed) != nil {
				continue
			}
			if cli == "agy" {
				if stringValue(parsed["type"]) == "CHECKPOINT" {
					if stringValue(parsed["status"]) == "RUNNING" {
						return aiTurnRunning
					}
					sawDoneCheckpoint = true
					continue
				}
				if sawDoneCheckpoint && agyIsCompactCommand(parsed) {
					return aiTurnIdle
				}
			}
			if state := aiTurnStateForRecord(parsed, cli); state != aiTurnUnknown {
				return state
			}
		}
		end = start
	}
	return aiTurnUnknown
}

// readAITranscriptWindow parses complete JSONL records in [start, end) and
// returns the offset just past the last complete record, so a later read can
// resume from an exact line boundary.
func readAITranscriptWindow(client *sftp.Client, name string, start, end int64, cli string, initialCompacting ...bool) (aiTranscriptRead, error) {
	compacting := len(initialCompacting) > 0 && initialCompacting[0]
	read := aiTranscriptRead{consumed: start, compacting: compacting}
	file, err := client.Open(name)
	if err != nil {
		return read, err
	}
	defer file.Close()
	// Tail windows can begin inside a JSONL record. Only a real line start
	// supplies a stable source offset; discard the leading fragment.
	skipFragment := false
	if start > 0 {
		var previous [1]byte
		if _, err := file.ReadAt(previous[:], start-1); err != nil {
			return read, err
		}
		skipFragment = previous[0] != '\n'
	}
	if _, err := file.Seek(start, io.SeekStart); err != nil {
		return read, err
	}
	reader := bufio.NewReaderSize(io.LimitReader(file, end-start), 64<<10)
	read.messages = make([]aiTranscriptMessage, 0, 128)
	for {
		line, readErr := reader.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] == '\n' {
			offset := read.consumed
			read.consumed += int64(len(line))
			if skipFragment {
				skipFragment = false
				continue
			}
			record := line[:len(line)-1]
			var parsed map[string]any
			if json.Unmarshal(record, &parsed) == nil {
				read.messages = append(read.messages, parseAITranscriptRecord(parsed, cli, offset)...)
				var state aiTurnState
				state, compacting = aiTurnStep(parsed, cli, compacting)
				if state != aiTurnUnknown {
					read.state = state
				}
			}
		}
		if readErr != nil {
			break
		}
	}
	read.compacting = compacting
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
	if base == "agy" || base == "antigravity" {
		return "agy", tokens[1:]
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
	var offset, recordOffset int64
	scanner.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		advance, token, err := bufio.ScanLines(data, atEOF)
		recordOffset = offset
		offset += int64(advance) // Include CRLF and blank lines in source offsets.
		return advance, token, err
	})
	result := make([]aiTranscriptMessage, 0, 128)
	for scanner.Scan() {
		var record map[string]any
		if json.Unmarshal(scanner.Bytes(), &record) != nil {
			continue
		}
		if cli == "claude" && aiTranscriptClaudeProgress(record) && stringValue(record["uuid"]) != "" {
			result = removeAITranscriptMessage(result, "claude:"+stringValue(record["uuid"]))
		}
		result = append(result, parseAITranscriptRecord(record, cli, recordOffset)...)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	result = mergeAITranscriptMessages(nil, result)
	if len(result) > maxLines {
		result = result[len(result)-maxLines:]
	}
	return result, nil
}

func parseAITranscriptLine(line []byte, cli string, offset ...int64) []aiTranscriptMessage {
	var record map[string]any
	if json.Unmarshal(line, &record) != nil {
		return nil
	}
	return parseAITranscriptRecord(record, cli, offset...)
}

func parseAITranscriptRecord(record map[string]any, cli string, offset ...int64) (messages []aiTranscriptMessage) {
	defer func() {
		visible := messages[:0]
		for _, message := range messages {
			if len(offset) > 0 {
				message.SourceOffset = offset[0]
			}
			if message.Role == "assistant" {
				_, message.Content = splitThinkingTags(message.Content)
				if strings.TrimSpace(message.Content) == "" {
					continue
				}
			}
			visible = append(visible, message)
		}
		messages = visible
	}()
	if cli == "agy" {
		stamp := stringValue(record["created_at"])
		index := 0
		if value, ok := record["step_index"].(float64); ok {
			index = int(value)
		}
		switch stringValue(record["type"]) {
		case "USER_INPUT":
			text := agyUserText(stringValue(record["content"]))
			if !visibleUserText(text) {
				return nil
			}
			return []aiTranscriptMessage{{ID: "agy:user:" + strconv.Itoa(index), Role: "user", Content: text, Timestamp: stamp}}
		case "PLANNER_RESPONSE":
			text := strings.TrimSpace(stringValue(record["content"]))
			if text == "" {
				return nil
			}
			tokens := 0
			for _, key := range []string{"input_tokens", "output_tokens", "cache_read_tokens"} {
				if value, ok := record[key].(float64); ok {
					tokens += int(value)
				}
			}
			return []aiTranscriptMessage{{ID: "agy:" + strconv.Itoa(index), Role: "assistant", Content: text, Timestamp: stamp, Model: stringValue(record["model"]), Tokens: tokens}}
		}
		return nil
	}
	if aiTranscriptContextRecord(record) {
		return nil
	}
	if cli == "codex" {
		payload, _ := record["payload"].(map[string]any)
		if aiTranscriptContextRecord(payload) {
			return nil
		}
		switch record["type"] {
		case "event_msg":
			// Progress belongs to the activity stream. Only effective prose
			// counts toward the bounded conversation/history window.
			if payload["type"] != "task_complete" {
				return nil
			}
			text, _ := payload["last_agent_message"].(string)
			if strings.TrimSpace(text) == "" {
				return nil
			}
			return []aiTranscriptMessage{{ID: "codex:" + codexTranscriptMessageID(record, payload, text, offset...), Role: "assistant", Content: text, Timestamp: stringValue(record["timestamp"])}}
		case "response_item":
			if payload["type"] != "message" || payload["role"] != "user" {
				return nil
			}
			text := transcriptText(payload["content"], "user")
			if !visibleUserText(text) {
				return nil
			}
			id := codexTranscriptMessageID(record, payload, text, offset...)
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
	if role == "assistant" && aiTranscriptClaudeProgress(record) {
		return nil
	}
	content := message["content"]
	text := transcriptText(content, role)
	if strings.TrimSpace(text) == "" || (role == "user" && !visibleUserText(text)) {
		return nil
	}
	usage, _ := message["usage"].(map[string]any)
	tokens := 0
	for _, key := range []string{"input_tokens", "output_tokens", "cache_creation_input_tokens", "cache_read_input_tokens"} {
		if value, ok := usage[key].(float64); ok {
			tokens += int(value)
		}
	}
	id := stringValue(record["uuid"])
	if id == "" {
		id = codexTranscriptMessageID(record, nil, text, offset...)
	}
	return []aiTranscriptMessage{{ID: "claude:" + id, Role: role, Content: text, Timestamp: stringValue(record["timestamp"]), Model: stringValue(message["model"]), Tokens: tokens}}
}

func agyIsCompactCommand(record map[string]any) bool {
	if stringValue(record["type"]) != "USER_INPUT" {
		return false
	}
	text := strings.TrimSpace(agyUserText(stringValue(record["content"])))
	return text == "/compact" || strings.HasPrefix(text, "/compact ")
}

// aiTurnStep advances the turn boundary across consecutive records. Antigravity
// closes a manual /compact with a CHECKPOINT record (no PLANNER_RESPONSE),
// while an automatic mid-turn CHECKPOINT leaves the open turn running.
func aiTurnStep(record map[string]any, cli string, compacting bool) (aiTurnState, bool) {
	if cli != "agy" {
		return aiTurnStateForRecord(record, cli), false
	}
	switch stringValue(record["type"]) {
	case "USER_INPUT":
		return aiTurnRunning, agyIsCompactCommand(record)
	case "CHECKPOINT":
		if stringValue(record["status"]) == "RUNNING" {
			return aiTurnRunning, compacting
		}
		if compacting {
			return aiTurnIdle, false
		}
		return aiTurnUnknown, false
	case "PLANNER_RESPONSE", "GENERIC":
		return aiTurnStateForRecord(record, cli), false
	default:
		return aiTurnUnknown, compacting
	}
}

// aiTurnStateForRecord reports the newest turn boundary a single resume record
// wrote. Codex logs explicit task_started/task_complete events; Claude only
// closes a turn on an assistant message whose stop_reason is end_turn, while
// tool_use keeps the same turn running.
func aiTurnStateForRecord(record map[string]any, cli string) aiTurnState {
	if cli == "agy" {
		switch strings.ToUpper(stringValue(record["status"])) {
		case "CANCELLED", "CANCELED", "ABORTED", "INTERRUPTED", "ERROR", "FAILED":
			return aiTurnIdle
		}
		switch stringValue(record["type"]) {
		case "USER_INPUT":
			return aiTurnRunning
		case "PLANNER_RESPONSE":
			if calls, ok := record["tool_calls"].([]any); ok && len(calls) > 0 {
				return aiTurnRunning
			}
			if stringValue(record["status"]) == "RUNNING" {
				return aiTurnRunning
			}
			return aiTurnIdle
		case "GENERIC":
			// Tool execution and its output belong to the open turn.
			return aiTurnRunning
		case "CHECKPOINT":
			if stringValue(record["status"]) == "RUNNING" {
				return aiTurnRunning
			}
			return aiTurnUnknown
		case "TURN_ABORTED", "ABORTED", "CANCELLED", "CANCELED", "ERROR":
			return aiTurnIdle
		}
		return aiTurnUnknown
	}
	if aiTranscriptContextRecord(record) {
		return aiTurnUnknown
	}
	if cli == "codex" {
		if stringValue(record["type"]) != "event_msg" {
			return aiTurnUnknown
		}
		payload, _ := record["payload"].(map[string]any)
		if aiTranscriptContextRecord(payload) {
			return aiTurnUnknown
		}
		switch stringValue(payload["type"]) {
		case "user_message":
			text := stringValue(payload["message"])
			if strings.TrimSpace(text) != "" && !visibleUserText(text) {
				return aiTurnUnknown
			}
			return aiTurnRunning
		case "task_started", "agent_message":
			return aiTurnRunning
		case "task_complete", "turn_aborted", "error":
			return aiTurnIdle
		}
		return aiTurnUnknown
	}
	if cli != "claude" {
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
		message, _ := record["message"].(map[string]any)
		text := transcriptText(message["content"], "user")
		// Pressing Esc in Claude Code writes a synthetic "[Request interrupted
		// by user]" user record. That explicitly closes the active turn.
		if strings.Contains(strings.ToLower(text), "[request interrupted") {
			return aiTurnIdle
		}
		// Slash commands such as /effort and /model are stored as user
		// records too. They are local actions, not prompts, so they must not
		// leave the turn marked running until the next assistant reply.
		if strings.TrimSpace(text) != "" && !visibleUserText(text) {
			return aiTurnUnknown
		}
		return aiTurnRunning
	}
	return aiTurnUnknown
}

func aiTranscriptClaudeProgress(record map[string]any) bool {
	if stringValue(record["type"]) != "assistant" {
		return false
	}
	message, _ := record["message"].(map[string]any)
	if stringValue(message["stop_reason"]) == "tool_use" {
		return true
	}
	blocks, _ := message["content"].([]any)
	for _, raw := range blocks {
		block, _ := raw.(map[string]any)
		if stringValue(block["type"]) == "tool_use" {
			return true
		}
	}
	return false
}

func aiTranscriptContextRecord(record map[string]any) bool {
	for _, key := range []string{"isSidechain", "isMeta", "isCompactSummary"} {
		if flag, _ := record[key].(bool); flag {
			return true
		}
	}
	return false
}

// Keep source IDs (including the legacy turn ID for final replies). Without a
// source ID, a timestamp/text hash alone cannot distinguish real repetitions.
// The absolute JSONL byte offset is stable across cold tails, cache refreshes
// and delta windows, unlike a scan-local message counter.
func codexTranscriptMessageID(record, payload map[string]any, text string, offset ...int64) string {
	turn := stringValue(payload["turn_id"])
	if turn == "" {
		turn = stringValue(record["turn_id"])
	}
	// Final replies use the turn key shared with the activity bundle so tools
	// stay attached to their answer even when the event also carries an ID.
	if payload["type"] == "task_complete" && turn != "" {
		return turn
	}
	for _, source := range []map[string]any{payload, record} {
		for _, key := range []string{"id", "message_id", "uuid"} {
			if id := stringValue(source[key]); id != "" {
				return id
			}
		}
	}
	id := "fallback:" + transcriptRecordID(turn+"\x00"+stringValue(record["timestamp"])+"\x00"+text)
	if len(offset) > 0 {
		id += ":" + strconv.FormatInt(offset[0], 10)
	}
	return id
}

// These textual envelopes have no closing tag. XML-like context is checked
// separately so a prompt quoting a wrapper and asking about it stays visible.
var injectedUserText = []string{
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
	return !injectedUserContext(trimmed)
}

// Suppress only a whole envelope (or a sequence of envelopes), never an inline
// mention, Markdown quotation/code block, or wrapper followed by user prose.
func injectedUserContext(value string) bool {
	for value != "" {
		if !strings.HasPrefix(value, "<") {
			return false
		}
		end := strings.IndexAny(value, " \t\r\n>")
		if end < 0 {
			return false
		}
		tag := value[1:end]
		switch tag {
		case "environment_context", "user_instructions", "developer_instructions",
			"turn_aborted", "command-name", "command-message", "command-args",
			"ide_opened_file", "ide_selection", "task-notification",
			"subagent_notification", "system-reminder", "codex_internal_context":
		default:
			if !strings.HasPrefix(tag, "local-command-") {
				return false
			}
		}
		openEnd := strings.IndexByte(value, '>')
		if openEnd < 0 {
			return false
		}
		closeTag := "</" + tag + ">"
		closeStart := strings.Index(value[openEnd+1:], closeTag)
		if closeStart < 0 {
			return false
		}
		value = strings.TrimSpace(value[openEnd+1+closeStart+len(closeTag):])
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
