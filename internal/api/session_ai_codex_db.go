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

type codexSQLiteQueryInput struct {
	Home        string   `json:"home"`
	CWD         string   `json:"cwd"`
	PIDs        []string `json:"pids"`
	StartedUnix int64    `json:"startedUnix"`
}

type codexSQLiteQueryResult struct {
	Path    string `json:"path"`
	Pending bool   `json:"pending"`
	Source  string `json:"source"`
}

// codexSQLiteResolverScript runs read-only queries against ~/.codex/logs_*.sqlite
// and ~/.codex/state_*.sqlite on the remote host. Inputs arrive over stdin as JSON
// so no paths or identifiers are ever interpolated into shell or Python source.
const codexSQLiteResolverScript = `import glob, json, os, sqlite3, sys, time

def latest_db(pattern):
    files = glob.glob(pattern)
    if not files:
        return None
    files.sort(key=lambda p: os.path.getmtime(p), reverse=True)
    return files[0]

def connect_ro(db_path):
    return sqlite3.connect("file:" + db_path + "?mode=ro", uri=True, timeout=1.5)

def norm(p):
    return os.path.normpath(p) if p else ""

def main():
    req = json.loads(sys.argv[1]) if len(sys.argv) > 1 else {}
    home = req.get("home") or ""
    cwd = norm(req.get("cwd") or "")
    pids = [str(p).strip() for p in (req.get("pids") or []) if str(p).strip().isdigit()]
    started = int(req.get("startedUnix") or 0)

    codex_dir = os.path.join(home, ".codex")
    state_db = latest_db(os.path.join(codex_dir, "state_*.sqlite"))
    logs_db = latest_db(os.path.join(codex_dir, "logs_*.sqlite"))
    if not state_db:
        print("{}")
        return

    tid_from_logs = None
    log_start_ts = 0
    if logs_db and pids:
        try:
            lc = connect_ro(logs_db)
            try:
                for pid in pids:
                    like = "pid:" + pid + ":%"
                    row = lc.execute(
                        "SELECT thread_id FROM logs WHERE process_uuid LIKE ? AND thread_id IS NOT NULL AND thread_id != '' ORDER BY id DESC LIMIT 1",
                        (like,),
                    ).fetchone()
                    if row and row[0]:
                        tid_from_logs = row[0]
                        break
                if not tid_from_logs:
                    for pid in pids:
                        like = "pid:" + pid + ":%"
                        row = lc.execute(
                            "SELECT MIN(ts) FROM logs WHERE process_uuid LIKE ?",
                            (like,),
                        ).fetchone()
                        if row and row[0]:
                            log_start_ts = int(row[0])
                            break
            finally:
                lc.close()
        except Exception:
            pass

    sc = connect_ro(state_db)
    try:
        if tid_from_logs:
            row = sc.execute(
                "SELECT rollout_path, cwd FROM threads WHERE id = ? LIMIT 1",
                (tid_from_logs,),
            ).fetchone()
            if row and row[0] and (not cwd or norm(row[1]) == cwd):
                print(json.dumps({"path": row[0], "source": "logs_pid"}))
                return

        if not cwd:
            print("{}")
            return

        rows = sc.execute(
            "SELECT id, rollout_path, created_at, updated_at FROM threads WHERE archived = 0 AND cwd = ? ORDER BY updated_at DESC LIMIT 20",
            (cwd,),
        ).fetchall()
        if not rows:
            print(json.dumps({"pending": True, "source": "state_empty"}))
            return

        if len(rows) == 1:
            print(json.dumps({"path": rows[0][1], "source": "state_single"}))
            return

        # If we have a precise TUI startup timestamp from logs_db, match the thread created around that instant.
        if log_start_ts > 0:
            best = None
            best_diff = 121
            for r in rows:
                diff = abs(int(r[2] or 0) - log_start_ts)
                if diff < best_diff:
                    best_diff = diff
                    best = r
            if best is not None:
                print(json.dumps({"path": best[1], "source": "state_created_near_log"}))
                return

        # Otherwise prefer the newest thread updated after this process started.
        ref_start = log_start_ts if log_start_ts > 0 else started
        if ref_start > 0:
            for r in rows:
                if int(r[3] or 0) >= ref_start - 120:
                    print(json.dumps({"path": r[1], "source": "state_updated_after_start"}))
                    return

        # Fallback: active within last 15 minutes.
        if time.time() - int(rows[0][3] or 0) < 900:
            print(json.dumps({"path": rows[0][1], "source": "state_recent"}))
            return

        print("{}")
    finally:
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
	pids []string,
	started time.Time,
) (string, error) {
	if sshClient == nil || home == "" {
		return "", errors.New("sqlite resolver unavailable")
	}
	payload, err := json.Marshal(codexSQLiteQueryInput{
		Home:        home,
		CWD:         directory,
		PIDs:        pids,
		StartedUnix: startedUnixSeconds(started),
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

func startedUnixSeconds(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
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
