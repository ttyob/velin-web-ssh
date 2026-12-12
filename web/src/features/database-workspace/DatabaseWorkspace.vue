<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import {
  ChevronRight,
  CirclePlus,
  Copy,
  Database,
  LoaderCircle,
  Pencil,
  Play,
  RefreshCw,
  Server,
  ShieldCheck,
  Star,
  TerminalSquare,
  Trash2,
  WifiOff,
  X,
  Table2,
} from "@lucide/vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { ApiError } from "../../api";
import { hostHasSavedAuth } from "../../hostAuth";
import type { Host } from "../../types";
import { databaseAPI, databaseJSON } from "./api";
import DatabaseDesignerDialog from "./DatabaseDesignerDialog.vue";
import SqlConsoleDialog from "./SqlConsoleDialog.vue";
import type {
  DatabaseDriver,
  DatabaseDriverOptions,
  DatabaseColumnInfo,
  DatabaseListResult,
  DatabaseObjectInfo,
  DatabaseObjectList,
  DatabaseObjectType,
  DatabaseRowsResult,
  DatabaseRowMutationResult,
  DatabaseTableInfo,
  DatabaseTestResult,
  DatabaseTLSMode,
  DatabaseWorkspaceConnection,
  DatabaseWorkspaceSession,
  DatabaseWorkspaceStatus,
  DatabaseWorkspaceTarget,
} from "./types";

const props = defineProps<{
  hosts: Host[];
  initialHostId?: string;
  openInWorkspace?: boolean;
  activeTarget?: DatabaseWorkspaceTarget;
}>();
const emit = defineEmits<{
  count: [value: number];
  select: [value: { connection: DatabaseWorkspaceConnection; database: string }];
  workspace: [value: DatabaseWorkspaceTarget];
}>();

type ConnectionForm = {
  id: string;
  name: string;
  hostID: string;
  driver: DatabaseDriver;
  host: string;
  port: number;
  database: string;
  username: string;
  password: string;
  clearPassword: boolean;
  hasPassword: boolean;
  tlsMode: DatabaseTLSMode;
  readWrite: boolean;
  groupName: string;
  favorite: boolean;
  maintenanceDatabase: string;
  charset: string;
  timeZone: string;
  serverName: string;
  ca: string;
};

type ContextTarget =
  | { kind: "connection"; connection: DatabaseWorkspaceConnection }
  | { kind: "database"; connection: DatabaseWorkspaceConnection; database: string }
  | { kind: "object"; connection: DatabaseWorkspaceConnection; database: string; object: DatabaseObjectInfo };

const status = ref<DatabaseWorkspaceStatus>();
const connections = ref<DatabaseWorkspaceConnection[]>([]);
const loading = ref(true);
const loadError = ref("");
const contractMismatch = ref(false);
const expanded = ref(new Set<string>());
const expandedDatabaseKeys = ref(new Set<string>());
const sessions = ref<Record<string, DatabaseWorkspaceSession>>({});
const databases = ref<Record<string, string[]>>({});
const objects = ref<Record<string, DatabaseObjectList>>({});
const objectLoading = ref<Record<string, boolean>>({});
const objectErrors = ref<Record<string, string>>({});
const objectRequestSequence: Record<string, number> = {};
const databaseLoading = ref<Record<string, boolean>>({});
const databaseErrors = ref<Record<string, string>>({});
const activeConnectionID = ref("");
const activeDatabase = ref("");
const objectSearch = ref("");
const structureOpen = ref(false);
const structureLoading = ref(false);
const structureError = ref("");
const tableInfo = ref<DatabaseTableInfo>();
const structureTab = ref<"data" | "columns" | "indexes" | "foreign_keys">("data");
let structureRequestSequence = 0;
const structureConnectionID = ref("");
const sqlConsoleOpen = ref(false);
const sqlConnectionID = ref("");
const sqlDatabase = ref("");
const schemaEditorOpen = ref(false);
const tableManagerOpen = ref(false);
const tableManagerMode = ref<"create" | "drop">("create");
const tableManagerDatabase = ref("");
const tableManagerSchema = ref("");
const tableManagerConnectionID = ref("");
const tableManagerTable = ref<DatabaseTableInfo>();
const rowsLoading = ref(false);
const rowsError = ref("");
const rowsResult = ref<DatabaseRowsResult>();
const rowsPage = ref(1);
const rowsPageSize = ref(100);
const rowSortColumn = ref("");
const rowSortDirection = ref<"asc" | "desc">("asc");
const rowFilters = ref<Array<{ column: string; operator: string; value?: string }>>([]);
const filterColumn = ref("");
const filterOperator = ref("contains");
const filterValue = ref("");
let rowsRequestSequence = 0;
const rowEditorOpen = ref(false);
const rowEditorMode = ref<"insert" | "update">("insert");
const rowEditorError = ref("");
const rowSaving = ref(false);
const rowEditorValues = ref<Record<string, string>>({});
const rowEditorIncluded = ref<Record<string, boolean>>({});
const rowEditorNulls = ref<Record<string, boolean>>({});
const rowEditorKey = ref<Record<string, unknown>>({});
const rowEditorExpectedVersion = ref("");
const testingID = ref("");
const editorOpen = ref(false);
const editorPane = ref<"general" | "ssh" | "tls" | "advanced">("general");
const saving = ref(false);
const formError = ref("");
const formErrors = reactive<Record<string, string>>({});
const connectionTestResult = ref<DatabaseTestResult>();
const connectionTestError = ref("");
const contextMenu = ref<{ x: number; y: number; target: ContextTarget }>();
const workspaceStateKey = "jeex-database-workspace-state-v1";
let workspaceStateReady = false;
const databaseLoadRequests = new Map<string, Promise<void>>();

const availableHosts = computed(() => props.hosts.filter(host =>
  (!host.protocol || host.protocol === "ssh") && hostHasSavedAuth(host),
));
const form = reactive<ConnectionForm>(blankForm());
const selectedJumpHost = computed(() => availableHosts.value.find(host => host.id === form.hostID));
let objectSearchTimer: number | undefined;
const componentAvailable = computed(() => status.value?.available === true && !contractMismatch.value);
const editorTitle = computed(() => form.id ? "编辑数据库连接" : "新建数据库连接");
const driverLabel = computed(() => form.driver === "mysql" ? "MySQL / MariaDB" : "PostgreSQL");
const groupedConnections = computed(() => {
  const groups = new Map<string, DatabaseWorkspaceConnection[]>();
  for (const connection of connections.value) {
    const name = connection.group_name.trim() || "未分组";
    const values = groups.get(name) || [];
    values.push(connection);
    groups.set(name, values);
  }
  return [...groups.entries()]
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([name, items]) => ({ name, items }));
});
const rowTableData = computed(() => {
  if (!rowsResult.value) return [];
  return rowsResult.value.rows.map((values, index) => {
    const row: Record<string, unknown> = { __rowIndex: index, __values: values };
    rowsResult.value?.columns.forEach((column, columnIndex) => {
      row[column.name] = values[columnIndex];
    });
    return row;
  });
});
const canEditTable = computed(() => {
  if (!tableInfo.value || tableInfo.value.object_type !== "table") return false;
  return connections.value.find(item => item.id === structureConnectionID.value)?.read_write === true;
});
const rowEditorColumns = computed(() => tableInfo.value?.columns.filter(column => !column.generated) || []);
const rowKeyNames = computed(() => {
  if (!tableInfo.value) return [];
  const primary = tableInfo.value.columns.filter(column => column.primary_key).map(column => column.name);
  if (primary.length) return primary;
  const columns = new Map(tableInfo.value.columns.map(column => [column.name, column]));
  for (const index of tableInfo.value.indexes) {
    if (index.unique && index.columns.length && index.columns.every(name => !columns.get(name)?.nullable)) return index.columns;
  }
  return [];
});
const visibleRowEditorColumns = computed(() => rowEditorColumns.value.filter(column => rowEditorMode.value === "insert" || !isKeyColumn(column.name)));

watch([() => props.initialHostId, availableHosts], ([value, hosts]) => {
  if (form.hostID && hosts.some(host => host.id === form.hostID)) return;
  form.hostID = hosts.find(host => host.id === value)?.id || hosts[0]?.id || "";
}, { immediate: true });

watch(form, () => {
  if (!editorOpen.value || testingID.value) return;
  if (connectionTestResult.value || connectionTestError.value) resetConnectionTest();
}, { deep: true });

watch(() => props.activeTarget, target => {
  if (!target) return;
  activeConnectionID.value = target.connection.id;
  activeDatabase.value = target.database;
}, { immediate: true });

watch(
  [expanded, expandedDatabaseKeys, sessions, activeConnectionID, activeDatabase],
  saveWorkspaceState,
  { deep: true },
);

onMounted(() => {
  void load();
  window.addEventListener("pointerdown", closeContextMenu);
  window.addEventListener("keydown", handleWindowKeydown);
  window.addEventListener("scroll", closeContextMenu, true);
});

onBeforeUnmount(() => {
  if (objectSearchTimer) window.clearTimeout(objectSearchTimer);
  window.removeEventListener("pointerdown", closeContextMenu);
  window.removeEventListener("keydown", handleWindowKeydown);
  window.removeEventListener("scroll", closeContextMenu, true);
});

function blankForm(): ConnectionForm {
  return {
    id: "", name: "", hostID: preferredHostID(), driver: "mysql", host: "127.0.0.1", port: 3306,
    database: "", username: "", password: "", clearPassword: false, hasPassword: false,
    tlsMode: "verify_identity", readWrite: false, groupName: "", favorite: false,
    maintenanceDatabase: "", charset: "", timeZone: "", serverName: "", ca: "",
  };
}

function preferredHostID() {
  return availableHosts.value.find(host => host.id === props.initialHostId)?.id || availableHosts.value[0]?.id || "";
}

function tlsLabel(mode: DatabaseTLSMode) {
  return ({ disable: "关闭 TLS", require: "TLS 不校验证书", verify_ca: "校验证书链", verify_identity: "校验证书与主机名" })[mode];
}

function replaceConnection(saved: DatabaseWorkspaceConnection) {
  const index = connections.value.findIndex(item => item.id === saved.id);
  if (index >= 0) connections.value[index] = saved;
  else connections.value.push(saved);
  connections.value.sort(compareConnections);
  emit("count", connections.value.length);
}

function clearConnectionSession(connectionID: string) {
  const nextSessions = { ...sessions.value };
  delete nextSessions[connectionID];
  sessions.value = nextSessions;
  const nextDatabases = { ...databases.value };
  delete nextDatabases[connectionID];
  databases.value = nextDatabases;
  const nextExpanded = new Set(expanded.value);
  nextExpanded.delete(connectionID);
  expanded.value = nextExpanded;
  const nextDatabaseKeys = new Set<string>();
  for (const key of expandedDatabaseKeys.value) {
    if (!key.startsWith(`${connectionID}\u0000`)) nextDatabaseKeys.add(key);
  }
  expandedDatabaseKeys.value = nextDatabaseKeys;
  saveWorkspaceState();
}

function compareConnections(a: DatabaseWorkspaceConnection, b: DatabaseWorkspaceConnection) {
  if (a.favorite !== b.favorite) return a.favorite ? -1 : 1;
  return (a.group_name || "").localeCompare(b.group_name || "") ||
    a.sort_order - b.sort_order || a.name.localeCompare(b.name);
}

async function load() {
  loading.value = true;
  loadError.value = "";
  try {
    const [componentStatus, values] = await Promise.all([
      databaseAPI<DatabaseWorkspaceStatus>("/api/databases/v1/status"),
      databaseAPI<DatabaseWorkspaceConnection[]>("/api/databases/v1/connections"),
    ]);
    status.value = componentStatus;
    contractMismatch.value = componentStatus.contract_version < componentStatus.minimum_web_contract;
    connections.value = values.sort(compareConnections);
    emit("count", connections.value.length);
    await restoreWorkspaceState();
  } catch (error) {
    loadError.value = errorMessage(error);
  } finally {
    loading.value = false;
  }
}

function saveWorkspaceState() {
  if (!workspaceStateReady) return;
  try {
    sessionStorage.setItem(workspaceStateKey, JSON.stringify({
      expanded_connections: [...expanded.value],
      expanded_databases: [...expandedDatabaseKeys.value],
      sessions: sessions.value,
      active_connection_id: activeConnectionID.value,
      active_database: activeDatabase.value,
    }));
  } catch {}
}

async function restoreWorkspaceState() {
  workspaceStateReady = false;
  let saved: {
    expanded_connections?: string[];
    expanded_databases?: string[];
    sessions?: Record<string, DatabaseWorkspaceSession>;
    active_connection_id?: string;
    active_database?: string;
  } = {};
  try {
    saved = JSON.parse(sessionStorage.getItem(workspaceStateKey) || "{}");
  } catch {}
  const existing = new Set(connections.value.map(connection => connection.id));
  expanded.value = new Set((saved.expanded_connections || []).filter(id => existing.has(id)));
  expandedDatabaseKeys.value = new Set((saved.expanded_databases || []).filter(key => existing.has(key.split("\u0000", 1)[0])));
  const restoredSessions: Record<string, DatabaseWorkspaceSession> = {};
  for (const [connectionID, session] of Object.entries(saved.sessions || {})) {
    if (!existing.has(connectionID) || !session?.session_id) continue;
    try {
      await databaseAPI(`/api/databases/v1/sessions/${encodeURIComponent(session.session_id)}/status`, { cache: "no-store" });
      restoredSessions[connectionID] = session;
    } catch {}
  }
  sessions.value = restoredSessions;
  for (const connection of connections.value) {
    if (!expanded.value.has(connection.id) && connection.id !== saved.active_connection_id) continue;
    try {
      if (!sessions.value[connection.id]) await loadDatabases(connection);
      else {
        const result = await databaseAPI<DatabaseListResult>(`/api/databases/v1/sessions/${encodeURIComponent(sessions.value[connection.id].session_id)}/databases`, { cache: "no-store" });
        databases.value = { ...databases.value, [connection.id]: result.databases };
      }
    } catch {}
  }
  const activeConnection = connections.value.find(connection => connection.id === saved.active_connection_id);
  if (activeConnection && saved.active_database && (databases.value[activeConnection.id] || []).includes(saved.active_database)) {
    workspaceStateReady = true;
    await selectDatabase(activeConnection, saved.active_database);
  }
  workspaceStateReady = true;
  saveWorkspaceState();
}

function addConnection() {
  Object.assign(form, blankForm(), { hostID: preferredHostID() });
  clearFormErrors();
  editorPane.value = "general";
  resetConnectionTest();
  editorOpen.value = true;
}

function editConnection(connection: DatabaseWorkspaceConnection) {
  Object.assign(form, {
    id: connection.id,
    name: connection.name,
    hostID: connection.host_id,
    driver: connection.driver,
    host: connection.db_host,
    port: connection.db_port,
    database: connection.database_name,
    username: connection.username,
    password: "",
    clearPassword: false,
    hasPassword: connection.has_password,
    tlsMode: connection.tls_mode,
    readWrite: connection.read_write,
    groupName: connection.group_name,
    favorite: connection.favorite,
    maintenanceDatabase: connection.options.maintenance_database || "",
    charset: connection.options.charset || "",
    timeZone: connection.options.time_zone || "",
    serverName: connection.options.tls?.server_name || "",
    ca: connection.options.tls?.ca || "",
  });
  clearFormErrors();
  editorPane.value = "general";
  resetConnectionTest();
  editorOpen.value = true;
}

function duplicateConnection(connection: DatabaseWorkspaceConnection) {
  editConnection(connection);
  form.id = "";
  form.name = `${connection.name} 副本`;
  form.password = "";
  form.clearPassword = false;
  form.hasPassword = false;
}

function clearFormErrors() {
  formError.value = "";
  for (const key of Object.keys(formErrors)) delete formErrors[key];
}

function resetConnectionTest() {
  connectionTestResult.value = undefined;
  connectionTestError.value = "";
}

function onDriverChange() {
  if (form.port === 3306 || form.port === 5432) form.port = form.driver === "mysql" ? 3306 : 5432;
  if (form.driver !== "postgres") form.maintenanceDatabase = "";
}

function validateForm() {
  clearFormErrors();
  if (!form.name.trim()) return fieldError("name", "请输入连接名称");
  if (!form.hostID) return fieldError("host_id", "请选择 SSH 跳板主机");
  if (!form.host.trim()) return fieldError("db_host", "请输入数据库地址");
  if (!Number.isInteger(form.port) || form.port < 1 || form.port > 65535) return fieldError("db_port", "端口必须在 1 到 65535 之间");
  if (!form.username.trim()) return fieldError("username", "请输入数据库用户名");
  return true;
}

function fieldError(field: string, message: string) {
  formErrors[field] = message;
  formError.value = message;
  editorPane.value = field === "host_id" ? "ssh"
    : field === "tls_mode" || field === "server_name" || field === "ca" ? "tls"
      : field === "group_name" || field === "maintenance_database" || field === "charset" || field === "time_zone" || field === "read_write" ? "advanced"
        : "general";
  return false;
}

async function saveConnection(testAfter = false) {
  if (!validateForm()) return;
  saving.value = true;
  clearFormErrors();
  try {
    const options: DatabaseDriverOptions = {
      maintenance_database: form.maintenanceDatabase.trim() || undefined,
      charset: form.charset.trim() || undefined,
      time_zone: form.timeZone.trim() || undefined,
      tls: (form.serverName.trim() || form.ca.trim()) ? {
        server_name: form.serverName.trim() || undefined,
        ca: form.ca.trim() || undefined,
      } : undefined,
    };
    const payload: Record<string, unknown> = {
      name: form.name.trim(), host_id: form.hostID, driver: form.driver,
      db_host: form.host.trim(), db_port: form.port, database_name: form.database.trim(),
      username: form.username.trim(), tls_mode: form.tlsMode, read_write: form.readWrite,
      group_name: form.groupName.trim(), favorite: form.favorite,
      sort_order: form.id ? connections.value.find(item => item.id === form.id)?.sort_order || 0 : connections.value.length,
      options,
    };
    if (form.clearPassword) payload.password = "";
    else if (form.password) payload.password = form.password;
    const path = form.id
      ? `/api/databases/v1/connections/${encodeURIComponent(form.id)}`
      : "/api/databases/v1/connections";
    const saved = await databaseAPI<DatabaseWorkspaceConnection>(path, {
      method: form.id ? "PUT" : "POST",
      body: databaseJSON(payload),
    });
    replaceConnection(saved);
    clearConnectionSession(saved.id);
    form.id = saved.id;
    form.hasPassword = saved.has_password;
    form.password = "";
    form.clearPassword = false;
    resetConnectionTest();
    if (testAfter) {
      ElMessage.success("数据库连接已保存，正在测试");
      await testConnection(saved);
    } else {
      editorOpen.value = false;
      ElMessage.success("数据库连接已保存");
    }
  } catch (error) {
    setAPIError(error);
  } finally {
    saving.value = false;
  }
}

async function testConnection(connection: DatabaseWorkspaceConnection) {
  if (!componentAvailable.value) return ElMessage.warning("当前服务端未启用数据库工作台组件");
  testingID.value = connection.id;
  resetConnectionTest();
  try {
    const result = await databaseAPI<DatabaseTestResult>(`/api/databases/v1/connections/${encodeURIComponent(connection.id)}/test`, {
      method: "POST",
      body: "{}",
    });
    if (result.ok) ElMessage.success(`连接成功${result.server_version ? ` · ${result.server_version}` : ""}`);
    else ElMessage.error(result.message || "数据库连接失败");
    connectionTestResult.value = result;
    connection.last_error = result.ok ? "" : result.message || "";
    connection.last_connected_at = result.ok ? new Date().toISOString() : connection.last_connected_at;
  } catch (error) {
    connectionTestError.value = errorMessage(error);
    ElMessage.error(connectionTestError.value);
  } finally {
    testingID.value = "";
  }
}

function testSavedConnection() {
  const connection = connections.value.find(item => item.id === form.id);
  if (!connection) {
    connectionTestError.value = "请先保存连接，再测试已保存的配置。";
    return;
  }
  void testConnection(connection);
}

function testStageLabel(name: string) {
  return ({
    validate_config: "配置校验",
    database_connection: "数据库连接",
    authentication: "认证",
    session_initialization: "会话初始化",
  } as Record<string, string>)[name] || name;
}

function testStageStatus(status: DatabaseTestResult["stages"][number]["status"]) {
  return status === "ok" ? "成功" : status === "failed" ? "失败" : "跳过";
}

async function toggleConnection(connection: DatabaseWorkspaceConnection) {
  if (!componentAvailable.value) return;
  const next = new Set(expanded.value);
  if (next.has(connection.id)) {
    next.delete(connection.id);
    expanded.value = next;
    const remainingDatabaseKeys = new Set<string>();
    for (const key of expandedDatabaseKeys.value) {
      if (!key.startsWith(`${connection.id}\u0000`)) remainingDatabaseKeys.add(key);
    }
    expandedDatabaseKeys.value = remainingDatabaseKeys;
    saveWorkspaceState();
    return;
  }
  next.add(connection.id);
  expanded.value = next;
  saveWorkspaceState();
  await loadDatabases(connection);
}

function loadDatabases(connection: DatabaseWorkspaceConnection, forceReconnect = false) {
  const requestKey = `${connection.id}:${forceReconnect ? "reconnect" : "reuse"}`;
  const pending = databaseLoadRequests.get(requestKey);
  if (pending) return pending;
  const request = performLoadDatabases(connection, forceReconnect).finally(() => {
    databaseLoadRequests.delete(requestKey);
  });
  databaseLoadRequests.set(requestKey, request);
  return request;
}

async function performLoadDatabases(connection: DatabaseWorkspaceConnection, forceReconnect = false) {
  databaseLoading.value = { ...databaseLoading.value, [connection.id]: true };
  databaseErrors.value = { ...databaseErrors.value, [connection.id]: "" };
  try {
    let session: DatabaseWorkspaceSession | undefined = sessions.value[connection.id];
    if (session && !forceReconnect) {
      try {
        await databaseAPI(`/api/databases/v1/sessions/${encodeURIComponent(session.session_id)}/status`, { cache: "no-store" });
      } catch {
        const remaining = { ...sessions.value };
        delete remaining[connection.id];
        sessions.value = remaining;
        session = undefined;
      }
    }
    if (session && forceReconnect) {
      await closeSession(session);
      const remaining = { ...sessions.value };
      delete remaining[connection.id];
      sessions.value = remaining;
      session = undefined;
    }
    if (!session) {
      session = await databaseAPI<DatabaseWorkspaceSession>(`/api/databases/v1/connections/${encodeURIComponent(connection.id)}/sessions`, {
        method: "POST",
        body: databaseJSON({ database: connection.database_name || "", purpose: connection.database_name ? "workspace" : "maintenance" }),
      });
    }
    sessions.value = { ...sessions.value, [connection.id]: session };
    saveWorkspaceState();
    const result = await databaseAPI<DatabaseListResult>(`/api/databases/v1/sessions/${encodeURIComponent(session.session_id)}/databases`, { cache: "no-store" });
    databases.value = { ...databases.value, [connection.id]: result.databases };
    saveWorkspaceState();
    if (props.openInWorkspace && activeConnectionID.value === connection.id && activeDatabase.value && result.databases.includes(activeDatabase.value)) {
      emit("workspace", { connection, session_id: session.session_id, database: activeDatabase.value });
    }
  } catch (error) {
    databaseErrors.value = { ...databaseErrors.value, [connection.id]: errorMessage(error) };
  } finally {
    databaseLoading.value = { ...databaseLoading.value, [connection.id]: false };
  }
}

async function refreshConnection(connection: DatabaseWorkspaceConnection) {
  await loadDatabases(connection, true);
}

async function closeSession(session: DatabaseWorkspaceSession) {
  try {
    await databaseAPI<{ deleted: boolean }>(`/api/databases/v1/sessions/${encodeURIComponent(session.session_id)}`, { method: "DELETE" });
  } catch {}
}

async function removeConnection(connection: DatabaseWorkspaceConnection) {
  try {
    await ElMessageBox.confirm(`删除“${connection.name}”？已保存的数据库密码也会一起删除。`, "删除数据库连接", {
      type: "warning", confirmButtonText: "删除", cancelButtonText: "取消",
    });
  } catch { return; }
  const session = sessions.value[connection.id];
  if (session) await closeSession(session);
  try {
    await databaseAPI(`/api/databases/v1/connections/${encodeURIComponent(connection.id)}`, { method: "DELETE" });
    connections.value = connections.value.filter(item => item.id !== connection.id);
    clearConnectionSession(connection.id);
    emit("count", connections.value.length);
    ElMessage.success("数据库连接已删除");
  } catch (error) {
    ElMessage.error(errorMessage(error));
  }
}

function objectKey(connection: DatabaseWorkspaceConnection, database: string) {
  return `${connection.id}\u0000${database}`;
}

function focusDatabase(connection: DatabaseWorkspaceConnection, database: string) {
  activeConnectionID.value = connection.id;
  activeDatabase.value = database;
  saveWorkspaceState();
}

function objectGroups(connection: DatabaseWorkspaceConnection, database: string) {
  const items = objects.value[objectKey(connection, database)]?.items || [];
  const labels: Record<DatabaseObjectType, string> = {
    table: "表",
    view: "视图",
    materialized_view: "物化视图",
    function: "函数",
    procedure: "存储过程",
  };
  return (["table", "view", "materialized_view", "function", "procedure"] as DatabaseObjectType[])
    .map(type => ({ type, label: labels[type], items: items.filter(item => item.type === type) }))
    .filter(group => group.items.length);
}

function objectTypeLabel(type: DatabaseObjectType) {
  return ({ table: "数据表", view: "视图", materialized_view: "物化视图", function: "函数", procedure: "存储过程" })[type];
}

async function selectDatabase(connection: DatabaseWorkspaceConnection, database: string) {
  focusDatabase(connection, database);
  objectSearch.value = "";
  emit("select", { connection, database });
  if (!sessions.value[connection.id]) await loadDatabases(connection);
  const session = sessions.value[connection.id];
  if (props.openInWorkspace && session) emit("workspace", { connection, session_id: session.session_id, database });
  if (!props.openInWorkspace) await loadObjects(connection, database);
}

function activateObject(connection: DatabaseWorkspaceConnection, database: string, object: DatabaseObjectInfo) {
  if (props.openInWorkspace) {
    const session = sessions.value[connection.id];
    if (session) {
      activeConnectionID.value = connection.id;
      activeDatabase.value = database;
      emit("workspace", { connection, session_id: session.session_id, database, schema: object.schema || "", object });
      return;
    }
  }
  void openTableStructure(connection, database, object);
}

async function openSQLConsole(connection: DatabaseWorkspaceConnection, database = "") {
  const targetDatabase = database || (activeConnectionID.value === connection.id ? activeDatabase.value : "") || connection.database_name;
  if (!targetDatabase) {
    ElMessage.warning("请先展开连接并选择数据库");
    return;
  }
  if (!sessions.value[connection.id]) await loadDatabases(connection);
  if (!sessions.value[connection.id]) {
    ElMessage.error("数据库会话未建立，请重试");
    return;
  }
  activeConnectionID.value = connection.id;
  activeDatabase.value = targetDatabase;
  sqlConnectionID.value = connection.id;
  sqlDatabase.value = targetDatabase;
  sqlConsoleOpen.value = true;
}

function refreshAfterSQL() {
  const connection = connections.value.find(item => item.id === sqlConnectionID.value);
  if (connection && sqlDatabase.value) void loadObjects(connection, sqlDatabase.value);
}

async function openTableManager(connection: DatabaseWorkspaceConnection, database: string, mode: "create" | "drop", object?: DatabaseObjectInfo) {
  if (!sessions.value[connection.id]) await loadDatabases(connection);
  const session = sessions.value[connection.id];
  if (!session) return ElMessage.error("数据库会话未建立，请重试");
  tableManagerMode.value = mode;
  tableManagerConnectionID.value = connection.id;
  tableManagerDatabase.value = database;
  tableManagerSchema.value = object?.schema || "";
  tableManagerTable.value = undefined;
  if (mode === "drop") {
    if (!object) return;
    const params = new URLSearchParams({ database, schema: object.schema || "", table: object.name });
    try {
      tableManagerTable.value = await databaseAPI<DatabaseTableInfo>(`/api/databases/v1/sessions/${encodeURIComponent(session.session_id)}/table?${params}`, { cache: "no-store" });
    } catch (error) {
      return ElMessage.error(errorMessage(error));
    }
  }
  tableManagerOpen.value = true;
}

function refreshAfterTableChange() {
  const connection = connections.value.find(item => item.id === tableManagerConnectionID.value);
  if (connection && tableManagerDatabase.value) void loadObjects(connection, tableManagerDatabase.value);
  if (tableManagerMode.value === "drop") {
    structureOpen.value = false;
    tableInfo.value = undefined;
  }
}

function openActiveSQLConsole() {
  const connection = connections.value.find(item => item.id === activeConnectionID.value);
  if (connection) void openSQLConsole(connection, activeDatabase.value);
}

async function loadObjects(connection: DatabaseWorkspaceConnection, database: string) {
  const key = objectKey(connection, database);
  const sequence = (objectRequestSequence[key] || 0) + 1;
  objectRequestSequence[key] = sequence;
  objectLoading.value = { ...objectLoading.value, [key]: true };
  objectErrors.value = { ...objectErrors.value, [key]: "" };
  try {
    const params = new URLSearchParams({ database });
    if (objectSearch.value.trim()) params.set("q", objectSearch.value.trim());
    const result = await databaseAPI<DatabaseObjectList>(
      `/api/databases/v1/sessions/${encodeURIComponent(sessions.value[connection.id]?.session_id || "")}/objects?${params}`,
      { cache: "no-store" },
    );
    if (objectRequestSequence[key] !== sequence) return;
    if (result.database !== database) throw new Error("数据库对象响应与当前数据库不一致，已丢弃旧结果");
    objects.value = { ...objects.value, [key]: result };
  } catch (error) {
    if (objectRequestSequence[key] !== sequence) return;
    objectErrors.value = { ...objectErrors.value, [key]: errorMessage(error) };
  } finally {
    if (objectRequestSequence[key] === sequence) objectLoading.value = { ...objectLoading.value, [key]: false };
  }
}

async function openTableStructure(connection: DatabaseWorkspaceConnection, database: string, object: DatabaseObjectInfo) {
  if (object.type === "function" || object.type === "procedure") {
    ElMessage.info("函数和存储过程将在 SQL 控制台阶段提供专用编辑入口");
    return;
  }
  activeConnectionID.value = connection.id;
  activeDatabase.value = database;
  structureConnectionID.value = connection.id;
  structureOpen.value = true;
  structureLoading.value = true;
  structureError.value = "";
  structureTab.value = "data";
  tableInfo.value = undefined;
  rowsResult.value = undefined;
  rowsError.value = "";
  rowsPage.value = 1;
  rowSortColumn.value = "";
  rowSortDirection.value = "asc";
  rowFilters.value = [];
  filterColumn.value = "";
  filterOperator.value = "contains";
  filterValue.value = "";
  const sequence = ++structureRequestSequence;
  try {
    const params = new URLSearchParams({ database, schema: object.schema || "", table: object.name });
    const result = await databaseAPI<DatabaseTableInfo>(
      `/api/databases/v1/sessions/${encodeURIComponent(sessions.value[connection.id]?.session_id || "")}/table?${params}`,
      { cache: "no-store" },
    );
    if (sequence !== structureRequestSequence) return;
    if (result.database !== database || result.table !== object.name) throw new Error("表结构响应与当前对象不一致，已丢弃旧结果");
    tableInfo.value = result;
    filterColumn.value = result.columns[0]?.name || "";
    structureLoading.value = false;
    await loadTableRows(connection.id, result, 1);
  } catch (error) {
    if (sequence !== structureRequestSequence) return;
    structureError.value = errorMessage(error);
  } finally {
    if (sequence === structureRequestSequence && !tableInfo.value) structureLoading.value = false;
  }
}

async function refreshStructureAfterSchema() {
  if (!tableInfo.value) return;
  const connection = connections.value.find(item => item.id === structureConnectionID.value);
  const session = sessions.value[structureConnectionID.value];
  if (!connection || !session) return;
  const params = new URLSearchParams({ database: tableInfo.value.database, schema: tableInfo.value.schema || "", table: tableInfo.value.table });
  try {
    const fresh = await databaseAPI<DatabaseTableInfo>(`/api/databases/v1/sessions/${encodeURIComponent(session.session_id)}/table?${params}`, { cache: "no-store" });
    tableInfo.value = fresh;
    rowFilters.value = [];
    rowSortColumn.value = "";
    await loadTableRows(structureConnectionID.value, fresh, 1);
    void loadObjects(connection, fresh.database);
  } catch (error) {
    structureError.value = errorMessage(error);
  }
}

async function loadTableRows(connectionID: string, info: DatabaseTableInfo, page: number) {
  const connection = connections.value.find(item => item.id === connectionID);
  const session = connection ? sessions.value[connection.id] : undefined;
  if (!connection || !session) {
    rowsError.value = "数据库会话已过期，请重新展开连接";
    return;
  }
  const sequence = ++rowsRequestSequence;
  rowsLoading.value = true;
  rowsError.value = "";
  rowsPage.value = page;
  try {
    const sort = rowSortColumn.value ? [{ column: rowSortColumn.value, direction: rowSortDirection.value }] : [];
    const result = await databaseAPI<DatabaseRowsResult>(`/api/databases/v1/sessions/${encodeURIComponent(session.session_id)}/rows/query`, {
      method: "POST",
      body: databaseJSON({
        object: { database: info.database, schema: info.schema || "", table: info.table },
        page: { number: page, size: rowsPageSize.value },
        sort,
        filters: rowFilters.value,
        include_total: false,
        expected_revision: info.revision,
      }),
    });
    if (sequence !== rowsRequestSequence) return;
    if (result.table_revision && result.table_revision !== info.revision) {
      throw new Error("表结构已变化，请关闭弹窗后重新打开");
    }
    rowsResult.value = result;
  } catch (error) {
    if (sequence !== rowsRequestSequence) return;
    rowsError.value = errorMessage(error);
  } finally {
    if (sequence === rowsRequestSequence) rowsLoading.value = false;
  }
}

function changeRowsPage(delta: number) {
  if (!tableInfo.value || rowsLoading.value) return;
  const next = Math.max(1, rowsPage.value + delta);
  void loadTableRows(structureConnectionID.value, tableInfo.value, next);
}

function changeRowsPageSize() {
  if (!tableInfo.value) return;
  void loadTableRows(structureConnectionID.value, tableInfo.value, 1);
}

function changeRowSort(event: { prop?: string; order?: "ascending" | "descending" | null }) {
  rowSortColumn.value = event.order ? event.prop || "" : "";
  rowSortDirection.value = event.order === "descending" ? "desc" : "asc";
  if (tableInfo.value) void loadTableRows(structureConnectionID.value, tableInfo.value, 1);
}

function addRowFilter() {
  if (!tableInfo.value || !filterColumn.value) return;
  const needsValue = filterOperator.value !== "is_null" && filterOperator.value !== "is_not_null";
  if (needsValue && !filterValue.value.trim()) {
    ElMessage.warning("请输入筛选值");
    return;
  }
  rowFilters.value = [...rowFilters.value, {
    column: filterColumn.value,
    operator: filterOperator.value,
    ...(needsValue ? { value: filterValue.value } : {}),
  }];
  filterValue.value = "";
  void loadTableRows(structureConnectionID.value, tableInfo.value, 1);
}

function removeRowFilter(index: number) {
  rowFilters.value = rowFilters.value.filter((_, current) => current !== index);
  if (tableInfo.value) void loadTableRows(structureConnectionID.value, tableInfo.value, 1);
}

function rowFilterLabel(filter: { column: string; operator: string; value?: string }) {
  const labels: Record<string, string> = {
    eq: "=", ne: "≠", lt: "<", lte: "≤", gt: ">", gte: "≥",
    contains: "包含", starts_with: "开头是", ends_with: "结尾是", is_null: "为空", is_not_null: "不为空",
  };
  return `${filter.column} ${labels[filter.operator] || filter.operator}${filter.value !== undefined ? ` ${filter.value}` : ""}`;
}

function showDataTab() {
  structureTab.value = "data";
  if (!rowsResult.value && !rowsLoading.value && tableInfo.value) void loadTableRows(structureConnectionID.value, tableInfo.value, rowsPage.value);
}

function formatCell(value: unknown) {
  if (value === null || value === undefined) return "NULL";
  if (typeof value === "object") {
    const cell = value as Record<string, unknown>;
    if (cell.kind === "binary") return `[二进制 ${Number(cell.size || 0).toLocaleString()} B]`;
    if (typeof cell.value === "string") return cell.value;
    try { return JSON.stringify(value); } catch { return String(value); }
  }
  return String(value);
}

function isKeyColumn(name: string) {
  return rowKeyNames.value.includes(name);
}

function openInsertRow() {
  if (!canEditTable.value || !tableInfo.value) return;
  rowEditorMode.value = "insert";
  rowEditorKey.value = {};
  rowEditorExpectedVersion.value = "";
  rowEditorError.value = "";
  rowEditorValues.value = {};
  rowEditorIncluded.value = {};
  rowEditorNulls.value = {};
  for (const column of rowEditorColumns.value) {
    rowEditorIncluded.value[column.name] = !column.nullable && column.default === null && !column.auto_increment;
  }
  rowEditorOpen.value = true;
}

function openEditRow(rowIndex: number) {
  if (!canEditTable.value || !tableInfo.value || !rowsResult.value) return;
  if (!rowsResult.value.row_keys[rowIndex] || !rowsResult.value.row_versions[rowIndex]) {
    ElMessage.warning("当前表没有可用于安全更新的主键或唯一键");
    return;
  }
  rowEditorMode.value = "update";
  rowEditorKey.value = rowsResult.value.row_keys[rowIndex] || {};
  rowEditorExpectedVersion.value = rowsResult.value.row_versions[rowIndex] || "";
  rowEditorError.value = "";
  rowEditorValues.value = {};
  rowEditorIncluded.value = {};
  rowEditorNulls.value = {};
  const values = rowsResult.value.rows[rowIndex] || [];
  for (const column of rowEditorColumns.value) {
    const value = values[column.position - 1];
    rowEditorNulls.value[column.name] = value === null;
    rowEditorValues.value[column.name] = value === null ? "" : formatCell(value);
    rowEditorIncluded.value[column.name] = false;
  }
  rowEditorOpen.value = true;
}

function mutationFieldValue(column: DatabaseColumnInfo): unknown {
  if (rowEditorNulls.value[column.name]) return null;
  const value = rowEditorValues.value[column.name] || "";
  if (column.type_class === "json") {
    try { return JSON.parse(value); }
    catch { throw new Error(`${column.name} 不是有效 JSON`); }
  }
  if (column.type_class === "boolean") {
    if (value === "true" || value === "1") return true;
    if (value === "false" || value === "0" || value === "") return false;
  }
  if (column.type_class === "binary") return { kind: "binary", base64: value };
  return value;
}

async function saveRow() {
  if (!tableInfo.value || !rowsResult.value) return;
  rowEditorError.value = "";
  const values: Record<string, unknown> = {};
  try {
    for (const column of rowEditorColumns.value) {
      if (!rowEditorIncluded.value[column.name]) continue;
      if (rowEditorMode.value === "update" && isKeyColumn(column.name)) continue;
      values[column.name] = mutationFieldValue(column);
    }
  } catch (error) {
    rowEditorError.value = error instanceof Error ? error.message : "字段值格式无效";
    return;
  }
  if (rowEditorMode.value === "update" && !Object.keys(values).length) {
    rowEditorError.value = "请选择至少一个要修改的字段";
    return;
  }
  rowSaving.value = true;
  try {
    const path = `/api/databases/v1/sessions/${encodeURIComponent(sessions.value[structureConnectionID.value]?.session_id || "")}/rows/${rowEditorMode.value === "insert" ? "insert" : "update"}`;
    const result = await databaseAPI<DatabaseRowMutationResult>(path, {
      method: "POST",
      body: databaseJSON({
        object: { database: tableInfo.value.database, schema: tableInfo.value.schema || "", table: tableInfo.value.table },
        expected_revision: tableInfo.value.revision,
        rows: [{
          ...(rowEditorMode.value === "update" ? { key: rowEditorKey.value, expected_row_version: rowEditorExpectedVersion.value } : {}),
          values,
        }],
      }),
    });
    ElMessage.success(rowEditorMode.value === "insert" ? `已新增 ${result.affected_rows} 行` : `已修改 ${result.affected_rows} 行`);
    rowEditorOpen.value = false;
    await loadTableRows(structureConnectionID.value, tableInfo.value, rowEditorMode.value === "insert" ? 1 : rowsPage.value);
  } catch (error) {
    rowEditorError.value = errorMessage(error);
  } finally {
    rowSaving.value = false;
  }
}

async function deleteRow(rowIndex: number) {
  if (!tableInfo.value || !rowsResult.value || !canEditTable.value) return;
  try {
    await ElMessageBox.confirm("删除后无法撤销，确认删除当前行？", "删除数据行", { type: "warning", confirmButtonText: "删除", cancelButtonText: "取消" });
  } catch { return; }
  const path = `/api/databases/v1/sessions/${encodeURIComponent(sessions.value[structureConnectionID.value]?.session_id || "")}/rows/delete`;
  try {
    await databaseAPI<DatabaseRowMutationResult>(path, {
      method: "POST",
      body: databaseJSON({
        object: { database: tableInfo.value.database, schema: tableInfo.value.schema || "", table: tableInfo.value.table },
        expected_revision: tableInfo.value.revision,
        rows: [{ key: rowsResult.value.row_keys[rowIndex], expected_row_version: rowsResult.value.row_versions[rowIndex] }],
      }),
    });
    ElMessage.success("数据行已删除");
    await loadTableRows(structureConnectionID.value, tableInfo.value, rowsPage.value);
  } catch (error) {
    ElMessage.error(errorMessage(error));
  }
}

function isSortableColumn(column: DatabaseColumnInfo) {
  return !["json", "geometry", "array"].includes(column.type_class);
}

function scheduleObjectSearch(connection: DatabaseWorkspaceConnection) {
  if (objectSearchTimer) window.clearTimeout(objectSearchTimer);
  objectSearchTimer = window.setTimeout(() => {
    if (activeDatabase.value) void loadObjects(connection, activeDatabase.value);
  }, 250);
}

function openContextMenu(event: MouseEvent, target: ContextTarget) {
  event.preventDefault();
  contextMenu.value = { x: Math.min(event.clientX, window.innerWidth - 190), y: Math.min(event.clientY, window.innerHeight - 190), target };
}

function openKeyboardContextMenu(event: KeyboardEvent, target: ContextTarget) {
  event.preventDefault();
  const rect = (event.currentTarget as HTMLElement | null)?.getBoundingClientRect();
  contextMenu.value = {
    x: Math.min(rect?.left || 80, window.innerWidth - 190),
    y: Math.min((rect?.bottom || 80) + 4, window.innerHeight - 190),
    target,
  };
}

function closeContextMenu(event?: Event) {
  if (!contextMenu.value) return;
  if (event instanceof PointerEvent && (event.target as HTMLElement | null)?.closest?.(".database-context-menu")) return;
  contextMenu.value = undefined;
}

function handleWindowKeydown(event: KeyboardEvent) {
  if (event.key === "Escape") {
    contextMenu.value = undefined;
    if (editorOpen.value) editorOpen.value = false;
  }
}

async function copyText(value: string, label = "数据库名称") {
  try {
    await navigator.clipboard.writeText(value);
    ElMessage.success(`${label}已复制`);
  } catch {
    ElMessage.error("复制失败");
  }
}

function runContextAction(action: "data" | "structure" | "sql" | "create-table" | "drop-table" | "test" | "edit" | "copy" | "duplicate" | "refresh" | "delete" | "delete-connection") {
  const target = contextMenu.value?.target;
  contextMenu.value = undefined;
  if (!target) return;
  const connection = target.connection;
  if (action === "data" && (target.kind === "database" || target.kind === "object")) void selectDatabase(connection, target.database);
  if (action === "structure" && target.kind === "object") void openTableStructure(connection, target.database, target.object);
  if (action === "sql" && target.kind !== "object") void openSQLConsole(connection, target.kind === "database" ? target.database : "");
  if (action === "create-table" && target.kind === "database") void openTableManager(connection, target.database, "create");
  if (action === "drop-table" && target.kind === "object" && target.object.type === "table") void openTableManager(connection, target.database, "drop", target.object);
  if (action === "test") void testConnection(connection);
  if (action === "edit") editConnection(connection);
  if (action === "copy") void copyText(target.kind === "object" ? target.object.name : target.kind === "database" ? target.database : connection.name);
  if (action === "duplicate") duplicateConnection(connection);
  if (action === "refresh") {
    if (target.kind === "object") void loadObjects(connection, target.database);
    else void refreshConnection(connection);
  }
  if (action === "delete-connection") void removeConnection(connection);
}

function setAPIError(error: unknown) {
  formError.value = errorMessage(error);
  if (error instanceof ApiError && error.body.details?.field) formErrors[error.body.details.field] = formError.value;
}

function errorMessage(error: unknown) {
  if (error instanceof ApiError) return error.body.message || "数据库操作失败";
  if (error instanceof Error) return error.message || "数据库操作失败";
  return "数据库操作失败";
}
</script>

<template>
  <section class="database-workspace" aria-label="数据库工作台">
    <header class="database-workspace-toolbar">
      <div>
        <strong>我的连接</strong>
        <small>{{ connections.length }} 个连接</small>
      </div>
      <button type="button" title="新建数据库连接" aria-label="新建数据库连接" @click="addConnection">
        <CirclePlus :size="16" />
      </button>
    </header>

    <div v-if="status && !componentAvailable" class="database-component-state">
      <WifiOff :size="16" />
      <div>
        <strong>{{ contractMismatch ? "数据库组件版本不兼容" : "数据库工作台未启用" }}</strong>
        <span>{{ contractMismatch ? "请刷新网页或升级服务端后重试。" : status.reason || "使用 database 构建标签启用可选组件。" }}</span>
      </div>
    </div>

    <div v-if="loading" class="database-loading" aria-live="polite"><LoaderCircle :size="16" class="spin" />正在加载连接…</div>
    <div v-else-if="loadError" class="database-load-state error">
      <span>{{ loadError }}</span><button type="button" @click="load">重试</button>
    </div>
    <div v-else-if="!connections.length" class="database-empty-state">
      <Database :size="24" /><strong>还没有数据库连接</strong>
      <span>连接会保存在当前账号下，密码使用 Vault 加密。</span>
      <button type="button" @click="addConnection">新建连接</button>
    </div>

    <div v-else class="database-connection-groups">
      <section v-for="group in groupedConnections" :key="group.name" class="database-connection-group">
        <header><span>{{ group.name }}</span><small>{{ group.items.length }}</small></header>
        <article
          v-for="connection in group.items"
          :key="connection.id"
          class="database-connection-row"
          :class="{ expanded: expanded.has(connection.id), active: activeConnectionID === connection.id, favorite: connection.favorite, 'read-write': connection.read_write }"
          @contextmenu="openContextMenu($event, { kind: 'connection', connection })"
        >
          <div class="database-connection-line">
            <button
              type="button"
              class="database-expand"
              :disabled="!componentAvailable || databaseLoading[connection.id]"
              :aria-label="expanded.has(connection.id) ? `收起 ${connection.name}` : `展开 ${connection.name}`"
              @click="toggleConnection(connection)"
            >
              <ChevronRight :size="14" />
            </button>
            <button type="button" class="database-connection-main" @click="toggleConnection(connection)" @keydown.shift.f10.stop="openKeyboardContextMenu($event, { kind: 'connection', connection })" @keydown.contextmenu.stop.prevent="openKeyboardContextMenu($event, { kind: 'connection', connection })">
              <span class="database-driver-icon" :class="connection.driver"><Database :size="15" /><small>{{ connection.driver === "mysql" ? "M" : "P" }}</small></span>
              <span class="database-connection-copy">
                <strong><Star v-if="connection.favorite" :size="11" fill="currentColor" />{{ connection.name }}</strong>
              </span>
            </button>
          </div>
          <div v-if="expanded.has(connection.id)" class="database-instance-list">
            <div v-if="databaseErrors[connection.id] && !databaseLoading[connection.id]" class="database-instance-message error">
              <span>{{ databaseErrors[connection.id] }}</span><button type="button" @click="refreshConnection(connection)">重试</button>
            </div>
            <div v-else-if="!databaseLoading[connection.id] && !databases[connection.id]?.length" class="database-instance-message">数据库账号没有可读取的数据库。</div>
            <div v-for="database in databases[connection.id] || []" :key="database" class="database-node">
              <button
                type="button"
                class="database-instance"
                :class="{ active: activeConnectionID === connection.id && activeDatabase === database }"
                :title="`单击选中，双击在右侧打开 ${database}`"
                @click="focusDatabase(connection, database)"
                @dblclick.stop="selectDatabase(connection, database)"
                @keydown.enter.prevent="selectDatabase(connection, database)"
                @contextmenu.stop="openContextMenu($event, { kind: 'database', connection, database })"
                @keydown.shift.f10.stop="openKeyboardContextMenu($event, { kind: 'database', connection, database })"
                @keydown.contextmenu.stop.prevent="openKeyboardContextMenu($event, { kind: 'database', connection, database })"
              >
                <Database :size="14" /><span>{{ database }}</span>
              </button>
            </div>
          </div>
        </article>
      </section>
    </div>

    <footer v-if="activeDatabase" class="database-selected-target">
      <span>当前数据库</span><strong>{{ activeDatabase }}</strong><button type="button" @click="openActiveSQLConsole">SQL</button>
    </footer>

    <Teleport to="body">
      <div
        v-if="contextMenu"
        class="database-context-menu"
        role="menu"
        aria-label="数据库操作"
        :style="{ left: `${contextMenu.x}px`, top: `${contextMenu.y}px` }"
        @pointerdown.stop
      >
        <button v-if="contextMenu.target.kind === 'database' || contextMenu.target.kind === 'object'" type="button" role="menuitem" @click="runContextAction('data')"><Database :size="14" />打开数据库</button>
        <button v-if="contextMenu.target.kind !== 'object'" type="button" role="menuitem" @click="runContextAction('sql')"><TerminalSquare :size="14" />打开 SQL 控制台</button>
        <button v-if="contextMenu.target.kind === 'database'" type="button" role="menuitem" @click="runContextAction('create-table')"><CirclePlus :size="14" />创建表</button>
        <button v-if="contextMenu.target.kind === 'object'" type="button" role="menuitem" @click="runContextAction('structure')"><Table2 :size="14" />查看结构</button>
        <button v-if="contextMenu.target.kind === 'object' && contextMenu.target.object.type === 'table'" type="button" role="menuitem" class="danger" @click="runContextAction('drop-table')"><Trash2 :size="14" />删除表</button>
        <button v-if="contextMenu.target.kind === 'connection'" type="button" role="menuitem" @click="runContextAction('test')"><Play :size="14" />测试连接</button>
        <button type="button" role="menuitem" @click="runContextAction('copy')"><Copy :size="14" />复制名称</button>
        <button v-if="contextMenu.target.kind === 'connection'" type="button" role="menuitem" @click="runContextAction('edit')"><Pencil :size="14" />编辑连接</button>
        <button v-if="contextMenu.target.kind === 'connection'" type="button" role="menuitem" @click="runContextAction('duplicate')"><Copy :size="14" />复制连接</button>
        <button type="button" role="menuitem" @click="runContextAction('refresh')"><RefreshCw :size="14" />刷新</button>
        <button v-if="contextMenu.target.kind === 'connection'" type="button" role="menuitem" class="danger" @click="runContextAction('delete-connection')"><Trash2 :size="14" />删除连接</button>
      </div>
    </Teleport>

    <el-dialog v-model="editorOpen" :title="editorTitle" width="min(680px, calc(100vw - 24px))" append-to-body class="database-editor-dialog">
      <el-form label-position="top" class="database-editor" @submit.prevent>
        <nav class="database-editor-tabs" role="tablist">
          <button type="button" role="tab" :aria-selected="editorPane === 'general'" :class="{ active: editorPane === 'general' }" @click="editorPane = 'general'">常规</button>
          <button type="button" role="tab" :aria-selected="editorPane === 'ssh'" :class="{ active: editorPane === 'ssh' }" @click="editorPane = 'ssh'">SSH 跳板</button>
          <button type="button" role="tab" :aria-selected="editorPane === 'tls'" :class="{ active: editorPane === 'tls' }" @click="editorPane = 'tls'">TLS</button>
          <button type="button" role="tab" :aria-selected="editorPane === 'advanced'" :class="{ active: editorPane === 'advanced' }" @click="editorPane = 'advanced'">高级</button>
        </nav>
        <div v-if="editorPane === 'general'" class="database-editor-grid database-editor-pane" role="tabpanel">
          <el-form-item label="连接名称" class="span-2" :error="formErrors.name">
            <el-input v-model="form.name" maxlength="100" placeholder="例如：订单生产库" autofocus />
          </el-form-item>
          <el-form-item label="数据库类型">
            <el-select v-model="form.driver" @change="onDriverChange">
              <el-option label="MySQL / MariaDB" value="mysql" />
              <el-option label="PostgreSQL" value="postgres" />
            </el-select>
          </el-form-item>
          <el-form-item label="默认数据库（可选）">
            <el-input v-model="form.database" placeholder="留空后展开连接自动检索" />
          </el-form-item>
          <el-form-item label="数据库地址" :error="formErrors.db_host">
            <el-input v-model="form.host" placeholder="127.0.0.1" />
          </el-form-item>
          <el-form-item label="端口" :error="formErrors.db_port">
            <el-input-number v-model="form.port" :min="1" :max="65535" controls-position="right" />
          </el-form-item>
          <el-form-item label="用户名" :error="formErrors.username">
            <el-input v-model="form.username" autocomplete="username" placeholder="db_user" />
          </el-form-item>
          <el-form-item :label="form.hasPassword ? '密码（留空保持原密码）' : '密码'">
            <el-input v-model="form.password" type="password" show-password autocomplete="new-password" placeholder="数据库密码" />
            <button v-if="form.hasPassword" type="button" class="database-inline-action" @click="form.clearPassword = !form.clearPassword; form.password = ''">
              {{ form.clearPassword ? "将清除已保存密码，点击撤销" : "清除已保存密码" }}
            </button>
          </el-form-item>
        </div>
        <div v-else-if="editorPane === 'ssh'" class="database-editor-pane" role="tabpanel">
          <div class="database-editor-grid">
            <el-form-item label="SSH 跳板主机" class="span-2" :error="formErrors.host_id">
              <el-select v-model="form.hostID" filterable placeholder="选择已保存认证的 SSH 主机">
                <el-option v-for="host in availableHosts" :key="host.id" :value="host.id" :label="`${host.name} · ${host.username}@${host.address}:${host.port}`" />
              </el-select>
              <small v-if="!availableHosts.length" class="database-field-hint">请先在主机管理中保存一个可非交互登录的 SSH 主机。</small>
            </el-form-item>
            <section class="database-route-preview span-2">
              <header><Server :size="15" /><strong>{{ selectedJumpHost ? "跳板链路" : "尚未选择跳板机" }}</strong><span>{{ selectedJumpHost ? "认证凭据已保存" : "需要 SSH 主机" }}</span></header>
              <div v-if="selectedJumpHost"><span>{{ selectedJumpHost.name }}</span><code>{{ selectedJumpHost.username }}@{{ selectedJumpHost.address }}:{{ selectedJumpHost.port }}</code><b>→</b><code>{{ form.username || "数据库用户" }}@{{ form.host || "数据库地址" }}:{{ form.port }}</code></div>
              <p>数据库流量由服务端先连接跳板主机，再转发到目标数据库。浏览器不会接触 SSH 或数据库密码。</p>
            </section>
          </div>
        </div>
        <div v-else-if="editorPane === 'tls'" class="database-editor-pane" role="tabpanel">
          <div class="database-editor-grid">
            <el-form-item label="TLS 校验模式" class="span-2">
              <el-select v-model="form.tlsMode">
                <el-option label="校验证书与主机名（推荐）" value="verify_identity" />
                <el-option label="仅校验证书链" value="verify_ca" />
                <el-option label="加密但不校验证书" value="require" />
                <el-option label="关闭 TLS" value="disable" />
              </el-select>
            </el-form-item>
            <el-form-item label="TLS ServerName" class="span-2">
              <el-input v-model="form.serverName" placeholder="默认使用数据库地址" />
            </el-form-item>
            <el-form-item label="CA 证书" class="span-2">
              <el-input v-model="form.ca" type="textarea" :rows="6" resize="vertical" placeholder="粘贴 PEM 证书；留空使用系统根证书" />
            </el-form-item>
          </div>
        </div>
        <div v-else class="database-editor-pane" role="tabpanel">
          <div class="database-editor-grid">
            <el-form-item label="连接分组">
              <el-input v-model="form.groupName" maxlength="100" placeholder="例如：生产/华东" />
            </el-form-item>
            <el-form-item label="权限模式">
              <el-radio-group v-model="form.readWrite">
                <el-radio-button :value="false"><ShieldCheck :size="13" />只读</el-radio-button>
                <el-radio-button :value="true">允许写入</el-radio-button>
              </el-radio-group>
            </el-form-item>
            <el-form-item v-if="form.driver === 'postgres'" label="维护数据库">
              <el-input v-model="form.maintenanceDatabase" placeholder="默认 postgres" />
            </el-form-item>
            <el-form-item label="字符集">
              <el-input v-model="form.charset" placeholder="例如 utf8mb4" />
            </el-form-item>
            <el-form-item label="会话时区">
              <el-input v-model="form.timeZone" placeholder="默认 UTC" />
            </el-form-item>
            <el-form-item label="收藏连接">
              <el-switch v-model="form.favorite" />
            </el-form-item>
            <p class="database-field-hint span-2">只读连接仍可执行查询，但所有数据写入和结构修改都会在服务端被拒绝。</p>
          </div>
        </div>
        <section v-if="connectionTestResult || connectionTestError || (form.id && testingID === form.id)" class="database-test-result" :class="{ error: connectionTestError || connectionTestResult?.ok === false }">
          <header><strong>{{ testingID === form.id ? "正在测试连接" : connectionTestResult?.ok ? "连接测试成功" : "连接测试失败" }}</strong><span v-if="connectionTestResult?.server_version">{{ connectionTestResult.server_version }}</span></header>
          <div v-if="connectionTestResult?.stages?.length" class="database-test-stages"><span v-for="stage in connectionTestResult.stages" :key="stage.name" :class="stage.status">{{ testStageLabel(stage.name) }} · {{ testStageStatus(stage.status) }} · {{ stage.elapsed_ms }} ms</span></div>
          <p v-if="connectionTestResult?.message || connectionTestError">{{ connectionTestResult?.message || connectionTestError }}</p>
        </section>
        <div v-if="formError" class="database-form-error" role="alert">{{ formError }}</div>
      </el-form>
      <template #footer>
        <div class="database-editor-footer">
          <span>{{ form.id ? "测试只使用上次保存的配置" : "保存后可测试连接并查看各阶段结果" }}</span>
          <div>
            <button type="button" class="database-dialog-button secondary" :disabled="!form.id || saving || Boolean(testingID)" title="测试上次保存的配置，当前未保存修改不会生效" @click="testSavedConnection"><LoaderCircle v-if="testingID" :size="14" class="spin" /><Play v-else :size="14" />测试连接</button>
            <button type="button" class="database-dialog-button secondary" :disabled="saving || Boolean(testingID)" @click="editorOpen = false"><X :size="14" />取消</button>
            <button type="button" class="database-dialog-button secondary" :disabled="saving || Boolean(testingID)" @click="saveConnection(true)"><Play :size="14" />保存并测试</button>
            <button type="button" class="database-dialog-button primary" :disabled="saving || Boolean(testingID)" @click="saveConnection(false)"><LoaderCircle v-if="saving" :size="14" class="spin" /><Server v-else :size="14" />保存连接</button>
          </div>
        </div>
      </template>
    </el-dialog>

    <el-dialog
      v-model="structureOpen"
      :title="`${tableInfo?.table || '数据库对象'} · 数据与结构`"
      width="min(960px, calc(100vw - 24px))"
      append-to-body
      class="database-structure-dialog"
    >
      <div v-if="structureLoading" class="database-structure-state"><LoaderCircle :size="18" class="spin" />正在读取结构…</div>
      <div v-else-if="structureError" class="database-structure-state error">
        <span>{{ structureError }}</span><button type="button" @click="structureOpen = false">关闭</button>
      </div>
      <template v-else-if="tableInfo">
        <div class="database-structure-heading">
          <div><strong>{{ tableInfo.schema ? `${tableInfo.schema}.` : "" }}{{ tableInfo.table }}</strong><small>{{ tableInfo.database }} · {{ objectTypeLabel(tableInfo.object_type) }}</small></div>
          <div><span>{{ tableInfo.columns.length }} 列</span><span>{{ tableInfo.indexes.length }} 索引</span><span>{{ tableInfo.foreign_keys.length }} 外键</span></div>
        </div>
        <div class="database-structure-tabs" role="tablist">
          <button type="button" role="tab" :class="{ active: structureTab === 'data' }" @click="showDataTab">数据</button>
          <button type="button" role="tab" :class="{ active: structureTab === 'columns' }" @click="structureTab = 'columns'">字段</button>
          <button type="button" role="tab" :class="{ active: structureTab === 'indexes' }" @click="structureTab = 'indexes'">索引</button>
          <button type="button" role="tab" :class="{ active: structureTab === 'foreign_keys' }" @click="structureTab = 'foreign_keys'">外键</button>
        </div>
        <div v-if="structureTab === 'data'" class="database-structure-table database-rows-table">
          <div class="database-row-filters">
            <select v-model="filterColumn" aria-label="筛选字段">
              <option v-for="column in tableInfo.columns" :key="column.name" :value="column.name">{{ column.name }}</option>
            </select>
            <select v-model="filterOperator" aria-label="筛选方式">
              <option value="contains">包含</option><option value="eq">等于</option><option value="ne">不等于</option>
              <option value="starts_with">开头是</option><option value="ends_with">结尾是</option>
              <option value="is_null">为空</option><option value="is_not_null">不为空</option>
            </select>
            <input v-model="filterValue" :disabled="filterOperator === 'is_null' || filterOperator === 'is_not_null'" placeholder="筛选值" @keydown.enter="addRowFilter" />
            <button type="button" @click="addRowFilter"><CirclePlus :size="12" />添加筛选</button>
            <button v-if="canEditTable" type="button" class="database-add-row" @click="openInsertRow"><CirclePlus :size="12" />新增行</button>
          </div>
          <div v-if="rowFilters.length" class="database-filter-chips">
            <button v-for="(filter, index) in rowFilters" :key="`${filter.column}-${filter.operator}-${index}`" type="button" title="移除此筛选" @click="removeRowFilter(index)">{{ rowFilterLabel(filter) }}<X :size="11" /></button>
          </div>
          <div v-if="rowsLoading" class="database-rows-state"><LoaderCircle :size="16" class="spin" />正在读取表数据…</div>
          <div v-else-if="rowsError" class="database-rows-state error">
            <span>{{ rowsError }}</span><button type="button" @click="loadTableRows(structureConnectionID, tableInfo, rowsPage)">重试</button>
          </div>
          <div v-else-if="!rowsResult?.page.returned" class="database-structure-empty">当前表没有可显示的数据。</div>
          <template v-else>
            <el-table :data="rowTableData" size="small" max-height="500" @sort-change="changeRowSort">
              <el-table-column
                v-for="column in rowsResult.columns"
                :key="column.name"
                :prop="column.name"
                :label="column.name"
                min-width="150"
                :sortable="isSortableColumn(column) ? 'custom' : false"
              >
                <template #default="scope">
                  <span :class="{ 'database-null-cell': scope.row.__values[column.position - 1] === null }">{{ formatCell(scope.row.__values[column.position - 1]) }}</span>
                </template>
              </el-table-column>
              <el-table-column v-if="canEditTable" label="操作" width="72" fixed="right">
                <template #default="scope"><div class="database-row-actions"><button type="button" title="编辑当前行" aria-label="编辑当前行" @click="openEditRow(scope.$index)"><Pencil :size="12" /></button><button type="button" title="删除当前行" aria-label="删除当前行" class="danger" @click="deleteRow(scope.$index)"><Trash2 :size="12" /></button></div></template>
              </el-table-column>
            </el-table>
            <div class="database-rows-footer">
              <span>第 {{ rowsResult.page.number }} 页 · {{ rowsResult.page.returned }} 行 · {{ rowsResult.duration_ms }} ms<span v-if="rowsResult.truncated"> · 结果已截断</span></span>
              <div>
                <select v-model.number="rowsPageSize" aria-label="每页行数" @change="changeRowsPageSize">
                  <option :value="100">100</option><option :value="500">500</option><option :value="1000">1000</option><option :value="5000">5000</option>
                </select>
                <button type="button" :disabled="rowsResult.page.number <= 1 || rowsLoading" @click="changeRowsPage(-1)">上一页</button>
                <button type="button" :disabled="!rowsResult.page.has_more || rowsLoading" @click="changeRowsPage(1)">下一页</button>
              </div>
            </div>
          </template>
        </div>
        <div v-else-if="structureTab === 'columns'" class="database-structure-table">
          <el-table :data="tableInfo.columns" size="small" max-height="480">
            <el-table-column prop="name" label="字段" min-width="150">
              <template #default="scope"><div class="database-column-name"><strong>{{ scope.row.name }}</strong><small v-if="scope.row.comment">{{ scope.row.comment }}</small></div></template>
            </el-table-column>
            <el-table-column prop="data_type" label="类型" min-width="160" />
            <el-table-column label="属性" min-width="140">
              <template #default="scope"><div class="database-column-badges"><span v-if="scope.row.primary_key" class="key">主键</span><span v-if="scope.row.auto_increment">自增</span><span v-if="scope.row.nullable">可空</span><span v-else>非空</span></div></template>
            </el-table-column>
            <el-table-column label="默认值" min-width="150">
              <template #default="scope"><code v-if="scope.row.default !== null">{{ scope.row.default }}</code><span v-else class="muted">无默认值</span></template>
            </el-table-column>
            <el-table-column prop="collation" label="排序规则" min-width="130" />
          </el-table>
        </div>
        <div v-else-if="structureTab === 'indexes'" class="database-structure-table">
          <el-table :data="tableInfo.indexes" size="small" max-height="480">
            <el-table-column prop="name" label="索引" min-width="180" />
            <el-table-column label="字段" min-width="220"><template #default="scope"><span>{{ scope.row.columns.join(", ") }}</span></template></el-table-column>
            <el-table-column label="属性" width="150"><template #default="scope"><div class="database-column-badges"><span v-if="scope.row.primary" class="key">主键</span><span v-if="scope.row.unique">唯一</span><span v-if="!scope.row.unique">普通</span></div></template></el-table-column>
          </el-table>
          <div v-if="!tableInfo.indexes.length" class="database-structure-empty">当前对象没有索引。</div>
        </div>
        <div v-else class="database-structure-table">
          <el-table :data="tableInfo.foreign_keys" size="small" max-height="480">
            <el-table-column prop="name" label="外键" min-width="170" />
            <el-table-column label="本表字段" min-width="150"><template #default="scope">{{ scope.row.columns.join(", ") }}</template></el-table-column>
            <el-table-column label="引用对象" min-width="220"><template #default="scope">{{ scope.row.referenced_schema ? `${scope.row.referenced_schema}.` : "" }}{{ scope.row.referenced_table }} ({{ scope.row.referenced_columns.join(", ") }})</template></el-table-column>
            <el-table-column label="删除/更新" min-width="150"><template #default="scope">{{ scope.row.on_delete }} / {{ scope.row.on_update }}</template></el-table-column>
          </el-table>
          <div v-if="!tableInfo.foreign_keys.length" class="database-structure-empty">当前对象没有外键。</div>
        </div>
      </template>
      <template #footer>
        <button v-if="canEditTable" type="button" class="database-dialog-button primary" @click="schemaEditorOpen = true"><Pencil :size="14" />修改结构</button>
        <button type="button" class="database-dialog-button secondary" @click="structureOpen = false">关闭</button>
      </template>
    </el-dialog>

    <el-dialog
      v-model="rowEditorOpen"
      :title="rowEditorMode === 'insert' ? '新增数据行' : '编辑数据行'"
      width="min(680px, calc(100vw - 24px))"
      append-to-body
      class="database-row-editor-dialog"
    >
      <div class="database-row-editor-title">
        <strong>{{ tableInfo?.schema ? `${tableInfo.schema}.` : "" }}{{ tableInfo?.table }}</strong>
        <span>{{ rowEditorMode === "insert" ? "未勾选写入的字段使用数据库默认值" : "只提交勾选的字段；行版本会在事务中再次校验" }}</span>
      </div>
      <div class="database-row-editor-grid">
        <section v-for="column in visibleRowEditorColumns" :key="column.name" class="database-row-editor-field" :class="{ included: rowEditorIncluded[column.name] }">
          <header>
            <label><input v-model="rowEditorIncluded[column.name]" type="checkbox" />{{ column.name }}</label>
            <small>{{ column.data_type }}<span v-if="column.nullable"> · 可空</span><span v-if="column.auto_increment"> · 自增</span></small>
          </header>
          <div v-if="column.nullable && rowEditorIncluded[column.name]" class="database-null-toggle">
            <label><input v-model="rowEditorNulls[column.name]" type="checkbox" />设为 NULL</label>
          </div>
          <textarea
            v-if="column.type_class === 'json'"
            v-model="rowEditorValues[column.name]"
            :disabled="!rowEditorIncluded[column.name] || rowEditorNulls[column.name]"
            rows="3"
            placeholder='{"key":"value"}'
          />
          <input
            v-else
            v-model="rowEditorValues[column.name]"
            :disabled="!rowEditorIncluded[column.name] || rowEditorNulls[column.name]"
            :placeholder="rowEditorMode === 'insert' ? '留空表示空字符串' : '输入新值'"
          />
        </section>
      </div>
      <div v-if="rowEditorError" class="database-form-error" role="alert">{{ rowEditorError }}</div>
      <template #footer>
        <button type="button" class="database-dialog-button secondary" @click="rowEditorOpen = false">取消</button>
        <button type="button" class="database-dialog-button primary" :disabled="rowSaving" @click="saveRow"><LoaderCircle v-if="rowSaving" :size="14" class="spin" /><Server v-else :size="14" />{{ rowEditorMode === "insert" ? "新增" : "保存修改" }}</button>
      </template>
    </el-dialog>

    <SqlConsoleDialog
      v-if="sessions[sqlConnectionID] && connections.find(item => item.id === sqlConnectionID)"
      v-model="sqlConsoleOpen"
      :session-id="sessions[sqlConnectionID]?.session_id || ''"
      :database="sqlDatabase"
      :driver="connections.find(item => item.id === sqlConnectionID)?.driver || 'mysql'"
      :read-only="!connections.find(item => item.id === sqlConnectionID)?.read_write"
      @executed="refreshAfterSQL"
    />
    <DatabaseDesignerDialog
      v-if="tableInfo && sessions[structureConnectionID] && connections.find(item => item.id === structureConnectionID)"
      v-model="schemaEditorOpen"
      :session-id="sessions[structureConnectionID]?.session_id || ''"
      :driver="connections.find(item => item.id === structureConnectionID)?.driver || 'mysql'"
      :database="tableInfo.database"
      :schema="tableInfo.schema"
      mode="alter"
      :table="tableInfo"
      @applied="refreshStructureAfterSchema"
    />
    <DatabaseDesignerDialog
      v-if="sessions[tableManagerConnectionID] && connections.find(item => item.id === tableManagerConnectionID)"
      v-model="tableManagerOpen"
      :session-id="sessions[tableManagerConnectionID]?.session_id || ''"
      :driver="connections.find(item => item.id === tableManagerConnectionID)?.driver || 'mysql'"
      :database="tableManagerDatabase"
      :schema="tableManagerSchema"
      :mode="tableManagerMode"
      :table="tableManagerTable"
      @applied="refreshAfterTableChange"
    />
  </section>
</template>

<style scoped>
.database-workspace { display: flex; min-height: 0; flex: 1; flex-direction: column; color: var(--text); }
.database-workspace-toolbar { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 7px 10px 8px; }
.database-workspace-toolbar > div { display: grid; gap: 1px; }
.database-workspace-toolbar strong { font-size: 14px; letter-spacing: .01em; }
.database-workspace-toolbar small { color: var(--text-soft); font-size: 11.5px; }
.database-workspace-toolbar > button { display: grid; width: 30px; height: 30px; place-items: center; border: 1px solid var(--line); border-radius: 5px; background: var(--surface-2); color: var(--text); cursor: pointer; }
.database-workspace-toolbar > button:hover { border-color: var(--accent-border); color: var(--accent); }
.database-component-state, .database-empty-state, .database-load-state, .database-loading { margin: 4px 10px 9px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface-2); color: var(--text-muted); }
.database-component-state { display: flex; gap: 8px; padding: 9px; font-size: 11px; line-height: 1.45; }
.database-component-state > div, .database-empty-state { display: grid; gap: 3px; }
.database-component-state strong, .database-empty-state strong { color: var(--text); font-size: 11px; }
.database-loading, .database-load-state { display: flex; align-items: center; gap: 7px; padding: 10px; font-size: 11px; }
.database-load-state.error { align-items: flex-start; color: var(--danger); }
.database-load-state span { min-width: 0; flex: 1; overflow-wrap: anywhere; }
.database-load-state button, .database-empty-state button, .database-instance-message button { padding: 3px 7px; border: 1px solid var(--line); border-radius: 4px; background: transparent; color: var(--text); cursor: pointer; font-size: 10px; }
.database-empty-state { place-items: center; padding: 22px 14px; text-align: center; }
.database-empty-state > span { max-width: 240px; font-size: 10px; line-height: 1.5; }
.database-connection-groups { display: grid; gap: 9px; min-height: 0; padding: 0 7px 12px; overflow: auto; }
.database-connection-group { display: grid; gap: 3px; }
.database-connection-group > header { display: flex; align-items: center; justify-content: space-between; padding: 5px 7px 3px; color: var(--text-soft); font-size: 11px; font-weight: 700; letter-spacing: .02em; }
.database-connection-group > header small { font-size: 10px; font-weight: 600; }
.database-connection-row { border: 1px solid transparent; border-radius: 6px; }
.database-connection-row:hover { border-color: var(--line); background: var(--surface-2); }
.database-connection-row.expanded { border-color: transparent; background: transparent; }
.database-connection-row.expanded > .database-connection-line { border: 1px solid color-mix(in srgb, var(--accent) 34%, var(--line)); border-radius: 6px; background: color-mix(in srgb, var(--accent) 8%, var(--surface-2)); }
.database-connection-row.expanded .database-expand { color: var(--accent); }
.database-connection-row.favorite { border-left-color: color-mix(in srgb, #dfb864 65%, var(--line)); }
.database-connection-line { display: grid; grid-template-columns: 24px minmax(0, 1fr) auto; align-items: center; }
.database-expand { display: grid; width: 24px; height: 30px; place-items: center; padding: 0; border: 0; background: transparent; color: var(--text-muted); cursor: pointer; }
.database-expand:disabled { cursor: default; opacity: .55; }
.database-expand svg { transition: transform .16s ease; }
.database-connection-row.expanded > .database-connection-line .database-expand svg:not(.spin) { transform: rotate(90deg); }
.database-connection-main { display: flex; min-width: 0; align-items: center; gap: 8px; padding: 6px 2px; border: 0; background: transparent; color: inherit; cursor: pointer; text-align: left; }
.database-driver-icon { position: relative; display: grid; width: 30px; height: 30px; flex: 0 0 30px; place-items: center; border-radius: 6px; background: color-mix(in srgb, var(--accent) 13%, transparent); color: var(--accent); }
.database-driver-icon small { position: absolute; right: 2px; bottom: 1px; color: var(--text); font-size: 7px; font-weight: 800; line-height: 1; }
.database-driver-icon.postgres { background: color-mix(in srgb, #5aa7d9 15%, transparent); color: #5aa7d9; }
.database-connection-copy { display: grid; min-width: 0; gap: 1px; }
.database-connection-copy strong { display: flex; min-width: 0; align-items: center; gap: 4px; overflow: hidden; font-size: 13px; font-weight: 700; text-overflow: ellipsis; white-space: nowrap; }
.database-connection-copy strong svg { flex: 0 0 auto; color: #d6a84d; }
.database-instance-list { display: grid; gap: 2px; margin: 3px 6px 7px 28px; padding: 4px; border-radius: 6px; background: color-mix(in srgb, var(--surface-2) 78%, transparent); }
.database-node { display: grid; min-width: 0; }
.database-instance, .database-instance-message { min-height: 32px; font-size: 12px; }
.database-instance { display: flex; min-width: 0; align-items: center; gap: 7px; padding: 5px 7px; border: 1px solid transparent; border-radius: 5px; background: transparent; color: var(--text-soft); cursor: pointer; font-weight: 600; text-align: left; }
.database-instance:hover { border-color: var(--line); background: var(--surface-2); color: var(--text); }
.database-instance.active { border-color: color-mix(in srgb, var(--accent) 38%, var(--line)); background: color-mix(in srgb, var(--accent) 10%, var(--surface-2)); color: var(--text); }
.database-instance span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.database-instance-message { display: flex; align-items: center; gap: 6px; padding: 5px 6px; color: var(--text-muted); line-height: 1.45; }
.database-instance-message.error { color: var(--danger); }
.database-instance-message.error span { min-width: 0; flex: 1; overflow-wrap: anywhere; }
.database-selected-target { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding: 8px 12px; border-top: 1px solid var(--line); color: var(--text-muted); font-size: 10px; }
.database-selected-target strong { overflow: hidden; color: var(--text); text-overflow: ellipsis; white-space: nowrap; }
.database-selected-target button { margin-left: auto; padding: 2px 6px; border: 1px solid var(--accent-border); border-radius: 3px; background: var(--accent-surface); color: var(--accent-strong); cursor: pointer; font-size: 8.5px; }
.database-editor-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 0 14px; }
.database-editor-tabs { display: flex; gap: 1px; margin-bottom: 12px; border-bottom: 1px solid var(--line); background: var(--line); }
.database-editor-tabs button { min-height: 34px; padding: 0 13px; border: 1px solid transparent; border-bottom: 0; background: var(--surface-2); color: var(--text-muted); cursor: pointer; font: inherit; font-size: 13px; }
.database-editor-tabs button.active { border-color: var(--line); background: var(--surface); color: var(--text); font-weight: 650; }
.database-editor-pane { min-height: 280px; }
.database-route-preview { display: grid; gap: 9px; padding: 12px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface-2); }
.database-route-preview header { display: flex; align-items: center; gap: 7px; }
.database-route-preview header svg { color: var(--accent); }
.database-route-preview header strong { color: var(--text); font-size: 12px; }
.database-route-preview header span { margin-left: auto; color: #72c99d; font-size: 11px; }
.database-route-preview > div { display: flex; min-width: 0; align-items: center; gap: 7px; flex-wrap: wrap; color: var(--text); font-size: 12px; }
.database-route-preview code { padding: 3px 6px; border: 1px solid var(--line); border-radius: 4px; background: var(--surface); color: var(--text-soft); font-size: 11px; overflow-wrap: anywhere; }
.database-route-preview b { color: var(--accent); }
.database-route-preview p { margin: 0; color: var(--text-muted); font-size: 11.5px; line-height: 1.55; }
.database-test-result { display: grid; gap: 7px; margin-top: 10px; padding: 10px; border: 1px solid color-mix(in srgb, #72c99d 38%, var(--line)); border-radius: 4px; background: color-mix(in srgb, #72c99d 7%, var(--surface)); font-size: 12.5px; }
.database-test-result.error { border-color: color-mix(in srgb, var(--danger) 40%, var(--line)); background: color-mix(in srgb, var(--danger) 7%, var(--surface)); }
.database-test-result header { display: flex; justify-content: space-between; gap: 8px; }
.database-test-result header span { color: var(--text-muted); }
.database-test-result p { margin: 0; color: var(--text-muted); line-height: 1.5; }
.database-test-stages { display: flex; gap: 5px; flex-wrap: wrap; }
.database-test-stages span { padding: 2px 6px; border: 1px solid var(--line); border-radius: 3px; color: var(--text-muted); font-size: 11.5px; }
.database-test-stages span.failed { color: var(--danger); }
.database-test-stages span.ok { color: #72c99d; }
.database-editor-grid .span-2 { grid-column: 1 / -1; }
.database-editor-grid :deep(.el-select), .database-editor-grid :deep(.el-input-number) { width: 100%; }
.database-inline-action { margin-top: 5px; padding: 0; border: 0; background: transparent; color: var(--text-muted); cursor: pointer; font-size: 10px; text-decoration: underline; }
.database-field-hint { margin-top: 5px; color: var(--text-muted); font-size: 9.5px; line-height: 1.4; }
.database-form-error { margin-bottom: 4px; padding: 8px 10px; border: 1px solid color-mix(in srgb, var(--danger) 35%, var(--line)); border-radius: 5px; background: color-mix(in srgb, var(--danger) 9%, transparent); color: var(--danger); font-size: 10.5px; line-height: 1.45; }
.database-editor-footer { display: flex; align-items: center; justify-content: space-between; gap: 12px; }
.database-editor-footer > span { color: var(--text-muted); font-size: 11px; text-align: left; }
.database-editor-footer > div { display: flex; align-items: center; justify-content: flex-end; gap: 6px; flex-wrap: wrap; }
.database-dialog-button { display: inline-flex; align-items: center; gap: 5px; padding: 7px 11px; border: 1px solid var(--line); border-radius: 5px; background: var(--surface-2); color: var(--text); cursor: pointer; font-size: 11px; }
.database-dialog-button.primary { border-color: var(--accent-border); background: var(--accent-surface); color: var(--accent-strong); }
.database-dialog-button:disabled { cursor: default; opacity: .48; }
.database-structure-state { display: flex; min-height: 180px; align-items: center; justify-content: center; gap: 8px; color: var(--text-muted); font-size: 11px; }
.database-structure-state.error { color: var(--danger); }
.database-structure-state.error span { max-width: 600px; overflow-wrap: anywhere; }
.database-structure-state.error button { padding: 4px 8px; border: 1px solid var(--line); border-radius: 4px; background: var(--surface-2); color: var(--text); cursor: pointer; }
.database-structure-heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 14px; margin-bottom: 10px; }
.database-structure-heading > div:first-child { display: grid; gap: 3px; }
.database-structure-heading strong { color: var(--text); font-size: 14px; }
.database-structure-heading small { color: var(--text-muted); font-size: 10px; }
.database-structure-heading > div:last-child { display: flex; gap: 5px; flex-wrap: wrap; }
.database-structure-heading > div:last-child span { padding: 3px 6px; border: 1px solid var(--line); border-radius: 4px; background: var(--surface-2); color: var(--text-muted); font-size: 9.5px; }
.database-structure-tabs { display: flex; gap: 2px; margin-bottom: 8px; border-bottom: 1px solid var(--line); }
.database-structure-tabs button { padding: 7px 10px; border: 0; border-bottom: 2px solid transparent; background: transparent; color: var(--text-muted); cursor: pointer; font: inherit; font-size: 11px; }
.database-structure-tabs button.active { border-bottom-color: var(--accent); color: var(--text); }
.database-structure-table { min-height: 160px; }
.database-column-name { display: grid; gap: 2px; }
.database-column-name strong { color: var(--text); font-size: 11px; }
.database-column-name small { overflow: hidden; color: var(--text-muted); font-size: 9px; text-overflow: ellipsis; white-space: nowrap; }
.database-column-badges { display: flex; gap: 4px; flex-wrap: wrap; }
.database-column-badges span { padding: 1px 4px; border: 1px solid var(--line); border-radius: 3px; color: var(--text-muted); font-size: 8.5px; }
.database-column-badges span.key { border-color: color-mix(in srgb, #dfb864 50%, var(--line)); color: #d6a84d; }
.database-structure-table code { padding: 1px 4px; border-radius: 3px; background: var(--surface-2); color: var(--text); font-size: 9.5px; }
.database-structure-table .muted { color: var(--text-muted); font-size: 9.5px; }
.database-structure-empty { padding: 28px 12px; color: var(--text-muted); font-size: 10.5px; text-align: center; }
.database-rows-table { display: grid; gap: 7px; }
.database-row-filters { display: grid; grid-template-columns: minmax(110px, .9fr) minmax(90px, .7fr) minmax(130px, 1.2fr) auto; gap: 5px; }
.database-row-filters select, .database-row-filters input, .database-row-filters button { min-width: 0; height: 28px; padding: 0 7px; border: 1px solid var(--line); border-radius: 4px; background: var(--surface); color: var(--text); font: inherit; font-size: 9.5px; }
.database-row-filters button { display: inline-flex; align-items: center; gap: 4px; cursor: pointer; }
.database-row-filters button.database-add-row { border-color: var(--accent-border); background: var(--accent-surface); color: var(--accent-strong); }
.database-row-filters input:disabled { opacity: .45; }
.database-filter-chips { display: flex; gap: 4px; flex-wrap: wrap; }
.database-filter-chips button { display: inline-flex; align-items: center; gap: 4px; padding: 3px 6px; border: 1px solid var(--accent-border); border-radius: 999px; background: var(--accent-surface); color: var(--accent-strong); cursor: pointer; font: inherit; font-size: 8.5px; }
.database-rows-state { display: flex; min-height: 180px; align-items: center; justify-content: center; gap: 8px; color: var(--text-muted); font-size: 11px; }
.database-rows-state.error { color: var(--danger); }
.database-rows-state.error span { max-width: 600px; overflow-wrap: anywhere; }
.database-rows-state.error button, .database-rows-footer button, .database-rows-footer select { padding: 4px 8px; border: 1px solid var(--line); border-radius: 4px; background: var(--surface-2); color: var(--text); cursor: pointer; font: inherit; font-size: 9.5px; }
.database-rows-footer { display: flex; align-items: center; justify-content: space-between; gap: 10px; color: var(--text-muted); font-size: 9.5px; }
.database-rows-footer > div { display: flex; align-items: center; gap: 4px; }
.database-rows-footer button:disabled { cursor: default; opacity: .45; }
.database-null-cell { color: var(--text-muted); font-style: italic; }
.database-row-actions { display: flex; align-items: center; gap: 3px; }
.database-row-actions button { display: grid; width: 24px; height: 24px; place-items: center; padding: 0; border: 1px solid var(--line); border-radius: 4px; background: transparent; color: var(--text-muted); cursor: pointer; }
.database-row-actions button:hover { background: var(--surface-2); color: var(--text); }
.database-row-actions button.danger:hover { color: var(--danger); }
.database-row-editor-title { display: grid; gap: 3px; margin-bottom: 10px; }
.database-row-editor-title strong { color: var(--text); font-size: 12px; }
.database-row-editor-title span { color: var(--text-muted); font-size: 10px; }
.database-row-editor-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 7px; max-height: min(55vh, 520px); overflow: auto; padding-right: 2px; }
.database-row-editor-field { display: grid; align-content: start; gap: 5px; padding: 8px; border: 1px solid var(--line); border-radius: 5px; background: var(--surface-2); }
.database-row-editor-field.included { border-color: var(--accent-border); }
.database-row-editor-field header { display: grid; gap: 2px; }
.database-row-editor-field header label { display: flex; align-items: center; gap: 5px; color: var(--text); font-size: 10.5px; font-weight: 650; }
.database-row-editor-field header small { color: var(--text-muted); font-size: 8.5px; }
.database-row-editor-field input:not([type="checkbox"]), .database-row-editor-field textarea { width: 100%; box-sizing: border-box; padding: 5px 7px; border: 1px solid var(--line); border-radius: 4px; outline: 0; background: var(--surface); color: var(--text); font: inherit; font-size: 10px; }
.database-row-editor-field textarea { resize: vertical; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
.database-row-editor-field input:disabled, .database-row-editor-field textarea:disabled { opacity: .42; }
.database-null-toggle { color: var(--text-muted); font-size: 9px; }
.database-null-toggle label { display: flex; align-items: center; gap: 4px; }
.spin { animation: database-spin .85s linear infinite; }
@keyframes database-spin { to { transform: rotate(360deg); } }
@media (max-width: 640px) { .database-editor-grid { grid-template-columns: minmax(0, 1fr); } .database-editor-grid .span-2 { grid-column: auto; } .database-editor-footer { align-items: stretch; flex-direction: column; } .database-editor-footer > div { justify-content: stretch; } .database-editor-footer .database-dialog-button { flex: 1 1 100%; justify-content: center; } }
@media (max-width: 760px) { .database-row-filters { grid-template-columns: 1fr 1fr; } .database-row-filters button { justify-content: center; } }
@media (max-width: 640px) { .database-row-editor-grid { grid-template-columns: minmax(0, 1fr); } }
@media (prefers-reduced-motion: reduce) { .spin, .database-expand svg { animation: none; transition: none; } }
</style>

<style>
.database-context-menu { position: fixed; z-index: 5000; display: grid; min-width: 178px; padding: 4px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); box-shadow: 0 12px 34px rgba(0, 0, 0, .28); }
.database-context-menu button { display: flex; align-items: center; gap: 8px; padding: 7px 9px; border: 0; border-radius: 4px; background: transparent; color: var(--text); cursor: pointer; font: inherit; font-size: 11px; text-align: left; }
.database-context-menu button:hover { background: var(--surface-2); }
.database-context-menu button.danger { color: var(--danger); }
.database-editor-dialog .el-dialog__body { max-height: min(72vh, 760px); overflow: auto; padding-top: 8px; }
.database-structure-dialog .el-dialog__body { max-height: min(76vh, 720px); overflow: auto; padding-top: 8px; }
.database-row-editor-dialog .el-dialog__body { max-height: min(72vh, 680px); overflow: auto; padding-top: 8px; }
</style>
