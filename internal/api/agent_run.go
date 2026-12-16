package api

import (
	"context"
	"errors"
	"sync"

	"github.com/ttyob/jeex-terminal/internal/agent"
	"golang.org/x/crypto/ssh"
)

type agentRunApproval struct {
	mu        sync.Mutex
	commandID string
	answer    chan bool
}

func (a *agentRunApproval) decide(commandID string, approved bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if commandID == "" || a.commandID != commandID || a.answer == nil {
		return
	}
	select {
	case a.answer <- approved:
	default:
	}
}

func (a *agentRunApproval) wait(ctx context.Context, command agent.CommandProposal, notify func() error) (bool, error) {
	a.mu.Lock()
	a.commandID, a.answer = command.ID, make(chan bool, 1)
	answer := a.answer
	a.mu.Unlock()
	defer func() { a.mu.Lock(); a.commandID, a.answer = "", nil; a.mu.Unlock() }()
	if err := notify(); err != nil {
		return false, err
	}
	select {
	case allowed := <-answer:
		return allowed, nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

func (a *API) runAgentWSRun(ctx context.Context, userID, hostID string, input agentWSRequest, approval *agentRunApproval, writeEvent func(agentWSEvent) error) {
	fail := func(code, message string) {
		_ = writeEvent(agentWSEvent{Type: "error", RequestID: input.RequestID, Kind: "run", Code: code, Message: message})
	}
	status := a.agents.Status(userID, hostID)
	if status.State != "connected" {
		fail("agent_not_connected", "请先连接 Agent SSH 通道")
		return
	}
	if len(input.Goal) > 32000 {
		fail("invalid_request", "任务目标内容过长")
		return
	}
	permission := input.Permission
	if permission == "" {
		permission = "dangerous"
	}
	if permission != "always" && permission != "dangerous" && permission != "all" {
		fail("invalid_request", "命令权限等级无效")
		return
	}
	// One active loop per user's host. Different sockets must not race their
	// command chains; no worker queue is created for a competing request.
	value, _ := a.sessionAgentLocks.LoadOrStore("agent-run:"+userID+":"+hostID, new(sync.Mutex))
	lock := value.(*sync.Mutex)
	if !lock.TryLock() {
		fail("agent_busy", "当前主机已有 Agent 任务在执行，请先停止或等待完成")
		return
	}
	defer lock.Unlock()
	hostContext, options, summary := a.agentChatContext(ctx, userID, hostID, status, agentChatInput{
		Messages: input.Messages, Model: input.Model, ReasoningEffort: input.ReasoningEffort,
		Backend: input.Backend, ConversationID: input.ConversationID, SessionID: input.SessionID,
	})
	options.TaskGoal = input.Goal
	emit := func(event agent.RunEvent) error {
		if event.Response != nil {
			event.Response.Context = &summary
		}
		return writeEvent(agentWSEvent{Type: "task", RequestID: input.RequestID, Kind: "run", Task: &event})
	}
	result, err := agent.Run(ctx, input.Messages, options, permission, agent.RunDependencies{
		Chat: func(ctx context.Context, history []agent.ChatMessage, options agent.ChatOptions, delta func(string) error) (agent.ChatResponse, error) {
			return a.agents.ChatStream(ctx, history, hostContext, delta, options)
		},
		Command: func(ctx context.Context, command string, delta func(string) error) agent.RunCommandResult {
			output, err := a.agents.CommandStream(ctx, userID, hostID, command, delta)
			result := agent.RunCommandResult{Output: output, Success: err == nil, Confirmed: err == nil}
			if err != nil {
				result.Error = err.Error()
				var exit *ssh.ExitError
				result.Confirmed = errors.As(err, &exit)
			}
			return result
		},
		Approve: func(ctx context.Context, command agent.CommandProposal) (bool, error) {
			return approval.wait(ctx, command, func() error {
				return emit(agent.RunEvent{Type: "approval", State: "awaiting_approval", Command: &command})
			})
		},
		Emit: emit,
	})
	if err != nil {
		if ctx.Err() == nil {
			fail("agent_run_failed", err.Error())
		}
		return
	}
	_ = writeEvent(agentWSEvent{Type: "done", RequestID: input.RequestID, Kind: "run", Run: &result})
}
