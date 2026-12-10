<script setup lang="ts">
import { computed } from 'vue';
import DOMPurify from 'dompurify';
import { marked, Renderer } from 'marked';
import { highlightTree, classHighlighter } from '@lezer/highlight';
import { javascriptLanguage, typescriptLanguage } from '@codemirror/lang-javascript';
import { pythonLanguage } from '@codemirror/lang-python';
import { goLanguage } from '@codemirror/lang-go';
import { jsonLanguage } from '@codemirror/lang-json';
const props = defineProps<{ content: string }>();
const emit = defineEmits<{ copy: [text: string] }>();
const escape = (text: string) => text.replace(/[&<>"']/g, char => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[char]!);
const html = computed(() => {
  const renderer = new Renderer();
  renderer.code = (code: string, info?: string) => {
    const label = (info || '').split(/\s/)[0] || 'text';
    const language = ({ javascript: javascriptLanguage, js: javascriptLanguage, typescript: typescriptLanguage, ts: typescriptLanguage,
      python: pythonLanguage, py: pythonLanguage, go: goLanguage, json: jsonLanguage } as Record<string, typeof javascriptLanguage>)[label.toLowerCase()];
    let source = ''; let offset = 0;
    if (language) highlightTree(language.parser.parse(code), classHighlighter, (from, to, classes) => {
      source += escape(code.slice(offset, from)) + `<span class="${classes}">${escape(code.slice(from, to))}</span>`; offset = to;
    });
    source += escape(code.slice(offset));
    return `<div class="quick-code"><div class="quick-code-header"><span>${escape(label)}</span><button type="button" class="quick-code-copy">复制代码</button></div><pre><code>${source}</code></pre></div>`;
  };
  return DOMPurify.sanitize(String(marked.parse(props.content, { renderer, async: false, gfm: true, breaks: true })), { USE_PROFILES: { html: true } });
});
function click(event: MouseEvent) {
  const target = (event.target as HTMLElement).closest('.quick-code-copy');
  if (target) emit('copy', target.closest('.quick-code')?.querySelector('code')?.textContent || '');
}
</script>
<template><div class="quick-ai-markdown" @click="click" v-html="html" /></template>
<style scoped>
.quick-ai-markdown :deep(.quick-code){margin:14px 0;border:1px solid var(--line);border-radius:10px;overflow:hidden;background:var(--surface-2)}.quick-ai-markdown :deep(.quick-code-header){display:flex;align-items:center;justify-content:space-between;padding:6px 14px;border-bottom:1px solid var(--line);font-size:11px;color:var(--muted)}.quick-ai-markdown :deep(.quick-code-copy){cursor:pointer;border:0;color:inherit;background:transparent;font:inherit;padding:4px}.quick-ai-markdown :deep(pre){overflow:auto;max-width:100%;padding:16px;margin:0}.quick-ai-markdown :deep(code){font-family:var(--font-mono,monospace);font-size:.92em}.quick-ai-markdown :deep(:not(pre)>code){background:var(--surface-2);padding:2px 4px;border-radius:4px}.quick-ai-markdown :deep(table){display:block;overflow:auto;border-collapse:collapse;max-width:100%}.quick-ai-markdown :deep(td),.quick-ai-markdown :deep(th){padding:8px 12px;border:1px solid var(--line)}.quick-ai-markdown :deep(img){max-width:100%}.quick-ai-markdown :deep(a){color:var(--accent)}.quick-ai-markdown :deep(blockquote){margin-left:0;border-left:3px solid var(--line);padding-left:16px;color:var(--muted)}.quick-ai-markdown :deep(.tok-keyword){color:var(--code-keyword,#b08bee)}.quick-ai-markdown :deep(.tok-string){color:var(--code-string,#83b68c)}.quick-ai-markdown :deep(.tok-number),.quick-ai-markdown :deep(.tok-bool){color:var(--code-number,#dca376)}.quick-ai-markdown :deep(.tok-comment){color:var(--muted)}.quick-ai-markdown :deep(.tok-function){color:var(--code-function,#74b8d5)}
</style>
