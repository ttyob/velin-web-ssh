<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, nextTick, ref, watch } from 'vue';
import { CheckSquare, RotateCcw, Search, Square, X, ChevronRight, ChevronsDownUp, ChevronsUpDown, SlidersHorizontal, ArrowDown, ArrowUp } from '@lucide/vue';
import { ElMessage, ElMessageBox } from 'element-plus';
import { streamProjectSearch, type ProjectMatch as Match, type ProjectSearchHighlight } from '../projectSearch';
import { createRemoteFiles, relativeRemotePath, withinRemotePath, joinRemotePath } from '../remoteFiles';
import { buildProjectReplacement } from '../projectReplace';
import { addWorkspaceSnapshot } from '../workspaceStorage';
import CodeReplacePreviewDialog, { type ReplacePreviewFile } from './CodeReplacePreviewDialog.vue';
import FileTypeIcon from './FileTypeIcon.vue';
const props = defineProps<{ hostID: string; sessionID: string; rootPath: string; stateKey: string; locked?: boolean }>();
const emit = defineEmits<{ open: [path: string, line: number, column: number, length: number, search: ProjectSearchHighlight]; changed: [path?: string] }>();
const query = ref(''), directory = ref(''), include = ref(''), exclude = ref(''), caseSensitive = ref(false), regex = ref(false);
const busy = ref(false), error = ref(''), searched = ref(false), limited = ref(false), files = ref(0), matches = ref<Match[]>([]);
const filtersOpen = ref(false), includeIgnored = ref(false), hidden = ref(false), limit = ref(5000);
const elapsed = ref(0), stopped = ref(false), warnings = ref<string[]>([]);
const panelElement = ref<HTMLElement>();
const visibleFiles = ref(100), visibleRows = ref<Record<string, number>>({});
const collapsed = ref(new Set<string>()), active = ref('');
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
function cancel() { generation++; controller?.abort(); if (busy.value) stopped.value = true; busy.value = false; }
function clear() { cancel(); previewOpen.value = false; replaceError.value = ''; visibleFiles.value = 100; visibleRows.value = {};  matches.value = []; selected.value = new Set(); error.value = ''; warnings.value = []; searched.value = false; limited.value = false; files.value = 0; elapsed.value = 0; stopped.value = false; active.value = ''; }
function fold(path: string) { const next = new Set(collapsed.value); if (next.has(path)) next.delete(path); else next.add(path); collapsed.value = next; }
function foldAll() { collapsed.value = collapsed.value.size ? new Set() : new Set(groups.value.map(([path]) => path)); }
function openMatch(match: Match) { active.value = matchKey(match); emit('open', match.path, match.line, match.column, match.end - match.start, { query: query.value, caseSensitive: caseSensitive.value, regex: regex.value }); }
function navigate(direction: number) {
  if (!matches.value.length) return;
  const index = matches.value.findIndex(match => matchKey(match) === active.value);
  const match = matches.value[(index + direction + matches.value.length) % matches.value.length]!;
  const next = new Set(collapsed.value); next.delete(match.path); collapsed.value = next;
  visibleFiles.value = Math.max(visibleFiles.value, groups.value.findIndex(([path]) => path === match.path) + 1);
  const group = groups.value.find(([path]) => path === match.path);
  if (group) visibleRows.value[match.path] = Math.max(visibleRows.value[match.path] || 100, group[1].indexOf(match) + 1);
  openMatch(match);
  void nextTick(() => panelElement.value?.querySelector('.code-content-match-row.active')?.scrollIntoView({ block: 'nearest' }));
}
watch([query, directory, include, exclude, caseSensitive, regex, includeIgnored, hidden, () => props.rootPath, () => props.hostID, () => props.sessionID], clear, { flush: 'sync' });
watch(() => props.locked, value => { if (value) cancel(); });
function searchOnEnter(event: KeyboardEvent) { if (event.isComposing || !(event.target instanceof HTMLInputElement) || event.target.type === 'checkbox') return; event.preventDefault(); void search(); }
async function search() {
  clear(); if (!query.value || props.locked) return;
  const root = directory.value.trim() ? directory.value.startsWith('/') ? directory.value.trim() : joinRemotePath(props.rootPath, directory.value.trim()) : props.rootPath;
  if (root.split('/').includes('..') || !withinRemotePath(props.rootPath, root)) { error.value = '搜索目录必须在当前工作区内'; return; }
  const request = ++generation; controller = new AbortController(); busy.value = true; searched.value = true; collapsed.value = new Set();
  try {
    await streamProjectSearch(`/api/sftp/${encodeURIComponent(props.hostID)}/search/stream?session=${encodeURIComponent(props.sessionID)}`, { root, query: query.value, include: include.value, exclude: exclude.value, caseSensitive: caseSensitive.value, regex: regex.value, includeIgnored: includeIgnored.value, hidden: hidden.value, limit: limit.value }, controller.signal, event => {
      if (request !== generation) return;
      if (event.type === 'matches' && event.matches) { matches.value.push(...event.matches); const next = new Set(selected.value); for (const match of event.matches) next.add(matchKey(match)); selected.value = next; }
      if (event.files !== undefined) files.value = event.files;
      if (event.elapsedMs !== undefined) elapsed.value = event.elapsedMs;
      if (event.message && warnings.value.length < 10) warnings.value.push(event.message);
      if (event.type === 'done') limited.value = !!event.limited;
    });
  } catch (cause) { if (request === generation) error.value = cause instanceof Error ? cause.message : '搜索失败'; }
  finally { if (request === generation) busy.value = false; }
}
function more() { limit.value = Math.min(100000, limit.value * 2); void search(); }
async function preview() {
  replaceError.value = '';
  if (busy.value || stopped.value || error.value) { replaceError.value = '请等待搜索完整结束后再预览替换'; return; }
  if (!selectedCount.value) { replaceError.value = '请至少勾选一处要替换的匹配'; return; }
  const previewGeneration = generation;
  replacing.value = true;
  try {
    const byPath = new Map<string, Match[]>();
    for (const match of matches.value) if (isSelected(match)) byPath.set(match.path, [...(byPath.get(match.path) || []), match]);
    const previews: ReplacePreviewFile[] = [];
    for (const [path, items] of byPath) {
      const current = await remote.read(path);
      if (previewGeneration !== generation) return;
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
function searchKey(event: KeyboardEvent) {
  if (event.key !== 'F4' || event.altKey || event.ctrlKey || event.metaKey || props.locked || !panelElement.value?.getClientRects().length || !matches.value.length) return;
  event.preventDefault(); event.stopPropagation(); navigate(event.shiftKey ? -1 : 1);
}
onMounted(() => window.addEventListener('keydown', searchKey, true));
onBeforeUnmount(() => { cancel(); window.removeEventListener('keydown', searchKey, true); });
</script>
<template>
  <div ref="panelElement" class="code-project-search">
    <form @submit.prevent="search" @keydown.enter="searchOnEnter">
      <div class="search-heading"><strong>项目搜索</strong><div><button v-if="busy" type="button" title="停止搜索" aria-label="停止搜索" @click="cancel"><Square :size="13" /></button><button v-if="searched" type="button" aria-label="清除搜索结果" title="清除结果" @click="clear"><X :size="14" /></button><button v-if="lastApplied.length" type="button" :disabled="replacing || locked" title="撤销替换" aria-label="撤销替换" @click="undo"><RotateCcw :size="14" /></button><button type="button" :aria-expanded="filtersOpen" title="搜索范围与筛选" aria-label="搜索范围与筛选" @click="filtersOpen = !filtersOpen"><SlidersHorizontal :size="15" /></button><button type="button" :aria-expanded="replaceOpen" title="替换" aria-label="展开替换" @click="replaceOpen = !replaceOpen"><CheckSquare :size="15" /></button></div></div>
      <div class="code-search-query"><Search :size="14" /><input ref="queryInput" v-model="query" aria-label="搜索项目内容" placeholder="搜索内容，Enter 开始" /><button type="button" :aria-pressed="caseSensitive" aria-label="区分大小写" title="区分大小写" @click="caseSensitive = !caseSensitive">Aa</button><button type="button" :aria-pressed="regex" aria-label="使用正则表达式" title="正则表达式" @click="regex = !regex">.*</button></div>
      <div v-if="filtersOpen" class="search-filters">
        <label>搜索目录<input v-model="directory" aria-label="搜索目录" placeholder="整个项目，例如 src" /></label>
        <label>包含文件<input v-model="include" aria-label="包含文件类型" placeholder="*.ts,*.vue 或 src/**" /></label>
        <label>排除文件<input v-model="exclude" aria-label="排除文件" placeholder="*.min.js,tests/**" /></label>
        <div class="search-checks"><label><input v-model="includeIgnored" type="checkbox" />包含忽略文件</label><label><input v-model="hidden" type="checkbox" />包含隐藏文件</label></div>
        <label>结果展示上限<select v-model.number="limit"><option :value="5000">5,000 处</option><option :value="10000">10,000 处</option><option :value="20000">20,000 处</option><option :value="50000">50,000 处</option><option :value="100000">100,000 处</option></select></label>
      </div>
      <div v-if="replaceOpen" class="code-project-replace"><input v-model="replacement" aria-label="项目替换为" placeholder="替换为…" /><div><button type="button" :disabled="busy || stopped || !!error || replacing || locked || !selectedCount" @click="preview">预览替换 {{ selectedCount }} 处</button><button type="button" :disabled="!matches.length" @click="selectAll(selectedCount !== matches.length)">{{ selectedCount === matches.length ? '取消全选' : '全选' }}</button></div><small>先预览差异，再确认写入远程文件。</small></div>
    </form>
    <p v-if="error" class="search-notice search-error" role="alert">{{ error }}</p>
    <p v-if="replaceError" class="search-notice search-error" role="alert">{{ replaceError }}</p>
    <details v-if="warnings.length" class="search-notice"><summary>搜索提示 · {{ warnings.length }}</summary><p v-for="(warning, index) in warnings" :key="index">{{ warning }}</p></details>
    <div v-if="searched" class="search-results-toolbar"><div aria-live="polite"><strong>{{ matches.length.toLocaleString() }}</strong> 处 · {{ groups.length }} 个文件<span :class="{ 'search-running': busy }">{{ busy ? '搜索中' : stopped ? '已停止 · 结果不完整' : error ? '搜索未完成' : limited ? '已达展示上限' : '搜索完成' }} · {{ (elapsed / 1000).toFixed(1) }}s</span></div><div v-if="matches.length" class="search-result-actions"><button type="button" title="上一处（Shift+F4）" aria-label="上一处匹配" @click="navigate(-1)"><ArrowUp :size="14" /></button><button type="button" title="下一处（F4）" aria-label="下一处匹配" @click="navigate(1)"><ArrowDown :size="14" /></button><button type="button" :title="collapsed.size ? '全部展开' : '全部收起'" :aria-label="collapsed.size ? '全部展开' : '全部收起'" @click="foldAll"><ChevronsUpDown v-if="collapsed.size" :size="14" /><ChevronsDownUp v-else :size="14" /></button></div></div>
    <div v-if="limited" class="search-notice">已展示 {{ matches.length.toLocaleString() }} 处，远程搜索已停止。可缩小范围{{ limit < 100000 ? '，或提高上限重新搜索。' : '后重新搜索。' }}<button v-if="limit < 100000" type="button" :disabled="busy || locked" @click="more">提高至 {{ Math.min(100000, limit * 2).toLocaleString() }} 处并重搜</button></div>
    <div class="code-content-search-results" role="list" aria-label="搜索结果">
      <section v-for="[path, items] in groups.slice(0, visibleFiles)" :key="path" class="search-file-group" role="listitem">
        <div class="search-file-heading"><input v-if="replaceOpen" type="checkbox" :checked="items.every(isSelected)" :aria-label="`选择 ${relativeRemotePath(rootPath, path)} 的全部匹配`" @change="toggleGroup(items)" /><button type="button" :aria-expanded="!collapsed.has(path)" :title="relativeRemotePath(rootPath, path)" @click="fold(path)"><ChevronRight :size="13" :class="{ expanded: !collapsed.has(path) }" /><FileTypeIcon :path="path" :size="14" /><span class="search-file-label"><strong>{{ path.split('/').pop() }}</strong><small>{{ relativeRemotePath(rootPath, path).includes('/') ? relativeRemotePath(rootPath, path).split('/').slice(0, -1).join('/') : '.' }}</small></span><span class="search-file-count">{{ items.length }}</span></button></div>
        <div v-if="!collapsed.has(path)" class="search-file-matches"><div v-for="match in items.slice(0, visibleRows[path] || 100)" :key="matchKey(match)" class="code-content-match-row" :class="{ active: active === matchKey(match) }"><input v-if="replaceOpen" type="checkbox" :checked="isSelected(match)" :aria-label="`选择第 ${match.line} 行第 ${match.column} 列匹配`" @change="toggle(match)" /><button type="button" :title="`${relativeRemotePath(rootPath, path)}:${match.line}:${match.column}\n${match.text}`" :aria-label="`${relativeRemotePath(rootPath, path)}:${match.line}:${match.column}`" @click="openMatch(match)"><span class="search-line-number">{{ match.line }}</span><code>{{ match.text.slice(0, match.start) }}<mark>{{ match.text.slice(match.start, match.end) }}</mark>{{ match.text.slice(match.end) }}</code></button></div><button v-if="items.length > (visibleRows[path] || 100)" type="button" class="search-show-more" @click="visibleRows[path] = (visibleRows[path] || 100) + 100">再显示 {{ Math.min(100, items.length - (visibleRows[path] || 100)) }} 处匹配（剩余 {{ items.length - (visibleRows[path] || 100) }} 处）</button></div>
      </section>
      <button v-if="groups.length > visibleFiles" type="button" class="search-show-more" @click="visibleFiles += 100">再显示 {{ Math.min(100, groups.length - visibleFiles) }} 个文件（剩余 {{ groups.length - visibleFiles }} 个）</button>
    </div>
    <div v-if="!matches.length && !error" class="search-empty"><Search :size="26" /><strong>{{ busy ? '正在远程主机搜索…' : stopped ? '搜索已停止' : searched ? '没有找到匹配内容' : '搜索项目中的内容' }}</strong><p>{{ busy ? '结果会陆续显示，可随时停止。' : searched ? '检查目录与筛选条件，也可以包含忽略文件或隐藏文件重试。' : '输入关键词后按 Enter，结果按文件分组。' }}</p></div>
    <CodeReplacePreviewDialog v-model="previewOpen" :files="previewFiles" :root-path="rootPath" :busy="replacing" @apply="apply" />
  </div>
</template>
<style scoped>
.code-project-search { padding: 8px 10px 14px; }
.search-heading, .search-heading > div, .search-results-toolbar, .search-result-actions { display: flex; align-items: center; gap: 5px; }
.search-heading { justify-content: space-between; margin-bottom: 2px; }
.search-heading strong { font-size: 12px; font-weight: 600; }
.search-heading button, .search-result-actions button { padding: 5px; border: 0; background: transparent; color: var(--muted); }
button:hover { color: var(--text); background: var(--surface-2); }
.search-heading button[aria-expanded="true"] { color: var(--accent); background: var(--surface-2); }
.code-search-query { padding-left: 7px; min-height: 33px; border-radius: 5px; }
.code-search-query > svg { flex-shrink: 0; color: var(--muted); }
.code-search-query:focus-within { border-color: var(--accent); }
.code-search-query input { min-width: 0; width: 100%; padding: 7px 5px; font-size: 12px; }
.code-search-query button { font-size: 11px; margin-right: 3px; }
.search-filters { display: grid; gap: 8px; padding: 10px; background: var(--surface-2); border: 1px solid var(--line); border-radius: 5px; }
.search-filters > label { display: grid; gap: 4px; font-size: 11px; color: var(--muted); }
.search-filters input, .search-filters select, .code-project-replace > input { min-width: 0; width: 100%; padding: 6px 7px; border: 1px solid var(--line); border-radius: 4px; background: var(--bg); color: var(--text); font-size: 11px; }
.search-checks { display: flex; flex-wrap: wrap; gap: 8px; }
.search-checks label { display: flex; align-items: center; gap: 4px; font-size: 11px; }
.search-checks input, .search-file-heading > input, .code-content-match-row > input { width: 13px; height: 13px; padding: 0; flex: 0 0 13px; accent-color: var(--accent); }
.search-results-toolbar { justify-content: space-between; border-top: 1px solid var(--line); padding: 9px 0; color: var(--muted); font-size: 11px; }
.search-results-toolbar strong { color: var(--text); }
.search-results-toolbar > div:first-child > span { display: block; margin-top: 4px; font-size: 10px; }
.search-running { color: var(--accent); }
.search-result-actions { flex-shrink: 0; gap: 0; }
.search-file-group { margin-bottom: 5px; }
.search-file-heading { display: flex; align-items: center; gap: 5px; }
.search-file-heading > button { min-width: 0; display: flex; align-items: center; justify-content: flex-start; gap: 6px; width: 100%; padding: 7px 4px; text-align: left; border: 0; border-radius: 4px; background: var(--surface-2); color: var(--text); }
.search-file-heading svg, .search-file-heading :deep(.file-type-icon) { flex-shrink: 0; }
.search-file-heading .expanded { transform: rotate(90deg); }
.search-file-heading .search-file-label { width: auto; text-align: left; font-family: inherit; color: var(--text); display: grid; flex: 1; min-width: 0; gap: 2px; }
.search-file-label strong { font-size: 12px; font-weight: 500; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.search-file-label small { font-size: 10px; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.search-file-heading .search-file-count { width: auto; min-width: 20px; padding: 1px 5px; border-radius: 8px; background: var(--bg); font-size: 10px; color: var(--muted); text-align: center; }
.search-file-matches { padding: 3px 0; }
.code-content-match-row { display: flex; align-items: center; gap: 4px; border-radius: 3px; }
.code-content-match-row:hover, .code-content-match-row.active { background: color-mix(in srgb, var(--accent) 10%, var(--surface)); }
.code-content-match-row.active { box-shadow: inset 2px 0 var(--accent); }
.code-content-match-row > button { display: flex; align-items: baseline; justify-content: flex-start; gap: 10px; flex: 1; min-width: 0; width: 100%; padding: 5px 5px 5px 8px; border: 0; text-align: left; background: transparent; color: var(--text); }
.code-content-match-row .search-line-number { width: 32px; flex-shrink: 0; text-align: right; font: 10px/1.6 monospace; color: var(--muted); }
.code-content-match-row code { min-width: 0; font: 11px/1.6 monospace; overflow: hidden; text-overflow: ellipsis; white-space: pre; }
.code-content-match-row mark { border-radius: 2px; color: var(--text); background: color-mix(in srgb, var(--accent) 28%, transparent); }
.search-notice { margin: 6px 0; padding: 8px; border: 1px solid var(--line); border-radius: 4px; color: var(--muted); font-size: 11px; line-height: 1.6; overflow-wrap: anywhere; }
.search-notice summary { cursor: pointer; }
.search-notice p { margin: 5px 0; white-space: pre-wrap; }
.search-notice button { display: block; margin-top: 6px; font-size: 11px; color: var(--accent); }
.search-error { color: var(--danger, #dc6464); }
.search-empty { display: flex; flex-direction: column; align-items: center; padding: 35px 12px; color: var(--muted); text-align: center; gap: 12px; }
.search-empty strong { font-size: 12px; font-weight: 500; color: var(--text); }
.search-empty p { font-size: 11px; line-height: 1.8; margin: 0; }
.search-show-more { width: 100%; padding: 8px; border: 0; color: var(--accent); background: transparent; text-align: left; font-size: 11px; }
.code-project-replace { display: grid; gap: 6px; padding: 8px; border: 1px solid var(--line); border-radius: 4px; background: var(--surface-2); }
.code-project-replace > div { display: flex; gap: 5px; }
.code-project-replace > div button { flex: 1; border: 1px solid var(--line); font-size: 11px; padding: 5px; }
.code-project-replace small { color: var(--muted); font-size: 10px; }
</style>
