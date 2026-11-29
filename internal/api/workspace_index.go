package api

import (
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

func (a *API) agentWorkspaceFiles(w http.ResponseWriter, r *http.Request) {
	root := cleanRemotePath(r.URL.Query().Get("root"))
	if !path.IsAbs(root) {
		writeError(w, http.StatusBadRequest, "invalid_path", "请选择绝对目录")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 20000
	}
	ctx, cancel := contextWithAgentTimeout(r, 30*time.Second)
	defer cancel()
	files, limited, err := a.agents.WorkspaceFiles(ctx, currentUser(r).ID, chi.URLParam(r, "id"), root, limit)
	if err != nil {
		if strings.Contains(err.Error(), "not a Git repository") {
			writeError(w, http.StatusConflict, "not_git_repository", "该目录不是 Git 仓库")
			return
		}
		writeAgentError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"root": root, "files": files, "limited": limited})
}
