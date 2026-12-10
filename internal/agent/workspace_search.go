package agent

import (
	"bufio"
	"context"
	"errors"
	"strings"

	"golang.org/x/crypto/ssh"
)

type searchDiagnostics struct{ data []byte }

func (b *searchDiagnostics) Write(p []byte) (int, error) {
	n := len(p)
	if left := 16384 - len(b.data); left > 0 {
		b.data = append(b.data, p[:min(left, n)]...)
	}
	return n, nil
}

// StreamWorkspaceSSH streams one remote process without buffering its output.
func StreamWorkspaceSSH(ctx context.Context, client *ssh.Client, command string, consume func([]byte) error) (string, error) {
	session, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()
	stdout, err := session.StdoutPipe()
	if err != nil {
		return "", err
	}
	diagnostic := &searchDiagnostics{}
	session.Stderr = diagnostic
	if err = session.Start(command); err != nil {
		return "", err
	}
	stop := context.AfterFunc(ctx, func() { _ = session.Signal(ssh.SIGKILL); _ = session.Close() })
	defer stop()
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 65536), 16<<20)
	var consumeErr error
	for scanner.Scan() {
		if consumeErr = consume(scanner.Bytes()); consumeErr != nil {
			_ = session.Signal(ssh.SIGKILL)
			_ = session.Close()
			break
		}
	}
	if scanner.Err() != nil {
		_ = session.Signal(ssh.SIGKILL)
		_ = session.Close()
	}
	waitErr := session.Wait()
	message := strings.TrimSpace(string(diagnostic.data))
	if ctx.Err() != nil {
		return message, ctx.Err()
	}
	if consumeErr != nil {
		return message, consumeErr
	}
	if scanner.Err() != nil {
		return message, errors.New("搜索输出单行超过 16 MiB 或连接中断，请缩小搜索范围")
	}
	// rg uses exit 1 to indicate a successful search without matches.
	var exit *ssh.ExitError
	if errors.As(waitErr, &exit) && exit.ExitStatus() == 1 {
		waitErr = nil
	}
	return message, waitErr
}
