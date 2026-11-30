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
	output, err := conn.run(ctx, "sh -c "+shellQuote(gitCommitContextScript)+" sh "+shellQuote(repository))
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

func compactGitCollectionError(value string) string {
	const maxBytes = 2048
	value = strings.TrimSpace(value)
	if len(value) <= maxBytes {
		return value
	}
	return strings.ToValidUTF8(value[:maxBytes], "�") + "…"
}
