package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	uv "github.com/charmbracelet/ultraviolet"
	vt "github.com/charmbracelet/x/vt"
	"github.com/pkg/sftp"
	"github.com/ttyob/velin-web-ssh/internal/sessionbridge"
	"github.com/ttyob/velin-web-ssh/internal/terminal"
	"golang.org/x/crypto/ssh"
)

var aiStatusID = regexp.MustCompile(`(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var aiStatusLabel = regexp.MustCompile(`(?i)^[ \t]*(?:Session(?:[ \t]+ID)?|Thread[ \t]+ID)[ \t]*[:：][ \t]*(.*)$`)
var aiStatusIDFragment = regexp.MustCompile(`(?i)^[0-9a-f-]+$`)
var aiObservedBindings sync.Map
var aiObservedBindingLocks sync.Map
var aiIdentityFailures sync.Map

type aiObservedBinding struct {
	record, title string
	generation    uint64
}

// Both tmux capture and the terminal replay describe the same visible screen.
// Replaying VT output is required for normal PTYs and tmux versions for which
// capture-pane is unavailable. Stripping ANSI alone would retain old popups.
func aiStatusScreen(screen terminal.BridgeSnapshot) string {
	if screen.Capture != nil {
		return terminalPlainText(*screen.Capture)
	}
	return terminalPlainText(sessionbridge.RenderText(screen.Raw, screen.Cols, screen.Rows, max(2, screen.Rows)))
}

// Codex changes its empty-composer suggestions between versions. A suggestion
// is rendered faint; actual draft text is not. Inspect those cells rather than
// requiring one English placeholder or mistaking a suggestion for a draft.
func aiStatusComposerEmptyScreen(screen terminal.BridgeSnapshot, cli string) bool {
	plain := aiStatusScreen(screen)
	if cli != "codex" {
		return aiStatusComposerEmpty(plain, cli)
	}
	cols, rows, raw := max(2, min(1000, screen.Cols)), max(2, min(500, screen.Rows)), screen.Raw
	if screen.Capture != nil {
		text := strings.ReplaceAll(*screen.Capture, "\r\n", "\n")
		cols, rows = 1000, max(2, min(500, strings.Count(text, "\n")+1))
		raw = []byte(strings.ReplaceAll(text, "\n", "\r\n"))
	}
	emulator := vt.NewEmulator(cols, rows)
	_ = emulator.InputPipe().(io.Closer).Close()
	defer emulator.Close()
	_, _ = emulator.Write(raw)
	for row := rows - 1; row >= max(0, rows-12); row-- {
		marker, content, faint := false, false, true
		for col := 0; col < cols; col++ {
			cell := emulator.CellAt(col, row)
			if cell == nil || strings.TrimFunc(cell.Content, unicode.IsSpace) == "" {
				continue
			}
			if !marker {
				if cell.Content != "›" {
					break
				}
				marker = true
				continue
			}
			content = true
			faint = faint && cell.Style.Attrs&uv.AttrFaint != 0
		}
		if marker {
			return !content || faint
		}
	}
	return false
}

func recordAIIdentityFailure(sessionID, cli string, err error) {
	if err == nil {
		return
	}
	key := sessionID + "\x00" + cli
	now := time.Now()
	previous, loaded := aiIdentityFailures.LoadOrStore(key, now)
	if loaded {
		if now.Sub(previous.(time.Time)) < 30*time.Second || !aiIdentityFailures.CompareAndSwap(key, previous, now) {
			return
		}
	}
	slog.Warn("AI session identity pending", "session_id", sessionID, "cli", cli, "reason", err.Error())
}

func aiStatusIdentity(screen string) string {
	// The status dialog can overlay prior conversation text containing IDs.
	// Read its own fields, not the transcript remaining above the dialog.
	if start := strings.LastIndex(screen, ">_ Session status"); start >= 0 {
		screen = screen[start:]
	}
	lines := strings.Split(strings.ReplaceAll(screen, "\r\n", "\n"), "\n")
	ids := map[string]bool{}
	for i, line := range lines {
		match := aiStatusLabel.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		id := strings.TrimSpace(match[1])
		// Narrow TUI layouts put the value below its label and wrap the UUID.
		// Join only hexadecimal UUID fragments belonging to this field.
		for j := i + 1; len(id) < 36 && j < len(lines) && j <= i+4; j++ {
			fragment := strings.TrimSpace(lines[j])
			if fragment == "" || !aiStatusIDFragment.MatchString(fragment) {
				break
			}
			id += fragment
		}
		if aiStatusID.MatchString(id) {
			ids[id] = true
		}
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
	observation, err := live.ObserveAIStatus(ctx)
	if err != nil {
		return "", err
	}
	if detected, _ := detectAICLI(observation.Foreground); detected != cli {
		return "", terminal.ErrInteractionStale
	}

	initialScreen := aiStatusScreen(observation.Screen)
	if aiStatusHeader(initialScreen) {
		if id := aiStatusIdentity(initialScreen); id != "" {
			return id, nil
		}
	}
	warning := cli == "codex" && strings.Contains(initialScreen, "esc dismiss & close") && strings.Contains(initialScreen, "keep & next")
	if !warning && !aiStatusComposerEmptyScreen(observation.Screen, cli) {
		return "", errors.New("当前终端输入框未处于可查询状态，保留或发送草稿后将自动重试")
	}

	queryCtx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	return live.InspectAIStatus(queryCtx, observation.Fingerprint, func(screen terminal.BridgeSnapshot) bool {
		if warning {
			plain := aiStatusScreen(screen)
			return strings.Contains(plain, "esc dismiss & close") && strings.Contains(plain, "keep & next")
		}
		return aiStatusComposerEmptyScreen(screen, cli)
	}, func(write func([]byte) error) (string, error) {
		capture := func() (string, error) {
			captureCtx, done := context.WithTimeout(context.WithoutCancel(queryCtx), 500*time.Millisecond)
			defer done()
			shot, e := live.BridgeScreenSnapshot(captureCtx)
			if e != nil {
				return "", e
			}
			return aiStatusScreen(shot), nil
		}

		if warning {
			if e := write([]byte("\x1b")); e != nil {
				return "", e
			}
			if e := waitAIStatus(queryCtx, 100*time.Millisecond); e != nil {
				return "", e
			}
			shot, e := live.BridgeScreenSnapshot(queryCtx)
			if e != nil || !aiStatusComposerEmptyScreen(shot, cli) {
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
		// An observed identity stays valid for this process and input generation.
		// Expiring it by wall time strands busy conversations after 15 minutes.
		if binding.title == title && binding.generation == generation {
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
	aiObservedBindings.Store(key, aiObservedBinding{record, title, generation})
	return record, nil
}
