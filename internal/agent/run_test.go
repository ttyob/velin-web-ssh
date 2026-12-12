package agent

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

func TestRunContinuesNarrationSerialCommandsAndVerifiesCompletion(t *testing.T) {
	calls, executed := 0, []string{}
	var seenGoals []string
	deps := RunDependencies{
		Chat: func(ctx context.Context, history []ChatMessage, options ChatOptions, delta func(string) error) (ChatResponse, error) {
			calls++
			seenGoals = append(seenGoals, options.TaskGoal)
			switch calls {
			case 1:
				return ChatResponse{Message: "先检查，再验证"}, nil
			case 2:
				return ChatResponse{Commands: []CommandProposal{{ID: "same", Command: "printf first"}, {ID: "same", Command: "printf second"}}}, nil
			case 3:
				if !strings.Contains(history[len(history)-1].Content, "second result") {
					t.Fatalf("missing result: %+v", history)
				}
				return ChatResponse{Commands: []CommandProposal{{Command: "printf verify"}}}, nil
			default:
				return ChatResponse{Task: &TaskDecision{State: "completed", Message: "已完成", Verification: "三条命令返回预期结果"}}, nil
			}
		},
		Command: func(ctx context.Context, command string, delta func(string) error) RunCommandResult {
			executed = append(executed, command)
			return RunCommandResult{Output: strings.TrimPrefix(command, "printf ") + " result", Success: true, Confirmed: true}
		},
	}
	result, err := Run(context.Background(), []ChatMessage{{Role: "user", Content: "检查并验证"}}, ChatOptions{}, "all", deps)
	if err != nil || result.State != "completed" || len(executed) != 3 || calls != 4 {
		t.Fatalf("result=%+v err=%v calls=%d executed=%v", result, err, calls, executed)
	}
	for _, goal := range seenGoals {
		if goal != "检查并验证" {
			t.Fatalf("goal lost: %q", goal)
		}
	}
}

func TestRunApprovalPolicyIsEnforcedAndDenialIsNotExecuted(t *testing.T) {
	for _, policy := range []string{"always", "dangerous", "all"} {
		t.Run(policy, func(t *testing.T) {
			calls, approvals, executions := 0, 0, 0
			deps := RunDependencies{
				Chat: func(context.Context, []ChatMessage, ChatOptions, func(string) error) (ChatResponse, error) {
					calls++
					if calls == 1 {
						return ChatResponse{Commands: []CommandProposal{{Command: "echo value > file", RequiresApproval: false}}}, nil
					}
					return ChatResponse{Task: &TaskDecision{State: "waiting_input", Message: "用户拒绝，需要补充要求"}}, nil
				},
				Approve: func(context.Context, CommandProposal) (bool, error) { approvals++; return false, nil },
				Command: func(context.Context, string, func(string) error) RunCommandResult {
					executions++
					return RunCommandResult{Success: true, Confirmed: true}
				},
			}
			result, err := Run(context.Background(), []ChatMessage{{Role: "user", Content: "write file"}}, ChatOptions{}, policy, deps)
			if err != nil || result.State != "waiting_input" {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			if policy == "all" {
				if approvals != 0 || executions != 1 {
					t.Fatalf("approvals=%d executions=%d", approvals, executions)
				}
			} else if approvals != 1 || executions != 0 {
				t.Fatalf("approvals=%d executions=%d", approvals, executions)
			}
		})
	}
}

func TestRunUnknownCommandOutcomeStopsWithoutReexecution(t *testing.T) {
	calls, executions := 0, 0
	result, err := Run(context.Background(), []ChatMessage{{Role: "user", Content: "deploy"}}, ChatOptions{}, "all", RunDependencies{
		Chat: func(context.Context, []ChatMessage, ChatOptions, func(string) error) (ChatResponse, error) {
			calls++
			return ChatResponse{Commands: []CommandProposal{{Command: "deploy"}, {Command: "restart"}}}, nil
		},
		Command: func(context.Context, string, func(string) error) RunCommandResult {
			executions++
			return RunCommandResult{Output: "started", Error: "SSH disconnected", Confirmed: false}
		},
	})
	if err != nil || result.State != "needs_check" || executions != 1 || calls != 1 {
		t.Fatalf("result=%+v err=%v executions=%d calls=%d", result, err, executions, calls)
	}
}

func TestRunRetriesModelOnlyAndContinuesKnownCommandFailure(t *testing.T) {
	calls, executions := 0, 0
	result, err := Run(context.Background(), []ChatMessage{{Role: "user", Content: "fix"}}, ChatOptions{}, "all", RunDependencies{
		RetryDelay: time.Nanosecond,
		Chat: func(ctx context.Context, history []ChatMessage, options ChatOptions, delta func(string) error) (ChatResponse, error) {
			calls++
			switch calls {
			case 1:
				return ChatResponse{}, io.ErrUnexpectedEOF
			case 2:
				return ChatResponse{Commands: []CommandProposal{{Command: "check"}}}, nil
			default:
				if !strings.Contains(history[len(history)-1].Content, "success=false confirmed=true") {
					t.Fatal("known command failure not reported")
				}
				return ChatResponse{Task: &TaskDecision{State: "completed", Message: "已检查", Verification: "检查返回退出码 1，已报告问题"}}, nil
			}
		},
		Command: func(context.Context, string, func(string) error) RunCommandResult {
			executions++
			return RunCommandResult{Confirmed: true, Error: "exit status 1"}
		},
	})
	if err != nil || result.State != "completed" || calls != 3 || executions != 1 {
		t.Fatalf("result=%+v err=%v calls=%d executions=%d", result, err, calls, executions)
	}
}

func TestRunNoProgressAndPermanentErrorsAreExplicit(t *testing.T) {
	for _, bad := range []bool{false, true} {
		calls := 0
		result, err := Run(context.Background(), []ChatMessage{{Role: "user", Content: "task"}}, ChatOptions{}, "all", RunDependencies{
			Chat: func(context.Context, []ChatMessage, ChatOptions, func(string) error) (ChatResponse, error) {
				calls++
				if bad {
					return ChatResponse{}, errors.New("invalid API key")
				}
				return ChatResponse{Message: "我接下来会执行"}, nil
			},
		})
		want, n := "blocked", 3
		if bad {
			want, n = "failed", 1
		}
		if err != nil || result.State != want || calls != n {
			t.Fatalf("result=%+v err=%v calls=%d", result, err, calls)
		}
	}
}

func TestRunCancelWhileAwaitingApprovalNeverExecutes(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result, err := Run(ctx, []ChatMessage{{Role: "user", Content: "task"}}, ChatOptions{}, "always", RunDependencies{
		Chat: func(context.Context, []ChatMessage, ChatOptions, func(string) error) (ChatResponse, error) {
			return ChatResponse{Commands: []CommandProposal{{Command: "pwd"}}}, nil
		},
		Approve: func(ctx context.Context, command CommandProposal) (bool, error) { cancel(); return false, ctx.Err() },
		Command: func(context.Context, string, func(string) error) RunCommandResult {
			t.Fatal("executed after cancellation")
			return RunCommandResult{}
		},
	})
	if err != nil || result.State != "stopped" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestRunRetainsOriginalGoalWhenUserSuppliesRequestedInformation(t *testing.T) {
	result, err := Run(context.Background(), []ChatMessage{{Role: "user", Content: "8080"}}, ChatOptions{TaskGoal: "配置网站并验证；用户补充端口 8080"}, "all", RunDependencies{
		Chat: func(ctx context.Context, history []ChatMessage, options ChatOptions, delta func(string) error) (ChatResponse, error) {
			if !strings.Contains(options.TaskGoal, "配置网站并验证") {
				t.Fatalf("original goal lost: %q", options.TaskGoal)
			}
			return ChatResponse{Task: &TaskDecision{State: "waiting_input", Message: "请提供域名"}}, nil
		},
	})
	if err != nil || result.State != "waiting_input" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}

func TestRunCancelAtApprovalBoundaryDoesNotStartCommand(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result, err := Run(ctx, []ChatMessage{{Role: "user", Content: "task"}}, ChatOptions{}, "always", RunDependencies{
		Chat: func(context.Context, []ChatMessage, ChatOptions, func(string) error) (ChatResponse, error) {
			return ChatResponse{Commands: []CommandProposal{{Command: "pwd"}}}, nil
		},
		Approve: func(context.Context, CommandProposal) (bool, error) { cancel(); return true, nil },
		Command: func(context.Context, string, func(string) error) RunCommandResult {
			t.Fatal("started command after cancellation")
			return RunCommandResult{}
		},
	})
	if err != nil || result.State != "stopped" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
