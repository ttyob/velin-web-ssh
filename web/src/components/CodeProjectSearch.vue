<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue';
import { CheckSquare, RotateCcw, Search, Square, X } from '@lucide/vue';
import { ElMessage, ElMessageBox } from 'element-plus';
import { api, json } from '../api';
import { createRemoteFiles, relativeRemotePath, withinRemotePath, joinRemotePath } from '../remoteFiles';
import { buildProjectReplacement } from '../projectReplace';
import { addWorkspaceSnapshot } from '../workspaceStorage';
import CodeReplacePreviewDialog, { type ReplacePreviewFile } from './CodeReplacePreviewDialog.vue';
import FileTypeIcon from './FileTypeIcon.vue';
const props = defineProps<{ hostID: string; sessionID: string; rootPath: string; stateKey: string; locked?: boolean }>();
const emit = defineEmits<{ open: [path: string, line: number, column: number]; changed: [path?: string] }>();
type Match = { path: string; line: number; column: number; text: string; start: number; end: number };
const query = ref(''), directory = ref(''), include = ref(''), exclude = ref(''), caseSensitive = ref(false), regex = ref(false);
const busy = ref(false), error = ref(''), searched = ref(false), limited = ref(false), files = ref(0), skipped = ref(0), matches = ref<Match[]>([]);
const queryInput = ref<HTMLInputElement>();
const selected = ref(new Set<string>()), replacement = ref(''), replaceOpen = ref(false), replacing = ref(false), replaceError = ref('');
const previewOpen = ref(false), previewFiles = ref<ReplacePreviewFile[]>([]);
const lastApplied = ref<ReplacePreviewFile[]>([]);
const remote = createRemoteFiles(props.hostID, props.sessionID);
let controller: AbortController | undefined;
let generation = 0;
const groups = computed(() => { const map = new Map<string, Match[]>(); for (const match of matches.value) { if (!map.has(match.path)) map.set(match.path, []); map.get(match.path)!.push(match); } return [...map]; });
const selectedCount = computed(() => matches.value.filter(match => selected.value.has(matchKey(match))).length);
function positionKey(match: Match) { return `${match.line}:${match.column}`; }
function matchKey(match: Match) { return `${match.path}:${positionKey(match)}`; }
function isSelected(match: Match) { return selected.value.has(matchKey(match)); }
function toggle(match: Match) { const next = new Set(selected.value); const key = matchKey(match); if (next.has(key)) next.delete(key); else next.add(key); selected.value = next; }
function toggleGroup(items: Match[]) { const next = new Set(selected.value); const all = items.every(isSelected); for (const item of items) { const key = matchKey(item); if (all) next.delete(key); else next.add(key); } selected.value = next; }
function selectAll(value: boolean) { selected.value = value ? new Set(matches.value.map(matchKey)) : new Set(); }
function cancel() { generation++; controller?.abort(); busy.value = false; }
async function search() {
  cancel(); if (!query.value || props.locked) return;
  const root = directory.value.trim() ? directory.value.startsWith('/') ? directory.value.trim() : joinRemotePath(props.rootPath, directory.value.trim()) : props.rootPath;
  if (root.split('/').includes('..') || !withinRemotePath(props.rootPath, root)) { error.value = '搜索目录必须在当前工作区内'; return; }
  const request = ++generation; controller = new AbortController(); busy.value = true; error.value = ''; searched.value = true;
  try {
    const result = await api<{ matches: Match[]; files: number; skipped: number; limited: boolean }>(`/api/sftp/${encodeURIComponent(props.hostID)}/search?session=${encodeURIComponent(props.sessionID)}`, { method: 'POST', body: json({ root, query: query.value, include: include.value, exclude: exclude.value, caseSensitive: caseSensitive.value, regex: regex.value }), signal: controller.signal });
    if (request !== generation) return;
    matches.value = result.matches; files.value = result.files; skipped.value = result.skipped; limited.value = result.limited;
    selected.value = new Set(result.matches.map(matchKey));
  } catch (cause) { if (request === generation) error.value = cause instanceof Error ? cause.message : '搜索失败'; }
  finally { if (request === generation) busy.value = false; }
}
async function preview() {
  replaceError.value = '';
  if (!selectedCount.value) { replaceError.value = '请至少勾选一处要替换的匹配'; return; }
  replacing.value = true;
  try {
    const byPath = new Map<string, Match[]>();
    for (const match of matches.value) if (isSelected(match)) byPath.set(match.path, [...(byPath.get(match.path) || []), match]);
    const previews: ReplacePreviewFile[] = [];
    for (const [path, items] of byPath) {
      const current = await remote.read(path);
      if (current.truncated || current.readOnly) { replaceError.value = `“${relativeRemotePath(props.rootPath, path)}”超过在线编辑上限，已跳过`; continue; }
      const replacementKeys = new Set(items.map(positionKey));
      const result = buildProjectReplacement(current.content, query.value, replacement.value, { caseSensitive: caseSensitive.value, regex: regex.value }, replacementKeys);
      if (result.count) previews.push({ path, before: current.content, after: result.content, count: result.count, version: current.version });
    }
    if (!previews.length) throw new Error('当前匹配没有产生内容变化');
    previewFiles.value = previews;
    previewOpen.value = true;
  } catch (cause) { replaceError.value = cause instanceof Error ? cause.message : '无法生成替换预览'; }
  finally { replacing.value = false; }
}
async function applyFiles(filesToApply: ReplacePreviewFile[], expected: 'before' | 'after') {
  const snapshots = await Promise.all(filesToApply.map(file => addWorkspaceSnapshot(props.stateKey, file.path, file[expected], file.version, expected === 'before' ? '项目替换前' : '撤销项目替换前').catch(() => undefined)));
  void snapshots;
  const current = await Promise.all(filesToApply.map(file => remote.read(file.path)));
  for (let index = 0; index < filesToApply.length; index++) {
    const file = filesToApply[index]!, latest = current[index]!;
    if (latest.truncated || latest.readOnly) throw new Error(`“${relativeRemotePath(props.rootPath, file.path)}”超过在线编辑上限，未执行替换`);
    if (latest.content !== file[expected] || latest.version !== file.version) throw new Error(`“${relativeRemotePath(props.rootPath, file.path)}”已在预览后变化，未执行替换`);
  }
  const saved: Array<{ file: ReplacePreviewFile; version: string }> = [];
  try {
    for (let index = 0; index < filesToApply.length; index++) {
      const file = filesToApply[index]!;
      const content = expected === 'before' ? file.after : file.before;
      const result = await remote.save(file.path, content, current[index]!.version, !content);
      saved.push({ file, version: result.version });
    }
  } catch (cause) {
    const rollbackErrors: string[] = [];
    for (const item of saved.reverse()) {
      try { await remote.save(item.file.path, item.file[expected], item.version, !item.file[expected]); }
      catch { rollbackErrors.push(relativeRemotePath(props.rootPath, item.file.path)); }
    }
    const reason = cause instanceof Error ? cause.message : '替换失败';
    throw new Error(rollbackErrors.length ? `${reason}；以下文件无法自动回滚：${rollbackErrors.join('、')}` : `${reason}；已执行的修改已回滚`);
  }
  const versions = new Map(saved.map(item => [item.file.path, item.version]));
  return filesToApply.map(file => ({ ...file, version: versions.get(file.path) || file.version }));
}
async function apply() {
  replacing.value = true;
  try {
    const applied = await applyFiles(previewFiles.value, 'before');
    lastApplied.value = applied;
    previewOpen.value = false;
    replaceOpen.value = false;
    replacement.value = '';
    ElMessage.success(`已替换 ${previewFiles.value.length} 个文件中的 ${previewFiles.value.reduce((sum, file) => sum + file.count, 0)} 处内容`);
    emit('changed');
    await search();
  } catch (cause) { replaceError.value = cause instanceof Error ? cause.message : '项目替换失败'; }
  finally { replacing.value = false; }
}
async function undo() {
  if (!lastApplied.value.length) return;
  try { await ElMessageBox.confirm(`撤销最近一次项目替换？将恢复 ${lastApplied.value.length} 个文件。`, '撤销项目替换', { confirmButtonText: '撤销替换', cancelButtonText: '取消', type: 'warning', closeOnClickModal: false }); } catch { return; }
  replacing.value = true; replaceError.value = '';
  try {
    await applyFiles(lastApplied.value, 'after');
    lastApplied.value = [];
    ElMessage.success('已撤销上次项目替换');
    emit('changed');
    await search();
  } catch (cause) { replaceError.value = cause instanceof Error ? cause.message : '撤销替换失败'; }
  finally { replacing.value = false; }
}
function focus() { queryInput.value?.focus(); }
defineExpose({ focus });
onBeforeUnmount(cancel);
</script>
<template>
  <div class="code-project-search">
    <form @submit.prevent="search">
      <div class="code-search-query"><input ref="queryInput" v-model="query" aria-label="搜索项目内容" placeholder="搜索项目内容" /><button type="button" :aria-pressed="caseSensitive" aria-label="区分大小写" title="区分大小写" @click="caseSensitive = !caseSensitive">Aa</button><button type="button" :aria-pressed="regex" aria-label="使用正则表达式" title="正则表达式" @click="regex = !regex">.*</button></div>
      <label>搜索范围<input v-model="directory" aria-label="搜索目录" placeholder="整个项目，例如 src" /></label>
      <label>包含文件<input v-model="include" aria-label="包含文件类型" placeholder="*.ts,*.vue 或 src/**" /></label>
      <label>排除文件<input v-model="exclude" aria-label="排除文件" placeholder="*.min.js,tests/**" /></label>
      <button type="button" class="code-replace-disclosure" :aria-expanded="replaceOpen" @click="replaceOpen = !replaceOpen"><CheckSquare :size="13" />替换选项</button>
      <div v-if="replaceOpen" class="code-project-replace"><input v-model="replacement" aria-label="项目替换为" placeholder="替换为；正则模式支持 $1 和 ${name}" /><div><button type="button" :disabled="replacing || locked || !selectedCount" @click="preview">预览替换 {{ selectedCount }} 处</button><button type="button" :disabled="!matches.length" @click="selectAll(selectedCount !== matches.length)">{{ selectedCount === matches.length ? '取消全选' : '全选' }}</button></div></div>
      <div class="code-search-controls"><button type="submit" :disabled="!query || busy || locked"><Search :size="13" />搜索</button><button v-if="busy" type="button" @click="cancel"><Square :size="12" />停止</button><button v-else-if="matches.length" type="button" @click="matches = []; selected = new Set(); searched = false"><X :size="13" />清除</button><button v-if="lastApplied.length" type="button" :disabled="replacing || locked" @click="undo"><RotateCcw :size="12" />撤销替换</button></div>
    </form>
    <p v-if="error" class="code-inline-error">{{ error }}</p>
    <p v-if="replaceError" class="code-inline-error">{{ replaceError }}</p>
    <p class="code-search-summary" aria-live="polite">{{ busy ? '正在搜索远程文件…' : searched ? `${matches.length} 处匹配 · ${groups.length} 个文件 · 已搜索 ${files} 个文件` : 'Enter 搜索，点击结果跳转到对应行' }}<span v-if="limited"> · 已达搜索上限，请缩小目录或文件范围</span><span v-if="skipped"> · {{ skipped }} 个文件无法读取或不是文本</span></p>
    <div class="code-content-search-results"><details v-for="[path, items] in groups" :key="path" open><summary :title="path"><input type="checkbox" :checked="items.every(isSelected)" :aria-label="`选择 ${relativeRemotePath(rootPath, path)} 的全部匹配`" @click.stop @change="toggleGroup(items)" /><FileTypeIcon :path="path" :size="13" />{{ relativeRemotePath(rootPath, path) }} <small>{{ items.length }}</small></summary><div class="code-content-match-row" v-for="(match, index) in items" :key="index"><input type="checkbox" :checked="isSelected(match)" :aria-label="`选择第 ${match.line} 行第 ${match.column} 列匹配`" @change="toggle(match)" /><button :aria-label="`${relativeRemotePath(rootPath, path)}:${match.line}:${match.column}`" @click="emit('open', path, match.line, match.column)"><span>{{ match.line }}</span><code>{{ match.text.slice(0, match.start) }}<mark>{{ match.text.slice(match.start, match.end) }}</mark>{{ match.text.slice(match.end) }}</code></button></div></details></div>
    <p v-if="searched && !busy && !matches.length && !error" class="code-panel-empty">没有匹配内容</p>
    <small class="code-search-summary">自动跳过依赖、构建目录、符号链接及二进制文件。</small>
    <CodeReplacePreviewDialog v-model="previewOpen" :files="previewFiles" :root-path="rootPath" :busy="replacing" @apply="apply" />
  </div>
</template>
<style scoped>
.code-replace-disclosure { display: flex; width: fit-content; align-items: center; gap: 5px; padding: 3px 5px; border: 0; background: transparent; color: var(--muted); font-size: 10px; }
.code-replace-disclosure:hover { color: var(--text); }
.code-project-replace { display: grid; gap: 6px; padding: 7px; border: 1px solid var(--line); border-radius: 3px; background: var(--surface-2); }
.code-project-replace > div { display: flex; gap: 5px; }
.code-project-replace > div button { flex: 1; border: 1px solid var(--line); font-size: 10px; }
.code-project-replace > div button:first-child { border-color: color-mix(in srgb, var(--accent) 65%, var(--line)); color: var(--accent); }
.code-search-summary input, .code-content-search-results summary input, .code-content-match-row > input { width: 13px; height: 13px; flex: 0 0 13px; padding: 0; accent-color: var(--accent); }
.code-content-search-results summary { display: flex; align-items: center; gap: 5px; }
.code-content-search-results summary :deep(.file-type-icon) { flex: 0 0 auto; }
.code-content-match-row { display: flex; align-items: center; gap: 4px; }
.code-content-match-row > button { min-width: 0; flex: 1; }
</style>
