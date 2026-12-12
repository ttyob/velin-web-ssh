//go:build database

package database

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"strings"
)

func buildSchemaPlan(driver string, info TableInfo, request SchemaChangeRequest) ([]DDLStatement, string, []string, error) {
	statements := make([]DDLStatement, 0, len(request.Operations)*2)
	warnings := make([]string, 0)
	table := qualifiedTable(driver, info)
	columns := make(map[string]ColumnInfo, len(info.Columns))
	for _, column := range info.Columns {
		columns[column.Name] = column
	}
	appendStatement := func(sqlText, risk, summary string) {
		statements = append(statements, DDLStatement{Index: len(statements), SQL: sqlText, Risk: risk, Summary: summary})
	}
	for _, operation := range request.Operations {
		risk := schemaOperationRisk(operation.Kind)
		switch operation.Kind {
		case "create_table":
			definitions := make([]string, 0, len(operation.Columns)+1)
			extra := make([]string, 0)
			primaryColumns := make([]string, 0)
			for _, column := range operation.Columns {
				definition, comments, err := renderColumnDefinition(driver, info, column, nil)
				if err != nil {
					return nil, "", nil, err
				}
				definitions = append(definitions, quoteIdentifier(driver, column.Name)+" "+definition)
				extra = append(extra, comments...)
				if column.PrimaryKey {
					primaryColumns = append(primaryColumns, column.Name)
				}
			}
			if len(primaryColumns) > 0 {
				definitions = append(definitions, "PRIMARY KEY ("+quoteColumns(driver, primaryColumns)+")")
			}
			createSQL := "CREATE TABLE " + table + " (" + strings.Join(definitions, ",") + ")"
			if operation.TableOptions != nil {
				if driver == "mysql" {
					createSQL += renderMySQLTableOptions(*operation.TableOptions)
				} else {
					if operation.TableOptions.Engine != "" || operation.TableOptions.Charset != "" || operation.TableOptions.Collation != "" {
						return nil, "", nil, fmt.Errorf("%w: PostgreSQL 不支持 MySQL 表引擎、字符集或排序规则", ErrInvalidInput)
					}
				}
			}
			appendStatement(createSQL, risk, "创建表 "+info.Table)
			if driver == "postgres" && operation.TableOptions != nil && strings.TrimSpace(operation.TableOptions.Comment) != "" {
				appendStatement("COMMENT ON TABLE "+table+" IS "+quoteSQLString(operation.TableOptions.Comment), "low", "设置表注释")
			}
			for _, value := range extra {
				appendStatement(value, risk, "设置新表字段注释")
			}
			for _, index := range operation.Indexes {
				statement, err := renderCreateIndex(driver, table, index)
				if err != nil {
					return nil, "", nil, err
				}
				appendStatement(statement, "low", "创建索引 "+index.Name)
			}
			for _, foreignKey := range operation.ForeignKeys {
				appendStatement(renderForeignKeyStatement(driver, info, table, foreignKey), "medium", "创建外键 "+foreignKey.Name)
			}
		case "drop_table":
			appendStatement("DROP TABLE "+table, risk, "删除表 "+info.Table)
		case "alter_table_options":
			options := *operation.TableOptions
			if driver == "mysql" {
				parts := make([]string, 0, 4)
				if options.Engine != "" && options.Engine != info.Options.Engine {
					parts = append(parts, "ENGINE="+options.Engine)
				}
				if options.Charset != "" && options.Charset != info.Options.Charset {
					parts = append(parts, "DEFAULT CHARACTER SET="+options.Charset)
				}
				if options.Collation != "" && options.Collation != info.Options.Collation {
					parts = append(parts, "COLLATE="+options.Collation)
				}
				if options.Comment != info.Options.Comment {
					parts = append(parts, "COMMENT="+quoteSQLString(options.Comment))
				}
				if len(parts) == 0 {
					return nil, "", nil, fmt.Errorf("%w: 表选项没有变化", ErrInvalidInput)
				}
				appendStatement("ALTER TABLE "+table+" "+strings.Join(parts, " "), risk, "修改表选项")
			} else {
				if options.Engine != "" || options.Charset != "" || options.Collation != "" {
					return nil, "", nil, fmt.Errorf("%w: PostgreSQL 不支持 MySQL 表引擎、字符集或排序规则", ErrInvalidInput)
				}
				if options.Comment == info.Options.Comment {
					return nil, "", nil, fmt.Errorf("%w: 表注释没有变化", ErrInvalidInput)
				}
				appendStatement("COMMENT ON TABLE "+table+" IS "+quoteSQLString(options.Comment), risk, "修改表注释")
			}
		case "add_column":
			definition, extra, err := renderColumnDefinition(driver, info, *operation.Column, nil)
			if err != nil {
				return nil, "", nil, err
			}
			position := ""
			if driver == "mysql" {
				position = renderMySQLPosition(operation.Position)
			} else if operation.Position != "" && operation.Position != "last" {
				warnings = append(warnings, "PostgreSQL 不支持指定字段位置；新字段会追加到末尾。")
			}
			appendStatement("ALTER TABLE "+table+" ADD COLUMN "+quoteIdentifier(driver, operation.Column.Name)+" "+definition+position, risk, "新增字段 "+operation.Column.Name)
			for _, value := range extra {
				appendStatement(value, risk, "设置字段注释 "+operation.Column.Name)
			}
		case "alter_column":
			existing := columns[operation.Column.Name]
			if driver == "mysql" {
				definition, extra, err := renderColumnDefinition(driver, info, *operation.Column, &existing)
				if err != nil {
					return nil, "", nil, err
				}
				if len(extra) > 0 {
					warnings = append(warnings, "MySQL 字段注释需要单独语句，失败时可能产生部分结构结果。")
				}
				appendStatement("ALTER TABLE "+table+" MODIFY COLUMN "+quoteIdentifier(driver, operation.Column.Name)+" "+definition+renderMySQLPosition(operation.Position), risk, "修改字段 "+operation.Column.Name)
				for _, value := range extra {
					appendStatement(value, risk, "设置字段注释 "+operation.Column.Name)
				}
			} else {
				if operation.Position != "" && operation.Position != "last" {
					return nil, "", nil, fmt.Errorf("%w: PostgreSQL 不支持调整已有字段的物理顺序", ErrInvalidInput)
				}
				if operation.Column.Charset != "" || operation.Column.Collation != "" {
					return nil, "", nil, fmt.Errorf("%w: PostgreSQL 不支持字段级字符集或排序规则", ErrInvalidInput)
				}
				columnName := quoteIdentifier(driver, operation.Column.Name)
				if operation.Column.DataType != existing.DataType {
					appendStatement("ALTER TABLE "+table+" ALTER COLUMN "+columnName+" TYPE "+operation.Column.DataType, risk, "修改字段类型 "+operation.Column.Name)
				}
				if operation.Column.Nullable != existing.Nullable {
					action := "SET NOT NULL"
					if operation.Column.Nullable {
						action = "DROP NOT NULL"
					}
					appendStatement("ALTER TABLE "+table+" ALTER COLUMN "+columnName+" "+action, risk, "修改字段可空性 "+operation.Column.Name)
				}
				if operation.Column.DefaultSet {
					defaultSQL := renderDefault(driver, *operation.Column, operation.Column.Default)
					action := "DROP DEFAULT"
					if defaultSQL != "" {
						action = "SET DEFAULT " + defaultSQL
					}
					appendStatement("ALTER TABLE "+table+" ALTER COLUMN "+columnName+" "+action, risk, "修改字段默认值 "+operation.Column.Name)
				}
				if operation.Column.AutoIncrement != existing.AutoIncrement {
					return nil, "", nil, fmt.Errorf("%w: PostgreSQL 首版不支持切换已有字段的 identity 属性", ErrInvalidInput)
				}
				if operation.Column.Comment != existing.Comment {
					appendStatement(pgCommentStatement(info, operation.Column.Name, operation.Column.Comment), "low", "修改字段注释 "+operation.Column.Name)
				}
			}
		case "rename_column":
			appendStatement("ALTER TABLE "+table+" RENAME COLUMN "+quoteIdentifier(driver, operation.Name)+" TO "+quoteIdentifier(driver, operation.NewName), risk, "重命名字段 "+operation.Name+" → "+operation.NewName)
		case "drop_column":
			appendStatement("ALTER TABLE "+table+" DROP COLUMN "+quoteIdentifier(driver, operation.Name), risk, "删除字段 "+operation.Name)
		case "create_index":
			statement, err := renderCreateIndex(driver, table, *operation.Index)
			if err != nil {
				return nil, "", nil, err
			}
			appendStatement(statement, risk, "创建索引 "+operation.Index.Name)
		case "drop_index":
			if driver == "mysql" {
				appendStatement("DROP INDEX "+quoteIdentifier(driver, operation.Name)+" ON "+table, risk, "删除索引 "+operation.Name)
			} else {
				appendStatement("DROP INDEX "+quoteIdentifier(driver, info.Schema)+"."+quoteIdentifier(driver, operation.Name), risk, "删除索引 "+operation.Name)
			}
		case "add_foreign_key":
			appendStatement(renderForeignKeyStatement(driver, info, table, *operation.ForeignKey), risk, "创建外键 "+operation.ForeignKey.Name)
		case "drop_foreign_key":
			if driver == "mysql" {
				appendStatement("ALTER TABLE "+table+" DROP FOREIGN KEY "+quoteIdentifier(driver, operation.Name), risk, "删除外键 "+operation.Name)
			} else {
				appendStatement("ALTER TABLE "+table+" DROP CONSTRAINT "+quoteIdentifier(driver, operation.Name), risk, "删除外键 "+operation.Name)
			}
		}
	}
	transactionMode := "transactional"
	if driver == "mysql" {
		transactionMode = "none"
		warnings = append(warnings, "MySQL/MariaDB DDL 会隐式提交；执行失败可能保留已完成的部分结构变更。")
	}
	return statements, transactionMode, warnings, nil
}

func renderForeignKeyStatement(driver string, info TableInfo, table string, foreignKey ForeignKeyDefinition) string {
	referencedDatabase := foreignKey.ReferencedDatabase
	if referencedDatabase == "" {
		referencedDatabase = info.Database
	}
	referencedSchema := foreignKey.ReferencedSchema
	if referencedSchema == "" && driver == "postgres" {
		referencedSchema = info.Schema
	}
	var referenced string
	if driver == "mysql" {
		referenced = quoteIdentifier(driver, referencedDatabase) + "." + quoteIdentifier(driver, foreignKey.ReferencedTable)
	} else {
		referenced = quoteIdentifier(driver, referencedSchema) + "." + quoteIdentifier(driver, foreignKey.ReferencedTable)
	}
	sqlText := "ALTER TABLE " + table + " ADD CONSTRAINT " + quoteIdentifier(driver, foreignKey.Name) +
		" FOREIGN KEY (" + quoteColumns(driver, foreignKey.Columns) + ") REFERENCES " + referenced +
		" (" + quoteColumns(driver, foreignKey.ReferencedColumns) + ")"
	if foreignKey.OnDelete != "" && foreignKey.OnDelete != "NO ACTION" {
		sqlText += " ON DELETE " + foreignKey.OnDelete
	}
	if foreignKey.OnUpdate != "" && foreignKey.OnUpdate != "NO ACTION" {
		sqlText += " ON UPDATE " + foreignKey.OnUpdate
	}
	return sqlText
}

func (m *Manager) applySchemaPlan(ctx context.Context, userID string, input ConnectionInput, driver string, info TableInfo, preview SchemaPreview) (SchemaApplyResult, error) {
	if m.terminals == nil {
		return SchemaApplyResult{}, featureDependencyError()
	}
	client, _, err := m.terminals.DialSaved(ctx, userID, input.HostID)
	if err != nil {
		return SchemaApplyResult{}, &ConnectionError{Code: "database_ssh_failed", Message: "无法通过 SSH 跳板连接数据库主机", Err: err}
	}
	defer client.Close()
	db, _, err := openDatabaseWithMaintenance(ctx, input, sshDialContext(client))
	if err != nil {
		code, message := classifyConnectionError(err, driver)
		return SchemaApplyResult{}, &ConnectionError{Code: code, Message: message, Err: err}
	}
	defer db.Close()
	return executeSchemaPlan(ctx, db, driver, preview)
}

func executeSchemaPlan(ctx context.Context, db *sql.DB, driver string, preview SchemaPreview) (SchemaApplyResult, error) {
	var err error
	if driver == "mysql" || preview.TransactionMode == "none" {
		executed := 0
		for index, statement := range preview.Statements {
			if _, err = db.ExecContext(ctx, statement.SQL); err != nil {
				failed := index
				return SchemaApplyResult{Status: "partial", ExecutedCount: executed, FailedIndex: &failed, Error: "DDL 执行失败，已完成语句无法整体回滚", RecoveryRequired: true}, nil
			}
			executed++
		}
		return SchemaApplyResult{Status: "success", ExecutedCount: executed}, nil
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return SchemaApplyResult{}, &ConnectionError{Code: "database_query_failed", Message: "无法开启 DDL 事务", Err: err}
	}
	for index, statement := range preview.Statements {
		if _, err = tx.ExecContext(ctx, statement.SQL); err != nil {
			_ = tx.Rollback()
			failed := index
			return SchemaApplyResult{Status: "failed", ExecutedCount: 0, FailedIndex: &failed, Error: "DDL 执行失败，事务已回滚", RecoveryRequired: false}, nil
		}
	}
	if err = tx.Commit(); err != nil {
		_ = tx.Rollback()
		return SchemaApplyResult{Status: "failed", ExecutedCount: 0, Error: "DDL 提交失败，事务已回滚", RecoveryRequired: false}, nil
	}
	return SchemaApplyResult{Status: "success", ExecutedCount: len(preview.Statements)}, nil
}

func renderColumnDefinition(driver string, info TableInfo, column ColumnDefinition, existing *ColumnInfo) (string, []string, error) {
	definition := column.DataType
	charset := column.Charset
	collation := column.Collation
	if existing != nil {
		if charset == "" {
			charset = existing.Charset
		}
		if collation == "" {
			collation = existing.Collation
		}
	}
	if driver != "mysql" && (charset != "" || collation != "") {
		return "", nil, fmt.Errorf("%w: PostgreSQL 不支持字段级字符集或排序规则", ErrInvalidInput)
	}
	if driver == "mysql" {
		if charset != "" {
			definition += " CHARACTER SET " + charset
		}
		if collation != "" {
			definition += " COLLATE " + collation
		}
	}
	if column.Nullable {
		definition += " NULL"
	} else {
		definition += " NOT NULL"
	}
	if column.AutoIncrement {
		if driver == "mysql" {
			definition += " AUTO_INCREMENT"
		} else if existing == nil {
			definition += " GENERATED BY DEFAULT AS IDENTITY"
		}
	}
	defaultSet := column.DefaultSet
	defaultValue := column.Default
	if existing != nil && !column.DefaultSet {
		defaultSet = existing.Default != nil
		defaultValue = existing.Default
	}
	if defaultSet {
		if defaultSQL := renderDefault(driver, column, defaultValue); defaultSQL != "" {
			definition += " DEFAULT " + defaultSQL
		} else if driver == "mysql" {
			definition += " DEFAULT NULL"
		}
	}
	extra := []string{}
	if column.Comment != "" {
		if driver == "mysql" {
			definition += " COMMENT " + quoteSQLString(column.Comment)
		} else {
			extra = append(extra, pgCommentStatement(info, column.Name, column.Comment))
		}
	}
	return definition, extra, nil
}

func renderDefault(driver string, column ColumnDefinition, value *string) string {
	if value == nil {
		return "NULL"
	}
	raw := strings.TrimSpace(*value)
	typeClass, _ := classifyDatabaseType(column.DataType)
	switch typeClass {
	case "integer", "decimal", "float":
		if raw != "" && numericDefaultPattern.MatchString(raw) {
			return raw
		}
	case "boolean":
		lower := strings.ToLower(raw)
		if lower == "true" || lower == "false" || lower == "0" || lower == "1" {
			return strings.ToUpper(lower)
		}
	case "datetime", "date", "time":
		upper := strings.ToUpper(raw)
		if strings.Contains(upper, "CURRENT_") || upper == "NOW()" {
			return raw
		}
	}
	return quoteSQLString(raw)
}

var numericDefaultPattern = regexp.MustCompile(`^[-+]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][-+]?[0-9]+)?$`)

func quoteSQLString(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}

func quoteColumns(driver string, columns []string) string {
	values := make([]string, 0, len(columns))
	for _, column := range columns {
		values = append(values, quoteIdentifier(driver, column))
	}
	return strings.Join(values, ",")
}

func renderMySQLPosition(position string) string {
	if position == "first" {
		return " FIRST"
	}
	if strings.HasPrefix(position, "after:") {
		return " AFTER " + quoteIdentifier("mysql", strings.TrimPrefix(position, "after:"))
	}
	return ""
}

func renderMySQLTableOptions(options TableOptions) string {
	parts := make([]string, 0, 4)
	if options.Engine != "" {
		parts = append(parts, "ENGINE="+options.Engine)
	}
	if options.Charset != "" {
		parts = append(parts, "DEFAULT CHARACTER SET="+options.Charset)
	}
	if options.Collation != "" {
		parts = append(parts, "COLLATE="+options.Collation)
	}
	if options.Comment != "" {
		parts = append(parts, "COMMENT="+quoteSQLString(options.Comment))
	}
	if len(parts) == 0 {
		return ""
	}
	return " " + strings.Join(parts, " ")
}

func renderCreateIndex(driver, table string, index IndexDefinition) (string, error) {
	method := strings.ToLower(strings.TrimSpace(index.Method))
	if driver == "mysql" {
		switch method {
		case "", "btree", "hash":
			unique := ""
			if index.Unique {
				unique = "UNIQUE "
			}
			using := ""
			if method != "" {
				using = " USING " + strings.ToUpper(method)
			}
			return "CREATE " + unique + "INDEX " + quoteIdentifier(driver, index.Name) + " ON " + table + " (" + quoteColumns(driver, index.Columns) + ")" + using, nil
		case "fulltext", "spatial":
			if index.Unique {
				return "", fmt.Errorf("%w: FULLTEXT/SPATIAL 索引不能设为唯一索引", ErrInvalidInput)
			}
			return "CREATE " + strings.ToUpper(method) + " INDEX " + quoteIdentifier(driver, index.Name) + " ON " + table + " (" + quoteColumns(driver, index.Columns) + ")", nil
		default:
			return "", fmt.Errorf("%w: MySQL 不支持索引方法 %s", ErrInvalidInput, method)
		}
	}
	switch method {
	case "", "btree", "hash", "gin", "gist", "spgist", "brin":
	default:
		return "", fmt.Errorf("%w: PostgreSQL 不支持索引方法 %s", ErrInvalidInput, method)
	}
	unique := ""
	if index.Unique {
		unique = "UNIQUE "
	}
	if method != "" {
		return "CREATE " + unique + "INDEX " + quoteIdentifier(driver, index.Name) + " ON " + table + " USING " + method + " (" + quoteColumns(driver, index.Columns) + ")", nil
	}
	return "CREATE " + unique + "INDEX " + quoteIdentifier(driver, index.Name) + " ON " + table + " (" + quoteColumns(driver, index.Columns) + ")", nil
}

func pgCommentStatement(info TableInfo, column, comment string) string {
	if comment == "" {
		return "COMMENT ON COLUMN " + qualifiedTable("postgres", info) + "." + quoteIdentifier("postgres", column) + " IS NULL"
	}
	return "COMMENT ON COLUMN " + qualifiedTable("postgres", info) + "." + quoteIdentifier("postgres", column) + " IS " + quoteSQLString(comment)
}
