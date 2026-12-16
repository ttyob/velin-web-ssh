package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/ttyob/jeex-terminal/internal/store"
)

type gitTaskManager struct {
	api         *API
	queue       chan string
	mu          sync.Mutex
	runs        map[string]context.CancelFunc
	activeRepos map[string]string
	queuedRepos map[string]int
	queuedUsers map[string]int
	wake        chan struct{}
	fetchMu     sync.Mutex
	fetchDone   map[string]fetchReuse
}

type fetchReuse struct {
	finished time.Time
	output   string
	state    string
	err      string
}

func (result fetchReuse) reusable(now time.Time) bool {
	return result.err == "" && result.state == "remote_confirmed" && now.Sub(result.finished) >= 0 && now.Sub(result.finished) < gitFetchReuseWindow
}

const (
	gitTaskQueueCapacity = 64
	gitTaskUserLimit     = 8
	gitTaskRepoLimit     = 4
	gitFetchReuseWindow  = 20 * time.Second
)

type gitTaskInput struct {
	Repository string `json:"repository"`
	Action     string `json:"action"`
	Remote     string `json:"remote,omitempty"`
	Branch     string `json:"branch,omitempty"`
	Upstream   string `json:"upstream,omitempty"`
	Commit     string `json:"commit,omitempty"`
	Message    string `json:"message,omitempty"`
	Amend      bool   `json:"amend,omitempty"`
	StagedOnly bool   `json:"stagedOnly,omitempty"`
	Track      bool   `json:"track,omitempty"`
	Force      bool   `json:"force,omitempty"`
	Delete     bool   `json:"delete,omitempty"`
	From       string `json:"from,omitempty"`
	MergeMode  string `json:"mergeMode,omitempty"`
	NewBranch  string `json:"newBranch,omitempty"`
	StashRef   string `json:"stashRef,omitempty"`
}

func (a *API) initGitTasks() {
	if a.gitTasks != nil {
		return
	}
	m := &gitTaskManager{
		api: a, queue: make(chan string, gitTaskQueueCapacity),
		runs: make(map[string]context.CancelFunc), activeRepos: make(map[string]string),
		queuedRepos: make(map[string]int), queuedUsers: make(map[string]int), wake: make(chan struct{}, 1),
		fetchDone: make(map[string]fetchReuse),
	}
	a.gitTasks = m
	_ = a.store.MarkRunningGitTasksUnknown(time.Now().UTC())
	if tasks, err := a.store.QueuedGitTasks(); err == nil {
		m.mu.Lock()
		for _, task := range tasks {
			if !m.enqueueLocked(task.UserID, task.HostID, task.ID, task.Repository) {
				_ = a.store.UpdateGitTask(task.UserID, task.HostID, task.ID, "failed", "", "", "Git 任务队列已满，请重新创建任务", "not_started", nil, timePointer(time.Now().UTC()), nil)
			}
		}
		m.mu.Unlock()
	}
	go m.worker()
	go a.expireGitTasks()
}

func (a *API) expireGitTasks() {
	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()
	for range ticker.C {
		_, _ = a.store.DB.Exec(`DELETE FROM git_tasks WHERE created_at < datetime('now','-14 days')`)
	}
}

func gitTaskCommandEnvironment() string {
	// Long-running Git operations must never block on an interactive editor or
	// credential prompt. Authentication still works through existing SSH agents,
	// credential helpers and askpass programs configured on the remote host.
	return "GIT_TERMINAL_PROMPT=0 GIT_EDITOR=true GIT_SEQUENCE_EDITOR=true "
}

func timePointer(value time.Time) *time.Time { return &value }

func (m *gitTaskManager) worker() {
	for {
		key := m.next()
		if key == "" {
			<-m.wake
			continue
		}
		// The queue stores user ID plus task ID separated by a NUL byte. It is
		// an internal identifier only and never comes from the browser.
		parts := strings.SplitN(key, "\x00", 3)
		if len(parts) != 3 {
			continue
		}
		userID, hostID, taskID := parts[0], parts[1], parts[2]
		task, err := m.api.store.GitTask(userID, hostID, taskID)
		if err != nil || task.Status != "queued" {
			m.releaseQueued(task)
			continue
		}
		repoKey := gitTaskRepoKey(userID, hostID, task.Repository)
		m.mu.Lock()
		m.activeRepos[repoKey] = task.ID
		m.queuedRepos[repoKey]--
		if m.queuedRepos[repoKey] <= 0 {
			delete(m.queuedRepos, repoKey)
		}
		m.queuedUsers[userID]--
		if m.queuedUsers[userID] <= 0 {
			delete(m.queuedUsers, userID)
		}
		m.mu.Unlock()
		ctx, cancel := context.WithCancel(context.Background())
		m.mu.Lock()
		m.runs[task.ID] = cancel
		m.mu.Unlock()
		now := time.Now().UTC()
		started, startErr := m.api.store.StartGitTask(userID, hostID, task.ID, "正在连接 Agent…", now)
		if startErr != nil || !started {
			cancel()
			m.mu.Lock()
			delete(m.runs, task.ID)
			delete(m.activeRepos, repoKey)
			m.mu.Unlock()
			m.signal()
			continue
		}
		go m.run(ctx, userID, hostID, repoKey, task)
	}
}

func (m *gitTaskManager) run(parent context.Context, userID, hostID, repoKey string, task store.GitTask) {
	defer func() {
		m.mu.Lock()
		delete(m.runs, task.ID)
		delete(m.activeRepos, repoKey)
		m.mu.Unlock()
		m.signal()
	}()
	progress := func(value string) {
		_ = m.api.store.SetGitTaskProgress(userID, hostID, task.ID, value)
	}
	var input gitTaskInput
	_ = json.Unmarshal([]byte(task.InputJSON), &input)
	fetchKey := repoKey + "\x00" + input.Remote
	if input.Action == "fetch" {
		m.fetchMu.Lock()
		reused, ok := m.fetchDone[fetchKey]
		if ok && reused.reusable(time.Now()) {
			m.fetchMu.Unlock()
			finished := time.Now().UTC()
			status := "succeeded"
			_ = m.api.store.UpdateGitTask(userID, hostID, task.ID, status, "复用 20 秒内最近一次的 fetch 结果", reused.output, reused.err, reused.state, nil, &finished, nil)
			return
		}
		m.fetchMu.Unlock()
	}
	output, remoteState, err := m.api.runGitTask(parent, userID, hostID, task, progress)
	finished := time.Now().UTC()
	status, message := "succeeded", ""
	if err != nil {
		status, message = "failed", gitTaskFailureMessage(output, err)
		if errors.Is(parent.Err(), context.Canceled) {
			status, remoteState = "unknown", "取消请求已发送，但远端进程最终状态未知；请刷新仓库状态后再操作。"
		}
	}
	_ = m.api.store.UpdateGitTask(userID, hostID, task.ID, status, "", output, message, remoteState, nil, &finished, nil)
	if input.Action == "fetch" {
		m.fetchMu.Lock()
		if err == nil {
			m.fetchDone[fetchKey] = fetchReuse{finished: finished, output: output, state: remoteState}
		} else {
			delete(m.fetchDone, fetchKey)
		}
		if len(m.fetchDone) > 256 {
			for key, value := range m.fetchDone {
				if time.Since(value.finished) > time.Minute {
					delete(m.fetchDone, key)
				}
			}
		}
		m.fetchMu.Unlock()
	}
}

// gitTaskFailureMessage keeps Git's explanation instead of showing only the
// SSH wrapper's exit status. The raw output remains available to task history.
func gitTaskFailureMessage(output string, err error) string {
	detail := strings.TrimSpace(output)
	if detail == "" {
		return err.Error()
	}
	return detail
}

func gitTaskRepoKey(userID, hostID, repository string) string {
	clean := strings.TrimSuffix(strings.TrimSpace(repository), "/")
	if clean == "" {
		clean = "/"
	}
	return userID + "\x00" + hostID + "\x00" + clean
}

func (m *gitTaskManager) signal() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *gitTaskManager) enqueue(userID, hostID, taskID, repository string) bool {
	repoKey := gitTaskRepoKey(userID, hostID, repository)
	m.mu.Lock()
	if m.queuedUsers[userID] >= gitTaskUserLimit || m.queuedRepos[repoKey] >= gitTaskRepoLimit || len(m.queue) >= cap(m.queue) {
		m.mu.Unlock()
		return false
	}
	m.queuedUsers[userID]++
	m.queuedRepos[repoKey]++
	m.mu.Unlock()
	m.queue <- userID + "\x00" + hostID + "\x00" + taskID
	m.signal()
	return true
}

// enqueueLocked is used while restoring queued tasks before the worker starts.
// initGitTasks holds mu until every task has been registered.
func (m *gitTaskManager) enqueueLocked(userID, hostID, taskID, repository string) bool {
	repoKey := gitTaskRepoKey(userID, hostID, repository)
	if m.queuedUsers[userID] >= gitTaskUserLimit || m.queuedRepos[repoKey] >= gitTaskRepoLimit || len(m.queue) >= cap(m.queue) {
		return false
	}
	m.queuedUsers[userID]++
	m.queuedRepos[repoKey]++
	m.queue <- userID + "\x00" + hostID + "\x00" + taskID
	return true
}

func (m *gitTaskManager) releaseQueued(task store.GitTask) {
	repoKey := gitTaskRepoKey(task.UserID, task.HostID, task.Repository)
	m.mu.Lock()
	if m.queuedUsers[task.UserID] > 0 {
		m.queuedUsers[task.UserID]--
		if m.queuedUsers[task.UserID] == 0 {
			delete(m.queuedUsers, task.UserID)
		}
	}
	if m.queuedRepos[repoKey] > 0 {
		m.queuedRepos[repoKey]--
		if m.queuedRepos[repoKey] == 0 {
			delete(m.queuedRepos, repoKey)
		}
	}
	m.mu.Unlock()
}

func (m *gitTaskManager) next() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := len(m.queue)
	blocked := make([]string, 0)
	for i := 0; i < count; i++ {
		key := <-m.queue
		parts := strings.SplitN(key, "\x00", 3)
		if len(parts) != 3 {
			continue
		}
		task, err := m.api.store.GitTask(parts[0], parts[1], parts[2])
		if err != nil || task.Status != "queued" {
			m.releaseQueuedLocked(task)
			continue
		}
		repoKey := gitTaskRepoKey(parts[0], parts[1], task.Repository)
		if _, active := m.activeRepos[repoKey]; active {
			blocked = append(blocked, key)
			continue
		}
		for _, item := range blocked {
			m.queue <- item
		}
		return key
	}
	for _, item := range blocked {
		m.queue <- item
	}
	return ""
}

func (m *gitTaskManager) releaseQueuedLocked(task store.GitTask) {
	repoKey := gitTaskRepoKey(task.UserID, task.HostID, task.Repository)
	if m.queuedUsers[task.UserID] > 0 {
		m.queuedUsers[task.UserID]--
		if m.queuedUsers[task.UserID] == 0 {
			delete(m.queuedUsers, task.UserID)
		}
	}
	if m.queuedRepos[repoKey] > 0 {
		m.queuedRepos[repoKey]--
		if m.queuedRepos[repoKey] == 0 {
			delete(m.queuedRepos, repoKey)
		}
	}
}

func (m *gitTaskManager) cancel(id string) {
	m.mu.Lock()
	cancel := m.runs[id]
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func validateGitTask(input gitTaskInput) error {
	if input.Repository == "" || len(input.Repository) > 4096 || strings.ContainsRune(input.Repository, 0) {
		return errors.New("Git 仓库路径无效")
	}
	valid := map[string]bool{"fetch": true, "pull": true, "push": true, "switch": true, "checkout": true, "merge": true, "create-branch": true, "rename-branch": true, "commit": true, "rebase": true, "cherry-pick": true, "revert": true, "delete-branch": true, "stash": true, "stash-pop": true}
	if !valid[input.Action] {
		return errors.New("不支持的 Git 操作")
	}
	if input.Action == "commit" && strings.TrimSpace(input.Message) == "" {
		return errors.New("请输入提交说明")
	}
	if input.Action != "fetch" && input.Action != "pull" && input.Action != "push" && input.Action != "commit" && input.Action != "stash" && input.Action != "stash-pop" {
		if strings.TrimSpace(input.Branch) == "" && strings.TrimSpace(input.Commit) == "" {
			return errors.New("缺少操作目标")
		}
	}
	if input.Action == "delete-branch" && input.Remote != "" {
		return errors.New("不能通过本地分支任务删除远程分支")
	}
	if input.Action == "rename-branch" && strings.TrimSpace(input.NewBranch) == "" {
		return errors.New("缺少新的分支名称")
	}
	if input.Action == "merge" && input.MergeMode != "" && input.MergeMode != "default" && input.MergeMode != "no-ff" && input.MergeMode != "ff-only" {
		return errors.New("不支持的合并策略")
	}
	if input.Action == "stash-pop" && input.StashRef != "" && input.StashRef != "stash@{0}" {
		return errors.New("只能恢复最近的受控 Stash")
	}
	return nil
}

func (a *API) agentGitTaskCreate(w http.ResponseWriter, r *http.Request) {
	var input gitTaskInput
	if !decode(w, r, &input) {
		return
	}
	input.Repository = strings.TrimSpace(input.Repository)
	input.Action = strings.TrimSpace(input.Action)
	if err := validateGitTask(input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_git_task", err.Error())
		return
	}
	user := currentUser(r)
	hostID := chi.URLParam(r, "id")
	// Force a connection before enqueueing so an offline host fails in the
	// request rather than leaving a task that can never start.
	if status := a.agents.Status(user.ID, hostID); status.State != "connected" {
		writeError(w, http.StatusConflict, "agent_not_connected", "请先连接 Agent SSH 通道")
		return
	}
	task := store.GitTask{ID: uuid.NewString(), UserID: user.ID, HostID: hostID, Repository: input.Repository, Action: input.Action, Status: "queued", Progress: "已加入队列", InputJSON: gitTaskJSON(input)}
	if err := a.store.CreateGitTask(task); err != nil {
		writeError(w, http.StatusInternalServerError, "git_task_create_failed", "无法创建 Git 任务")
		return
	}
	if !a.gitTasks.enqueue(user.ID, hostID, task.ID, task.Repository) {
		_ = a.store.UpdateGitTask(user.ID, hostID, task.ID, "failed", "", "", "Git 任务队列已满，请稍后重试", "not_started", nil, timePointer(time.Now().UTC()), nil)
		writeError(w, http.StatusServiceUnavailable, "git_task_queue_full", "Git 任务队列已满，请稍后重试")
		return
	}
	writeJSON(w, http.StatusAccepted, task)
}

func (a *API) agentGitTaskGet(w http.ResponseWriter, r *http.Request) {
	task, err := a.store.GitTask(currentUser(r).ID, chi.URLParam(r, "id"), chi.URLParam(r, "taskID"))
	if err != nil {
		writeError(w, http.StatusNotFound, "git_task_not_found", "Git 任务不存在或已过期")
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (a *API) agentGitTaskList(w http.ResponseWriter, r *http.Request) {
	repository := strings.TrimSpace(r.URL.Query().Get("repository"))
	if repository == "" || len(repository) > 4096 || strings.ContainsRune(repository, 0) {
		writeError(w, http.StatusBadRequest, "invalid_repository", "Git 仓库路径无效")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	statusFilter := strings.TrimSpace(r.URL.Query().Get("status"))
	actionFilter := strings.TrimSpace(r.URL.Query().Get("action"))
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	// Filters are applied after the bounded repository history query so the
	// response remains deterministic and never exposes another repository.
	tasks, err := a.store.GitTasks(currentUser(r).ID, chi.URLParam(r, "id"), repository, 100)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "git_tasks_failed", "无法读取 Git 任务历史")
		return
	}
	filtered := make([]store.GitTask, 0, min(limit, len(tasks)))
	for _, task := range tasks {
		if statusFilter != "" && task.Status != statusFilter || actionFilter != "" && task.Action != actionFilter {
			continue
		}
		filtered = append(filtered, task)
		if len(filtered) >= limit {
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"tasks": filtered})
}

// agentGitTaskVerify checks the branch, local head and remote tracking state
// without mutating the repository. It gives the UI a concrete recovery path
// when a canceled or interrupted task has an unknown remote outcome.
func (a *API) agentGitTaskVerify(w http.ResponseWriter, r *http.Request) {
	repository := strings.TrimSpace(r.URL.Query().Get("repository"))
	if repository == "" || len(repository) > 4096 || strings.ContainsRune(repository, 0) {
		writeError(w, http.StatusBadRequest, "invalid_repository", "Git 仓库路径无效")
		return
	}
	ctx, cancel := contextWithAgentTimeout(r, 20*time.Second)
	defer cancel()
	userID, hostID := currentUser(r).ID, chi.URLParam(r, "id")
	prefix := "git -C " + shellQuote(repository) + " "
	statusOutput, err := a.agents.Command(ctx, userID, hostID, prefix+"status --short --branch")
	if err != nil {
		writeAgentError(w, err)
		return
	}
	branch, err := a.agents.Command(ctx, userID, hostID, prefix+"rev-parse --abbrev-ref HEAD")
	if err != nil {
		writeAgentError(w, err)
		return
	}
	localHead, err := a.agents.Command(ctx, userID, hostID, prefix+"rev-parse HEAD")
	if err != nil {
		writeAgentError(w, err)
		return
	}
	upstreamHead, _ := a.agents.Command(ctx, userID, hostID, prefix+"rev-parse --short '@{upstream}'")
	local := strings.TrimSpace(localHead)
	if len(local) > 12 {
		local = local[:12]
	}
	result := map[string]string{
		"branch": strings.TrimSpace(branch), "localHead": local,
		"upstreamHead": strings.TrimSpace(upstreamHead), "status": statusOutput,
		"verification": "已读取当前工作区和 upstream；对比本地与 upstream 提交可判断远端操作是否完成。",
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) agentGitTaskCancel(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	hostID, id := chi.URLParam(r, "id"), chi.URLParam(r, "taskID")
	now := time.Now().UTC()
	changed, err := a.store.CancelGitTask(user.ID, hostID, id, now)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "git_task_cancel_failed", "无法请求取消 Git 任务")
		return
	}
	if !changed {
		writeError(w, http.StatusConflict, "git_task_not_cancelable", "任务已结束或正在取消")
		return
	}
	// A queued task has not started, so its database transition is the final
	// state and no worker cancellation is needed. Running tasks are first marked
	// explicitly before their SSH context is canceled.
	if task, _ := a.store.GitTask(user.ID, hostID, id); task.StartedAt != nil {
		_, _ = a.store.BeginGitTaskCancellation(user.ID, hostID, id, now)
		a.gitTasks.cancel(id)
	}
	task, _ := a.store.GitTask(user.ID, hostID, id)
	writeJSON(w, http.StatusAccepted, map[string]any{"cancelRequested": true, "status": task.Status, "remoteState": task.RemoteState})
}

var gitBranchPattern = regexp.MustCompile(`^[A-Za-z0-9._/+-]{1,255}$`)
var gitCommitPattern = regexp.MustCompile(`^[0-9a-fA-F]{4,64}$`)
var gitHistoryRevisionPattern = regexp.MustCompile(`^[0-9a-fA-F]{4,64}\^?$`)

func (m *gitTaskManager) command(input gitTaskInput) (string, error) {
	repo := shellQuote(input.Repository)
	prefix := gitTaskCommandEnvironment() + "git -C " + repo + " "
	switch input.Action {
	case "fetch":
		if input.Remote != "" && !gitBranchPattern.MatchString(input.Remote) {
			return "", errors.New("远程仓库名称无效")
		}
		if input.Remote == "" {
			return prefix + "fetch --all --prune", nil
		}
		return prefix + "fetch --prune " + shellQuote(input.Remote), nil
	case "pull":
		// Do not let Git open an interactive editor for a merge commit. This is
		// safe both for a normal fast-forward and for a diverged branch that needs
		// an automatic merge; real conflicts remain in the index for the UI.
		return prefix + "pull --no-rebase --no-edit", nil
	case "push":
		if input.Branch != "" && !gitBranchPattern.MatchString(input.Branch) {
			return "", errors.New("分支名称无效")
		}
		if input.Remote != "" && !gitBranchPattern.MatchString(input.Remote) {
			return "", errors.New("远程仓库名称无效")
		}
		if input.Remote != "" && input.Branch != "" {
			if input.Delete {
				return prefix + "push " + shellQuote(input.Remote) + " --delete " + shellQuote(input.Branch), nil
			}
			return prefix + "push --set-upstream " + shellQuote(input.Remote) + " " + shellQuote(input.Branch), nil
		}
		if input.Remote != "" || input.Branch != "" {
			return "", errors.New("推送远程与分支必须同时指定")
		}
		return prefix + "push", nil
	case "switch", "checkout":
		if !gitBranchPattern.MatchString(input.Branch) {
			return "", errors.New("分支名称无效")
		}
		if input.Action == "checkout" {
			if input.Track {
				return prefix + "checkout --track " + shellQuote(input.Branch), nil
			}
			return prefix + "checkout " + shellQuote(input.Branch), nil
		}
		if input.Track {
			return prefix + "switch --track " + shellQuote(input.Branch), nil
		}
		return prefix + "switch -- " + shellQuote(input.Branch), nil
	case "merge":
		if !gitBranchPattern.MatchString(input.Branch) {
			return "", errors.New("分支名称无效")
		}
		strategy := ""
		switch input.MergeMode {
		case "no-ff":
			strategy = "--no-ff "
		case "ff-only":
			strategy = "--ff-only "
		}
		return prefix + "merge " + strategy + "--no-edit -- " + shellQuote(input.Branch), nil
	case "create-branch":
		if !gitBranchPattern.MatchString(input.Branch) || strings.Contains(input.Branch, "..") {
			return "", errors.New("分支名称无效")
		}
		if input.From != "" && !gitBranchPattern.MatchString(input.From) {
			return "", errors.New("起始分支名称无效")
		}
		source := input.From
		if source == "" {
			source = "HEAD"
		}
		return prefix + "switch -c " + shellQuote(input.Branch) + " -- " + shellQuote(source), nil
	case "rename-branch":
		if !gitBranchPattern.MatchString(input.Branch) || !gitBranchPattern.MatchString(input.NewBranch) || strings.Contains(input.Branch, "..") || strings.Contains(input.NewBranch, "..") {
			return "", errors.New("分支名称无效")
		}
		// Branch rename is performed as one Git command. It does not switch the
		// working tree or require a second task, so the task remains atomic.
		return prefix + "branch -m " + shellQuote(input.Branch) + " " + shellQuote(input.NewBranch), nil
	case "delete-branch":
		if !gitBranchPattern.MatchString(input.Branch) {
			return "", errors.New("分支名称无效")
		}
		if strings.Contains(input.Branch, "..") {
			return "", errors.New("分支名称无效")
		}
		// Safe deletion refuses branches with unmerged commits. Force deletion
		// remains a separate explicit choice made in the confirmation dialog.
		flag := "-d"
		if input.Force {
			flag = "-D"
		}
		return prefix + "branch " + flag + " -- " + shellQuote(input.Branch), nil
	case "commit":
		message := shellQuote(input.Message)
		args := "commit "
		if input.Amend {
			args += "--amend "
		}
		command := prefix + args + "-m " + message
		if !input.StagedOnly {
			command = prefix + "add -A && " + command
		}
		return command, nil
	case "rebase", "cherry-pick", "revert":
		if !gitCommitPattern.MatchString(input.Commit) {
			return "", errors.New("提交哈希无效")
		}
		return prefix + input.Action + " " + shellQuote(input.Commit), nil
	case "stash":
		message := "Jeex Terminal 编辑器：拉取前自动暂存"
		if strings.TrimSpace(input.Message) != "" && len(input.Message) <= 200 && !strings.ContainsRune(input.Message, 0) {
			message = input.Message
		}
		return prefix + "stash push --include-untracked -m " + shellQuote(message), nil
	case "stash-pop":
		return prefix + "stash pop", nil
	}
	return "", errors.New("不支持的 Git 操作")
}

func (a *API) runGitTask(ctx context.Context, userID, hostID string, task store.GitTask, progress func(string)) (string, string, error) {
	var input gitTaskInput
	if err := json.Unmarshal([]byte(task.InputJSON), &input); err != nil {
		return "", "not_started", errors.New("Git 任务参数无效，请重新创建")
	}
	command, err := a.gitTasks.command(input)
	if err != nil {
		return "", "", err
	}
	progress("正在执行 " + input.Action + "…")
	lastProgress := time.Time{}
	output, err := a.agents.CommandStream(ctx, userID, hostID, command, func(delta string) error {
		if now := time.Now(); now.Sub(lastProgress) >= 250*time.Millisecond {
			progress(strings.TrimSpace(delta))
			lastProgress = now
		}
		return nil
	})
	remoteState := "local_confirmed"
	if input.Action == "push" || input.Action == "fetch" || input.Action == "pull" {
		remoteState = "remote_confirmed"
	}
	if input.Action == "stash" || input.Action == "stash-pop" {
		remoteState = "local_confirmed"
	}
	return output, remoteState, err
}

func (a *API) agentGitCapabilities(w http.ResponseWriter, r *http.Request) {
	repository := strings.TrimSpace(r.URL.Query().Get("repository"))
	if repository == "" || len(repository) > 4096 {
		writeError(w, http.StatusBadRequest, "invalid_repository", "Git 仓库路径无效")
		return
	}
	ctx, cancel := contextWithAgentTimeout(r, 15*time.Second)
	defer cancel()
	output, err := a.agents.Command(ctx, currentUser(r).ID, chi.URLParam(r, "id"), "git -C "+shellQuote(repository)+" --version")
	if err != nil {
		writeAgentError(w, err)
		return
	}
	version := strings.TrimSpace(output)
	major, minor := 0, 0
	if match := regexp.MustCompile(`([0-9]+)\.([0-9]+)`).FindStringSubmatch(version); len(match) == 3 {
		major, _ = strconv.Atoi(match[1])
		minor, _ = strconv.Atoi(match[2])
	}
	capabilities := map[string]bool{"switch": major > 2 || major == 2 && minor >= 23, "restore": major > 2 || major == 2 && minor >= 25, "pathFormat": major > 2 || major == 2 && minor >= 31}
	writeJSON(w, http.StatusOK, map[string]any{"version": version, "major": major, "minor": minor, "capabilities": capabilities})
}

func (a *API) agentGitCommitDetail(w http.ResponseWriter, r *http.Request) {
	repository := strings.TrimSpace(r.URL.Query().Get("repository"))
	hash := strings.TrimSpace(r.URL.Query().Get("hash"))
	if repository == "" || !gitCommitPattern.MatchString(hash) {
		writeError(w, http.StatusBadRequest, "invalid_commit", "提交参数无效")
		return
	}
	ctx, cancel := contextWithAgentTimeout(r, 30*time.Second)
	defer cancel()
	userID, hostID := currentUser(r).ID, chi.URLParam(r, "id")
	prefix := "git -C " + shellQuote(repository) + " "
	files, err := a.agents.Command(ctx, userID, hostID, prefix+"diff-tree --root --no-commit-id --name-status -r -z --first-parent "+shellQuote(hash))
	if err != nil {
		writeAgentError(w, err)
		return
	}
	meta, err := a.agents.Command(ctx, userID, hostID, prefix+"show -s --format='%H%x00%h%x00%P%x00%an%x00%ae%x00%aI%x00%cn%x00%ce%x00%cI%x00%B' "+shellQuote(hash))
	if err != nil {
		writeAgentError(w, err)
		return
	}
	parts := strings.SplitN(strings.TrimSuffix(meta, "\n"), "\x00", 10)
	if len(parts) != 10 {
		writeError(w, http.StatusBadGateway, "invalid_commit_detail", "提交详情格式无效")
		return
	}
	entries := parseGitNameStatus(files)
	writeJSON(w, http.StatusOK, map[string]any{"hash": parts[0], "shortHash": parts[1], "parents": strings.Fields(parts[2]), "author": parts[3], "authorEmail": parts[4], "authoredAt": parts[5], "committer": parts[6], "committerEmail": parts[7], "committedAt": parts[8], "message": strings.TrimSpace(parts[9]), "files": entries})
}

func (a *API) agentGitHistoryText(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	revision := strings.TrimSpace(q.Get("revision"))
	if revision != "0" && !gitHistoryRevisionPattern.MatchString(revision) {
		writeError(w, http.StatusBadRequest, "invalid_revision", "提交版本无效")
		return
	}
	ctx, cancel := contextWithAgentTimeout(r, 30*time.Second)
	defer cancel()
	content, exists, err := a.agents.GitText(ctx, currentUser(r).ID, chi.URLParam(r, "id"), strings.TrimSpace(q.Get("repository")), q.Get("path"), revision)
	if err != nil {
		writeAgentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"content": content, "exists": exists})
}

type gitCommitFile struct {
	Status       string `json:"status"`
	Path         string `json:"path"`
	OriginalPath string `json:"originalPath,omitempty"`
}

func parseGitNameStatus(value string) []gitCommitFile {
	fields := strings.Split(value, "\x00")
	result := make([]gitCommitFile, 0)
	for i := 0; i < len(fields); {
		status := strings.TrimSpace(fields[i])
		i++
		if status == "" || i >= len(fields) {
			continue
		}
		entry := gitCommitFile{Status: status[0:1], Path: fields[i]}
		i++
		if status[0] == 'R' || status[0] == 'C' {
			if i >= len(fields) {
				break
			}
			entry.OriginalPath = entry.Path
			entry.Path = fields[i]
			i++
		}
		if entry.Path != "" {
			result = append(result, entry)
		}
	}
	return result
}

func gitTaskJSON(value any) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

func gitTaskLabel(action string) string {
	labels := map[string]string{"fetch": "抓取远程", "pull": "拉取更新", "push": "推送提交", "switch": "切换分支", "checkout": "切换分支", "merge": "合并分支", "create-branch": "新建分支", "rename-branch": "重命名分支", "delete-branch": "删除分支", "commit": "创建提交", "rebase": "变基", "cherry-pick": "拣选提交", "revert": "回退提交", "stash": "暂存工作区", "stash-pop": "恢复暂存工作区"}
	if label := labels[action]; label != "" {
		return label
	}
	return fmt.Sprintf("Git 操作 %s", action)
}

// unstageGitPath handles repositories without a HEAD and older Git versions.
// The HEAD probe and index update execute in one shell so callers receive one
// deterministic command and one conflict result for the selected path.
func unstageGitPath(repository, path string) string {
	prefix := "git --no-optional-locks -C " + shellQuote(repository) + " --literal-pathspecs "
	spec := "."
	if path != "" {
		spec = shellQuote(path)
	}
	return "if " + prefix + "rev-parse --verify HEAD >/dev/null 2>&1; then " + prefix + "restore --staged -- " + spec + "; else " + prefix + "rm -r --cached -- " + spec + "; fi"
}
