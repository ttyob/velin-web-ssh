package api

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestParseCodexSQLiteResult(t *testing.T) {
	home := "/root"
	valid := `{"path":"/root/.codex/sessions/2026/12/08/rollout-abc.jsonl","source":"logs_pid"}`
	if got, err := parseCodexSQLiteResult(valid, home); err != nil || got != "/root/.codex/sessions/2026/12/08/rollout-abc.jsonl" {
		t.Fatalf("got=%q err=%v", got, err)
	}
	if _, err := parseCodexSQLiteResult(`{"pending":true}`, home); !errors.Is(err, errAITranscriptPending) {
		t.Fatal(err)
	}
	for _, raw := range []string{
		`{"path":"/etc/passwd","source":"logs_pid"}`,
		`{"path":"/root/.codex/sessions/other.jsonl","source":"state_recent"}`,
		`{"path":"/root/.codex/sessions/other.jsonl","source":"state_updated_after_start"}`,
		`{"path":"/root/.codex/sessions/other.jsonl","source":"state_single"}`,
		`{"path":"/root/.codex/sessions/other.jsonl","source":"state_created_near_log"}`,
	} {
		if _, err := parseCodexSQLiteResult(raw, home); err == nil {
			t.Fatalf("unverified identity accepted: %s", raw)
		}
	}
}

func TestCodexSQLiteResolverRequiresProcessOwnership(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}
	home := filepath.Join(t.TempDir(), "home ?#")
	root := filepath.Join(home, ".codex")
	proc := filepath.Join(home, "proc")
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	a, b := filepath.Join(root, "sessions/a.jsonl"), filepath.Join(root, "sessions/b.jsonl")
	setup := `import os, sqlite3, sys
root, proc, a, b = sys.argv[1:]
os.makedirs(proc)
open(os.path.join(proc, 'stat'), 'w').write('btime 1000\n')
for pid in ['4242', '5353', '5354', '4243', '4244']:
    os.makedirs(os.path.join(proc, pid))
    fields = ['S'] + ['0'] * 18 + ['100']
    open(os.path.join(proc, pid, 'stat'), 'w').write(pid + ' (codex worker) ' + ' '.join(fields))
s = sqlite3.connect(os.path.join(root, 'state_5.sqlite'))
s.execute('CREATE TABLE threads (id TEXT PRIMARY KEY, rollout_path TEXT, cwd TEXT, created_at INTEGER, updated_at INTEGER, archived INTEGER)')
s.executemany('INSERT INTO threads VALUES (?, ?, ?, ?, ?, 0)', [('a', a, '/project', 1000, 1010), ('b', b, '/project', 2000, 9999999999)])
s.commit(); s.close()
l = sqlite3.connect(os.path.join(root, 'logs_2.sqlite'))
l.execute('CREATE TABLE logs (id INTEGER PRIMARY KEY, ts INTEGER, thread_id TEXT, process_uuid TEXT)')
l.executemany('INSERT INTO logs VALUES (?, ?, ?, ?)', [(1, 1005, 'a', 'pid:4242:current'), (2, 2005, 'b', 'pid:5353:current'), (3, 2001, None, 'pid:5354:current'), (4, 900, 'b', 'pid:4243:previous'), (5, 1005, 'a', 'pid:4244:current'), (6, 1006, 'b', 'pid:4244:current')])
l.commit(); l.close()
`
	if out, err := exec.Command("python3", "-c", setup, root, proc, a, b).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	query := func(cwd string, processes ...codexProcessIdentity) (string, error) {
		t.Helper()
		payload, _ := json.Marshal(codexSQLiteQueryInput{Home: home, CWD: cwd, Processes: processes, ProcRoot: proc})
		out, err := exec.Command("python3", "-c", codexSQLiteResolverScript, string(payload)).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return parseCodexSQLiteResult(string(out), home)
	}
	// A -> B -> A stays independent even when B has a newer record in the same directory.
	for _, test := range []struct{ pid, want string }{{"4242", a}, {"5353", b}, {"4242", a}} {
		got, err := query("/project", codexProcessIdentity{test.pid, "100"})
		if err != nil || got != test.want {
			t.Fatalf("pid %s got=%q want=%q err=%v", test.pid, got, test.want, err)
		}
	}
	for _, test := range []struct {
		name, cwd string
		processes []codexProcessIdentity
	}{
		{"unmapped PID cannot use newest thread", "/project", []codexProcessIdentity{{"5354", "100"}}},
		{"old logs after PID reuse", "/project", []codexProcessIdentity{{"4243", "100"}}},
		{"process restarted", "/project", []codexProcessIdentity{{"4242", "99"}}},
		{"process exited", "/project", []codexProcessIdentity{{"9999", "100"}}},
		{"several threads in one process", "/project", []codexProcessIdentity{{"4244", "100"}}},
		{"conflicting process mappings", "/project", []codexProcessIdentity{{"4242", "100"}, {"5353", "100"}}},
		{"different project", "/other", []codexProcessIdentity{{"4242", "100"}}},
		{"no process identity", "/project", nil},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got, err := query(test.cwd, test.processes...); err == nil || got != "" {
				t.Fatalf("unverified identity got=%q err=%v", got, err)
			}
		})
	}
	// Even a single thread in the directory cannot identify an unrelated process.
	cleanup := `import sqlite3,sys
c=sqlite3.connect(sys.argv[1]);c.execute("DELETE FROM threads WHERE id='a'");c.commit();c.close()`
	if out, err := exec.Command("python3", "-c", cleanup, filepath.Join(root, "state_5.sqlite")).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got, err := query("/project", codexProcessIdentity{"5354", "100"}); err == nil || got != "" {
		t.Fatalf("single unrelated thread accepted: %q %v", got, err)
	}
}
