package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/ttyob/velin-web-ssh/internal/config"
	"github.com/ttyob/velin-web-ssh/internal/security"
	"github.com/ttyob/velin-web-ssh/internal/store"
	"github.com/ttyob/velin-web-ssh/internal/terminal"
)

func TestFileSharePasswordAccessAndRedactedView(t *testing.T) {
	database := openFileShareTestStore(t)
	defer database.Close()
	passwordHash, err := security.HashPassword("secret")
	if err != nil {
		t.Fatal(err)
	}
	const rawToken = "file-share-test-token-0123456789abcdefghijklmnop"
	share := store.FileShare{
		ID: "share-1", UserID: "user-1", HostID: "host-1", SessionID: "session-1",
		FileName: "report.txt", RemotePath: "/srv/private/report.txt",
		TokenHash: security.TokenHash(rawToken), TokenEnc: "encrypted", PasswordHash: passwordHash,
		ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now(),
	}
	if err = database.CreateFileShare(share); err != nil {
		t.Fatal(err)
	}
	a := newFileShareTestAPI(t, database)

	request := shareRouteRequest(http.MethodGet, "/api/public/file-shares/token", "token", rawToken, "")
	recorder := httptest.NewRecorder()
	a.publicFileShare(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("metadata status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var view fileShareView
	if err := json.NewDecoder(recorder.Body).Decode(&view); err != nil {
		t.Fatal(err)
	}
	if view.FileName != "受保护的文件" || view.RemotePath != "" || view.CanManage {
		t.Fatalf("protected view leaked file details: %+v", view)
	}

	request = shareRouteRequest(http.MethodPost, "/api/public/file-shares/token/access", "token", rawToken, `{"displayName":"Alice","password":"wrong"}`)
	recorder = httptest.NewRecorder()
	a.accessFileShare(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password status=%d body=%s", recorder.Code, recorder.Body.String())
	}

	request = shareRouteRequest(http.MethodPost, "/api/public/file-shares/token/access", "token", rawToken, `{"displayName":"Alice","password":"secret"}`)
	recorder = httptest.NewRecorder()
	a.accessFileShare(recorder, request)
	if recorder.Code != http.StatusOK || len(recorder.Result().Cookies()) != 1 {
		t.Fatalf("access status=%d cookies=%d body=%s", recorder.Code, len(recorder.Result().Cookies()), recorder.Body.String())
	}
	if err = json.NewDecoder(recorder.Body).Decode(&view); err != nil {
		t.Fatal(err)
	}
	if !view.Authorized || view.FileName != "report.txt" || view.RemotePath != "" {
		t.Fatalf("unexpected access view: %+v", view)
	}

	request = shareRouteRequest(http.MethodGet, "/api/public/file-shares/token", "token", rawToken, "")
	request.AddCookie(recorder.Result().Cookies()[0])
	recorder = httptest.NewRecorder()
	a.publicFileShare(recorder, request)
	if err = json.NewDecoder(recorder.Body).Decode(&view); err != nil {
		t.Fatal(err)
	}
	if !view.Authorized || view.FileName != "report.txt" {
		t.Fatalf("authorized metadata response=%+v", view)
	}
}

func TestPublicFileShareJSONNeverExposesRemoteLocation(t *testing.T) {
	database := openFileShareTestStore(t)
	defer database.Close()
	const rawToken = "public-view-qzwm-fhmn-vtnq-7457181777bdacxhzwpjcgae"
	share := store.FileShare{
		ID: "share-1", UserID: "user-1", HostID: "host-secret-id", SessionID: "session-secret-id",
		FileName: "report.txt", RemotePath: "/srv/private/team/report.txt", TokenHash: security.TokenHash(rawToken),
		TokenEnc: "encrypted", ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now(),
	}
	if err := database.CreateFileShare(share); err != nil {
		t.Fatal(err)
	}
	a := newFileShareTestAPI(t, database)
	for _, passwordProtected := range []bool{false, true} {
		passwordHash := ""
		if passwordProtected {
			hash, hashErr := security.HashPassword("secret")
			if hashErr != nil {
				t.Fatal(hashErr)
			}
			passwordHash = hash
		}
		if _, err := database.DB.Exec(`UPDATE file_shares SET password_hash=? WHERE id=?`, passwordHash, share.ID); err != nil {
			t.Fatal(err)
		}
		request := shareRouteRequest(http.MethodGet, "/api/public/file-shares/token", "token", rawToken, "")
		recorder := httptest.NewRecorder()
		a.publicFileShare(recorder, request)
		body := recorder.Body.String()
		for _, leaked := range []string{share.RemotePath, share.HostID, share.SessionID, "/srv/private", "remotePath", "hostID", "sessionID", "fileSize", "downloadCount"} {
			if strings.Contains(body, leaked) {
				t.Fatalf("public share exposed %q in %s", leaked, body)
			}
		}
	}
}

func TestFileShareOwnerCanManageAndExpiredShareCloses(t *testing.T) {
	database := openFileShareTestStore(t)
	defer database.Close()
	const rawToken = "owner-file-share-token-0123456789abcdefghijklmn"
	share := store.FileShare{
		ID: "share-1", UserID: "user-1", HostID: "host-1", SessionID: "session-1",
		FileName: "report.txt", RemotePath: "/srv/report.txt", TokenHash: security.TokenHash(rawToken),
		TokenEnc: "encrypted", ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now(),
	}
	if err := database.CreateFileShare(share); err != nil {
		t.Fatal(err)
	}
	const ownerSessionToken = "owner-browser-session"
	if err := database.CreateAuthSession("owner-session", "user-1", security.TokenHash(ownerSessionToken), "test", "127.0.0.1", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	a := newFileShareTestAPI(t, database)
	request := shareRouteRequest(http.MethodGet, "/api/public/file-shares/token", "token", rawToken, "")
	request.Host = "share.example.com"
	request.AddCookie(&http.Cookie{Name: a.sessionCookieName(request), Value: ownerSessionToken})
	recorder := httptest.NewRecorder()
	a.publicFileShare(recorder, request)
	var view fileShareView
	if err := json.NewDecoder(recorder.Body).Decode(&view); err != nil {
		t.Fatal(err)
	}
	if !view.CanManage || !view.Authorized || view.RemotePath != share.RemotePath {
		t.Fatalf("owner view=%+v", view)
	}

	if _, err := database.RevokeFileShare("user-1", share.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	request = shareRouteRequest(http.MethodGet, "/api/public/file-shares/token", "token", rawToken, "")
	recorder = httptest.NewRecorder()
	a.publicFileShare(recorder, request)
	if err := json.NewDecoder(recorder.Body).Decode(&view); err != nil {
		t.Fatal(err)
	}
	if view.Active || view.RevokedAt == nil {
		t.Fatalf("revoked view=%+v", view)
	}
}

func TestFileShareOwnerListingIncludesManagementMetadata(t *testing.T) {
	database := openFileShareTestStore(t)
	defer database.Close()
	share := store.FileShare{
		ID: "share-1", UserID: "user-1", HostID: "host-1", SessionID: "session-1",
		FileName: "report.txt", RemotePath: "/srv/report.txt", FileSize: 4096, DownloadCount: 7,
		TokenHash: security.TokenHash("owner-listing-token-with-enough-characters-for-validation"),
		TokenEnc:  "encrypted", ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now(),
	}
	if err := database.CreateFileShare(share); err != nil {
		t.Fatal(err)
	}
	a := newFileShareTestAPI(t, database)
	request := httptest.NewRequest(http.MethodGet, "/api/file-shares", nil)
	request = request.WithContext(context.WithValue(request.Context(), userKey, store.User{ID: "user-1"}))
	recorder := httptest.NewRecorder()
	a.fileShares(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("list status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var views []fileShareView
	if err := json.NewDecoder(recorder.Body).Decode(&views); err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 || views[0].FileSize != 4096 || views[0].DownloadCount != 7 || views[0].HostName != "Files" || views[0].RemotePath != "/srv/report.txt" {
		t.Fatalf("unexpected owner listing: %+v", views)
	}
}

func TestFileShareOwnerCanResetPasswordAndDeleteRecord(t *testing.T) {
	database := openFileShareTestStore(t)
	defer database.Close()
	share := store.FileShare{
		ID: "share-1", UserID: "user-1", HostID: "host-1", SessionID: "session-1",
		FileName: "report.txt", RemotePath: "/srv/report.txt", TokenHash: security.TokenHash("owner-management-token-with-enough-characters-for-validation"),
		TokenEnc: "encrypted", ExpiresAt: time.Now().Add(time.Hour), CreatedAt: time.Now(),
	}
	if err := database.CreateFileShare(share); err != nil {
		t.Fatal(err)
	}
	a := newFileShareTestAPI(t, database)
	request := shareRouteRequest(http.MethodPut, "/api/file-shares/id/password", "id", share.ID, `{"password":"new-secret"}`)
	request = request.WithContext(context.WithValue(request.Context(), userKey, store.User{ID: "user-1"}))
	recorder := httptest.NewRecorder()
	a.updateFileSharePassword(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("password reset status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	var view fileShareView
	if err := json.NewDecoder(recorder.Body).Decode(&view); err != nil {
		t.Fatal(err)
	}
	if view.HostName != "Files" || !view.PasswordRequired {
		t.Fatalf("password reset view=%+v", view)
	}
	stored, err := database.FileShareByID("user-1", share.ID)
	if err != nil || !stored.PasswordRequired || !security.VerifyPassword(stored.PasswordHash, "new-secret") {
		t.Fatalf("password was not updated: %+v err=%v", stored, err)
	}

	request = shareRouteRequest(http.MethodDelete, "/api/file-shares/id/record", "id", share.ID, "")
	request = request.WithContext(context.WithValue(request.Context(), userKey, store.User{ID: "user-1"}))
	recorder = httptest.NewRecorder()
	a.deleteFileShare(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("delete status=%d body=%s", recorder.Code, recorder.Body.String())
	}
	if _, err := database.FileShareByID("user-1", share.ID); err == nil {
		t.Fatal("deleted share still exists")
	}
}

func TestFileShareTokenPathsAreRedacted(t *testing.T) {
	for _, value := range []string{"/file-share/secret-token", "/api/public/file-shares/secret-token", "/api/public/file-shares/secret-token/access", "/api/file-shares/secret-token/download"} {
		if logged := logRequestPath(value); strings.Contains(logged, "secret-token") {
			t.Fatalf("file share token leaked in log path %q", logged)
		}
	}
}

func TestFileShareProtectedSystemPaths(t *testing.T) {
	for _, value := range []string{
		"/etc/passwd", "/etc/ssh/sshd_config", "/root/.ssh/authorized_keys", "/usr/bin/env",
		"/bin/sh", "/sbin/init", "/var/lib/private", "/proc/1/environ", "/sys/kernel/notes",
		"/dev/null", "/boot/vmlinuz", "/run/secrets/token", "/lib/systemd/systemd",
		"/System/Library/CoreServices/SystemVersion.plist", "/Library/Preferences/secret.plist",
		"/Applications/System.app", "/private/etc/hosts", "/snap/core/current",
	} {
		if !fileSharePathProtected(value) {
			t.Fatalf("system path %q was allowed", value)
		}
	}
	for _, value := range []string{
		"/home/dev/report.txt", "/srv/files/archive.zip", "/opt/app/config.json",
		"/tmp/upload.txt", "/mnt/data/export.csv", "/var-backup/export.csv", "/etcetera/report.txt",
	} {
		if fileSharePathProtected(value) {
			t.Fatalf("regular path %q was blocked", value)
		}
	}
	for _, value := range []string{"", ".", "..", "report.txt", "./report.txt", "../report.txt", "etc/passwd"} {
		if !fileSharePathProtected(value) {
			t.Fatalf("relative or empty path %q was allowed", value)
		}
		if _, err := absoluteFileSharePath(value); err == nil {
			t.Fatalf("relative or empty path %q was canonicalized", value)
		}
	}
}

func newFileShareTestAPI(t *testing.T, database *store.Store) *API {
	t.Helper()
	vault, err := security.LoadVault(filepath.Join(t.TempDir(), "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	return &API{
		cfg: config.Config{CookieSecure: false}, store: database, vault: vault,
		terminals:     terminal.NewManager(database, vault, "test"),
		shareFailures: make(map[string]shareFailure),
	}
}

func openFileShareTestStore(t *testing.T) *store.Store {
	t.Helper()
	database, err := store.Open(filepath.Join(t.TempDir(), "file-share.db"))
	if err != nil {
		t.Fatal(err)
	}
	if err = database.CreateUser("user-1", "owner", "hash", "user"); err != nil {
		database.Close()
		t.Fatal(err)
	}
	if err = database.SaveHost(store.Host{
		ID: "host-1", UserID: "user-1", Name: "Files", Address: "127.0.0.1", Port: 22, Username: "root",
	}); err != nil {
		database.Close()
		t.Fatal(err)
	}
	if err = database.SaveTerminal(store.TerminalSession{
		ID: "session-1", UserID: "user-1", HostID: "host-1", Name: "Files", RemoteUser: "root",
		TmuxSocket: "velin", TmuxName: "ws_1", OwnerMarker: "owner", Status: "attached",
	}); err != nil {
		database.Close()
		t.Fatal(err)
	}
	return database
}

func fileShareRouteRequest(method, path, key, value, body string) *http.Request {
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	route := chi.NewRouteContext()
	route.URLParams.Add(key, value)
	return request.WithContext(context.WithValue(request.Context(), chi.RouteCtxKey, route))
}
