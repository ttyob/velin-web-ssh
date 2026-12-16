//go:build database

package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/ttyob/jeex-terminal/internal/database"
)

func TestDatabaseWorkspaceEnabledBuildStatus(t *testing.T) {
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
	if !response.Data.Available || len(response.Data.Drivers) != 2 || response.Data.BuildTag != "database" {
		t.Fatalf("status=%+v", response.Data)
	}
}
