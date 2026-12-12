//go:build database

package database

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/crypto/ssh"
)

func featureStatus() Status {
	return Status{Available: true, Version: "1.0.0"}
}

func driverCatalog() []DriverInfo {
	return []DriverInfo{
		{Name: "mysql", Family: "MySQL/MariaDB", AdapterVersion: "1"},
		{Name: "postgres", Family: "PostgreSQL", AdapterVersion: "1"},
	}
}

func (m *Manager) runProbe(ctx context.Context, userID string, input ConnectionInput) (TestResult, error) {
	result := TestResult{Stages: []TestStage{{Name: "validate_config", Status: "ok"}}}
	if m.terminals == nil {
		return result, featureDependencyError()
	}

	sshStarted := time.Now()
	client, _, err := m.terminals.DialSaved(ctx, userID, input.HostID)
	if err != nil {
		code := "database_ssh_failed"
		message := "无法通过 SSH 跳板连接数据库主机"
		if errors.Is(err, context.DeadlineExceeded) {
			code, message = "database_timeout", "连接 SSH 跳板超时"
		}
		result.FailedStage = "connect_ssh"
		result.ErrorCode = code
		result.Message = message
		result.Stages = append(result.Stages, TestStage{Name: "connect_ssh", Status: "failed", ElapsedMS: time.Since(sshStarted).Milliseconds(), Message: message})
		return result, nil
	}
	result.Stages = append(result.Stages, TestStage{Name: "connect_ssh", Status: "ok", ElapsedMS: time.Since(sshStarted).Milliseconds()})
	defer client.Close()

	dbStarted := time.Now()
	db, _, err := openDatabaseWithMaintenance(ctx, input, sshDialContext(client))
	if err != nil {
		code, message := classifyConnectionError(err, input.Driver)
		if input.Driver == "postgres" && input.Database == "" && databaseMissing(err) {
			code = "database_maintenance_database_missing"
			message = "无法连接 PostgreSQL 维护数据库，请在更多设置中填写存在的维护库"
		}
		result.FailedStage = "authenticate"
		result.ErrorCode = code
		result.Message = message
		result.Stages = append(result.Stages,
			TestStage{Name: "connect_database", Status: "ok", ElapsedMS: 0},
			TestStage{Name: "authenticate", Status: "failed", ElapsedMS: time.Since(dbStarted).Milliseconds(), Message: message},
		)
		return result, nil
	}
	defer db.Close()
	result.Stages = append(result.Stages,
		TestStage{Name: "connect_database", Status: "ok", ElapsedMS: 0},
		TestStage{Name: "authenticate", Status: "ok", ElapsedMS: time.Since(dbStarted).Milliseconds()},
	)

	metadataStarted := time.Now()
	version, err := serverVersion(ctx, db, input.Driver)
	if err != nil {
		code, message := classifyConnectionError(err, input.Driver)
		result.FailedStage = "inspect_metadata"
		result.ErrorCode = code
		result.Message = message
		result.Stages = append(result.Stages, TestStage{Name: "inspect_metadata", Status: "failed", ElapsedMS: time.Since(metadataStarted).Milliseconds(), Message: message})
		return result, nil
	}
	result.Stages = append(result.Stages, TestStage{Name: "inspect_metadata", Status: "ok", ElapsedMS: time.Since(metadataStarted).Milliseconds()})
	result.OK = true
	result.ServerVersion = version
	return result, nil
}

func (m *Manager) runListDatabases(ctx context.Context, userID string, input ConnectionInput) ([]string, error) {
	if m.terminals == nil {
		return nil, featureDependencyError()
	}
	client, _, err := m.terminals.DialSaved(ctx, userID, input.HostID)
	if err != nil {
		return nil, &ConnectionError{Code: "database_ssh_failed", Message: "无法通过 SSH 跳板连接数据库主机", Err: err}
	}
	defer client.Close()
	db, _, err := openDatabaseWithMaintenance(ctx, input, sshDialContext(client))
	if err != nil {
		code, message := classifyConnectionError(err, input.Driver)
		if input.Driver == "postgres" && input.Database == "" && databaseMissing(err) {
			code = "database_maintenance_database_missing"
			message = "无法连接 PostgreSQL 维护数据库，请在更多设置中填写存在的维护库"
		}
		return nil, &ConnectionError{Code: code, Message: message, Err: err}
	}
	defer db.Close()

	var rows *sql.Rows
	switch input.Driver {
	case "mysql":
		rows, err = db.QueryContext(ctx, `SHOW DATABASES`)
	case "postgres":
		rows, err = db.QueryContext(ctx, `SELECT datname FROM pg_database WHERE datallowconn ORDER BY datname`)
	default:
		return nil, &ConnectionError{Code: "database_invalid_request", Message: "暂不支持该数据库驱动"}
	}
	if err != nil {
		code, message := classifyConnectionError(err, input.Driver)
		return nil, &ConnectionError{Code: code, Message: message, Err: err}
	}
	defer rows.Close()
	values := make([]string, 0, 32)
	for rows.Next() {
		var name string
		if err = rows.Scan(&name); err != nil {
			return nil, &ConnectionError{Code: "database_query_failed", Message: "读取数据库列表失败", Err: err}
		}
		if strings.TrimSpace(name) != "" {
			values = append(values, name)
		}
		if len(values) >= 5000 {
			break
		}
	}
	if err = rows.Err(); err != nil {
		return nil, &ConnectionError{Code: "database_query_failed", Message: "读取数据库列表失败", Err: err}
	}
	sort.Strings(values)
	return values, nil
}

func (m *Manager) runListObjects(ctx context.Context, userID string, input ConnectionInput, schema string, types []string, query string) ([]ObjectInfo, error) {
	if m.terminals == nil {
		return nil, featureDependencyError()
	}
	client, _, err := m.terminals.DialSaved(ctx, userID, input.HostID)
	if err != nil {
		return nil, &ConnectionError{Code: "database_ssh_failed", Message: "无法通过 SSH 跳板连接数据库主机", Err: err}
	}
	defer client.Close()
	db, _, err := openDatabaseWithMaintenance(ctx, input, sshDialContext(client))
	if err != nil {
		code, message := classifyConnectionError(err, input.Driver)
		return nil, &ConnectionError{Code: code, Message: message, Err: err}
	}
	defer db.Close()

	items := make([]ObjectInfo, 0, 128)
	seen := make(map[string]bool)
	switch input.Driver {
	case "mysql":
		items, err = mysqlObjects(ctx, db, input.Database, query, items, seen)
		if err == nil {
			items, err = mysqlRoutines(ctx, db, input.Database, query, items, seen)
		}
	case "postgres":
		items, err = postgresObjects(ctx, db, schema, query, items, seen)
		if err == nil {
			items, err = postgresRoutines(ctx, db, schema, query, items, seen)
		}
	default:
		err = errors.New("unsupported database driver")
	}
	if err != nil {
		code, message := classifyConnectionError(err, input.Driver)
		return nil, &ConnectionError{Code: code, Message: message, Err: err}
	}
	allowed := make(map[string]bool, len(types))
	for _, value := range types {
		allowed[value] = true
	}
	filtered := items[:0]
	for _, item := range items {
		if allowed[item.Type] {
			filtered = append(filtered, item)
		}
		if len(filtered) >= 1000 {
			break
		}
	}
	return filtered, nil
}

func (m *Manager) runDescribeTable(ctx context.Context, userID string, input ConnectionInput, schema, table string) (TableInfo, error) {
	if m.terminals == nil {
		return TableInfo{}, featureDependencyError()
	}
	client, _, err := m.terminals.DialSaved(ctx, userID, input.HostID)
	if err != nil {
		return TableInfo{}, &ConnectionError{Code: "database_ssh_failed", Message: "无法通过 SSH 跳板连接数据库主机", Err: err}
	}
	defer client.Close()
	db, _, err := openDatabaseWithMaintenance(ctx, input, sshDialContext(client))
	if err != nil {
		code, message := classifyConnectionError(err, input.Driver)
		return TableInfo{}, &ConnectionError{Code: code, Message: message, Err: err}
	}
	defer db.Close()

	switch input.Driver {
	case "mysql":
		info, err := describeMySQLTable(ctx, db, input.Database, table)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return TableInfo{}, &ConnectionError{Code: "database_object_not_found", Message: "数据表或视图不存在", Err: err}
			}
			return TableInfo{}, &ConnectionError{Code: "database_query_failed", Message: "读取表结构失败", Err: err}
		}
		return info, nil
	case "postgres":
		if schema == "" {
			if err = db.QueryRowContext(ctx, `SELECT current_schema()`).Scan(&schema); err != nil {
				return TableInfo{}, &ConnectionError{Code: "database_query_failed", Message: "无法确定 PostgreSQL schema", Err: err}
			}
		}
		info, err := describePostgresTable(ctx, db, schema, table)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return TableInfo{}, &ConnectionError{Code: "database_object_not_found", Message: "数据表或视图不存在", Err: err}
			}
			return TableInfo{}, &ConnectionError{Code: "database_query_failed", Message: "读取表结构失败", Err: err}
		}
		return info, nil
	default:
		return TableInfo{}, &ConnectionError{Code: "database_invalid_request", Message: "暂不支持该数据库驱动"}
	}
}

func describeMySQLTable(ctx context.Context, db *sql.DB, database, table string) (TableInfo, error) {
	info := TableInfo{Database: database, Schema: database, Table: table, Indexes: []IndexInfo{}, ForeignKeys: []ForeignKeyInfo{}}
	var rawType string
	if err := db.QueryRowContext(ctx, `SELECT t.TABLE_TYPE,COALESCE(t.ENGINE,''),COALESCE(c.CHARACTER_SET_NAME,''),COALESCE(t.TABLE_COLLATION,''),COALESCE(t.TABLE_COMMENT,'')
		FROM information_schema.TABLES t LEFT JOIN information_schema.COLLATIONS c ON c.COLLATION_NAME=t.TABLE_COLLATION
		WHERE t.TABLE_SCHEMA=? AND t.TABLE_NAME=?`, database, table).Scan(&rawType, &info.Options.Engine, &info.Options.Charset, &info.Options.Collation, &info.Options.Comment); err != nil {
		return info, err
	}
	if rawType == "VIEW" || rawType == "SYSTEM VIEW" {
		info.ObjectType = "view"
	} else {
		info.ObjectType = "table"
	}

	rows, err := db.QueryContext(ctx, `SELECT ORDINAL_POSITION,COLUMN_NAME,COLUMN_TYPE,IS_NULLABLE,COLUMN_DEFAULT,COLUMN_KEY,EXTRA,COLUMN_COMMENT,COALESCE(CHARACTER_SET_NAME,''),COALESCE(COLLATION_NAME,'')
		FROM information_schema.COLUMNS WHERE TABLE_SCHEMA=? AND TABLE_NAME=? ORDER BY ORDINAL_POSITION`, database, table)
	if err != nil {
		return info, err
	}
	for rows.Next() {
		var column ColumnInfo
		var nullable, key, extra string
		var defaultValue sql.NullString
		if err = rows.Scan(&column.Position, &column.Name, &column.DataType, &nullable, &defaultValue, &key, &extra, &column.Comment, &column.Charset, &column.Collation); err != nil {
			rows.Close()
			return info, err
		}
		column.Nullable = nullable == "YES"
		column.PrimaryKey = key == "PRI"
		column.AutoIncrement = strings.Contains(strings.ToLower(extra), "auto_increment")
		column.Generated = strings.Contains(strings.ToLower(extra), "generated")
		if defaultValue.Valid {
			value := defaultValue.String
			column.Default = &value
		}
		column.TypeClass, column.Binary = classifyDatabaseType(column.DataType)
		info.Columns = append(info.Columns, column)
	}
	if err = rows.Close(); err != nil {
		return info, err
	}
	if len(info.Columns) == 0 {
		return info, sql.ErrNoRows
	}

	indexRows, err := db.QueryContext(ctx, `SELECT INDEX_NAME,NON_UNIQUE,INDEX_TYPE,COLUMN_NAME FROM information_schema.STATISTICS WHERE TABLE_SCHEMA=? AND TABLE_NAME=? ORDER BY INDEX_NAME,SEQ_IN_INDEX`, database, table)
	if err != nil {
		return info, err
	}
	indexPositions := make(map[string]int)
	for indexRows.Next() {
		var name, method, column string
		var nonUnique int
		if err = indexRows.Scan(&name, &nonUnique, &method, &column); err != nil {
			indexRows.Close()
			return info, err
		}
		position, ok := indexPositions[name]
		if !ok {
			position = len(info.Indexes)
			indexPositions[name] = position
			info.Indexes = append(info.Indexes, IndexInfo{Name: name, Unique: nonUnique == 0, Primary: name == "PRIMARY", Method: strings.ToLower(method), Columns: []string{}})
		}
		info.Indexes[position].Columns = append(info.Indexes[position].Columns, column)
	}
	if err = indexRows.Close(); err != nil {
		return info, err
	}

	fkRows, err := db.QueryContext(ctx, `SELECT k.CONSTRAINT_NAME,k.COLUMN_NAME,k.REFERENCED_TABLE_SCHEMA,k.REFERENCED_TABLE_NAME,k.REFERENCED_COLUMN_NAME,r.UPDATE_RULE,r.DELETE_RULE
		FROM information_schema.KEY_COLUMN_USAGE k JOIN information_schema.REFERENTIAL_CONSTRAINTS r
		ON r.CONSTRAINT_SCHEMA=k.CONSTRAINT_SCHEMA AND r.CONSTRAINT_NAME=k.CONSTRAINT_NAME AND r.TABLE_NAME=k.TABLE_NAME
		WHERE k.TABLE_SCHEMA=? AND k.TABLE_NAME=? AND k.REFERENCED_TABLE_NAME IS NOT NULL
		ORDER BY k.CONSTRAINT_NAME,k.ORDINAL_POSITION`, database, table)
	if err != nil {
		return info, err
	}
	fkPositions := make(map[string]int)
	for fkRows.Next() {
		var name, column, refSchema, refTable, refColumn, updateRule, deleteRule string
		if err = fkRows.Scan(&name, &column, &refSchema, &refTable, &refColumn, &updateRule, &deleteRule); err != nil {
			fkRows.Close()
			return info, err
		}
		position, ok := fkPositions[name]
		if !ok {
			position = len(info.ForeignKeys)
			fkPositions[name] = position
			info.ForeignKeys = append(info.ForeignKeys, ForeignKeyInfo{Name: name, ReferencedSchema: refSchema, ReferencedTable: refTable, OnUpdate: updateRule, OnDelete: deleteRule, Columns: []string{}, ReferencedColumns: []string{}})
		}
		info.ForeignKeys[position].Columns = append(info.ForeignKeys[position].Columns, column)
		info.ForeignKeys[position].ReferencedColumns = append(info.ForeignKeys[position].ReferencedColumns, refColumn)
	}
	return info, fkRows.Close()
}

func describePostgresTable(ctx context.Context, db *sql.DB, schema, table string) (TableInfo, error) {
	info := TableInfo{Schema: schema, Table: table, Indexes: []IndexInfo{}, ForeignKeys: []ForeignKeyInfo{}}
	var oid int64
	var relkind string
	if err := db.QueryRowContext(ctx, `SELECT c.oid,c.relkind,COALESCE(pg_catalog.obj_description(c.oid,'pg_class'),'') FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname=$1 AND c.relname=$2 AND c.relkind IN ('r','p','f','v','m')`, schema, table).Scan(&oid, &relkind, &info.Options.Comment); err != nil {
		return info, err
	}
	switch relkind {
	case "v":
		info.ObjectType = "view"
	case "m":
		info.ObjectType = "materialized_view"
	default:
		info.ObjectType = "table"
	}

	rows, err := db.QueryContext(ctx, `SELECT a.attnum,a.attname,pg_catalog.format_type(a.atttypid,a.atttypmod),NOT a.attnotnull,
		pg_catalog.pg_get_expr(ad.adbin,ad.adrelid),
		EXISTS(SELECT 1 FROM pg_catalog.pg_index i WHERE i.indrelid=c.oid AND i.indisprimary AND a.attnum=ANY(i.indkey)),
		(a.attidentity<>''),(a.attgenerated<>''),
		COALESCE(pg_catalog.col_description(c.oid,a.attnum),''),COALESCE(co.collname,'')
		FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
		JOIN pg_catalog.pg_attribute a ON a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped
		LEFT JOIN pg_catalog.pg_attrdef ad ON ad.adrelid=c.oid AND ad.adnum=a.attnum
		LEFT JOIN pg_catalog.pg_collation co ON co.oid=a.attcollation
		WHERE c.oid=$1 ORDER BY a.attnum`, oid)
	if err != nil {
		return info, err
	}
	for rows.Next() {
		var column ColumnInfo
		var defaultValue sql.NullString
		if err = rows.Scan(&column.Position, &column.Name, &column.DataType, &column.Nullable, &defaultValue, &column.PrimaryKey, &column.AutoIncrement, &column.Generated, &column.Comment, &column.Collation); err != nil {
			rows.Close()
			return info, err
		}
		if defaultValue.Valid {
			value := defaultValue.String
			column.Default = &value
		}
		column.TypeClass, column.Binary = classifyDatabaseType(column.DataType)
		info.Columns = append(info.Columns, column)
	}
	if err = rows.Close(); err != nil {
		return info, err
	}

	indexRows, err := db.QueryContext(ctx, `SELECT idx.relname,i.indisunique,i.indisprimary,COALESCE(am.amname,'btree'),COALESCE(a.attname,'[expression]')
		FROM pg_catalog.pg_index i JOIN pg_catalog.pg_class idx ON idx.oid=i.indexrelid JOIN pg_catalog.pg_am am ON am.oid=idx.relam
		CROSS JOIN LATERAL unnest(i.indkey) WITH ORDINALITY key(attnum,ordinality)
		LEFT JOIN pg_catalog.pg_attribute a ON a.attrelid=i.indrelid AND a.attnum=key.attnum
		WHERE i.indrelid=$1 ORDER BY idx.relname,key.ordinality`, oid)
	if err != nil {
		return info, err
	}
	indexPositions := make(map[string]int)
	for indexRows.Next() {
		var name, method, column string
		var unique, primary bool
		if err = indexRows.Scan(&name, &unique, &primary, &method, &column); err != nil {
			indexRows.Close()
			return info, err
		}
		position, ok := indexPositions[name]
		if !ok {
			position = len(info.Indexes)
			indexPositions[name] = position
			info.Indexes = append(info.Indexes, IndexInfo{Name: name, Unique: unique, Primary: primary, Method: method, Columns: []string{}})
		}
		info.Indexes[position].Columns = append(info.Indexes[position].Columns, column)
	}
	if err = indexRows.Close(); err != nil {
		return info, err
	}

	fkRows, err := db.QueryContext(ctx, `SELECT con.conname,a.attname,fn.nspname,fc.relname,fa.attname,con.confupdtype::text,con.confdeltype::text
		FROM pg_catalog.pg_constraint con
		JOIN pg_catalog.pg_class fc ON fc.oid=con.confrelid
		JOIN pg_catalog.pg_namespace fn ON fn.oid=fc.relnamespace
		CROSS JOIN LATERAL unnest(con.conkey) WITH ORDINALITY key(attnum,ordinality)
		CROSS JOIN LATERAL unnest(con.confkey) WITH ORDINALITY fkey(attnum,ordinality)
		JOIN pg_catalog.pg_attribute a ON a.attrelid=con.conrelid AND a.attnum=key.attnum
		JOIN pg_catalog.pg_attribute fa ON fa.attrelid=con.confrelid AND fa.attnum=fkey.attnum
		WHERE con.contype='f' AND con.conrelid=$1 AND key.ordinality=fkey.ordinality
		ORDER BY con.conname,key.ordinality`, oid)
	if err != nil {
		return info, err
	}
	fkPositions := make(map[string]int)
	for fkRows.Next() {
		var name, column, refSchema, refTable, refColumn, updateCode, deleteCode string
		if err = fkRows.Scan(&name, &column, &refSchema, &refTable, &refColumn, &updateCode, &deleteCode); err != nil {
			fkRows.Close()
			return info, err
		}
		position, ok := fkPositions[name]
		if !ok {
			position = len(info.ForeignKeys)
			fkPositions[name] = position
			info.ForeignKeys = append(info.ForeignKeys, ForeignKeyInfo{Name: name, ReferencedSchema: refSchema, ReferencedTable: refTable, OnUpdate: postgresFKAction(updateCode), OnDelete: postgresFKAction(deleteCode), Columns: []string{}, ReferencedColumns: []string{}})
		}
		info.ForeignKeys[position].Columns = append(info.ForeignKeys[position].Columns, column)
		info.ForeignKeys[position].ReferencedColumns = append(info.ForeignKeys[position].ReferencedColumns, refColumn)
	}
	return info, fkRows.Close()
}

func postgresFKAction(value string) string {
	switch value {
	case "r":
		return "RESTRICT"
	case "c":
		return "CASCADE"
	case "n":
		return "SET NULL"
	case "d":
		return "SET DEFAULT"
	default:
		return "NO ACTION"
	}
}

func mysqlObjects(ctx context.Context, db *sql.DB, database, query string, items []ObjectInfo, seen map[string]bool) ([]ObjectInfo, error) {
	rows, err := db.QueryContext(ctx, `SELECT TABLE_SCHEMA,TABLE_NAME,TABLE_TYPE,COALESCE(TABLE_ROWS,0) FROM information_schema.TABLES WHERE TABLE_SCHEMA=? AND (?='' OR LOCATE(LOWER(?),LOWER(TABLE_NAME))>0) ORDER BY TABLE_TYPE,TABLE_NAME LIMIT 1000`, database, query, query)
	if err != nil {
		return items, err
	}
	defer rows.Close()
	for rows.Next() {
		var item ObjectInfo
		var rawType string
		if err = rows.Scan(&item.Schema, &item.Name, &rawType, &item.RowEstimate); err != nil {
			return items, err
		}
		switch rawType {
		case "VIEW", "SYSTEM VIEW":
			item.Type = "view"
		default:
			item.Type = "table"
		}
		key := item.Type + "\x00" + item.Schema + "\x00" + item.Name
		if !seen[key] {
			seen[key] = true
			items = append(items, item)
		}
	}
	return items, rows.Err()
}

func mysqlRoutines(ctx context.Context, db *sql.DB, database, query string, items []ObjectInfo, seen map[string]bool) ([]ObjectInfo, error) {
	rows, err := db.QueryContext(ctx, `SELECT ROUTINE_SCHEMA,ROUTINE_NAME,ROUTINE_TYPE FROM information_schema.ROUTINES WHERE ROUTINE_SCHEMA=? AND (?='' OR LOCATE(LOWER(?),LOWER(ROUTINE_NAME))>0) ORDER BY ROUTINE_TYPE,ROUTINE_NAME LIMIT 1000`, database, query, query)
	if err != nil {
		return items, err
	}
	defer rows.Close()
	for rows.Next() {
		var item ObjectInfo
		var rawType string
		if err = rows.Scan(&item.Schema, &item.Name, &rawType); err != nil {
			return items, err
		}
		item.Type = strings.ToLower(rawType)
		key := item.Type + "\x00" + item.Schema + "\x00" + item.Name
		if !seen[key] {
			seen[key] = true
			items = append(items, item)
		}
	}
	return items, rows.Err()
}

func postgresObjects(ctx context.Context, db *sql.DB, schema, query string, items []ObjectInfo, seen map[string]bool) ([]ObjectInfo, error) {
	rows, err := db.QueryContext(ctx, `SELECT n.nspname,c.relname,
		CASE c.relkind WHEN 'v' THEN 'view' WHEN 'm' THEN 'materialized_view' ELSE 'table' END,
		GREATEST(c.reltuples::bigint,0)
		FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid=c.relnamespace
		WHERE c.relkind IN ('r','p','f','v','m')
		AND ($1='' OR n.nspname=$1)
		AND ($1<>'' OR (n.nspname<>'information_schema' AND n.nspname NOT LIKE 'pg_%'))
		AND ($2='' OR STRPOS(LOWER(c.relname),LOWER($2))>0)
		ORDER BY c.relkind,n.nspname,c.relname LIMIT 1000`, schema, query)
	if err != nil {
		return items, err
	}
	defer rows.Close()
	for rows.Next() {
		var item ObjectInfo
		if err = rows.Scan(&item.Schema, &item.Name, &item.Type, &item.RowEstimate); err != nil {
			return items, err
		}
		key := item.Type + "\x00" + item.Schema + "\x00" + item.Name
		if !seen[key] {
			seen[key] = true
			items = append(items, item)
		}
	}
	return items, rows.Err()
}

func postgresRoutines(ctx context.Context, db *sql.DB, schema, query string, items []ObjectInfo, seen map[string]bool) ([]ObjectInfo, error) {
	rows, err := db.QueryContext(ctx, `SELECT n.nspname,p.proname,CASE WHEN p.prokind='p' THEN 'procedure' ELSE 'function' END
		FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid=p.pronamespace
		WHERE p.prokind IN ('f','p')
		AND ($1='' OR n.nspname=$1)
		AND ($1<>'' OR (n.nspname<>'information_schema' AND n.nspname NOT LIKE 'pg_%'))
		AND ($2='' OR STRPOS(LOWER(p.proname),LOWER($2))>0)
		ORDER BY n.nspname,p.proname LIMIT 1000`, schema, query)
	if err != nil {
		return items, err
	}
	defer rows.Close()
	for rows.Next() {
		var item ObjectInfo
		if err = rows.Scan(&item.Schema, &item.Name, &item.Type); err != nil {
			return items, err
		}
		key := item.Type + "\x00" + item.Schema + "\x00" + item.Name
		if !seen[key] {
			seen[key] = true
			items = append(items, item)
		}
	}
	return items, rows.Err()
}

func openDatabaseWithMaintenance(ctx context.Context, input ConnectionInput, dial func(context.Context, string, string) (net.Conn, error)) (*sql.DB, ConnectionInput, error) {
	candidates := []string{input.Database}
	if input.Driver == "postgres" && strings.TrimSpace(input.Database) == "" {
		candidates = candidates[:0]
		for _, value := range []string{input.Options.MaintenanceDatabase, "postgres", input.Username} {
			value = strings.TrimSpace(value)
			if value == "" {
				continue
			}
			found := false
			for _, existing := range candidates {
				if existing == value {
					found = true
					break
				}
			}
			if !found {
				candidates = append(candidates, value)
			}
		}
	}
	if len(candidates) == 0 {
		candidates = []string{""}
	}
	var lastErr error
	for _, candidate := range candidates {
		attempt := input
		attempt.Database = candidate
		db, err := openSQLDatabase(attempt, dial)
		if err == nil {
			err = db.PingContext(ctx)
		}
		if err == nil {
			return db, attempt, nil
		}
		if db != nil {
			_ = db.Close()
		}
		lastErr = err
		if !(input.Driver == "postgres" && input.Database == "" && databaseMissing(err)) {
			break
		}
	}
	return nil, input, lastErr
}

func openSQLDatabase(input ConnectionInput, dial func(context.Context, string, string) (net.Conn, error)) (*sql.DB, error) {
	address := net.JoinHostPort(input.Host, strconv.Itoa(input.Port))
	tlsConfig, err := databaseTLSConfig(input)
	if err != nil {
		return nil, err
	}
	switch input.Driver {
	case "mysql":
		cfg := mysql.NewConfig()
		cfg.User = input.Username
		cfg.Passwd = input.Password
		cfg.Net = "tcp"
		cfg.Addr = address
		cfg.DBName = input.Database
		cfg.ParseTime = true
		cfg.Loc = time.UTC
		cfg.Timeout = 10 * time.Second
		cfg.ReadTimeout = 0
		cfg.WriteTimeout = 0
		cfg.DialFunc = dial
		cfg.TLS = tlsConfig
		cfg.AllowFallbackToPlaintext = false
		cfg.ClientFoundRows = true
		cfg.Params = map[string]string{"time_zone": quoteMySQLSessionValue(input.Options.TimeZone)}
		if input.Options.Charset != "" {
			cfg.Params["charset"] = input.Options.Charset
		}
		connector, err := mysql.NewConnector(cfg)
		if err != nil {
			return nil, err
		}
		db := sql.OpenDB(connector)
		configureDatabase(db)
		return db, nil
	case "postgres":
		u := &url.URL{
			Scheme: "postgres",
			User:   url.UserPassword(input.Username, input.Password),
			Host:   address,
			Path:   "/" + input.Database,
		}
		query := u.Query()
		query.Set("sslmode", "disable")
		query.Set("application_name", "jeex-terminal-database")
		u.RawQuery = query.Encode()
		cfg, err := pgx.ParseConfig(u.String())
		if err != nil {
			return nil, err
		}
		cfg.DialFunc = dial
		cfg.ConnectTimeout = 10 * time.Second
		cfg.TLSConfig = tlsConfig
		cfg.RuntimeParams["TimeZone"] = "UTC"
		if input.Options.TimeZone != "" {
			cfg.RuntimeParams["TimeZone"] = input.Options.TimeZone
		}
		db := stdlib.OpenDB(*cfg)
		configureDatabase(db)
		return db, nil
	default:
		return nil, errors.New("unsupported database driver")
	}
}

func quoteMySQLSessionValue(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		value = "+00:00"
	}
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func databaseTLSConfig(input ConnectionInput) (*tls.Config, error) {
	if input.TLSMode == "disable" {
		return nil, nil
	}
	serverName := input.Options.TLS.ServerName
	if serverName == "" {
		serverName = input.Host
	}
	roots, err := x509.SystemCertPool()
	if err != nil || roots == nil {
		roots = x509.NewCertPool()
	}
	if ca := strings.TrimSpace(input.Options.TLS.CA); ca != "" {
		if !roots.AppendCertsFromPEM([]byte(ca)) {
			return nil, errors.New("CA certificate PEM is invalid")
		}
	}
	config := &tls.Config{
		MinVersion: tls.VersionTLS12,
		ServerName: serverName,
		RootCAs:    roots,
	}
	switch input.TLSMode {
	case "require":
		config.InsecureSkipVerify = true
	case "verify_ca":
		config.InsecureSkipVerify = true
		config.VerifyConnection = func(state tls.ConnectionState) error {
			if len(state.PeerCertificates) == 0 {
				return errors.New("database server did not provide a certificate")
			}
			intermediates := x509.NewCertPool()
			for _, certificate := range state.PeerCertificates[1:] {
				intermediates.AddCert(certificate)
			}
			_, verifyErr := state.PeerCertificates[0].Verify(x509.VerifyOptions{
				Roots:         roots,
				Intermediates: intermediates,
				KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
			})
			return verifyErr
		}
	case "verify_identity":
		config.InsecureSkipVerify = false
	default:
		return nil, fmt.Errorf("unsupported TLS mode %q", input.TLSMode)
	}
	return config, nil
}

func serverVersion(ctx context.Context, db *sql.DB, driver string) (string, error) {
	var version string
	switch driver {
	case "mysql":
		err := db.QueryRowContext(ctx, `SELECT VERSION()`).Scan(&version)
		return version, err
	case "postgres":
		err := db.QueryRowContext(ctx, `SHOW server_version`).Scan(&version)
		return version, err
	default:
		return "", errors.New("unsupported database driver")
	}
}

func configureDatabase(db *sql.DB) {
	db.SetMaxOpenConns(8)
	db.SetMaxIdleConns(4)
	db.SetConnMaxLifetime(30 * time.Minute)
	db.SetConnMaxIdleTime(5 * time.Minute)
}

func databaseMissing(err error) bool {
	if err == nil {
		return false
	}
	message := strings.ToLower(err.Error())
	return strings.Contains(message, "3d000") || (strings.Contains(message, "database") && strings.Contains(message, "does not exist"))
}

func sshDialContext(client *ssh.Client) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		type result struct {
			conn net.Conn
			err  error
		}
		ready := make(chan result, 1)
		go func() {
			conn, err := client.Dial(network, address)
			ready <- result{conn: conn, err: err}
		}()
		select {
		case <-ctx.Done():
			go func() {
				value := <-ready
				if value.conn != nil {
					_ = value.conn.Close()
				}
			}()
			return nil, ctx.Err()
		case value := <-ready:
			return value.conn, value.err
		}
	}
}
