//go:build linux || darwin || freebsd || openbsd

package terminal

import (
	"os"
	"os/exec"
	"sync"
	"syscall"

	"github.com/creack/pty"
)

type unixLocalProcess struct {
	*os.File
	command *exec.Cmd
	once    sync.Once
}

func startLocalProcess(shell string, args []string, directory string) (localProcess, error) {
	cmd := exec.Command(shell, args...)
	cmd.Dir = directory
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor")
	file, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: 24, Cols: 80})
	if err != nil {
		return nil, err
	}
	p := &unixLocalProcess{File: file, command: cmd}
	return p, nil
}
func (p *unixLocalProcess) Resize(rows, cols int) error {
	return pty.Setsize(p.File, &pty.Winsize{Rows: uint16(rows), Cols: uint16(cols)})
}
func (p *unixLocalProcess) Close() error {
	p.once.Do(func() {
		_ = syscall.Kill(-p.command.Process.Pid, syscall.SIGHUP)
		_ = syscall.Kill(-p.command.Process.Pid, syscall.SIGKILL)
		_ = p.File.Close()
		go func() { _ = p.command.Wait() }()
	})
	return nil
}
