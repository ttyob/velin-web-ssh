<script setup lang="ts">
import { computed, watch } from "vue";
import { GitMerge } from "@lucide/vue";
import GitSurface from "./GitSurface.vue";
import type { GitBranchMergePreview, GitBranchOverview, GitBranchOverviewBranch } from "../remoteGit";

const props = defineProps<{
  modelValue: boolean;
  embedded?: boolean;
  source?: GitBranchOverviewBranch;
  current?: GitBranchOverviewBranch;
  overview?: GitBranchOverview;
  preview?: GitBranchMergePreview;
  loading?: boolean;
  error?: string;
  busy?: boolean;
}>();
const emit = defineEmits<{ "update:modelValue": [boolean]; confirm: [mode: "default" | "no-ff" | "ff-only"] }>();
const mode = defineModel<"default" | "no-ff" | "ff-only">("mode", { default: "default" });

const sourceCounts = computed(() => {
  if (props.preview) return { ahead: props.preview.ahead, behind: props.preview.behind };
  if (!props.current || !props.source) return { ahead: props.source?.ahead || 0, behind: props.source?.behind || 0 };
  if (props.source.remoteName) {
    const local = props.overview?.local.find(item => item.name === props.source?.remoteName);
    if (local) return { ahead: local.ahead, behind: local.behind };
  }
  return { ahead: props.source.ahead || 0, behind: props.source.behind || 0 };
});
const canMerge = computed(() => Boolean(props.source && props.current && props.preview && !props.error && !props.loading && sourceCounts.value.ahead > 0 && (mode.value !== "ff-only" || sourceCounts.value.behind === 0)));
const targetState = computed(() => {
  if (!props.current) return "";
  if (sourceCounts.value.ahead === 0) return `${props.current.name} 已包含来源分支，本次合并不会加入新提交。`;
  if (mode.value === "ff-only") return `目标状态：${props.current.name} 直接前移 ${sourceCounts.value.ahead} 个提交。`;
  return sourceCounts.value.behind > 0
    ? `目标状态：保留 ${props.current.name} 的 ${sourceCounts.value.behind} 个提交，并创建合并提交，合入来源的 ${sourceCounts.value.ahead} 个提交。`
    : `目标状态：${props.current.name} 合入来源的 ${sourceCounts.value.ahead} 个提交${mode.value === "no-ff" ? "，并保留合并节点" : ""}。`;
});
watch(() => props.modelValue, value => { if (value && mode.value === "default") mode.value = "default"; });

function close() { emit("update:modelValue", false); }
function submit() { if (canMerge.value && !props.busy) emit("confirm", mode.value); }
</script>

<template>
  <GitSurface :embedded="embedded" :model-value="modelValue" class="git-branch-merge-dialog" title="合并分支" width="min(760px, calc(100vw - 28px))" append-to-body @update:model-value="emit('update:modelValue', $event)">
    <div class="git-merge-preview" aria-live="polite">
      <div class="git-merge-route"><span>{{ source?.name || '来源分支' }}</span><GitMerge :size="17" /><strong>{{ current?.name || '当前分支' }}</strong></div>
      <div v-if="loading" class="git-merge-loading">正在读取分支差异和提交标题…</div>
      <div v-else-if="error" class="git-merge-error">{{ error }}</div>
      <template v-else>
        <div class="git-merge-counts"><span>来源领先 <strong>{{ sourceCounts.ahead }}</strong> 个提交</span><span>来源落后 <strong>{{ sourceCounts.behind }}</strong> 个提交</span><span v-if="overview?.defaultBranch">默认分支 <strong>{{ overview.defaultBranch }}</strong></span></div>
        <div class="git-merge-strategy" role="radiogroup" aria-label="合并策略">
          <label><input v-model="mode" type="radio" value="default" />默认合并<small>可快进时直接快进，否则创建合并提交</small></label>
          <label><input v-model="mode" type="radio" value="no-ff" />始终创建合并提交<small>使用 --no-ff，保留分支合并节点</small></label>
          <label :class="{ disabled: sourceCounts.behind > 0 }"><input v-model="mode" type="radio" value="ff-only" :disabled="sourceCounts.behind > 0" />仅快进<small>{{ sourceCounts.behind > 0 ? '来源与当前分支已分叉，当前策略不可用' : '使用 --ff-only，无法快进时停止且不合并' }}</small></label>
        </div>
        <section v-if="preview?.commits.length" class="git-merge-commits"><header><strong>将合入的提交</strong><span>最多显示 20 条</span></header><ul><li v-for="commit in preview.commits" :key="commit.hash"><code>{{ commit.hash }}</code><span>{{ commit.subject }}</span></li></ul></section>
        <p v-else-if="sourceCounts.ahead === 0" class="git-merge-note">来源分支没有领先当前分支的提交，默认合并不会产生新内容；仅快进会停止。</p>
        <p class="git-merge-target-state">{{ targetState }}</p>
        <p class="git-merge-note">合并会在当前分支工作区执行。存在未保存编辑器文件时，操作会被保护机制阻止。</p>
      </template>
    </div>
    <template #footer><button class="git-merge-cancel" type="button" @click="close">取消</button><button class="git-merge-confirm" type="button" :disabled="!canMerge || busy" @click="submit">{{ busy ? '正在创建任务…' : '合并到此分支' }}</button></template>
  </GitSurface>
</template>

<style scoped>
.git-merge-preview { display: grid; gap: 14px; color: var(--text); }
.git-merge-route { display: flex; align-items: center; gap: 10px; padding: 12px; border: 1px solid var(--line-strong); background: var(--surface-2); font: 12px var(--font-mono, monospace); }
.git-merge-route span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.git-merge-route strong { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--accent-strong); }
.git-merge-counts { display: flex; flex-wrap: wrap; gap: 8px; color: var(--muted); font-size: 11px; }
.git-merge-counts span { padding: 5px 8px; border: 1px solid var(--line-strong); }
.git-merge-counts strong { color: var(--text); }
.git-merge-strategy { display: grid; gap: 6px; }
.git-merge-strategy label { display: grid; grid-template-columns: 18px minmax(0, 1fr); gap: 2px 8px; padding: 8px 9px; border: 1px solid var(--line-strong); cursor: pointer; font-size: 12px; }
.git-merge-strategy label.disabled { opacity: .55; cursor: default; }
.git-merge-strategy input { grid-row: span 2; margin: 2px 0 0; accent-color: var(--accent); }
.git-merge-strategy small { color: var(--muted); font-size: 10px; }
.git-merge-commits { border: 1px solid var(--line-strong); }
.git-merge-commits header { display: flex; justify-content: space-between; gap: 12px; padding: 8px 10px; border-bottom: 1px solid var(--line-strong); font-size: 11px; }
.git-merge-commits header span { color: var(--muted); }
.git-merge-commits ul { max-height: 230px; overflow: auto; margin: 0; padding: 0; list-style: none; }
.git-merge-commits li { display: flex; gap: 9px; min-height: 31px; align-items: center; padding: 4px 10px; border-top: 1px solid var(--line); font-size: 11px; }
.git-merge-commits li:first-child { border-top: 0; }
.git-merge-commits code { flex: 0 0 60px; color: var(--accent-strong); font: 10px var(--font-mono, monospace); }
.git-merge-commits li span { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.git-merge-note, .git-merge-error, .git-merge-loading { margin: 0; padding: 8px 10px; color: var(--muted); font-size: 11px; line-height: 1.55; }
.git-merge-target-state { margin: 0; padding: 8px 10px; border: 1px solid var(--line-strong); background: var(--surface-2); color: var(--text); font-size: 11px; line-height: 1.55; }
.git-merge-error { border: 1px solid #784b47; background: #321f1e; color: #e6aaa4; }
.git-merge-cancel, .git-merge-confirm { min-height: 30px; padding: 5px 12px; border: 1px solid var(--line-strong); background: var(--surface-2); color: var(--text); cursor: pointer; font: 12px var(--font-ui, sans-serif); }
.git-merge-confirm { border-color: var(--accent); background: var(--accent); color: var(--accent-contrast, #fff); }
.git-merge-confirm:disabled { opacity: .55; cursor: default; }
</style>
