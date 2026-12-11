package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"github.com/ttyob/velin-web-ssh/internal/terminal"
	"golang.org/x/crypto/ssh"
)

var aiStatusID = regexp.MustCompile(`(?im)^\s*(?:Session(?:\s+ID)?|Thread ID)\s*[:：]\s*([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\s*$`)
var aiObservedBindings sync.Map
var aiObservedBindingLocks sync.Map

type aiObservedBinding struct {
	record, title string
	generation    uint64
	at            time.Time
}

func aiStatusIdentity(screen string) string {
	matches := aiStatusID.FindAllStringSubmatch(screen, -1)
	ids := map[string]bool{}
	for _, m := range matches {
		ids[m[1]] = true
	}
	if len(ids) != 1 {
		return ""
	}
	for id := range ids {
		return id
	}
	return ""
}

func aiStatusComposerEmpty(screen, cli string) bool {
	lines := strings.Split(strings.TrimSpace(screen), "\n")
	if len(lines) > 12 {
		lines = lines[len(lines)-12:]
	}
	footer := strings.Join(lines, "\n")
	if strings.Contains(footer, "esc to interrupt") || strings.Contains(footer, "Esc to interrupt") || strings.Contains(footer, "Esc to cancel") {
		return false
	}
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if cli == "codex" && strings.HasPrefix(line, "›") {
			return line == "›" || line == "› Ask Codex to do anything"
		}
		if cli == "claude" && strings.HasPrefix(line, "❯") {
			return strings.TrimSpace(strings.TrimPrefix(line, "❯")) == ""
		}
	}
	return false
}

func probeAIStatusIdentity(ctx context.Context, live *terminal.Session, cli string) (string, error) {
	observation, err := live.ObserveInteraction(ctx)
	if err != nil || observation.Screen.Capture == nil {
		return "", terminal.ErrInteractionStale
	}
	if detected, _ := detectAICLI(observation.Foreground); detected != cli {
		return "", terminal.ErrInteractionStale
	}

	initialScreen := terminalPlainText(*observation.Screen.Capture)
	if aiStatusHeader(initialScreen) {
		if id := aiStatusIdentity(initialScreen); id != "" {
			return id, nil
		}
	}
	warning := cli == "codex" && strings.Contains(initialScreen, "esc dismiss & close") && strings.Contains(initialScreen, "keep & next")
	if !warning && !aiStatusComposerEmpty(initialScreen, cli) {
		return "", errors.New("等待当前任务结束或清空终端输入后自动识别会话")
	}

	queryCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	return live.InspectAIStatus(queryCtx, observation.Fingerprint, func(write func([]byte) error) (string, error) {
		capture := func() (string, error) {
			captureCtx, done := context.WithTimeout(context.WithoutCancel(queryCtx), 500*time.Millisecond)
			defer done()
			shot, e := live.BridgeScreenSnapshot(captureCtx)
			if e != nil {
				return "", e
			}
			if shot.Capture == nil {
				return "", terminal.ErrInteractionStale
			}
			return terminalPlainText(*shot.Capture), nil
		}

		if warning {
			if e := write([]byte("\x1b")); e != nil {
				return "", e
			}
			if e := waitAIStatus(queryCtx, 100*time.Millisecond); e != nil {
				return "", e
			}
			screen, e := capture()
			if e != nil || !aiStatusComposerEmpty(screen, cli) {
				return "", terminal.ErrInteractionStale
			}
		}
		return runAIStatusIdentityProbe(queryCtx, cli, capture, write)
	})
}

func runAIStatusIdentityProbe(queryCtx context.Context, cli string, capture func() (string, error), write func([]byte) error) (string, error) {

	ownPopup := false
	defer func() {
		screen, e := capture()
		if ownPopup || (e == nil && aiStatusHeader(screen)) {
			_ = write([]byte("\x1b"))
			return
		}
		if e == nil && aiStatusOwnDraft(screen, cli) {
			_ = write([]byte("\x15"))
		}
	}()

	if e := write([]byte("/status")); e != nil {
		return "", e
	}
	if e := waitAIStatus(queryCtx, 160*time.Millisecond); e != nil {
		return "", e
	}
	if e := write([]byte("\r")); e != nil {
		return "", e
	}
	selectedSession := false
	for {
		if e := waitAIStatus(queryCtx, 80*time.Millisecond); e != nil {
			return "", e
		}
		screen, e := capture()
		if e != nil {
			return "", e
		}
		header := aiStatusHeader(screen)
		if header {
			ownPopup = true
		}
		if header {
			if id := aiStatusIdentity(screen); id != "" {
				return id, nil
			}
		}
		if cli == "codex" && strings.Contains(screen, ">_ Session status") && !selectedSession && strings.Contains(screen, "Overview") && strings.Contains(screen, "Configuration") {
			if e := write([]byte("\x1b[C\x1b[C")); e != nil {
				return "", e
			}
			selectedSession = true
		}
	}
}

func aiStatusHeader(screen string) bool {
	return strings.Contains(screen, ">_ Session status") || regexp.MustCompile(`Settings\s+Status\s+Config`).MatchString(screen)
}
func aiStatusOwnDraft(screen, cli string) bool {
	marker := "›"
	if cli == "claude" {
		marker = "❯"
	}
	lines := strings.Split(screen, "\n")
	for i := len(lines) - 1; i >= max(0, len(lines)-12); i-- {
		line := strings.TrimSpace(lines[i])
		if strings.HasPrefix(line, marker) {
			return strings.TrimSpace(strings.TrimPrefix(line, marker)) == "/status"
		}
	}
	return false
}

func waitAIStatus(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func aiBindingProcessKey(client *ssh.Client, sessionID, cli string, processes []codexProcessIdentity) string {
	ids := make([]string, 0, len(processes))
	for _, p := range processes {
		ids = append(ids, p.PID+":"+p.StartTicks)
	}
	sort.Strings(ids)
	return fmt.Sprintf("%p\x00%s\x00%s\x00%s", client, sessionID, cli, strings.Join(ids, ","))
}

func aiLivePaneTitle(ctx context.Context, live *terminal.Session, client *ssh.Client) string {
	meta := live.Meta()
	if meta.SessionMode == "normal" {
		return ""
	}
	out, err := runRemoteCommand(ctx, client, "tmux -L "+shellQuote(meta.TmuxSocket)+" display-message -p -t "+shellQuote(meta.TmuxName)+" '#{pane_title}'", nil)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func aiTranscriptForExplicitIdentity(ctx context.Context, client *sftp.Client, home, cli, directory, id string) (string, error) {
	root, depth := path.Join(home, ".codex/sessions"), 3
	if cli == "claude" {
		root, depth = path.Join(home, ".claude/projects"), 2
	}
	selected := ""
	err := walkRemoteFiles(ctx, client, root, depth, func(name string, size, modified int64) bool {
		if !transcriptFilenameMatchesID(name, id) {
			return true
		}
		if matches, e := aiTranscriptFileMatches(client, name, cli, directory, id); e == nil && matches {
			selected = name
			return false
		}
		return true
	})
	if selected != "" {
		return selected, nil
	}
	if err != nil {
		return "", err
	}
	return "", errAITranscriptPending
}

// Claude 2.1 keeps the server PID/session mapping separately from its TUI.
// Match the exact live TTY and process start, never a directory's newest file.
func claudeRegisteredIdentity(client *sftp.Client, procRoot, home, panePID, directory string) (string, error) {
	if panePID == "" {
		return "", errors.New("pane identity unavailable")
	}
	read := func(name string) ([]byte, error) {
		f, e := client.Open(name)
		if e != nil {
			return nil, e
		}
		defer f.Close()
		return io.ReadAll(io.LimitReader(f, 16384))
	}
	pane, e := read(path.Join(procRoot, panePID, "stat"))
	if e != nil {
		return "", e
	}
	fields := strings.Fields(string(pane)[strings.LastIndex(string(pane), ") ")+2:])
	if len(fields) < 20 {
		return "", errors.New("invalid pane")
	}
	entries, e := client.ReadDir(path.Join(home, ".claude/sessions"))
	if e != nil {
		return "", e
	}
	ids := map[string]bool{}
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		raw, e := read(path.Join(home, ".claude/sessions", entry.Name()))
		if e != nil {
			continue
		}
		var reg struct {
			PID       int    `json:"pid"`
			ProcStart string `json:"procStart"`
			SessionID string `json:"sessionId"`
			CWD       string `json:"cwd"`
		}
		if json.Unmarshal(raw, &reg) != nil || reg.PID <= 0 || reg.SessionID == "" || path.Clean(reg.CWD) != path.Clean(directory) {
			continue
		}
		stat, e := read(path.Join(procRoot, strconv.Itoa(reg.PID), "stat"))
		if e != nil {
			continue
		}
		rawStat := string(stat)
		idx := strings.LastIndex(rawStat, ") ")
		if idx < 0 {
			continue
		}
		current := strings.Fields(rawStat[idx+2:])
		if len(current) < 20 || current[19] != reg.ProcStart || current[4] != fields[4] {
			continue
		}
		if aiStatusIdentity("Session: "+reg.SessionID) == reg.SessionID {
			ids[reg.SessionID] = true
		}
	}
	if len(ids) == 1 {
		for id := range ids {
			return id, nil
		}
	}
	return "", errors.New("Claude process session unavailable")
}

func resolveAIObservedTranscript(ctx context.Context, live *terminal.Session, client *ssh.Client, files *sftp.Client, procRoot, home, sessionID, panePID, cli, directory string, processes []codexProcessIdentity) (string, error) {
	if cli != "codex" && cli != "claude" {
		return "", errors.New("CLI status binding unavailable")
	}
	if cli == "claude" {
		if id, e := claudeRegisteredIdentity(files, procRoot, home, panePID, directory); e == nil {
			return aiTranscriptForExplicitIdentity(ctx, files, home, cli, directory, id)
		}
	}
	if live == nil || client == nil {
		return "", errors.New("live identity probe unavailable")
	}
	title := aiLivePaneTitle(ctx, live, client)
	generation := live.AIIdentityGeneration()
	key := aiBindingProcessKey(client, sessionID, cli, processes)
	lockValue, _ := aiObservedBindingLocks.LoadOrStore(key, &sync.Mutex{})
	bindingLock := lockValue.(*sync.Mutex)
	bindingLock.Lock()
	defer bindingLock.Unlock()

	if value, ok := aiObservedBindings.Load(key); ok {
		binding := value.(aiObservedBinding)
		if title != "" && binding.title == title && binding.generation == generation && time.Since(binding.at) < 15*time.Minute {
			if _, e := files.Stat(binding.record); e == nil {
				return binding.record, nil
			}
		}
		aiObservedBindings.Delete(key)
	}
	id, err := probeAIStatusIdentity(ctx, live, cli)
	if err != nil {
		return "", err
	}
	record, err := aiTranscriptForExplicitIdentity(ctx, files, home, cli, directory, id)
	if err != nil {
		return "", err
	}
	// Recheck the same process instance after the status transaction.
	for _, p := range processes {
		f, e := files.Open(path.Join(procRoot, p.PID, "stat"))
		if e != nil {
			return "", e
		}
		data, e := io.ReadAll(io.LimitReader(f, 16384))
		f.Close()
		if e != nil {
			return "", e
		}
		raw := string(data)
		idx := strings.LastIndex(raw, ") ")
		if idx < 0 {
			return "", terminal.ErrInteractionStale
		}
		fields := strings.Fields(raw[idx+2:])
		if len(fields) < 20 || fields[19] != p.StartTicks {
			return "", terminal.ErrInteractionStale
		}
	}
	aiObservedBindings.Store(key, aiObservedBinding{record, title, generation, time.Now()})
	return record, nil
}
