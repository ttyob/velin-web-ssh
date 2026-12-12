package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/ttyob/velin-web-ssh/internal/database"
	"github.com/ttyob/velin-web-ssh/internal/security"
	"github.com/ttyob/velin-web-ssh/internal/store"
)

func TestDatabaseWorkspaceConnectionCRUDPreservesPasswordAndOptions(t *testing.T) {
	db, vault := databaseWorkspaceTestStore(t)
	a := &API{store: db, vault: vault, databaseWorkspace: database.NewManager(nil)}

	create := httptest.NewRequest(http.MethodPost, "/api/databases/v1/connections", strings.NewReader(`{
		"name":"Orders", "host_id":"jump", "driver":"mysql", "db_host":"127.0.0.1", "db_port":3306,
		"database_name":"", "username":"app", "password":"database-secret", "tls_mode":"verify_identity",
		"read_write":false, "group_name":"Production", "favorite":true, "sort_order":3,
		"options":{"maintenance_database":"postgres","charset":"utf8mb4"}
	}`))
	create = create.WithContext(context.WithValue(create.Context(), userKey, store.User{ID: "user"}))
	created := httptest.NewRecorder()
	a.databaseWorkspaceSaveConnection(created, create)
	if created.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", created.Code, created.Body.String())
	}
	if strings.Contains(created.Body.String(), "database-secret") || !strings.Contains(created.Body.String(), `"has_password":true`) {
		t.Fatalf("response leaked password or lost state: %s", created.Body.String())
	}
	var envelope struct {
		Data databaseConnectionResponse `json:"data"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Data.ID == "" || envelope.Data.GroupName != "Production" || !envelope.Data.Favorite || envelope.Data.Options.Charset != "utf8mb4" {
		t.Fatalf("connection=%+v", envelope.Data)
	}

	stored, err := db.DatabaseConnection("user", envelope.Data.ID)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := vault.Decrypt(stored.PasswordEnc)
	if err != nil || plain != "database-secret" {
		t.Fatalf("password=%q err=%v", plain, err)
	}

	router := chi.NewRouter()
	router.Put("/api/databases/v1/connections/{id}", a.databaseWorkspaceSaveConnection)
	update := httptest.NewRequest(http.MethodPut, "/api/databases/v1/connections/"+envelope.Data.ID, strings.NewReader(`{
		"name":"Orders updated", "host_id":"jump", "driver":"mysql", "db_host":"127.0.0.1", "db_port":3306,
		"database_name":"orders", "username":"app", "tls_mode":"verify_identity", "read_write":true,
		"group_name":"Production", "favorite":false, "sort_order":1,
		"options":{"maintenance_database":"postgres","charset":"utf8mb4"}
	}`))
	update = update.WithContext(context.WithValue(update.Context(), userKey, store.User{ID: "user"}))
	updated := httptest.NewRecorder()
	router.ServeHTTP(updated, update)
	if updated.Code != http.StatusOK {
		t.Fatalf("update status=%d body=%s", updated.Code, updated.Body.String())
	}
	stored, err = db.DatabaseConnection("user", envelope.Data.ID)
	if err != nil {
		t.Fatal(err)
	}
	plain, err = vault.Decrypt(stored.PasswordEnc)
	if err != nil || plain != "database-secret" || stored.Name != "Orders updated" || !stored.ReadWrite {
		t.Fatalf("stored=%+v password=%q err=%v", stored, plain, err)
	}
}

func TestDatabaseWorkspaceInvalidInputReturnsFieldAndDoesNotLeakPassword(t *testing.T) {
	db, vault := databaseWorkspaceTestStore(t)
	a := &API{store: db, vault: vault, databaseWorkspace: database.NewManager(nil)}
	request := httptest.NewRequest(http.MethodPost, "/api/databases/v1/connections", strings.NewReader(`{
		"name":"Bad", "host_id":"jump", "driver":"mysql", "db_host":"127.0.0.1", "db_port":70000,
		"username":"app", "password":"do-not-leak", "tls_mode":"verify_identity"
	}`))
	request = request.WithContext(context.WithValue(request.Context(), userKey, store.User{ID: "user"}))
	recording := httptest.NewRecorder()
	a.databaseWorkspaceSaveConnection(recording, request)
	if recording.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status=%d body=%s", recording.Code, recording.Body.String())
	}
	body := recording.Body.String()
	if strings.Contains(body, "do-not-leak") || !strings.Contains(body, `"field":"db_port"`) {
		t.Fatalf("body=%s", body)
	}
}

func databaseWorkspaceTestStore(t *testing.T) (*store.Store, *security.Vault) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "database-workspace.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err = db.CreateUser("user", "user", "hash", "user"); err != nil {
		t.Fatal(err)
	}
	if err = db.SaveCredential(store.Credential{ID: "credential", UserID: "user", Name: "SSH", Kind: "password", Secret: "encrypted"}); err != nil {
		t.Fatal(err)
	}
	if err = db.SaveHost(store.Host{ID: "jump", UserID: "user", Name: "Jump", Address: "192.0.2.10", Port: 22, Username: "dev", Protocol: "ssh", CredentialID: "credential"}); err != nil {
		t.Fatal(err)
	}
	vault, err := security.LoadVault(filepath.Join(t.TempDir(), "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	return db, vault
}
