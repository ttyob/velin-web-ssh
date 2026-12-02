<script setup lang="ts">
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, ref, watch } from "vue";
import {
  Check,
  ChevronLeft,
  ChevronRight,
  CircleAlert,
  CirclePlus,
  Download,
  FileDiff,
  FilePenLine,
  Folder,
  FolderTree,
  GitBranch,
  Cherry,
  GitCommitHorizontal,
  GitMerge,
  History,
  List,
  Maximize2,
  Pause,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  Sparkles,
  Trash2,
  MoreHorizontal,
  Upload,
  X,
} from "@lucide/vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { api, json } from "../api";
import { createRemoteGit, type GitCapabilities, type GitCommitDetail, type GitMergeFile, type GitMergeSession, type GitTask, type GitTaskStatus } from "../remoteGit";
import { truncateGitAIContent } from "../gitAI";
import {
  buildGitChangeTree,
  parseGitBranches,
  parseGitCommits,
  parseGitRemotes,
  parseGitStatus,
  gitRemoteBranchParts,
  type GitBranch as GitBranchInfo,
  type GitChange,
  type GitCommit,
  type GitRemote,
  isStaged,
  hasUnstagedChanges,
} from "../git";
import type { GitBranchOverview, GitBranchOverviewBranch } from "../remoteGit";
import { readRecentBranches, rememberRecentBranch, writeRecentBranches } from "../recentBranches";
import type { AgentStatus, Host } from "../types";
import OperationFeedback from "./OperationFeedback.vue";
import { classifyGitPull, gitPullGuidance, gitTaskFailureDetail, gitTaskHasConflict, gitTaskMayChangeWorktree, operationLabel } from "../operationFeedback";
import { getActivePinia } from "pinia";
import { useAuthStore } from "../stores/auth";
import GitSurface from "./GitSurface.vue";
import GitAIStatus from "./GitAIStatus.vue";
import FileTypeIcon from "./FileTypeIcon.vue";
import CodeDiffDialog from "./CodeDiffDialog.vue";
import type { GitCommitMetrics } from "../gitAI";
import GitBranchMergeDialog from "./GitBranchMergeDialog.vue";
import { mergeConflictLabel, mergeSideLabel, mergeSideState } from "../gitMergeState";

const GitCompareDialog = defineAsyncComponent(
  () => import("./GitCompareDialog.vue"),
);

type GitTab = "status" | "history" | "branches";
type ChangeView = "list" | "tree";

const props = defineProps<{
  modelValue: boolean;
  host?: Host;
  sessionId?: string;
  initialPath?: string;
  embedded?: boolean;
  initialTab?: GitTab;
  initialConflict?: GitChange;
  beforeOperation?: () => Promise<boolean>;
}>();
const emit = defineEmits<{ "update:modelValue": [boolean]; changed: []; dirty: [boolean]; busy: [boolean] }>();
const compareRef = ref<{ confirmClose: () => Promise<boolean>; saveCurrent: () => Promise<void> }>();
const mergeDirty = ref(false), mergeSaving = ref(false);

const activeTab = ref<GitTab>("status");
const status = ref<AgentStatus>();
const loading = ref(false);
const refreshing = ref(false);
const initialLoadFinished = ref(false);
const busy = ref("");
const error = ref("");
const operationError = ref(""), operationProgress = ref("");
const actionController = ref<AbortController>();
const gitAPI = computed(() => props.host ? createRemoteGit(props.host.id) : undefined);
const gitCapabilities = ref<GitCapabilities>();
const activeTask = ref<GitTask>();
let taskPollTimer: number | undefined;
const taskHistoryOpen = ref(false);
const taskHistoryLoading = ref(false);
const taskHistory = ref<GitTask[]>([]);
const taskHistoryFilter = ref({ status: "", action: "" });
const taskVerification = ref<{ taskID: string; branch: string; localHead: string; upstreamHead: string; status: string; verification: string }>();
const taskVerificationLoading = ref("");
const expandedChangePaths = ref<string[]>([]), selectedChangePath = ref("");
const selectedChangePaths = ref<string[]>([]);
const batchUndo = ref<{ paths: string[]; action: "stage" | "unstage" }>();
const focusedConflictIndex = ref(0);
let refreshEpoch = 0;
let queuedRefresh: Promise<void> | undefined;
let activeRefresh: Promise<void> | undefined;
const repoPath = ref(".");
const repoRoot = ref("");
const branch = ref("");
const tracking = ref("");
const ahead = ref(0);
const behind = ref(0);
const changes = ref<GitChange[]>([]);
const commits = ref<GitCommit[]>([]);
const historyLoading = ref(false), historyHasMore = ref(true), historyFilterOpen = ref(false);
const historyFilter = ref({ author: "", path: "", message: "", since: "", until: "" });
const historyLimit = ref(50);
const branches = ref<GitBranchInfo[]>([]);
const branchOverview = ref<GitBranchOverview>();
const branchFilter = ref("");
const recentBranches = ref<string[]>([]);
let recentBranchRepository = "", lastRecordedBranch = "";
const mergePreviewOpen = ref(false);
const mergePreviewLoading = ref(false);
const mergePreviewError = ref("");
const mergePreviewSource = ref<GitBranchOverviewBranch>();
const mergePreviewDetails = ref<GitBranchOverviewBranch>();
const mergePreviewSnapshot = ref<GitBranchOverview>();
const mergePreviewMode = ref<"default" | "no-ff" | "ff-only">("default");
const remotes = ref<GitRemote[]>([]);
const commitMessage = ref("");
const commitScope = ref<"all" | "staged">("staged");
const userID = getActivePinia() ? useAuthStore().user?.id || "local" : "local";
const draftKey = computed(() => `velin-git-message:${userID}:${props.host?.id || ""}:${repoPath.value}`);
watch(commitMessage, value => { try { localStorage.setItem(draftKey.value, value); } catch { /* Keep the in-memory message. */ } }, { flush: "sync" });
const newBranchName = ref("");
const remoteName = ref("");
const remoteURL = ref("");
const selectedRemote = ref("");
const changeView = ref<ChangeView>("list");
const changeFilter = ref("");
const changePreviewOpen = ref(false);
const previewChange = ref<GitChange>();
const previewMerge = ref(false);
const commitDetailOpen = ref(false);
const commitDetailHash = ref("");
const commitDetailLoading = ref(false);
const commitDetail = ref("");
const commitFiles = ref<Array<{ status: string; path: string; originalPath?: string }>>([]);
const commitParent = ref("");
const commitMeta = ref<GitCommitDetail>();
const commitDiffOpen = ref(false);
const commitDiffLoading = ref(false);
const commitDiffPath = ref("");
const commitDiffFile = ref<{ path: string; originalPath?: string; status: string }>();
const commitDiffLeft = ref("");
const commitDiffRight = ref("");
const commitDiffLeftLabel = ref("");
const commitDiffRightLabel = ref("");
const commitDiffError = ref("");
const mergeInProgress = ref(false);
const mergeSession = ref<GitMergeSession>();
const mergeSessionLoading = ref(false);
const focusedMergePath = ref("");
const mergeCompleting = ref(false);
const operationState = ref<"merge" | "rebase" | "cherry-pick" | "revert" | "">("");
const operationMarker = ref("");
const aiCommitLoading = ref(false);
const aiCommitMetrics = ref<GitCommitMetrics>();
let aiCommitController: AbortController | undefined;
onBeforeUnmount(() => aiCommitController?.abort());
const conflictAnalysisOpen = ref(false);
const conflictAnalysisLoading = ref(false);
const conflictAnalysisPath = ref("");
const conflictAnalysis = ref("");

const connected = computed(() => status.value?.state === "connected");
const repositoryName = computed(() => repoRoot.value.split(/[\\/]/).filter(Boolean).slice(-1)[0] || "Git 工作区");
const localBranches = computed(() => branches.value.filter((item) => !item.remote));
const remoteBranches = computed(() => branches.value.filter((item) => item.remote));
const normalizedBranchFilter = computed(() => branchFilter.value.trim().toLowerCase());
const recentBranchNames = computed(() => new Set(recentBranches.value));
const filteredLocalBranches = computed(() => {
  const items = normalizedBranchFilter.value
    ? localBranches.value.filter(item => item.current || item.name.toLowerCase().includes(normalizedBranchFilter.value))
    : localBranches.value;
  const order = new Map(recentBranches.value.map((name, index) => [name, index]));
  return [...items].sort((left, right) => {
    if (left.current !== right.current) return left.current ? -1 : 1;
    const leftRecent = order.get(left.name), rightRecent = order.get(right.name);
    if (leftRecent !== undefined || rightRecent !== undefined) return leftRecent === undefined ? 1 : rightRecent === undefined ? -1 : leftRecent - rightRecent;
    return left.name.localeCompare(right.name);
  });
});
const filteredRemoteBranches = computed(() => {
  const snapshot = new Map((branchOverview.value?.remote || []).map(item => [item.name, item]));
  const items = normalizedBranchFilter.value ? remoteBranches.value.filter(item => item.name.toLowerCase().includes(normalizedBranchFilter.value)) : remoteBranches.value;
  return [...items].sort((left, right) => {
    const leftDefault = snapshot.get(left.name)?.default, rightDefault = snapshot.get(right.name)?.default;
    if (leftDefault !== rightDefault) return leftDefault ? -1 : 1;
    return left.name.localeCompare(right.name);
  });
});
const localBranchGroups = computed(() => [
  { key: "recent", label: "最近使用", items: filteredLocalBranches.value.filter(item => item.current || recentBranchNames.value.has(item.name)) },
  { key: "feature", label: "Feature 分支", items: filteredLocalBranches.value.filter(item => !item.current && !recentBranchNames.value.has(item.name) && /^feature\//i.test(item.name)) },
  { key: "release", label: "Release 分支", items: filteredLocalBranches.value.filter(item => !item.current && !recentBranchNames.value.has(item.name) && /^release\//i.test(item.name)) },
  { key: "other", label: "其他分支", items: filteredLocalBranches.value.filter(item => !item.current && !recentBranchNames.value.has(item.name) && !/^(feature|release)\//i.test(item.name)) },
].filter(group => group.items.length));
const currentRemote = computed(() => selectedRemote.value || remotes.value[0]?.name || "");
const normalizedChangeFilter = computed(() => changeFilter.value.trim().toLowerCase());
const filteredChanges = computed(() => normalizedChangeFilter.value ? changes.value.filter(item => item.path.toLowerCase().includes(normalizedChangeFilter.value) || item.originalPath?.toLowerCase().includes(normalizedChangeFilter.value)) : changes.value);
const unstagedChanges = computed(() => filteredChanges.value.filter(hasUnstagedChanges));
const stagedChanges = computed(() => filteredChanges.value.filter(isStaged));
const selectedPathSet = computed(() => new Set(selectedChangePaths.value));
const selectedUnstagedChanges = computed(() => unstagedChanges.value.filter(item => selectedPathSet.value.has(item.path)));
const selectedStagedChanges = computed(() => stagedChanges.value.filter(item => selectedPathSet.value.has(item.path)));
const unstagedTree = computed(() => buildGitChangeTree(unstagedChanges.value));
const stagedTree = computed(() => buildGitChangeTree(stagedChanges.value));
const conflicts = computed(() => changes.value.filter(isConflict));
const mergeProgress = computed(() => mergeSession.value ? Math.max(0, mergeSession.value.total - mergeSession.value.files.length) : 0);
const commitCandidates = computed(() => commitScope.value === "staged" ? stagedChanges.value : unstagedChanges.value.length || stagedChanges.value.length ? changes.value : []);
const operationLabelText = computed(() => operationState.value === "merge" ? "合并" : operationState.value === "rebase" ? "变基" : operationState.value === "cherry-pick" ? "拣选提交" : operationState.value === "revert" ? "回退提交" : "Git 操作");
const taskActive = computed(() => activeTask.value && ["queued", "running", "cancel_requested"].includes(activeTask.value.status));
const taskLabel: Record<string, string> = { fetch: "抓取远程", pull: "拉取更新", push: "推送提交", switch: "切换分支", checkout: "切换分支", merge: "合并分支", "create-branch": "新建分支", "rename-branch": "重命名分支", "delete-branch": "删除分支", commit: "创建提交", rebase: "变基", "cherry-pick": "拣选提交", revert: "回退提交", stash: "暂存工作区", "stash-pop": "恢复暂存工作区" };
const taskStatusLabel: Record<GitTaskStatus, string> = { queued: "排队中", running: "执行中", cancel_requested: "正在取消", succeeded: "已完成", failed: "失败", canceled: "已取消", unknown: "状态未知" };
const REMOTE_REFRESH_INTERVAL = 30_000;
let lastRemoteRefreshAttempt = 0;
let remoteRefreshTimer: number | undefined;

function shellQuote(value: string) {
  return `'${value.replace(/'/g, `'\\''`)}'`;
}

function isConflict(item: GitChange) {
  return item.index === "U" || item.worktree === "U" || (item.index === "A" && item.worktree === "A") || (item.index === "D" && item.worktree === "D");
}

function changeSource(item: GitChange) {
  if (item.index === "?" || item.worktree === "?") return "未跟踪";
  return [item.index !== " " ? "暂存区" : "", item.worktree !== " " ? "工作区" : ""].filter(Boolean).join(" · ");
}

async function loadStatus() {
  if (!props.host) return;
  status.value = await api<AgentStatus>(`/api/hosts/${props.host.id}/agent`);
}

async function ensureConnected() {
  if (!props.host) throw new Error("当前终端没有可用的主机信息");
  await loadStatus();
  if (connected.value) return;
  status.value = await api<AgentStatus>(
    `/api/hosts/${props.host.id}/agent/connect`,
    { method: "POST", body: json({}) },
  );
}

async function command(commandText: string, signal: AbortSignal | undefined = actionController.value?.signal) {
  if (!props.host) throw new Error("当前终端没有可用的主机信息");
  if (busy.value) {
    if (/\bfetch\b/.test(commandText)) operationProgress.value = "正在获取远程状态…";
    else if (/\bpull\b/.test(commandText)) operationProgress.value = "正在拉取最新代码…";
    else if (/\bpush\b/.test(commandText)) operationProgress.value = "正在推送提交…";
    else if (/\badd -A\b/.test(commandText)) operationProgress.value = "正在准备全部更改…";
    else if (/\bcommit -m\b/.test(commandText)) operationProgress.value = "正在创建提交…";
  }
  const result = await api<{ output: string; success: boolean; error?: string }>(
    `/api/hosts/${props.host.id}/agent/command`,
	  { method: "POST", body: json({ command: commandText }), signal },
  );
  if (!result.success) {
    const details = result.error || result.output || "Git 命令执行失败";
    const lower = details.toLowerCase();
    if (lower.includes("not a git repository")) throw new Error("当前目录不是 Git 仓库，请选择仓库目录或初始化 Git。");
    if (lower.includes("author identity unknown") || lower.includes("unable to auto-detect email")) throw new Error("Git 提交身份尚未配置，请先设置 user.name 和 user.email。");
    if (lower.includes("non-fast-forward") || lower.includes("fetch first")) throw new Error("远程分支已更新，拉取最新代码后再推送。");
    if (lower.includes("local changes") || lower.includes("overwritten by")) throw new Error("工作区修改会与 Git 操作冲突，请先保存、暂存或处理相关文件。");
    if (lower.includes("authentication failed") || lower.includes("permission denied")) throw new Error("Git 远程认证失败，请检查 SSH 密钥或访问令牌。");
    throw new Error(details);
  }
  return result.output || "";
}

function gitCommand(args: string) {
  return `git -C ${shellQuote(repoRoot.value || repoPath.value.trim() || ".")} --literal-pathspecs ${args}`;
}

function fetchTrackingCommand() {
  const remote = tracking.value.split("/", 1)[0];
  return gitCommand(`fetch --quiet ${shellQuote(remote)}`);
}

function applyStatus(output: string) {
  const value = parseGitStatus(output);
  loadRecentBranches(true);
  branch.value = value.branch;
  rememberBranch(value.branch);
  tracking.value = value.tracking;
  ahead.value = value.ahead;
  behind.value = value.behind;
  const previous = new Map(changes.value.map(item => [item.path, item]));
  if (JSON.stringify(changes.value) !== JSON.stringify(value.changes)) changes.value = value.changes.map(item => JSON.stringify(previous.get(item.path)) === JSON.stringify(item) ? previous.get(item.path)! : item);
}

async function refreshRemoteStatus(force = false, silent = false) {
  if (!repoRoot.value || !tracking.value) return;
  if (!force && Date.now() - lastRemoteRefreshAttempt < REMOTE_REFRESH_INTERVAL) return;
  lastRemoteRefreshAttempt = Date.now(); const epoch = refreshEpoch, operation = busy.value;
  try {
    await command(fetchTrackingCommand());
    const output = await command(gitCommand("status --porcelain=v1 -z --branch --untracked-files=all"));
    if (epoch === refreshEpoch && operation === busy.value && props.modelValue) applyStatus(output);
  } catch (cause) {
    if (!silent) throw cause;
  }
}
let mergeSessionEpoch = 0;
async function loadMergeSession(): Promise<boolean> {
  if (!gitAPI.value || !repoRoot.value) { mergeSession.value = undefined; return false; }
  const epoch = ++mergeSessionEpoch;
  mergeSessionLoading.value = true;
  try {
    const session = await gitAPI.value.mergeSession(repoRoot.value);
    if (epoch !== mergeSessionEpoch) return false;
    mergeSession.value = session;
    if (session.files.length) {
      const current = session.files.find(file => file.path === focusedMergePath.value) || session.files[0];
      focusedMergePath.value = current.path;
      mergeInProgress.value = Boolean(session.operation);
      if (session.operation) operationState.value = session.operation;
    } else {
      focusedMergePath.value = "";
    }
    return true;
  } catch (cause) {
    if (epoch !== mergeSessionEpoch) return false;
    operationError.value = cause instanceof Error ? cause.message : "无法读取 Git 合并会话";
    return false;
  } finally { if (epoch === mergeSessionEpoch) mergeSessionLoading.value = false; }
}
function mergeDisplayFiles(): GitMergeFile[] { return mergeSession.value?.files || []; }
function mergeFileChange(file: GitMergeFile): GitChange {
  const item = changes.value.find(change => change.path === file.path);
  return item || { index: file.status[0] || "U", worktree: file.status[1] || "U", path: file.path };
}
async function resolveMergeFile(file: GitMergeFile, resolution: "ours" | "theirs" | "delete") {
  if (!gitAPI.value || !repoRoot.value) return;
  try {
    if (resolution !== "delete") {
      const label = resolution === "ours" ? "当前分支" : "传入分支";
      await ElMessageBox.confirm(`使用${label}版本解决“${file.path}”？该操作会同时更新工作区和暂存区。`, "解决合并冲突", { confirmButtonText: `使用${label}版本`, cancelButtonText: "取消", type: "warning" });
    }
    const snapshot = await gitAPI.value.mergeStages(repoRoot.value, file.path);
    await gitAPI.value.resolveMerge(repoRoot.value, { path: file.path, resolution, expectedVersion: snapshot.worktreeVersion, expectedStages: snapshot.stages, expectedFingerprint: snapshot.fingerprint });
    ElMessage.success(`${file.path} 已解决`);
    await refresh(true);
    await loadMergeSession();
    emit("changed");
    const next = mergeSession.value?.files[0];
    if (next) void editConflict(mergeFileChange(next));
  } catch (cause) { operationError.value = cause instanceof Error ? cause.message : "冲突解决失败"; }
}
async function resolveAllMergeFiles(resolution: "ours" | "theirs") {
  const files = mergeSession.value?.files || [];
  if (!files.length) return;
  const label = resolution === "ours" ? "当前分支" : "传入分支";
  try {
    await ElMessageBox.confirm(`将 ${files.length} 个冲突文件全部使用${label}版本？被该侧删除的文件也会同步删除。`, `批量使用${label}版本`, { confirmButtonText: "全部解决", cancelButtonText: "取消", type: "warning" });
    for (const file of files) {
      const snapshot = await gitAPI.value!.mergeStages(repoRoot.value, file.path);
      await gitAPI.value!.resolveMerge(repoRoot.value, { path: file.path, resolution, expectedVersion: snapshot.worktreeVersion, expectedStages: snapshot.stages, expectedFingerprint: snapshot.fingerprint });
    }
    await refresh(true); await loadMergeSession(); emit("changed");
    ElMessage.success(`已用${label}版本解决全部冲突`);
  } catch (cause) { operationError.value = cause instanceof Error ? cause.message : "批量解决失败"; await loadMergeSession(); }
}
async function editMergeFile(file: GitMergeFile) {
  focusedMergePath.value = file.path;
    await editConflict(mergeFileChange(file));
}
function mergeFileState(file: GitMergeFile, side: "ours" | "theirs") {
  return mergeSideLabel(mergeSideState(file.stages, side));
}
function rememberBranch(name: string) {
  if (!repoRoot.value || name === "HEAD" || name.startsWith("(") || name === lastRecordedBranch) return;
  lastRecordedBranch = name;
  const next = rememberRecentBranch(recentBranches.value, name);
  recentBranches.value = writeRecentBranches(localStorage, userID, props.host?.id || "", repoRoot.value, next);
}
function loadRecentBranches(force = false) {
  if (!repoRoot.value || (!force && recentBranchRepository === repoRoot.value)) return;
  const repositoryChanged = recentBranchRepository !== repoRoot.value;
  recentBranchRepository = repoRoot.value;
  if (repositoryChanged) lastRecordedBranch = "";
  recentBranches.value = readRecentBranches(localStorage, userID, props.host?.id || "", repoRoot.value);
}
function overviewBranch(name: string, remote = false) {
  const source = remote ? branchOverview.value?.remote : branchOverview.value?.local;
  return source?.find(item => item.name === name);
}
function asOverviewBranch(item: GitBranchInfo): GitBranchOverviewBranch {
  return overviewBranch(item.name, item.remote) || { name: item.name, remote: item.remote ? item.name : undefined, remoteName: item.name, ahead: 0, behind: 0 };
}
async function openMergePreview(item: GitBranchInfo) {
  if (busy.value || item.current || !(await allowOperation())) return;
  mergePreviewSource.value = asOverviewBranch(item);
  mergePreviewDetails.value = undefined;
  mergePreviewSnapshot.value = undefined;
  mergePreviewMode.value = "default";
  mergePreviewError.value = "";
  mergePreviewLoading.value = true;
  mergePreviewOpen.value = true;
  try {
    if (gitAPI.value) {
      const snapshot = await gitAPI.value.branchOverview(repoRoot.value, actionController.value?.signal, item.name);
      branchOverview.value = snapshot;
      const source = (item.remote ? snapshot.remote : snapshot.local).find(branchItem => branchItem.name === item.name);
      if (source) mergePreviewSource.value = source;
      if (!snapshot.preview) throw new Error("无法读取来源分支相对当前分支的差异");
      mergePreviewDetails.value = {
        name: snapshot.preview.source,
        ahead: snapshot.preview.ahead,
        behind: snapshot.preview.behind,
        commits: snapshot.preview.commits,
      };
      mergePreviewSnapshot.value = snapshot;
    }
  } catch (cause) {
    mergePreviewError.value = cause instanceof Error ? cause.message : "无法读取分支差异";
  } finally {
    mergePreviewLoading.value = false;
  }
}
async function confirmBranchMerge(mode: "default" | "no-ff" | "ff-only") {
  const source = mergePreviewSource.value;
  if (!source) return;
  mergePreviewOpen.value = false;
  rememberBranch(source.name);
  await startGitTask("merge", { branch: source.name, mergeMode: mode }, `正在创建合并 ${source.name} 的任务…`);
}
async function capabilitiesFor(root: string) {
  if (!gitAPI.value) return;
  try { gitCapabilities.value = await gitAPI.value.capabilities(root); }
  catch { gitCapabilities.value = undefined; }
}

let ancillaryEpoch = 0;
async function loadBranchSnapshot(root: string) {
  if (!gitAPI.value || !root) return;
  const epoch = ancillaryEpoch;
  try {
    const snapshot = await gitAPI.value.branchOverview(root);
    if (epoch === ancillaryEpoch && props.modelValue && root === repoRoot.value) branchOverview.value = snapshot;
  } catch {
    // The status view remains usable when optional branch metadata cannot be read.
  }
}

function startAncillaryGitReads(root: string) {
  if (!gitAPI.value) return;
  const epoch = ancillaryEpoch;
  if (!gitCapabilities.value) {
    void capabilitiesFor(root).then(() => {
      if (epoch !== ancillaryEpoch) gitCapabilities.value = undefined;
    });
  }
  void loadBranchSnapshot(root);
  void loadMergeSession();
}

let secondaryEpoch = 0;
async function loadBranchData(root: string) {
  if (!gitAPI.value || !root) return;
  const epoch = secondaryEpoch;
  const [branchOutput, remoteOutput] = await Promise.all([
    command(gitCommand("for-each-ref --format='%(HEAD)%09%(refname)%09%(objectname:short)%09%(upstream:short)%09%(upstream:track)%09%(subject)' refs/heads refs/remotes")),
    command(gitCommand("remote -v")),
  ]);
  if (epoch !== secondaryEpoch || root !== repoRoot.value || !props.modelValue) return;
  const nextBranches = parseGitBranches(branchOutput), nextRemotes = parseGitRemotes(remoteOutput);
  if (JSON.stringify(branches.value) !== JSON.stringify(nextBranches)) branches.value = nextBranches;
  if (JSON.stringify(remotes.value) !== JSON.stringify(nextRemotes)) remotes.value = nextRemotes;
  const currentBranch = nextBranches.find(item => item.current && !item.remote)?.name || branch.value;
  if (currentBranch) rememberBranch(currentBranch);
  if (!selectedRemote.value || !remotes.value.some(item => item.name === selectedRemote.value))
    selectedRemote.value = remotes.value[0]?.name || "";
  void loadBranchSnapshot(root);
}
function friendlyTaskError(value?: string) {
  const details = value || "Git 任务失败";
  const lower = details.toLowerCase();
  if (lower.includes("not a git repository")) return "当前目录不是 Git 仓库，请选择仓库目录或初始化 Git。";
  if (lower.includes("author identity unknown") || lower.includes("unable to auto-detect email")) return "Git 提交身份尚未配置，请先设置 user.name 和 user.email。";
  if (lower.includes("non-fast-forward") || lower.includes("fetch first")) return "远程分支已更新，拉取最新代码后再推送。";
  if (lower.includes("local changes") || lower.includes("overwritten by")) return "工作区修改会与 Git 操作冲突，请先保存、暂存或处理相关文件。";
  if (lower.includes("authentication failed") || lower.includes("permission denied")) return "Git 远程认证失败，请检查 SSH 密钥或访问令牌。";
  return details;
}
function moveConflict(direction: -1 | 1) {
  if (!conflicts.value.length) return;
  const next = (focusedConflictIndex.value + direction + conflicts.value.length) % conflicts.value.length;
  focusedConflictIndex.value = next;
  const item = conflicts.value[next];
  if (item) editConflict(item);
}
function pollTask(taskID: string) {
  window.clearTimeout(taskPollTimer);
  const poll = async () => {
    if (!gitAPI.value || !props.modelValue) return;
    try {
      const task = await gitAPI.value.taskStatus(taskID);
      activeTask.value = task;
      operationProgress.value = task.progress || taskStatusLabel[task.status];
      if (["queued", "running", "cancel_requested"].includes(task.status)) {
        taskPollTimer = window.setTimeout(poll, task.status === "cancel_requested" ? 2000 : 1000);
        return;
      }
      busy.value = "";
      emit("busy", false);
      if (task.status === "succeeded") {
        ElMessage.success(`${taskLabel[task.action] || "Git 操作"}已完成`);
      } else if (task.status === "unknown") {
        operationError.value = task.error || "取消请求已发送，但远端 Git 进程的最终状态未知；请刷新仓库状态后再操作。";
      } else if (task.status === "canceled") {
        ElMessage.info("Git 任务已取消，未执行远端操作");
      } else {
        const details = gitTaskFailureDetail(task.error, task.output);
        operationError.value = friendlyTaskError(details);
        if (task.action === "pull") operationError.value = `${gitPullGuidance(classifyGitPull(details))}\n${details}`;
      }
      await refresh(true);
      if (task.action === "fetch" && repoRoot.value) void loadBranchData(repoRoot.value);
      if (task.action === "pull" && task.status === "succeeded") ElMessage.success("已拉取最新代码");
      if (conflicts.value.length && (gitTaskMayChangeWorktree(task.action) || gitTaskHasConflict(`${task.error || ""}\n${task.output || ""}`))) {
        activeTab.value = "status";
        const firstConflict = conflicts.value[0];
        if (firstConflict && !changePreviewOpen.value) editConflict(firstConflict);
        ElMessage.warning(`Git 操作产生了 ${conflicts.value.length} 个冲突，已打开首个文件；其余文件可在状态页处理`);
      }
      emit("changed");
      void loadTaskHistory();
    } catch (cause) {
      operationError.value = cause instanceof Error ? cause.message : "Git 任务状态读取失败";
      taskPollTimer = window.setTimeout(poll, 3000);
    }
  };
  void poll();
}
async function startGitTask(action: string, input: Record<string, unknown> = {}, title?: string) {
  if (!gitAPI.value || !repoRoot.value || busy.value || !(await allowOperation())) return false;
  busy.value = action; operationError.value = ""; operationProgress.value = title || `正在创建${taskLabel[action] || " Git 任务"}…`;
  emit("busy", true);
  try {
    const task = await gitAPI.value.task(repoRoot.value, action, input);
    activeTask.value = task;
    operationProgress.value = task.progress || "已加入后台任务队列";
    pollTask(task.id);
    return true;
  } catch (cause) {
    busy.value = ""; emit("busy", false);
    operationError.value = friendlyTaskError(cause instanceof Error ? cause.message : "Git 任务创建失败");
    return false;
  }
}
async function cancelActiveTask() {
  if (!gitAPI.value || !activeTask.value || !taskActive.value) { actionController.value?.abort(); return; }
  try {
    const result = await gitAPI.value.cancelTask(activeTask.value.id);
    activeTask.value = { ...activeTask.value, status: result.status || "cancel_requested", remoteState: result.remoteState };
    operationProgress.value = result.status === "canceled" ? "任务已取消，未执行远端操作" : "取消请求已发送；远端进程可能仍在执行";
    if (result.status === "canceled") { busy.value = ""; emit("busy", false); }
  } catch (cause) { ElMessage.error(cause instanceof Error ? cause.message : "无法取消 Git 任务"); }
}
async function loadTaskHistory() {
  if (!gitAPI.value || !repoRoot.value) return;
  taskHistoryLoading.value = true;
  try { taskHistory.value = (await gitAPI.value.taskHistory(repoRoot.value, 50, taskHistoryFilter.value)).tasks; }
  catch (cause) { operationError.value = cause instanceof Error ? cause.message : "Git 任务历史读取失败"; }
  finally { taskHistoryLoading.value = false; }
}
async function verifyTaskState(task?: GitTask) {
  if (!gitAPI.value || !repoRoot.value) return;
  taskVerificationLoading.value = task?.id || "current";
  try {
    const result = await gitAPI.value.verifyTask(repoRoot.value);
    taskVerification.value = { taskID: task?.id || "current", ...result };
  } catch (cause) {
    operationError.value = cause instanceof Error ? cause.message : "无法检查 Git 当前状态";
  } finally {
    taskVerificationLoading.value = "";
  }
}
function taskElapsed(task: GitTask) {
  const start = new Date(task.startedAt || task.createdAt).getTime();
  const end = task.finishedAt ? new Date(task.finishedAt).getTime() : Date.now();
  if (!Number.isFinite(start) || !Number.isFinite(end) || end < start) return "—";
  const seconds = Math.max(0, Math.round((end - start) / 1000));
  return seconds < 60 ? `${seconds} 秒` : `${Math.floor(seconds / 60)} 分 ${seconds % 60} 秒`;
}
function taskPhaseLabel(task: GitTask) {
  if (task.status === "queued") return "等待同仓库前序任务完成";
  if (task.status === "running") return task.progress || "正在执行";
  if (task.status === "cancel_requested") return "取消请求已发送，等待远端确认";
  if (task.status === "unknown") return "执行结果未确认";
  if (task.status === "failed") return "已结束，需要处理错误";
  if (task.status === "canceled") return "未执行";
  return task.remoteState === "remote_confirmed" ? "本地和远端操作已完成" : "本地操作已完成";
}
async function openTaskHistory() {
  taskHistoryOpen.value = true;
  await loadTaskHistory();
}
async function restoreTask(task: GitTask) {
  if (!["queued", "running", "cancel_requested"].includes(task.status)) return;
  activeTask.value = task; busy.value = task.action; emit("busy", true);
  taskHistoryOpen.value = false; pollTask(task.id);
}
function clearHistory() { commits.value = []; historyHasMore.value = true; }
let historyRequest = 0;
async function loadHistory(reset = true) {
  if (!repoRoot.value) return;
  const request = ++historyRequest;
  historyLoading.value = true;
  if (reset) clearHistory();
  try {
    const next = await createRemoteGit(props.host!.id).history(repoRoot.value, {
      limit: historyLimit.value,
      skip: reset ? 0 : commits.value.length,
      author: historyFilter.value.author.trim(), path: historyFilter.value.path.trim(), message: historyFilter.value.message.trim(),
      since: historyFilter.value.since.trim(), until: historyFilter.value.until.trim(),
    }, actionController.value?.signal);
    if (request !== historyRequest) return;
    const seen = new Set(commits.value.map(item => item.hash));
    commits.value.push(...next.filter(item => !seen.has(item.hash)));
    historyHasMore.value = next.length === historyLimit.value;
    const first = commits.value[0];
    if (first && !commits.value.some(item => item.hash === commitDetailHash.value)) await loadCommitDetail(first);
  } catch (cause) { if (request === historyRequest && !actionController.value?.signal.aborted) operationError.value = cause instanceof Error ? cause.message : "提交历史读取失败"; }
  finally { if (request === historyRequest) historyLoading.value = false; }
}
async function applyHistoryFilter() { activeTab.value = "history"; await loadHistory(true); }
async function clearHistoryFilter() { historyFilter.value = { author: "", path: "", message: "", since: "", until: "" }; await loadHistory(true); }

function refresh(silent = false): Promise<void> {
  if (!props.host || (silent && busy.value)) return Promise.resolve();
  if (activeRefresh) {
    if (!queuedRefresh) {
      queuedRefresh = activeRefresh.catch(() => undefined).then(() => {
        queuedRefresh = undefined;
        return performRefresh(silent);
      });
    }
    return queuedRefresh;
  }
  activeRefresh = performRefresh(silent).finally(() => { activeRefresh = undefined; });
  return activeRefresh;
}
async function performRefresh(silent = false) {
  const epoch = ++refreshEpoch;
  refreshing.value = true; if (!silent) { loading.value = true; error.value = ""; }
  try {
    await ensureConnected();
    const root = (await command(`git -C ${shellQuote(repoPath.value.trim() || ".")} rev-parse --show-toplevel`)).trim();
    if (epoch !== refreshEpoch || !props.modelValue) return;
    repoRoot.value = root;
    const [statusOutput, operationMarkers] = await Promise.all([
      command(gitCommand("status --porcelain=v1 -z --branch --untracked-files=all")),
	  command(`d=$(git --no-optional-locks -C ${shellQuote(repoPath.value.trim() || ".")} rev-parse --path-format=absolute --git-dir 2>/dev/null) || d=; if [ -n "$d" ]; then for f in MERGE_HEAD rebase-merge rebase-apply CHERRY_PICK_HEAD REVERT_HEAD; do if [ -e "$d/$f" ]; then printf '%s\\n' "$f"; fi; done; fi`),
    ]);
    if (epoch !== refreshEpoch || !props.modelValue) return;
    applyStatus(statusOutput);
    const markers = operationMarkers.split(/\r?\n/).map(value => value.trim()).filter(Boolean);
    operationMarker.value = markers[0] || "";
    operationState.value = markers.includes("MERGE_HEAD") ? "merge" : markers.some(value => value.startsWith("rebase-")) ? "rebase" : markers.includes("CHERRY_PICK_HEAD") ? "cherry-pick" : markers.includes("REVERT_HEAD") ? "revert" : "";
    mergeInProgress.value = Boolean(operationState.value);
    startAncillaryGitReads(root);
    if (activeTab.value === "history") void loadHistory(true);
    void refreshRemoteStatus(false, true);
  } catch (cause) {
    if (epoch === refreshEpoch && !silent) error.value = cause instanceof Error ? cause.message : "Git 仓库读取失败";
  } finally {
    if (epoch === refreshEpoch) {
      loading.value = false;
      initialLoadFinished.value = true;
    }
    refreshing.value = false;
  }
}

async function runOperation(key: string, operation: () => Promise<unknown>, message: string) {
  if (busy.value || loading.value || !(await allowOperation())) return;
  refreshEpoch++; refreshing.value = false;
  busy.value = key; operationError.value = ""; operationProgress.value = "";
  actionController.value = new AbortController();
  try {
    const result = await operation();
    if (result !== false) ElMessage.success(message);
    await refresh();
  } catch (cause) {
    operationError.value = cause instanceof Error ? cause.message : "Git 操作失败";
    await refresh();
  } finally {
    actionController.value = undefined;
    busy.value = ""; operationProgress.value = "";
    emit("changed");
  }
}
function cancelOperation() { void cancelActiveTask(); }
async function saveAndContinue() {
  if (!props.beforeOperation) return false;
  return props.beforeOperation();
}

async function allowOperation() {
  if (mergeDirty.value || mergeSaving.value) { ElMessage.warning("请先保存或关闭正在编辑的合并文件"); return false; }
  return !props.beforeOperation || await props.beforeOperation();
}
async function confirmClose() {
  if (taskActive.value) {
    try { await ElMessageBox.confirm("后台任务会继续执行，关闭后可在“任务记录”中恢复查看。", "任务仍在执行", { confirmButtonText: "保留后台任务并关闭", cancelButtonText: "继续查看", type: "warning" }); }
    catch { return false; }
  } else if (busy.value || mergeSaving.value) { ElMessage.info("Git 操作正在进行，请稍后关闭"); return false; }
  return !changePreviewOpen.value || !compareRef.value || await compareRef.value.confirmClose();
}
function selectTab(tab: GitTab) {
  activeTab.value = tab;
  if (tab === "branches" && repoRoot.value) void loadBranchData(repoRoot.value);
}
async function saveCurrent() { if (changePreviewOpen.value) await compareRef.value?.saveCurrent(); }
defineExpose({ confirmClose, refresh, selectTab, saveCurrent });
watch(mergeDirty, value => emit("dirty", value));
watch(() => Boolean(busy.value) || mergeSaving.value, value => emit("busy", value));
watch(taskHistoryOpen, open => { if (open) void loadTaskHistory(); });
watch(activeTab, tab => {
  if (!repoRoot.value) return;
  if (tab === "history") void loadHistory(true);
  if (tab === "branches") void loadBranchData(repoRoot.value);
});

async function commitChanges() {
  const message = commitMessage.value.trim();
  if (!behind.value && !message) return ElMessage.warning("请输入提交说明");
  if (mergeInProgress.value || conflicts.value.length) return ElMessage.warning("请先完成合并并处理冲突");
  if (!behind.value && !changes.value.length) return ElMessage.warning("没有可提交的更改");
  if (!behind.value && commitScope.value === "staged" && !stagedChanges.value.length) return ElMessage.warning("暂存区没有可提交的更改");
  if (!behind.value) {
    const included = commitScope.value === "staged" ? stagedChanges.value : changes.value;
    try {
      const preview = included.slice(0, 12).map(item => `• ${item.path}`).join("\n");
      await ElMessageBox.confirm(
        `将提交 ${included.length} 个文件${commitScope.value === "staged" ? "（仅暂存内容）" : "（包含暂存区和未暂存内容）"}：\n${preview}${included.length > 12 ? `\n…另有 ${included.length - 12} 个文件` : ""}`,
        "确认提交范围",
        { confirmButtonText: commitScope.value === "staged" ? "提交暂存内容" : "提交全部变更", cancelButtonText: "取消", type: "info" },
      );
    } catch { return; }
  }
  if (behind.value) {
    try {
      await ElMessageBox.confirm(
        `本地分支落后 ${behind.value} 个提交。先拉取最新代码吗？拉取后请检查变更。`,
        "远程代码有更新",
        { confirmButtonText: "拉取最新代码", cancelButtonText: "取消", type: "warning", closeOnClickModal: false },
      );
    } catch { return; }
    await startGitTask("pull", {}, "正在创建拉取任务…");
    return;
  }
  if (tracking.value) {
    await refreshRemoteStatus(true);
    if (behind.value > 0) {
      try {
        await ElMessageBox.confirm(
          `远程分支“${tracking.value}”比本地新 ${behind.value} 个提交。先拉取最新代码吗？拉取后请检查变更，再重新提交。`,
          "远程代码有更新",
          { confirmButtonText: "拉取最新代码", cancelButtonText: "暂不拉取", type: "warning", closeOnClickModal: false },
        );
      } catch { return; }
      await startGitTask("pull", {}, "正在创建拉取任务…");
      return;
    }
  }
  if (!changes.value.length) {
    ElMessage.info("远程状态已更新，没有可提交的更改");
    return;
  }
  if (!commitMessage.value.trim()) {
    ElMessage.warning("请输入提交说明");
    return;
  }
  await startGitTask("commit", { message, stagedOnly: commitScope.value === "staged" }, "正在创建提交任务…");
}

async function generateCommitMessage() {
  if (busy.value || loading.value) return;
  if (mergeInProgress.value || conflicts.value.length) return ElMessage.warning("请先完成合并并处理冲突，再生成提交说明");
  if (!changes.value.length) return ElMessage.warning("没有可分析的代码变更");
  aiCommitLoading.value = true;
  busy.value = "ai-commit";
  const controller = new AbortController();
  aiCommitController = controller; aiCommitMetrics.value = undefined;
  try {
    await ensureConnected();
    if (!status.value?.aiConfigured) return ElMessage.warning("请先在设置中配置 AI 模型");
    controller.signal.throwIfAborted();
    const result = await createRemoteGit(props.host!.id).generateCommitMessage(repoRoot.value, controller.signal);
    controller.signal.throwIfAborted();
    commitMessage.value = result.message;
    aiCommitMetrics.value = result.metrics;
    ElMessage.success(`已由 ${result.model} 生成提交说明`);
  } catch (cause) {
    if (!controller.signal.aborted) operationError.value = cause instanceof Error ? cause.message : "提交说明生成失败";
  } finally {
    aiCommitController = undefined;
    aiCommitLoading.value = false;
    busy.value = "";
  }
}
async function setStaged(item: GitChange, staged: boolean) {
  await runOperation(`${staged ? "stage" : "unstage"}:${item.path}`, () => staged
    ? command(gitCommand(`add -- ${shellQuote(item.path)}`)).then(() => undefined)
    : gitAPI.value!.unstageFallback(repoRoot.value, item.path, gitCapabilities.value?.capabilities.restore !== false).then(() => undefined), staged ? `已暂存 ${item.path}` : `已取消暂存 ${item.path}`);
}
async function stageAll(staged: boolean) {
  const count = staged ? stagedChanges.value.length : unstagedChanges.value.length;
  if (!count) return;
  const affectedPaths = (staged ? stagedChanges.value : unstagedChanges.value).map(item => item.path);
  await runOperation(staged ? "unstage-all" : "stage-all", () => staged
    ? gitAPI.value!.unstageFallback(repoRoot.value, undefined, gitCapabilities.value?.capabilities.restore !== false).then(() => undefined)
    : command(gitCommand("add -A")).then(() => undefined), staged ? `已取消暂存 ${count} 个文件` : `已暂存 ${count} 个文件`);
  if (!busy.value && !operationError.value) batchUndo.value = { paths: affectedPaths, action: staged ? 'unstage' : 'stage' };
}
function toggleChangeSelection(path: string, checked?: boolean) {
  const selected = selectedPathSet.value.has(path);
  const next = checked ?? !selected;
  selectedChangePaths.value = next
    ? selected ? selectedChangePaths.value : [...selectedChangePaths.value, path]
    : selectedChangePaths.value.filter(item => item !== path);
  selectedChangePath.value = path;
}
function toggleChangeGroupSelection(staged: boolean) {
  const group = staged ? stagedChanges.value : unstagedChanges.value;
  const allSelected = group.length > 0 && group.every(item => selectedPathSet.value.has(item.path));
  const paths = new Set(selectedChangePaths.value);
  for (const item of group) { if (allSelected) paths.delete(item.path); else paths.add(item.path); }
  selectedChangePaths.value = [...paths];
}
async function stageSelected(staged: boolean) {
  const selected = staged ? selectedStagedChanges.value : selectedUnstagedChanges.value;
  if (!selected.length) return ElMessage.info(`请先选择要${staged ? '取消暂存' : '暂存'}的文件`);
  const paths = selected.map(item => item.path);
  await runOperation(`${staged ? 'unstage' : 'stage'}-selected`, async () => {
    for (const path of paths) {
      if (staged) await gitAPI.value!.unstageFallback(repoRoot.value, path, gitCapabilities.value?.capabilities.restore !== false);
      else await command(gitCommand(`add -- ${shellQuote(path)}`));
    }
  }, `${staged ? '已取消暂存' : '已暂存'} ${paths.length} 个文件`);
  if (!busy.value && !operationError.value) {
    batchUndo.value = { paths, action: staged ? 'unstage' : 'stage' };
    selectedChangePaths.value = selectedChangePaths.value.filter(path => !paths.includes(path));
  }
}
async function undoBatchStage() {
  const batch = batchUndo.value;
  if (!batch) return;
  batchUndo.value = undefined;
  await runOperation(batch.action === 'stage' ? 'unstage-selected' : 'stage-selected', async () => {
    for (const path of batch.paths) {
      if (batch.action === 'stage') await gitAPI.value!.unstageFallback(repoRoot.value, path, gitCapabilities.value?.capabilities.restore !== false);
      else await command(gitCommand(`add -- ${shellQuote(path)}`));
    }
  }, batch.action === 'stage' ? `已撤销，取消暂存 ${batch.paths.length} 个文件` : `已撤销，重新暂存 ${batch.paths.length} 个文件`);
}

async function mergeBranch(item: GitBranchInfo) {
  await openMergePreview(item);
}

async function forceDeleteBranch(item: GitBranchInfo) {
  if (item.current || busy.value) return;
  try {
    await ElMessageBox.confirm(
      `强制删除本地分支“${item.name}”？该分支上尚未合并的提交将从分支引用中移除，可能造成未合并工作丢失。`,
      "强制删除未合并分支",
      { confirmButtonText: "强制删除", cancelButtonText: "取消", type: "error", closeOnClickModal: false },
    );
  } catch {
    return;
  }
  await startGitTask("delete-branch", { branch: item.name, force: true }, `正在创建强制删除 ${item.name} 的任务…`);
}

function editConflict(item: GitChange) {
  previewChange.value = item;
  previewMerge.value = true;
  changePreviewOpen.value = true;
}

async function resolveConflict(item: GitChange, side?: "ours" | "theirs") {
  const action = side === "ours" ? "使用当前分支" : side === "theirs" ? "使用传入分支" : "标记已解决";
  if (side) {
    try {
      await ElMessageBox.confirm(`${action}版本覆盖“${item.path}”并标记为已解决？`, action, {
        confirmButtonText: "确认",
        cancelButtonText: "取消",
        type: "warning",
      });
    } catch {
      return;
    }
  }
  const selectedStage = side === "ours" ? 2 : side === "theirs" ? 3 : 0;
  const quotedPath = shellQuote(item.path);
  const checkout = side
    ? `if ${gitCommand(`cat-file -e ${shellQuote(`:${selectedStage}:${item.path}`)}`)} 2>/dev/null; then ${gitCommand(`checkout --${side} -- ${quotedPath}`)} && ${gitCommand(`add -- ${quotedPath}`)}; else ${gitCommand(`rm --ignore-unmatch -- ${quotedPath}`)}; fi`
    : gitCommand(`add -- ${quotedPath}`);
  await runOperation(
    `resolve:${item.path}`,
    () => command(checkout).then(() => undefined),
    `${item.path} 已标记为解决`,
  );
}

async function continueMerge() {
  if (mergeDisplayFiles().length) return ElMessage.warning("请先解决全部冲突");
  const kind = operationState.value;
  if (!kind) return;
  if (gitAPI.value && repoRoot.value) {
    try {
      const session = await gitAPI.value.mergeSession(repoRoot.value);
      if (session.files.length) { mergeSession.value = session; return ElMessage.warning(`仍有 ${session.files.length} 个冲突文件未解决，已刷新冲突列表`); }
    } catch (cause) { return ElMessage.error(cause instanceof Error ? cause.message : "无法确认冲突状态"); }
  }
  const action = kind === "rebase" ? "rebase --continue" : kind === "cherry-pick" ? "cherry-pick --continue" : kind === "revert" ? "revert --continue" : "merge --continue";
  await runOperation(`${kind}-continue`, () => command(gitCommand(`-c core.editor=true ${action}`)).then(() => undefined), `${operationLabelText.value}已完成`);
}

async function completeMergeSession() {
  if (mergeSessionLoading.value || mergeCompleting.value) return;
  mergeCompleting.value = true;
  try {
    if (!await loadMergeSession()) return;
    if (mergeSession.value?.files.length) return ElMessage.warning(`仍有 ${mergeSession.value.files.length} 个冲突文件未解决`);
    // Recheck the authoritative unmerged index and execute the continuation
    // command in one guarded section. continueMerge delegates to runOperation,
    // which owns the busy/progress state; mergeCompleting only prevents a
    // second click while the check is in flight.
    const kind = operationState.value;
    if (!kind) return;
    if (mergeDisplayFiles().length) return ElMessage.warning("请先解决全部冲突");
    const action = kind === "rebase" ? "rebase --continue" : kind === "cherry-pick" ? "cherry-pick --continue" : kind === "revert" ? "revert --continue" : "merge --continue";
    await runOperation(`${kind}-continue`, () => command(gitCommand(`-c core.editor=true ${action}`)).then(() => undefined), `${operationLabelText.value}已完成`);
  } finally {
    mergeCompleting.value = false;
  }
}

async function abortMerge() {
  try {
    await ElMessageBox.confirm(`中止本次${operationLabelText.value}并恢复操作前状态？`, `中止${operationLabelText.value}`, {
      confirmButtonText: `中止${operationLabelText.value}`,
      cancelButtonText: "取消",
      type: "warning",
    });
  } catch {
    return;
  }
  const kind = operationState.value;
  const action = kind === "rebase" ? "rebase --abort" : kind === "cherry-pick" ? "cherry-pick --abort" : kind === "revert" ? "revert --abort" : "merge --abort";
  await runOperation(`${kind || "merge"}-abort`, () => command(gitCommand(action)).then(() => undefined), `已中止${operationLabelText.value}`);
}
async function skipOperationStep() {
  const kind = operationState.value;
  if (!kind || kind === "merge") return;
  try { await ElMessageBox.confirm(`跳过当前${operationLabelText.value}步骤？当前步骤的修改将按 Git 规则处理。`, `跳过${operationLabelText.value}`, { confirmButtonText: "跳过当前步骤", cancelButtonText: "取消", type: "warning" }); } catch { return; }
  const action = kind === "rebase" ? "rebase --skip" : kind === "cherry-pick" ? "cherry-pick --skip" : "revert --skip";
  await runOperation(`${kind}-skip`, () => command(gitCommand(action)).then(() => undefined), `已跳过当前${operationLabelText.value}步骤`);
}

async function analyzeConflict(item: GitChange) {
  if (!status.value?.aiConfigured) return ElMessage.warning("请先在设置中配置 AI 模型");
  conflictAnalysisOpen.value = true;
  conflictAnalysisLoading.value = true;
  conflictAnalysisPath.value = item.path;
  conflictAnalysis.value = "";
  try {
    const content = await command(gitCommand(`diff --no-ext-diff --no-color --cc -- ${shellQuote(item.path)}`));
    const result = await api<{ message: string; model: string }>("/api/agent/git-assist", {
      method: "POST",
      body: json({ kind: "conflict_analysis", branch: branch.value, path: item.path, content: truncateGitAIContent(content) }),
    });
    conflictAnalysis.value = result.message;
  } catch (cause) {
    conflictAnalysis.value = cause instanceof Error ? cause.message : "冲突分析失败";
  } finally {
    conflictAnalysisLoading.value = false;
  }
}

async function initializeRepository() {
  try {
    await ElMessageBox.confirm(`在“${repoPath.value}”初始化 Git 仓库？`, "初始化 Git", {
      confirmButtonText: "初始化",
      cancelButtonText: "取消",
      type: "warning",
    });
  } catch {
    return;
  }
  await runOperation("init", () => command(gitCommand("init")).then(() => undefined), "Git 仓库已初始化");
}

async function fetchRepository() {
  await startGitTask("fetch", {}, "正在创建远程抓取任务…");
}

async function pullRepository() {
  try {
    await ElMessageBox.confirm("拉取远程更新可能产生合并或修改工作区，继续吗？", "Git Pull", {
      confirmButtonText: "拉取",
      cancelButtonText: "取消",
      type: "warning",
    });
  } catch {
    return;
  }
  await startGitTask("pull", {}, "正在创建拉取任务…");
}

async function pushRepository() {
  const remote = currentRemote.value;
  if (!remote) return ElMessage.warning("请先配置远程仓库");
  if (branch.value === "HEAD") return ElMessage.warning("游离 HEAD 状态下不能直接推送，请先切换或创建分支");
  const establishesTracking = !tracking.value || !tracking.value.startsWith(`${remote}/`);
  try {
    await ElMessageBox.confirm(
      `推送分支“${branch.value}”到“${remote}”？${establishesTracking ? "同时设置为上游分支。" : ""}`,
      "Git Push",
      {
      confirmButtonText: "推送",
      cancelButtonText: "取消",
      type: "warning",
      },
    );
  } catch {
    return;
  }
  await startGitTask("push", establishesTracking ? { remote, branch: branch.value } : {}, "正在创建推送任务…");
}

async function switchBranch(item: GitBranchInfo): Promise<void> {
  if (item.current) return;
  if (item.remote) {
    await switchRemoteBranch(item);
    return;
  }
  try {
    await ElMessageBox.confirm(`切换到分支“${item.name}”？未提交变更可能阻止切换。`, "切换分支", {
      confirmButtonText: "切换",
      cancelButtonText: "取消",
      type: "warning",
    });
  } catch {
    return;
  }
  await startGitTask(gitCapabilities.value?.capabilities.switch === false ? "checkout" : "switch", { branch: item.name }, `正在创建切换到 ${item.name} 的任务…`);
}

async function switchRemoteBranch(item: GitBranchInfo): Promise<void> {
  const parts = remoteBranchParts(item);
  if (!parts) {
    ElMessage.warning("无法识别远程分支");
    return;
  }
  const existing = localBranches.value.find((branchItem) => branchItem.name === parts.branch);
  if (existing) {
    await switchBranch(existing);
    return;
  }
  try {
    await ElMessageBox.confirm(`基于远程分支“${item.name}”创建并切换本地分支“${parts.branch}”？`, "切换远程分支", {
      confirmButtonText: "创建并切换",
      cancelButtonText: "取消",
      type: "warning",
    });
  } catch {
    return;
  }
  await startGitTask(gitCapabilities.value?.capabilities.switch === false ? "checkout" : "switch", { branch: item.name, track: true }, `正在创建切换到 ${parts.branch} 的任务…`);
}

function remoteBranchParts(item: GitBranchInfo) { return gitRemoteBranchParts(item.name, remotes.value); }

function remoteBranchButton(item: GitBranchInfo) {
  const parts = remoteBranchParts(item);
  if (!parts) return "创建本地分支";
  const local = localBranches.value.find((branchItem) => branchItem.name === parts.branch);
  if (local?.current) return "当前分支";
  return local ? "切换本地分支" : "创建本地分支";
}

function remoteBranchDisabled(item: GitBranchInfo) {
  const parts = remoteBranchParts(item);
  return Boolean(busy.value) || !parts || localBranches.value.some(
    (branchItem) => branchItem.name === parts.branch && branchItem.current,
  );
}

async function deleteRemoteBranch(item: GitBranchInfo) {
  const parts = remoteBranchParts(item);
  if (!parts) return ElMessage.warning("无法识别远程分支");
  try {
    await ElMessageBox.confirm(`从“${parts.remote}”永久删除远程分支“${parts.branch}”？`, "删除远程分支", {
      confirmButtonText: "删除",
      cancelButtonText: "取消",
      type: "warning",
    });
  } catch {
    return;
  }
  await startGitTask("push", { remote: parts.remote, branch: parts.branch, delete: true }, `正在创建删除 ${item.name} 的任务…`);
}

async function createBranch() {
  const name = newBranchName.value.trim();
  if (!name) return ElMessage.warning("请输入分支名称");
  await startGitTask("create-branch", { branch: name, from: branch.value || "HEAD" }, `正在从 ${branch.value || "当前分支"} 创建 ${name}…`);
  newBranchName.value = "";
}

async function deleteBranch(item: GitBranchInfo) {
  if (item.current || busy.value) return;
  try {
    await ElMessageBox.confirm(
      `删除本地分支“${item.name}”？只会删除已合并到当前分支的提交；如果分支包含未合并提交，Git 会拒绝删除并保留分支。`,
      "删除分支",
      { confirmButtonText: "删除已合并分支", cancelButtonText: "取消", type: "warning", closeOnClickModal: false },
    );
  } catch {
    return;
  }
  await startGitTask("delete-branch", { branch: item.name }, `正在创建删除 ${item.name} 的任务…`);
}

async function renameBranch(item: GitBranchInfo) {
  if (item.remote || busy.value) return;
  let next: string;
  try {
    const result = await ElMessageBox.prompt(`将本地分支“${item.name}”重命名为：`, "重命名本地分支", { confirmButtonText: "重命名", cancelButtonText: "取消", inputValue: item.name, inputPlaceholder: "新的分支名称", inputValidator: value => Boolean(value?.trim()) || "请输入分支名称", closeOnClickModal: false });
    next = result.value.trim();
  } catch { return; }
  if (next === item.name) return;
  await startGitTask("rename-branch", { branch: item.name, newBranch: next }, `正在将 ${item.name} 重命名为 ${next}…`);
}

async function addRemote() {
  const name = remoteName.value.trim();
  const url = remoteURL.value.trim();
  if (!name || !url) return ElMessage.warning("请输入远程名称和地址");
  let added = false;
  await runOperation("add-remote", async () => {
    await command(gitCommand(`remote add ${shellQuote(name)} ${shellQuote(url)}`));
    added = true;
  }, "远程仓库已添加");
  if (!added) return;
  remoteName.value = "";
  remoteURL.value = "";
  if (repoRoot.value) await loadBranchData(repoRoot.value);
  // 新建的远程在本地还没有任何远程跟踪引用，必须抓取一次，远程分支才会出现在列表里。
  await startGitTask("fetch", { remote: name }, `正在获取 ${name} 的远程分支…`);
}

async function fetchRemote(item: GitRemote) {
  if (!remotes.value.some(remote => remote.name === item.name)) return;
  await startGitTask("fetch", { remote: item.name }, `正在获取 ${item.name} 的远程分支…`);
}

async function removeRemote(item: GitRemote) {
  try {
    await ElMessageBox.confirm(`删除远程仓库“${item.name}”？`, "删除远程仓库", {
      confirmButtonText: "删除",
      cancelButtonText: "取消",
      type: "warning",
    });
  } catch {
    return;
  }
  await runOperation("remove-remote", () => command(gitCommand(`remote remove ${shellQuote(item.name)}`)).then(() => undefined), "远程仓库已删除");
  if (repoRoot.value) await loadBranchData(repoRoot.value);
}

function showChangeDiff(item: GitChange) {
  previewChange.value = item;
  previewMerge.value = isConflict(item);
  changePreviewOpen.value = true;
}

async function loadCommitDetail(item: GitCommit) {
  commitDetailLoading.value = true;
  commitDetailHash.value = item.hash;
  commitDetail.value = "";
  commitMeta.value = undefined; commitFiles.value = []; commitParent.value = "";
  try {
    const detail = await gitAPI.value!.commitDetail(repoRoot.value, item.hash);
    commitMeta.value = detail;
    commitDetail.value = `${detail.message}\n\n${detail.author} <${detail.authorEmail}>\n作者时间: ${detail.authoredAt}\n提交者: ${detail.committer} <${detail.committerEmail}>\n提交时间: ${detail.committedAt}\n父提交: ${detail.parents.join(" ") || "（根提交）"}`;
    commitFiles.value = detail.files;
    commitParent.value = detail.parents[0] || "";
  } catch (cause) {
    commitDetail.value = cause instanceof Error ? cause.message : "提交详情读取失败";
  } finally {
    commitDetailLoading.value = false;
  }
}
async function showCommit(item: GitCommit) {
  commitDetailOpen.value = true;
  await loadCommitDetail(item);
}
function selectHistoryCommit(item: GitCommit) {
  if (commitDetailHash.value === item.hash) return;
  void loadCommitDetail(item);
}
function moveHistorySelection(event: KeyboardEvent) {
  if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key) || !commits.value.length) return;
  event.preventDefault();
  const current = commits.value.findIndex(item => item.hash === commitDetailHash.value);
  const index = event.key === "Home" ? 0 : event.key === "End" ? commits.value.length - 1 : event.key === "ArrowDown" ? Math.min(commits.value.length - 1, Math.max(0, current + 1)) : Math.max(0, current < 0 ? 0 : current - 1);
  selectHistoryCommit(commits.value[index]);
}
async function copyCommitHash() {
  try { await navigator.clipboard.writeText(commitDetailHash.value); ElMessage.success("提交哈希已复制"); }
  catch { ElMessage.warning("浏览器无法访问剪贴板"); }
}
async function compareCommitFile(file: { path: string; originalPath?: string; status: string }) {
  if (!props.host || !repoRoot.value) return;
  commitDiffOpen.value = true;
  commitDiffLoading.value = true;
  commitDiffError.value = "";
  commitDiffFile.value = { ...file };
  commitDiffPath.value = file.path;
  commitDiffLeft.value = "";
  commitDiffRight.value = "";
  commitDiffLeftLabel.value = commitParent.value ? "父提交" : "空文件";
  commitDiffRightLabel.value = commitDetailHash.value.slice(0, 12);
  const base = `/api/hosts/${props.host.id}/agent/git-history-text`;
  function historyText(path: string, revision: string) {
    return api<{ content: string; exists: boolean }>(`${base}?${new URLSearchParams({ repository: repoRoot.value, path, revision })}`);
  }
  try {
    const [left, right] = await Promise.all([
      file.status.startsWith("A") ? Promise.resolve({ content: "", exists: false }) : historyText(file.originalPath || file.path, commitParent.value ? `${commitDetailHash.value}^` : "0"),
      file.status.startsWith("D") ? Promise.resolve({ content: "", exists: false }) : historyText(file.path, commitDetailHash.value),
    ]);
    commitDiffLeft.value = left.content;
    commitDiffRight.value = right.content;
  } catch (cause) {
    commitDiffError.value = cause instanceof Error ? cause.message : "提交文件差异读取失败";
  } finally {
    commitDiffLoading.value = false;
  }
}
async function createFixupOrCherryPick(mode: "revert" | "cherry-pick") {
  const commit = commits.value.find(item => item.hash === commitDetailHash.value);
  if (!commit) return;
  const title = mode === "revert" ? "回退提交" : "拣选提交";
  try {
    await ElMessageBox.confirm(`在“${branch.value}”上${mode === "revert" ? "创建一个反向提交来撤销" : "应用"}提交 ${commit.shortHash} “${commit.subject}”？`, title, { confirmButtonText: title, cancelButtonText: "取消", type: "warning" });
  } catch { return; }
  commitDetailOpen.value = false;
  await startGitTask(mode, { commit: commit.hash }, mode === "revert" ? "正在创建回退提交任务…" : "正在创建拣选任务…");
}

watch(
  () => props.modelValue,
  (open) => {
    window.clearInterval(remoteRefreshTimer);
    remoteRefreshTimer = undefined;
    refreshEpoch++; ancillaryEpoch++; secondaryEpoch++; loading.value = false; refreshing.value = false; initialLoadFinished.value = false;
    if (!open) { aiCommitController?.abort(); changePreviewOpen.value = false; commitDetailOpen.value = false; commitDiffOpen.value = false; conflictAnalysisOpen.value = false; taskHistoryOpen.value = false; return; }
    aiCommitMetrics.value = undefined;
    activeTab.value = props.initialTab || "status";
    repoPath.value = props.initialPath?.trim() || props.host?.initialDirectory || ".";
    repoRoot.value = ""; changes.value = []; commits.value = []; branches.value = []; remotes.value = []; commitFiles.value = []; commitParent.value = "";
    operationError.value = ""; expandedChangePaths.value = []; selectedChangePath.value = "";
    try { commitMessage.value = localStorage.getItem(draftKey.value) || ""; } catch { commitMessage.value = ""; }
    lastRemoteRefreshAttempt = 0;
    error.value = "";
    status.value = undefined;
    previewChange.value = props.initialConflict;
    previewMerge.value = Boolean(props.initialConflict);
    changePreviewOpen.value = Boolean(props.initialConflict);
    void refresh().then(() => { if (props.modelValue && activeTab.value === "history") void loadHistory(true); });
    remoteRefreshTimer = window.setInterval(() => {
      if (!busy.value && !loading.value) void refreshRemoteStatus(true, true);
    }, REMOTE_REFRESH_INTERVAL);
  },
  { immediate: true },
);
onBeforeUnmount(() => window.clearInterval(remoteRefreshTimer));
</script>

<template>
  <div :class="{ 'git-workspace': embedded }">
  <GitSurface
    :model-value="modelValue"
    :embedded="embedded"
    v-show="!embedded || (!(changePreviewOpen && previewMerge) && !commitDetailOpen && !conflictAnalysisOpen)"
    class="git-dialog"
    :title="embedded ? undefined : `Git 管理 · ${host?.name || '当前终端'}`"
    width="min(1220px, calc(100vw - 24px))"
    append-to-body
    :close-on-click-modal="false"
    :before-close="async (done: () => void) => { if (await confirmClose()) done(); }"
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="git-heading" :class="{ 'has-conflict': operationState }">
      <div class="git-repo-identity">
        <span class="git-repo-mark"><GitBranch :size="18" /></span>
        <div class="git-repo-label">
          <strong>{{ repoRoot ? repositoryName : 'Git 工作区' }}</strong>
          <span class="git-repo-location" :title="repoRoot || repoPath">{{ repoRoot || `${repoPath} · 当前终端目录` }}</span>
        </div>
      </div>
      <div class="git-heading-actions">
        <el-select v-if="remotes.length" v-model="selectedRemote" class="git-remote-select" placeholder="远程仓库" size="small">
          <el-option v-for="item in remotes" :key="item.name" :label="item.name" :value="item.name" />
        </el-select>
        <el-button v-if="busy" size="small" :icon="X" @click="cancelOperation">{{ taskActive ? '取消任务' : '取消请求' }}</el-button>
        <el-button size="small" class="git-primary-sync" :icon="behind ? GitMerge : Upload" :type="behind || ahead ? 'primary' : undefined" :disabled="!repoRoot || Boolean(busy) || (!behind && !ahead)" :loading="busy === 'pull' || busy === 'push'" :title="behind ? `拉取 ${behind} 个远程提交` : ahead ? `推送 ${ahead} 个本地提交` : '当前分支已同步'" @click="behind ? pullRepository() : pushRepository()">{{ behind ? `拉取 ${behind}` : ahead ? `推送 ${ahead}` : '已同步' }}</el-button>
        <el-dropdown trigger="click" :disabled="!repoRoot || Boolean(busy)" @command="(command: string) => command === 'fetch' ? fetchRepository() : command === 'pull' ? pullRepository() : command === 'push' ? pushRepository() : command === 'tasks' ? openTaskHistory() : refresh()">
          <el-button size="small" aria-label="更多同步操作" title="更多同步操作"><MoreHorizontal :size="15" /></el-button>
          <template #dropdown><el-dropdown-menu><el-dropdown-item command="fetch" :icon="Download" :disabled="!remotes.length">抓取远程</el-dropdown-item><el-dropdown-item command="pull" :icon="GitMerge" :disabled="!tracking">拉取</el-dropdown-item><el-dropdown-item command="push" :icon="Upload" :disabled="!remotes.length">推送</el-dropdown-item><el-dropdown-item command="refresh" :icon="RefreshCw" divided>刷新状态</el-dropdown-item><el-dropdown-item command="tasks" :icon="History">任务记录<span v-if="taskActive"> · 1</span></el-dropdown-item></el-dropdown-menu></template>
        </el-dropdown>
      </div>
    </div>

    <div v-if="repoRoot" class="git-repo-meta">
      <span class="git-branch-pill"><GitBranch :size="13" />{{ branch }}</span>
      <span v-if="tracking">跟踪 {{ tracking }}</span>
      <span v-if="ahead">领先 {{ ahead }}</span>
      <span v-if="behind">落后 {{ behind }}</span>
      <span v-if="!ahead && !behind && tracking" class="git-clean-label"><Check :size="13" />已同步</span>
      <span v-if="activeTask" class="git-task-state" :data-status="activeTask.status">{{ taskStatusLabel[activeTask.status] }} · {{ taskLabel[activeTask.action] || activeTask.action }}</span>
      <span v-if="behind" class="git-sync-hint">远程有新提交，请先拉取后再提交</span>
    </div>

    <div v-if="!repoRoot" class="git-no-repository" v-loading="loading || !initialLoadFinished">
      <GitBranch :size="30" />
      <strong>{{ error ? 'Git 仓库暂不可用' : loading ? '正在读取本地仓库状态' : '正在检查 Git 仓库' }}</strong>
      <span v-if="error">{{ error }}</span>
      <small v-if="loading" class="git-loading-detail">仅等待仓库根目录与本地变更；分支和远端信息会在进入后继续加载</small>
      <el-button v-if="!loading" @click="refresh()">重新连接</el-button>
      <el-button v-if="!loading" type="primary" :icon="GitCommitHorizontal" @click="initializeRepository">初始化 Git 仓库</el-button>
    </div>

    <OperationFeedback :pending="busy && busy !== 'ai-commit' ? operationProgress || operationLabel(busy) : undefined" :error="operationError || (repoRoot ? error : undefined)" retry-label="刷新 Git 状态" @retry="refresh()" @dismiss="operationError = ''; error = ''" />
    <div v-if="activeTask?.remoteState === 'unknown'" class="git-task-unknown"><span>操作已中断，远端 Git 进程可能仍在运行。先只读检查当前分支和上游提交，再决定是否重试。</span><el-button size="small" :loading="taskVerificationLoading === activeTask.id" @click="verifyTaskState(activeTask)">检查当前状态</el-button></div>
    <section v-if="activeTask?.remoteState === 'unknown' && taskVerification?.taskID === activeTask.id" class="git-task-verification" aria-live="polite"><header><strong>只读检查结果</strong><button type="button" @click="taskVerification = undefined">关闭</button></header><dl><div><dt>分支</dt><dd>{{ taskVerification.branch || '未知' }}</dd></div><div><dt>本地 HEAD</dt><dd>{{ taskVerification.localHead || '未知' }}</dd></div><div><dt>上游提交</dt><dd>{{ taskVerification.upstreamHead || '无上游' }}</dd></div></dl><pre>{{ taskVerification.status }}</pre><p>{{ taskVerification.verification }}</p></section>
    <template v-if="repoRoot">
      <el-tabs v-model="activeTab" class="git-tabs">
        <el-tab-pane label="状态与提交" name="status">
          <div class="git-status-summary">
            <span>{{ changes.length }} 个变更</span>
            <span v-if="tracking">跟踪 {{ tracking }}</span>
            <span v-if="ahead">领先 {{ ahead }}</span>
            <span v-if="behind" class="git-behind-label">落后 {{ behind }}</span>
            <span v-if="tracking && !ahead && !behind" class="git-clean-label"><Check :size="13" />已同步</span>
          </div>
          <section v-if="operationState" v-loading="mergeSessionLoading" class="git-conflicts git-conflict-focus-panel">
            <div class="git-conflict-heading">
              <CircleAlert :size="18" />
              <div>
                <strong>正在{{ operationLabelText }}<span v-if="mergeDisplayFiles().length" class="git-conflict-position"> · {{ mergeDisplayFiles().length }} 个文件待处理</span></strong>
                <span v-if="mergeDisplayFiles().length">{{ mergeProgress }}/{{ mergeSession?.total || mergeDisplayFiles().length }} 个冲突文件已解决，{{ mergeDisplayFiles().length }} 个仍需处理</span>
                <span v-else>未合并索引已清理，可以继续完成操作</span>
              </div>
                <el-button v-if="mergeDisplayFiles().length" text size="small" :disabled="Boolean(busy)" @click="resolveAllMergeFiles('ours')">全部使用当前</el-button><el-button v-if="mergeDisplayFiles().length" text size="small" :disabled="Boolean(busy)" @click="resolveAllMergeFiles('theirs')">全部使用传入</el-button><el-button size="small" :disabled="Boolean(busy)" :loading="busy === `${operationState}-abort`" @click="abortMerge">中止{{ operationLabelText }}</el-button>
                <el-button v-if="operationState !== 'merge'" size="small" :disabled="Boolean(busy)" :loading="busy === `${operationState}-skip`" @click="skipOperationStep">跳过当前步骤</el-button>
              <el-button size="small" type="primary" :disabled="Boolean(busy) || mergeCompleting || mergeDisplayFiles().length > 0" :loading="mergeCompleting || busy === `${operationState}-continue`" @click="completeMergeSession">继续{{ operationLabelText }}</el-button>
            </div>
            <div v-for="item in mergeDisplayFiles()" :key="`conflict-${item.path}`" class="git-conflict-row" :class="{ active: focusedMergePath === item.path }">
              <div><FileDiff :size="15" /><code>{{ item.path }}</code><span class="git-conflict-type">{{ mergeConflictLabel[item.conflictType] }}</span><small class="git-conflict-sides">当前 {{ mergeFileState(item, 'ours') }} · 传入 {{ mergeFileState(item, 'theirs') }}</small></div>
              <div class="git-conflict-actions">
                <el-button text size="small" :icon="FilePenLine" :disabled="Boolean(busy) || item.binary" @click="editMergeFile(item)">手动编辑</el-button>
                <el-button text size="small" :icon="Sparkles" :disabled="Boolean(busy) || !status?.aiConfigured" @click="analyzeConflict(mergeFileChange(item))">AI 分析</el-button>
                <el-button text size="small" :disabled="Boolean(busy)" @click="resolveMergeFile(item, 'ours')">使用当前</el-button>
                <el-button text size="small" :disabled="Boolean(busy)" @click="resolveMergeFile(item, 'theirs')">使用传入</el-button>
                <el-button v-if="!item.stages.ours || !item.stages.theirs" text size="small" :disabled="Boolean(busy)" @click="resolveMergeFile(item, 'delete')">接受删除</el-button>
              </div>
            </div>
          </section>
          <div class="git-status-layout">
            <section class="git-status-changes" aria-label="变动文件">
              <header class="git-status-panel-heading">
                <div><strong>变动</strong><span>{{ changes.length }} 个文件</span></div>
                <div class="git-change-tools"><el-input v-model="changeFilter" clearable size="small" placeholder="筛选路径" aria-label="筛选变更路径" /><el-radio-group v-model="changeView" size="small" class="git-view-switch" aria-label="变动文件显示方式"><el-radio-button value="list"><List :size="14" />列表</el-radio-button><el-radio-button value="tree"><FolderTree :size="14" />目录</el-radio-button></el-radio-group></div>
              </header>
              <div class="git-batch-toolbar" :class="{ active: selectedChangePaths.length }" aria-label="批量暂存操作"><span><strong>{{ selectedChangePaths.length }}</strong> 个已选择</span><el-button size="small" :disabled="Boolean(busy) || !selectedUnstagedChanges.length" @click="stageSelected(false)">暂存选中</el-button><el-button size="small" :disabled="Boolean(busy) || !selectedStagedChanges.length" @click="stageSelected(true)">取消暂存选中</el-button><el-button v-if="batchUndo" text size="small" :disabled="Boolean(busy)" @click="undoBatchStage">撤销上次批量操作</el-button><el-button text size="small" :disabled="!selectedChangePaths.length" @click="selectedChangePaths = []">清除</el-button></div>
              <div class="git-status-change-scroll">
                <section class="git-change-group" aria-label="未暂存更改">
                  <header><el-checkbox :model-value="unstagedChanges.length > 0 && unstagedChanges.every(item => selectedPathSet.has(item.path))" :indeterminate="unstagedChanges.some(item => selectedPathSet.has(item.path)) && !unstagedChanges.every(item => selectedPathSet.has(item.path))" aria-label="选择全部未暂存文件" @change="toggleChangeGroupSelection(false)" /><strong>未暂存</strong><span>{{ unstagedChanges.length }}</span><el-button text size="small" :disabled="Boolean(busy) || !unstagedChanges.length" @click="stageAll(false)">暂存全部</el-button></header>
                  <div v-if="changeView === 'list' && unstagedChanges.length" class="git-changes"><div v-for="item in unstagedChanges" :key="`unstaged:${item.path}`" class="git-change-row" :class="{ 'is-selected': selectedChangePath === item.path, 'is-batch-selected': selectedPathSet.has(item.path) }" @click="selectedChangePath = item.path"><el-checkbox :model-value="selectedPathSet.has(item.path)" :aria-label="`选择 ${item.path}`" @click.stop @change="(checked: string | number | boolean) => toggleChangeSelection(item.path, checked === true)" /><span class="git-change-code">{{ item.index }}{{ item.worktree }}</span><FileTypeIcon :path="item.path" :size="15" /><span class="git-change-path" :title="item.originalPath ? `${item.originalPath} → ${item.path}` : item.path">{{ item.originalPath ? `${item.originalPath} → ${item.path}` : item.path }}</span><span class="git-change-state">{{ changeSource(item) }}</span><el-button text size="small" :disabled="Boolean(busy)" @click.stop="setStaged(item, true)">暂存</el-button><el-button text size="small" :icon="FileDiff" :disabled="Boolean(busy)" @click.stop="showChangeDiff(item)">对比</el-button></div></div>
                  <el-tree v-else-if="changeView === 'tree' && unstagedChanges.length" class="git-change-tree" :data="unstagedTree" node-key="id" :expand-on-click-node="true" :default-expanded-keys="expandedChangePaths" :current-node-key="selectedChangePath" highlight-current @node-expand="(data: { id: string }) => { if (!expandedChangePaths.includes(data.id)) expandedChangePaths.push(data.id); }" @node-collapse="(data: { id: string }) => expandedChangePaths = expandedChangePaths.filter(id => id !== data.id)" @node-click="(data: { id: string }) => selectedChangePath = data.id"><template #default="{ node, data }"><div class="git-tree-node"><FileTypeIcon v-if="data.directory" directory :expanded="node.expanded" :size="15" /><template v-else-if="data.change"><el-checkbox :model-value="selectedPathSet.has(data.change.path)" :aria-label="`选择 ${data.change.path}`" @click.stop @change="(checked: string | number | boolean) => toggleChangeSelection(data.change.path, checked === true)" /><FileTypeIcon :path="data.change.path" :size="15" /></template><span class="git-tree-label">{{ data.label }}</span><template v-if="data.change"><span class="git-change-code">{{ data.change.index }}{{ data.change.worktree }}</span><el-button text size="small" :disabled="Boolean(busy)" @click.stop="setStaged(data.change, true)">暂存</el-button><el-button text size="small" :icon="FileDiff" :disabled="Boolean(busy)" @click.stop="showChangeDiff(data.change)">对比</el-button></template></div></template></el-tree>
                  <div v-else class="git-subempty">没有未暂存更改</div>
                </section>
                <section class="git-change-group" aria-label="已暂存更改">
                  <header><el-checkbox :model-value="stagedChanges.length > 0 && stagedChanges.every(item => selectedPathSet.has(item.path))" :indeterminate="stagedChanges.some(item => selectedPathSet.has(item.path)) && !stagedChanges.every(item => selectedPathSet.has(item.path))" aria-label="选择全部已暂存文件" @change="toggleChangeGroupSelection(true)" /><strong>已暂存</strong><span>{{ stagedChanges.length }}</span><el-button text size="small" :disabled="Boolean(busy) || !stagedChanges.length" @click="stageAll(true)">取消暂存全部</el-button></header>
                  <div v-if="changeView === 'list' && stagedChanges.length" class="git-changes"><div v-for="item in stagedChanges" :key="`staged:${item.path}`" class="git-change-row" :class="{ 'is-selected': selectedChangePath === item.path, 'is-batch-selected': selectedPathSet.has(item.path) }" @click="selectedChangePath = item.path"><el-checkbox :model-value="selectedPathSet.has(item.path)" :aria-label="`选择 ${item.path}`" @click.stop @change="(checked: string | number | boolean) => toggleChangeSelection(item.path, checked === true)" /><span class="git-change-code">{{ item.index }}{{ item.worktree }}</span><FileTypeIcon :path="item.path" :size="15" /><span class="git-change-path" :title="item.path">{{ item.path }}</span><span class="git-change-state">暂存区</span><el-button text size="small" :disabled="Boolean(busy)" @click.stop="setStaged(item, false)">取消暂存</el-button><el-button text size="small" :icon="FileDiff" :disabled="Boolean(busy)" @click.stop="showChangeDiff(item)">对比</el-button></div></div>
                  <el-tree v-else-if="changeView === 'tree' && stagedChanges.length" class="git-change-tree" :data="stagedTree" node-key="id" :expand-on-click-node="true" :default-expanded-keys="expandedChangePaths" :current-node-key="selectedChangePath" highlight-current @node-expand="(data: { id: string }) => { if (!expandedChangePaths.includes(data.id)) expandedChangePaths.push(data.id); }" @node-collapse="(data: { id: string }) => expandedChangePaths = expandedChangePaths.filter(id => id !== data.id)" @node-click="(data: { id: string }) => selectedChangePath = data.id"><template #default="{ node, data }"><div class="git-tree-node"><FileTypeIcon v-if="data.directory" directory :expanded="node.expanded" :size="15" /><template v-else-if="data.change"><el-checkbox :model-value="selectedPathSet.has(data.change.path)" :aria-label="`选择 ${data.change.path}`" @click.stop @change="(checked: string | number | boolean) => toggleChangeSelection(data.change.path, checked === true)" /><FileTypeIcon :path="data.change.path" :size="15" /></template><span class="git-tree-label">{{ data.label }}</span><template v-if="data.change"><span class="git-change-code">{{ data.change.index }}{{ data.change.worktree }}</span><el-button text size="small" :disabled="Boolean(busy)" @click.stop="setStaged(data.change, false)">取消暂存</el-button><el-button text size="small" :icon="FileDiff" :disabled="Boolean(busy)" @click.stop="showChangeDiff(data.change)">对比</el-button></template></div></template></el-tree>
                  <div v-else class="git-subempty">没有已暂存更改</div>
                </section>
              </div>
            </section>
            <section class="git-status-commit" aria-label="提交操作">
              <header class="git-status-panel-heading"><div><strong>提交</strong><span>{{ commitScope === 'staged' ? `仅提交 ${stagedChanges.length} 个已暂存文件` : `提交全部 ${changes.length} 个变更` }}</span></div></header>
              <div class="git-commit-editor" :class="{ 'has-conflict': operationState }">
                <div v-if="operationState" class="git-conflict-commit-focus"><CircleAlert :size="14" /><strong>先完成{{ operationLabelText }}</strong><span>普通提交已暂时收起，优先处理左侧冲突。</span></div>
                <el-input v-if="!operationState" v-model="commitMessage" type="textarea" :rows="5" :disabled="Boolean(busy)" placeholder="提交说明，例如：修复登录超时处理" />
                <el-radio-group v-model="commitScope" size="small" aria-label="提交范围"><el-radio-button value="all">提交全部</el-radio-button><el-radio-button value="staged">仅暂存内容</el-radio-button></el-radio-group>
                <p class="git-commit-scope-summary">{{ commitScope === 'staged' ? `将提交已暂存的 ${stagedChanges.length} 个文件` : `将提交全部 ${changes.length} 个变更` }}</p>
                <div class="git-commit-actions">
                  <el-button :icon="Sparkles" :disabled="Boolean(busy) || loading || !changes.length || mergeInProgress || Boolean(conflicts.length)" :loading="aiCommitLoading" :title="mergeInProgress || conflicts.length ? '请先完成合并并处理冲突' : !changes.length ? '没有可分析的代码变更' : '根据全部代码变更生成提交说明'" @click="generateCommitMessage">AI 生成说明</el-button>
                  <el-button type="primary" :icon="GitCommitHorizontal" :disabled="Boolean(busy) || loading || operationState || Boolean(conflicts.length) || behind > 0 || !changes.length || !commitMessage.trim() || (commitScope === 'staged' && !stagedChanges.length)" :loading="busy === 'commit'" :title="behind ? `远程分支领先 ${behind} 个提交，请先拉取` : undefined" @click="commitChanges">{{ busy === 'commit' ? '提交中…' : commitScope === 'staged' ? '提交暂存内容' : '提交全部变更' }}</el-button>
                </div>
                <p v-if="behind" class="git-commit-blocker"><CircleAlert :size="13" />远程分支领先 {{ behind }} 个提交，提交已暂停。<button type="button" :disabled="Boolean(busy)" @click="pullRepository">拉取更新</button></p>
                <GitAIStatus v-if="!operationState" :loading="aiCommitLoading" :metrics="aiCommitMetrics" @cancel="aiCommitController?.abort()" />
              </div>
              <div v-if="busy" class="git-commit-operation git-commit-operation-fixed" role="status" aria-live="polite"><RefreshCw :size="14" class="git-operation-spin" /><span>{{ operationProgress || operationLabel(busy) }}</span><button v-if="taskActive" type="button" @click="cancelActiveTask">取消任务</button></div>
            </section>
          </div>
        </el-tab-pane>

        <el-tab-pane label="提交历史" name="history">
          <div class="git-history-toolbar"><el-input v-model="historyFilter.author" clearable size="small" placeholder="作者" aria-label="按作者筛选提交" @keyup.enter="applyHistoryFilter" /><el-input v-model="historyFilter.path" clearable size="small" placeholder="文件或目录路径" aria-label="按路径筛选提交" @keyup.enter="applyHistoryFilter" /><el-button size="small" @click="historyFilterOpen = !historyFilterOpen">{{ historyFilterOpen ? '收起筛选' : '更多筛选' }}</el-button><el-button size="small" type="primary" :loading="historyLoading" @click="applyHistoryFilter">查询</el-button></div>
          <div v-if="historyFilterOpen" class="git-history-filters"><el-input v-model="historyFilter.message" clearable size="small" placeholder="提交说明" aria-label="按提交说明筛选" @keyup.enter="applyHistoryFilter" /><el-input v-model="historyFilter.since" clearable size="small" placeholder="起始日期，例如 2026-01-01" aria-label="提交起始日期" /><el-input v-model="historyFilter.until" clearable size="small" placeholder="结束日期" aria-label="提交结束日期" /><el-button text size="small" @click="clearHistoryFilter">清除筛选</el-button></div>
          <div class="git-history-workspace" @keydown="moveHistorySelection">
            <div class="git-history-list" v-loading="historyLoading && !commits.length" aria-label="提交列表">
              <article v-for="item in commits" :key="item.hash" class="git-commit-row" :class="{ active: commitDetailHash === item.hash }" tabindex="0" @click="selectHistoryCommit(item)" @keydown.enter.prevent="selectHistoryCommit(item)" @keydown.space.prevent="selectHistoryCommit(item)">
                <GitCommitHorizontal :size="15" />
                <div class="git-commit-main"><strong>{{ item.subject || '无提交说明' }}</strong><span>{{ item.author }} · {{ item.date }}</span></div>
                <code>{{ item.shortHash }}</code>
              </article>
              <div v-if="!commits.length && !historyLoading" class="git-empty"><History :size="24" />没有符合条件的提交</div>
              <div v-if="commits.length" class="git-history-more"><el-button size="small" :loading="historyLoading" :disabled="!historyHasMore" @click="loadHistory(false)">{{ historyHasMore ? '加载更多提交' : '已加载全部结果' }}</el-button></div>
            </div>
            <section class="git-history-detail" aria-label="提交详情预览">
              <template v-if="commitDetailHash">
                <header class="git-history-detail-heading"><div><strong>{{ commitMeta?.message || '提交详情' }}</strong><code>{{ commitDetailHash }}</code></div><div><el-button text size="small" :icon="Check" @click="copyCommitHash">复制哈希</el-button><el-button text size="small" :icon="Maximize2" aria-label="放大查看提交详情" title="放大查看完整提交信息" @click="showCommit(commits.find(item => item.hash === commitDetailHash) || commits[0])">放大查看</el-button><el-button text size="small" :icon="RotateCcw" :disabled="Boolean(busy) || !commitParent" :loading="busy === 'revert'" @click="createFixupOrCherryPick('revert')">回退</el-button><el-button text size="small" :icon="Cherry" :disabled="Boolean(busy) || !commitParent" :loading="busy === 'cherry-pick'" @click="createFixupOrCherryPick('cherry-pick')">拣选</el-button></div></header>
                <div class="git-history-detail-scroll" v-loading="commitDetailLoading"><div v-if="commitMeta" class="git-history-author"><span>{{ commitMeta.author }} &lt;{{ commitMeta.authorEmail }}&gt;</span><time>{{ commitMeta.authoredAt }}</time><small v-if="commitMeta.parents.length">父提交 {{ commitMeta.parents[0]?.slice(0, 10) }}</small></div><div v-if="commitMeta" class="git-history-message">{{ commitMeta.message }}</div><section v-if="commitMeta" class="git-commit-files"><header><strong>更改文件</strong><span>{{ commitFiles.length }}</span></header><div v-for="file in commitFiles" :key="`${file.status}:${file.path}`"><code>{{ file.status }}</code><button :title="'查看此次提交对该文件的差异'" @click="compareCommitFile(file)">{{ file.originalPath ? `${file.originalPath} → ${file.path}` : file.path }}</button></div></section></div>
              </template>
              <div v-else class="git-empty"><GitCommitHorizontal :size="28" /><strong>选择一个提交查看详情</strong><span>使用上下方向键或点击左侧提交，直接在这里查看作者、说明和文件差异。</span></div>
            </section>
          </div>
        </el-tab-pane>

        <el-tab-pane label="分支与远程" name="branches">
          <div class="git-branch-workspace">
          <div class="git-branch-column">
          <div class="git-branch-create">
            <div class="git-branch-create-source">从当前分支 <strong>{{ branch || 'HEAD' }}</strong> 新建</div>
            <el-input v-model="newBranchName" placeholder="新分支名称，例如 feature/search" aria-label="新分支名称" @keyup.enter="createBranch" />
            <el-button :icon="CirclePlus" :disabled="Boolean(busy)" :loading="busy === 'create-branch'" @click="createBranch">创建并切换</el-button>
          </div>
          <div class="git-branch-filter"><el-input v-model="branchFilter" clearable size="small" placeholder="筛选本地和远程分支" aria-label="筛选分支" /><span>{{ filteredLocalBranches.length }} 个本地 · {{ filteredRemoteBranches.length }} 个远程</span><el-button size="small" :icon="Download" :disabled="Boolean(busy) || !remotes.length" :loading="busy === 'fetch'" title="抓取所有远程的分支和标签" @click="fetchRepository">抓取远程</el-button></div>
          <section class="git-section">
            <div class="git-section-heading"><strong>本地分支</strong><span>{{ localBranches.length }}</span></div>
            <div v-for="group in localBranchGroups" :key="group.key" class="git-branch-group" :data-branch-group="group.key">
              <header><strong>{{ group.label }}</strong><span>{{ group.items.length }}</span></header>
            <div v-for="item in group.items" :key="item.name" class="git-branch-row" :class="{ 'is-current-branch': item.current }">
              <GitBranch :size="16" />
              <div class="git-branch-main">
                <strong>{{ item.name }}</strong>
                <span>{{ item.hash }} · {{ item.subject || '无提交说明' }}</span>
                <span v-if="item.upstream" class="git-upstream">跟踪 {{ item.upstream }}{{ item.tracking ? ` · ${item.tracking}` : '' }}</span>
                <span v-if="overviewBranch(item.name)?.ahead || overviewBranch(item.name)?.behind" class="git-branch-divergence"><template v-if="overviewBranch(item.name)?.ahead">领先 {{ overviewBranch(item.name)?.ahead }}</template><template v-if="overviewBranch(item.name)?.behind"> · 落后 {{ overviewBranch(item.name)?.behind }}</template></span>
              </div>
              <span v-if="item.current" class="git-current-label">当前</span>
              <el-dropdown trigger="click" :disabled="Boolean(busy)" @command="(command: string) => command === 'merge' ? mergeBranch(item) : command === 'switch' ? switchBranch(item) : command === 'rename' ? renameBranch(item) : command === 'force-delete' ? forceDeleteBranch(item) : deleteBranch(item)">
                <el-button text size="small" class="git-branch-more" :disabled="Boolean(busy)" aria-label="分支操作" title="分支操作"><MoreHorizontal :size="16" /></el-button>
                <template #dropdown><el-dropdown-menu><el-dropdown-item command="merge" :disabled="item.current || mergeInProgress">合并到此分支…</el-dropdown-item><el-dropdown-item command="switch" :disabled="item.current">切换到此分支</el-dropdown-item><el-dropdown-item command="rename" :icon="Pencil">重命名分支…</el-dropdown-item><el-dropdown-item command="delete" :disabled="item.current" divided>删除已合并分支</el-dropdown-item><el-dropdown-item command="force-delete" :disabled="item.current">强制删除未合并分支…</el-dropdown-item></el-dropdown-menu></template>
              </el-dropdown>
            </div>
            </div>
            <div v-if="!filteredLocalBranches.length" class="git-subempty">没有匹配的本地分支；新仓库会在首次提交后创建分支引用</div>
          </section>
          <section class="git-section">
            <div class="git-section-heading"><strong>远程分支</strong><span>{{ remoteBranches.length }}</span></div>
            <div v-for="item in filteredRemoteBranches" :key="item.name" class="git-branch-row">
              <GitBranch :size="16" />
              <div class="git-branch-main"><strong>{{ item.name }}<em v-if="overviewBranch(item.name, true)?.default">默认</em></strong><span>{{ item.hash }} · {{ item.subject || '无提交说明' }}</span><span v-if="overviewBranch(item.name, true)?.ahead || overviewBranch(item.name, true)?.behind" class="git-branch-divergence">相对本地：<template v-if="overviewBranch(item.name, true)?.ahead">可合入 {{ overviewBranch(item.name, true)?.ahead }}</template><template v-if="overviewBranch(item.name, true)?.behind"> · 本地领先 {{ overviewBranch(item.name, true)?.behind }}</template></span></div>
              <el-dropdown trigger="click" :disabled="Boolean(busy)" @command="(command: string) => command === 'merge' ? mergeBranch(item) : command === 'switch' ? switchBranch(item) : deleteRemoteBranch(item)"><el-button text size="small" class="git-branch-more" aria-label="远程分支操作" title="远程分支操作"><MoreHorizontal :size="16" /></el-button><template #dropdown><el-dropdown-menu><el-dropdown-item command="switch" :disabled="remoteBranchDisabled(item)">{{ remoteBranchButton(item) }}</el-dropdown-item><el-dropdown-item command="merge" :disabled="mergeInProgress">合并到此分支…</el-dropdown-item><el-dropdown-item command="delete" class="git-danger" divided>删除远程分支…</el-dropdown-item></el-dropdown-menu></template></el-dropdown>
            </div>
            <div v-if="!filteredRemoteBranches.length" class="git-subempty"><template v-if="remotes.length">还没有远程分支引用，抓取远程后才会显示<el-button text size="small" :icon="Download" :disabled="Boolean(busy)" :loading="busy === 'fetch'" @click="fetchRepository">立即抓取</el-button></template><template v-else>请先添加远程仓库</template></div>
          </section>
          </div>
          <aside class="git-remote-column">
            <header><strong>远程仓库</strong><span>{{ remotes.length }}</span></header>
            <div v-for="item in remotes" :key="item.name" class="git-remote-row">
              <div><strong>{{ item.name }}</strong><span>{{ item.url }}</span></div>
              <span v-if="selectedRemote === item.name" class="git-current-label">已选择</span>
              <el-button text size="small" :disabled="Boolean(busy)" :title="`抓取 ${item.name} 的分支和标签`" @click="fetchRemote(item)">抓取</el-button>
              <el-button text size="small" class="git-danger" :disabled="Boolean(busy)" @click="removeRemote(item)">删除</el-button>
            </div>
            <div class="git-remote-form">
              <el-input v-model="remoteName" placeholder="名称，例如 origin" />
              <el-input v-model="remoteURL" placeholder="地址，例如 git@github.com:user/repo.git" />
              <el-button :icon="Plus" :disabled="Boolean(busy)" :loading="busy === 'add-remote'" @click="addRemote">添加远程</el-button>
            </div>
          </aside>
          </div>
        </el-tab-pane>
      </el-tabs>
    </template>


  </GitSurface>

  <GitCompareDialog
    ref="compareRef"
    v-model="changePreviewOpen"
    :embedded="embedded"
    @dirty="mergeDirty = $event"
    @busy="mergeSaving = $event"
    :host="host"
    :session-id="sessionId"
    :repository="repoRoot || repoPath"
    :change="previewChange"
    :merge="previewMerge"
    :ai-configured="status?.aiConfigured"
    @saved="() => { refresh(); loadMergeSession(); emit('changed'); }"
  />

  <GitBranchMergeDialog :embedded="embedded" v-model="mergePreviewOpen" v-model:mode="mergePreviewMode" :source="mergePreviewDetails || mergePreviewSource" :current="mergePreviewSnapshot?.current || branchOverview?.current || { name: branch, ahead: 0, behind: 0 }" :overview="mergePreviewSnapshot || branchOverview" :preview="mergePreviewSnapshot?.preview" :loading="mergePreviewLoading" :error="mergePreviewError" :busy="Boolean(busy)" @confirm="confirmBranchMerge" />

  <GitSurface :embedded="embedded" v-model="commitDetailOpen" class="git-commit-detail" title="提交详情" width="min(860px, calc(100vw - 28px))" append-to-body>
    <div class="git-commit-detail-heading"><div class="git-commit-hash">{{ commitDetailHash }}</div><el-button text size="small" :icon="Check" @click="copyCommitHash">复制哈希</el-button></div>
    <pre v-loading="commitDetailLoading">{{ commitDetail }}</pre>
    <section v-if="commitMeta" class="git-commit-metadata"><div><span>作者</span><strong>{{ commitMeta.author }} &lt;{{ commitMeta.authorEmail }}&gt;</strong><small>{{ commitMeta.authoredAt }}</small></div><div><span>父提交</span><strong>{{ commitMeta.parents.join(' ') || '根提交' }}</strong><small>{{ commitMeta.committedAt }}</small></div></section>
    <section class="git-commit-files"><header><strong>更改文件</strong><span>{{ commitFiles.length }}</span></header><div v-for="file in commitFiles" :key="`${file.status}:${file.path}`"><code>{{ file.status }}</code><button :title="'查看此次提交对该文件的差异'" @click="compareCommitFile(file)">{{ file.originalPath ? `${file.originalPath} → ${file.path}` : file.path }}</button></div></section>
    <template #footer><el-button :icon="RotateCcw" :disabled="Boolean(busy) || !commitParent" :loading="busy === 'revert'" @click="createFixupOrCherryPick('revert')">回退此提交</el-button><el-button :icon="Cherry" :disabled="Boolean(busy) || !commitParent" :loading="busy === 'cherry-pick'" @click="createFixupOrCherryPick('cherry-pick')">拣选到当前分支</el-button><el-button @click="commitDetailOpen = false">关闭</el-button></template>
  </GitSurface>

  <CodeDiffDialog v-model="commitDiffOpen" :path="commitDiffPath" :state-key="`git-commit:${host?.id}:${repoRoot}:${commitDetailHash}:${commitDiffPath}`" :left="commitDiffLeft" :right="commitDiffRight" :left-label="commitDiffLeftLabel" :right-label="commitDiffRightLabel" :loading="commitDiffLoading" :error="commitDiffError" :can-edit="false" :refreshable="false" @refresh="commitDiffFile && compareCommitFile(commitDiffFile)" />

  <GitSurface :embedded="embedded" v-model="taskHistoryOpen" class="git-task-history" title="Git 任务记录" width="min(820px, calc(100vw - 28px))" append-to-body>
    <div class="git-task-history-heading"><div><strong>最近 50 条操作</strong><span>任务在后台执行并保留阶段、耗时和远端确认状态。</span></div><el-button text size="small" :icon="RefreshCw" :loading="taskHistoryLoading" @click="loadTaskHistory">刷新</el-button></div>
    <div class="git-task-history-filters"><el-select v-model="taskHistoryFilter.status" clearable placeholder="全部状态" aria-label="筛选 Git 任务状态" @change="loadTaskHistory"><el-option v-for="(label, value) in taskStatusLabel" :key="value" :label="label" :value="value" /></el-select><el-select v-model="taskHistoryFilter.action" clearable placeholder="全部操作" aria-label="筛选 Git 任务操作" @change="loadTaskHistory"><el-option v-for="(label, value) in taskLabel" :key="value" :label="label" :value="value" /></el-select><el-button :icon="Search" :loading="taskVerificationLoading === 'current'" @click="verifyTaskState()">检查当前状态</el-button></div>
    <div class="git-task-history-list" v-loading="taskHistoryLoading && !taskHistory.length">
      <article v-for="task in taskHistory" :key="task.id" class="git-task-row" :data-status="task.status">
        <div class="git-task-row-main"><div class="git-task-title"><strong>{{ taskLabel[task.action] || task.action }}</strong><span>{{ taskStatusLabel[task.status] }}<template v-if="task.remoteState === 'unknown'"> · 远端状态未知</template></span></div><small>{{ new Date(task.createdAt).toLocaleString() }} · {{ taskPhaseLabel(task) }}</small><div class="git-task-timeline" aria-label="任务时间线"><span>排队 <time>{{ new Date(task.createdAt).toLocaleTimeString() }}</time></span><span v-if="task.startedAt">执行 <time>{{ new Date(task.startedAt).toLocaleTimeString() }}</time></span><span v-if="task.finishedAt">完成 <time>{{ new Date(task.finishedAt).toLocaleTimeString() }}</time></span><strong>耗时 {{ taskElapsed(task) }}</strong></div><p v-if="task.recommendation" class="git-task-recommendation">{{ task.recommendation }}</p></div>
        <el-button v-if="['queued','running','cancel_requested'].includes(task.status)" text size="small" :icon="Play" @click="restoreTask(task)">继续查看</el-button>
        <el-button v-else-if="task.status === 'unknown' || task.status === 'failed'" text size="small" :icon="Search" :loading="taskVerificationLoading === task.id" @click="verifyTaskState(task)">检查状态</el-button>
        <el-button v-else-if="task.output || task.error" text size="small" @click="ElMessage.info(gitTaskFailureDetail(task.error, task.output).slice(-1200))">查看摘要</el-button>
      </article>
      <div v-if="!taskHistory.length && !taskHistoryLoading" class="git-empty"><History :size="24" />还没有 Git 后台任务记录</div>
      <section v-if="taskVerification && taskVerification.taskID !== activeTask?.id" class="git-task-verification" aria-live="polite"><header><strong>只读检查结果</strong><button type="button" @click="taskVerification = undefined">关闭</button></header><dl><div><dt>分支</dt><dd>{{ taskVerification.branch || '未知' }}</dd></div><div><dt>本地 HEAD</dt><dd>{{ taskVerification.localHead || '未知' }}</dd></div><div><dt>上游提交</dt><dd>{{ taskVerification.upstreamHead || '无上游' }}</dd></div></dl><pre>{{ taskVerification.status }}</pre><p>{{ taskVerification.verification }}</p></section>
    </div>
    <template #footer><el-button @click="taskHistoryOpen = false">关闭</el-button></template>
  </GitSurface>

  <GitSurface :embedded="embedded" v-model="conflictAnalysisOpen" class="git-conflict-analysis" title="AI 冲突分析" width="min(820px, calc(100vw - 28px))" append-to-body>
    <div class="git-conflict-analysis-path">{{ conflictAnalysisPath }}</div>
    <pre v-loading="conflictAnalysisLoading">{{ conflictAnalysis }}</pre>
    <template #footer>
      <el-button @click="conflictAnalysisOpen = false">关闭</el-button>
    </template>
  </GitSurface>

  </div>
</template>

<style scoped>
.git-workspace { height: 100%; min-height: 0; overflow: hidden; position: relative; }
.git-workspace .git-heading { align-items: flex-start; flex-wrap: wrap; }
.git-workspace .git-heading-actions { flex-wrap: wrap; }
.git-workspace .git-conflict-row { flex-wrap: wrap; }
.git-workspace .git-conflict-actions { flex-wrap: wrap; }
.git-workspace .git-commit-detail pre, .git-workspace .git-conflict-analysis pre { max-height: none; }
.git-workspace .git-commit-row:hover { background: var(--surface-2); }
.git-task-state { border-color: color-mix(in srgb, var(--accent) 45%, var(--line-strong)) !important; color: var(--accent-strong); }
.git-task-state[data-status="failed"], .git-task-state[data-status="unknown"] { border-color: #784b47 !important; color: #e6aaa4; }
.git-task-unknown { margin: 0 0 12px; padding: 9px 11px; border: 1px solid #7a5940; border-radius: 5px; background: color-mix(in srgb, #e5ae75 10%, var(--surface)); color: #e2bd8c; font-size: 11px; line-height: 1.55; }

.git-dialog { color: var(--text); font-family: Inter, -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei", sans-serif; letter-spacing: 0; }
.git-dialog :deep(.el-button), .git-dialog :deep(.el-input__inner), .git-dialog :deep(.el-textarea__inner) { font-family: inherit; }
.git-dialog :deep(.el-button) { font-size: 12px; }
.git-heading, .git-repo-identity, .git-heading-actions, .git-repo-meta, .git-status-summary, .git-change-row, .git-tree-node, .git-commit-row, .git-branch-create, .git-section-heading, .git-branch-row, .git-remote-row, .git-remote-form, .git-conflict-heading, .git-conflict-row, .git-conflict-row > div, .git-conflict-actions, .git-commit-actions { display: flex; align-items: center; }
.git-heading { justify-content: space-between; gap: 16px; margin-bottom: 12px; padding: 12px 14px; border: 1px solid var(--line-strong); border-radius: 9px; background: var(--surface-2); }
.git-repo-identity { min-width: 0; flex: 1; gap: 11px; }
.git-repo-mark { display: grid; width: 36px; height: 36px; flex: 0 0 36px; place-items: center; border: 1px solid var(--line-strong); border-radius: 8px; background: var(--surface); color: var(--accent-strong); }
.git-repo-label { display: grid; min-width: 0; gap: 3px; }
.git-repo-label strong { overflow: hidden; color: var(--text); font-size: 13px; font-weight: 620; text-overflow: ellipsis; white-space: nowrap; }
.git-repo-location { overflow: hidden; color: var(--muted); font: 10px var(--font-mono, monospace); text-overflow: ellipsis; white-space: nowrap; }
.git-heading-actions { flex-wrap: wrap; justify-content: flex-end; gap: 6px; }
.git-primary-sync { min-width: 86px; }
.git-action-divider { width: 1px; height: 21px; margin: 0 2px; background: var(--line-strong); }
.git-remote-select { width: 132px; }
.git-repo-meta { flex-wrap: wrap; gap: 7px; margin: 0 2px 12px; color: var(--text-soft); font-size: 11px; }
.git-repo-meta > span:not(.git-branch-pill):not(.git-clean-label) { padding: 4px 8px; border: 1px solid var(--line-strong); border-radius: 5px; background: var(--surface); }
.git-branch-pill { display: inline-flex; align-items: center; gap: 4px; padding: 3px 7px; border: 1px solid #46566f; border-radius: 10px; background: #202d47; color: var(--accent-strong); }
.git-clean-label { display: inline-flex; align-items: center; gap: 3px; color: #87c7a1; }
.git-sync-hint { margin-left: auto; color: #d9ad70; font-size: 10px; }
.git-tabs { margin-top: 0; }
.git-tabs :deep(.el-tabs__item) { height: 40px; font-size: 13px; font-weight: 560; }
.git-status-summary { gap: 14px; padding: 7px 0 10px; color: var(--text-soft); font-size: 12px; }
.git-behind-label { color: #e5ae75; }
.git-status-layout { display: grid; grid-template-columns: minmax(0, 1.3fr) minmax(280px, .82fr); gap: 12px; min-height: 360px; height: min(52vh, 540px); }
.git-status-changes, .git-status-commit { display: flex; min-width: 0; min-height: 0; flex-direction: column; overflow: hidden; border: 1px solid var(--line-strong); background: var(--surface); }
.git-status-panel-heading { display: flex; flex: 0 0 auto; align-items: center; justify-content: space-between; gap: 9px; min-height: 42px; padding: 6px 10px; border-bottom: 1px solid var(--line-strong); }
.git-change-tools { display: flex; min-width: 0; align-items: center; gap: 6px; }
.git-change-tools .el-input { width: 150px; }
.git-status-panel-heading > div { display: grid; min-width: 0; gap: 2px; }
.git-status-panel-heading strong { color: var(--text); font-size: 14px; font-weight: 650; }
.git-status-panel-heading span { color: var(--muted); font-size: 12px; }
.git-status-change-scroll { flex: 1; min-height: 0; overflow: auto; }
.git-commit-editor { display: flex; flex: 1; min-height: 0; flex-direction: column; gap: 11px; padding: 13px; }
.git-commit-editor > .el-textarea { flex: 1; min-height: 96px; }
.git-commit-editor :deep(.el-textarea__inner) { height: 100%; min-height: 96px !important; resize: none; font-size: 13px; line-height: 1.55; }
.git-commit-editor .git-commit-actions { display: grid; position: sticky; bottom: 0; z-index: 2; flex: 0 0 auto; grid-template-columns: 1fr; gap: 8px; padding-top: 10px; border-top: 1px solid var(--line-strong); background: var(--surface); }
.git-commit-editor .git-commit-actions .el-button { width: 100%; min-height: 38px; margin: 0; font-size: 14px; font-weight: 600; }
.git-commit-blocker { display: flex; align-items: center; gap: 5px; margin: -2px 0 1px; padding: 5px 7px; border: 1px solid color-mix(in srgb, var(--icon-warm) 45%, var(--line)); background: color-mix(in srgb, var(--icon-warm) 7%, var(--surface)); color: #d9ad70; font-size: 10px; line-height: 1.4; }
.git-commit-blocker button { margin-left: auto; padding: 0; border: 0; background: transparent; color: var(--accent-strong); font: inherit; cursor: pointer; }
.git-commit-scope-summary { margin: 0; color: var(--text-soft); font-size: 12px; line-height: 1.5; }
.git-batch-undo { display: flex; align-items: center; gap: 7px; margin: 0 0 9px; padding: 6px 9px; border: 1px solid color-mix(in srgb, var(--accent) 45%, var(--line)); background: color-mix(in srgb, var(--accent) 8%, var(--surface)); color: var(--text-soft); font-size: 11px; }
.git-batch-undo > span { min-width: 0; flex: 1; }
.git-batch-undo button { padding: 2px 5px; border: 0; background: transparent; color: var(--accent-strong); font: inherit; cursor: pointer; }
.git-batch-toolbar { display: flex; align-items: center; gap: 6px; min-height: 34px; padding: 4px 8px; border-bottom: 1px solid var(--line-strong); background: var(--bg); }
.git-batch-toolbar > span { flex: 1; color: var(--muted); font-size: 10px; }
.git-batch-toolbar > span strong { color: var(--text); }
.git-batch-toolbar.active { background: color-mix(in srgb, var(--accent) 9%, var(--bg)); }
.git-change-group > header > .el-checkbox, .git-change-row > .el-checkbox, .git-tree-node > .el-checkbox { flex: 0 0 auto; height: auto; margin: 0; }
.git-change-row.is-batch-selected { background: color-mix(in srgb, var(--accent) 8%, var(--surface)); }
.git-commit-operation { display: flex; align-items: center; gap: 7px; padding: 6px 8px; border: 1px solid color-mix(in srgb, var(--accent) 45%, var(--line)); background: color-mix(in srgb, var(--accent) 8%, var(--surface)); color: var(--text-soft); font-size: 10px; }
.git-commit-operation-fixed { flex: 0 0 auto; border-width: 1px 0 0; border-color: var(--line-strong); }
.git-commit-operation span { min-width: 0; flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.git-commit-operation button { padding: 1px 4px; border: 0; background: transparent; color: var(--accent-strong); font: inherit; cursor: pointer; }
.git-operation-spin { animation: git-operation-spin 1s linear infinite; }
.git-conflict-commit-focus { display: flex; align-items: center; gap: 6px; padding: 7px 8px; border: 1px solid #7a5940; background: #2c241d; color: #e2bd8c; font-size: 10px; }
.git-conflict-commit-focus strong { color: #f0d1a8; font-weight: 550; }
.git-conflict-commit-focus span { color: #c3a783; }
@keyframes git-operation-spin { to { transform: rotate(360deg); } }
.git-change-group + .git-change-group { border-top: 1px solid var(--line-strong); }
.git-change-group > header { display: flex; align-items: center; gap: 7px; min-height: 31px; padding: 2px 8px; background: var(--surface-2); }
.git-change-group > header strong { font-size: 13px; }
.git-change-group > header span { color: var(--muted); font-size: 12px; }
.git-change-group > header .el-button { margin-left: auto; }
.git-conflicts { margin: 0 0 12px; border: 1px solid #7a5940; background: #2c241d; }
.git-conflict-focus-panel { box-shadow: inset 3px 0 #d0a060; }
.git-conflict-heading { gap: 9px; padding: 10px; color: #e2bd8c; }
.git-conflict-heading > div { min-width: 0; flex: 1; display: grid; gap: 2px; }
.git-conflict-heading strong { color: #f0d1a8; font-size: 13px; }
.git-conflict-navigation { display: inline-flex; gap: 1px; }
.git-conflict-heading span { color: #c3a783; font-size: 11px; }
.git-conflict-row { justify-content: space-between; gap: 12px; min-height: 42px; padding: 5px 10px; border-top: 1px solid #624a37; }
.git-conflict-row > div:first-child { min-width: 0; flex: 1; gap: 7px; color: #e0b77f; }
.git-conflict-row code { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text); font: 12px var(--font-mono, monospace); }
.git-conflict-actions { flex: 0 0 auto; gap: 2px; }
.git-view-switch { flex: 0 0 auto; }
.git-view-switch :deep(.el-radio-button__inner) { display: inline-flex; align-items: center; gap: 5px; }
.git-changes, .git-change-tree { min-height: 100%; }
.git-change-row { justify-content: space-between; gap: 12px; min-height: 47px; padding: 5px 8px; border-bottom: 1px solid var(--line-strong); }
.git-change-row .git-change-path { flex: 1; }
.git-change-code { flex: 0 0 20px; color: #d0af7d; font: 13px var(--font-mono, monospace); }
.git-change-path { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text); font: 13px var(--font-mono, monospace); }
.git-change-state { flex: 0 0 auto; color: var(--muted); font-size: 12px; }
.git-change-tree { background: transparent; color: var(--text); }
.git-change-tree :deep(.el-tree-node__content) { min-height: 34px; height: 34px; background: transparent; }
.git-change-tree :deep(.el-tree-node__content:hover), .git-change-tree :deep(.el-tree-node:focus > .el-tree-node__content) { background: #1d283d; }
.git-change-tree :deep(.el-button) { min-height: 24px; padding-top: 2px; padding-bottom: 2px; }
.git-tree-node { min-width: 0; width: 100%; gap: 6px; padding-right: 4px; color: var(--text-soft); }
.git-tree-label { min-width: 0; flex: 1; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text); font: 13px var(--font-mono, monospace); }
.git-commit-actions { align-self: stretch; flex-direction: column; justify-content: flex-end; gap: 7px; }
.git-commit-actions .el-button { width: 100%; margin-left: 0; }
.git-empty, .git-no-repository { display: grid; place-items: center; align-content: center; gap: 8px; min-height: 180px; color: var(--text-soft); font-size: 12px; }
.git-status-change-scroll > .git-empty { min-height: 100%; }
.git-no-repository { border: 1px dashed var(--line-strong); background: var(--surface); }
.git-no-repository strong { color: var(--text); font-size: 14px; }
.git-no-repository span { max-width: 760px; overflow-wrap: anywhere; text-align: center; }
.git-loading-detail { max-width: 620px; color: var(--muted); font-size: 11px; line-height: 1.55; text-align: center; }
.git-history-list { min-height: 250px; border-top: 1px solid var(--line-strong); }
.git-history-workspace { display: grid; grid-template-columns: minmax(300px, .82fr) minmax(0, 1.18fr); height: min(58vh, 590px); min-height: 360px; overflow: hidden; border: 1px solid var(--line-strong); background: var(--surface); }
.git-history-workspace .git-history-list { min-height: 0; height: 100%; overflow: auto; border: 0; border-right: 1px solid var(--line-strong); }
.git-history-detail { display: flex; min-width: 0; min-height: 0; flex-direction: column; background: var(--bg); }
.git-history-detail-heading { display: flex; align-items: flex-start; justify-content: space-between; gap: 10px; padding: 10px 12px; border-bottom: 1px solid var(--line-strong); background: var(--surface-2); }
.git-history-detail-heading > div:first-child { display: grid; min-width: 0; gap: 4px; }
.git-history-detail-heading strong { overflow: hidden; color: var(--text); font-size: 12px; text-overflow: ellipsis; white-space: nowrap; }
.git-history-detail-heading code { color: var(--accent-strong); font: 10px var(--font-mono, monospace); }
.git-history-detail-heading > div:last-child { display: flex; flex-shrink: 0; gap: 2px; }
.git-history-detail-scroll { min-height: 0; flex: 1; overflow: auto; padding: 12px; }
.git-history-author { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; color: var(--text-soft); font-size: 10px; }
.git-history-author time, .git-history-author small { color: var(--muted); font: inherit; }
.git-history-message { margin-top: 10px; padding: 10px 12px; border-left: 2px solid var(--accent); background: var(--surface-2); color: var(--text); font: 12px/1.65 var(--font-mono, monospace); white-space: pre-wrap; overflow-wrap: anywhere; }
.git-history-detail .git-commit-files { margin-top: 12px; }
.git-history-detail .git-empty { height: 100%; border: 0; }
.git-history-detail .git-empty strong { font-size: 13px; }
.git-history-detail .git-empty span { max-width: 330px; color: var(--muted); font-size: 10.5px; line-height: 1.6; text-align: center; }
.git-history-toolbar { display: grid; grid-template-columns: minmax(100px, .7fr) minmax(140px, 1fr) auto auto; gap: 6px; padding: 8px 0; }
.git-history-filters { display: grid; grid-template-columns: 1.2fr 1fr 1fr auto; gap: 6px; padding: 0 0 8px; }
.git-history-more { display: grid; place-items: center; padding: 12px; }
.git-commit-row { gap: 10px; min-height: 63px; padding: 8px 9px; border-bottom: 1px solid var(--line-strong); color: var(--muted); cursor: pointer; }
.git-commit-row:hover { background: #1d283d; }
.git-commit-row.active { background: color-mix(in srgb, var(--accent) 13%, var(--surface)); box-shadow: inset 2px 0 var(--accent); }
.git-commit-main, .git-branch-main, .git-remote-row > div { min-width: 0; flex: 1; display: grid; gap: 4px; }
.git-commit-main strong, .git-branch-main strong, .git-remote-row strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text); font-size: 13px; }
.git-commit-main span, .git-branch-main span, .git-remote-row span { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--muted); font-size: 11px; }
.git-branch-main .git-upstream { color: var(--accent-strong); }
.git-commit-row code, .git-commit-hash { color: var(--accent-strong); font: 11px var(--font-mono, monospace); }
.git-commit-detail-heading { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.git-commit-metadata { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; margin-top: 10px; }
.git-commit-metadata > div { display: grid; gap: 3px; min-width: 0; padding: 8px 10px; border: 1px solid var(--line-strong); background: var(--surface-2); }
.git-commit-metadata span, .git-commit-metadata small { color: var(--muted); font-size: 10px; }
.git-commit-metadata strong { overflow: hidden; color: var(--text); font: 11px var(--font-mono, monospace); text-overflow: ellipsis; white-space: nowrap; }
.git-commit-files { margin-top: 12px; border: 1px solid var(--line-strong); }
.git-commit-files > header { display: flex; gap: 7px; padding: 8px 10px; background: var(--surface-2); }
.git-commit-files > header span { color: var(--muted); }
.git-commit-files > div { display: flex; align-items: center; gap: 8px; min-height: 32px; padding: 4px 9px; border-top: 1px solid var(--line-strong); }
.git-commit-files code { flex: 0 0 20px; color: #d0af7d; }
.git-commit-files button { min-width: 0; flex: 1; overflow: hidden; padding: 0; border: 0; background: transparent; color: var(--text); font: 11px var(--font-mono, monospace); text-align: left; text-overflow: ellipsis; white-space: nowrap; }
.git-task-history-heading { display: flex; align-items: flex-start; gap: 12px; margin-bottom: 10px; padding: 9px 11px; border: 1px solid var(--line-strong); background: var(--surface-2); }
.git-task-history-heading > div { display: grid; min-width: 0; flex: 1; gap: 3px; }
.git-task-history-heading strong { color: var(--text); font-size: 12px; }
.git-task-history-heading span { color: var(--muted); font-size: 10px; }
.git-task-history-filters { display: grid; grid-template-columns: minmax(130px, 1fr) minmax(140px, 1fr) auto; gap: 6px; margin-bottom: 10px; }
.git-task-history-list { max-height: min(62vh, 620px); min-height: 220px; overflow: auto; border: 1px solid var(--line-strong); }
.git-task-row { display: flex; align-items: center; gap: 10px; min-height: 62px; padding: 8px 10px; border-bottom: 1px solid var(--line-strong); }
.git-task-row:last-child { border-bottom: 0; }
.git-task-row-main { display: grid; min-width: 0; flex: 1; gap: 3px; }
.git-task-row-main strong { color: var(--text); font-size: 12px; }
.git-task-row-main span { color: var(--accent-strong); font-size: 11px; }
.git-task-title { display: flex; align-items: center; gap: 8px; }
.git-task-row[data-status="failed"] .git-task-row-main span, .git-task-row[data-status="unknown"] .git-task-row-main span { color: #e6aaa4; }
.git-task-row-main small { overflow: hidden; color: var(--muted); font-size: 10px; text-overflow: ellipsis; white-space: nowrap; }
.git-task-timeline { display: flex; flex-wrap: wrap; align-items: center; gap: 3px 10px; color: var(--muted); font-size: 10px; }
.git-task-timeline time { color: var(--text-soft); font: inherit; }
.git-task-timeline strong { color: var(--text-soft); font-weight: 500; }
.git-task-recommendation { margin: 3px 0 0; color: #e2bd8c; font-size: 10px; line-height: 1.5; }
.git-task-verification { display: grid; gap: 8px; margin-top: 10px; padding: 10px; border: 1px solid var(--line-strong); background: var(--surface-2); }
.git-task-verification header { display: flex; align-items: center; justify-content: space-between; gap: 10px; }
.git-task-verification header button { border: 0; background: transparent; color: var(--accent-strong); cursor: pointer; }
.git-task-verification dl { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 6px; margin: 0; }
.git-task-verification dl > div { min-width: 0; padding: 7px; border: 1px solid var(--line-strong); background: var(--surface); }
.git-task-verification dt { color: var(--muted); font-size: 10px; }
.git-task-verification dd { margin: 2px 0 0; overflow: hidden; color: var(--text); font: 11px var(--font-mono, monospace); text-overflow: ellipsis; white-space: nowrap; }
.git-task-verification pre { max-height: 180px; margin: 0; overflow: auto; padding: 8px; background: var(--field-bg); color: var(--text); font: 10px/1.5 var(--font-mono, monospace); white-space: pre-wrap; }
.git-task-verification p { margin: 0; color: var(--muted); font-size: 10px; line-height: 1.5; }
.git-task-unknown { display: flex; align-items: center; justify-content: space-between; gap: 10px; }
.git-branch-create, .git-remote-form { gap: 8px; margin: 7px 0 15px; }
.git-branch-create { flex-wrap: wrap; }
.git-branch-create-source { flex: 1 1 100%; color: var(--muted); font-size: 10px; }
.git-branch-create-source strong { color: var(--text); font-family: var(--font-mono, monospace); font-weight: 500; }
.git-branch-filter { display: flex; align-items: center; gap: 9px; margin: 0 0 8px; }
.git-branch-filter .el-input { max-width: 360px; }
.git-branch-filter span { color: var(--muted); font-size: 10px; }
.git-branch-group { border-top: 1px solid var(--line); }
.git-branch-group > header { display: flex; justify-content: space-between; gap: 9px; padding: 7px 8px 4px; color: var(--muted); font-size: 10px; }
.git-branch-group > header strong { font-weight: 500; }
.git-branch-group[data-branch-group="recent"] { border-top-color: color-mix(in srgb, var(--accent) 55%, var(--line)); }
.git-branch-row.is-current-branch { background: color-mix(in srgb, var(--accent) 5%, transparent); }
.git-branch-main em { margin-left: 6px; padding: 1px 4px; border: 1px solid color-mix(in srgb, var(--accent) 45%, var(--line)); border-radius: 3px; color: var(--accent-strong); font: 9px var(--font-ui, sans-serif); font-style: normal; }
.git-branch-divergence { color: #d7ad69 !important; }
.git-branch-more { padding: 3px !important; }
.git-branch-create .el-input { max-width: 360px; }
.git-branch-workspace { display: grid; grid-template-columns: minmax(0, 1.35fr) minmax(290px, .65fr); gap: 12px; min-height: 390px; }
.git-branch-column, .git-remote-column { min-width: 0; min-height: 0; border: 1px solid var(--line-strong); background: var(--surface); }
.git-branch-column { display: flex; flex-direction: column; overflow: auto; padding: 0 10px 10px; }
.git-remote-column { overflow: auto; }
.git-remote-column > header { display: flex; align-items: center; justify-content: space-between; gap: 8px; position: sticky; z-index: 2; top: 0; min-height: 38px; padding: 7px 10px; border-bottom: 1px solid var(--line-strong); background: var(--surface-2); }
.git-remote-column > header strong { font-size: 12px; }
.git-remote-column > header span { color: var(--muted); font-size: 10px; }
.git-remote-column .git-remote-row { padding: 8px 10px; }
.git-remote-column .git-remote-form { display: grid; grid-template-columns: 1fr; padding: 10px; border-top: 1px solid var(--line-strong); }
.git-remote-column .git-remote-form .el-input:first-child, .git-remote-column .git-remote-form .el-input:nth-child(2) { width: 100%; }
.git-section { margin-top: 14px; border-top: 1px solid var(--line-strong); }
.git-section-heading { justify-content: space-between; padding: 11px 8px 7px; color: var(--text); font-size: 13px; }
.git-section-heading span { color: var(--muted); font-size: 11px; }
.git-branch-row, .git-remote-row { gap: 9px; min-height: 53px; padding: 6px 8px; border-bottom: 1px solid var(--line-strong); color: var(--muted); }
.git-branch-row { position: relative; transition: background-color .12s ease; }
.git-branch-row:hover { background: color-mix(in srgb, var(--surface-2) 82%, transparent); }
.git-branch-row::before { content: ""; position: absolute; inset: 5px auto 5px 0; width: 2px; border-radius: 1px; background: transparent; }
.git-branch-row:has(.git-current-label)::before { background: var(--accent); }
.git-branch-row .git-branch-main { gap: 3px; }
.git-branch-row .git-branch-main strong { font-family: var(--font-mono, monospace); font-size: 12px; }
.git-branch-create { position: sticky; z-index: 1; top: 0; padding: 4px 0 10px; background: var(--surface-2); }
.git-branch-create .el-input__inner { font-family: var(--font-mono, monospace); }
.git-current-label { flex: 0 0 auto; color: #87c7a1; font-size: 11px; }
.git-remote-row > div { gap: 3px; }
.git-remote-form .el-input:first-child { flex: 0 0 150px; }
.git-remote-form .el-input:nth-child(2) { flex: 1; }
.git-danger:not(:disabled) { color: #d98781; }
.git-danger:not(:disabled):hover { color: #ef8e86; }
.git-subempty { padding: 10px 8px; color: var(--muted); font-size: 12px; }
.git-error { display: grid; gap: 3px; margin-top: 10px; padding: 9px 11px; border: 1px solid #784b47; background: #321f1e; color: #e6aaa4; font-size: 12px; }
.git-error strong { color: #f1c0ba; }
.git-commit-detail :deep(.el-dialog__body) { padding-top: 4px; }
.git-commit-detail pre { max-height: 65vh; min-height: 220px; margin: 10px 0 0; overflow: auto; padding: 14px; background: var(--field-bg); color: var(--text); font: 12px/1.55 var(--font-mono, monospace); white-space: pre-wrap; word-break: break-word; }
.git-conflict-analysis-path { overflow-wrap: anywhere; color: var(--accent-strong); font: 12px var(--font-mono, monospace); }
.git-conflict-analysis pre { min-height: 260px; max-height: 62vh; overflow: auto; margin: 10px 0 0; padding: 14px; border: 1px solid var(--line-strong); background: var(--field-bg); color: var(--text); font: 13px/1.65 var(--font-mono, monospace); white-space: pre-wrap; overflow-wrap: anywhere; }
@media (max-width: 720px) {
  .git-heading { align-items: stretch; flex-direction: column; padding: 12px; }
  .git-heading-actions { justify-content: flex-start; }
  .git-repo-identity { width: 100%; }
  .git-heading-actions > .el-button { flex: 1 1 auto; }
  .git-remote-select { width: min(180px, 100%); }
  .git-status-layout { grid-template-columns: minmax(0, 1fr); height: auto; }
  .git-commit-metadata { grid-template-columns: 1fr; }
  .git-status-changes { min-height: 220px; max-height: 45vh; }
  .git-status-commit { min-height: 300px; }
  .git-view-switch { align-self: flex-start; }
  .git-change-tools { flex-wrap: wrap; justify-content: flex-end; }
  .git-change-tools .el-input { width: 120px; }
  .git-history-toolbar, .git-history-filters { grid-template-columns: 1fr 1fr; }
  .git-history-workspace { grid-template-columns: minmax(0, 1fr); height: auto; min-height: 500px; }
  .git-history-workspace .git-history-list { min-height: 220px; max-height: 38vh; border-right: 0; border-bottom: 1px solid var(--line-strong); }
  .git-history-detail { min-height: 300px; }
  .git-history-detail-heading { flex-direction: column; }
  .git-branch-workspace { grid-template-columns: minmax(0, 1fr); }
  .git-remote-column { min-height: 250px; }
  .git-task-history-filters, .git-task-verification dl { grid-template-columns: 1fr; }
  .git-conflict-heading, .git-conflict-row { align-items: stretch; flex-direction: column; }
  .git-conflict-actions { flex-wrap: wrap; }
  .git-remote-form { flex-wrap: wrap; }
  .git-remote-form .el-input:first-child, .git-remote-form .el-input:nth-child(2) { flex: 1 1 100%; }
  .git-change-row .git-change-state, .git-tree-node .git-change-state { display: none; }
  .git-branch-row { align-items: flex-start; flex-wrap: wrap; }
  .git-branch-row .git-branch-main { flex: 1 1 calc(100% - 32px); }
  .git-branch-row > .el-button, .git-branch-row > .el-dropdown { margin-left: 25px; }
}
</style>
