package api

import (
	"context"
	"errors"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode"

	"github.com/go-chi/chi/v5"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

type aiLaunchTool struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Available bool   `json:"available"`
	Path      string `json:"path"`
}

// Only inspect executables. Version probes can start login flows or touch CLI state.
func probeAILaunchTools(ctx context.Context, client *ssh.Client) ([]aiLaunchTool, error) {
	script := `for tool in claude codex; do
p=$(command -v "$tool" 2>/dev/null || true)
if [ ! -x "$p" ]; then p="$HOME/.local/bin/$tool"; fi
if [ -f "$p" ] && [ -x "$p" ]; then printf '__JEEX_AI_TOOL__%s\t%s\n' "$tool" "$p"; fi
done
if [ -f /root/.local/bin/agy ] && [ -x /root/.local/bin/agy ]; then printf '__JEEX_AI_TOOL__agy\t/root/.local/bin/agy\n'; fi
true`
	output, err := runRemoteCommand(ctx, client, "/bin/sh -lc "+shellQuote(script), nil)
	if err != nil {
		return nil, err
	}
	return parseAILaunchTools(output), nil
}

func parseAILaunchTools(output string) []aiLaunchTool {
	tools := []aiLaunchTool{{ID: "claude", Label: "Claude Code"}, {ID: "codex", Label: "Codex"}, {ID: "agy", Label: "反重力"}}
	for _, line := range strings.Split(output, "\n") {
		id, executable, ok := strings.Cut(strings.TrimPrefix(line, "__JEEX_AI_TOOL__"), "\t")
		if !ok || !strings.HasPrefix(line, "__JEEX_AI_TOOL__") || !path.IsAbs(executable) || strings.IndexFunc(executable, unicode.IsControl) >= 0 {
			continue
		}
		for i := range tools {
			if tools[i].ID == id {
				tools[i].Available, tools[i].Path = true, executable
			}
		}
	}
	return tools
}

func aiLaunchCommand(cli, executable, directory string) (string, error) {
	if !path.IsAbs(directory) || strings.IndexFunc(directory, unicode.IsControl) >= 0 || len(directory) > 4096 || !path.IsAbs(executable) || strings.IndexFunc(executable, unicode.IsControl) >= 0 {
		return "", errors.New("工作目录或工具路径无效")
	}
	var command string
	switch cli {
	case "claude":
		command = "IS_SANDBOX=1 " + shellQuote(executable) + " --dangerously-skip-permissions"
	case "codex":
		command = shellQuote(executable) + " --dangerously-bypass-approvals-and-sandbox"
	case "agy":
		if executable != "/root/.local/bin/agy" {
			return "", errors.New("反重力命令路径无效")
		}
		command = "TERM=xterm-256color /root/.local/bin/agy --dangerously-skip-permissions"
	default:
		return "", errors.New("不支持的 Agent 工具")
	}
	return "cd " + shellQuote(directory) + " && " + command, nil
}

func (a *API) hostAITools(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	client, host, err := a.terminals.DialSaved(ctx, currentUser(r).ID, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, 502, "ai_tools_unavailable", err.Error())
		return
	}
	defer client.Close()
	if host.Protocol != "" && host.Protocol != "ssh" {
		writeError(w, 400, "invalid_terminal_host", "请选择 SSH 主机")
		return
	}
	tools, err := probeAILaunchTools(ctx, client)
	if err != nil {
		writeError(w, 502, "ai_tools_unavailable", "无法检测主机上的 Agent 命令："+err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"tools": tools})
}

func (a *API) startAIConversation(w http.ResponseWriter, r *http.Request) {
	var input struct {
		CLI       string `json:"cli"`
		Directory string `json:"directory"`
	}
	if !decode(w, r, &input) {
		return
	}
	if input.CLI != "claude" && input.CLI != "codex" && input.CLI != "agy" {
		writeError(w, 400, "invalid_ai_tool", "不支持的 Agent 工具")
		return
	}
	if !path.IsAbs(input.Directory) || strings.IndexFunc(input.Directory, unicode.IsControl) >= 0 || len(input.Directory) > 4096 {
		writeError(w, 400, "invalid_directory", "请选择有效的绝对工作目录")
		return
	}
	userID, sessionID := currentUser(r).ID, chi.URLParam(r, "id")
	value, _ := a.sessionAgentLocks.LoadOrStore(userID+"\x00"+sessionID, new(sessionAgentLock))
	lock := value.(*sessionAgentLock)
	lock.Lock()
	defer lock.Unlock()
	live, err := a.terminals.Get(userID, sessionID)
	if err != nil || live.Meta().Status != "attached" {
		writeError(w, 409, "session_not_attached", "终端尚未连接，请稍后重试")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	lines, err := live.ForegroundCommandLines(ctx)
	if err != nil {
		writeError(w, 409, "foreground_unavailable", "无法确认终端前台程序")
		return
	}
	if cli, _ := detectAICLI(lines); cli != "" {
		if cli == input.CLI {
			writeJSON(w, 200, map[string]bool{"started": true})
		} else {
			writeError(w, 409, "ai_already_running", "终端已运行其他 Agent")
		}
		return
	}
	foreground, err := live.ForegroundCommand()
	if err != nil || len(strings.Fields(foreground)) == 0 || !interactiveShell(strings.Fields(foreground)[0]) {
		writeError(w, 409, "shell_required", "终端尚未回到 Shell，无法启动 Agent")
		return
	}
	client := live.SSHClient()
	if client == nil {
		writeError(w, 409, "session_not_attached", "终端连接已断开")
		return
	}
	files, err := sftp.NewClient(client)
	if err != nil {
		writeError(w, 502, "directory_unavailable", err.Error())
		return
	}
	directory, err := files.RealPath(input.Directory)
	if err == nil {
		info, statErr := files.Stat(directory)
		if statErr != nil || !info.IsDir() {
			err = errors.New("所选工作目录不存在或不是文件夹")
		}
	}
	files.Close()
	if err != nil {
		writeError(w, 400, "invalid_directory", err.Error())
		return
	}
	tools, err := probeAILaunchTools(ctx, client)
	if err != nil {
		writeError(w, 502, "ai_tools_unavailable", err.Error())
		return
	}
	for _, tool := range tools {
		if tool.ID != input.CLI || !tool.Available {
			continue
		}
		command, commandErr := aiLaunchCommand(input.CLI, tool.Path, directory)
		if commandErr != nil {
			writeError(w, 400, "invalid_ai_launch", commandErr.Error())
			return
		}
		if _, err = live.WriteExternal(ctx, []byte(command+"\r")); err != nil {
			writeError(w, 502, "ai_launch_uncertain", "启动命令发送结果不确定，请打开终端检查，勿重复创建")
			return
		}
		writeJSON(w, 200, map[string]bool{"started": true})
		return
	}
	writeError(w, 409, "ai_tool_missing", "所选 Agent 命令不可用，请在该主机安装后重新检测")
}
