<script setup lang="ts">
import { computed, nextTick, reactive, ref, watch } from "vue";
import { CirclePlus, Copy, GripVertical, LoaderCircle, Pencil, Trash2 } from "@lucide/vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { ApiError } from "../../api";
import { databaseAPI, databaseJSON } from "./api";
import DatabaseDesignerTabs from "./DatabaseDesignerTabs.vue";
import type {
  ColumnDefinition,
  DatabaseColumnInfo,
  DatabaseDriver,
  DatabaseTableInfo,
  ForeignKeyDefinition,
  IndexDefinition,
  SchemaApplyResult,
  SchemaOperation,
  SchemaPreview,
} from "./types";

const props = defineProps<{
  modelValue: boolean;
  sessionId: string;
  driver: DatabaseDriver;
  database: string;
  schema?: string;
  mode: "create" | "alter" | "drop";
  table?: DatabaseTableInfo;
}>();
const emit = defineEmits<{
  "update:modelValue": [boolean];
  applied: [];
}>();

type DesignerPane = "columns" | "indexes" | "foreign_keys" | "options" | "sql";
type DraftColumn = ColumnDefinition & {
  key: string;
  originalName?: string;
  original?: ColumnDefinition;
  generated?: boolean;
};
type DraftIndex = IndexDefinition & {
  key: string;
  originalName?: string;
  original?: IndexDefinition;
  primary?: boolean;
};
type DraftForeignKey = ForeignKeyDefinition & {
  key: string;
  originalName?: string;
  original?: ForeignKeyDefinition;
};

const activePane = ref<DesignerPane>("columns");
const tableName = ref("");
const columns = ref<DraftColumn[]>([]);
const indexes = ref<DraftIndex[]>([]);
const foreignKeys = ref<DraftForeignKey[]>([]);
const tableOptions = reactive({ engine: "", charset: "", collation: "", comment: "" });
const columnEditorOpen = ref(false);
const editingColumnKey = ref<string>();
const indexEditorOpen = ref(false);
const editingIndexKey = ref<string>();
const foreignKeyEditorOpen = ref(false);
const editingForeignKeyKey = ref<string>();
const draggingColumnKey = ref<string>();
const dragOverColumnKey = ref<string>();
const preview = ref<SchemaPreview>();
const previewing = ref(false);
const applying = ref(false);
const applyResult = ref<SchemaApplyResult>();
const error = ref("");
const destructiveConfirmed = ref(false);
let sequence = 0;

const columnForm = reactive({
  name: "",
  dataType: "varchar(255)",
  charset: "",
  collation: "",
  nullable: true,
  defaultSet: false,
  defaultValue: "",
  autoIncrement: false,
  primaryKey: false,
  comment: "",
});
const indexForm = reactive({ name: "", columns: "", unique: false, method: "" });
const foreignKeyForm = reactive({
  name: "",
  columns: "",
  referencedSchema: "",
  referencedTable: "",
  referencedColumns: "",
  onDelete: "NO ACTION",
  onUpdate: "NO ACTION",
});

const tableRef = computed(() => props.table);
const dialogTitle = computed(() => props.mode === "create"
  ? `创建表 · ${props.database}`
  : props.mode === "alter"
    ? `修改结构 · ${props.table?.table || ""}`
    : `删除表 · ${props.table?.table || tableName.value}`);
const object = computed(() => ({
  database: props.database || props.table?.database || "",
  schema: props.schema ?? props.table?.schema ?? "",
  table: props.mode === "create" ? tableName.value.trim() : props.table?.table || "",
}));
const destructive = computed(() => preview.value?.requires_destructive_confirmation === true);
const canReorderColumns = computed(() => props.mode === "create" || (props.mode === "alter" && props.driver === "mysql" && !columns.value.some(column => column.generated)));
const draftDirty = computed(() => props.mode === "create"
  ? Boolean(tableName.value.trim() || columns.value.length || indexes.value.length || foreignKeys.value.length || Object.values(tableOptions).some(Boolean))
  : props.mode === "alter" && pendingOperations.value.length > 0);

function nextKey(prefix: string) {
  return `${prefix}-${Date.now()}-${++sequence}`;
}

function columnFromInfo(column: DatabaseColumnInfo): DraftColumn {
  return {
    key: nextKey("column"),
    originalName: column.name,
    generated: column.generated,
    name: column.name,
    data_type: column.data_type,
    charset: column.charset || "",
    collation: column.collation || "",
    nullable: column.nullable,
    default_set: column.default !== null,
    default: column.default,
    auto_increment: column.auto_increment,
    primary_key: column.primary_key,
    comment: column.comment || "",
  };
}

function indexFromInfo(index: DatabaseTableInfo["indexes"][number]): DraftIndex {
  return { key: nextKey("index"), originalName: index.name, primary: index.primary, name: index.name, columns: [...index.columns], unique: index.unique, method: (index.method || "").toLowerCase() };
}

function foreignKeyFromInfo(foreignKey: DatabaseTableInfo["foreign_keys"][number]): DraftForeignKey {
  return {
    key: nextKey("fk"),
    originalName: foreignKey.name,
    name: foreignKey.name,
    columns: [...foreignKey.columns],
    referenced_database: props.driver === "postgres" ? undefined : props.database,
    referenced_schema: foreignKey.referenced_schema,
    referenced_table: foreignKey.referenced_table,
    referenced_columns: [...foreignKey.referenced_columns],
    on_update: foreignKey.on_update || "NO ACTION",
    on_delete: foreignKey.on_delete || "NO ACTION",
  };
}

function resetDraft() {
  const table = props.table;
  tableName.value = props.mode === "create" ? "" : table?.table || "";
  columns.value = table ? [...table.columns].sort((a, b) => a.position - b.position).map(columnFromInfo) : [];
  indexes.value = table ? table.indexes.map(indexFromInfo) : [];
  foreignKeys.value = table ? table.foreign_keys.map(foreignKeyFromInfo) : [];
  Object.assign(tableOptions, {
    engine: table?.options?.engine || "",
    charset: table?.options?.charset || "",
    collation: table?.options?.collation || "",
    comment: table?.options?.comment || "",
  });
  for (const column of columns.value) {
    column.original = columnDefinition(column);
  }
  for (const index of indexes.value) index.original = indexDefinition(index);
  for (const foreignKey of foreignKeys.value) foreignKey.original = foreignKeyDefinition(foreignKey);
  activePane.value = "columns";
  preview.value = undefined;
  applyResult.value = undefined;
  destructiveConfirmed.value = false;
  error.value = "";
  columnEditorOpen.value = false;
  indexEditorOpen.value = false;
  foreignKeyEditorOpen.value = false;
  editingColumnKey.value = undefined;
  editingIndexKey.value = undefined;
  editingForeignKeyKey.value = undefined;
}

watch([() => props.modelValue, () => props.table], ([open]) => {
  if (open) resetDraft();
});

watch([columns, indexes, foreignKeys, tableOptions, tableName], () => {
  if (!preview.value) return;
  preview.value = undefined;
  destructiveConfirmed.value = false;
  applyResult.value = undefined;
  error.value = "";
}, { deep: true });

const designerTabs = computed<Array<{ value: DesignerPane; label: string; count?: number }>>(() => [
  { value: "columns", label: "字段", count: columns.value.length },
  { value: "indexes", label: "索引", count: indexes.value.length },
  { value: "foreign_keys", label: "外键", count: foreignKeys.value.length },
  { value: "options", label: "选项" },
  { value: "sql", label: props.mode === "alter" ? "待提交与 SQL" : "SQL 预览", count: props.mode === "alter" ? pendingOperations.value.length : undefined },
]);

function columnDefinition(column: DraftColumn): ColumnDefinition {
  return {
    name: column.name.trim(),
    data_type: column.data_type.trim(),
    charset: column.charset?.trim() || undefined,
    collation: column.collation?.trim() || undefined,
    nullable: column.nullable,
    default_set: column.default_set,
    default: column.default_set ? column.default : null,
    auto_increment: column.auto_increment,
    primary_key: column.primary_key,
    comment: column.comment?.trim() || "",
  };
}

function indexDefinition(index: DraftIndex): IndexDefinition {
  return { name: index.name.trim(), columns: index.columns.map(value => value.trim()).filter(Boolean), unique: index.unique, method: (index.method || "").toLowerCase() };
}

function foreignKeyDefinition(foreignKey: DraftForeignKey): ForeignKeyDefinition {
  return {
    name: foreignKey.name.trim(),
    columns: foreignKey.columns.map(value => value.trim()).filter(Boolean),
    referenced_database: foreignKey.referenced_database,
    referenced_schema: foreignKey.referenced_schema?.trim() || undefined,
    referenced_table: foreignKey.referenced_table.trim(),
    referenced_columns: foreignKey.referenced_columns.map(value => value.trim()).filter(Boolean),
    on_update: foreignKey.on_update || "NO ACTION",
    on_delete: foreignKey.on_delete || "NO ACTION",
  };
}

function tableOptionsDefinition() {
  return {
    engine: tableOptions.engine.trim(),
    charset: tableOptions.charset.trim(),
    collation: tableOptions.collation.trim(),
    comment: tableOptions.comment.trim(),
  };
}

function sameArray(left: string[], right: string[]) {
  return left.length === right.length && left.every((value, index) => value === right[index]);
}

function sameColumn(left: ColumnDefinition, right: ColumnDefinition) {
  return left.name === right.name &&
    left.data_type.toLowerCase() === right.data_type.toLowerCase() &&
    (left.charset || "") === (right.charset || "") &&
    (left.collation || "") === (right.collation || "") &&
    left.nullable === right.nullable &&
    left.default_set === right.default_set &&
    (left.default ?? null) === (right.default ?? null) &&
    left.auto_increment === right.auto_increment &&
    Boolean(left.primary_key) === Boolean(right.primary_key) &&
    (left.comment || "") === (right.comment || "");
}

function sameIndex(left: IndexDefinition, right: IndexDefinition) {
  return left.name === right.name && left.unique === right.unique && (left.method || "") === (right.method || "") && sameArray(left.columns, right.columns);
}

function sameForeignKey(left: ForeignKeyDefinition, right: ForeignKeyDefinition) {
  return left.name === right.name && sameArray(left.columns, right.columns) && left.referenced_table === right.referenced_table &&
    sameArray(left.referenced_columns, right.referenced_columns) && (left.referenced_schema || "") === (right.referenced_schema || "") &&
    (left.on_delete || "NO ACTION") === (right.on_delete || "NO ACTION") && (left.on_update || "NO ACTION") === (right.on_update || "NO ACTION");
}

function columnOtherChanges(local: DraftColumn, original: ColumnDefinition) {
  const current = columnDefinition(local);
  return current.data_type.toLowerCase() !== original.data_type.toLowerCase() ||
    (current.charset || "") !== (original.charset || "") || (current.collation || "") !== (original.collation || "") ||
    current.nullable !== original.nullable || current.default_set !== original.default_set ||
    (current.default ?? null) !== (original.default ?? null) || current.auto_increment !== original.auto_increment ||
    Boolean(current.primary_key) !== Boolean(original.primary_key) || (current.comment || "") !== (original.comment || "");
}

function desiredPositionForColumn(index: number) {
  if (props.driver !== "mysql") return undefined;
  if (index === 0) return "first";
  const previous = columns.value[index - 1];
  return previous?.originalName ? `after:${previous.originalName}` : "last";
}

const pendingOperations = computed<SchemaOperation[]>(() => {
  if (props.mode === "drop") return [{ kind: "drop_table" }];
  if (props.mode === "create") {
    return [{
      kind: "create_table",
      columns: columns.value.map(columnDefinition),
      indexes: indexes.value.filter(index => !index.primary).map(indexDefinition),
      foreign_keys: foreignKeys.value.map(foreignKeyDefinition),
      ...(Object.values(tableOptionsDefinition()).some(Boolean) ? { table_options: tableOptionsDefinition() } : {}),
    }];
  }
  const table = props.table;
  if (!table) return [];
  const operations: SchemaOperation[] = [];
  const originalForeignKeys = new Map(table.foreign_keys.map(item => [item.name, item]));
  const originalIndexes = new Map(table.indexes.map(item => [item.name, item]));
  const originalColumns = new Map(table.columns.map(item => [item.name, item]));
  const currentOptions = tableOptionsDefinition();
  const originalOptions = {
    engine: table.options?.engine || "",
    charset: table.options?.charset || "",
    collation: table.options?.collation || "",
    comment: table.options?.comment || "",
  };

  for (const item of foreignKeys.value) {
    const original = item.originalName ? originalForeignKeys.get(item.originalName) : undefined;
    if (!original || item.name !== original.name || !sameForeignKey(foreignKeyDefinition(item), { ...original, on_delete: original.on_delete || "NO ACTION", on_update: original.on_update || "NO ACTION" } as ForeignKeyDefinition)) {
      if (original) operations.push({ kind: "drop_foreign_key", name: original.name });
    }
  }
  for (const original of table.foreign_keys) {
    if (!foreignKeys.value.some(item => item.originalName === original.name)) operations.push({ kind: "drop_foreign_key", name: original.name });
  }
  for (const item of indexes.value) {
    if (item.primary) continue;
    const original = item.originalName ? originalIndexes.get(item.originalName) : undefined;
    if (original && (item.name !== original.name || !sameIndex(indexDefinition(item), { name: original.name, columns: original.columns, unique: original.unique, method: original.method || "" }))) {
      operations.push({ kind: "drop_index", name: original.name });
    }
  }
  for (const original of table.indexes) {
    if (original.primary) continue;
    if (!indexes.value.some(item => item.originalName === original.name)) operations.push({ kind: "drop_index", name: original.name });
  }
  for (const original of table.columns) {
    if (!columns.value.some(column => column.originalName === original.name)) operations.push({ kind: "drop_column", name: original.name });
  }
  columns.value.forEach((column, index) => {
    const original = column.originalName ? originalColumns.get(column.originalName) : undefined;
    if (!original) {
      operations.push({ kind: "add_column", column: columnDefinition(column), position: desiredPositionForColumn(index) });
      return;
    }
    if (column.name !== original.name) {
      operations.push({ kind: "rename_column", name: original.name, new_name: column.name });
      return;
    }
    const originalDefinition = column.original || {
      ...columnDefinition(column), name: original.name, data_type: original.data_type, charset: original.charset || "", collation: original.collation || "", nullable: original.nullable,
      default_set: original.default !== null, default: original.default, auto_increment: original.auto_increment,
      primary_key: original.primary_key, comment: original.comment || "",
    };
    const originalIndex = table.columns.findIndex(item => item.name === original.name);
    const originalPrevious = originalIndex > 0 ? table.columns[originalIndex - 1].name : "";
    const desiredPrevious = index > 0 ? columns.value[index - 1]?.originalName || "" : "";
    const positionChanged = props.driver === "mysql" && (index === 0 ? originalIndex !== 0 : desiredPrevious !== originalPrevious);
    if (!sameColumn(columnDefinition(column), originalDefinition) || positionChanged) {
      operations.push({ kind: "alter_column", column: columnDefinition(column), position: positionChanged ? desiredPositionForColumn(index) : undefined });
    }
  });
  for (const item of indexes.value) {
    if (item.primary) continue;
    const original = item.originalName ? originalIndexes.get(item.originalName) : undefined;
    if (!original || item.name !== original.name || !sameIndex(indexDefinition(item), { name: original.name, columns: original.columns, unique: original.unique, method: original.method || "" })) {
      operations.push({ kind: "create_index", index: indexDefinition(item) });
    }
  }
  for (const item of foreignKeys.value) {
    const original = item.originalName ? originalForeignKeys.get(item.originalName) : undefined;
    if (!original || item.name !== original.name || !sameForeignKey(foreignKeyDefinition(item), { ...original, on_delete: original.on_delete || "NO ACTION", on_update: original.on_update || "NO ACTION" } as ForeignKeyDefinition)) {
      operations.push({ kind: "add_foreign_key", foreign_key: foreignKeyDefinition(item) });
    }
  }
  if (Object.entries(currentOptions).some(([key, value]) => value !== originalOptions[key as keyof typeof originalOptions])) {
    operations.push({ kind: "alter_table_options", table_options: currentOptions });
  }
  return operations;
});

const validationIssues = computed(() => {
  const issues: string[] = [];
  if (props.mode === "create" && !tableName.value.trim()) issues.push("请输入表名");
  if (props.mode !== "drop" && !columns.value.length) issues.push("至少需要一个字段");
  const names = new Set<string>();
  for (const column of columns.value) {
    const name = column.name.trim();
    if (!name) issues.push("字段名不能为空");
    if (names.has(name)) issues.push(`字段名 ${name} 重复`);
    names.add(name);
    if (props.mode === "alter" && column.originalName && column.name !== column.originalName) {
      if (column.original && columnOtherChanges(column, column.original)) issues.push(`字段 ${column.originalName} 重命名时不能同时修改其他属性`);
      const finalIndex = columns.value.findIndex(item => item.key === column.key);
      const originalColumns = props.table?.columns || [];
      const originalIndex = originalColumns.findIndex(item => item.name === column.originalName);
      const desiredPrevious = finalIndex > 0 ? columns.value[finalIndex - 1]?.originalName || "" : "";
      const originalPrevious = originalIndex > 0 ? originalColumns[originalIndex - 1].name : "";
      if (finalIndex !== originalIndex || desiredPrevious !== originalPrevious) issues.push(`字段 ${column.originalName} 重命名时不能同时调整顺序`);
    }
  }
  const indexNames = new Set<string>();
  for (const index of indexes.value) {
    if (indexNames.has(index.name)) issues.push(`索引名 ${index.name} 重复`);
    indexNames.add(index.name);
    for (const name of index.columns) if (!names.has(name)) issues.push(`索引字段 ${name} 不存在`);
  }
  const foreignKeyNames = new Set<string>();
  for (const foreignKey of foreignKeys.value) {
    if (foreignKeyNames.has(foreignKey.name)) issues.push(`外键名 ${foreignKey.name} 重复`);
    foreignKeyNames.add(foreignKey.name);
    if (foreignKey.columns.length !== foreignKey.referenced_columns.length || !foreignKey.columns.length) issues.push(`外键 ${foreignKey.name} 的本地字段和引用字段数量不一致`);
    for (const name of foreignKey.columns) if (!names.has(name)) issues.push(`外键本地字段 ${name} 不存在`);
  }
  return [...new Set(issues)];
});

function operationLabel(operation: SchemaOperation) {
  switch (operation.kind) {
    case "create_table": return `创建表 ${object.value.table}`;
    case "drop_table": return `删除表 ${object.value.table}`;
    case "add_column": return `新增字段 ${operation.column?.name}`;
    case "alter_column": return `修改字段 ${operation.column?.name}`;
    case "rename_column": return `重命名字段 ${operation.name} → ${operation.new_name}`;
    case "drop_column": return `删除字段 ${operation.name}`;
    case "create_index": return `创建索引 ${operation.index?.name}`;
    case "drop_index": return `删除索引 ${operation.name}`;
    case "add_foreign_key": return `创建外键 ${operation.foreign_key?.name}`;
    case "drop_foreign_key": return `删除外键 ${operation.name}`;
    case "alter_table_options": return "修改表选项";
    default: return operation.kind;
  }
}

function resetColumnForm() {
  Object.assign(columnForm, { name: "", dataType: "varchar(255)", charset: "", collation: "", nullable: true, defaultSet: false, defaultValue: "", autoIncrement: false, primaryKey: false, comment: "" });
}

function addColumn() {
  editingColumnKey.value = undefined;
  resetColumnForm();
  columnEditorOpen.value = true;
}

function editColumn(column: DraftColumn) {
  if (column.generated) return ElMessage.warning("生成列暂不支持通过该表单修改");
  editingColumnKey.value = column.key;
  Object.assign(columnForm, {
    name: column.name,
    dataType: column.data_type,
    charset: column.charset || "",
    collation: column.collation || "",
    nullable: column.nullable,
    defaultSet: column.default_set,
    defaultValue: column.default || "",
    autoIncrement: column.auto_increment,
    primaryKey: Boolean(column.primary_key),
    comment: column.comment || "",
  });
  columnEditorOpen.value = true;
}

function saveColumn() {
  const name = columnForm.name.trim();
  const dataType = columnForm.dataType.trim();
  if (!name || !dataType) {
    error.value = "字段名和类型不能为空";
    return;
  }
  if (columns.value.some(column => column.key !== editingColumnKey.value && column.name === name)) {
    error.value = "字段名重复";
    return;
  }
  const editing = columns.value.find(column => column.key === editingColumnKey.value);
  const definition = columnDefinition({
    key: editing?.key || nextKey("column"), originalName: editing?.originalName, original: editing?.original, generated: editing?.generated,
    name, data_type: dataType, charset: columnForm.charset, collation: columnForm.collation, nullable: columnForm.nullable, default_set: columnForm.defaultSet,
    default: columnForm.defaultSet ? columnForm.defaultValue : null, auto_increment: columnForm.autoIncrement,
    primary_key: columnForm.primaryKey, comment: columnForm.comment,
  });
  if (editing?.original && name !== editing.originalName && columnOtherChanges({ ...definition, key: editing.key, originalName: editing.originalName, original: editing.original } as DraftColumn, editing.original)) {
    error.value = "重命名字段时不能同时修改类型、可空、默认值或其他属性";
    return;
  }
  const next: DraftColumn = {
    ...definition,
    key: editing?.key || nextKey("column"),
    originalName: editing?.originalName,
    original: editing?.original,
    generated: editing?.generated,
  };
  const index = columns.value.findIndex(column => column.key === editingColumnKey.value);
  if (index >= 0) columns.value.splice(index, 1, next);
  else columns.value.push(next);
  columnEditorOpen.value = false;
  error.value = "";
}

async function removeColumn(column: DraftColumn, index: number) {
  if (column.originalName) {
    try {
      await ElMessageBox.confirm(`删除字段 ${column.originalName}？执行前仍会展示 DDL 并再次确认。`, "删除字段", { type: "warning", confirmButtonText: "加入修改", cancelButtonText: "取消" });
    } catch { return; }
  }
  columns.value.splice(index, 1);
}

function copyColumn(column: DraftColumn, index: number) {
  let suffix = 1;
  let name = `${column.name}_copy`;
  const names = new Set(columns.value.map(item => item.name));
  while (names.has(name)) name = `${column.name}_copy${++suffix}`;
  columns.value.splice(index + 1, 0, {
    ...columnDefinition(column), key: nextKey("column"), name, primary_key: false, auto_increment: false,
  });
}

function reorderColumn(sourceKey: string, targetKey: string) {
  if (!canReorderColumns.value || sourceKey === targetKey) return;
  const source = columns.value.findIndex(column => column.key === sourceKey);
  const target = columns.value.findIndex(column => column.key === targetKey);
  if (source < 0 || target < 0) return;
  const next = [...columns.value];
  const [moved] = next.splice(source, 1);
  next.splice(target, 0, moved);
  columns.value = next;
}

function moveColumn(index: number, direction: -1 | 1) {
  if (!canReorderColumns.value) return;
  const target = index + direction;
  if (target < 0 || target >= columns.value.length) return;
  const next = [...columns.value];
  [next[index], next[target]] = [next[target], next[index]];
  columns.value = next;
}

function startColumnDrag(key: string, event: DragEvent) {
  if (!canReorderColumns.value) return;
  draggingColumnKey.value = key;
  event.dataTransfer?.setData("text/plain", key);
}

function dropColumnAt(key: string, event: DragEvent) {
  event.preventDefault();
  const source = draggingColumnKey.value;
  draggingColumnKey.value = undefined;
  dragOverColumnKey.value = undefined;
  if (source) reorderColumn(source, key);
}

function finishColumnDrag() {
  draggingColumnKey.value = undefined;
  dragOverColumnKey.value = undefined;
}

function resetIndexForm() {
  Object.assign(indexForm, { name: "", columns: "", unique: false, method: "" });
}

function addIndex() {
  editingIndexKey.value = undefined;
  resetIndexForm();
  indexEditorOpen.value = true;
}

function saveIndex() {
  const name = indexForm.name.trim();
  const indexColumns = indexForm.columns.split(/[,，]/).map(value => value.trim()).filter(Boolean);
  if (!name || !indexColumns.length) {
    error.value = "请输入索引名称和字段";
    return;
  }
  if (indexes.value.some(index => index.key !== editingIndexKey.value && index.name === name)) {
    error.value = "索引名称重复";
    return;
  }
  for (const columnName of indexColumns) {
    if (!columns.value.some(column => column.name === columnName)) {
      error.value = `索引字段 ${columnName} 不存在`;
      return;
    }
  }
  const editing = indexes.value.find(index => index.key === editingIndexKey.value);
  const method = indexForm.method.trim().toLowerCase();
  if (indexForm.unique && (method === "fulltext" || method === "spatial")) {
    error.value = "FULLTEXT 或 SPATIAL 索引不能设为唯一索引";
    return;
  }
  const next: DraftIndex = { key: editing?.key || nextKey("index"), originalName: editing?.originalName, original: editing?.original, primary: editing?.primary, name, columns: indexColumns, unique: indexForm.unique, method };
  const index = indexes.value.findIndex(item => item.key === editingIndexKey.value);
  if (index >= 0) indexes.value.splice(index, 1, next);
  else indexes.value.push(next);
  indexEditorOpen.value = false;
  error.value = "";
}

async function removeIndex(index: DraftIndex, position: number) {
  if (index.primary) {
    error.value = "主键索引不能通过该入口删除";
    return;
  }
  if (index.originalName) {
    try {
      await ElMessageBox.confirm(`删除索引 ${index.originalName}？`, "删除索引", { type: "warning", confirmButtonText: "加入修改", cancelButtonText: "取消" });
    } catch { return; }
  }
  indexes.value.splice(position, 1);
}

function resetForeignKeyForm() {
  Object.assign(foreignKeyForm, { name: "", columns: "", referencedSchema: props.schema || "", referencedTable: "", referencedColumns: "", onDelete: "NO ACTION", onUpdate: "NO ACTION" });
}

function addForeignKey() {
  editingForeignKeyKey.value = undefined;
  resetForeignKeyForm();
  foreignKeyEditorOpen.value = true;
}

function saveForeignKey() {
  const localColumns = foreignKeyForm.columns.split(/[,，]/).map(value => value.trim()).filter(Boolean);
  const referencedColumns = foreignKeyForm.referencedColumns.split(/[,，]/).map(value => value.trim()).filter(Boolean);
  const name = foreignKeyForm.name.trim();
  if (!name || !foreignKeyForm.referencedTable.trim() || !localColumns.length || localColumns.length !== referencedColumns.length) {
    error.value = "请输入外键名称、被引用表，以及数量一致的本地字段和引用字段";
    return;
  }
  if (foreignKeys.value.some(foreignKey => foreignKey.key !== editingForeignKeyKey.value && foreignKey.name === name)) {
    error.value = "外键名称重复";
    return;
  }
  const editing = foreignKeys.value.find(foreignKey => foreignKey.key === editingForeignKeyKey.value);
  const next: DraftForeignKey = {
    key: editing?.key || nextKey("fk"), originalName: editing?.originalName, original: editing?.original,
    name, columns: localColumns,
    referenced_database: props.driver === "postgres" ? undefined : props.database,
    referenced_schema: props.driver === "postgres" ? foreignKeyForm.referencedSchema.trim() || props.schema || "" : undefined,
    referenced_table: foreignKeyForm.referencedTable.trim(), referenced_columns: referencedColumns,
    on_delete: foreignKeyForm.onDelete, on_update: foreignKeyForm.onUpdate,
  };
  const index = foreignKeys.value.findIndex(foreignKey => foreignKey.key === editingForeignKeyKey.value);
  if (index >= 0) foreignKeys.value.splice(index, 1, next);
  else foreignKeys.value.push(next);
  foreignKeyEditorOpen.value = false;
  error.value = "";
}

async function removeForeignKey(foreignKey: DraftForeignKey, position: number) {
  if (foreignKey.originalName) {
    try {
      await ElMessageBox.confirm(`删除外键 ${foreignKey.originalName}？`, "删除外键", { type: "warning", confirmButtonText: "加入修改", cancelButtonText: "取消" });
    } catch { return; }
  }
  foreignKeys.value.splice(position, 1);
}

async function previewDDL() {
  if (previewing.value) return;
  if (!pendingOperations.value.length) {
    error.value = "尚未检测到结构变化";
    return;
  }
  if (validationIssues.value.length) {
    error.value = validationIssues.value[0];
    return;
  }
  previewing.value = true;
  error.value = "";
  applyResult.value = undefined;
  try {
    preview.value = await databaseAPI<SchemaPreview>(`/api/databases/v1/sessions/${encodeURIComponent(props.sessionId)}/schema/preview`, {
      method: "POST",
      body: databaseJSON({
        object: object.value,
        expected_revision: props.mode === "create" ? "" : props.table?.revision || "",
        operations: pendingOperations.value,
      }),
    });
    activePane.value = "sql";
  } catch (reason) {
    error.value = errorMessage(reason);
  } finally {
    previewing.value = false;
  }
}

async function applyDDL() {
  if (!preview.value || applying.value) return;
  if (destructive.value && !destructiveConfirmed.value) {
    error.value = "请确认已了解危险结构修改的影响";
    return;
  }
  applying.value = true;
  error.value = "";
  try {
    applyResult.value = await databaseAPI<SchemaApplyResult>(`/api/databases/v1/sessions/${encodeURIComponent(props.sessionId)}/schema/apply`, {
      method: "POST",
      body: databaseJSON({ preview_id: preview.value.preview_id, change_digest: preview.value.change_digest, confirm_destructive: destructiveConfirmed.value }),
    });
    if (applyResult.value.status === "success") {
      ElMessage.success(props.mode === "create" ? "数据表已创建" : props.mode === "alter" ? "表结构已更新" : "数据表已删除");
      emit("applied");
      emit("update:modelValue", false);
    } else {
      ElMessage.error(applyResult.value.error || "表结构操作未完全成功");
      emit("applied");
    }
  } catch (reason) {
    error.value = errorMessage(reason);
  } finally {
    applying.value = false;
  }
}

function errorMessage(reason: unknown) {
  return reason instanceof ApiError ? reason.body.message : reason instanceof Error ? reason.message : "表结构操作失败";
}

async function confirmDiscardDraft() {
  if (!draftDirty.value) return true;
  try {
    await ElMessageBox.confirm("当前结构草稿尚未提交，确定关闭设计器并放弃这些修改？", "放弃结构草稿", {
      type: "warning",
      confirmButtonText: "放弃草稿",
      cancelButtonText: "继续编辑",
    });
    return true;
  } catch {
    return false;
  }
}

async function requestClose(done?: () => void) {
  if (!(await confirmDiscardDraft())) return;
  if (done) done();
  else emit("update:modelValue", false);
}
</script>

<template>
  <el-dialog :model-value="modelValue" :title="dialogTitle" width="min(1080px, calc(100vw - 24px))" append-to-body class="database-designer-dialog" :before-close="requestClose" @update:model-value="emit('update:modelValue', $event)">
    <template v-if="mode === 'drop'">
      <div class="designer-drop-warning"><strong>永久删除数据表</strong><span>表结构和全部数据都会被删除，执行前仍需要查看服务端生成的 SQL 并确认。</span></div>
    </template>
    <template v-else>
      <label v-if="mode === 'create'" class="designer-table-name">表名<input v-model="tableName" maxlength="128" placeholder="new_table" /></label>
      <div v-else class="designer-table-context"><strong>{{ table?.schema ? `${table.schema}.` : "" }}{{ table?.table }}</strong><span>{{ columns.length }} 个字段 · revision {{ table?.revision.slice(0, 20) }}…</span></div>
      <DatabaseDesignerTabs v-model="activePane" :items="designerTabs" />

      <section v-if="activePane === 'columns'" class="designer-pane">
        <div class="designer-pane-actions">
          <button type="button" class="designer-button primary-soft" @click="addColumn"><CirclePlus :size="13" />新增字段</button>
          <span v-if="mode === 'alter'" :class="{ warning: !canReorderColumns }">{{ canReorderColumns ? (driver === "mysql" ? "拖动字段调整 MySQL 物理顺序" : "拖动字段调整建表顺序") : "PostgreSQL 不支持已有字段物理重排" }}</span>
        </div>
        <div class="designer-column-list">
          <article v-for="(column, index) in columns" :key="column.key" :class="{ dragging: draggingColumnKey === column.key, 'drag-over': dragOverColumnKey === column.key, changed: column.originalName && !sameColumn(columnDefinition(column), column.original || columnDefinition(column)) }" @dragover.prevent="draggingColumnKey && (dragOverColumnKey = column.key)" @dragleave="dragOverColumnKey = undefined" @drop="dropColumnAt(column.key, $event)" @dblclick="editColumn(column)">
            <button type="button" class="designer-drag-handle" :disabled="!canReorderColumns" draggable="true" title="拖动排序；Alt+↑/↓ 可用键盘排序" @click.stop @dragstart="startColumnDrag(column.key, $event)" @dragend="finishColumnDrag" @keydown.alt.up.prevent="moveColumn(index, -1)" @keydown.alt.down.prevent="moveColumn(index, 1)"><GripVertical :size="14" /></button>
            <div class="designer-column-copy">
              <strong>{{ column.name }}<small v-if="column.originalName && column.originalName !== column.name"> 原名 {{ column.originalName }}</small></strong>
              <span><code>{{ column.data_type }}</code><em v-if="column.primary_key" class="key">主键</em><em v-if="column.auto_increment">自增</em><em>{{ column.nullable ? "可空" : "非空" }}</em><em v-if="column.charset">{{ column.charset }}</em><em v-if="column.collation">{{ column.collation }}</em><em v-if="column.default_set">默认 {{ column.default ?? "NULL" }}</em><em v-if="column.generated">生成列</em></span>
              <small v-if="column.comment">{{ column.comment }}</small>
            </div>
            <div class="designer-row-actions">
              <button type="button" title="编辑字段" @click.stop="editColumn(column)"><Pencil :size="12" /></button>
              <button type="button" title="复制字段" @click.stop="copyColumn(column, index)"><Copy :size="12" /></button>
              <button type="button" title="删除字段" class="danger" @click.stop="removeColumn(column, index)"><Trash2 :size="12" /></button>
            </div>
          </article>
          <div v-if="!columns.length" class="designer-empty">尚未添加字段。</div>
        </div>
      </section>

      <section v-else-if="activePane === 'indexes'" class="designer-pane">
        <div class="designer-pane-actions"><button type="button" class="designer-button primary-soft" @click="addIndex"><CirclePlus :size="13" />创建索引</button></div>
        <div class="designer-column-list">
          <article v-for="(index, position) in indexes" :key="index.key">
            <div class="designer-row-icon">IX</div>
            <div class="designer-column-copy"><strong>{{ index.name }}<small v-if="index.primary"> 主键索引</small></strong><span><code>{{ index.columns.join(", ") }}</code><em>{{ index.unique ? "唯一" : "普通" }}</em><em v-if="index.method">{{ index.method.toUpperCase() }}</em></span></div>
            <div class="designer-row-actions"><button type="button" title="编辑索引" :disabled="index.primary" @click="editingIndexKey = index.key; Object.assign(indexForm, { name: index.name, columns: index.columns.join(','), unique: index.unique, method: index.method || '' }); indexEditorOpen = true"><Pencil :size="12" /></button><button type="button" title="删除索引" class="danger" :disabled="index.primary" @click="removeIndex(index, position)"><Trash2 :size="12" /></button></div>
          </article>
          <div v-if="!indexes.length" class="designer-empty">尚未创建索引。</div>
        </div>
      </section>

      <section v-else-if="activePane === 'foreign_keys'" class="designer-pane">
        <div class="designer-pane-actions"><button type="button" class="designer-button primary-soft" @click="addForeignKey"><CirclePlus :size="13" />创建外键</button></div>
        <div class="designer-column-list">
          <article v-for="(foreignKey, position) in foreignKeys" :key="foreignKey.key">
            <div class="designer-row-icon">FK</div>
            <div class="designer-column-copy"><strong>{{ foreignKey.name }}</strong><span><code>{{ foreignKey.columns.join(", ") }}</code><b>→</b><code>{{ foreignKey.referenced_schema ? `${foreignKey.referenced_schema}.` : "" }}{{ foreignKey.referenced_table }}({{ foreignKey.referenced_columns.join(", ") }})</code><em>{{ foreignKey.on_delete || "NO ACTION" }} / {{ foreignKey.on_update || "NO ACTION" }}</em></span></div>
            <div class="designer-row-actions"><button type="button" title="编辑外键" @click="editingForeignKeyKey = foreignKey.key; Object.assign(foreignKeyForm, { name: foreignKey.name, columns: foreignKey.columns.join(','), referencedSchema: foreignKey.referenced_schema || '', referencedTable: foreignKey.referenced_table, referencedColumns: foreignKey.referenced_columns.join(','), onDelete: foreignKey.on_delete || 'NO ACTION', onUpdate: foreignKey.on_update || 'NO ACTION' }); foreignKeyEditorOpen = true"><Pencil :size="12" /></button><button type="button" title="删除外键" class="danger" @click="removeForeignKey(foreignKey, position)"><Trash2 :size="12" /></button></div>
          </article>
          <div v-if="!foreignKeys.length" class="designer-empty">尚未创建外键。</div>
        </div>
      </section>

      <section v-else-if="activePane === 'options'" class="designer-pane">
        <div class="designer-options-grid">
          <label v-if="driver === 'mysql'">存储引擎<input v-model="tableOptions.engine" maxlength="64" placeholder="例如 InnoDB" /></label>
          <label v-if="driver === 'mysql'">默认字符集<input v-model="tableOptions.charset" maxlength="64" placeholder="例如 utf8mb4" /></label>
          <label v-if="driver === 'mysql'">默认排序规则<input v-model="tableOptions.collation" maxlength="64" placeholder="例如 utf8mb4_bin" /></label>
          <label class="span-2">表注释<textarea v-model="tableOptions.comment" maxlength="2048" rows="4" placeholder="描述这张表的用途" /></label>
          <p v-if="driver === 'postgres'">PostgreSQL 使用表注释，不提供 MySQL 引擎、字符集和排序规则选项。</p>
        </div>
      </section>

      <section v-else class="designer-pane designer-sql-pane">
        <div class="designer-change-summary"><header><strong>{{ mode === "alter" ? "待提交修改" : "待生成结构" }}</strong><small>{{ pendingOperations.length }} 项</small></header><div v-for="operation in pendingOperations" :key="`${operation.kind}-${operation.name || operation.column?.name || operation.index?.name || operation.foreign_key?.name}`"><span>{{ operationLabel(operation) }}</span></div></div>
        <div v-if="preview" class="designer-preview"><header><strong>DDL 预览</strong><small>{{ preview.transaction_mode }} · revision {{ preview.table_revision.slice(0, 20) }}…</small></header><article v-for="statement in preview.statements" :key="statement.index" :class="`risk-${statement.risk}`"><div><strong>{{ statement.summary }}</strong><span>{{ statement.risk.toUpperCase() }}</span></div><pre>{{ statement.sql }}</pre></article><ul v-if="preview.warnings.length"><li v-for="warning in preview.warnings" :key="warning">{{ warning }}</li></ul></div>
        <div v-else class="designer-empty">点击底部“生成 DDL 预览”查看完整 SQL。</div>
      </section>

      <div v-if="validationIssues.length && !preview" class="designer-validation" role="status"><span v-for="issue in validationIssues.slice(0, 3)" :key="issue">{{ issue }}</span></div>
      <label v-if="destructive" class="designer-destructive"><input v-model="destructiveConfirmed" type="checkbox" />确认已了解危险结构修改的影响</label>
      <div v-if="error" class="designer-error" role="alert">{{ error }}</div>
      <div v-if="applyResult && applyResult.status !== 'success'" class="designer-error">已执行 {{ applyResult.executed_count }} 条；{{ applyResult.error }}</div>
    </template>

    <div v-if="mode === 'drop' && preview" class="designer-preview designer-drop-preview"><article v-for="statement in preview.statements" :key="statement.index" :class="`risk-${statement.risk}`"><div><strong>{{ statement.summary }}</strong><span>{{ statement.risk.toUpperCase() }}</span></div><pre>{{ statement.sql }}</pre></article></div>
    <label v-if="mode === 'drop'" class="designer-destructive"><input v-model="destructiveConfirmed" type="checkbox" />确认永久删除该表及全部数据。</label>
    <div v-if="error" class="designer-error" role="alert">{{ error }}</div>

    <template #footer>
      <button type="button" class="designer-button" @click="requestClose()">{{ mode === 'alter' ? "关闭" : "取消" }}</button>
      <button type="button" class="designer-button" :disabled="previewing" @click="previewDDL"><LoaderCircle v-if="previewing" :size="13" class="spin" />生成 DDL 预览</button>
      <button type="button" class="designer-button primary" :disabled="!preview || applying" @click="applyDDL"><LoaderCircle v-if="applying" :size="13" class="spin" />{{ mode === "create" ? "创建表" : mode === "alter" ? "执行结构修改" : "删除表" }}</button>
    </template>

    <el-dialog v-model="columnEditorOpen" :title="editingColumnKey ? '编辑字段' : '新增字段'" width="min(680px, calc(100vw - 24px))" append-to-body class="designer-child-dialog">
      <div class="designer-form-grid">
        <label>字段名<input v-model="columnForm.name" maxlength="128" /></label>
        <label>数据类型<input v-model="columnForm.dataType" placeholder="varchar(255)" /></label>
        <label v-if="driver === 'mysql'">字符集<input v-model="columnForm.charset" maxlength="64" placeholder="例如 utf8mb4" /></label>
        <label v-if="driver === 'mysql'">排序规则<input v-model="columnForm.collation" maxlength="64" placeholder="例如 utf8mb4_bin" /></label>
        <label class="checkbox-line"><input v-model="columnForm.nullable" type="checkbox" />可空</label>
        <label v-if="mode === 'create'" class="checkbox-line"><input v-model="columnForm.primaryKey" type="checkbox" />主键</label>
        <label class="checkbox-line"><input v-model="columnForm.autoIncrement" type="checkbox" />自增</label>
        <label class="checkbox-line"><input v-model="columnForm.defaultSet" type="checkbox" />设置默认值</label>
        <label>默认值<input v-model="columnForm.defaultValue" :disabled="!columnForm.defaultSet" /></label>
        <label class="span-2">注释<input v-model="columnForm.comment" maxlength="1024" /></label>
      </div>
      <template #footer><button type="button" class="designer-button" @click="columnEditorOpen = false">取消</button><button type="button" class="designer-button primary" @click="saveColumn">加入草稿</button></template>
    </el-dialog>

    <el-dialog v-model="indexEditorOpen" :title="editingIndexKey ? '编辑索引' : '创建索引'" width="min(520px, calc(100vw - 24px))" append-to-body class="designer-child-dialog">
      <div class="designer-form-grid"><label>索引名称<input v-model="indexForm.name" /></label><label>索引字段<input v-model="indexForm.columns" placeholder="status,created_at" /></label><label>索引方法<select v-model="indexForm.method"><option value="">数据库默认</option><option v-if="driver === 'mysql'" value="btree">BTREE</option><option v-if="driver === 'mysql'" value="hash">HASH</option><option v-if="driver === 'mysql'" value="fulltext">FULLTEXT</option><option v-if="driver === 'mysql'" value="spatial">SPATIAL</option><option v-if="driver === 'postgres'" value="btree">BTREE</option><option v-if="driver === 'postgres'" value="hash">HASH</option><option v-if="driver === 'postgres'" value="gin">GIN</option><option v-if="driver === 'postgres'" value="gist">GIST</option><option v-if="driver === 'postgres'" value="spgist">SPGIST</option><option v-if="driver === 'postgres'" value="brin">BRIN</option></select></label><label class="checkbox-line"><input v-model="indexForm.unique" type="checkbox" :disabled="indexForm.method === 'fulltext' || indexForm.method === 'spatial'" />唯一索引</label></div>
      <template #footer><button type="button" class="designer-button" @click="indexEditorOpen = false">取消</button><button type="button" class="designer-button primary" @click="saveIndex">加入草稿</button></template>
    </el-dialog>

    <el-dialog v-model="foreignKeyEditorOpen" :title="editingForeignKeyKey ? '编辑外键' : '创建外键'" width="min(680px, calc(100vw - 24px))" append-to-body class="designer-child-dialog">
      <div class="designer-form-grid">
        <label>外键名称<input v-model="foreignKeyForm.name" /></label><label>本地字段<input v-model="foreignKeyForm.columns" placeholder="parent_id" /></label>
        <label v-if="driver === 'postgres'">被引用 schema<input v-model="foreignKeyForm.referencedSchema" /></label><label>被引用表<input v-model="foreignKeyForm.referencedTable" /></label>
        <label>被引用字段<input v-model="foreignKeyForm.referencedColumns" placeholder="id" /></label>
        <label>删除动作<select v-model="foreignKeyForm.onDelete"><option>NO ACTION</option><option>RESTRICT</option><option>CASCADE</option><option>SET NULL</option><option>SET DEFAULT</option></select></label>
        <label>更新动作<select v-model="foreignKeyForm.onUpdate"><option>NO ACTION</option><option>RESTRICT</option><option>CASCADE</option><option>SET NULL</option><option>SET DEFAULT</option></select></label>
      </div>
      <template #footer><button type="button" class="designer-button" @click="foreignKeyEditorOpen = false">取消</button><button type="button" class="designer-button primary" @click="saveForeignKey">加入草稿</button></template>
    </el-dialog>
  </el-dialog>
</template>

<style scoped>
.designer-table-name { display: grid; gap: 6px; margin-bottom: 10px; color: var(--text-muted); font-size: 12.5px; }
.designer-table-name input { width: min(520px, 100%); height: 36px; box-sizing: border-box; padding: 0 10px; border: 1px solid var(--line); border-radius: 5px; background: var(--surface-2); color: var(--text); font: inherit; font-size: 14px; font-weight: 600; }
.designer-table-context { display: flex; align-items: baseline; gap: 10px; margin-bottom: 9px; }
.designer-table-context strong { color: var(--text); font-size: 15px; }
.designer-table-context span { color: var(--text-muted); font-size: 11.5px; }
.designer-pane { min-height: 340px; }
.designer-pane-actions { display: flex; align-items: center; justify-content: space-between; gap: 10px; margin-bottom: 9px; }
.designer-pane-actions > span { color: var(--text-muted); font-size: 11.5px; }
.designer-pane-actions > span.warning { color: #d6a84d; }
.designer-button { display: inline-flex; align-items: center; justify-content: center; gap: 5px; min-height: 31px; padding: 0 10px; border: 1px solid var(--line); border-radius: 4px; background: var(--surface-2); color: var(--text); cursor: pointer; font: inherit; font-size: 12.5px; }
.designer-button:hover { border-color: color-mix(in srgb, var(--accent) 44%, var(--line)); background: var(--surface); }
.designer-button.primary, .designer-button.primary-soft { border-color: var(--accent-border); background: var(--accent-surface); color: var(--accent-strong); }
.designer-button:disabled { cursor: default; opacity: .45; }
.designer-column-list { overflow: hidden; border: 1px solid var(--line); border-radius: 5px; background: var(--surface); }
.designer-column-list article { display: grid; grid-template-columns: 30px minmax(0, 1fr) auto; align-items: center; gap: 8px; min-height: 54px; padding: 6px 8px; border-bottom: 1px solid var(--line); }
.designer-column-list article:last-child { border-bottom: 0; }
.designer-column-list article:hover { background: color-mix(in srgb, var(--surface-2) 82%, var(--surface)); }
.designer-column-list article.dragging { opacity: .42; }
.designer-column-list article.drag-over { box-shadow: inset 0 2px 0 var(--accent); }
.designer-column-list article.changed { background: color-mix(in srgb, #dfb864 7%, var(--surface)); box-shadow: inset 2px 0 0 #dfb864; }
.designer-drag-handle, .designer-row-icon { display: grid; width: 27px; height: 27px; place-items: center; padding: 0; border: 1px solid transparent; border-radius: 4px; background: transparent; color: var(--text-muted); cursor: grab; font: 10px ui-monospace, SFMono-Regular, Menlo, monospace; }
.designer-drag-handle:hover { border-color: var(--line); background: var(--surface-2); color: var(--text); }
.designer-drag-handle:disabled { cursor: default; opacity: .28; }
.designer-row-icon { border-color: var(--line); background: var(--surface-2); color: var(--accent); font-weight: 700; }
.designer-column-copy { display: grid; min-width: 0; gap: 3px; }
.designer-column-copy > strong { overflow: hidden; color: var(--text); font-size: 13px; text-overflow: ellipsis; white-space: nowrap; }
.designer-column-copy > strong small { color: var(--text-muted); font-size: 11px; font-weight: 500; }
.designer-column-copy > span { display: flex; min-width: 0; align-items: center; gap: 5px; flex-wrap: wrap; }
.designer-column-copy code, .designer-column-copy em { padding: 1px 5px; border: 1px solid var(--line); border-radius: 3px; background: var(--surface-2); color: var(--text-muted); font-size: 11px; font-style: normal; }
.designer-column-copy em.key { border-color: color-mix(in srgb, #dfb864 55%, var(--line)); color: #d6a84d; }
.designer-column-copy > small { overflow: hidden; color: var(--text-soft); font-size: 11.5px; text-overflow: ellipsis; white-space: nowrap; }
.designer-row-actions { display: flex; gap: 2px; }
.designer-row-actions button { display: grid; width: 27px; height: 27px; place-items: center; padding: 0; border: 1px solid transparent; border-radius: 4px; background: transparent; color: var(--text-muted); cursor: pointer; }
.designer-row-actions button:hover { border-color: var(--line); background: var(--surface-2); color: var(--text); }
.designer-row-actions button.danger:hover { color: var(--danger); }
.designer-row-actions button:disabled { cursor: default; opacity: .3; }
.designer-empty { padding: 26px 12px; color: var(--text-muted); font-size: 12.5px; text-align: center; }
.designer-change-summary { border: 1px solid var(--line); border-radius: 5px; overflow: hidden; }
.designer-change-summary header { display: flex; justify-content: space-between; padding: 7px 9px; border-bottom: 1px solid var(--line); background: var(--surface-2); }
.designer-change-summary header small { color: var(--text-muted); }
.designer-change-summary > div { padding: 7px 10px; border-bottom: 1px solid var(--line); color: var(--text-soft); font-size: 12.5px; }
.designer-change-summary > div:last-child { border-bottom: 0; }
.designer-preview { margin-top: 9px; overflow: hidden; border: 1px solid var(--line); border-radius: 5px; }
.designer-preview > header { display: flex; justify-content: space-between; padding: 7px 9px; border-bottom: 1px solid var(--line); background: var(--surface-2); }
.designer-preview > header small { color: var(--text-muted); }
.designer-preview article { padding: 8px 10px; border-bottom: 1px solid var(--line); }
.designer-preview article.risk-high { box-shadow: inset 2px 0 0 var(--danger); }
.designer-preview article.risk-medium { box-shadow: inset 2px 0 0 #d6a84d; }
.designer-preview article > div { display: flex; justify-content: space-between; gap: 8px; }
.designer-preview article span { color: var(--text-muted); font-size: 11.5px; }
.designer-preview pre { margin: 7px 0 0; padding: 9px; overflow: auto; border-radius: 4px; background: var(--surface-2); color: var(--text); font: 12.5px/1.6 ui-monospace, SFMono-Regular, Menlo, monospace; white-space: pre-wrap; }
.designer-preview ul { margin: 0; padding: 9px 24px; color: #d6a84d; font-size: 12px; line-height: 1.55; }
.designer-validation, .designer-error { display: grid; gap: 4px; margin-top: 8px; padding: 8px 10px; border: 1px solid color-mix(in srgb, var(--danger) 36%, var(--line)); border-radius: 4px; background: color-mix(in srgb, var(--danger) 7%, var(--surface)); color: var(--danger); font-size: 12px; }
.designer-validation { border-color: color-mix(in srgb, #d6a84d 38%, var(--line)); background: color-mix(in srgb, #d6a84d 7%, var(--surface)); color: #d6a84d; }
.designer-destructive { display: flex; align-items: center; gap: 7px; margin-top: 9px; color: var(--danger); font-size: 12.5px; }
.designer-drop-warning { display: grid; gap: 7px; padding: 13px; border: 1px solid color-mix(in srgb, var(--danger) 42%, var(--line)); border-radius: 5px; color: var(--danger); }
.designer-drop-warning span { color: var(--text-soft); font-size: 12.5px; line-height: 1.55; }
.designer-drop-preview { margin-bottom: 8px; }
.designer-form-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 9px 12px; }
.designer-form-grid label { display: grid; gap: 5px; color: var(--text-muted); font-size: 12.5px; }
.designer-form-grid input:not([type="checkbox"]), .designer-form-grid select { width: 100%; height: 34px; box-sizing: border-box; padding: 0 9px; border: 1px solid var(--line); border-radius: 5px; background: var(--surface-2); color: var(--text); font: inherit; font-size: 13px; }
.designer-form-grid .checkbox-line { display: flex; align-items: center; gap: 6px; }
.designer-form-grid .span-2 { grid-column: 1 / -1; }
.designer-options-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px 14px; padding: 12px; border: 1px solid var(--line); border-radius: 5px; background: var(--surface); }
.designer-options-grid label { display: grid; gap: 5px; color: var(--text-muted); font-size: 12.5px; }
.designer-options-grid input, .designer-options-grid textarea { width: 100%; box-sizing: border-box; padding: 8px 9px; border: 1px solid var(--line); border-radius: 5px; background: var(--surface-2); color: var(--text); font: inherit; font-size: 13px; }
.designer-options-grid .span-2 { grid-column: 1 / -1; }
.designer-options-grid p { grid-column: 1 / -1; margin: 0; color: var(--text-muted); font-size: 12px; line-height: 1.55; }
.spin { animation: designer-spin .85s linear infinite; }
@keyframes designer-spin { to { transform: rotate(360deg); } }
@media (max-width: 720px) { .designer-form-grid, .designer-options-grid { grid-template-columns: 1fr; } .designer-form-grid .span-2, .designer-options-grid .span-2 { grid-column: auto; } .designer-column-list article { grid-template-columns: 28px minmax(0, 1fr); } .designer-row-actions { grid-column: 2; justify-content: flex-end; } }
@media (prefers-reduced-motion: reduce) { .spin { animation: none; } }
</style>

<style>
.database-designer-dialog .el-dialog__title { font-size: 16px; font-weight: 680; }
.database-designer-dialog .el-dialog__body { max-height: min(76vh, 760px); overflow: auto; padding-top: 8px; font-size: 13px; }
.designer-child-dialog .el-dialog__title { font-size: 15px; font-weight: 650; }
</style>


