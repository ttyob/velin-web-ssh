<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { ElMessage, type TreeInstance } from "element-plus";
import { ChevronRight, ChevronsDownUp, ChevronsUpDown, CodeXml, Copy, FileDiff, FileX2, FolderOpen, FolderTree, List, Minus, Plus, RefreshCw, ShieldOff } from "@lucide/vue";
import { buildGitChangeTree, type GitChange, type GitTreeNode } from "../git";
import { fileName, joinRemotePath } from "../remoteFiles";
import { contextMenuKey, contextMenuPosition } from "../contextMenu";
import CodeGitChangeRow from "./CodeGitChangeRow.vue";
import CodeGitDirectoryRow from "./CodeGitDirectoryRow.vue";
import FileTypeIcon from "./FileTypeIcon.vue";
const props = defineProps<{ changes: GitChange[]; group: "staged" | "worktree" | "changes"; busy: boolean; tree: boolean; storageKey?: string; ignoredPaths?: Set<string>; repository?: string }>();
const emit = defineEmits<{ compare: [GitChange]; edit: [GitChange]; toggle: [GitChange]; discard: [GitChange]; ignore: [GitChange]; directoryToggle: [path: string, changes: GitChange[]]; directoryDiscard: [path: string, changes: GitChange[]]; directoryIgnore: [path: string]; reveal: [path: string]; openDirectory: [path: string]; refresh: []; toggleAll: []; toggleView: [] }>();
const treeElement = ref<TreeInstance>();
const collapsed = ref<string[]>([]);
const groupOpen = ref(true);
const directories = computed(() => buildGitChangeTree(props.changes));
watch(() => props.storageKey, () => {
  collapsed.value = [];
  try { const saved = JSON.parse(localStorage.getItem(props.storageKey || '') || '[]'); if (Array.isArray(saved)) collapsed.value = saved.filter(item => typeof item === 'string'); } catch { /* Optional preference. */ }
}, { immediate: true });
function persist() { try { if (props.storageKey) localStorage.setItem(props.storageKey, JSON.stringify(collapsed.value)); } catch { /* Optional preference. */ } }
function directoryIDs(nodes: GitTreeNode[]): string[] {
  return nodes.flatMap(node => node.directory ? [node.id, ...directoryIDs(node.children || [])] : []);
}
const expanded = computed(() => {
  const hidden = new Set(collapsed.value), keys: string[] = [];
  const walk = (nodes: GitTreeNode[]) => {
    for (const node of nodes) {
      if (!node.directory || hidden.has(node.id)) continue;
      keys.push(node.id); walk(node.children || []);
    }
  };
  walk(directories.value); return keys;
});
function expandDirectory(data: GitTreeNode) { collapsed.value = collapsed.value.filter(id => id !== data.id); persist(); }
function collapseDirectories(ids: string[]) {
  for (const id of ids) {
    const node = treeElement.value?.getNode(id);
    if (node) node.expanded = false;
  }
  collapsed.value = [...new Set([...collapsed.value, ...ids])]; persist();
}
function collapseDirectory(data: GitTreeNode) { collapseDirectories(directoryIDs([data])); }
function toggleDirectories() {
  if (expanded.value.length) collapseDirectories(directoryIDs(directories.value));
  else { collapsed.value = []; persist(); }
}
const hasDirectories = computed(() => directories.value.some(node => node.directory));
type MenuTarget = { kind: 'file'; change: GitChange } | { kind: 'directory'; node: GitTreeNode };
const menu = ref<(MenuTarget & { x: number; y: number })>();
const menuElement = ref<HTMLElement>();
let changeElement: HTMLElement | undefined;
const menuPath = computed(() => !menu.value ? '' : menu.value.kind === 'file' ? menu.value.change.path : menu.value.node.id.slice(4));
const menuChange = computed(() => menu.value?.kind === 'file' ? menu.value.change : undefined);
const directoryChanges = computed(() => props.changes.filter(change => change.path.startsWith(`${menuPath.value}/`)));
const directoryConflicts = computed(() => directoryChanges.value.some(change => change.index === 'U' || change.worktree === 'U' || ['AA', 'DD'].includes(change.index + change.worktree)));
function closeActions(restore = false) { const target = changeElement; menu.value = undefined; if (restore) target?.focus(); }
function actionKey(event: KeyboardEvent) { contextMenuKey(event, menuElement.value, () => closeActions(true)); }
async function openMenu(target: MenuTarget, position: { x: number; y: number }, event?: MouseEvent | KeyboardEvent) {
  const element = event?.target as HTMLElement | undefined;
  const selector = target.kind === 'file' ? '.code-change-file' : '.code-git-directory';
  changeElement = element?.closest<HTMLElement>(selector) || (event?.currentTarget as HTMLElement | undefined)?.querySelector<HTMLElement>(selector) || undefined;
  menu.value = { ...target, ...position };
  await nextTick();
  if (!menu.value || !menuElement.value) return;
  menu.value = { ...menu.value, ...contextMenuPosition(menu.value, menuElement.value) };
  menuElement.value.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus({ preventScroll: true });
}
function openFromContext(change: GitChange, position: { x: number; y: number }, event?: MouseEvent | KeyboardEvent) { void openMenu({ kind: 'file', change }, position, event); }
function openDirectoryContext(node: GitTreeNode, position: { x: number; y: number }, event?: MouseEvent | KeyboardEvent) { void openMenu({ kind: 'directory', node }, position, event); }
function treeContext(event: MouseEvent, node: GitTreeNode) {
  if (!node.directory) return;
  event.preventDefault(); event.stopPropagation(); openDirectoryContext(node, { x: event.clientX, y: event.clientY }, event);
}
function toggleDirectory(data: GitTreeNode) {
  const node = treeElement.value?.getNode(data.id);
  if (!node) return;
  if (node.expanded) collapseDirectory(data);
  else { node.expanded = true; expandDirectory(data); }
}
function runAction(action: 'compare' | 'edit' | 'toggle' | 'discard' | 'ignore' | 'copy' | 'copy-name' | 'copy-absolute' | 'reveal' | 'open-directory' | 'refresh' | 'expand' | 'collapse') {
  const target = menu.value;
  if (!target) return;
  const path = menuPath.value, affected = [...directoryChanges.value];
  closeActions(true);
  if (action === 'copy' || action === 'copy-name' || action === 'copy-absolute') {
    void copyPath(action === 'copy' ? path : action === 'copy-name' ? fileName(path) : joinRemotePath(props.repository || '', path));
  } else if (action === 'refresh') emit('refresh');
  else if (action === 'reveal') emit('reveal', path);
  else if (action === 'open-directory') emit('openDirectory', target.kind === 'directory' ? path : path.slice(0, Math.max(0, path.lastIndexOf('/'))));
  else if (target.kind === 'directory') {
    if (action === 'toggle') emit('directoryToggle', path, affected);
    else if (action === 'discard') emit('directoryDiscard', path, affected);
    else if (action === 'ignore') emit('directoryIgnore', path);
    else if (action === 'collapse') collapseDirectory(target.node);
    else if (action === 'expand') {
      const ids = directoryIDs([target.node]);
      collapsed.value = collapsed.value.filter(id => !ids.includes(id)); persist();
      for (const id of ids) { const node = treeElement.value?.getNode(id); if (node) node.expanded = true; }
    }
  } else if (action === 'compare') emit('compare', target.change);
  else if (action === 'edit') emit('edit', target.change);
  else if (action === 'toggle') emit('toggle', target.change);
  else if (action === 'discard') emit('discard', target.change);
  else if (action === 'ignore') emit('ignore', target.change);
}
async function copyPath(path: string) {
  try { await navigator.clipboard.writeText(path); ElMessage.success('已复制'); }
  catch { ElMessage.error('复制失败，请检查浏览器剪贴板权限'); }
}
const isStagedChange = computed(() => menuChange.value && menuChange.value.index !== ' ' && menuChange.value.index !== '?');
const isUntracked = computed(() => menuChange.value?.index === '?');
const deleted = computed(() => menuChange.value?.worktree === 'D' || (menuChange.value?.index === 'D' && menuChange.value?.worktree === ' '));
const ignored = computed(() => props.ignoredPaths?.has(menu.value?.kind === 'directory' ? `${menuPath.value}/` : menuPath.value));
function closeOnOutside(event: PointerEvent) { if (menu.value && menuElement.value && !menuElement.value.contains(event.target as Node)) closeActions(); }
onMounted(() => document.addEventListener('pointerdown', closeOnOutside, true));
onBeforeUnmount(() => document.removeEventListener('pointerdown', closeOnOutside, true));
</script>
<template>
  <section class="code-change-group" :class="{ collapsed: !groupOpen, empty: !changes.length }" :aria-label="group === 'staged' ? '已暂存更改' : group === 'changes' ? '更改' : '未暂存更改'">
    <header>
      <button class="code-change-disclosure" :aria-expanded="groupOpen" :aria-label="`${groupOpen ? '折叠' : '展开'}${group === 'staged' ? '已暂存' : '更改'}`" @click="groupOpen = !groupOpen"><ChevronRight :size="13" :class="{ open: groupOpen }" /></button>
      <strong @click="groupOpen = !groupOpen">{{ group === 'staged' ? '已暂存的更改' : '更改' }}</strong><span>{{ changes.length }}</span>
      <div class="code-change-group-tools">
        <button v-if="tree && hasDirectories" :title="expanded.length ? '全部折叠变更目录' : '全部展开变更目录'" :aria-label="expanded.length ? '全部折叠变更目录' : '全部展开变更目录'" @click="toggleDirectories"><component :is="expanded.length ? ChevronsDownUp : ChevronsUpDown" :size="14" /></button>
        <button class="code-change-view-action" :title="tree ? '切换为按文件排列' : '切换为按目录排列'" :aria-label="tree ? '切换为按文件排列' : '切换为按目录排列'" @click="$emit('toggleView')"><component :is="tree ? List : FolderTree" :size="14" /></button>
        <button v-if="group !== 'changes'" class="code-change-group-action" :disabled="busy || !changes.length" :title="group === 'staged' ? '取消暂存全部' : '暂存全部'" :aria-label="group === 'staged' ? '取消暂存全部' : '暂存全部'" @click="$emit('toggleAll')"><component :is="group === 'staged' ? Minus : Plus" :size="14" /></button>
      </div>
    </header>
    <div v-if="groupOpen" class="code-change-list">
      <el-tree v-if="tree && changes.length" ref="treeElement" class="code-file-tree code-git-change-tree" :data="directories" node-key="id" :default-expanded-keys="expanded" :auto-expand-parent="false" @node-contextmenu="treeContext" @node-expand="expandDirectory" @node-collapse="collapseDirectory" :expand-on-click-node="true">
        <template #default="{ node, data }"><CodeGitDirectoryRow v-if="data.directory" :node="data" :expanded="node.expanded" @actions="openDirectoryContext" @toggle="toggleDirectory" /><CodeGitChangeRow v-else-if="data.change" :change="data.change" :group="group" :busy="busy" :ignored="ignoredPaths?.has(data.change.path)" tree @compare="$emit('compare', $event)" @actions="openFromContext" /></template>
      </el-tree>
      <template v-else-if="!tree"><CodeGitChangeRow v-for="change in changes" :key="change.path" :change="change" :group="group" :busy="busy" :ignored="ignoredPaths?.has(change.path)" @compare="$emit('compare', $event)" @actions="openFromContext" /></template>
      <p v-if="!changes.length" class="code-group-empty">{{ group === 'staged' ? '没有已暂存的更改' : '工作区干净' }}</p>
    </div>
  </section>
  <Teleport to="body">
    <nav v-if="menu" ref="menuElement" class="code-tab-context-menu code-git-context-menu" role="menu" :aria-label="`Git ${menu.kind === 'directory' ? '目录' : '文件'}操作 · ${menuPath}`" :style="{ left: `${menu.x}px`, top: `${menu.y}px` }" @pointerdown.stop @contextmenu.prevent @keydown="actionKey">
      <header class="code-tab-menu-heading"><FileTypeIcon :path="menuPath" :directory="menu.kind === 'directory'" :size="16" /><span><strong>{{ fileName(menuPath) }}<template v-if="menu.kind === 'directory'"> · {{ directoryChanges.length }} 个变更</template></strong><small>{{ menuChange?.originalPath ? `${menuChange.originalPath} → ` : '' }}{{ menuPath }}</small></span></header>
      <template v-if="menu.kind === 'file'">
        <button role="menuitem" @click="runAction('compare')"><FileDiff :size="14" /><span>查看差异</span></button>
        <button role="menuitem" :disabled="busy || deleted" @click="runAction('edit')"><CodeXml :size="14" /><span>打开文件</span></button>
      </template>
      <template v-else>
        <button role="menuitem" @click="runAction('expand')"><ChevronsUpDown :size="14" /><span>展开全部子目录</span></button>
        <button role="menuitem" @click="runAction('collapse')"><ChevronsDownUp :size="14" /><span>收起此目录及子目录</span></button>
      </template>
      <button role="menuitem" :disabled="busy || (menu.kind === 'file' && deleted)" @click="runAction('reveal')"><FolderTree :size="14" /><span>在文件树中定位</span></button>
      <button role="menuitem" :disabled="busy" @click="runAction('open-directory')"><FolderOpen :size="14" /><span>{{ menu.kind === 'directory' ? '打开目录' : '打开所在目录' }}</span></button>
      <hr />
      <button role="menuitem" @click="runAction('copy-name')"><Copy :size="14" /><span>{{ menu.kind === 'directory' ? '复制目录名' : '复制文件名' }}</span></button>
      <button role="menuitem" @click="runAction('copy')"><Copy :size="14" /><span>复制相对路径</span></button>
      <button v-if="repository" role="menuitem" @click="runAction('copy-absolute')"><Copy :size="14" /><span>复制绝对路径</span></button>
      <template v-if="group !== 'changes'">
        <hr />
        <button role="menuitem" :disabled="busy || (menu.kind === 'directory' && !directoryChanges.length)" @click="runAction('toggle')"><component :is="group === 'staged' ? Minus : Plus" :size="14" /><span>{{ group === 'staged' ? (menu.kind === 'directory' ? `取消目录暂存（${directoryChanges.length}）` : '取消暂存') : (menu.kind === 'directory' ? `暂存目录更改（${directoryChanges.length}）` : '暂存更改') }}</span></button>
        <button v-if="menu.kind === 'file' || group === 'worktree'" role="menuitem" class="danger" :disabled="busy || (menu.kind === 'directory' && (!directoryChanges.length || directoryConflicts))" :title="menu.kind === 'directory' && directoryConflicts ? '目录中含合并冲突，请先在冲突管理中处理' : undefined" @click="runAction('discard')"><FileX2 :size="14" /><span>{{ menu.kind === 'directory' ? `放弃目录更改（${directoryChanges.length}）` : isStagedChange ? '放弃更改（先从暂存区移除）' : isUntracked ? '放弃更改（删除文件）' : '放弃更改' }}</span></button>
        <button role="menuitem" :disabled="busy || ignored" @click="runAction('ignore')"><ShieldOff :size="14" /><span>{{ ignored ? '已添加到 .gitignore' : menu.kind === 'directory' ? '将目录加入 .gitignore' : '添加到 .gitignore' }}</span></button>
      </template>
      <hr />
      <button role="menuitem" :disabled="busy" @click="runAction('refresh')"><RefreshCw :size="14" /><span>刷新变更</span></button>
    </nav>
  </Teleport>
</template>
