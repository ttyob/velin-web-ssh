package api

import "net/http"

type sshKeyResponse struct {
	Available bool   `json:"available"`
	PublicKey string `json:"publicKey"`
	Location  string `json:"location"`
}

func (a *API) sshKeyStatus(w http.ResponseWriter, _ *http.Request) {
	if a.sshKeys == nil {
		writeError(w, http.StatusInternalServerError, "ssh_key_unavailable", "Jeex Terminal 专用 SSH 密钥管理未初始化")
		return
	}
	publicKey, available, err := a.sshKeys.Status()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "ssh_key_unavailable", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sshKeyResponse{Available: available, PublicKey: publicKey, Location: a.sshKeys.Location()})
}

func (a *API) generateSSHKey(w http.ResponseWriter, _ *http.Request) {
	if a.sshKeys == nil {
		writeError(w, http.StatusInternalServerError, "ssh_key_unavailable", "Jeex Terminal 专用 SSH 密钥管理未初始化")
		return
	}
	publicKey, err := a.sshKeys.Generate()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "ssh_key_generation_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sshKeyResponse{Available: true, PublicKey: publicKey, Location: a.sshKeys.Location()})
}
