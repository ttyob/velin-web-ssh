//go:build database && databaseintegration

package database

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func TestMySQLCatalogIntegration(t *testing.T) {
	dsn := os.Getenv("VELIN_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("VELIN_TEST_MYSQL_DSN is not set")
	}
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DBName == "" {
		t.Fatal("test DSN must select a database")
	}
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, statement := range []string{
		`DROP VIEW IF EXISTS integration_items_view`,
		`DROP TABLE IF EXISTS integration_items`,
		`DROP TABLE IF EXISTS integration_parents`,
		`CREATE TABLE integration_parents (id BIGINT PRIMARY KEY)`,
		`CREATE TABLE integration_items (
			id BIGINT PRIMARY KEY AUTO_INCREMENT,
			parent_id BIGINT NULL,
			status VARCHAR(32) NOT NULL DEFAULT 'active',
			payload JSON NULL,
			UNIQUE KEY uq_integration_status (parent_id,status),
			CONSTRAINT fk_integration_parent FOREIGN KEY (parent_id) REFERENCES integration_parents(id) ON DELETE SET NULL
		)`,
		`CREATE VIEW integration_items_view AS SELECT id,status FROM integration_items`,
		`INSERT INTO integration_parents (id) VALUES (1)`,
		`INSERT INTO integration_items (parent_id,status,payload) VALUES
			(1,'active',JSON_OBJECT('source','mysql')),
			(1,'paused',NULL),
			(NULL,'active',JSON_OBJECT('source','integration'))`,
	} {
		if _, err = db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	defer db.ExecContext(context.Background(), `DROP VIEW IF EXISTS integration_items_view`)
	defer db.ExecContext(context.Background(), `DROP TABLE IF EXISTS integration_items`)
	defer db.ExecContext(context.Background(), `DROP TABLE IF EXISTS integration_parents`)

	items, err := mysqlObjects(ctx, db, cfg.DBName, "integration", nil, map[string]bool{})
	if err != nil {
		t.Fatal(err)
	}
	if !hasObject(items, "integration_items", "table") || !hasObject(items, "integration_items_view", "view") {
		t.Fatalf("objects=%+v", items)
	}
	info, err := describeMySQLTable(ctx, db, cfg.DBName, "integration_items")
	if err != nil {
		t.Fatal(err)
	}
	if len(info.Columns) != 4 || info.Columns[0].TypeClass != "integer" || info.Columns[3].TypeClass != "json" || !hasIndex(info.Indexes, "PRIMARY") || !hasIndex(info.Indexes, "uq_integration_status") || len(info.ForeignKeys) != 1 {
		t.Fatalf("table=%+v", info)
	}
	data, err := readRows(ctx, db, "mysql", info, QueryRowsRequest{
		Page:    PageRequest{Number: 1, Size: 100},
		Sort:    []SortSpec{{Column: "id", Direction: "desc"}},
		Filters: []FilterSpec{{Column: "status", Operator: "eq", Value: "active"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Rows) != 2 || integrationText(data.Rows[0][2]) != "active" || len(data.RowVersions) != 2 || data.RowKeys[0]["id"] != "3" {
		t.Fatalf("rows=%+v", data)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = executeMutations(ctx, tx, "mysql", mutationInsert, info, RowMutationRequest{Rows: []RowMutation{{Values: map[string]any{"parent_id": "1", "status": "created", "payload": map[string]any{"source": "insert"}}}}}); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	created, err := readRows(ctx, db, "mysql", info, QueryRowsRequest{Page: PageRequest{Number: 1, Size: 100}, Filters: []FilterSpec{{Column: "status", Operator: "eq", Value: "created"}}})
	if err != nil || len(created.Rows) != 1 {
		t.Fatalf("created=%+v err=%v", created.Rows, err)
	}
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = executeMutations(ctx, tx, "mysql", mutationUpdate, info, RowMutationRequest{Rows: []RowMutation{{Key: created.RowKeys[0], Values: map[string]any{"status": "wrong"}, ExpectedRowVersion: "sha256:" + strings.Repeat("0", 64)}}})
	if !errors.Is(err, ErrRowConflict) {
		t.Fatalf("expected row conflict, got %v", err)
	}
	_ = tx.Rollback()
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = executeMutations(ctx, tx, "mysql", mutationUpdate, info, RowMutationRequest{Rows: []RowMutation{{Key: created.RowKeys[0], Values: map[string]any{"status": "updated"}, ExpectedRowVersion: created.RowVersions[0]}}}); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	updated, err := readRows(ctx, db, "mysql", info, QueryRowsRequest{Page: PageRequest{Number: 1, Size: 100}, Filters: []FilterSpec{{Column: "status", Operator: "eq", Value: "updated"}}})
	if err != nil || len(updated.Rows) != 1 {
		t.Fatalf("updated=%+v err=%v", updated.Rows, err)
	}
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = executeMutations(ctx, tx, "mysql", mutationDelete, info, RowMutationRequest{Rows: []RowMutation{{Key: updated.RowKeys[0], ExpectedRowVersion: updated.RowVersions[0]}}}); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	remaining, err := readRows(ctx, db, "mysql", info, QueryRowsRequest{Page: PageRequest{Number: 1, Size: 100}, Filters: []FilterSpec{{Column: "status", Operator: "eq", Value: "updated"}}})
	if err != nil || len(remaining.Rows) != 0 {
		t.Fatalf("remaining=%+v err=%v", remaining.Rows, err)
	}
	tx, err = db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	sqlResult, err := executeSQLOn(ctx, tx, SQLRequest{SQL: "SELECT status,COUNT(*) FROM integration_items GROUP BY status ORDER BY status", MaxRows: 500}, true)
	_ = tx.Rollback()
	if err != nil || sqlResult.Returned != 2 || len(sqlResult.Columns) != 2 {
		t.Fatalf("sql result=%+v err=%v", sqlResult, err)
	}
	writeResult, err := executeSQLOn(ctx, db, SQLRequest{SQL: "UPDATE integration_items SET payload=JSON_OBJECT('updated',true) WHERE parent_id=1 AND status='active'", MaxRows: 500}, false)
	if err != nil || writeResult.AffectedRows == nil || *writeResult.AffectedRows != 1 {
		t.Fatalf("write result=%+v err=%v", writeResult, err)
	}
	if _, err = db.ExecContext(ctx, `DROP TABLE IF EXISTS integration_ddl`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `CREATE TABLE integration_ddl (id BIGINT PRIMARY KEY, old_name VARCHAR(32) NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	defer db.ExecContext(context.Background(), `DROP TABLE IF EXISTS integration_ddl`)
	ddlInfo, err := describeMySQLTable(ctx, db, cfg.DBName, "integration_ddl")
	if err != nil {
		t.Fatal(err)
	}
	defaultNote := "new"
	ddlRequest := SchemaChangeRequest{ExpectedRevision: ddlInfo.Revision, Operations: []SchemaOperation{
		{Kind: "add_column", Column: &ColumnDefinition{Name: "note", DataType: "varchar(64)", Nullable: true, DefaultSet: true, Default: &defaultNote}},
		{Kind: "add_column", Column: &ColumnDefinition{Name: "parent_id", DataType: "bigint", Nullable: true}},
		{Kind: "rename_column", Name: "old_name", NewName: "new_name"},
		{Kind: "create_index", Index: &IndexDefinition{Name: "idx_ddl_note", Columns: []string{"note"}}},
		{Kind: "add_foreign_key", ForeignKey: &ForeignKeyDefinition{Name: "fk_ddl_parent", Columns: []string{"parent_id"}, ReferencedDatabase: cfg.DBName, ReferencedTable: "integration_parents", ReferencedColumns: []string{"id"}, OnDelete: "SET NULL", OnUpdate: "CASCADE"}},
	}}
	ddlStatements, ddlMode, _, err := buildSchemaPlan("mysql", ddlInfo, ddlRequest)
	if err != nil {
		t.Fatal(err)
	}
	ddlResult, err := executeSchemaPlan(ctx, db, "mysql", SchemaPreview{TransactionMode: ddlMode, Statements: ddlStatements})
	if err != nil || ddlResult.Status != "success" {
		t.Fatalf("ddl result=%+v err=%v", ddlResult, err)
	}
	freshDDL, err := describeMySQLTable(ctx, db, cfg.DBName, "integration_ddl")
	if err != nil || !hasColumn(freshDDL.Columns, "note") || !hasColumn(freshDDL.Columns, "new_name") || !hasIndex(freshDDL.Indexes, "idx_ddl_note") || !hasForeignKey(freshDDL.ForeignKeys, "fk_ddl_parent") {
		t.Fatalf("ddl table=%+v err=%v", freshDDL, err)
	}
	if _, err = db.ExecContext(ctx, `DROP TABLE IF EXISTS integration_ddl_fail`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ExecContext(ctx, `CREATE TABLE integration_ddl_fail (id BIGINT PRIMARY KEY)`); err != nil {
		t.Fatal(err)
	}
	defer db.ExecContext(context.Background(), `DROP TABLE IF EXISTS integration_ddl_fail`)
	partialResult, err := executeSchemaPlan(ctx, db, "mysql", SchemaPreview{TransactionMode: "none", Statements: []DDLStatement{
		{Index: 0, SQL: "ALTER TABLE integration_ddl_fail ADD COLUMN partial_col VARCHAR(16) NULL", Risk: "low"},
		{Index: 1, SQL: "ALTER TABLE integration_ddl_fail DROP COLUMN missing_col", Risk: "high"},
	}})
	if err != nil || partialResult.Status != "partial" || !partialResult.RecoveryRequired {
		t.Fatalf("partial result=%+v err=%v", partialResult, err)
	}
	partialInfo, err := describeMySQLTable(ctx, db, cfg.DBName, "integration_ddl_fail")
	if err != nil || !hasColumn(partialInfo.Columns, "partial_col") {
		t.Fatalf("partial schema=%+v err=%v", partialInfo, err)
	}
	createInfo := TableInfo{Database: cfg.DBName, Schema: cfg.DBName, Table: "integration_created"}
	createStatements, createMode, _, err := buildSchemaPlan("mysql", createInfo, SchemaChangeRequest{Operations: []SchemaOperation{{Kind: "create_table", Columns: []ColumnDefinition{{Name: "id", DataType: "bigint", PrimaryKey: true, AutoIncrement: true}, {Name: "name", DataType: "varchar(64)", Nullable: true}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if result, applyErr := executeSchemaPlan(ctx, db, "mysql", SchemaPreview{TransactionMode: createMode, Statements: createStatements}); applyErr != nil || result.Status != "success" {
		t.Fatalf("create result=%+v err=%v", result, applyErr)
	}
	createdInfo, err := describeMySQLTable(ctx, db, cfg.DBName, "integration_created")
	if err != nil || len(createdInfo.Columns) != 2 {
		t.Fatalf("created table=%+v err=%v", createdInfo, err)
	}
	dropStatements, dropMode, _, err := buildSchemaPlan("mysql", createdInfo, SchemaChangeRequest{Operations: []SchemaOperation{{Kind: "drop_table"}}})
	if err != nil {
		t.Fatal(err)
	}
	if result, applyErr := executeSchemaPlan(ctx, db, "mysql", SchemaPreview{TransactionMode: dropMode, Statements: dropStatements}); applyErr != nil || result.Status != "success" {
		t.Fatalf("drop result=%+v err=%v", result, applyErr)
	}
}

func integrationText(value any) string {
	if raw, ok := value.([]byte); ok {
		return string(raw)
	}
	return value.(string)
}

func hasColumn(columns []ColumnInfo, name string) bool {
	for _, column := range columns {
		if column.Name == name {
			return true
		}
	}
	return false
}

func hasForeignKey(items []ForeignKeyInfo, name string) bool {
	for _, item := range items {
		if item.Name == name {
			return true
		}
	}
	return false
}

func hasObject(items []ObjectInfo, name, kind string) bool {
	for _, item := range items {
		if item.Name == name && item.Type == kind {
			return true
		}
	}
	return false
}

func hasIndex(items []IndexInfo, name string) bool {
	for _, item := range items {
		if item.Name == name {
			return true
		}
	}
	return false
}
