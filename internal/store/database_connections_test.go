package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestDatabaseConnectionCRUDIsUserScoped(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "database-connections.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, id := range []string{"owner", "other"} {
		if err = db.CreateUser(id, id, "hash", "user"); err != nil {
			t.Fatal(err)
		}
	}
	if err = db.SaveHost(Host{ID: "jump", UserID: "owner", Name: "jump", Address: "127.0.0.1", Port: 22, Username: "dev", Protocol: "ssh"}); err != nil {
		t.Fatal(err)
	}
	value := DatabaseConnection{
		ID: "db", UserID: "owner", Name: "Orders", JumpHostID: "jump", Driver: "postgres",
		Host: "127.0.0.1", Port: 5432, Database: "orders", Username: "app",
		PasswordEnc: "encrypted-secret", TLSMode: "verify_identity", GroupName: "Production",
		Favorite: true, SortOrder: 3, DriverOptionsJSON: `{"maintenance_database":"postgres"}`,
	}
	if err = db.SaveDatabaseConnection(value); err != nil {
		t.Fatal(err)
	}
	if err = db.SaveDatabaseConnection(DatabaseConnection{
		ID: "analytics", UserID: "owner", Name: "Analytics", JumpHostID: "jump", Driver: "mysql",
		Host: "10.0.0.8", Port: 3306, Database: "analytics", Username: "reader", TLSMode: "disable",
	}); err != nil {
		t.Fatal(err)
	}
	values, err := db.DatabaseConnections("owner")
	if err != nil || len(values) != 2 {
		t.Fatalf("connections=%+v err=%v", values, err)
	}
	var listed *DatabaseConnection
	for index := range values {
		if values[index].ID == "db" {
			listed = &values[index]
		}
	}
	if listed == nil || listed.JumpHostID != "jump" || !listed.HasPassword || !listed.Favorite || listed.GroupName != "Production" || listed.SortOrder != 3 || listed.DriverOptionsJSON == "" {
		t.Fatalf("connections=%+v", values)
	}
	if foreign, err := db.DatabaseConnections("other"); err != nil || len(foreign) != 0 {
		t.Fatalf("foreign connections=%+v err=%v", foreign, err)
	}
	value.Name = "Orders production"
	value.ReadWrite = true
	if err = db.SaveDatabaseConnection(value); err != nil {
		t.Fatal(err)
	}
	connectedAt := time.Now().UTC().Add(-time.Minute)
	if err = db.UpdateDatabaseConnectionProbe("owner", "db", &connectedAt, "last test failed"); err != nil {
		t.Fatal(err)
	}
	saved, err := db.DatabaseConnection("owner", "db")
	if err != nil || saved.Name != value.Name || !saved.ReadWrite || saved.PasswordEnc != value.PasswordEnc || saved.LastConnectedAt == nil || saved.LastError != "last test failed" {
		t.Fatalf("saved=%+v err=%v", saved, err)
	}
	if err = db.DeleteDatabaseConnection("other", "db"); err == nil {
		t.Fatal("another user deleted the connection")
	}
	if err = db.DeleteDatabaseConnection("owner", "db"); err != nil {
		t.Fatal(err)
	}
}
