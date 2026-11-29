<script setup lang="ts">
import { ref, watch } from 'vue';
import { Check } from '@lucide/vue';
import CodeDiffView from './CodeDiffView.vue';
const props = defineProps<{ modelValue: boolean; path: string; before: string; after: string; busy?: boolean; formatterName?: string; parser?: string; scope?: 'selection' | 'file'; }>();
const emit = defineEmits<{ 'update:modelValue': [value: boolean]; apply: [] }>();
const inline = ref(false);
watch(() => props.modelValue, value => { if (value) inline.value = localStorage.getItem('code-format-inline') === 'true'; });
function setInline(value: boolean) { inline.value = value; localStorage.setItem('code-format-inline', String(value)); }
</script>
<template>
  <el-dialog :model-value="modelValue" :title="`格式化预览 · ${path.split('/').at(-1) || path}`" width="min(1320px, calc(100vw - 24px))" top="5vh" append-to-body destroy-on-close :close-on-click-modal="false" @update:model-value="emit('update:modelValue', $event)">
    <div class="code-format-meta"><span>{{ formatterName || '格式器' }}</span><span v-if="parser">解析器 {{ parser }}</span><span>{{ scope === 'selection' ? '仅格式化选区' : '格式化整个文件' }}</span></div>
    <div class="code-format-preview"><CodeDiffView :left="before" :right="after" :path="path" :state-key="`format:${path}`" :inline="inline" :visible="modelValue" left-label="当前未保存内容" right-label="格式化结果"><template #actions><button :aria-label="inline ? '切换为并排对比' : '切换为行内对比'" :title="inline ? '切换为并排对比' : '切换为行内对比'" @click="setInline(!inline)">行内</button></template></CodeDiffView></div>
    <template #footer><el-button @click="emit('update:modelValue', false)">取消</el-button><el-button type="primary" :icon="Check" :loading="busy" :disabled="before === after" @click="emit('apply')">应用到未保存内容</el-button></template>
  </el-dialog>
</template>
<style>
.code-format-preview { height: min(72dvh, 720px); min-height: 280px; }
.code-format-meta { display: flex; flex-wrap: wrap; gap: 5px 12px; padding: 0 0 8px; color: var(--muted); font-size: 10px; }
</style>
