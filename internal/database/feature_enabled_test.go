//go:build database

package database

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestDatabaseBuildReportsAvailable(t *testing.T) {
	manager := NewManager(nil)
	status := manager.Status()
	if !status.Available || status.Version == "" || status.ContractVersion != ContractVersion {
		t.Fatalf("status=%+v", status)
	}
	if len(status.Drivers) != 2 || status.Drivers[0].AdapterVersion != "1" {
		t.Fatalf("drivers=%+v", status.Drivers)
	}
}

func TestDatabaseTLSModes(t *testing.T) {
	for _, mode := range []string{"disable", "require", "verify_ca", "verify_identity"} {
		config, err := databaseTLSConfig(ConnectionInput{TLSMode: mode, Host: "db.example.com"})
		if err != nil {
			t.Fatalf("mode=%s err=%v", mode, err)
		}
		if mode == "disable" && config != nil {
			t.Fatalf("disable returned TLS config")
		}
		if mode != "disable" && config == nil {
			t.Fatalf("mode=%s returned nil TLS config", mode)
		}
	}
}

func TestMySQLSessionValueIsQuotedAndDefaultsUTC(t *testing.T) {
	if value := quoteMySQLSessionValue(""); value != "'+00:00'" {
		t.Fatalf("default=%q", value)
	}
	if value := quoteMySQLSessionValue("Asia/Shang'); DROP"); value != "'Asia/Shang''); DROP'" {
		t.Fatalf("quoted=%q", value)
	}
}

func TestEnabledManagerRejectsWritesOnReadOnlySession(t *testing.T) {
	manager := NewManager(nil)
	manager.sessions["session"] = &sessionRecord{
		userID: "user", connectionID: "connection", session: Session{ID: "session", ExpiresAt: time.Now().Add(time.Hour)},
		input: ConnectionInput{ReadWrite: false}, lastActivity: time.Now(),
	}
	_, err := manager.InsertRows(context.Background(), "user", "session", RowMutationRequest{Object: TableRef{Database: "orders", Table: "items"}})
	if !errors.Is(err, ErrReadOnly) {
		t.Fatalf("err=%v", err)
	}
}

func TestEnabledManagerEnforcesSQLWritePolicy(t *testing.T) {
	manager := NewManager(nil)
	manager.sessions["readonly"] = &sessionRecord{userID: "user", connectionID: "c", session: Session{ID: "readonly", ExpiresAt: time.Now().Add(time.Hour)}, input: ConnectionInput{ReadWrite: false}, lastActivity: time.Now()}
	manager.sessions["write"] = &sessionRecord{userID: "user", connectionID: "c", session: Session{ID: "write", ExpiresAt: time.Now().Add(time.Hour)}, input: ConnectionInput{ReadWrite: true}, lastActivity: time.Now()}
	request := SQLRequest{Database: "orders", SQL: "UPDATE items SET status='paid'", MaxRows: 500, TimeoutMS: 30000}
	if _, err := manager.ExecuteSQL(context.Background(), "user", "readonly", request); !errors.Is(err, ErrReadOnly) {
		t.Fatalf("readonly err=%v", err)
	}
	if _, err := manager.ExecuteSQL(context.Background(), "user", "write", request); !errors.Is(err, ErrWriteConfirmation) {
		t.Fatalf("confirmation err=%v", err)
	}
}
