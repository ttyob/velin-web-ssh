package agent

import (
	"context"
	"errors"
	"strings"
)

const GitStatusMaxBytes = 8 << 20

// GitStatus returns complete porcelain status without the generic terminal
// output cap. Large repositories can therefore be represented accurately.
func (m *Manager) GitStatus(ctx context.Context, userID, hostID, repository string) (string, error) {
	repository = strings.TrimSpace(repository)
	if repository == "" || len(repository) > 4096 || strings.ContainsRune(repository, 0) {
		return "", errors.New("invalid Git repository path")
	}
	conn, err := m.connection(userID, hostID)
	if err != nil {
		return "", err
	}
	output, err := conn.run(ctx, "git -C "+shellQuote(repository)+" --no-optional-locks status --porcelain=v1 -z --branch --untracked-files=all")
	if err != nil {
		return "", err
	}
	if len(output) > GitStatusMaxBytes {
		return "", errors.New("Git 仓库变更状态超过 8 MiB，请按目录拆分仓库或使用终端处理")
	}
	return output, nil
}
