package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/ttyob/velin-web-ssh/internal/database"
	"github.com/ttyob/velin-web-ssh/internal/store"
)

type databaseConnectionRequest struct {
	Name         string                 `json:"name"`
	HostID       string                 `json:"host_id"`
	Driver       string                 `json:"driver"`
	DBHost       string                 `json:"db_host"`
	DBPort       int                    `json:"db_port"`
	DatabaseName string                 `json:"database_name"`
	Username     string                 `json:"username"`
	Password     *string                `json:"password"`
	TLSMode      string                 `json:"tls_mode"`
	ReadWrite    bool                   `json:"read_write"`
	GroupName    string                 `json:"group_name"`
	Favorite     bool                   `json:"favorite"`
	SortOrder    int                    `json:"sort_order"`
	Options      database.DriverOptions `json:"options"`
}

type databaseConnectionResponse struct {
	ID               string                 `json:"id"`
	Name             string                 `json:"name"`
	HostID           string                 `json:"host_id"`
	Driver           string                 `json:"driver"`
	DBHost           string                 `json:"db_host"`
	DBPort           int                    `json:"db_port"`
	DatabaseName     string                 `json:"database_name"`
	Username         string                 `json:"username"`
	HasPassword      bool                   `json:"has_password"`
	TLSMode          string                 `json:"tls_mode"`
	ReadWrite        bool                   `json:"read_write"`
	GroupName        string                 `json:"group_name"`
	Favorite         bool                   `json:"favorite"`
	SortOrder        int                    `json:"sort_order"`
	Options          database.DriverOptions `json:"options"`
	HasDriverOptions bool                   `json:"has_driver_options"`
	LastConnectedAt  *time.Time             `json:"last_connected_at,omitempty"`
	LastError        string                 `json:"last_error,omitempty"`
	CreatedAt        time.Time              `json:"created_at"`
	UpdatedAt        time.Time              `json:"updated_at"`
}

type databaseDataEnvelope struct {
	Data any `json:"data"`
}

func (a *API) registerDatabaseWorkspaceRoutes(r chi.Router) {
	r.Get("/api/databases/v1/status", a.databaseWorkspaceStatus)
	r.Get("/api/databases/v1/connections", a.databaseWorkspaceConnections)
	r.Post("/api/databases/v1/connections", a.databaseWorkspaceSaveConnection)
	r.Put("/api/databases/v1/connections/{id}", a.databaseWorkspaceSaveConnection)
	r.Delete("/api/databases/v1/connections/{id}", a.databaseWorkspaceDeleteConnection)
	r.Post("/api/databases/v1/connections/{id}/test", a.databaseWorkspaceTestConnection)
	r.Post("/api/databases/v1/connections/{id}/sessions", a.databaseWorkspaceOpenSession)
	r.Get("/api/databases/v1/sessions/{sessionID}/databases", a.databaseWorkspaceDatabases)
	r.Get("/api/databases/v1/sessions/{sessionID}/objects", a.databaseWorkspaceObjects)
	r.Get("/api/databases/v1/sessions/{sessionID}/table", a.databaseWorkspaceTable)
	r.Post("/api/databases/v1/sessions/{sessionID}/rows/query", a.databaseWorkspaceQueryRows)
	r.Post("/api/databases/v1/sessions/{sessionID}/rows/insert", a.databaseWorkspaceInsertRows)
	r.Post("/api/databases/v1/sessions/{sessionID}/rows/insert/preview", a.databaseWorkspacePreviewInsertRows)
	r.Post("/api/databases/v1/sessions/{sessionID}/rows/update", a.databaseWorkspaceUpdateRows)
	r.Post("/api/databases/v1/sessions/{sessionID}/rows/update/preview", a.databaseWorkspacePreviewUpdateRows)
	r.Post("/api/databases/v1/sessions/{sessionID}/rows/mutate", a.databaseWorkspaceMutateRowBatch)
	r.Post("/api/databases/v1/sessions/{sessionID}/rows/mutate/preview", a.databaseWorkspacePreviewRowBatch)
	r.Post("/api/databases/v1/sessions/{sessionID}/rows/delete", a.databaseWorkspaceDeleteRows)
	r.Post("/api/databases/v1/sessions/{sessionID}/query", a.databaseWorkspaceExecuteSQL)
	r.Post("/api/databases/v1/sessions/{sessionID}/schema/preview", a.databaseWorkspacePreviewSchema)
	r.Post("/api/databases/v1/sessions/{sessionID}/schema/apply", a.databaseWorkspaceApplySchema)
	r.Get("/api/databases/v1/sessions/{sessionID}/status", a.databaseWorkspaceSessionStatus)
	r.Delete("/api/databases/v1/sessions/{sessionID}", a.databaseWorkspaceDeleteSession)
}

func (a *API) databaseManager() *database.Manager {
	if a.databaseWorkspace == nil {
		a.databaseWorkspace = database.NewManager(a.terminals)
	}
	return a.databaseWorkspace
}

func (a *API) databaseWorkspaceStatus(w http.ResponseWriter, _ *http.Request) {
	writeDatabaseData(w, http.StatusOK, a.databaseManager().Status())
}

func (a *API) databaseWorkspaceConnections(w http.ResponseWriter, r *http.Request) {
	values, err := a.store.DatabaseConnections(currentUser(r).ID)
	if err != nil {
		writeDatabaseError(w, r, http.StatusInternalServerError, "database_connection_list_failed", "加载数据库连接失败", "", nil)
		return
	}
	response := make([]databaseConnectionResponse, 0, len(values))
	for _, value := range values {
		response = append(response, databaseConnectionDTO(value))
	}
	writeDatabaseData(w, http.StatusOK, response)
}

func (a *API) databaseWorkspaceSaveConnection(w http.ResponseWriter, r *http.Request) {
	userID := currentUser(r).ID
	var input databaseConnectionRequest
	if !decodeDatabaseJSON(w, r, &input) {
		return
	}
	input.Name = strings.TrimSpace(input.Name)
	input.HostID = strings.TrimSpace(input.HostID)
	input.Driver = strings.ToLower(strings.TrimSpace(input.Driver))
	input.DBHost = strings.TrimSpace(input.DBHost)
	input.DatabaseName = strings.TrimSpace(input.DatabaseName)
	input.Username = strings.TrimSpace(input.Username)
	input.GroupName = strings.TrimSpace(input.GroupName)
	if input.Name == "" || len([]rune(input.Name)) > 100 {
		writeDatabaseError(w, r, http.StatusUnprocessableEntity, "database_invalid_request", "连接名称应为 1 到 100 个字符", "name", nil)
		return
	}
	if len([]rune(input.GroupName)) > 100 {
		writeDatabaseError(w, r, http.StatusUnprocessableEntity, "database_invalid_request", "分组名称不能超过 100 个字符", "group_name", nil)
		return
	}
	if input.SortOrder < 0 || input.SortOrder > 1_000_000 {
		writeDatabaseError(w, r, http.StatusUnprocessableEntity, "database_invalid_request", "排序值超出允许范围", "sort_order", nil)
		return
	}
	host, err := a.store.Host(userID, input.HostID)
	if err != nil || (host.Protocol != "" && host.Protocol != "ssh") || (host.AuthMode != "managed_key" && host.CredentialID == "" && !host.HasPassword) {
		writeDatabaseError(w, r, http.StatusUnprocessableEntity, "database_invalid_request", "请选择已保存 SSH 认证的跳板主机", "host_id", nil)
		return
	}
	if input.TLSMode == "" {
		input.TLSMode = "verify_identity"
	}
	probe := database.ConnectionInput{
		HostID: input.HostID, Driver: input.Driver, Host: input.DBHost, Port: input.DBPort,
		Database: input.DatabaseName, Username: input.Username, TLSMode: input.TLSMode,
		ReadWrite: input.ReadWrite, Options: input.Options,
	}
	if err = database.ValidateConnectionInput(&probe); err != nil {
		writeDatabaseError(w, r, http.StatusUnprocessableEntity, "database_invalid_request", strings.TrimPrefix(err.Error(), database.ErrInvalidInput.Error()+": "), databaseValidationField(err), nil)
		return
	}

	id := strings.TrimSpace(chi.URLParam(r, "id"))
	var existing store.DatabaseConnection
	if id == "" {
		id = uuid.NewString()
	} else {
		existing, err = a.store.DatabaseConnection(userID, id)
		if err != nil {
			writeDatabaseError(w, r, http.StatusNotFound, "database_object_not_found", "数据库连接不存在", "id", nil)
			return
		}
	}
	passwordEnc := existing.PasswordEnc
	if input.Password != nil {
		if *input.Password == "" {
			passwordEnc = ""
		} else {
			passwordEnc, err = a.vault.Encrypt(*input.Password)
			if err != nil {
				writeDatabaseError(w, r, http.StatusInternalServerError, "database_connection_encrypt_failed", "无法加密数据库密码", "password", nil)
				return
			}
		}
	}
	optionsJSON, err := json.Marshal(input.Options)
	if err != nil {
		writeDatabaseError(w, r, http.StatusUnprocessableEntity, "database_invalid_request", "驱动选项格式无效", "options", nil)
		return
	}
	value := store.DatabaseConnection{
		ID: id, UserID: userID, Name: input.Name, JumpHostID: input.HostID, Driver: probe.Driver,
		Host: probe.Host, Port: probe.Port, Database: probe.Database, Username: probe.Username,
		PasswordEnc: passwordEnc, TLSMode: probe.TLSMode, ReadWrite: input.ReadWrite,
		GroupName: input.GroupName, Favorite: input.Favorite, SortOrder: input.SortOrder,
		DriverOptionsJSON: string(optionsJSON), LastConnectedAt: existing.LastConnectedAt,
	}
	if err = a.store.SaveDatabaseConnection(value); err != nil {
		writeDatabaseError(w, r, http.StatusInternalServerError, "database_connection_save_failed", "保存数据库连接失败", "", nil)
		return
	}
	a.databaseManager().CloseConnection(userID, id)
	saved, err := a.store.DatabaseConnection(userID, id)
	if err != nil {
		writeDatabaseError(w, r, http.StatusInternalServerError, "database_connection_save_failed", "读取已保存连接失败", "", nil)
		return
	}
	writeDatabaseData(w, http.StatusOK, databaseConnectionDTO(saved))
}

func (a *API) databaseWorkspaceDeleteConnection(w http.ResponseWriter, r *http.Request) {
	connectionID := chi.URLParam(r, "id")
	if err := a.store.DeleteDatabaseConnection(currentUser(r).ID, connectionID); err != nil {
		writeDatabaseError(w, r, http.StatusNotFound, "database_object_not_found", "数据库连接不存在", "id", nil)
		return
	}
	a.databaseManager().CloseConnection(currentUser(r).ID, connectionID)
	writeDatabaseData(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (a *API) databaseWorkspaceTestConnection(w http.ResponseWriter, r *http.Request) {
	connection, input, ok := a.databaseConnectionInput(w, r)
	if !ok {
		return
	}
	result, err := a.databaseManager().TestConnection(r.Context(), currentUser(r).ID, input)
	if err != nil {
		writeDatabaseManagerError(w, r, err)
		return
	}
	var connectedAt *time.Time
	if result.OK {
		now := time.Now()
		connectedAt = &now
	}
	lastError := ""
	if !result.OK {
		lastError = result.Message
	}
	_ = a.store.UpdateDatabaseConnectionProbe(currentUser(r).ID, connection.ID, connectedAt, lastError)
	writeDatabaseData(w, http.StatusOK, result)
}

func (a *API) databaseWorkspaceOpenSession(w http.ResponseWriter, r *http.Request) {
	connection, input, ok := a.databaseConnectionInput(w, r)
	if !ok {
		return
	}
	var request struct {
		Database string `json:"database"`
		Purpose  string `json:"purpose"`
	}
	if !decodeDatabaseJSON(w, r, &request) {
		return
	}
	if request.Purpose != "" && request.Purpose != "maintenance" && request.Purpose != "workspace" {
		writeDatabaseError(w, r, http.StatusUnprocessableEntity, "database_invalid_request", "会话用途无效", "purpose", nil)
		return
	}
	input.Database = strings.TrimSpace(request.Database)
	session, err := a.databaseManager().OpenSession(r.Context(), currentUser(r).ID, connection.ID, input)
	if err != nil {
		writeDatabaseManagerError(w, r, err)
		return
	}
	now := time.Now()
	_ = a.store.UpdateDatabaseConnectionProbe(currentUser(r).ID, connection.ID, &now, "")
	writeDatabaseData(w, http.StatusOK, session)
}

func (a *API) databaseWorkspaceDatabases(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "sessionID")
	values, err := a.databaseManager().ListDatabases(r.Context(), currentUser(r).ID, sessionID)
	if err != nil {
		writeDatabaseManagerError(w, r, err)
		return
	}
	writeDatabaseData(w, http.StatusOK, map[string]any{
		"session_id": sessionID,
		"databases":  nonNil(values),
	})
}

func (a *API) databaseWorkspaceObjects(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	var types []string
	if value := strings.TrimSpace(query.Get("type")); value != "" {
		types = strings.Split(value, ",")
	}
	result, err := a.databaseManager().ListObjects(
		r.Context(),
		currentUser(r).ID,
		chi.URLParam(r, "sessionID"),
		query.Get("database"),
		query.Get("schema"),
		types,
		query.Get("q"),
	)
	if err != nil {
		writeDatabaseManagerError(w, r, err)
		return
	}
	writeDatabaseData(w, http.StatusOK, result)
}

func (a *API) databaseWorkspaceTable(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	result, err := a.databaseManager().DescribeTable(
		r.Context(),
		currentUser(r).ID,
		chi.URLParam(r, "sessionID"),
		query.Get("database"),
		query.Get("schema"),
		query.Get("table"),
	)
	if err != nil {
		writeDatabaseManagerError(w, r, err)
		return
	}
	writeDatabaseData(w, http.StatusOK, result)
}

func (a *API) databaseWorkspaceQueryRows(w http.ResponseWriter, r *http.Request) {
	var request database.QueryRowsRequest
	if !decodeDatabaseJSON(w, r, &request) {
		return
	}
	result, err := a.databaseManager().QueryRows(r.Context(), currentUser(r).ID, chi.URLParam(r, "sessionID"), request)
	if err != nil {
		writeDatabaseManagerError(w, r, err)
		return
	}
	writeDatabaseData(w, http.StatusOK, result)
}

func (a *API) databaseWorkspaceInsertRows(w http.ResponseWriter, r *http.Request) {
	a.databaseWorkspaceMutateRows(w, r, "insert")
}

func (a *API) databaseWorkspacePreviewInsertRows(w http.ResponseWriter, r *http.Request) {
	var request database.RowMutationRequest
	if !decodeDatabaseJSON(w, r, &request) {
		return
	}
	result, err := a.databaseManager().PreviewInsertRows(r.Context(), currentUser(r).ID, chi.URLParam(r, "sessionID"), request)
	if err != nil {
		writeDatabaseManagerError(w, r, err)
		return
	}
	writeDatabaseData(w, http.StatusOK, result)
}

func (a *API) databaseWorkspaceUpdateRows(w http.ResponseWriter, r *http.Request) {
	a.databaseWorkspaceMutateRows(w, r, "update")
}

func (a *API) databaseWorkspacePreviewUpdateRows(w http.ResponseWriter, r *http.Request) {
	var request database.RowMutationRequest
	if !decodeDatabaseJSON(w, r, &request) {
		return
	}
	result, err := a.databaseManager().PreviewUpdateRows(r.Context(), currentUser(r).ID, chi.URLParam(r, "sessionID"), request)
	if err != nil {
		writeDatabaseManagerError(w, r, err)
		return
	}
	writeDatabaseData(w, http.StatusOK, result)
}

func (a *API) databaseWorkspaceMutateRowBatch(w http.ResponseWriter, r *http.Request) {
	var request database.RowBatchMutationRequest
	if !decodeDatabaseJSON(w, r, &request) {
		return
	}
	result, err := a.databaseManager().MutateRowBatch(r.Context(), currentUser(r).ID, chi.URLParam(r, "sessionID"), request)
	if err != nil {
		writeDatabaseManagerError(w, r, err)
		return
	}
	writeDatabaseData(w, http.StatusOK, result)
}

func (a *API) databaseWorkspacePreviewRowBatch(w http.ResponseWriter, r *http.Request) {
	var request database.RowBatchMutationRequest
	if !decodeDatabaseJSON(w, r, &request) {
		return
	}
	result, err := a.databaseManager().PreviewRowBatch(r.Context(), currentUser(r).ID, chi.URLParam(r, "sessionID"), request)
	if err != nil {
		writeDatabaseManagerError(w, r, err)
		return
	}
	writeDatabaseData(w, http.StatusOK, result)
}

func (a *API) databaseWorkspaceDeleteRows(w http.ResponseWriter, r *http.Request) {
	a.databaseWorkspaceMutateRows(w, r, "delete")
}

func (a *API) databaseWorkspaceMutateRows(w http.ResponseWriter, r *http.Request, operation string) {
	var request database.RowMutationRequest
	if !decodeDatabaseJSON(w, r, &request) {
		return
	}
	var (
		result database.RowMutationResult
		err    error
	)
	switch operation {
	case "insert":
		result, err = a.databaseManager().InsertRows(r.Context(), currentUser(r).ID, chi.URLParam(r, "sessionID"), request)
	case "update":
		result, err = a.databaseManager().UpdateRows(r.Context(), currentUser(r).ID, chi.URLParam(r, "sessionID"), request)
	case "delete":
		result, err = a.databaseManager().DeleteRows(r.Context(), currentUser(r).ID, chi.URLParam(r, "sessionID"), request)
	default:
		writeDatabaseError(w, r, http.StatusBadRequest, "database_invalid_request", "写入类型无效", "", nil)
		return
	}
	if err != nil {
		writeDatabaseManagerError(w, r, err)
		return
	}
	writeDatabaseData(w, http.StatusOK, result)
}

func (a *API) databaseWorkspaceExecuteSQL(w http.ResponseWriter, r *http.Request) {
	var request database.SQLRequest
	if !decodeDatabaseJSON(w, r, &request) {
		return
	}
	result, err := a.databaseManager().ExecuteSQL(r.Context(), currentUser(r).ID, chi.URLParam(r, "sessionID"), request)
	if err != nil {
		writeDatabaseManagerError(w, r, err)
		return
	}
	writeDatabaseData(w, http.StatusOK, result)
}

func (a *API) databaseWorkspacePreviewSchema(w http.ResponseWriter, r *http.Request) {
	var request database.SchemaChangeRequest
	if !decodeDatabaseJSON(w, r, &request) {
		return
	}
	result, err := a.databaseManager().PreviewSchemaChange(r.Context(), currentUser(r).ID, chi.URLParam(r, "sessionID"), request)
	if err != nil {
		writeDatabaseManagerError(w, r, err)
		return
	}
	writeDatabaseData(w, http.StatusOK, result)
}

func (a *API) databaseWorkspaceApplySchema(w http.ResponseWriter, r *http.Request) {
	var request database.SchemaApplyRequest
	if !decodeDatabaseJSON(w, r, &request) {
		return
	}
	result, err := a.databaseManager().ApplySchemaChange(r.Context(), currentUser(r).ID, chi.URLParam(r, "sessionID"), request)
	if err != nil {
		writeDatabaseManagerError(w, r, err)
		return
	}
	writeDatabaseData(w, http.StatusOK, result)
}

func (a *API) databaseWorkspaceSessionStatus(w http.ResponseWriter, r *http.Request) {
	status, err := a.databaseManager().SessionStatus(currentUser(r).ID, chi.URLParam(r, "sessionID"))
	if err != nil {
		writeDatabaseManagerError(w, r, err)
		return
	}
	writeDatabaseData(w, http.StatusOK, status)
}

func (a *API) databaseWorkspaceDeleteSession(w http.ResponseWriter, r *http.Request) {
	if !a.databaseManager().DeleteSession(currentUser(r).ID, chi.URLParam(r, "sessionID")) {
		writeDatabaseError(w, r, http.StatusNotFound, "database_session_expired", "数据库会话不存在或已过期", "session_id", nil)
		return
	}
	writeDatabaseData(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (a *API) databaseConnectionInput(w http.ResponseWriter, r *http.Request) (store.DatabaseConnection, database.ConnectionInput, bool) {
	userID := currentUser(r).ID
	connection, err := a.store.DatabaseConnection(userID, chi.URLParam(r, "id"))
	if err != nil {
		writeDatabaseError(w, r, http.StatusNotFound, "database_object_not_found", "数据库连接不存在", "id", nil)
		return store.DatabaseConnection{}, database.ConnectionInput{}, false
	}
	password := ""
	if connection.PasswordEnc != "" {
		password, err = a.vault.Decrypt(connection.PasswordEnc)
		if err != nil {
			writeDatabaseError(w, r, http.StatusInternalServerError, "database_connection_decrypt_failed", "无法读取数据库密码", "password", nil)
			return store.DatabaseConnection{}, database.ConnectionInput{}, false
		}
	}
	options, err := database.ParseDriverOptions(connection.DriverOptionsJSON)
	if err != nil {
		writeDatabaseError(w, r, http.StatusUnprocessableEntity, "database_invalid_request", "连接的驱动选项格式无效", "options", nil)
		return store.DatabaseConnection{}, database.ConnectionInput{}, false
	}
	input := database.ConnectionInput{
		ConnectionID: connection.ID, HostID: connection.JumpHostID, Driver: connection.Driver,
		Host: connection.Host, Port: connection.Port, Database: connection.Database,
		Username: connection.Username, Password: password, TLSMode: connection.TLSMode,
		ReadWrite: connection.ReadWrite, Options: options,
	}
	return connection, input, true
}

func databaseConnectionDTO(value store.DatabaseConnection) databaseConnectionResponse {
	options, err := database.ParseDriverOptions(value.DriverOptionsJSON)
	if err != nil {
		options = database.DriverOptions{}
	}
	return databaseConnectionResponse{
		ID: value.ID, Name: value.Name, HostID: value.JumpHostID, Driver: value.Driver,
		DBHost: value.Host, DBPort: value.Port, DatabaseName: value.Database,
		Username: value.Username, HasPassword: value.HasPassword, TLSMode: value.TLSMode,
		ReadWrite: value.ReadWrite, GroupName: value.GroupName, Favorite: value.Favorite,
		SortOrder: value.SortOrder, Options: options, HasDriverOptions: value.DriverOptionsJSON != "" && value.DriverOptionsJSON != "{}",
		LastConnectedAt: value.LastConnectedAt, LastError: value.LastError,
		CreatedAt: value.CreatedAt, UpdatedAt: value.UpdatedAt,
	}
}

func decodeDatabaseJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeDatabaseError(w, r, http.StatusBadRequest, "database_invalid_request", "请求格式无效", "", err)
		return false
	}
	return true
}

func writeDatabaseData(w http.ResponseWriter, status int, value any) {
	writeJSON(w, status, databaseDataEnvelope{Data: value})
}

func writeDatabaseError(w http.ResponseWriter, r *http.Request, status int, code, message, field string, cause error) {
	details := map[string]any{}
	if field != "" {
		details["field"] = field
	}
	if requestID, _ := r.Context().Value(contextKey("request_id")).(string); requestID != "" {
		details["request_id"] = requestID
	}
	if cause != nil && strings.Contains(code, "invalid_request") {
		details["reason"] = "request"
	}
	errorBody := map[string]any{"code": code, "message": message, "retryable": false}
	if len(details) > 0 {
		errorBody["details"] = details
	}
	writeJSON(w, status, map[string]any{"error": errorBody})
}

func writeDatabaseManagerError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, database.ErrUnavailable):
		writeDatabaseError(w, r, http.StatusServiceUnavailable, "database_unavailable", "当前服务端未安装数据库工作台组件", "", err)
	case errors.Is(err, database.ErrInvalidInput):
		writeDatabaseError(w, r, http.StatusUnprocessableEntity, "database_invalid_request", strings.TrimPrefix(err.Error(), database.ErrInvalidInput.Error()+": "), "", err)
	case errors.Is(err, database.ErrSessionLimit):
		writeDatabaseError(w, r, http.StatusConflict, "database_session_busy", "同时打开的数据库会话已达到上限", "", err)
	case errors.Is(err, database.ErrSessionNotFound):
		writeDatabaseError(w, r, http.StatusNotFound, "database_session_expired", "数据库会话不存在或已过期", "session_id", err)
	case errors.Is(err, database.ErrSchemaConflict):
		writeDatabaseError(w, r, http.StatusConflict, "database_schema_conflict", "表结构已变化，请刷新后重试", "expected_revision", err)
	case errors.Is(err, database.ErrObjectNotFound):
		writeDatabaseError(w, r, http.StatusNotFound, "database_object_not_found", "数据库对象不存在", "table", err)
	case errors.Is(err, database.ErrLimitExceeded):
		writeDatabaseError(w, r, http.StatusRequestEntityTooLarge, "database_limit_exceeded", "请求超过数据库资源上限", "", err)
	case errors.Is(err, database.ErrReadOnly):
		writeDatabaseError(w, r, http.StatusForbidden, "database_read_only", "当前数据库连接为只读模式", "read_write", err)
	case errors.Is(err, database.ErrRowConflict):
		writeDatabaseError(w, r, http.StatusConflict, "database_row_conflict", "数据行已被修改，请刷新后重试", "", err)
	case errors.Is(err, database.ErrWriteConfirmation):
		writeDatabaseError(w, r, http.StatusPreconditionRequired, "database_write_confirmation_required", "执行写 SQL 前需要二次确认", "confirm_write", err)
	case errors.Is(err, database.ErrMutationPreviewRequired):
		writeDatabaseError(w, r, http.StatusPreconditionRequired, "database_mutation_preview_required", "数据写入预览已失效，请重新查看 SQL 后再执行", "mutation_digest", err)
	case errors.Is(err, database.ErrSchemaPreviewExpired):
		writeDatabaseError(w, r, http.StatusGone, "database_schema_preview_expired", "DDL 预览已过期，请重新生成", "preview_id", err)
	case errors.Is(err, database.ErrDestructiveConfirmation):
		writeDatabaseError(w, r, http.StatusPreconditionRequired, "database_destructive_confirmation_required", "执行危险结构变更前需要二次确认", "confirm_destructive", err)
	default:
		var connectionErr *database.ConnectionError
		if errors.As(err, &connectionErr) {
			writeDatabaseError(w, r, http.StatusUnprocessableEntity, connectionErr.Code, connectionErr.Message, "", err)
			return
		}
		writeDatabaseError(w, r, http.StatusInternalServerError, "database_connection_failed", "数据库操作失败", "", err)
	}
}

func databaseValidationField(err error) string {
	message := err.Error()
	switch {
	case strings.Contains(message, "跳板"):
		return "host_id"
	case strings.Contains(message, "地址"):
		return "db_host"
	case strings.Contains(message, "端口"):
		return "db_port"
	case strings.Contains(message, "用户名"):
		return "username"
	case strings.Contains(message, "数据库名称") || strings.Contains(message, "维护数据库"):
		return "database_name"
	case strings.Contains(message, "TLS"):
		return "tls_mode"
	case strings.Contains(message, "驱动"):
		return "driver"
	default:
		return ""
	}
}
