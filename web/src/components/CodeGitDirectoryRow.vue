<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue';
import { bindLongPress } from '../contextMenu';
import type { GitTreeNode } from '../git';
import FileTypeIcon from './FileTypeIcon.vue';
const props = defineProps<{ node: GitTreeNode; expanded: boolean }>();
const emit = defineEmits<{ actions: [node: GitTreeNode, position: { x: number; y: number }, event?: MouseEvent | KeyboardEvent]; toggle: [node: GitTreeNode] }>();
const element = ref<HTMLElement>();
let unbind: (() => void) | undefined;
function keydown(event: KeyboardEvent) {
  if (event.key === 'ContextMenu' || (event.shiftKey && event.key === 'F10')) {
    event.preventDefault(); event.stopPropagation();
    const rect = element.value!.getBoundingClientRect();
    emit('actions', props.node, { x: rect.left + 12, y: rect.bottom }, event);
  } else if (event.key === 'Enter' || event.key === ' ') {
    event.preventDefault(); event.stopPropagation(); emit('toggle', props.node);
  }
}
onMounted(() => { if (element.value) unbind = bindLongPress(element.value, (x, y) => emit('actions', props.node, { x, y })); });
onBeforeUnmount(() => unbind?.());
</script>
<template>
  <span ref="element" class="code-tree-entry code-git-directory" role="button" tabindex="0" :aria-label="`目录 ${node.id.slice(4)}`" :aria-expanded="expanded" aria-keyshortcuts="Shift+F10" :title="node.id.slice(4)" @contextmenu.prevent.stop="emit('actions', node, { x: $event.clientX, y: $event.clientY }, $event)" @keydown="keydown"><FileTypeIcon directory :expanded="expanded" :size="15" /><span>{{ node.label }}</span></span>
</template>
