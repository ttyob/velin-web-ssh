package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/ttyob/velin-web-ssh/internal/agent"
)

func (a *API) agentGitStatus(w http.ResponseWriter, r *http.Request) {
	repository := r.URL.Query().Get("repository")
	ctx, cancel := contextWithAgentTimeout(r, 60*time.Second)
	defer cancel()
	output, err := a.agents.GitStatus(ctx, currentUser(r).ID, chi.URLParam(r, "id"), repository)
	if err != nil {
		writeAgentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": output})
}

func (a *API) agentGitText(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := contextWithAgentTimeout(r, 30*time.Second)
	defer cancel()
	q := r.URL.Query()
	if q.Get("mode") == "info" {
		info, err := a.agents.GitFileInfo(ctx, currentUser(r).ID, chi.URLParam(r, "id"), q.Get("repository"), q.Get("path"), q.Get("revision"))
		if err != nil {
			writeAgentError(w, err)
			return
		}
		if info.Exists && info.Mode != "" {
			writeJSON(w, http.StatusOK, map[string]any{"exists": info.Exists, "size": info.Size, "kind": info.Kind, "mode": info.Mode})
			return
		}
		writeJSON(w, http.StatusOK, info)
		return
	}
	if q.Get("mode") == "image" {
		content, contentType, err := a.agents.GitPreviewImage(ctx, currentUser(r).ID, chi.URLParam(r, "id"), q.Get("repository"), q.Get("path"), q.Get("revision"))
		if err != nil {
			writeAgentError(w, err)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "private, no-store")
		_, _ = w.Write([]byte(content))
		return
	}
	content, exists, err := a.agents.GitText(ctx, currentUser(r).ID, chi.URLParam(r, "id"), q.Get("repository"), q.Get("path"), q.Get("revision"))
	if err != nil {
		writeAgentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"content": content, "exists": exists})
}

func (a *API) agentGitIndexEdit(w http.ResponseWriter, r *http.Request) {
	var in agent.GitIndexEdit
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 26<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&in); err != nil {
		writeError(w, 400, "invalid_json", "请求格式无效")
		return
	}
	ctx, cancel := contextWithAgentTimeout(r, 30*time.Second)
	defer cancel()
	if err := a.agents.EditGitIndex(ctx, currentUser(r).ID, chi.URLParam(r, "id"), in); err != nil {
		writeError(w, 409, "git_index_changed", err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (a *API) agentGitMerge(w http.ResponseWriter, r *http.Request) {
	repository := strings.TrimSpace(r.URL.Query().Get("repository"))
	if repository == "" || len(repository) > 4096 {
		writeError(w, http.StatusBadRequest, "invalid_repository", "Git 仓库路径无效")
		return
	}
	ctx, cancel := contextWithAgentTimeout(r, 45*time.Second)
	defer cancel()
	session, err := a.agents.GitMergeSession(ctx, currentUser(r).ID, chi.URLParam(r, "id"), repository)
	if err != nil {
		writeAgentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, session)
}

func (a *API) agentGitMergeResolve(w http.ResponseWriter, r *http.Request) {
	var input agent.GitMergeResolve
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "合并解决请求格式无效")
		return
	}
	ctx, cancel := contextWithAgentTimeout(r, 30*time.Second)
	defer cancel()
	if err := a.agents.ResolveGitMerge(ctx, currentUser(r).ID, chi.URLParam(r, "id"), input); err != nil {
		if errors.Is(err, agent.ErrInvalidGitMergeRequest) {
			writeError(w, http.StatusBadRequest, "invalid_git_merge_request", err.Error())
			return
		}
		writeError(w, http.StatusConflict, "git_merge_resolve_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *API) agentGitMergeStages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	repository, file := strings.TrimSpace(q.Get("repository")), q.Get("path")
	ctx, cancel := contextWithAgentTimeout(r, 20*time.Second)
	defer cancel()
	stages, fingerprint, worktreeVersion, err := a.agents.ReadMergeStages(ctx, currentUser(r).ID, chi.URLParam(r, "id"), repository, file)
	if err != nil {
		writeAgentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"stages": stages, "fingerprint": fingerprint, "worktreeVersion": worktreeVersion})
}
