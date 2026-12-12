<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, watch } from "vue";
import { basicSetup } from "codemirror";
import { EditorState, Prec } from "@codemirror/state";
import { EditorView, keymap } from "@codemirror/view";
import { defaultKeymap, historyKeymap } from "@codemirror/commands";
import { searchKeymap } from "@codemirror/search";
import { MySQL, PostgreSQL, sql } from "@codemirror/lang-sql";
import { ChevronDown, Copy, LoaderCircle, Play, ShieldAlert, ShieldCheck, X } from "@lucide/vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { ApiError } from "../../api";
import { workbenchEditorTheme } from "../../codeLanguages";
import { databaseAPI, databaseJSON } from "./api";
import type { DatabaseDriver, SQLResult, SQLResultSet } from "./types";

const props = defineProps<{
  modelValue: boolean;
  sessionId: string;
  database: string;
  driver: DatabaseDriver;
  readOnly: boolean;
}>();
const emit = defineEmits<{
  "update:modelValue": [boolean];
  executed: [];
}>();

const editorElement = ref<HTMLElement>();
const sqlText = ref("SELECT 1;");
const maxRows = ref(500);
const executing = ref(false);
const error = ref("");
const result = ref<SQLResult>();
const resultStale = ref(false);
let editor: EditorView | undefined;

const readOnlyCommand = computed(() => isReadOnlySQL(sqlText.value));
const resultSet = computed<SQLResultSet | undefined>(() => result.value?.result_sets[0]);
const resultRows = computed(() => {
  if (!resultSet.value) return [];
  return resultSet.value.rows.map(values => {
    const row: Record<string, unknown> = {};
    resultSet.value?.columns.forEach((column, index) => { row[column.name] = values[index]; });
    return row;
  });
});

watch(() => props.modelValue, async open => {
  if (open) {
    await nextTick();
    await nextTick();
    await new Promise<void>(resolve => window.setTimeout(resolve, 0));
    createEditor();
  } else {
    destroyEditor();
  }
}, { immediate: true });

onBeforeUnmount(destroyEditor);

function createEditor() {
  if (editor || !editorElement.value) return;
  const dialect = props.driver === "mysql" ? MySQL : PostgreSQL;
  editor = new EditorView({
    parent: editorElement.value,
    state: EditorState.create({
      doc: sqlText.value,
      extensions: [
        basicSetup,
        workbenchEditorTheme,
        sql({ dialect }),
        keymap.of([...defaultKeymap, ...historyKeymap, ...searchKeymap]),
        Prec.highest(keymap.of([{ key: "Mod-Enter", run: () => { void executeSQL(); return true; } }])),
        EditorView.lineWrapping,
        EditorView.contentAttributes.of({ "aria-label": `${props.database} SQL 控制台` }),
        EditorView.updateListener.of(update => {
          if (update.docChanged) {
            sqlText.value = update.state.sliceDoc();
            resultStale.value = Boolean(result.value);
          }
        }),
      ],
    }),
  });
  editor.focus();
}

function destroyEditor() {
  editor?.destroy();
  editor = undefined;
}

function selectedSQL() {
  if (!editor) return sqlText.value.trim();
  const selection = editor.state.selection.main;
  if (selection.from !== selection.to) return editor.state.sliceDoc(selection.from, selection.to).trim();
  return editor.state.doc.toString().trim();
}

async function executeSQL() {
  if (executing.value || !props.sessionId) return;
  const statement = selectedSQL();
  if (!statement) return ElMessage.warning("请输入 SQL");
  const writeCommand = !isReadOnlySQL(statement) || firstKeyword(statement) === "WITH";
  if (props.readOnly && writeCommand) {
    error.value = "当前数据库连接为只读模式，只能执行 SELECT、SHOW、DESCRIBE、EXPLAIN、VALUES 或 TABLE。";
    return;
  }
  let confirmWrite = false;
  if (writeCommand) {
    try {
      await ElMessageBox.confirm(
        `${props.driver === "mysql" ? "MySQL 的 DDL 可能隐式提交，普通写入也属于数据库修改。" : "该语句可能修改数据库。"}确认执行这条 SQL？\n\n${statement.slice(0, 500)}${statement.length > 500 ? "…" : ""}`,
        "确认执行写 SQL",
        { type: "warning", confirmButtonText: "确认执行", cancelButtonText: "取消", customClass: "database-sql-confirm" },
      );
      confirmWrite = true;
    } catch { return; }
  }
  executing.value = true;
  error.value = "";
  resultStale.value = false;
  try {
    result.value = await databaseAPI<SQLResult>(`/api/databases/v1/sessions/${encodeURIComponent(props.sessionId)}/query`, {
      method: "POST",
      body: databaseJSON({ database: props.database, sql: statement, max_rows: maxRows.value, timeout_ms: 30000, confirm_write: confirmWrite }),
    });
    emit("executed");
  } catch (reason) {
    error.value = errorMessage(reason);
  } finally {
    executing.value = false;
  }
}

function firstKeyword(statement: string) {
  return statement.match(/^[A-Za-z_]+/)?.[0]?.toUpperCase() || "";
}

function isReadOnlySQL(statement: string) {
  return ["SELECT", "SHOW", "DESCRIBE", "DESC", "EXPLAIN", "VALUES", "TABLE"].includes(firstKeyword(statement.trim()));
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

async function copyResult() {
  if (!resultSet.value) return;
  const header = resultSet.value.columns.map(column => column.name).join("\t");
  const rows = resultSet.value.rows.map(values => values.map(formatCell).join("\t")).join("\n");
  try {
    await navigator.clipboard.writeText([header, rows].filter(Boolean).join("\n"));
    ElMessage.success("结果已复制");
  } catch { ElMessage.error("复制失败"); }
}

function errorMessage(reason: unknown) {
  if (reason instanceof ApiError) {
    const requestID = reason.body.details?.request_id ? ` · ${reason.body.details.request_id}` : "";
    return `${reason.body.message || "SQL 执行失败"}${requestID}`;
  }
  return reason instanceof Error ? reason.message : "SQL 执行失败";
}
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    :title="`SQL 控制台 · ${database}`"
    width="min(1120px, calc(100vw - 24px))"
    append-to-body
    class="database-sql-dialog"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="database-sql-toolbar">
      <div><span :class="{ readonly: readOnly }"><ShieldCheck v-if="readOnly" :size="13" /><ShieldAlert v-else :size="13" />{{ readOnly ? "只读事务" : "允许写入" }}</span><small>{{ driver === "mysql" ? "MySQL / MariaDB" : "PostgreSQL" }}</small></div>
      <div>
        <label>最多 <select v-model.number="maxRows"><option :value="100">100</option><option :value="500">500</option><option :value="1000">1000</option><option :value="5000">5000</option></select> 行</label>
        <button type="button" :disabled="!resultSet" @click="copyResult"><Copy :size="13" />复制结果</button>
      </div>
    </div>
    <div ref="editorElement" class="database-sql-editor" />
    <div class="database-sql-hint"><span>Ctrl/⌘ + Enter 执行；如下拉自动补全遮挡，可继续输入或按 Esc。</span><span v-if="resultStale">SQL 已修改，下方仍是上次结果</span></div>
    <div v-if="error" class="database-sql-error" role="alert">{{ error }}</div>
    <div v-if="executing" class="database-sql-loading"><LoaderCircle :size="16" class="spin" />正在执行…</div>
    <section v-else-if="resultSet" class="database-sql-result">
      <header>
        <div><strong>{{ resultSet.command }}</strong><span>{{ resultSet.returned }} 行</span><span>{{ resultSet.duration_ms }} ms</span><span v-if="resultSet.truncated">已截断</span><span v-if="resultSet.affected_rows !== null">{{ resultSet.affected_rows }} 行受影响</span></div>
        <small>{{ result?.read_only ? "只读执行" : "写入执行" }}</small>
      </header>
      <el-table v-if="resultSet.columns.length" :data="resultRows" size="small" max-height="420">
        <el-table-column v-for="column in resultSet.columns" :key="column.name" :prop="column.name" :label="column.name" min-width="150">
          <template #default="scope"><span :class="{ 'database-sql-null': scope.row[column.name] === null }">{{ formatCell(scope.row[column.name]) }}</span></template>
        </el-table-column>
      </el-table>
      <div v-else class="database-sql-empty">语句执行完成，没有结果集。</div>
    </section>
    <template #footer>
      <button type="button" class="database-dialog-button secondary" @click="emit('update:modelValue', false)"><X :size="14" />关闭</button>
      <button type="button" class="database-dialog-button primary" :disabled="executing" @click="executeSQL"><LoaderCircle v-if="executing" :size="14" class="spin" /><Play v-else :size="14" />执行 SQL</button>
    </template>
  </el-dialog>
</template>

<style scoped>
.database-sql-toolbar { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin-bottom: 9px; color: var(--text-muted); font-size: 13px; }
.database-sql-toolbar > div { display: flex; align-items: center; gap: 7px; }
.database-sql-toolbar span { display: inline-flex; align-items: center; gap: 4px; color: #72c99d; }
.database-sql-toolbar span.readonly { color: var(--accent-strong); }
.database-sql-toolbar small { font-size: 12px; }
.database-sql-toolbar label { display: flex; align-items: center; gap: 4px; }
.database-sql-toolbar select, .database-sql-toolbar button { height: 32px; border: 1px solid var(--line); border-radius: 5px; background: var(--surface-2); color: var(--text); font: inherit; font-size: 12.5px; }
.database-sql-toolbar select { padding: 0 5px; }
.database-sql-toolbar button { display: inline-flex; align-items: center; gap: 4px; padding: 0 7px; cursor: pointer; }
.database-sql-editor { height: 250px; overflow: hidden; border: 1px solid var(--line); border-radius: 6px; background: var(--surface); }
.database-sql-editor :deep(.cm-editor) { height: 100%; }
.database-sql-editor :deep(.cm-scroller) { overflow: auto; }
.database-sql-editor :deep(.cm-content) { font-size: 13px; line-height: 1.6; }
.database-sql-hint { display: flex; justify-content: space-between; gap: 8px; padding: 7px 2px 9px; color: var(--text-muted); font-size: 12px; }
.database-sql-hint span:last-child { color: #d6a84d; }
.database-sql-error { margin-bottom: 9px; padding: 10px; border: 1px solid color-mix(in srgb, var(--danger) 35%, var(--line)); border-radius: 5px; background: color-mix(in srgb, var(--danger) 8%, transparent); color: var(--danger); font-size: 12.5px; white-space: pre-wrap; }
.database-sql-loading { display: flex; min-height: 110px; align-items: center; justify-content: center; gap: 7px; color: var(--text-muted); font-size: 13px; }
.database-sql-result { border: 1px solid var(--line); border-radius: 6px; overflow: hidden; }
.database-sql-result > header { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 7px 9px; border-bottom: 1px solid var(--line); background: var(--surface-2); }
.database-sql-result > header > div { display: flex; align-items: center; gap: 6px; }
.database-sql-result > header strong { color: var(--text); font-size: 14px; }
.database-sql-result > header span, .database-sql-result > header small { color: var(--text-muted); font-size: 12px; }
.database-sql-null { color: var(--text-muted); font-style: italic; }
.database-sql-empty { padding: 28px 12px; color: var(--text-muted); font-size: 13px; text-align: center; }
.database-dialog-button { display: inline-flex; align-items: center; gap: 5px; padding: 8px 12px; border: 1px solid var(--line); border-radius: 5px; background: var(--surface-2); color: var(--text); cursor: pointer; font-size: 13px; }
.database-dialog-button.primary { margin-left: 6px; border-color: var(--accent-border); background: var(--accent-surface); color: var(--accent-strong); }
.database-dialog-button:disabled { cursor: wait; opacity: .55; }
.spin { animation: database-sql-spin .85s linear infinite; }
@keyframes database-sql-spin { to { transform: rotate(360deg); } }
@media (max-width: 640px) { .database-sql-toolbar { align-items: flex-start; flex-direction: column; } .database-sql-hint { flex-direction: column; } }
@media (prefers-reduced-motion: reduce) { .spin { animation: none; } }
</style>

<style>
.database-sql-dialog .el-dialog__title { font-size: 16px; font-weight: 680; }
.database-sql-dialog .el-dialog__body { max-height: min(78vh, 760px); overflow: auto; font-size: 13px; }
.database-sql-confirm .el-message-box__message { white-space: pre-wrap; word-break: break-word; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; }
</style>
