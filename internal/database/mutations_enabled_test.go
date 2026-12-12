//go:build database

package database

import (
	"strings"
	"testing"
)

func TestMutationBuildersUseQuotedIdentifiersAndParameters(t *testing.T) {
	info := TableInfo{
		Database: "orders", Schema: "public", Table: "items",
		Columns: []ColumnInfo{{Name: "id", TypeClass: "integer", PrimaryKey: true}, {Name: "status", TypeClass: "string"}, {Name: "note", TypeClass: "string", Nullable: true}},
		Indexes: []IndexInfo{{Name: "PRIMARY", Primary: true, Unique: true, Columns: []string{"id"}}},
	}
	insertRows := []RowMutation{{Values: map[string]any{"id": "9001", "status": "active"}}, {Values: map[string]any{"status": "paused"}}}
	query, args, err := buildInsertMutation("postgres", info, insertRows, mutationInsertColumns(info, insertRows))
	if err != nil || !strings.Contains(query, `"public"."items"`) || !strings.Contains(query, "DEFAULT") || strings.Contains(query, "active") || len(args) != 3 {
		t.Fatalf("query=%s args=%v err=%v", query, args, err)
	}
	update, updateArgs, err := buildUpdateMutation("postgres", info, RowMutation{Key: map[string]any{"id": "9001"}, Values: map[string]any{"status": "paid"}})
	if err != nil || !strings.Contains(update, `"status"=$1`) || !strings.Contains(update, `"id"=$2`) || len(updateArgs) != 2 {
		t.Fatalf("query=%s args=%v err=%v", update, updateArgs, err)
	}
	deleteQuery, deleteArgs, err := buildDeleteMutation("mysql", info, map[string]any{"id": "9001"})
	if err != nil || !strings.Contains(deleteQuery, "WHERE `id`=?") || len(deleteArgs) != 1 {
		t.Fatalf("query=%s args=%v err=%v", deleteQuery, deleteArgs, err)
	}
}

func TestBuildUpdateMutationPreviewRendersConcreteSQL(t *testing.T) {
	info := TableInfo{
		Database: "orders", Schema: "public", Table: "items",
		Columns: []ColumnInfo{
			{Name: "id", TypeClass: "integer", PrimaryKey: true},
			{Name: "status", TypeClass: "string"},
			{Name: "note", TypeClass: "string", Nullable: true},
		},
		Indexes: []IndexInfo{{Name: "PRIMARY", Primary: true, Unique: true, Columns: []string{"id"}}},
	}
	preview, err := buildUpdateMutationPreview("postgres", info, []RowMutation{
		{Key: map[string]any{"id": "9001"}, Values: map[string]any{"status": "customer's", "note": nil}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if preview.RowCount != 1 || preview.FieldCount != 2 || len(preview.Statements) != 1 {
		t.Fatalf("unexpected preview: %+v", preview)
	}
	sql := preview.Statements[0].SQL
	if !strings.Contains(sql, `"status"='customer''s'`) || !strings.Contains(sql, `"note"=NULL`) || !strings.Contains(sql, `"id"='9001'`) || strings.Contains(sql, "$1") {
		t.Fatalf("unexpected preview SQL: %s", sql)
	}
}

func TestBuildInsertMutationPreviewRendersConcreteSQL(t *testing.T) {
	info := TableInfo{
		Database: "orders", Table: "items",
		Columns: []ColumnInfo{{Name: "id", TypeClass: "integer"}, {Name: "status", TypeClass: "string"}, {Name: "note", TypeClass: "string", Nullable: true}},
	}
	preview, err := buildInsertMutationPreview("mysql", info, []RowMutation{{Values: map[string]any{"id": "9001", "status": "new", "note": nil}}})
	if err != nil {
		t.Fatal(err)
	}
	if preview.RowCount != 1 || preview.FieldCount != 3 || len(preview.Statements) != 1 {
		t.Fatalf("unexpected preview: %+v", preview)
	}
	sql := preview.Statements[0].SQL
	if !strings.Contains(sql, "INSERT INTO `orders`.`items`") || !strings.Contains(sql, "('9001','new',NULL)") || strings.Contains(sql, "?") {
		t.Fatalf("unexpected insert preview SQL: %s", sql)
	}
}

func TestBuildBatchMutationPreviewCombinesUpdatesAndInserts(t *testing.T) {
	info := TableInfo{
		Database: "orders", Table: "items",
		Columns: []ColumnInfo{{Name: "id", TypeClass: "integer", PrimaryKey: true}, {Name: "status", TypeClass: "string"}},
		Indexes: []IndexInfo{{Name: "PRIMARY", Primary: true, Unique: true, Columns: []string{"id"}}},
	}
	preview, err := buildBatchMutationPreview("mysql", info, RowBatchMutationRequest{
		Updates: []RowMutation{{Key: map[string]any{"id": "1"}, Values: map[string]any{"status": "paid"}}},
		Inserts: []RowMutation{{Values: map[string]any{"id": "2", "status": "new"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if preview.RowCount != 2 || preview.FieldCount != 3 || len(preview.Statements) != 2 {
		t.Fatalf("unexpected batch preview: %+v", preview)
	}
	if !strings.HasPrefix(preview.Statements[0].SQL, "UPDATE `orders`.`items`") || !strings.HasPrefix(preview.Statements[1].SQL, "INSERT INTO `orders`.`items`") || preview.Statements[1].Index != 1 {
		t.Fatalf("unexpected batch statements: %+v", preview.Statements)
	}
}
