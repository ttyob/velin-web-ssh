package api

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/ttyob/jeex-terminal/internal/terminal"
)

func TestSessionAgentProtocolInRealPTY(t *testing.T) {
	if _, err := os.Stat("/proc/self/stat"); err != nil {
		t.Skip("test requires /proc")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash is unavailable")
	}
	directory := t.TempDir()
	protocolDirectory := t.TempDir()
	command := exec.Command("bash", "--noprofile", "--norc", "--noediting", "-i")
	terminalFile, err := pty.Start(command)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = command.Process.Kill()
		_ = terminalFile.Close()
		_, _ = command.Process.Wait()
	})

	var mu sync.Mutex
	var raw, visible strings.Builder
	var redactor *terminal.AgentOutputFilter
	done := make(chan struct{})
	go func() {
		defer close(done)
		buffer := make([]byte, 4096)
		for {
			n, readErr := terminalFile.Read(buffer)
			if n > 0 {
				mu.Lock()
				chunk := append([]byte(nil), buffer[:n]...)
				raw.Write(chunk)
				if redactor != nil {
					visible.Write(redactor.Filter(chunk))
				}
				mu.Unlock()
			}
			if readErr != nil {
				return
			}
		}
	}()
	// A first harmless interaction ensures the interactive shell has consumed
	// its startup files before the protocol writes begin.
	warmupMarker := "__JEEX_AGENT_WARMUP_" + randomProtocolHex(t, 12) + "__"
	if _, err = terminalFile.Write([]byte("printf '" + warmupMarker + "\\n'\r")); err != nil {
		t.Fatal(err)
	}
	waitProtocolText(t, &mu, &raw, warmupMarker, 5*time.Second)

	run := func(line string, wantCode int) string {
		t.Helper()
		token := randomProtocolHex(t, 24)
		marker := "JEEX_AGENT_" + token
		begin, end := "__"+marker+"_BEGIN__", "__"+marker+"_END__"
		path := filepath.Join(protocolDirectory, ".jeex-terminal-agent-"+token+".sh")
		formattedOutput := fmt.Sprintf("%s:%%s\n; printf '__%s_DONE__\\n'", end, marker)
		source := fmt.Sprintf("source %s; __jeex_terminal_agent_status=$?; printf %s \"$__jeex_terminal_agent_status\"; unset __jeex_terminal_agent_status; rm -f -- %s", shellQuote(path), shellQuote(formattedOutput), shellQuote(path))
		redactorSource := "source " + shellQuote(path)
		script := fmt.Sprintf("printf '__%s_BEGIN__\\n'; %s\n__jeex_terminal_agent_status=$?; printf %s \"$__jeex_terminal_agent_status\"; unset __jeex_terminal_agent_status", marker, line, shellQuote(formattedOutput))
		data := base64.StdEncoding.EncodeToString([]byte(script))
		upload := fmt.Sprintf("printf %%s %s | base64 -d > %s", shellQuote(data), shellQuote(path))
		wantScript := []byte(script)

		mu.Lock()
		redactor = terminal.NewAgentOutputFilter(terminal.NewAgentCommandProtocol(redactorSource, line, begin, end, "__"+marker+"_DONE__"))
		raw.Reset()
		visible.Reset()
		mu.Unlock()
		if _, writeErr := terminalFile.Write([]byte(upload + "\r")); writeErr != nil {
			t.Fatal(writeErr)
		}
		waitForProtocolFile(t, path, wantScript, 5*time.Second)
		if _, writeErr := terminalFile.Write([]byte(source + "\r")); writeErr != nil {
			t.Fatal(writeErr)
		}
		waitProtocolText(t, &mu, &raw, end+":"+fmt.Sprint(wantCode), 10*time.Second)
		time.Sleep(30 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		if text := visible.String(); strings.Contains(text, "base64 -d") || strings.Contains(text, "source "+shellQuote(path)) || strings.Contains(text, marker) {
			t.Fatalf("protocol leaked: %q", text)
		}
		if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
			t.Fatalf("temporary script still exists after command: %v", statErr)
		}
		return visible.String()
	}

	first := run("cd "+shellQuote(directory)+"; export JEEX_AGENT_VALUE=kept; pwd", 0)
	if !strings.Contains(first, directory) {
		t.Fatalf("first command lost cwd: %q", first)
	}
	second := run(`printf 'cwd=%s env=%s\n' "$PWD" "$JEEX_AGENT_VALUE"`, 0)
	if !strings.Contains(second, "cwd="+directory+" env=kept") {
		t.Fatalf("state was lost: %q", second)
	}
	large := run(`printf 'start\n'; seq 1 240; printf 'end\n'; false`, 1)
	if !strings.Contains(large, "start") || !strings.Contains(large, "240") || !strings.Contains(large, "end") {
		t.Fatalf("large output missing: %q", large)
	}

	_, _ = terminalFile.Write([]byte("exit\r"))
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("PTY reader did not stop")
	}
}

func waitProtocolText(t *testing.T, mu *sync.Mutex, value *strings.Builder, substring string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		mu.Lock()
		found := strings.Contains(value.String(), substring)
		mu.Unlock()
		if found {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	captured := value.String()
	mu.Unlock()
	t.Fatalf("%q not found in %q", substring, captured)
}

func waitForProtocolFile(t *testing.T, path string, want []byte, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if got, err := os.ReadFile(path); err == nil && string(got) == string(want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("temporary protocol file was not created: %s", path)
}

func randomProtocolHex(t *testing.T, size int) string {
	t.Helper()
	value := make([]byte, size)
	if _, err := rand.Read(value); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(value)
}
