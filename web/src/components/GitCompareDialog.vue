<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { Save, Sparkles } from "@lucide/vue";
import { api, csrfHeaders, json } from "../api";
import type { GitChange } from "../git";
import type { GitMergeStages } from "../remoteGit";
import type { Host } from "../types";
import { normalizeGitText, parseMergeConflicts } from "../gitMerge";
import { truncateGitAIContent } from "../gitAI";
import GitCompareEditor from "./GitCompareEditor.vue";
import GitSurface from "./GitSurface.vue";
import CodeDiffDialog from "./CodeDiffDialog.vue";
import { createRemoteFiles } from "../remoteFiles";
import { createRemoteGit } from "../remoteGit";
import { canLoadDiff, emptyDiffFile, needsDiffPreview, type DiffFilePreview as FilePreview } from "../codeDiff";

const props = defineProps<{
  modelValue: boolean; host?: Host; sessionId?: string; repository: string;
  change?: GitChange; merge?: boolean; aiConfigured?: boolean; embedded?: boolean;
  leftLabel?: string; rightLabel?: string;
}>();
const emit = defineEmits<{ "update:modelValue": [boolean]; saved: []; dirty: [boolean]; busy: [boolean] }>();
const editorRef = ref<{ acceptLeft: () => void; acceptRight: () => void }>();
const savedSnapshot = ref<string>();
const loading = ref(false), saving = ref(false), analyzing = ref(false);
const error = ref("");
const left = ref(""), right = ref(""), initialResult = ref(""), result = ref("");
const version = ref("");
const ready = ref(false);
const preview = ref<FilePreview>();
const diffStateKey = computed(() => `git-compare:${props.host?.id}:${props.repository}:${props.change?.path}`);
const mergeTitle = computed(() => `合并修订 · ${props.change?.path || '完整文件'}`);
const conflicts = ref(0);
const analysis = ref("");
const analysisOpen = ref(false);
const dirty = computed(() => props.modelValue && props.merge && result.value !== (savedSnapshot.value ?? normalizeGitText(initialResult.value)));
let generation = 0;
let originalText = "";

function quote(value: string) { return `'${value.replace(/'/g, `'\\''`)}'`; }
function textURL() {
  const q = new URLSearchParams({ path: `${props.repository.replace(/\/$/, "")}/${props.change!.path}` });
  if (props.sessionId) q.set("session", props.sessionId);
  return `/api/sftp/${props.host!.id}/text?${q}`;
}
async function blob(revision: string, path = props.change!.path) {
  const q = new URLSearchParams({ repository: props.repository, path, revision });
  return api<{ content: string; exists: boolean }>(`/api/hosts/${props.host!.id}/agent/git-text?${q}`);
}
async function stageSnapshot() {
  if (!props.host || !props.change) throw new Error("缺少合并文件信息");
  const snapshot = await createRemoteGit(props.host.id).mergeStages(props.repository, props.change.path);
  if (!snapshot || !snapshot.stages || (!snapshot.stages.base && !snapshot.stages.ours && !snapshot.stages.theirs)) return undefined;
  return snapshot;
}
async function load(force = false) {
  if (!props.modelValue || !props.change || !props.host) return;
  const current = ++generation;
  ready.value = false; preview.value = undefined; loading.value = true; error.value = ""; analysis.value = "";
  try {
  if (props.merge) {
      const [baseSnapshot, a, b, work, snapshot] = await Promise.all([
        blob("1"), blob("2"), blob("3"), readWorktree(), stageSnapshot(),
      ]);
      if (current !== generation) return;
      left.value = a.content; right.value = b.content;
      base.value = baseSnapshot.content;
      if (!snapshot) throw new Error("该文件已不再是未合并状态，请刷新 Git 状态");
      mergeStagesState.value = snapshot.stages;
      mergeFingerprintState.value = snapshot.fingerprint;
      mergeWorktreeVersion.value = snapshot.worktreeVersion;
      // stage 1 is the common ancestor. It is displayed separately and used
      // for a stable three-way model; both sides may legitimately be absent.
      originalText = work.content;
      initialResult.value = work.content;
      result.value = normalizeGitText(work.content);
      version.value = work.version;
      conflicts.value = parseMergeConflicts(result.value).length;
      // A deletion conflict has no editable side. It is resolved from the file
      // list as a deletion, not by treating an empty buffer as a valid merge.
      const deletion = (mergeStagesState.value.ours === undefined && mergeStagesState.value.theirs !== undefined) || (mergeStagesState.value.theirs === undefined && mergeStagesState.value.ours !== undefined);
      if (deletion) conflicts.value = conflicts.value + 1;
    } else {
      const git = createRemoteGit(props.host.id), files = createRemoteFiles(props.host.id, props.sessionId || "");
      const oldPath = props.change.originalPath || props.change.path;
      const remotePath = `${props.repository.replace(/\/$/, "")}/${props.change.path}`;
      const deleted = props.change.worktree === "D" || props.change.index === "D" && props.change.worktree === " ";
      const [leftInfo, rightInfo] = await Promise.all([
        props.change.index === "?" ? emptyDiffFile() : git.fileInfo(props.repository, oldPath, "HEAD"),
        deleted ? emptyDiffFile() : files.info(remotePath),
      ]);
      if (current !== generation) return;
      const info = { left: { ...leftInfo, imageURL: git.imageURL(props.repository, oldPath, "HEAD") }, right: { ...rightInfo, imageURL: files.imageURL(remotePath), downloadURL: files.downloadURL(remotePath) } };
      if (needsDiffPreview(info) && (!force || !canLoadDiff(info))) { preview.value = info; return; }
      const a = props.change.index === "?" ? { content: "" } : await blob("HEAD", props.change.originalPath || props.change.path);
      let content = "";
      if (props.change.worktree !== "D" && !(props.change.index === "D" && props.change.worktree === " ")) {
        content = (await api<{ content: string }>(textURL())).content;
      }
      if (current !== generation) return;
      left.value = a.content; right.value = content;
    }
    ready.value = true;
  } catch (cause) {
    if (current === generation) error.value = cause instanceof Error ? cause.message : "完整文件读取失败";
  } finally {
    if (current === generation) loading.value = false;
  }
}
const base = ref("");
const mergeStagesState = ref<GitMergeStages>();
const mergeFingerprintState = ref("");
const mergeWorktreeVersion = ref("");
const worktreeMissing = computed(() => props.merge && Boolean(mergeStagesState.value) && originalText === "" && !version.value);

async function readWorktree() {
  try { return await api<{ content: string; version: string }>(textURL()); }
  catch (cause) {
    // A delete/modify conflict can legitimately have no worktree file.
    if (cause && typeof cause === "object" && "status" in cause && (cause as { status?: number }).status === 404) return { content: "", version: "" };
    throw cause;
  }
}

function stageChanged(current: Awaited<ReturnType<typeof stageSnapshot>>) {
  return !current || current.fingerprint !== mergeFingerprintState.value ||
    current.stages.base?.oid !== mergeStagesState.value?.base?.oid ||
    current.stages.ours?.oid !== mergeStagesState.value?.ours?.oid ||
    current.stages.theirs?.oid !== mergeStagesState.value?.theirs?.oid;
}

async function save(resolve: boolean) {
  if (!ready.value || saving.value) return;
  if (resolve && /^(?:<{7,}|={7,}|>{7,}|\|{7,})(?: .*)?$/m.test(result.value)) {
    ElMessage.warning("最终文件仍含冲突标记，请处理后再标记已解决"); return;
  }
  if (resolve && props.merge && mergeStagesState.value && !mergeStagesState.value.ours && !mergeStagesState.value.theirs) {
    ElMessage.warning("双方都删除了该文件，请从冲突列表接受删除"); return;
  }
  const content = originalText.includes("\r\n") ? result.value.replace(/\n/g, "\r\n") : result.value;
  if (!worktreeMissing.value && !content && originalText) {
    try { await ElMessageBox.confirm("最终文件为空，保存将清空整个文件，确认继续？", "保存空文件", { type: "warning" }); } catch { return; }
  }
  // A delete/modify conflict may have no worktree file at all. Creating an
  // empty draft here would silently turn a deletion into an empty file.
  if (!resolve && worktreeMissing.value) {
    ElMessage.warning("该冲突没有工作区文件，请从冲突列表接受删除或重新打开冲突"); return;
  }
  saving.value = true;
  try {
    // Validate the three staged versions before either saving a draft or
    // marking the file resolved. The draft path intentionally leaves the
    // unmerged index untouched.
    if (props.merge && props.change && mergeStagesState.value) {
      const snapshot = await stageSnapshot();
      if (stageChanged(snapshot)) throw new Error("Git 冲突版本或索引已变化，请关闭并重新打开冲突文件");
      if (resolve) {
        await createRemoteGit(props.host!.id).resolveMerge(props.repository, {
          path: props.change.path, resolution: "content", content,
          expectedVersion: mergeWorktreeVersion.value, expectedStages: mergeStagesState.value, expectedFingerprint: mergeFingerprintState.value,
        });
        savedSnapshot.value = result.value; originalText = content;
        ElMessage.success("合并结果已保存并标记为解决");
        emit("saved"); emit("update:modelValue", false);
        return;
      }
      const response = await createRemoteFiles(props.host!.id, props.sessionId || "").save(
        `${props.repository.replace(/\/$/, "")}/${props.change.path}`, content, version.value, !content,
      );
      version.value = response.version;
      originalText = content;
      savedSnapshot.value = result.value;
      const latest = await stageSnapshot();
      if (latest) mergeWorktreeVersion.value = latest.worktreeVersion;
      ElMessage.success("合并草稿已保存，冲突状态仍由 Git 保留");
      emit("saved");
      return;
    }
    // Verify the source index has not changed while the merge dialog was open.
    const [a, b] = await Promise.all([blob("2"), blob("3")]);
    if (a.content !== left.value || b.content !== right.value) throw new Error("Git 冲突版本已变化，请重新打开文件后处理");
    const response = await fetch(textURL(), {
      method: "PUT", credentials: "same-origin",
      headers: { ...await csrfHeaders(), "Content-Type": "text/plain; charset=utf-8", "If-Match": `"${version.value}"`, ...(!content ? { "X-Jeex Terminal-Allow-Empty": "true" } : {}) },
      body: content,
    });
    const body = await response.json();
    if (!response.ok) throw new Error(body.message || "保存失败");
    version.value = body.version; originalText = content;
    // Do not reset the editor document (or undo history) after saving.
    savedSnapshot.value = result.value;
    if (resolve) {
      const outcome = await api<{ success: boolean; output?: string; error?: string }>(`/api/hosts/${props.host!.id}/agent/command`, {
        method: "POST", body: json({ command: `git -C ${quote(props.repository)} --literal-pathspecs add -- ${quote(props.change!.path)}` }),
      });
      if (!outcome.success) throw new Error(outcome.output || outcome.error || "文件已保存，但标记解决失败");
      ElMessage.success("完整文件已保存并标记为已解决");
      emit("saved"); emit("update:modelValue", false);
    } else {
      ElMessage.success("完整文件已保存"); emit("saved");
    }
  } catch (cause) {
    ElMessage.error(cause instanceof Error ? cause.message : "保存失败");
  } finally { saving.value = false; }
}
async function beforeClose(done: () => void) {
  if (saving.value) return;
  if (dirty.value) {
    try { await ElMessageBox.confirm("最终文件还有未保存的修改，确定关闭？", "关闭合并", { type: "warning", confirmButtonText: "放弃修改", cancelButtonText: "取消" }); } catch { return; }
  }
  done();
}
async function analyze() {
  analyzing.value = true; analysisOpen.value = true;
  try {
    const baseSection = base.value ? `共同祖先完整文件：\n${base.value}\n\n` : "";
    const request = await api<{ message: string }>("/api/agent/git-assist", {
      method: "POST", body: json({ kind: "conflict_analysis", path: props.change?.path, content: truncateGitAIContent(`${baseSection}当前分支完整文件：\n${left.value}\n\n传入分支完整文件：\n${right.value}\n\n当前合并结果：\n${result.value}`) }),
    });
    analysis.value = request.message;
  } catch (cause) { analysis.value = cause instanceof Error ? cause.message : "分析失败"; }
  finally { analyzing.value = false; }
}
watch([() => props.modelValue, () => props.repository, () => props.change?.path, () => props.merge], ([open]) => {
  if (open) { savedSnapshot.value = undefined; void load(); }
  else { generation++; ready.value = false; analysisOpen.value = false; }
}, { immediate: true });
async function confirmClose() {
  let allowed = false;
  await beforeClose(() => { allowed = true; });
  return allowed;
}
async function saveCurrent() { if (props.modelValue && props.merge) await save(false); }
defineExpose({ confirmClose, saveCurrent });
watch(dirty, value => emit("dirty", Boolean(value)));
watch(saving, value => emit("busy", value));
</script>

<template>
  <CodeDiffDialog
    v-if="!merge"
    :model-value="modelValue"
    :path="change?.path || ''"
    :state-key="diffStateKey"
    :left="left"
    :right="right"
    left-label="HEAD · 提交版本"
    right-label="Working Tree · 远程文件"
    :preview="preview"
    :loading="loading"
    :error="error"
    :can-edit="false"
    :refreshable="true"
    @update:model-value="emit('update:modelValue', $event)"
    @refresh="load()"
    @load="load(true)"
  />
  <div v-else :class="{ 'git-compare-embedded': embedded }" v-show="modelValue">
  <GitSurface v-show="!embedded || !analysisOpen" :embedded="embedded" :model-value="modelValue" :class="['git-full-compare-dialog', { 'is-merge': merge }]" :title="mergeTitle" width="calc(100vw - 40px)" top="3vh" append-to-body :close-on-click-modal="false" :before-close="beforeClose" @update:model-value="emit('update:modelValue', $event)">
    <div v-loading="loading" class="git-full-compare-content">
      <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon />
      <GitCompareEditor v-if="ready" ref="editorRef" :left="left" :right="right" :base="base" :result="initialResult" :merge="merge" :path="change?.path" :left-label="leftLabel" :right-label="rightLabel" @change="result = $event" @conflicts="conflicts = $event" />
    </div>
    <template #footer>
      <div v-if="merge" class="git-merge-footer-leading">
        <el-button :disabled="!ready || saving || conflicts === 0" @click="editorRef?.acceptLeft()">接受左侧</el-button>
        <el-button :disabled="!ready || saving || conflicts === 0" @click="editorRef?.acceptRight()">接受右侧</el-button>
      </div>
      <el-button v-if="merge" :icon="Sparkles" :disabled="!ready || !aiConfigured || saving" :loading="analyzing" @click="analyze">AI 分析</el-button>
      <el-button :disabled="saving" @click="beforeClose(() => emit('update:modelValue', false))">关闭</el-button>
      <template v-if="merge">
        <span class="git-merge-side-note">{{ mergeStagesState?.theirs === undefined ? '传入版本已删除' : mergeStagesState?.ours === undefined ? '当前版本已删除' : conflicts > 0 ? `${conflicts} 处冲突待处理` : '冲突已全部处理' }}</span>
        <el-button :icon="Save" :disabled="!ready || saving || worktreeMissing" :loading="saving" @click="save(false)">保存完整文件</el-button>
        <el-button type="primary" :disabled="!ready || saving || conflicts > 0" :loading="saving" @click="save(true)">保存并标记已解决</el-button>
      </template>
    </template>
  </GitSurface>
  <GitSurface :embedded="embedded" v-model="analysisOpen" title="AI 冲突分析" width="min(820px, calc(100vw - 30px))" append-to-body>
    <pre v-loading="analyzing" class="git-merge-ai-result">{{ analysis }}</pre>
  </GitSurface>
  </div>
</template>

<style scoped>
.git-compare-embedded { height: 100%; min-height: 0; position: relative; }
.git-compare-embedded :deep(.git-inline-body) { display: flex; flex-direction: column; min-height: 0; overflow: hidden; }
.git-compare-embedded .git-full-compare-content { flex: 1; min-height: 0; overflow: hidden; }
.git-compare-embedded :deep(.git-compare-editor) { display: flex; flex-direction: column; height: 100%; min-height: 0; }
.git-compare-embedded :deep(.git-compare-workspace) { flex: 1; min-height: 0; }
.git-compare-embedded :deep(.git-compare-body) { flex: 1; height: auto; min-height: 0; }
.git-compare-embedded :deep(.git-merge-filebar), .git-compare-embedded :deep(.git-compare-controls), .git-compare-embedded :deep(.git-compare-headings), .git-compare-embedded :deep(.git-global-horizontal) { flex-shrink: 0; }
.git-compare-embedded > .git-inline-surface + .git-inline-surface { position: absolute; inset: 0; z-index: 2; }
.git-compare-embedded .git-merge-ai-result { flex: 1; max-height: none; min-height: 0; }
.git-compare-embedded :deep(.cm-editor) { color: var(--text); background: var(--bg); }
.git-compare-embedded :deep(.cm-gutters) { color: var(--muted); background: var(--surface); border-color: var(--line); }
.git-compare-embedded :deep(.cm-activeLine), .git-compare-embedded :deep(.cm-activeLineGutter) { color: inherit; background: var(--surface-2); }
.git-compare-embedded :deep(.cm-cursor) { border-color: var(--text); }
.git-compare-embedded :deep(.git-global-horizontal), .git-compare-embedded :deep(.git-global-vertical) { background: var(--surface); }
.git-compare-embedded :deep(.git-global-thumb) { background: var(--muted); border-color: var(--surface); }


.git-merge-side-note { margin-left: auto; color: var(--text-soft); font-size: 12px; }
.git-full-compare-content { min-height: 300px; }
.git-merge-ai-result { min-height: 240px; max-height: 65vh; overflow: auto; white-space: pre-wrap; color: var(--text); font: 13px/1.6 var(--font-mono, monospace); }
</style>

<style>
/* Fill the dialog with the three panes instead of letting a fixed-height
   editor overflow the body and scroll its own title strip out of view. */
.el-dialog.git-full-compare-dialog.is-merge { height: min(92dvh, 1200px); }
.el-dialog.git-full-compare-dialog.is-merge > .el-dialog__body { display: flex; flex-direction: column; overflow: hidden; padding: 14px 18px 16px !important; }
.el-dialog.git-full-compare-dialog.is-merge > .el-dialog__body > .git-full-compare-content { display: flex; flex: 1; flex-direction: column; min-height: 0; max-height: none; }
.el-dialog.git-full-compare-dialog.is-merge .git-compare-editor { height: 100%; min-height: 0; }
.el-dialog.git-full-compare-dialog.is-merge .git-compare-workspace { flex: 1; min-height: 0; }
.el-dialog.git-full-compare-dialog.is-merge .git-compare-main { min-height: 0; }
.el-dialog.git-full-compare-dialog.is-merge .git-compare-body { flex: 1; height: auto; min-height: 240px; }
.el-dialog.git-full-compare-dialog.is-merge .git-global-horizontal { flex-shrink: 0; }
.el-dialog.git-full-compare-dialog.is-merge > .el-dialog__footer { display: flex; align-items: center; gap: 7px; }
.el-dialog.git-full-compare-dialog.is-merge > .el-dialog__footer .el-button + .el-button { margin-left: 0; }
.git-merge-footer-leading { display: flex; align-items: center; gap: 7px; margin-right: auto; }
</style>
