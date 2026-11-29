<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import { RotateCcw } from '@lucide/vue';
import CodeDiffView from './CodeDiffView.vue';
import { listWorkspaceSnapshots, type WorkspaceSnapshot } from '../workspaceStorage';
const props = defineProps<{ modelValue: boolean; workspace: string; path: string; current: string; locked?: boolean }>();
const emit = defineEmits<{ 'update:modelValue': [value: boolean]; restore: [content: string, version: string] }>();
const snapshots = ref<WorkspaceSnapshot[]>([]), selected = ref<WorkspaceSnapshot>(), loading = ref(false), error = ref('');
const label = computed(() => selected.value ? new Date(selected.value.createdAt).toLocaleString() : '');
async function load() {
  if (!props.modelValue) return;
  loading.value = true; error.value = '';
  try { snapshots.value = await listWorkspaceSnapshots(props.workspace, props.path); selected.value = snapshots.value[0]; }
  catch (cause) { error.value = cause instanceof Error ? cause.message : '无法读取文件历史'; }
  finally { loading.value = false; }
}
watch(() => props.modelValue, value => { if (value) void load(); });
</script>
<template>
  <el-dialog :model-value="modelValue" :title="`文件历史 · ${path.split('/').at(-1) || path}`" width="min(1260px, calc(100vw - 24px))" top="5vh" append-to-body destroy-on-close :close-on-click-modal="!locked" @update:model-value="emit('update:modelValue', $event)">
    <div v-loading="loading" class="code-history-layout">
      <aside class="code-history-list" aria-label="文件快照列表"><p v-if="error" class="code-inline-error">{{ error }}</p><button v-for="snapshot in snapshots" :key="snapshot.id" :class="{ active: selected?.id === snapshot.id }" @click="selected = snapshot"><strong>{{ new Date(snapshot.createdAt).toLocaleString() }}</strong><span>{{ snapshot.reason }}</span><small>{{ snapshot.content.length.toLocaleString() }} 字符</small></button><p v-if="!loading && !snapshots.length && !error" class="code-panel-empty">还没有快照。保存、重新加载或恢复替换前会自动保留最近 30 个版本。</p></aside>
      <section v-if="selected" class="code-history-diff"><header><span>{{ label }}</span><button :disabled="locked || selected.content === current" @click="emit('restore', selected!.content, selected!.version)"><RotateCcw :size="14" />恢复到未保存缓冲区</button></header><CodeDiffView :left="selected.content" :right="current" :path="path" :state-key="`history:${selected.id}`" :inline="false" :visible="modelValue" left-label="历史快照" right-label="当前编辑器内容" /></section>
      <section v-else class="code-history-empty">选择一个快照查看差异</section>
    </div>
  </el-dialog>
</template>
<style>
.code-history-layout { display: flex; height: min(74dvh, 760px); min-height: 320px; border: 1px solid var(--line); background: var(--bg); }
.code-history-list { display: flex; width: 230px; flex: 0 0 230px; flex-direction: column; overflow: auto; border-right: 1px solid var(--line); background: var(--surface); }
.code-history-list > button { display: grid; gap: 3px; padding: 9px 10px; border: 0; border-bottom: 1px solid var(--line); color: var(--text); background: transparent; text-align: left; }
.code-history-list > button:hover, .code-history-list > button.active { background: var(--surface-2); box-shadow: inset 2px 0 var(--accent); }
.code-history-list strong { font-size: 11px; font-weight: 550; }
.code-history-list span, .code-history-list small { overflow: hidden; color: var(--muted); font-size: 10px; text-overflow: ellipsis; white-space: nowrap; }
.code-history-diff { display: flex; min-width: 0; flex: 1; flex-direction: column; }
.code-history-diff > header { display: flex; min-height: 38px; align-items: center; gap: 8px; padding: 5px 8px; border-bottom: 1px solid var(--line); color: var(--muted); font-size: 11px; }
.code-history-diff > header span { flex: 1; }
.code-history-diff > header button { display: flex; align-items: center; gap: 5px; border: 1px solid var(--line); padding: 5px 8px; }
.code-history-empty { display: grid; flex: 1; place-items: center; color: var(--muted); font-size: 12px; }
@media (max-width: 640px) { .code-history-layout { flex-direction: column; } .code-history-list { width: auto; max-height: 150px; flex-basis: auto; border-right: 0; border-bottom: 1px solid var(--line); } }
</style>
