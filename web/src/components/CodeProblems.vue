<script setup lang="ts">
import { computed, ref } from 'vue';
import { CircleAlert, CircleCheck, CircleHelp, TriangleAlert, X } from '@lucide/vue';
import type { CodeProblem, ProblemFilter, ProblemSeverity } from '../codeProblems';
import { countProblems } from '../codeProblems';
import { fileName } from '../remoteFiles';
import FileTypeIcon from './FileTypeIcon.vue';
const props = defineProps<{ problems: CodeProblem[]; currentPath?: string; rootPath: string; syntaxLabel?: string; syntaxDetail?: string; syntaxChecked?: boolean }>();
const emit = defineEmits<{ open: [problem: CodeProblem]; clearFile: [path: string] }>();
const scope = ref<ProblemFilter>('all');
const severity = ref<'all' | ProblemSeverity>('all');
const fileQuery = ref('');
const counts = computed(() => countProblems(props.problems));
const visible = computed(() => props.problems.filter(problem =>
  (scope.value === 'all' || problem.path === props.currentPath)
  && (severity.value === 'all' || problem.severity === severity.value)
  && (!fileQuery.value.trim() || problem.path.toLowerCase().includes(fileQuery.value.trim().toLowerCase())),
));
const groups = computed(() => {
  const result = new Map<string, CodeProblem[]>();
  for (const problem of visible.value) result.set(problem.path, [...(result.get(problem.path) || []), problem]);
  return [...result];
});
const labels: Record<ProblemSeverity, string> = { error: '错误', warning: '警告', info: '提示' };
</script>
<template>
  <div class="code-problems">
    <div class="code-problem-scopes" role="group" aria-label="问题范围"><button :aria-pressed="scope === 'all'" @click="scope = 'all'">全部 <span>{{ problems.length }}</span></button><button :aria-pressed="scope === 'current'" :disabled="!currentPath" @click="scope = 'current'">当前文件</button></div>
    <div class="code-problem-filters"><button :aria-pressed="severity === 'all'" @click="severity = 'all'">全部</button><button class="error" :aria-pressed="severity === 'error'" @click="severity = 'error'"><CircleAlert :size="12" />{{ counts.error }}</button><button class="warning" :aria-pressed="severity === 'warning'" @click="severity = 'warning'"><TriangleAlert :size="12" />{{ counts.warning }}</button><button class="info" :aria-pressed="severity === 'info'" @click="severity = 'info'"><CircleHelp :size="12" />{{ counts.info }}</button></div>
    <label class="code-problem-search"><span class="sr-only">按文件筛选问题</span><input v-model="fileQuery" placeholder="按文件筛选" aria-label="按文件筛选问题" /></label>
    <p v-if="currentPath" class="code-diagnostic-scope" :data-supported="syntaxChecked" role="status"><span>{{ syntaxLabel || '语法检查' }}</span><small>{{ syntaxDetail || '使用当前语言的语法解析器检查完整文档。' }}</small></p>
    <div class="code-problem-list" role="list" aria-live="polite">
      <section v-for="[path, items] in groups" :key="path" class="code-problem-group" :data-problem-path="path">
        <header :title="path"><FileTypeIcon :path="path" :size="13" /><span>{{ fileName(path) }}</span><small>{{ items.length }}</small><button v-if="path === currentPath" aria-label="清除当前文件问题" title="清除当前文件问题" @click="emit('clearFile', path)"><X :size="12" /></button></header>
        <button v-for="problem in items" :key="problem.id" class="code-problem-row" :data-severity="problem.severity" :data-problem-source="problem.source" :aria-label="`${problem.source}${labels[problem.severity]}：${problem.message}，第 ${problem.line} 行第 ${problem.column} 列`" @click="emit('open', problem)"><component :is="problem.severity === 'error' ? CircleAlert : problem.severity === 'warning' ? TriangleAlert : CircleHelp" :size="13" /><span><strong>{{ problem.message }}</strong><small><b>{{ problem.source }}</b> · 行 {{ problem.line }}, 列 {{ problem.column }}</small></span></button>
      </section>
      <p v-if="!visible.length" class="code-panel-empty"><CircleCheck :size="24" />{{ problems.length ? '没有符合筛选条件的问题' : '当前没有发现问题' }}</p>
    </div>
  </div>
</template>
<style scoped>
.code-problems { display: flex; flex: 1; min-height: 0; flex-direction: column; }
.code-problem-scopes, .code-problem-filters { display: flex; gap: 3px; padding: 7px 8px 0; }
.code-problem-scopes button, .code-problem-filters button { display: inline-flex; min-height: 26px; flex: 1; align-items: center; justify-content: center; gap: 4px; border: 1px solid var(--line); border-radius: 3px; background: var(--surface); color: var(--muted); font-size: 10px; }
.code-problem-scopes button[aria-pressed="true"], .code-problem-filters button[aria-pressed="true"] { border-color: var(--accent); background: var(--surface-2); color: var(--text); }
.code-problem-filters { padding-top: 4px; }
.code-problem-filters .error { color: var(--icon-danger); }
.code-problem-filters .warning { color: var(--icon-warm); }
.code-problem-search { padding: 7px 8px; }
.code-problem-search input { width: 100%; }
.code-diagnostic-scope { display: grid; gap: 2px; margin: 0 8px 5px; padding: 6px 7px; border-left: 2px solid var(--accent); background: var(--surface); color: var(--text-soft, var(--text)); }
.code-diagnostic-scope[data-supported="false"] { border-left-color: var(--icon-warm); }
.code-diagnostic-scope span { font-size: 10px; font-weight: 500; }
.code-diagnostic-scope small { color: var(--muted); font-size: 9px; line-height: 1.45; }
.code-problem-list { min-height: 0; flex: 1; overflow: auto; padding: 0 5px 18px; }
.code-problem-list section + section { margin-top: 5px; }
.code-problem-list header { display: flex; position: sticky; z-index: 1; top: 0; align-items: center; gap: 5px; padding: 6px; background: var(--bg); color: var(--text-soft, var(--text)); font-size: 10px; }
.code-problem-list header span { min-width: 0; flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.code-problem-list header small { color: var(--muted); }
.code-problem-list header button { display: grid; padding: 2px; border: 0; background: transparent; color: var(--muted); }
.code-problem-row { display: flex; width: 100%; align-items: flex-start; gap: 7px; padding: 7px 6px; border: 0; border-radius: 3px; background: transparent; color: var(--text); text-align: left; font: inherit; }
.code-problem-row:hover, .code-problem-row:focus-visible { outline: none; background: var(--surface-2); }
.code-problem-row > svg { flex: 0 0 auto; margin-top: 2px; color: var(--icon-warm); }
.code-problem-row[data-severity="error"] > svg { color: var(--icon-danger); }
.code-problem-row[data-severity="info"] > svg { color: var(--muted); }
.code-problem-row span { display: grid; min-width: 0; gap: 3px; }
.code-problem-row strong { font-size: 11px; font-weight: 400; line-height: 1.45; overflow-wrap: anywhere; }
.code-problem-row small { color: var(--muted); font: 9px/1.4 var(--font-mono, monospace); }
.code-problem-row b { font-weight: 500; }
.code-panel-empty { display: grid; flex: 1; place-items: center; align-content: center; gap: 8px; padding: 28px 18px; color: var(--muted); text-align: center; }
.sr-only { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0, 0, 0, 0); white-space: nowrap; }
</style>
