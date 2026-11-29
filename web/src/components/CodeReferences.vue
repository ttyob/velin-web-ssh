<script setup lang="ts">
import { computed, ref } from 'vue';
import { ArrowDown, ArrowUp, CircleAlert, FunctionSquare, Search, X } from '@lucide/vue';
import { fileName } from '../remoteFiles';
import FileTypeIcon from './FileTypeIcon.vue';
export interface ReferenceMatch { path: string; line: number; column: number; text: string; start: number; end: number; }
const props = defineProps<{ word: string; items: ReferenceMatch[]; loading: boolean; error: string; partial: boolean }>();
const emit = defineEmits<{ open: [item: ReferenceMatch]; close: []; definition: []; refresh: [] }>();
const selected = ref(-1);
const groups = computed(() => [...props.items.reduce((result, item) => result.set(item.path, [...(result.get(item.path) || []), item]), new Map<string, ReferenceMatch[]>())]);
function move(direction: 1 | -1) {
  if (!props.items.length) return;
  selected.value = (selected.value + direction + props.items.length) % props.items.length;
  emit('open', props.items[selected.value]!);
}
</script>
<template>
  <div class="code-references">
    <header><FunctionSquare :size="14" /><strong>{{ word || '引用' }}</strong><span>{{ items.length }}{{ partial ? '+' : '' }}</span><button aria-label="上一个引用" :disabled="!items.length" title="上一个引用" @click="move(-1)"><ArrowUp :size="13" /></button><button aria-label="下一个引用" :disabled="!items.length" title="下一个引用" @click="move(1)"><ArrowDown :size="13" /></button><button aria-label="关闭引用面板" @click="emit('close')"><X :size="13" /></button></header>
    <div class="code-reference-actions"><button :disabled="loading || !word" @click="emit('definition')"><Search :size="12" />转到定义</button><button :disabled="loading || !word" @click="emit('refresh')">刷新引用</button></div>
    <p v-if="error" class="code-inline-error" role="alert"><CircleAlert :size="13" />{{ error }}</p>
    <p v-if="loading" class="code-panel-empty" role="status">正在查找 {{ word }} 的精确匹配…</p>
    <div v-else class="code-reference-list" role="list" aria-label="符号引用">
      <section v-for="[path, matches] in groups" :key="path"><header :title="path"><FileTypeIcon :path="path" :size="13" /><span>{{ fileName(path) }}</span><small>{{ matches.length }}</small></header><button v-for="match in matches" :key="`${path}:${match.line}:${match.column}`" role="listitem" @click="emit('open', match)"><span>{{ match.line }}</span><code>{{ match.text.slice(0, match.start) }}<mark>{{ match.text.slice(match.start, match.end) }}</mark>{{ match.text.slice(match.end) }}</code></button></section>
      <p v-if="!items.length" class="code-panel-empty">没有找到精确引用。可按 F12 尝试转到定义。</p>
      <p v-if="partial" class="code-outline-limit">搜索已达到接口上限；可缩小工作区或在文件搜索中继续查找。</p>
    </div>
  </div>
</template>
<style scoped>
.code-references { display: flex; flex: 1; min-height: 0; flex-direction: column; }
.code-references > header { display: flex; min-height: 35px; align-items: center; gap: 6px; padding: 5px 7px 5px 10px; border-bottom: 1px solid var(--line); }
.code-references > header > svg { color: var(--accent); }
.code-references > header strong { min-width: 0; flex: 1; overflow: hidden; text-overflow: ellipsis; font: 11px var(--font-mono, monospace); }
.code-references > header span { color: var(--muted); font-size: 10px; }
.code-references > header button { display: grid; padding: 3px; border: 0; background: transparent; color: var(--muted); }
.code-reference-actions { display: flex; gap: 4px; padding: 7px 8px; }
.code-reference-actions button { display: flex; flex: 1; min-height: 26px; align-items: center; justify-content: center; gap: 4px; border: 1px solid var(--line); border-radius: 3px; background: var(--surface); color: var(--text); font-size: 10px; }
.code-reference-list { min-height: 0; flex: 1; overflow: auto; padding: 0 5px 18px; }
.code-reference-list section header { display: flex; position: sticky; top: 0; z-index: 1; align-items: center; gap: 5px; padding: 6px; background: var(--bg); color: var(--text-soft, var(--text)); font-size: 10px; }
.code-reference-list section header span { min-width: 0; flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.code-reference-list section header small { color: var(--muted); }
.code-reference-list section button { display: flex; width: 100%; min-width: 0; align-items: flex-start; gap: 7px; padding: 5px 7px; border: 0; border-radius: 3px; background: transparent; color: var(--text); text-align: left; }
.code-reference-list section button:hover, .code-reference-list section button:focus-visible { outline: none; background: var(--surface-2); }
.code-reference-list section button span { flex: 0 0 32px; color: var(--muted); font: 9px/1.5 var(--font-mono, monospace); text-align: right; }
.code-reference-list code { min-width: 0; overflow: hidden; color: var(--text); font: 10px/1.5 var(--font-mono, monospace); text-overflow: ellipsis; white-space: nowrap; }
.code-reference-list mark { background: var(--editor-selection); color: var(--text); border-radius: 2px; }
.code-inline-error { display: flex; gap: 5px; align-items: flex-start; }
</style>
