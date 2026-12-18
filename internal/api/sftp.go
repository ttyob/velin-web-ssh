package api

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/pkg/sftp"
	"github.com/ttyob/jeex-terminal/internal/filepreview"
	"golang.org/x/crypto/ssh"
)

const maxEditableTextSize = 2 << 20
const maxPreviewImageSize = 32 << 20

// sftpUploadConcurrency is the number of in-flight SFTP write packets per
// upload request. The protocol default writes one 32 KiB packet per round trip,
// which caps throughput at roughly 32 KiB per RTT.
const sftpUploadConcurrency = 24

var errRemoteFileNotFound = errors.New("remote file not found")

type sftpConnection struct {
	*sftp.Client
	ssh      *ssh.Client
	closeSSH bool
	pool     *sftpPool
	poolKey  string
}

func (c *sftpConnection) Close() error {
	err := c.Client.Close()
	if c.pool != nil {
		c.pool.put(c.poolKey, c)
		return err
	}
	if c.closeSSH {
		_ = c.ssh.Close()
	}
	return err
}

// sftpPool keeps one dedicated SSH connection per user/host alive between
// requests. Without it every upload chunk and every directory listing paid for
// a full TCP + SSH handshake, which is what made transfers feel sluggish.
type sftpPool struct {
	mu   sync.Mutex
	idle map[string]*sftpConnection
}

const sftpIdleTimeout = 90 * time.Second

func (a *API) sftpPool() *sftpPool {
	a.sftpOnce.Do(func() { a.sftpPoolIdle = &sftpPool{idle: make(map[string]*sftpConnection)} })
	return a.sftpPoolIdle
}

func (p *sftpPool) take(key string) *sftpConnection {
	p.mu.Lock()
	defer p.mu.Unlock()
	connection := p.idle[key]
	if connection != nil {
		delete(p.idle, key)
	}
	return connection
}

func (p *sftpPool) put(key string, connection *sftpConnection) {
	p.mu.Lock()
	if existing := p.idle[key]; existing == nil {
		connection.pool, connection.poolKey = p, key
		p.idle[key] = connection
		p.mu.Unlock()
		time.AfterFunc(sftpIdleTimeout, func() { p.expire(key, connection) })
		return
	}
	p.mu.Unlock()
	// A second idle connection for the same host is redundant.
	_ = connection.ssh.Close()
}

func (p *sftpPool) expire(key string, connection *sftpConnection) {
	p.mu.Lock()
	if p.idle[key] == connection {
		delete(p.idle, key)
	} else {
		connection = nil
	}
	p.mu.Unlock()
	if connection != nil {
		_ = connection.ssh.Close()
	}
}

func (a *API) openSFTP(r *http.Request) (*sftpConnection, error) {
	return a.openSFTPWith(r, nil)
}

func (a *API) openSFTPWith(r *http.Request, options []sftp.ClientOption) (*sftpConnection, error) {
	if sessionID := strings.TrimSpace(r.URL.Query().Get("session")); sessionID != "" {
		session, err := a.terminals.Get(currentUser(r).ID, sessionID)
		if err != nil {
			return nil, errors.New("terminal connection is not available")
		}
		if session.Meta().HostID != chi.URLParam(r, "hostID") {
			return nil, errors.New("terminal does not belong to this host")
		}
		client := session.SSHClient()
		if client == nil {
			return nil, errors.New("terminal connection is not available")
		}
		result, err := sftp.NewClient(client, options...)
		if err != nil {
			return nil, err
		}
		return &sftpConnection{Client: result, ssh: client}, nil
	}
	userID, hostID := currentUser(r).ID, chi.URLParam(r, "hostID")
	key := userID + "|" + hostID
	pool := a.sftpPool()
	if pooled := pool.take(key); pooled != nil {
		if _, err := pooled.Client.Getwd(); err == nil {
			if len(options) == 0 {
				return pooled, nil
			}
			// Cached connections were opened with default options, so rebuild
			// the SFTP channel on the same SSH transport.
			_ = pooled.Client.Close()
			if result, err := sftp.NewClient(pooled.ssh, options...); err == nil {
				return &sftpConnection{Client: result, ssh: pooled.ssh, closeSSH: true, pool: pool, poolKey: key}, nil
			}
		}
		_ = pooled.ssh.Close()
	}
	client, _, err := a.terminals.DialSaved(r.Context(), userID, hostID)
	if err != nil {
		return nil, err
	}
	result, err := sftp.NewClient(client, options...)
	if err != nil {
		client.Close()
		return nil, err
	}
	return &sftpConnection{Client: result, ssh: client, closeSSH: true, pool: pool, poolKey: key}, nil
}

func cleanRemotePath(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "."
	}
	return path.Clean(value)
}

func writableRemotePath(value string) (string, error) {
	raw := strings.TrimSpace(value)
	if raw == "" || strings.ContainsRune(raw, '\x00') || len(raw) > 4096 {
		return "", errors.New("invalid remote path")
	}
	cleaned := path.Clean(raw)
	if cleaned == "." || cleaned == "/" || cleaned == ".." || strings.Trim(cleaned, "/") == ".." {
		return "", errors.New("refusing root or parent path")
	}
	return cleaned, nil
}

func (a *API) sftpList(w http.ResponseWriter, r *http.Request) {
	client, err := a.openSFTP(r)
	if err != nil {
		writeError(w, 502, "sftp_connection_failed", err.Error())
		return
	}
	defer client.Close()
	dir := cleanRemotePath(r.URL.Query().Get("path"))
	if dir == "." {
		// When opened from a live terminal or AI session without an explicit path,
		// start in that session's current working directory instead of $HOME.
		if sessionID := strings.TrimSpace(r.URL.Query().Get("session")); sessionID != "" {
			if sessionDir := a.resolveSessionWorkingDir(r.Context(), currentUser(r).ID, sessionID, client.Client); sessionDir != "" {
				if info, statErr := client.Stat(sessionDir); statErr == nil && info.IsDir() {
					dir = sessionDir
				}
			}
		}
	}
	if dir == "." {
		// Win32-OpenSSH reports the home directory through realpath only; without
		// this the tree opens at a literal "." for Windows hosts.
		if wd, wdErr := client.Getwd(); wdErr == nil && strings.TrimSpace(wd) != "" {
			dir = wd
		}
	}
	entries, err := client.ReadDir(dir)
	if err != nil {
		writeError(w, 502, "sftp_list_failed", err.Error())
		return
	}
	out := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		out = append(out, map[string]any{"name": entry.Name(), "path": path.Join(dir, entry.Name()), "size": entry.Size(), "mode": entry.Mode().String(), "directory": entry.IsDir(), "symlink": entry.Mode()&os.ModeSymlink != 0, "modifiedAt": entry.ModTime()})
	}
	writeJSON(w, 200, map[string]any{"path": dir, "entries": out})
}

func (a *API) resolveSessionWorkingDir(parentCtx context.Context, userID, sessionID string, sftpClient *sftp.Client) string {
	live, err := a.terminals.Get(userID, sessionID)
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(parentCtx, 3*time.Second)
	defer cancel()

	dir := ""
	if bridgeDir, dirErr := live.BridgeDirectory(ctx); dirErr == nil {
		dir = strings.TrimSpace(bridgeDir)
	}
	// If an AI CLI is running in the foreground, prefer its own cwd so the file
	// manager matches the project directory shown in the AI header.
	if lines, procErr := live.ForegroundCommandLines(ctx); procErr == nil {
		if cli, _ := detectAICLI(lines); cli != "" {
			meta, sshClient := live.Meta(), live.SSHClient()
			if sshClient != nil && sftpClient != nil && meta.SessionMode != "normal" {
				command := "tmux -L " + shellQuote(meta.TmuxSocket) + " display-message -p -t " + shellQuote(meta.TmuxName) + " '#{pane_pid}'"
				if panePID, paneErr := runRemoteCommand(ctx, sshClient, command, nil); paneErr == nil {
					if cwd, cwdErr := foregroundCLIDirectory(ctx, sftpClient, "/proc", strings.TrimSpace(panePID), cli); cwdErr == nil && cwd != "" {
						dir = cwd
					}
				}
			}
		}
	}
	if dir == "" {
		return ""
	}
	cleaned := cleanRemotePath(dir)
	if cleaned == "." {
		return ""
	}
	return cleaned
}

func (a *API) sftpDownload(w http.ResponseWriter, r *http.Request) {
	client, err := a.openSFTP(r)
	if err != nil {
		writeError(w, 502, "sftp_connection_failed", err.Error())
		return
	}
	defer client.Close()
	remotePath := cleanRemotePath(r.URL.Query().Get("path"))
	info, err := client.Lstat(remotePath)
	if err != nil || info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		writeError(w, 400, "invalid_download", "只能下载普通文件")
		return
	}
	file, err := client.Open(remotePath)
	if err != nil {
		writeError(w, 502, "sftp_open_failed", err.Error())
		return
	}
	defer file.Close()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", stringInt(info.Size()))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": path.Base(remotePath)}))
	_, _ = io.Copy(w, file)
}

func imagePreviewETag(info os.FileInfo) string {
	return fmt.Sprintf(`"sftp-%x-%x"`, info.Size(), info.ModTime().UnixNano())
}

func imagePreviewContentType(file *sftp.File, remotePath string) (string, error) {
	header := make([]byte, 512)
	read, err := file.Read(header)
	if err != nil && err != io.EOF {
		return "", err
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	detected := http.DetectContentType(header[:read])
	if strings.HasPrefix(detected, "image/") && detected != "image/svg+xml" {
		return detected, nil
	}
	// Newer formats may be reported as application/octet-stream by Go's
	// sniffer, so use a short extension allowlist as a fallback.
	allowed := map[string]string{
		".avif": "image/avif", ".bmp": "image/bmp", ".gif": "image/gif",
		".jpe": "image/jpeg", ".jpeg": "image/jpeg", ".jpg": "image/jpeg",
		".png": "image/png", ".webp": "image/webp",
	}
	if contentType, ok := allowed[strings.ToLower(path.Ext(remotePath))]; ok && detected == "application/octet-stream" {
		return contentType, nil
	}
	return "", errors.New("文件不是支持的图片格式")
}

func (a *API) sftpPreviewImage(w http.ResponseWriter, r *http.Request) {
	client, err := a.openSFTP(r)
	if err != nil {
		writeError(w, 502, "sftp_connection_failed", err.Error())
		return
	}
	defer client.Close()
	remotePath := cleanRemotePath(r.URL.Query().Get("path"))
	info, err := client.Lstat(remotePath)
	if err != nil || info.IsDir() || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		writeError(w, 400, "invalid_image_preview", "只能预览普通图片文件")
		return
	}
	if info.Size() <= 0 || info.Size() > maxPreviewImageSize {
		writeError(w, http.StatusRequestEntityTooLarge, "image_preview_too_large", "图片为空或超过 32 MiB 预览上限")
		return
	}
	file, err := client.Open(remotePath)
	if err != nil {
		writeError(w, 502, "sftp_open_failed", err.Error())
		return
	}
	defer file.Close()
	contentType, err := imagePreviewContentType(file, remotePath)
	if err != nil {
		writeError(w, 400, "invalid_image_preview", err.Error())
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", stringInt(info.Size()))
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("Cache-Control", "private, no-cache, must-revalidate")
	w.Header().Set("ETag", imagePreviewETag(info))
	w.Header().Set("Last-Modified", info.ModTime().UTC().Format(http.TimeFormat))
	_, _ = io.CopyN(w, file, info.Size())
}

func editableTextVersion(content []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(content))
}

func remoteFileStatVersion(info os.FileInfo) string {
	return fmt.Sprintf("stat:%d:%d:%d", info.Size(), info.ModTime().UnixNano(), info.Mode().Perm())
}

func readRemoteTextFile(client *sftp.Client, remotePath string, allowOversize bool) ([]byte, os.FileInfo, bool, error) {
	info, err := client.Lstat(remotePath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil, false, fmt.Errorf("%w: %s", errRemoteFileNotFound, remotePath)
		}
		return nil, nil, false, err
	}
	if info.IsDir() || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
		return nil, nil, false, errors.New("只能编辑普通文本文件")
	}
	if info.Size() > maxEditableTextSize && !allowOversize {
		return nil, nil, false, errors.New("文件超过 2 MiB 在线编辑上限")
	}
	file, err := client.Open(remotePath)
	if err != nil {
		return nil, nil, false, err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxEditableTextSize+1))
	if err != nil {
		return nil, nil, false, err
	}
	if len(content) > maxEditableTextSize && !allowOversize {
		return nil, nil, false, errors.New("文件超过 2 MiB 在线编辑上限")
	}
	truncated := len(content) > maxEditableTextSize || info.Size() > maxEditableTextSize
	if len(content) > maxEditableTextSize {
		content = content[:maxEditableTextSize]
		for len(content) > 0 && !utf8.Valid(content) && maxEditableTextSize-len(content) < utf8.UTFMax {
			content = content[:len(content)-1]
		}
	}
	if !utf8.Valid(content) || strings.IndexByte(string(content), 0) >= 0 {
		return nil, nil, false, errors.New("文件不是有效的 UTF-8 文本")
	}
	return content, info, truncated, nil
}

func readEditableRemoteFile(client *sftp.Client, remotePath string) ([]byte, os.FileInfo, error) {
	content, info, _, err := readRemoteTextFile(client, remotePath, false)
	return content, info, err
}

func (a *API) sftpReadText(w http.ResponseWriter, r *http.Request) {
	client, err := a.openSFTP(r)
	if err != nil {
		writeError(w, 502, "sftp_connection_failed", err.Error())
		return
	}
	defer client.Close()
	remotePath := cleanRemotePath(r.URL.Query().Get("path"))
	if r.URL.Query().Get("mode") == "info" {
		info, err := client.Lstat(remotePath)
		if os.IsNotExist(err) {
			writeJSON(w, 200, filepreview.Info{Kind: "text"})
			return
		}
		if err != nil {
			writeError(w, 400, "file_info_unavailable", err.Error())
			return
		}
		if !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			writeJSON(w, 200, filepreview.Info{Exists: true, Size: info.Size(), Kind: "unsupported"})
			return
		}
		file, err := client.Open(remotePath)
		if err != nil {
			writeError(w, 400, "file_info_unavailable", err.Error())
			return
		}
		defer file.Close()
		header, err := io.ReadAll(io.LimitReader(file, 4096))
		if err != nil {
			writeError(w, 400, "file_info_unavailable", err.Error())
			return
		}
		metadata := filepreview.Inspect(remotePath, info.Size(), header)
		metadata.Mode = "100644"
		if info.Mode().Perm()&0o111 != 0 {
			metadata.Mode = "100755"
		}
		writeJSON(w, 200, metadata)
		return
	}
	previewOnly := r.URL.Query().Get("preview") == "1"
	content, info, truncated, err := readRemoteTextFile(client.Client, remotePath, previewOnly)
	if err != nil {
		if errors.Is(err, errRemoteFileNotFound) {
			writeError(w, http.StatusNotFound, "file_not_found", "远程文件已被删除")
			return
		}
		writeError(w, 400, "text_file_unavailable", err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{
		"path": remotePath, "content": string(content), "version": editableTextVersion(content),
		"statVersion": remoteFileStatVersion(info), "size": info.Size(), "modifiedAt": info.ModTime(), "truncated": truncated, "readOnly": truncated,
	})
}

func (a *API) sftpWriteText(w http.ResponseWriter, r *http.Request) {
	remotePath, pathErr := writableRemotePath(r.URL.Query().Get("path"))
	if pathErr != nil {
		writeError(w, 400, "invalid_path", "请指定远程文件路径")
		return
	}
	expectedVersion := strings.Trim(strings.TrimSpace(r.Header.Get("If-Match")), "\"")
	if expectedVersion == "" {
		writeError(w, http.StatusPreconditionRequired, "file_version_required", "缺少文件版本，已拒绝保存")
		return
	}
	content, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxEditableTextSize+1))
	if err != nil || len(content) > maxEditableTextSize {
		writeError(w, http.StatusRequestEntityTooLarge, "text_file_too_large", "文件超过 2 MiB 在线编辑上限")
		return
	}
	if !utf8.Valid(content) || strings.IndexByte(string(content), 0) >= 0 {
		writeError(w, 400, "invalid_text_file", "只能保存有效的 UTF-8 文本")
		return
	}
	if len(content) == 0 && r.Header.Get("X-Jeex Terminal-Allow-Empty") != "true" {
		writeError(w, 400, "empty_file_confirmation_required", "清空文件需要明确确认")
		return
	}

	client, err := a.openSFTP(r)
	if err != nil {
		writeError(w, 502, "sftp_connection_failed", err.Error())
		return
	}
	defer client.Close()
	current, info, err := readEditableRemoteFile(client.Client, remotePath)
	if err != nil {
		if errors.Is(err, errRemoteFileNotFound) {
			writeError(w, http.StatusNotFound, "file_not_found", "远程文件已被删除，无法覆盖保存")
			return
		}
		writeError(w, 400, "text_file_unavailable", err.Error())
		return
	}
	if editableTextVersion(current) != expectedVersion {
		writeError(w, http.StatusConflict, "file_changed", "远程文件已被其他操作修改，请重新加载后再编辑")
		return
	}
	if string(current) == string(content) {
		writeJSON(w, 200, map[string]any{"path": remotePath, "version": expectedVersion, "bytes": len(content)})
		return
	}

	tempPath := path.Join(path.Dir(remotePath), ".jeex-terminal-edit-"+uuid.NewString()+".tmp")
	temp, err := client.OpenFile(tempPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		writeError(w, 502, "text_save_failed", err.Error())
		return
	}
	cleanup := true
	defer func() {
		_ = temp.Close()
		if cleanup {
			_ = client.Remove(tempPath)
		}
	}()
	if err = temp.Chmod(info.Mode().Perm()); err == nil {
		_, err = temp.Write(content)
	}
	if err == nil {
		err = temp.Sync()
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		writeError(w, 502, "text_save_failed", err.Error())
		return
	}
	// PosixRename replaces the inode. Preserve owner/group and timestamps when
	// the SFTP server exposes them. A metadata failure is reported separately
	// because the file content has not yet been replaced.
	metadataWarning := ""
	if raw, ok := info.Sys().(*sftp.FileStat); ok {
		if chownErr := client.Chown(tempPath, int(raw.UID), int(raw.GID)); chownErr != nil {
			metadataWarning = "无法保留文件所有者或用户组"
		}
		if timeErr := client.Chtimes(tempPath, raw.AccessTime(), raw.ModTime()); timeErr != nil {
			if metadataWarning == "" {
				metadataWarning = "无法保留文件访问和修改时间"
			}
		} else if len(raw.Extended) > 0 && metadataWarning == "" {
			metadataWarning = "远程服务器未通过 SFTP 提供扩展属性复制能力，ACL、xattr 或 SELinux 标签可能需要手动检查"
		}
	}
	latest, _, err := readEditableRemoteFile(client.Client, remotePath)
	if errors.Is(err, errRemoteFileNotFound) {
		writeError(w, http.StatusNotFound, "file_not_found", "远程文件在保存期间被删除，原文件未被覆盖")
		return
	}
	if err != nil || editableTextVersion(latest) != expectedVersion {
		writeError(w, http.StatusConflict, "file_changed", "远程文件在保存期间发生变化，原文件未被覆盖")
		return
	}
	if err = client.PosixRename(tempPath, remotePath); err != nil {
		writeError(w, 502, "atomic_replace_unsupported", "远程服务器不支持安全的原子替换，原文件未被修改")
		return
	}
	cleanup = false
	version := editableTextVersion(content)
	statVersion := ""
	if savedInfo, statErr := client.Lstat(remotePath); statErr == nil {
		statVersion = remoteFileStatVersion(savedInfo)
	} else if metadataWarning == "" {
		metadataWarning = "文件已保存，但无法重新读取修改时间；自动同步将使用内容版本确认"
	}
	writeJSON(w, 200, map[string]any{"path": remotePath, "version": version, "statVersion": statVersion, "bytes": len(content), "metadataWarning": metadataWarning})
}

type sftpVersionRequest struct {
	Paths []string `json:"paths"`
}

func (a *API) sftpVersions(w http.ResponseWriter, r *http.Request) {
	var input sftpVersionRequest
	if !decode(w, r, &input) {
		return
	}
	if len(input.Paths) == 0 || len(input.Paths) > 200 {
		writeError(w, http.StatusBadRequest, "invalid_version_paths", "一次需要检查 1 到 200 个文件")
		return
	}
	client, err := a.openSFTP(r)
	if err != nil {
		writeError(w, 502, "sftp_connection_failed", err.Error())
		return
	}
	defer client.Close()
	type version struct {
		Path       string `json:"path"`
		Exists     bool   `json:"exists"`
		Version    string `json:"version,omitempty"`
		Size       int64  `json:"size,omitempty"`
		ModifiedAt any    `json:"modifiedAt,omitempty"`
		Error      string `json:"error,omitempty"`
	}
	result := make([]version, 0, len(input.Paths))
	for _, raw := range input.Paths {
		remotePath := cleanRemotePath(raw)
		if !path.IsAbs(remotePath) {
			result = append(result, version{Path: remotePath, Error: "路径必须是绝对路径"})
			continue
		}
		info, statErr := client.Lstat(remotePath)
		if os.IsNotExist(statErr) {
			result = append(result, version{Path: remotePath, Exists: false})
			continue
		}
		if statErr != nil {
			result = append(result, version{Path: remotePath, Error: statErr.Error()})
			continue
		}
		if info.IsDir() || !info.Mode().IsRegular() || info.Mode()&os.ModeSymlink != 0 {
			result = append(result, version{Path: remotePath, Exists: true, Size: info.Size(), Error: "不是可编辑的普通文件"})
			continue
		}
		// The version is deliberately a stable composite of stat data. It is
		// used only to decide whether a full text download is needed; saves keep
		// the stronger content hash precondition.
		token := remoteFileStatVersion(info)
		result = append(result, version{Path: remotePath, Exists: true, Version: token, Size: info.Size(), ModifiedAt: info.ModTime()})
	}
	writeJSON(w, http.StatusOK, map[string]any{"files": result})
}

func (a *API) sftpUpload(w http.ResponseWriter, r *http.Request) {
	client, err := a.openSFTPWith(r, []sftp.ClientOption{sftp.UseConcurrentWrites(true), sftp.MaxConcurrentRequestsPerFile(sftpUploadConcurrency)})
	if err != nil {
		writeError(w, 502, "sftp_connection_failed", err.Error())
		return
	}
	defer client.Close()
	remotePath, pathErr := writableRemotePath(r.URL.Query().Get("path"))
	if pathErr != nil {
		writeError(w, 400, "invalid_path", "请指定远程文件路径")
		return
	}
	offset, _ := strconv.ParseInt(r.URL.Query().Get("offset"), 10, 64)
	if offset < 0 {
		writeError(w, 400, "invalid_offset", "上传偏移量无效")
		return
	}
	existing, statErr := client.Lstat(remotePath)
	if offset > 0 {
		if statErr != nil || existing.IsDir() || existing.Size() != offset {
			writeJSONStatus(w, 409, map[string]any{"code": "upload_offset_conflict", "message": "远程文件大小与上传偏移不一致", "offset": existingSize(existing, statErr)})
			return
		}
	} else if r.URL.Query().Get("overwrite") != "true" {
		if statErr == nil {
			writeError(w, 409, "file_exists", "远程文件已存在")
			return
		}
	}
	if r.ContentLength > 2<<30 {
		writeError(w, 413, "file_too_large", "文件超过 2 GiB 上限")
		return
	}
	flags := os.O_WRONLY | os.O_CREATE
	if offset == 0 {
		flags |= os.O_TRUNC
		// A parallel upload may create the target after Lstat. Keep the
		// no-overwrite contract atomic at file creation as well.
		if r.URL.Query().Get("overwrite") != "true" {
			flags |= os.O_EXCL
		}
	}
	file, err := client.OpenFile(remotePath, flags)
	if err != nil {
		writeError(w, 502, "sftp_open_failed", err.Error())
		return
	}
	defer file.Close()
	if offset > 0 {
		if _, err = file.Seek(offset, io.SeekStart); err != nil {
			writeError(w, 502, "sftp_seek_failed", err.Error())
			return
		}
	}
	written, err := file.ReadFromWithConcurrency(http.MaxBytesReader(w, r.Body, 2<<30), sftpUploadConcurrency)
	if err != nil {
		// Keep the bytes the peer already accepted so the client can resume
		// instead of re-sending the whole file. Concurrent writes may land out
		// of order, so roll back to the start of this chunk.
		_ = file.Truncate(offset)
		writeError(w, 502, "sftp_upload_failed", err.Error())
		return
	}
	writeJSON(w, 201, map[string]any{"path": remotePath, "bytes": written, "offset": offset + written})
}

func existingSize(info os.FileInfo, err error) int64 {
	if err != nil || info == nil {
		return 0
	}
	return info.Size()
}

func (a *API) sftpTransferStatus(w http.ResponseWriter, r *http.Request) {
	client, err := a.openSFTP(r)
	if err != nil {
		writeError(w, 502, "sftp_connection_failed", err.Error())
		return
	}
	defer client.Close()
	remotePath, pathErr := writableRemotePath(r.URL.Query().Get("path"))
	if pathErr != nil {
		writeError(w, 400, "invalid_path", "请指定远程文件路径")
		return
	}
	info, err := client.Lstat(remotePath)
	if err != nil {
		writeJSON(w, 200, map[string]any{"path": remotePath, "size": int64(0), "exists": false})
		return
	}
	if info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		writeError(w, 400, "invalid_transfer_target", "目标不是普通文件")
		return
	}
	writeJSON(w, 200, map[string]any{"path": remotePath, "size": info.Size(), "exists": true})
}

func (a *API) sftpMkdir(w http.ResponseWriter, r *http.Request) {
	var in struct{ Path string }
	if !decode(w, r, &in) {
		return
	}
	target, pathErr := writableRemotePath(in.Path)
	if pathErr != nil {
		writeError(w, 400, "invalid_path", "不能在根路径执行此操作")
		return
	}
	client, err := a.openSFTP(r)
	if err != nil {
		writeError(w, 502, "sftp_connection_failed", err.Error())
		return
	}
	defer client.Close()
	if err = client.MkdirAll(target); err != nil {
		writeError(w, 502, "sftp_mkdir_failed", err.Error())
		return
	}
	writeJSON(w, 201, map[string]bool{"ok": true})
}

func (a *API) sftpRename(w http.ResponseWriter, r *http.Request) {
	var in struct{ Source, Destination string }
	if !decode(w, r, &in) {
		return
	}
	source, sourceErr := writableRemotePath(in.Source)
	destination, destinationErr := writableRemotePath(in.Destination)
	if sourceErr != nil || destinationErr != nil || source == destination {
		writeError(w, 400, "invalid_path", "源路径和目标路径无效")
		return
	}
	client, err := a.openSFTP(r)
	if err != nil {
		writeError(w, 502, "sftp_connection_failed", err.Error())
		return
	}
	defer client.Close()
	if _, err = client.Lstat(destination); err == nil {
		writeError(w, 409, "destination_exists", "目标路径已存在")
		return
	}
	if err = client.Rename(source, destination); err != nil {
		writeError(w, 502, "sftp_rename_failed", err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func removeRemote(client *sftp.Client, target string, recursive bool) error {
	info, err := client.Lstat(target)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return errors.New("refusing to follow or delete symbolic link")
	}
	if !info.IsDir() {
		return client.Remove(target)
	}
	if !recursive {
		return client.RemoveDirectory(target)
	}
	entries, err := client.ReadDir(target)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Mode()&os.ModeSymlink != 0 {
			return errors.New("directory contains a symbolic link")
		}
		if err = removeRemote(client, path.Join(target, entry.Name()), true); err != nil {
			return err
		}
	}
	return client.RemoveDirectory(target)
}

func (a *API) sftpDelete(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path      string
		Recursive bool
	}
	if !decode(w, r, &in) {
		return
	}
	target, pathErr := writableRemotePath(in.Path)
	if pathErr != nil {
		writeError(w, 400, "invalid_path", "拒绝删除根路径或父级路径")
		return
	}
	client, err := a.openSFTP(r)
	if err != nil {
		writeError(w, 502, "sftp_connection_failed", err.Error())
		return
	}
	defer client.Close()
	if err = removeRemote(client.Client, target, in.Recursive); err != nil {
		writeError(w, 502, "sftp_delete_failed", err.Error())
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func stringInt(value int64) string {
	return strconv.FormatInt(value, 10)
}
