package api

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/pkg/sftp"
	"github.com/ttyob/jeex-terminal/internal/security"
	"github.com/ttyob/jeex-terminal/internal/store"
)

const maxFileShareDownloadBytes = 1 << 30 // 1 GiB

var fileShareProtectedRoots = []string{
	"/bin", "/boot", "/dev", "/etc", "/lib", "/lib32", "/lib64", "/libx32",
	"/proc", "/root", "/run", "/sbin", "/sys", "/usr", "/var",
	"/System", "/Library", "/Applications", "/private", "/cores", "/selinux", "/snap", "/ostree",
}

type fileShareView struct {
	ID               string     `json:"id,omitempty"`
	HostID           string     `json:"hostID,omitempty"`
	SessionID        string     `json:"sessionID,omitempty"`
	FileName         string     `json:"fileName"`
	RemotePath       string     `json:"remotePath,omitempty"`
	HostName         string     `json:"hostName,omitempty"`
	FileSize         int64      `json:"fileSize,omitempty"`
	DownloadCount    int64      `json:"downloadCount,omitempty"`
	PasswordRequired bool       `json:"passwordRequired"`
	ExpiresAt        time.Time  `json:"expiresAt"`
	RevokedAt        *time.Time `json:"revokedAt,omitempty"`
	CreatedAt        time.Time  `json:"createdAt"`
	Active           bool       `json:"active"`
	Authorized       bool       `json:"authorized,omitempty"`
	CanManage        bool       `json:"canManage,omitempty"`
	URL              string     `json:"url,omitempty"`
}

func (a *API) createFileShare(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	hostID := chi.URLParam(r, "hostID")
	if _, err := a.store.Host(user.ID, hostID); err != nil {
		writeError(w, http.StatusNotFound, "host_not_found", "主机不存在")
		return
	}
	var input struct {
		Path             string `json:"path"`
		SessionID        string `json:"sessionID"`
		Password         string `json:"password"`
		ExpiresInMinutes int    `json:"expiresInMinutes"`
	}
	if !decode(w, r, &input) {
		return
	}
	sessionID := strings.TrimSpace(r.URL.Query().Get("session"))
	if sessionID == "" {
		sessionID = strings.TrimSpace(input.SessionID)
	}
	if sessionID != "" {
		session, err := a.store.Terminal(user.ID, sessionID)
		if err != nil || session.HostID != hostID {
			writeError(w, http.StatusBadRequest, "invalid_share_session", "分享会话不存在或不属于该主机")
			return
		}
	}
	remotePath, err := writableRemotePath(input.Path)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_share_path", "文件路径无效")
		return
	}
	client, err := a.openSFTP(r)
	if err != nil {
		writeError(w, http.StatusBadGateway, "sftp_connection_failed", err.Error())
		return
	}
	defer client.Close()
	realPath, err := client.RealPath(remotePath)
	if err != nil {
		writeError(w, http.StatusBadRequest, "share_file_unavailable", "无法解析要分享的文件路径")
		return
	}
	realPath, err = absoluteFileSharePath(realPath)
	if err != nil {
		writeError(w, http.StatusBadRequest, "share_file_unavailable", "无法确认分享文件的绝对路径")
		return
	}
	if fileSharePathProtected(realPath) {
		writeError(w, http.StatusForbidden, "share_path_protected", "系统目录中的文件不能分享")
		return
	}
	info, err := client.Lstat(realPath)
	if err != nil {
		writeError(w, http.StatusBadRequest, "share_file_unavailable", "无法读取要分享的文件")
		return
	}
	if info.IsDir() || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		writeError(w, http.StatusBadRequest, "share_file_unavailable", "只能分享普通文件")
		return
	}
	if info.Size() > maxFileShareDownloadBytes {
		writeError(w, http.StatusBadRequest, "share_file_unavailable", "文件超过 1 GiB 分享上限")
		return
	}
	if input.ExpiresInMinutes < 5 || input.ExpiresInMinutes > 30*24*60 {
		writeError(w, http.StatusBadRequest, "invalid_share_expiry", "分享有效期必须在 5 分钟至 30 天之间")
		return
	}
	if len([]rune(input.Password)) > 128 || (input.Password != "" && len([]rune(input.Password)) < 4) {
		writeError(w, http.StatusBadRequest, "invalid_share_password", "分享密码至少 4 个字符且不能超过 128 个字符")
		return
	}
	passwordHash := ""
	if input.Password != "" {
		passwordHash, err = security.HashPassword(input.Password)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "share_create_failed", "无法保护分享密码")
			return
		}
	}
	token, err := security.RandomToken(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "share_create_failed", "无法生成分享链接")
		return
	}
	tokenEnc, err := a.vault.Encrypt(token)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "share_create_failed", "无法保护分享链接")
		return
	}
	share := store.FileShare{
		ID: uuid.NewString(), UserID: user.ID, HostID: hostID, SessionID: sessionID,
		FileName: path.Base(realPath), RemotePath: realPath,
		FileSize:  info.Size(),
		TokenHash: security.TokenHash(token), TokenEnc: tokenEnc, PasswordHash: passwordHash,
		ExpiresAt: time.Now().UTC().Add(time.Duration(input.ExpiresInMinutes) * time.Minute),
		CreatedAt: time.Now().UTC(),
	}
	if err = a.store.CreateFileShare(share); err != nil {
		writeError(w, http.StatusInternalServerError, "share_create_failed", "创建分享失败")
		return
	}
	_ = a.store.Audit(user.ID, "file_share_created", "host", hostID, a.clientIP(r), map[string]any{
		"shareID": share.ID, "fileName": share.FileName, "expiresAt": share.ExpiresAt,
	})
	view := a.fileShareView(share, true)
	view.URL = "/file-share/" + token
	writeJSON(w, http.StatusCreated, view)
}

func (a *API) fileShares(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	values, err := a.store.FileShares(user.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "shares_unavailable", "读取分享记录失败")
		return
	}
	result := make([]fileShareView, 0, len(values))
	for _, value := range values {
		view := a.fileShareView(value, true)
		if host, hostErr := a.store.Host(user.ID, value.HostID); hostErr == nil {
			view.HostName = host.Name
		}
		if token, decryptErr := a.vault.Decrypt(value.TokenEnc); decryptErr == nil {
			view.URL = "/file-share/" + token
		}
		result = append(result, view)
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) revokeFileShare(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	share, err := a.store.RevokeFileShare(user.ID, chi.URLParam(r, "id"), time.Now().UTC())
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "share_not_found", "分享不存在")
		} else {
			writeError(w, http.StatusInternalServerError, "share_revoke_failed", "中止分享失败")
		}
		return
	}
	_ = a.store.Audit(user.ID, "file_share_revoked", "host", share.HostID, a.clientIP(r), map[string]any{"shareID": share.ID})
	writeJSON(w, http.StatusOK, a.fileShareView(share, true))
}

func (a *API) deleteFileShare(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	if err := a.store.DeleteFileShare(user.ID, chi.URLParam(r, "id")); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			writeError(w, http.StatusNotFound, "share_not_found", "分享不存在")
		} else {
			writeError(w, http.StatusInternalServerError, "share_delete_failed", "删除分享失败")
		}
		return
	}
	_ = a.store.Audit(user.ID, "file_share_deleted", "file_share", chi.URLParam(r, "id"), a.clientIP(r), nil)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *API) updateFileSharePassword(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	share, err := a.store.FileShareByID(user.ID, chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, "share_not_found", "分享不存在")
		return
	}
	if !fileShareActive(share, time.Now().UTC()) {
		writeError(w, http.StatusGone, "share_inactive", "分享已中止或过期")
		return
	}
	var input struct {
		Password string `json:"password"`
	}
	if !decode(w, r, &input) {
		return
	}
	if len([]rune(input.Password)) > 128 || (input.Password != "" && len([]rune(input.Password)) < 4) {
		writeError(w, http.StatusBadRequest, "invalid_share_password", "分享密码至少 4 个字符且不能超过 128 个字符")
		return
	}
	passwordHash := ""
	if input.Password != "" {
		passwordHash, err = security.HashPassword(input.Password)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "share_update_failed", "无法保护分享密码")
			return
		}
	}
	share, err = a.store.SetFileSharePassword(user.ID, share.ID, passwordHash)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "share_update_failed", "更新分享密码失败")
		return
	}
	_ = a.store.Audit(user.ID, "file_share_password_updated", "file_share", share.ID, a.clientIP(r), map[string]any{"passwordRequired": share.PasswordRequired})
	view := a.fileShareView(share, true)
	if host, hostErr := a.store.Host(user.ID, share.HostID); hostErr == nil {
		view.HostName = host.Name
	}
	if token, decryptErr := a.vault.Decrypt(share.TokenEnc); decryptErr == nil {
		view.URL = "/file-share/" + token
	}
	writeJSON(w, http.StatusOK, view)
}

func (a *API) publicFileShare(w http.ResponseWriter, r *http.Request) {
	share, err := a.loadFileShare(chi.URLParam(r, "token"))
	if err != nil {
		writeError(w, http.StatusNotFound, "share_not_found", "分享链接不存在")
		return
	}
	owner := a.isFileShareOwner(r, share)
	_, authorized := a.fileShareAccess(r, share)
	view := a.fileShareView(share, owner)
	view.Authorized = owner || authorized
	view.CanManage = owner
	if share.PasswordRequired && !view.Authorized {
		view.FileName = "受保护的文件"
	}
	writeJSON(w, http.StatusOK, view)
}

func (a *API) accessFileShare(w http.ResponseWriter, r *http.Request) {
	share, err := a.loadActiveFileShare(chi.URLParam(r, "token"))
	if err != nil {
		writeError(w, http.StatusGone, "share_inactive", "分享已中止或过期")
		return
	}
	var input struct {
		Password    string `json:"password"`
		DisplayName string `json:"displayName"`
	}
	if !decode(w, r, &input) {
		return
	}
	input.DisplayName = strings.TrimSpace(input.DisplayName)
	if input.DisplayName == "" {
		input.DisplayName = "访客"
	}
	if len([]rune(input.DisplayName)) > 40 || strings.ContainsRune(input.DisplayName, '\x00') {
		writeError(w, http.StatusBadRequest, "invalid_display_name", "访客名称无效")
		return
	}
	failureKey := share.ID + ":" + a.clientIP(r)
	if wait := a.shareFailureWait(failureKey); wait > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		writeError(w, http.StatusTooManyRequests, "share_access_locked", "密码错误次数过多，请稍后重试")
		return
	}
	if share.PasswordRequired && !security.VerifyPassword(share.PasswordHash, input.Password) {
		a.recordShareFailure(failureKey)
		writeError(w, http.StatusUnauthorized, "invalid_share_password", "分享密码错误")
		return
	}
	a.clearShareFailure(failureKey)
	accessToken, err := security.RandomToken(32)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "share_access_failed", "无法建立分享访问会话")
		return
	}
	now := time.Now().UTC()
	access := store.FileShareAccess{
		TokenHash: security.TokenHash(accessToken), ShareID: share.ID, DisplayName: input.DisplayName,
		IP: a.clientIP(r), UserAgent: r.UserAgent(), ExpiresAt: share.ExpiresAt, CreatedAt: now, LastSeenAt: now,
	}
	if err = a.store.CreateFileShareAccess(access); err != nil {
		writeError(w, http.StatusInternalServerError, "share_access_failed", "无法建立分享访问会话")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: fileShareCookieName(share.ID), Value: accessToken, Path: "/", HttpOnly: true,
		Secure: a.cfg.CookieSecure, SameSite: http.SameSiteLaxMode, Expires: share.ExpiresAt,
	})
	view := a.fileShareView(share, false)
	view.Authorized = true
	writeJSON(w, http.StatusOK, view)
}

func (a *API) downloadFileShare(w http.ResponseWriter, r *http.Request) {
	share, err := a.loadActiveFileShare(chi.URLParam(r, "token"))
	if err != nil {
		writeError(w, http.StatusGone, "share_inactive", "分享已中止或过期")
		return
	}
	owner := a.isFileShareOwner(r, share)
	if !owner {
		if _, authorized := a.fileShareAccess(r, share); !authorized {
			writeError(w, http.StatusUnauthorized, "share_access_required", "请先验证分享密码")
			return
		}
	}
	storedPath, pathErr := absoluteFileSharePath(share.RemotePath)
	if pathErr != nil || fileSharePathProtected(storedPath) {
		writeError(w, http.StatusForbidden, "share_path_protected", "系统目录中的文件不能分享")
		return
	}
	client, err := a.openFileShareSFTP(r.Context(), share)
	if err != nil {
		writeError(w, http.StatusBadGateway, "sftp_connection_failed", "无法连接远程主机，请稍后重试")
		return
	}
	defer client.Close()
	info, err := client.Lstat(storedPath)
	if err != nil || info.IsDir() || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		writeError(w, http.StatusBadRequest, "share_file_unavailable", "分享文件已不可用")
		return
	}
	if info.Size() > maxFileShareDownloadBytes {
		writeError(w, http.StatusRequestEntityTooLarge, "share_file_too_large", "分享文件已超过 1 GiB 下载上限")
		return
	}
	file, err := client.Open(storedPath)
	if err != nil {
		writeError(w, http.StatusBadGateway, "sftp_open_failed", "无法读取分享文件")
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": share.FileName}))
	if written, writeErr := file.WriteTo(w); writeErr == nil && written == info.Size() {
		_ = a.store.IncrementFileShareDownload(share.ID)
	}
}

func (a *API) openFileShareSFTP(ctx context.Context, share store.FileShare) (*sftpConnection, error) {
	if share.SessionID != "" {
		if session, err := a.terminals.Get(share.UserID, share.SessionID); err == nil && session.Meta().HostID == share.HostID {
			if sshClient := session.SSHClient(); sshClient != nil {
				if client, sftpErr := sftp.NewClient(sshClient); sftpErr == nil {
					return &sftpConnection{Client: client, ssh: sshClient}, nil
				}
			}
		}
	}
	sshClient, _, err := a.terminals.DialSaved(ctx, share.UserID, share.HostID)
	if err != nil {
		return nil, err
	}
	client, err := sftp.NewClient(sshClient)
	if err != nil {
		_ = sshClient.Close()
		return nil, err
	}
	return &sftpConnection{Client: client, ssh: sshClient, closeSSH: true}, nil
}

func fileSharePathProtected(remotePath string) bool {
	if !path.IsAbs(remotePath) {
		return true
	}
	clean := path.Clean(remotePath)
	for _, root := range fileShareProtectedRoots {
		if clean == root || strings.HasPrefix(clean, root+"/") {
			return true
		}
	}
	return false
}

func absoluteFileSharePath(remotePath string) (string, error) {
	clean := path.Clean(strings.TrimSpace(remotePath))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || !path.IsAbs(clean) || strings.ContainsRune(clean, '\x00') {
		return "", errors.New("file share path must be absolute")
	}
	return clean, nil
}

func (a *API) loadFileShare(token string) (store.FileShare, error) {
	if len(token) < 32 || len(token) > 128 || strings.ContainsRune(token, '\x00') {
		return store.FileShare{}, sql.ErrNoRows
	}
	return a.store.FileShareByTokenHash(security.TokenHash(token))
}

func (a *API) loadActiveFileShare(token string) (store.FileShare, error) {
	share, err := a.loadFileShare(token)
	if err != nil {
		return share, err
	}
	now := time.Now().UTC()
	if !fileShareActive(share, now) {
		a.closeInactiveFileShare(share, now, "")
		return share, errors.New("share inactive")
	}
	return share, nil
}

func fileShareActive(share store.FileShare, now time.Time) bool {
	return share.RevokedAt == nil && share.ExpiresAt.After(now)
}

func (a *API) closeInactiveFileShare(share store.FileShare, now time.Time, ip string) {
	if share.RevokedAt != nil {
		return
	}
	_, err := a.store.RevokeFileShare(share.UserID, share.ID, now)
	if err != nil {
		return
	}
	_ = a.store.Audit(share.UserID, "file_share_expired", "host", share.HostID, ip, map[string]any{
		"shareID": share.ID, "expiresAt": share.ExpiresAt,
	})
}

func (a *API) fileShareAccess(r *http.Request, share store.FileShare) (store.FileShareAccess, bool) {
	cookie, err := r.Cookie(fileShareCookieName(share.ID))
	if err != nil || cookie.Value == "" {
		return store.FileShareAccess{}, false
	}
	access, err := a.store.FileShareAccess(security.TokenHash(cookie.Value), share.ID, time.Now().UTC())
	return access, err == nil
}

func (a *API) isFileShareOwner(r *http.Request, share store.FileShare) bool {
	user, _, err := a.currentAuthSession(r)
	return err == nil && !user.Disabled && !user.SessionLocked && user.ID == share.UserID
}

func fileShareCookieName(shareID string) string {
	return "jeex_terminal_file_share_" + strings.ReplaceAll(shareID, "-", "")
}

func (a *API) fileShareView(share store.FileShare, owner bool) fileShareView {
	view := fileShareView{
		FileName:         share.FileName,
		PasswordRequired: share.PasswordRequired,
		ExpiresAt:        share.ExpiresAt, RevokedAt: share.RevokedAt, CreatedAt: share.CreatedAt,
		Active: fileShareActive(share, time.Now()),
	}
	if owner {
		view.ID = share.ID
		view.HostID = share.HostID
		view.SessionID = share.SessionID
		view.RemotePath = share.RemotePath
		view.FileSize = share.FileSize
		view.DownloadCount = share.DownloadCount
	}
	return view
}

func (a *API) expireFileShares() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for now := range ticker.C {
		shares, err := a.store.FileSharesNeedingClosure(now.UTC())
		if err != nil {
			continue
		}
		for _, share := range shares {
			a.closeInactiveFileShare(share, now.UTC(), "")
		}
	}
}

func (a *API) fileSharePage(w http.ResponseWriter, r *http.Request) {
	dist := a.cfg.WebFS
	if dist == nil {
		dist = os.DirFS(a.cfg.WebDist)
	}
	if _, err := fs.Stat(dist, "index.html"); err == nil {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeFileFS(w, r, dist, "index.html")
		return
	}
	http.Error(w, "Jeex Terminal frontend has not been built", http.StatusServiceUnavailable)
}
