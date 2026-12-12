package database

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeSchemaChangeValidatesCatalogAndTypes(t *testing.T) {
	info := TableInfo{
		Revision: "sha256:" + strings.Repeat("a", 64),
		Columns:  []ColumnInfo{{Name: "id", DataType: "bigint", PrimaryKey: true}, {Name: "status", DataType: "varchar(32)"}},
		Indexes:  []IndexInfo{{Name: "PRIMARY", Primary: true, Unique: true, Columns: []string{"id"}}},
	}
	valid := SchemaChangeRequest{
		Object: TableRef{Database: "orders", Table: "items"}, ExpectedRevision: info.Revision,
		Operations: []SchemaOperation{{Kind: "add_column", Column: &ColumnDefinition{Name: "备注", DataType: "varchar(255)", Nullable: true}, Position: "after:status"}},
	}
	if err := normalizeSchemaChange(info, &valid); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]SchemaChangeRequest{
		"unknown column": {
			Object: valid.Object, ExpectedRevision: info.Revision,
			Operations: []SchemaOperation{{Kind: "drop_column", Name: "missing"}},
		},
		"unsafe type": {
			Object: valid.Object, ExpectedRevision: info.Revision,
			Operations: []SchemaOperation{{Kind: "add_column", Column: &ColumnDefinition{Name: "bad", DataType: "text; DROP TABLE items"}}},
		},
		"unsafe charset": {
			Object: valid.Object, ExpectedRevision: info.Revision,
			Operations: []SchemaOperation{{Kind: "add_column", Column: &ColumnDefinition{Name: "bad_charset", DataType: "text", Charset: "utf8; DROP TABLE items"}}},
		},
		"unsafe table engine": {
			Object: valid.Object, ExpectedRevision: info.Revision,
			Operations: []SchemaOperation{{Kind: "alter_table_options", TableOptions: &TableOptions{Engine: "InnoDB; DROP TABLE items"}}},
		},
		"invalid index method": {
			Object: valid.Object, ExpectedRevision: info.Revision,
			Operations: []SchemaOperation{{Kind: "create_index", Index: &IndexDefinition{Name: "bad_method", Columns: []string{"status"}, Method: "unknown"}}},
		},
		"primary index": {
			Object: valid.Object, ExpectedRevision: info.Revision,
			Operations: []SchemaOperation{{Kind: "drop_index", Name: "PRIMARY"}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if err := normalizeSchemaChange(info, &change); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestSchemaChangeDigestIsDeterministic(t *testing.T) {
	request := SchemaChangeRequest{Object: TableRef{Database: "orders", Table: "items"}, Operations: []SchemaOperation{{Kind: "drop_column", Name: "note"}}}
	statements := []DDLStatement{{Index: 0, SQL: "ALTER TABLE items DROP COLUMN note", Risk: "high", Summary: "drop"}}
	first, err := schemaChangeDigest(request, statements)
	if err != nil {
		t.Fatal(err)
	}
	second, _ := schemaChangeDigest(request, statements)
	if first == "" || first != second {
		t.Fatalf("first=%q second=%q", first, second)
	}
}

func TestForeignKeyValidationAndTypeCompatibility(t *testing.T) {
	info := TableInfo{
		Revision:    "sha256:" + strings.Repeat("c", 64),
		Columns:     []ColumnInfo{{Name: "parent_id", DataType: "bigint", TypeClass: "integer", Nullable: true}, {Name: "required_parent", DataType: "bigint", TypeClass: "integer", Nullable: false}},
		ForeignKeys: []ForeignKeyInfo{{Name: "existing", Columns: []string{"parent_id"}}},
	}
	request := SchemaChangeRequest{Object: TableRef{Database: "orders", Table: "items"}, ExpectedRevision: info.Revision, Operations: []SchemaOperation{{Kind: "add_foreign_key", ForeignKey: &ForeignKeyDefinition{Name: "fk_parent", Columns: []string{"parent_id"}, ReferencedTable: "parents", ReferencedColumns: []string{"id"}, OnDelete: "set null", OnUpdate: "cascade"}}}}
	if err := normalizeSchemaChange(info, &request); err != nil {
		t.Fatal(err)
	}
	foreignKey := request.Operations[0].ForeignKey
	if foreignKey.OnDelete != "SET NULL" || foreignKey.OnUpdate != "CASCADE" {
		t.Fatalf("foreign key=%+v", foreignKey)
	}
	if !compatibleForeignKeyTypes("integer", "decimal") || compatibleForeignKeyTypes("string", "integer") {
		t.Fatal("foreign key type compatibility mismatch")
	}
}

func TestCreateAndDropTableValidation(t *testing.T) {
	createInfo := TableInfo{Database: "orders", Schema: "public", Table: "new_table", Revision: ""}
	create := SchemaChangeRequest{Object: TableRef{Database: "orders", Schema: "public", Table: "new_table"}, Operations: []SchemaOperation{{Kind: "create_table", Columns: []ColumnDefinition{{Name: "id", DataType: "bigint", PrimaryKey: true, AutoIncrement: true}, {Name: "name", DataType: "varchar(255)", Nullable: true}}}}}
	if err := normalizeSchemaChange(createInfo, &create); err != nil {
		t.Fatal(err)
	}
	dropInfo := TableInfo{Database: "orders", Table: "existing", Revision: "sha256:" + strings.Repeat("d", 64)}
	drop := SchemaChangeRequest{Object: TableRef{Database: "orders", Table: "existing"}, ExpectedRevision: dropInfo.Revision, Operations: []SchemaOperation{{Kind: "drop_table"}}}
	if err := normalizeSchemaChange(dropInfo, &drop); err != nil {
		t.Fatal(err)
	}
}

func TestSchemaChangeAllowsReplaceIndexAndForeignKey(t *testing.T) {
	info := TableInfo{
		Revision:    "sha256:" + strings.Repeat("f", 64),
		Columns:     []ColumnInfo{{Name: "id", DataType: "bigint"}, {Name: "status", DataType: "varchar(32)"}, {Name: "email", DataType: "varchar(255)"}},
		Indexes:     []IndexInfo{{Name: "idx_users_status", Columns: []string{"status"}}},
		ForeignKeys: []ForeignKeyInfo{{Name: "fk_user_status", Columns: []string{"status"}, ReferencedTable: "accounts", ReferencedColumns: []string{"status"}}},
	}
	request := SchemaChangeRequest{Object: TableRef{Database: "orders", Table: "users"}, ExpectedRevision: info.Revision, Operations: []SchemaOperation{
		{Kind: "drop_index", Name: "idx_users_status"},
		{Kind: "drop_foreign_key", Name: "fk_user_status"},
		{Kind: "create_index", Index: &IndexDefinition{Name: "idx_users_status", Columns: []string{"email"}}},
		{Kind: "add_foreign_key", ForeignKey: &ForeignKeyDefinition{Name: "fk_user_status", Columns: []string{"email"}, ReferencedTable: "accounts", ReferencedColumns: []string{"email"}}},
	}}
	if err := normalizeSchemaChange(info, &request); err != nil {
		t.Fatal(err)
	}
}
