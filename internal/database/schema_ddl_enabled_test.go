//go:build database

package database

import (
	"errors"
	"strings"
	"testing"
)

func TestBuildSchemaPlanMySQL(t *testing.T) {
	info := TableInfo{Database: "orders", Schema: "orders", Table: "items", Revision: "sha256:" + strings.Repeat("a", 64), Columns: []ColumnInfo{{Name: "id", DataType: "bigint", PrimaryKey: true}, {Name: "status", DataType: "varchar(32)", Nullable: false}}, Indexes: []IndexInfo{{Name: "PRIMARY", Primary: true, Unique: true, Columns: []string{"id"}}}}
	defaultValue := "queued"
	request := SchemaChangeRequest{ExpectedRevision: info.Revision, Operations: []SchemaOperation{
		{Kind: "add_column", Column: &ColumnDefinition{Name: "state", DataType: "varchar(32)", DefaultSet: true, Default: &defaultValue}, Position: "after:status"},
		{Kind: "rename_column", Name: "status", NewName: "order_status"},
		{Kind: "drop_column", Name: "id"},
		{Kind: "create_index", Index: &IndexDefinition{Name: "idx_state", Columns: []string{"state"}, Unique: true}},
	}}
	statements, mode, warnings, err := buildSchemaPlan("mysql", info, request)
	if err != nil {
		t.Fatal(err)
	}
	if mode != "none" || len(statements) != 4 || len(warnings) == 0 || !strings.Contains(statements[0].SQL, "DEFAULT 'queued'") || !strings.Contains(statements[0].SQL, "AFTER `status`") || !strings.Contains(statements[3].SQL, "CREATE UNIQUE INDEX") {
		t.Fatalf("mode=%s warnings=%v statements=%+v", mode, warnings, statements)
	}
}

func TestBuildSchemaPlanPostgresCommentAndAlter(t *testing.T) {
	info := TableInfo{Database: "orders", Schema: "public", Table: "items", Revision: "sha256:" + strings.Repeat("b", 64), Columns: []ColumnInfo{{Name: "status", DataType: "text", Nullable: false}}, Indexes: []IndexInfo{}}
	request := SchemaChangeRequest{ExpectedRevision: info.Revision, Operations: []SchemaOperation{{Kind: "alter_column", Column: &ColumnDefinition{Name: "status", DataType: "varchar(64)", Nullable: true, Comment: "状态"}}}}
	statements, mode, _, err := buildSchemaPlan("postgres", info, request)
	if err != nil {
		t.Fatal(err)
	}
	if mode != "transactional" || len(statements) != 3 || !strings.Contains(statements[0].SQL, "TYPE varchar(64)") || !strings.Contains(statements[1].SQL, "DROP NOT NULL") || !strings.Contains(statements[2].SQL, "COMMENT ON COLUMN") {
		t.Fatalf("mode=%s statements=%+v", mode, statements)
	}
}

func TestBuildSchemaPlanMySQLAlterColumnPositionPreservesCharset(t *testing.T) {
	info := TableInfo{
		Database: "orders", Schema: "orders", Table: "items",
		Columns: []ColumnInfo{
			{Name: "id", DataType: "bigint", PrimaryKey: true},
			{Name: "status", DataType: "varchar(32)", Nullable: false, Charset: "utf8mb4", Collation: "utf8mb4_bin"},
		},
	}
	request := SchemaChangeRequest{Operations: []SchemaOperation{{
		Kind: "alter_column", Position: "first",
		Column: &ColumnDefinition{Name: "status", DataType: "varchar(32)", Charset: "utf8mb4", Collation: "utf8mb4_unicode_ci", Nullable: false},
	}}}
	statements, _, _, err := buildSchemaPlan("mysql", info, request)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 1 || !strings.Contains(statements[0].SQL, "CHARACTER SET utf8mb4") || !strings.Contains(statements[0].SQL, "COLLATE utf8mb4_unicode_ci") || !strings.HasSuffix(statements[0].SQL, " FIRST") {
		t.Fatalf("statements=%+v", statements)
	}
}

func TestBuildSchemaPlanPostgresRejectsColumnCharset(t *testing.T) {
	info := TableInfo{Database: "orders", Schema: "public", Table: "items", Columns: []ColumnInfo{{Name: "status", DataType: "text"}}}
	request := SchemaChangeRequest{Operations: []SchemaOperation{{
		Kind: "alter_column", Column: &ColumnDefinition{Name: "status", DataType: "text", Charset: "utf8"},
	}}}
	if _, _, _, err := buildSchemaPlan("postgres", info, request); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid input, got %v", err)
	}
}

func TestBuildSchemaPlanPostgresRejectsPhysicalColumnReorder(t *testing.T) {
	info := TableInfo{Database: "orders", Schema: "public", Table: "items", Columns: []ColumnInfo{{Name: "status", DataType: "text"}}}
	request := SchemaChangeRequest{Operations: []SchemaOperation{{
		Kind: "alter_column", Position: "first",
		Column: &ColumnDefinition{Name: "status", DataType: "text"},
	}}}
	if _, _, _, err := buildSchemaPlan("postgres", info, request); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected invalid input, got %v", err)
	}
}

func TestBuildSchemaPlanForeignKeys(t *testing.T) {
	info := TableInfo{Database: "orders", Schema: "public", Table: "items", Revision: "sha256:" + strings.Repeat("c", 64), Columns: []ColumnInfo{{Name: "parent_id", DataType: "bigint", TypeClass: "integer", Nullable: true}}, ForeignKeys: []ForeignKeyInfo{{Name: "fk_old", Columns: []string{"parent_id"}}}}
	request := SchemaChangeRequest{ExpectedRevision: info.Revision, Operations: []SchemaOperation{
		{Kind: "add_foreign_key", ForeignKey: &ForeignKeyDefinition{Name: "fk_parent", Columns: []string{"parent_id"}, ReferencedTable: "parents", ReferencedColumns: []string{"id"}, OnDelete: "SET NULL", OnUpdate: "CASCADE"}},
		{Kind: "drop_foreign_key", Name: "fk_old"},
	}}
	statements, _, _, err := buildSchemaPlan("postgres", info, request)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 2 || !strings.Contains(statements[0].SQL, `"public"."parents"`) || !strings.Contains(statements[0].SQL, "ON DELETE SET NULL") || !strings.Contains(statements[1].SQL, "DROP CONSTRAINT") {
		t.Fatalf("statements=%+v", statements)
	}
}

func TestBuildCreateAndDropTablePlan(t *testing.T) {
	info := TableInfo{Database: "orders", Schema: "public", Table: "new_items"}
	create := SchemaChangeRequest{Operations: []SchemaOperation{{
		Kind:        "create_table",
		Columns:     []ColumnDefinition{{Name: "id", DataType: "bigint", PrimaryKey: true, AutoIncrement: true}, {Name: "name", DataType: "varchar(255)", Nullable: true}},
		Indexes:     []IndexDefinition{{Name: "uq_new_items_name", Columns: []string{"name"}, Unique: true}},
		ForeignKeys: []ForeignKeyDefinition{{Name: "fk_new_items_parent", Columns: []string{"id"}, ReferencedTable: "parents", ReferencedColumns: []string{"id"}, OnDelete: "CASCADE", OnUpdate: "NO ACTION"}},
	}}}
	statements, _, _, err := buildSchemaPlan("postgres", info, create)
	if err != nil || len(statements) != 3 || !strings.Contains(statements[0].SQL, "CREATE TABLE") || !strings.Contains(statements[0].SQL, "GENERATED BY DEFAULT AS IDENTITY") || !strings.Contains(statements[0].SQL, "PRIMARY KEY") || !strings.Contains(statements[1].SQL, "CREATE UNIQUE INDEX") || !strings.Contains(statements[2].SQL, "FOREIGN KEY") {
		t.Fatalf("statements=%+v err=%v", statements, err)
	}
	drop, _, _, err := buildSchemaPlan("mysql", TableInfo{Database: "orders", Schema: "orders", Table: "new_items"}, SchemaChangeRequest{Operations: []SchemaOperation{{Kind: "drop_table"}}})
	if err != nil || len(drop) != 1 || !strings.Contains(drop[0].SQL, "DROP TABLE") {
		t.Fatalf("drop=%+v err=%v", drop, err)
	}
}

func TestBuildTableOptionsPlan(t *testing.T) {
	info := TableInfo{
		Database: "orders", Schema: "orders", Table: "items", Revision: "sha256:" + strings.Repeat("e", 64),
		Options: TableOptions{Engine: "InnoDB", Charset: "utf8mb4", Collation: "utf8mb4_bin", Comment: "old"},
		Columns: []ColumnInfo{{Name: "id", DataType: "bigint"}},
	}
	alter := SchemaChangeRequest{Operations: []SchemaOperation{{
		Kind:         "alter_table_options",
		TableOptions: &TableOptions{Engine: "MyISAM", Charset: "utf8mb4", Collation: "", Comment: "new"},
	}}}
	statements, _, _, err := buildSchemaPlan("mysql", info, alter)
	if err != nil {
		t.Fatal(err)
	}
	if len(statements) != 1 || !strings.Contains(statements[0].SQL, "ENGINE=MyISAM") || !strings.Contains(statements[0].SQL, "COMMENT='new'") {
		t.Fatalf("statements=%+v", statements)
	}
	create := SchemaChangeRequest{Operations: []SchemaOperation{{
		Kind: "create_table", Columns: []ColumnDefinition{{Name: "id", DataType: "bigint"}},
		TableOptions: &TableOptions{Engine: "InnoDB", Charset: "utf8mb4", Collation: "utf8mb4_bin", Comment: "audit"},
	}}}
	created, _, _, err := buildSchemaPlan("mysql", TableInfo{Database: "orders", Table: "audit"}, create)
	if err != nil || len(created) != 1 || !strings.Contains(created[0].SQL, "ENGINE=InnoDB") || !strings.Contains(created[0].SQL, "COMMENT='audit'") {
		t.Fatalf("created=%+v err=%v", created, err)
	}
	pg := SchemaChangeRequest{Operations: []SchemaOperation{{Kind: "alter_table_options", TableOptions: &TableOptions{Comment: "new comment"}}}}
	pgStatements, _, _, err := buildSchemaPlan("postgres", TableInfo{Database: "orders", Schema: "public", Table: "items", Options: TableOptions{Comment: "old"}}, pg)
	if err != nil || len(pgStatements) != 1 || !strings.Contains(pgStatements[0].SQL, "COMMENT ON TABLE") {
		t.Fatalf("pgStatements=%+v err=%v", pgStatements, err)
	}
}

func TestBuildIndexMethodPlan(t *testing.T) {
	info := TableInfo{Database: "orders", Schema: "orders", Table: "items", Columns: []ColumnInfo{{Name: "body", DataType: "text"}, {Name: "tags", DataType: "jsonb"}}}
	mysql := SchemaChangeRequest{Operations: []SchemaOperation{{Kind: "create_index", Index: &IndexDefinition{Name: "ft_body", Columns: []string{"body"}, Method: "fulltext"}}}}
	mysqlStatements, _, _, err := buildSchemaPlan("mysql", info, mysql)
	if err != nil || len(mysqlStatements) != 1 || !strings.Contains(mysqlStatements[0].SQL, "CREATE FULLTEXT INDEX") {
		t.Fatalf("mysql=%+v err=%v", mysqlStatements, err)
	}
	pg := SchemaChangeRequest{Operations: []SchemaOperation{{Kind: "create_index", Index: &IndexDefinition{Name: "idx_tags", Columns: []string{"tags"}, Method: "gin"}}}}
	pgStatements, _, _, err := buildSchemaPlan("postgres", info, pg)
	if err != nil || len(pgStatements) != 1 || !strings.Contains(pgStatements[0].SQL, "USING gin") {
		t.Fatalf("pg=%+v err=%v", pgStatements, err)
	}
}
