<script setup lang="ts">
import { computed, ref } from 'vue';
import { Braces, ChevronDown, FileText, FunctionSquare, Hash, Variable } from '@lucide/vue';
import type { CodeSymbol } from '../codeOutline';
type ProjectSymbol = CodeSymbol & { path: string };
type OutlineSymbol = CodeSymbol | ProjectSymbol;
const props = withDefaults(defineProps<{ symbols: OutlineSymbol[]; line: number; scope?: 'file' | 'project'; loading?: boolean; limited?: boolean; error?: string; query?: string }>(), { scope: 'file', loading: false, limited: false, error: '', query: '' });
const emit = defineEmits<{ open: [symbol: OutlineSymbol]; 'update:query': [value: string]; scope: [value: 'file' | 'project']; refresh: [] }>();
const localQuery = ref(props.query), collapsed = ref(false);
const filtered = computed(() => {
  const value = localQuery.value.trim().toLowerCase();
  return value ? props.symbols.filter(symbol => symbol.name.toLowerCase().includes(value)) : props.symbols;
});
function updateQuery(value: string) { localQuery.value = value; emit('update:query', value); }
function symbolPath(symbol: OutlineSymbol): string | undefined { return 'path' in symbol ? symbol.path : undefined; }
function icon(symbol: OutlineSymbol) {
  if (symbol.kind === 'heading') return Hash;
  if (symbol.kind === 'function') return FunctionSquare;
  if (symbol.kind === 'class' || symbol.kind === 'type') return Braces;
  if (symbol.kind === 'variable') return Variable;
  return FileText;
}
</script>
<template>
  <div class="code-outline">
    <div class="code-outline-scopes" role="group" aria-label="符号范围"><button :aria-pressed="scope === 'file'" @click="emit('scope', 'file')">当前文件</button><button :aria-pressed="scope === 'project'" @click="emit('scope', 'project')">{{ loading ? '索引项目…' : '整个项目' }}</button><button v-if="scope === 'project'" :disabled="loading" aria-label="刷新项目符号" title="刷新项目符号" @click="emit('refresh')">↻</button></div>
    <div class="code-outline-filter"><input :value="localQuery" aria-label="筛选文件符号" :placeholder="scope === 'project' ? '搜索项目函数、类或标题' : '筛选函数、类或标题'" @input="updateQuery(($event.target as HTMLInputElement).value)" /><button :aria-pressed="collapsed" :aria-label="collapsed ? '展开全部符号' : '按层级折叠符号'" :title="collapsed ? '展开全部符号' : '按层级折叠符号'" @click="collapsed = !collapsed"><ChevronDown :size="13" :class="{ collapsed }" /></button></div>
    <div class="code-outline-list" role="tree" :aria-label="scope === 'project' ? '项目符号' : '文件大纲'">
      <button v-for="(symbol, index) in filtered" :key="`${symbolPath(symbol) || ''}:${symbol.line}:${symbol.column}:${index}`" role="treeitem" :aria-level="symbol.level + 1" :class="{ current: scope === 'file' && line >= symbol.line && line < (filtered[index + 1]?.line || Number.MAX_SAFE_INTEGER) }" :style="{ paddingLeft: `${10 + symbol.level * 13}px` }" :title="`${symbolPath(symbol) ? symbolPath(symbol) + ' · ' : ''}${symbol.name} · 第 ${symbol.line} 行`" @click="emit('open', symbol)"><component :is="icon(symbol)" :size="13" /><span>{{ symbol.name }}<small v-if="symbolPath(symbol)" class="code-outline-path">{{ symbolPath(symbol) }}</small></span><small>{{ symbol.line }}</small></button>
      <p v-if="error" class="code-panel-empty">{{ error }}</p>
      <p v-else-if="loading" class="code-panel-empty">正在读取项目符号，最多分析 250 个源码文件…</p>
      <p v-else-if="!filtered.length" class="code-panel-empty">{{ symbols.length ? '没有匹配的符号' : scope === 'project' ? '项目中没有可识别的符号' : '当前文件没有可识别的大纲。仍可使用 Ctrl+G 按行跳转。' }}</p>
      <p v-if="limited" class="code-outline-limit">已按文件数或大小限制结果</p>
    </div>
  </div>
</template>
<style scoped>
.code-outline { display: flex; flex-direction: column; min-height: 0; flex: 1; }
.code-outline-filter { display: flex; gap: 3px; padding: 4px 8px 7px; }
.code-outline-scopes { display: flex; gap: 3px; padding: 7px 8px 0; }
.code-outline-scopes button { flex: 1; min-height: 26px; border: 1px solid var(--line); border-radius: 3px; background: var(--surface); color: var(--muted); font-size: 10px; }
.code-outline-scopes button[aria-pressed="true"] { border-color: var(--accent); background: var(--surface-2); color: var(--text); }
.code-outline-scopes button:last-child:not(:nth-child(2)) { flex: 0 0 26px; }
.code-outline-filter input { flex: 1; }
.code-outline-filter button { padding: 3px; }
.code-outline-filter svg { transition: transform .12s ease; }
.code-outline-filter svg.collapsed { transform: rotate(-90deg); }
.code-outline-list { min-height: 0; flex: 1; overflow: auto; padding: 2px 5px 18px; }
.code-outline-list button { display: flex; width: 100%; min-height: 27px; align-items: center; gap: 6px; border: 0; border-radius: 3px; background: transparent; color: var(--text-soft, var(--text)); text-align: left; font-size: 11px; }
.code-outline-list button:hover, .code-outline-list button.current { background: var(--surface-2); color: var(--text); }
.code-outline-list button.current { box-shadow: inset 2px 0 var(--accent); }
.code-outline-list button svg { flex: 0 0 auto; color: var(--muted); }
.code-outline-list button span { min-width: 0; flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.code-outline-list .code-outline-path { display: block; overflow: hidden; color: var(--muted); font: 9px var(--font-mono, monospace); text-overflow: ellipsis; }
.code-outline-list button small { color: var(--muted); font: 9px var(--font-mono, monospace); }
.code-outline-limit { margin: 7px; color: var(--muted); font-size: 10px; }
</style>
