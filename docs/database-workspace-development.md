# 原生数据库工作台开发规范

## 1. 状态与目标

本文档定义移除 DBAdminer 后，由 Jeex Terminal 自行实现的数据库工作台。

当前状态：Phase 0 到 Phase 4 的核心能力已经落地，DBAdminer 兼容层已从源码、依赖、路由、前端、构建标签和文档安装说明中移除。默认构建包含不可用状态桩；`make server-database` 只编译 `database` 模块和数据库驱动。原生 Vue 侧栏只承载“连接 → 数据库”导航，不再展开表列表；单击数据库选中，双击或按 Enter 在右侧打开。右侧主工作区采用两级标签：第一排是已打开的数据库，第二排高度更低，只显示当前数据库已打开的表；“全部表”入口展示当前库对象，双击表后加入第二排。切换侧栏时工作区仅隐藏而不销毁，连接折叠不再关闭 session；刷新页面会从 `sessionStorage` 恢复选择、数据库标签、表标签和 session ID，校验后复用，失效时自动重建。表数据页支持分页、排序、结构化筛选、宽类型序列化、16 MiB 响应预算和受控行写入。SQL 控制台支持 CodeMirror SQL 方言、单语句校验、只读事务、结果表格和写 SQL 二次确认。结构编辑器支持表创建删除、字段、索引和外键操作，以及 DDL digest/revision 审核、危险确认、MySQL partial/PostgreSQL 事务执行。视图、例程和触发器的高级可视化编辑、导入导出仍是后续增强项。

目标：

- 中文优先，不依赖第三方前端翻译。
- 原生 Vue + Element Plus 界面，不嵌入 iframe。
- 复用现有用户、主机、SSH 跳板、凭据 Vault 和工作区锁定机制。
- 首版支持 MySQL、MariaDB、PostgreSQL。
- 第二阶段支持本地 SQLite。
- 连接、数据库、数据、SQL 和表结构都由同一套 Jeex 权限模型控制。
- 默认服务端不链接 MySQL/PostgreSQL 驱动，沿用 `make server-database` 可选安装方式。

非目标：

- 首版不实现数据库间迁移、数据同步或 ER 自动布局。
- 首版不支持 MongoDB、Redis 等非关系型数据库。
- 首版不实现远程 SQLite 文件的并发编辑和 WAL 同步。
- 首版不在 UI 提供服务器账号/角色授权、定时备份恢复和数据库审计报表；这些操作如由 SQL 控制台执行，仍受写权限、危险 SQL 确认和审计约束。
- 不继续维护 DBAdminer fork。

## 2. 架构

```text
Vue Database Workspace
  ├── Connection Tree
  ├── Data / Structure / SQL Tabs
  ├── Context Menus and Dialogs
  └── JSON API Client
          │
          ▼
Go Database Module
  ├── Connection Manager
  ├── Session Manager
  ├── Schema Service
  ├── Query Service
  ├── Mutation Service
  └── Driver Adapters
        ├── MySQL / MariaDB
        ├── PostgreSQL
        └── SQLite (phase 2)
```

前端不直接拥有数据库连接、DSN、密码或驱动能力。所有数据库操作都必须经过用户鉴权、连接归属校验、工作区锁定检查和数据库权限策略。

## 3. 可选构建

数据库模块使用独立构建标签：

```text
database
```

构建入口保持：

```bash
make server-database
make install-server-database INSTALL_BIN=/path/to/jeex-terminal
```

默认 `make server` 只编译状态桩和连接管理 UI，不链接 MySQL/PostgreSQL 驱动。启用版编译 `-tags database`。

Docker 使用新的显式参数：

```text
JEEX_DATABASE=true
```

旧 `JEEX_DATABASE_ADMIN` 参数已删除；数据库组件只使用 `JEEX_DATABASE=true`。

## 4. Go 包结构

```text
internal/database/
├── manager.go
├── session.go
├── driver.go
├── types.go
├── validation.go
├── mysql/
│   ├── connector.go
│   ├── metadata.go
│   ├── query.go
│   └── ddl.go
├── postgres/
│   ├── connector.go
│   ├── metadata.go
│   ├── query.go
│   └── ddl.go
└── sqlite/              # phase 2
```

可选实现继续使用 build tags：

```go
//go:build database
```

无标签文件只提供状态、能力列表和 `ErrUnavailable`，不得引用第三方数据库驱动。

## 5. 驱动接口

所有驱动通过统一接口暴露能力，不把具体 SQL 泄漏到 API 层。

```go
type Driver interface {
    ListDatabases(ctx context.Context) ([]DatabaseInfo, error)
    ListObjects(ctx context.Context, database string) ([]ObjectInfo, error)
    DescribeTable(ctx context.Context, database, schema, table string) (TableInfo, error)
    Query(ctx context.Context, request QueryRequest) (QueryResult, error)
    PreviewChange(ctx context.Context, change SchemaChange) (DDLPreview, error)
    ApplyChange(ctx context.Context, change SchemaChange) (MutationResult, error)
}
```

驱动还必须声明能力集合：

```go
type Capabilities struct {
    MultipleDatabases bool
    Schemas           bool
    Views             bool
    Routines          bool
    Transactions      bool
    EditableData      bool
    AlterColumns      bool
    CreateIndexes     bool
    CreateForeignKeys bool
}
```

前端按能力集合显示按钮，而不是按驱动名称硬编码 UI。

新增数据库驱动必须提供独立 adapter、能力探测、类型映射、标识符引用、错误分类和同一组契约测试；前端只根据能力集合显示功能，不新增 `if driver === ...` 业务分支。驱动支持的能力不确定时按不支持处理，不能用数据库版本字符串猜测后直接发送 SQL。首版只交付 MySQL/MariaDB 和 PostgreSQL adapter，接口设计要为后续 SQL Server、Oracle、达梦等关系型驱动保留扩展空间。

## 6. 首版能力矩阵

| 功能 | MySQL / MariaDB | PostgreSQL | SQLite |
|---|---:|---:|---:|
| 多数据库 | 是 | 是 | 单文件 |
| Schema | 数据库即 schema | 是 | `main` / `temp` |
| 表 / 视图 | 是 | 是 | 第二阶段 |
| 函数 / 存储过程 | 是 | 是 | 第二阶段部分 |
| 数据分页 | 是 | 是 | 第二阶段 |
| 行编辑 | 是 | 是 | 第二阶段 |
| 增加字段 | 是 | 是 | 第二阶段 |
| 删除字段 | 是 | 是 | 第二阶段 |
| 重命名字段 | 是 | 是 | 第二阶段 |
| 修改字段类型 | 是 | 是 | 第二阶段 |
| 索引 / 外键 | 是 | 是 | 第二阶段 |
| SQL 控制台 | 是 | 是 | 第二阶段 |

首版认证基线为 MySQL 8.0/8.4、MariaDB 10.11/11.4、PostgreSQL 15–18，SQLite 第二阶段从 3.35 起。更老版本可以尽力兼容，但必须通过能力探测和集成测试后才显示对应按钮；不能只凭版本号字符串判定支持。CI 至少使用一个 MySQL、一个 MariaDB 和当前两个 PostgreSQL 主版本，发布说明列明当次实际认证版本。

## 7. 数据模型

现有 `database_connections` 表继续作为迁移基础，不删除、不改列名。新增字段通过 `ensureColumn` 迁移：

```text
group_name          TEXT NOT NULL DEFAULT ''
favorite            INTEGER NOT NULL DEFAULT 0
sort_order          INTEGER NOT NULL DEFAULT 0
driver_options_json TEXT NOT NULL DEFAULT '{}'
last_connected_at   DATETIME
last_error          TEXT NOT NULL DEFAULT ''
```

字段语义：

- `host_id` 是当前连接使用的 SSH 跳板主机。
- `db_host` 和 `db_port` 是从跳板主机视角看到的数据库地址。
- `database_name` 可为空；展开连接时先通过维护会话读取数据库列表，用户点击具体数据库后再建立目标库会话。空值不能解释成“允许跨库展示全部对象”。
- `password_enc` 使用 Vault 加密，任何列表接口都不得返回密文或明文。
- `read_write=0` 为默认只读模式。
- `driver_options_json` 只保存非敏感选项，例如时区、字符集、TLS ServerName 和 `maintenance_database`。

`maintenance_database` 仅用于数据库名留空时发现数据库列表。MySQL 可以不选库连接；PostgreSQL 的维护库默认是 `postgres`，部署环境没有该库时由用户在“更多设置”中改为实际存在的维护库。维护库连接失败时必须显示明确诊断，不能把“无法浏览数据库”笼统显示成 `invalid connection`。

新增查询历史表时，SQL 文本可能包含敏感数据。默认只保存在浏览器 IndexedDB；若后续实现服务端历史，必须提供显式开关并加密 SQL 文本。

## 8. API

所有新增接口使用 `/api/databases/v1` 前缀。标识符只作为 URL 查询参数或 JSON 字段传输，不拼进 SQL；连接 ID、session ID 和 preview ID 这类不透明值由服务端生成并作为路径参数或请求字段使用。

### 8.1 路由

```text
GET    /api/databases/v1/status
GET    /api/databases/v1/connections
POST   /api/databases/v1/connections
PUT    /api/databases/v1/connections/{id}
DELETE /api/databases/v1/connections/{id}
POST   /api/databases/v1/connections/{id}/test

POST   /api/databases/v1/connections/{id}/sessions
DELETE /api/databases/v1/sessions/{sessionID}
GET    /api/databases/v1/sessions/{sessionID}/status

GET /api/databases/v1/sessions/{id}/databases
GET /api/databases/v1/sessions/{id}/objects?database=&schema=&type=&q=
GET /api/databases/v1/sessions/{id}/table?database=&schema=&table=

POST   /api/databases/v1/sessions/{id}/rows/query
POST   /api/databases/v1/sessions/{id}/rows/insert
POST   /api/databases/v1/sessions/{id}/rows/insert/preview
POST   /api/databases/v1/sessions/{id}/rows/update
POST   /api/databases/v1/sessions/{id}/rows/update/preview
POST   /api/databases/v1/sessions/{id}/rows/mutate
POST   /api/databases/v1/sessions/{id}/rows/mutate/preview
POST   /api/databases/v1/sessions/{id}/rows/delete

POST   /api/databases/v1/sessions/{id}/query
POST   /api/databases/v1/sessions/{id}/query/explain
POST   /api/databases/v1/sessions/{id}/query/{requestID}/cancel
POST   /api/databases/v1/sessions/{id}/schema/preview
POST   /api/databases/v1/sessions/{id}/schema/apply

POST   /api/databases/v1/sessions/{id}/export
POST   /api/databases/v1/sessions/{id}/import/preview
POST   /api/databases/v1/sessions/{id}/import/apply
```

结构与数据写接口都使用 JSON body，不复用可被代理拆段的 `/{schema}/{table}` 路径。前端必须对查询参数做 URL 编码，但仍须由服务端重新校验归属、长度和 catalog 匹配。

### 8.2 通用响应

成功响应的 `data` 保存业务结果，`meta` 可选：

```json
{
  "data": {},
  "meta": {
    "request_id": "req_01J...",
    "server_time": "2026-12-12T09:30:00Z"
  }
}
```

失败响应不返回 SQL、DSN、密码或未经处理的驱动堆栈：

```json
{
  "error": {
    "code": "database_auth_failed",
    "message": "数据库用户名或密码错误",
    "retryable": false,
    "details": {
      "stage": "database_login"
    },
    "request_id": "req_01J..."
  }
}
```

时间统一使用 RFC 3339 UTC；JSON 字段使用 `snake_case`；null 和空数组语义保持稳定，不能有时返回 null、有时返回 `[]`。连接 ID、session ID、preview ID 和 request ID 都是不透明值，前端不得从中推断主机、用户或数据库。

### 8.3 连接与会话示例

创建连接时可以提交只写密码，响应只能返回 `has_password`：

```json
{
  "name": "订单库",
  "driver": "mysql",
  "host_id": "host_01J...",
  "db_host": "10.0.2.15",
  "db_port": 3306,
  "username": "app_rw",
  "password": "***",
  "database_name": "",
  "read_write": false,
  "group_name": "生产",
  "options": {
    "charset": "utf8mb4",
    "tls": {"mode": "verify-full", "server_name": "db.internal"}
  }
}
```

编辑时不提交 `password` 表示保留现有密码；显式提交空字符串表示清除密码。响应始终省略密码和密文，并返回 `has_password`、`has_driver_options` 和最近一次连接错误摘要。

打开一个目标库会话：

```http
POST /api/databases/v1/connections/conn_01J.../sessions
```

```json
{
  "database": "orders",
  "purpose": "workspace"
}
```

```json
{
  "data": {
    "session_id": "dbs_01J...",
    "driver": "mysql",
    "server_version": "8.4.3",
    "current_database": "orders",
    "expires_at": "2026-12-12T11:30:00Z",
    "capabilities": {
      "schemas": false,
      "views": true,
      "routines": true,
      "editable_data": true,
      "alter_columns": true,
      "create_indexes": true,
      "create_foreign_keys": true
    },
    "catalog_revision": "sha256:7fd0..."
  }
}
```

`database` 为空只允许用于维护会话和调用“读取数据库列表”。磁盘连接可以复用 SSH 通道，但目标库会话必须携带明确数据库；对象、行和结构接口拒绝没有目标库的调用，从根源上避免选择 `orders` 后仍展示所有库。

### 8.4 对象列表和数据页结构

对象列表只返回请求数据库内的对象：

```json
{
  "data": {
    "database": "orders",
    "schema": "public",
    "catalog_revision": "sha256:7fd0...",
    "items": [
      {
        "name": "order_items",
        "type": "table",
        "revision": "sha256:b812...",
        "row_estimate": 182430,
        "has_primary_key": true
      }
    ]
  }
}
```

可刷新、可空数据库名重连的元数据相应要包含 `requested_database`，前端将其与当前树节点比对，不一致时丢弃结果，防止慢请求把旧库结果写进新库节点。

数据页分页、排序和筛选统一使用以下结构。多个扁平筛选条件默认按 `AND` 组合，调用方可通过 `filter_logic: "or"` 切换为 OR；复杂条件使用 `filter_tree` 表达，最多嵌套 3 层：

```json
{
  "object": {"database": "orders", "schema": "public", "table": "order_items"},
  "page": {"number": 1, "size": 100},
  "sort": [{"column": "created_at", "direction": "desc"}],
  "filters": [
    {"column": "status", "operator": "eq", "value": "paid"},
    {"column": "created_at", "operator": "gte", "value": "2026-12-01T00:00:00Z"}
  ],
  "filter_logic": "and",
  "filter_tree": {
    "logic": "or",
    "groups": [
      {"logic": "and", "filters": [{"column": "status", "operator": "eq", "value": "paid"}, {"column": "region", "operator": "eq", "value": "cn"}]},
      {"logic": "and", "filters": [{"column": "status", "operator": "eq", "value": "pending"}, {"column": "region", "operator": "eq", "value": "us"}]}
    ]
  },
  "include_total": false,
  "expected_revision": "sha256:b812..."
}
```

- `page.number` 从 1 开始，`page.size` 只能取 100、500、1000、5000，并继续受响应字节上限约束。
- `sort.direction` 只能是 `asc` 或 `desc`，最多 3 列。
- `operator` 只能是 `eq`、`ne`、`lt`、`lte`、`gt`、`gte`、`contains`、`starts_with`、`ends_with`、`in`、`between`、`is_null`、`is_not_null`。
- `column` 必须与 `DescribeTable` 返回的列名精确匹配；值全部通过驱动占位符绑定。
- `include_total=false` 时允许不计算总行数，响应返回 `total: null` 和 `has_more`。只有慢查询风险可接受时才执行 `COUNT(*)`。

分页响应：

```json
{
  "data": {
    "columns": [
      {"name": "id", "db_type": "bigint", "nullable": false, "primary_key": true, "binary": false},
      {"name": "status", "db_type": "varchar", "nullable": false, "primary_key": false, "binary": false}
    ],
    "rows": [["9001", "paid"], ["9002", "pending"]],
    "row_keys": [{"id": "9001"}, {"id": "9002"}],
    "row_versions": ["sha256:91a0...", "sha256:2bc1..."],
    "page": {"number": 1, "size": 100, "returned": 2, "has_more": false, "total": null},
    "table_revision": "sha256:b812...",
    "duration_ms": 18,
    "truncated": false,
    "truncated_cells": []
  }
}
```

普通标量直接放在二维数组中；二进制、超长文本、几何和未知类型使用 CellValue 对象，至少包含 `kind`、`size` 和 `truncated`。文本单值默认最多 64 KiB，二进制只返回 Base64 预览；详情按行键和列名另取，不把大字段复制到整页。`row_keys` 与 `row_versions` 必须和 `rows` 等长，版本 hash 使用完整行的规范化值计算。

行编辑只允许有主键或“全部列非空且有唯一约束”的表。更新和删除必须携带 `row_keys` 中的原始键值和 `row_versions`；服务端在事务内重新读取该行并比较 hash，冲突时返回 `database_row_conflict`，由用户刷新后重试。没有稳定行键时禁用内联编辑，避免误改多行。单次批量写入最多 100 行，并同时校验预期表版本。

### 8.5 SQL 查询结果

```json
{
  "sql": "select id, status from order_items where id = ?",
  "args": ["9001"],
  "max_rows": 500,
  "timeout_ms": 30000,
  "request_id": "qry_01J..."
}
```

SQL 控制台可以提交原始 SQL，但原始 SQL 只能来自显式控制台入口；数据页、筛选、排序和对象列表永远不接受原始 SQL 片段。响应按执行顺序保留多个结果集：

```json
{
  "data": {
    "request_id": "qry_01J...",
    "result_sets": [
      {
        "index": 0,
        "command": "select",
        "columns": [{"name": "id", "db_type": "bigint", "binary": false}],
        "rows": [["9001"]],
        "returned": 1,
        "affected_rows": null,
        "truncated": false,
        "duration_ms": 12,
        "error": null
      }
    ],
    "total_duration_ms": 13,
    "canceled": false
  }
}
```

多语句执行遇到错误时保留已完成结果集及其顺序，并单独返回失败语句索引。取消接口携带创建查询时的 `request_id`；重复取消返回当前状态，不报参数错误。

`request_id` 由前端为每次执行生成随机值，服务端校验其格式、用户归属和 session 归属。同一 session 内复用一个仍活动或已完成的 request ID 返回 `409`，防止网络重试导致 SQL 重复执行；用户主动重试时生成新 ID。

### 8.6 结构变更与 DDL 预览

结构修改必须分成 preview 和 apply 两步。预览只存储标准化操作计划，不接受客户端提交的任意 DDL：

```json
{
  "kind": "alter_table",
  "object": {"database": "orders", "schema": "", "table": "order_items"},
  "expected_revision": "sha256:b812...",
  "operations": [
    {
      "kind": "add_column",
      "column": {
        "name": "库存备注",
        "type": "varchar(255)",
        "nullable": true,
        "default": null,
        "comment": "仓管备注"
      },
      "position": "after:status"
    }
  ]
}
```

支持的 operation：`create_table`、`drop_table`、`add_column`、`alter_column`、`rename_column`、`drop_column`、`create_index`、`drop_index`、`add_foreign_key`、`drop_foreign_key`。每个 operation 的未知字段一律拒绝，避免前后端版本不一致时静默执行错误计划。

`create_table` 除 `columns` 外还可携带 `indexes` 与 `foreign_keys`，服务端在同一预览中生成建表、索引和外键语句。建表仍作为单个顶层 operation，不与其他 `alter_table` operation 混用；外键本地字段必须来自本次新表字段，被引用对象在预览阶段校验。

预览响应：

```json
{
  "data": {
    "preview_id": "ddlp_01J...",
    "change_digest": "sha256:ad31...",
    "table_revision": "sha256:b812...",
    "transaction_mode": "none",
    "statements": [
      {
        "index": 0,
        "sql": "ALTER TABLE `orders`.`order_items` ADD COLUMN `库存备注` VARCHAR(255) NULL COMMENT '仓管备注' AFTER `status`",
        "risk": "low",
        "summary": "新增一个可空字段，不重写现有数据"
      }
    ],
    "warnings": ["MySQL DDL 不支持整体事务回滚，执行失败可能需要按现场状态继续修复"],
    "requires_destructive_confirmation": false,
    "expires_at": "2026-12-12T09:40:00Z"
  }
}
```

apply 请求只携带预览身份、摘要和危险操作确认：

```json
{
  "preview_id": "ddlp_01J...",
  "change_digest": "sha256:ad31...",
  "confirm_destructive": false
}
```

服务端将预览绑定到用户、session、目标对象和 TTL，默认 5 分钟。执行前重新读取结构并校验 `table_revision`；摘要、对象或结构任一变化都返回 `database_schema_conflict`，要求重新预览。删除字段、改类型、删除表、删除索引和外键必须让 `confirm_destructive=true`。

执行结果必须区分 `success`、`partial`、`conflicted` 和 `failed`。`partial` 响应包含已执行语句、失败语句、未执行语句、当前表结构和 `recovery_required`；前端不能显示成笼统的“参数错误”。

### 8.7 契约版本与前端协商

`GET /api/databases/v1/status` 在组件未编译时也必须正常返回，供设置页和侧栏显示安装状态：

```json
{
  "data": {
    "available": true,
    "contract_version": 1,
    "minimum_web_contract": 1,
    "build_tag": "database",
    "drivers": [
      {"name": "mysql", "family": "MySQL/MariaDB", "adapter_version": "1"},
      {"name": "postgres", "family": "PostgreSQL", "adapter_version": "1"}
    ]
  }
}
```

前端加载数据库工作台前先读取状态并校验契约主版本。版本不兼容时显示“服务端数据库组件与当前网页版本不一致，请刷新或升级后重试”，同时保留连接列表的只读状态，不能继续调用对象、数据或 DDL 接口，也不能把版本不匹配转成 `invalid agent message`。

同一主版本新增字段必须保持向后兼容；删除字段、修改字段语义或改变默认行为必须进入 `/v2`。服务端返回的未知响应字段由前端忽略，写请求中的未知结构字段按接口严格校验。可选组件、网页静态资源和 Docker 镜像发布说明必须记录当前契约版本。

## 9. 标识符、SQL 引用与输入边界

数据库名、schema、表名、列名、索引名和外键名必须作为独立字段传输，不能把 `database.table` 整串交给前端或 API 再拆开。统一规则如下：

- 已有对象必须先通过 catalog 精确匹配；匹配成功后由驱动按方言引用。中文、空格、连字符等数据库允许的既有名称不得被简单正则误判为非法。
- 新建对象名不能为空，不能包含 NUL 或控制字符，不能超过驱动和引擎的长度限制；长度按目标引擎限制的字节数计算。UI 可以给出常用字符建议，但最终合法性以方言校验器为准。
- MySQL/MariaDB 使用反引号并把内部反引号写成两个反引号；PostgreSQL 和 SQLite 使用双引号并把内部双引号写成两个双引号。禁止通过反斜杠拼接引用。
- 限定名必须逐段引用，例如 MySQL 的 `` `orders`.`order_items` ``、PostgreSQL 的 `"public"."order_items"`。不能依赖连接默认 schema 解决对象歧义。
- 查询值、筛选值和行写入值使用驱动占位符。标识符无法参数化，因此排序字段、筛选字段、外键列和 DDL 对象都必须先匹配 catalog 或已知能力白名单。
- 列类型只能由“已知基础类型 + 受限长度/精度选项”生成；默认表达式、生成列表达式和检查约束必须由方言解析器验证并序列化。首版不接受任意 SQL 表达式透传。
- 行写入定位列只能来自主键或全部非空且唯一的约束。更新和删除必须再次校验行键列、原值类型和单次行数上限。
- 对象名可包含 `/`、`?`、`#` 等 URL 特殊字符，因此复杂对象接口优先使用 JSON body 或查询参数，服务端仍需对长度、归属和 catalog 做二次校验。

任何“取表名拼 SQL”的路径都视为缺陷，即使上游看似已经做过正则验证。测试必须覆盖反引号、双引号、中文、空格、保留字、大小写敏感名称和超长标识符。

## 10. 连接测试、超时与诊断

测试连接使用临时资源，不写入连接状态，也不在响应中回显密码。请求可以携带尚未保存的只写配置；省略密码时使用该连接已保存密码：

```json
{
  "timeout_ms": 25000,
  "database": "",
  "password": "***"
}
```

测试按以下阶段执行，每个阶段单独计时并返回状态：

```text
validate_config     本地参数、驱动和权限检查                   2 秒
resolve_ssh_host    读取并校验跳板主机、认证材料               3 秒
connect_ssh         建立 SSH 连接和隧道                       10 秒
connect_database    建立数据库连接并完成 TLS 握手              8 秒
authenticate        登录、Ping，验证账号可用                   8 秒
inspect_metadata    读取版本、数据库列表或最小 catalog 探测     5 秒
```

总超时默认 25 秒、服务端硬上限 45 秒；各阶段是最大预算，不保证相加后仍等待这么久。超时、取消或失败必须立即关闭该阶段创建的 channel 和连接。认证失败不做自动重试，避免触发数据库账号锁定；网络错误只允许用户手动重试。

```json
{
  "data": {
    "ok": false,
    "failed_stage": "authenticate",
    "error_code": "database_auth_failed",
    "message": "数据库用户名或密码错误",
    "stages": [
      {"name": "validate_config", "status": "ok", "elapsed_ms": 1},
      {"name": "resolve_ssh_host", "status": "ok", "elapsed_ms": 4},
      {"name": "connect_ssh", "status": "ok", "elapsed_ms": 312},
      {"name": "connect_database", "status": "ok", "elapsed_ms": 88},
      {"name": "authenticate", "status": "failed", "elapsed_ms": 45}
    ],
    "server_version": null
  }
}
```

首版数据库连接必须绑定当前用户的 SSH Host，`resolve_ssh_host` 和 `connect_ssh` 不能跳过。未来增加“从 Jeex 服务端直接连接数据库”模式时，需要单独的数据迁移、权限确认和网络暴露提示，并复用相同 TLS 与诊断契约。成功测试至少验证登录和一次轻量 catalog 查询；数据库名为空时再读取数据库列表，维护库不存在应返回 `database_maintenance_database_missing`，并给出当前驱动的维护库设置入口。

## 11. 会话与连接池

- 一个已保存连接可以建立一个或多个逻辑会话，但服务端默认每个用户最多 8 个活动连接。
- SSH 和 `*sql.DB` 按用户 + 连接配置复用；数据库名变化不重复建立 SSH 连接。
- 每个连接可保留一个维护会话用于“数据库名留空”时的列表读取；对象、数据、SQL 和结构操作必须使用绑定具体数据库的 workspace 会话。
- PostgreSQL 的 workspace 会话绑定一个数据库，跨数据库操作必须切换目标并创建新会话；MySQL 即使用同一 TCP 连接可跨库，也仍按当前选中的单一数据库过滤对象。
- 会话设置空闲 TTL 和最大 TTL，超时后自动关闭。
- 当前服务端默认 session TTL 为 2 小时。折叠连接或切换侧栏不得删除 session；页面刷新后先用状态接口校验已保存 session，有效时复用，明确返回 `session_expired` 时自动重建一次。重建仍失败时保留 UI 状态并显示可重试错误，不能循环重连。
- 退出登录、锁定工作区或删除连接时立即释放相关会话。
- 查询取消使用请求 context；驱动不支持 socket deadline 时不得依赖 `SetDeadline`。
- MySQL 通过 SSH Channel 连接时保持 `ReadTimeout=0`、`WriteTimeout=0`，使用 context 和查询级超时。
- PostgreSQL 使用 pgx 的 context cancellation。
- 逻辑会话状态至少包含 `connecting`、`ready`、`busy`、`expired`、`closed` 和 `error`。状态接口返回当前数据库、活动查询数、最后活动时间和下一次过期时间，但不返回底层连接信息。

## 12. 查询策略

- 默认最大返回 500 行，用户可切换 100 / 500 / 1000 / 5000。
- 超大字段和二进制值使用摘要或长度限制，按需加载详情。
- 查询结果超过响应大小上限时返回截断标记，不把整个结果集放进内存。
- 前端结果表格复用 Element Plus `el-table`；超过 5000 行时使用虚拟滚动。
- 每个请求记录查询耗时、返回行数、是否截断和错误类型，不默认记录敏感 SQL 正文。
- 数据页查询使用驱动生成的结构化 SQL；SQL 控制台单独使用原始 SQL 通道，两者不共享“把用户输入拼进 WHERE”的实现。
- 查询日志只记录 hash、长度、语句类别、是否只读和错误码。需要保留正文时只允许写入浏览器本地历史，并支持一键清理和关闭。

### 12.1 值类型与 JSON 序列化

前端不能根据显示文本猜测数据库类型，驱动必须为每一列返回稳定的 `type_class`、数据库原始类型和附加属性：

| `type_class` | JSON 表示 | 说明 |
|---|---|---|
| `boolean` | JSON boolean | 布尔值 |
| `integer` | JSON number 或十进制字符串 | 超出 JavaScript 安全整数范围的 64 位整数必须用字符串 |
| `decimal` | 十进制字符串 | `DECIMAL` / `NUMERIC` 禁止转成浮点数 |
| `float` | JSON number | 非有限值按驱动能力转为 CellValue |
| `string` | JSON string | 普通、字符集、枚举和 UUID 文本 |
| `date` | `YYYY-MM-DD` | 不带时区 |
| `time` | `HH:mm:ss[.ffffff]` | 不带时区 |
| `datetime` | ISO 8601 或 RFC 3339 | 带时区类型必须携带偏移，不带时区类型不得伪造 `Z` |
| `json` | JSON value | 超过字段上限时使用截断 CellValue |
| `array` | JSON array | 元素继续按基础类型转换 |
| `binary` | CellValue | Base64 预览、原始 byte size 和截断状态 |
| `geometry` / `unknown` | CellValue | 保留原始格式标识和可读预览 |

会话建立时明确数据库时区：MySQL 使用 UTC 会话时区，PostgreSQL 使用 UTC；`TIMESTAMP WITHOUT TIME ZONE` / MySQL `DATETIME` 仍按不带时区值展示，避免浏览器擅自补时区。写回时按列元数据重新编码并校验长度、精度、小数位和溢出，不能把显示层格式化后的文本直接写回。

`NULL` 与字符串 `"NULL"` 必须可区分。二进制、非法 UTF-8、超长 JSON、几何和未知类型统一使用带 `kind`、`encoding`、`size`、`truncated` 的 CellValue，不使用不可靠的字符串前缀约定。推导列、生成列和只读列在列元数据中标记，前端禁止编辑。

### 12.2 事务、并发与写入语义

- 数据页的新增、更新、删除默认按单次请求自动提交；一次请求包含多行时必须在同一个数据库事务内全部成功或全部失败。
- SQL 控制台首版固定使用数据库默认隔离级别。写模式下如提供手动事务，逻辑 session 必须固定到一条底层 `*sql.Conn`，显示“事务未提交”，空闲 5 分钟或 session 关闭时自动 `ROLLBACK`。
- 手动事务期间不能把该连接归还池；MySQL DDL 隐式提交，因此手动事务内执行 DDL 必须拒绝或结束事务前明确警告。只读会话的每次 SQL 控制在数据库侧只读事务中运行。
- 每个 workspace 会话默认只允许一个活动执行；再次执行返回 `database_session_busy`，用户可以先取消。后续如需并行结果窗口，应创建新的逻辑 session，不能并发复用同一事务连接。
- 取消是尽力而为：服务端发送驱动取消信号并标记 canceled，但必须等驱动确认；客户端断线不能证明数据库已停止执行。结果未知时显示“取消请求已发送，请刷新确认”，不能谎报成功。
- 表 revision 防止结构变化，row version 防止行被并发修改；两者冲突都要求用户刷新。批量删除和危险更新必须在 UI 二次确认，写模式关闭时前后端同时拒绝。

### 12.3 EXPLAIN 与执行计划

SQL 控制台提供“解释查询”入口，请求体和正常查询相同，但服务端只接受当前方言可识别的只读语句。响应统一放在 `result_sets` 中，并增加：

```json
{
  "format": "text",
  "plan": "...",
  "plan_warnings": [],
  "analyze": false
}
```

首版只执行普通 `EXPLAIN`。`EXPLAIN ANALYZE` 会真实运行查询，必须单独提示、默认不启用，并且只允许通过只读事务执行。计划原文按驱动格式展示，前端只负责代码高亮和复制，不解析后重写执行。

### 12.4 导入、导出与数据边界

- 导出支持当前分页、当前查询结果和整表流式导出，首版格式为 UTF-8 CSV 与 JSON；SQL dump、Excel 和跨库迁移不在首版范围。
- 整表或大结果导出由服务端流式返回，使用 `Content-Disposition` 下载，不先写项目临时目录。导出前检查读取权限和导出行数上限，并写入审计事件。
- CSV 默认提供防公式注入选项，对以 `= + - @` 等开头的单元格进行转义；用户关闭时必须看到安全提示。NULL、空字符串、换行、引号和二进制预览必须有明确编码规则。
- 导入首版仅支持单个表的 CSV/JSON。流程固定为“上传或选择文件 → 解析预览 → 列映射与类型校验 → 错误行报告 → apply”，apply 时整批事务执行，任何一行失败默认全部回滚。
- 导入文件默认上限 25 MiB、10 万行和单批 500 行；超限在 preview 阶段拒绝。需要跨 preview/apply 暂存时只能写入项目 `.tmp/database-import/<随机 token>/`，目录权限 0600、默认 15 分钟过期，请求结束、取消、服务关闭和启动清理时都必须删除；禁止写系统 `/tmp`，也不保留原始文件名作为服务端路径。
- 导入导出都绑定当前用户、session、数据库、表结构和 schema revision。preview 过期、目标表结构变化或权限关闭后不能继续 apply。

右侧对象列表中的视图、函数、存储过程和触发器首版支持查看元数据与定义、复制 DDL 和通过 SQL 控制台维护；结构化编辑器先覆盖表、列、索引和外键。第二阶段再评估视图与例程的专用编辑表单。

## 13. 前端工作区

左侧连接树保持 `我的连接`：

```text
连接
└── 数据库
```

左侧不展开表、视图、函数或存储过程。对象列表只在右侧数据库工作区显示。

### 13.1 连接与对象浏览规模

- 左侧侧栏是数据库工作的主入口，连接树支持分组、收藏、排序、复制连接和折叠状态；一个用户可以保存多个同名连接，名称仅用于展示，操作始终使用不透明连接 ID。
- 默认每个用户最多保存 50 个连接；列表超过 100 个分组节点或连接时使用虚拟滚动和搜索。复制连接不复制数据库密码，需用户显式选择“连同已保存密码复制”。
- 数据库列表和对象列表由服务端分页或限制首次加载数量：首屏最多 1000 项，返回 `has_more`，搜索词由服务端过滤并在输入停止 250ms 后请求。不能在浏览器一次加载大型库的全部对象后再本地筛选。
- 右侧对象页按表、视图、函数、存储过程和触发器分组，支持筛选、搜索和折叠。系统库、系统 schema、临时对象默认隐藏，并提供“显示系统对象”开关。
- 数据库和右侧对象页都要有 `loading`、`empty`、`ready`、`error`、`expired` 状态。失败时保留页面框架和同级已加载内容，在原地显示中文原因和重试按钮。
- 连接测试、展开、打开表和执行查询是独立异步任务；一项失败不能让整个工作台白屏，也不能锁死其他连接。

### 13.2 工作流与空状态

完整打开流程固定为：选择左侧“数据库” → 选择或新建连接 → 连接测试/建立维护 session → 展开数据库列表 → 双击某个数据库 → 在右侧增加数据库标签并展示该库对象。左侧单击只更新选中状态，不展开对象或渲染节点内 loading。任何一步失败都停留在当前层并显示原因，不能先打开空白 iframe 或大白屏弹窗。

界面至少提供以下空状态：

- 可选组件未编译：展示安装方式和服务端状态，不在浏览器尝试加载数据库驱动。
- 没有连接：展示“新建连接”和权限说明。
- 没有数据库权限：展示数据库账号缺少 SHOW/metadata 权限的诊断，不伪装成空数据库。
- 数据库为空：展示该库名称和新对象入口；有写权限时才显示创建表按钮。
- 表没有行：保留列头、筛选和插入入口，不关闭数据页。
- session 过期：保留连接、库、表、标签和筛选选择，自动重建一次；失败时显示“重连”按钮。
- 契约版本不匹配：显示刷新/升级提示，不继续请求不兼容接口。

所有“参数错误”必须定位到字段，例如“端口必须在 1–65535”“数据库名不能包含 NUL 字符”。对话框和抽屉关闭时清理定时器、取消未完成请求和 focus trap；主工作区已有结果不能因关闭连接编辑器而丢失。

### 13.3 键盘、主题与可访问性

- 连接树支持方向键展开/折叠、Enter 打开、Delete 前确认；`Shift+F10` 或菜单键打开与鼠标右键相同的中文菜单。
- 对话框具备焦点锁定、Esc 关闭、初始焦点和关闭后焦点恢复；错误摘要使用可被读屏器朗读的 `aria-live` 区域。
- 右键菜单、禁用状态和颜色风险标识不能只依赖颜色；删除和结构修改同时使用文本、图标和确认步骤。
- 浅色、深色和强调色通过同一套语义 CSS 变量驱动，代码编辑器、结果表、菜单、弹层和滚动条保持可读对比度。禁止在组件内写死与主题冲突的背景色。
- 尊重 `prefers-reduced-motion`；加载动画只表示状态，不阻塞交互。窄侧栏和移动宽度下改为抽屉或上下布局，结果表继续支持横向滚动。
- 图标按钮必须有中文 `aria-label` 和 tooltip；纯图标复制、刷新、关闭按钮不能成为读屏器的空白项。

主工作区标签：

- 第一级标签横向展示已打开数据库，标题使用数据库名，完整连接名放入 tooltip；关闭数据库标签时同时关闭该库的表标签。
- 第二级标签高度低于第一级，只展示当前数据库已打开的表；有 schema 时显示 `schema.table`，完整 `connection/database/schema.table` 放入 tooltip。
- “全部表”是第二级左侧固定入口，用于返回当前数据库对象页；双击对象页中的表会在第二级新增标签。
- 表内页签包含 `数据`、`字段`、`索引` 和 `外键`。
- 表工具栏提供增删数据行、修改结构、删除表和 SQL 控制台入口。
- 双击左侧数据库或切换右侧数据库标签只切换对象页上下文，不清空已打开的表标签；每个标签独立保存 connection、session、database、schema、分页、筛选、排序和当前子页签。
- 右侧工作区正文、表格、按钮、状态栏和弹窗输入统一使用可读字号；正文/表格不低于 13px，辅助信息不低于 12px，不使用 8–10px 的字号换空间。

右键菜单必须原生中文：

- 打开数据
- 查看结构
- 修改结构
- 打开 SQL
- 复制名称
- 导出数据
- 刷新对象

连接编辑器继续采用 HostDialog 的紧凑模式。第一屏显示名称、驱动、目标地址、端口、用户名、密码和可选数据库名；跳板机、TLS、字符集、维护库、连接超时、只读模式和高级驱动参数收进可折叠的“更多设置”。保存、测试中、失败阶段和重试结果都在当前弹窗内展示，不能关闭后只剩空白状态。

所有数据库弹窗、确认框和错误提示都由 Vue/Element Plus 渲染，不使用浏览器原生确认框。

数据库树、结果表和对象页使用自定义中文右键菜单；仅在命中数据库对象或单元格时拦截浏览器 `contextmenu`，输入框和可正常选中文本的区域保留浏览器菜单。菜单项按当前连接能力、只读状态和对象类型禁用，避免点了以后才返回“不支持”。

数据库工作台必须位于左侧主导航，可同时保存多个连接、分组、收藏和排序；“设置”里只展示组件是否启用、版本、已打开会话、存储占用和初始化状态，连接管理与业务操作不放进设置。连接和数据库展开、双击打开及上下文菜单完全由 Vue 实现，主题变量、浅色/深色和强调色在该组件内部生效。连接行只显示驱动图标、连接名和打开状态颜色；数据库行只显示数据库图标与名称，使用紧凑缩进和逐级浅底色，不展开表、不显示记录数、不使用贯穿整列的竖线。

计划中的前端文件边界：

```text
web/src/features/database-workspace/
├── DatabaseWorkspace.vue
├── api.ts
├── types.ts
├── state.ts
├── connection-tree/
├── table-data/
├── schema-editor/
├── sql-console/
└── components/
```

旧的 `features/database-admin/`、iframe、主题桥接与专用测试已删除，数据库 UI 统一位于 `database-workspace/`。

### 13.4 Navicat 对标与右侧工作台重构规范

本节是后续右侧数据库工作台的界面和交互基线。目标是建立数据库客户端用户熟悉的工作流，并保持 Jeex 的中文、安全模型和主题体系。像素、图标和品牌视觉不复刻 Navicat，但列表、标签、编辑、结构设计和右键菜单的行为应保持一致的可预测性。

#### 13.4.1 对标原则

- **对象上下文清晰。** 当前连接、数据库、schema、表和子页签必须始终可见，所有请求和写入都绑定当前标签自己的上下文。
- **主框架稳定。** 切换对象、刷新数据或等待请求时，不反复销毁顶部标签、工具栏、列头和状态栏。
- **浏览与编辑分离。** 浏览状态以低干扰为主；进入新增或编辑后，才显示输入控件、保存和取消。
- **常用操作就手。** 打开、刷新、新增、编辑、删除、筛选和复制通过固定按钮、右键菜单及快捷键都能完成。
- **修改可回退。** 数据结构修改先形成本地草稿，统一预览 SQL 后提交；未保存状态必须可见、可取消、可恢复。
- **危险操作显式化。** 删除行、删除字段、删除表和覆盖结构等操作有明确风险提示，不与普通保存混淆。
- **框架反馈局部化。** 查询数据时在网格内部显示进度；刷新对象时只刷新对象列表；不能把整个工作区替换成居中的 loading 页面。
- **键盘和鼠标同等可用。** 双击、Enter、右键、菜单键和常用快捷键形成完整闭环。

#### 13.4.2 当前实现差距

| 区域 | 当前实现 | 主要问题 | 目标 |
|---|---|---|---|
| 左侧导航 | 连接可展开为数据库，表只在右侧显示 | 已达到本轮导航要求 | 保持平铺、紧凑、无节点内 loading |
| 数据库标签 | 第一级显示数据库名 | 标签操作和状态表达仍较少 | 增加当前状态、未保存提示、关闭确认和溢出滚动 |
| 表标签 | 第二级显示当前数据库已打开的表 | 关闭按钮长期显示，未保存状态不可见 | 关闭按钮悬停显示；脏标签显示状态点；关闭前确认 |
| 对象页 | 通用表格列出名称、类型、schema 和估算行数 | 入口少，主要依赖双击 | 增加类型筛选、搜索、右键菜单、当前行操作和 Enter 打开 |
| 表页面横条 | 顶部工具栏、两级标签、表标题、数据/字段页签、筛选栏分别占行 | 固定区域偏多，数据可视面积被压缩 | 合并表标题与子页签，压缩筛选栏，统一固定框架 |
| 数据网格 | 主要展示值和通用排序 | 缺少行选择、当前行、列菜单、复制和编辑入口 | 形成可操作的数据编辑器 |
| 新增与编辑数据 | 使用覆盖整个应用的表单弹窗 | 字段多时滚动很长，与数据行脱离 | 使用网格内草稿行和底部固定行编辑器 |
| 编辑状态 | 没有清晰区分浏览、修改、新增和脏数据 | 用户不知道当前是否正在编辑、是否可安全离开 | 建立明确状态机和保存/取消流程 |
| 筛选 | 单字段包含筛选 | 复杂条件无法组合 | 多条件 AND/OR、为空、不等于、区间、前后缀等 |
| 排序与列状态 | 支持点击表头排序 | 列宽、隐藏列和滚动位置不持久 | 增加列菜单和标签级视图状态持久化 |
| 结构查看 | 有字段、索引、外键网格 | 信息可读，但入口和编辑状态分离 | 统一到表设计器框架 |
| 修改结构 | 独立弹窗，再进入字段/索引/外键子弹窗 | 跨多个弹窗，操作链路过长 | 单一表设计器，内部页签和底部行编辑器 |
| 创建表 | 表名、单个字段表单、字段列表、DDL 预览 | 添加多个字段需要反复操作，视觉上仍是普通表单 | 表名、字段网格、索引、外键、SQL 预览统一设计器 |
| 连接新增/编辑 | 常规字段在上，低频字段折叠 | 已具备基础紧凑结构，但分区和固定操作栏不足 | 常规、SSH、TLS、高级分区；测试/取消/保存固定 |
| 右键菜单 | 左侧连接和数据库已有中文菜单 | 右侧对象、标签、数据行和单元格不完整 | 按对象类型提供完整上下文菜单 |
| 加载 | 对象页和数据页会整块显示中心 loading | 页面跳动明显，无法保留上下文 | 网格骨架、局部进度、刷新按钮状态和旧数据保留 |
| 状态栏 | 展示驱动、session、对象数、标签数 | 信息与当前操作关联较弱 | 展示当前对象、记录/选中行、可写状态、编辑状态和耗时 |
| 快捷键 | 只有少量默认控件行为 | 无法高效连续编辑 | Enter、F2、Delete、Ctrl+S、Esc、Ctrl+C/V、Ctrl+F、Shift+F10 |

#### 13.4.3 目标信息架构

对象浏览状态：

```text
┌ 顶部上下文：连接名 / 数据库名                              刷新 新建表 新建查询 ┐
├ 第一级标签：live_com | orders | reporting                                     ┤
├ 第二级标签：全部表 | users | orders_view                                      ┤
├ 对象工具栏：搜索 [全部] [表] [视图] [函数] [例程]                 刷新 列设置 ┤
├                                                                               ┤
│ 对象网格：名称 | 类型 | Schema | 注释/摘要 | 更新时间                         │
│                                                                               │
└ 状态栏：当前数据库 | 128 个对象 | 可写 | 已加载耗时                          ┘
```

数据浏览状态：

```text
┌ 顶部上下文                                                          全局操作 ┐
├ 第一级数据库标签                                                              ┤
├ 第二级表标签                                                                  ┤
├ 表标题：users              数据 | 字段 | 索引 | 外键        新增行 刷新 关闭 ┤
├ 查询栏：快速搜索 | 筛选条件 | 排序 | 列显示 | 分页大小                        ┤
├                                                                               ┤
│ 数据网格                                                                      │
│                                                                               │
├ 状态栏：当前行 2 | 返回 100 行 | 无未保存修改 | 可写 | 8 ms                   ┘
```

数据编辑状态：

```text
┌ 表标题：users              数据 | 字段 | 索引 | 外键               编辑中      ┤
├ 查询栏                                                                        ┤
├                                                                               ┤
│ 数据网格                                                                      │
│                                                                               │
├ 行编辑器：id [9001]  status [paused]  updated_at [2026-12-12 12:00:00]       ┤
│           字段类型和校验信息                         还原  取消  保存修改      │
└ 状态栏：正在编辑主键 9001 | 3 个字段已修改 | 存在未保存修改                   ┘
```

结构设计状态：

```text
┌ 表设计器：users                                     数据库：live_com          ┤
├ 字段 | 索引 | 外键 | 选项 | SQL 预览                                          ┤
├ 字段网格：[名称] [类型] [长度] [允许空] [默认值] [主键] [自增] [注释] [顺序]  ┤
├ 当前字段编辑器：类型细节、字符集、排序规则、生成表达式、校验信息              ┤
├ 待提交修改：新增 note 字段 | 修改 status 默认值                              ┤
└ 撤销全部  查看 SQL  应用修改                                                  ┘
```

#### 13.4.4 组件边界

后续拆分为可独立测试的组件，避免所有逻辑继续堆在 `DatabaseMainWorkspace.vue` 中：

| 组件 | 职责 | 不应承担 |
|---|---|---|
| `DatabaseNavigationPane` | 连接分组、数据库平铺导航、选中和双击打开 | 表对象获取、数据查询 |
| `DatabaseTabs` | 数据库标签、当前状态、关闭和脏状态汇总 | 表数据加载 |
| `TableTabs` | 当前数据库的表标签和“全部表”入口 | 跨数据库混排 |
| `WorkbenchToolbar` | 当前数据库的刷新、新建表、SQL 等全局操作 | 表行编辑状态 |
| `ObjectExplorer` | 对象搜索、类型筛选、排序、右键菜单和打开对象 | 连接配置 |
| `TableFrame` | 表标题、子页签、固定工具栏和状态汇总 | 具体网格实现 |
| `DataGrid` | 选择、列宽、排序、单元格显示、复制、右键菜单 | 提交 DDL |
| `RecordEditor` | 浏览/修改/新增状态、字段输入、校验、保存和取消 | 全局标签管理 |
| `FilterBuilder` | 条件组合、操作符、参数校验和筛选摘要 | 直接拼 SQL |
| `DatabaseDesignerDialog` | 创建、修改和删除表；字段/索引/外键最终草稿、差异操作、DDL 预览和应用 | 通用数据行编辑 |
| `ConnectionDialog` | 连接配置分区、测试、保存和错误定位 | 连接列表长期状态 |
| `DatabaseStatusBar` | 当前对象、行数、编辑状态、可写状态和耗时 | 业务请求 |
| `DatabaseContextMenu` | 按上下文生成受控菜单动作 | 保存原始 DOM 或任意 HTML |

建议文件边界：

```text
web/src/features/database-workspace/
├── DatabaseWorkspace.vue
├── DatabaseMainWorkspace.vue          # 只负责组合工作台
├── DatabaseDesignerDialog.vue         # 创建/修改/删除表统一设计器
├── DatabaseDesignerTabs.vue           # 设计器共享页签与键盘交互
├── database-context.ts                # 上下文 ID、标签和 key 规则
├── database-workbench-state.ts        # 浏览/编辑/草稿状态机
├── navigation/
├── database-tabs/
├── table-tabs/
├── object-explorer/
├── data-grid/
├── record-editor/
├── filter-builder/
├── schema-designer/
├── sql-console/
├── context-menu/
└── status-bar/
```

#### 13.4.5 标签与上下文状态

每个数据库标签至少保存：

```text
connection_id
session_id
database
title
active_table_id
object_query
object_type_filter
last_opened_at
```

每个表标签至少保存：

```text
connection_id
session_id
database
schema
object_name
object_type
active_section
page
page_size
sort[]
filters[]
search_text
column_layout[]
selected_row_key
edit_mode
dirty
error
```

状态要求：

- 标签 ID 使用 connection、database、schema 和 object 组成的稳定 key，不能只使用显示名称。
- 同一个数据库重复双击时复用现有标签；同一个表重复打开时激活现有标签。
- 数据库标签切换时，第二级表标签只显示该数据库的表，并恢复该数据库上次激活的表。
- 表标签关闭后，优先激活同数据库左侧相邻标签；没有表时回到“全部表”。
- 数据库标签关闭时，关闭其下所有表标签；存在脏数据时先聚合确认。
- 报告错误、session 重建和刷新页面都不能改变标签 key。

#### 13.4.6 鼠标与标签交互

| 目标 | 单击 | 双击 | Enter | 右键 |
|---|---|---|---|---|
| 连接 | 选中并展开/收起数据库列表 | 与单击一致，不直接打开业务页 | 展开/收起 | 测试、编辑、复制、刷新、删除 |
| 数据库 | 只更新左侧选中状态 | 在右侧打开或激活数据库标签 | 在右侧打开 | 打开、SQL、创建表、复制名称、刷新 |
| 对象行 | 选中当前对象 | 打开表、视图或例程工作区 | 打开当前对象 | 打开、查看/修改结构、SQL、复制、刷新 |
| 数据库标签 | 激活数据库和上次表标签 | 无额外动作 | 激活 | 关闭、刷新全部表、复制名称 |
| 表标签 | 激活表并恢复视图状态 | 可重命名显示别名，后续能力 | 激活 | 关闭、关闭其他、关闭右侧、刷新、复制全名 |
| 数据行 | 选中并设置当前行 | 进入编辑状态 | 编辑当前单元格或行 | 复制行、插入行、删除行、按值筛选 |
| 数据单元格 | 选中单元格 | 编辑单元格或打开详情 | 开始编辑 | 复制值、粘贴、设为 NULL、筛选 |

双击数据库后，左侧继续保留已选底色。右侧切换数据库标签时，通过受控事件同步左侧选中状态。左侧和右侧不能各自保存一个互相不一致的“当前数据库”。

#### 13.4.7 对象列表规范

- 搜索框只搜索当前数据库对象，停止输入 250ms 后请求；清空后恢复完整结果。
- 类型筛选提供全部、表、视图、物化视图、函数和例程；筛选条件写入数据库标签状态。
- 默认列建议为对象名、类型、Schema、注释或摘要、更新时间。估算行数可以放在列设置中，默认不突出显示。
- 当前选中行必须有连续底色，不能只给对象名文字变色。
- 双击对象打开，Enter 打开当前行；函数和例程进入 SQL 或定义查看，不创建表标签。
- 对象网格加载中保留搜索栏、列头和已有结果，在网格顶部显示细进度条；首次加载可以使用固定行高的骨架。
- 刷新对象后尽量保留当前对象；目标对象不存在时显示“对象已被删除”，并关闭对应表标签前的未保存流程。
- 十万级以下对象优先服务端搜索；浏览器不为未显示对象创建复杂行组件。

#### 13.4.8 数据页浏览规范

- 数据网格始终显示列头。加载新页时保留当前列头、筛选和滚动容器。
- 分页默认 100 行，支持 50、100、500、1000 和 5000；标签内记住用户选择。
- 排序支持多列扩展设计，首版至少保留现有单列排序，API 和前端状态使用数组结构。
- 当前行使用清晰底色；多选需要显示计数。没有稳定行键时允许多选复制，但禁止批量更新和删除。
- 单元格显示值不能按内容推断类型。NULL 使用统一斜体标记；空字符串、二进制、JSON、超长文本有明显区别。
- 双击单元格进入编辑；双击行空白区域进入底部行编辑器。只读连接禁用两种入口。
- 右键单元格提供复制值、复制整行、设为 NULL、按该值筛选、查看完整内容。写操作按权限禁用。
- 列菜单提供隐藏当前列、显示全部列、固定列、复制列名和按列排序。列宽和显示状态按表标签保存。
- 刷新数据保留筛选、排序、分页、列布局和当前行 key；当前行消失时定位到相邻行。
- 编辑未保存时发起刷新、切换分页或关闭标签，需要确认。

#### 13.4.9 数据新增与编辑

数据页采用“单元格双击编辑 + 多行待提交草稿 + 底部行编辑器 + 全局保存栏”，与现有 row version 和批量 mutation 契约保持一致。

进入状态：

- 点击“新增行”在网格顶部插入草稿行，并打开底部编辑器。
- 双击已有数据单元格直接进入该单元格的类型化编辑器；双击行空白区域或按 F2 打开底部行编辑器。
- 编辑器固定显示字段名、类型、NULL、默认值、当前值和字段级错误。
- 用户在多个单元格、多个行上的修改进入当前表标签的 pending changes；网格中已修改单元格显示背景和角标。
- JSON、二进制、超长文本通过小型详情浮层打开；普通字段在单元格或底部编辑器中就地编辑。
- 主键列、生成列和只读能力由后端能力决定是否禁用。

类型化输入：

| 列类型 | 编辑器 | 规则 |
|---|---|---|
| 普通字符串 | 单行文本输入 | 保留空格，支持 NULL，长度异常由字段校验提示 |
| 长文本 | textarea 或详情浮层 | 单元格显示摘要，失焦不截断原值 |
| 整数/Decimal/浮点 | 数字输入 | 保留 Decimal 文本精度；非法字符、NaN、Infinity 禁止提交 |
| 布尔 | 下拉选择 | true / false / NULL，不把字符串 `"false"` 当布尔真 |
| enum/set | 下拉选择 | 从 `data_type` 解析可选项；解析失败时退回文本输入 |
| date | 日期选择 | 使用 `YYYY-MM-DD`，不进行时区转换 |
| time | 时间选择 | 保留秒和数据库原始精度 |
| datetime/timestamp | 日期时间选择 | 显示时仅用于输入，提交时使用约定格式和时区规则 |
| JSON | JSON textarea/详情编辑器 | 提交前解析校验，保留对象和数组结构 |
| binary | Base64 详情编辑器 | 显示字节大小，普通网格只显示摘要 |

待提交修改：

- 每个表标签维护独立的 `pendingChanges`，以稳定行 key 聚合同一行上的多个字段修改。
- 同一单元格再次编辑时覆盖该字段尚未保存的值，不能生成两个重复 mutation。
- 全局编辑工具条在存在修改时显示“取消修改”和“保存修改”，并显示修改行数与字段数。
- 取消修改恢复当前页服务端返回的原值，存在修改时二次确认；只清空 pending changes，不发送写入请求。
- 切换分页、排序、筛选、刷新或关闭脏标签时，保存和取消入口保持可见，并在丢弃修改前确认。
- 没有主键、唯一稳定键、列生成、只读连接或表 revision 失效时，禁止进入可提交编辑状态并说明原因。

保存与取消：

- 保存只提交 pending changes 中实际变化的字段；新增行提交用户明确包含的字段。
- 点击“保存修改”先调用服务端 mutation preview，服务端基于当前表结构、row keys、values 和 row versions 生成**具体 SQL**。
- 确认框展示每条 SQL、目标行数、字段数、风险提示和 revision 摘要；前端不得自行拼接用于确认的 SQL。
- 用户取消确认框时不执行任何写入，pending changes 保持不变。
- 用户确认后使用同一份 payload 调用 apply；服务端再次校验表 revision、行版本、字段类型和写权限后才在事务中执行。
- 只读、没有稳定行键、版本冲突、字段校验失败和能力不支持时，保存按钮禁用或显示明确原因。
- 保存中锁定重复提交，但仍允许取消未发送的本地修改。
- 保存成功后重新查询当前页并保留当前行定位；新增成功默认定位到新行或第一页。
- 保存失败保留草稿和输入内容，错误显示在字段或编辑器摘要中，不关闭编辑器。
- 取消修改恢复服务端值；有修改时先确认。Esc 只在没有嵌套弹层时执行取消。
- `Ctrl+S` 保存，`F2` 编辑，`Delete` 删除当前选中行，`Ctrl+Z` 首版只恢复当前字段输入，不做跨请求事务撤销。
- 同一批 update 在单个数据库事务中执行；任一行版本冲突时整批回滚，不能返回部分成功。

脏数据：

- 表标签状态由 `clean`、`editing`、`adding`、`saving`、`conflict` 和 `error` 组成。
- `editing` 或 `adding` 且值发生变化时，标签显示未保存圆点。
- 关闭脏标签、关闭数据库标签、刷新页面、锁定工作区或切换账号前必须确认。
- 浏览器刷新不能恢复未提交的数据库修改草稿；如需草稿恢复，只保存非敏感字段内容到 `sessionStorage`，并明确标注“未提交本地草稿”。

#### 13.4.10 筛选与查询栏

筛选构建器使用结构化条件，不直接让用户输入 SQL：

```text
[status] [等于] [active]                         AND
[created_at] [大于等于] [2026-01-01 00:00:00]    AND
[deleted_at] [为空]
```

能力要求：

- 操作符至少包括等于、不等于、包含、开头是、结尾是、为空、不为空、大于、大于等于、小于、小于等于。
- AND 为默认组合；工具栏可切换为 OR（满足任一），并支持多个条件组及 `(A AND B) OR (C AND D)` 的嵌套组合。
- 每个条件可单独删除，工具栏显示筛选数量和摘要，提供一键清空。
- 日期、布尔、Decimal、JSON 和二进制值使用类型化控件和校验，不把全部值当字符串提交。
- 快速搜索与高级筛选分开：快速搜索在所有可见文本列中查询；高级筛选指定字段和操作符。
- 当前 API 暂不支持的条件必须在 UI 中隐藏或禁用，不能生成被服务端拒绝的请求。

#### 13.4.11 表结构设计器

修改结构和创建表共用 `DatabaseDesignerDialog`，通过 `mode=alter|create|drop` 区分：

- 顶部显示表名、数据库、schema、字符集和表注释。
- 页签固定为字段、索引、外键、选项和 SQL 预览；不支持的页签按能力隐藏。
- 字段页使用网格，列为名称、类型、长度/精度、允许空、默认值、主键、自增、生成表达式、字符集/排序规则、注释和位置。
- 单击字段选中，双击或 Enter 打开紧凑属性编辑器；创建、修改和删除共用同一套字段表单。
- 支持添加、复制、删除和上下调整字段。调整顺序必须进入结构草稿，最终通过 `position` 操作提交。
- 索引页支持索引名、字段顺序、唯一、主键和类型；外键页支持本地字段、目标 schema、目标表、目标字段和更新/删除规则。
- 所有修改先写入本地 draft，显示待提交数量和摘要；只有点击“应用修改”才调用 preview/apply。
- SQL 预览显示完整语句、风险等级、事务模式和 warning。修改 digest、revision、目标对象或危险确认变化后必须重新预览。
- 取消、切换表标签、关闭数据库或刷新页面时，存在结构草稿必须确认。
- 应用成功刷新表结构、对象列表和当前数据；部分失败显示已执行、失败和未执行语句，并立即读取实际结构。
- 创建表模式没有初始 revision；创建成功后打开新表的表标签，并刷新对象列表。

#### 13.4.12 连接新增与编辑

连接弹窗固定为：

```text
┌ 新建数据库连接 / 编辑数据库连接 ───────────────────────────────┐
│ [常规] [SSH 跳板] [TLS] [高级]                                  │
│                                                                   │
│ 名称        驱动         地址         端口                       │
│ 用户名      密码         可选数据库名                             │
│                                                                   │
│ 当前分区的内容和字段级错误                                       │
├───────────────────────────────────────────────────────────────────┤
│ 测试状态/失败阶段                         测试连接  取消  保存     │
└───────────────────────────────────────────────────────────────────┘
```

- 常规分区显示名称、驱动、地址、端口、用户名、密码和可选数据库名。
- SSH 分区显示跳板主机、认证来源和连接状态；不能保存时自动复制明文密码。
- TLS 分区显示模式、ServerName 和 CA，先提供安全默认值和紧凑高级设置。
- 高级分区显示维护库、字符集、时区、超时、只读和驱动参数。
- 低频分区使用页签或折叠区，但底部操作栏始终固定，不随表单滚动。
- 保存和测试都显示阶段化结果；失败字段自动定位，焦点回到第一个错误。

#### 13.4.13 右键菜单

对象页菜单：

- 打开
- 打开数据
- 查看结构
- 修改结构
- 打开 SQL
- 复制名称
- 复制完整名称
- 刷新
- 导出数据

数据行菜单：

- 编辑当前行
- 复制整行
- 复制为 JSON
- 按当前值筛选
- 插入行
- 复制为新行
- 删除当前行

单元格菜单：

- 复制值
- 复制字段名
- 粘贴
- 设为 NULL
- 查看完整内容
- 按该值筛选

表标签菜单：

- 关闭
- 关闭其他
- 关闭右侧
- 刷新数据
- 刷新结构
- 复制完整名称

菜单规则：

- 使用 Vue 自定义菜单，不使用浏览器原生菜单替代业务操作。
- 输入框、代码编辑器和用户可正常选中文本的区域保留原生编辑菜单。
- 菜单项根据连接读写能力、对象类型、稳定行键和未保存状态禁用。
- 键盘 `Shift+F10` 或菜单键打开与鼠标相同的位置受控菜单。
- 菜单不得直接执行原始 SQL；动作映射为受控 command ID，后端重新校验权限和上下文。

#### 13.4.14 快捷键

| 快捷键 | 上下文 | 行为 |
|---|---|---|
| Enter | 数据库或对象列表 | 打开当前项 |
| F2 | 表格或对象列表 | 编辑当前字段、对象名或表别名 |
| Delete | 数据网格 | 删除选中行，必须确认 |
| Ctrl/Cmd+S | 行编辑器或结构设计器 | 保存当前草稿 |
| Esc | 编辑状态 | 取消编辑或关闭最上层浮层 |
| Ctrl/Cmd+C | 数据网格 | 复制选中单元格或行 |
| Ctrl/Cmd+V | 可编辑网格 | 粘贴到当前行/列，粘贴前校验 |
| Ctrl/Cmd+F | 对象页或数据页 | 聚焦当前页面搜索框 |
| Ctrl/Cmd+R | 工作台 | 刷新当前对象，不刷新浏览器 |
| Ctrl/Cmd+Tab | 标签 | 切换到下一个表标签 |
| Shift+F10 | 当前行或标签 | 打开上下文菜单 |

组合键必须避开浏览器和操作系统保留行为；实现前补充平台差异测试。

#### 13.4.15 加载、空状态和错误

- 首次打开数据库标签时，显示对象页固定骨架，不替换整个应用内容。
- 首次打开表时，显示列头和 8–12 条骨架行；列头来自已有结构或加载完成后逐列稳定出现。
- 已有数据刷新时保留旧网格并加轻微遮罩/顶部进度，不清空全部内容。
- 加载超过 300ms 才显示进度，避免快速请求闪烁。
- 对象为空、表无行、筛选无结果和组件不可用使用不同文案和不同主操作。
- 错误在发生区域显示：对象列表错误放对象页，行查询错误放网格，保存错误放行编辑器，DDL 错误放结构设计器。
- 同一工作台同时存在多个异步请求时，只改变对应区域 loading，不把所有标签禁用。
- 成功后清除旧错误；失败并重试时不叠加重复 toast。

#### 13.4.16 视觉密度和响应式

- 第一级数据库标签高度约 36–38px；第二级表标签约 30–32px。
- 表标题、子页签和主要操作尽量合并为一行或两行，固定区域总高度保持稳定。
- 对象网格和值网格正文 13px，辅助信息不低于 12px；表头使用 600–700 字重。
- 固定行高以 32–36px 为基准，编辑状态可以增加到底部编辑器的 160–240px。
- 按钮按主操作、普通操作和危险操作三级组织；一行只保留一个高强调主按钮。
- 不使用多层嵌套卡片。页面底色、表格、选中行、编辑行和浮层通过语义表面层级区分。
- 浅色、深色和强调色下都使用同一语义变量，选中色不能只依赖低对比度边框。
- 窄桌面优先保留对象网格和数据网格，工具栏文字在空间不足时收起为带 tooltip 的图标。
- 移动宽度可以采用单标签视图，但数据编辑和结构设计首版不承诺完整移动工作流。

#### 13.4.17 状态持久化

表标签应保存的轻量浏览状态：

```text
active_section
page
page_size
sort
filters
quick_search
column_visibility
column_widths
selected_row_key
scroll_top
scroll_left
```

限制：

- 不保存行数据、完整单元格值、SQL 结果和 DDL preview token。
- 结构草稿只在当前标签页保存，并使用明确版本号；刷新恢复时提示草稿存在，不自动应用。
- 行编辑草稿默认不跨刷新恢复；包含敏感值的草稿不得写入 localStorage。
- 刷新后先恢复标签和筛选，再校验 session 并重新查询。
- 清理用户、连接或数据库时应删除对应标签状态，避免复用错误 session。

#### 13.4.18 前后端接口影响

界面重构需要以下契约支持：

- 对象查询继续返回稳定类型、schema、catalog revision 和能力标记；对象列表分页与搜索由服务端完成。
- 行查询使用结构化过滤器数组和排序数组，前端不生成 SQL 片段。
- 行结果继续返回稳定 row keys、row versions、列类型和页面状态；多选删除只能使用稳定 key。
- 新增 `POST /api/databases/v1/sessions/{id}/rows/update/preview`，输入与 update apply 相同的对象、revision、rows、keys、values 和 row versions，返回服务端渲染的具体 SQL、语句数、行数和 revision。
- 新增 `POST /api/databases/v1/sessions/{id}/rows/insert/preview`，输入与 insert apply 相同的对象、revision 和 rows，返回服务端渲染的 INSERT SQL；新增行确认后仍调用原 insert apply。
- 新增 `POST /api/databases/v1/sessions/{id}/rows/mutate/preview` 和 `/rows/mutate`，在一次请求中同时提交 updates 与 inserts；服务端按顺序渲染全部 SQL，并在同一数据库事务中先更新后新增，任意一行失败都回滚整批。
- 前端确认 preview 后仍调用原有 update apply；apply 会重新校验权限、revision、每个 row version，并重新渲染 SQL 计算 `mutation_digest`。提交 payload 必须回传预览摘要，对象、revision、rows 或 SQL 任一变化都会要求重新预览。
- 表结构返回字段全部属性、索引顺序、外键规则和 revision；结构设计器不根据显示值反推类型。
- DDL preview 绑定 draft digest 和目标 revision；apply 必须复用 preview ID、digest 和明确危险确认。
- 连接测试返回阶段化结果和字段级错误，供固定底部操作栏显示。
- 查询错误保留 request ID、HTTP 状态和受控错误码，前端不得把一次参数错误缓存成整个工作台错误。
- 单元格批量修改复用 update rows 的批量 mutation 契约，在单事务内执行；不得通过循环单行接口伪装批量事务。

#### 13.4.19 验收标准

本轮界面重构至少满足：

- 左侧只显示连接和数据库，不出现表、视图、函数或对象加载动画。
- 双击数据库创建或激活右侧数据库标签；右侧切换数据库时左侧选中状态同步。
- 第一级标签始终是数据库，第二级标签只显示当前数据库的表和“全部表”入口。
- 同一连接打开两个数据库时，两侧表标签不混排；表格查询和写入始终使用对应标签的 connection/session/database/schema。
- 对象列表支持搜索、类型筛选、当前行高亮、双击/Enter 打开和完整自定义右键菜单。
- 数据页的工具栏、表头、网格和状态栏在刷新时保持稳定，不再整页变为中心 loading。
- 数据页可以在浏览、编辑、新增、保存、冲突和错误状态间切换；脏标签有可见标记，关闭前确认。
- 新增和编辑数据使用底部行编辑器；普通字段不再打开覆盖全屏的大表单。
- 结构修改和创建表使用同一表设计器；字段、索引、外键和 SQL 预览在单个工作区完成。
- 删除字段、删除表和覆盖结构操作都有危险确认，只读连接在入口处禁用。
- 连接新增/编辑按常规、SSH、TLS、高级分区，测试/取消/保存固定在底部。
- 对象、行、单元格和标签都有自定义中文右键菜单；输入区域保留原生文本菜单。
- Enter、F2、Delete、Ctrl/Cmd+S、Esc、Ctrl/Cmd+C/V、Ctrl/Cmd+F 和 Shift+F10 经过浏览器测试。
- 浅色、深色、自定义强调色、桌面和窄桌面宽度下无横向页面溢出，文本对比度和字号达到 13.4.16 要求。

#### 13.4.20 实施顺序

| 阶段 | 交付 | 验证重点 |
|---|---|---|
| UI-R1 框架 | 组件拆分、稳定两级标签、对象页工具栏、局部 loading、状态栏 | 标签上下文、多数据库、多表、窄桌面 |
| UI-R2 浏览 | 对象筛选、列菜单、行选择、复制、右键菜单、快捷键 | 鼠标、键盘、对象类型和只读权限 |
| UI-R3 数据编辑 | 草稿行、底部行编辑器、脏状态、保存/取消、冲突 | 类型校验、NULL、JSON、二进制、row version |
| UI-R4 表设计器 | 创建与修改统一、字段/索引/外键网格、草稿摘要和 DDL 预览 | revision、digest、危险操作、部分失败 |
| UI-R5 连接体验 | 连接弹窗分区、固定底部操作栏、阶段化测试结果 | SSH/TLS/维护库错误和字段定位 |
| UI-R6 体验收口 | 加载骨架、空状态、响应式、主题、可访问性和持久化 | 截图回归、焦点、快捷键、刷新恢复 |

每个阶段必须同时交付组件测试、浏览器交互测试和截图对比。不能先完成视觉重构再集中补 session、权限、row version、revision 和错误状态，这些上下文必须从第一阶段就进入组件状态模型。

#### 13.4.21 当前开发进度

本轮已经开始实施 `UI-R1`，以下能力已进入代码和浏览器回归：

- 右侧固定框架继续使用两级标签，数据库和表标签上下文独立。
- 表标题与“数据 / 字段 / 索引 / 外键”合并到同一行，减少固定横条。
- 对象网格和数据网格使用明确表头、列分隔线、行分隔线、当前行高亮和右侧固定操作列。
- 数据表和字段结构不额外显示与业务无关的 `#` 行号或字段位置列；数据页直接展示数据库返回的主键、`id` 和业务字段，字段页以字段名、类型和属性为主要信息。
- 每一列提供可见拖动手柄，支持鼠标拖动和方向键微调列宽。
- 数据列宽按表标签保存，统一网格列宽写入主工作区状态并随 `sessionStorage` 恢复。
- 数据列总宽度超过可视区时展示始终可见的横向滚动条，滚动轨道和滑块使用稳定样式。
- 网格高度填满剩余工作区，数据行不足时底部仍保留可操作滚动区域。
- 对象刷新、数据刷新和行查询改为网格内部 loading，保留工具栏、表头、旧数据和页面框架。
- 新增/编辑数据已从应用级弹窗迁到数据网格下方行编辑器；编辑器绑定具体表标签，切换标签不会把数据写入其他表。
- 行编辑器显示字段、类型、NULL、未保存状态和固定保存/取消操作；关闭脏编辑需要确认。
- 表标签在存在行编辑时显示状态点，关闭标签或数据库标签会处理对应编辑器。
- `sessionStorage` 的 session 与展开状态改为关键变更即持久化，并对同一连接的并发加载进行合并，减少立即刷新导致重复建 session 的竞态。
- 对象页已加入全部、表、视图、函数与例程类型筛选，并与对象搜索组合使用。
- 数据页已加入列显示管理；隐藏列按表标签持久化，并可一键全部显示。
- 对象行、数据行和数据单元格已提供自定义中文右键菜单。
- 单元格菜单支持复制值、复制字段名、按值筛选、查看完整内容和在允许时为 NULL。
- 数据行菜单支持编辑、复制整行 JSON、插入和删除；对象菜单支持打开、查看结构、复制名称和刷新。
- `F2` 编辑当前行、`Delete` 删除当前行、`Ctrl/Cmd+S` 保存、`Ctrl/Cmd+F` 聚焦搜索和 `Esc` 关闭菜单/编辑器的窗口级快捷键已接入，隐藏工作区不会响应。
- `Ctrl/Cmd+C` 复制当前单元格，选中整行时可复制制表符分隔的整行；`Ctrl/Cmd+V` 可从当前单元格开始粘贴单格或 TSV 矩阵。
- 粘贴内容按目标列的文本、数字、布尔、日期时间、JSON、二进制和 NULL 规则解析，并进入 pending changes，最终仍需 SQL 预览确认。
- 高级筛选支持最多 20 个 AND 条件，覆盖等于、不等于、包含、前后缀、大小比较、为空和不为空，并展示当前条件数量。
- 高级筛选支持在 AND 与 OR 之间切换组合方式；`filter_logic` 随行查询提交并按表标签保存。
- 高级筛选支持添加多个条件组，每组独立选择 AND/OR，组间再选择 AND/OR；后端 `filter_tree` 最多嵌套 3 层。
- 快速搜索支持单列和“全列搜索”；全列模式会为所有可文本匹配字段生成 OR 子组，再与高级筛选组按顶层逻辑组合。
- 列显示管理器支持列顺序上下调整和固定到左侧，顺序与固定状态按表标签持久化。
- `Shift+F10` 已支持在当前选中的对象或数据行打开同一套上下文菜单。
- 数据单元格双击进入就地编辑，已覆盖文本、数字、布尔、enum/set 下拉、日期、时间、datetime、JSON、二进制和 NULL。
- 数据列表支持鼠标拖动或 `Shift` 点击形成跨行跨列矩形选区；方向键移动当前单元格，`Shift+方向键` 扩展选区，`Tab/Shift+Tab` 按单元格移动，`Ctrl/Cmd+A` 选择当前页全部可见单元格。
- 矩形选区使用 `Ctrl/Cmd+C` 输出制表符分隔的 TSV，可直接粘贴到 Excel、WPS 或其他数据库客户端。
- `Ctrl/Cmd+V` 粘贴矩阵时，遵守当前列类型解析；超出当前页已有行时直接创建新增草稿，新增行在网格中以独立底色和黄色字段标记展示。
- 粘贴草稿与已有行修改共用“取消修改 / 保存修改”，保存前由 `/rows/mutate/preview` 合并展示 UPDATE 与 INSERT SQL，确认后在单个事务中执行。
- 行新增、行更新、批量更新与混合 writes 均返回服务端 `mutation_digest`；执行接口重新渲染 SQL 并校验摘要，缺失或不匹配时返回 `database_mutation_preview_required`，阻止预览内容与最终 payload 漂移。
- 多行多字段修改进入表标签独立的 pending changes，网格显示修改标记，并提供全局“取消修改 / 保存修改”栏。
- 数据库标签和表标签支持左右方向键循环切换，并同步移动键盘焦点；标签使用 roving `tabindex` 和 `aria-selected`。
- 浏览器回归新增浅色主题数据工作区场景，校验语义表面变量、页面无横向溢出、网格最小字号不低于 12px，并保留深色、浅色和窄侧栏截图。
- 新增 840px 紧凑桌面场景：顶部和表头操作自动收为图标按钮，数据工具栏允许换行，区块页签支持方向键切换且页面不产生横向溢出。
- 数据网格容器可作为独立焦点区域获得 `:focus-visible` 轮廓；单元格点击后焦点稳定落在网格上，方向键、Shift 框选、复制粘贴和 F2/Delete 快捷键不再依赖浏览器遗留的 activeElement。
- 保存前调用服务端 update preview 生成具体 SQL，前端使用自定义确认框逐条展示 SQL、行数、字段数和 revision；取消确认不会写入。
- 确认后复用批量 update apply，在单事务中写入；任一行版本冲突时整批回滚。
- 新增行也使用服务端 INSERT preview 和同一 SQL 确认框，确认后才调用 insert apply。
- 创建表设计器已增加字段、索引、外键和 SQL 预览页签，建表请求可在同一草稿中携带索引和外键；服务端 DDL 计划会依次生成 CREATE TABLE、CREATE INDEX 和 FOREIGN KEY 语句。
- 修改结构弹窗已改为字段、索引、外键、待提交与 SQL 预览页签，与创建表采用相同的页签结构和固定底部操作。
- 创建表和修改结构共用 `DatabaseDesignerTabs`，统一页签高度、选中态、计数样式、roving `tabindex`、`aria-selected` 以及左右方向键/Home/End 焦点切换。
- 创建、修改和删除表已合并到 `DatabaseDesignerDialog`；字段、索引和外键统一保存为最终草稿，修改模式再与原始 catalog 做差异计算，生成最小操作集。
- 原 `TableManagerDialog.vue` 与 `SchemaEditorDialog.vue` 已移除，避免两套字段表单、索引流程和 DDL 状态继续分叉。
- MySQL/MariaDB 字段草稿支持字符集和排序规则；创建与修改 DDL 会输出并校验 `CHARACTER SET` / `COLLATE`，PostgreSQL 会明确拒绝不支持的字段级字符集参数。
- 统一设计器新增“选项”页：MySQL/MariaDB 支持引擎、默认字符集、默认排序规则和表注释，PostgreSQL 支持表注释；表选项读取自 catalog，并作为 `create_table.table_options` 或 `alter_table_options` 进入 DDL 预览。
- 服务端结构校验改为按操作顺序维护索引和外键状态，允许同一预览内先 DROP 再以原名称 CREATE，从而直接修改已有索引字段或外键规则；重复创建、重复删除和主键删除仍会被拒绝。
- 索引方法从 catalog 读取并进入草稿差异：MySQL/MariaDB 支持 BTREE、HASH、FULLTEXT、SPATIAL，PostgreSQL 支持 BTREE、HASH、GIN、GIST、SPGIST、BRIN；不兼容的方法和非唯一 FULLTEXT/SPATIAL 会在预览前拒绝。
- 关闭含有未提交字段、索引、外键或表选项草稿的设计器时会显示放弃确认，可返回继续编辑。
- 修改结构成功后设计器自动关闭并刷新表结构；部分成功或失败仍保持弹窗用于查看恢复信息。
- 建表字段网格支持双击编辑、复制字段、上下移动以及拖动排序；复制字段会自动生成不重复名称，并清除主键/自增属性。
- 修改结构字段网格支持双击字段行进入编辑、复制现有字段为新的 `add_column` 操作，并通过左侧手柄拖动或 `Alt+↑/↓` 调整已有字段顺序。
- MySQL/MariaDB 的已有字段排序会生成包含原字符集、排序规则的 `ALTER TABLE ... MODIFY COLUMN ... FIRST/AFTER`；PostgreSQL 不提供物理字段顺序改写入口，避免通过重建表伪装排序能力。
- 关闭存在 pending changes 的表或数据库标签会要求确认，取消修改只清理本地草稿。
- 连接新增/编辑已拆分为“常规 / SSH 跳板 / TLS / 高级”四个分区；常规页不再要求填写数据库名称，低频连接选项集中到高级页。
- 连接弹窗使用固定底部操作栏，支持测试已保存配置、取消、保存并测试和直接保存；保存并测试后弹窗保持打开并展示服务器版本及配置校验、数据库连接、认证等阶段结果。

当前待继续完成：

- 更多平台快捷键和鼠标行为测试。
- 在统一设计器上继续补齐生成表达式和更细的高级属性。
- 虚拟列表、SQL 结果表和多层弹窗的完整焦点巡检。

## 14. 前后端状态与缓存

需要持久化的内容分三层：

| 层 | 保存内容 | 生命周期与限制 |
|---|---|---|
| 服务端 SQLite | 连接配置、Vault 密文、分组、收藏、排序、最近连接时间、脱敏后的最近错误摘要 | 跨重启保存；绝不保存密码明文或完整 DSN |
| 浏览器 sessionStorage | 当前连接/数据库、展开节点、session ID 和已打开表标签的轻量描述 | 只在当前浏览器标签页生命周期内保存并支持刷新恢复；不保存密码、连接结果、行数据或大字段 |
| 浏览器 localStorage | 侧栏宽度、主题、连接分组折叠和界面偏好 | 按部署和账号偏好使用；不保存 session ID、查询结果或数据库密码 |
| 浏览器 IndexedDB | 可选 SQL 历史、收藏 SQL 和最近筛选条件 | 默认只在本机；可关闭和清空；不自动同步到服务端 |

服务端默认不缓存表数据。session、DDL preview、查询取消映射只存在于内存；服务重启或用户锁定后全部失效。未来若增加 catalog 缓存，也必须按用户、连接、数据库和权限隔离，不能使用所有用户共享的全局对象缓存。

前端数据库导航采用按需加载和短缓存：

- 连接节点展开后才请求数据库列表；双击数据库并创建右侧数据库标签后才请求该库对象，不预热所有库。
- 数据库列表和右侧对象列表在内存中缓存 60 秒；重新展开或切回标签时可以先显示缓存并在后台刷新，但必须显示局部刷新状态。
- 成功 DDL 后立即清空目标表、所属 schema 和数据库对象缓存；写入数据只清空当前表行缓存，不改变 catalog 缓存。
- session 过期、重连、切换用户、锁定工作区、删除连接时清空对应内存缓存；浏览器持久化的选择状态保留，仅恢复为待重连状态。
- 所有异步树请求携带 `requested_database` 和 `catalog_revision`。响应返回后再次核对当前选中的 connection/database，旧请求晚到也不能写入新节点。
- 左侧只渲染连接及数据库名称，不请求和渲染表对象。双击 `orders` 后由右侧使用 `database=orders` 加载对象；不存在“用当前库名打开却展示所有库”的兼容路径。

刷新页面后先恢复左侧选择、活动数据库和右侧表标签，再校验已保存 session；有效 session 直接复用，过期 session 自动重建一次，恢复失败时显示连接错误和重试按钮，不能留下空白页面或永久 loading。

## 15. 结构修改

首版结构操作：

- 创建和删除表。
- 增加字段。
- 删除字段。
- 重命名字段。
- 修改类型、长度、是否为空、默认值、主键、自增和注释。
- 创建和删除索引。
- 创建和删除外键。

流程：

1. 用户编辑结构。
2. 服务端读取最新表结构并检查修订版本。
3. 服务端生成方言相关 DDL。
4. 前端显示 DDL、影响范围和风险提示。
5. 用户二次确认。
6. 服务端在允许时使用事务执行。
7. 重新读取表结构并刷新左侧树。

删除字段、修改类型、删除表和删除外键必须使用高风险样式。标识符只能由驱动根据已校验的 catalog 对象和方言规则引用。

方言执行语义：

- MySQL/MariaDB DDL 会隐式提交，不能承诺整组结构变更原子回滚。执行器按 preview 中的语句顺序运行，持久化进度摘要；第 N 条失败时返回 `partial` 和现场状态，不能再执行客户端缓存的旧 apply 请求。
- PostgreSQL 的普通 DDL 在事务中执行，失败时回滚本计划；`CREATE INDEX CONCURRENTLY` 等不能在事务块运行的语句必须由驱动标记为 `transaction_mode=none` 并单独展示风险。
- 生成反向 DDL 只能作为“修复建议”再次 preview，不能在失败后自动执行。类型收窄、删除列等操作可能丢失数据，自动回滚本身也可能有损。
- 执行前后都重新读取 catalog revision，并刷新当前连接、目标数据库和表节点。即使失败，也要按现场状态刷新，避免左侧树继续展示旧结构。
- 多条低风险 operation 可以在同一方言语句中安全合并；删除操作始终排在最后。执行器不得为了“看起来原子”而隐藏已有的部分成功。

## 16. 权限与安全

- 所有连接必须属于当前用户。
- SSH 主机必须是当前用户拥有且已有非交互认证的主机。
- 默认只读；写模式是每个连接的显式设置。
- API 层再次检查 `read_write`，不能只依赖前端禁用按钮。
- 只读模式拒绝 DML、DDL、事务控制、锁和危险 SQL。
- 查询行数、执行时间、请求体和响应体都有上限。
- 禁止把密码写入日志、URL、错误详情和 SQL 历史。
- 前端只能看到 `has_password`，不能下载密文。
- 数据库连接和查询会话都绑定用户，token 或 session ID 不可跨用户复用。
- 结构操作和写操作写入审计事件，记录连接、对象、动作、结果和耗时。
- 只读 SQL 控制台不能只检查语句是否以 `SELECT` 开头。服务端必须在数据库侧开启只读事务，并配合方言 SQL 分类器拒绝 DDL、锁、事务控制和写语句；PostgreSQL 的 `SELECT` 函数与 CTE 也按数据库只读事务约束。
- 原始 SQL 默认一次只提交一条语句；切换写模式后如需多语句，必须显示语句边界并要求确认。数据页和对象列表永远不接受多语句。
- 连接、会话、preview 和 query request 的归属校验在每次读写时执行，不能只在创建时检查一次。

### 16.1 凭据、SSH 与 TLS

- SSH 跳板认证复用当前用户已保存且可非交互使用的 Host/Credential。数据库连接只保存跳板 `host_id`，不能复制 SSH 私钥、密码或代理凭据到数据库配置。
- SSH host key 继续使用 Host 模块已有的校验和 known-hosts 策略；数据库模块不得提供静默关闭 host key 校验的快捷入口。
- 数据库用户名和密码与 SSH 凭据分离。密码只从 Vault 解密到当前连接内存，编辑为空表示保留、显式清除才删除；复制连接默认不复制数据库密码。
- TLS 统一为 `disable`、`require`、`verify_ca`、`verify_identity` 四种能力语义。`disable` 和 `require` 都明确标注“不验证服务器身份”；新建连接默认选择 `verify_identity`，没有 CA 或 ServerName 时显示配置指引，不自动降级。
- CA 证书可以作为非敏感 PEM 存在驱动选项中，但必须限制大小和格式；客户端证书和私钥属于敏感材料，如需支持必须走 Vault，不能放进 `driver_options_json` 或前端 localStorage。首版可以先不支持 mTLS，界面要明确返回 `database_capability_unsupported`。
- DSN、解密后的密码、客户端私钥和完整 TLS 配置只在建立连接时存在内存，日志、审计、错误 details、崩溃摘要和前端 telemetry 中统一脱敏。
- 域名、IP、IPv6 和 TLS ServerName 分开保存。IPv6 地址在显示和 DSN 构造时加方括号，用户输入的 `host:port` 必须在保存前拆分校验，避免端口被当作域名内容。
- “测试连接”使用同一套规范化配置和 TLS 规则，不能出现测试通过但正式会话走了另一条不安全路径。
- 从旧版本迁移时兼容现有 `tls_mode` 取值并映射到新枚举；无法安全判断的旧值标记为需要重新确认，而不是静默提升或降低 TLS 校验等级。

### 16.2 Web 安全边界

- 数据库 API 继续使用 Jeex Terminal 现有登录、同源、CSRF、工作区锁定和权限中间件。写请求必须校验 CSRF，不接受把 token 放在 URL 查询参数中。
- 浏览器调用统一使用 `application/json`、multipart 上传或受控下载响应；跨源请求默认拒绝，不使用 `Access-Control-Allow-Origin: *`。
- 数据库名、表名、列名、注释、函数定义和驱动错误都可能来自不可信数据库内容。Vue 渲染必须使用文本绑定或明确转义，禁止把对象名、错误和 DDL 直接赋给 `innerHTML` 或执行 `eval`。
- ContextMenu 只保存受控动作 ID 和对象引用，菜单标签从本地中文文案映射；不能把数据库返回文本当作 HTML 或动态脚本。
- CSP 不需要为数据库工作台放宽脚本来源，也不加载远程第三方脚本、字体或 iframe。任何代码编辑器扩展必须随前端构建产物打包。
- 工作区锁定时立即取消活跃查询、清空前端内存结果和 DDL preview token；解锁后重建 session，不复用锁定前的明文数据。

## 17. 错误处理

统一错误类型：

```text
database_unavailable
database_connection_failed
database_ssh_failed
database_network_failed
database_tls_failed
database_maintenance_database_missing
database_auth_failed
database_contract_mismatch
database_timeout
database_query_canceled
database_query_failed
database_read_only
database_session_busy
database_transaction_invalid
database_invalid_request
database_invalid_identifier
database_capability_unsupported
database_object_not_found
database_row_conflict
database_session_expired
database_schema_conflict
database_schema_invalid
database_schema_apply_partial
database_import_invalid
database_permission_denied
database_limit_exceeded
database_rate_limited
```

错误消息中文展示，诊断详情保留驱动原始错误但移除密码、DSN 和完整连接串。参数错误必须包含稳定的 `field` 路径和可读原因；不支持的能力返回 `database_capability_unsupported`，不能统一返回 `invalid request`。驱动错误先由适配器分类，再映射到 Jeex 错误码，并保留经过脱敏的 SQLSTATE/错误号作为 `details`。

单个请求的字段校验失败、JSON 解码失败或结构 operation 不支持，只能使该请求失败，不能污染 session、关闭连接或让后续所有请求固定返回同一个协议错误。前端收到错误后必须释放对应 loading/busy 状态并允许修正输入重试；只有认证失效、session 明确过期、用户锁定或契约主版本不兼容时才停止当前工作台。解析异常响应时会保留 `request_id` 和 HTTP 状态供诊断，同时丢弃该次响应，不能把它缓存成后续请求的默认错误。

HTTP 状态建议：未启用/驱动不可用 `503`，未登录 `401`，越权或只读 `403`，对象/会话不存在 `404`，结构 revision、行版本、request ID 或 session busy 冲突 `409`，参数、标识符与能力不支持 `422`，契约版本不匹配 `426`，资源或文件超限 `413`，限流 `429`，执行超时 `504`。响应格式在所有情况下保持一致，前端才能把错误显示在具体表单字段或操作结果中。

## 18. 可观测性、资源上限与性能

### 18.1 日志、指标与审计

- 每个请求生成 `request_id`，连接测试、session、查询、取消、DDL preview/apply、导入导出都写入结构化日志。日志只包含用户 ID hash、连接 ID hash、driver、stage、错误码、耗时、行数、字节数和截断状态，不记录密码、DSN、原始 SQL 或完整单元格。
- 指标至少覆盖：连接测试各阶段耗时、连接失败分类、活动 session 数、活动/取消查询数、查询耗时分布、返回/截断行数、DDL 成功与 partial 次数、导入导出字节数、session 自动过期数和契约不匹配次数。
- 指标标签禁止使用用户名、连接 ID、session ID、数据库名和表名等高基数值；这些值只进入按用户隔离的审计记录。
- 审计事件记录动作主体、连接归属、数据库/schema/表、操作类型、危险级别、结果、耗时和 `request_id`。默认不保存 SQL 正文；确需保存时单独开关、Vault/加密存储和保留期，默认 30 天可配置清理。
- 可选组件状态接口不得探测数据库连接。服务启动时也不能自动连接全部数据库或预加载所有数据库对象。

### 18.2 默认资源预算

| 项目 | 默认上限 |
|---|---:|
| 每用户保存连接数 | 50 |
| 每用户活动 workspace session | 8 |
| 每个逻辑 session 并发执行 | 1 |
| 单次 SQL 文本 | 1 MiB |
| 普通 JSON API 请求体 | 2 MiB |
| 单次数据页返回 | 5000 行且不超过 16 MiB |
| 单元格预览 | 64 KiB |
| 单次批量行写入 | 100 行 |
| 对象列表单页 | 1000 项 |
| 查询默认/最大执行时间 | 30 秒 / 60 秒 |
| 连接测试总超时 | 默认 25 秒 / 上限 45 秒 |
| 手动事务空闲回滚 | 5 分钟 |
| session 空闲/最长生命周期 | 30 分钟 / 2 小时 |
| 导入文件 | 25 MiB、10 万行 |

限制必须由服务端执行，前端提示只是辅助。超过限制返回对应错误码和当前限制值；管理员可调整时，状态和错误响应要返回实际生效值。网络代理、WebSocket 和浏览器下载超时应覆盖最长服务端执行时间，避免请求仍在运行而前端提前显示失败。

连接测试默认每用户每分钟最多 10 次；相同连接同时只允许一个测试。元数据、对象搜索和 cell 详情各自限流。限流返回 `429` 和 `Retry-After`，不能伪装成数据库认证失败。

### 18.3 性能验收

- 数据库工作台前端路由和依赖使用异步 chunk，只有用户打开左侧“数据库”后才加载，不影响普通终端首屏。
- 可选二进制发布时记录默认版与 `database` 版的体积差、冷启动时间和空闲内存差；数据库驱动不得被默认 `make server` 链接。
- 元数据服务端处理目标是在 2 秒内完成，不包含远程数据库自身延迟；所有长任务计时拆分为建连、驱动执行、序列化和压缩，便于定位代理、数据库或前端问题。
- 结果序列化使用流式或分块编码，禁止为了统计大小先把完整结果复制多份。大型导出不占用项目临时目录，失败时释放文件句柄和数据库连接。
- 回归基准至少包含 1 万对象数据库、100 万行表、5000 行结果、64 KiB 单元格和 10 个并行用户；性能退化超过基线 20% 时需要说明原因。

## 19. DBAdminer 移除记录

以下兼容项已经删除：

- `github.com/dbadminer/dbadminer` 直接依赖。
- `internal/databaseadmin/`。
- `/database-admin/*` 路由和会话代理。
- iframe、`crossorigin` 重写和 DBAdminer CSP 补丁。
- `dbadminer:theme` 主题桥接。
- iframe 内右键注入。
- DBAdminer 浏览器测试和专用夹具。
- `databaseadmin` build tag、Docker build arg 和 CI 步骤。
- 文档中的 DBAdminer 安装说明。

保留：

- `database_connections` 表及现有加密密码。
- 左侧“数据库”入口和连接树壳层。
- SSH 跳板主机选择。
- 连接 CRUD、Vault 加密和用户归属校验。

## 20. 开发阶段

### Phase 0：骨架与迁移

- 引入 `internal/database` 和 `database` build tag。
- 建立统一类型、能力矩阵和状态桩。
- 建立 `/api/databases/v1` 契约、版本协商和前后端类型夹具。
- 原生 API 完成切换，旧 DBAdminer 路由已删除。
- 完成连接数据迁移测试。

验收：默认构建无 DBAdminer；启用版状态 API 正常并返回契约版本；契约不匹配有明确中文提示；现有连接可读。

### Phase 1：连接和对象浏览

- 多连接 CRUD、测试连接、数据库列表。
- 右侧对象页按数据库懒加载表、视图、函数和存储过程。
- 中文右键菜单、服务端对象搜索、分页和系统对象开关。
- SSH/TLS 规范化、安全默认值和凭据脱敏。

验收：MySQL/PostgreSQL 可通过 SSH 跳板展开连接和数据库对象；连接测试能准确区分 SSH、网络、TLS、认证和维护库错误；万级对象库仍可按需加载和搜索。

### Phase 2：数据页

- 稳定数据框架、对象页、分页、排序、筛选、行选择、复制、行编辑、新增和删除。
- 局部加载、底部行编辑器、编辑/新增/冲突状态和脏标签关闭确认。
- 只读/写模式前后端双重检查。
- 值类型序列化、row version、批量事务和并发冲突处理。

验收：可安全浏览和编辑测试表；刷新数据不再整页闪烁；编辑状态和未保存修改可见；大整数、Decimal、时间、JSON、二进制和 NULL 无精度丢失；并发修改返回冲突；没有主键或唯一键的表不会出现可误写多行的编辑入口；越权写入被拒绝。

### Phase 3：SQL 控制台

- CodeMirror SQL 方言和结构补全。
- 选区执行、多结果集、EXPLAIN、历史、取消和超时。
- 只读事务、手动写事务、session busy 和断线后的未知执行状态。

验收：长查询可以取消，多个结果集保持顺序，EXPLAIN 不执行原查询，事务关闭会回滚，错误定位清晰。

### Phase 4：结构编辑

- 创建表与修改结构共用表格化设计器，包含字段、索引、外键、选项、Draft 摘要和 DDL 预览。
- 支持字段复制、删除、排序和底部属性编辑器，取消修改前确认。
- 方言相关 DDL、事务和结构冲突检查。

验收：MySQL/PostgreSQL 能通过单一表设计器完成增删改字段、索引和外键操作；MySQL 部分失败会显示成功/失败/未执行语句和修复状态，PostgreSQL 事务失败会正确回滚；结构草稿、revision、digest 和危险确认在 UI 中保持一致。

### Phase 5：SQLite 与增强

- 本地 SQLite，默认使用不依赖 CGO 的纯 Go 驱动，保持普通静态构建能力。
- CSV/JSON 流式导出、预览式导入、收藏 SQL、连接分组。
- 可选的服务端查询历史。

验收：导入失败整批回滚；导出不依赖项目临时目录；大结果导出不会无限占用内存；导入导出均受权限、revision 和审计约束。

### Phase 6：兼容层清理

- 切换 `make server-database`、Docker 参数和设置状态卡到原生模块。
- 保留一个版本的连接数据兼容验证，然后删除旧路由、iframe 和专用资源。
- 更新发布说明和回滚方案，确认回退旧版本仍能读取连接表。

验收：仓库和发布包中不再包含旧数据库 UI 与依赖，连接、密码和跳板配置无损。

## 21. 测试策略

单元测试：

- 输入验证、能力矩阵、标识符引用、DDL 生成、错误脱敏。
- 默认构建桩测试和 `database` 标签测试。
- API JSON 契约、契约版本协商、分页/排序/筛选、DDL digest 与 revision 冲突。
- Decimal、64 位整数、日期时间、JSON、二进制、NULL、非法 UTF-8 的跨驱动序列化夹具。

集成测试：

- Docker 启动 MySQL、MariaDB、PostgreSQL。
- 覆盖建表、查询、分页、行编辑、字段增删改、索引和外键。
- 测试 SSH 隧道、连接池复用、取消和超时。
- 测试只读事务、手动事务回滚/提交、session busy、断线取消和行版本冲突。
- 测试中文表名与列名、保留字、空格、双引号/反引号转义和多 schema 同名对象。
- 人为让 MySQL 第二条 DDL 失败，确认返回 `partial` 并刷新实际结构；确认 PostgreSQL 同一计划全部回滚。
- 分别模拟 SSH 不可达、数据库端口拒绝、TLS 证书错误、认证失败、维护库不存在和 catalog 权限不足，验证阶段与中文错误。
- 测试 CSV/JSON 导入 preview、整批回滚、超大文件拒绝、公式注入防护和流式导出中断。

前端测试：

- 连接编辑紧凑布局。
- 左侧 300px 连接/数据库平铺布局；数据库不展开表列表。
- 双击左侧数据库进入右侧；第一级为数据库标签，第二级为当前数据库的表标签。
- 在右侧切换数据库标签时，左侧选中状态同步，且表标签只显示当前数据库对象。
- 中文右键菜单。
- 主题浅色/深色/自定义强调色。
- 桌面和移动端。
- 选择 `orders` 后只展示 `orders`，旧库慢响应不会覆盖新节点。
- 收起连接和切换侧栏不发送 `DELETE /sessions/{id}`；刷新页面恢复分组、活动数据库和多个表标签，有效 session 不重建，过期 session 自动重建一次。
- 同时打开两个表时，第一级显示所属数据库，第二级显示 `schema.table` 或表名；切换标签后查询、行写入和结构修改仍使用该标签自己的 connection/session/database/schema。
- 对象页支持搜索、类型筛选、双击/Enter 打开、当前行高亮和自定义右键菜单。
- 数据页支持行选择、单元格/行右键菜单、局部加载、脏标签提示和底部行编辑器。
- 结构设计器支持字段、索引、外键草稿、SQL 预览、取消修改和应用修改，不在多个弹窗间串联操作。
- 连接弹窗在常规、SSH、TLS、高级分区之间切换，底部测试/取消/保存按钮固定可见。
- Enter、F2、Delete、Ctrl/Cmd+S、Esc、Ctrl/Cmd+C/V、Ctrl/Cmd+F 和 Shift+F10 有浏览器交互测试。
- 右侧主标签、Element Plus 表格和数据库弹窗的最小有效字号不低于 12px，正文和表格目标字号为 13px。
- 空状态、错误状态、无权限、组件未安装和契约不匹配时都不出现白屏。
- 键盘操作、读屏标签、焦点恢复、减少动态效果和窄屏布局。
- 一次字段参数错误、畸形 JSON 响应或失败操作后，busy/error 状态能复位，下一次合法请求仍可成功，不会持续显示同一个协议错误。

迁移测试：

- 从带 DBAdminer 数据的旧版本升级。
- 连接、密码、跳板主机和本地偏好无损。
- 旧 `tls_mode` 值正确映射；无法安全判断的值要求用户重新确认。

安全测试：

- 跨用户连接 ID/session ID 拒绝。
- 只读连接 DML/DDL 拒绝。
- SQL 注入、危险标识符和错误信息泄漏检查。
- 跨用户 session、preview、query request ID 与连接归属校验。
- TLS 默认值、证书身份校验、DSN/密码日志脱敏和连接测试限流。
- 跨源/缺少 CSRF 的写请求被拒绝；数据库对象名、注释和错误内容中的 XSS 载荷只按文本显示。

性能与稳定性测试：

- 1 万对象搜索、100 万行表分页、5000 行结果、64 KiB 单元格和 10 个并行用户基准。
- 查询取消、session TTL、手动事务空闲回滚和代理断线后的资源释放。
- 默认构建与 `database` 构建的包体、冷启动和空闲内存差异记录。

## 22. 后续增强候选

以下能力有价值但不进入首版交付，不能因为 SQL 控制台理论上能执行就默认已经提供可视化支持：

- 视图、函数、存储过程和触发器的专用可视化编辑器。
- 数据库/schema 创建删除、序列、分区、事件和服务器变量的管理界面。
- 结构对比、生成迁移脚本、跨库数据同步和 ER 图。
- 定时备份、恢复向导、服务器进程列表和性能监控面板。
- 数据库账号、角色、授权和审计报表管理。
- SQL Server、Oracle、达梦等额外关系型驱动。
- 移动端完整数据库工作台；Web/桌面共享收窄后的只读或查询视图可单独规划。

这些功能必须建立在 v1 驱动接口、权限、导入导出、事务和审计稳定之后，并分别经过能力探测和数据风险评审。

## 23. 最终验收

- 产品中不再出现 DBAdminer、iframe 或英文第三方数据库 UI。
- MySQL/MariaDB、PostgreSQL 的连接、左侧数据库导航、右侧对象列表、数据页、SQL 和结构设计器可用。
- 所有界面和错误消息为中文。
- 前后端契约版本不匹配时阻止继续操作并给出升级提示。
- 默认构建包体不包含数据库驱动。
- 现有连接和密码升级后可直接使用。
- 只读模式不能通过 API、SQL 或结构接口绕过。
- 大整数、Decimal、时间、JSON、二进制和 NULL 往返无隐式精度或时区破坏。
- 选择具体数据库后只显示该库对象，旧异步响应不能覆盖当前上下文。
- 数据库右键菜单、确认框和错误提示完全不使用浏览器原生样式。
- 左侧不出现表或对象 loading；右侧两级数据库/表标签和左右选中状态同步通过交互测试。
- 数据页使用稳定的局部加载、当前行、脏状态和底部行编辑器；结构修改与创建表共用表设计器。
- 对象、行、单元格和标签具备自定义右键菜单，核心编辑快捷键可用。
- 导入导出、EXPLAIN、TLS、安全默认值、键盘操作和资源上限通过验收。
- 浅色、深色、强调色、桌面、移动端和窄侧栏测试通过。
- 真实数据库集成测试进入 CI，不依赖 mock 作为唯一验证。
