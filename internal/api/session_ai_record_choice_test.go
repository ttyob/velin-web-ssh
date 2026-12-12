package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestCodexCandidateSSHPageIsNotTruncatedAt4KiB(t *testing.T) {
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	config := &ssh.ServerConfig{NoClientAuth: true}
	config.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	items := []map[string]any{}
	for i := 0; i < 30; i++ {
		id := fmt.Sprintf("thread-%03d", i)
		items = append(items, map[string]any{"id": id, "path": "/root/.codex/sessions/rollout-" + id + ".jsonl", "title": strings.Repeat("title ", 32), "updatedAt": 100})
	}
	payload, _ := json.Marshal(map[string]any{"items": items, "next": ""})
	if len(payload) <= 4096 {
		t.Fatal("fixture must exceed SSH command tail")
	}
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr != nil {
			return
		}
		defer conn.Close()
		server, channels, requests, handshakeErr := ssh.NewServerConn(conn, config)
		if handshakeErr != nil {
			return
		}
		defer server.Close()
		go ssh.DiscardRequests(requests)
		for incoming := range channels {
			channel, requests, acceptErr := incoming.Accept()
			if acceptErr != nil {
				return
			}
			for req := range requests {
				if req.Type == "exec" {
					_ = req.Reply(true, nil)
					_, _ = io.WriteString(channel, string(payload)+"\n")
					_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
					_ = channel.Close()
					break
				} else {
					_ = req.Reply(false, nil)
				}
			}
		}
	}()
	client, err := ssh.Dial("tcp", listener.Addr().String(), &ssh.ClientConfig{User: "test", HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	page, err := queryCodexRecordCandidates(ctx, client, "/root", "/same", "", "", "")
	if err != nil || len(page.Items) != 30 {
		t.Fatalf("large SSH page was truncated: count=%d err=%v", len(page.Items), err)
	}
}

func TestManualCodexRecordsDistinguishSameDirectoryProcesses(t *testing.T) {
	client, home := transcriptTestClient(t)
	proc := filepath.Join(home, "proc")
	a := writeTranscriptFixture(t, home, "codex", "a", time.Now())
	b := writeTranscriptFixture(t, home, "codex", "b", time.Now())
	writeProcFixture(t, proc, "101", "terminal-a", "101", "11", "101", "")
	writeProcFixture(t, proc, "202", "terminal-b", "202", "12", "202", "")
	keys := []string{}
	for i, terminal := range []string{"terminal-a", "terminal-b"} {
		want := []string{a, b}[i]
		selected, err := resolveAIProcessTranscriptChoosing(context.Background(), client, proc, home, terminal, "", "codex", "/project", func(key string) (string, error) { keys = append(keys, key); return want, nil })
		if err != nil || selected != want {
			t.Fatalf("terminal=%s selected=%s want=%s err=%v", terminal, selected, want, err)
		}
	}
	if keys[0] == keys[1] || keys[0] == "" {
		t.Fatalf("distinct processes shared identity: %v", keys)
	}
	// Reusing the same PID after restart must invalidate the saved choice.
	statPath := filepath.Join(proc, "101/stat")
	stat, err := os.ReadFile(statPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(statPath, []byte(strings.Replace(string(stat), "12345", "54321", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	newKey := ""
	_, err = resolveAIProcessTranscriptChoosing(context.Background(), client, proc, home, "terminal-a", "", "codex", "/project", func(key string) (string, error) { newKey = key; return "", errAIRecordChoiceRequired })
	if newKey == keys[0] || !errors.Is(err, errAIRecordChoiceRequired) {
		t.Fatalf("restarted process reused old choice: %s %v", newKey, err)
	}
	selected, err := resolveAIProcessTranscript(context.Background(), client, proc, home, "terminal-a", "", "codex", "/project")
	if selected != "" || !errors.Is(err, errAIRecordChoiceRequired) {
		t.Fatalf("ambiguous process silently selected: %s %v", selected, err)
	}
}

func TestCodexCandidateScriptFiltersAndPaginates(t *testing.T) {
	home := t.TempDir()
	setup := `import os,sqlite3,sys
root=os.path.join(sys.argv[1],'.codex');os.makedirs(root)
c=sqlite3.connect(os.path.join(root,'state_5.sqlite'))
c.execute('CREATE TABLE threads(id TEXT PRIMARY KEY,rollout_path TEXT,cwd TEXT,archived INTEGER,title TEXT,updated_at INTEGER)')
for i in range(36):
 c.execute('INSERT INTO threads VALUES (?,?,?,?,?,?)',(str(i),root+'/sessions/'+str(i)+'.jsonl','/same',0,'Thread '+str(i),100))
c.execute('INSERT INTO threads VALUES (?,?,?,?,?,?)',('other',root+'/sessions/other.jsonl','/other',0,'Other',200))
c.commit();c.close()`
	if out, err := exec.Command("python3", "-c", setup, home).CombinedOutput(); err != nil {
		t.Fatalf("seed: %s %v", out, err)
	}
	query := func(cursor, search string) struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
		Next string `json:"next"`
	} {
		t.Helper()
		args, _ := json.Marshal(map[string]string{"home": home, "cwd": "/same", "cursor": cursor, "query": search})
		out, err := exec.Command("python3", "-c", codexRecordCandidatesScript, string(args)).CombinedOutput()
		if err != nil {
			t.Fatalf("query: %s %v", out, err)
		}
		var page struct {
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
			Next string `json:"next"`
		}
		if err = json.Unmarshal(out, &page); err != nil {
			t.Fatal(err)
		}
		return page
	}
	first := query("", "")
	second := query(first.Next, "")
	if len(first.Items) != 30 || first.Next == "" || len(second.Items) != 6 || second.Next != "" {
		t.Fatalf("pagination: %d/%d", len(first.Items), len(second.Items))
	}
	seen := map[string]bool{}
	for _, page := range []struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
		Next string `json:"next"`
	}{first, second} {
		for _, item := range page.Items {
			if seen[item.ID] || item.ID == "other" {
				t.Fatalf("bad item %s", item.ID)
			}
			seen[item.ID] = true
		}
	}
	if got := query("", "' OR 1=1 --"); len(got.Items) != 0 {
		t.Fatal("search was interpreted as SQL")
	}
}
