<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue';

const props = defineProps<{ modelValue: number }>();
const emit = defineEmits<{ 'update:modelValue': [value: number] }>();
const dragging = ref(false);
let stopDrag: (() => void) | undefined;
const update = (value: number) => emit('update:modelValue', Math.max(.1, Math.min(.9, value)));

function startDrag(event: PointerEvent) {
  if (event.button !== 0) return;
  const target = event.currentTarget as HTMLElement;
  const host = target.parentElement;
  if (!host) return;
  event.preventDefault();
  stopDrag?.();
  const box = host.getBoundingClientRect();
  const width = box.width - target.getBoundingClientRect().width;
  if (width <= 0) return;
  const startX = event.clientX, startRatio = props.modelValue;
  let frame: number | undefined;
  let ratio = startRatio;
  const apply = () => { frame = undefined; update(ratio); };
  const move = (next: PointerEvent) => {
    if (next.pointerId !== event.pointerId) return;
    ratio = startRatio + (next.clientX - startX) / width;
    if (frame === undefined) frame = requestAnimationFrame(apply);
  };
  const end = () => {
    if (frame !== undefined) { cancelAnimationFrame(frame); apply(); }
    dragging.value = false;
    target.removeEventListener('pointermove', move);
    target.removeEventListener('pointerup', end);
    target.removeEventListener('pointercancel', end);
    target.removeEventListener('lostpointercapture', end);
    window.removeEventListener('blur', end);
    stopDrag = undefined;
    if (target.hasPointerCapture(event.pointerId)) target.releasePointerCapture(event.pointerId);
  };
  stopDrag = end;
  dragging.value = true;
  target.addEventListener('pointermove', move);
  target.addEventListener('pointerup', end);
  target.addEventListener('pointercancel', end);
  target.addEventListener('lostpointercapture', end);
  window.addEventListener('blur', end);
  target.setPointerCapture(event.pointerId);
}
function resizeKey(event: KeyboardEvent) {
  if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) return;
  event.preventDefault();
  update(event.key === 'Home' ? .1 : event.key === 'End' ? .9 :
    props.modelValue + (event.key === 'ArrowLeft' ? -1 : 1) * (event.shiftKey ? .1 : .02));
}
onBeforeUnmount(() => stopDrag?.());
</script>

<template>
  <div class="markdown-split-resizer" :class="{ dragging }" role="separator" tabindex="0"
    aria-label="调整 Markdown 预览宽度" aria-orientation="vertical"
    :aria-valuenow="Math.round(modelValue * 100)" :aria-valuemin="10" :aria-valuemax="90"
    :aria-valuetext="`编辑 ${Math.round(modelValue * 100)}%，预览 ${Math.round((1 - modelValue) * 100)}%`"
    title="拖动调整预览宽度，双击恢复等宽" @pointerdown="startDrag" @keydown="resizeKey"
    @dblclick="update(.5)" />
</template>

<style scoped>
.markdown-split-resizer { position: relative; flex: 0 0 7px; align-self: stretch; cursor: col-resize; touch-action: none; user-select: none; background: var(--surface); outline: none; }
.markdown-split-resizer::after { position: absolute; inset: 0 3px; content: ''; background: var(--line); }
.markdown-split-resizer:hover::after, .markdown-split-resizer:focus-visible::after, .markdown-split-resizer.dragging::after { inset: 0 2px; background: var(--accent); }
</style>
