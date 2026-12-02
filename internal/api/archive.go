package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

const (
	archiveHistoryLimit    = 40
	archiveHostConcurrent  = 3
	archiveMaxPaths        = 200
	archiveMaxCommandBytes = 5200
)

var archiveFormats = map[string]bool{"tar": true, "tar.gz": true, "tar.bz2": true, "tar.xz": true, "zip": true}

// archiveTask is a long-running remote tar/zip job. Archives are produced by
// the target host's own tar/zip binaries, so this API only tracks state and
// streams progress back to the file manager.
type archiveTask struct {
	ID         string     `json:"id"`
	HostID     string     `json:"hostId"`
	Action     string     `json:"action"`
	State      string     `json:"state"`
	Stage      string     `json:"stage"`
	Progress   int        `json:"progress"`
	Total      int        `json:"total"`
	Done       int        `json:"done"`
	Directory  string     `json:"directory"`
	Name       string     `json:"name"`
	Output     string     `json:"output,omitempty"`
	Format     string     `json:"format,omitempty"`
	Paths      []string   `json:"paths,omitempty"`
	Error      string     `json:"error,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

type archiveRequest struct {
	Action    string   `json:"action"`
	Directory string   `json:"directory"`
	Paths     []string `json:"paths"`
	Name      string   `json:"name"`
	Format    string   `json:"format"`
}

type archiveManager struct {
	mu    sync.Mutex
	tasks map[string]*archiveTask
	order []string
	runs  map[string]context.CancelFunc
}

func (a *API) archiveTasks() *archiveManager {
	a.archiveOnce.Do(func() {
		a.archives = &archiveManager{tasks: make(map[string]*archiveTask), runs: make(map[string]context.CancelFunc)}
	})
	return a.archives
}

func (m *archiveManager) add(task *archiveTask, cancel context.CancelFunc) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tasks[task.ID] = task
	m.order = append(m.order, task.ID)
	m.runs[task.ID] = cancel
	m.trimLocked()
}

func (m *archiveManager) trimLocked() {
	for len(m.order) > archiveHistoryLimit {
		removed := false
		for index, id := range m.order {
			task := m.tasks[id]
			if task != nil && (task.State == "queued" || task.State == "running") {
				continue
			}
			m.order = append(m.order[:index], m.order[index+1:]...)
			delete(m.tasks, id)
			removed = true
			break
		}
		if !removed {
			return
		}
	}
}

func (m *archiveManager) patch(id string, apply func(*archiveTask)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if task := m.tasks[id]; task != nil {
		apply(task)
	}
}

func (m *archiveManager) snapshot(id string) (archiveTask, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	task := m.tasks[id]
	if task == nil {
		return archiveTask{}, false
	}
	return *task, true
}

func (m *archiveManager) list(hostID string) []archiveTask {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]archiveTask, 0, len(m.order))
	for index := len(m.order) - 1; index >= 0; index-- {
		task := m.tasks[m.order[index]]
		if task != nil && task.HostID == hostID {
			result = append(result, *task)
		}
	}
	return result
}

func (m *archiveManager) running(hostID string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, task := range m.tasks {
		if task.HostID == hostID && (task.State == "queued" || task.State == "running") {
			count++
		}
	}
	return count
}

func (m *archiveManager) release(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.runs, id)
}

func (m *archiveManager) cancel(id string) bool {
	m.mu.Lock()
	cancel := m.runs[id]
	if task := m.tasks[id]; task != nil && (task.State == "queued" || task.State == "running") {
		task.Stage = "正在取消…"
	}
	m.mu.Unlock()
	if cancel == nil {
		return false
	}
	cancel()
	return true
}

func (a *API) sftpArchiveStart(w http.ResponseWriter, r *http.Request) {
	var input archiveRequest
	if !decode(w, r, &input) {
		return
	}
	userID, hostID := currentUser(r).ID, chi.URLParam(r, "hostID")
	task, err := buildArchiveTask(input)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_archive_request", err.Error())
		return
	}
	task.HostID = hostID
	manager := a.archiveTasks()
	if manager.running(hostID) >= archiveHostConcurrent {
		writeError(w, http.StatusTooManyRequests, "archive_busy", "该主机已有压缩或解压任务在进行，请稍后再试")
		return
	}
	// Prefer the terminal connection when the file manager is attached to a
	// session: it may have been opened with interactive credentials that cannot
	// be replayed from the saved host entry.
	var shared *ssh.Client
	if sessionID := strings.TrimSpace(r.URL.Query().Get("session")); sessionID != "" {
		if session, getErr := a.terminals.Get(userID, sessionID); getErr == nil && session.Meta().HostID == hostID {
			shared = session.SSHClient()
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	// Store a private copy: the runner mutates the stored task while this
	// handler still serialises the request copy.
	stored := task
	manager.add(&stored, cancel)
	go a.runArchiveTask(ctx, userID, hostID, task, shared)
	writeJSON(w, http.StatusCreated, map[string]any{"task": task})
}

func (a *API) sftpArchiveList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"tasks": a.archiveTasks().list(chi.URLParam(r, "hostID"))})
}

func (a *API) sftpArchiveTask(w http.ResponseWriter, r *http.Request) {
	task, ok := a.archiveTasks().snapshot(chi.URLParam(r, "taskID"))
	if !ok {
		writeError(w, http.StatusNotFound, "archive_task_not_found", "压缩任务不存在或已过期")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": task})
}

func (a *API) sftpArchiveCancel(w http.ResponseWriter, r *http.Request) {
	if !a.archiveTasks().cancel(chi.URLParam(r, "taskID")) {
		writeError(w, http.StatusNotFound, "archive_task_not_found", "压缩任务不存在或已结束")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func buildArchiveTask(input archiveRequest) (archiveTask, error) {
	task := archiveTask{ID: uuid.NewString(), CreatedAt: time.Now().UTC(), State: "queued", Stage: "排队中"}
	action := strings.ToLower(strings.TrimSpace(input.Action))
	directory, err := writableRemotePath(input.Directory)
	if err != nil || !path.IsAbs(directory) {
		return task, errors.New("目标目录无效")
	}
	if len(input.Paths) == 0 || len(input.Paths) > archiveMaxPaths {
		return task, fmt.Errorf("一次需要选择 1 到 %d 个项目", archiveMaxPaths)
	}
	paths := make([]string, 0, len(input.Paths))
	for _, raw := range input.Paths {
		target, pathErr := writableRemotePath(raw)
		if pathErr != nil || !path.IsAbs(target) {
			return task, errors.New("所选项目路径无效")
		}
		paths = append(paths, target)
	}
	task.Action, task.Directory, task.Paths = action, directory, paths
	switch action {
	case "compress":
		format := strings.ToLower(strings.TrimSpace(input.Format))
		name := strings.TrimSpace(input.Name)
		if detected, ok := archiveFormatFromName(name); ok {
			format = detected
		}
		if format == "" {
			format = "tar.gz"
		}
		if !archiveFormats[format] {
			return task, errors.New("不支持的压缩格式")
		}
		if strings.ContainsAny(name, "/\\") || strings.ContainsRune(name, 0) || len(name) > 200 {
			return task, errors.New("压缩包名称不能包含路径分隔符")
		}
		base := stripArchiveSuffix(name)
		if base == "" {
			base = "archive"
		}
		task.Format = format
		task.Name = base + archiveSuffix(format)
		task.Output = path.Join(directory, task.Name)
	case "extract":
		if len(paths) != 1 {
			return task, errors.New("一次只能解压一个压缩包")
		}
		format, ok := archiveFormatFromName(paths[0])
		if !ok {
			return task, errors.New("无法识别压缩包格式，仅支持 tar、tar.gz、tar.bz2、tar.xz、zip")
		}
		task.Format = format
		task.Name = path.Base(paths[0])
		task.Output = directory
	default:
		return task, errors.New("不支持的压缩操作")
	}
	return task, nil
}

func (a *API) runArchiveTask(ctx context.Context, userID, hostID string, task archiveTask, shared *ssh.Client) {
	manager := a.archiveTasks()
	defer manager.release(task.ID)
	client := shared
	if client == nil {
		dialed, _, err := a.terminals.DialSaved(ctx, userID, hostID)
		if err != nil {
			finishArchiveTask(manager, task.ID, err)
			return
		}
		defer dialed.Close()
		client = dialed
	}
	var err error
	files, sftpErr := sftp.NewClient(client)
	if sftpErr != nil {
		finishArchiveTask(manager, task.ID, sftpErr)
		return
	}
	defer files.Close()
	switch task.Action {
	case "compress":
		err = a.compressArchive(ctx, client, files, manager, task)
	case "extract":
		err = a.extractArchive(ctx, client, files, manager, task)
	default:
		err = errors.New("不支持的压缩操作")
	}
	if err != nil {
		if ctx.Err() != nil {
			err = context.Canceled
		}
		finishArchiveTask(manager, task.ID, err)
		return
	}
	now := time.Now().UTC()
	manager.patch(task.ID, func(value *archiveTask) {
		value.State = "done"
		value.Progress = 100
		value.Done = value.Total
		value.Stage = "已完成"
		value.Error = ""
		value.FinishedAt = &now
	})
}

func finishArchiveTask(manager *archiveManager, id string, err error) {
	now := time.Now().UTC()
	state := "failed"
	message := strings.TrimSpace(err.Error())
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		state, message = "canceled", "已取消"
	}
	if message == "" {
		message = "任务失败"
	}
	manager.patch(id, func(task *archiveTask) {
		task.State = state
		task.Stage = message
		task.Error = message
		task.FinishedAt = &now
	})
}

func (a *API) compressArchive(ctx context.Context, client *ssh.Client, files *sftp.Client, manager *archiveManager, task archiveTask) error {
	if info, err := files.Lstat(task.Output); err == nil && info != nil {
		return fmt.Errorf("目标压缩包“%s”已存在", task.Name)
	}
	rels := make([]string, 0, len(task.Paths))
	for _, target := range task.Paths {
		rel, ok := relativeToRemoteDir(task.Directory, target)
		if !ok {
			return fmt.Errorf("“%s”不在当前目录中", target)
		}
		rels = append(rels, rel)
	}
	manager.patch(task.ID, func(value *archiveTask) { value.Stage = "正在统计文件…" })
	total := 0
	if command, err := archiveCountCommand(task.Directory, rels); err == nil {
		if output, err := runRemoteCommand(ctx, client, command, nil); err == nil {
			total, _ = strconv.Atoi(strings.TrimSpace(output))
		}
	}
	manager.patch(task.ID, func(value *archiveTask) {
		value.State = "running"
		value.Total = total
		value.Stage = archiveStage("正在压缩", 0, total)
	})
	command, err := archiveCompressCommand(task.Directory, task.Name, rels, task.Format)
	if err != nil {
		return err
	}
	done := 0
	var lastReport time.Time
	report := func() {
		progress := 0
		if total > 0 {
			progress = done * 100 / total
			if progress > 97 {
				progress = 97
			}
		}
		stage := archiveStage("正在压缩", done, total)
		manager.patch(task.ID, func(value *archiveTask) {
			value.Done = done
			value.Progress = progress
			value.Stage = stage
		})
	}
	output, err := runRemoteCommand(ctx, client, command, func(string) {
		done++
		if time.Since(lastReport) < 200*time.Millisecond {
			return
		}
		lastReport = time.Now()
		report()
	})
	if err != nil {
		return archiveRunError(output, err)
	}
	if info, statErr := files.Lstat(task.Output); statErr != nil || info.Size() == 0 {
		return errors.New(archiveRunMessage(output, "压缩包未生成，请检查所选项目的读取权限"))
	}
	return nil
}

func (a *API) extractArchive(ctx context.Context, client *ssh.Client, files *sftp.Client, manager *archiveManager, task archiveTask) error {
	archive := task.Paths[0]
	info, err := files.Lstat(archive)
	if err != nil {
		return errors.New("压缩包不存在或不可读取")
	}
	if info.IsDir() || !info.Mode().IsRegular() {
		return errors.New("只能解压普通文件")
	}
	manager.patch(task.ID, func(value *archiveTask) { value.Stage = "正在校验压缩包…" })
	total := 0
	if listing, listErr := runRemoteCommand(ctx, client, archiveListCommand(archive, task.Format), nil); listErr == nil {
		for _, line := range strings.Split(listing, "\n") {
			entry := strings.TrimSpace(line)
			if entry == "" {
				continue
			}
			if archiveEntryEscapes(entry) {
				return fmt.Errorf("压缩包内包含不安全路径“%s”，已取消解压", entry)
			}
			total++
		}
	}
	manager.patch(task.ID, func(value *archiveTask) {
		value.State = "running"
		value.Total = total
		value.Stage = archiveStage("正在解压", 0, total)
	})
	command, err := archiveExtractCommand(task.Directory, archive, task.Format)
	if err != nil {
		return err
	}
	done := 0
	var lastReport time.Time
	output, err := runRemoteCommand(ctx, client, command, func(string) {
		done++
		if time.Since(lastReport) < 200*time.Millisecond {
			return
		}
		lastReport = time.Now()
		progress := 0
		if total > 0 {
			progress = done * 100 / total
			if progress > 97 {
				progress = 97
			}
		}
		stage := archiveStage("正在解压", done, total)
		manager.patch(task.ID, func(value *archiveTask) {
			value.Done = done
			value.Progress = progress
			value.Stage = stage
		})
	})
	if err != nil {
		return archiveRunError(output, err)
	}
	return nil
}

func archiveStage(prefix string, done, total int) string {
	if total > 0 {
		return fmt.Sprintf("%s %d/%d", prefix, done, total)
	}
	return prefix + "…"
}

func archiveRunError(output string, err error) error {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return errors.New(archiveRunMessage(output, err.Error()))
}

// archiveRunMessage prefers the tail of the remote output, which carries the
// tar/zip diagnostic, over the bare "exit status 2" text.
func archiveRunMessage(output, fallback string) string {
	tail := strings.TrimSpace(output)
	if index := strings.LastIndex(tail, "\n"); index >= 0 && len(tail)-index < 400 {
		tail = strings.TrimSpace(tail[index+1:])
	}
	if len(tail) > 400 {
		tail = tail[len(tail)-400:]
	}
	if tail == "" {
		return fallback
	}
	return tail
}

func relativeToRemoteDir(directory, target string) (string, bool) {
	base := strings.TrimSuffix(directory, "/")
	if base == "" {
		base = "/"
	}
	if target == base {
		return ".", true
	}
	prefix := base
	if prefix != "/" {
		prefix += "/"
	}
	if !strings.HasPrefix(target, prefix) {
		return "", false
	}
	rel := strings.TrimPrefix(target, prefix)
	if rel == "" || rel == ".." || rel == "." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	return rel, true
}

func archiveQuotedName(value string) string {
	if strings.HasPrefix(value, "-") {
		return shellQuote("./" + value)
	}
	return shellQuote(value)
}

func archiveCountCommand(directory string, rels []string) (string, error) {
	parts := []string{"cd", shellQuote(directory), "&&", "find"}
	for _, rel := range rels {
		parts = append(parts, archiveQuotedName(rel))
	}
	parts = append(parts, "2>/dev/null | wc -l")
	return archiveCommand(parts)
}

func archiveCompressCommand(directory, name string, rels []string, format string) (string, error) {
	parts := []string{"cd", shellQuote(directory), "&&"}
	if format == "zip" {
		parts = append(parts, "zip", "-r", shellQuote(name))
	} else {
		parts = append(parts, "tar", "-c"+archiveTarFlag(format)+"vf", shellQuote(name))
	}
	for _, rel := range rels {
		parts = append(parts, archiveQuotedName(rel))
	}
	return archiveCommand(parts)
}

func archiveExtractCommand(directory, archive, format string) (string, error) {
	prefix := "cd " + shellQuote(directory) + " && "
	if format == "zip" {
		return prefix + "unzip -o " + shellQuote(archive), nil
	}
	return prefix + "tar -x" + archiveTarFlag(format) + "vf " + shellQuote(archive), nil
}

func archiveListCommand(archive, format string) string {
	if format == "zip" {
		return "unzip -Z1 " + shellQuote(archive) + " 2>/dev/null"
	}
	return "tar -t" + archiveTarFlag(format) + "f " + shellQuote(archive) + " 2>/dev/null"
}

func archiveCommand(parts []string) (string, error) {
	command := strings.Join(parts, " ")
	if len(command) > archiveMaxCommandBytes {
		return "", errors.New("一次压缩的项目过多，请减少选择后重试")
	}
	return command, nil
}

func archiveTarFlag(format string) string {
	switch format {
	case "tar.gz":
		return "z"
	case "tar.bz2":
		return "j"
	case "tar.xz":
		return "J"
	}
	return ""
}

func archiveSuffix(format string) string {
	switch format {
	case "zip":
		return ".zip"
	case "tar":
		return ".tar"
	case "tar.bz2":
		return ".tar.bz2"
	case "tar.xz":
		return ".tar.xz"
	}
	return ".tar.gz"
}

func archiveFormatFromName(name string) (string, bool) {
	lower := strings.ToLower(name)
	switch {
	case strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz"):
		return "tar.gz", true
	case strings.HasSuffix(lower, ".tar.bz2") || strings.HasSuffix(lower, ".tbz2") || strings.HasSuffix(lower, ".tbz"):
		return "tar.bz2", true
	case strings.HasSuffix(lower, ".tar.xz") || strings.HasSuffix(lower, ".txz"):
		return "tar.xz", true
	case strings.HasSuffix(lower, ".tar"):
		return "tar", true
	case strings.HasSuffix(lower, ".zip"):
		return "zip", true
	}
	return "", false
}

func stripArchiveSuffix(name string) string {
	lower := strings.ToLower(name)
	for _, suffix := range []string{".tar.gz", ".tar.bz2", ".tar.xz", ".tgz", ".tbz2", ".tbz", ".txz", ".tar", ".zip"} {
		if strings.HasSuffix(lower, suffix) {
			return name[:len(name)-len(suffix)]
		}
	}
	return name
}

func archiveEntryEscapes(entry string) bool {
	normalized := strings.ReplaceAll(entry, "\\", "/")
	if strings.HasPrefix(normalized, "/") {
		return true
	}
	for _, part := range strings.Split(normalized, "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

type lineSink struct {
	mu     sync.Mutex
	buf    []byte
	tail   []byte
	onLine func(string)
}

func (s *lineSink) Write(chunk []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tail = append(s.tail, chunk...)
	if len(s.tail) > 4096 {
		s.tail = s.tail[len(s.tail)-4096:]
	}
	s.buf = append(s.buf, chunk...)
	for {
		index := bytes.IndexByte(s.buf, '\n')
		if index < 0 {
			break
		}
		line := strings.TrimSpace(string(s.buf[:index]))
		s.buf = s.buf[index+1:]
		if line == "" || s.onLine == nil {
			continue
		}
		s.onLine(line)
	}
	if len(s.buf) > 1<<20 {
		s.buf = nil
	}
	return len(chunk), nil
}

func (s *lineSink) flush() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if line := strings.TrimSpace(string(s.buf)); line != "" && s.onLine != nil {
		s.onLine(line)
	}
	s.buf = nil
}

func (s *lineSink) tailText() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.TrimSpace(string(s.tail))
}

func runRemoteCommand(ctx context.Context, client *ssh.Client, command string, onLine func(string)) (string, error) {
	if strings.TrimSpace(command) == "" {
		return "", errors.New("空命令")
	}
	session, err := client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()
	sink := &lineSink{onLine: onLine}
	session.Stdout = sink
	session.Stderr = sink
	if err = session.Start(command); err != nil {
		return "", err
	}
	done := make(chan error, 1)
	go func() { done <- session.Wait() }()
	select {
	case runErr := <-done:
		sink.flush()
		return sink.tailText(), runErr
	case <-ctx.Done():
		_ = session.Signal(ssh.SIGTERM)
		_ = session.Close()
		return sink.tailText(), ctx.Err()
	}
}
