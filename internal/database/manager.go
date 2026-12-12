package database

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/ttyob/velin-web-ssh/internal/terminal"
)

type sessionRecord struct {
	session      Session
	userID       string
	connectionID string
	input        ConnectionInput
	lastActivity time.Time
}

type schemaPreviewRecord struct {
	userID    string
	sessionID string
	preview   SchemaPreview
	change    SchemaChangeRequest
	info      TableInfo
	input     ConnectionInput
}

type Manager struct {
	terminals *terminal.Manager

	mu       sync.Mutex
	sessions map[string]*sessionRecord
	previews map[string]*schemaPreviewRecord
	closed   bool
}

func NewManager(terminals *terminal.Manager) *Manager {
	return &Manager{terminals: terminals, sessions: make(map[string]*sessionRecord), previews: make(map[string]*schemaPreviewRecord)}
}

func (m *Manager) Status() Status {
	status := featureStatus()
	status.ContractVersion = ContractVersion
	status.MinimumWebContract = MinimumWebContract
	status.BuildTag = "database"
	status.Drivers = append([]DriverInfo(nil), driverCatalog()...)
	if m != nil {
		m.mu.Lock()
		m.cleanupLocked(time.Now())
		status.ActiveSessions = len(m.sessions)
		m.mu.Unlock()
	}
	return status
}

func (m *Manager) TestConnection(ctx context.Context, userID string, input ConnectionInput) (TestResult, error) {
	if m == nil || !featureStatus().Available {
		return TestResult{}, ErrUnavailable
	}
	if err := ValidateConnectionInput(&input); err != nil {
		return TestResult{}, err
	}
	probeCtx, cancel := ContextWithProbeTimeout(ctx)
	defer cancel()
	result, err := m.probeConnection(probeCtx, userID, input)
	if err != nil {
		if errors.Is(err, ErrUnavailable) || errors.Is(err, ErrInvalidInput) {
			return result, err
		}
		return result, &ConnectionError{Code: "database_connection_failed", Message: "数据库连接测试失败", Err: err}
	}
	return result, nil
}

func (m *Manager) OpenSession(ctx context.Context, userID, connectionID string, input ConnectionInput) (Session, error) {
	if m == nil || !featureStatus().Available {
		return Session{}, ErrUnavailable
	}
	if err := ValidateConnectionInput(&input); err != nil {
		return Session{}, err
	}
	result, err := m.TestConnection(ctx, userID, input)
	if err != nil {
		return Session{}, err
	}
	if !result.OK {
		return Session{}, &ConnectionError{Code: result.ErrorCode, Message: result.Message, Stage: result.FailedStage}
	}

	now := time.Now()
	session := Session{
		ID:              uuid.NewString(),
		ConnectionID:    connectionID,
		Driver:          input.Driver,
		ServerVersion:   result.ServerVersion,
		CurrentDatabase: input.Database,
		ExpiresAt:       now.Add(DefaultSessionTTL),
		Capabilities:    capabilitiesFor(input.Driver),
	}
	input.ConnectionID = connectionID
	record := &sessionRecord{session: session, userID: userID, connectionID: connectionID, input: input, lastActivity: now}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return Session{}, ErrUnavailable
	}
	m.cleanupLocked(now)
	active := 0
	for _, existing := range m.sessions {
		if existing.userID == userID {
			active++
		}
	}
	if active >= MaxSessionsPerUser {
		return Session{}, ErrSessionLimit
	}
	m.sessions[session.ID] = record
	return session, nil
}

func (m *Manager) ListDatabases(ctx context.Context, userID, sessionID string) ([]string, error) {
	if m == nil || !featureStatus().Available {
		return nil, ErrUnavailable
	}
	record, err := m.session(userID, sessionID)
	if err != nil {
		return nil, err
	}
	listCtx, cancel := ContextWithProbeTimeout(ctx)
	defer cancel()
	values, err := m.listDatabases(listCtx, userID, record.input)
	if err != nil {
		return nil, err
	}
	return values, nil
}

func (m *Manager) ListObjects(ctx context.Context, userID, sessionID, databaseName, schema string, types []string, query string) (ObjectList, error) {
	if m == nil || !featureStatus().Available {
		return ObjectList{}, ErrUnavailable
	}
	record, err := m.session(userID, sessionID)
	if err != nil {
		return ObjectList{}, err
	}
	databaseName = strings.TrimSpace(databaseName)
	schema = strings.TrimSpace(schema)
	query = strings.TrimSpace(query)
	if databaseName == "" || len(databaseName) > 255 {
		return ObjectList{}, fmt.Errorf("%w: 必须指定要浏览的数据库", ErrInvalidInput)
	}
	normalizedTypes, err := normalizeObjectTypes(types)
	if err != nil {
		return ObjectList{}, err
	}
	input := record.input
	input.Database = databaseName
	listCtx, cancel := ContextWithProbeTimeout(ctx)
	defer cancel()
	items, err := m.runListObjects(listCtx, userID, input, schema, normalizedTypes, query)
	if err != nil {
		return ObjectList{}, err
	}
	return ObjectList{
		Database:        databaseName,
		Schema:          schema,
		CatalogRevision: objectCatalogRevision(items),
		Items:           items,
	}, nil
}

func (m *Manager) DescribeTable(ctx context.Context, userID, sessionID, databaseName, schema, table string) (TableInfo, error) {
	if m == nil || !featureStatus().Available {
		return TableInfo{}, ErrUnavailable
	}
	record, err := m.session(userID, sessionID)
	if err != nil {
		return TableInfo{}, err
	}
	databaseName = strings.TrimSpace(databaseName)
	schema = strings.TrimSpace(schema)
	table = strings.TrimSpace(table)
	if databaseName == "" || len(databaseName) > 255 {
		return TableInfo{}, fmt.Errorf("%w: 必须指定数据库", ErrInvalidInput)
	}
	if table == "" || len(table) > 255 || strings.ContainsRune(table, '\x00') {
		return TableInfo{}, fmt.Errorf("%w: 表名无效", ErrInvalidInput)
	}
	input := record.input
	input.Database = databaseName
	describeCtx, cancel := ContextWithProbeTimeout(ctx)
	defer cancel()
	info, err := m.runDescribeTable(describeCtx, userID, input, schema, table)
	if err != nil {
		return TableInfo{}, err
	}
	info.Database = databaseName
	info.Table = table
	info.Revision = tableCatalogRevision(info)
	return info, nil
}

func (m *Manager) QueryRows(ctx context.Context, userID, sessionID string, request QueryRowsRequest) (QueryRowsResult, error) {
	if m == nil || !featureStatus().Available {
		return QueryRowsResult{}, ErrUnavailable
	}
	request.Object.Database = strings.TrimSpace(request.Object.Database)
	request.Object.Schema = strings.TrimSpace(request.Object.Schema)
	request.Object.Table = strings.TrimSpace(request.Object.Table)
	if request.Object.Database == "" || request.Object.Table == "" {
		return QueryRowsResult{}, fmt.Errorf("%w: 必须指定数据库和表", ErrInvalidInput)
	}
	info, err := m.DescribeTable(ctx, userID, sessionID, request.Object.Database, request.Object.Schema, request.Object.Table)
	if err != nil {
		return QueryRowsResult{}, err
	}
	if request.ExpectedRevision != "" && request.ExpectedRevision != info.Revision {
		return QueryRowsResult{}, fmt.Errorf("%w: 表结构已变化，请刷新后重试", ErrSchemaConflict)
	}
	if err = normalizeQueryRowsRequest(info, &request); err != nil {
		return QueryRowsResult{}, err
	}
	record, err := m.session(userID, sessionID)
	if err != nil {
		return QueryRowsResult{}, err
	}
	input := record.input
	input.Database = request.Object.Database
	queryCtx, cancel := context.WithTimeout(ctx, queryRowsTimeout)
	defer cancel()
	started := time.Now()
	data, err := m.runQueryRows(queryCtx, userID, input, info, request)
	if err != nil {
		return QueryRowsResult{}, err
	}
	return QueryRowsResult{
		Columns:       info.Columns,
		Rows:          data.Rows,
		RowKeys:       data.RowKeys,
		RowVersions:   data.RowVersions,
		Page:          PageInfo{Number: request.Page.Number, Size: request.Page.Size, Returned: len(data.Rows), HasMore: data.HasMore, Total: data.Total},
		TableRevision: info.Revision,
		DurationMS:    time.Since(started).Milliseconds(),
		Truncated:     data.Truncated,
	}, nil
}

func (m *Manager) InsertRows(ctx context.Context, userID, sessionID string, request RowMutationRequest) (RowMutationResult, error) {
	return m.mutateRows(ctx, userID, sessionID, mutationInsert, request)
}

func (m *Manager) PreviewInsertRows(ctx context.Context, userID, sessionID string, request RowMutationRequest) (RowMutationPreview, error) {
	if m == nil || !featureStatus().Available {
		return RowMutationPreview{}, ErrUnavailable
	}
	request.Object.Database = strings.TrimSpace(request.Object.Database)
	request.Object.Schema = strings.TrimSpace(request.Object.Schema)
	request.Object.Table = strings.TrimSpace(request.Object.Table)
	if request.Object.Database == "" || request.Object.Table == "" {
		return RowMutationPreview{}, fmt.Errorf("%w: 必须指定数据库和表", ErrInvalidInput)
	}
	record, err := m.session(userID, sessionID)
	if err != nil {
		return RowMutationPreview{}, err
	}
	if !record.input.ReadWrite {
		return RowMutationPreview{}, ErrReadOnly
	}
	info, err := m.DescribeTable(ctx, userID, sessionID, request.Object.Database, request.Object.Schema, request.Object.Table)
	if err != nil {
		return RowMutationPreview{}, err
	}
	if request.ExpectedRevision != info.Revision {
		return RowMutationPreview{}, fmt.Errorf("%w: 表结构已变化，请刷新后重试", ErrSchemaConflict)
	}
	if err = normalizeRowMutationRequest(mutationInsert, info, &request); err != nil {
		return RowMutationPreview{}, err
	}
	preview, err := buildInsertMutationPreview(record.input.Driver, info, request.Rows)
	if err != nil {
		return RowMutationPreview{}, err
	}
	preview.TableRevision = info.Revision
	preview.MutationDigest = rowMutationDigest(mutationInsert, request, preview.Statements)
	return preview, nil
}

func (m *Manager) UpdateRows(ctx context.Context, userID, sessionID string, request RowMutationRequest) (RowMutationResult, error) {
	return m.mutateRows(ctx, userID, sessionID, mutationUpdate, request)
}

func (m *Manager) PreviewUpdateRows(ctx context.Context, userID, sessionID string, request RowMutationRequest) (RowMutationPreview, error) {
	if m == nil || !featureStatus().Available {
		return RowMutationPreview{}, ErrUnavailable
	}
	request.Object.Database = strings.TrimSpace(request.Object.Database)
	request.Object.Schema = strings.TrimSpace(request.Object.Schema)
	request.Object.Table = strings.TrimSpace(request.Object.Table)
	if request.Object.Database == "" || request.Object.Table == "" {
		return RowMutationPreview{}, fmt.Errorf("%w: 必须指定数据库和表", ErrInvalidInput)
	}
	record, err := m.session(userID, sessionID)
	if err != nil {
		return RowMutationPreview{}, err
	}
	if !record.input.ReadWrite {
		return RowMutationPreview{}, ErrReadOnly
	}
	info, err := m.DescribeTable(ctx, userID, sessionID, request.Object.Database, request.Object.Schema, request.Object.Table)
	if err != nil {
		return RowMutationPreview{}, err
	}
	if request.ExpectedRevision != info.Revision {
		return RowMutationPreview{}, fmt.Errorf("%w: 表结构已变化，请刷新后重试", ErrSchemaConflict)
	}
	if err = normalizeRowMutationRequest(mutationUpdate, info, &request); err != nil {
		return RowMutationPreview{}, err
	}
	preview, err := buildUpdateMutationPreview(record.input.Driver, info, request.Rows)
	if err != nil {
		return RowMutationPreview{}, err
	}
	preview.TableRevision = info.Revision
	preview.MutationDigest = rowMutationDigest(mutationUpdate, request, preview.Statements)
	return preview, nil
}

func (m *Manager) MutateRowBatch(ctx context.Context, userID, sessionID string, request RowBatchMutationRequest) (RowMutationResult, error) {
	if m == nil || !featureStatus().Available {
		return RowMutationResult{}, ErrUnavailable
	}
	request.Object.Database = strings.TrimSpace(request.Object.Database)
	request.Object.Schema = strings.TrimSpace(request.Object.Schema)
	request.Object.Table = strings.TrimSpace(request.Object.Table)
	if request.Object.Database == "" || request.Object.Table == "" {
		return RowMutationResult{}, fmt.Errorf("%w: 必须指定数据库和表", ErrInvalidInput)
	}
	record, err := m.session(userID, sessionID)
	if err != nil {
		return RowMutationResult{}, err
	}
	if !record.input.ReadWrite {
		return RowMutationResult{}, ErrReadOnly
	}
	info, err := m.DescribeTable(ctx, userID, sessionID, request.Object.Database, request.Object.Schema, request.Object.Table)
	if err != nil {
		return RowMutationResult{}, err
	}
	if request.ExpectedRevision != info.Revision {
		return RowMutationResult{}, fmt.Errorf("%w: 表结构已变化，请刷新后重试", ErrSchemaConflict)
	}
	if err = normalizeRowBatchMutationRequest(info, &request); err != nil {
		return RowMutationResult{}, err
	}
	preview, err := buildBatchMutationPreview(record.input.Driver, info, request)
	if err != nil {
		return RowMutationResult{}, err
	}
	if err = verifyBatchMutationDigest(request, preview.Statements); err != nil {
		return RowMutationResult{}, err
	}
	input := record.input
	input.Database = request.Object.Database
	mutationCtx, cancel := context.WithTimeout(ctx, queryRowsTimeout)
	defer cancel()
	affected, err := m.runBatchMutateRows(mutationCtx, userID, input, info, request)
	if err != nil {
		return RowMutationResult{}, err
	}
	return RowMutationResult{AffectedRows: affected, TableRevision: info.Revision}, nil
}

func (m *Manager) PreviewRowBatch(ctx context.Context, userID, sessionID string, request RowBatchMutationRequest) (RowMutationPreview, error) {
	if m == nil || !featureStatus().Available {
		return RowMutationPreview{}, ErrUnavailable
	}
	request.Object.Database = strings.TrimSpace(request.Object.Database)
	request.Object.Schema = strings.TrimSpace(request.Object.Schema)
	request.Object.Table = strings.TrimSpace(request.Object.Table)
	if request.Object.Database == "" || request.Object.Table == "" {
		return RowMutationPreview{}, fmt.Errorf("%w: 必须指定数据库和表", ErrInvalidInput)
	}
	record, err := m.session(userID, sessionID)
	if err != nil {
		return RowMutationPreview{}, err
	}
	if !record.input.ReadWrite {
		return RowMutationPreview{}, ErrReadOnly
	}
	info, err := m.DescribeTable(ctx, userID, sessionID, request.Object.Database, request.Object.Schema, request.Object.Table)
	if err != nil {
		return RowMutationPreview{}, err
	}
	if request.ExpectedRevision != info.Revision {
		return RowMutationPreview{}, fmt.Errorf("%w: 表结构已变化，请刷新后重试", ErrSchemaConflict)
	}
	if err = normalizeRowBatchMutationRequest(info, &request); err != nil {
		return RowMutationPreview{}, err
	}
	preview, err := buildBatchMutationPreview(record.input.Driver, info, request)
	if err != nil {
		return RowMutationPreview{}, err
	}
	preview.TableRevision = info.Revision
	preview.MutationDigest = batchMutationDigest(request, preview.Statements)
	return preview, nil
}

func (m *Manager) DeleteRows(ctx context.Context, userID, sessionID string, request RowMutationRequest) (RowMutationResult, error) {
	return m.mutateRows(ctx, userID, sessionID, mutationDelete, request)
}

func (m *Manager) ExecuteSQL(ctx context.Context, userID, sessionID string, request SQLRequest) (SQLResult, error) {
	if m == nil || !featureStatus().Available {
		return SQLResult{}, ErrUnavailable
	}
	if err := normalizeSQLRequest(&request); err != nil {
		return SQLResult{}, err
	}
	record, err := m.session(userID, sessionID)
	if err != nil {
		return SQLResult{}, err
	}
	command := firstSQLKeyword(request.SQL)
	if command == "" {
		return SQLResult{}, fmt.Errorf("%w: 无法识别 SQL 命令", ErrInvalidInput)
	}
	requiresConfirmation := !isReadOnlySQLCommand(command) || command == "WITH" || explainAnalyzeSQL(request.SQL)
	if !record.input.ReadWrite {
		if !isReadOnlySQLCommand(command) && command != "WITH" {
			return SQLResult{}, ErrReadOnly
		}
	} else if requiresConfirmation && !request.ConfirmWrite {
		return SQLResult{}, ErrWriteConfirmation
	}
	input := record.input
	input.Database = request.Database
	queryCtx, cancel := context.WithTimeout(ctx, time.Duration(request.TimeoutMS)*time.Millisecond)
	defer cancel()
	started := time.Now()
	result, err := m.runSQL(queryCtx, userID, input, request, !record.input.ReadWrite)
	if err != nil {
		return SQLResult{}, err
	}
	result.RequestID = uuid.NewString()
	result.Database = request.Database
	result.ReadOnly = !record.input.ReadWrite
	result.TotalDurationMS = time.Since(started).Milliseconds()
	return result, nil
}

func (m *Manager) PreviewSchemaChange(ctx context.Context, userID, sessionID string, request SchemaChangeRequest) (SchemaPreview, error) {
	if m == nil || !featureStatus().Available {
		return SchemaPreview{}, ErrUnavailable
	}
	record, err := m.session(userID, sessionID)
	if err != nil {
		return SchemaPreview{}, err
	}
	if !record.input.ReadWrite {
		return SchemaPreview{}, ErrReadOnly
	}
	var info TableInfo
	if schemaChangeKind(request) == "create_table" {
		request.Object.Database = strings.TrimSpace(request.Object.Database)
		request.Object.Schema = strings.TrimSpace(request.Object.Schema)
		request.Object.Table = strings.TrimSpace(request.Object.Table)
		if request.ExpectedRevision != "" {
			return SchemaPreview{}, fmt.Errorf("%w: 创建表不应携带旧 revision", ErrInvalidInput)
		}
		if request.Object.Schema == "" && record.input.Driver == "postgres" {
			request.Object.Schema = "public"
		}
		if request.Object.Schema == "" {
			request.Object.Schema = request.Object.Database
		}
		info = TableInfo{Database: request.Object.Database, Schema: request.Object.Schema, Table: request.Object.Table, Columns: []ColumnInfo{}, Indexes: []IndexInfo{}, ForeignKeys: []ForeignKeyInfo{}}
		if _, existsErr := m.DescribeTable(ctx, userID, sessionID, request.Object.Database, request.Object.Schema, request.Object.Table); existsErr == nil {
			return SchemaPreview{}, fmt.Errorf("%w: 同名表已存在", ErrSchemaConflict)
		} else if !databaseObjectNotFound(existsErr) {
			return SchemaPreview{}, existsErr
		}
	} else {
		info, err = m.DescribeTable(ctx, userID, sessionID, request.Object.Database, request.Object.Schema, request.Object.Table)
		if err != nil {
			return SchemaPreview{}, err
		}
	}
	if err = normalizeSchemaChange(info, &request); err != nil {
		return SchemaPreview{}, err
	}
	if err = m.validateSchemaReferences(ctx, userID, sessionID, request); err != nil {
		return SchemaPreview{}, err
	}
	statements, transactionMode, warnings, err := buildSchemaPlan(record.input.Driver, info, request)
	if err != nil {
		return SchemaPreview{}, err
	}
	digest, err := schemaChangeDigest(request, statements)
	if err != nil {
		return SchemaPreview{}, err
	}
	requiresDestructive := false
	for _, statement := range statements {
		if statement.Risk == "high" {
			requiresDestructive = true
			break
		}
	}
	preview := SchemaPreview{
		PreviewID:                       uuid.NewString(),
		ChangeDigest:                    digest,
		TableRevision:                   info.Revision,
		TransactionMode:                 transactionMode,
		Statements:                      statements,
		Warnings:                        warnings,
		RequiresDestructiveConfirmation: requiresDestructive,
		ExpiresAt:                       time.Now().Add(5 * time.Minute),
	}
	input := record.input
	input.Database = request.Object.Database
	m.mu.Lock()
	m.cleanupLocked(time.Now())
	if m.closed {
		m.mu.Unlock()
		return SchemaPreview{}, ErrUnavailable
	}
	if len(m.previews) >= 256 {
		m.mu.Unlock()
		return SchemaPreview{}, fmt.Errorf("%w: 待确认的 DDL 预览过多", ErrLimitExceeded)
	}
	m.previews[preview.PreviewID] = &schemaPreviewRecord{userID: userID, sessionID: sessionID, preview: preview, change: request, info: info, input: input}
	m.mu.Unlock()
	return preview, nil
}

func (m *Manager) validateSchemaReferences(ctx context.Context, userID, sessionID string, request SchemaChangeRequest) error {
	for _, operation := range request.Operations {
		var foreignKeys []*ForeignKeyDefinition
		var localColumns map[string]ColumnInfo
		if operation.Kind == "add_foreign_key" && operation.ForeignKey != nil {
			foreignKeys = append(foreignKeys, operation.ForeignKey)
		}
		if operation.Kind == "create_table" {
			for index := range operation.ForeignKeys {
				foreignKeys = append(foreignKeys, &operation.ForeignKeys[index])
			}
			localColumns = make(map[string]ColumnInfo, len(operation.Columns))
			for _, column := range operation.Columns {
				typeClass, _ := classifyDatabaseType(column.DataType)
				localColumns[column.Name] = ColumnInfo{Name: column.Name, DataType: column.DataType, TypeClass: typeClass, Nullable: column.Nullable}
			}
		}
		if len(foreignKeys) == 0 {
			continue
		}
		if localColumns == nil {
			local, err := m.DescribeTable(ctx, userID, sessionID, request.Object.Database, request.Object.Schema, request.Object.Table)
			if err != nil {
				return err
			}
			localColumns = make(map[string]ColumnInfo, len(local.Columns))
			for _, column := range local.Columns {
				localColumns[column.Name] = column
			}
		}
		for _, foreignKey := range foreignKeys {
			databaseName := foreignKey.ReferencedDatabase
			if databaseName == "" {
				databaseName = request.Object.Database
			}
			if databaseName != request.Object.Database {
				return fmt.Errorf("%w: 首版不支持跨数据库外键", ErrInvalidInput)
			}
			referencedColumns := make(map[string]ColumnInfo)
			if operation.Kind == "create_table" && foreignKey.ReferencedTable == request.Object.Table {
				referencedColumns = localColumns
			} else {
				referenced, err := m.DescribeTable(ctx, userID, sessionID, databaseName, foreignKey.ReferencedSchema, foreignKey.ReferencedTable)
				if err != nil {
					return err
				}
				for _, column := range referenced.Columns {
					referencedColumns[column.Name] = column
				}
			}
			for index, localName := range foreignKey.Columns {
				localColumn, ok := localColumns[localName]
				if !ok {
					return fmt.Errorf("%w: 外键本地字段不存在", ErrInvalidInput)
				}
				referencedColumn, ok := referencedColumns[foreignKey.ReferencedColumns[index]]
				if !ok {
					return fmt.Errorf("%w: 被引用字段不存在", ErrInvalidInput)
				}
				if !compatibleForeignKeyTypes(localColumn.TypeClass, referencedColumn.TypeClass) {
					return fmt.Errorf("%w: 外键字段类型不兼容", ErrInvalidInput)
				}
			}
		}
	}
	return nil
}

func compatibleForeignKeyTypes(local, referenced string) bool {
	if local == referenced {
		return true
	}
	numeric := map[string]bool{"integer": true, "decimal": true, "float": true}
	return numeric[local] && numeric[referenced]
}

func (m *Manager) ApplySchemaChange(ctx context.Context, userID, sessionID string, request SchemaApplyRequest) (SchemaApplyResult, error) {
	if m == nil || !featureStatus().Available {
		return SchemaApplyResult{}, ErrUnavailable
	}
	record, err := m.session(userID, sessionID)
	if err != nil {
		return SchemaApplyResult{}, err
	}
	if !record.input.ReadWrite {
		return SchemaApplyResult{}, ErrReadOnly
	}
	m.mu.Lock()
	m.cleanupLocked(time.Now())
	previewRecord := m.previews[strings.TrimSpace(request.PreviewID)]
	if previewRecord == nil || previewRecord.userID != userID || previewRecord.sessionID != sessionID {
		m.mu.Unlock()
		return SchemaApplyResult{}, ErrSchemaPreviewExpired
	}
	if previewRecord.preview.ChangeDigest != strings.TrimSpace(request.ChangeDigest) {
		m.mu.Unlock()
		return SchemaApplyResult{}, fmt.Errorf("%w: DDL 摘要不一致，请重新预览", ErrSchemaConflict)
	}
	if previewRecord.preview.RequiresDestructiveConfirmation && !request.ConfirmDestructive {
		m.mu.Unlock()
		return SchemaApplyResult{}, ErrDestructiveConfirmation
	}
	delete(m.previews, previewRecord.preview.PreviewID)
	m.mu.Unlock()

	changeKind := schemaChangeKind(previewRecord.change)
	switch changeKind {
	case "create_table":
		if _, existsErr := m.DescribeTable(ctx, userID, sessionID, previewRecord.change.Object.Database, previewRecord.change.Object.Schema, previewRecord.change.Object.Table); existsErr == nil {
			return SchemaApplyResult{}, fmt.Errorf("%w: 同名表已存在，请重新预览", ErrSchemaConflict)
		} else if !databaseObjectNotFound(existsErr) {
			return SchemaApplyResult{}, existsErr
		}
	case "drop_table":
		current, describeErr := m.DescribeTable(ctx, userID, sessionID, previewRecord.change.Object.Database, previewRecord.change.Object.Schema, previewRecord.change.Object.Table)
		if describeErr != nil {
			return SchemaApplyResult{}, describeErr
		}
		if current.Revision != previewRecord.preview.TableRevision {
			return SchemaApplyResult{}, fmt.Errorf("%w: 表结构已变化，请重新预览", ErrSchemaConflict)
		}
	default:
		current, describeErr := m.DescribeTable(ctx, userID, sessionID, previewRecord.change.Object.Database, previewRecord.change.Object.Schema, previewRecord.change.Object.Table)
		if describeErr != nil {
			return SchemaApplyResult{}, describeErr
		}
		if current.Revision != previewRecord.preview.TableRevision {
			return SchemaApplyResult{}, fmt.Errorf("%w: 表结构已变化，请重新预览", ErrSchemaConflict)
		}
	}
	applyCtx, cancel := context.WithTimeout(ctx, queryRowsTimeout)
	defer cancel()
	result, err := m.runApplySchema(applyCtx, userID, previewRecord.input, record.input.Driver, previewRecord.info, previewRecord.preview)
	if err != nil {
		return SchemaApplyResult{}, err
	}
	if changeKind != "drop_table" {
		if fresh, describeErr := m.DescribeTable(ctx, userID, sessionID, previewRecord.change.Object.Database, previewRecord.change.Object.Schema, previewRecord.change.Object.Table); describeErr == nil {
			result.TableRevision = fresh.Revision
		}
	}
	return result, nil
}

func schemaChangeKind(request SchemaChangeRequest) string {
	if len(request.Operations) == 1 {
		return strings.ToLower(strings.TrimSpace(request.Operations[0].Kind))
	}
	return "alter_table"
}

func databaseObjectNotFound(err error) bool {
	var connectionErr *ConnectionError
	return errors.As(err, &connectionErr) && connectionErr.Code == "database_object_not_found"
}

func schemaChangeDigest(request SchemaChangeRequest, statements []DDLStatement) (string, error) {
	raw, err := json.Marshal(struct {
		Change     SchemaChangeRequest `json:"change"`
		Statements []DDLStatement      `json:"statements"`
	}{Change: request, Statements: statements})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return fmt.Sprintf("sha256:%x", sum), nil
}

func (m *Manager) runApplySchema(ctx context.Context, userID string, input ConnectionInput, driver string, info TableInfo, preview SchemaPreview) (SchemaApplyResult, error) {
	return m.applySchemaPlan(ctx, userID, input, driver, info, preview)
}

func explainAnalyzeSQL(sql string) bool {
	command := firstSQLKeyword(sql)
	if command != "EXPLAIN" {
		return false
	}
	upper := strings.ToUpper(sql)
	return strings.Contains(upper, " ANALYZE ") || strings.Contains(upper, " ANALYSE ")
}

func (m *Manager) mutateRows(ctx context.Context, userID, sessionID string, kind mutationKind, request RowMutationRequest) (RowMutationResult, error) {
	if m == nil || !featureStatus().Available {
		return RowMutationResult{}, ErrUnavailable
	}
	request.Object.Database = strings.TrimSpace(request.Object.Database)
	request.Object.Schema = strings.TrimSpace(request.Object.Schema)
	request.Object.Table = strings.TrimSpace(request.Object.Table)
	if request.Object.Database == "" || request.Object.Table == "" {
		return RowMutationResult{}, fmt.Errorf("%w: 必须指定数据库和表", ErrInvalidInput)
	}
	record, err := m.session(userID, sessionID)
	if err != nil {
		return RowMutationResult{}, err
	}
	if !record.input.ReadWrite {
		return RowMutationResult{}, ErrReadOnly
	}
	info, err := m.DescribeTable(ctx, userID, sessionID, request.Object.Database, request.Object.Schema, request.Object.Table)
	if err != nil {
		return RowMutationResult{}, err
	}
	if request.ExpectedRevision != info.Revision {
		return RowMutationResult{}, fmt.Errorf("%w: 表结构已变化，请刷新后重试", ErrSchemaConflict)
	}
	if err = normalizeRowMutationRequest(kind, info, &request); err != nil {
		return RowMutationResult{}, err
	}
	if kind == mutationInsert || kind == mutationUpdate {
		var preview RowMutationPreview
		if kind == mutationInsert {
			preview, err = buildInsertMutationPreview(record.input.Driver, info, request.Rows)
		} else {
			preview, err = buildUpdateMutationPreview(record.input.Driver, info, request.Rows)
		}
		if err != nil {
			return RowMutationResult{}, err
		}
		if err = verifyRowMutationDigest(kind, request, preview.Statements); err != nil {
			return RowMutationResult{}, err
		}
	}
	input := record.input
	input.Database = request.Object.Database
	mutationCtx, cancel := context.WithTimeout(ctx, queryRowsTimeout)
	defer cancel()
	affected, err := m.runMutateRows(mutationCtx, userID, input, kind, info, request)
	if err != nil {
		return RowMutationResult{}, err
	}
	return RowMutationResult{AffectedRows: affected, TableRevision: info.Revision}, nil
}

func (m *Manager) SessionStatus(userID, sessionID string) (SessionStatus, error) {
	record, err := m.session(userID, sessionID)
	if err != nil {
		return SessionStatus{}, err
	}
	return SessionStatus{
		ID:              record.session.ID,
		ConnectionID:    record.connectionID,
		Driver:          record.session.Driver,
		CurrentDatabase: record.session.CurrentDatabase,
		State:           "ready",
		LastActivityAt:  record.lastActivity,
		ExpiresAt:       record.session.ExpiresAt,
	}, nil
}

func (m *Manager) DeleteSession(userID, sessionID string) bool {
	if m == nil {
		return false
	}
	m.mu.Lock()
	record := m.sessions[sessionID]
	if record == nil || record.userID != userID {
		m.mu.Unlock()
		return false
	}
	delete(m.sessions, sessionID)
	record.input.Password = ""
	for id, preview := range m.previews {
		if preview.userID == userID && preview.sessionID == sessionID {
			delete(m.previews, id)
		}
	}
	m.mu.Unlock()
	return true
}

func (m *Manager) CloseUser(userID string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	for id, record := range m.sessions {
		if record.userID == userID {
			record.input.Password = ""
			delete(m.sessions, id)
		}
	}
	for id, record := range m.previews {
		if record.userID == userID {
			delete(m.previews, id)
		}
	}
	m.mu.Unlock()
}

func (m *Manager) CloseConnection(userID, connectionID string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	for id, record := range m.sessions {
		if record.userID == userID && record.connectionID == connectionID {
			record.input.Password = ""
			delete(m.sessions, id)
		}
	}
	for id, record := range m.previews {
		if record.userID == userID && record.input.ConnectionID == connectionID {
			delete(m.previews, id)
		}
	}
	m.mu.Unlock()
}

func (m *Manager) Close() {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.closed = true
	for id, record := range m.sessions {
		record.input.Password = ""
		delete(m.sessions, id)
	}
	for id := range m.previews {
		delete(m.previews, id)
	}
	m.mu.Unlock()
}

func (m *Manager) session(userID, sessionID string) (sessionRecord, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cleanupLocked(time.Now())
	record := m.sessions[sessionID]
	if record == nil || record.userID != userID {
		return sessionRecord{}, ErrSessionNotFound
	}
	record.lastActivity = time.Now()
	return *record, nil
}

func (m *Manager) cleanupLocked(now time.Time) {
	for id, record := range m.sessions {
		if !record.session.ExpiresAt.After(now) {
			record.input.Password = ""
			delete(m.sessions, id)
		}
	}
	for id, record := range m.previews {
		if !record.preview.ExpiresAt.After(now) {
			delete(m.previews, id)
		}
	}
}

func (m *Manager) probeConnection(ctx context.Context, userID string, input ConnectionInput) (TestResult, error) {
	return m.runProbe(ctx, userID, input)
}

func (m *Manager) listDatabases(ctx context.Context, userID string, input ConnectionInput) ([]string, error) {
	return m.runListDatabases(ctx, userID, input)
}

func normalizeObjectTypes(values []string) ([]string, error) {
	allowed := map[string]bool{"table": true, "view": true, "function": true, "procedure": true, "materialized_view": true}
	if len(values) == 0 {
		values = []string{"table", "view", "function", "procedure", "materialized_view"}
	}
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.ToLower(strings.TrimSpace(value))
		if value == "" || seen[value] {
			continue
		}
		if !allowed[value] {
			return nil, fmt.Errorf("%w: 数据库对象类型无效", ErrInvalidInput)
		}
		seen[value] = true
		out = append(out, value)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: 至少选择一种数据库对象类型", ErrInvalidInput)
	}
	return out, nil
}

func objectCatalogRevision(items []ObjectInfo) string {
	hash := sha256.New()
	for _, item := range items {
		_, _ = hash.Write([]byte(item.Type))
		_, _ = hash.Write([]byte{0})
		_, _ = hash.Write([]byte(item.Schema))
		_, _ = hash.Write([]byte{0})
		_, _ = hash.Write([]byte(item.Name))
		_, _ = hash.Write([]byte{0})
	}
	return fmt.Sprintf("sha256:%x", hash.Sum(nil))
}

func tableCatalogRevision(info TableInfo) string {
	info.Revision = ""
	raw, _ := json.Marshal(info)
	sum := sha256.Sum256(raw)
	return fmt.Sprintf("sha256:%x", sum)
}

func featureDependencyError() error {
	return fmt.Errorf("%w: 当前服务端未安装数据库工作台组件", ErrUnavailable)
}
