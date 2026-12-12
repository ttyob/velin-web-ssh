<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import { ChevronLeft, CirclePlus, Copy, Database, Eye, FunctionSquare, LoaderCircle, Pencil, Plus, RefreshCw, Search, Table2, TerminalSquare, Trash2, X } from "@lucide/vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { ApiError } from "../../api";
import { databaseAPI, databaseJSON } from "./api";
import DatabaseColumnHeader from "./DatabaseColumnHeader.vue";
import DatabaseDesignerDialog from "./DatabaseDesignerDialog.vue";
import SqlConsoleDialog from "./SqlConsoleDialog.vue";
import type {
  DatabaseColumnInfo,
  DatabaseObjectInfo,
  DatabaseObjectList,
  DatabaseObjectType,
  DatabaseRowsResult,
  DatabaseRowBatchMutationRequest,
  DatabaseRowMutationRequest,
  DatabaseRowMutationPreview,
  DatabaseRowMutationResult,
  DatabaseTableInfo,
  DatabaseWorkspaceTarget,
} from "./types";

const props = defineProps<{ target: DatabaseWorkspaceTarget }>();
const emit = defineEmits<{ close: []; activate: [target: DatabaseWorkspaceTarget] }>();

type TableTab = {
  id: string;
  title: string;
  connection: DatabaseWorkspaceTarget["connection"];
  sessionID: string;
  database: string;
  schema: string;
  object: DatabaseObjectInfo;
  view: "data" | "structure" | "indexes" | "foreign_keys";
  table?: DatabaseTableInfo;
  rows?: DatabaseRowsResult;
  loading: boolean;
  error: string;
  page: number;
  size: number;
  searchColumn: string;
  searchValue: string;
  sortColumn: string;
  sortDirection: "asc" | "desc";
  columnWidths: Record<string, number>;
  hiddenColumns: string[];
  columnOrder: string[];
  pinnedColumns: string[];
  filters: TableFilter[];
  filterGroups: TableFilterGroup[];
  filterLogic: "and" | "or";
  selectedRowIndex: number;
  selectedColumnName: string;
  selectionAnchorRowIndex: number;
  selectionAnchorColumnName: string;
};

type TableFilter = {
  id: string;
  column: string;
  operator: "eq" | "ne" | "lt" | "lte" | "gt" | "gte" | "contains" | "starts_with" | "ends_with" | "is_null" | "is_not_null";
  value: string;
};

type TableFilterGroup = {
  id: string;
  logic: "and" | "or";
  filters: TableFilter[];
};

type DatabaseTab = {
  id: string;
  title: string;
  connection: DatabaseWorkspaceTarget["connection"];
  sessionID: string;
  database: string;
  schema: string;
  activeTabID: string;
};

type SavedTableTab = Pick<TableTab,
  "id" | "title" | "connection" | "sessionID" | "database" | "schema" | "object" |
  "view" | "page" | "size" | "searchColumn" | "searchValue" | "sortColumn" | "sortDirection" |
  "columnWidths" | "hiddenColumns" | "columnOrder" | "pinnedColumns" | "filters" | "filterGroups" | "filterLogic" | "selectedRowIndex" | "selectedColumnName"> & {
  selectionAnchorRowIndex?: number;
  selectionAnchorColumnName?: string;
};

type ObjectTypeFilter = "all" | "table" | "view" | "routine";

type GridContextMenu =
  | { kind: "object"; x: number; y: number; object: DatabaseObjectInfo }
  | { kind: "row"; x: number; y: number; rowIndex: number }
  | { kind: "cell"; x: number; y: number; rowIndex: number; column: DatabaseColumnInfo; value: unknown };

type PendingRowChange = {
  key: Record<string, unknown>;
  expectedRowVersion: string;
  values: Record<string, unknown>;
};

type PendingInsertRow = {
  id: string;
  values: Record<string, unknown>;
};

type CellEditorState = {
  tabID: string;
  rowIndex: number;
  column: DatabaseColumnInfo;
  rawValue: string;
  isNull: boolean;
  draftID?: string;
};

type SavedDatabaseTab = Pick<DatabaseTab,
  "id" | "title" | "connection" | "sessionID" | "database" | "schema" | "activeTabID">;

type SavedMainState = {
  databases?: SavedDatabaseTab[];
  active_database_id?: string;
  tabs?: SavedTableTab[];
  active_tab_id?: string;
  grid_column_widths?: Record<string, number>;
};

const mainStateKey = "jeex-database-main-state-v1";
let mainStateReady = false;
let mainStateRestored = false;
const resolvedSessionIDs = reactive<Record<string, string>>({});
const validatedSessionIDs = new Set<string>();
const sessionRepairRequests = new Map<string, Promise<string>>();

const activeTabID = ref("objects");
const tabs = ref<TableTab[]>([]);
const databaseTabs = ref<DatabaseTab[]>([]);
const activeDatabaseTabID = ref("");
const gridColumnWidths = reactive<Record<string, number>>({});
const selectedObjectKey = ref("");
const objectList = ref<DatabaseObjectList>();
const objectLoading = ref(false);
const objectError = ref("");
const objectSearch = ref("");
const objectTypeFilter = ref<ObjectTypeFilter>("all");
const gridContextMenu = ref<GridContextMenu>();
const workspaceRoot = ref<HTMLElement>();
const objectSearchInputRef = ref<HTMLInputElement>();
const dataSearchInputRef = ref<HTMLInputElement>();
let filterSequence = 0;
let filterGroupSequence = 0;
const filterBuilderOpen = ref(false);
const sqlOpen = ref(false);
const schemaOpen = ref(false);
const tableManagerOpen = ref(false);
const tableManagerMode = ref<"create" | "drop">("create");
const tableManagerTable = ref<DatabaseTableInfo>();
const tableManagerSessionID = ref("");
const tableManagerDatabase = ref("");
const tableManagerSchema = ref("");
const tableManagerConnection = ref<DatabaseWorkspaceTarget["connection"]>();
const rowEditorOpen = ref(false);
const rowEditorTabID = ref("");
const rowEditorMode = ref<"insert" | "update">("insert");
const rowEditorError = ref("");
const rowSaving = ref(false);
const rowEditorValues = ref<Record<string, string>>({});
const rowEditorIncluded = ref<Record<string, boolean>>({});
const rowEditorNulls = ref<Record<string, boolean>>({});
const rowEditorKey = ref<Record<string, unknown>>({});
const rowEditorVersion = ref("");
const rowEditorColumns = ref<DatabaseColumnInfo[]>([]);
const rowEditorInitialSnapshot = ref("");
const dataTableRef = ref<{ doLayout: () => void }>();
const dataGridFocusRef = ref<HTMLElement>();
const pendingChangesByTab = reactive<Record<string, Record<string, PendingRowChange>>>({});
const pendingInsertRowsByTab = reactive<Record<string, PendingInsertRow[]>>({});
let pendingInsertSequence = 0;
const cellEditor = ref<CellEditorState>();
const cellSelectionDrag = ref<{ tabID: string; pointerID: number }>();
const mutationPreviewOpen = ref(false);
const mutationPreviewLoading = ref(false);
const mutationSaving = ref(false);
const mutationPreview = ref<DatabaseRowMutationPreview>();
const mutationPreviewOperation = ref<"insert" | "update" | "batch">("update");
const mutationPreviewTabID = ref("");
const mutationPreviewPayload = ref<DatabaseRowBatchMutationRequest | DatabaseRowMutationRequest>();
const mutationPreviewError = ref("");

const activeDatabaseTab = computed(() => databaseTabs.value.find(tab => tab.id === activeDatabaseTabID.value));
const activeWorkspaceTarget = computed<DatabaseWorkspaceTarget>(() => {
  const tab = activeDatabaseTab.value;
  return tab ? {
    connection: tab.connection,
    session_id: tab.sessionID,
    database: tab.database,
    schema: tab.schema || undefined,
  } : props.target;
});
const visibleTableTabs = computed(() => {
  const databaseTabID = activeDatabaseTabID.value;
  return tabs.value.filter(tab => tableDatabaseTabID(tab) === databaseTabID);
});
const activeTableTab = computed(() => tabs.value.find(tab => tab.id === activeTabID.value && tableDatabaseTabID(tab) === activeDatabaseTabID.value));
const rowEditorVisible = computed(() => rowEditorOpen.value && rowEditorTabID.value === activeTabID.value);
const targetLabel = computed(() => `${activeWorkspaceTarget.value.connection.name} / ${activeWorkspaceTarget.value.database}`);
const currentSessionID = computed(() => resolvedSessionIDs[activeWorkspaceTarget.value.connection.id] || activeWorkspaceTarget.value.session_id);
const activeTabContextLabel = computed(() => {
  const tab = activeTableTab.value;
  if (!tab) return "";
  return `${tab.connection.name} / ${tab.database}${tab.schema ? `.${tab.schema}` : ""}`;
});
const rowEditorDirty = computed(() => rowEditorOpen.value && rowEditorInitialSnapshot.value !== rowEditorSnapshot());
const persistedTabs = computed<SavedTableTab[]>(() => tabs.value.map(tab => ({
  id: tab.id,
  title: tab.title,
  connection: tab.connection,
  sessionID: tab.sessionID,
  database: tab.database,
  schema: tab.schema,
  object: tab.object,
  view: tab.view,
  page: tab.page,
  size: tab.size,
  searchColumn: tab.searchColumn,
  searchValue: tab.searchValue,
  sortColumn: tab.sortColumn,
  sortDirection: tab.sortDirection,
  columnWidths: tab.columnWidths,
  hiddenColumns: tab.hiddenColumns,
  columnOrder: tab.columnOrder,
  pinnedColumns: tab.pinnedColumns,
  filters: tab.filters,
  filterGroups: tab.filterGroups,
  filterLogic: tab.filterLogic,
  selectedRowIndex: tab.selectedRowIndex,
  selectedColumnName: tab.selectedColumnName,
  selectionAnchorRowIndex: tab.selectionAnchorRowIndex,
  selectionAnchorColumnName: tab.selectionAnchorColumnName,
})));
const persistedDatabases = computed<SavedDatabaseTab[]>(() => databaseTabs.value.map(tab => ({
  id: tab.id,
  title: tab.title,
  connection: tab.connection,
  sessionID: tab.sessionID,
  database: tab.database,
  schema: tab.schema,
  activeTabID: tab.activeTabID,
})));
const objectGroups = computed(() => {
  const items = objectList.value?.items || [];
  const query = objectSearch.value.trim().toLocaleLowerCase();
  const filteredByType = items.filter(item => {
    if (objectTypeFilter.value === "all") return true;
    if (objectTypeFilter.value === "table") return item.type === "table";
    if (objectTypeFilter.value === "view") return item.type === "view" || item.type === "materialized_view";
    return item.type === "function" || item.type === "procedure";
  });
  const filtered = query ? filteredByType.filter(item => item.name.toLocaleLowerCase().includes(query) || (item.schema || "").toLocaleLowerCase().includes(query)) : filteredByType;
  const groups: Array<{ type: DatabaseObjectType; label: string; icon: "table" | "view" | "function"; items: DatabaseObjectInfo[] }> = [
    { type: "table", label: "表", icon: "table", items: filtered.filter(item => item.type === "table") },
    { type: "view", label: "视图", icon: "view", items: filtered.filter(item => item.type === "view" || item.type === "materialized_view") },
    { type: "function", label: "函数与例程", icon: "function", items: filtered.filter(item => item.type === "function" || item.type === "procedure") },
  ];
  return groups.filter(group => group.items.length);
});
const rowTableData = computed(() => {
  const tab = activeTableTab.value;
  if (!tab?.rows) return [];
  const existing = tab.rows.rows.map((values, index) => {
    const row: Record<string, unknown> = { __index: index, __values: values };
    tab.rows?.columns.forEach((column, columnIndex) => { row[column.name] = values[columnIndex]; });
    return row;
  });
  const inserts = (pendingInsertRowsByTab[tab.id] || []).map((draft, index) => ({
    __index: tab.rows!.rows.length + index,
    __insertDraftID: draft.id,
    __values: [],
    ...draft.values,
  }));
  return [...existing, ...inserts];
});
const objectRows = computed(() => objectGroups.value.flatMap(group => group.items.map(item => ({
  ...item,
  __objectKey: objectRowKey(item),
  group: group.label,
}))));
const structureRows = computed(() => activeTableTab.value?.table?.columns || []);
const dataColumns = computed(() => {
  const tab = activeTableTab.value;
  if (!tab) return [];
  const columns = tab.rows?.columns || tab.table?.columns || [];
  const hidden = new Set(tab.hiddenColumns);
  const order = new Map(tab.columnOrder.map((name, index) => [name, index]));
  return columns
    .filter(column => !hidden.has(column.name))
    .sort((a, b) => (order.get(a.name) ?? Number.MAX_SAFE_INTEGER) - (order.get(b.name) ?? Number.MAX_SAFE_INTEGER));
});
const activeFilterCount = computed(() => activeTableTab.value?.filterGroups.reduce((count, group) => count + group.filters.filter(filter => filter.column && filter.operator).length, 0) || 0);
const activePendingChanges = computed(() => activeTableTab.value ? pendingChangesByTab[activeTableTab.value.id] || {} : {});
const activePendingInserts = computed(() => activeTableTab.value ? pendingInsertRowsByTab[activeTableTab.value.id] || [] : []);
const pendingRowCount = computed(() => Object.keys(activePendingChanges.value).length + activePendingInserts.value.length);
const pendingFieldCount = computed(() => Object.values(activePendingChanges.value).reduce((count, row) => count + Object.keys(row.values).length, 0) + activePendingInserts.value.reduce((count, row) => count + Object.keys(row.values).length, 0));
const hasPendingChanges = computed(() => pendingRowCount.value > 0);

function tabPendingRowCount(tabID: string) {
  return Object.keys(pendingChangesByTab[tabID] || {}).length + (pendingInsertRowsByTab[tabID]?.length || 0);
}
const indexRows = computed(() => (activeTableTab.value?.table?.indexes || []).map(index => ({
  ...index,
  columns_text: index.columns.join(", "),
  kind: index.primary ? "主键" : index.unique ? "唯一" : "普通",
})));
const foreignKeyRows = computed(() => (activeTableTab.value?.table?.foreign_keys || []).map(foreignKey => ({
  ...foreignKey,
  columns_text: foreignKey.columns.join(", "),
  reference_text: `${foreignKey.referenced_schema ? `${foreignKey.referenced_schema}.` : ""}${foreignKey.referenced_table} (${foreignKey.referenced_columns.join(", ")})`,
  action_text: `${foreignKey.on_delete || "NO ACTION"} / ${foreignKey.on_update || "NO ACTION"}`,
})));

function objectRowKey(object: DatabaseObjectInfo) {
  return [object.type, object.schema || "", object.name].join("\u0000");
}

function dataColumnStorageKey(column: DatabaseColumnInfo) {
  return `${column.position}:${column.name}`;
}

function dataColumnWidth(column: DatabaseColumnInfo) {
  return activeTableTab.value?.columnWidths[dataColumnStorageKey(column)] || 180;
}

function setDataColumnWidth(column: DatabaseColumnInfo, width: number) {
  const tab = activeTableTab.value;
  if (!tab) return;
  tab.columnWidths = { ...tab.columnWidths, [dataColumnStorageKey(column)]: Math.max(90, Math.min(900, Math.round(width))) };
  void nextTick(() => dataTableRef.value?.doLayout());
}

function sharedGridWidth(scope: string, key: string, fallback: number) {
  return gridColumnWidths[`${scope}:${key}`] || fallback;
}

function setSharedGridWidth(scope: string, key: string, width: number) {
  gridColumnWidths[`${scope}:${key}`] = Math.max(72, Math.min(900, Math.round(width)));
}

type ResizableTableColumn = {
  property?: string;
  columnKey?: string;
  label?: string;
};

function resizedColumnKey(column: ResizableTableColumn) {
  return String(column.columnKey || column.property || column.label || "");
}

function resizeSharedGridColumn(scope: string, newWidth: number, _oldWidth: number, column: ResizableTableColumn) {
  const key = resizedColumnKey(column);
  if (key) gridColumnWidths[`${scope}:${key}`] = Math.max(72, Math.min(900, Math.round(newWidth)));
}

function resizeObjectColumn(newWidth: number, oldWidth: number, column: ResizableTableColumn) {
  resizeSharedGridColumn("objects", newWidth, oldWidth, column);
}

function resizeStructureColumn(newWidth: number, oldWidth: number, column: ResizableTableColumn) {
  resizeSharedGridColumn("structure", newWidth, oldWidth, column);
}

function resizeIndexColumn(newWidth: number, oldWidth: number, column: ResizableTableColumn) {
  resizeSharedGridColumn("indexes", newWidth, oldWidth, column);
}

function resizeForeignKeyColumn(newWidth: number, oldWidth: number, column: ResizableTableColumn) {
  resizeSharedGridColumn("foreign_keys", newWidth, oldWidth, column);
}

function resizeDataGridColumn(newWidth: number, _oldWidth: number, column: ResizableTableColumn) {
  const tab = activeTableTab.value;
  const key = resizedColumnKey(column);
  if (!tab || !key) return;
  tab.columnWidths = { ...tab.columnWidths, [key]: Math.max(90, Math.min(900, Math.round(newWidth))) };
  saveMainState();
}

function selectTableRow(row: { __index?: number }, column?: { property?: string }) {
  const tab = activeTableTab.value;
  if (tab && typeof row.__index === "number") {
    tab.selectedRowIndex = row.__index;
    if (column?.property && !tab.selectionAnchorColumnName) {
      tab.selectedColumnName = column.property;
      tab.selectionAnchorRowIndex = row.__index;
      tab.selectionAnchorColumnName = column.property;
    }
  }
}

function selectedCellBounds(tab: TableTab) {
  if (!tab.rows || tab.id !== activeTableTab.value?.id) return undefined;
  const columns = dataColumns.value;
  const rowCount = rowTableData.value.length;
  if (!columns.length || !rowCount) return undefined;
  const anchorColumn = tab.selectionAnchorColumnName || tab.selectedColumnName || columns[0].name;
  const endColumn = tab.selectedColumnName || anchorColumn;
  const anchorColumnIndex = columns.findIndex(column => column.name === anchorColumn);
  const endColumnIndex = columns.findIndex(column => column.name === endColumn);
  if (anchorColumnIndex < 0 || endColumnIndex < 0) return undefined;
  const anchorRowIndex = Math.max(0, Math.min(rowCount - 1, tab.selectionAnchorRowIndex));
  const endRowIndex = Math.max(0, Math.min(rowCount - 1, tab.selectedRowIndex));
  return {
    rowStart: Math.min(anchorRowIndex, endRowIndex),
    rowEnd: Math.max(anchorRowIndex, endRowIndex),
    columnStart: Math.min(anchorColumnIndex, endColumnIndex),
    columnEnd: Math.max(anchorColumnIndex, endColumnIndex),
    anchorRowIndex,
    anchorColumnIndex,
    endRowIndex,
    endColumnIndex,
  };
}

function dataCellClassName({ row, column }: { row: { __index?: number }; column: { property?: string } }) {
  const tab = activeTableTab.value;
  const bounds = tab ? selectedCellBounds(tab) : undefined;
  if (!tab || !bounds || typeof row.__index !== "number" || !column.property) return "";
  const columnIndex = dataColumns.value.findIndex(item => item.name === column.property);
  if (columnIndex < bounds.columnStart || columnIndex > bounds.columnEnd || row.__index < bounds.rowStart || row.__index > bounds.rowEnd) return "";
  const classes = ["db-grid-cell-selected"];
  if (row.__index === bounds.endRowIndex && columnIndex === bounds.endColumnIndex) classes.push("db-grid-cell-active");
  if (row.__index === bounds.rowStart && columnIndex === bounds.columnStart) classes.push("db-grid-cell-selection-start");
  return classes.join(" ");
}

function selectTableCell(row: { __index?: number }, column: DatabaseColumnInfo, event?: MouseEvent) {
  const tab = activeTableTab.value;
  if (!tab || typeof row.__index !== "number") return;
  tab.selectedRowIndex = row.__index;
  tab.selectedColumnName = column.name;
  if (!event?.shiftKey || !tab.selectionAnchorColumnName) {
    tab.selectionAnchorRowIndex = row.__index;
    tab.selectionAnchorColumnName = column.name;
  }
  void nextTick(() => dataGridFocusRef.value?.focus({ preventScroll: true }));
  saveMainState();
}

function beginCellSelection(row: { __index?: number }, column: DatabaseColumnInfo, event: PointerEvent) {
  if (event.button !== 0 || typeof row.__index !== "number") return;
  const tab = activeTableTab.value;
  if (!tab) return;
  if (event.shiftKey && tab.selectionAnchorColumnName) {
    tab.selectedRowIndex = row.__index;
    tab.selectedColumnName = column.name;
    cellSelectionDrag.value = undefined;
    return;
  }
  tab.selectionAnchorRowIndex = row.__index;
  tab.selectionAnchorColumnName = column.name;
  tab.selectedRowIndex = row.__index;
  tab.selectedColumnName = column.name;
  cellSelectionDrag.value = { tabID: tab.id, pointerID: event.pointerId };
}

function extendCellSelection(row: { __index?: number }, column: DatabaseColumnInfo, event: PointerEvent) {
  const drag = cellSelectionDrag.value;
  const tab = activeTableTab.value;
  if (!drag || !tab || drag.tabID !== tab.id || drag.pointerID !== event.pointerId || (event.buttons & 1) !== 1 || typeof row.__index !== "number") return;
  tab.selectedRowIndex = row.__index;
  tab.selectedColumnName = column.name;
}

function finishCellSelection() {
  if (!cellSelectionDrag.value) return;
  cellSelectionDrag.value = undefined;
  saveMainState();
}

function clearGridSelection() {
  const tab = activeTableTab.value;
  if (!tab) return;
  tab.selectionAnchorColumnName = "";
  tab.selectedColumnName = "";
  saveMainState();
}

async function revealSelectedDataCell() {
  await nextTick();
  const tab = activeTableTab.value;
  if (!tab) return;
  const cell = [...(workspaceRoot.value?.querySelectorAll<HTMLElement>(".db-grid-cell-value") || [])]
    .find(element => element.dataset.rowIndex === String(tab.selectedRowIndex) && element.dataset.columnName === tab.selectedColumnName);
  cell?.scrollIntoView({ block: "nearest", inline: "nearest" });
}

function moveGridSelection(rowDelta: number, columnDelta: number, extend: boolean) {
  const tab = activeTableTab.value;
  const rowCount = rowTableData.value.length;
  if (!tab?.rows || !dataColumns.value.length || !rowCount) return;
  const currentRow = Math.max(0, Math.min(rowCount - 1, tab.selectedRowIndex));
  const currentColumn = selectedVisibleColumnIndex(tab);
  const nextRow = Math.max(0, Math.min(rowCount - 1, currentRow + rowDelta));
  const nextColumn = Math.max(0, Math.min(dataColumns.value.length - 1, currentColumn + columnDelta));
  if (extend && tab.selectionAnchorColumnName) {
    tab.selectedRowIndex = nextRow;
    tab.selectedColumnName = dataColumns.value[nextColumn].name;
  } else {
    tab.selectionAnchorRowIndex = nextRow;
    tab.selectionAnchorColumnName = dataColumns.value[nextColumn].name;
    tab.selectedRowIndex = nextRow;
    tab.selectedColumnName = dataColumns.value[nextColumn].name;
  }
  saveMainState();
  void revealSelectedDataCell();
}

function moveGridSelectionByTab(direction: 1 | -1) {
  const tab = activeTableTab.value;
  const rowCount = rowTableData.value.length;
  if (!tab?.rows || !dataColumns.value.length || !rowCount) return;
  const currentRow = Math.max(0, Math.min(rowCount - 1, tab.selectedRowIndex));
  const currentColumn = selectedVisibleColumnIndex(tab);
  let nextRow = currentRow;
  let nextColumn = currentColumn + direction;
  if (nextColumn >= dataColumns.value.length) {
    nextColumn = 0;
    nextRow = Math.min(rowCount - 1, currentRow + 1);
  } else if (nextColumn < 0) {
    nextColumn = dataColumns.value.length - 1;
    nextRow = Math.max(0, currentRow - 1);
  }
  tab.selectionAnchorRowIndex = nextRow;
  tab.selectionAnchorColumnName = dataColumns.value[nextColumn].name;
  tab.selectedRowIndex = nextRow;
  tab.selectedColumnName = dataColumns.value[nextColumn].name;
  saveMainState();
  void revealSelectedDataCell();
}

function selectAllGridCells() {
  const tab = activeTableTab.value;
  const rowCount = rowTableData.value.length;
  if (!tab?.rows || !dataColumns.value.length || !rowCount) return;
  tab.selectionAnchorRowIndex = 0;
  tab.selectionAnchorColumnName = dataColumns.value[0].name;
  tab.selectedRowIndex = rowCount - 1;
  tab.selectedColumnName = dataColumns.value[dataColumns.value.length - 1].name;
  saveMainState();
}

function openRowEditorFromGrid(row: { __index?: number; __insertDraftID?: string }) {
  if (row.__insertDraftID) {
    ElMessage.info("新增草稿可直接双击单元格修改，保存时统一预览 SQL");
    return;
  }
  if (typeof row.__index === "number") void openRowEditor(row.__index);
}

function tableRowClassName({ row }: { row: Record<string, unknown> }) {
  const tab = activeTableTab.value;
  const classes: string[] = [];
  if (tab && row.__index === tab.selectedRowIndex) classes.push("db-grid-current-row");
  if (row.__insertDraftID) classes.push("db-grid-insert-draft-row");
  return classes.join(" ");
}

function objectRowClassName({ row }: { row: Record<string, unknown> }) {
  return row.__objectKey === selectedObjectKey.value ? "db-grid-current-row" : "";
}

function selectObjectRow(row: { __objectKey?: string }) {
  selectedObjectKey.value = String(row.__objectKey || "");
}

function toggleColumnVisibility(name: string) {
  const tab = activeTableTab.value;
  if (!tab) return;
  const hidden = new Set(tab.hiddenColumns);
  if (hidden.has(name)) hidden.delete(name);
  else hidden.add(name);
  tab.hiddenColumns = [...hidden];
  void nextTick(() => dataTableRef.value?.doLayout());
  saveMainState();
}

function showAllColumns() {
  const tab = activeTableTab.value;
  if (!tab) return;
  tab.hiddenColumns = [];
  void nextTick(() => dataTableRef.value?.doLayout());
  saveMainState();
}

function togglePinnedColumn(name: string) {
  const tab = activeTableTab.value;
  if (!tab) return;
  tab.pinnedColumns = tab.pinnedColumns.includes(name)
    ? tab.pinnedColumns.filter(column => column !== name)
    : [...tab.pinnedColumns, name];
  saveMainState();
}

function moveColumn(name: string, direction: -1 | 1) {
  const tab = activeTableTab.value;
  if (!tab) return;
  const order = [...tab.columnOrder];
  const index = order.indexOf(name);
  const target = index + direction;
  if (index < 0 || target < 0 || target >= order.length) return;
  [order[index], order[target]] = [order[target], order[index]];
  tab.columnOrder = order;
  saveMainState();
}

const filterOperators: Array<{ value: TableFilter["operator"]; label: string; needsValue: boolean }> = [
  { value: "contains", label: "包含", needsValue: true },
  { value: "eq", label: "等于", needsValue: true },
  { value: "ne", label: "不等于", needsValue: true },
  { value: "starts_with", label: "开头是", needsValue: true },
  { value: "ends_with", label: "结尾是", needsValue: true },
  { value: "gt", label: "大于", needsValue: true },
  { value: "gte", label: "大于等于", needsValue: true },
  { value: "lt", label: "小于", needsValue: true },
  { value: "lte", label: "小于等于", needsValue: true },
  { value: "is_null", label: "为空", needsValue: false },
  { value: "is_not_null", label: "不为空", needsValue: false },
];

function isValidStoredFilter(filter: unknown): filter is TableFilter {
  if (!filter || typeof filter !== "object") return false;
  const value = filter as Partial<TableFilter>;
  return typeof value.id === "string" &&
    typeof value.column === "string" &&
    typeof value.operator === "string" &&
    filterOperators.some(operator => operator.value === value.operator);
}

function filterNeedsValue(filter: Pick<TableFilter, "operator">) {
  return filterOperators.find(operator => operator.value === filter.operator)?.needsValue !== false;
}

function filterPayload(filter: TableFilter) {
  const column = filterColumnFor(filter);
  const value = column && (column.type_class === "boolean" || /^(bool|boolean)$/i.test(column.data_type))
    ? filter.value === "true"
    : filter.value;
  return {
    column: filter.column,
    operator: filter.operator,
    ...(filterNeedsValue(filter) ? { value } : {}),
  };
}

function filterColumnFor(filter: TableFilter) {
  return activeTableTab.value?.table?.columns.find(column => column.name === filter.column);
}

function filterInputKind(filter: TableFilter) {
  const column = filterColumnFor(filter);
  return column ? cellEditorKind(column) : "text";
}

function newFilter(): TableFilter {
  return {
    id: `filter-${Date.now()}-${++filterSequence}`,
    column: activeTableTab.value?.table?.columns[0]?.name || "",
    operator: "contains",
    value: "",
  };
}

function addFilter(groupID?: string) {
  const tab = activeTableTab.value;
  if (!tab || activeFilterCount.value >= 20) return;
  if (!tab.filterGroups.length) {
    tab.filterGroups = [{ id: `filter-group-${Date.now()}-${++filterGroupSequence}`, logic: "and", filters: [] }];
  }
  const group = tab.filterGroups.find(item => item.id === groupID) || tab.filterGroups[0];
  if (!group) return;
  group.filters = [...group.filters, newFilter()];
  tab.filterGroups = [...tab.filterGroups];
}

function addFilterGroup() {
  const tab = activeTableTab.value;
  if (!tab) return;
  tab.filterGroups = [...tab.filterGroups, {
    id: `filter-group-${Date.now()}-${++filterGroupSequence}`,
    logic: "and" as const,
    filters: [newFilter()],
  }];
}

function removeFilter(id: string) {
  const tab = activeTableTab.value;
  if (!tab) return;
  tab.filterGroups = tab.filterGroups.map(group => ({ ...group, filters: group.filters.filter(filter => filter.id !== id) })).filter(group => group.filters.length);
}

function removeFilterGroup(id: string) {
  const tab = activeTableTab.value;
  if (tab) tab.filterGroups = tab.filterGroups.filter(group => group.id !== id);
}

function clearFilters() {
  const tab = activeTableTab.value;
  if (!tab) return;
  tab.filterGroups = [];
  void loadRows(tab, 1);
}

function applyFilters() {
  const tab = activeTableTab.value;
  if (!tab) return;
  const invalid = tab.filterGroups.flatMap(group => group.filters).find(filter => !filter.column || (filterNeedsValue(filter) && !filter.value.trim()));
  if (invalid) {
    ElMessage.warning("请补全筛选条件");
    return;
  }
  void loadRows(tab, 1);
}

async function copyGridText(value: string, label: string) {
  try {
    await navigator.clipboard.writeText(value);
    ElMessage.success(`${label}已复制`);
  } catch {
    ElMessage.error("复制失败");
  }
}

function selectedVisibleColumnIndex(tab: TableTab) {
  const index = dataColumns.value.findIndex(column => column.name === tab.selectedColumnName);
  return index >= 0 ? index : 0;
}

async function copyCurrentGridSelection() {
  const tab = activeTableTab.value;
  if (!tab?.rows || activeTabID.value === "objects") return;
  const bounds = selectedCellBounds(tab);
  if (!bounds) return;
  const rows = rowTableData.value.slice(bounds.rowStart, bounds.rowEnd + 1);
  const columns = dataColumns.value.slice(bounds.columnStart, bounds.columnEnd + 1);
  const cellCount = rows.length * columns.length;
  try {
    const text = rows.map(row => columns.map(column => displayCellValue(row, column)).join("\t")).join("\n");
    await navigator.clipboard.writeText(text);
    ElMessage.success(cellCount > 1 ? `已复制 ${rows.length} 行 × ${columns.length} 列` : "当前单元格已复制");
  } catch {
    ElMessage.error("复制失败");
  }
}

function parsePastedCell(column: DatabaseColumnInfo, text: string) {
  return parseCellEditorValue({
    tabID: activeTableTab.value?.id || "",
    rowIndex: 0,
    column,
    rawValue: text,
    isNull: text.toUpperCase() === "NULL" && column.nullable,
  });
}

async function pasteGridClipboard() {
  const tab = activeTableTab.value;
  if (!tab?.rows || activeTabID.value === "objects") return;
  let text = "";
  try {
    text = await navigator.clipboard.readText();
  } catch {
    ElMessage.error("无法读取剪贴板");
    return;
  }
  if (!text) return;
  const lines = text.replace(/\r/g, "").split("\n").filter((line, index, all) => line.length || index < all.length - 1);
  const matrix = lines.map(line => line.split("\t"));
  const startRow = tab.selectedRowIndex;
  const startColumn = selectedVisibleColumnIndex(tab);
  const matrixWidth = Math.max(...matrix.map(row => row.length));
  if (startColumn + matrixWidth > dataColumns.value.length) {
    ElMessage.error("粘贴范围超出当前可见列");
    return;
  }
  try {
    const parsedRows = matrix.map(cells => {
      const changes: Record<string, unknown> = {};
      cells.forEach((cell, columnOffset) => {
        const column = dataColumns.value[startColumn + columnOffset];
        if (column) changes[column.name] = parsePastedCell(column, cell);
      });
      return changes;
    });
    const drafts = [...(pendingInsertRowsByTab[tab.id] || [])];
    const updates: Array<{ rowIndex: number; changes: Record<string, unknown> }> = [];
    let insertedRows = 0;
    for (const [rowOffset, changes] of parsedRows.entries()) {
      if (!Object.keys(changes).length) continue;
      const rowIndex = startRow + rowOffset;
      const targetRow = rowTableData.value[rowIndex];
      if (typeof targetRow?.__insertDraftID === "string") {
        const draftIndex = drafts.findIndex(item => item.id === targetRow.__insertDraftID);
        if (draftIndex >= 0) drafts[draftIndex] = { ...drafts[draftIndex], values: { ...drafts[draftIndex].values, ...changes } };
      } else if (rowIndex < tab.rows.rows.length) {
        updates.push({ rowIndex, changes });
      } else {
        drafts.push({ id: `insert-draft-${Date.now()}-${++pendingInsertSequence}`, values: changes });
        insertedRows += 1;
      }
    }
    pendingInsertRowsByTab[tab.id] = drafts;
    for (const update of updates) stagePendingRowValues(tab, update.rowIndex, update.changes);
    tab.selectionAnchorRowIndex = startRow;
    tab.selectionAnchorColumnName = dataColumns.value[startColumn].name;
    tab.selectedRowIndex = startRow + matrix.length - 1;
    tab.selectedColumnName = dataColumns.value[startColumn + matrixWidth - 1].name;
    saveMainState();
    void nextTick(() => dataTableRef.value?.doLayout());
    ElMessage.success(`已粘贴 ${matrix.length} 行${insertedRows ? `，新增 ${insertedRows} 行草稿` : ""}，等待保存确认`);
  } catch (reason) {
    ElMessage.error(errorMessage(reason));
  }
}

function openObjectContextMenu(_row: Record<string, unknown>, _column: unknown, event: MouseEvent) {
  event.preventDefault();
  const row = objectRows.value.find(item => item.__objectKey === _row.__objectKey);
  if (!row) return;
  selectedObjectKey.value = row.__objectKey;
  gridContextMenu.value = { kind: "object", x: clampContextX(event.clientX), y: clampContextY(event.clientY), object: row };
}

function openRowContextMenu(row: { __index?: number }, _column: unknown, event: MouseEvent) {
  if (typeof row.__index !== "number") return;
  event.preventDefault();
  const tab = activeTableTab.value;
  if (tab) tab.selectedRowIndex = row.__index;
  gridContextMenu.value = { kind: "row", x: clampContextX(event.clientX), y: clampContextY(event.clientY), rowIndex: row.__index };
}

function openCellContextMenu(row: { __index?: number; [key: string]: unknown }, tableColumn: { property?: string }, _cell: HTMLElement, event: MouseEvent) {
  if (typeof row.__index !== "number" || !tableColumn.property) return;
  event.preventDefault();
  const tab = activeTableTab.value;
  const column = (tab?.rows?.columns || tab?.table?.columns || []).find(item => item.name === tableColumn.property);
  const value = row[tableColumn.property];
  if (!tab || !column) return;
  tab.selectedRowIndex = row.__index;
  tab.selectedColumnName = column.name;
  gridContextMenu.value = { kind: "cell", x: clampContextX(event.clientX), y: clampContextY(event.clientY), rowIndex: row.__index, column, value };
}

function openDataCellContextMenuFromColumn(row: { __index?: number; [key: string]: unknown }, column: DatabaseColumnInfo, event: MouseEvent) {
  if (typeof row.__index !== "number") return;
  const tab = activeTableTab.value;
  if (!tab) return;
  tab.selectedRowIndex = row.__index;
  tab.selectedColumnName = column.name;
  gridContextMenu.value = {
    kind: "cell",
    x: clampContextX(event.clientX),
    y: clampContextY(event.clientY),
    rowIndex: row.__index,
    column,
    value: row[column.name],
  };
}

function tableRowKeyNames(tab: TableTab) {
  if (!tab.table) return [];
  const primary = tab.table.columns.filter(column => column.primary_key).map(column => column.name);
  if (primary.length) return primary;
  for (const index of tab.table.indexes) {
    if (!index.unique || !index.columns.length) continue;
    const columns = new Map(tab.table.columns.map(column => [column.name, column]));
    if (index.columns.every(name => columns.has(name) && !columns.get(name)?.nullable)) return index.columns;
  }
  return [];
}

function pendingRowStorageKey(rowKey: Record<string, unknown>) {
  return JSON.stringify(Object.keys(rowKey).sort().map(key => [key, rowKey[key]]));
}

function pendingRowForIndex(tab: TableTab, rowIndex: number) {
  const key = tab.rows?.row_keys[rowIndex];
  if (!key) return undefined;
  return pendingChangesByTab[tab.id]?.[pendingRowStorageKey(key)];
}

function displayCellValue(row: { __index?: number; [key: string]: unknown }, column: DatabaseColumnInfo) {
  const tab = activeTableTab.value;
  if (!tab || typeof row.__index !== "number") return formatCell(row[column.name]);
  if (typeof row.__insertDraftID === "string") {
    const draft = (pendingInsertRowsByTab[tab.id] || []).find(item => item.id === row.__insertDraftID);
    return formatCell(draft?.values[column.name]);
  }
  const pending = pendingRowForIndex(tab, row.__index);
  if (pending && Object.prototype.hasOwnProperty.call(pending.values, column.name)) return formatCell(pending.values[column.name]);
  return formatCell(row[column.name]);
}

function cellIsPending(row: { __index?: number; __insertDraftID?: string }, column: DatabaseColumnInfo) {
  const tab = activeTableTab.value;
  if (!tab || typeof row.__index !== "number") return false;
  if (row.__insertDraftID) return Object.prototype.hasOwnProperty.call((pendingInsertRowsByTab[tab.id] || []).find(item => item.id === row.__insertDraftID)?.values || {}, column.name);
  return Boolean(pendingRowForIndex(tab, row.__index) && Object.prototype.hasOwnProperty.call(pendingRowForIndex(tab, row.__index)?.values, column.name));
}

function editorValue(value: unknown) {
  if (value === null || value === undefined) return "";
  if (typeof value === "object") {
    const cell = value as Record<string, unknown>;
    if (cell.kind === "binary") return String(cell.base64 || "");
    if (cell.kind === "json") return JSON.stringify(cell.value ?? value);
    if (typeof cell.value === "string") return cell.value;
    return JSON.stringify(value);
  }
  return String(value);
}

function enumOptions(column: DatabaseColumnInfo) {
  const match = column.data_type.match(/^(?:enum|set)\((.*)\)$/i);
  if (!match) return [];
  return [...match[1].matchAll(/'((?:''|[^'])*)'/g)].map(item => item[1].replaceAll("''", "'"));
}

function cellEditorKind(column: DatabaseColumnInfo) {
  if (column.type_class === "boolean" || /^(bool|boolean)$/i.test(column.data_type)) return "boolean";
  if (enumOptions(column).length) return "select";
  if (column.type_class === "date") return "date";
  if (column.type_class === "time") return "time";
  if (column.type_class === "datetime" || column.type_class === "timestamp") return "datetime-local";
  if (["integer", "decimal", "float"].includes(column.type_class)) return "number";
  if (column.type_class === "json") return "json";
  return "text";
}

function displayEditorDate(value: string, kind: string) {
  if (kind === "datetime-local") return value.replace(" ", "T").slice(0, 19);
  if (kind === "time") return value.slice(0, 8);
  return value;
}

async function startCellEdit(row: { __index?: number; __insertDraftID?: string; [key: string]: unknown }, column: DatabaseColumnInfo) {
  const tab = activeTableTab.value;
  if (!tab?.rows || !tab.table || typeof row.__index !== "number") return;
  if (!activeWorkspaceTarget.value.connection.read_write || column.generated) return;
  const draft = typeof row.__insertDraftID === "string" ? (pendingInsertRowsByTab[tab.id] || []).find(item => item.id === row.__insertDraftID) : undefined;
  if (!draft) {
    if (tableRowKeyNames(tab).includes(column.name)) return;
    if (!tab.rows.row_keys[row.__index] || !tab.rows.row_versions[row.__index]) {
      ElMessage.warning("当前行没有稳定主键或唯一键，无法安全修改");
      return;
    }
  }
  const pending = draft ? undefined : pendingRowForIndex(tab, row.__index);
  const value = draft && Object.prototype.hasOwnProperty.call(draft.values, column.name)
    ? draft.values[column.name]
    : pending && Object.prototype.hasOwnProperty.call(pending.values, column.name) ? pending.values[column.name] : row[column.name];
  const kind = cellEditorKind(column);
  cellEditor.value = {
    tabID: tab.id,
    rowIndex: row.__index,
    column,
    rawValue: displayEditorDate(editorValue(value), kind),
    isNull: value === null || value === undefined,
    draftID: draft?.id,
  };
  await nextTick();
  const editor = workspaceRoot.value?.querySelector<HTMLElement>(".db-cell-inline-editor input:not([type='checkbox']), .db-cell-inline-editor select, .db-cell-inline-editor textarea");
  editor?.focus();
  if (editor instanceof HTMLInputElement && !['date', 'time', 'datetime-local', 'number'].includes(editor.type)) editor.select();
}

function parseCellEditorValue(editor: CellEditorState) {
  if (editor.isNull) return null;
  const value = editor.rawValue.trim();
  if (editor.column.type_class === "boolean" || /^(bool|boolean)$/i.test(editor.column.data_type)) {
    if (value !== "true" && value !== "false") throw new Error(`${editor.column.name} 必须选择 true 或 false`);
    return value === "true";
  }
  if (editor.column.type_class === "json") {
    if (!value) return null;
    try { return JSON.parse(value); } catch { throw new Error(`${editor.column.name} 不是有效 JSON`); }
  }
  if (editor.column.type_class === "binary") return { kind: "binary", base64: value };
  if (editor.column.type_class === "datetime" || editor.column.type_class === "timestamp") return value.replace("T", " ");
  if (["integer", "decimal", "float"].includes(editor.column.type_class)) {
    const pattern = editor.column.type_class === "integer" ? /^[+-]?\d+$/ : /^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?$/;
    if (!pattern.test(value)) throw new Error(`${editor.column.name} 不是有效数字`);
  }
  return value;
}

function stagePendingRowValues(tab: TableTab, rowIndex: number, changes: Record<string, unknown>) {
  if (!tab.rows) return;
  const key = tab.rows.row_keys[rowIndex];
  const expectedRowVersion = tab.rows.row_versions[rowIndex];
  if (!key || !expectedRowVersion) throw new Error("当前行缺少稳定主键或版本");
  const storageKey = pendingRowStorageKey(key);
  const allRows = { ...(pendingChangesByTab[tab.id] || {}) };
  const current = allRows[storageKey] || { key, expectedRowVersion, values: {} };
  const values = { ...current.values };
  const row = tab.rows.rows[rowIndex] || [];
  for (const [name, value] of Object.entries(changes)) {
    const column = tab.table?.columns.find(item => item.name === name);
    if (!column) continue;
    const original = row[column.position - 1];
    if (JSON.stringify(value) === JSON.stringify(original)) delete values[name];
    else values[name] = value;
  }
  if (Object.keys(values).length) allRows[storageKey] = { key, expectedRowVersion, values };
  else delete allRows[storageKey];
  pendingChangesByTab[tab.id] = allRows;
}

function commitCellEdit() {
  const editor = cellEditor.value;
  const tab = activeTableTab.value;
  if (!editor || !tab?.rows || !tab.table || tab.id !== editor.tabID) return;
  try {
    const value = parseCellEditorValue(editor);
    if (editor.draftID) {
      const drafts = [...(pendingInsertRowsByTab[tab.id] || [])];
      const draftIndex = drafts.findIndex(item => item.id === editor.draftID);
      if (draftIndex < 0) throw new Error("新增草稿已不存在");
      drafts[draftIndex] = { ...drafts[draftIndex], values: { ...drafts[draftIndex].values, [editor.column.name]: value } };
      pendingInsertRowsByTab[tab.id] = drafts;
    } else {
      stagePendingRowValues(tab, editor.rowIndex, { [editor.column.name]: value });
    }
    cellEditor.value = undefined;
  } catch (reason) {
    ElMessage.error(errorMessage(reason));
  }
}

function cancelCellEdit() {
  cellEditor.value = undefined;
}

async function cancelPendingChanges() {
  const tab = activeTableTab.value;
  if (!tab || !hasPendingChanges.value) return;
  try {
    await ElMessageBox.confirm(`放弃 ${pendingRowCount.value} 行、${pendingFieldCount.value} 个字段的修改？`, "取消未保存修改", {
      type: "warning",
      confirmButtonText: "放弃修改",
      cancelButtonText: "继续编辑",
    });
  } catch { return; }
  delete pendingChangesByTab[tab.id];
  delete pendingInsertRowsByTab[tab.id];
  cellEditor.value = undefined;
}

async function confirmDiscardPendingChanges(tabID: string, action: string) {
  const rows = pendingChangesByTab[tabID] || {};
  const inserts = pendingInsertRowsByTab[tabID] || [];
  const rowCount = Object.keys(rows).length + inserts.length;
  const fieldCount = Object.values(rows).reduce((count, row) => count + Object.keys(row.values).length, 0) + inserts.reduce((count, row) => count + Object.keys(row.values).length, 0);
  if (!rowCount) return true;
  try {
    await ElMessageBox.confirm(`${action}将放弃 ${rowCount} 行、${fieldCount} 个字段的修改。`, "存在未保存修改", {
      type: "warning",
      confirmButtonText: action,
      cancelButtonText: "继续编辑",
    });
  } catch { return false; }
  delete pendingChangesByTab[tabID];
  delete pendingInsertRowsByTab[tabID];
  if (cellEditor.value?.tabID === tabID) cellEditor.value = undefined;
  return true;
}

async function previewPendingChanges() {
  const tab = activeTableTab.value;
  if (!tab?.table || !tab.rows || !hasPendingChanges.value) return;
  mutationPreviewError.value = "";
  mutationPreviewLoading.value = true;
  const updates = Object.values(activePendingChanges.value).map(row => ({
    key: row.key,
    expected_row_version: row.expectedRowVersion,
    values: row.values,
  }));
  const inserts = activePendingInserts.value.map(row => ({ values: row.values }));
  const payload: DatabaseRowBatchMutationRequest = {
    object: { database: tab.database, schema: tab.schema, table: tab.object.name },
    expected_revision: tab.table.revision,
    ...(updates.length ? { updates } : {}),
    ...(inserts.length ? { inserts } : {}),
  };
  try {
    const preview = await tabRequest(tab, sessionID => databaseAPI<DatabaseRowMutationPreview>(`/api/databases/v1/sessions/${encodeURIComponent(sessionID)}/rows/mutate/preview`, {
      method: "POST",
      body: databaseJSON(payload),
    }));
    payload.mutation_digest = preview.mutation_digest;
    mutationPreview.value = preview;
    mutationPreviewPayload.value = payload;
    mutationPreviewTabID.value = tab.id;
    mutationPreviewOperation.value = "batch";
    mutationPreviewOpen.value = true;
  } catch (reason) {
    ElMessage.error(errorMessage(reason));
  } finally {
    mutationPreviewLoading.value = false;
  }
}

async function applyPendingChanges() {
  const tab = tabs.value.find(item => item.id === mutationPreviewTabID.value);
  const payload = mutationPreviewPayload.value;
  if (!tab || !payload) return;
  mutationSaving.value = true;
  mutationPreviewError.value = "";
  try {
    const sessionID = await ensureSession(tab.connection, tab.sessionID, tab.database);
    const operation = mutationPreviewOperation.value;
    const endpoint = operation === "batch" ? "mutate" : operation;
    await databaseAPI<DatabaseRowMutationResult>(`/api/databases/v1/sessions/${encodeURIComponent(sessionID)}/rows/${endpoint}`, {
      method: "POST",
      body: databaseJSON(payload),
    });
    if (operation === "update" || operation === "batch") delete pendingChangesByTab[tab.id];
    if (operation === "batch") delete pendingInsertRowsByTab[tab.id];
    if (operation === "insert") {
      rowEditorOpen.value = false;
      rowEditorTabID.value = "";
    }
    mutationPreviewOpen.value = false;
    mutationPreview.value = undefined;
    mutationPreviewPayload.value = undefined;
    mutationPreviewTabID.value = "";
    const savedRows = "rows" in payload ? payload.rows.length : (payload.updates?.length || 0) + (payload.inserts?.length || 0);
    ElMessage.success(operation === "insert" ? "已新增数据行" : `已保存 ${savedRows} 行修改`);
    await loadRows(tab, operation === "insert" ? 1 : tab.page);
  } catch (reason) {
    mutationPreviewError.value = errorMessage(reason);
  } finally {
    mutationSaving.value = false;
  }
}

function clampContextX(value: number) {
  return Math.max(8, Math.min(value, window.innerWidth - 226));
}

function clampContextY(value: number) {
  return Math.max(8, Math.min(value, window.innerHeight - 310));
}

function closeGridContextMenu() {
  gridContextMenu.value = undefined;
}

function openSelectedContextMenu() {
  const element = workspaceRoot.value?.querySelector<HTMLElement>(".db-grid-current-row");
  if (!element) return;
  const rect = element.getBoundingClientRect();
  const x = clampContextX(rect.left + Math.min(160, rect.width / 3));
  const y = clampContextY(rect.top + Math.min(24, rect.height / 2));
  if (activeTabID.value === "objects") {
    const object = objectRows.value.find(item => item.__objectKey === selectedObjectKey.value);
    if (object) gridContextMenu.value = { kind: "object", x, y, object };
    return;
  }
  const tab = activeTableTab.value;
  if (tab?.rows) gridContextMenu.value = { kind: "row", x, y, rowIndex: tab.selectedRowIndex };
}

function contextRowJSON(rowIndex: number) {
  const tab = activeTableTab.value;
  if (!tab?.rows) return "";
  const dataRow = rowTableData.value[rowIndex];
  if (typeof dataRow?.__insertDraftID === "string") {
    const draft = (pendingInsertRowsByTab[tab.id] || []).find(item => item.id === dataRow.__insertDraftID);
    return draft ? JSON.stringify(draft.values, null, 2) : "";
  }
  const values = tab.rows.rows[rowIndex] || [];
  const result: Record<string, unknown> = {};
  tab.rows.columns.forEach((column, index) => { result[column.name] = values[index]; });
  return JSON.stringify(result, null, 2);
}

async function runGridContextAction(action: "open" | "data" | "structure" | "copy" | "copy-full" | "refresh" | "edit" | "copy-row" | "copy-row-json" | "insert" | "delete" | "copy-value" | "copy-column" | "set-null" | "filter-value" | "view-value") {
  const menu = gridContextMenu.value;
  gridContextMenu.value = undefined;
  if (!menu) return;
  if (menu.kind === "object") {
    const target = activeWorkspaceTarget.value;
    const fullName = `${target.database}.${menu.object.schema ? `${menu.object.schema}.` : ""}${menu.object.name}`;
    if (action === "copy") return copyGridText(menu.object.name, "对象名称");
    if (action === "copy-full") return copyGridText(fullName, "完整对象名称");
    if (action === "refresh") return refreshObjects();
    await openObject(menu.object, target);
    if (action === "structure") setView("structure");
    return;
  }
  if (menu.kind === "row") {
    if (action === "edit") return void openRowEditor(menu.rowIndex);
    if (action === "copy-row-json") return copyGridText(contextRowJSON(menu.rowIndex), "整行 JSON");
    if (action === "insert") return void openRowEditor();
    if (action === "delete") return deleteRow(menu.rowIndex);
    return;
  }
  if (action === "copy-value") return copyGridText(formatCell(menu.value), `${menu.column.name} 值`);
  if (action === "copy-column") return copyGridText(menu.column.name, "字段名");
  if (action === "filter-value") {
    const tab = activeTableTab.value;
    if (!tab) return;
    tab.searchColumn = menu.column.name;
    tab.searchValue = menu.value === null || menu.value === undefined ? "" : formatCell(menu.value);
    return void loadRows(tab, 1);
  }
  if (action === "view-value") {
    const content = formatCell(menu.value);
    return ElMessageBox.alert(content || "空值", `${menu.column.name} · 完整内容`, { confirmButtonText: "关闭", customClass: "db-cell-content-dialog" });
  }
  if (action === "set-null") {
    if (!menu.column.nullable) return ElMessage.warning("该字段不允许 NULL");
    await openRowEditor(menu.rowIndex);
    if (!rowEditorVisible.value) return;
    rowEditorIncluded.value[menu.column.name] = true;
    rowEditorNulls.value[menu.column.name] = true;
    rowEditorValues.value[menu.column.name] = "";
  }
}

function isEditableTarget(target: EventTarget | null) {
  const element = target instanceof HTMLElement ? target : null;
  return Boolean(element?.closest("input, textarea, select, [contenteditable='true'], .cm-editor"));
}

function workspaceIsActive() {
  return Boolean(workspaceRoot.value && workspaceRoot.value.offsetParent !== null);
}

function handleWorkspaceKeydown(event: KeyboardEvent) {
  if (!workspaceIsActive()) return;
  if (event.shiftKey && event.key === "F10") {
    event.preventDefault();
    openSelectedContextMenu();
    return;
  }
  if (event.key === "Escape") {
    if (gridContextMenu.value) {
      event.preventDefault();
      closeGridContextMenu();
      return;
    }
    if (rowEditorVisible.value) {
      event.preventDefault();
      void requestCloseRowEditor();
      return;
    }
    if (cellSelectionDrag.value) {
      event.preventDefault();
      finishCellSelection();
      return;
    }
  }
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "s" && rowEditorVisible.value) {
    event.preventDefault();
    void saveRow();
    return;
  }
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "f") {
    event.preventDefault();
    if (activeTabID.value === "objects") objectSearchInputRef.value?.focus();
    else dataSearchInputRef.value?.focus();
    return;
  }
  if (isEditableTarget(event.target)) return;
  const tab = activeTableTab.value;
  if (!tab?.rows || activeTabID.value === "objects") return;
  if (tab.view !== "data" || rowEditorVisible.value) return;
  const controlFocused = event.target instanceof HTMLElement && Boolean(event.target.closest("button, a, [role='button'], input, textarea, select, [contenteditable='true']"));
  if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "c") {
    if (!window.getSelection()?.toString()) {
      event.preventDefault();
      void copyCurrentGridSelection();
    }
  } else if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "v") {
    event.preventDefault();
    void pasteGridClipboard();
  } else if ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "a") {
    event.preventDefault();
    selectAllGridCells();
  } else if (event.key === "ArrowUp") {
    if (controlFocused) return;
    event.preventDefault();
    moveGridSelection(-1, 0, event.shiftKey);
  } else if (event.key === "ArrowDown") {
    if (controlFocused) return;
    event.preventDefault();
    moveGridSelection(1, 0, event.shiftKey);
  } else if (event.key === "ArrowLeft") {
    if (controlFocused) return;
    event.preventDefault();
    moveGridSelection(0, -1, event.shiftKey);
  } else if (event.key === "ArrowRight") {
    if (controlFocused) return;
    event.preventDefault();
    moveGridSelection(0, 1, event.shiftKey);
  } else if (event.key === "Home") {
    if (controlFocused) return;
    event.preventDefault();
    const delta = -selectedVisibleColumnIndex(tab);
    moveGridSelection(event.ctrlKey || event.metaKey ? -tab.selectedRowIndex : 0, delta, event.shiftKey);
  } else if (event.key === "End") {
    if (controlFocused) return;
    event.preventDefault();
    const delta = dataColumns.value.length - 1 - selectedVisibleColumnIndex(tab);
    moveGridSelection(event.ctrlKey || event.metaKey ? tab.rows.rows.length - 1 - tab.selectedRowIndex : 0, delta, event.shiftKey);
  } else if (event.key === "Tab") {
    if (controlFocused) return;
    event.preventDefault();
    moveGridSelectionByTab(event.shiftKey ? -1 : 1);
  } else if (event.key === "Escape") {
    event.preventDefault();
    clearGridSelection();
  } else if (event.key === "F2") {
    event.preventDefault();
    void openRowEditor(tab.selectedRowIndex);
  } else if (event.key === "Delete") {
    if (controlFocused) return;
    event.preventDefault();
    void deleteRow(tab.selectedRowIndex);
  }
}

function handleWorkspacePointerDown(event: PointerEvent) {
  if (gridContextMenu.value && !(event.target as HTMLElement | null)?.closest?.(".db-grid-context-menu")) closeGridContextMenu();
}

onMounted(() => {
  window.addEventListener("keydown", handleWorkspaceKeydown);
  window.addEventListener("pointerdown", handleWorkspacePointerDown);
  window.addEventListener("pointerup", finishCellSelection);
  window.addEventListener("scroll", closeGridContextMenu, true);
});

onBeforeUnmount(() => {
  window.removeEventListener("keydown", handleWorkspaceKeydown);
  window.removeEventListener("pointerdown", handleWorkspacePointerDown);
  window.removeEventListener("pointerup", finishCellSelection);
  window.removeEventListener("scroll", closeGridContextMenu, true);
});

let lastTargetDatabaseID = "";
watch(() => props.target, async target => {
  const targetDatabaseID = databaseTabID(target.connection.id, target.database);
  const locallyActivated = activeDatabaseTabID.value === targetDatabaseID;
  const databaseChanged = Boolean(lastTargetDatabaseID && lastTargetDatabaseID !== targetDatabaseID && !locallyActivated);
  lastTargetDatabaseID = targetDatabaseID;
  const firstRestore = !mainStateRestored;
  if (firstRestore) {
    mainStateRestored = true;
    restoreMainState();
  }
  const databaseTab = ensureDatabaseTab(target);
  activeDatabaseTabID.value = databaseTab.id;
  resolvedSessionIDs[target.connection.id] = target.session_id;
  validatedSessionIDs.add(target.session_id);
  for (const tab of databaseTabs.value) {
    if (tab.connection.id === target.connection.id) tab.sessionID = target.session_id;
  }
  for (const tab of tabs.value) {
    if (tab.connection.id === target.connection.id) tab.sessionID = target.session_id;
  }
  objectSearch.value = "";
  if (firstRestore) {
    activeTabID.value = tabs.value.some(tab => tab.id === databaseTab.activeTabID && tableDatabaseTabID(tab) === databaseTab.id)
      ? databaseTab.activeTabID
      : "objects";
  } else if (databaseChanged) {
    activeTabID.value = "objects";
    databaseTab.activeTabID = "objects";
  }
  await loadObjects(target);
  if (target.object && target.object.type !== "function" && target.object.type !== "procedure") {
    await openObject(target.object, target);
  } else if (firstRestore && activeTableTab.value) {
    await activateTab(activeTableTab.value);
  }
  mainStateReady = true;
  saveMainState();
}, { immediate: true });

watch([activeTabID, activeDatabaseTabID, persistedTabs, persistedDatabases, gridColumnWidths], saveMainState, { deep: true });

function restoreMainState() {
  let saved: SavedMainState = {};
  try {
    saved = JSON.parse(sessionStorage.getItem(mainStateKey) || "{}") as SavedMainState;
  } catch {}
  for (const [key, width] of Object.entries(saved.grid_column_widths || {})) {
    if (typeof width === "number" && Number.isFinite(width)) gridColumnWidths[key] = width;
  }
  const restored: TableTab[] = [];
  for (const item of Array.isArray(saved.tabs) ? saved.tabs : []) {
    if (!item?.connection?.id || !item.sessionID || !item.database || !item.object?.name || !item.object?.type) continue;
    const schema = item.schema || item.object.schema || "";
    const id = tableTabID(item.connection.id, item.database, schema, item.object);
    if (restored.some(tab => tab.id === id)) continue;
    const storedFilterGroups: TableFilterGroup[] = Array.isArray(item.filterGroups)
      ? item.filterGroups.filter(group => group && Array.isArray(group.filters)).map(group => ({ id: group.id || `group-${++filterGroupSequence}`, logic: group.logic === "or" ? "or" : "and", filters: group.filters.filter(isValidStoredFilter) }))
      : [];
    if (!storedFilterGroups.length && Array.isArray(item.filters) && item.filters.length) {
      storedFilterGroups.push({ id: `group-${++filterGroupSequence}`, logic: "and" as const, filters: item.filters.filter(isValidStoredFilter) });
    }
    restored.push({
      id,
      title: tableTabDisplayName(schema, item.object.name),
      connection: item.connection,
      sessionID: item.sessionID,
      database: item.database,
      schema,
      object: { ...item.object, schema: schema || undefined },
      view: ["structure", "indexes", "foreign_keys"].includes(item.view) ? item.view : "data",
      loading: false,
      error: "",
      page: Math.max(1, Number(item.page) || 1),
      size: Math.max(20, Number(item.size) || 100),
      searchColumn: item.searchColumn || "",
      searchValue: item.searchValue || "",
      sortColumn: item.sortColumn || "",
      sortDirection: item.sortDirection === "desc" ? "desc" : "asc",
      columnWidths: item.columnWidths && typeof item.columnWidths === "object" ? item.columnWidths : {},
      hiddenColumns: Array.isArray(item.hiddenColumns) ? item.hiddenColumns.filter(name => typeof name === "string") : [],
      columnOrder: Array.isArray(item.columnOrder) ? item.columnOrder.filter(name => typeof name === "string") : [],
      pinnedColumns: Array.isArray(item.pinnedColumns) ? item.pinnedColumns.filter(name => typeof name === "string") : [],
      filters: [],
      filterGroups: storedFilterGroups,
      filterLogic: item.filterLogic === "or" ? "or" : "and",
      selectedRowIndex: Math.max(0, Number(item.selectedRowIndex) || 0),
      selectedColumnName: item.selectedColumnName || "",
      selectionAnchorRowIndex: Math.max(0, Number(item.selectionAnchorRowIndex) || 0),
      selectionAnchorColumnName: item.selectionAnchorColumnName || item.selectedColumnName || "",
    });
  }
  tabs.value = restored;
  const restoredDatabases: DatabaseTab[] = [];
  for (const item of Array.isArray(saved.databases) ? saved.databases : []) {
    if (!item?.connection?.id || !item.sessionID || !item.database) continue;
    const id = databaseTabID(item.connection.id, item.database);
    if (restoredDatabases.some(tab => tab.id === id)) continue;
    restoredDatabases.push({
      id,
      title: item.database,
      connection: item.connection,
      sessionID: item.sessionID,
      database: item.database,
      schema: item.schema || "",
      activeTabID: item.activeTabID || "objects",
    });
  }
  for (const tab of restored) {
    const id = tableDatabaseTabID(tab);
    if (restoredDatabases.some(database => database.id === id)) continue;
    restoredDatabases.push({
      id,
      title: tab.database,
      connection: tab.connection,
      sessionID: tab.sessionID,
      database: tab.database,
      schema: "",
      activeTabID: tab.id,
    });
  }
  databaseTabs.value = restoredDatabases;
  activeDatabaseTabID.value = restoredDatabases.some(tab => tab.id === saved.active_database_id)
    ? saved.active_database_id || ""
    : restored.find(tab => tab.id === saved.active_tab_id)
      ? tableDatabaseTabID(restored.find(tab => tab.id === saved.active_tab_id)!)
      : restoredDatabases[0]?.id || "";
  const selectedDatabase = restoredDatabases.find(tab => tab.id === activeDatabaseTabID.value);
  if (selectedDatabase) {
    selectedDatabase.activeTabID = restored.some(tab => tab.id === saved.active_tab_id && tableDatabaseTabID(tab) === selectedDatabase.id)
      ? saved.active_tab_id || "objects"
      : selectedDatabase.activeTabID || "objects";
  }
  activeTabID.value = restored.some(tab => tab.id === saved.active_tab_id && tableDatabaseTabID(tab) === activeDatabaseTabID.value)
    ? saved.active_tab_id || "objects"
    : "objects";
}

function saveMainState() {
  if (!mainStateReady) return;
  try {
    sessionStorage.setItem(mainStateKey, JSON.stringify({
      databases: persistedDatabases.value,
      active_database_id: activeDatabaseTabID.value,
      tabs: persistedTabs.value,
      active_tab_id: activeTabID.value,
      grid_column_widths: gridColumnWidths,
    }));
  } catch {}
}

function applyConnectionSession(connectionID: string, sessionID: string) {
  validatedSessionIDs.add(sessionID);
  resolvedSessionIDs[connectionID] = sessionID;
  for (const tab of databaseTabs.value) {
    if (tab.connection.id === connectionID) tab.sessionID = sessionID;
  }
  for (const tab of tabs.value) {
    if (tab.connection.id === connectionID) tab.sessionID = sessionID;
  }
}

async function ensureSession(connection: DatabaseWorkspaceTarget["connection"], preferredSessionID: string, databaseHint = "") {
  const candidates = [...new Set([
    resolvedSessionIDs[connection.id],
    preferredSessionID,
    ...databaseTabs.value.filter(tab => tab.connection.id === connection.id).map(tab => tab.sessionID),
  ].filter(Boolean))];
  for (const sessionID of candidates) {
    if (validatedSessionIDs.has(sessionID)) {
      applyConnectionSession(connection.id, sessionID);
      return sessionID;
    }
    try {
      await databaseAPI(`/api/databases/v1/sessions/${encodeURIComponent(sessionID)}/status`, { cache: "no-store" });
      applyConnectionSession(connection.id, sessionID);
      return sessionID;
    } catch {
      validatedSessionIDs.delete(sessionID);
    }
  }
  return reconnectSession(connection, databaseHint || databaseTabs.value.find(tab => tab.connection.id === connection.id)?.database || "");
}

async function reconnectSession(connection: DatabaseWorkspaceTarget["connection"], databaseHint = "") {
  const existing = sessionRepairRequests.get(connection.id);
  if (existing) return existing;
  const request = databaseAPI<{ session_id: string }>(`/api/databases/v1/connections/${encodeURIComponent(connection.id)}/sessions`, {
    method: "POST",
    body: databaseJSON({
      database: connection.database_name || databaseHint || "",
      purpose: connection.database_name || databaseHint ? "workspace" : "maintenance",
    }),
  }).then(session => {
    const sessionID = session.session_id;
    applyConnectionSession(connection.id, sessionID);
    return sessionID;
  }).finally(() => sessionRepairRequests.delete(connection.id));
  sessionRepairRequests.set(connection.id, request);
  return request;
}

function isExpiredSession(reason: unknown) {
  return reason instanceof ApiError && reason.body.code === "database_session_expired";
}

async function tabRequest<T>(tab: TableTab, request: (sessionID: string) => Promise<T>): Promise<T> {
  const sessionID = await ensureSession(tab.connection, tab.sessionID, tab.database);
  try {
    return await request(sessionID);
  } catch (reason) {
    if (!isExpiredSession(reason)) throw reason;
    validatedSessionIDs.delete(sessionID);
    const freshSessionID = await reconnectSession(tab.connection, tab.database);
    return request(freshSessionID);
  }
}

async function loadObjects(target: DatabaseWorkspaceTarget = activeWorkspaceTarget.value) {
  objectLoading.value = true;
  objectError.value = "";
  try {
    const sessionID = await ensureSession(target.connection, target.session_id, target.database);
    const params = new URLSearchParams({ database: target.database });
    if (target.schema) params.set("schema", target.schema);
    objectList.value = await databaseAPI<DatabaseObjectList>(`/api/databases/v1/sessions/${encodeURIComponent(sessionID)}/objects?${params}`, { cache: "no-store" });
  } catch (reason) {
    objectError.value = errorMessage(reason);
  } finally {
    objectLoading.value = false;
  }
}

function refreshObjects() {
  void loadObjects();
}

function databaseTabID(connectionID: string, database: string) {
  return [connectionID, database].join("\u0000");
}

function tableDatabaseTabID(tab: Pick<TableTab, "connection" | "database">) {
  return databaseTabID(tab.connection.id, tab.database);
}

function ensureDatabaseTab(target: DatabaseWorkspaceTarget) {
  const id = databaseTabID(target.connection.id, target.database);
  let tab = databaseTabs.value.find(item => item.id === id);
  if (!tab) {
    databaseTabs.value.push({
      id,
      title: target.database,
      connection: target.connection,
      sessionID: target.session_id,
      database: target.database,
      schema: target.schema || "",
      activeTabID: "objects",
    });
    tab = databaseTabs.value[databaseTabs.value.length - 1];
  } else {
    tab.connection = target.connection;
    tab.sessionID = target.session_id;
    tab.schema = target.schema || tab.schema;
  }
  return tab;
}

function tableTabID(connectionID: string, database: string, schema: string, object: DatabaseObjectInfo) {
  return [connectionID, database, schema, object.type, object.name].join("\u0000");
}

function tableTabDisplayName(schema: string, name: string) {
  return `${schema ? `${schema}.` : ""}${name}`;
}

function openObjectFromRow(object: DatabaseObjectInfo) {
  void openObject(object, activeWorkspaceTarget.value);
}

async function openObject(object: DatabaseObjectInfo, target: DatabaseWorkspaceTarget = activeWorkspaceTarget.value) {
  if (object.type === "function" || object.type === "procedure") {
    try {
      await ensureSession(target.connection, target.session_id, target.database);
      sqlOpen.value = true;
    } catch (reason) {
      ElMessage.error(errorMessage(reason));
    }
    return;
  }
  const databaseTab = ensureDatabaseTab(target);
  activeDatabaseTabID.value = databaseTab.id;
  const schema = object.schema || target.schema || "";
  const id = tableTabID(target.connection.id, target.database, schema, object);
  let tab = tabs.value.find(item => item.id === id);
  if (!tab) {
    tabs.value.push({
      id,
      title: tableTabDisplayName(schema, object.name),
      connection: target.connection,
      sessionID: resolvedSessionIDs[target.connection.id] || target.session_id,
      database: target.database,
      schema,
      object: { ...object, schema: schema || undefined },
      view: "data",
      loading: false,
      error: "",
      page: 1,
      size: 100,
      searchColumn: "",
      searchValue: "",
      sortColumn: "",
      sortDirection: "asc",
      columnWidths: {},
      hiddenColumns: [],
      columnOrder: [],
      pinnedColumns: [],
      filters: [],
      filterGroups: [],
      filterLogic: "and",
      selectedRowIndex: 0,
      selectedColumnName: "",
      selectionAnchorRowIndex: 0,
      selectionAnchorColumnName: "",
    });
    tab = tabs.value[tabs.value.length - 1];
  }
  databaseTab.activeTabID = id;
  await activateTab(tab);
}

async function activateTab(tab: TableTab) {
  const databaseTab = databaseTabs.value.find(item => item.id === tableDatabaseTabID(tab));
  if (databaseTab) {
    activeDatabaseTabID.value = databaseTab.id;
    databaseTab.activeTabID = tab.id;
  }
  activeTabID.value = tab.id;
  if (tab.loading) return;
  if (!tab.table) await loadTable(tab);
  else if (!tab.rows) await loadRows(tab);
}

async function loadTable(tab: TableTab) {
  tab.loading = true;
  tab.error = "";
  try {
    tab.table = await tabRequest(tab, sessionID => {
      const params = new URLSearchParams({ database: tab.database, schema: tab.schema, table: tab.object.name });
      return databaseAPI<DatabaseTableInfo>(`/api/databases/v1/sessions/${encodeURIComponent(sessionID)}/table?${params}`, { cache: "no-store" });
    });
    tab.searchColumn = tab.table.columns[0]?.name || "";
    const columnNames = tab.table.columns.map(column => column.name);
    const known = new Set(columnNames);
    tab.columnOrder = [...tab.columnOrder.filter(name => known.has(name)), ...columnNames.filter(name => !tab.columnOrder.includes(name))];
    tab.pinnedColumns = tab.pinnedColumns.filter(name => known.has(name));
    tab.filters = [];
    tab.filterGroups = tab.filterGroups.map(group => ({ ...group, filters: group.filters.filter(filter => known.has(filter.column)) })).filter(group => group.filters.length);
    await loadRows(tab);
  } catch (reason) {
    tab.error = errorMessage(reason);
  } finally {
    tab.loading = false;
  }
}

async function loadRows(tab: TableTab, page = tab.page) {
  if (!tab.table) return;
  tab.loading = true;
  tab.error = "";
  tab.page = page;
  try {
    const searchValue = tab.searchValue.trim();
    const searchFilters = searchValue
      ? tab.searchColumn === "__all__"
        ? dataColumns.value
          .filter(column => !column.binary && !["json", "geometry", "array"].includes(column.type_class))
          .map(column => ({ column: column.name, operator: "contains" as const, value: searchValue }))
        : [{ column: tab.searchColumn, operator: "contains" as const, value: searchValue }]
      : [];
    const groups = tab.filterGroups
      .map(group => ({ logic: group.logic, filters: group.filters.filter(filter => filter.column && filter.operator && (!filterNeedsValue(filter) || filter.value.trim())).map(filter => filterPayload(filter)) }))
      .filter(group => group.filters.length);
    if (searchFilters.length) groups.unshift({ logic: tab.searchColumn === "__all__" ? "or" : "and", filters: searchFilters });
    const filterTree = groups.length ? { logic: tab.filterLogic, groups } : undefined;
    const sort = tab.sortColumn ? [{ column: tab.sortColumn, direction: tab.sortDirection }] : [];
    const table = tab.table;
    tab.rows = await tabRequest(tab, sessionID => databaseAPI<DatabaseRowsResult>(`/api/databases/v1/sessions/${encodeURIComponent(sessionID)}/rows/query`, {
      method: "POST",
      body: databaseJSON({ object: { database: tab.database, schema: tab.schema, table: tab.object.name }, page: { number: page, size: tab.size }, sort, filters: [], filter_logic: tab.filterLogic, filter_tree: filterTree, include_total: false, expected_revision: table.revision }),
    }));
    if (tab.selectedRowIndex >= tab.rows.rows.length) tab.selectedRowIndex = 0;
    if (tab.selectionAnchorRowIndex >= tab.rows.rows.length) tab.selectionAnchorRowIndex = 0;
    if (!dataColumns.value.some(column => column.name === tab.selectedColumnName)) tab.selectedColumnName = "";
    if (!dataColumns.value.some(column => column.name === tab.selectionAnchorColumnName)) tab.selectionAnchorColumnName = "";
  } catch (reason) {
    tab.error = errorMessage(reason);
  } finally {
    tab.loading = false;
  }
}

function setView(view: TableTab["view"]) {
  const tab = activeTableTab.value;
  if (tab) {
    tab.view = view;
    saveMainState();
  }
}

async function moveSectionView(direction: -1 | 1) {
  const views: TableTab["view"][] = ["data", "structure", "indexes", "foreign_keys"];
  const tab = activeTableTab.value;
  if (!tab) return;
  const current = Math.max(0, views.indexOf(tab.view));
  const next = views[(current + direction + views.length) % views.length];
  setView(next);
  await nextTick();
  const button = [...(workspaceRoot.value?.querySelectorAll<HTMLElement>("[data-section-view]") || [])]
    .find(element => element.dataset.sectionView === next);
  button?.focus();
}

function changeSort(event: { prop?: string; order?: "ascending" | "descending" | null }) {
  const tab = activeTableTab.value;
  if (!tab) return;
  tab.sortColumn = event.order ? event.prop || "" : "";
  tab.sortDirection = event.order === "descending" ? "desc" : "asc";
  void loadRows(tab, 1);
}

async function closeTab(id: string) {
  const index = tabs.value.findIndex(tab => tab.id === id);
  if (index < 0) return;
  const closing = tabs.value[index];
  if (!(await confirmDiscardPendingChanges(id, "关闭标签"))) return;
  if (rowEditorOpen.value && rowEditorTabID.value === id) {
    if (!(await requestCloseRowEditor(true))) return;
  }
  const siblings = tabs.value.filter(tab => tableDatabaseTabID(tab) === tableDatabaseTabID(closing));
  tabs.value.splice(index, 1);
  const remainingSiblings = siblings.filter(tab => tab.id !== id);
  const databaseTab = databaseTabs.value.find(tab => tab.id === tableDatabaseTabID(closing));
  if (databaseTab) databaseTab.activeTabID = remainingSiblings.at(-1)?.id || "objects";
  if (activeTabID.value === id) activeTabID.value = remainingSiblings.at(-1)?.id || "objects";
  saveMainState();
}

async function activateDatabaseTab(tab: DatabaseTab) {
  activeDatabaseTabID.value = tab.id;
  emit("activate", {
    connection: tab.connection,
    session_id: tab.sessionID,
    database: tab.database,
    schema: tab.schema || undefined,
  });
  const currentTable = tabs.value.find(item => item.id === tab.activeTabID && tableDatabaseTabID(item) === tab.id);
  if (currentTable) {
    await activateTab(currentTable);
    return;
  }
  tab.activeTabID = "objects";
  activeTabID.value = "objects";
  await loadObjects({
    connection: tab.connection,
    session_id: tab.sessionID,
    database: tab.database,
    schema: tab.schema || undefined,
  });
}

async function focusRenderedTab(tabID: string) {
  await nextTick();
  const button = [...(workspaceRoot.value?.querySelectorAll<HTMLElement>(".db-main-tabs [role='tab'], .db-table-tabs [role='tab']") || [])]
    .find(element => element.dataset.tabId === tabID);
  button?.focus();
}

async function moveDatabaseTabFocus(offset: -1 | 1) {
  if (databaseTabs.value.length < 2) return;
  const currentIndex = Math.max(0, databaseTabs.value.findIndex(tab => tab.id === activeDatabaseTabID.value));
  const nextIndex = (currentIndex + offset + databaseTabs.value.length) % databaseTabs.value.length;
  const next = databaseTabs.value[nextIndex];
  await activateDatabaseTab(next);
  await focusRenderedTab(next.id);
}

async function moveTableTabFocus(offset: -1 | 1) {
  const targets = [
    { id: "objects", activate: showDatabaseObjects },
    ...visibleTableTabs.value.map(tab => ({ id: tab.id, activate: () => activateTab(tab) })),
  ];
  if (targets.length < 2) return;
  const currentIndex = Math.max(0, targets.findIndex(tab => tab.id === activeTabID.value));
  const nextIndex = (currentIndex + offset + targets.length) % targets.length;
  const next = targets[nextIndex];
  await next.activate();
  await focusRenderedTab(next.id);
}

async function showDatabaseObjects() {
  const tab = activeDatabaseTab.value;
  if (!tab) return;
  tab.activeTabID = "objects";
  activeTabID.value = "objects";
  await loadObjects({
    connection: tab.connection,
    session_id: tab.sessionID,
    database: tab.database,
    schema: tab.schema || undefined,
  });
}

async function closeDatabaseTab(id: string) {
  const index = databaseTabs.value.findIndex(tab => tab.id === id);
  if (index < 0) return;
  const pendingTableIDs = tabs.value.filter(tab => tableDatabaseTabID(tab) === id && (Object.keys(pendingChangesByTab[tab.id] || {}).length || pendingInsertRowsByTab[tab.id]?.length)).map(tab => tab.id);
  for (const tabID of pendingTableIDs) {
    if (!(await confirmDiscardPendingChanges(tabID, "关闭数据库"))) return;
  }
  const editorTab = tabs.value.find(tab => tab.id === rowEditorTabID.value);
  if (rowEditorOpen.value && editorTab && tableDatabaseTabID(editorTab) === id) {
    await requestCloseRowEditor(true);
  }
  databaseTabs.value.splice(index, 1);
  tabs.value = tabs.value.filter(tab => tableDatabaseTabID(tab) !== id);
  const next = databaseTabs.value[Math.min(index, databaseTabs.value.length - 1)];
  if (!next) {
    activeDatabaseTabID.value = "";
    activeTabID.value = "objects";
    objectList.value = undefined;
    saveMainState();
    return;
  }
  if (activeDatabaseTabID.value === id) await activateDatabaseTab(next);
  saveMainState();
}

async function openCreateTable() {
  try {
    const target = activeWorkspaceTarget.value;
    const sessionID = await ensureSession(target.connection, target.session_id, target.database);
    tableManagerMode.value = "create";
    tableManagerTable.value = undefined;
    tableManagerSessionID.value = sessionID;
    tableManagerDatabase.value = target.database;
    tableManagerSchema.value = target.schema || "";
    tableManagerConnection.value = target.connection;
    tableManagerOpen.value = true;
  } catch (reason) {
    ElMessage.error(errorMessage(reason));
  }
}

async function openCurrentSQLConsole() {
  if (!activeDatabaseTab.value) return;
  const target = activeWorkspaceTarget.value;
  try {
    await ensureSession(target.connection, target.session_id, target.database);
    sqlOpen.value = true;
  } catch (reason) {
    ElMessage.error(errorMessage(reason));
  }
}

async function openDropTable() {
  const tab = activeTableTab.value;
  if (!tab?.table) return;
  tableManagerMode.value = "drop";
  tableManagerTable.value = tab.table;
  tableManagerSessionID.value = tab.sessionID;
  tableManagerDatabase.value = tab.database;
  tableManagerSchema.value = tab.schema;
  tableManagerConnection.value = tab.connection;
  tableManagerOpen.value = true;
}

async function openSchemaEditor() {
  const tab = activeTableTab.value;
  if (!tab?.table) return;
  try {
    await ensureSession(tab.connection, tab.sessionID, tab.database);
    schemaOpen.value = true;
  } catch (reason) {
    ElMessage.error(errorMessage(reason));
  }
}

function afterSchemaChange() {
  const tab = activeTableTab.value;
  if (tab) {
    tab.table = undefined;
    tab.rows = undefined;
    void loadTable(tab);
  }
}

function afterTableChange(reason: "create" | "drop") {
  void loadObjects();
  if (reason === "drop") {
    const tab = activeTableTab.value;
    if (tab) closeTab(tab.id);
  }
}

async function openRowEditor(rowIndex?: number) {
  const tab = activeTableTab.value;
  if (!tab?.table || !tab.rows) return;
  if (rowIndex !== undefined && typeof rowTableData.value[rowIndex]?.__insertDraftID === "string") {
    ElMessage.info("新增草稿可直接双击单元格修改，保存时统一预览 SQL");
    return;
  }
  if (rowEditorOpen.value && !(await requestCloseRowEditor(true))) return;
  rowEditorTabID.value = tab.id;
  tab.selectedRowIndex = Math.max(0, rowIndex || 0);
  rowEditorMode.value = rowIndex === undefined ? "insert" : "update";
  rowEditorColumns.value = tab.table.columns.filter(column => !column.generated);
  rowEditorValues.value = {};
  rowEditorIncluded.value = {};
  rowEditorNulls.value = {};
  rowEditorKey.value = rowIndex === undefined ? {} : tab.rows.row_keys[rowIndex] || {};
  rowEditorVersion.value = rowIndex === undefined ? "" : tab.rows.row_versions[rowIndex] || "";
  const values = rowIndex === undefined ? [] : tab.rows.rows[rowIndex] || [];
  for (const column of rowEditorColumns.value) {
    const value = values[column.position - 1];
    rowEditorValues.value[column.name] = value === null || value === undefined ? "" : formatCell(value);
    rowEditorNulls.value[column.name] = value === null;
    rowEditorIncluded.value[column.name] = rowIndex === undefined
      ? !column.nullable && column.default === null && !column.auto_increment
      : false;
  }
  rowEditorInitialSnapshot.value = rowEditorSnapshot();
  rowEditorOpen.value = true;
}

function rowEditorSnapshot() {
  return JSON.stringify({
    values: rowEditorValues.value,
    included: rowEditorIncluded.value,
    nulls: rowEditorNulls.value,
  });
}

async function requestCloseRowEditor(confirmDirty = true) {
  if (!rowEditorOpen.value) return true;
  if (confirmDirty && rowEditorDirty.value) {
    try {
      await ElMessageBox.confirm("当前行修改尚未保存，确定放弃修改？", "放弃未保存修改", {
        type: "warning",
        confirmButtonText: "放弃修改",
        cancelButtonText: "继续编辑",
      });
    } catch {
      return false;
    }
  }
  rowEditorOpen.value = false;
  rowEditorTabID.value = "";
  rowEditorError.value = "";
  return true;
}

async function saveRow() {
  const tab = tabs.value.find(item => item.id === rowEditorTabID.value) || activeTableTab.value;
  if (!tab?.table) return;
  rowEditorError.value = "";
  const values: Record<string, unknown> = {};
  for (const column of rowEditorColumns.value) {
    if (!rowEditorIncluded.value[column.name] || (rowEditorMode.value === "update" && rowEditorKey.value[column.name] !== undefined)) continue;
    const value = rowEditorNulls.value[column.name] ? null : rowEditorValues.value[column.name] || "";
    values[column.name] = column.type_class === "json" && value !== null ? parseJSON(value, column.name) : column.type_class === "binary" && value !== null ? { kind: "binary", base64: value } : value;
  }
  if (rowEditorMode.value === "update" && !Object.keys(values).length) {
    rowEditorError.value = "请选择要修改的字段";
    return;
  }
  if (rowEditorMode.value === "update") {
    try {
      stagePendingRowValues(tab, tab.selectedRowIndex, values);
      rowEditorOpen.value = false;
      rowEditorTabID.value = "";
      ElMessage.info("修改已加入待保存队列，请点击“保存修改”确认 SQL");
    } catch (reason) {
      rowEditorError.value = errorMessage(reason);
    }
    return;
  }
  rowSaving.value = true;
  try {
    const table = tab.table;
    const payload: DatabaseRowMutationRequest = {
      object: { database: tab.database, schema: tab.schema, table: tab.object.name },
      expected_revision: table.revision,
      rows: [{ values }],
    };
    const preview = await tabRequest(tab, sessionID => databaseAPI<DatabaseRowMutationPreview>(`/api/databases/v1/sessions/${encodeURIComponent(sessionID)}/rows/insert/preview`, {
      method: "POST",
      body: databaseJSON(payload),
    }));
    payload.mutation_digest = preview.mutation_digest;
    mutationPreview.value = preview;
    mutationPreviewPayload.value = payload;
    mutationPreviewTabID.value = tab.id;
    mutationPreviewOperation.value = "insert";
    mutationPreviewError.value = "";
    mutationPreviewOpen.value = true;
  } catch (reason) {
    rowEditorError.value = errorMessage(reason);
  } finally {
    rowSaving.value = false;
  }
}

async function deleteRow(rowIndex: number) {
  const tab = activeTableTab.value;
  if (!tab?.table || !tab.rows) return;
  const dataRow = rowTableData.value[rowIndex];
  if (typeof dataRow?.__insertDraftID === "string") {
    pendingInsertRowsByTab[tab.id] = (pendingInsertRowsByTab[tab.id] || []).filter(item => item.id !== dataRow.__insertDraftID);
    if (!rowTableData.value.length) tab.selectedRowIndex = 0;
    else tab.selectedRowIndex = Math.min(tab.selectedRowIndex, rowTableData.value.length - 1);
    void nextTick(() => dataTableRef.value?.doLayout());
    return;
  }
  if (rowIndex >= tab.rows.rows.length) return;
  try {
    await ElMessageBox.confirm("删除后无法撤销，确认删除当前行？", "删除数据行", { type: "warning", confirmButtonText: "删除", cancelButtonText: "取消" });
    const sessionID = await ensureSession(tab.connection, tab.sessionID, tab.database);
    const table = tab.table;
    const rows = tab.rows;
    await databaseAPI<DatabaseRowMutationResult>(`/api/databases/v1/sessions/${encodeURIComponent(sessionID)}/rows/delete`, {
      method: "POST",
      body: databaseJSON({ object: { database: tab.database, schema: tab.schema, table: tab.object.name }, expected_revision: table.revision, rows: [{ key: rows.row_keys[rowIndex], expected_row_version: rows.row_versions[rowIndex] }] }),
    });
    ElMessage.success("数据行已删除");
    await loadRows(tab, tab.page);
  } catch (reason) {
    if (reason instanceof Error && reason.message.includes("cancel")) return;
    ElMessage.error(errorMessage(reason));
  }
}

function parseJSON(value: string, name: string) {
  try { return JSON.parse(value); }
  catch { throw new Error(`${name} 不是有效 JSON`); }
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

function objectIcon(icon: "table" | "view" | "function") {
  return icon;
}

function errorMessage(reason: unknown) {
  return reason instanceof ApiError ? reason.body.message : reason instanceof Error ? reason.message : "数据库操作失败";
}
</script>

<template>
  <section ref="workspaceRoot" class="db-main-workspace" :class="{ 'db-cell-selecting': Boolean(cellSelectionDrag) }">
    <header class="db-main-toolbar">
      <div class="db-main-breadcrumb"><Database :size="15" /><strong>{{ targetLabel }}</strong><span>{{ activeWorkspaceTarget.connection.db_host }}:{{ activeWorkspaceTarget.connection.db_port }}</span><em v-if="activeWorkspaceTarget.connection.read_write">可写</em><em v-else>只读</em></div>
      <div class="db-main-actions"><button type="button" title="刷新对象" aria-label="刷新对象" @click="refreshObjects"><RefreshCw :size="14" /></button><button type="button" title="新建表" :disabled="!activeDatabaseTab" @click="openCreateTable"><Plus :size="14" />新建表</button><button type="button" title="新建查询" :disabled="!activeDatabaseTab" @click="openCurrentSQLConsole"><TerminalSquare :size="14" />新建查询</button><button type="button" class="close" title="返回终端" @click="emit('close')"><ChevronLeft :size="14" /></button></div>
    </header>
    <nav class="db-main-tabs" role="tablist">
      <button v-for="tab in databaseTabs" :key="tab.id" type="button" role="tab" :data-tab-id="tab.id" :aria-selected="activeDatabaseTabID === tab.id" :tabindex="activeDatabaseTabID === tab.id ? 0 : -1" :class="{ active: activeDatabaseTabID === tab.id }" :title="`${tab.connection.name} / ${tab.database}`" @click="activateDatabaseTab(tab)" @keydown.left.prevent="moveDatabaseTabFocus(-1)" @keydown.right.prevent="moveDatabaseTabFocus(1)"><Database :size="14" />{{ tab.title }}<span class="db-tab-close" @click.stop="closeDatabaseTab(tab.id)"><X :size="12" /></span></button>
    </nav>
    <nav class="db-table-tabs" role="tablist" aria-label="当前数据库的表">
      <button type="button" role="tab" class="db-table-home" data-tab-id="objects" :aria-selected="activeTabID === 'objects'" :tabindex="activeTabID === 'objects' ? 0 : -1" :class="{ active: activeTabID === 'objects' }" :disabled="!activeDatabaseTab" @click="showDatabaseObjects" @keydown.left.prevent="moveTableTabFocus(-1)" @keydown.right.prevent="moveTableTabFocus(1)"><Table2 :size="13" />全部表</button>
      <button v-for="tab in visibleTableTabs" :key="tab.id" type="button" role="tab" :data-tab-id="tab.id" :aria-selected="activeTabID === tab.id" :tabindex="activeTabID === tab.id ? 0 : -1" :class="{ active: activeTabID === tab.id }" :title="`${tab.connection.name} / ${tab.database}${tab.schema ? `.${tab.schema}.` : ''}${tab.object.name}`" @click="activateTab(tab)" @keydown.left.prevent="moveTableTabFocus(-1)" @keydown.right.prevent="moveTableTabFocus(1)"><span>{{ tab.title }}</span><span v-if="(rowEditorOpen && rowEditorTabID === tab.id) || tabPendingRowCount(tab.id)" class="db-editor-dot" :title="tabPendingRowCount(tab.id) ? `${tabPendingRowCount(tab.id)} 行有未保存修改` : '正在编辑'" /><span class="db-tab-close" @click.stop="closeTab(tab.id)"><X :size="11" /></span></button>
    </nav>
    <main class="db-main-content">
      <div v-if="!activeDatabaseTab" class="db-page-state">从左侧双击数据库，在上方打开一个数据库工作区。</div>
      <section v-else-if="activeTabID === 'objects'" class="db-object-page">
        <div class="db-page-search">
          <Search :size="14" />
          <input ref="objectSearchInputRef" v-model="objectSearch" placeholder="搜索表、视图或例程" />
          <div class="db-object-type-filter" role="group" aria-label="对象类型筛选">
            <button type="button" :class="{ active: objectTypeFilter === 'all' }" @click="objectTypeFilter = 'all'">全部</button>
            <button type="button" :class="{ active: objectTypeFilter === 'table' }" @click="objectTypeFilter = 'table'">表</button>
            <button type="button" :class="{ active: objectTypeFilter === 'view' }" @click="objectTypeFilter = 'view'">视图</button>
            <button type="button" :class="{ active: objectTypeFilter === 'routine' }" @click="objectTypeFilter = 'routine'">函数与例程</button>
          </div>
        </div>
        <div class="db-grid-stage">
          <div v-if="objectError" class="db-inline-alert" role="alert"><span>{{ objectError }}</span><button type="button" @click="refreshObjects">重试</button></div>
          <el-table
            v-loading="objectLoading"
            element-loading-text="正在刷新对象"
            :data="objectRows"
            size="small"
            height="100%"
            border
            scrollbar-always-on
            highlight-current-row
            empty-text="当前数据库没有可显示的对象"
            :row-class-name="objectRowClassName"
            @row-click="selectObjectRow"
            @row-dblclick="openObjectFromRow"
            @row-contextmenu="openObjectContextMenu"
            @header-dragend="resizeObjectColumn"
          >
            <el-table-column label="名称" prop="name" column-key="name" :width="sharedGridWidth('objects', 'name', 300)" min-width="180"><template #header><DatabaseColumnHeader label="名称" :model-width="sharedGridWidth('objects', 'name', 300)" :min-width="180" @update:model-width="setSharedGridWidth('objects', 'name', $event)" /></template><template #default="scope"><span class="db-object-name"><Table2 v-if="scope.row.type === 'table'" :size="14" /><Eye v-else-if="scope.row.type === 'view' || scope.row.type === 'materialized_view'" :size="14" /><FunctionSquare v-else :size="14" />{{ scope.row.name }}</span></template></el-table-column>
            <el-table-column prop="group" label="类型" column-key="group" :width="sharedGridWidth('objects', 'group', 130)" min-width="90"><template #header><DatabaseColumnHeader label="类型" :model-width="sharedGridWidth('objects', 'group', 130)" :min-width="90" @update:model-width="setSharedGridWidth('objects', 'group', $event)" /></template></el-table-column>
            <el-table-column prop="schema" label="Schema" column-key="schema" :width="sharedGridWidth('objects', 'schema', 150)" min-width="100"><template #header><DatabaseColumnHeader label="Schema" :model-width="sharedGridWidth('objects', 'schema', 150)" :min-width="100" @update:model-width="setSharedGridWidth('objects', 'schema', $event)" /></template></el-table-column>
            <el-table-column label="估算行数" column-key="row_estimate" :width="sharedGridWidth('objects', 'row_estimate', 130)" min-width="100" align="right"><template #header><DatabaseColumnHeader label="估算行数" :model-width="sharedGridWidth('objects', 'row_estimate', 130)" :min-width="100" @update:model-width="setSharedGridWidth('objects', 'row_estimate', $event)" /></template><template #default="scope">{{ scope.row.row_estimate ? scope.row.row_estimate.toLocaleString() : "—" }}</template></el-table-column>
          </el-table>
        </div>
      </section>
      <section v-else-if="activeTableTab" class="db-table-page">
        <header class="db-table-heading">
          <div class="db-table-title"><strong>{{ activeTableTab.object.name }}</strong><span>{{ activeTabContextLabel }}</span></div>
          <nav class="db-section-tabs" role="tablist"><button type="button" role="tab" data-section-view="data" :aria-selected="activeTableTab.view === 'data'" :tabindex="activeTableTab.view === 'data' ? 0 : -1" :class="{ active: activeTableTab.view === 'data' }" @click="setView('data')" @keydown.left.prevent="moveSectionView(-1)" @keydown.right.prevent="moveSectionView(1)">数据</button><button type="button" role="tab" data-section-view="structure" :aria-selected="activeTableTab.view === 'structure'" :tabindex="activeTableTab.view === 'structure' ? 0 : -1" :class="{ active: activeTableTab.view === 'structure' }" @click="setView('structure')" @keydown.left.prevent="moveSectionView(-1)" @keydown.right.prevent="moveSectionView(1)">字段</button><button type="button" role="tab" data-section-view="indexes" :aria-selected="activeTableTab.view === 'indexes'" :tabindex="activeTableTab.view === 'indexes' ? 0 : -1" :class="{ active: activeTableTab.view === 'indexes' }" @click="setView('indexes')" @keydown.left.prevent="moveSectionView(-1)" @keydown.right.prevent="moveSectionView(1)">索引</button><button type="button" role="tab" data-section-view="foreign_keys" :aria-selected="activeTableTab.view === 'foreign_keys'" :tabindex="activeTableTab.view === 'foreign_keys' ? 0 : -1" :class="{ active: activeTableTab.view === 'foreign_keys' }" @click="setView('foreign_keys')" @keydown.left.prevent="moveSectionView(-1)" @keydown.right.prevent="moveSectionView(1)">外键</button></nav>
          <div class="db-table-actions"><button type="button" title="新增行" :disabled="!activeTableTab.table" @click="openRowEditor()"><Plus :size="14" />新增行</button><button type="button" title="修改结构" :disabled="!activeTableTab.table" @click="openSchemaEditor"><Pencil :size="14" />修改结构</button><button type="button" title="删除表" :disabled="!activeTableTab.table" @click="openDropTable"><Trash2 :size="14" />删除表</button></div>
        </header>
        <div v-if="activeTableTab.loading && !activeTableTab.table" class="db-page-state"><LoaderCircle :size="16" class="spin" />正在加载…</div>
        <div v-else-if="activeTableTab.error && !activeTableTab.table" class="db-page-state error">{{ activeTableTab.error }}<button type="button" @click="loadTable(activeTableTab)">重试</button></div>
        <template v-else-if="activeTableTab.table">
          <div v-if="activeTableTab.view === 'data'" class="db-data-page" :class="{ 'has-row-editor': rowEditorVisible }">
            <div class="db-data-toolbar">
              <select v-model="activeTableTab.searchColumn" aria-label="筛选字段"><option value="__all__">全列搜索</option><option v-for="column in activeTableTab.table.columns" :key="column.name" :value="column.name">{{ column.name }}</option></select>
              <input ref="dataSearchInputRef" v-model="activeTableTab.searchValue" placeholder="筛选值" @keydown.enter="loadRows(activeTableTab, 1)" />
              <button type="button" @click="loadRows(activeTableTab, 1)">筛选</button>
              <button type="button" @click="activeTableTab.searchValue = ''; loadRows(activeTableTab, 1)">重置</button>
              <button type="button" :class="{ 'has-badge': activeFilterCount }" @click="filterBuilderOpen = !filterBuilderOpen">筛选条件{{ activeFilterCount ? ` (${activeFilterCount})` : "" }}</button>
              <el-popover trigger="click" placement="bottom-start" :width="250" popper-class="db-column-picker-popper">
                <template #reference><button type="button">列</button></template>
                <div class="db-column-picker">
                  <header><strong>显示列</strong><button type="button" @click="showAllColumns">全部显示</button></header>
                  <div v-for="(column, index) in activeTableTab.rows?.columns || activeTableTab.table.columns" :key="column.name" class="db-column-picker-row">
                    <label><input type="checkbox" :checked="!activeTableTab.hiddenColumns.includes(column.name)" @change="toggleColumnVisibility(column.name)" /><span>{{ column.name }}</span><small>{{ column.data_type }}</small></label>
                    <div><button type="button" title="上移列" :disabled="index === 0" @click="moveColumn(column.name, -1)">↑</button><button type="button" title="下移列" :disabled="index === (activeTableTab.rows?.columns || activeTableTab.table.columns).length - 1" @click="moveColumn(column.name, 1)">↓</button><button type="button" :class="{ active: activeTableTab.pinnedColumns.includes(column.name) }" :title="activeTableTab.pinnedColumns.includes(column.name) ? '取消固定' : '固定到左侧'" @click="togglePinnedColumn(column.name)">钉</button></div>
                  </div>
                </div>
              </el-popover>
            </div>
            <section v-if="filterBuilderOpen" class="db-filter-builder" aria-label="高级筛选">
              <header><div><strong>高级筛选</strong><small>组间组合 <select v-model="activeTableTab.filterLogic" aria-label="筛选组合方式"><option value="and">AND（同时满足）</option><option value="or">OR（满足任一）</option></select></small></div><div class="db-filter-actions"><button type="button" :disabled="activeFilterCount >= 20" @click="addFilter()">添加条件</button><button type="button" :disabled="activeFilterCount >= 20" @click="addFilterGroup">添加分组</button></div></header>
              <div v-if="!activeTableTab.filterGroups.length" class="db-filter-empty">尚未添加筛选条件。</div>
              <section v-for="(group, groupIndex) in activeTableTab.filterGroups" :key="group.id" class="db-filter-group">
                <header><span>分组 {{ groupIndex + 1 }}</span><select v-model="group.logic" :aria-label="`分组 ${groupIndex + 1} 组合方式`"><option value="and">AND</option><option value="or">OR</option></select><button type="button" @click="addFilter(group.id)">添加条件</button><button type="button" title="删除分组" @click="removeFilterGroup(group.id)"><X :size="13" /></button></header>
                <div v-for="filter in group.filters" :key="filter.id" class="db-filter-row">
                  <select v-model="filter.column" aria-label="条件字段"><option v-for="column in activeTableTab.table.columns" :key="column.name" :value="column.name">{{ column.name }}</option></select>
                  <select v-model="filter.operator" aria-label="条件操作符"><option v-for="operator in filterOperators" :key="operator.value" :value="operator.value">{{ operator.label }}</option></select>
                  <select v-if="filterNeedsValue(filter) && filterInputKind(filter) === 'boolean'" v-model="filter.value" aria-label="条件值"><option value="true">true</option><option value="false">false</option></select>
                  <select v-else-if="filterNeedsValue(filter) && filterInputKind(filter) === 'select'" v-model="filter.value" aria-label="条件值"><option v-for="option in enumOptions(filterColumnFor(filter) || activeTableTab.table.columns[0])" :key="option" :value="option">{{ option }}</option></select>
                  <input v-else-if="filterNeedsValue(filter)" v-model="filter.value" :type="filterInputKind(filter)" :step="filterInputKind(filter) === 'number' ? 'any' : undefined" aria-label="条件值" placeholder="条件值" @keydown.enter="applyFilters" />
                  <span v-else class="db-filter-no-value">无需填写值</span>
                  <button type="button" title="删除条件" @click="removeFilter(filter.id)"><X :size="13" /></button>
                </div>
              </section>
              <footer><button type="button" @click="clearFilters">清空条件</button><button type="button" class="primary" @click="applyFilters">应用筛选</button></footer>
            </section>
            <div v-if="hasPendingChanges" class="db-pending-toolbar" role="status">
              <span><strong>{{ pendingRowCount }}</strong> 行 · <strong>{{ pendingFieldCount }}</strong> 个字段待保存</span>
              <div><button type="button" :disabled="mutationPreviewLoading" @click="cancelPendingChanges">取消修改</button><button type="button" class="primary" :disabled="mutationPreviewLoading" @click="previewPendingChanges"><LoaderCircle v-if="mutationPreviewLoading" :size="13" class="spin" />保存修改</button></div>
            </div>
            <div ref="dataGridFocusRef" class="db-grid-stage db-data-grid-focus" tabindex="0" role="region" :aria-label="`${activeTableTab.title} 数据表格，方向键移动，Shift 加方向键选择，Ctrl 或 Command 加 C 复制`">
              <div v-if="activeTableTab.error" class="db-inline-alert" role="alert"><span>{{ activeTableTab.error }}</span><button type="button" @click="loadRows(activeTableTab, activeTableTab.page)">重试</button></div>
              <el-table
                ref="dataTableRef"
                v-loading="activeTableTab.loading"
                element-loading-text="正在读取数据"
                :data="rowTableData"
                size="small"
                height="100%"
                border
                :fit="false"
                scrollbar-always-on
                highlight-current-row
                empty-text="当前页没有数据"
                :row-class-name="tableRowClassName"
                :cell-class-name="dataCellClassName"
                @row-click="selectTableRow"
                @row-dblclick="openRowEditorFromGrid"
                @row-contextmenu="openRowContextMenu"
                @cell-contextmenu="openCellContextMenu"
                @sort-change="changeSort"
                @header-dragend="resizeDataGridColumn"
              >
                <el-table-column v-for="column in dataColumns" :key="column.name" :prop="column.name" :label="column.name" :column-key="dataColumnStorageKey(column)" :width="dataColumnWidth(column)" min-width="110" :fixed="activeTableTab.pinnedColumns.includes(column.name) ? 'left' : undefined" sortable="custom"><template #header><DatabaseColumnHeader :label="column.name" :model-width="dataColumnWidth(column)" :min-width="110" @update:model-width="setDataColumnWidth(column, $event)" /></template><template #default="scope"><span v-if="cellEditor && cellEditor.tabID === activeTableTab.id && cellEditor.rowIndex === scope.row.__index && cellEditor.column.name === column.name" class="db-cell-inline-editor" @dblclick.stop><button type="button" class="db-cell-null" :class="{ active: cellEditor.isNull }" title="切换 NULL" @mousedown.prevent @click="cellEditor.isNull = !cellEditor.isNull">∅</button><select v-if="cellEditorKind(column) === 'boolean'" v-model="cellEditor.rawValue" :disabled="cellEditor.isNull" @blur="commitCellEdit" @keydown.enter.prevent="commitCellEdit" @keydown.esc.stop.prevent="cancelCellEdit"><option value="true">true</option><option value="false">false</option></select><select v-else-if="cellEditorKind(column) === 'select'" v-model="cellEditor.rawValue" :disabled="cellEditor.isNull" @blur="commitCellEdit" @keydown.enter.prevent="commitCellEdit" @keydown.esc.stop.prevent="cancelCellEdit"><option v-for="option in enumOptions(column)" :key="option" :value="option">{{ option }}</option></select><textarea v-else-if="cellEditorKind(column) === 'json'" v-model="cellEditor.rawValue" :disabled="cellEditor.isNull" rows="2" @keydown.ctrl.enter.prevent="commitCellEdit" @keydown.meta.enter.prevent="commitCellEdit" @keydown.esc.stop.prevent="cancelCellEdit" /><input v-else v-model="cellEditor.rawValue" :type="cellEditorKind(column)" :step="cellEditorKind(column) === 'number' && column.type_class !== 'integer' ? 'any' : cellEditorKind(column) === 'number' ? '1' : cellEditorKind(column) === 'date' || cellEditorKind(column) === 'time' || cellEditorKind(column) === 'datetime-local' ? '1' : undefined" :disabled="cellEditor.isNull" @blur="commitCellEdit" @keydown.enter.prevent="commitCellEdit" @keydown.esc.stop.prevent="cancelCellEdit" /></span><span v-else class="db-grid-cell-value" :class="{ 'db-grid-cell-pending': cellIsPending(scope.row, column) }" :data-row-index="scope.row.__index" :data-column-name="column.name" @pointerdown="beginCellSelection(scope.row, column, $event)" @pointerenter="extendCellSelection(scope.row, column, $event)" @click.stop="selectTableCell(scope.row, column, $event)" @dblclick.stop.prevent="startCellEdit(scope.row, column)" @contextmenu.stop.prevent="openDataCellContextMenuFromColumn(scope.row, column, $event)">{{ displayCellValue(scope.row, column) }}</span></template></el-table-column>
                <el-table-column label="操作" column-key="__actions" width="78" fixed="right"><template #default="scope"><button class="db-icon-action" type="button" title="编辑当前行" @click.stop="openRowEditor(scope.$index)"><Pencil :size="13" /></button><button class="db-icon-action danger" type="button" title="删除当前行" @click.stop="deleteRow(scope.$index)"><Trash2 :size="13" /></button></template></el-table-column>
              </el-table>
            </div>
            <section v-if="rowEditorVisible" class="db-row-editor-panel" role="region" :aria-label="rowEditorMode === 'insert' ? '新增数据行' : '编辑数据行'">
              <header>
                <div><strong>{{ rowEditorMode === "insert" ? "新增数据行" : "编辑数据行" }}</strong><span>{{ activeTableTab.schema ? `${activeTableTab.schema}.` : "" }}{{ activeTableTab.object.name }}</span></div>
                <button type="button" title="关闭行编辑器" @click="requestCloseRowEditor()"><X :size="14" /></button>
              </header>
              <div class="db-row-editor"><section v-for="column in rowEditorColumns" :key="column.name"><header><label><input v-model="rowEditorIncluded[column.name]" type="checkbox" />{{ column.name }}</label><small>{{ column.data_type }}</small></header><label v-if="column.nullable && rowEditorIncluded[column.name]"><input v-model="rowEditorNulls[column.name]" type="checkbox" />NULL</label><textarea v-if="column.type_class === 'json'" v-model="rowEditorValues[column.name]" :disabled="!rowEditorIncluded[column.name]" rows="2" /><input v-else v-model="rowEditorValues[column.name]" :disabled="!rowEditorIncluded[column.name]" /></section></div>
              <div v-if="rowEditorError" class="db-row-editor-error" role="alert">{{ rowEditorError }}</div>
              <footer><span>{{ rowEditorDirty ? "有未保存修改" : "尚未修改" }}</span><div><button type="button" :disabled="rowSaving" @click="requestCloseRowEditor()">取消</button><button type="button" class="primary" :disabled="rowSaving" @click="saveRow"><LoaderCircle v-if="rowSaving" :size="13" class="spin" />{{ rowEditorMode === "insert" ? "新增" : "保存修改" }}</button></div></footer>
            </section>
            <footer class="db-data-footer"><span>{{ activeTableTab.rows?.page.returned || 0 }} 行 · {{ activeTableTab.rows?.duration_ms || 0 }} ms</span><div><span>第 {{ activeTableTab.page }} 页</span><button type="button" :disabled="activeTableTab.page <= 1" @click="loadRows(activeTableTab, activeTableTab.page - 1)">上一页</button><button type="button" :disabled="!activeTableTab.rows?.page.has_more" @click="loadRows(activeTableTab, activeTableTab.page + 1)">下一页</button></div></footer>
          </div>
          <div v-else class="db-grid-stage db-grid-stage--section">
            <div v-if="activeTableTab.error" class="db-inline-alert" role="alert"><span>{{ activeTableTab.error }}</span><button type="button" @click="loadTable(activeTableTab)">重试</button></div>
            <el-table v-if="activeTableTab.view === 'structure'" :data="structureRows" size="small" height="100%" border scrollbar-always-on @header-dragend="resizeStructureColumn">
              <el-table-column prop="name" label="字段" column-key="name" :width="sharedGridWidth('structure', 'name', 180)" min-width="110"><template #header><DatabaseColumnHeader label="字段" :model-width="sharedGridWidth('structure', 'name', 180)" :min-width="110" @update:model-width="setSharedGridWidth('structure', 'name', $event)" /></template></el-table-column>
              <el-table-column prop="data_type" label="类型" column-key="data_type" :width="sharedGridWidth('structure', 'data_type', 170)" min-width="110"><template #header><DatabaseColumnHeader label="类型" :model-width="sharedGridWidth('structure', 'data_type', 170)" :min-width="110" @update:model-width="setSharedGridWidth('structure', 'data_type', $event)" /></template></el-table-column>
              <el-table-column label="允许空" column-key="nullable" :width="sharedGridWidth('structure', 'nullable', 90)" min-width="76"><template #header><DatabaseColumnHeader label="允许空" :model-width="sharedGridWidth('structure', 'nullable', 90)" :min-width="76" @update:model-width="setSharedGridWidth('structure', 'nullable', $event)" /></template><template #default="scope">{{ scope.row.nullable ? "是" : "否" }}</template></el-table-column>
              <el-table-column prop="default" label="默认值" column-key="default" :width="sharedGridWidth('structure', 'default', 180)" min-width="110"><template #header><DatabaseColumnHeader label="默认值" :model-width="sharedGridWidth('structure', 'default', 180)" :min-width="110" @update:model-width="setSharedGridWidth('structure', 'default', $event)" /></template></el-table-column>
              <el-table-column prop="comment" label="注释" column-key="comment" :width="sharedGridWidth('structure', 'comment', 220)" min-width="120"><template #header><DatabaseColumnHeader label="注释" :model-width="sharedGridWidth('structure', 'comment', 220)" :min-width="120" @update:model-width="setSharedGridWidth('structure', 'comment', $event)" /></template></el-table-column>
            </el-table>
            <el-table v-else-if="activeTableTab.view === 'indexes'" :data="indexRows" size="small" height="100%" border scrollbar-always-on @header-dragend="resizeIndexColumn">
              <el-table-column prop="name" label="索引" column-key="name" :width="sharedGridWidth('indexes', 'name', 200)" min-width="120"><template #header><DatabaseColumnHeader label="索引" :model-width="sharedGridWidth('indexes', 'name', 200)" :min-width="120" @update:model-width="setSharedGridWidth('indexes', 'name', $event)" /></template></el-table-column>
              <el-table-column prop="columns_text" label="字段" column-key="columns" :width="sharedGridWidth('indexes', 'columns', 260)" min-width="140"><template #header><DatabaseColumnHeader label="字段" :model-width="sharedGridWidth('indexes', 'columns', 260)" :min-width="140" @update:model-width="setSharedGridWidth('indexes', 'columns', $event)" /></template></el-table-column>
              <el-table-column prop="kind" label="属性" column-key="kind" :width="sharedGridWidth('indexes', 'kind', 130)" min-width="90"><template #header><DatabaseColumnHeader label="属性" :model-width="sharedGridWidth('indexes', 'kind', 130)" :min-width="90" @update:model-width="setSharedGridWidth('indexes', 'kind', $event)" /></template></el-table-column>
            </el-table>
            <el-table v-else :data="foreignKeyRows" size="small" height="100%" border scrollbar-always-on @header-dragend="resizeForeignKeyColumn">
              <el-table-column prop="name" label="外键" column-key="name" :width="sharedGridWidth('foreign_keys', 'name', 200)" min-width="120"><template #header><DatabaseColumnHeader label="外键" :model-width="sharedGridWidth('foreign_keys', 'name', 200)" :min-width="120" @update:model-width="setSharedGridWidth('foreign_keys', 'name', $event)" /></template></el-table-column>
              <el-table-column prop="columns_text" label="本地字段" column-key="columns" :width="sharedGridWidth('foreign_keys', 'columns', 190)" min-width="120"><template #header><DatabaseColumnHeader label="本地字段" :model-width="sharedGridWidth('foreign_keys', 'columns', 190)" :min-width="120" @update:model-width="setSharedGridWidth('foreign_keys', 'columns', $event)" /></template></el-table-column>
              <el-table-column prop="reference_text" label="引用" column-key="reference" :width="sharedGridWidth('foreign_keys', 'reference', 260)" min-width="160"><template #header><DatabaseColumnHeader label="引用" :model-width="sharedGridWidth('foreign_keys', 'reference', 260)" :min-width="160" @update:model-width="setSharedGridWidth('foreign_keys', 'reference', $event)" /></template></el-table-column>
              <el-table-column prop="action_text" label="删除/更新" column-key="actions" :width="sharedGridWidth('foreign_keys', 'actions', 170)" min-width="120"><template #header><DatabaseColumnHeader label="删除/更新" :model-width="sharedGridWidth('foreign_keys', 'actions', 170)" :min-width="120" @update:model-width="setSharedGridWidth('foreign_keys', 'actions', $event)" /></template></el-table-column>
            </el-table>
          </div>
        </template>
      </section>
    </main>
    <footer class="db-main-status"><span>{{ activeWorkspaceTarget.connection.driver === "mysql" ? "MySQL / MariaDB" : "PostgreSQL" }}</span><span>Session {{ currentSessionID.slice(0, 8) }}</span><span>{{ activeTabID === "objects" ? `${objectList?.items.length || 0} 个对象` : activeTableTab?.table ? `${activeTableTab.table.columns.length} 列` : "" }}</span><span>{{ hasPendingChanges ? `${pendingRowCount} 行 ${pendingFieldCount} 个字段有未保存修改` : rowEditorVisible ? (rowEditorDirty ? "有未保存修改" : "编辑中") : "无未保存修改" }}</span><span>{{ databaseTabs.length }} 个数据库 · {{ visibleTableTabs.length }} 个表标签</span><span>连接安全</span></footer>

    <DatabaseDesignerDialog v-if="activeTableTab?.table" v-model="schemaOpen" :session-id="activeTableTab.sessionID" :driver="activeTableTab.connection.driver" :database="activeTableTab.database" :schema="activeTableTab.schema" mode="alter" :table="activeTableTab.table" @applied="afterSchemaChange" />
    <DatabaseDesignerDialog v-if="tableManagerConnection" v-model="tableManagerOpen" :session-id="tableManagerSessionID" :driver="tableManagerConnection.driver" :database="tableManagerDatabase" :schema="tableManagerSchema" :mode="tableManagerMode" :table="tableManagerTable" @applied="afterTableChange(tableManagerMode)" />
    <SqlConsoleDialog v-model="sqlOpen" :session-id="currentSessionID" :database="activeWorkspaceTarget.database" :driver="activeWorkspaceTarget.connection.driver" :read-only="!activeWorkspaceTarget.connection.read_write" @executed="refreshObjects" />

    <el-dialog v-model="mutationPreviewOpen" title="确认执行 SQL" width="min(860px, calc(100vw - 24px))" append-to-body class="db-sql-preview-dialog">
      <div class="db-sql-preview-summary"><strong>{{ mutationPreview?.row_count || 0 }} 行 · {{ mutationPreview?.field_count || 0 }} 个字段</strong><span>表版本 {{ mutationPreview?.table_revision.slice(0, 16) }}…</span></div>
      <div class="db-sql-preview-list"><article v-for="statement in mutationPreview?.statements || []" :key="statement.index"><header>SQL {{ statement.index + 1 }}</header><pre>{{ statement.sql }}</pre></article></div>
      <div v-if="mutationPreviewError" class="db-row-editor-error" role="alert">{{ mutationPreviewError }}</div>
      <template #footer><button type="button" class="db-dialog-button" :disabled="mutationSaving" @click="mutationPreviewOpen = false">取消</button><button type="button" class="db-dialog-button primary" :disabled="mutationSaving" @click="applyPendingChanges"><LoaderCircle v-if="mutationSaving" :size="13" class="spin" />确认执行</button></template>
    </el-dialog>

    <Teleport to="body">
      <div v-if="gridContextMenu" class="db-grid-context-menu" role="menu" aria-label="表格操作" :style="{ left: `${gridContextMenu.x}px`, top: `${gridContextMenu.y}px` }" @pointerdown.stop>
        <template v-if="gridContextMenu.kind === 'object'">
          <button type="button" role="menuitem" @click="runGridContextAction('open')"><Table2 :size="14" />打开</button>
          <button v-if="gridContextMenu.object.type === 'table'" type="button" role="menuitem" @click="runGridContextAction('structure')"><Pencil :size="14" />查看结构</button>
          <button type="button" role="menuitem" @click="runGridContextAction('copy')"><Copy :size="14" />复制名称</button>
          <button type="button" role="menuitem" @click="runGridContextAction('copy-full')"><Copy :size="14" />复制完整名称</button>
          <button type="button" role="menuitem" @click="runGridContextAction('refresh')"><RefreshCw :size="14" />刷新对象</button>
        </template>
        <template v-else-if="gridContextMenu.kind === 'row'">
          <button type="button" role="menuitem" @click="runGridContextAction('edit')"><Pencil :size="14" />编辑当前行</button>
          <button type="button" role="menuitem" @click="runGridContextAction('copy-row-json')"><Copy :size="14" />复制整行为 JSON</button>
          <button type="button" role="menuitem" @click="runGridContextAction('insert')"><Plus :size="14" />插入新行</button>
          <button type="button" role="menuitem" class="danger" @click="runGridContextAction('delete')"><Trash2 :size="14" />删除当前行</button>
        </template>
        <template v-else>
          <button type="button" role="menuitem" @click="runGridContextAction('copy-value')"><Copy :size="14" />复制值</button>
          <button type="button" role="menuitem" @click="runGridContextAction('copy-column')"><Copy :size="14" />复制字段名</button>
          <button type="button" role="menuitem" @click="runGridContextAction('filter-value')"><Search :size="14" />按该值筛选</button>
          <button type="button" role="menuitem" @click="runGridContextAction('view-value')"><Eye :size="14" />查看完整内容</button>
          <button v-if="gridContextMenu.column.nullable && activeWorkspaceTarget.connection.read_write" type="button" role="menuitem" @click="runGridContextAction('set-null')"><Pencil :size="14" />设为 NULL</button>
        </template>
      </div>
    </Teleport>

  </section>
</template>

<style scoped>
.db-main-workspace { --db-grid-line: color-mix(in srgb, var(--line) 82%, var(--text-muted)); --db-grid-header: color-mix(in srgb, var(--surface-2) 84%, var(--surface)); position: absolute; inset: 0; z-index: 50; display: grid; grid-template-rows: 48px 38px 32px minmax(0,1fr) 30px; background: var(--surface); color: var(--text); }
.db-main-workspace button:focus-visible, .db-main-workspace [role="tab"]:focus-visible { outline: 2px solid color-mix(in srgb, var(--accent) 70%, transparent); outline-offset: -2px; }
.db-main-toolbar { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 0 10px; border-bottom: 1px solid var(--line); background: var(--surface-2); }
.db-main-breadcrumb { display: flex; align-items: center; gap: 7px; min-width: 0; }
.db-main-breadcrumb strong { overflow: hidden; color: var(--text); font-size: 15px; font-weight: 680; text-overflow: ellipsis; white-space: nowrap; }
.db-main-breadcrumb span { color: var(--text-soft); font-size: 12px; }
.db-main-breadcrumb em { padding: 2px 6px; border: 1px solid var(--line); border-radius: 4px; color: var(--text-soft); font-size: 11px; font-style: normal; }
.db-main-actions { display: flex; gap: 5px; }
.db-main-actions button, .db-table-heading button, .db-data-toolbar button, .db-data-footer button, .db-icon-action, .db-dialog-button { display: inline-flex; align-items: center; gap: 5px; min-height: 31px; padding: 0 10px; border: 1px solid var(--line); border-radius: 3px; background: var(--surface); color: var(--text); cursor: pointer; font: inherit; font-size: 12.5px; }
.db-main-actions button.close { margin-left: 5px; }
.db-main-tabs { display: flex; align-items: end; gap: 3px; overflow: auto hidden; padding: 3px 7px 0; border-bottom: 1px solid var(--line); background: var(--surface); }
.db-main-tabs button { display: flex; align-items: center; gap: 6px; height: 34px; padding: 0 11px; border: 1px solid transparent; border-bottom: 0; border-radius: 4px 4px 0 0; background: transparent; color: var(--text-muted); cursor: pointer; font: inherit; font-size: 13px; font-weight: 620; white-space: nowrap; }
.db-main-tabs button.active { border-color: var(--line); background: var(--surface-2); color: var(--text); }
.db-table-tabs { display: flex; align-items: center; gap: 2px; min-width: 0; overflow: auto hidden; padding: 2px 7px; border-bottom: 1px solid var(--line); background: var(--surface-2); }
.db-table-tabs button { display: flex; align-items: center; gap: 5px; height: 26px; padding: 0 9px; border: 1px solid transparent; border-radius: 2px; background: transparent; color: var(--text-muted); cursor: pointer; font: inherit; font-size: 12px; white-space: nowrap; }
.db-table-tabs button:hover { background: var(--surface); color: var(--text); }
.db-table-tabs button.active { border-color: var(--line); background: var(--surface); color: var(--text); }
.db-table-tabs button:disabled { cursor: default; opacity: .5; }
.db-table-tabs .db-table-home { flex: 0 0 auto; color: var(--text-soft); font-weight: 620; }
.db-tab-close { display: grid; place-items: center; margin-left: 3px; padding: 2px; border-radius: 3px; }
.db-tab-close:hover { background: color-mix(in srgb, var(--danger) 16%, transparent); color: var(--danger); }
.db-editor-dot { width: 6px; height: 6px; margin-left: 2px; border-radius: 50%; background: var(--accent); box-shadow: 0 0 0 2px color-mix(in srgb, var(--accent) 18%, transparent); }
.db-main-content { min-height: 0; overflow: hidden; }
.db-object-page, .db-table-page { display: grid; grid-template-rows: auto minmax(0,1fr); height: 100%; }
.db-object-page { padding: 0; }
.db-page-search { display: flex; align-items: center; gap: 8px; margin: 0; padding: 7px 10px; border: 0; border-bottom: 1px solid var(--line); border-radius: 0; background: var(--surface-2); color: var(--text-muted); }
.db-page-search input { min-width: 0; flex: 1; border: 0; outline: 0; background: transparent; color: var(--text); font: inherit; font-size: 13px; }
.db-object-type-filter { display: flex; flex: 0 0 auto; gap: 1px; border: 1px solid var(--line); background: var(--line); }
.db-object-type-filter button { min-height: 26px; padding: 0 10px; border: 0; background: var(--surface); color: var(--text-muted); cursor: pointer; font: inherit; font-size: 12px; }
.db-object-type-filter button:hover { color: var(--text); }
.db-object-type-filter button.active { background: var(--accent-surface); color: var(--accent-strong); font-weight: 650; }
.db-object-name { display: flex; align-items: center; gap: 6px; }
.db-grid-cell-value { display: block; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.db-grid-cell-pending { margin: 0 -5px; padding: 1px 5px; border-radius: 2px; background: color-mix(in srgb, #dfb864 16%, transparent); box-shadow: inset 2px 0 0 #dfb864; }
.db-cell-inline-editor { display: flex; min-width: 120px; align-items: center; gap: 3px; }
.db-cell-inline-editor input, .db-cell-inline-editor select, .db-cell-inline-editor textarea { min-width: 0; width: 100%; height: 27px; box-sizing: border-box; padding: 0 5px; border: 1px solid var(--accent); border-radius: 1px; outline: 0; background: var(--surface); color: var(--text); font: inherit; font-size: 12.5px; }
.db-cell-inline-editor textarea { position: absolute; z-index: 8; top: 3px; left: 24px; width: min(360px, calc(100vw - 32px)); min-height: 76px; height: auto; resize: both; padding: 6px; box-shadow: 0 8px 24px rgba(0,0,0,.3); }
.db-cell-null { flex: 0 0 22px; width: 22px; height: 25px; padding: 0; border: 1px solid var(--line); border-radius: 1px; background: var(--surface-2); color: var(--text-muted); cursor: pointer; font: inherit; }
.db-cell-null.active { border-color: var(--accent); background: var(--accent-surface); color: var(--accent-strong); }
.db-grid-stage { display: grid; grid-template-rows: auto minmax(0,1fr); width: 100%; height: 100%; min-width: 0; min-height: 0; flex: 1 1 auto; overflow: hidden; }
.db-data-grid-focus:focus-visible { outline: 2px solid color-mix(in srgb, var(--accent) 72%, transparent); outline-offset: -2px; }
.db-grid-stage--section { grid-template-rows: auto minmax(0,1fr); }
.db-grid-stage > :deep(.el-table) { grid-row: 2; height: 100% !important; min-height: 0; }
.db-grid-stage :deep(.el-table__inner-wrapper) { height: 100% !important; min-height: 0; }
.db-grid-stage :deep(.el-table__body-wrapper) { min-height: 0; flex: 1 1 auto; }
.db-inline-alert { display: flex; align-items: center; justify-content: space-between; gap: 10px; min-height: 34px; padding: 5px 10px; border-bottom: 1px solid color-mix(in srgb, var(--danger) 42%, var(--line)); background: color-mix(in srgb, var(--danger) 9%, var(--surface)); color: var(--danger); font-size: 12.5px; }
.db-inline-alert span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.db-inline-alert button { min-height: 26px; padding: 0 9px; border: 1px solid currentColor; border-radius: 2px; background: transparent; color: inherit; cursor: pointer; font: inherit; }
.db-page-state { display: flex; min-height: 160px; align-items: center; justify-content: center; gap: 8px; color: var(--text-muted); font-size: 13px; }
.db-page-state.error { color: var(--danger); }
.db-table-page { grid-template-rows: 48px minmax(0,1fr); }
.db-table-heading { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding: 0 9px; border-bottom: 1px solid var(--line); background: var(--surface); }
.db-table-title { display: grid; min-width: 150px; flex: 0 1 260px; gap: 0; }
.db-table-actions { display: flex; flex: 0 0 auto; align-items: center; gap: 5px; }
.db-table-heading strong { font-size: 15px; font-weight: 680; }
.db-table-heading span { color: var(--text-soft); font-size: 12px; }
.db-section-tabs { display: flex; min-width: 0; flex: 1; align-self: stretch; gap: 1px; border-left: 1px solid var(--line); }
.db-section-tabs button { position: relative; padding: 0 13px; border: 0; background: transparent; color: var(--text-muted); cursor: pointer; font: inherit; font-size: 13px; }
.db-section-tabs button.active { color: var(--text); }
.db-section-tabs button.active::after { position: absolute; right: 10px; bottom: 0; left: 10px; height: 2px; background: var(--accent); content: ""; }
.db-data-page { display: flex; height: 100%; min-height: 0; flex-direction: column; }
.db-data-toolbar { display: flex; align-items: center; gap: 7px; padding: 5px 9px; border-bottom: 1px solid var(--line); background: var(--surface); }
.db-data-toolbar select, .db-data-toolbar input { height: 31px; border: 1px solid var(--line); border-radius: 2px; background: var(--surface-2); color: var(--text); font: inherit; font-size: 12.5px; }
.db-data-toolbar input { min-width: 160px; flex: 1; max-width: 340px; padding: 0 9px; }
.db-pending-toolbar { display: flex; flex: 0 0 34px; align-items: center; justify-content: space-between; gap: 12px; padding: 0 9px; border-bottom: 1px solid color-mix(in srgb, #dfb864 44%, var(--line)); background: color-mix(in srgb, #dfb864 9%, var(--surface)); color: var(--text-soft); font-size: 12px; }
.db-pending-toolbar > div { display: flex; gap: 6px; }
.db-pending-toolbar button { min-height: 26px; padding: 0 10px; border: 1px solid var(--line); border-radius: 2px; background: var(--surface); color: var(--text); cursor: pointer; font: inherit; font-size: 12px; }
.db-pending-toolbar button.primary { border-color: var(--accent-border); background: var(--accent-surface); color: var(--accent-strong); }
.db-pending-toolbar button:disabled { cursor: wait; opacity: .55; }
.db-column-picker { display: grid; gap: 2px; }
.db-column-picker > header { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 2px 3px 7px; border-bottom: 1px solid var(--line); }
.db-column-picker > header button { min-height: 24px; padding: 0 7px; border: 1px solid var(--line); border-radius: 2px; background: var(--surface-2); color: var(--text-muted); cursor: pointer; font: inherit; font-size: 11.5px; }
.db-column-picker-row { display: grid; grid-template-columns: minmax(0,1fr) auto; align-items: center; gap: 4px; border-bottom: 1px solid color-mix(in srgb, var(--line) 65%, transparent); }
.db-column-picker-row > label { display: grid; grid-template-columns: 18px minmax(0,1fr) auto; align-items: center; gap: 5px; min-height: 31px; padding: 2px 4px; color: var(--text); font-size: 12.5px; }
.db-column-picker-row > label:hover { background: var(--surface-2); }
.db-column-picker-row > div { display: flex; gap: 1px; padding-right: 3px; }
.db-column-picker-row > div button { width: 23px; height: 23px; padding: 0; border: 1px solid transparent; border-radius: 2px; background: transparent; color: var(--text-muted); cursor: pointer; font: inherit; font-size: 11px; }
.db-column-picker-row > div button:hover:not(:disabled) { border-color: var(--line); background: var(--surface-2); color: var(--text); }
.db-column-picker-row > div button.active { border-color: var(--accent-border); background: var(--accent-surface); color: var(--accent-strong); }
.db-column-picker-row > div button:disabled { cursor: default; opacity: .3; }
.db-column-picker label span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.db-column-picker label small { color: var(--text-muted); font-size: 11px; }
.db-filter-builder { display: grid; flex: 0 0 auto; gap: 8px; padding: 9px 10px; border-bottom: 1px solid var(--line); background: var(--surface-2); }
.db-filter-builder > header, .db-filter-builder > footer { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.db-filter-builder > header > div { display: grid; gap: 1px; }
.db-filter-builder > header > .db-filter-actions { display: flex; flex-direction: row; gap: 5px; }
.db-filter-builder > header small { color: var(--text-muted); font-size: 11.5px; }
.db-filter-builder > header small select { height: 26px; margin-left: 4px; padding: 0 6px; border: 1px solid var(--line); border-radius: 2px; background: var(--surface); color: var(--text); font: inherit; font-size: 11.5px; }
.db-filter-builder button { min-height: 26px; padding: 0 8px; border: 1px solid var(--line); border-radius: 2px; background: var(--surface-2); color: var(--text); cursor: pointer; font: inherit; font-size: 12px; }
.db-filter-builder button.primary { border-color: var(--accent-border); background: var(--accent-surface); color: var(--accent-strong); }
.db-filter-builder button:disabled { cursor: default; opacity: .45; }
.db-filter-builder > footer { justify-content: flex-end; padding-top: 7px; border-top: 1px solid var(--line); }
.db-filter-group { display: grid; gap: 6px; padding: 7px; border: 1px solid var(--line); border-radius: 3px; background: color-mix(in srgb, var(--surface) 72%, var(--surface-2)); }
.db-filter-group > header { display: flex; align-items: center; gap: 6px; }
.db-filter-group > header > span { margin-right: auto; color: var(--text-soft); font-size: 12px; font-weight: 650; }
.db-filter-group > header select { height: 27px; padding: 0 7px; border: 1px solid var(--line); border-radius: 2px; background: var(--surface); color: var(--text); font: inherit; font-size: 12px; }
.db-filter-row { display: grid; grid-template-columns: minmax(110px,.8fr) minmax(105px,.7fr) minmax(130px,1fr) 28px; gap: 5px; align-items: center; }
.db-filter-row select, .db-filter-row input { min-width: 0; height: 29px; padding: 0 7px; border: 1px solid var(--line); border-radius: 1px; background: var(--surface); color: var(--text); font: inherit; font-size: 12px; }
.db-filter-row > button { width: 28px; min-height: 28px; padding: 0; color: var(--danger); }
.db-filter-no-value, .db-filter-empty { color: var(--text-muted); font-size: 12px; }
.db-filter-no-value { display: flex; height: 29px; align-items: center; padding: 0 7px; border: 1px dashed var(--line); }
.db-filter-empty { padding: 16px 8px; text-align: center; }
.db-data-footer, .db-main-status { display: flex; align-items: center; justify-content: space-between; gap: 8px; padding: 0 10px; border-top: 1px solid var(--line); background: var(--surface-2); color: var(--text-soft); font-size: 12px; }
.db-data-footer { flex: 0 0 32px; }
.db-data-footer > div { display: flex; align-items: center; gap: 5px; }
.db-icon-action { min-height: 22px; padding: 0 4px; border: 0; }
.db-icon-action.danger { color: var(--danger); }
.db-main-status { justify-content: flex-start; border-top: 1px solid var(--line); }
.db-main-status span + span { padding-left: 8px; border-left: 1px solid var(--line); }
.db-row-editor-panel { display: grid; flex: 0 0 min(220px, 30vh); grid-template-rows: 34px minmax(0,1fr) auto 34px; min-width: 0; min-height: 160px; border-top: 1px solid var(--db-grid-line); background: var(--surface-2); }
.db-row-editor-panel > header { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 0 9px; border-bottom: 1px solid var(--line); }
.db-row-editor-panel > header > div { display: flex; min-width: 0; align-items: baseline; gap: 8px; }
.db-row-editor-panel > header strong { font-size: 13px; }
.db-row-editor-panel > header span { color: var(--text-muted); font-size: 12px; }
.db-row-editor-panel > header button { display: grid; width: 24px; height: 24px; place-items: center; padding: 0; border: 0; border-radius: 2px; background: transparent; color: var(--text-muted); cursor: pointer; }
.db-row-editor-panel > header button:hover { background: var(--surface); color: var(--text); }
.db-row-editor-panel > footer { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 0 9px; border-top: 1px solid var(--line); background: var(--surface); color: var(--text-muted); font-size: 12px; }
.db-row-editor-panel > footer > div { display: flex; gap: 6px; }
.db-row-editor-panel > footer button { min-height: 26px; padding: 0 10px; border: 1px solid var(--line); border-radius: 2px; background: var(--surface-2); color: var(--text); cursor: pointer; font: inherit; font-size: 12px; }
.db-row-editor-panel > footer button.primary { border-color: var(--accent-border); background: var(--accent-surface); color: var(--accent-strong); }
.db-row-editor-panel > footer button:disabled { cursor: wait; opacity: .55; }
.db-row-editor-error { padding: 5px 9px; border-top: 1px solid color-mix(in srgb, var(--danger) 40%, var(--line)); color: var(--danger); font-size: 12px; }
.db-row-editor { display: grid; grid-template-columns: repeat(3,minmax(210px,1fr)); align-content: start; gap: 1px; min-height: 0; overflow: auto; padding: 1px; background: var(--line); }
.db-row-editor section { display: grid; align-content: start; gap: 5px; min-width: 0; padding: 7px 8px; border: 0; border-radius: 0; background: var(--surface); }
.db-row-editor header { display: flex; justify-content: space-between; gap: 6px; font-size: 13px; }
.db-row-editor header small { color: var(--text-muted); }
.db-row-editor input:not([type="checkbox"]), .db-row-editor textarea { width: 100%; box-sizing: border-box; padding: 7px 9px; border: 1px solid var(--line); border-radius: 5px; background: var(--surface); color: var(--text); font: inherit; font-size: 13px; }
.db-row-editor input:disabled { opacity: .45; }
.db-dialog-button.primary { border-color: var(--accent-border); background: var(--accent-surface); color: var(--accent-strong); }
.db-sql-preview-summary { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-bottom: 9px; padding: 8px 10px; border: 1px solid var(--line); background: var(--surface-2); }
.db-sql-preview-summary span { color: var(--text-muted); font-size: 12px; }
.db-sql-preview-list { display: grid; gap: 8px; max-height: min(58vh, 560px); overflow: auto; }
.db-sql-preview-list article { border: 1px solid var(--line); background: var(--surface); }
.db-sql-preview-list article header { padding: 6px 9px; border-bottom: 1px solid var(--line); background: var(--surface-2); color: var(--text-muted); font-size: 11.5px; }
.db-sql-preview-list pre { margin: 0; padding: 10px; overflow: auto; color: var(--text); font: 12.5px/1.6 ui-monospace, SFMono-Regular, Menlo, monospace; white-space: pre-wrap; }
:deep(.el-table) { --el-table-border-color: var(--db-grid-line); --el-table-header-bg-color: var(--db-grid-header); --el-table-row-hover-bg-color: color-mix(in srgb, var(--accent) 8%, var(--surface)); --el-table-current-row-bg-color: color-mix(in srgb, var(--accent) 12%, var(--surface)); border-radius: 0; background: var(--surface); color: var(--text); font-size: 13px; }
:deep(.el-table::before), :deep(.el-table::after) { display: none; }
:deep(.el-table th.el-table__cell) { position: relative; height: 38px; border-right: 1px solid var(--db-grid-line) !important; border-bottom: 1px solid var(--db-grid-line) !important; background: var(--db-grid-header); color: var(--text-soft); font-size: 12.5px; font-weight: 700; }
:deep(.el-table td.el-table__cell) { height: 34px; padding: 0; border-right: 1px solid var(--db-grid-line) !important; border-bottom: 1px solid color-mix(in srgb, var(--db-grid-line) 72%, transparent) !important; background-clip: padding-box; }
:deep(.el-table .cell) { min-width: 0; padding: 0 9px; line-height: 1.45; text-overflow: ellipsis; }
:deep(.el-table th.el-table__cell .cell) { display: flex; align-items: center; overflow: visible; }
:deep(.el-table th.el-table__cell .caret-wrapper) { position: static; flex: 0 0 12px; height: 22px; margin-left: 3px; }
:deep(.el-table__body tr.db-grid-current-row > td.el-table__cell) { background: color-mix(in srgb, var(--accent) 13%, var(--surface)) !important; color: var(--text); }
:deep(.el-table__body tr.db-grid-insert-draft-row > td.el-table__cell) { background: color-mix(in srgb, #72c99d 7%, var(--surface)); }
:deep(.el-table__body tr.db-grid-insert-draft-row > td.el-table__cell:first-child) { box-shadow: inset 2px 0 0 #72c99d; }
:deep(.el-table__body tr.db-grid-current-row > td.el-table__cell:first-child) { box-shadow: inset 2px 0 0 var(--accent); }
:deep(.el-table__body td.db-grid-cell-selected) { background: color-mix(in srgb, var(--accent) 10%, var(--surface)) !important; }
:deep(.el-table__body td.db-grid-cell-selected.db-grid-cell-active) { position: relative; box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--accent) 76%, var(--line)) !important; }
.db-cell-selecting, .db-cell-selecting .db-grid-cell-value { cursor: cell; user-select: none; }
:deep(.el-table th.el-table__cell:hover)::after { position: absolute; top: 6px; right: -2px; bottom: 6px; width: 3px; border-radius: 1px; background: var(--accent); content: ""; opacity: .55; }
:deep(.el-table__fixed-right), :deep(.el-table__fixed) { box-shadow: 0 0 0 1px var(--db-grid-line); }
:deep(.el-scrollbar__bar.is-horizontal) { z-index: 6; right: 1px; bottom: 1px; left: 1px; height: 13px; border-top: 1px solid var(--db-grid-line); background: color-mix(in srgb, var(--surface-2) 92%, var(--surface)); opacity: .96; }
:deep(.el-scrollbar__bar.is-horizontal .el-scrollbar__thumb) { min-width: 48px; background: color-mix(in srgb, var(--text-muted) 72%, transparent); opacity: .95; }
:deep(.el-loading-mask) { background: color-mix(in srgb, var(--surface) 76%, transparent); backdrop-filter: blur(1px); }
.db-grid-context-menu { position: fixed; z-index: 5200; display: grid; min-width: 214px; padding: 4px; border: 1px solid var(--line); border-radius: 4px; background: var(--surface); box-shadow: 0 12px 34px rgba(0, 0, 0, .34); }
.db-grid-context-menu button { display: flex; align-items: center; gap: 8px; min-height: 30px; padding: 0 9px; border: 0; border-radius: 2px; background: transparent; color: var(--text); cursor: pointer; font: inherit; font-size: 12.5px; text-align: left; }
.db-grid-context-menu button:hover { background: var(--surface-2); }
.db-grid-context-menu button.danger { color: var(--danger); }
.spin { animation: db-spin .85s linear infinite; }
@keyframes db-spin { to { transform: rotate(360deg); } }
@media (max-width: 980px) {
  .db-main-breadcrumb > span, .db-main-breadcrumb > em { display: none; }
  .db-main-actions button, .db-table-actions button { width: 31px; justify-content: center; padding: 0; font-size: 0; }
  .db-main-actions button svg, .db-table-actions button svg { display: block; }
  .db-table-heading { display: grid; grid-template-columns: minmax(96px, auto) minmax(220px, 1fr) auto; gap: 5px; }
  .db-table-title span { display: none; }
  .db-section-tabs button { padding: 0 9px; font-size: 12px; }
  .db-data-toolbar { flex-wrap: wrap; }
  .db-data-toolbar input { min-width: 120px; max-width: none; }
}
@media (max-width: 760px) { .db-main-actions button { padding: 0 5px; font-size: 0; } .db-main-actions button svg { display: block; } .db-row-editor { grid-template-columns: 1fr; } }
@media (prefers-reduced-motion: reduce) { .spin { animation: none; } }
</style>
