package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/pkg/sftp"
)

const symbolIndexVersion = 1

type symbolRecord struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
	Level  int    `json:"level"`
	Path   string `json:"path"`
}

type symbolCacheEntry struct {
	mu      sync.Mutex
	version string
	symbols []symbolRecord
	files   map[string]string
}

func symbolLanguage(file string) string {
	switch strings.ToLower(path.Ext(file)) {
	case ".js", ".jsx", ".mjs", ".cjs":
		return "javascript"
	case ".ts", ".tsx", ".mts", ".cts":
		return "typescript"
	case ".vue":
		return "typescript"
	case ".go":
		return "go"
	case ".py":
		return "python"
	case ".php":
		return "php"
	case ".rb":
		return "ruby"
	case ".rs":
		return "rust"
	case ".java":
		return "java"
	case ".cs":
		return "csharp"
	case ".c", ".h":
		return "c"
	case ".cc", ".cpp", ".cxx", ".hpp":
		return "cpp"
	case ".sh", ".bash", ".zsh":
		return "shell"
	case ".md", ".mdx":
		return "markdown"
	default:
		return ""
	}
}

func symbolIndent(line string) int {
	width := 0
	for _, r := range line {
		if r == ' ' {
			width++
		} else if r == '\t' {
			width += 4
		} else {
			break
		}
	}
	return min(10, width/2)
}

func symbolColumn(line, name string) int {
	index := strings.Index(line, name)
	if index < 0 {
		return 1
	}
	return len([]rune(line[:index])) + 1
}

func symbolMatches(language, line string) (string, string, bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return "", "", false
	}
	var name, kind string
	switch language {
	case "markdown":
		for level := 1; level <= 6; level++ {
			prefix := strings.Repeat("#", level) + " "
			if strings.HasPrefix(trimmed, prefix) {
				name = strings.TrimSpace(strings.TrimRight(strings.TrimPrefix(trimmed, prefix), "#"))
				kind = "heading"
				return name, kind, name != ""
			}
		}
	case "go":
		if strings.HasPrefix(trimmed, "func ") {
			value := strings.TrimPrefix(trimmed, "func ")
			if strings.HasPrefix(value, "(") {
				if close := strings.Index(value, ")"); close >= 0 {
					value = strings.TrimSpace(value[close+1:])
				}
			}
			name = strings.Fields(strings.SplitN(value, "(", 2)[0])[0]
			kind = "function"
		} else if strings.HasPrefix(trimmed, "type ") {
			name = strings.Fields(trimmed)[1]
			kind = "type"
		}
	case "python":
		if strings.HasPrefix(trimmed, "def ") || strings.HasPrefix(trimmed, "async def ") {
			value := strings.TrimPrefix(strings.TrimPrefix(trimmed, "async "), "def ")
			name = strings.SplitN(value, "(", 2)[0]
			kind = "function"
		} else if strings.HasPrefix(trimmed, "class ") {
			name = strings.Fields(strings.SplitN(trimmed, "(", 2)[0])[1]
			kind = "class"
		}
	case "javascript", "typescript":
		if strings.Contains(trimmed, " class ") || strings.HasPrefix(trimmed, "class ") {
			fields := strings.Fields(trimmed)
			for i, field := range fields {
				if field == "class" && i+1 < len(fields) {
					name, kind = strings.Trim(fields[i+1], "{<"), "class"
					break
				}
			}
		} else if strings.HasPrefix(trimmed, "function ") || strings.Contains(trimmed, " function ") {
			value := trimmed[strings.Index(trimmed, "function ")+len("function "):]
			value = strings.TrimPrefix(value, "*")
			name, kind = strings.SplitN(value, "(", 2)[0], "function"
		} else if strings.Contains(trimmed, "=>") {
			fields := strings.Fields(trimmed)
			for i, field := range fields {
				if field == "const" || field == "let" || field == "var" {
					if i+1 < len(fields) {
						name = strings.Trim(fields[i+1], "=:")
						kind = "function"
					}
					break
				}
			}
		}
	case "php":
		if index := strings.Index(trimmed, "function "); index >= 0 {
			value := strings.TrimPrefix(trimmed[index+len("function "):], "&")
			name, kind = strings.SplitN(value, "(", 2)[0], "function"
		}
	case "ruby":
		if strings.HasPrefix(trimmed, "def ") {
			name, kind = strings.SplitN(strings.TrimPrefix(trimmed, "def "), "(", 2)[0], "function"
		} else if strings.HasPrefix(trimmed, "class ") || strings.HasPrefix(trimmed, "module ") {
			name, kind = strings.Fields(trimmed)[1], "class"
		}
	case "rust":
		for _, prefix := range []string{"fn ", "pub fn ", "pub(crate) fn ", "async fn "} {
			if strings.HasPrefix(trimmed, prefix) {
				name, kind = strings.SplitN(strings.TrimPrefix(trimmed, prefix), "(", 2)[0], "function"
			}
		}
	case "java", "csharp":
		for _, keyword := range []string{"class ", "interface ", "enum ", "record ", "struct "} {
			if index := strings.Index(trimmed, keyword); index >= 0 {
				name, kind = strings.Fields(trimmed[index+len(keyword):])[0], "class"
			}
		}
		if strings.Contains(trimmed, "(") && !strings.Contains(trimmed, " class ") && !strings.Contains(trimmed, " interface ") && !strings.Contains(trimmed, " new ") {
			before := strings.TrimSpace(trimmed[:strings.Index(trimmed, "(")])
			if fields := strings.Fields(before); len(fields) >= 2 {
				name, kind = fields[len(fields)-1], "function"
			}
		}
	case "c", "cpp":
		if strings.Contains(trimmed, "(") && !strings.HasSuffix(trimmed, ";") {
			before := strings.TrimSpace(trimmed[:strings.Index(trimmed, "(")])
			if fields := strings.Fields(before); len(fields) >= 2 {
				name, kind = fields[len(fields)-1], "function"
			}
		}
	case "shell":
		if strings.Contains(trimmed, "()") {
			name = strings.TrimSpace(strings.SplitN(trimmed, "()", 2)[0])
			name = strings.TrimPrefix(name, "function ")
			kind = "function"
		}
	}
	name = strings.Trim(name, " \t{};:=")
	return name, kind, name != "" && kind != ""
}

func extractWorkspaceSymbols(file, content string) []symbolRecord {
	language := symbolLanguage(file)
	if language == "" {
		return nil
	}
	result := make([]symbolRecord, 0)
	for index, line := range strings.Split(content, "\n") {
		name, kind, ok := symbolMatches(language, strings.TrimSuffix(line, "\r"))
		if !ok {
			continue
		}
		result = append(result, symbolRecord{Name: name, Kind: kind, Line: index + 1, Column: symbolColumn(line, name), Level: symbolIndent(line), Path: file})
		if len(result) >= 500 {
			break
		}
	}
	return result
}

func (a *API) buildWorkspaceSymbols(ctx context.Context, client *sftp.Client, userID, hostID, root string, force bool) ([]symbolRecord, bool, error) {
	files, limited, err := a.agents.WorkspaceFiles(ctx, userID, hostID, root, 5000)
	if err != nil {
		return nil, false, errors.New("项目符号索引需要 Git 工作区")
	}
	key := userID + "\x00" + hostID + "\x00" + root
	value, _ := a.symbolCache.LoadOrStore(key, &symbolCacheEntry{files: make(map[string]string)})
	cache := value.(*symbolCacheEntry)
	cache.mu.Lock()
	defer cache.mu.Unlock()
	var paths []string
	for _, file := range files {
		if symbolLanguage(file) == "" {
			continue
		}
		paths = append(paths, file)
		if len(paths) >= 2000 {
			limited = true
			break
		}
	}
	nextFiles := make(map[string]string, len(paths))
	result := make([]symbolRecord, 0)
	bytesRead := 0
	for _, file := range paths {
		if ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		absolute := path.Join(root, file)
		info, statErr := client.Lstat(absolute)
		if statErr != nil || info.Size() > 1024*1024 || bytesRead >= 16<<20 {
			limited = true
			continue
		}
		fingerprint := strconv.FormatInt(info.Size(), 10) + ":" + strconv.FormatInt(info.ModTime().UnixNano(), 10)
		nextFiles[file] = fingerprint
		if !force && cache.files[file] == fingerprint {
			for _, symbol := range cache.symbols {
				if symbol.Path == file {
					result = append(result, symbol)
				}
			}
			continue
		}
		reader, openErr := client.Open(absolute)
		if openErr != nil {
			limited = true
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(reader, 1024*1024+1))
		_ = reader.Close()
		if readErr != nil || len(data) > 1024*1024 || strings.IndexByte(string(data), 0) >= 0 {
			limited = true
			continue
		}
		bytesRead += len(data)
		result = append(result, extractWorkspaceSymbols(file, string(data))...)
	}
	cache.files = nextFiles
	cache.symbols = result
	hash := sha256.Sum256([]byte(fmt.Sprintf("%d:%v:%v", symbolIndexVersion, nextFiles, result)))
	cache.version = hex.EncodeToString(hash[:8])
	sort.Slice(result, func(i, j int) bool {
		if result[i].Path == result[j].Path {
			return result[i].Line < result[j].Line
		}
		return result[i].Path < result[j].Path
	})
	return result, limited, nil
}

func (a *API) workspaceSymbols(w http.ResponseWriter, r *http.Request) {
	root := cleanRemotePath(r.URL.Query().Get("root"))
	if !path.IsAbs(root) {
		writeError(w, http.StatusBadRequest, "invalid_path", "请选择绝对目录")
		return
	}
	client, err := a.openSFTP(r)
	if err != nil {
		writeError(w, 502, "sftp_connection_failed", err.Error())
		return
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, func() { client.Close() })
	defer stop()
	symbols, limited, err := a.buildWorkspaceSymbols(ctx, client.Client, currentUser(r).ID, chi.URLParam(r, "hostID"), root, r.URL.Query().Get("refresh") == "1")
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			writeError(w, http.StatusGatewayTimeout, "symbol_index_timeout", "项目符号索引超时，请缩小目录或稍后重试")
			return
		}
		writeError(w, http.StatusBadRequest, "symbol_index_failed", err.Error())
		return
	}
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("query")))
	filtered := make([]symbolRecord, 0, min(len(symbols), 3000))
	for _, symbol := range symbols {
		if query != "" && !strings.Contains(strings.ToLower(symbol.Name), query) && !strings.Contains(strings.ToLower(symbol.Path), query) {
			continue
		}
		filtered = append(filtered, symbol)
		if len(filtered) >= 3000 {
			limited = true
			break
		}
	}
	cacheValue, _ := a.symbolCache.Load(currentUser(r).ID + "\x00" + chi.URLParam(r, "hostID") + "\x00" + root)
	version := ""
	if entry, ok := cacheValue.(*symbolCacheEntry); ok {
		entry.mu.Lock()
		version = entry.version
		entry.mu.Unlock()
	}
	writeJSON(w, http.StatusOK, map[string]any{"root": root, "version": version, "symbols": filtered, "limited": limited, "total": len(symbols)})
}

var _ = os.ErrNotExist
