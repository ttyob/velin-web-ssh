<script setup lang="ts">
import { computed } from "vue";
import GitSurface from "./GitSurface.vue";
import type { GitBranchMergePreview, GitBranchOverviewCommit } from "../remoteGit";

const props = defineProps<{ modelValue: boolean; preview?: GitBranchMergePreview }>();
const emit = defineEmits<{ "update:modelValue": [boolean]; confirm: [] }>();

const MAX_ROWS = 12;
const commitTypes = [
  { key: "feat", label: "功能" },
  { key: "fix", label: "修复" },
  { key: "perf", label: "性能" },
  { key: "refactor", label: "重构" },
  { key: "docs", label: "文档" },
  { key: "test", label: "测试" },
  { key: "style", label: "样式" },
  { key: "build", label: "构建" },
  { key: "ci", label: "集成" },
  { key: "chore", label: "杂项" },
  { key: "revert", label: "回滚" },
  { key: "other", label: "其他" },
] as const;
type CommitTypeKey = (typeof commitTypes)[number]["key"];

const prefixPattern = /^([a-zA-Z]+)(?:\([^)]*\))?!?:\s*/;

function typeKeyOf(subject: string): CommitTypeKey {
  const matched = subject.trim().match(prefixPattern)?.[1].toLowerCase();
  return commitTypes.some(type => type.key === matched) ? matched as CommitTypeKey : "other";
}

function subjectText(subject: string) {
  return subject.trim().replace(prefixPattern, "") || subject.trim();
}

function formatCount(value: number) {
  return value.toLocaleString("zh-CN");
}

const grouped = computed(() => {
  const buckets = new Map<CommitTypeKey, GitBranchOverviewCommit[]>();
  for (const commit of props.preview?.commits || []) {
    const key = typeKeyOf(commit.subject);
    buckets.set(key, [...(buckets.get(key) || []), commit]);
  }
  const listed = props.preview?.commits.length || 0;
  let remaining = MAX_ROWS;
  let hidden = Math.max(0, (props.preview?.ahead || 0) - listed);
  const groups: Array<{ key: CommitTypeKey; label: string; total: number; commits: GitBranchOverviewCommit[] }> = [];
  for (const type of commitTypes) {
    const commits = buckets.get(type.key);
    if (!commits?.length) continue;
    const shown = commits.slice(0, Math.max(0, remaining));
    remaining -= shown.length;
    hidden += commits.length - shown.length;
    if (shown.length) groups.push({ key: type.key, label: type.label, total: commits.length, commits: shown });
  }
  return { groups, hidden };
});

const state = computed(() => {
  const preview = props.preview;
  if (!preview?.ahead) return { label: "无新提交", tone: "idle" };
  if (!preview.behind) return { label: "可快进", tone: "fast" };
  return { label: "已分叉", tone: "diverged" };
});

const summary = computed(() => {
  const preview = props.preview;
  if (!preview) return "";
  if (!preview.ahead) return "没有可合入的新提交";
  const head = "将合入 " + formatCount(preview.ahead) + " 个提交";
  return preview.behind
    ? head + " · " + preview.target + " 领先 " + formatCount(preview.behind) + " 个提交"
    : head + " · 可直接快进";
});

const hint = computed(() => {
  const preview = props.preview;
  if (!preview) return "";
  if (!preview.ahead) return "来源分支没有领先当前分支的提交，无需合并。";
  return preview.behind
    ? "在 " + preview.target + " 上创建合并提交；有冲突时需要手动处理。"
    : "在 " + preview.target + " 上直接快进，不产生合并提交。";
});

const canMerge = computed(() => Boolean(props.preview?.ahead));

function close() {
  emit("update:modelValue", false);
}

function submit() {
  if (!canMerge.value) return;
  emit("confirm");
  emit("update:modelValue", false);
}
</script>

<template>
  <GitSurface :model-value="modelValue" append-to-body align-center class="branch-merge-preview-dialog" title="合并分支预览" width="min(520px, calc(100vw - 26px))" @update:model-value="emit('update:modelValue', $event)">
    <div v-if="preview" class="preview-shell">
      <div class="preview-route">
        <code :title="preview.source">{{ preview.source }}</code>
        <span class="preview-arrow" aria-hidden="true">→</span>
        <strong :title="preview.target">{{ preview.target }}</strong>
        <span class="preview-badge" :class="state.tone">{{ state.label }}</span>
      </div>
      <p class="preview-summary">{{ summary }}</p>
      <div v-if="grouped.groups.length" class="preview-groups">
        <section v-for="group in grouped.groups" :key="group.key" class="preview-group">
          <header>
            <span class="preview-dot" :class="group.key" aria-hidden="true"></span>
            <strong>{{ group.label }}</strong>
            <code v-if="group.key !== 'other'">{{ group.key }}</code>
            <span class="preview-count">{{ group.total }}</span>
          </header>
          <ul>
            <li v-for="commit in group.commits" :key="commit.hash">
              <code>{{ commit.hash.slice(0, 10) }}</code>
              <span :title="commit.subject">{{ subjectText(commit.subject) }}</span>
            </li>
          </ul>
        </section>
        <p v-if="grouped.hidden" class="preview-more">另有 {{ grouped.hidden }} 个提交未显示</p>
      </div>
      <p v-else class="preview-empty">来源分支没有领先当前分支的提交。</p>
      <p class="preview-hint">{{ hint }}</p>
    </div>
    <template #footer>
      <div class="preview-actions">
        <button class="preview-cancel" type="button" @click="close">取消</button>
        <button class="preview-confirm" type="button" :disabled="!canMerge" @click="submit">合并到 {{ preview?.target || "当前分支" }}</button>
      </div>
    </template>
  </GitSurface>
</template>

<style scoped>
.preview-shell { display: grid; gap: 9px; color: var(--text); font-size: 12px; }
.preview-route { display: flex; align-items: center; gap: 6px; min-width: 0; }
.preview-route code, .preview-route strong { overflow: hidden; font: 12px/1.5 var(--font-mono, ui-monospace, SFMono-Regular, Menlo, monospace); text-overflow: ellipsis; white-space: nowrap; }
.preview-route code { min-width: 0; color: var(--muted); }
.preview-route strong { min-width: 0; color: var(--accent-strong); font-weight: 500; }
.preview-arrow { flex: none; color: var(--muted); }
.preview-badge { margin-left: auto; flex: none; padding: 1px 7px; border: 1px solid var(--line); border-radius: 9px; color: var(--muted); font-size: 10px; line-height: 1.5; }
.preview-badge.diverged { border-color: #6a5a3f; color: #d9b276; }
.preview-badge.fast { border-color: #3f6049; color: #8fc79f; }
.preview-summary, .preview-hint, .preview-empty, .preview-more { margin: 0; }
.preview-summary { color: var(--muted); font-size: 11px; line-height: 1.5; }
.preview-groups { border-top: 1px solid var(--line); }
.preview-group { padding: 7px 0 4px; border-bottom: 1px solid var(--line); }
.preview-group header { display: flex; min-height: 18px; align-items: center; gap: 6px; }
.preview-group header strong { color: var(--text); font-size: 11px; font-weight: 550; }
.preview-group header code { color: var(--muted); font: 10px/1 var(--font-mono, ui-monospace, monospace); }
.preview-count { margin-left: auto; color: var(--muted); font-size: 10px; font-variant-numeric: tabular-nums; }
.preview-dot { width: 6px; height: 6px; flex: none; border-radius: 50%; background: #6f7783; }
.preview-dot.feat { background: #6ba6df; }
.preview-dot.fix { background: #e08a6a; }
.preview-dot.perf { background: #c9a15f; }
.preview-dot.refactor { background: #a68bd6; }
.preview-dot.docs { background: #7fb2a6; }
.preview-dot.test { background: #8fbf7a; }
.preview-dot.style { background: #c48fbe; }
.preview-dot.build { background: #b0a06a; }
.preview-dot.ci { background: #6fa8b8; }
.preview-dot.chore { background: #8d96a5; }
.preview-dot.revert { background: #d1746e; }
.preview-group ul { margin: 1px 0 0; padding: 0; list-style: none; }
.preview-group li { display: flex; min-width: 0; align-items: baseline; gap: 8px; padding: 2px 0 2px 12px; font-size: 11px; line-height: 1.6; }
.preview-group li code { flex: none; color: var(--accent-strong); font: 10px/1.6 var(--font-mono, ui-monospace, monospace); opacity: .75; }
.preview-group li span { min-width: 0; overflow: hidden; color: var(--text); text-overflow: ellipsis; white-space: nowrap; }
.preview-empty, .preview-more { color: var(--muted); font-size: 10.5px; }
.preview-more { padding: 6px 0 0; }
.preview-hint { padding-top: 1px; color: var(--muted); font-size: 10.5px; line-height: 1.55; }
.preview-actions { display: flex; justify-content: flex-end; gap: 8px; }
.preview-cancel, .preview-confirm { min-height: 29px; padding: 4px 13px; border: 1px solid var(--line); border-radius: 4px; background: transparent; color: var(--text); cursor: pointer; font: 12px var(--font-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif); }
.preview-cancel:hover { background: var(--surface-2); }
.preview-confirm { border-color: var(--accent); background: var(--accent); color: #fff; }
.preview-confirm:hover:not(:disabled) { border-color: var(--accent-strong); background: var(--accent-strong); }
.preview-confirm:disabled { opacity: .5; cursor: not-allowed; }
</style>
