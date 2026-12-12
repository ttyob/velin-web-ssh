//go:build database

package database

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxCellPreviewBytes = 64 << 10
	maxRowsPageBytes    = 16 << 20
)

type rowQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (m *Manager) runQueryRows(ctx context.Context, userID string, input ConnectionInput, info TableInfo, request QueryRowsRequest) (rowQueryData, error) {
	if m.terminals == nil {
		return rowQueryData{}, featureDependencyError()
	}
	client, _, err := m.terminals.DialSaved(ctx, userID, input.HostID)
	if err != nil {
		return rowQueryData{}, &ConnectionError{Code: "database_ssh_failed", Message: "无法通过 SSH 跳板连接数据库主机", Err: err}
	}
	defer client.Close()
	db, _, err := openDatabaseWithMaintenance(ctx, input, sshDialContext(client))
	if err != nil {
		code, message := classifyConnectionError(err, input.Driver)
		return rowQueryData{}, &ConnectionError{Code: code, Message: message, Err: err}
	}
	defer db.Close()
	return readRows(ctx, db, input.Driver, info, request)
}

func readRows(ctx context.Context, db rowQuerier, driver string, info TableInfo, request QueryRowsRequest, forUpdate ...bool) (rowQueryData, error) {
	query, args := buildRowsQuery(driver, info, request, forUpdate...)
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		code, message := classifyRowQueryError(err)
		return rowQueryData{}, &ConnectionError{Code: code, Message: message, Err: err}
	}
	defer rows.Close()

	data := rowQueryData{Rows: make([][]any, 0, request.Page.Size), RowKeys: make([]map[string]any, 0, request.Page.Size), RowVersions: make([]string, 0, request.Page.Size)}
	keyColumns := rowKeyColumns(info)
	keyPositions := make([]int, 0, len(keyColumns))
	columnPositions := make(map[string]int, len(info.Columns))
	for index, column := range info.Columns {
		columnPositions[column.Name] = index
	}
	for _, name := range keyColumns {
		keyPositions = append(keyPositions, columnPositions[name])
	}
	byteBudget := 0
	scanned := 0
	for rows.Next() {
		raw := make([]any, len(info.Columns))
		destinations := make([]any, len(raw))
		for index := range raw {
			destinations[index] = &raw[index]
		}
		if err = rows.Scan(destinations...); err != nil {
			return rowQueryData{}, &ConnectionError{Code: "database_query_failed", Message: "读取表数据失败", Err: err}
		}
		scanned++
		converted := make([]any, len(raw))
		for index, value := range raw {
			converted[index], err = convertRowValue(info.Columns[index], value)
			if err != nil {
				return rowQueryData{}, &ConnectionError{Code: "database_query_failed", Message: "数据库值转换失败", Err: err}
			}
			if isTruncatedCell(converted[index]) {
				data.Truncated = true
			}
		}
		if scanned > request.Page.Size {
			data.HasMore = true
			break
		}
		rawRow, marshalErr := json.Marshal(converted)
		if marshalErr != nil {
			return rowQueryData{}, &ConnectionError{Code: "database_query_failed", Message: "表数据序列化失败", Err: marshalErr}
		}
		if len(data.Rows) > 0 && byteBudget+len(rawRow) > maxRowsPageBytes {
			data.HasMore = true
			data.Truncated = true
			break
		}
		byteBudget += len(rawRow)
		data.Rows = append(data.Rows, converted)
		if len(keyPositions) > 0 {
			key := make(map[string]any, len(keyPositions))
			for offset, position := range keyPositions {
				key[keyColumns[offset]] = converted[position]
			}
			data.RowKeys = append(data.RowKeys, key)
			version := sha256.Sum256(rawRow)
			data.RowVersions = append(data.RowVersions, fmt.Sprintf("sha256:%x", version))
		}
	}
	if err = rows.Err(); err != nil {
		return rowQueryData{}, &ConnectionError{Code: "database_query_failed", Message: "读取表数据失败", Err: err}
	}
	if request.IncludeTotal {
		countQuery, countArgs := buildCountQuery(driver, info, request.Filters, request.FilterTree, request.FilterLogic)
		var total int64
		if err = db.QueryRowContext(ctx, countQuery, countArgs...).Scan(&total); err != nil {
			code, message := classifyRowQueryError(err)
			return rowQueryData{}, &ConnectionError{Code: code, Message: message, Err: err}
		}
		data.Total = &total
	}
	return data, nil
}

func classifyRowQueryError(err error) (string, string) {
	if errors.Is(err, context.DeadlineExceeded) {
		return "database_timeout", "表数据查询超时"
	}
	if errors.Is(err, context.Canceled) {
		return "database_query_canceled", "表数据查询已取消"
	}
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "permission denied") || strings.Contains(message, "access denied") || strings.Contains(message, "insufficient privilege") {
		return "database_permission_denied", "数据库账号没有读取该表的权限"
	}
	return "database_query_failed", "读取表数据失败"
}

func buildRowsQuery(driver string, info TableInfo, request QueryRowsRequest, forUpdate ...bool) (string, []any) {
	args := make([]any, 0, len(request.Filters)+4)
	placeholder := func(value any) string {
		args = append(args, value)
		if driver == "mysql" {
			return "?"
		}
		return fmt.Sprintf("$%d", len(args))
	}
	columns := make([]string, 0, len(info.Columns))
	for _, column := range info.Columns {
		columns = append(columns, quoteIdentifier(driver, column.Name))
	}
	query := "SELECT " + strings.Join(columns, ",") + " FROM " + qualifiedTable(driver, info)
	if where := buildRowsWhere(driver, request.Filters, request.FilterTree, placeholder, request.FilterLogic); where != "" {
		query += " WHERE " + where
	}
	sorts := request.Sort
	if len(sorts) == 0 {
		sorts = defaultRowSort(info)
	}
	sorted := make(map[string]bool, len(sorts))
	order := make([]string, 0, len(sorts)+len(info.Columns))
	for _, item := range sorts {
		sorted[item.Column] = true
		order = append(order, quoteIdentifier(driver, item.Column)+" "+strings.ToUpper(item.Direction))
	}
	for _, name := range rowKeyColumns(info) {
		if !sorted[name] {
			order = append(order, quoteIdentifier(driver, name)+" ASC")
		}
	}
	if len(order) > 0 {
		query += " ORDER BY " + strings.Join(order, ",")
	}
	offset := int64(request.Page.Number-1) * int64(request.Page.Size)
	query += " LIMIT " + placeholder(request.Page.Size+1) + " OFFSET " + placeholder(offset)
	if len(forUpdate) > 0 && forUpdate[0] {
		query += " FOR UPDATE"
	}
	return query, args
}

func buildCountQuery(driver string, info TableInfo, filters []FilterSpec, tree *FilterGroup, logic string) (string, []any) {
	args := make([]any, 0, len(filters))
	placeholder := func(value any) string {
		args = append(args, value)
		if driver == "mysql" {
			return "?"
		}
		return fmt.Sprintf("$%d", len(args))
	}
	query := "SELECT COUNT(*) FROM " + qualifiedTable(driver, info)
	if where := buildRowsWhere(driver, filters, tree, placeholder, logic); where != "" {
		query += " WHERE " + where
	}
	return query, args
}

func buildRowsWhere(driver string, filters []FilterSpec, tree *FilterGroup, placeholder func(any) string, logic string) string {
	parts := buildFilterParts(driver, filters, placeholder)
	if tree != nil {
		if expression := buildFilterGroupExpression(driver, tree, placeholder); expression != "" {
			parts = append(parts, expression)
		}
	}
	return joinFilterParts(parts, logic)
}

func buildFilterGroupExpression(driver string, group *FilterGroup, placeholder func(any) string) string {
	if group == nil {
		return ""
	}
	parts := buildFilterParts(driver, group.Filters, placeholder)
	for index := range group.Groups {
		if expression := buildFilterGroupExpression(driver, &group.Groups[index], placeholder); expression != "" {
			parts = append(parts, expression)
		}
	}
	return joinFilterParts(parts, group.Logic)
}

func buildFilterParts(driver string, filters []FilterSpec, placeholder func(any) string) []string {
	parts := make([]string, 0, len(filters))
	for _, filter := range filters {
		column := quoteIdentifier(driver, filter.Column)
		switch filter.Operator {
		case "eq", "ne", "lt", "lte", "gt", "gte":
			operator := map[string]string{"eq": "=", "ne": "<>", "lt": "<", "lte": "<=", "gt": ">", "gte": ">="}[filter.Operator]
			parts = append(parts, column+" "+operator+" "+placeholder(filter.Value))
		case "contains":
			value := strings.ToLower(fmt.Sprint(filter.Value))
			if driver == "mysql" {
				parts = append(parts, "LOCATE("+placeholder(value)+",LOWER(CAST("+column+" AS CHAR)))>0")
			} else {
				parts = append(parts, "STRPOS(LOWER("+column+"::text),"+placeholder(value)+")>0")
			}
		case "starts_with":
			value := fmt.Sprint(filter.Value)
			if driver == "mysql" {
				parts = append(parts, "LEFT(CAST("+column+" AS CHAR),CHAR_LENGTH("+placeholder(value)+"))="+placeholder(value))
			} else {
				parts = append(parts, "LEFT("+column+"::text,LENGTH("+placeholder(value)+"))="+placeholder(value))
			}
		case "ends_with":
			value := fmt.Sprint(filter.Value)
			if driver == "mysql" {
				parts = append(parts, "RIGHT(CAST("+column+" AS CHAR),CHAR_LENGTH("+placeholder(value)+"))="+placeholder(value))
			} else {
				parts = append(parts, "RIGHT("+column+"::text,LENGTH("+placeholder(value)+"))="+placeholder(value))
			}
		case "in":
			values := make([]string, 0, len(filter.Values))
			for _, value := range filter.Values {
				values = append(values, placeholder(value))
			}
			parts = append(parts, column+" IN ("+strings.Join(values, ",")+")")
		case "between":
			parts = append(parts, column+" BETWEEN "+placeholder(filter.Values[0])+" AND "+placeholder(filter.Values[1]))
		case "is_null":
			parts = append(parts, column+" IS NULL")
		case "is_not_null":
			parts = append(parts, column+" IS NOT NULL")
		}
	}
	return parts
}

func joinFilterParts(parts []string, logic string) string {
	conjunction := " AND "
	if strings.EqualFold(logic, "or") {
		conjunction = " OR "
	}
	expression := strings.Join(parts, conjunction)
	if len(parts) > 1 {
		return "(" + expression + ")"
	}
	return expression
}

func convertRowValue(column ColumnInfo, value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	switch typed := value.(type) {
	case []byte:
		return convertBytes(column, typed)
	case string:
		return truncateText(column, typed), nil
	case time.Time:
		return formatDatabaseTime(column, typed), nil
	case int64:
		if column.TypeClass == "integer" && isWideInteger(column.DataType) {
			return strconv.FormatInt(typed, 10), nil
		}
		return typed, nil
	case uint64:
		if typed > 9_007_199_254_740_991 || column.TypeClass == "integer" && isWideInteger(column.DataType) {
			return strconv.FormatUint(typed, 10), nil
		}
		return typed, nil
	case float64:
		if math.IsNaN(typed) || math.IsInf(typed, 0) {
			return map[string]any{"kind": "number", "value": fmt.Sprint(typed), "truncated": false}, nil
		}
		return typed, nil
	case bool, json.Number:
		return typed, nil
	default:
		return truncateText(column, fmt.Sprint(typed)), nil
	}
}

func convertBytes(column ColumnInfo, value []byte) (any, error) {
	switch column.TypeClass {
	case "json":
		decoder := json.NewDecoder(strings.NewReader(string(value)))
		decoder.UseNumber()
		var decoded any
		if err := decoder.Decode(&decoded); err != nil {
			return truncateText(column, string(value)), nil
		}
		return decoded, nil
	case "binary", "geometry":
		return binaryPreview(value), nil
	case "decimal", "integer":
		return truncateText(column, string(value)), nil
	default:
		if !utf8.Valid(value) {
			return binaryPreview(value), nil
		}
		return truncateText(column, string(value)), nil
	}
}

func truncateText(column ColumnInfo, value string) any {
	if len(value) <= maxCellPreviewBytes {
		return value
	}
	offset := maxCellPreviewBytes
	for offset > 0 && !utf8.ValidString(value[:offset]) {
		offset--
	}
	return map[string]any{"kind": column.TypeClass, "value": value[:offset], "size": len(value), "truncated": true}
}

func binaryPreview(value []byte) map[string]any {
	limit := len(value)
	if limit > maxCellPreviewBytes {
		limit = maxCellPreviewBytes
	}
	return map[string]any{
		"kind":      "binary",
		"base64":    base64.StdEncoding.EncodeToString(value[:limit]),
		"size":      len(value),
		"truncated": limit < len(value),
	}
}

func formatDatabaseTime(column ColumnInfo, value time.Time) string {
	value = value.UTC()
	switch column.TypeClass {
	case "date":
		return value.Format("2006-01-02")
	case "time":
		return value.Format("15:04:05.999999999")
	case "datetime":
		raw := value.Format("2006-01-02T15:04:05.999999999")
		if strings.Contains(strings.ToLower(column.DataType), "timestamp") {
			return raw + "Z"
		}
		return raw
	default:
		return value.Format(time.RFC3339Nano)
	}
}

func isWideInteger(dataType string) bool {
	value := strings.ToLower(dataType)
	return strings.Contains(value, "bigint") || strings.Contains(value, "int8") || strings.Contains(value, "serial8")
}

func isTruncatedCell(value any) bool {
	cell, ok := value.(map[string]any)
	if !ok {
		return false
	}
	if _, ok = cell["kind"].(string); !ok {
		return false
	}
	truncated, _ := cell["truncated"].(bool)
	return truncated
}
