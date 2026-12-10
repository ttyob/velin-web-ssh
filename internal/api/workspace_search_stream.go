package api

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/ttyob/velin-web-ssh/internal/agent"
	"golang.org/x/crypto/ssh"
)

//go:embed workspace_search_fallback.py
var workspaceSearchFallback string

type workspaceStreamInput struct {
	workspaceSearchInput
	IncludeIgnored bool `json:"includeIgnored"`
	Hidden         bool `json:"hidden"`
	Limit          int  `json:"limit"`
}

func workspaceSearchCommand(in workspaceStreamInput) string {
	args := []string{"rg", "--json", "--line-buffered", "--no-config", "--color=never"}
	if !in.Regex {
		args = append(args, "--fixed-strings")
	}
	if !in.CaseSensitive {
		args = append(args, "--ignore-case")
	}
	if in.IncludeIgnored {
		args = append(args, "--no-ignore")
	}
	if in.Hidden {
		args = append(args, "--hidden")
	}
	for _, g := range strings.Split(in.Include, ",") {
		if g = strings.TrimSpace(g); g != "" {
			args = append(args, "--glob", g)
		}
	}
	for _, g := range strings.Split(in.Exclude, ",") {
		if g = strings.TrimSpace(g); g != "" {
			args = append(args, "--glob", "!"+g)
		}
	}
	args = append(args, "--glob", "!.git/**", "--glob", "!**/.git/**", "--regexp", in.Query, "--", ".")
	for i := range args {
		args[i] = shellQuote(args[i])
	}
	cfg, _ := json.Marshal(in)
	return "cd " + shellQuote(in.Root) + " || exit 2\n" +
		"if command -v rg >/dev/null 2>&1; then\nprintf '%s\\n' '{\"type\":\"engine\",\"data\":{\"name\":\"rg\"}}'\nexec " + strings.Join(args, " ") + "\n" +
		"elif command -v python3 >/dev/null 2>&1; then\nexec python3 -u -c " + shellQuote(workspaceSearchFallback) + " " + shellQuote(string(cfg)) + "\n" +
		"else printf '%s\\n' '远程主机未安装 rg 或 python3，请安装 ripgrep 后重试。' >&2; exit 2; fi"
}

type rgText struct {
	Text  string `json:"text"`
	Bytes string `json:"bytes"`
}

func (t rgText) value() string {
	if t.Bytes != "" {
		b, _ := base64.StdEncoding.DecodeString(t.Bytes)
		return string(b)
	}
	return t.Text
}

type rgSearchEvent struct {
	Type string `json:"type"`
	Data struct {
		Name    string `json:"name"`
		Warning string `json:"warning"`
		Message string `json:"message"`
		Path    rgText `json:"path"`
		Lines   rgText `json:"lines"`
		Line    int    `json:"line_number"`
		Stats   struct {
			Searches int `json:"searches"`
		} `json:"stats"`
		Submatches []struct {
			Start int `json:"start"`
			End   int `json:"end"`
		} `json:"submatches"`
	} `json:"data"`
}

func streamWorkspaceMatch(root string, event rgSearchEvent, offset int) (workspaceMatch, bool) {
	name := path.Join(root, event.Data.Path.value())
	if !remoteWithin(root, name) {
		return workspaceMatch{}, false
	}
	line := event.Data.Lines.value()
	loc := event.Data.Submatches[offset]
	if loc.Start < 0 || loc.End > len(line) || loc.End <= loc.Start || !utf8.ValidString(line) {
		return workspaceMatch{}, false
	}
	before := []rune(line[:loc.Start])
	matched := []rune(line[loc.Start:loc.End])
	after := []rune(strings.TrimRight(line[loc.End:], "\r\n"))
	column := workspaceUTF16Length(line[:loc.Start]) + 1
	if len(before) > 100 {
		before = before[len(before)-100:]
	}
	if len(matched) > 400 {
		matched = matched[:400]
	}
	if len(after) > 160 {
		after = after[:160]
	}
	prefix := string(before)
	text := prefix + string(matched) + string(after)
	return workspaceMatch{name, event.Data.Line, column, text, workspaceUTF16Length(prefix), workspaceUTF16Length(prefix + string(matched))}, true
}

func (a *API) workspaceSearchStream(w http.ResponseWriter, r *http.Request) {
	var in workspaceStreamInput
	if !decode(w, r, &in) {
		return
	}
	in.Root = cleanRemotePath(in.Root)
	if !path.IsAbs(in.Root) || len(in.Root) > 4096 || strings.ContainsRune(in.Root, 0) {
		writeError(w, 400, "invalid_path", "请选择绝对目录")
		return
	}
	if strings.ContainsRune(in.Include, 0) || strings.ContainsRune(in.Exclude, 0) || len(in.Include)+len(in.Exclude) > 8192 {
		writeError(w, 400, "invalid_filter", "搜索筛选条件无效或过长")
		return
	}
	if in.Query == "" || len(in.Query) > 4096 || strings.ContainsRune(in.Query, 0) {
		writeError(w, 400, "invalid_query", "请输入搜索内容，最多 4096 字节")
		return
	}
	if in.Limit <= 0 {
		in.Limit = 5000
	}
	if in.Limit > 100000 {
		in.Limit = 100000
	}
	var client *ssh.Client
	if sessionID := strings.TrimSpace(r.URL.Query().Get("session")); sessionID != "" {
		session, err := a.terminals.Get(currentUser(r).ID, sessionID)
		if err != nil || session.Meta().HostID != chi.URLParam(r, "hostID") {
			writeError(w, 400, "invalid_session", "终端连接不可用或与主机不匹配")
			return
		}
		client = session.SSHClient()
		if client == nil {
			writeError(w, 502, "ssh_unavailable", "终端 SSH 连接不可用")
			return
		}
	} else {
		var err error
		client, _, err = a.terminals.DialSaved(r.Context(), currentUser(r).ID, chi.URLParam(r, "hostID"))
		if err != nil {
			writeError(w, 502, "ssh_unavailable", err.Error())
			return
		}
		defer client.Close()
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	type output struct {
		line       []byte
		diagnostic string
		err        error
		done       bool
	}
	events := make(chan output, 64)
	go func() {
		diagnostic, err := agent.StreamWorkspaceSSH(ctx, client, workspaceSearchCommand(in), func(line []byte) error {
			select {
			case events <- output{line: append([]byte(nil), line...)}:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		select {
		case events <- output{done: true, err: err, diagnostic: diagnostic}:
		case <-ctx.Done():
		}
	}()
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)
	send := func(value any) error {
		_ = rc.SetWriteDeadline(time.Now().Add(15 * time.Second))
		if err := json.NewEncoder(w).Encode(value); err != nil {
			return err
		}
		return rc.Flush()
	}
	started := time.Now()
	files, total := 0, 0
	limited := false
	warnings := 0
	batch := make([]workspaceMatch, 0, 64)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := send(map[string]any{"type": "matches", "matches": batch})
		batch = make([]workspaceMatch, 0, 64)
		return err
	}
	if send(map[string]any{"type": "start", "limit": in.Limit}) != nil {
		return
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	heartbeat := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if flush() != nil {
				return
			}
			if time.Since(heartbeat) > time.Second {
				if send(map[string]any{"type": "progress", "files": files, "elapsedMs": time.Since(started).Milliseconds()}) != nil {
					return
				}
				heartbeat = time.Now()
			}
		case out := <-events:
			if out.done {
				if flush() != nil {
					return
				}
				if out.diagnostic != "" {
					warnings++
					if send(map[string]any{"type": "warning", "message": out.diagnostic}) != nil {
						return
					}
				}
				if out.err != nil && !limited {
					message := out.diagnostic
					if message == "" {
						message = fmt.Sprintf("远程搜索失败：%v", out.err)
					}
					_ = send(map[string]any{"type": "error", "message": message})
					return
				}
				_ = send(map[string]any{"type": "done", "files": files, "total": total, "limited": limited, "warnings": warnings, "elapsedMs": time.Since(started).Milliseconds()})
				return
			}
			var event rgSearchEvent
			if err := json.Unmarshal(out.line, &event); err != nil {
				_ = send(map[string]any{"type": "error", "message": "远程搜索输出无法解析"})
				return
			}
			switch event.Type {
			case "engine":
				if send(map[string]any{"type": "engine", "engine": event.Data.Name, "message": event.Data.Warning}) != nil {
					return
				}
			case "warning":
				warnings++
				if warnings <= 10 {
					if send(map[string]any{"type": "warning", "message": event.Data.Message}) != nil {
						return
					}
				}
			case "end":
				files++
			case "summary":
				if event.Data.Stats.Searches > files {
					files = event.Data.Stats.Searches
				}
			case "match":
				for i := range event.Data.Submatches {
					if total >= in.Limit {
						limited = true
						if flush() != nil {
							return
						}
						_ = send(map[string]any{"type": "done", "files": files, "total": total, "limited": true, "warnings": warnings, "elapsedMs": time.Since(started).Milliseconds()})
						return
					}
					if match, ok := streamWorkspaceMatch(in.Root, event, i); ok {
						batch = append(batch, match)
						total++
					}
					if len(batch) >= 64 {
						if flush() != nil {
							return
						}
					}
				}
			}
		}
	}
}
