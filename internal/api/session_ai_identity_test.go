package api

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAIStatusProbeReadsCurrentSessionAndDismissesPopup(t *testing.T) {
	const a = "019fc7dd-11c8-7f11-a2e0-35c06c732cc5"
	const b = "01a11feb-e538-7292-aab0-98bf544f8325"
	for _, tc := range []struct{ cli, id string }{{"codex", a}, {"codex", b}, {"claude", a}} {
		t.Run(tc.cli+tc.id, func(t *testing.T) {
			var written strings.Builder
			capture := func() (string, error) {
				if tc.cli == "claude" {
					return "Settings  Status   Config\nSession ID: " + tc.id, nil
				}
				if strings.Contains(written.String(), "\x1b[C\x1b[C") {
					return ">_ Session status\nOverview Configuration Session\nSession: " + tc.id, nil
				}
				return ">_ Session status\nOverview Configuration Session\nModel: GPT", nil
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			id, err := runAIStatusIdentityProbe(ctx, tc.cli, capture, func(p []byte) error { written.Write(p); return nil })
			if err != nil || id != tc.id {
				t.Fatalf("id=%q err=%v", id, err)
			}
			if !strings.HasPrefix(written.String(), "/status\r") || !strings.HasSuffix(written.String(), "\x1b") {
				t.Fatalf("incomplete status transaction: %q", written.String())
			}
		})
	}
}

func TestAIStatusDoesNotTreatDraftOrPermissionDialogAsEmpty(t *testing.T) {
	for _, tc := range []struct {
		cli, screen string
		empty       bool
	}{
		{"codex", "reply\n› Ask Codex to do anything\n─\nGPT", true},
		{"codex", "reply\n› my unsent draft\n─\nGPT", false},
		{"codex", "Working • esc to interrupt\n› Ask Codex to do anything", false},
		{"codex", "Allow command?\nYes\nNo", false},
		{"claude", "done\n❯\u00a0\n────\nauto mode", true},
		{"claude", "done\n❯ keep my draft", false},
		{"claude", "❯\nEsc to cancel", false},
	} {
		if got := aiStatusComposerEmpty(tc.screen, tc.cli); got != tc.empty {
			t.Fatalf("%s %q empty=%v", tc.cli, tc.screen, got)
		}
	}
	if got := aiStatusIdentity("Session: 019fc7dd-11c8-7f11-a2e0-35c06c732cc5\nSession: 01a11feb-e538-7292-aab0-98bf544f8325"); got != "" {
		t.Fatalf("ambiguous status: %q", got)
	}
}

func TestAIStatusProbeClosesOwnPopupOnFailure(t *testing.T) {
	calls := 0
	var keys strings.Builder
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err := runAIStatusIdentityProbe(ctx, "codex", func() (string, error) {
		calls++
		if calls == 1 {
			return ">_ Session status\nOverview Configuration Session", nil
		}
		return "", errors.New("capture failed")
	}, func(p []byte) error { keys.Write(p); return nil })
	if err == nil || !strings.HasSuffix(keys.String(), "\x1b") {
		t.Fatalf("err=%v keys=%q", err, keys.String())
	}
}

func TestClaudeRegistryBindsServerProcessInCurrentTTY(t *testing.T) {
	client, home := transcriptTestClient(t)
	proc := filepath.Join(home, "proc")
	writeProcFixture(t, proc, "101", "terminal-a", "101", "11", "101", "")
	writeProcFixture(t, proc, "201", "terminal-b", "201", "12", "201", "")
	// Claude's server is a different process group from the foreground TUI.
	writeProcFixture(t, proc, "102", "terminal-a", "102", "11", "101", "")
	writeProcFixture(t, proc, "202", "terminal-b", "202", "12", "201", "")
	dir := filepath.Join(home, ".claude/sessions")
	if e := os.MkdirAll(dir, 0700); e != nil {
		t.Fatal(e)
	}
	const a = "019fc7dd-11c8-7f11-a2e0-35c06c732cc5"
	const b = "01a11feb-e538-7292-aab0-98bf544f8325"
	for name, body := range map[string]string{
		"102.json":   `{"pid":102,"procStart":"12345","sessionId":"` + a + `","cwd":"/project"}`,
		"202.json":   `{"pid":202,"procStart":"12345","sessionId":"` + b + `","cwd":"/project"}`,
		"stale.json": `{"pid":102,"procStart":"999","sessionId":"` + b + `","cwd":"/project"}`,
	} {
		if e := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); e != nil {
			t.Fatal(e)
		}
	}
	for _, tc := range []struct{ pane, want string }{{"101", a}, {"201", b}, {"101", a}} {
		got, e := claudeRegisteredIdentity(client, proc, home, tc.pane, "/project")
		if e != nil || got != tc.want {
			t.Fatalf("pane=%s got=%s err=%v", tc.pane, got, e)
		}
	}
}

func TestAITranscriptRuntimeIdentityOverridesOriginalResume(t *testing.T) {
	client, home := transcriptTestClient(t)
	old := writeTranscriptFixture(t, home, "codex", "original", time.Now().Add(-time.Hour))
	current := writeTranscriptFixture(t, home, "codex", "after-new", time.Now())
	_, selected, _, err := readAICLITranscript(context.Background(), client, "codex", "/project", t.Name(), filepath.Base(old), []string{"codex resume original"}, current)
	if err != nil || selected != current {
		t.Fatalf("original argv overrode runtime identity: selected=%q err=%v", selected, err)
	}
}
