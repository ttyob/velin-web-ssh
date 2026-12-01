<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue';
import { ElMessage } from 'element-plus';
import { Copy, GitCommitHorizontal, LoaderCircle } from '@lucide/vue';
import { createRemoteGit } from '../remoteGit';
import type { GitCommit } from '../git';
import { gitBlameCommand, parseGitBlameLines, sortGitCommitsNewestFirst, type GitTraceLine } from '../gitTrace';
import { useDialogReturnFocus } from '../composables/useDialogReturnFocus';
import CodeDiffView from './CodeDiffView.vue';

const props = defineProps<{ modelValue: boolean; hostID: string; repository: string; path: string; line: number; dirty: boolean }>();
const emit = defineEmits<{ 'update:modelValue': [value: boolean] }>();
const { restoreFocus } = useDialogReturnFocus(() => props.modelValue);
const git = createRemoteGit(props.hostID);
const trace = ref<GitTraceLine>();
const commits = ref<Array<GitCommit & { message: string }>>([]);
const selected = ref<GitCommit & { message: string }>();
const left = ref(''), right = ref(''), diffError = ref('');
const historyLoading = ref(false), diffLoading = ref(false), error = ref('');
let request = 0, diffRequest = 0;

const fileName = computed(() => props.path.split('/').at(-1) || props.path);
const authoredAt = computed(() => trace.value?.authorTime ? new Date(trace.value.authorTime * 1000).toLocaleString() : '');
const selectedAt = computed(() => selected.value?.date ? new Date(selected.value.date).toLocaleString() : '');
const selectedIsTrace = computed(() => selected.value?.hash === trace.value?.hash);
const baseLabel = computed(() => selectedIsTrace.value ? '当前行提交前' : '父提交');
const headLabel = computed(() => selectedIsTrace.value ? '当前行提交后' : '选中提交');

function selectCommit(commit: GitCommit & { message: string }) {
  if (selected.value?.hash === commit.hash) return;
  selected.value = commit;
  void loadDiff(commit);
}

async function loadDiff(commit: GitCommit & { message: string }) {
  const current = ++diffRequest;
  left.value = ''; right.value = ''; diffError.value = ''; diffLoading.value = true;
  try {
    const detail = await git.commitDetail(props.repository, commit.hash);
    const change = detail.files.find(file => file.path === props.path);
    const originalPath = change?.originalPath || props.path;
    const beforeRevision = detail.parents.length ? `${commit.hash}^` : '0';
    const [before, after] = await Promise.all([
      change?.status.startsWith('A') ? Promise.resolve({ content: '', exists: false }) : git.historyText(props.repository, originalPath, beforeRevision),
      change?.status.startsWith('D') ? Promise.resolve({ content: '', exists: false }) : git.historyText(props.repository, props.path, commit.hash),
    ]);
    if (current !== diffRequest) return;
    left.value = before.content;
    right.value = after.content;
  } catch (cause) {
    if (current === diffRequest) diffError.value = cause instanceof Error ? cause.message : '无法读取该提交中的文件差异';
  } finally {
    if (current === diffRequest) diffLoading.value = false;
  }
}

async function loadTrace() {
  if (!props.modelValue || !props.repository || !props.path) return;
  const current = ++request, currentDiff = ++diffRequest;
  error.value = ''; diffError.value = ''; trace.value = undefined; selected.value = undefined; commits.value = []; left.value = ''; right.value = '';
  try {
    const blame = parseGitBlameLines(await git.rootCommand(props.repository, gitBlameCommand(props.path, { start: props.line, count: 1 })));
    if (current !== request) return;
    trace.value = blame.find(item => item.line === props.line);
    if (!trace.value) throw new Error('当前行尚未提交，Git 中没有可追溯的历史记录');
    historyLoading.value = true;
    const history = await git.history(props.repository, { limit: 100, path: props.path });
    if (current !== request) return;
    commits.value = sortGitCommitsNewestFirst(history.map(commit => ({ ...commit, message: commit.subject })));
    selected.value = commits.value.find(commit => commit.hash === trace.value?.hash) || commits.value[0];
    if (selected.value && currentDiff === diffRequest) {
      await loadDiff(selected.value);
      await nextTick();
      document.querySelector<HTMLElement>('.git-trace-history-item.active')?.scrollIntoView({ block: 'nearest' });
    }
  } catch (cause) {
    if (current === request) error.value = cause instanceof Error ? cause.message : '无法读取当前行的 Git 追溯信息';
  } finally {
    if (current === request) historyLoading.value = false;
  }
}

function copyHash(hash = trace.value?.hash || '') {
  if (!hash) return;
  void navigator.clipboard.writeText(hash).then(() => ElMessage.success('提交哈希已复制')).catch(() => ElMessage.warning('浏览器无法访问剪贴板'));
}

function historyKey(event: KeyboardEvent, index: number) {
  const offset = event.key === 'ArrowDown' ? 1 : event.key === 'ArrowUp' ? -1 : event.key === 'Home' ? -index : event.key === 'End' ? commits.value.length - 1 - index : 0;
  if (!offset && !['Home', 'End'].includes(event.key)) return;
  event.preventDefault();
  const target = commits.value[Math.max(0, Math.min(commits.value.length - 1, index + offset))];
  if (!target) return;
  selectCommit(target);
  nextTick(() => document.querySelectorAll<HTMLElement>('.git-trace-history-item')[commits.value.indexOf(target)]?.focus());
}

watch(() => [props.modelValue, props.repository, props.path, props.line], () => { if (props.modelValue) void loadTrace(); });
</script>

<template>
  <el-dialog :model-value="modelValue" :title="`当前行 Git 追溯 · ${fileName}`" class="code-git-trace-dialog" width="min(1380px, calc(100vw - 24px))" top="4vh" append-to-body destroy-on-close :close-on-click-modal="true" @close-auto-focus="restoreFocus" @update:model-value="emit('update:modelValue', $event)">
    <div class="git-trace-shell">
      <p v-if="dirty" class="git-trace-notice">当前文件有未保存修改；追溯依据是磁盘中已保存的内容。</p>
      <p v-if="error" class="code-document-error" role="alert">{{ error }}</p>
      <div class="git-trace-layout">
        <aside class="git-trace-sidebar" aria-label="该文件的 Git 提交历史">
          <header><span><strong>提交历史</strong><small>最新优先</small></span><span v-if="historyLoading">读取中…</span><span v-else>{{ commits.length }} 条</span></header>
          <div class="git-trace-history" role="listbox" aria-label="按时间从新到旧排列的文件提交">
            <button v-for="(commit, index) in commits" :key="commit.hash" class="git-trace-history-item" :class="{ active: selected?.hash === commit.hash, traced: trace?.hash === commit.hash }" role="option" :aria-selected="selected?.hash === commit.hash" :title="commit.message" @click="selectCommit(commit)" @keydown="historyKey($event, index)">
              <span class="git-trace-item-title"><strong>{{ commit.subject || '无提交说明' }}</strong><em v-if="trace?.hash === commit.hash">当前行</em></span>
              <small>{{ new Date(commit.date).toLocaleString() }}</small>
              <span class="git-trace-item-foot"><span>{{ commit.author }}</span><code>{{ commit.shortHash }}</code></span>
            </button>
            <p v-if="!historyLoading && !commits.length && !error" class="code-panel-empty">该文件还没有 Git 提交历史</p>
          </div>
        </aside>

        <section class="git-trace-content">
          <template v-if="selected">
            <header class="git-trace-detail-heading">
              <div><GitCommitHorizontal :size="17" /><span><strong>{{ selected.subject || '无提交说明' }}</strong><small>{{ selected.author }} · {{ selectedAt }}</small></span></div>
              <button aria-label="复制提交哈希" title="复制完整提交哈希" @click="copyHash(selected.hash)"><Copy :size="14" />{{ selected.shortHash }}</button>
            </header>
            <div v-if="selectedIsTrace && trace" class="git-trace-line-focus">
              <span>第 {{ line }} 行的上次修改</span>
              <strong>{{ trace.summary || '（无提交说明）' }}</strong>
              <small>{{ trace.author }}{{ trace.authorMail ? ` <${trace.authorMail}>` : '' }} · {{ authoredAt }}</small>
            </div>
            <div class="git-trace-diff-heading"><span>该提交中此文件的修改</span><small>{{ path }}</small></div>
            <div class="git-trace-diff">
              <div v-if="diffLoading" class="git-trace-diff-loading"><LoaderCircle :size="18" />正在读取修改前后内容…</div>
              <p v-else-if="diffError" class="code-document-error" role="alert">{{ diffError }}</p>
              <CodeDiffView v-else :left="left" :right="right" :path="path" :state-key="`git-trace:${repository}:${selected.hash}:${path}`" :inline="false" :visible="modelValue" :left-label="`${baseLabel} · ${selected.shortHash}`" :right-label="`${headLabel} · ${selected.shortHash}`" />
            </div>
          </template>
          <div v-else-if="!historyLoading && !error" class="git-trace-empty">选择左侧提交查看该文件修改前后的内容</div>
        </section>
      </div>
    </div>
  </el-dialog>
</template>

<style>
.code-git-trace-dialog { display: flex; height: min(88dvh, 960px); min-height: 460px; flex-direction: column; overflow: hidden; }
.code-git-trace-dialog > .el-dialog__header { min-height: 38px; flex: 0 0 auto; margin: 0; padding: 8px 42px 8px 12px !important; border-bottom: 1px solid var(--line); }
.code-git-trace-dialog > .el-dialog__header .el-dialog__title { display: block; overflow: hidden; color: var(--text); font-size: 12px; font-weight: 500; text-overflow: ellipsis; white-space: nowrap; }
.code-git-trace-dialog > .el-dialog__header .el-dialog__headerbtn { top: 0; right: 0; width: 38px; height: 38px; }
.code-git-trace-dialog > .el-dialog__body { display: flex; min-height: 0; flex: 1; flex-direction: column; padding: 0 !important; overflow: hidden; }
.git-trace-shell { display: flex; min-height: 0; flex: 1; flex-direction: column; }
.git-trace-notice { flex: 0 0 auto; margin: 0; border-bottom: 1px solid var(--line); padding: 6px 10px; color: var(--muted); background: var(--surface); font-size: 11px; }
.git-trace-shell > .code-document-error { flex: 0 0 auto; margin: 0; border-bottom: 1px solid var(--line); }
.git-trace-layout { display: flex; min-height: 0; flex: 1; background: var(--bg); }
.git-trace-sidebar { display: flex; width: 320px; min-width: 260px; flex: 0 0 320px; flex-direction: column; border-right: 1px solid var(--line); background: var(--surface); }
.git-trace-sidebar > header { display: flex; min-height: 43px; flex: 0 0 auto; align-items: center; justify-content: space-between; gap: 8px; padding: 5px 10px; border-bottom: 1px solid var(--line); }
.git-trace-sidebar > header > span:first-child { display: grid; gap: 2px; }
.git-trace-sidebar > header strong { font-size: 12px; }
.git-trace-sidebar > header small, .git-trace-sidebar > header > span:last-child { color: var(--muted); font-size: 10px; }
.git-trace-history { min-height: 0; flex: 1; overflow: auto; }
.git-trace-history-item { display: grid; width: 100%; gap: 4px; border: 0; border-bottom: 1px solid var(--line); padding: 9px 10px; color: var(--text); background: transparent; text-align: left; cursor: pointer; }
.git-trace-history-item:hover, .git-trace-history-item:focus-visible { outline: none; background: var(--surface-2); }
.git-trace-history-item.active { background: var(--surface-2); box-shadow: inset 3px 0 var(--accent); }
.git-trace-item-title { display: flex; min-width: 0; align-items: center; justify-content: space-between; gap: 6px; }
.git-trace-item-title strong { min-width: 0; overflow: hidden; font-size: 11px; font-weight: 550; text-overflow: ellipsis; white-space: nowrap; }
.git-trace-item-title em { flex: none; border: 1px solid var(--line); padding: 1px 4px; color: var(--accent); font-size: 9px; font-style: normal; }
.git-trace-history-item > small, .git-trace-item-foot { color: var(--muted); font-size: 10px; }
.git-trace-item-foot { display: flex; min-width: 0; justify-content: space-between; gap: 8px; }
.git-trace-item-foot > span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.git-trace-item-foot code { flex: none; font-family: var(--font-mono, monospace); }
.git-trace-content { display: flex; min-width: 0; min-height: 0; flex: 1; flex-direction: column; }
.git-trace-detail-heading { display: flex; min-height: 50px; flex: 0 0 auto; align-items: center; justify-content: space-between; gap: 12px; padding: 7px 10px; border-bottom: 1px solid var(--line); background: var(--surface); }
.git-trace-detail-heading > div, .git-trace-detail-heading > button { display: flex; min-width: 0; align-items: center; gap: 7px; }
.git-trace-detail-heading > div > span { display: grid; min-width: 0; gap: 2px; }
.git-trace-detail-heading strong { overflow: hidden; font-size: 12px; text-overflow: ellipsis; white-space: nowrap; }
.git-trace-detail-heading small { color: var(--muted); font-size: 10px; }
.git-trace-detail-heading > button { flex: none; border: 1px solid var(--line); padding: 4px 6px; color: var(--text); background: transparent; cursor: pointer; font: 10px var(--font-mono, monospace); }
.git-trace-detail-heading > button:hover { background: var(--surface-2); }
.git-trace-line-focus { display: grid; flex: 0 0 auto; gap: 3px; border-bottom: 1px solid var(--line); padding: 7px 10px; background: color-mix(in srgb, var(--accent) 7%, var(--bg)); }
.git-trace-line-focus > span { color: var(--accent); font-size: 10px; }
.git-trace-line-focus > strong { font-size: 11px; font-weight: 550; }
.git-trace-line-focus > small { color: var(--muted); font-size: 10px; }
.git-trace-diff-heading { display: flex; min-height: 31px; flex: 0 0 auto; align-items: center; justify-content: space-between; gap: 12px; padding: 4px 10px; background: var(--bg); font-size: 10px; }
.git-trace-diff-heading small { min-width: 0; overflow: hidden; color: var(--muted); font: 9px var(--font-mono, monospace); text-overflow: ellipsis; white-space: nowrap; }
.git-trace-diff { display: flex; min-height: 0; flex: 1; flex-direction: column; overflow: hidden; }
.git-trace-diff > .code-diff-view { flex: 1; }
.git-trace-diff-loading { display: flex; flex: 1; align-items: center; justify-content: center; gap: 8px; color: var(--muted); font-size: 11px; }
.git-trace-diff-loading svg { animation: git-trace-spin 1s linear infinite; }
.git-trace-empty { display: grid; flex: 1; place-items: center; color: var(--muted); font-size: 12px; }
@keyframes git-trace-spin { to { transform: rotate(360deg); } }
@media (max-width: 760px) {
  .code-git-trace-dialog { height: min(90dvh, 900px); }
  .git-trace-layout { flex-direction: column; }
  .git-trace-sidebar { width: auto; max-height: 180px; min-width: 0; flex: 0 0 180px; border-right: 0; border-bottom: 1px solid var(--line); }
}
</style>
