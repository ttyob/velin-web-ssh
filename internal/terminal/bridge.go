package terminal

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// BridgeSnapshot observes the output without subscribing, resizing or acquiring
// control. A zero line count reads only the cursor, so waits do not run SSH jobs.
type BridgeSnapshot struct {
	StreamID     string
	Offset       uint64
	Raw          []byte
	Capture      *string
	Truncated    bool
	Rows, Cols   int
	LastOutputAt time.Time
	LastInputAt  time.Time
	Source       string
}

// BridgeDirectory uses a private, cancellable command channel. File transfers
// never interrupt the shared terminal connection to stop a directory query.
func (s *Session) BridgeDirectory(ctx context.Context) (string, error) {
	s.mu.RLock()
	client, meta, closed := s.sshClient, s.meta, s.closed
	s.mu.RUnlock()
	if closed || client == nil {
		return "", errors.New("terminal connection is not available")
	}
	if s.windowsHost() {
		return s.windowsShellDirectory(client)
	}
	if meta.SessionMode == "normal" {
		return s.normalShellDirectory(client, meta)
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	command := fmt.Sprintf("tmux -L %s display-message -p -t %s '#{pane_current_path}'", shellQuote(meta.TmuxSocket), shellQuote(meta.TmuxName))
	data, truncated, err := bridgeCommand(queryCtx, client, command)
	if err != nil || truncated {
		return "", errors.New("无法获取 tmux 项目目录，请检查会话连接")
	}
	return strings.TrimSpace(string(data)), nil
}

// ForegroundCommandLines returns the command lines attached to the terminal's
// active TTY. It is used only to identify supported interactive CLIs; callers
// do not send this data to a model. The /proc path distinguishes wrappers such
// as `node .../claude-code/cli.js` that otherwise look like ordinary `node`.
func (s *Session) ForegroundCommandLines(ctx context.Context) ([]string, error) {
	s.mu.RLock()
	client, meta, closed := s.sshClient, s.meta, s.closed
	s.mu.RUnlock()
	if closed || client == nil {
		return nil, errors.New("terminal connection is not available")
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if s.windowsHost() {
		// Windows exposes no /proc, and the frontend only needs this to label
		// agent CLIs; an empty answer keeps polling cheap.
		return nil, nil
	}

	script := foregroundCommandLinesScript(meta.ID, "/proc/")
	if meta.SessionMode != "normal" {
		root := "tmux -L " + shellQuote(meta.TmuxSocket) + " display-message -p -t " + shellQuote(meta.TmuxName)
		script = "root=$(" + root + " '#{pane_pid}' 2>/dev/null); " +
			"[ -n \"$root\" ] || root=$(" + root + " '#{pane_current_command}' 2>/dev/null); " + script
	} else {
		marker := "VELIN_SESSION_ID=" + shellQuote(meta.ID)
		script = "self=$$; shell=''; for e in /proc/[0-9]*/environ; do " +
			"grep -a -F -q -- " + marker + " \"$e\" >/dev/null 2>&1 || continue; " +
			"p=${e#/proc/}; p=${p%/environ}; [ \"$p\" = \"$self\" ] && continue; shell=$p; break; " +
			"done; root=$shell; " + script
	}
	if meta.SessionMode != "normal" {
		// Non-Linux hosts usually do not expose /proc. This fallback still catches
		// native `codex` and `claude` executables reported by tmux.
		script += "command=$(tmux -L " + shellQuote(meta.TmuxSocket) + " display-message -p -t " + shellQuote(meta.TmuxName) + " '#{pane_current_command}' 2>/dev/null); [ -n \"$command\" ] && printf '%s\\n' \"$command\";"
	}
	data, truncated, err := bridgeCommand(queryCtx, client, script)
	if err != nil {
		return nil, err
	}
	if truncated {
		return nil, errors.New("foreground process list is too large")
	}
	lines := make([]string, 0, 8)
	seen := make(map[string]struct{})
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if _, ok := seen[line]; ok {
			continue
		}
		seen[line] = struct{}{}
		lines = append(lines, line)
		if len(lines) >= 32 {
			break
		}
	}
	return lines, nil
}

func foregroundCommandLinesScript(_ string, _ string) string {
	return "if [ -n \"$root\" ] && [ -r \"/proc/$root/stat\" ]; then " +
		"front=$(cat \"/proc/$root/stat\" 2>/dev/null); " +
		"front=${front##*) }; set -- $front; " +
		"tty_nr=$5; foreground_pgrp=$6; " +
		"[ -n \"$tty_nr\" ] && [ \"$tty_nr\" -gt 0 ] 2>/dev/null || exit 0; " +
		"for stat in /proc/[0-9]*/stat; do p=${stat#/proc/}; p=${p%/stat}; " +
		"line=$(cat \"$stat\" 2>/dev/null) || continue; " +
		"line=${line##*) }; set -- $line; process_tty=$5; process_pgrp=$3; " +
		"[ \"$process_tty\" = \"$tty_nr\" ] || continue; " +
		"[ \"$process_pgrp\" = \"$foreground_pgrp\" ] || [ \"$p\" = \"$root\" ] || continue; " +
		"command_line=$(tr '\\000' ' ' < \"/proc/$p/cmdline\" 2>/dev/null); " +
		"[ -n \"$command_line\" ] && printf '%s\\n' \"$command_line\"; done; " +
		"fi; "
}

// BridgeWriteFile writes through a second SFTP channel without injecting a
// command into the interactive PTY. Agent scripts use it so prompt editing and
// terminal echo cannot expose implementation details to attached clients.
func (s *Session) BridgeWriteFile(ctx context.Context, remotePath string, data []byte, mode uint32) error {
	if len(data) > 1<<20 || !strings.HasPrefix(remotePath, ".velin-") || strings.ContainsAny(remotePath, "/\\\x00\r\n") {
		return errors.New("invalid bridge file")
	}
	s.mu.RLock()
	client, closed := s.sshClient, s.closed
	s.mu.RUnlock()
	if closed || client == nil {
		return errors.New("terminal connection is not available")
	}
	type opened struct {
		client *sftp.Client
		err    error
	}
	result := make(chan opened, 1)
	go func() {
		value, err := sftp.NewClient(client)
		select {
		case result <- opened{client: value, err: err}:
		case <-ctx.Done():
			if value != nil {
				_ = value.Close()
			}
		}
	}()
	var fileClient *sftp.Client
	select {
	case <-ctx.Done():
		return ctx.Err()
	case value := <-result:
		if value.err != nil {
			return value.err
		}
		fileClient = value.client
	}
	defer fileClient.Close()
	file, err := fileClient.OpenFile("/tmp/"+remotePath, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return err
	}
	if err = file.Chmod(os.FileMode(mode)); err != nil {
		_ = file.Close()
		return err
	}
	if _, err = file.Write(data); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

// BridgeRemoveFile removes an agent transport through SFTP. Normal completion
// removes it from the sourced command; this covers submission failures and
// request cancellation without waiting for a shell prompt.
func (s *Session) BridgeRemoveFile(ctx context.Context, remotePath string) error {
	if !strings.HasPrefix(remotePath, ".velin-") || strings.ContainsAny(remotePath, "/\\\x00\r\n") {
		return errors.New("invalid bridge file")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.RLock()
	client, closed := s.sshClient, s.closed
	s.mu.RUnlock()
	if closed || client == nil {
		return errors.New("terminal connection is not available")
	}
	fileClient, err := sftp.NewClient(client)
	if err != nil {
		return err
	}
	defer fileClient.Close()
	if err = fileClient.Remove("/tmp/" + remotePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Session) BridgeSnapshot(ctx context.Context, maxLines int) (BridgeSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return BridgeSnapshot{}, err
	}
	s.mu.RLock()
	geometry := s.geometryLocked()
	result := BridgeSnapshot{StreamID: s.streamID, Offset: s.buffer.End(), Rows: geometry.Rows, Cols: geometry.Cols, LastOutputAt: s.lastOutputAt, LastInputAt: s.lastInputAt, Source: "terminal-replay"}
	client, meta, closed, safe := s.sshClient, s.meta, s.closed, s.tmuxCaptureSafe
	s.mu.RUnlock()
	if maxLines == 0 {
		return result, nil
	}
	if maxLines < 1 || maxLines > 1000 {
		return result, errors.New("invalid snapshot line count")
	}
	if !closed && client != nil && meta.SessionMode != "normal" && safe {
		captureCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		command := fmt.Sprintf("tmux -L %s capture-pane -p -J -t %s -S -%d", shellQuote(meta.TmuxSocket), shellQuote(meta.TmuxName), maxLines)
		out, truncated, err := bridgeCommand(captureCtx, client, command)
		if err == nil {
			text := string(out)
			result.Capture, result.Source, result.Truncated = &text, "tmux-capture", truncated
			return result, nil
		}
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
	}
	s.mu.RLock()
	// The ring is bounded and its chunks are immutable. Limit parsing work for
	// agents without changing the browser's larger replay buffer.
	start := uint64(0)
	const maxReplayBytes = 2 << 20
	if s.buffer.End() > maxReplayBytes {
		start = s.buffer.End() - maxReplayBytes
	}
	result.Raw, result.Offset, result.Truncated = s.buffer.BytesFrom(start)
	result.LastOutputAt = s.lastOutputAt
	result.Truncated = result.Truncated || start > 0
	s.mu.RUnlock()
	return result, nil
}

// BridgeScreenSnapshot observes the current visible screen. Styled tmux
// output preserves colors and cursor placement. Older tmux versions fall back
// to the regular capture, then to the bounded terminal replay buffer.
func (s *Session) BridgeScreenSnapshot(ctx context.Context) (BridgeSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return BridgeSnapshot{}, err
	}
	s.mu.RLock()
	geometry := s.geometryLocked()
	result := BridgeSnapshot{StreamID: s.streamID, Offset: s.buffer.End(), Rows: geometry.Rows, Cols: geometry.Cols, LastOutputAt: s.lastOutputAt, LastInputAt: s.lastInputAt, Source: "terminal-replay"}
	client, meta, closed, safe := s.sshClient, s.meta, s.closed, s.tmuxCaptureSafe
	s.mu.RUnlock()
	if !closed && client != nil && meta.SessionMode != "normal" && safe {
		captureCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		command := fmt.Sprintf("tmux -L %s capture-pane -p -e -J -t %s", shellQuote(meta.TmuxSocket), shellQuote(meta.TmuxName))
		out, truncated, err := bridgeCommand(captureCtx, client, command)
		if err == nil {
			text := string(out)
			result.Capture, result.Source, result.Truncated = &text, "tmux-screen", truncated
			return result, nil
		}
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		fallback := fmt.Sprintf("tmux -L %s capture-pane -p -J -t %s", shellQuote(meta.TmuxSocket), shellQuote(meta.TmuxName))
		out, truncated, err = bridgeCommand(captureCtx, client, fallback)
		if err == nil {
			text := string(out)
			result.Capture, result.Source, result.Truncated = &text, "tmux-capture", truncated
			return result, nil
		}
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
	}
	s.mu.RLock()
	start := uint64(0)
	if s.buffer.End() > 2<<20 {
		start = s.buffer.End() - 2<<20
	}
	result.Raw, result.Offset, result.Truncated = s.buffer.BytesFrom(start)
	result.LastOutputAt = s.lastOutputAt
	result.Truncated = result.Truncated || start > 0
	s.mu.RUnlock()
	return result, nil
}

// bridgeCommand owns only its command channel. Cancellation never disconnects
// the shared SSH connection or another terminal's command runner.
func bridgeCommand(ctx context.Context, client *ssh.Client, command string) ([]byte, bool, error) {
	type opened struct {
		session *ssh.Session
		err     error
	}
	ch := make(chan opened)
	go func() {
		session, err := client.NewSession()
		select {
		case ch <- opened{session, err}:
		case <-ctx.Done():
			if session != nil {
				_ = session.Close()
			}
		}
	}()
	var session *ssh.Session
	select {
	case <-ctx.Done():
		return nil, false, ctx.Err()
	case value := <-ch:
		if value.err != nil {
			return nil, false, value.err
		}
		session = value.session
	}
	defer session.Close()
	output := &bridgeTailWriter{limit: 512 << 10}
	session.Stdout = output
	session.Stderr = io.Discard
	done := make(chan error, 1)
	go func() { done <- session.Run(command) }()
	select {
	case <-ctx.Done():
		return nil, false, ctx.Err()
	case err := <-done:
		output.mu.Lock()
		defer output.mu.Unlock()
		return bytes.Clone(output.data), output.truncated, err
	}
}

type bridgeTailWriter struct {
	mu        sync.Mutex
	data      []byte
	limit     int
	truncated bool
}

func (w *bridgeTailWriter) Write(data []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(data)
	if len(data) >= w.limit {
		w.truncated = w.truncated || len(w.data)+n > w.limit
		w.data = append(w.data[:0], data[n-w.limit:]...)
		return n, nil
	}
	if overflow := len(w.data) + n - w.limit; overflow > 0 {
		copy(w.data, w.data[overflow:])
		w.data = w.data[:len(w.data)-overflow]
		w.truncated = true
	}
	w.data = append(w.data, data...)
	return n, nil
}

var bridgePasteMode = regexp.MustCompile("\\x1b\\[\\?([0-9;]+)([hl])")
var ErrExternalInputRejected = errors.New("external input rejected")

func bridgePasteEnabled(raw []byte) bool {
	enabled := false
	for _, match := range bridgePasteMode.FindAllSubmatch(raw, -1) {
		for _, mode := range strings.Split(string(match[1]), ";") {
			if mode == "2004" {
				enabled = string(match[2]) == "h"
			}
		}
	}
	return enabled
}

// WriteExternal serializes with web/mobile input but leaves controller identity
// intact. On cancellation a pending SSH write may still finish; callers must
// persist the uncertain result and never automatically resend it.
func (s *Session) WriteExternal(ctx context.Context, data []byte) (int, error) {
	if len(data) == 0 || len(data) > 64<<10 {
		return 0, fmt.Errorf("%w: invalid input size", ErrExternalInputRejected)
	}
	data = bytes.Clone(data)
	type written struct {
		n   int
		err error
	}
	done := make(chan written, 1)
	go func() {
		s.inputMu.Lock()
		defer s.inputMu.Unlock()
		if err := ctx.Err(); err != nil {
			done <- written{err: err}
			return
		}
		s.mu.RLock()
		writer, closed := s.stdin, s.closed
		multiline := bytes.HasPrefix(data, []byte("\x1b[200~"))
		paste := true
		if multiline {
			raw, _ := s.buffer.Bytes()
			paste = bridgePasteEnabled(raw)
		}
		s.mu.RUnlock()
		if closed || writer == nil {
			done <- written{err: fmt.Errorf("%w: 终端尚未连接", ErrExternalInputRejected)}
			return
		}
		if !paste {
			done <- written{err: fmt.Errorf("%w: 终端尚未启用 bracketed paste，无法安全粘贴多行；请先在终端打开支持粘贴的 shell 或 CLI", ErrExternalInputRejected)}
			return
		}
		if err := s.leaveTmuxHistoryMode(); err != nil {
			done <- written{err: err}
			return
		}
		if err := ctx.Err(); err != nil {
			done <- written{err: err}
			return
		}
		n, err := writer.Write(data)
		if err == nil && n != len(data) {
			err = io.ErrShortWrite
		}
		s.recordInputActivity(n, data)
		done <- written{n, err}
	}()
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case result := <-done:
		return result.n, result.err
	}
}
