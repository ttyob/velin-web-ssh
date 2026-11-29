<script setup lang="ts">
import type { GitCommitMetrics } from "../gitAI";
defineProps<{ loading: boolean; metrics?: GitCommitMetrics }>();
defineEmits<{ cancel: [] }>();
const seconds = (value: number) => `${(value / 1000).toFixed(1)}s`;
</script>

<template>
  <div v-if="loading || metrics" class="git-ai-status" aria-live="polite">
    <template v-if="loading"><span>正在收集变更并生成…</span><button type="button" @click="$emit('cancel')">取消</button></template>
    <span v-else-if="metrics" :title="`采集含 SSH 往返：${seconds(metrics.collectionMs)}；SSH 变更数据：${metrics.contextBytes} 字节；AI：${seconds(metrics.modelMs)}。${metrics.limited ? '部分文件仅提供路径、状态或限量差异。' : ''}`">采集 {{ seconds(metrics.collectionMs) }} · {{ (metrics.contextBytes / 1024).toFixed(1) }} KiB · AI {{ seconds(metrics.modelMs) }}<template v-if="metrics.limited"> · 已精简</template></span>
  </div>
</template>

<style scoped>
.git-ai-status { display: flex; align-items: center; justify-content: space-between; gap: 6px; min-width: 0; margin: 5px 9px; color: var(--muted); font-size: 10px; line-height: 1.5; }
.git-ai-status > span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.git-ai-status > button { flex: none; border: 0; padding: 1px 3px; background: transparent; color: var(--muted); font: inherit; cursor: pointer; }
.git-ai-status > button:hover { color: var(--text); text-decoration: underline; }
</style>
