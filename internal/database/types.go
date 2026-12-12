package database

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"
)

const (
	ContractVersion     = 1
	MinimumWebContract  = 1
	DefaultSessionTTL   = 2 * time.Hour
	MaxSessionsPerUser  = 8
	defaultProbeTimeout = 25 * time.Second
)

var (
	ErrUnavailable             = errors.New("database component is unavailable")
	ErrInvalidInput            = errors.New("invalid database connection input")
	ErrSessionLimit            = errors.New("database session limit reached")
	ErrSessionNotFound         = errors.New("database session not found")
	ErrSchemaConflict          = errors.New("database schema revision conflict")
	ErrObjectNotFound          = errors.New("database object not found")
	ErrLimitExceeded           = errors.New("database limit exceeded")
	ErrReadOnly                = errors.New("database connection is read-only")
	ErrRowConflict             = errors.New("database row version conflict")
	ErrWriteConfirmation       = errors.New("write confirmation required")
	ErrMutationPreviewRequired = errors.New("database mutation preview digest required")
	ErrSchemaPreviewExpired    = errors.New("database schema preview expired")
	ErrDestructiveConfirmation = errors.New("destructive schema confirmation required")
)

type DriverInfo struct {
	Name           string `json:"name"`
	Family         string `json:"family"`
	AdapterVersion string `json:"adapter_version"`
}

type Capabilities struct {
	MultipleDatabases bool `json:"multiple_databases"`
	Schemas           bool `json:"schemas"`
	Views             bool `json:"views"`
	Routines          bool `json:"routines"`
	Transactions      bool `json:"transactions"`
	EditableData      bool `json:"editable_data"`
	AlterColumns      bool `json:"alter_columns"`
	CreateIndexes     bool `json:"create_indexes"`
	CreateForeignKeys bool `json:"create_foreign_keys"`
}

type Status struct {
	Available          bool         `json:"available"`
	ContractVersion    int          `json:"contract_version"`
	MinimumWebContract int          `json:"minimum_web_contract"`
	BuildTag           string       `json:"build_tag"`
	Version            string       `json:"version,omitempty"`
	Drivers            []DriverInfo `json:"drivers"`
	Reason             string       `json:"reason,omitempty"`
	ActiveSessions     int          `json:"active_sessions"`
}

type TLSOptions struct {
	CA         string `json:"ca,omitempty"`
	ServerName string `json:"server_name,omitempty"`
}

type DriverOptions struct {
	MaintenanceDatabase string     `json:"maintenance_database,omitempty"`
	Charset             string     `json:"charset,omitempty"`
	TimeZone            string     `json:"time_zone,omitempty"`
	TLS                 TLSOptions `json:"tls,omitempty"`
}

type ConnectionInput struct {
	ConnectionID string        `json:"-"`
	HostID       string        `json:"host_id"`
	Driver       string        `json:"driver"`
	Host         string        `json:"db_host"`
	Port         int           `json:"db_port"`
	Database     string        `json:"database_name"`
	Username     string        `json:"username"`
	Password     string        `json:"-"`
	TLSMode      string        `json:"tls_mode"`
	ReadWrite    bool          `json:"read_write"`
	Options      DriverOptions `json:"options"`
}

type TestStage struct {
	Name      string `json:"name"`
	Status    string `json:"status"`
	ElapsedMS int64  `json:"elapsed_ms"`
	Message   string `json:"message,omitempty"`
}

type TestResult struct {
	OK            bool        `json:"ok"`
	FailedStage   string      `json:"failed_stage,omitempty"`
	ErrorCode     string      `json:"error_code,omitempty"`
	Message       string      `json:"message,omitempty"`
	Stages        []TestStage `json:"stages"`
	ServerVersion string      `json:"server_version,omitempty"`
}

type Session struct {
	ID              string       `json:"session_id"`
	ConnectionID    string       `json:"connection_id"`
	Driver          string       `json:"driver"`
	ServerVersion   string       `json:"server_version,omitempty"`
	CurrentDatabase string       `json:"current_database"`
	ExpiresAt       time.Time    `json:"expires_at"`
	Capabilities    Capabilities `json:"capabilities"`
}

type SessionStatus struct {
	ID              string    `json:"session_id"`
	ConnectionID    string    `json:"connection_id"`
	Driver          string    `json:"driver"`
	CurrentDatabase string    `json:"current_database"`
	State           string    `json:"state"`
	LastActivityAt  time.Time `json:"last_activity_at"`
	ExpiresAt       time.Time `json:"expires_at"`
}

type ObjectInfo struct {
	Name        string `json:"name"`
	Schema      string `json:"schema,omitempty"`
	Type        string `json:"type"`
	RowEstimate int64  `json:"row_estimate,omitempty"`
}

type ObjectList struct {
	Database        string       `json:"database"`
	Schema          string       `json:"schema,omitempty"`
	CatalogRevision string       `json:"catalog_revision"`
	Items           []ObjectInfo `json:"items"`
}

type ColumnInfo struct {
	Position      int     `json:"position"`
	Name          string  `json:"name"`
	DataType      string  `json:"data_type"`
	TypeClass     string  `json:"type_class"`
	Nullable      bool    `json:"nullable"`
	Default       *string `json:"default"`
	PrimaryKey    bool    `json:"primary_key"`
	AutoIncrement bool    `json:"auto_increment"`
	Generated     bool    `json:"generated"`
	Comment       string  `json:"comment,omitempty"`
	Charset       string  `json:"charset,omitempty"`
	Collation     string  `json:"collation,omitempty"`
	Binary        bool    `json:"binary"`
}

type IndexInfo struct {
	Name    string   `json:"name"`
	Unique  bool     `json:"unique"`
	Primary bool     `json:"primary"`
	Method  string   `json:"method,omitempty"`
	Columns []string `json:"columns"`
}

type ForeignKeyInfo struct {
	Name              string   `json:"name"`
	Columns           []string `json:"columns"`
	ReferencedSchema  string   `json:"referenced_schema,omitempty"`
	ReferencedTable   string   `json:"referenced_table"`
	ReferencedColumns []string `json:"referenced_columns"`
	OnUpdate          string   `json:"on_update,omitempty"`
	OnDelete          string   `json:"on_delete,omitempty"`
}

type TableOptions struct {
	Engine    string `json:"engine,omitempty"`
	Charset   string `json:"charset,omitempty"`
	Collation string `json:"collation,omitempty"`
	Comment   string `json:"comment,omitempty"`
}

type TableInfo struct {
	Database    string           `json:"database"`
	Schema      string           `json:"schema,omitempty"`
	Table       string           `json:"table"`
	ObjectType  string           `json:"object_type"`
	Revision    string           `json:"revision"`
	Columns     []ColumnInfo     `json:"columns"`
	Indexes     []IndexInfo      `json:"indexes"`
	ForeignKeys []ForeignKeyInfo `json:"foreign_keys"`
	Options     TableOptions     `json:"options"`
}

type TableRef struct {
	Database string `json:"database"`
	Schema   string `json:"schema,omitempty"`
	Table    string `json:"table"`
}

type PageRequest struct {
	Number int `json:"number"`
	Size   int `json:"size"`
}

type SortSpec struct {
	Column    string `json:"column"`
	Direction string `json:"direction"`
}

type FilterSpec struct {
	Column   string `json:"column"`
	Operator string `json:"operator"`
	Value    any    `json:"value,omitempty"`
	Values   []any  `json:"values,omitempty"`
}

type FilterGroup struct {
	Logic   string        `json:"logic,omitempty"`
	Filters []FilterSpec  `json:"filters,omitempty"`
	Groups  []FilterGroup `json:"groups,omitempty"`
}

type QueryRowsRequest struct {
	Object           TableRef     `json:"object"`
	Page             PageRequest  `json:"page"`
	Sort             []SortSpec   `json:"sort"`
	Filters          []FilterSpec `json:"filters"`
	FilterLogic      string       `json:"filter_logic,omitempty"`
	FilterTree       *FilterGroup `json:"filter_tree,omitempty"`
	IncludeTotal     bool         `json:"include_total"`
	ExpectedRevision string       `json:"expected_revision,omitempty"`
}

type PageInfo struct {
	Number   int    `json:"number"`
	Size     int    `json:"size"`
	Returned int    `json:"returned"`
	HasMore  bool   `json:"has_more"`
	Total    *int64 `json:"total"`
}

type QueryRowsResult struct {
	Columns       []ColumnInfo     `json:"columns"`
	Rows          [][]any          `json:"rows"`
	RowKeys       []map[string]any `json:"row_keys"`
	RowVersions   []string         `json:"row_versions"`
	Page          PageInfo         `json:"page"`
	TableRevision string           `json:"table_revision"`
	DurationMS    int64            `json:"duration_ms"`
	Truncated     bool             `json:"truncated"`
}

type RowMutation struct {
	Key                map[string]any `json:"key,omitempty"`
	Values             map[string]any `json:"values,omitempty"`
	ExpectedRowVersion string         `json:"expected_row_version,omitempty"`
}

type RowMutationRequest struct {
	Object           TableRef      `json:"object"`
	ExpectedRevision string        `json:"expected_revision"`
	MutationDigest   string        `json:"mutation_digest,omitempty"`
	Rows             []RowMutation `json:"rows"`
}

type RowBatchMutationRequest struct {
	Object           TableRef      `json:"object"`
	ExpectedRevision string        `json:"expected_revision"`
	MutationDigest   string        `json:"mutation_digest,omitempty"`
	Updates          []RowMutation `json:"updates,omitempty"`
	Inserts          []RowMutation `json:"inserts,omitempty"`
}

type RowMutationResult struct {
	AffectedRows  int64  `json:"affected_rows"`
	TableRevision string `json:"table_revision"`
}

type MutationSQLStatement struct {
	Index int    `json:"index"`
	SQL   string `json:"sql"`
}

type RowMutationPreview struct {
	Statements     []MutationSQLStatement `json:"statements"`
	RowCount       int                    `json:"row_count"`
	FieldCount     int                    `json:"field_count"`
	TableRevision  string                 `json:"table_revision"`
	MutationDigest string                 `json:"mutation_digest"`
}

type SQLRequest struct {
	Database     string `json:"database"`
	SQL          string `json:"sql"`
	MaxRows      int    `json:"max_rows"`
	TimeoutMS    int    `json:"timeout_ms"`
	ConfirmWrite bool   `json:"confirm_write"`
}

type SQLColumn struct {
	Name      string `json:"name"`
	DBType    string `json:"db_type"`
	TypeClass string `json:"type_class"`
	Binary    bool   `json:"binary"`
}

type SQLResultSet struct {
	Command      string      `json:"command"`
	Columns      []SQLColumn `json:"columns"`
	Rows         [][]any     `json:"rows"`
	Returned     int         `json:"returned"`
	AffectedRows *int64      `json:"affected_rows"`
	Truncated    bool        `json:"truncated"`
	DurationMS   int64       `json:"duration_ms"`
}

type SQLResult struct {
	RequestID       string         `json:"request_id"`
	Database        string         `json:"database"`
	ReadOnly        bool           `json:"read_only"`
	ResultSets      []SQLResultSet `json:"result_sets"`
	TotalDurationMS int64          `json:"total_duration_ms"`
	Canceled        bool           `json:"canceled"`
}

type ColumnDefinition struct {
	Name          string  `json:"name"`
	DataType      string  `json:"data_type"`
	Charset       string  `json:"charset,omitempty"`
	Collation     string  `json:"collation,omitempty"`
	Nullable      bool    `json:"nullable"`
	DefaultSet    bool    `json:"default_set"`
	Default       *string `json:"default"`
	AutoIncrement bool    `json:"auto_increment"`
	PrimaryKey    bool    `json:"primary_key"`
	Comment       string  `json:"comment,omitempty"`
}

type IndexDefinition struct {
	Name    string   `json:"name"`
	Columns []string `json:"columns"`
	Unique  bool     `json:"unique"`
	Method  string   `json:"method,omitempty"`
}

type ForeignKeyDefinition struct {
	Name               string   `json:"name"`
	Columns            []string `json:"columns"`
	ReferencedDatabase string   `json:"referenced_database,omitempty"`
	ReferencedSchema   string   `json:"referenced_schema,omitempty"`
	ReferencedTable    string   `json:"referenced_table"`
	ReferencedColumns  []string `json:"referenced_columns"`
	OnUpdate           string   `json:"on_update,omitempty"`
	OnDelete           string   `json:"on_delete,omitempty"`
}

type SchemaOperation struct {
	Kind         string                 `json:"kind"`
	Name         string                 `json:"name,omitempty"`
	NewName      string                 `json:"new_name,omitempty"`
	Position     string                 `json:"position,omitempty"`
	Column       *ColumnDefinition      `json:"column,omitempty"`
	Index        *IndexDefinition       `json:"index,omitempty"`
	ForeignKey   *ForeignKeyDefinition  `json:"foreign_key,omitempty"`
	Columns      []ColumnDefinition     `json:"columns,omitempty"`
	Indexes      []IndexDefinition      `json:"indexes,omitempty"`
	ForeignKeys  []ForeignKeyDefinition `json:"foreign_keys,omitempty"`
	TableOptions *TableOptions          `json:"table_options,omitempty"`
}

type SchemaChangeRequest struct {
	Object           TableRef          `json:"object"`
	ExpectedRevision string            `json:"expected_revision"`
	Operations       []SchemaOperation `json:"operations"`
}

type DDLStatement struct {
	Index   int    `json:"index"`
	SQL     string `json:"sql"`
	Risk    string `json:"risk"`
	Summary string `json:"summary"`
}

type SchemaPreview struct {
	PreviewID                       string         `json:"preview_id"`
	ChangeDigest                    string         `json:"change_digest"`
	TableRevision                   string         `json:"table_revision"`
	TransactionMode                 string         `json:"transaction_mode"`
	Statements                      []DDLStatement `json:"statements"`
	Warnings                        []string       `json:"warnings"`
	RequiresDestructiveConfirmation bool           `json:"requires_destructive_confirmation"`
	ExpiresAt                       time.Time      `json:"expires_at"`
}

type SchemaApplyRequest struct {
	PreviewID          string `json:"preview_id"`
	ChangeDigest       string `json:"change_digest"`
	ConfirmDestructive bool   `json:"confirm_destructive"`
}

type SchemaApplyResult struct {
	Status           string `json:"status"`
	ExecutedCount    int    `json:"executed_count"`
	FailedIndex      *int   `json:"failed_index"`
	Error            string `json:"error,omitempty"`
	RecoveryRequired bool   `json:"recovery_required"`
	TableRevision    string `json:"table_revision,omitempty"`
}

type ConnectionError struct {
	Code    string
	Message string
	Stage   string
	Err     error
}

func (e *ConnectionError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}

func (e *ConnectionError) Unwrap() error { return e.Err }

func ParseDriverOptions(raw string) (DriverOptions, error) {
	var options DriverOptions
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "{}" {
		return options, nil
	}
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&options); err != nil {
		return DriverOptions{}, fmt.Errorf("%w: 驱动选项格式无效", ErrInvalidInput)
	}
	return options, nil
}

func ValidateConnectionInput(input *ConnectionInput) error {
	if input == nil {
		return fmt.Errorf("%w: 缺少连接配置", ErrInvalidInput)
	}
	input.HostID = strings.TrimSpace(input.HostID)
	input.Driver = strings.ToLower(strings.TrimSpace(input.Driver))
	input.Host = strings.TrimSpace(input.Host)
	input.Database = strings.TrimSpace(input.Database)
	input.Username = strings.TrimSpace(input.Username)
	if input.HostID == "" {
		return fmt.Errorf("%w: 请选择 SSH 跳板主机", ErrInvalidInput)
	}
	switch input.Driver {
	case "mysql", "postgres":
	default:
		return fmt.Errorf("%w: 暂不支持该数据库驱动", ErrInvalidInput)
	}
	if input.Host == "" || len(input.Host) > 255 || strings.ContainsRune(input.Host, '\x00') {
		return fmt.Errorf("%w: 数据库地址无效", ErrInvalidInput)
	}
	if input.Port < 1 || input.Port > 65535 {
		return fmt.Errorf("%w: 数据库端口必须在 1 到 65535 之间", ErrInvalidInput)
	}
	if input.Username == "" || len(input.Username) > 255 {
		return fmt.Errorf("%w: 数据库用户名应为 1 到 255 个字符", ErrInvalidInput)
	}
	if len(input.Database) > 255 || strings.ContainsRune(input.Database, '\x00') {
		return fmt.Errorf("%w: 数据库名称无效", ErrInvalidInput)
	}
	mode, err := NormalizeTLSMode(input.TLSMode)
	if err != nil {
		return err
	}
	input.TLSMode = mode
	input.Options.MaintenanceDatabase = strings.TrimSpace(input.Options.MaintenanceDatabase)
	input.Options.Charset = strings.TrimSpace(input.Options.Charset)
	input.Options.TimeZone = strings.TrimSpace(input.Options.TimeZone)
	input.Options.TLS.ServerName = strings.TrimSpace(input.Options.TLS.ServerName)
	if len(input.Options.TLS.CA) > 1<<20 {
		return fmt.Errorf("%w: CA 证书不能超过 1 MiB", ErrInvalidInput)
	}
	if len(input.Options.MaintenanceDatabase) > 255 {
		return fmt.Errorf("%w: 维护数据库名称过长", ErrInvalidInput)
	}
	return nil
}

func NormalizeTLSMode(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "disable":
		return "disable", nil
	case "preferred", "require", "skip-verify":
		return "require", nil
	case "verify-ca", "verify_ca":
		return "verify_ca", nil
	case "verify", "verify-full", "verify_identity":
		return "verify_identity", nil
	default:
		return "", fmt.Errorf("%w: TLS 模式无效", ErrInvalidInput)
	}
}

func capabilitiesFor(driver string) Capabilities {
	return Capabilities{
		MultipleDatabases: true,
		Schemas:           driver == "postgres",
		Views:             true,
		Routines:          true,
		Transactions:      true,
		EditableData:      true,
		AlterColumns:      false,
		CreateIndexes:     false,
		CreateForeignKeys: false,
	}
}

func ContextWithProbeTimeout(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, defaultProbeTimeout)
}

func classifyConnectionError(err error, driver string) (string, string) {
	if err == nil {
		return "", ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "database_timeout", "连接数据库超时，请检查跳板机、网络和数据库端口"
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return "database_timeout", "连接数据库超时，请检查跳板机、网络和数据库端口"
	}
	message := strings.ToLower(err.Error())
	if strings.Contains(message, "certificate") || strings.Contains(message, "x509") || strings.Contains(message, "tls") || strings.Contains(message, "ssl") {
		return "database_tls_failed", "数据库 TLS 握手或证书校验失败"
	}
	if strings.Contains(message, "access denied") || strings.Contains(message, "authentication failed") || strings.Contains(message, "password authentication failed") || (driver == "postgres" && (strings.Contains(message, "sqlstate 28p01") || strings.Contains(message, "sqlstate 28000"))) {
		return "database_auth_failed", "数据库用户名或密码错误"
	}
	if strings.Contains(message, "permission denied") || (driver == "mysql" && (strings.Contains(message, "error 1044") || strings.Contains(message, "error 1142"))) {
		return "database_permission_denied", "数据库账号没有所需权限"
	}
	return "database_network_failed", "无法连接数据库，请检查地址、端口和网络策略"
}

func sanitizeError(err error, password string) string {
	if err == nil {
		return ""
	}
	value := err.Error()
	if password != "" {
		value = strings.ReplaceAll(value, password, "[redacted]")
	}
	if len(value) > 500 {
		value = value[:500] + "…"
	}
	return value
}
