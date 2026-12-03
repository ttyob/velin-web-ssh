package terminal

import (
	"strings"
	"testing"

	"github.com/ttyob/velin-web-ssh/internal/store"
)

func TestWindowsShellCommand(t *testing.T) {
	cases := []struct {
		name    string
		shell   string
		dir     string
		want    []string
		wantDir string
	}{
		{name: "server default without directory", shell: "", dir: ""},
		{name: "powershell reports directory and keeps interactive prompt", shell: "powershell", dir: "C:\\Users\\Administrator", want: []string{"powershell.exe -NoLogo -NoExit -Command", "function global:prompt", "]7;", "Set-Location -LiteralPath 'C:\\Users\\Administrator'"}, wantDir: "C:\\Users\\Administrator"},
		{name: "powershell escapes single quotes", shell: "pwsh", dir: "C:\\O'Brien", want: []string{"pwsh.exe -NoLogo -NoExit -Command", "C:\\O''Brien"}},
		{name: "cmd without directory", shell: "cmd", dir: "", want: []string{"cmd.exe /K", "chcp 65001>nul", "prompt $E]7;file:///$P"}},
		{name: "cmd quotes spaced directory", shell: "cmd", dir: "C:\\Program Files", want: []string{"cd /d \"C:\\Program Files\""}},
		{name: "default shell falls back to cmd for a directory", shell: "", dir: "C:\\Temp", want: []string{"cmd.exe /K", "cd /d C:\\Temp"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			command, directory := windowsShellCommand(tc.shell, tc.dir)
			if tc.want == nil {
				if command != "" {
					t.Fatalf("command=%q want empty", command)
				}
				return
			}
			for _, fragment := range tc.want {
				if !strings.Contains(command, fragment) {
					t.Fatalf("command=%q missing %q", command, fragment)
				}
			}
			if tc.wantDir != "" && directory != tc.wantDir {
				t.Fatalf("directory=%q want %q", directory, tc.wantDir)
			}
		})
	}
}

func TestSessionModeForHostWindows(t *testing.T) {
	host := store.Host{Platform: "windows", SessionMode: "tmux"}
	if mode := sessionModeForHost("tmux", host.SessionMode, host); mode != "normal" {
		t.Fatalf("windows mode=%q want normal", mode)
	}
	linux := store.Host{Platform: "linux", SessionMode: "tmux"}
	if mode := sessionModeForHost("", linux.SessionMode, linux); mode != "tmux" {
		t.Fatalf("linux mode=%q want tmux", mode)
	}
}

func TestWindowsPath(t *testing.T) {
	if got := windowsPath("C:\\Users\\dev\\"); got != "/C:/Users/dev/" {
		t.Fatalf("windowsPath=%q", got)
	}
}
