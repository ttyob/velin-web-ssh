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

func TestPTYForegroundInspectionIgnoresBackgroundTTYProcess(t *testing.T) {
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		t.Skip("foreground process inspection requires /proc")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is unavailable")
	}
	id := "velin-pty-background-" + time.Now().Format("150405.000000000")
	command := exec.Command("bash", "--noprofile", "--norc", "-i")
	command.Env = append(os.Environ(), "VELIN_SESSION_ID="+id)
	terminal, err := pty.Start(command)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = terminal.Write([]byte("kill %1 2>/dev/null\nexit\n"))
		_ = command.Process.Kill()
		_ = terminal.Close()
		_, _ = command.Process.Wait()
	})
	// The background process shares the PTY but is not its foreground process
	// group. Only bash may be returned, which callers classify as ordinary shell.
	_, _ = terminal.Write([]byte("set -m\nbash -c 'exec -a codex sleep 30' &\n"))
	time.Sleep(150 * time.Millisecond)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		output, _, inspectErr := bridgeCommand(ctx, bridgeSSHPeer(t), foregroundInspectionForTest(id))
		cancel()
		if inspectErr == nil {
			text := strings.ToLower(string(output))
			if strings.Contains(text, "bash") {
				if strings.Contains(text, "codex") {
					t.Fatalf("background command leaked into foreground result: %s", output)
				}
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("foreground shell was not detected")
}

func TestPTYForegroundInspectionFindsForegroundCLIProcess(t *testing.T) {
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		t.Skip("foreground process inspection requires /proc")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is unavailable")
	}
	id := "velin-pty-child-" + time.Now().Format("150405.000000000")
	command := exec.Command("bash", "--noprofile", "--norc", "-i")
	command.Env = append(os.Environ(), "VELIN_SESSION_ID="+id)
	terminal, err := pty.Start(command)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = terminal.Write([]byte("\x03\nexit\n"))
		_ = command.Process.Kill()
		_ = terminal.Close()
		_, _ = command.Process.Wait()
	})
	_, _ = terminal.Write([]byte("bash -c 'exec -a codex sleep 30'\n"))
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		output, _, inspectErr := bridgeCommand(ctx, bridgeSSHPeer(t), foregroundInspectionForTest(id))
		cancel()
		if inspectErr == nil && strings.Contains(strings.ToLower(string(output)), "codex") {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("foreground codex process was not detected")
}

func foregroundInspectionForTest(id string) string {
	return "self=$$; shell=''; for e in /proc/[0-9]*/environ; do " +
		"grep -a -F -q -- VELIN_SESSION_ID=" + shellQuote(id) + " \"$e\" >/dev/null 2>&1 || continue; " +
		"p=${e#/proc/}; p=${p%/environ}; [ \"$p\" = \"$self\" ] && continue; shell=$p; break; done; root=$shell; " +
		foregroundCommandLinesScript(id, "")
}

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
