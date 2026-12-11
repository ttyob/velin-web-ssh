package terminal

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/google/uuid"
	"github.com/ttyob/velin-web-ssh/internal/store"
)

// LocalHostID is reserved for processes running on this Jeex installation.
// Saved SSH hosts use UUIDs, so this never resolves to an SSH credential.
const LocalHostID = "local"

type localProcess interface {
	io.ReadWriteCloser
	Resize(rows, cols int) error
}

type LocalTerminalInfo struct {
	Available bool   `json:"available"`
	Platform  string `json:"platform"`
	Shell     string `json:"shell"`
	Directory string `json:"directory"`
	User      string `json:"user"`
	Container bool   `json:"container"`
	Reason    string `json:"reason,omitempty"`
}

func localShell(goos string, lookup func(string) (string, error), env func(string) string) (string, []string, error) {
	if goos == "windows" {
		for _, name := range []string{"pwsh.exe", "powershell.exe", "cmd.exe"} {
			if p, err := lookup(name); err == nil {
				if name == "cmd.exe" {
					return p, []string{"/Q", "/K", "chcp 65001>nul"}, nil
				}
				return p, []string{"-NoLogo", "-NoExit"}, nil
			}
		}
	} else if goos == "linux" || goos == "darwin" || goos == "freebsd" || goos == "openbsd" {
		candidates := []string{env("SHELL"), "bash", "sh"}
		for _, name := range candidates {
			if filepath.Base(name) == "nologin" || filepath.Base(name) == "false" {
				continue
			}
			if name != "" {
				if p, err := lookup(name); err == nil {
					return p, []string{"-l"}, nil
				}
			}
		}
	}
	return "", nil, fmt.Errorf("no supported local shell on %s", goos)
}

func LocalInfo() LocalTerminalInfo {
	shell, _, err := localShell(runtime.GOOS, exec.LookPath, os.Getenv)
	directory, dirErr := os.UserHomeDir()
	if dirErr != nil {
		directory, _ = os.Getwd()
	}
	name := os.Getenv("USERNAME")
	if u, e := user.Current(); e == nil {
		name = u.Username
	}
	_, dockerErr := os.Stat("/.dockerenv")
	_, podmanErr := os.Stat("/run/.containerenv")
	info := LocalTerminalInfo{Available: err == nil, Platform: runtime.GOOS, Shell: filepath.Base(shell), Directory: directory, User: name, Container: dockerErr == nil || podmanErr == nil}
	if err != nil {
		info.Reason = err.Error()
	}
	return info
}

func (m *Manager) CreateLocal(ctx context.Context, userID, name string) (store.TerminalSession, error) {
	if err := ctx.Err(); err != nil {
		return store.TerminalSession{}, err
	}
	shell, args, err := localShell(runtime.GOOS, exec.LookPath, os.Getenv)
	if err != nil {
		return store.TerminalSession{}, err
	}
	info := LocalInfo()
	process, err := startLocalProcess(shell, args, info.Directory)
	if err != nil {
		return store.TerminalSession{}, err
	}
	id := uuid.NewString()
	if strings.TrimSpace(name) == "" {
		name = "本地终端 · " + info.Shell
	}
	meta := store.TerminalSession{ID: id, UserID: userID, HostID: LocalHostID, Name: name, RemoteUser: info.User, SessionMode: "normal", Status: "attached"}
	if err = m.store.SaveTerminal(meta); err != nil {
		_ = process.Close()
		return meta, err
	}
	s := &Session{meta: meta, manager: m, local: process, platform: runtime.GOOS, startDir: info.Directory, stdin: process, subs: make(map[string]*terminalSubscriber), buffer: newRingBuffer(terminalOutputBufferMB << 20), streamID: uuid.NewString(), gridRows: 24, gridCols: 80}
	m.mu.Lock()
	m.sessions[id] = s
	m.mu.Unlock()
	go s.readLoop(process)
	return s.Meta(), nil
}

var errLocalSessionEnded = errors.New("本地终端进程已结束，请新建本地终端")
