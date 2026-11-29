<script setup lang="ts">
import { computed } from 'vue';
import DOMPurify from 'dompurify';
import { marked } from 'marked';
import { FileText } from '@lucide/vue';

const props = withDefaults(defineProps<{ content: string; path: string; split?: boolean }>(), { split: false });

const html = computed(() => {
  const rendered = marked.parse(props.content, { gfm: true, breaks: true, async: false });
  return DOMPurify.sanitize(String(rendered), { USE_PROFILES: { html: true } });
});
</script>

<template>
  <section class="markdown-split-preview" :class="{ 'is-split': split }" aria-label="Markdown 预览">
    <header v-if="split"><span>预览</span><small>{{ path.split('/').at(-1) }}</small></header>
    <article v-if="content.trim()" class="markdown-preview-content" v-html="html" />
    <div v-else class="markdown-preview-empty"><FileText :size="24" /><span>文档为空</span><small>输入 Markdown 后，这里会实时更新。</small></div>
  </section>
</template>

<style>
.markdown-split-preview { display: flex; min-width: 0; min-height: 0; flex: 1; flex-direction: column; overflow: hidden; border-left: 1px solid var(--line); background: var(--bg); color: var(--text-soft, var(--text)); }
.markdown-split-preview > header { display: flex; min-height: 27px; align-items: center; gap: 8px; padding: 0 12px; border-bottom: 1px solid var(--line); background: color-mix(in srgb, var(--surface-2) 72%, var(--bg)); color: var(--muted); font-size: 10px; letter-spacing: .04em; }
.markdown-split-preview > header small { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text-soft, var(--text)); font-size: 10px; letter-spacing: 0; }
.markdown-preview-content { min-height: 0; overflow: auto; padding: 20px clamp(18px, 4vw, 40px) 56px; font: 13px/1.72 var(--font-ui, sans-serif); overflow-wrap: anywhere; scrollbar-width: thin; }
.markdown-preview-content :first-child { margin-top: 0; }
.markdown-preview-content :last-child { margin-bottom: 0; }
.markdown-preview-content h1, .markdown-preview-content h2, .markdown-preview-content h3, .markdown-preview-content h4, .markdown-preview-content h5, .markdown-preview-content h6 { margin: 1.35em 0 .55em; color: var(--text); font-weight: 600; line-height: 1.3; }
.markdown-preview-content h1 { padding-bottom: .25em; border-bottom: 1px solid var(--line); font-size: 1.9em; }
.markdown-preview-content h2 { padding-bottom: .18em; border-bottom: 1px solid color-mix(in srgb, var(--line) 72%, transparent); font-size: 1.45em; }
.markdown-preview-content h3 { font-size: 1.2em; }
.markdown-preview-content p { margin: .65em 0; }
.markdown-preview-content ul, .markdown-preview-content ol { margin: .55em 0; padding-left: 2em; }
.markdown-preview-content li + li { margin-top: .16em; }
.markdown-preview-content blockquote { margin: .9em 0; padding: .2em 1em; border-left: 3px solid var(--icon-warm); background: color-mix(in srgb, var(--surface-2) 48%, transparent); color: var(--muted); }
.markdown-preview-content code { padding: .12em .35em; border-radius: 3px; background: var(--surface-2); color: var(--code-string); font: .92em/1.5 var(--font-mono, monospace); }
.markdown-preview-content pre { margin: .85em 0; padding: 12px 14px; overflow: auto; border: 1px solid var(--line); border-radius: 3px; background: var(--surface-2); }
.markdown-preview-content pre code { padding: 0; background: transparent; color: inherit; }
.markdown-preview-content a { color: var(--accent-strong); text-decoration: none; }
.markdown-preview-content a:hover { text-decoration: underline; }
.markdown-preview-content hr { margin: 1.5em 0; border: 0; border-top: 1px solid var(--line); }
.markdown-preview-content img { max-width: 100%; height: auto; border-radius: 3px; }
.markdown-preview-content table { width: 100%; margin: .85em 0; border-collapse: collapse; }
.markdown-preview-content th, .markdown-preview-content td { padding: 6px 9px; border: 1px solid var(--line); text-align: left; }
.markdown-preview-content th { background: var(--surface-2); color: var(--text); }
.markdown-preview-content input[type="checkbox"] { width: auto; margin-right: 5px; }
.markdown-preview-empty { display: flex; min-height: 210px; flex: 1; align-items: center; justify-content: center; flex-direction: column; gap: 7px; color: var(--muted); text-align: center; }
.markdown-preview-empty svg { opacity: .55; }
.markdown-preview-empty small { font-size: 10px; }
@media (max-width: 760px) {
  .markdown-split-preview { border-top: 1px solid var(--line); border-left: 0; }
  .markdown-preview-content { padding: 16px 14px 42px; }
}
</style>
