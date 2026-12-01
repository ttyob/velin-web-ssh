package agent

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const GitCommitContextMaxBytes = 32 * 1024

//go:embed git_commit_context.sh
var gitCommitContextScript string

// GitCommitContext collects bounded final-worktree changes in one SSH channel.
// Limits apply on the host, before the SSH transport, not after receiving a diff.
// It never stages files, builds an index or reads additional original-code context.
func (m *Manager) GitCommitContext(ctx context.Context, userID, hostID, repository string) (string, int, error) {
	if strings.TrimSpace(repository) == "" || len(repository) > 4096 || strings.ContainsRune(repository, '\x00') {
		return "", 0, errors.New("invalid Git repository path")
	}
	conn, err := m.connection(userID, hostID)
	if err != nil {
		return "", 0, err
	}
	output, err := conn.run(ctx, "sh -c "+shellQuote(normalizeShellScript(gitCommitContextScript))+" sh "+shellQuote(repository))
	if err != nil {
		if ctx.Err() != nil {
			return "", len(output), ctx.Err()
		}
		message := strings.TrimSpace(output)
		if message == "" {
			return "", 0, fmt.Errorf("Git 变更采集失败：%w", err)
		}
		// Keep expected, actionable remote failures distinct from arbitrary
		// command errors while retaining bounded diagnostics for the latter.
		switch {
		case strings.Contains(message, "No pending changes."):
			return "", len(output), errors.New("没有可分析的 Git 变更")
		case strings.Contains(message, "Resolve merge conflicts before generating a commit message."):
			return "", len(output), errors.New("请先处理合并冲突，再生成提交说明")
		case strings.Contains(message, "Repository directory does not exist or is not accessible") ||
			strings.Contains(message, "Git repository root is not accessible"):
			return "", len(output), fmt.Errorf("Git 仓库路径不可访问，请检查路径和文件权限：%s", compactGitCollectionError(message))
		case strings.Contains(message, "Not a Git repository"):
			return "", len(output), fmt.Errorf("当前路径不是 Git 仓库：%s", compactGitCollectionError(message))
		case strings.Contains(message, "Permission denied") || strings.Contains(message, "permission denied"):
			return "", len(output), fmt.Errorf("读取 Git 仓库时权限不足，请检查目录、.git 和文件权限：%s", compactGitCollectionError(message))
		default:
			return "", len(output), fmt.Errorf("Git 变更采集失败：%s", compactGitCollectionError(message))
		}
	}
	if len(output) > GitCommitContextMaxBytes {
		return "", len(output), errors.New("Git context exceeded remote collection budget")
	}
	// A byte budget may cut a UTF-8 codepoint; model input must remain valid.
	content := strings.ToValidUTF8(output, "�")
	for len(content) > GitCommitContextMaxBytes {
		_, size := utf8.DecodeLastRuneInString(content)
		content = content[:len(content)-size]
	}
	return content, len(output), nil
}

// normalizeShellScript keeps embedded scripts valid when Windows source
// checkouts or older build artifacts contain CRLF or bare CR line endings.
// The remote host runs POSIX sh, which interprets a trailing CR as part of the
// command (for example, `set -eu\r`).
func normalizeShellScript(script string) string {
	if !strings.ContainsRune(script, '\r') {
		return script
	}
	script = strings.ReplaceAll(script, "\r\n", "\n")
	return strings.ReplaceAll(script, "\r", "\n")
}

func compactGitCollectionError(value string) string {
	const maxBytes = 2048
	value = strings.TrimSpace(value)
	if len(value) <= maxBytes {
		return value
	}
	return strings.ToValidUTF8(value[:maxBytes], "�") + "…"
}
