package api

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

type codexProcessIdentity struct {
	PID        string `json:"pid"`
	StartTicks string `json:"startTicks"`
}

type codexSQLiteQueryInput struct {
	Home      string                 `json:"home"`
	CWD       string                 `json:"cwd"`
	Processes []codexProcessIdentity `json:"processes"`
	ProcRoot  string                 `json:"procRoot,omitempty"`
}

type codexSQLiteQueryResult struct {
	Path    string `json:"path"`
	Pending bool   `json:"pending"`
	Source  string `json:"source"`
}

// codexSQLiteResolverScript runs read-only queries against ~/.codex/logs_*.sqlite
// and ~/.codex/state_*.sqlite on the remote host. JSON is passed as one
// shell-quoted argument, never interpolated into Python or SQL source.
const codexSQLiteResolverScript = `import glob, json, os, sqlite3, sys
from urllib.parse import quote

def latest_db(pattern):
    files = glob.glob(pattern)
    return max(files, key=os.path.getmtime) if files else None

def connect_ro(name):
    return sqlite3.connect("file:" + quote(name, safe="/") + "?mode=ro", uri=True, timeout=1.5)

def process_start(root, pid):
    with open(os.path.join(root, pid, "stat")) as f:
        raw = f.read()
    fields = raw[raw.rindex(") ") + 2:].split()
    return fields[19]

def main():
    req = json.loads(sys.argv[1])
    home, cwd = req.get("home", ""), req.get("cwd", "")
    root = req.get("procRoot") or "/proc"
    processes = req.get("processes") or []
    state = latest_db(os.path.join(home, ".codex/state_*.sqlite"))
    logs = latest_db(os.path.join(home, ".codex/logs_*.sqlite"))
    if not state or not logs or not processes:
        print("{}")
        return
    with open(os.path.join(root, "stat")) as f:
        boot = next(int(line.split()[1]) for line in f if line.startswith("btime "))
    ticks = os.sysconf("SC_CLK_TCK")
    identities = set()
    checked = []
    lc, sc = connect_ro(logs), connect_ro(state)
    try:
        for proc in processes:
            pid, start = proc.get("pid", ""), proc.get("startTicks", "")
            if not pid.isdigit() or not start.isdigit() or process_start(root, pid) != start:
                print("{}")
                return
            # Exclude the partial start second too: a reused PID's older logs
            # must never authorize a different conversation.
            started = boot + int(start) // ticks
            rows = lc.execute(
                "SELECT DISTINCT process_uuid, thread_id FROM logs "
                "WHERE process_uuid LIKE ? AND ts > ? AND thread_id IS NOT NULL AND thread_id != '' LIMIT 3",
                ("pid:" + pid + ":%", started),
            ).fetchall()
            # One process can host several threads. PID alone is then ambiguous;
            # neither the last log nor the newest thread proves active ownership.
            if len(rows) > 1:
                print("{}")
                return
            for process_uuid, tid in rows:
                row = sc.execute("SELECT rollout_path, cwd FROM threads WHERE id = ? LIMIT 1", (tid,)).fetchone()
                if not row or not row[0] or (cwd and os.path.normpath(row[1]) != os.path.normpath(cwd)):
                    print("{}")
                    return
                identities.add(row[0])
            checked.append((pid, start))
        if len(identities) != 1 or any(process_start(root, pid) != start for pid, start in checked):
            print("{}")
            return
        print(json.dumps({"path": identities.pop(), "source": "logs_pid"}))
    finally:
        lc.close()
        sc.close()

if __name__ == "__main__":
    try:
        main()
    except Exception:
        print("{}")
`

func resolveCodexTranscriptFromSQLite(
	ctx context.Context,
	sshClient *ssh.Client,
	home, directory string,
	processes []codexProcessIdentity,
) (string, error) {
	if sshClient == nil || home == "" {
		return "", errors.New("sqlite resolver unavailable")
	}
	payload, err := json.Marshal(codexSQLiteQueryInput{
		Home:      home,
		CWD:       directory,
		Processes: processes,
	})
	if err != nil {
		return "", err
	}
	queryCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	cmd := "python3 -c " + shellQuote(codexSQLiteResolverScript) + " " + shellQuote(string(payload))
	out, err := runRemoteCommand(queryCtx, sshClient, cmd, nil)
	if err != nil {
		return "", err
	}
	return parseCodexSQLiteResult(out, home)
}

func parseCodexSQLiteResult(rawOutput, home string) (string, error) {
	trimmed := strings.TrimSpace(rawOutput)
	if trimmed == "" {
		return "", errors.New("empty sqlite result")
	}
	var result codexSQLiteQueryResult
	if err := json.Unmarshal([]byte(trimmed), &result); err != nil {
		return "", err
	}
	if result.Pending {
		return "", errAITranscriptPending
	}
	if result.Source != "logs_pid" {
		return "", errors.New("未能确认 Codex 会话身份；请在对应终端使用 codex resume <会话ID> 后重新打开")
	}
	target := strings.TrimSpace(result.Path)
	if target == "" {
		return "", errors.New("no codex sqlite match")
	}
	storage := path.Join(home, ".codex/sessions")
	cleaned := path.Clean(target)
	if cleaned != target || !strings.HasPrefix(cleaned, storage+"/") || !strings.HasSuffix(cleaned, ".jsonl") {
		return "", errors.New("invalid codex rollout path")
	}
	return cleaned, nil
}
