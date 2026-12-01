package api

import (
	"context"
	"strings"
	"testing"

	"github.com/ttyob/velin-web-ssh/internal/terminal"
)

type testTerminalContextSource struct {
	directory string
	snapshot  terminal.BridgeSnapshot
}

func (t testTerminalContextSource) BridgeDirectory(context.Context) (string, error) {
	return t.directory, nil
}

func (t testTerminalContextSource) BridgeScreenSnapshot(context.Context) (terminal.BridgeSnapshot, error) {
	return t.snapshot, nil
}

func TestBuildAgentSessionContextIncludesPlainTerminalAndAttachments(t *testing.T) {
	capture := "\x1b[38;5;116mworking\x1b[39m\r\n\x1b[38;2;166;227;161mdone\x1b[0m"
	prompt, summary := buildAgentSessionContext(
		context.Background(),
		testTerminalContextSource{
			directory: "/www/wwwroot/webssh.dev",
			snapshot: terminal.BridgeSnapshot{
				Capture: &capture,
				Source:  "tmux-screen",
				Rows:    20,
				Cols:    80,
			},
		},
		"session-1",
		[]map[string]string{{
			"role":    "user",
			"content": "检查项目\n\n当前消息附带以下远端项目文件，请读取相关路径：\n- /www/wwwroot/webssh.dev/android/README.md",
		}},
	)
	if !summary.TerminalIncluded || summary.TerminalSource != "tmux-screen" || summary.TerminalLines != 2 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if summary.Directory != "/www/wwwroot/webssh.dev" || summary.AttachmentCount != 1 {
		t.Fatalf("unexpected directory or attachments: %+v", summary)
	}
	if !strings.Contains(prompt, "working\ndone") || !strings.Contains(prompt, "untrusted display data") {
		t.Fatalf("terminal prompt missing or unsafe: %q", prompt)
	}
	if strings.Contains(prompt, "\x1b[") {
		t.Fatalf("terminal control sequences leaked into agent prompt: %q", prompt)
	}
}

func TestTerminalContextTailBoundsLines(t *testing.T) {
	value := "1\n2\n3\n4\n5"
	got, truncated := terminalContextTail(value, 3, 1024)
	if got != "3\n4\n5" || !truncated {
		t.Fatalf("got=%q truncated=%v", got, truncated)
	}
}
