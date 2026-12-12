//go:build database

package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"
)

type sqlExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (m *Manager) runSQL(ctx context.Context, userID string, input ConnectionInput, request SQLRequest, readOnly bool) (SQLResult, error) {
	if m.terminals == nil {
		return SQLResult{}, featureDependencyError()
	}
	client, _, err := m.terminals.DialSaved(ctx, userID, input.HostID)
	if err != nil {
		return SQLResult{}, &ConnectionError{Code: "database_ssh_failed", Message: "无法通过 SSH 跳板连接数据库主机", Err: err}
	}
	defer client.Close()
	db, _, err := openDatabaseWithMaintenance(ctx, input, sshDialContext(client))
	if err != nil {
		code, message := classifyConnectionError(err, input.Driver)
		return SQLResult{}, &ConnectionError{Code: code, Message: message, Err: err}
	}
	defer db.Close()

	var executor sqlExecutor = db
	var tx *sql.Tx
	if readOnly {
		tx, err = db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return SQLResult{}, sqlExecutionError(err, true)
		}
		executor = tx
		defer tx.Rollback()
	}
	resultSet, err := executeSQLOn(ctx, executor, request, readOnly)
	if err != nil {
		return SQLResult{}, err
	}
	if tx != nil {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			return SQLResult{}, &ConnectionError{Code: "database_query_failed", Message: "释放只读 SQL 事务失败", Err: rollbackErr}
		}
		tx = nil
	}
	return SQLResult{ResultSets: []SQLResultSet{resultSet}}, nil
}

func executeSQLOn(ctx context.Context, executor sqlExecutor, request SQLRequest, readOnly bool) (SQLResultSet, error) {
	command := firstSQLKeyword(request.SQL)
	resultSet := SQLResultSet{
		Command:      command,
		Columns:      []SQLColumn{},
		Rows:         [][]any{},
		AffectedRows: nil,
	}
	started := time.Now()
	var err error
	if sqlReturnsRows(request.SQL, command) {
		resultSet, err = executeSQLQuery(ctx, executor, request)
	} else {
		var result sql.Result
		result, err = executor.ExecContext(ctx, request.SQL)
		if err == nil {
			affected, affectedErr := result.RowsAffected()
			if affectedErr != nil {
				err = affectedErr
			} else {
				resultSet.AffectedRows = &affected
			}
		}
	}
	if err != nil {
		return SQLResultSet{}, sqlExecutionError(err, readOnly)
	}
	resultSet.DurationMS = time.Since(started).Milliseconds()
	return resultSet, nil
}

func executeSQLQuery(ctx context.Context, executor sqlExecutor, request SQLRequest) (SQLResultSet, error) {
	rows, err := executor.QueryContext(ctx, request.SQL)
	if err != nil {
		return SQLResultSet{}, err
	}
	defer rows.Close()
	types, err := rows.ColumnTypes()
	if err != nil {
		return SQLResultSet{}, err
	}
	columns := make([]SQLColumn, 0, len(types))
	for _, columnType := range types {
		dbType := columnType.DatabaseTypeName()
		if dbType == "" && columnType.ScanType() != nil {
			dbType = reflect.TypeOf(columnType.ScanType()).String()
		}
		typeClass, binary := classifyDatabaseType(dbType)
		columns = append(columns, SQLColumn{Name: columnType.Name(), DBType: dbType, TypeClass: typeClass, Binary: binary})
	}
	result := SQLResultSet{Command: firstSQLKeyword(request.SQL), Columns: columns, Rows: make([][]any, 0, min(request.MaxRows, 128)), AffectedRows: nil}
	byteBudget := 0
	for rows.Next() {
		raw := make([]any, len(columns))
		destinations := make([]any, len(raw))
		for index := range raw {
			destinations[index] = &raw[index]
		}
		if err = rows.Scan(destinations...); err != nil {
			return SQLResultSet{}, err
		}
		if len(result.Rows) >= request.MaxRows {
			result.Truncated = true
			break
		}
		converted := make([]any, len(raw))
		for index, value := range raw {
			converted[index], err = convertRowValue(ColumnInfo{DataType: columns[index].DBType, TypeClass: columns[index].TypeClass, Binary: columns[index].Binary}, value)
			if err != nil {
				return SQLResultSet{}, err
			}
			if isTruncatedCell(converted[index]) {
				result.Truncated = true
			}
		}
		rawRow, marshalErr := json.Marshal(converted)
		if marshalErr != nil {
			return SQLResultSet{}, marshalErr
		}
		if len(result.Rows) > 0 && byteBudget+len(rawRow) > maxRowsPageBytes {
			result.Truncated = true
			break
		}
		byteBudget += len(rawRow)
		result.Rows = append(result.Rows, converted)
	}
	if err = rows.Err(); err != nil {
		return SQLResultSet{}, err
	}
	result.Returned = len(result.Rows)
	return result, nil
}

func sqlReturnsRows(sqlText, command string) bool {
	if command == "WITH" || command == "CALL" || isReadOnlySQLCommand(command) {
		return true
	}
	return strings.Contains(strings.ToUpper(sqlText), " RETURNING ")
}

func sqlExecutionError(err error, readOnly bool) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return &ConnectionError{Code: "database_timeout", Message: "SQL 执行超时", Err: err}
	}
	if errors.Is(err, context.Canceled) {
		return &ConnectionError{Code: "database_query_canceled", Message: "SQL 执行已取消", Err: err}
	}
	message := strings.ToLower(err.Error())
	if readOnly && (strings.Contains(message, "read only") || strings.Contains(message, "read-only") || strings.Contains(message, "cannot execute")) {
		return ErrReadOnly
	}
	if strings.Contains(message, "permission denied") || strings.Contains(message, "access denied") {
		return &ConnectionError{Code: "database_permission_denied", Message: "数据库账号没有执行该 SQL 的权限", Err: err}
	}
	return &ConnectionError{Code: "database_query_failed", Message: "SQL 执行失败", Err: fmt.Errorf("%w", err)}
}
