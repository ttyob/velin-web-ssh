<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from "vue";
import { ChevronRight, FileX2, FolderTree, List, Minus, Plus, ShieldOff } from "@lucide/vue";
import { buildGitChangeTree, type GitChange, type GitTreeNode } from "../git";
import { fileName } from "../remoteFiles";
import { contextMenuKey, contextMenuPosition } from "../contextMenu";
import CodeGitChangeRow from "./CodeGitChangeRow.vue";
import FileTypeIcon from "./FileTypeIcon.vue";
const props = defineProps<{ changes: GitChange[]; group: "staged" | "worktree" | "changes"; busy: boolean; tree: boolean; storageKey?: string; ignoredPaths?: Set<string> }>();
const emit = defineEmits<{ compare: [GitChange]; edit: [GitChange]; toggle: [GitChange]; discard: [GitChange]; ignore: [GitChange]; toggleAll: []; toggleView: [] }>();
const collapsed = ref<string[]>([]);
const groupOpen = ref(true);
try { const saved = JSON.parse(localStorage.getItem(props.storageKey || '') || '[]'); if (Array.isArray(saved)) collapsed.value = saved.filter(item => typeof item === 'string'); } catch { /* Optional preference. */ }
function remember(id: string, open: boolean) {
  collapsed.value = open ? collapsed.value.filter(item => item !== id) : [...new Set([...collapsed.value, id])];
  try { if (props.storageKey) localStorage.setItem(props.storageKey, JSON.stringify(collapsed.value)); } catch { /* Optional preference. */ }
}
const expanded = computed(() => { const keys: string[] = []; const walk = (nodes: ReturnType<typeof buildGitChangeTree>) => { for (const node of nodes) { if (node.directory && !collapsed.value.includes(node.id)) keys.push(node.id); if (node.children) walk(node.children); } }; walk(directories.value); return keys; });
const directories = computed(() => buildGitChangeTree(props.changes));
const menu = ref<{ change: GitChange; x: number; y: number }>();
const menuElement = ref<HTMLElement>();
let changeElement: HTMLElement | undefined;
function openActions(change: GitChange, position: { x: number; y: number }) { menu.value = { change, ...position }; }
function closeActions(restore = false) { const target = changeElement; menu.value = undefined; if (restore) target?.focus(); }
function actionKey(event: KeyboardEvent) {
  if (event.key === 'Escape') {
    event.preventDefault(); event.stopPropagation(); closeActions(true); return;
  }
  contextMenuKey(event, menuElement.value, () => closeActions(true));
}
function openFromContext(change: GitChange, position: { x: number; y: number }, event?: MouseEvent) {
  changeElement = event?.currentTarget as HTMLElement | undefined;
  openActions(change, position);
  void nextTick().then(() => { if (menu.value && menuElement.value) menu.value = { ...menu.value, ...contextMenuPosition(menu.value, menuElement.value) }; });
}
function runAction(action: 'toggle' | 'discard' | 'ignore') {
  const change = menu.value?.change;
  closeActions();
  if (!change) return;
  if (action === 'toggle') emit('toggle', change);
  else if (action === 'discard') emit('discard', change);
  else emit('ignore', change);
}
const isStagedChange = computed(() => menu.value?.change.index !== ' ' && menu.value?.change.index !== '?');
const isUntracked = computed(() => menu.value?.change.index === '?');
function closeOnOutside(event: PointerEvent) {
  if (menu.value && menuElement.value && !menuElement.value.contains(event.target as Node)) closeActions();
}
onMounted(() => document.addEventListener('pointerdown', closeOnOutside, true));
onBeforeUnmount(() => document.removeEventListener('pointerdown', closeOnOutside, true));
</script>
<template>
  <section class="code-change-group" :class="{ collapsed: !groupOpen, empty: !changes.length }" :aria-label="group === 'staged' ? '已暂存更改' : group === 'changes' ? '更改' : '未暂存更改'">
    <header><button class="code-change-disclosure" :aria-expanded="groupOpen" :aria-label="`${groupOpen ? '折叠' : '展开'}${group === 'staged' ? '已暂存' : '更改'}`" @click="groupOpen = !groupOpen"><ChevronRight :size="13" :class="{ open: groupOpen }" /></button><strong @click="groupOpen = !groupOpen">{{ group === 'staged' ? '已暂存的更改' : '更改' }}</strong><span>{{ changes.length }}</span><button class="code-change-view-action" :title="tree ? '切换为按文件排列' : '切换为按目录排列'" :aria-label="tree ? '切换为按文件排列' : '切换为按目录排列'" @click="$emit('toggleView')"><component :is="tree ? List : FolderTree" :size="14" /></button><button v-if="group !== 'changes'" class="code-change-group-action" :disabled="busy || !changes.length" :title="group === 'staged' ? '取消暂存全部' : '暂存全部'" :aria-label="group === 'staged' ? '取消暂存全部' : '暂存全部'" @click="$emit('toggleAll')"><component :is="group === 'staged' ? Minus : Plus" :size="14" /></button></header>
    <div v-if="groupOpen" class="code-change-list">
      <el-tree v-if="tree && changes.length" class="code-file-tree code-git-change-tree" :data="directories" node-key="id" :default-expanded-keys="expanded" @node-expand="(data: GitTreeNode) => remember(data.id, true)" @node-collapse="(data: GitTreeNode) => remember(data.id, false)" :expand-on-click-node="true">
        <template #default="{ node, data }"><span v-if="data.directory" class="code-tree-entry"><FileTypeIcon directory :expanded="node.expanded" :size="15" /><span>{{ data.label }}</span></span><CodeGitChangeRow v-else-if="data.change" :change="data.change" :group="group" :busy="busy" :ignored="ignoredPaths?.has(data.change.path)" tree @compare="$emit('compare', $event)" @edit="$emit('edit', $event)" @toggle="$emit('toggle', $event)" @actions="openFromContext" /></template>
      </el-tree>
      <template v-else-if="!tree"><CodeGitChangeRow v-for="change in changes" :key="change.path" :change="change" :group="group" :busy="busy" :ignored="ignoredPaths?.has(change.path)" @compare="$emit('compare', $event)" @edit="$emit('edit', $event)" @toggle="$emit('toggle', $event)" @actions="openFromContext" /></template>
      <p v-if="!changes.length" class="code-group-empty">{{ group === 'staged' ? '没有已暂存的更改' : '工作区干净' }}</p>
    </div>
  </section>
<Teleport to="body"><nav v-if="menu" ref="menuElement" class="code-tab-context-menu code-git-context-menu" role="menu" :aria-label="`Git 文件操作 · ${menu.change.path}`" :style="{ left: `${menu.x}px`, top: `${menu.y}px` }" @pointerdown.stop @contextmenu.prevent @keydown="actionKey"><header class="code-tab-menu-heading"><FileTypeIcon :path="menu.change.path" :size="16" /><span><strong>{{ fileName(menu.change.path) }}</strong><small>{{ menu.change.path }}</small></span></header><button role="menuitem" :disabled="busy" @click="runAction('toggle')"><component :is="group === 'staged' ? Minus : Plus" :size="14" /><span>{{ group === 'staged' ? '取消暂存' : '暂存更改' }}</span></button><button role="menuitem" class="danger" :disabled="busy" @click="runAction('discard')"><FileX2 :size="14" /><span>{{ isStagedChange ? '放弃更改（先从暂存区移除）' : isUntracked ? '放弃更改（删除文件）' : '放弃更改' }}</span></button><button role="menuitem" :disabled="busy || ignoredPaths?.has(menu.change.path)" @click="runAction('ignore')"><ShieldOff :size="14" /><span>{{ ignoredPaths?.has(menu.change.path) ? '已添加到 .gitignore' : '添加到 .gitignore' }}</span></button></nav></Teleport>
</template>
