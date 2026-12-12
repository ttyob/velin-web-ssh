package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"
)

// Run is one connection-scoped execution loop. It has no background queue or
// restart recovery; a lost command acknowledgement is never retried here.
type RunEvent struct {
	Type     string           `json:"type"`
	State    string           `json:"state,omitempty"`
	Message  string           `json:"message,omitempty"`
	Delta    string           `json:"delta,omitempty"`
	Command  *CommandProposal `json:"command,omitempty"`
	Response *ChatResponse    `json:"response,omitempty"`
	Output   string           `json:"output,omitempty"`
	Success  bool             `json:"success,omitempty"`
}

type RunResult struct {
	State        string        `json:"state"`
	Message      string        `json:"message"`
	Verification string        `json:"verification,omitempty"`
	History      []ChatMessage `json:"history"`
}

type RunCommandResult struct {
	Output  string
	Success bool
	// False means the remote command may have started but its result is unknown.
	Confirmed bool
	Error     string
}

type RunDependencies struct {
	Chat       func(context.Context, []ChatMessage, ChatOptions, func(string) error) (ChatResponse, error)
	Command    func(context.Context, string, func(string) error) RunCommandResult
	Approve    func(context.Context, CommandProposal) (bool, error)
	Emit       func(RunEvent) error
	RetryDelay time.Duration
}

func Run(ctx context.Context, history []ChatMessage, options ChatOptions, permission string, deps RunDependencies) (RunResult, error) {
	if permission != "always" && permission != "dangerous" && permission != "all" {
		return RunResult{}, errors.New("invalid agent permission policy")
	}
	history = append([]ChatMessage(nil), history...)
	if options.TaskGoal == "" {
		for i := len(history) - 1; i >= 0; i-- {
			if history[i].Role == "user" {
				options.TaskGoal = history[i].Content
				break
			}
		}
	}
	options.TaskGoal = truncateAgentMessage(strings.TrimSpace(options.TaskGoal), maxAgentMessageBytes)
	if strings.TrimSpace(options.TaskGoal) == "" {
		return RunResult{}, errors.New("agent task requires a user goal")
	}
	result := func(state, message, verification string) RunResult {
		return RunResult{State: state, Message: message, Verification: verification, History: history}
	}
	emit := deps.Emit
	if emit == nil {
		emit = func(RunEvent) error { return nil }
	}
	textOnly, step := 0, 0
	for {
		if err := ctx.Err(); err != nil {
			return result("stopped", "任务已停止；远端命令状态请根据执行记录核查。", ""), nil
		}
		bounded, normalizeErr := normalizeAgentHistory(history)
		if normalizeErr != nil {
			return result("failed", "任务上下文无效，无法继续。", ""), nil
		}
		history = bounded
		var response ChatResponse
		var err error
		for attempt := 0; attempt < 3; attempt++ {
			if err = emit(RunEvent{Type: "assistant_start", State: "running"}); err != nil {
				return RunResult{}, err
			}
			callCtx, cancel := context.WithTimeout(ctx, 5*time.Minute)
			response, err = deps.Chat(callCtx, history, options, func(delta string) error { return emit(RunEvent{Type: "assistant_delta", Delta: delta}) })
			cancel()
			if err == nil || ctx.Err() != nil || !transientModelError(err) || attempt == 2 {
				break
			}
			if e := emit(RunEvent{Type: "status", State: "retrying", Message: "模型连接暂时失败，正在重新请求；不会重发已执行的命令。"}); e != nil {
				return RunResult{}, e
			}
			delay := deps.RetryDelay
			if delay <= 0 {
				delay = time.Second
			}
			timer := time.NewTimer(delay * time.Duration(attempt+1))
			select {
			case <-ctx.Done():
				timer.Stop()
			case <-timer.C:
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return result("stopped", "任务已停止；已执行的操作不会回滚。", ""), nil
			}
			return result("failed", "模型请求失败："+err.Error(), ""), nil
		}
		if err = emit(RunEvent{Type: "assistant_end", Response: &response}); err != nil {
			return RunResult{}, err
		}
		if response.Message != "" {
			history = append(history, ChatMessage{Role: "assistant", Content: response.Message})
		}
		if response.Task != nil {
			history = append(history, ChatMessage{Role: "assistant", Content: response.Task.Message})
			return result(response.Task.State, response.Task.Message, response.Task.Verification), nil
		}
		if len(response.Commands) == 0 {
			textOnly++
			if textOnly >= 3 {
				return result("blocked", "模型连续回复但没有推进操作，也未明确报告完成。请补充要求或更换模型后继续。", ""), nil
			}
			history = append(history, ChatMessage{Role: "user", Content: "本轮回复结束不代表任务结束。请继续完成原始任务，使用工具执行下一步并验证结果；已完成请调用 finish_task，确实缺少必要信息请调用 ask_user。"})
			continue
		}
		textOnly = 0
		if response.Message == "" {
			history = append(history, ChatMessage{Role: "assistant", Content: "继续执行工具操作。"})
		}
		for _, proposed := range response.Commands {
			if ctx.Err() != nil {
				return result("stopped", "任务已停止。", ""), nil
			}
			step++
			command := proposed
			command.ID = fmt.Sprintf("step-%d", step)
			// Recompute on the server; model-supplied approval flags are advisory.
			command.RequiresApproval = permission == "always" || (permission == "dangerous" && commandRequiresApproval(command.Command))
			if command.RequiresApproval {
				approved, approvalErr := deps.Approve(ctx, command)
				if approvalErr != nil {
					if ctx.Err() != nil {
						return result("stopped", "任务已停止，待审批命令未执行。", ""), nil
					}
					return RunResult{}, approvalErr
				}
				if !approved {
					if err = emit(RunEvent{Type: "command_end", Command: &command, Output: "用户拒绝执行该命令。"}); err != nil {
						return RunResult{}, err
					}
					history = append(history, ChatMessage{Role: "user", Content: "用户拒绝执行命令：\n" + command.Command + "\n命令未执行。请尊重此决定，不得绕过审批；继续其他已授权步骤，确实无法推进时调用 ask_user。"})
					continue
				}
			}
			if ctx.Err() != nil {
				return result("stopped", "任务已停止，后续命令未执行。", ""), nil
			}
			if err = emit(RunEvent{Type: "command_start", State: "executing", Command: &command}); err != nil {
				return RunResult{}, err
			}
			out := deps.Command(ctx, command.Command, func(delta string) error {
				return emit(RunEvent{Type: "command_delta", Command: &command, Delta: delta})
			})
			display := strings.TrimSpace(out.Output)
			if out.Error != "" {
				display += "\n" + out.Error
			}
			if strings.TrimSpace(display) == "" {
				display = "命令执行完成，没有输出。"
			}
			if err = emit(RunEvent{Type: "command_end", Command: &command, Output: display, Success: out.Success}); err != nil {
				return RunResult{}, err
			}
			history = append(history, ChatMessage{Role: "user", Content: fmt.Sprintf("已执行命令：\n%s\n执行结果 success=%t confirmed=%t：\n%s\n根据实际结果继续原始任务。", command.Command, out.Success, out.Confirmed, truncateAgentMessage(display, 24000))})
			if !out.Confirmed {
				return result("needs_check", "命令执行结果未能确认，已停止后续操作。请核查远端状态后再继续，避免重复执行。", ""), nil
			}
		}
	}
}

func transientModelError(err error) bool {
	var network net.Error
	var upstream *modelRequestError
	return errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) || errors.Is(err, context.DeadlineExceeded) ||
		errors.As(err, &network) || (errors.As(err, &upstream) && (upstream.Status == 429 || upstream.Status >= 500))
}
