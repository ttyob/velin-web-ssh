//go:build !database

package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ttyob/jeex-terminal/internal/database"
	"github.com/ttyob/jeex-terminal/internal/store"
)

func TestDatabaseWorkspaceDefaultBuildStatus(t *testing.T) {
	a := &API{databaseWorkspace: database.NewManager(nil)}
	recording := httptest.NewRecorder()
	a.databaseWorkspaceStatus(recording, httptest.NewRequest(http.MethodGet, "/api/databases/v1/status", nil))
	if recording.Code != http.StatusOK {
		t.Fatalf("status=%d", recording.Code)
	}
	var response struct {
		Data database.Status `json:"data"`
	}
	if err := json.Unmarshal(recording.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Data.Available || response.Data.Reason == "" || response.Data.ContractVersion != database.ContractVersion {
		t.Fatalf("status=%+v", response.Data)
	}
}

func TestDatabaseWorkspaceDefaultBuildRowsQueryIsUnavailable(t *testing.T) {
	a := &API{databaseWorkspace: database.NewManager(nil)}
	request := httptest.NewRequest(http.MethodPost, "/api/databases/v1/sessions/session/rows/query", strings.NewReader(`{
		"object":{"database":"orders","table":"items"},
		"page":{"number":1,"size":100},
		"sort":[],"filters":[],"include_total":false
	}`))
	request = request.WithContext(context.WithValue(request.Context(), userKey, store.User{ID: "user"}))
	recording := httptest.NewRecorder()
	a.databaseWorkspaceQueryRows(recording, request)
	if recording.Code != http.StatusServiceUnavailable || !strings.Contains(recording.Body.String(), `"code":"database_unavailable"`) {
		t.Fatalf("status=%d body=%s", recording.Code, recording.Body.String())
	}
}

func TestDatabaseWorkspaceDefaultBuildRowMutationIsUnavailable(t *testing.T) {
	a := &API{databaseWorkspace: database.NewManager(nil)}
	request := httptest.NewRequest(http.MethodPost, "/api/databases/v1/sessions/session/rows/insert", strings.NewReader(`{
		"object":{"database":"orders","table":"items"},"expected_revision":"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"rows":[{"values":{"status":"active"}}]
	}`))
	request = request.WithContext(context.WithValue(request.Context(), userKey, store.User{ID: "user"}))
	recording := httptest.NewRecorder()
	a.databaseWorkspaceInsertRows(recording, request)
	if recording.Code != http.StatusServiceUnavailable || !strings.Contains(recording.Body.String(), `"code":"database_unavailable"`) {
		t.Fatalf("status=%d body=%s", recording.Code, recording.Body.String())
	}
}

func TestDatabaseWorkspaceDefaultBuildSQLConsoleIsUnavailable(t *testing.T) {
	a := &API{databaseWorkspace: database.NewManager(nil)}
	request := httptest.NewRequest(http.MethodPost, "/api/databases/v1/sessions/session/query", strings.NewReader(`{
		"database":"orders","sql":"SELECT 1","max_rows":500,"timeout_ms":30000,"confirm_write":false
	}`))
	request = request.WithContext(context.WithValue(request.Context(), userKey, store.User{ID: "user"}))
	recording := httptest.NewRecorder()
	a.databaseWorkspaceExecuteSQL(recording, request)
	if recording.Code != http.StatusServiceUnavailable || !strings.Contains(recording.Body.String(), `"code":"database_unavailable"`) {
		t.Fatalf("status=%d body=%s", recording.Code, recording.Body.String())
	}
}
