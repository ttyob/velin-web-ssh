<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { GitBranch, GitMerge, GitPullRequest, RefreshCw, Search } from '@lucide/vue';
import { createRemoteGit, shellQuote } from '../remoteGit';
import { gitRemoteBranchParts, type GitBranch as GitBranchInfo, type GitRemote } from '../git';
import { useDialogReturnFocus } from '../composables/useDialogReturnFocus';

const props = defineProps<{ modelValue: boolean; hostId: string; repository: string; current: string; busy?: boolean }>();
const emit = defineEmits<{
  'update:modelValue': [value: boolean];
  confirm: [payload: { target: string; remote: boolean; push: boolean }];
}>();

type MergePreview = { ahead: number; behind: number; commits: Array<{ hash: string; subject: string }> };

const git = createRemoteGit(props.hostId);
const { restoreFocus } = useDialogReturnFocus(() => props.modelValue);
const loading = ref(false), error = ref('');
const branches = ref<GitBranchInfo[]>([]);
const remotes = ref<GitRemote[]>([]);
const query = ref('');
const selectedKey = ref('');
const preview = ref<MergePreview>();
const previewLoading = ref(false), previewError = ref('');
const pushAfter = ref(false);
let loadRequest = 0, previewRequest = 0;

const currentName = computed(() => props.current || branches.value.find(item => item.current && !item.remote)?.name || '');
const localNames = computed(() => new Set(branches.value.filter(item => !item.remote).map(item => item.name)));
const normalizedQuery = computed(() => query.value.trim().toLowerCase());
const localList = computed(() => branches.value
  .filter(item => !item.remote && item.name !== currentName.value && (!normalizedQuery.value || item.name.toLowerCase().includes(normalizedQuery.value)))
  .sort((left, right) => left.name.localeCompare(right.name)));
const remoteList = computed(() => branches.value
  .filter(item => item.remote && (!normalizedQuery.value || item.name.toLowerCase().includes(normalizedQuery.value)))
  .sort((left, right) => left.name.localeCompare(right.name)));
const selectedItem = computed(() => branches.value.find(item => keyOf(item) === selectedKey.value));
const selectedLocalName = computed(() => {
  const item = selectedItem.value;
  if (!item) return '';
  if (!item.remote) return item.name;
  return gitRemoteBranchParts(item.name, remotes.value)?.branch || item.name.slice(item.name.indexOf('/') + 1);
});
const selectedLocalExists = computed(() => Boolean(selectedLocalName.value) && localNames.value.has(selectedLocalName.value));
const canConfirm = computed(() => Boolean(selectedItem.value && preview.value && preview.value.ahead > 0 && !previewLoading.value && !props.busy && currentName.value));

function keyOf(item: GitBranchInfo) { return `${item.remote ? 'remote' : 'local'}:${item.name}`; }
function localExistsFor(item: GitBranchInfo) {
  const name = gitRemoteBranchParts(item.name, remotes.value)?.branch || item.name.slice(item.name.indexOf('/') + 1);
  return localNames.value.has(name);
}

async function loadBranches() {
  if (!props.repository) return;
  const token = ++loadRequest;
  loading.value = true; error.value = '';
  try {
    const [list, remoteList] = await Promise.all([git.branches(props.repository), git.remotes(props.repository)]);
    if (token !== loadRequest) return;
    branches.value = list;
    remotes.value = remoteList;
  } catch (cause) {
    if (token === loadRequest) error.value = cause instanceof Error ? cause.message : '无法读取分支列表';
  } finally {
    if (token === loadRequest) loading.value = false;
  }
}

function select(item: GitBranchInfo) {
  if (keyOf(item) === selectedKey.value) return;
  selectedKey.value = keyOf(item);
  void loadPreview();
}

async function loadPreview() {
  const item = selectedItem.value;
  const source = currentName.value;
  const token = ++previewRequest;
  preview.value = undefined; previewError.value = ''; previewLoading.value = false;
  if (!item || !source || !props.repository) return;
  const targetRef = item.remote ? `refs/remotes/${item.name}` : `refs/heads/${item.name}`;
  const sourceRef = `refs/heads/${source}`;
  previewLoading.value = true;
  try {
    const [counts, log] = await Promise.all([
      git.rootCommand(props.repository, `rev-list --left-right --count ${shellQuote(`${targetRef}...${sourceRef}`)}`),
      git.rootCommand(props.repository, `log --max-count=20 --format=%h%x09%s ${shellQuote(`${targetRef}..${sourceRef}`)}`),
    ]);
    if (token !== previewRequest) return;
    const [targetOnly = 0, sourceOnly = 0] = counts.trim().split(/\s+/).map(value => Number(value) || 0);
    preview.value = {
      ahead: sourceOnly,
      behind: targetOnly,
      commits: log.split(/\r?\n/).filter(Boolean).map(line => {
        const [hash = '', ...subject] = line.split('\t');
        return { hash, subject: subject.join('\t') };
      }).filter(commit => commit.hash),
    };
  } catch (cause) {
    if (token === previewRequest) previewError.value = cause instanceof Error ? cause.message : '无法读取分支差异';
  } finally {
    if (token === previewRequest) previewLoading.value = false;
  }
}

function submit() {
  const item = selectedItem.value;
  if (!item || !canConfirm.value) return;
  emit('confirm', { target: item.name, remote: item.remote, push: pushAfter.value });
  emit('update:modelValue', false);
}

watch(() => props.modelValue, value => {
  if (!value) { ++previewRequest; previewLoading.value = false; return; }
  selectedKey.value = '';
  preview.value = undefined;
  previewError.value = '';
  pushAfter.value = false;
  query.value = '';
  void loadBranches();
});

watch([() => props.repository, () => props.current], () => {
  if (!props.modelValue) return;
  selectedKey.value = '';
  preview.value = undefined;
  void loadBranches();
});
</script>

<template>
  <el-dialog :model-value="modelValue" class="code-merge-dialog" width="min(940px, calc(100vw - 24px))" top="6vh" append-to-body destroy-on-close :title="`合并分支 · ${currentName || '未知分支'}`" @close-auto-focus="restoreFocus" @update:model-value="emit('update:modelValue', $event)">
    <div class="merge-shell">
      <header class="merge-route">
        <span class="merge-node source"><GitBranch :size="13" /><span><small>当前分支</small><strong>{{ currentName || '未知' }}</strong></span></span>
        <GitMerge :size="17" class="merge-arrow" />
        <span class="merge-node target" :class="{ empty: !selectedItem }"><GitBranch :size="13" /><span><small>目标分支</small><strong>{{ selectedItem?.name || '请选择' }}</strong></span></span>
        <button class="merge-refresh" type="button" aria-label="刷新分支列表" title="刷新分支列表" :disabled="loading" @click="loadBranches"><RefreshCw :size="14" /></button>
      </header>
      <p v-if="error" class="merge-error" role="alert">{{ error }}</p>
      <div class="merge-layout">
        <aside class="merge-branches" aria-label="目标分支列表">
          <label class="merge-search"><Search :size="12" /><input v-model="query" aria-label="筛选目标分支" placeholder="筛选本地和远程分支" /><span>{{ localList.length + remoteList.length }}</span></label>
          <div class="merge-list" role="listbox">
            <section class="merge-group" role="group" aria-label="本地分支">
              <h4><span>本地分支</span><small>{{ localList.length }}</small></h4>
              <button v-for="item in localList" :key="item.name" type="button" role="option" :aria-selected="selectedKey === keyOf(item)" :class="{ active: selectedKey === keyOf(item) }" @click="select(item)">
                <GitBranch :size="13" /><span>{{ item.name }}</span>
              </button>
              <p v-if="!localList.length" class="merge-empty-row">没有匹配的本地分支</p>
            </section>
            <section class="merge-group" role="group" aria-label="远程分支">
              <h4><span>远程分支</span><small>{{ remoteList.length }}</small></h4>
              <button v-for="item in remoteList" :key="item.name" type="button" role="option" :aria-selected="selectedKey === keyOf(item)" :class="{ active: selectedKey === keyOf(item) }" @click="select(item)">
                <GitPullRequest :size="13" /><span>{{ item.name }}</span><em v-if="localExistsFor(item)">本地已存在</em>
              </button>
              <p v-if="!remoteList.length" class="merge-empty-row">没有匹配的远程分支</p>
            </section>
            <p v-if="loading" class="merge-empty-row">正在读取分支…</p>
          </div>
        </aside>

        <section class="merge-preview" aria-live="polite">
          <div v-if="!selectedItem" class="merge-placeholder">选择左侧的目标分支，查看将要合并的提交</div>
          <template v-else>
            <div class="merge-preview-head"><strong>{{ currentName }} → {{ selectedItem.name }}</strong><span>{{ selectedItem.remote ? '远程分支' : '本地分支' }}</span></div>
            <p v-if="selectedItem.remote && !selectedLocalExists" class="merge-note accent">本地还没有“{{ selectedLocalName }}”，合并时会先自动创建同名跟踪分支。</p>
            <p v-else-if="selectedItem.remote" class="merge-note">本地已有“{{ selectedLocalName }}”，将直接使用该本地分支作为合并目标。</p>
            <p class="merge-note">合并前会先切换到目标分支，并自动拉取该分支的最新代码。</p>
            <p v-if="previewLoading" class="merge-note">正在读取分支差异…</p>
            <p v-else-if="previewError" class="merge-error">{{ previewError }}</p>
            <template v-else-if="preview">
              <div class="merge-counts"><span>待合并 <strong>{{ preview.ahead }}</strong> 个提交</span><span>目标领先 <strong>{{ preview.behind }}</strong> 个提交</span></div>
              <p v-if="preview.ahead === 0" class="merge-note warn">当前分支没有领先目标分支的提交，合并不会产生新的提交。</p>
              <ul v-else class="merge-commits"><li v-for="commit in preview.commits" :key="commit.hash"><code>{{ commit.hash }}</code><span>{{ commit.subject }}</span></li></ul>
              <p v-if="preview.ahead > 0 && preview.behind > 0" class="merge-note">目标分支有独立提交，合并可能产生合并提交；如有冲突需手动处理。</p>
            </template>
          </template>
        </section>
      </div>
      <footer class="merge-footer">
        <label class="merge-push"><input v-model="pushAfter" type="checkbox" :disabled="busy" />合并成功后推送到远程</label>
        <div class="merge-actions"><button class="merge-cancel" type="button" @click="emit('update:modelValue', false)">取消</button><button class="merge-confirm" type="button" :disabled="!canConfirm" @click="submit">{{ busy ? '正在合并…' : '合并到此分支' }}</button></div>
      </footer>
    </div>
  </el-dialog>
</template>

<style>
.code-merge-dialog { display: flex; height: min(78dvh, 720px); min-height: 420px; flex-direction: column; overflow: hidden; }
.code-merge-dialog > .el-dialog__header { min-height: 38px; flex: 0 0 auto; margin: 0; padding: 8px 42px 8px 12px !important; border-bottom: 1px solid var(--line); }
.code-merge-dialog > .el-dialog__header .el-dialog__title { display: block; overflow: hidden; color: var(--text); font-size: 12px; font-weight: 500; text-overflow: ellipsis; white-space: nowrap; }
.code-merge-dialog > .el-dialog__header .el-dialog__headerbtn { top: 0; right: 0; width: 38px; height: 38px; }
.code-merge-dialog > .el-dialog__body { display: flex; min-height: 0; flex: 1; flex-direction: column; padding: 0 !important; overflow: hidden; }
.merge-shell { display: flex; min-height: 0; flex: 1; flex-direction: column; background: var(--bg); }
.merge-route { display: flex; flex: 0 0 auto; align-items: center; gap: 8px; border-bottom: 1px solid var(--line); padding: 8px 10px; background: var(--surface); }
.merge-node { display: flex; min-width: 0; align-items: center; gap: 6px; border: 1px solid var(--line-strong); padding: 4px 8px; }
.merge-node > span { display: grid; min-width: 0; gap: 1px; }
.merge-node small { color: var(--muted); font-size: 9px; }
.merge-node strong { overflow: hidden; color: var(--text); font: 11px var(--font-mono, monospace); text-overflow: ellipsis; white-space: nowrap; }
.merge-node.target { border-color: color-mix(in srgb, var(--accent) 55%, var(--line)); }
.merge-node.target strong { color: var(--accent); }
.merge-node.target.empty strong { color: var(--muted); }
.merge-arrow { flex: none; color: var(--muted); }
.merge-refresh { display: flex; width: 24px; height: 24px; flex: none; align-items: center; justify-content: center; margin-left: auto; border: 1px solid var(--line); background: transparent; color: var(--muted); cursor: pointer; }
.merge-refresh:hover:not(:disabled) { color: var(--text); background: var(--surface-2); }
.merge-refresh:disabled { opacity: .5; cursor: default; }
.merge-layout { display: flex; min-height: 0; flex: 1; }
.merge-branches { display: flex; width: 320px; min-width: 250px; flex: 0 0 320px; flex-direction: column; border-right: 1px solid var(--line); background: var(--surface); }
.merge-search { display: flex; flex: 0 0 auto; align-items: center; gap: 6px; border-bottom: 1px solid var(--line); padding: 6px 9px; color: var(--muted); }
.merge-search input { min-width: 0; flex: 1; border: 0; background: transparent; color: var(--text); font-size: 11px; outline: none; }
.merge-search span { flex: none; font-size: 9px; }
.merge-list { min-height: 0; flex: 1; overflow: auto; }
.merge-group h4 { display: flex; align-items: center; justify-content: space-between; margin: 0; border-bottom: 1px solid var(--line); padding: 5px 9px; color: var(--muted); background: var(--bg); font-size: 10px; font-weight: 500; }
.merge-group h4 small { font-size: 9px; }
.merge-group button { display: flex; width: 100%; min-height: 29px; align-items: center; gap: 7px; border: 0; border-bottom: 1px solid var(--line); padding: 4px 9px; color: var(--text); background: transparent; text-align: left; cursor: pointer; font: 11px var(--font-mono, monospace); }
.merge-group button:hover, .merge-group button:focus-visible { outline: none; background: var(--surface-2); }
.merge-group button.active { background: var(--surface-2); box-shadow: inset 3px 0 var(--accent); color: var(--accent); }
.merge-group button > span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.merge-group button > svg { flex: none; color: var(--muted); }
.merge-group button em { flex: none; margin-left: auto; border: 1px solid var(--line); padding: 0 4px; color: var(--muted); font-size: 9px; font-style: normal; }
.merge-empty-row { margin: 0; padding: 8px 9px; color: var(--muted); font-size: 10px; }
.merge-placeholder { display: grid; flex: 1; place-items: center; color: var(--muted); font-size: 12px; }
.merge-preview { display: flex; min-width: 0; min-height: 0; flex: 1; flex-direction: column; gap: 8px; overflow: auto; padding: 10px; }
.merge-preview-head { display: flex; align-items: center; justify-content: space-between; gap: 10px; border-bottom: 1px solid var(--line); padding-bottom: 7px; }
.merge-preview-head strong { min-width: 0; overflow: hidden; font: 12px var(--font-mono, monospace); text-overflow: ellipsis; white-space: nowrap; }
.merge-preview-head span { flex: none; border: 1px solid var(--line); padding: 1px 5px; color: var(--muted); font-size: 9px; }
.merge-note { margin: 0; border: 1px solid var(--line); padding: 6px 8px; color: var(--muted); font-size: 11px; line-height: 1.55; }
.merge-note.accent { border-color: color-mix(in srgb, var(--accent) 45%, var(--line)); color: var(--text); background: color-mix(in srgb, var(--accent) 7%, var(--bg)); }
.merge-note.warn { border-color: color-mix(in srgb, #d08a4a 55%, var(--line)); color: #d9a468; }
.merge-error { margin: 0; border: 1px solid #784b47; padding: 6px 9px; color: #e6aaa4; background: #321f1e; font-size: 11px; }
.merge-counts { display: flex; flex-wrap: wrap; gap: 6px; }
.merge-counts span { border: 1px solid var(--line); padding: 4px 8px; color: var(--muted); font-size: 10px; }
.merge-counts strong { color: var(--text); }
.merge-commits { min-height: 0; flex: 1; overflow: auto; margin: 0; border: 1px solid var(--line); padding: 0; list-style: none; }
.merge-commits li { display: flex; gap: 8px; align-items: center; border-top: 1px solid var(--line); padding: 5px 8px; font-size: 11px; }
.merge-commits li:first-child { border-top: 0; }
.merge-commits code { flex: 0 0 56px; color: var(--accent); font: 10px var(--font-mono, monospace); }
.merge-commits span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.merge-footer { display: flex; flex: 0 0 auto; align-items: center; justify-content: space-between; gap: 12px; border-top: 1px solid var(--line); padding: 8px 10px; background: var(--surface); }
.merge-push { display: flex; align-items: center; gap: 7px; color: var(--muted); font-size: 11px; cursor: pointer; }
.merge-push input { accent-color: var(--accent); }
.merge-actions { display: flex; gap: 6px; }
.merge-cancel, .merge-confirm { min-height: 28px; border: 1px solid var(--line-strong); padding: 4px 12px; color: var(--text); background: var(--surface-2); cursor: pointer; font: 11px var(--font-ui, sans-serif); }
.merge-confirm { border-color: var(--accent); background: var(--accent); color: var(--accent-contrast, #fff); }
.merge-confirm:disabled { opacity: .5; cursor: default; }
@media (max-width: 760px) {
  .merge-layout { flex-direction: column; }
  .merge-branches { width: auto; max-height: 210px; min-width: 0; flex: 0 0 210px; border-right: 0; border-bottom: 1px solid var(--line); }
}
</style>
