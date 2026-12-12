package database

import (
	"fmt"
	"regexp"
	"strings"
)

const maxSchemaOperations = 20

var columnTypePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_ ]*(?:\([0-9]+(?:,[0-9]+)?\))?(?:\[\])?$`)
var columnCharsetPattern = regexp.MustCompile(`^\w+$`)

func normalizeSchemaChange(info TableInfo, request *SchemaChangeRequest) error {
	request.Object.Database = strings.TrimSpace(request.Object.Database)
	request.Object.Schema = strings.TrimSpace(request.Object.Schema)
	request.Object.Table = strings.TrimSpace(request.Object.Table)
	if request.Object.Database == "" || request.Object.Table == "" {
		return fmt.Errorf("%w: 必须指定数据库和表", ErrInvalidInput)
	}
	if request.ExpectedRevision != info.Revision {
		return fmt.Errorf("%w: 表结构已变化，请刷新后重新预览", ErrSchemaConflict)
	}
	if len(request.Operations) == 0 || len(request.Operations) > maxSchemaOperations {
		return fmt.Errorf("%w: 结构操作应为 1 到 20 项", ErrInvalidInput)
	}
	columns := make(map[string]ColumnInfo, len(info.Columns))
	for _, column := range info.Columns {
		columns[column.Name] = column
	}
	indexes := make(map[string]IndexInfo, len(info.Indexes))
	for _, index := range info.Indexes {
		indexes[index.Name] = index
	}
	foreignKeys := make(map[string]ForeignKeyInfo, len(info.ForeignKeys))
	for _, foreignKey := range info.ForeignKeys {
		foreignKeys[foreignKey.Name] = foreignKey
	}
	touched := make(map[string]bool)
	for index := range request.Operations {
		operation := &request.Operations[index]
		operation.Kind = strings.ToLower(strings.TrimSpace(operation.Kind))
		operation.Name = strings.TrimSpace(operation.Name)
		operation.NewName = strings.TrimSpace(operation.NewName)
		operation.Position = strings.TrimSpace(operation.Position)
		switch operation.Kind {
		case "create_table":
			if len(request.Operations) != 1 {
				return fmt.Errorf("%w: 创建表不能和其他结构操作合并", ErrInvalidInput)
			}
			if err := validateIdentifier(request.Object.Table); err != nil {
				return fmt.Errorf("%w: 表名无效", ErrInvalidInput)
			}
			if len(operation.Columns) == 0 || len(operation.Columns) > 128 {
				return fmt.Errorf("%w: 新表应包含 1 到 128 个字段", ErrInvalidInput)
			}
			if operation.TableOptions != nil {
				if err := normalizeTableOptions(operation.TableOptions); err != nil {
					return err
				}
			}
			seenColumns := make(map[string]bool, len(operation.Columns))
			createdColumns := make(map[string]ColumnInfo, len(operation.Columns))
			for columnIndex := range operation.Columns {
				column := &operation.Columns[columnIndex]
				if err := normalizeColumnDefinition(column); err != nil {
					return err
				}
				if seenColumns[column.Name] {
					return fmt.Errorf("%w: 新表字段名重复", ErrInvalidInput)
				}
				seenColumns[column.Name] = true
				createdColumns[column.Name] = ColumnInfo{Name: column.Name, Nullable: column.Nullable, DataType: column.DataType}
			}
			createdIndexes := make(map[string]IndexInfo, len(operation.Indexes))
			for index := range operation.Indexes {
				definition := &operation.Indexes[index]
				definition.Name = strings.TrimSpace(definition.Name)
				for columnIndex := range definition.Columns {
					definition.Columns[columnIndex] = strings.TrimSpace(definition.Columns[columnIndex])
				}
				if err := validateIndexDefinition(*definition, createdColumns, createdIndexes); err != nil {
					return err
				}
				createdIndexes[definition.Name] = IndexInfo{Name: definition.Name, Columns: definition.Columns, Unique: definition.Unique}
			}
			createdForeignKeys := make(map[string]ForeignKeyInfo, len(operation.ForeignKeys))
			for foreignKeyIndex := range operation.ForeignKeys {
				definition := &operation.ForeignKeys[foreignKeyIndex]
				if err := validateForeignKeyDefinition(definition, createdColumns); err != nil {
					return err
				}
				if _, exists := createdForeignKeys[definition.Name]; exists {
					return fmt.Errorf("%w: 外键名称重复", ErrInvalidInput)
				}
				createdForeignKeys[definition.Name] = ForeignKeyInfo{Name: definition.Name, Columns: definition.Columns, ReferencedTable: definition.ReferencedTable, ReferencedColumns: definition.ReferencedColumns}
			}
		case "drop_table":
			if len(request.Operations) != 1 {
				return fmt.Errorf("%w: 删除表不能和其他结构操作合并", ErrInvalidInput)
			}
			if err := validateIdentifier(request.Object.Table); err != nil {
				return fmt.Errorf("%w: 表名无效", ErrInvalidInput)
			}
		case "alter_table_options":
			if operation.TableOptions == nil {
				return fmt.Errorf("%w: 修改表选项缺少定义", ErrInvalidInput)
			}
			if err := normalizeTableOptions(operation.TableOptions); err != nil {
				return err
			}
			if touched["table_options"] {
				return fmt.Errorf("%w: 表选项不能在一次预览中重复操作", ErrInvalidInput)
			}
			touched["table_options"] = true
		case "add_column":
			if operation.Column == nil {
				return fmt.Errorf("%w: 新增字段缺少定义", ErrInvalidInput)
			}
			if err := normalizeColumnDefinition(operation.Column); err != nil {
				return err
			}
			if _, exists := columns[operation.Column.Name]; exists {
				return fmt.Errorf("%w: 字段已存在", ErrInvalidInput)
			}
			if touched["column:"+operation.Column.Name] {
				return fmt.Errorf("%w: 同一字段不能在一次预览中重复操作", ErrInvalidInput)
			}
			touched["column:"+operation.Column.Name] = true
			if err := validateColumnPosition(operation.Position, columns); err != nil {
				return err
			}
		case "alter_column":
			if operation.Column == nil || operation.Column.Name == "" {
				return fmt.Errorf("%w: 修改字段缺少定义", ErrInvalidInput)
			}
			existing, ok := columns[operation.Column.Name]
			if !ok {
				return fmt.Errorf("%w: 要修改的字段不存在", ErrInvalidInput)
			}
			if existing.Generated {
				return fmt.Errorf("%w: 生成列不能通过该表单修改", ErrInvalidInput)
			}
			if err := normalizeColumnDefinition(operation.Column); err != nil {
				return err
			}
			if operation.Position != "" {
				if err := validateColumnPosition(operation.Position, columns); err != nil {
					return err
				}
				if strings.TrimSpace(strings.TrimPrefix(operation.Position, "after:")) == operation.Column.Name {
					return fmt.Errorf("%w: 字段不能移动到自身之后", ErrInvalidInput)
				}
			}
			if touched["column:"+operation.Column.Name] {
				return fmt.Errorf("%w: 同一字段不能在一次预览中重复操作", ErrInvalidInput)
			}
			touched["column:"+operation.Column.Name] = true
		case "rename_column":
			if err := validateIdentifier(operation.Name); err != nil {
				return err
			}
			if err := validateIdentifier(operation.NewName); err != nil {
				return err
			}
			if _, ok := columns[operation.Name]; !ok {
				return fmt.Errorf("%w: 要重命名的字段不存在", ErrInvalidInput)
			}
			if _, exists := columns[operation.NewName]; exists {
				return fmt.Errorf("%w: 新字段名已存在", ErrInvalidInput)
			}
			if touched["column:"+operation.Name] || touched["column:"+operation.NewName] {
				return fmt.Errorf("%w: 同一字段不能在一次预览中重复操作", ErrInvalidInput)
			}
			touched["column:"+operation.Name] = true
			touched["column:"+operation.NewName] = true
		case "drop_column":
			if err := validateIdentifier(operation.Name); err != nil {
				return err
			}
			_, ok := columns[operation.Name]
			if !ok {
				return fmt.Errorf("%w: 要删除的字段不存在", ErrInvalidInput)
			}
			if touched["column:"+operation.Name] {
				return fmt.Errorf("%w: 同一字段不能在一次预览中重复操作", ErrInvalidInput)
			}
			touched["column:"+operation.Name] = true
		case "create_index":
			if operation.Index == nil {
				return fmt.Errorf("%w: 创建索引缺少定义", ErrInvalidInput)
			}
			if err := validateIndexDefinition(*operation.Index, columns, indexes); err != nil {
				return err
			}
			if touched["index:create:"+operation.Index.Name] {
				return fmt.Errorf("%w: 同一索引不能在一次预览中重复创建", ErrInvalidInput)
			}
			touched["index:create:"+operation.Index.Name] = true
			indexes[operation.Index.Name] = IndexInfo{Name: operation.Index.Name, Columns: operation.Index.Columns, Unique: operation.Index.Unique}
		case "drop_index":
			if err := validateIdentifier(operation.Name); err != nil {
				return err
			}
			existing, ok := indexes[operation.Name]
			if !ok {
				return fmt.Errorf("%w: 要删除的索引不存在", ErrInvalidInput)
			}
			if existing.Primary {
				return fmt.Errorf("%w: 主键索引不能通过该入口删除", ErrInvalidInput)
			}
			if touched["index:drop:"+operation.Name] {
				return fmt.Errorf("%w: 同一索引不能在一次预览中重复删除", ErrInvalidInput)
			}
			touched["index:drop:"+operation.Name] = true
			delete(indexes, operation.Name)
		case "add_foreign_key":
			if operation.ForeignKey == nil {
				return fmt.Errorf("%w: 创建外键缺少定义", ErrInvalidInput)
			}
			if err := validateForeignKeyDefinition(operation.ForeignKey, columns); err != nil {
				return err
			}
			if _, exists := foreignKeys[operation.ForeignKey.Name]; exists {
				return fmt.Errorf("%w: 外键名称已存在", ErrInvalidInput)
			}
			if touched["foreign_key:create:"+operation.ForeignKey.Name] {
				return fmt.Errorf("%w: 同一外键不能在一次预览中重复创建", ErrInvalidInput)
			}
			touched["foreign_key:create:"+operation.ForeignKey.Name] = true
			foreignKeys[operation.ForeignKey.Name] = ForeignKeyInfo{Name: operation.ForeignKey.Name, Columns: operation.ForeignKey.Columns, ReferencedTable: operation.ForeignKey.ReferencedTable, ReferencedColumns: operation.ForeignKey.ReferencedColumns}
		case "drop_foreign_key":
			if err := validateIdentifier(operation.Name); err != nil {
				return err
			}
			if _, ok := foreignKeys[operation.Name]; !ok {
				return fmt.Errorf("%w: 要删除的外键不存在", ErrInvalidInput)
			}
			if touched["foreign_key:drop:"+operation.Name] {
				return fmt.Errorf("%w: 同一外键不能在一次预览中重复删除", ErrInvalidInput)
			}
			touched["foreign_key:drop:"+operation.Name] = true
			delete(foreignKeys, operation.Name)
		default:
			return fmt.Errorf("%w: 不支持的结构操作", ErrInvalidInput)
		}
	}
	return nil
}

func normalizeColumnDefinition(column *ColumnDefinition) error {
	column.Name = strings.TrimSpace(column.Name)
	column.DataType = strings.TrimSpace(column.DataType)
	column.Charset = strings.TrimSpace(column.Charset)
	column.Collation = strings.TrimSpace(column.Collation)
	column.Comment = strings.TrimSpace(column.Comment)
	if err := validateIdentifier(column.Name); err != nil {
		return err
	}
	if len(column.DataType) > 128 || !columnTypePattern.MatchString(column.DataType) {
		return fmt.Errorf("%w: 字段类型格式无效", ErrInvalidInput)
	}
	if column.Charset != "" && (len(column.Charset) > 64 || !columnCharsetPattern.MatchString(column.Charset)) {
		return fmt.Errorf("%w: 字段字符集格式无效", ErrInvalidInput)
	}
	if column.Collation != "" && (len(column.Collation) > 64 || !columnCharsetPattern.MatchString(column.Collation)) {
		return fmt.Errorf("%w: 字段排序规则格式无效", ErrInvalidInput)
	}
	if column.DefaultSet && column.Default != nil && len(*column.Default) > 4096 {
		return fmt.Errorf("%w: 字段默认值过长", ErrInvalidInput)
	}
	if len(column.Comment) > 1024 {
		return fmt.Errorf("%w: 字段注释过长", ErrInvalidInput)
	}
	return nil
}

func normalizeTableOptions(options *TableOptions) error {
	options.Engine = strings.TrimSpace(options.Engine)
	options.Charset = strings.TrimSpace(options.Charset)
	options.Collation = strings.TrimSpace(options.Collation)
	options.Comment = strings.TrimSpace(options.Comment)
	for name, value := range map[string]string{"引擎": options.Engine, "字符集": options.Charset, "排序规则": options.Collation} {
		if value != "" && (len(value) > 64 || !columnCharsetPattern.MatchString(value)) {
			return fmt.Errorf("%w: 表%s格式无效", ErrInvalidInput, name)
		}
	}
	if len(options.Comment) > 2048 || strings.ContainsRune(options.Comment, '\x00') {
		return fmt.Errorf("%w: 表注释过长或包含无效字符", ErrInvalidInput)
	}
	return nil
}

func validateIdentifier(value string) error {
	if value == "" || len(value) > 128 || strings.ContainsRune(value, '\x00') {
		return fmt.Errorf("%w: 标识符为空、过长或包含控制字符", ErrInvalidInput)
	}
	for _, character := range value {
		if character < 0x20 {
			return fmt.Errorf("%w: 标识符包含控制字符", ErrInvalidInput)
		}
	}
	return nil
}

func validateColumnPosition(position string, columns map[string]ColumnInfo) error {
	if position == "" || position == "last" || position == "first" {
		return nil
	}
	if strings.HasPrefix(position, "after:") {
		name := strings.TrimSpace(strings.TrimPrefix(position, "after:"))
		if _, ok := columns[name]; !ok {
			return fmt.Errorf("%w: 位置引用的字段不存在", ErrInvalidInput)
		}
		return nil
	}
	return fmt.Errorf("%w: 字段位置无效", ErrInvalidInput)
}

func validateIndexDefinition(index IndexDefinition, columns map[string]ColumnInfo, existing map[string]IndexInfo) error {
	index.Name = strings.TrimSpace(index.Name)
	index.Method = strings.ToLower(strings.TrimSpace(index.Method))
	if err := validateIdentifier(index.Name); err != nil {
		return err
	}
	if _, exists := existing[index.Name]; exists {
		return fmt.Errorf("%w: 索引已存在", ErrInvalidInput)
	}
	if len(index.Columns) == 0 || len(index.Columns) > 16 {
		return fmt.Errorf("%w: 索引应包含 1 到 16 个字段", ErrInvalidInput)
	}
	allowedMethods := map[string]bool{"": true, "btree": true, "hash": true, "fulltext": true, "spatial": true, "gin": true, "gist": true, "spgist": true, "brin": true}
	if !allowedMethods[index.Method] {
		return fmt.Errorf("%w: 索引方法无效", ErrInvalidInput)
	}
	for position := range index.Columns {
		index.Columns[position] = strings.TrimSpace(index.Columns[position])
		if _, ok := columns[index.Columns[position]]; !ok {
			return fmt.Errorf("%w: 索引字段不存在", ErrInvalidInput)
		}
	}
	return nil
}

func validateForeignKeyDefinition(foreignKey *ForeignKeyDefinition, columns map[string]ColumnInfo) error {
	foreignKey.Name = strings.TrimSpace(foreignKey.Name)
	foreignKey.ReferencedDatabase = strings.TrimSpace(foreignKey.ReferencedDatabase)
	foreignKey.ReferencedSchema = strings.TrimSpace(foreignKey.ReferencedSchema)
	foreignKey.ReferencedTable = strings.TrimSpace(foreignKey.ReferencedTable)
	if err := validateIdentifier(foreignKey.Name); err != nil {
		return err
	}
	if err := validateIdentifier(foreignKey.ReferencedTable); err != nil {
		return fmt.Errorf("%w: 被引用表名无效", ErrInvalidInput)
	}
	if foreignKey.ReferencedDatabase != "" {
		if err := validateIdentifier(foreignKey.ReferencedDatabase); err != nil {
			return fmt.Errorf("%w: 被引用数据库名无效", ErrInvalidInput)
		}
	}
	if foreignKey.ReferencedSchema != "" {
		if err := validateIdentifier(foreignKey.ReferencedSchema); err != nil {
			return fmt.Errorf("%w: 被引用 schema 无效", ErrInvalidInput)
		}
	}
	if len(foreignKey.Columns) == 0 || len(foreignKey.Columns) != len(foreignKey.ReferencedColumns) || len(foreignKey.Columns) > 16 {
		return fmt.Errorf("%w: 外键本地字段与被引用字段数量必须一致", ErrInvalidInput)
	}
	for index, name := range foreignKey.Columns {
		name = strings.TrimSpace(name)
		foreignKey.Columns[index] = name
		column, ok := columns[name]
		if !ok {
			return fmt.Errorf("%w: 外键本地字段不存在", ErrInvalidInput)
		}
		referencedName := strings.TrimSpace(foreignKey.ReferencedColumns[index])
		if err := validateIdentifier(referencedName); err != nil {
			return fmt.Errorf("%w: 被引用字段名无效", ErrInvalidInput)
		}
		foreignKey.ReferencedColumns[index] = referencedName
		action := strings.ToUpper(strings.TrimSpace(foreignKey.OnDelete))
		if action == "SET NULL" && !column.Nullable {
			return fmt.Errorf("%w: SET NULL 要求本地外键字段允许 NULL", ErrInvalidInput)
		}
	}
	foreignKey.OnUpdate = normalizeForeignKeyAction(foreignKey.OnUpdate)
	foreignKey.OnDelete = normalizeForeignKeyAction(foreignKey.OnDelete)
	if foreignKey.OnUpdate == "" || foreignKey.OnDelete == "" {
		return fmt.Errorf("%w: 外键引用动作无效", ErrInvalidInput)
	}
	return nil
}

func normalizeForeignKeyAction(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	if value == "" {
		return "NO ACTION"
	}
	if value == "SETNULL" {
		return "SET NULL"
	}
	if value == "SETDEFAULT" {
		return "SET DEFAULT"
	}
	switch value {
	case "NO ACTION", "RESTRICT", "CASCADE", "SET NULL", "SET DEFAULT":
		return value
	default:
		return ""
	}
}

func schemaOperationRisk(kind string) string {
	switch kind {
	case "drop_column", "drop_index", "drop_foreign_key", "drop_table":
		return "high"
	case "alter_column", "rename_column", "add_foreign_key":
		return "medium"
	default:
		return "low"
	}
}
