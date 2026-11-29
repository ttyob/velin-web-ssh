<script setup lang="ts">
import { computed } from "vue";
import { fileTypeDefinition } from "../fileTypeIcons";

const props = withDefaults(defineProps<{ path: string; size?: number; tree?: boolean }>(), { size: 15, tree: false });
const definition = computed(() => fileTypeDefinition(props.path));
</script>

<template>
  <span class="file-type-icon" :class="[`tone-${definition.tone}`, { 'is-tree': tree }]" :data-file-kind="definition.kind" aria-hidden="true">
    <component :is="definition.icon" :size="tree ? Math.max(11, size - 3) : size" />
  </span>
</template>

<style>
.file-type-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  --file-type-color: var(--icon-neutral);
  --icon-color: var(--file-type-color) !important;
  color: var(--file-type-color) !important;
  flex: 0 0 auto;
}
.file-type-icon.is-tree { width: 16px; height: 16px; border: 1px solid color-mix(in srgb, var(--file-type-color) 64%, transparent); border-radius: 3px; background: color-mix(in srgb, var(--file-type-color) 10%, transparent); }
.file-type-icon.is-tree svg { color: var(--file-type-color) !important; stroke-width: 1.9; }
.tone-amber { --file-type-color: #c69a56; }
.tone-blue { --file-type-color: #6f9fc7; }
.tone-cyan { --file-type-color: #59a9b8; }
.tone-green { --file-type-color: #73a982; }
.tone-orange { --file-type-color: #be895c; }
.tone-pink { --file-type-color: #b985a5; }
.tone-purple { --file-type-color: #9a88c5; }
.tone-red { --file-type-color: #c07878; }
.tone-slate { --file-type-color: var(--icon-neutral); }
.tone-teal { --file-type-color: #5da792; }
.tone-violet { --file-type-color: #9c82cb; }
.tone-yellow { --file-type-color: #c1a653; }
html[data-interface-theme="light"] .file-type-icon.tone-amber { --file-type-color: #8b642d; }
html[data-interface-theme="light"] .file-type-icon.tone-blue { --file-type-color: #346f9f; }
html[data-interface-theme="light"] .file-type-icon.tone-cyan { --file-type-color: #237789; }
html[data-interface-theme="light"] .file-type-icon.tone-green { --file-type-color: #39784a; }
html[data-interface-theme="light"] .file-type-icon.tone-orange { --file-type-color: #985b2c; }
html[data-interface-theme="light"] .file-type-icon.tone-pink { --file-type-color: #94536f; }
html[data-interface-theme="light"] .file-type-icon.tone-purple { --file-type-color: #67529a; }
html[data-interface-theme="light"] .file-type-icon.tone-red { --file-type-color: #9a4f52; }
html[data-interface-theme="light"] .file-type-icon.tone-teal { --file-type-color: #317667; }
html[data-interface-theme="light"] .file-type-icon.tone-violet { --file-type-color: #704da1; }
html[data-interface-theme="light"] .file-type-icon.tone-yellow { --file-type-color: #846c21; }
</style>
