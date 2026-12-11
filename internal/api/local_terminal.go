package api

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/ttyob/velin-web-ssh/internal/terminal"
)

func (a *API) localTerminalInfo(w http.ResponseWriter, r *http.Request) {
	if currentUser(r).Role != "admin" {
		writeError(w, 403, "forbidden", "本地终端仅供管理员使用")
		return
	}
	writeJSON(w, 200, terminal.LocalInfo())
}
func (a *API) createLocalTerminal(w http.ResponseWriter, r *http.Request) {
	u := currentUser(r)
	if u.Role != "admin" {
		writeError(w, 403, "forbidden", "本地终端仅供管理员使用")
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if utf8.RuneCountInString(in.Name) > 80 {
		writeError(w, 400, "invalid_name", "会话名称不能超过 80 个字符")
		return
	}
	meta, err := a.terminals.CreateLocal(r.Context(), u.ID, in.Name)
	if err != nil {
		writeError(w, 503, "local_terminal_unavailable", err.Error())
		return
	}
	writeJSON(w, 201, meta)
}
