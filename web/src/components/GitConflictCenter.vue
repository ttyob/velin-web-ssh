<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { ArrowLeftRight, CircleAlert, FilePenLine, RefreshCw, Sparkles, Square } from '@lucide/vue';
import type { GitMergeFile, GitMergeSession } from '../remoteGit';
import { mergeConflictLabel, mergeSideLabel, mergeSideState } from '../gitMergeState';
import FileTypeIcon from './FileTypeIcon.vue';
import GitSurface from './GitSurface.vue';

const props = withDefaults(defineProps<{
  modelValue: boolean;
  session?: GitMergeSession;
  loading?: boolean;
  busy?: boolean;
  embedded?: boolean;
  initialPath?: string;
  operationLabel?: string;
  progress?: number;
  aiConfigured?: boolean;
}>(), {
  loading: false,
  busy: false,
  embedded: false,
  initialPath: '',
  operationLabel: '合并',
  progress: 0,
  aiConfigured: false,
});

const emit = defineEmits<{
  'update:modelValue': [value: boolean];
  resolve: [file: GitMergeFile, side: 'ours' | 'theirs'];
  resolveAll: [side: 'ours' | 'theirs'];
  manual: [file: GitMergeFile];
  analyze: [file: GitMergeFile];
  continue: [];
  abort: [];
  refresh: [];
}>();

const files = computed(() => props.session?.files || []);
const currentBranch = computed(() => props.session?.branch || '当前分支');
const incomingBranch = computed(() => props.session?.incoming || '传入版本');
const resolvedCount = computed(() => Math.max(0, props.session?.total ? props.session.total - files.value.length : props.progress));
const total = computed(() => Math.max(files.value.length + resolvedCount.value, props.session?.total || files.value.length));
const selectedPath = ref('');
const unresolvedCollapsed = ref(false);
const initialSelectionApplied = ref(false);
const selected = computed(() => files.value.find(file => file.path === selectedPath.value) || files.value[0]);

watch(
  [() => props.modelValue, files],
  ([open, values]) => {
    if (!open) {
      initialSelectionApplied.value = false;
      return;
    }
    if (!initialSelectionApplied.value && props.initialPath && values.some(file => file.path === props.initialPath)) {
      selectedPath.value = props.initialPath;
      initialSelectionApplied.value = true;
      return;
    }
    if (!values.some(file => file.path === selectedPath.value)) selectedPath.value = values[0]?.path || '';
    if (!values.length) unresolvedCollapsed.value = false;
  },
  { immediate: true },
);

function fileName(path: string) {
  return path.split('/').filter(Boolean).at(-1) || path;
}

function directoryName(path: string) {
  return path.split('/').filter(Boolean).slice(0, -1).join('/');
}

function sideState(file: GitMergeFile, side: 'ours' | 'theirs') {
  return mergeSideState(file.stages, side);
}

function sideLabel(file: GitMergeFile, side: 'ours' | 'theirs') {
  return mergeSideLabel(sideState(file, side));
}

function select(file: GitMergeFile) {
  selectedPath.value = file.path;
}

function requestManual(file = selected.value) {
  if (file && !file.binary) emit('manual', file);
}

function requestAnalyze(file = selected.value) {
  if (file) emit('analyze', file);
}

function requestResolveAll(side: string | number | object) {
  if (side === 'ours' || side === 'theirs') emit('resolveAll', side);
}

function close() {
  emit('update:modelValue', false);
}
</script>

<template>
  <GitSurface
    :embedded="embedded"
    :model-value="modelValue"
    class="git-conflict-center"
    title="解决 Git 冲突"
    width="min(1380px, calc(100vw - 42px))"
    append-to-body
    :close-on-click-modal="false"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="git-conflict-center-body" :aria-busy="loading">
      <header class="git-conflict-center-heading">
        <div class="git-conflict-center-title">
          <span class="git-conflict-center-mark"><CircleAlert :size="21" /></span>
          <div>
            <strong>正在{{ operationLabel }}</strong>
            <p>将分支 <b>{{ incomingBranch }}</b> 合并到 <b>{{ currentBranch }}</b></p>
          </div>
        </div>
        <div class="git-conflict-center-progress" role="status" aria-live="polite">
          <strong>{{ resolvedCount }} / {{ total }}</strong>
          <span>个冲突文件已解决</span>
          <div><i :style="{ width: `${total ? resolvedCount / total * 100 : 100}%` }"></i></div>
        </div>
      </header>

      <div class="git-conflict-center-toolbar">
        <div class="git-conflict-center-actions">
          <el-dropdown trigger="click" :disabled="busy || loading || !files.length" @command="requestResolveAll">
            <el-button :icon="ArrowLeftRight" :disabled="busy || loading || !files.length">批量解决</el-button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item command="ours">全部接受当前分支</el-dropdown-item>
                <el-dropdown-item command="theirs">全部接受传入分支</el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
          <el-button :icon="RefreshCw" :loading="loading" :disabled="busy" @click="emit('refresh')">刷新冲突</el-button>
        </div>
        <div class="git-conflict-center-spacer" />
        <el-button :icon="Sparkles" :disabled="busy || !selected || !aiConfigured" @click="requestAnalyze()">AI 分析</el-button>
        <el-button :icon="Square" :disabled="busy" @click="emit('abort')">中止{{ operationLabel }}</el-button>
      </div>

      <section class="git-conflict-table" aria-label="冲突文件">
        <header class="git-conflict-table-head">
          <span>文件</span>
          <span>当前分支 · {{ currentBranch }}</span>
          <span>传入分支 · {{ incomingBranch }}</span>
        </header>

        <div class="git-conflict-group-head">
          <button type="button" class="git-conflict-group-toggle" :aria-expanded="!unresolvedCollapsed" :aria-label="unresolvedCollapsed ? '展开未解决冲突' : '折叠未解决冲突'" @click="unresolvedCollapsed = !unresolvedCollapsed">
            <span :class="{ collapsed: unresolvedCollapsed }">⌄</span><CircleAlert :size="16" /><strong>未解决</strong><em>{{ files.length }} 个文件</em>
          </button>
        </div>

        <div v-if="files.length && !unresolvedCollapsed" class="git-conflict-rows" role="listbox" aria-label="未解决冲突文件">
          <div
            v-for="file in files"
            :key="file.path"
            class="git-conflict-file-row"
            :class="{ 'is-selected': selected?.path === file.path, 'is-binary': file.binary }"
            role="option"
            :aria-selected="selected?.path === file.path"
            :tabindex="0"
            @click="select(file)"
            @dblclick="requestManual(file)"
            @keydown.enter="requestManual(file)"
            @keydown.space.prevent="select(file)"
          >
            <div class="git-conflict-file-cell">
              <span class="git-conflict-code">{{ file.status || 'UU' }}</span>
              <FileTypeIcon :path="file.path" :size="17" />
              <span class="git-conflict-file-name">
                <strong>{{ fileName(file.path) }}</strong>
                <small>{{ directoryName(file.path) || '仓库根目录' }}</small>
              </span>
              <span class="git-conflict-kind">{{ mergeConflictLabel[file.conflictType] }}</span>
            </div>
            <div class="git-conflict-side-cell" :data-state="sideState(file, 'ours')">
              <span>{{ sideLabel(file, 'ours') }}</span>
              <el-button
                v-if="selected?.path === file.path"
                size="small"
                :disabled="busy"
                @click.stop="emit('resolve', file, 'ours')"
              >接受当前</el-button>
            </div>
            <div class="git-conflict-side-cell" :data-state="sideState(file, 'theirs')">
              <span>{{ sideLabel(file, 'theirs') }}</span>
              <el-button
                v-if="selected?.path === file.path"
                size="small"
                :disabled="busy"
                @click.stop="emit('resolve', file, 'theirs')"
              >接受传入</el-button>
            </div>
          </div>
        </div>

        <div v-else class="git-conflict-empty">
          <CircleAlert :size="23" />
          <strong>{{ loading ? '正在检查 Git 冲突状态…' : '所有冲突文件均已解决' }}</strong>
          <span>{{ loading ? '请稍候' : `可以继续完成本次${operationLabel}` }}</span>
        </div>
      </section>
    </div>

    <template #footer>
      <div class="git-conflict-center-footer">
        <span v-if="selected && !selected.binary">双击文件也可进入三栏合并</span>
        <span v-else-if="selected?.binary">二进制冲突需要通过“接受当前”或“接受传入”处理</span>
        <span v-else>解决全部文件后可继续完成操作</span>
        <el-button @click="close">关闭</el-button>
        <el-button :disabled="busy || files.length > 0" :loading="busy" @click="emit('continue')">接受并完成</el-button>
        <el-button type="primary" :icon="FilePenLine" :disabled="busy || loading || !selected || selected.binary" @click="requestManual()">手动合并</el-button>
      </div>
    </template>
  </GitSurface>
</template>

<style scoped>
.git-conflict-center-body { display: flex; height: min(72vh, 760px); min-height: 480px; flex-direction: column; padding: 0 18px 12px; }
.git-conflict-center-heading { display: flex; align-items: flex-start; gap: 18px; padding: 18px 4px 16px; }
.git-conflict-center-title { display: flex; min-width: 0; flex: 1; align-items: flex-start; gap: 11px; }
.git-conflict-center-mark { display: grid; width: 34px; height: 34px; flex: 0 0 34px; place-items: center; border: 1px solid color-mix(in srgb, var(--danger) 42%, var(--line)); border-radius: 7px; color: var(--danger); background: color-mix(in srgb, var(--danger) 9%, var(--surface)); }
.git-conflict-center-title > div { min-width: 0; }
.git-conflict-center-title strong { color: var(--text); font-size: 17px; font-weight: 650; }
.git-conflict-center-title p { margin: 5px 0 0; color: var(--text-soft); font-size: 13px; }
.git-conflict-center-title p b { color: var(--text); font-family: var(--font-mono, monospace); font-weight: 600; }
.git-conflict-center-progress { display: grid; width: min(300px, 30%); flex: 0 0 auto; grid-template-columns: auto 1fr; align-items: baseline; gap: 3px 9px; padding-top: 4px; }
.git-conflict-center-progress strong { color: var(--text); font-size: 16px; }
.git-conflict-center-progress span { color: var(--muted); font-size: 11px; }
.git-conflict-center-progress > div { grid-column: 1 / -1; height: 3px; overflow: hidden; border-radius: 99px; background: var(--line); }
.git-conflict-center-progress i { display: block; height: 100%; border-radius: inherit; background: var(--accent); transition: width .2s ease; }
.git-conflict-center-toolbar { display: flex; align-items: center; gap: 7px; padding: 0 0 10px; }
.git-conflict-center-actions { display: flex; gap: 7px; }
.git-conflict-center-spacer { flex: 1; }
.git-conflict-table { display: flex; min-height: 0; flex: 1; flex-direction: column; overflow: hidden; border: 1px solid var(--line-strong); background: var(--surface); }
.git-conflict-table-head, .git-conflict-file-row { display: grid; grid-template-columns: minmax(360px, 1.45fr) minmax(240px, 1fr) minmax(240px, 1fr); }
.git-conflict-table-head { min-height: 39px; align-items: center; border-bottom: 1px solid var(--line-strong); color: var(--muted); background: var(--surface-2); font-size: 11px; }
.git-conflict-table-head > span { display: flex; height: 100%; align-items: center; padding: 0 14px; border-left: 1px solid var(--line); }
.git-conflict-table-head > span:first-child { border-left: 0; }
.git-conflict-group-head { min-height: 42px; border-bottom: 1px solid var(--line-strong); background: color-mix(in srgb, var(--surface-2) 70%, var(--surface)); }
.git-conflict-group-toggle { display: flex; height: 42px; align-items: center; gap: 8px; padding: 0 13px; border: 0; background: transparent; color: var(--text-soft); cursor: pointer; }
.git-conflict-group-toggle > span { color: var(--muted); font-size: 16px; transition: transform .15s ease; }
.git-conflict-group-toggle > span.collapsed { transform: rotate(-90deg); }
.git-conflict-group-toggle :deep(svg) { color: var(--danger); }
.git-conflict-group-toggle strong { color: var(--text); font-size: 13px; }
.git-conflict-group-toggle em { margin-left: 4px; color: var(--muted); font-size: 11px; font-style: normal; }
.git-conflict-rows { min-height: 0; flex: 1; overflow: auto; }
.git-conflict-file-row { min-height: 56px; align-items: stretch; border-bottom: 1px solid var(--line); outline: none; cursor: default; }
.git-conflict-file-row:hover { background: color-mix(in srgb, var(--accent) 5%, var(--surface)); }
.git-conflict-file-row.is-selected { background: color-mix(in srgb, var(--accent) 15%, var(--surface)); box-shadow: inset 3px 0 var(--accent); }
.git-conflict-file-row:focus-visible { box-shadow: inset 0 0 0 1px var(--accent); }
.git-conflict-file-cell { display: grid; min-width: 0; grid-template-columns: 27px 18px minmax(0, 1fr) auto; align-items: center; gap: 9px; padding: 6px 14px; }
.git-conflict-code { color: var(--icon-warm); font: 600 12px var(--font-mono, monospace); }
.git-conflict-file-name { display: grid; min-width: 0; gap: 2px; }
.git-conflict-file-name strong, .git-conflict-file-name small { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.git-conflict-file-name strong { color: var(--text); font-size: 13px; font-weight: 550; }
.git-conflict-file-name small { color: var(--muted); font: 10.5px var(--font-mono, monospace); }
.git-conflict-kind { padding: 2px 6px; border: 1px solid var(--line); border-radius: 4px; color: var(--muted); font-size: 10px; white-space: nowrap; }
.git-conflict-side-cell { display: flex; align-items: center; justify-content: space-between; gap: 10px; padding: 6px 12px; border-left: 1px solid var(--line); color: var(--text-soft); font-size: 12px; }
.git-conflict-side-cell[data-state="deleted"], .git-conflict-side-cell[data-state="missing"] { color: var(--danger); }
.git-conflict-side-cell :deep(.el-button) { flex: 0 0 auto; }
.git-conflict-empty { display: grid; flex: 1; place-items: center; align-content: center; gap: 7px; color: var(--muted); text-align: center; }
.git-conflict-empty :deep(svg) { color: var(--success); }
.git-conflict-empty strong { color: var(--text); font-size: 14px; }
.git-conflict-empty span { font-size: 11px; }
.git-conflict-center-footer { display: flex; width: 100%; align-items: center; gap: 8px; }
.git-conflict-center-footer > span { min-width: 0; flex: 1; overflow: hidden; color: var(--muted); font-size: 11px; text-align: left; text-overflow: ellipsis; white-space: nowrap; }
.git-conflict-center-footer :deep(.el-button + .el-button) { margin-left: 0; }
@media (max-width: 860px) {
  .git-conflict-center-body { height: min(76vh, 720px); padding: 0 10px 10px; }
  .git-conflict-center-heading { flex-direction: column; gap: 8px; padding-top: 12px; }
  .git-conflict-center-progress { width: 100%; }
  .git-conflict-center-toolbar { flex-wrap: wrap; }
  .git-conflict-center-spacer { display: none; }
  .git-conflict-table { overflow-x: auto; }
  .git-conflict-table-head, .git-conflict-file-row { min-width: 820px; }
  .git-conflict-center-footer > span { display: none; }
}
</style>
