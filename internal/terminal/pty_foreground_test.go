package terminal

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

func TestNormalShellForegroundCommandInRealPTY(t *testing.T) {
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		t.Skip("foreground process inspection requires /proc")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is unavailable")
	}
	id := "velin-pty-foreground-" + time.Now().Format("150405.000000000")
	directory := t.TempDir()
	command := exec.Command("bash", "--noprofile", "--norc", "-i")
	command.Env = append(os.Environ(), "VELIN_SESSION_ID="+id)
	terminal, err := pty.Start(command)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = command.Process.Kill()
		_ = terminal.Close()
		_, _ = command.Process.Wait()
	})
	_, _ = terminal.Write([]byte("cd " + shellQuote(directory) + "\nexport VELIN_PTY_VALUE=kept\n"))
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		output, _, inspectErr := bridgeCommand(ctx, bridgeSSHPeer(t), normalShellForegroundCommand(id))
		cancel()
		if inspectErr == nil && strings.Contains(strings.ToLower(strings.TrimSpace(string(output))), "bash") {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("foreground shell was not detected")
}
