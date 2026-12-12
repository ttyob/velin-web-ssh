//go:build !database

package database

import (
	"context"
	"errors"
	"testing"
)

func TestDefaultBuildStatusIsUnavailable(t *testing.T) {
	manager := NewManager(nil)
	status := manager.Status()
	if status.Available || status.Reason == "" || status.ContractVersion != ContractVersion {
		t.Fatalf("status=%+v", status)
	}
	if len(status.Drivers) != 2 {
		t.Fatalf("drivers=%+v", status.Drivers)
	}
}

func TestDefaultBuildRejectsConnectionProbe(t *testing.T) {
	manager := NewManager(nil)
	_, err := manager.TestConnection(context.Background(), "user", ConnectionInput{})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err=%v", err)
	}
}

func TestValidateConnectionInputNormalizesLegacyModes(t *testing.T) {
	input := ConnectionInput{
		HostID: "host", Driver: "mysql", Host: "127.0.0.1", Port: 3306,
		Username: "app", TLSMode: "verify",
	}
	if err := ValidateConnectionInput(&input); err != nil {
		t.Fatal(err)
	}
	if input.TLSMode != "verify_identity" {
		t.Fatalf("tls mode=%q", input.TLSMode)
	}
}

func TestParseDriverOptionsRejectsUnknownFields(t *testing.T) {
	if _, err := ParseDriverOptions(`{"maintenance_database":"postgres","unexpected":true}`); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("err=%v", err)
	}
}

func TestNormalizeObjectTypesAndCatalogRevision(t *testing.T) {
	types, err := normalizeObjectTypes([]string{" TABLE ", "view", "table"})
	if err != nil {
		t.Fatal(err)
	}
	if len(types) != 2 || types[0] != "table" || types[1] != "view" {
		t.Fatalf("types=%v", types)
	}
	first := objectCatalogRevision([]ObjectInfo{{Schema: "public", Name: "orders", Type: "table"}})
	second := objectCatalogRevision([]ObjectInfo{{Schema: "public", Name: "orders", Type: "table"}})
	changed := objectCatalogRevision([]ObjectInfo{{Schema: "public", Name: "order_items", Type: "table"}})
	if first != second || first == changed || first == "" {
		t.Fatalf("revisions first=%q second=%q changed=%q", first, second, changed)
	}
}

func TestTableCatalogRevisionChangesWithColumns(t *testing.T) {
	base := TableInfo{Database: "orders", Schema: "public", Table: "orders", ObjectType: "table", Columns: []ColumnInfo{{Name: "id", Position: 1, DataType: "bigint", PrimaryKey: true}}}
	first := tableCatalogRevision(base)
	second := tableCatalogRevision(base)
	base.Columns = append(base.Columns, ColumnInfo{Name: "status", Position: 2, DataType: "text"})
	changed := tableCatalogRevision(base)
	if first != second || first == changed || first == "" {
		t.Fatalf("revisions first=%q second=%q changed=%q", first, second, changed)
	}
}

func TestCloseConnectionRemovesOnlyMatchingSessions(t *testing.T) {
	manager := NewManager(nil)
	manager.sessions["owned"] = &sessionRecord{userID: "user", connectionID: "conn", session: Session{ID: "owned"}, input: ConnectionInput{Password: "secret"}}
	manager.sessions["other-connection"] = &sessionRecord{userID: "user", connectionID: "other", session: Session{ID: "other-connection"}}
	manager.sessions["other-user"] = &sessionRecord{userID: "other", connectionID: "conn", session: Session{ID: "other-user"}}
	manager.CloseConnection("user", "conn")
	if manager.sessions["owned"] != nil || manager.sessions["other-connection"] == nil || manager.sessions["other-user"] == nil {
		t.Fatalf("sessions=%+v", manager.sessions)
	}
}
