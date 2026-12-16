package api

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/ttyob/jeex-terminal/internal/terminal"
)

type sessionAgentCommandResult struct {
	Success  bool   `json:"success"`
	Output   string `json:"output"`
	Error    string `json:"error,omitempty"`
	ExitCode int    `json:"exitCode"`
}

var terminalEscape = regexp.MustCompile(`\x1b(?:\[[0-?]*[ -/]*[@-~]|\][^\x07]*(?:\x07|\x1b\\)|[@-_])`)

// sessionAgentCommand executes an explicitly approved command in the shared
// interactive PTY. Unlike the host Agent's private SSH channel, this preserves
// the user's working directory, exported environment and foreground shell.
func (a *API) sessionAgentCommand(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Command string `json:"command"`
	}
	if !decode(w, r, &input) {
		return
	}
	command := strings.TrimSpace(input.Command)
	if command == "" || len(command) > 6000 || strings.ContainsRune(command, 0) {
		writeError(w, http.StatusBadRequest, "invalid_terminal_command", "终端命令为空、过长或包含无效字符")
		return
	}
	userID, sessionID := currentUser(r).ID, chi.URLParam(r, "id")
	lockKey := userID + "\x00" + sessionID
	value, _ := a.sessionAgentLocks.LoadOrStore(lockKey, new(sessionAgentLock))
	lock := value.(*sessionAgentLock)
	lock.Lock()
	defer lock.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 95*time.Second)
	defer cancel()
	result, err := a.runSessionAgentCommand(ctx, userID, sessionID, command)
	if err != nil {
		writeError(w, http.StatusConflict, "terminal_command_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) runSessionAgentCommand(ctx context.Context, userID, sessionID, command string) (sessionAgentCommandResult, error) {
	live, err := a.terminals.Get(userID, sessionID)
	if err != nil {
		return sessionAgentCommandResult{}, errors.New("终端当前未连接，请返回终端恢复会话后重试")
	}
	meta := live.Meta()
	if meta.Status != "attached" {
		return sessionAgentCommandResult{}, fmt.Errorf("终端状态为 %s，请先完成连接", meta.Status)
	}
	foreground, foregroundErr := live.ForegroundCommand()
	if foregroundErr != nil {
		return sessionAgentCommandResult{}, fmt.Errorf("无法确认当前前台程序：%w", foregroundErr)
	}
	if strings.TrimSpace(foreground) == "" {
		return sessionAgentCommandResult{}, errors.New("无法确认当前终端是否停在 shell 提示符，请先回到终端查看后重试")
	}
	if !interactiveShell(strings.Fields(foreground)[0]) {
		return sessionAgentCommandResult{}, fmt.Errorf("当前前台程序是 %s；请先回到 shell 提示符再让 AI 操作", foreground)
	}

	token := strings.ReplaceAll(uuid.NewString(), "-", "")
	marker := "JEEX_AGENT_" + token
	begin, end := "__"+marker+"_BEGIN__", "__"+marker+"_END__"
	// The script is transport only. Keep it outside the project so read-only
	// workspaces continue to work and failed runs cannot pollute Git status.
	remotePath := ".jeex-terminal-agent-" + token + ".sh"
	remoteAbsolutePath := "/tmp/" + remotePath
	formattedOutput := fmt.Sprintf("%s:%%s\n; printf '__%s_DONE__\\n'", end, marker)
	formattedSource := fmt.Sprintf("source %s; __jeex_terminal_agent_status=$?; printf %s \"$__jeex_terminal_agent_status\"; unset __jeex_terminal_agent_status; rm -f -- %s", shellQuote(remoteAbsolutePath), shellQuote(formattedOutput), shellQuote(remoteAbsolutePath))
	redactorSource := "source " + shellQuote(remoteAbsolutePath)
	script := fmt.Sprintf("printf '__%s_BEGIN__\\n'; %s\n__jeex_terminal_agent_status=$?; printf %s \"$__jeex_terminal_agent_status\"; unset __jeex_terminal_agent_status", marker, command, shellQuote(formattedOutput))
	if err = live.BridgeWriteFile(ctx, remotePath, []byte(script), 0600); err != nil {
		return sessionAgentCommandResult{}, fmt.Errorf("命令脚本未写入临时目录：%w", err)
	}
	cleanupScript := func() { _ = live.BridgeRemoveFile(context.Background(), remotePath) }
	protocol := terminal.NewAgentCommandProtocol(redactorSource, commandEscapeForDisplay(command), begin, end, "__"+marker+"_DONE__")
	if !live.InstallAgentOutputRedactor(protocol) {
		cleanupScript()
		return sessionAgentCommandResult{}, errors.New("无法初始化终端输出过滤器")
	}
	// Subscribe before writing so fast commands cannot finish between the input
	// write and the first snapshot. The subscriber is read-only and never takes
	// control away from the user's phone or browser.
	clientID := "agent-command-" + uuid.NewString()
	events, done, _ := live.SubscribeRaw(clientID, "", 0)
	defer live.Unsubscribe(clientID)
	// A single line avoids Bash's secondary prompt. The interactive shell reads
	// this script with its line editor, so the command can include any number of
	// lines without corrupting the protocol framing.
	if _, err = live.WriteExternal(ctx, []byte(formattedSource+"\r")); err != nil {
		live.ClearAgentOutputRedactor()
		cleanupScript()
		return sessionAgentCommandResult{}, fmt.Errorf("命令未写入当前终端：%w", err)
	}

	var captured strings.Builder
	lastOutput := time.Now()
	for {
		select {
		case <-ctx.Done():
			live.ClearAgentOutputRedactor()
			cleanupScript()
			return sessionAgentCommandResult{}, errors.New("命令仍在当前终端运行；结果未确认，请回到终端查看，勿自动重复执行")
		case <-done:
			live.ClearAgentOutputRedactor()
			cleanupScript()
			return sessionAgentCommandResult{}, errors.New("终端连接已断开；请重新连接后检查命令结果，勿自动重复执行")
		case event, open := <-events:
			if !open {
				live.ClearAgentOutputRedactor()
				cleanupScript()
				return sessionAgentCommandResult{}, errors.New("终端输出订阅已关闭；请检查命令结果，勿自动重复执行")
			}
			if event.Type != "output" {
				continue
			}
			raw, decodeErr := base64.StdEncoding.DecodeString(event.Data)
			if decodeErr != nil {
				continue
			}
			if captured.Len() < 64<<20 {
				_, _ = captured.Write(raw)
			}
			lastOutput = time.Now()
			if value, code, ok := parseSessionAgentOutput(captured.String(), begin, end); ok {
				value = strings.TrimSpace(value)
				if value == "" {
					value = "（命令执行完成，没有输出）"
				}
				result := sessionAgentCommandResult{Success: code == 0, Output: value, ExitCode: code}
				if code != 0 {
					result.Error = "命令退出码 " + strconv.Itoa(code)
				}
				return result, nil
			}
		case <-time.After(time.Second):
			if time.Since(lastOutput) > 60*time.Second && captured.Len() == 0 {
				live.ClearAgentOutputRedactor()
				cleanupScript()
				return sessionAgentCommandResult{}, errors.New("命令已进入但未收到任何输出；请回到终端检查，勿自动重复执行")
			}
		}
	}
}

// sessionAgentLock serializes commands for one interactive terminal.
type sessionAgentLock struct{ sync.Mutex }

func commandEscapeForDisplay(command string) string {
	return strings.NewReplacer("\r", "\\r", "\n", "\\n").Replace(command)
}

func interactiveShell(value string) bool {
	name := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(value, "-")))
	if slash := strings.LastIndexAny(name, `/\`); slash >= 0 {
		name = name[slash+1:]
	}
	name = strings.TrimSuffix(name, ".exe")
	switch name {
	case "sh", "bash", "zsh", "fish", "dash", "ksh", "mksh", "ash", "busybox", "pwsh", "powershell":
		return true
	default:
		return false
	}
}

func stripTerminalEscapes(value string) string {
	value = terminalEscape.ReplaceAllString(value, "")
	value = strings.ReplaceAll(value, "\r\n", "\n")
	// Terminals commonly redraw one line by returning the cursor and printing a
	// replacement. Keep the last pass instead of joining both passes together.
	lines := strings.Split(value, "\n")
	for index, line := range lines {
		if at := strings.LastIndexByte(line, '\r'); at >= 0 {
			lines[index] = line[at+1:]
		}
	}
	return strings.ReplaceAll(strings.Join(lines, "\n"), "\x00", "")
}

func parseSessionAgentOutput(value, begin, end string) (string, int, bool) {
	endAt := strings.LastIndex(value, end+":")
	if endAt < 0 {
		return "", 0, false
	}
	beginAt := strings.LastIndex(value[:endAt], begin)
	if beginAt < 0 {
		return "", 0, false
	}
	lineEnd := strings.IndexByte(value[endAt:], '\n')
	if lineEnd < 0 {
		return "", 0, false
	}
	codeText := strings.TrimSpace(value[endAt+len(end)+1 : endAt+lineEnd])
	code, err := strconv.Atoi(codeText)
	if err != nil {
		return "", 0, false
	}
	output := strings.Map(func(char rune) rune {
		if char == '\b' || char == 0 {
			return -1
		}
		return char
	}, value[beginAt+len(begin):endAt])
	// PTY output contains carriage returns from shell echo. Normalize them only
	// at line boundaries so progress bars and other in-place updates stay intact.
	output = strings.ReplaceAll(output, "\r\n", "\n")
	return strings.Trim(output, "\r\n"), code, true
}
