package database

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeQueryRowsRequestRejectsUnsafeInputs(t *testing.T) {
	info := TableInfo{Columns: []ColumnInfo{{Name: "id", TypeClass: "integer", PrimaryKey: true}, {Name: "status", TypeClass: "string"}}}
	for name, request := range map[string]QueryRowsRequest{
		"page size": {Page: PageRequest{Number: 1, Size: 42}},
		"sort":      {Page: PageRequest{Number: 1, Size: 100}, Sort: []SortSpec{{Column: "unknown", Direction: "asc"}}},
		"filter":    {Page: PageRequest{Number: 1, Size: 100}, Filters: []FilterSpec{{Column: "status", Operator: "raw", Value: "x"}}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := normalizeQueryRowsRequest(info, &request); !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("err=%v", err)
			}
		})
	}
}

func TestRowKeyColumnsPrefersPrimaryThenUnique(t *testing.T) {
	info := TableInfo{
		Columns: []ColumnInfo{{Name: "id", PrimaryKey: true}, {Name: "status", Nullable: false}, {Name: "tenant", Nullable: false}},
		Indexes: []IndexInfo{{Name: "uq", Unique: true, Columns: []string{"tenant", "status"}}},
	}
	if keys := rowKeyColumns(info); len(keys) != 1 || keys[0] != "id" {
		t.Fatalf("primary keys=%v", keys)
	}
	info.Columns[0].PrimaryKey = false
	if keys := rowKeyColumns(info); len(keys) != 2 || keys[0] != "tenant" || keys[1] != "status" {
		t.Fatalf("unique keys=%v", keys)
	}
}

func TestQuoteIdentifierEscapesDialectQuotes(t *testing.T) {
	if value := quoteIdentifier("mysql", "odd`name"); value != "`odd``name`" {
		t.Fatalf("mysql=%q", value)
	}
	if value := quoteIdentifier("postgres", `odd"name`); value != `"odd""name"` {
		t.Fatalf("postgres=%q", value)
	}
	if !strings.Contains(qualifiedTable("postgres", TableInfo{Schema: "public", Table: "orders"}), `"public"."orders"`) {
		t.Fatal("qualified postgres name is not safe")
	}
}
