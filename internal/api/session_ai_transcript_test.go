package api

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
)

func transcriptTestClient(t *testing.T) (*sftp.Client, string) {
	t.Helper()
	home := t.TempDir()
	left, right := net.Pipe()
	server, err := sftp.NewServer(right, sftp.WithServerWorkingDirectory(home))
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve()
	client, err := sftp.NewClientPipe(left, left)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close(); _ = server.Close() })
	return client, home
}

func writeTranscriptFixture(t *testing.T, home, cli, id string, modified time.Time) string {
	t.Helper()
	name := filepath.Join(home, ".codex/sessions/2026/12/03", "rollout-2026-12-03-"+id+".jsonl")
	content := fmt.Sprintf("{\"type\":\"session_meta\",\"payload\":{\"id\":%q,\"cwd\":\"/project\"}}\n{\"type\":\"event_msg\",\"payload\":{\"type\":\"task_complete\",\"turn_id\":%q,\"last_agent_message\":%q}}\n", id, id, id)
	if cli == "claude" {
		name = filepath.Join(home, ".claude/projects/project", id+".jsonl")
		content = fmt.Sprintf("{\"type\":\"assistant\",\"cwd\":\"/project\",\"sessionId\":%q,\"uuid\":%q,\"message\":{\"content\":%q}}\n", id, id, id)
	}
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(name, modified, modified); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestAITranscriptExplicitResumeOverridesCachedRecord(t *testing.T) {
	for _, cli := range []string{"codex", "claude"} {
		t.Run(cli, func(t *testing.T) {
			client, home := transcriptTestClient(t)
			old := writeTranscriptFixture(t, home, cli, "old-session", time.Now())
			wanted := writeTranscriptFixture(t, home, cli, "wanted-session", time.Now().Add(-time.Hour))
			scope := t.Name()
			if _, _, _, err := readAICLITranscript(context.Background(), client, cli, "/project", scope, filepath.Base(old), nil, old); err != nil {
				t.Fatal(err)
			}
			messages, selected, _, err := readAICLITranscript(context.Background(), client, cli, "/project", scope, filepath.Base(old), []string{cli + " --resume wanted-session"})
			if err != nil || selected != wanted || len(messages) != 1 || messages[0].Content != "wanted-session" {
				t.Fatalf("selected=%q messages=%+v err=%v", selected, messages, err)
			}
			// Changing the resumed CLI in the same terminal must also invalidate cache identity.
			_, selected, _, err = readAICLITranscript(context.Background(), client, cli, "/project", scope, "", []string{cli + " --resume old-session"})
			if err != nil || selected != old {
				t.Fatalf("changed resume selected=%q err=%v", selected, err)
			}
		})
	}
}

func TestAITranscriptExplicitIdentityBeyondLatestCandidates(t *testing.T) {
	client, home := transcriptTestClient(t)
	wanted := writeTranscriptFixture(t, home, "codex", "wanted-id", time.Now().Add(-time.Hour))
	for i := 0; i < 510; i++ {
		writeTranscriptFixture(t, home, "codex", fmt.Sprintf("newer-%03d", i), time.Now())
	}
	for _, request := range []struct {
		record string
		lines  []string
		live   string
	}{
		{lines: []string{"/usr/bin/codex resume wanted-id"}},
		{record: filepath.Base(wanted), live: wanted},
	} {
		_, selected, _, err := readAICLITranscript(context.Background(), client, "codex", "/project", t.Name(), request.record, request.lines, request.live)
		if err != nil || selected != wanted {
			t.Fatalf("selected=%q err=%v", selected, err)
		}
	}
}

func TestAITranscriptStrictIdentityNeverFallsBack(t *testing.T) {
	client, home := transcriptTestClient(t)
	other := writeTranscriptFixture(t, home, "codex", "other", time.Now())
	for _, request := range []struct {
		name, record, directory string
		lines                   []string
	}{
		{"missing resume", filepath.Base(other), "/project", []string{"codex resume missing"}},
		{"missing record", "missing.jsonl", "/project", nil},
		{"no identity", "", "/project", nil},
		{"client record is not identity", filepath.Base(other), "/project", nil},
		{"wrong directory", "", "/elsewhere", []string{"codex resume other"}},
	} {
		t.Run(request.name, func(t *testing.T) {
			messages, selected, _, err := readAICLITranscript(context.Background(), client, "codex", request.directory, t.Name(), request.record, request.lines)
			if err == nil || selected != "" || len(messages) != 0 {
				t.Fatalf("fell back to %q: %+v, %v", selected, messages, err)
			}
		})
	}
	// A plausible rollout suffix with different metadata must not spoof identity.
	spoof := filepath.Join(filepath.Dir(other), "rollout-spoof-wanted.jsonl")
	data, err := os.ReadFile(other)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(spoof, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, selected, _, err := readAICLITranscript(context.Background(), client, "codex", "/project", t.Name(), "", []string{"codex resume wanted"}); err == nil || selected != "" {
		t.Fatalf("accepted metadata mismatch: %q, %v", selected, err)
	}
}

func TestAITranscriptCachedIdentityIsRevalidated(t *testing.T) {
	client, home := transcriptTestClient(t)
	wanted := writeTranscriptFixture(t, home, "codex", "wanted", time.Now())
	_, selected, _, err := readAICLITranscript(context.Background(), client, "codex", "/project", t.Name(), "", []string{"codex resume wanted"})
	if err != nil || selected != wanted {
		t.Fatalf("warm cache: %q %v", selected, err)
	}
	// An unchanged cache binding is not evidence that the file still belongs
	// to that resume identity after external replacement.
	other := writeTranscriptFixture(t, home, "codex", "other", time.Now())
	data, err := os.ReadFile(other)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(wanted, data, 0600); err != nil {
		t.Fatal(err)
	}
	messages, selected, _, err := readAICLITranscript(context.Background(), client, "codex", "/project", t.Name(), "", []string{"codex resume wanted"})
	if err == nil || selected != "" || len(messages) > 0 {
		t.Fatalf("served overwritten cached identity: %q %+v %v", selected, messages, err)
	}
	// Nor may a cached result make an identity-free first lookup succeed.
	if _, selected, _, err = readAICLITranscript(context.Background(), client, "codex", "/project", t.Name(), "", nil); err == nil || selected != "" {
		t.Fatalf("identity-free lookup used cache: %q %v", selected, err)
	}
}

func writeProcFixture(t *testing.T, proc, pid, sessionID, group, tty, foreground, record string) {
	t.Helper()
	root := filepath.Join(proc, pid)
	if err := os.MkdirAll(filepath.Join(root, "fd"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "fdinfo"), 0700); err != nil {
		t.Fatal(err)
	}
	fields := []string{"S", "1", group, "1", tty, foreground, "0", "0", "0", "0", "0", "0", "0", "0", "0", "0", "0", "0", "0", "12345"}
	for name, content := range map[string]string{
		"stat":    pid + " (codex worker) " + strings.Join(fields, " "),
		"cmdline": "codex\x00", "environ": "VELIN_SESSION_ID=" + sessionID + "\x00",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("/project", filepath.Join(root, "cwd")); err != nil {
		t.Fatal(err)
	}
	if record != "" {
		if err := os.Symlink(record, filepath.Join(root, "fd/4")); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "fdinfo/4"), []byte("pos:\t0\nflags:\t0102001\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAITranscriptProcessFDOwnershipAndTerminalCacheIsolation(t *testing.T) {
	client, home := transcriptTestClient(t)
	proc := filepath.Join(home, "proc")
	a := writeTranscriptFixture(t, home, "codex", "terminal-a", time.Now().Add(-time.Hour))
	b := writeTranscriptFixture(t, home, "codex", "terminal-b", time.Now())
	writeProcFixture(t, proc, "101", "terminal-a", "101", "11", "101", a)
	writeProcFixture(t, proc, "102", "terminal-b", "102", "12", "102", b)
	// A background process in the same terminal must not supply a record.
	writeProcFixture(t, proc, "103", "terminal-a", "103", "11", "101", b)
	// A substring environment-marker match would incorrectly include this process.
	writeProcFixture(t, proc, "104", "terminal-a-extra", "104", "13", "104", b)
	for _, test := range []struct{ id, wanted string }{{"terminal-a", a}, {"terminal-b", b}, {"terminal-a", a}} {
		selected, err := resolveAIProcessTranscript(context.Background(), client, proc, home, test.id, "", "codex", "/project")
		if err != nil || selected != test.wanted {
			t.Fatalf("session %s selected=%q err=%v", test.id, selected, err)
		}
		messages, selected, _, err := readAICLITranscript(context.Background(), client, "codex", "/project", "user-host-"+test.id, filepath.Base(b), nil, selected)
		if err != nil || selected != test.wanted || len(messages) != 1 || messages[0].Content != test.id {
			t.Fatalf("session %s selected=%q messages=%+v err=%v", test.id, selected, messages, err)
		}
	}
	// Reusing one terminal for a new CLI record must override the client's old record.
	_, selected, _, err := readAICLITranscript(context.Background(), client, "codex", "/project", "user-host-terminal-a", filepath.Base(a), nil, b)
	if err != nil || selected != b {
		t.Fatalf("stale process binding: %q %v", selected, err)
	}
	// tmux scopes by pane's tty and foreground pgrp instead of inherited marker.
	selected, err = resolveAIProcessTranscript(context.Background(), client, proc, home, "tmux-session", "101", "codex", "/project")
	if err != nil || selected != a {
		t.Fatalf("tmux selected=%q err=%v", selected, err)
	}
	if err := os.Symlink(b, filepath.Join(proc, "101/fd/5")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proc, "101/fdinfo/5"), []byte("flags:\t0100002\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if selected, err = resolveAIProcessTranscript(context.Background(), client, proc, home, "terminal-a", "", "codex", "/project"); err == nil || selected != "" {
		t.Fatalf("ambiguous fd accepted: %q %v", selected, err)
	}
	if selected, err = resolveAIProcessTranscript(context.Background(), client, proc, home, "missing", "", "codex", "/project"); err == nil || selected != "" {
		t.Fatalf("missing identity accepted: %q %v", selected, err)
	}
}

func TestAITranscriptResumeArgumentForms(t *testing.T) {
	for _, command := range []string{"codex resume abc-123", "/bin/codex resume 'abc-123'", "codex --resume=abc-123", "claude -r abc-123", "claude --session-id abc-123"} {
		if got := resumeSessionID([]string{command}); got != "abc-123" {
			t.Errorf("%q: %q", command, got)
		}
	}
	for _, command := range []string{"codex resume --last", "claude --resume --verbose"} {
		if got := resumeSessionID([]string{command}); got != "" {
			t.Errorf("option treated as identity for %q: %q", command, got)
		}
	}
}

func TestAITranscriptResumeIdentityOnlyFromCLICommandPrefix(t *testing.T) {
	for _, command := range []string{
		"codex --model gpt-5 resume abc-123",
		"codex resume --model gpt-5 abc-123",
		"codex -c model=custom resume abc-123",
		"/usr/bin/node /usr/lib/node_modules/@openai/codex/bin/codex.js resume abc-123",
		"node /opt/node_modules/@anthropic-ai/claude-code/cli.js --resume abc-123",
		"codex\x00resume\x00abc-123\x00",
	} {
		if got := resumeSessionID([]string{command}); got != "abc-123" {
			t.Errorf("valid prefix %q: %q", command, got)
		}
	}
	for _, command := range []string{
		"wrapper --resume abc-123", "bash -c codex resume abc-123",
		"echo codex resume abc-123", "codex explain codex resume abc-123",
		`codex "explain codex resume abc-123"`,
		"codex -- explain --resume abc-123",
		"codex exec resume abc-123", "codex fork abc-123",
		"codex fork --last abc-123", "codex resume --last abc-123",
		"codex resume abc-123 --last", "codex resume abc-123 --continue",
		"codex resume abc-123 --fork", "codex resume abc-123 --fork-session",
		"codex resume abc-123 prompt --fork",
		"claude --resume abc-123 --fork-session", "claude -c --resume abc-123",
		"claude --continue --resume abc-123", "claude --resume abc-123 --resume-session-at turn",
		"claude explain --resume abc-123", "codex --unknown value resume abc-123",
		"node other.js --resume abc-123",
		"node other.js /opt/node_modules/@openai/codex/bin/codex.js resume abc-123",
		"node -e /opt/node_modules/@openai/codex/bin/codex.js resume abc-123",
	} {
		if got := resumeSessionID([]string{command}); got != "" {
			t.Errorf("unsafe identity from %q: %q", command, got)
		}
	}
	if got := resumeSessionID([]string{"wrapper --resume wrong", "codex resume abc-123"}, "codex"); got != "abc-123" {
		t.Fatalf("non-CLI polluted identity: %q", got)
	}
	for _, lines := range [][]string{
		{"codex resume abc-123", "claude --resume wrong"},
		{"codex resume abc-123", "codex resume other"},
		{"codex resume abc-123", "codex fork abc-123"},
		{"codex resume abc-123", "codex resume --last"},
	} {
		if got := resumeSessionID(lines, "codex"); got != "" {
			t.Errorf("conflicting foreground %q selected %q", lines, got)
		}
	}
}

func TestAITranscriptDynamicSelectionCannotPinParentOrClientRecord(t *testing.T) {
	client, home := transcriptTestClient(t)
	parent := writeTranscriptFixture(t, home, "codex", "parent", time.Now())
	child := writeTranscriptFixture(t, home, "codex", "child", time.Now())
	for _, command := range []string{"codex fork parent", "codex resume parent --last", "codex resume parent --fork", "wrapper --resume parent", "codex explain codex resume parent"} {
		if _, selected, _, err := readAICLITranscript(context.Background(), client, "codex", "/project", t.Name(), filepath.Base(parent), []string{command}); err == nil || selected != "" {
			t.Fatalf("%q accepted client/parent identity: %q %v", command, selected, err)
		}
		_, selected, _, err := readAICLITranscript(context.Background(), client, "codex", "/project", t.Name(), filepath.Base(parent), []string{command}, child)
		if err != nil || selected != child {
			t.Fatalf("%q rejected verified child: %q %v", command, selected, err)
		}
	}
}

func TestAITranscriptProcessFDRequiresWritableRecord(t *testing.T) {
	for _, flags := range []struct {
		name, info string
		writable   bool
	}{
		{"read only", "flags:\t0100000\n", false},
		{"read only append", "flags:\t0102000\n", false},
		{"write only", "flags:\t0102001\n", true},
		{"read write", "flags:\t0100002\n", true},
		{"missing flags", "pos:\t0\n", false},
		{"invalid octal", "flags:\t0999\n", false},
		{"invalid access mode", "flags:\t0100003\n", false},
	} {
		t.Run(flags.name, func(t *testing.T) {
			client, home := transcriptTestClient(t)
			record := writeTranscriptFixture(t, home, "codex", "session", time.Now())
			proc := filepath.Join(home, "proc")
			writeProcFixture(t, proc, "101", "terminal", "101", "11", "101", record)
			if err := os.WriteFile(filepath.Join(proc, "101/fdinfo/4"), []byte(flags.info), 0600); err != nil {
				t.Fatal(err)
			}
			selected, err := resolveAIProcessTranscript(context.Background(), client, proc, home, "terminal", "", "codex", "/project")
			if flags.writable {
				if err != nil || selected != record {
					t.Fatalf("writable record rejected: %q %v", selected, err)
				}
			} else if err == nil || selected != "" {
				t.Fatalf("unverified fd accepted: %q %v", selected, err)
			}
		})
	}
	client, home := transcriptTestClient(t)
	parent := writeTranscriptFixture(t, home, "codex", "parent", time.Now())
	child := writeTranscriptFixture(t, home, "codex", "child", time.Now())
	proc := filepath.Join(home, "proc")
	writeProcFixture(t, proc, "101", "terminal", "101", "11", "101", parent)
	if err := os.WriteFile(filepath.Join(proc, "101/fdinfo/4"), []byte("flags:\t0100000\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(child, filepath.Join(proc, "101/fd/5")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proc, "101/fdinfo/5"), []byte("flags:\t0102001\n"), 0600); err != nil {
		t.Fatal(err)
	}
	selected, err := resolveAIProcessTranscript(context.Background(), client, proc, home, "terminal", "", "codex", "/project")
	if err != nil || selected != child {
		t.Fatalf("read-only parent displaced child: %q %v", selected, err)
	}
	// An unrelated process mentioning codex in its arguments cannot own the FD.
	if err := os.WriteFile(filepath.Join(proc, "101/cmdline"), []byte("wrapper\x00codex\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	if selected, err = resolveAIProcessTranscript(context.Background(), client, proc, home, "terminal", "", "codex", "/project"); err == nil || selected != "" {
		t.Fatalf("wrapper accepted: %q %v", selected, err)
	}
	if err := os.WriteFile(filepath.Join(proc, "101/cmdline"), []byte("codex\x00"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(proc, "101/fdinfo/5")); err != nil {
		t.Fatal(err)
	}
	if selected, err = resolveAIProcessTranscript(context.Background(), client, proc, home, "terminal", "", "codex", "/project"); err == nil || selected != "" {
		t.Fatalf("missing fdinfo accepted: %q %v", selected, err)
	}
}
