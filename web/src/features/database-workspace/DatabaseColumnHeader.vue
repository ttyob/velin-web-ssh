<script setup lang="ts">
import { onBeforeUnmount } from "vue";

const props = withDefaults(defineProps<{
  label: string;
  modelWidth: number;
  minWidth?: number;
  maxWidth?: number;
}>(), {
  minWidth: 72,
  maxWidth: 900,
});

const emit = defineEmits<{
  "update:modelWidth": [value: number];
}>();

let stopResize: (() => void) | undefined;

function clampWidth(value: number) {
  return Math.max(props.minWidth, Math.min(props.maxWidth, Math.round(value)));
}

function beginResize(event: PointerEvent) {
  if (event.button !== 0) return;
  stopResize?.();
  const startX = event.clientX;
  const startWidth = props.modelWidth;
  const handle = event.currentTarget as HTMLElement | null;
  handle?.setPointerCapture?.(event.pointerId);
  document.body.classList.add("database-column-resizing");

  const onPointerMove = (moveEvent: PointerEvent) => {
    emit("update:modelWidth", clampWidth(startWidth + moveEvent.clientX - startX));
  };
  const onPointerUp = () => stopResize?.();
  stopResize = () => {
    document.body.classList.remove("database-column-resizing");
    window.removeEventListener("pointermove", onPointerMove);
    window.removeEventListener("pointerup", onPointerUp);
    window.removeEventListener("pointercancel", onPointerUp);
    stopResize = undefined;
  };
  window.addEventListener("pointermove", onPointerMove);
  window.addEventListener("pointerup", onPointerUp);
  window.addEventListener("pointercancel", onPointerUp);
}

function resizeByKeyboard(event: KeyboardEvent) {
  if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
  event.preventDefault();
  event.stopPropagation();
  emit("update:modelWidth", clampWidth(props.modelWidth + (event.key === "ArrowRight" ? 12 : -12)));
}

onBeforeUnmount(() => stopResize?.());
</script>

<template>
  <span class="database-column-header">
    <span class="database-column-label" :title="label">{{ label }}</span>
    <span
      class="database-column-resizer"
      role="separator"
      aria-orientation="vertical"
      :aria-label="`调整 ${label} 列宽`"
      tabindex="0"
      @pointerdown.stop.prevent="beginResize"
      @keydown="resizeByKeyboard"
    />
  </span>
</template>

<style scoped>
.database-column-header { position: relative; display: flex; min-width: 0; flex: 1 1 auto; align-items: center; }
.database-column-label { min-width: 0; flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.database-column-resizer { position: absolute; z-index: 4; top: -11px; right: -10px; bottom: -11px; width: 11px; cursor: col-resize; touch-action: none; }
.database-column-resizer::after { position: absolute; top: 8px; right: 4px; bottom: 8px; width: 1px; background: var(--line); content: ""; opacity: .75; }
.database-column-resizer:hover::after, .database-column-resizer:focus-visible::after { width: 2px; right: 3px; background: var(--accent); opacity: 1; }
.database-column-resizer:focus-visible { outline: none; }
</style>

<style>
body.database-column-resizing, body.database-column-resizing * { cursor: col-resize !important; user-select: none !important; }
</style>
