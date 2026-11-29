<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { Check, Replace } from '@lucide/vue';
import CodeDiffView from './CodeDiffView.vue';
import FileTypeIcon from './FileTypeIcon.vue';
import { relativeRemotePath } from '../remoteFiles';
export type ReplacePreviewFile = { path: string; before: string; after: string; count: number; version: string };
const props = defineProps<{ modelValue: boolean; files: ReplacePreviewFile[]; rootPath: string; busy?: boolean }>();
const emit = defineEmits<{ 'update:modelValue': [value: boolean]; apply: [] }>();
const selectedPath = ref('');
const selected = computed(() => props.files.find(file => file.path === selectedPath.value) || props.files[0]);
const total = computed(() => props.files.reduce((sum, file) => sum + file.count, 0));
watch(() => props.modelValue, value => { if (value) selectedPath.value = props.files[0]?.path || ''; });
</script>
<template>
  <el-dialog :model-value="modelValue" title="预览项目替换" width="min(1320px, calc(100vw - 24px))" top="5vh" append-to-body destroy-on-close :close-on-click-modal="false" @update:model-value="emit('update:modelValue', $event)">
    <div class="code-replace-preview">
      <aside aria-label="替换文件列表"><header><Replace :size="14" /><strong>{{ files.length }} 个文件</strong><small>{{ total }} 处替换</small></header><button v-for="file in files" :key="file.path" :class="{ active: selected?.path === file.path }" :title="file.path" @click="selectedPath = file.path"><FileTypeIcon :path="file.path" :size="13" /><span>{{ relativeRemotePath(rootPath, file.path) }}</span><small>{{ file.count }}</small></button></aside>
      <section v-if="selected" class="code-replace-diff"><CodeDiffView :left="selected.before" :right="selected.after" :path="selected.path" :state-key="`replace:${selected.path}`" :inline="false" :visible="modelValue" left-label="当前远程内容" right-label="替换后内容" /></section>
    </div>
    <template #footer><el-button @click="emit('update:modelValue', false)">取消</el-button><el-button type="primary" :icon="Check" :loading="busy" @click="emit('apply')">执行 {{ total }} 处替换</el-button></template>
  </el-dialog>
</template>
<style>
.code-replace-preview { display: flex; height: min(72dvh, 720px); min-height: 300px; border: 1px solid var(--line); background: var(--bg); }
.code-replace-preview > aside { display: flex; width: 250px; flex: 0 0 250px; flex-direction: column; overflow: auto; border-right: 1px solid var(--line); background: var(--surface); }
.code-replace-preview > aside header { display: flex; min-height: 35px; align-items: center; gap: 6px; padding: 0 9px; border-bottom: 1px solid var(--line); font-size: 11px; }
.code-replace-preview > aside header small { margin-left: auto; color: var(--muted); }
.code-replace-preview > aside > button { display: flex; align-items: center; gap: 5px; padding: 7px 9px; border: 0; border-bottom: 1px solid var(--line); color: var(--text); background: transparent; text-align: left; }
.code-replace-preview > aside > button:hover, .code-replace-preview > aside > button.active { background: var(--surface-2); box-shadow: inset 2px 0 var(--accent); }
.code-replace-preview > aside > button span { min-width: 0; flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 11px; }
.code-replace-preview > aside > button small { color: var(--muted); font: 10px var(--font-mono, monospace); }
.code-replace-diff { min-width: 0; flex: 1; }
@media (max-width: 640px) { .code-replace-preview { flex-direction: column; } .code-replace-preview > aside { width: auto; max-height: 150px; flex-basis: auto; border-right: 0; border-bottom: 1px solid var(--line); } }
</style>
