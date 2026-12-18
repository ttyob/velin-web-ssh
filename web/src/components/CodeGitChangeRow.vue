<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from "vue";
import { fileName } from "../remoteFiles";
import { bindLongPress } from "../contextMenu";
import type { GitChange } from "../git";
import FileTypeIcon from "./FileTypeIcon.vue";
const props = defineProps<{ change: GitChange; group: "staged" | "worktree" | "changes"; busy: boolean; tree?: boolean; ignored?: boolean }>();
const emit = defineEmits<{ compare: [GitChange]; actions: [change: GitChange, position: { x: number; y: number }, event?: MouseEvent | KeyboardEvent] }>();
const row = ref<HTMLElement>();
const rawStatus = computed(() => props.group === "staged" ? props.change.index : props.change.worktree.trim() || props.change.index);
const status = computed(() => rawStatus.value === "?" ? "A" : rawStatus.value);
const statusLabel = computed(() => ({ M: "修改", A: "新增", D: "删除", R: "重命名", C: "复制", U: "冲突", T: "文件类型变更", '?': "新增（未跟踪）" })[rawStatus.value] || "变更");
const title = computed(() => `${statusLabel.value} · ${props.change.originalPath ? `${props.change.originalPath} → ` : ''}${props.change.path}\n单击查看差异 · 右键打开操作菜单`);
const detail = computed(() => {
  if (props.tree) return "";
  const slash = props.change.path.lastIndexOf("/");
  return slash < 0 ? "" : props.change.path.slice(0, slash);
});
function openWithKeyboard(event: KeyboardEvent) {
  if (event.key !== 'ContextMenu' && !(event.shiftKey && event.key === 'F10')) return;
  event.preventDefault(); event.stopPropagation();
  const rect = (event.target as HTMLElement).getBoundingClientRect();
  emit('actions', props.change, { x: rect.left + 12, y: rect.bottom }, event);
}
let unbindLongPress: (() => void) | undefined;
onMounted(() => { if (row.value) unbindLongPress = bindLongPress(row.value, (x, y) => emit('actions', props.change, { x, y })); });
onBeforeUnmount(() => unbindLongPress?.());
</script>
<template>
  <div ref="row" class="code-change-row" :title="title" @contextmenu.prevent.stop="$emit('actions', change, { x: $event.clientX, y: $event.clientY }, $event)" @keydown="openWithKeyboard">
    <button class="code-change-file" aria-keyshortcuts="Shift+F10" :aria-label="`${group === 'staged' ? '查看已暂存' : group === 'changes' ? '查看更改' : '查看未暂存'} ${change.path}`" @click.stop="$emit('compare', change)">
      <span class="code-change-label"><FileTypeIcon :path="change.path" :size="14" /><span class="code-change-name">{{ fileName(change.path) }}</span><small v-if="detail">{{ detail }}</small></span>
      <b class="code-git-badge code-change-status" :data-status="status" :title="statusLabel" :aria-label="statusLabel">{{ status }}</b>
    </button>
  </div>
</template>
