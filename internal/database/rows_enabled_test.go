//go:build database

package database

import (
	"strings"
	"testing"
	"time"
)

func TestBuildRowsQueryUsesBoundValuesAndDeterministicSort(t *testing.T) {
	info := TableInfo{
		Database: "orders", Schema: "public", Table: "items",
		Columns: []ColumnInfo{{Name: "id", TypeClass: "integer", PrimaryKey: true}, {Name: "status", TypeClass: "string"}},
	}
	request := QueryRowsRequest{
		Page:    PageRequest{Number: 2, Size: 100},
		Sort:    []SortSpec{{Column: "status", Direction: "desc"}},
		Filters: []FilterSpec{{Column: "status", Operator: "eq", Value: "paid"}},
	}
	mysql, mysqlArgs := buildRowsQuery("mysql", info, request)
	if !strings.Contains(mysql, "`orders`.`items`") || !strings.Contains(mysql, "ORDER BY `status` DESC,`id` ASC") || strings.Contains(mysql, "paid") {
		t.Fatalf("mysql=%s args=%v", mysql, mysqlArgs)
	}
	database, pgArgs := buildRowsQuery("postgres", info, request)
	if !strings.Contains(database, `"public"."items"`) || !strings.Contains(database, "$2") || strings.Contains(database, "paid") {
		t.Fatalf("postgres=%s args=%v", database, pgArgs)
	}
	if mysqlArgs[0] != "paid" || pgArgs[0] != "paid" || mysqlArgs[len(mysqlArgs)-1] != int64(100) {
		t.Fatalf("mysql args=%v pg args=%v", mysqlArgs, pgArgs)
	}
}

func TestBuildRowsQuerySupportsORFilterLogic(t *testing.T) {
	info := TableInfo{Database: "orders", Table: "items", Columns: []ColumnInfo{{Name: "id", TypeClass: "integer", PrimaryKey: true}, {Name: "status", TypeClass: "string"}, {Name: "owner", TypeClass: "string"}}}
	request := QueryRowsRequest{
		Page: PageRequest{Number: 1, Size: 100},
		Filters: []FilterSpec{
			{Column: "status", Operator: "eq", Value: "paid"},
			{Column: "owner", Operator: "eq", Value: "alice"},
		},
		FilterLogic: "or",
	}
	query, _ := buildRowsQuery("postgres", info, request)
	if !strings.Contains(query, `("status" = $1 OR "owner" = $2)`) {
		t.Fatalf("unexpected OR query: %s", query)
	}
}

func TestBuildRowsQuerySupportsNestedFilterGroups(t *testing.T) {
	info := TableInfo{Database: "orders", Table: "items", Columns: []ColumnInfo{{Name: "id", TypeClass: "integer", PrimaryKey: true}, {Name: "status", TypeClass: "string"}, {Name: "owner", TypeClass: "string"}, {Name: "region", TypeClass: "string"}}}
	request := QueryRowsRequest{
		Page:        PageRequest{Number: 1, Size: 100},
		Filters:     []FilterSpec{{Column: "status", Operator: "eq", Value: "paid"}},
		FilterLogic: "and",
		FilterTree: &FilterGroup{Logic: "or", Groups: []FilterGroup{
			{Logic: "and", Filters: []FilterSpec{{Column: "owner", Operator: "eq", Value: "alice"}, {Column: "region", Operator: "eq", Value: "cn"}}},
			{Logic: "and", Filters: []FilterSpec{{Column: "owner", Operator: "eq", Value: "bob"}, {Column: "region", Operator: "eq", Value: "us"}}},
		}},
	}
	query, _ := buildRowsQuery("postgres", info, request)
	if !strings.Contains(query, `("status" = $1 AND (("owner" = $2 AND "region" = $3) OR ("owner" = $4 AND "region" = $5)))`) {
		t.Fatalf("unexpected nested query: %s", query)
	}
}

func TestConvertRowValuePreservesWideTypes(t *testing.T) {
	if value, err := convertRowValue(ColumnInfo{DataType: "bigint", TypeClass: "integer"}, int64(9_007_199_254_740_993)); err != nil || value != "9007199254740993" {
		t.Fatalf("bigint=%v err=%v", value, err)
	}
	if value, err := convertRowValue(ColumnInfo{DataType: "numeric", TypeClass: "decimal"}, []byte("1234567890.123456789")); err != nil || value != "1234567890.123456789" {
		t.Fatalf("decimal=%v err=%v", value, err)
	}
	binary, err := convertRowValue(ColumnInfo{DataType: "blob", TypeClass: "binary", Binary: true}, []byte{0, 1, 2})
	if err != nil {
		t.Fatal(err)
	}
	cell, ok := binary.(map[string]any)
	if !ok || cell["base64"] != "AAEC" {
		t.Fatalf("binary=%#v", binary)
	}
	timestamp := time.Date(2026, 12, 12, 10, 30, 0, 123_000_000, time.UTC)
	if value, err := convertRowValue(ColumnInfo{DataType: "timestamp", TypeClass: "datetime"}, timestamp); err != nil || value != "2026-12-12T10:30:00.123Z" {
		t.Fatalf("timestamp=%v err=%v", value, err)
	}
}
