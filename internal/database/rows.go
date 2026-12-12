package database

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	DefaultRowPageSize = 100
	MaxRowPageSize     = 5000
	MaxRowFilters      = 20
	MaxRowSorts        = 3
	queryRowsTimeout   = 30 * time.Second
)

type rowQueryData struct {
	Rows        [][]any
	RowKeys     []map[string]any
	RowVersions []string
	HasMore     bool
	Total       *int64
	Truncated   bool
}

var allowedRowPageSizes = map[int]bool{100: true, 500: true, 1000: true, 5000: true}

func normalizeQueryRowsRequest(info TableInfo, request *QueryRowsRequest) error {
	if request.Page.Number == 0 {
		request.Page.Number = 1
	}
	if request.Page.Size == 0 {
		request.Page.Size = DefaultRowPageSize
	}
	if request.Page.Number < 1 || request.Page.Number > 1_000_000 {
		return fmt.Errorf("%w: 页码超出范围", ErrInvalidInput)
	}
	if !allowedRowPageSizes[request.Page.Size] {
		return fmt.Errorf("%w: 每页行数只能选择 100、500、1000 或 5000", ErrInvalidInput)
	}
	if len(request.Sort) > MaxRowSorts {
		return fmt.Errorf("%w: 排序字段不能超过 3 个", ErrInvalidInput)
	}
	request.FilterLogic = strings.ToLower(strings.TrimSpace(request.FilterLogic))
	if request.FilterLogic == "" {
		request.FilterLogic = "and"
	}
	if request.FilterLogic != "and" && request.FilterLogic != "or" {
		return fmt.Errorf("%w: 筛选组合方式只能是 AND 或 OR", ErrInvalidInput)
	}
	columns := make(map[string]ColumnInfo, len(info.Columns))
	for _, column := range info.Columns {
		columns[column.Name] = column
	}
	for index := range request.Sort {
		item := &request.Sort[index]
		item.Column = strings.TrimSpace(item.Column)
		column, ok := columns[item.Column]
		if !ok {
			return fmt.Errorf("%w: 排序字段不存在", ErrInvalidInput)
		}
		if column.TypeClass == "json" || column.TypeClass == "geometry" || column.TypeClass == "array" {
			return fmt.Errorf("%w: 该字段类型不支持排序", ErrInvalidInput)
		}
		item.Direction = strings.ToLower(strings.TrimSpace(item.Direction))
		if item.Direction == "" {
			item.Direction = "asc"
		}
		if item.Direction != "asc" && item.Direction != "desc" {
			return fmt.Errorf("%w: 排序方向无效", ErrInvalidInput)
		}
	}
	totalFilters := len(request.Filters)
	for index := range request.Filters {
		if err := normalizeFilterSpec(&request.Filters[index], columns); err != nil {
			return err
		}
	}
	if request.FilterTree != nil {
		depth := 1
		if err := normalizeFilterGroup(request.FilterTree, columns, depth, &totalFilters); err != nil {
			return err
		}
	}
	if totalFilters > MaxRowFilters {
		return fmt.Errorf("%w: 筛选条件不能超过 20 个", ErrInvalidInput)
	}
	return nil
}

func normalizeFilterGroup(group *FilterGroup, columns map[string]ColumnInfo, depth int, total *int) error {
	if depth > 3 {
		return fmt.Errorf("%w: 筛选分组最多嵌套 3 层", ErrInvalidInput)
	}
	group.Logic = strings.ToLower(strings.TrimSpace(group.Logic))
	if group.Logic == "" {
		group.Logic = "and"
	}
	if group.Logic != "and" && group.Logic != "or" {
		return fmt.Errorf("%w: 筛选分组组合方式只能是 AND 或 OR", ErrInvalidInput)
	}
	*total += len(group.Filters)
	for index := range group.Filters {
		if err := normalizeFilterSpec(&group.Filters[index], columns); err != nil {
			return err
		}
	}
	for index := range group.Groups {
		if err := normalizeFilterGroup(&group.Groups[index], columns, depth+1, total); err != nil {
			return err
		}
	}
	return nil
}

func normalizeFilterSpec(item *FilterSpec, columns map[string]ColumnInfo) error {
	item.Column = strings.TrimSpace(item.Column)
	item.Operator = strings.ToLower(strings.TrimSpace(item.Operator))
	column, ok := columns[item.Column]
	if !ok {
		return fmt.Errorf("%w: 筛选字段不存在", ErrInvalidInput)
	}
	switch item.Operator {
	case "eq", "ne", "lt", "lte", "gt", "gte", "contains", "starts_with", "ends_with", "is_null", "is_not_null":
		if item.Value == nil && item.Operator != "is_null" && item.Operator != "is_not_null" {
			return fmt.Errorf("%w: 筛选值不能为空；请使用空值筛选操作", ErrInvalidInput)
		}
		if item.Operator != "is_null" && item.Operator != "is_not_null" && !validScalarFilterValue(item.Value) {
			return fmt.Errorf("%w: 筛选值必须是字符串、数字、布尔值或空值", ErrInvalidInput)
		}
	case "in":
		if len(item.Values) == 0 || len(item.Values) > 100 {
			return fmt.Errorf("%w: IN 筛选需要 1 到 100 个值", ErrInvalidInput)
		}
		for _, value := range item.Values {
			if !validScalarFilterValue(value) {
				return fmt.Errorf("%w: IN 筛选值无效", ErrInvalidInput)
			}
		}
	case "between":
		if len(item.Values) != 2 {
			return fmt.Errorf("%w: BETWEEN 筛选需要两个值", ErrInvalidInput)
		}
		for _, value := range item.Values {
			if !validScalarFilterValue(value) {
				return fmt.Errorf("%w: BETWEEN 筛选值无效", ErrInvalidInput)
			}
		}
	default:
		return fmt.Errorf("%w: 筛选操作无效", ErrInvalidInput)
	}
	if column.Binary && item.Operator != "eq" && item.Operator != "ne" && item.Operator != "is_null" && item.Operator != "is_not_null" {
		return fmt.Errorf("%w: 二进制字段不支持该筛选操作", ErrInvalidInput)
	}
	if (column.TypeClass == "json" || column.TypeClass == "geometry" || column.TypeClass == "array") && item.Operator != "is_null" && item.Operator != "is_not_null" {
		return fmt.Errorf("%w: 该字段类型不支持所选筛选操作", ErrInvalidInput)
	}
	return nil
}

func validScalarFilterValue(value any) bool {
	switch value.(type) {
	case string, bool, float32, float64, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, json.Number:
		return true
	default:
		return false
	}
}

func rowKeyColumns(info TableInfo) []string {
	primary := make([]string, 0)
	for _, column := range info.Columns {
		if column.PrimaryKey {
			primary = append(primary, column.Name)
		}
	}
	if len(primary) > 0 {
		return primary
	}
	nonNullable := make(map[string]bool, len(info.Columns))
	for _, column := range info.Columns {
		nonNullable[column.Name] = !column.Nullable
	}
	for _, index := range info.Indexes {
		if !index.Unique || len(index.Columns) == 0 {
			continue
		}
		valid := true
		for _, name := range index.Columns {
			if !nonNullable[name] {
				valid = false
				break
			}
		}
		if valid {
			return append([]string(nil), index.Columns...)
		}
	}
	return nil
}

func defaultRowSort(info TableInfo) []SortSpec {
	keys := rowKeyColumns(info)
	if len(keys) == 0 {
		return nil
	}
	out := make([]SortSpec, 0, len(keys))
	for _, column := range keys {
		out = append(out, SortSpec{Column: column, Direction: "asc"})
	}
	return out
}

func quoteIdentifier(driver, value string) string {
	if driver == "mysql" {
		return "`" + strings.ReplaceAll(value, "`", "``") + "`"
	}
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

func qualifiedTable(driver string, info TableInfo) string {
	if driver == "mysql" {
		return quoteIdentifier(driver, info.Database) + "." + quoteIdentifier(driver, info.Table)
	}
	return quoteIdentifier(driver, info.Schema) + "." + quoteIdentifier(driver, info.Table)
}

func classifyDatabaseType(raw string) (string, bool) {
	value := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(value, "bool") || value == "bit(1)":
		return "boolean", false
	case strings.Contains(value, "binary") || strings.Contains(value, "blob") || value == "bytea" || strings.HasPrefix(value, "bit"):
		return "binary", true
	case strings.Contains(value, "json"):
		return "json", false
	case strings.Contains(value, "decimal") || strings.Contains(value, "numeric") || strings.Contains(value, "money"):
		return "decimal", false
	case strings.Contains(value, "double") || strings.Contains(value, "real") || strings.Contains(value, "float"):
		return "float", false
	case strings.Contains(value, "timestamp") || strings.Contains(value, "datetime"):
		return "datetime", false
	case value == "date" || strings.HasPrefix(value, "date("):
		return "date", false
	case strings.Contains(value, "time"):
		return "time", false
	case strings.Contains(value, "int") || strings.Contains(value, "serial"):
		return "integer", false
	case strings.HasSuffix(value, "[]") || strings.HasPrefix(value, "array"):
		return "array", false
	case strings.Contains(value, "uuid") || strings.Contains(value, "uniqueidentifier"):
		return "string", false
	case strings.Contains(value, "geometry") || strings.Contains(value, "geography") || strings.Contains(value, "point") || strings.Contains(value, "polygon"):
		return "geometry", false
	default:
		return "string", false
	}
}
