export type DatabaseDriver = "mysql" | "postgres";
export type DatabaseTLSMode = "disable" | "require" | "verify_ca" | "verify_identity";

export interface DatabaseDriverInfo {
  name: DatabaseDriver;
  family: string;
  adapter_version: string;
}

export interface DatabaseWorkspaceStatus {
  available: boolean;
  contract_version: number;
  minimum_web_contract: number;
  build_tag: string;
  version?: string;
  drivers: DatabaseDriverInfo[];
  reason?: string;
  active_sessions: number;
}

export interface DatabaseDriverOptions {
  maintenance_database?: string;
  charset?: string;
  time_zone?: string;
  tls?: {
    ca?: string;
    server_name?: string;
  };
}

export interface DatabaseWorkspaceConnection {
  id: string;
  name: string;
  host_id: string;
  driver: DatabaseDriver;
  db_host: string;
  db_port: number;
  database_name: string;
  username: string;
  has_password: boolean;
  tls_mode: DatabaseTLSMode;
  read_write: boolean;
  group_name: string;
  favorite: boolean;
  sort_order: number;
  options: DatabaseDriverOptions;
  has_driver_options: boolean;
  last_connected_at?: string;
  last_error?: string;
  created_at: string;
  updated_at: string;
}

export interface DatabaseWorkspaceSession {
  session_id: string;
  connection_id: string;
  driver: DatabaseDriver;
  server_version?: string;
  current_database: string;
  expires_at: string;
  capabilities: Record<string, boolean>;
}

export interface DatabaseWorkspaceTarget {
  connection: DatabaseWorkspaceConnection;
  session_id: string;
  database: string;
  schema?: string;
  object?: DatabaseObjectInfo;
}

export interface DatabaseTestStage {
  name: string;
  status: "ok" | "failed" | "skipped";
  elapsed_ms: number;
  message?: string;
}

export interface DatabaseTestResult {
  ok: boolean;
  failed_stage?: string;
  error_code?: string;
  message?: string;
  stages: DatabaseTestStage[];
  server_version?: string;
}

export interface DatabaseListResult {
  session_id: string;
  databases: string[];
}

export type DatabaseObjectType = "table" | "view" | "function" | "procedure" | "materialized_view";

export interface DatabaseObjectInfo {
  name: string;
  schema?: string;
  type: DatabaseObjectType;
  row_estimate?: number;
}

export interface DatabaseObjectList {
  database: string;
  schema?: string;
  catalog_revision: string;
  items: DatabaseObjectInfo[];
}

export interface DatabaseColumnInfo {
  position: number;
  name: string;
  data_type: string;
  type_class: string;
  nullable: boolean;
  default: string | null;
  primary_key: boolean;
  auto_increment: boolean;
  generated: boolean;
  comment?: string;
  charset?: string;
  collation?: string;
  binary: boolean;
}

export interface DatabaseIndexInfo {
  name: string;
  unique: boolean;
  primary: boolean;
  method?: string;
  columns: string[];
}

export interface DatabaseForeignKeyInfo {
  name: string;
  columns: string[];
  referenced_schema?: string;
  referenced_table: string;
  referenced_columns: string[];
  on_update?: string;
  on_delete?: string;
}

export interface DatabaseTableInfo {
  database: string;
  schema?: string;
  table: string;
  object_type: DatabaseObjectType;
  revision: string;
  columns: DatabaseColumnInfo[];
  indexes: DatabaseIndexInfo[];
  foreign_keys: DatabaseForeignKeyInfo[];
  options: DatabaseTableOptions;
}

export interface DatabaseTableOptions {
  engine?: string;
  charset?: string;
  collation?: string;
  comment?: string;
}

export interface DatabaseRowQueryRequest {
  object: { database: string; schema?: string; table: string };
  page: { number: number; size: number };
  sort: Array<{ column: string; direction: "asc" | "desc" }>;
  filters: Array<Record<string, unknown>>;
  filter_logic?: "and" | "or";
  filter_tree?: {
    logic: "and" | "or";
    filters?: Array<Record<string, unknown>>;
    groups?: Array<{
      logic: "and" | "or";
      filters?: Array<Record<string, unknown>>;
    }>;
  };
  include_total: boolean;
  expected_revision: string;
}

export interface DatabaseRowsPage {
  number: number;
  size: number;
  returned: number;
  has_more: boolean;
  total: number | null;
}

export interface DatabaseRowsResult {
  columns: DatabaseColumnInfo[];
  rows: unknown[][];
  row_keys: Array<Record<string, unknown>>;
  row_versions: string[];
  page: DatabaseRowsPage;
  table_revision: string;
  duration_ms: number;
  truncated: boolean;
}

export interface DatabaseRowMutationRequest {
  object: { database: string; schema?: string; table: string };
  expected_revision: string;
  mutation_digest?: string;
  rows: Array<{
    key?: Record<string, unknown>;
    values?: Record<string, unknown>;
    expected_row_version?: string;
  }>;
}

export interface DatabaseRowBatchMutationRequest {
  object: { database: string; schema?: string; table: string };
  expected_revision: string;
  mutation_digest?: string;
  updates?: Array<{
    key: Record<string, unknown>;
    values: Record<string, unknown>;
    expected_row_version: string;
  }>;
  inserts?: Array<{
    values: Record<string, unknown>;
  }>;
}

export interface DatabaseRowMutationResult {
  affected_rows: number;
  table_revision: string;
}

export interface DatabaseMutationSQLStatement {
  index: number;
  sql: string;
}

export interface DatabaseRowMutationPreview {
  statements: DatabaseMutationSQLStatement[];
  row_count: number;
  field_count: number;
  table_revision: string;
  mutation_digest: string;
}

export interface SQLColumn {
  name: string;
  db_type: string;
  type_class: string;
  binary: boolean;
}

export interface SQLResultSet {
  command: string;
  columns: SQLColumn[];
  rows: unknown[][];
  returned: number;
  affected_rows: number | null;
  truncated: boolean;
  duration_ms: number;
}

export interface SQLResult {
  request_id: string;
  database: string;
  read_only: boolean;
  result_sets: SQLResultSet[];
  total_duration_ms: number;
  canceled: boolean;
}

export interface ColumnDefinition {
  name: string;
  data_type: string;
  charset?: string;
  collation?: string;
  nullable: boolean;
  default_set: boolean;
  default: string | null;
  auto_increment: boolean;
  primary_key?: boolean;
  comment?: string;
}

export interface IndexDefinition {
  name: string;
  columns: string[];
  unique: boolean;
  method?: string;
}

export interface ForeignKeyDefinition {
  name: string;
  columns: string[];
  referenced_database?: string;
  referenced_schema?: string;
  referenced_table: string;
  referenced_columns: string[];
  on_update?: string;
  on_delete?: string;
}

export interface SchemaOperation {
  kind: "create_table" | "drop_table" | "alter_table_options" | "add_column" | "alter_column" | "rename_column" | "drop_column" | "create_index" | "drop_index" | "add_foreign_key" | "drop_foreign_key";
  name?: string;
  new_name?: string;
  position?: string;
  column?: ColumnDefinition;
  index?: IndexDefinition;
  foreign_key?: ForeignKeyDefinition;
  columns?: ColumnDefinition[];
  indexes?: IndexDefinition[];
  foreign_keys?: ForeignKeyDefinition[];
  table_options?: DatabaseTableOptions;
}

export interface DDLStatement {
  index: number;
  sql: string;
  risk: "low" | "medium" | "high";
  summary: string;
}

export interface SchemaPreview {
  preview_id: string;
  change_digest: string;
  table_revision: string;
  transaction_mode: "none" | "transactional";
  statements: DDLStatement[];
  warnings: string[];
  requires_destructive_confirmation: boolean;
  expires_at: string;
}

export interface SchemaApplyResult {
  status: "success" | "partial" | "failed" | "conflicted";
  executed_count: number;
  failed_index: number | null;
  error?: string;
  recovery_required: boolean;
  table_revision?: string;
}
