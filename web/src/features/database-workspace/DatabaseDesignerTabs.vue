<script setup lang="ts" generic="T extends string">
import { nextTick, ref } from "vue";

const props = defineProps<{
  modelValue: T;
  items: Array<{ value: T; label: string; count?: number }>;
}>();
const emit = defineEmits<{
  "update:modelValue": [value: T];
}>();

const root = ref<HTMLElement>();

async function activate(value: T) {
  emit("update:modelValue", value);
  await nextTick();
  const button = [...(root.value?.querySelectorAll<HTMLElement>("[role='tab']") || [])]
    .find(element => element.dataset.pane === value);
  button?.focus();
}

function move(direction: -1 | 1) {
  if (!props.items.length) return;
  const current = Math.max(0, props.items.findIndex(item => item.value === props.modelValue));
  void activate(props.items[(current + direction + props.items.length) % props.items.length].value);
}

function edge(index: number) {
  if (props.items[index]) void activate(props.items[index].value);
}
</script>

<template>
  <nav ref="root" class="database-designer-tabs" role="tablist">
    <button
      v-for="item in items"
      :key="item.value"
      type="button"
      role="tab"
      :data-pane="item.value"
      :aria-selected="modelValue === item.value"
      :tabindex="modelValue === item.value ? 0 : -1"
      :class="{ active: modelValue === item.value }"
      @click="activate(item.value)"
      @keydown.left.prevent="move(-1)"
      @keydown.right.prevent="move(1)"
      @keydown.home.prevent="edge(0)"
      @keydown.end.prevent="edge(items.length - 1)"
    >
      {{ item.label }}
      <small v-if="item.count !== undefined">{{ item.count }}</small>
    </button>
  </nav>
</template>

<style scoped>
.database-designer-tabs { display: flex; align-items: stretch; gap: 2px; margin-bottom: 10px; border-bottom: 1px solid var(--line); }
.database-designer-tabs button { position: relative; min-height: 36px; padding: 0 14px; border: 0; border-radius: 4px 4px 0 0; background: transparent; color: var(--text-muted); cursor: pointer; font: inherit; font-size: 13px; font-weight: 600; }
.database-designer-tabs button:hover { background: var(--surface-2); color: var(--text); }
.database-designer-tabs button.active { background: color-mix(in srgb, var(--accent) 8%, var(--surface)); color: var(--text); }
.database-designer-tabs button.active::after { position: absolute; right: 10px; bottom: -1px; left: 10px; height: 2px; border-radius: 2px 2px 0 0; background: var(--accent); content: ""; }
.database-designer-tabs button:focus-visible { outline: 2px solid color-mix(in srgb, var(--accent) 72%, transparent); outline-offset: -2px; }
.database-designer-tabs small { margin-left: 4px; color: var(--text-muted); font-size: 11.5px; font-weight: 500; }
</style>
