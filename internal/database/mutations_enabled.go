//go:build database

package database

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

func buildUpdateMutationPreview(driver string, info TableInfo, rows []RowMutation) (RowMutationPreview, error) {
	preview := RowMutationPreview{Statements: make([]MutationSQLStatement, 0, len(rows)), RowCount: len(rows)}
	seen := make(map[string]bool, len(rows))
	for index, row := range rows {
		rawKey, _ := json.Marshal(row.Key)
		if seen[string(rawKey)] {
			return RowMutationPreview{}, fmt.Errorf("%w: 同一批次不能重复操作同一行", ErrInvalidInput)
		}
		seen[string(rawKey)] = true
		statement, fields, err := renderUpdateMutation(driver, info, row)
		if err != nil {
			return RowMutationPreview{}, err
		}
		preview.Statements = append(preview.Statements, MutationSQLStatement{Index: index, SQL: statement})
		preview.FieldCount += fields
	}
	return preview, nil
}

func buildInsertMutationPreview(driver string, info TableInfo, rows []RowMutation) (RowMutationPreview, error) {
	preview := RowMutationPreview{Statements: make([]MutationSQLStatement, 0, len(rows)), RowCount: len(rows)}
	for _, row := range rows {
		preview.FieldCount += len(row.Values)
	}
	columns := mutationInsertColumns(info, rows)
	if len(columns) == 0 {
		for index := range rows {
			statement := "INSERT INTO " + qualifiedTable(driver, info)
			if driver == "mysql" {
				statement += " () VALUES ()"
			} else {
				statement += " DEFAULT VALUES"
			}
			preview.Statements = append(preview.Statements, MutationSQLStatement{Index: index, SQL: statement})
		}
		return preview, nil
	}
	quotedColumns := make([]string, 0, len(columns))
	for _, column := range columns {
		quotedColumns = append(quotedColumns, quoteIdentifier(driver, column.Name))
	}
	tuples := make([]string, 0, len(rows))
	for _, row := range rows {
		values := make([]string, 0, len(columns))
		for _, column := range columns {
			value, ok := row.Values[column.Name]
			if !ok {
				values = append(values, "DEFAULT")
				continue
			}
			normalized, err := mutationSQLValue(column, value)
			if err != nil {
				return RowMutationPreview{}, err
			}
			literal, err := mutationSQLLiteral(driver, normalized)
			if err != nil {
				return RowMutationPreview{}, err
			}
			values = append(values, literal)
		}
		tuples = append(tuples, "("+strings.Join(values, ",")+")")
	}
	statement := "INSERT INTO " + qualifiedTable(driver, info) + " (" + strings.Join(quotedColumns, ",") + ") VALUES " + strings.Join(tuples, ",")
	preview.Statements = append(preview.Statements, MutationSQLStatement{Index: 0, SQL: statement})
	return preview, nil
}

func renderUpdateMutation(driver string, info TableInfo, row RowMutation) (string, int, error) {
	assignments := make([]string, 0, len(row.Values))
	for _, column := range info.Columns {
		value, ok := row.Values[column.Name]
		if !ok {
			continue
		}
		normalized, err := mutationSQLValue(column, value)
		if err != nil {
			return "", 0, err
		}
		literal, err := mutationSQLLiteral(driver, normalized)
		if err != nil {
			return "", 0, err
		}
		assignments = append(assignments, quoteIdentifier(driver, column.Name)+"="+literal)
	}
	where, err := renderMutationWhere(driver, info, row.Key)
	if err != nil {
		return "", 0, err
	}
	return "UPDATE " + qualifiedTable(driver, info) + " SET " + strings.Join(assignments, ",") + " WHERE " + where, len(assignments), nil
}

func renderMutationWhere(driver string, info TableInfo, key map[string]any) (string, error) {
	parts := make([]string, 0, len(key))
	for _, name := range rowKeyColumns(info) {
		value, ok := key[name]
		if !ok {
			return "", fmt.Errorf("%w: 缺少行标识字段", ErrInvalidInput)
		}
		normalized, err := mutationSQLValue(columnByName(info, name), value)
		if err != nil {
			return "", err
		}
		literal, err := mutationSQLLiteral(driver, normalized)
		if err != nil {
			return "", err
		}
		parts = append(parts, quoteIdentifier(driver, name)+"="+literal)
	}
	return strings.Join(parts, " AND "), nil
}

func mutationSQLLiteral(driver string, value any) (string, error) {
	if value == nil {
		return "NULL", nil
	}
	switch typed := value.(type) {
	case string:
		return "'" + strings.ReplaceAll(typed, "'", "''") + "'", nil
	case []byte:
		encoded := hex.EncodeToString(typed)
		if driver == "mysql" {
			return "X'" + encoded + "'", nil
		}
		return "decode('" + encoded + "','hex')", nil
	case bool:
		if typed {
			return "TRUE", nil
		}
		return "FALSE", nil
	case json.Number:
		return typed.String(), nil
	case float32, float64, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprint(typed), nil
	default:
		return "", fmt.Errorf("%w: SQL 预览不支持该字段值类型", ErrInvalidInput)
	}
}

func (m *Manager) runMutateRows(ctx context.Context, userID string, input ConnectionInput, kind mutationKind, info TableInfo, request RowMutationRequest) (int64, error) {
	if m.terminals == nil {
		return 0, featureDependencyError()
	}
	client, _, err := m.terminals.DialSaved(ctx, userID, input.HostID)
	if err != nil {
		return 0, &ConnectionError{Code: "database_ssh_failed", Message: "无法通过 SSH 跳板连接数据库主机", Err: err}
	}
	defer client.Close()
	db, _, err := openDatabaseWithMaintenance(ctx, input, sshDialContext(client))
	if err != nil {
		code, message := classifyConnectionError(err, input.Driver)
		return 0, &ConnectionError{Code: code, Message: message, Err: err}
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, &ConnectionError{Code: "database_query_failed", Message: "无法开启数据库事务", Err: err}
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	affected, err := executeMutations(ctx, tx, input.Driver, kind, info, request)
	if err != nil {
		return 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, &ConnectionError{Code: "database_query_failed", Message: "提交数据库事务失败", Err: err}
	}
	committed = true
	return affected, nil
}

func (m *Manager) runBatchMutateRows(ctx context.Context, userID string, input ConnectionInput, info TableInfo, request RowBatchMutationRequest) (int64, error) {
	if m.terminals == nil {
		return 0, featureDependencyError()
	}
	client, _, err := m.terminals.DialSaved(ctx, userID, input.HostID)
	if err != nil {
		return 0, &ConnectionError{Code: "database_ssh_failed", Message: "无法通过 SSH 跳板连接数据库主机", Err: err}
	}
	defer client.Close()
	db, _, err := openDatabaseWithMaintenance(ctx, input, sshDialContext(client))
	if err != nil {
		code, message := classifyConnectionError(err, input.Driver)
		return 0, &ConnectionError{Code: code, Message: message, Err: err}
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, &ConnectionError{Code: "database_query_failed", Message: "无法开启数据库事务", Err: err}
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	var affected int64
	if len(request.Updates) > 0 {
		count, executeErr := executeMutations(ctx, tx, input.Driver, mutationUpdate, info, RowMutationRequest{Rows: request.Updates})
		if executeErr != nil {
			return 0, executeErr
		}
		affected += count
	}
	if len(request.Inserts) > 0 {
		count, executeErr := executeMutations(ctx, tx, input.Driver, mutationInsert, info, RowMutationRequest{Rows: request.Inserts})
		if executeErr != nil {
			return 0, executeErr
		}
		affected += count
	}
	if err = tx.Commit(); err != nil {
		return 0, &ConnectionError{Code: "database_query_failed", Message: "提交数据库事务失败", Err: err}
	}
	committed = true
	return affected, nil
}

func executeMutations(ctx context.Context, tx *sql.Tx, driver string, kind mutationKind, info TableInfo, request RowMutationRequest) (int64, error) {
	switch kind {
	case mutationInsert:
		return executeInserts(ctx, tx, driver, info, request.Rows)
	case mutationUpdate, mutationDelete:
		return executeKeyedMutations(ctx, tx, driver, kind, info, request.Rows)
	default:
		return 0, fmt.Errorf("%w: 写入类型无效", ErrInvalidInput)
	}
}

func executeInserts(ctx context.Context, tx *sql.Tx, driver string, info TableInfo, rows []RowMutation) (int64, error) {
	columns := mutationInsertColumns(info, rows)
	if len(columns) == 0 {
		var affected int64
		for range rows {
			query := "INSERT INTO " + qualifiedTable(driver, info)
			if driver == "mysql" {
				query += " () VALUES ()"
			} else {
				query += " DEFAULT VALUES"
			}
			result, err := tx.ExecContext(ctx, query)
			if err != nil {
				return 0, mutationExecutionError("新增数据失败", err)
			}
			count, _ := result.RowsAffected()
			affected += count
		}
		return affected, nil
	}
	query, args, err := buildInsertMutation(driver, info, rows, columns)
	if err != nil {
		return 0, err
	}
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, mutationExecutionError("新增数据失败", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, mutationExecutionError("无法确认新增结果", err)
	}
	return affected, nil
}

func buildInsertMutation(driver string, info TableInfo, rows []RowMutation, columns []ColumnInfo) (string, []any, error) {
	args := make([]any, 0, len(rows)*len(columns))
	placeholder := func(value any) string {
		args = append(args, value)
		if driver == "mysql" {
			return "?"
		}
		return fmt.Sprintf("$%d", len(args))
	}
	quotedColumns := make([]string, 0, len(columns))
	for _, column := range columns {
		quotedColumns = append(quotedColumns, quoteIdentifier(driver, column.Name))
	}
	tuples := make([]string, 0, len(rows))
	for _, row := range rows {
		values := make([]string, 0, len(columns))
		for _, column := range columns {
			value, ok := row.Values[column.Name]
			if !ok {
				values = append(values, "DEFAULT")
				continue
			}
			normalized, err := mutationSQLValue(column, value)
			if err != nil {
				return "", nil, err
			}
			values = append(values, placeholder(normalized))
		}
		tuples = append(tuples, "("+strings.Join(values, ",")+")")
	}
	query := "INSERT INTO " + qualifiedTable(driver, info) + " (" + strings.Join(quotedColumns, ",") + ") VALUES " + strings.Join(tuples, ",")
	return query, args, nil
}

func executeKeyedMutations(ctx context.Context, tx *sql.Tx, driver string, kind mutationKind, info TableInfo, rows []RowMutation) (int64, error) {
	var affected int64
	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		rawKey, _ := json.Marshal(row.Key)
		if seen[string(rawKey)] {
			return 0, fmt.Errorf("%w: 同一批次不能重复操作同一行", ErrInvalidInput)
		}
		seen[string(rawKey)] = true
		current, err := lockedRowVersion(ctx, tx, driver, info, row.Key)
		if err != nil {
			return 0, err
		}
		if current != row.ExpectedRowVersion {
			return 0, fmt.Errorf("%w: 数据行已被其他操作修改，请刷新后重试", ErrRowConflict)
		}
		var result sql.Result
		if kind == mutationUpdate {
			query, args, err := buildUpdateMutation(driver, info, row)
			if err != nil {
				return 0, err
			}
			result, err = tx.ExecContext(ctx, query, args...)
			if err != nil {
				return 0, mutationExecutionError("修改数据失败", err)
			}
		} else {
			query, args, err := buildDeleteMutation(driver, info, row.Key)
			if err != nil {
				return 0, err
			}
			result, err = tx.ExecContext(ctx, query, args...)
			if err != nil {
				return 0, mutationExecutionError("删除数据失败", err)
			}
		}
		count, err := result.RowsAffected()
		if err != nil || count != 1 {
			return 0, fmt.Errorf("%w: 目标行已变化或不存在，请刷新后重试", ErrRowConflict)
		}
		affected += count
	}
	return affected, nil
}

func lockedRowVersion(ctx context.Context, tx *sql.Tx, driver string, info TableInfo, key map[string]any) (string, error) {
	filters := make([]FilterSpec, 0, len(key))
	for _, columnName := range rowKeyColumns(info) {
		value, err := mutationSQLValue(columnByName(info, columnName), key[columnName])
		if err != nil {
			return "", err
		}
		filters = append(filters, FilterSpec{Column: columnName, Operator: "eq", Value: value})
	}
	data, err := readRows(ctx, tx, driver, info, QueryRowsRequest{
		Page:    PageRequest{Number: 1, Size: 100},
		Filters: filters,
	}, true)
	if err != nil {
		return "", err
	}
	if len(data.Rows) != 1 || len(data.RowVersions) != 1 {
		return "", fmt.Errorf("%w: 目标行不存在或行标识不唯一", ErrRowConflict)
	}
	return data.RowVersions[0], nil
}

func buildUpdateMutation(driver string, info TableInfo, row RowMutation) (string, []any, error) {
	columns := info.Columns
	args := make([]any, 0, len(row.Values)+len(row.Key))
	placeholder := func(value any) string {
		args = append(args, value)
		if driver == "mysql" {
			return "?"
		}
		return fmt.Sprintf("$%d", len(args))
	}
	assignments := make([]string, 0, len(row.Values))
	for _, column := range columns {
		value, ok := row.Values[column.Name]
		if !ok {
			continue
		}
		normalized, err := mutationSQLValue(column, value)
		if err != nil {
			return "", nil, err
		}
		assignments = append(assignments, quoteIdentifier(driver, column.Name)+"="+placeholder(normalized))
	}
	where, err := mutationWhere(driver, info, row.Key, placeholder)
	if err != nil {
		return "", nil, err
	}
	return "UPDATE " + qualifiedTable(driver, info) + " SET " + strings.Join(assignments, ",") + " WHERE " + where, args, nil
}

func buildDeleteMutation(driver string, info TableInfo, key map[string]any) (string, []any, error) {
	args := make([]any, 0, len(key))
	placeholder := func(value any) string {
		args = append(args, value)
		if driver == "mysql" {
			return "?"
		}
		return fmt.Sprintf("$%d", len(args))
	}
	where, err := mutationWhere(driver, info, key, placeholder)
	if err != nil {
		return "", nil, err
	}
	return "DELETE FROM " + qualifiedTable(driver, info) + " WHERE " + where, args, nil
}

func mutationWhere(driver string, info TableInfo, key map[string]any, placeholder func(any) string) (string, error) {
	parts := make([]string, 0, len(key))
	for _, name := range rowKeyColumns(info) {
		value, ok := key[name]
		if !ok {
			return "", fmt.Errorf("%w: 缺少行标识字段", ErrInvalidInput)
		}
		normalized, err := mutationSQLValue(columnByName(info, name), value)
		if err != nil {
			return "", err
		}
		parts = append(parts, quoteIdentifier(driver, name)+"="+placeholder(normalized))
	}
	return strings.Join(parts, " AND "), nil
}

func mutationInsertColumns(info TableInfo, rows []RowMutation) []ColumnInfo {
	present := make(map[string]bool)
	for _, row := range rows {
		for name := range row.Values {
			present[name] = true
		}
	}
	columns := make([]ColumnInfo, 0, len(present))
	for _, column := range info.Columns {
		if present[column.Name] {
			columns = append(columns, column)
		}
	}
	return columns
}

func mutationSQLValue(column ColumnInfo, value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	if column.TypeClass == "json" {
		if text, ok := value.(string); ok {
			return text, nil
		}
		raw, err := json.Marshal(value)
		if err != nil {
			return nil, fmt.Errorf("%w: JSON 字段序列化失败", ErrInvalidInput)
		}
		return string(raw), nil
	}
	if column.TypeClass == "binary" {
		cell, ok := value.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%w: 二进制字段值格式无效", ErrInvalidInput)
		}
		encoded, _ := cell["base64"].(string)
		raw, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil {
			return nil, fmt.Errorf("%w: 二进制字段 Base64 无效", ErrInvalidInput)
		}
		return raw, nil
	}
	return value, nil
}

func columnByName(info TableInfo, name string) ColumnInfo {
	for _, column := range info.Columns {
		if column.Name == name {
			return column
		}
	}
	return ColumnInfo{Name: name}
}

func mutationExecutionError(message string, err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return &ConnectionError{Code: "database_timeout", Message: message + "：执行超时", Err: err}
	}
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "does not exist") || strings.Contains(lower, "unknown column") || strings.Contains(lower, "violates") {
		return fmt.Errorf("%w: %s：数据约束、字段类型或目标对象不允许该操作", ErrInvalidInput, message)
	}
	return &ConnectionError{Code: "database_query_failed", Message: message, Err: err}
}
