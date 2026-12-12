package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/pkg/sftp"
	"github.com/ttyob/velin-web-ssh/internal/store"
	"golang.org/x/crypto/ssh"
)

var errAIRecordChoiceRequired = errors.New("同目录有多个 Codex 对话，请选择当前终端正在使用的对话")
var errAIRecordChoiceAbsent = errors.New("no manual record choice")

type codexRecordCandidate struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	UpdatedAt int64  `json:"updatedAt"`
	Path      string `json:"-"`
}

type codexRecordCandidates struct {
	Items    []codexRecordCandidate `json:"items"`
	Next     string                 `json:"next"`
	Process  string                 `json:"process"`
	Selected string                 `json:"selected"`
}

// Parameters are JSON, never shell/SQL fragments. Only the remote read-only
// state DB is queried, and a selected path must still match its JSONL metadata.
const codexRecordCandidatesScript = `import glob,json,os,sqlite3,sys
r=json.loads(sys.argv[1]); files=glob.glob(os.path.join(r['home'],'.codex','state_*.sqlite'))
if not files:
    print(json.dumps({'items':[],'next':''}));sys.exit(0)
db=max(files,key=os.path.getmtime)
c=sqlite3.connect('file:'+db+'?mode=ro',uri=True,timeout=1.5)
try:
    cols={x[1] for x in c.execute('PRAGMA table_info(threads)')}
    title='title' if 'title' in cols else "''"
    sql='SELECT id,rollout_path,'+title+',updated_at FROM threads WHERE cwd=? AND archived=0'
    args=[r['cwd']]
    if r.get('id'):
        sql+=' AND id=?';args.append(r['id'])
    q=(r.get('query') or '').strip()
    if q:
        sql+=' AND (instr(lower('+title+'),lower(?))>0 OR instr(id,?)>0)';args.extend([q,q])
    cursor=r.get('cursor')
    if cursor:
        ts,tid=json.loads(cursor);sql+=' AND (updated_at<? OR (updated_at=? AND id<?))';args.extend([int(ts),int(ts),tid])
    sql+=' ORDER BY updated_at DESC,id DESC LIMIT 31'
    rows=c.execute(sql,args).fetchall()
    items=[{'id':x[0],'path':x[1],'title':(x[2] or '')[:200],'updatedAt':int(x[3] or 0)} for x in rows[:30]]
    next=json.dumps([rows[29][3],rows[29][0]]) if len(rows)>30 else ''
    print(json.dumps({'items':items,'next':next}))
finally:
    c.close()
`

func queryCodexRecordCandidates(ctx context.Context, sshClient *ssh.Client, home, cwd, id, cursor, query string) (codexRecordCandidates, error) {
	var result codexRecordCandidates
	params, _ := json.Marshal(map[string]string{"home": home, "cwd": cwd, "id": id, "cursor": cursor, "query": query})
	command := "python3 -c " + shellQuote(codexRecordCandidatesScript) + " " + shellQuote(string(params))
	// runRemoteCommand's returned tail is only 4 KiB. Capture the complete
	// JSON line instead, so a full candidate page cannot lose its prefix.
	var payload string
	var payloadMu sync.Mutex
	out, err := runRemoteCommand(ctx, sshClient, command, func(line string) {
		if len(line) <= 256<<10 && json.Valid([]byte(line)) {
			payloadMu.Lock()
			payload = line
			payloadMu.Unlock()
		}
	})
	payloadMu.Lock()
	if payload != "" {
		out = payload
	}
	payloadMu.Unlock()
	if err != nil {
		return result, err
	}
	// Path is private on the HTTP model, so decode the remote result separately.
	var raw struct {
		Items []struct {
			ID        string `json:"id"`
			Path      string `json:"path"`
			Title     string `json:"title"`
			UpdatedAt int64  `json:"updatedAt"`
		} `json:"items"`
		Next string `json:"next"`
	}
	if err = json.Unmarshal([]byte(strings.TrimSpace(out)), &raw); err != nil {
		return result, err
	}
	result.Items = []codexRecordCandidate{}
	for _, item := range raw.Items {
		candidate, parseErr := parseCodexSQLiteResult(`{"path":`+jsonString(item.Path)+`}`, home)
		if parseErr == nil && transcriptFilenameMatchesID(candidate, item.ID) {
			result.Items = append(result.Items, codexRecordCandidate{ID: item.ID, Path: candidate, Title: item.Title, UpdatedAt: item.UpdatedAt})
		}
	}
	result.Next = raw.Next
	return result, nil
}

func jsonString(s string) string { raw, _ := json.Marshal(s); return string(raw) }

func (a *API) resolveAIRecord(ctx context.Context, files *sftp.Client, home string, meta store.TerminalSession, panePID, cli, directory string, sshClient *ssh.Client) (string, error) {
	if cli != "codex" {
		return resolveAIProcessTranscript(ctx, files, "/proc", home, meta.ID, panePID, cli, directory, sshClient)
	}
	choose := func(process string) (string, error) {
		choice, err := a.store.AIRecordChoice(meta.UserID, meta.ID)
		if err != nil {
			return "", err
		}
		if choice.Process == process && choice.Path != "" {
			valid, readErr := aiTranscriptFileMatches(files, choice.Path, cli, directory, "")
			if readErr == nil && valid {
				return choice.Path, nil
			}
		}
		candidates, err := queryCodexRecordCandidates(ctx, sshClient, home, directory, "", "", "")
		if err != nil {
			return "", err
		}
		if len(candidates.Items) == 0 {
			return "", errAITranscriptPending
		}
		if len(candidates.Items) == 1 && candidates.Next == "" {
			return candidates.Items[0].Path, nil
		}
		return "", errAIRecordChoiceRequired
	}
	return resolveAIProcessTranscriptChoosing(ctx, files, "/proc", home, meta.ID, panePID, cli, directory, choose, sshClient)
}

func (a *API) sessionAIRecordCandidates(w http.ResponseWriter, r *http.Request) {
	live, err := a.terminals.Get(currentUser(r).ID, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, 404, "session_not_attached", "终端当前未连接")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	lines, err := live.ForegroundCommandLines(ctx)
	cli, _ := detectAICLI(lines)
	if err != nil || cli != "codex" {
		writeError(w, 409, "ai_cli_not_running", "当前终端没有运行 Codex")
		return
	}
	client := live.SSHClient()
	if client == nil {
		writeError(w, 404, "session_not_attached", "终端当前未连接")
		return
	}
	files, err := sftp.NewClient(client)
	if err != nil {
		writeError(w, 502, "transcript_unavailable", "无法读取对话记录")
		return
	}
	defer files.Close()
	home, err := files.Getwd()
	if err != nil {
		writeError(w, 502, "transcript_unavailable", "无法读取对话目录")
		return
	}
	meta := live.Meta()
	pane := ""
	if meta.SessionMode != "normal" {
		pane, err = runRemoteCommand(ctx, client, "tmux -L "+shellQuote(meta.TmuxSocket)+" display-message -p -t "+shellQuote(meta.TmuxName)+" '#{pane_pid}'", nil)
		if err != nil {
			writeError(w, 502, "transcript_unavailable", "无法读取当前终端进程")
			return
		}
		pane = strings.TrimSpace(pane)
		if pane == "" {
			writeError(w, 409, "ai_process_changed", "无法确认当前终端进程")
			return
		}
	}
	directory, err := foregroundCLIDirectory(ctx, files, "/proc", pane, cli)
	if err != nil {
		writeError(w, 409, "ai_process_changed", "无法确认当前 Codex 工作目录")
		return
	}
	process := ""
	resolved, resolveErr := resolveAIProcessTranscriptChoosing(ctx, files, "/proc", home, meta.ID, pane, cli, directory, func(key string) (string, error) { process = key; return "", errAIRecordChoiceAbsent }, client)
	if process == "" {
		writeError(w, 409, "ai_process_changed", "无法确认唯一的前台 Codex 进程")
		return
	}
	if r.Method == http.MethodPost {
		var input struct {
			ID      string `json:"id"`
			Process string `json:"process"`
		}
		if !decode(w, r, &input) {
			return
		}
		if input.Process != process {
			writeError(w, 409, "ai_process_changed", "Codex 进程已变化，请刷新后重新选择")
			return
		}
		if parsed, parseErr := uuid.Parse(input.ID); parseErr != nil || parsed.String() != input.ID {
			writeError(w, 400, "invalid_record", "对话 ID 无效")
			return
		}
		page, queryErr := queryCodexRecordCandidates(ctx, client, home, directory, input.ID, "", "")
		if queryErr != nil || len(page.Items) != 1 {
			writeError(w, 404, "record_not_found", "当前目录已找不到这条对话，请刷新后重试")
			return
		}
		candidate := page.Items[0]
		if resumeID := resumeSessionID(lines, cli); resumeID != "" && resumeID != input.ID {
			writeError(w, 409, "ai_record_explicit", "终端正在恢复另一条明确的对话，请在终端切换后重试")
			return
		}
		// Explicit process evidence takes precedence over a display-only choice.
		if resolveErr == nil && resolved != "" && resolved != candidate.Path {
			writeError(w, 409, "ai_record_explicit", "当前进程已明确关联另一条对话，请在终端确认")
			return
		}
		valid, readErr := aiTranscriptFileMatches(files, candidate.Path, cli, directory, input.ID)
		if readErr != nil || !valid {
			writeError(w, 409, "invalid_record", "对话记录与当前目录或会话 ID 不一致")
			return
		}
		// Recheck the process after querying so a stale dialog cannot bind a restarted CLI.
		check := ""
		_, _ = resolveAIProcessTranscriptChoosing(ctx, files, "/proc", home, meta.ID, pane, cli, directory, func(key string) (string, error) { check = key; return "", errAIRecordChoiceAbsent }, client)
		if check != process {
			writeError(w, 409, "ai_process_changed", "Codex 进程已变化，请重新选择")
			return
		}
		if err = a.store.SaveAIRecordChoice(meta.UserID, meta.ID, store.AIRecordChoice{Process: process, Path: candidate.Path}); err != nil {
			writeError(w, 500, "record_save_failed", "保存选择失败")
			return
		}
		writeJSON(w, 200, map[string]any{"id": candidate.ID})
		return
	}
	if id := r.URL.Query().Get("preview"); id != "" {
		if parsed, parseErr := uuid.Parse(id); parseErr != nil || parsed.String() != id {
			writeError(w, 400, "invalid_record", "对话 ID 无效")
			return
		}
		page, queryErr := queryCodexRecordCandidates(ctx, client, home, directory, id, "", "")
		if queryErr != nil || len(page.Items) != 1 {
			writeError(w, 404, "record_not_found", "当前目录已找不到这条对话")
			return
		}
		valid, validErr := aiTranscriptFileMatches(files, page.Items[0].Path, cli, directory, id)
		if validErr != nil || !valid {
			writeError(w, 409, "invalid_record", "对话记录已变化")
			return
		}
		tail, readErr := readAITail(files, page.Items[0].Path, 32<<10)
		if readErr != nil {
			writeError(w, 502, "record_unavailable", "读取最近消息失败")
			return
		}
		messages, _ := parseAITranscript(strings.NewReader(string(tail)), cli, 300, 32<<10)
		if len(messages) > 4 {
			messages = messages[len(messages)-4:]
		}
		for i := range messages {
			messages[i].Content = string([]rune(messages[i].Content)[:min(500, len([]rune(messages[i].Content)))])
		}
		if messages == nil {
			messages = []aiTranscriptMessage{}
		}
		writeJSON(w, 200, map[string]any{"messages": messages})
		return
	}
	cursor, query := r.URL.Query().Get("cursor"), r.URL.Query().Get("q")
	if len(cursor) > 512 || len(query) > 256 {
		writeError(w, 400, "invalid_query", "搜索条件过长")
		return
	}
	page, err := queryCodexRecordCandidates(ctx, client, home, directory, "", cursor, query)
	if err != nil {
		writeError(w, 502, "records_unavailable", "读取 Codex 对话列表失败，请刷新重试")
		return
	}
	page.Process = process
	choice, _ := a.store.AIRecordChoice(meta.UserID, meta.ID)
	for _, item := range page.Items {
		if item.Path == resolved || (choice.Process == process && item.Path == choice.Path) {
			page.Selected = item.ID
		}
	}
	writeJSON(w, 200, page)
}
