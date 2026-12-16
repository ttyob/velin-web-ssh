<script setup lang="ts">
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { ArrowLeft, ArrowRight, Check, ChevronDown, ChevronRight, ChevronsDownUp, CircleAlert, CirclePlus, CloudDownload, CodeXml, Columns2, Copy, Database, ExternalLink, Eye, EyeOff, File, FileDiff, Files, FolderOpen, FolderTree, GitBranch, GitCommitHorizontal, GitMerge, GitPullRequest, Hammer, History, ListTree, Maximize2, Minimize2, Pin, PinOff, RefreshCw, Save, Search, Settings2, Sparkles, TerminalSquare, Trash2, Upload, WandSparkles, X } from "@lucide/vue";
import FloatingTerminalPanel from "./FloatingTerminalPanel.vue";
import type { FloatingPanelBounds } from "../floatingPanel";
import OperationFeedback from "./OperationFeedback.vue";
import { contextMenuKey, contextMenuPosition } from "../contextMenu";
import EditorStatusControls from "./EditorStatusControls.vue";
import { gitTaskFailureDetail, gitTaskMayChangeWorktree, operationLabel } from "../operationFeedback";
import { detectIndent, loadEditorSettings, saveEditorSettings, withLineEnding, type EditorIndent, type EditorSettings } from "../editorPreferences";
import { editorShortcutAction, editorShortcutChordAction, editorShortcutPrefix, shortcutFor } from "../editorKeymap";
import { isNetworkFailure, nextRefreshDelay, refreshStatusLabel } from "../editorRefresh";
import { addWorkspaceFileIndex, loadWorkspaceFileIndex, markWorkspaceFileIndexStale } from "../workspaceStorage";
import { codeLanguageId, type CodeLanguageId } from "../codeLanguageDetection";
import { diagnosticCoverage } from "../codeDiagnostics";
import type { ProjectSearchHighlight } from "../projectSearch";
import CodeProjectSearch from "./CodeProjectSearch.vue";
import { useAuthStore } from "../stores/auth";
import { loadWorkspaceState, saveWorkspaceState, workspaceStateKey, type WorkspaceDocumentState } from "../codeWorkspaceState";
import { replaceCodeHunk, type CodeHunk } from "../codeHunks";
import { api, ApiError } from "../api";
import { createRemoteFiles, fileName, isRemoteFileMissing, joinRemotePath, relativeRemotePath, withinRemotePath, type RemoteFileEntry } from "../remoteFiles";
import { createRemoteGit, shellQuote, type GitTask } from "../remoteGit";
import { gitChangePaths, gitRemoteBranchParts, hasUnstagedChanges, isStaged, type GitBranch as GitBranchInfo, type GitChange, type GitRemote, type GitStatus } from "../git";
import { readRecentBranches, rememberRecentBranch, writeRecentBranches } from "../recentBranches";
import type { GitBranchMergePreview, GitBranchOverview } from "../remoteGit";
import { codeLanguage } from "../codeLanguages";
import type { Host } from "../types";
import RemoteCodeEditor from "./RemoteCodeEditor.vue";
import CodeDiffDialog from "./CodeDiffDialog.vue";
import { canLoadDiff, emptyDiffFile, needsDiffPreview, type DiffFilePreview } from "../codeDiff";
import RemoteFileTree, { type FileMutation } from "./RemoteFileTree.vue";
import FileTypeIcon from "./FileTypeIcon.vue";
import CodeGitChanges from "./CodeGitChanges.vue";
import GitAIStatus from "./GitAIStatus.vue";
import type { GitCommitMetrics } from "../gitAI";
import { currentSymbolAt, extractCodeSymbols, type CodeSymbol } from "../codeOutline";
import { rankQuickOpen } from "../codeQuickOpen";
import { formatCode, formatterAvailable, formatterState } from "../codeFormatter";
import { listWorkspaceDrafts, saveWorkspaceDrafts, addWorkspaceSnapshot, clearWorkspaceSnapshots, workspaceStorageUsage, type StoredWorkspaceDraft, type WorkspaceStorageUsage } from "../workspaceStorage";
import CodeOutline from "./CodeOutline.vue";
import EditorPreferencesPopover from "./EditorPreferencesPopover.vue";
import CodeFormatPreviewDialog from "./CodeFormatPreviewDialog.vue";
import CodeHistoryDialog from "./CodeHistoryDialog.vue";
import CodeGitTraceDialog from "./CodeGitTraceDialog.vue";
import CodeMergeBranchDialog from "./CodeMergeBranchDialog.vue";
import CodeBuildPanel from "./CodeBuildPanel.vue";
import CodeBranchMergePreviewDialog from "./CodeBranchMergePreviewDialog.vue";
import CommandPalette, { type PaletteItem } from "./CommandPalette.vue";
import { useDialogFocusTrap } from "../composables/useDialogFocusTrap";
import CodeProblems from "./CodeProblems.vue";
import CodeReferences, { type ReferenceMatch } from "./CodeReferences.vue";
import MarkdownPreview from "./MarkdownPreview.vue";
import MarkdownSplitResizer from "./MarkdownSplitResizer.vue";
import { problemFromOffset, sortProblems, type CodeProblem, type ProblemSeverity, type ProblemSource } from "../codeProblems";
import { bestDefinition, importAtOffset, resolveImportCandidates, validSymbolWord } from "../codeNavigation";
import { flushNativeEditorStorage } from '../nativeEditorStorage';
import { hostHasSavedAuth } from "../hostAuth";

const GitDialog = defineAsyncComponent(() => import("./GitDialog.vue"));
const CodeFileAnalysis = defineAsyncComponent(() => import("./CodeFileAnalysis.vue"));
const props = defineProps<{ host: Host; sessionId: string; rootPath: string; visible: boolean; locked?: boolean; initialPath?: string; focusMode?: boolean; databaseEnabled?: boolean }>();
const { host, sessionId } = props;
const emit = defineEmits<{ 'editor-state': [value: { status: string; dirty: boolean; saving: boolean; path: string }]; dirty: [value: boolean]; terminal: []; files: [path: string]; database: [hostID: string]; dock: [target: HTMLElement | undefined, resizing: boolean]; "focus-mode": [value: boolean] }>();
const stateKey = workspaceStateKey(useAuthStore().user?.id || "local", props.host.id, props.rootPath);
const remembered = loadWorkspaceState(stateKey);
const restoring = ref(true), storageError = ref("");
const projectSearch = ref<InstanceType<typeof CodeProjectSearch>>();
const terminalOpen = ref(Boolean(remembered.terminalOpen));
const terminalResizing = ref(false);
const terminalBounds = ref<FloatingPanelBounds>(remembered.terminalBounds || { width: 640, height: 300, right: 12, bottom: 12 });
const dockElement = ref<HTMLElement>();
let persistenceTimer: number | undefined;
let autoRefreshTimer: number | undefined;
let shortcutChordTimer: number | undefined;
let shortcutChordPrefix = '';
let online = navigator.onLine;
let refreshFailures = 0, lastEditorActivityAt = Date.now();
const refreshNotice = ref("");
const workspaceElement = ref<HTMLElement>();
const keyboardInset = ref(0);
const files = createRemoteFiles(props.host.id, props.sessionId);
const git = createRemoteGit(props.host.id);
type FileDocument = { id: string; kind: "file"; path: string; content: string; saved: string; version: string; statVersion?: string; loading: boolean; saving: boolean; error: string; saveError?: string; metadataWarning?: string; savedAt?: number; language?: CodeLanguageId; indent?: EditorIndent; conflict: boolean; remoteChanged: boolean; remoteMissing: boolean; readOnly?: boolean; line: number; column: number; scroll: number; symbols: CodeSymbol[]; markdownPreview?: boolean; recovery?: WorkspaceDocumentState };
type DiffDocument = { id: string; kind: "diff"; path: string; left: string; right: string; leftLabel: string; rightLabel: string; loading: boolean; error: string; preview?: DiffFilePreview; largeAccepted?: boolean; leftExists?: boolean; rightExists?: boolean; version?: string; group?: "staged" | "worktree" | "changes"; change?: GitChange };
type ProjectSymbolResult = CodeSymbol & { path: string };
type Document = FileDocument;
const documents = ref<Document[]>([]);
let documentSequence = 0;
const activeID = ref("");
const activeDocument = computed(() => documents.value.find(doc => doc.id === activeID.value));
const markdownDocument = computed(() => activeDocument.value && (activeDocument.value.language || codeLanguageId(activeDocument.value.path)) === 'markdown');
const markdownSplitVisible = computed(() => Boolean(markdownDocument.value && activeDocument.value?.kind === 'file' && activeDocument.value.markdownPreview));
const markdownEditorRatio = ref(.5);
const currentSymbol = computed(() => activeDocument.value ? currentSymbolAt(activeDocument.value.symbols, activeDocument.value.line) : undefined);
const renderedDocumentIDs = ref<string[]>([]);
const recentlyClosed = ref<Array<{ path: string; line: number; column: number }>>([]);
const pinnedDocuments = ref<string[]>([]);
const tabMenu = ref<{ doc: Document; x: number; y: number }>();
const tabMenuElement = ref<HTMLElement>();
function closeTabMenu() { tabMenu.value = undefined; }
function tabMenuKey(event: KeyboardEvent) { contextMenuKey(event, tabMenuElement.value, closeTabMenu); }
const navigationHistory = ref<Array<{ path: string; line: number; column: number }>>([]);
const navigationIndex = ref(-1);
let navigatingHistory = false;
const canNavigateBack = computed(() => navigationIndex.value > 0);
const canNavigateForward = computed(() => navigationIndex.value >= 0 && navigationIndex.value < navigationHistory.value.length - 1);
const editorSettings = ref<EditorSettings>(loadEditorSettings());
const editorUsage = ref<WorkspaceStorageUsage>();
const commandPaletteOpen = ref(false);
const indexProgress = ref({ directories: 0, files: 0, mode: "", ignored: ".git、node_modules、build、dist、缓存目录" });
const historyOpen = ref(false);
const gitTraceOpen = ref(false);
const formatOpen = ref(false), formatBusy = ref(false), formatBefore = ref(''), formatAfter = ref('');
const formatContext = ref<{ documentID: string; path: string; version: string; originalContent: string; from: number; to: number; selected: string; formatterName: string; parser?: string; scope: 'selection' | 'file' }>();
const autoSaveTimers = new Map<string, number>();
const activeSaves = new Map<string, Promise<boolean>>();
let projectSymbolResult: ProjectSymbolResult[] | undefined;
let projectSymbolVersion = '';
const analysisOpen = ref(false), analysisID = ref("");
const analysisDocument = computed(() => documents.value.find(doc => doc.id === analysisID.value));
function analyzeFile(doc: FileDocument) { analysisID.value = doc.id; analysisOpen.value = true; analysisProblems.value = { ...analysisProblems.value, [doc.path]: [] }; }
function receiveAnalysis(doc: FileDocument, content: string, diagnostics: Array<{ line: number; severity: ProblemSeverity; message: string; suggestion: string }>, summary: string) {
  if (doc.content !== content) return;
  const items = diagnostics.map((item, index): CodeProblem => ({ id: `analysis:${doc.id}:${index}`, path: doc.path, line: Math.max(1, item.line), column: 1, severity: item.severity, source: 'AI 分析', message: item.suggestion ? `${item.message}；建议：${item.suggestion}` : item.message }));
  if (!items.length && summary) items.push({ id: `analysis-summary:${doc.id}`, path: doc.path, line: 1, column: 1, severity: 'info', source: 'AI 分析', message: summary });
  analysisProblems.value = { ...analysisProblems.value, [doc.path]: items };
}
function locateAnalysis(line: number, content: string) {
  const doc = analysisDocument.value;
  if (!doc || doc.content !== content) { ElMessage.warning("文件已变化，请重新分析"); return; }
  analysisOpen.value = false; activateDocument(doc);
  nextTick(() => editorRefs.get(doc.id)?.goTo(line));
}
const recoveryDocuments = computed(() => documents.value.filter(doc => doc.recovery?.draft !== undefined));
const dirtyDocuments = computed(() => documents.value.filter((doc): doc is FileDocument => doc.kind === "file" && doc.content !== doc.saved));
const panel = ref<"files" | "search" | "git" | "build" | "outline" | "problems" | "references">(["files", "search", "git", "build", "outline", "problems", "references"].includes(remembered.panel || "") ? remembered.panel! : "files");
const panelOpen = ref(remembered.panelOpen !== false);
const fileTree = ref<InstanceType<typeof RemoteFileTree>>();
const buildPanel = ref<InstanceType<typeof CodeBuildPanel>>();
const fileMutationBusy = ref(false);
const treeLoading = ref(false);
const expandedPaths = ref<string[]>(Array.isArray(remembered.expanded) ? remembered.expanded : []);
const treeFilter = ref("");
const rootName = computed(() => fileName(props.rootPath) || "/");
const gitStatus = ref<GitStatus>();
const repository = ref("");
const gitLoading = ref(false);
const gitError = ref("");
const gitBusy = ref("");
const gitProgress = ref(""), gitOperationError = ref("");
let pendingGitConflict: GitChange | undefined;
const fileSaveStatus = computed(() => { const doc = activeDocument.value; if (!doc) return ""; return doc.loading ? "读取中…" : doc.saving ? "保存中…" : doc.remoteMissing ? "远程已删除" : doc.conflict || doc.remoteChanged ? "远程已更新" : doc.saveError ? "保存失败" : doc.readOnly ? "只读预览" : isDirty(doc) ? "未保存" : doc.savedAt ? "已保存" : ""; });
const failedSaveCount = computed(() => documents.value.filter(doc => doc.kind === 'file' && Boolean(doc.saveError || doc.conflict || doc.remoteMissing)).length);
const remoteCheckLabel = ref('');
const reportedProblems = ref<CodeProblem[]>([]);
const editorProblems = ref<Record<string, CodeProblem[]>>({});
const analysisProblems = ref<Record<string, CodeProblem[]>>({});
const referenceWord = ref('');
const referenceItems = ref<ReferenceMatch[]>([]);
const referencesLoading = ref(false), referencesError = ref(''), referencesPartial = ref(false);
let referenceController: AbortController | undefined;
const renderedProblems = computed(() => problems.value.slice(0, 1000));
const activeDiagnosticCoverage = computed(() => activeDocument.value && activeDocument.value.kind === 'file' ? diagnosticCoverage(activeDocument.value.language || codeLanguageId(activeDocument.value.path), activeDocument.value.path) : undefined);
const editorAppearanceStyle = computed<Record<string, string>>(() => ({
  '--code-tree-font-size': `${editorSettings.value.treeFontSize}px`,
  '--code-tree-text': editorSettings.value.treeTextColor || 'var(--code-tree-theme-text, var(--text-soft, var(--text)))',
  '--code-tree-active-bg': editorSettings.value.treeActiveColor || 'var(--code-tree-theme-active-bg, var(--surface-2))',
}));
async function findReferences(word = referenceWord.value) {
  const doc = activeDocument.value;
  if (!doc || !validSymbolWord(word)) { ElMessage.info('请将光标放在函数、类或变量名上'); return; }
  referenceController?.abort();
  referenceController = new AbortController();
  const signal = referenceController.signal, requestWord = word;
  referenceWord.value = word; referenceItems.value = []; referencesError.value = ''; referencesPartial.value = false; referencesLoading.value = true;
  panel.value = 'references'; panelOpen.value = true;
  try {
    const result = await api<{ matches: ReferenceMatch[]; files: number; skipped: number; limited: boolean }>(`/api/sftp/${encodeURIComponent(host.id)}/search?session=${encodeURIComponent(sessionId)}`, { method: 'POST', body: JSON.stringify({ root: props.rootPath, query: requestWord, regex: false, caseSensitive: true }), signal });
    if (signal.aborted || referenceWord.value !== requestWord) return;
    referenceItems.value = result.matches.filter(item => item.text.slice(item.start, item.end) === requestWord);
    referencesPartial.value = result.limited;
  } catch (error) { if (!signal.aborted) referencesError.value = message(error); }
  finally { if (!signal.aborted) referencesLoading.value = false; }
}
function openReference(item: ReferenceMatch) { void openFile(item.path, undefined, { line: item.line, column: item.column }); }
function closeReferences() { referenceWord.value = ''; referenceItems.value = []; panel.value = 'outline'; }
async function navigateSymbol(action: 'definition' | 'references', word: string) {
  if (!validSymbolWord(word) || !activeDocument.value) return;
  if (action === 'references') { void findReferences(word); return; }
  if (!projectSymbols.value.length) await loadProjectSymbols();
  const target = bestDefinition(word, activeDocument.value.path, activeDocument.value.symbols, projectSymbols.value);
  if (!target) { ElMessage.info(`没有找到“${word}”的定义`); return; }
  await openFile(target.path, undefined, { line: target.line, column: target.column });
}
async function openImportAtCursor() {
  const doc = activeDocument.value;
  if (!doc) return;
  const specifier = importAtOffset(doc.content, doc.language || codeLanguageId(doc.path), doc.path, editorRefs.get(doc.id)?.cursorOffset() || 0);
  if (!specifier) { ElMessage.info('请将光标放在可解析的导入路径上'); return; }
  if (!indexDone.value || !indexedFiles.value.length) await indexFiles();
  const candidates = resolveImportCandidates(props.rootPath, doc.path, specifier.specifier, indexedFiles.value);
  if (!candidates.length) { ElMessage.info(`未找到“${specifier.specifier}”对应的项目文件`); return; }
  if (candidates.length === 1) { await openFile(candidates[0]!); return; }
  panel.value = 'files'; panelOpen.value = true;
  await fileTree.value?.reveal(candidates[0]!);
  ElMessage.info(`找到 ${candidates.length} 个候选文件，已定位到第一个`);
}
const documentProblems = computed<CodeProblem[]>(() => documents.value.flatMap((doc): CodeProblem[] => {
  if (doc.kind !== 'file') return [];
  const items: CodeProblem[] = [];
  if (doc.error) items.push({ id: `read:${doc.id}`, path: doc.path, line: 1, column: 1, severity: 'error', source: '读取', message: doc.error });
  if (doc.saveError) items.push({ id: `save:${doc.id}`, path: doc.path, line: doc.line, column: doc.column, severity: 'error', source: '保存', message: doc.saveError });
  if (doc.remoteMissing) items.push({ id: `missing:${doc.id}`, path: doc.path, line: doc.line, column: doc.column, severity: 'error', source: '远程文件', message: '远程文件已删除；编辑器中的修改仍保留，可恢复快照或另存新文件。' });
  if (doc.conflict || doc.remoteChanged) items.push({ id: `conflict:${doc.id}`, path: doc.path, line: doc.line, column: doc.column, severity: 'warning', source: '保存', message: doc.conflict ? '远程版本已变化，保存被阻止；请比较或采用远程版本。' : '远程文件已在编辑期间更新，保存时会再次校验版本。' });
  if (doc.metadataWarning) items.push({ id: `metadata:${doc.id}`, path: doc.path, line: 1, column: 1, severity: 'warning', source: '保存', message: doc.metadataWarning });
  return items;
}));
const gitProblems = computed<CodeProblem[]>(() => {
  const items: CodeProblem[] = conflicts.value.map((change, index) => ({ id: `git-conflict:${change.path}:${index}`, path: joinRemotePath(repository.value, change.path), line: 1, column: 1, severity: 'warning', source: 'Git', message: '文件存在合并冲突，需要在 Git 管理器中逐块或整文件处理。' }));
  if (gitError.value) items.push({ id: 'git-status', path: repository.value || props.rootPath, line: 1, column: 1, severity: 'error', source: 'Git', message: gitError.value });
  return items;
});
const problems = computed(() => sortProblems([
  ...Object.values(editorProblems.value).flat(),
  ...Object.values(analysisProblems.value).flat(),
  ...reportedProblems.value,
  ...documentProblems.value,
  ...gitProblems.value,
]));
const problemCounts = computed(() => problems.value.reduce((result, problem) => { result[problem.severity]++; return result; }, { error: 0, warning: 0, info: 0 }));
function replaceReportedProblems(match: (problem: CodeProblem) => boolean, additions: CodeProblem[] = []) {
  reportedProblems.value = [...reportedProblems.value.filter(problem => !match(problem)), ...additions];
}
function reportProblem(source: ProblemSource, path: string, message: string, severity: ProblemSeverity = 'error', line = 1, column = 1, id = `${source}:${path}`) {
  replaceReportedProblems(problem => problem.id === id, [{ id, path, line, column, severity, source, message }]);
}
function clearReportedSource(path: string, ...sources: ProblemSource[]) {
  replaceReportedProblems(problem => problem.path === path && sources.includes(problem.source));
}
function clearFileProblems(path: string) {
  editorProblems.value = { ...editorProblems.value, [path]: [] };
  analysisProblems.value = { ...analysisProblems.value, [path]: [] };
  replaceReportedProblems(problem => problem.path === path);
}
function editorDiagnosticsChanged(doc: FileDocument, diagnostics: import('../codeDiagnostics').EditorDiagnostic[]) {
  editorProblems.value = { ...editorProblems.value, [doc.path]: diagnostics.map((item, index) => problemFromOffset(doc.content, doc.path, item.from, item.severity, item.message, item.source === 'JSON' ? 'JSON' : '语法', `editor:${doc.id}:${item.from}:${item.source}:${index}`, item.to)) };
}
function openProblem(problem: CodeProblem) {
  panelOpen.value = true;
  if (problem.source === 'Git' && /合并冲突/.test(problem.message)) {
    const relative = relativeRemotePath(repository.value, problem.path);
    const change = conflicts.value.find(item => item.path === relative);
    void openGitManager('status', change);
    return;
  }
  if (problem.from !== undefined) {
    const restorePanel = panel.value, restoreOpen = panelOpen.value;
    void openFile(problem.path, undefined, { line: problem.line, column: problem.column }).then(() => {
      panel.value = restorePanel; panelOpen.value = restoreOpen;
      nextTick(() => editorRefs.get(activeID.value)?.goToOffset(problem.from!, problem.to));
    });
    return;
  }
  void openFile(problem.path, undefined, { line: problem.line, column: problem.column });
}
const aiCommitLoading = ref(false);
const aiCommitMetrics = ref<GitCommitMetrics>();
let aiCommitController: AbortController | undefined;
onBeforeUnmount(() => aiCommitController?.abort());
const gitChangeView = ref<"list" | "tree">(remembered.gitView === "tree" ? "tree" : "list");
const commitMessage = ref(remembered.commitMessage || "");
const commitScope = ref<'all' | 'staged'>('staged');
type CommitAction = "commit" | "push" | "sync";
const commitActionKey = "velin-commit-action:" + (useAuthStore().user?.id || "local") + ":" + props.host.id;
function loadCommitAction(): CommitAction | "" {
  try { const value = localStorage.getItem(commitActionKey); return value === "commit" || value === "push" || value === "sync" ? value : ""; }
  catch { return ""; }
}
const commitActionOverride = ref<CommitAction | "">(loadCommitAction());
// Branches without an upstream default to "commit and publish" so the first push
// never fails with Git's "no upstream branch" hint.
const commitPrimaryAction = computed<CommitAction>(() => commitActionOverride.value || (gitStatus.value && !gitStatus.value.tracking && gitStatus.value.branch && gitStatus.value.branch !== "HEAD" ? "push" : "commit"));
function setCommitPrimaryAction(action: CommitAction) {
  commitActionOverride.value = action;
  try { localStorage.setItem(commitActionKey, action); } catch { /* Optional preference. */ }
}
const gitRepositoryOpen = ref(true);
const commitDropdown = ref<{ handleClose: () => void }>();
const branchPopoverOpen = ref(false), branchLoading = ref(false), branchFetching = ref(false), branchesLoaded = ref(false), branchError = ref("");
const branchFilter = ref("");
const recentWorkspaceBranches = ref<string[]>([]);
let recentWorkspaceRepository = "", lastRecordedWorkspaceBranch = "";
const branchMenu = ref<{ item: GitBranchInfo; x: number; y: number }>(), branchMenuElement = ref<HTMLElement>();
function closeBranchMenu() { branchMenu.value = undefined; }
function branchMenuKey(event: KeyboardEvent) { contextMenuKey(event, branchMenuElement.value, closeBranchMenu); }
const workspaceBranches = ref<GitBranchInfo[]>([]);
const workspaceRemotes = ref<GitRemote[]>([]);
const workspaceBranchOverview = ref<GitBranchOverview>();
const localBranches = computed(() => workspaceBranches.value.filter(item => !item.remote));
const remoteBranches = computed(() => workspaceBranches.value.filter(item => item.remote));
const normalizedBranchFilter = computed(() => branchFilter.value.trim().toLowerCase());
const recentWorkspaceBranchNames = computed(() => new Set(recentWorkspaceBranches.value));
const filteredLocalBranches = computed(() => {
  const items = normalizedBranchFilter.value
    ? localBranches.value.filter(item => item.current || item.name.toLowerCase().includes(normalizedBranchFilter.value))
    : localBranches.value;
  const order = new Map(recentWorkspaceBranches.value.map((name, index) => [name, index]));
  return [...items].sort((left, right) => { if (left.current !== right.current) return left.current ? -1 : 1; const l = order.get(left.name), r = order.get(right.name); if (l !== undefined || r !== undefined) return l === undefined ? 1 : r === undefined ? -1 : l - r; return left.name.localeCompare(right.name); });
});
const filteredRemoteBranches = computed(() => {
  const items = normalizedBranchFilter.value ? remoteBranches.value.filter(item => item.name.toLowerCase().includes(normalizedBranchFilter.value)) : remoteBranches.value;
  const snapshot = new Map((workspaceBranchOverview.value?.remote || []).map(item => [item.name, item]));
  return [...items].sort((left, right) => { const l = snapshot.get(left.name)?.default, r = snapshot.get(right.name)?.default; if (l !== r) return l ? -1 : 1; return left.name.localeCompare(right.name); });
});
const sidebarBranchGroups = computed(() => [
  { key: "recent", label: "最近使用", items: filteredLocalBranches.value.filter(item => item.current || recentWorkspaceBranchNames.value.has(item.name)) },
  { key: "feature", label: "Feature 分支", items: filteredLocalBranches.value.filter(item => !item.current && !recentWorkspaceBranchNames.value.has(item.name) && /^feature\//i.test(item.name)) },
  { key: "release", label: "Release 分支", items: filteredLocalBranches.value.filter(item => !item.current && !recentWorkspaceBranchNames.value.has(item.name) && /^release\//i.test(item.name)) },
  { key: "other", label: "其他分支", items: filteredLocalBranches.value.filter(item => !item.current && !recentWorkspaceBranchNames.value.has(item.name) && !/^(feature|release)\//i.test(item.name)) },
].filter(group => group.items.length));
const fullGitRef = ref<{ confirmClose: () => Promise<boolean>; refresh: (silent?: boolean) => Promise<void>; saveCurrent: () => Promise<void>; selectTab: (tab: "status" | "history" | "branches") => void }>();
const fullGitDirty = ref(false), fullGitBusy = ref(false);
const gitTab = ref<"status" | "history" | "branches">("status");
const gitDialogOpen = ref(false);
const gitConflict = ref<GitChange>();
const diffOpen = ref(false);
const diffPreview = ref<DiffDocument>();
const panelWidth = ref(Number(remembered.width) || 260);
try { const saved = Number(localStorage.getItem("code-sidebar-width")); if (!remembered.width && saved >= 180 && saved <= 640) panelWidth.value = saved; } catch { /* Storage may be unavailable. */ }
const resizingPanel = ref(false);
let workspaceObserver: ResizeObserver | undefined;
function panelMaximum() { return Math.max(180, Math.min(640, (workspaceElement.value?.clientWidth || window.innerWidth) - 342)); }
function resizePanel(width: number, persist = true) {
  panelWidth.value = Math.round(Math.max(180, Math.min(panelMaximum(), width)));
  if (persist) try { localStorage.setItem("code-sidebar-width", String(panelWidth.value)); } catch { /* Optional preference. */ }
}
function stopPanelDrag() { resizingPanel.value = false; document.documentElement.classList.remove("code-panel-dragging"); }
function startPanelDrag(event: PointerEvent) {
  if (event.button !== 0) return;
  event.preventDefault();
  const target = event.currentTarget as HTMLElement;
  const startX = event.clientX, startWidth = panelWidth.value;
  target.setPointerCapture(event.pointerId);
  resizingPanel.value = true;
  document.documentElement.classList.add("code-panel-dragging");
  const move = (next: PointerEvent) => resizePanel(startWidth + next.clientX - startX);
  const end = () => { stopPanelDrag(); target.removeEventListener("pointermove", move); target.removeEventListener("pointerup", end); target.removeEventListener("pointercancel", end); target.removeEventListener("lostpointercapture", end); };
  target.addEventListener("pointermove", move); target.addEventListener("pointerup", end); target.addEventListener("pointercancel", end); target.addEventListener("lostpointercapture", end);
}
function panelResizeKey(event: KeyboardEvent) {
  if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) return;
  event.preventDefault();
  resizePanel(event.key === "Home" ? 180 : event.key === "End" ? panelMaximum() : panelWidth.value + (event.key === "ArrowLeft" ? -1 : 1) * (event.shiftKey ? 50 : 10));
}
const quickOpen = ref(false);
const quickOpenRecentOnly = ref(false);
const quickQuery = ref("");
const quickSelected = ref(0);
const quickInput = ref<HTMLInputElement>();
const quickDialog = ref<HTMLElement>();
useDialogFocusTrap(() => quickOpen.value, () => quickDialog.value);
const indexedFiles = ref<RemoteFileEntry[]>([]);
const indexing = ref(false);
const indexLimited = ref(false);
const indexError = ref("");
const indexDone = ref(false);
const symbolScope = ref<'file' | 'project'>('file');
const projectSymbols = ref<ProjectSymbolResult[]>([]);
const projectSymbolsLoading = ref(false), projectSymbolsLimited = ref(false), projectSymbolsError = ref(''), projectSymbolQuery = ref('');
let symbolController: AbortController | undefined;
type EditorLocation = { line: number; column: number; length?: number; search?: ProjectSearchHighlight };
const pendingEditorLocations = new Map<string, EditorLocation>();
const editorRefs = new Map<string, InstanceType<typeof RemoteCodeEditor>>();
let indexController: AbortController | undefined;
let disposed = false;
let gitRequest = 0;
let gitRefreshInFlight: Promise<void> | undefined;
let autoRefreshing = false;
let autoRefreshQueued = false;
let lastRemoteFetchAttempt = 0;
let lastRemoteVersionCheck = 0;
const REMOTE_FETCH_INTERVAL = 30_000;
watch([gitBusy, fullGitBusy, fileMutationBusy], () => { gitRequest++; }, { flush: "sync" });
const changes = computed(() => (gitStatus.value?.changes || []).filter(change => !isConflict(change)));
const conflicts = computed(() => (gitStatus.value?.changes || []).filter(isConflict));
const informedGitignorePaths = ref<string[]>([]);
const ignoredGitPaths = computed(() => new Set(informedGitignorePaths.value));
const stagedChanges = computed(() => changes.value.filter(isStaged));
const unstagedChanges = computed(() => changes.value.filter(hasUnstagedChanges));
const commitCandidates = computed(() => commitScope.value === 'staged' ? stagedChanges.value : changes.value);
const gitChangesByPath = computed(() => new Map((gitStatus.value?.changes || []).map(change => [joinRemotePath(repository.value, change.path), change])));
const recentFiles = ref<string[]>([]);
try { const recent = JSON.parse(localStorage.getItem(`${stateKey}:recent-files`) || '[]'); if (Array.isArray(recent)) recentFiles.value = recent.filter(item => typeof item === 'string').slice(0, 100); } catch { /* Optional recent file list. */ }
const searchResults = computed(() => rankQuickOpen(quickOpenRecentOnly.value ? indexedFiles.value.filter(entry => recentFiles.value.includes(entry.path)) : indexedFiles.value, quickOpen.value ? quickQuery.value : treeFilter.value, props.rootPath, recentFiles.value, 80));
watch([quickQuery, searchResults], () => { quickSelected.value = 0; });
function quickNavigate(event: KeyboardEvent) {
  if (!["ArrowDown", "ArrowUp", "Enter"].includes(event.key)) return;
  event.preventDefault();
  if (event.key === "Enter") { const entry = searchResults.value[quickSelected.value]; if (entry) openSearchResult(entry); return; }
  if (!searchResults.value.length) return;
  quickSelected.value = (quickSelected.value + (event.key === "ArrowDown" ? 1 : -1) + searchResults.value.length) % searchResults.value.length;
  nextTick(() => workspaceElement.value?.querySelector('.code-quick-result.active')?.scrollIntoView({ block: 'nearest' }));
}
function directoryLabel(path: string) { const relative = relativeRemotePath(props.rootPath, path); return relative.includes('/') ? relative.slice(0, relative.lastIndexOf('/')) : '.'; }
function isConflict(change: GitChange) { return change.index === "U" || change.worktree === "U" || change.index + change.worktree === "AA" || change.index + change.worktree === "DD"; }
function isDirty(doc: Document) { return doc.content !== doc.saved; }
function message(error: unknown) { return error instanceof Error ? error.message : "操作失败，请重试"; }
function badge(path: string) {
  const change = gitChangesByPath.value.get(path);
    return change ? isConflict(change) ? "!" : change.worktree === "?" ? "U" : change.worktree.trim() || change.index.trim() : "";
}
function setEditorRef(id: string, value: unknown) {
  if (value) { editorRefs.set(id, value as InstanceType<typeof RemoteCodeEditor>); void nextTick(() => applyPendingEditorLocation(id)); }
  else editorRefs.delete(id);
}
function applyPendingEditorLocation(id: string) {
  const location = pendingEditorLocations.get(id), editor = editorRefs.get(id);
  if (!location || !editor || activeID.value !== id) return false;
  pendingEditorLocations.delete(id);
  if (location.search) editor.revealSearchMatch(location.line, location.column, location.length || 0, location.search);
  else editor.goTo(location.line, location.column, location.length);
  return true;
}
function queueEditorLocation(doc: Document, location: EditorLocation) {
  doc.line = location.line; doc.column = location.column;
  pendingEditorLocations.set(doc.id, location);
  void nextTick(() => applyPendingEditorLocation(doc.id));
}
function rememberRendered(doc: Document) {
  const active = activeID.value;
  const keep = new Set(documents.value.filter(item => item.id === active || item.id === doc.id || isDirty(item) || pinnedDocuments.value.includes(item.path)).map(item => item.id));
  const ordered = [doc.id, ...renderedDocumentIDs.value.filter(id => id !== doc.id)];
  renderedDocumentIDs.value = ordered.filter((id, index) => keep.has(id) || index < Math.max(4, editorSettings.value.retainedEditors));
}
function activateDocument(doc: Document, recordNavigation = false) {
  activeID.value = doc.id;
  rememberRendered(doc);
  if (doc.kind === 'file' && !doc.loading && !doc.error) {
    rememberRecent(doc.path);
    if (recordNavigation && !navigatingHistory) recordNavigationPoint({ path: doc.path, line: doc.line, column: doc.column });
  }
  nextTick(() => { if (activeID.value === doc.id && !applyPendingEditorLocation(doc.id)) editorRefs.get(doc.id)?.focus(); });
}
function focusEditor() { if (activeDocument.value?.kind === 'file') editorRefs.get(activeID.value)?.focus(); else workspaceElement.value?.focus(); }
function recordNavigationPoint(point: { path: string; line: number; column: number }) {
  const current = navigationHistory.value[navigationIndex.value];
  if (current?.path === point.path && current.line === point.line && current.column === point.column) return;
  navigationHistory.value = [...navigationHistory.value.slice(0, navigationIndex.value + 1), point].slice(-100);
  navigationIndex.value = navigationHistory.value.length - 1;
}
async function navigateHistory(direction: -1 | 1) {
  const next = navigationIndex.value + direction;
  const target = navigationHistory.value[next];
  if (!target) return;
  navigationIndex.value = next;
  navigatingHistory = true;
  try { await openFile(target.path, undefined, { line: target.line, column: target.column }, false); }
  finally { navigatingHistory = false; }
}
function rememberRecent(path: string) {
  recentFiles.value = [path, ...recentFiles.value.filter(item => item !== path)].slice(0, 100);
  try { localStorage.setItem(`${stateKey}:recent-files`, JSON.stringify(recentFiles.value)); } catch { /* Optional recent file list. */ }
}
function invalidateIndex() { indexController?.abort(); indexDone.value = false; if (indexedFiles.value.length) void markWorkspaceFileIndexStale(stateKey); }
function refreshTree() { fileTree.value?.refresh(); invalidateIndex(); }
async function beforeFileMutation(entry: RemoteFileEntry) {
  if (gitBusy.value || fullGitBusy.value || fullGitDirty.value) { ElMessage.warning("请先完成 Git 操作或保存合并文件"); return false; }
  if (documents.value.some(doc => withinRemotePath(entry.path, doc.path) && (doc.saving || doc.loading))) { ElMessage.warning("文件正在读取或保存，请稍后操作"); return false; }
  return true;
}
function deleteWarning(entry: RemoteFileEntry) {
  const count = documents.value.filter(doc => withinRemotePath(entry.path, doc.path) && (isDirty(doc) || doc.recovery)).length;
  return count ? `其中 ${count} 个打开的文件有未保存的修改，删除后这些修改也会被丢弃。` : "";
}
function filesChanged(change: FileMutation) {
  if (change.kind === "rename" || change.kind === "move") {
    for (const doc of documents.value) {
      if (!withinRemotePath(change.source, doc.path)) continue;
      if (doc.kind === 'file') clearFileProblems(doc.path);
      doc.path = change.destination! + doc.path.slice(change.source.length);
    }
  } else if (change.kind === "delete") {
    const removed = documents.value.filter(doc => withinRemotePath(change.source, doc.path));
    for (const doc of removed) if (doc.kind === 'file') clearFileProblems(doc.path);
    documents.value = documents.value.filter(doc => !removed.includes(doc));
    if (!documents.value.some(doc => doc.id === activeID.value)) activeID.value = documents.value.at(-1)?.id || "";
  }
  if (diffPreview.value) {
    const path = diffPreview.value.group ? joinRemotePath(repository.value, diffPreview.value.path) : diffPreview.value.path;
    if ((change.kind === "rename" || change.kind === "move" || change.kind === "delete") && withinRemotePath(change.source, path)) diffOpen.value = false;
  }
  invalidateIndex();
  if (repository.value || panel.value === "git") void refreshGit(false);
  if (gitDialogOpen.value) void fullGitRef.value?.refresh();
}
function selectFile(entry: RemoteFileEntry) {
  if (entry.symlink) { ElMessage.info("符号链接请通过 SFTP 或终端处理"); return; }
  if (!entry.directory) void openFile(entry.path, entry.size);
}
async function openFile(path: string, size?: number, location?: EditorLocation, recordLocation = true) {
  if (fileMutationBusy.value) return;
  if (!location && recordLocation && !navigatingHistory) {
    const active = activeDocument.value;
    if (active?.kind === "file" && active.path !== path) recordNavigationPoint({ path: active.path, line: active.line, column: active.column });
  }
  if (window.innerWidth <= 640) panelOpen.value = false;
  const existing = documents.value.find(doc => doc.kind === "file" && doc.path === path);
  if (existing) {
    activateDocument(existing);
    if (location) {
      queueEditorLocation(existing, location);
      if (recordLocation && !navigatingHistory) recordNavigationPoint({ path, ...location });
    } else if (recordLocation && !navigatingHistory) recordNavigationPoint({ path, line: existing.line, column: existing.column });
    return;
  }
  const large = size !== undefined && size > 2 * 1024 * 1024;
  if (large) ElMessage.info("文件超过 2 MiB，将以只读方式预览前 2 MiB");
  const doc = reactive<FileDocument>({ id: `file:${++documentSequence}`, kind: "file", path, content: "", saved: "", version: "", statVersion: undefined, loading: true, saving: false, error: "", conflict: false, remoteChanged: false, remoteMissing: false, readOnly: large, line: 1, column: 1, scroll: 0, symbols: [] });
  documents.value.push(doc);
  activateDocument(doc);
  if (location) { queueEditorLocation(doc, location); if (recordLocation && !navigatingHistory) recordNavigationPoint({ path, ...location }); }
  await loadDocument(doc, large);
  await nextTick(); applyPendingEditorLocation(doc.id);
}
async function loadDocument(doc: FileDocument, allowOversize = false) {
  doc.loading = true; doc.error = ""; doc.saveError = "";
  try {
    const text = await files.read(doc.path, allowOversize);
    doc.content = text.content; doc.saved = text.content; doc.version = text.version; doc.statVersion = text.statVersion; doc.conflict = false; doc.remoteChanged = false; doc.remoteMissing = false; doc.metadataWarning = undefined; doc.recovery = undefined; doc.indent ??= detectIndent(text.content); doc.readOnly = allowOversize || false;
    rememberRecent(doc.path);
  } catch (error) {
    if (isRemoteFileMissing(error)) { doc.remoteMissing = true; doc.error = "远程文件已删除"; }
    else doc.error = message(error);
  }
  finally { doc.loading = false; }
}
async function reloadDocument(doc: FileDocument) {
  if (doc.readOnly) {
    try { await ElMessageBox.confirm('只读预览会重新读取远程文件的最新前 2 MiB。', '重新加载只读预览', { confirmButtonText: '重新加载', cancelButtonText: '取消', closeOnClickModal: false }); } catch { return; }
    await loadDocument(doc, true); return;
  }
  if (isDirty(doc)) {
    try { await ElMessageBox.confirm("重新加载会放弃该文件尚未保存的修改。", "重新加载文件", { confirmButtonText: "重新加载", cancelButtonText: "取消", type: "warning", closeOnClickModal: false }); }
    catch { return; }
  }
  if (isDirty(doc) && !doc.readOnly) await addWorkspaceSnapshot(stateKey, doc.path, doc.content, doc.version, '重新加载前').catch(() => undefined);
  await loadDocument(doc, Boolean(doc.readOnly));
}
async function saveDocument(doc: FileDocument): Promise<boolean> {
  if (doc.readOnly) { ElMessage.warning("只读预览不能保存，请通过终端或 SFTP 处理超大文件"); return false; }
  if (fileMutationBusy.value) { ElMessage.info("文件操作正在进行，请稍后保存"); return false; }
  if (doc.loading || doc.error || doc.remoteMissing) return false;
  const running = activeSaves.get(doc.id);
  if (running) { await running; return isDirty(doc) ? saveDocument(doc) : true; }
  if (!isDirty(doc) || doc.conflict) return !isDirty(doc);
  const task: Promise<boolean> = (async () => {
    doc.saving = true; doc.saveError = "";
    try {
      while (isDirty(doc) && !doc.conflict && !doc.remoteMissing) {
        const content = doc.content, previous = doc.saved, version = doc.version;
        const empty = !content && Boolean(previous);
        if (empty) {
          try { await ElMessageBox.confirm("保存后远程文件将变为 0 字节，确认清空？", "保存空文件", { confirmButtonText: "确认清空", cancelButtonText: "取消", type: "warning" }); }
          catch { return false; }
        }
        const result = await files.save(doc.path, content, version, empty);
        await addWorkspaceSnapshot(stateKey, doc.path, previous, version, '保存前版本').catch(() => undefined);
        doc.saved = content; doc.version = result.version; doc.statVersion = result.statVersion; doc.conflict = false; doc.remoteChanged = false; doc.remoteMissing = false; doc.savedAt = Date.now(); doc.metadataWarning = result.metadataWarning;
        if (result.metadataWarning) ElMessage.warning({ message: result.metadataWarning, duration: 7000 });
      }
      if (repository.value) void refreshGit(false);
      return !isDirty(doc);
    } catch (error) {
      if (isRemoteFileMissing(error)) {
        doc.remoteMissing = true; doc.saveError = "远程文件已删除，修改仍保留在编辑器中";
        ElMessage.warning("远程文件已删除，可将当前内容另存为新文件或恢复历史快照");
      } else {
        doc.saveError = message(error);
        if (error instanceof ApiError && error.status === 409) {
          doc.conflict = true;
          ElMessage.warning("远程文件已变化，未覆盖。请比较远程版本后重新加载或合并。");
        } else if (!isRemoteFileMissing(error)) ElMessage.error(message(error));
      }
      return false;
    } finally { doc.saving = false; activeSaves.delete(doc.id); }
  })();
  activeSaves.set(doc.id, task);
  return task;
}
async function saveAll() {
  if (fullGitDirty.value) { await fullGitRef.value?.saveCurrent(); if (fullGitDirty.value) return false; }
  const queue = [...dirtyDocuments.value];
  let failed = false, cursor = 0;
  const worker = async () => {
    while (!failed) {
      const index = cursor++;
      if (index >= queue.length) return;
      if (!(await saveDocument(queue[index]!))) failed = true;
    }
  };
  await Promise.all(Array.from({ length: Math.min(4, queue.length) }, worker));
  return !failed && !dirtyDocuments.value.length;
}
async function confirmDocumentClose(doc: Document) {
  if (doc.kind === "file" && doc.saving) return false;
  if (doc.recovery) { try { await ElMessageBox.confirm(`“${fileName(doc.path)}”还有待恢复的草稿，关闭会丢弃草稿。`, "关闭文件", { confirmButtonText: "丢弃草稿并关闭", cancelButtonText: "取消", closeOnClickModal: false }); } catch { return false; } }
  if (!isDirty(doc)) return true;
  try {
    await ElMessageBox.confirm(`“${fileName(doc.path)}”有未保存的修改。`, "关闭文件", {
      confirmButtonText: "保存并关闭", cancelButtonText: "放弃修改", distinguishCancelAndClose: true, type: "warning", closeOnClickModal: false,
    });
    return doc.kind === "file" && await saveDocument(doc);
  } catch (action) { return action === "cancel"; }
}
async function closeDocument(doc: Document) {
  if (!(await confirmDocumentClose(doc))) return;
  const index = documents.value.indexOf(doc);
  if (doc.kind === 'file') clearFileProblems(doc.path);
  documents.value.splice(index, 1);
  renderedDocumentIDs.value = renderedDocumentIDs.value.filter(id => id !== doc.id);
  recentlyClosed.value = [{ path: doc.path, line: doc.line, column: doc.column }, ...recentlyClosed.value].slice(0, 20);
  if (activeID.value === doc.id) activeID.value = documents.value[Math.min(index, documents.value.length - 1)]?.id || "";
}
async function closeDocuments(targets: Document[]) {
  for (const doc of [...targets]) await closeDocument(doc);
}
async function closeOtherDocuments(doc: Document) {
  await closeDocuments(documents.value.filter(item => item.id !== doc.id && !pinnedDocuments.value.includes(item.path)));
  activateDocument(doc);
}
async function closeDocumentsToRight(doc: Document) {
  const index = documents.value.findIndex(item => item.id === doc.id);
  if (index < 0) return;
  await closeDocuments(documents.value.slice(index + 1).filter(item => !pinnedDocuments.value.includes(item.path)));
  activateDocument(doc);
}
function togglePinned(doc: Document) {
  pinnedDocuments.value = pinnedDocuments.value.includes(doc.path) ? pinnedDocuments.value.filter(path => path !== doc.path) : [...pinnedDocuments.value, doc.path];
  tabMenu.value = undefined;
}
function toggleMarkdownPreview(doc: Document) {
  if (doc.kind !== 'file' || (doc.language || codeLanguageId(doc.path)) !== 'markdown') return;
  doc.markdownPreview = !doc.markdownPreview;
  schedulePersist();
  nextTick(() => doc.markdownPreview ? undefined : editorRefs.get(doc.id)?.focus());
}
async function showTabMenu(event: MouseEvent, doc: Document) {
  event.preventDefault();
  tabMenu.value = { doc, x: event.clientX, y: event.clientY };
  await nextTick();
  if (tabMenu.value && tabMenuElement.value) {
    const position = contextMenuPosition(tabMenu.value, tabMenuElement.value);
    tabMenu.value = { ...tabMenu.value, ...position };
    tabMenuElement.value.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus({ preventScroll: true });
  }
}
async function runTabMenu(action: 'close' | 'others' | 'left' | 'right' | 'all' | 'pin' | 'copy-path' | 'copy-relative' | 'reopen' | 'reload' | 'reveal') {
  const target = tabMenu.value?.doc;
  tabMenu.value = undefined;
  if (!target) return;
  if (action === 'close') await closeDocument(target);
  else if (action === 'others') await closeOtherDocuments(target);
  else if (action === 'left') {
    const index = documents.value.findIndex(item => item.id === target.id);
    await closeDocuments(documents.value.slice(0, index).filter(item => !pinnedDocuments.value.includes(item.path)));
    activateDocument(target);
  }
  else if (action === 'right') await closeDocumentsToRight(target);
  else if (action === 'all') await closeDocuments(documents.value.filter(doc => !pinnedDocuments.value.includes(doc.path)));
  else if (action === 'pin') togglePinned(target);
  else if (action === 'copy-path' || action === 'copy-relative') {
    try { await navigator.clipboard.writeText(action === 'copy-path' ? target.path : relativeRemotePath(props.rootPath, target.path)); ElMessage.success('路径已复制'); }
    catch { ElMessage.error('复制失败，请检查浏览器剪贴板权限'); }
  } else if (action === 'reopen') reopenClosedDocument();
  else if (action === 'reload') await reloadDocument(target);
  else if (action === 'reveal') { panel.value = 'files'; panelOpen.value = true; await fileTree.value?.reveal(target.path); }
}
function cycleDocument(direction: number) {
  if (documents.value.length < 2) return;
  const index = documents.value.findIndex(doc => doc.id === activeID.value);
  activateDocument(documents.value[(index + direction + documents.value.length) % documents.value.length]!);
}
function reopenClosedDocument() {
  const entry = recentlyClosed.value.shift();
  if (entry) void openFile(entry.path, undefined, { line: entry.line, column: entry.column });
}
async function confirmClose() {
  if (fileMutationBusy.value) { ElMessage.info("文件操作正在进行，请稍后关闭"); return false; }
  if (fullGitRef.value && !(await fullGitRef.value.confirmClose())) return false;
  if (documents.value.some(doc => doc.kind === "file" && doc.saving)) { ElMessage.info("文件正在保存，请稍后关闭"); return false; }
  if (!dirtyDocuments.value.length) return true;
  try {
    await ElMessageBox.confirm(`有 ${dirtyDocuments.value.length} 个文件尚未保存。`, "关闭代码编辑器", {
      confirmButtonText: "全部保存并关闭", cancelButtonText: "放弃修改", distinguishCancelAndClose: true, type: "warning", closeOnClickModal: false,
    });
    return await saveAll();
  } catch (action) { if (action !== "cancel") return false; for (const doc of documents.value) { doc.content = doc.saved; doc.recovery = undefined; } persistWorkspace(); return true; }
}
function focus() {
  if (activeDocument.value?.kind === "file") editorRefs.get(activeID.value)?.focus();
  else workspaceElement.value?.focus();
}
async function refresh() { refreshTree(); await refreshCleanFiles(); if (repository.value || panel.value === "git") await refreshGit(true, false, true); }
async function prepareNativeNavigation() {
  if (restoring.value || !(await confirmClose())) return false;
  persistWorkspace();
  try { await flushNativeEditorStorage(); return true; }
  catch (error) { storageError.value = message(error); ElMessage.error(storageError.value); return false; }
}
function mobileAction(action: string, value = '') {
  if (action === 'persist') { persistWorkspace(); return; }
  if (props.locked || restoring.value) return;
  if (action === 'save' && activeDocument.value) void saveDocument(activeDocument.value);
  else editorRefs.get(activeID.value)?.mobileAction(action, value);
}
defineExpose({ confirmClose, prepareNativeNavigation, mobileAction, focus, refresh });
function updateGitStatus(status: GitStatus) {
  loadRecentWorkspaceBranches(true);
  if (JSON.stringify(gitStatus.value) !== JSON.stringify(status)) {
    const previous = new Map(gitStatus.value?.changes.map(change => [change.path, change]));
    status.changes = status.changes.map(change => JSON.stringify(previous.get(change.path)) === JSON.stringify(change) ? previous.get(change.path)! : change);
    gitStatus.value = status;
  }
  rememberWorkspaceBranch(status.branch);
}
async function refreshGit(connect = true, silent = false, fetchRemote = false): Promise<void> {
  if (props.locked || disposed) return;
  if (gitRefreshInFlight) {
    if (silent) return;
    await gitRefreshInFlight;
    return refreshGit(connect, silent, fetchRemote);
  }
  const request = ++gitRequest;
  if (!silent) { gitLoading.value = true; gitError.value = ""; }
  const task = (async () => {
    try {
      if (connect || !repository.value) await git.connect();
      const root = repository.value && !connect ? repository.value : await git.root(props.rootPath);
      let status = await git.status(root);
      if (fetchRemote) {
        lastRemoteFetchAttempt = Date.now();
        if (status.tracking) {
          try {
            await git.fetch(root, status.tracking);
            status = await git.status(root);
          } catch (error) {
            if (!silent) throw error;
          }
        }
      }
      if (disposed || props.locked || request !== gitRequest) return;
      repository.value = root; gitError.value = "";
      updateGitStatus(status);
    } catch (error) {
      if (!silent && !disposed && request === gitRequest) gitError.value = message(error);
    } finally { if (!silent) gitLoading.value = false; }
  })();
  gitRefreshInFlight = task;
  try { await task; } finally { gitRefreshInFlight = undefined; }
}
async function gitOperation(key: string, operation: () => Promise<unknown>, success: string, confirmed = false) {
  if (gitLoading.value && gitRefreshInFlight) await gitRefreshInFlight;
  if (props.locked || disposed) return;
  if (gitBusy.value || fullGitBusy.value || fileMutationBusy.value) { ElMessage.info("请等待当前操作完成后重试"); return; }
  if (fullGitDirty.value) { ElMessage.warning("请先保存或关闭正在编辑的合并文件"); return; }
  if (!confirmed && key.endsWith('-all')) {
    const count = key === 'stage-all' ? unstagedChanges.value.length : stagedChanges.value.length;
    if (count > 1) {
      const action = key === 'stage-all' ? '暂存' : '取消暂存';
      try {
        await ElMessageBox.confirm(`将${action} ${count} 个文件。未跟踪目录会保留其内部路径，部分操作后的回滚需要在终端使用 git 命令。`, `${action}多个文件`, { confirmButtonText: `${action}全部`, cancelButtonText: '取消', closeOnClickModal: false });
      } catch { return; }
    }
  }
  gitBusy.value = key; gitProgress.value = ""; gitOperationError.value = "";
  try {
    const result = await operation();
    if (result !== false) ElMessage.success(success);
    else return;
    await gitChanged();
    if (gitDialogOpen.value) await fullGitRef.value?.refresh();
  } catch (error) {
    gitOperationError.value = message(error);
    await gitChanged();
  }
  finally {
    gitBusy.value = ""; gitProgress.value = "";
    const conflict = pendingGitConflict;
    pendingGitConflict = undefined;
    if (conflict && !disposed && !props.locked) {
      await nextTick();
      void openGitManager("status", conflict);
    }
  }
}
function wait(milliseconds: number) {
  return new Promise<void>(resolve => window.setTimeout(resolve, milliseconds));
}
async function runGitTask(action: string, input: Record<string, unknown> = {}, progress = ""): Promise<string> {
  if (!repository.value) throw new Error("当前目录不是 Git 仓库");
  gitProgress.value = progress || operationLabel(action);
  let task: GitTask = await git.task(repository.value, action, input);
  while (["queued", "running", "cancel_requested"].includes(task.status)) {
    if (task.progress) gitProgress.value = task.progress;
    await wait(task.status === "queued" ? 350 : task.status === "cancel_requested" ? 1_000 : 650);
    if (disposed || props.locked) throw new Error("编辑器已关闭；Git 任务会继续在后台执行，可在 Git 管理的任务记录中查看");
    task = await git.taskStatus(task.id);
  }
  if (task.status === "failed" && gitTaskMayChangeWorktree(action)) {
    const latest = await git.status(repository.value);
    updateGitStatus(latest);
    if (conflicts.value.length) {
      pendingGitConflict = conflicts.value[0];
      throw new Error(`${operationLabel(action)}产生 ${conflicts.value.length} 个冲突，请在 Git 管理中逐个处理并完成合并。`);
    }
  }
  if (task.status === "failed") throw new Error(gitTaskFailureDetail(task.error, task.output) || `${operationLabel(action)}失败`);
  if (task.status === "unknown") throw new Error(task.error || "Git 操作状态未知，请刷新仓库后确认结果");
  if (task.status === "canceled") throw new Error("Git 操作已取消，尚未执行");
  return task.output || "";
}
async function setChangeStaged(change: GitChange, staged: boolean) {
  if (!repository.value) return;
  await gitOperation(staged ? `stage:${change.path}` : `unstage:${change.path}`, async () => {
    if (staged) return git.stage(repository.value, change.path);
    const capabilities = await git.capabilities(repository.value).catch(() => undefined);
    return git.unstageFallback(repository.value, change.path, capabilities?.capabilities.restore !== false);
  }, staged ? `已暂存 ${change.path}` : `已取消暂存 ${change.path}`);
}
function directoryScope(path: string, selected: GitChange[], staged: boolean) {
  const wanted = new Set(selected.filter(change => change.path.startsWith(`${path}/`)).map(change => change.path));
  return (gitStatus.value?.changes || []).filter(change => wanted.has(change.path) && (staged ? isStaged(change) : hasUnstagedChanges(change)));
}
async function setDirectoryStaged(path: string, selected: GitChange[], staged: boolean) {
  if (!repository.value) return;
  const affected = directoryScope(path, selected, !staged);
  if (!affected.length) { ElMessage.info('该目录已没有需要处理的更改，请刷新列表'); return; }
  if (affected.length > 1) {
    const names = affected.slice(0, 8).map(change => change.path).join('\n');
    try { await ElMessageBox.confirm(`将${staged ? '暂存' : '取消暂存'}目录“${path}”中的 ${affected.length} 个变更：\n${names}${affected.length > 8 ? `\n…另有 ${affected.length - 8} 个文件` : ''}`, staged ? '暂存目录更改' : '取消目录暂存', { confirmButtonText: staged ? '暂存目录' : '取消目录暂存', cancelButtonText: '取消', closeOnClickModal: false }); }
    catch { return; }
  }
  await gitOperation(`${staged ? 'stage' : 'unstage'}-directory:${path}`, async () => {
    const paths = gitChangePaths(affected);
    if (staged) return git.stagePaths(repository.value, paths);
    const capabilities = await git.capabilities(repository.value).catch(() => undefined);
    return git.unstagePaths(repository.value, paths, capabilities?.capabilities.restore !== false);
  }, `已${staged ? '暂存' : '取消暂存'} ${affected.length} 个文件`);
}
async function discardDirectoryChanges(path: string, selected: GitChange[]) {
  if (!repository.value || gitBusy.value || fullGitBusy.value || fileMutationBusy.value) return;
  const affected = directoryScope(path, selected, false);
  if (!affected.length) { ElMessage.info('该目录已没有需要处理的更改，请刷新列表'); return; }
  if (affected.some(isConflict)) { ElMessage.warning('目录中包含合并冲突，请先在冲突管理中处理'); return; }
  const paths = new Set(gitChangePaths(affected).map(name => joinRemotePath(repository.value, name)));
  const hasDirty = () => dirtyDocuments.value.some(doc => paths.has(doc.path));
  if (hasDirty()) { ElMessage.warning('目录中有未保存的文件，请先保存或关闭，再放弃 Git 更改'); return; }
  const untracked = affected.filter(change => change.index === '?' && change.worktree === '?');
  const tracked = affected.filter(change => !untracked.includes(change));
  const list = affected.slice(0, 10).map(change => change.path).join('\n');
  const detail = [tracked.length ? `${tracked.length} 个已跟踪文件：还原未暂存修改，保留暂存区内容。` : '', untracked.length ? `${untracked.length} 个未跟踪文件：从磁盘永久删除。` : ''].filter(Boolean).join('\n');
  try { await ElMessageBox.confirm(`放弃目录“${path}”下列 ${affected.length} 个变更？\n${list}${affected.length > 10 ? `\n…另有 ${affected.length - 10} 个文件` : ''}\n\n${detail}\n仅处理这些文件，不会删除整个目录。`, '放弃目录更改', { confirmButtonText: '放弃目录更改', cancelButtonText: '取消', type: 'warning', closeOnClickModal: false }); }
  catch { return; }
  if (hasDirty()) { ElMessage.warning('目录中有新的未保存内容，请先处理后再试'); return; }
  await gitOperation(`discard-directory:${path}`, async () => {
    if (tracked.length) {
      const capabilities = await git.capabilities(repository.value).catch(() => undefined);
      await git.restoreWorktreePaths(repository.value, tracked.map(change => change.path), capabilities?.capabilities.restore !== false);
    }
    for (const change of untracked) await files.remove(joinRemotePath(repository.value, change.path), false);
  }, `已放弃 ${affected.length} 个文件的未暂存更改`);
  if (!gitOperationError.value) informedGitignorePaths.value = informedGitignorePaths.value.filter(name => !affected.some(change => change.path === name));
}
async function revealGitPath(path: string) {
  const absolute = joinRemotePath(repository.value, path);
  if (!withinRemotePath(props.rootPath, absolute)) { emit('files', path.includes('/') ? absolute.slice(0, absolute.lastIndexOf('/')) : repository.value); return; }
  panel.value = 'files'; panelOpen.value = true;
  await nextTick(); await fileTree.value?.reveal(absolute);
}
async function discardGitChange(change: GitChange) {
  if (!repository.value || gitBusy.value || fullGitBusy.value || fileMutationBusy.value) return;
  const absolutePath = joinRemotePath(repository.value, change.path);
  if (dirtyDocuments.value.some(doc => doc.path === absolutePath)) {
    ElMessage.warning("请先保存或关闭该文件的未保存内容，再放弃 Git 更改");
    return;
  }
  // `status --porcelain` reports an untracked file as `??`, so `isStaged`
  // would otherwise classify the index column as staged before the explicit
  // untracked case below is reached.
  const untracked = change.index === "?" && change.worktree === "?";
  const staged = !untracked && isStaged(change);
  const action = staged ? "从暂存区移回待暂存更改" : untracked ? "从磁盘删除未跟踪文件" : "撤销当前文件修改";
  const detail = staged
    ? "\n\n只取消暂存，工作区中的当前内容会保留；如确实不再需要，可随后对同一文件再次选择放弃更改。"
    : untracked ? "\n\n文件和其中内容会永久删除，此操作无法在编辑器中撤销。" : "\n\n当前文件尚未暂存的修改会永久丢失。";
  try {
    await ElMessageBox.confirm(`“${change.path}”将${action}。${detail}`, "放弃 Git 更改", { confirmButtonText: "放弃更改", cancelButtonText: "取消", type: "warning", closeOnClickModal: false });
  } catch { return; }
  await gitOperation(`discard:${change.path}`, async () => {
    if (staged) {
      const capabilities = await git.capabilities(repository.value).catch(() => undefined);
      await git.unstageFallback(repository.value, change.path, capabilities?.capabilities.restore !== false);
    } else if (untracked) {
      await files.remove(absolutePath, false);
    } else {
      await git.discardPath(repository.value, change.path, change.originalPath);
    }
  }, staged ? `已将 ${change.path} 移回待暂存更改` : untracked ? `已删除未跟踪文件 ${change.path}` : `已撤销 ${change.path} 的修改`);
  if (!gitOperationError.value) informedGitignorePaths.value = informedGitignorePaths.value.filter(path => path !== change.path);
}
async function addToGitignore(change: GitChange) { await addGitignorePattern(change.path, change.path, change.path); }
async function ignoreGitDirectory(path: string) {
  // Root-anchor the pattern and escape wildcard characters in literal directory names.
  const pattern = `/${path.replace(/[\\*?\[\] ]/g, character => `\\${character}`)}/`;
  await addGitignorePattern(pattern, `${path}/`, path);
}
async function addGitignorePattern(pattern: string, key: string, label: string) {
  if (!repository.value) return;
  if (/[\r\n]/.test(pattern)) { ElMessage.error('路径包含换行，无法直接添加到 .gitignore'); return; }
  const ignorePath = joinRemotePath(repository.value, '.gitignore');
  try {
    try { await ElMessageBox.confirm(`将“${label}”加入仓库根目录的 .gitignore？已跟踪文件不会被 Git 自动忽略。`, '添加到 .gitignore', { confirmButtonText: '添加', cancelButtonText: '取消', closeOnClickModal: false }); } catch { return; }
    await gitOperation(`ignore:${key}`, async () => {
      const info = await files.info(ignorePath).catch(() => undefined);
      let current = '', existingVersion = '';
      if (info?.exists) { const remote = await files.read(ignorePath); current = remote.content; existingVersion = remote.version; }
      if (current.split(/\r?\n/).includes(pattern)) { ElMessage.info(`${label} 已在 .gitignore 中`); return false; }
      const content = `${current}${current && !current.endsWith('\n') ? '\n' : ''}${pattern}\n`;
      if (info?.exists) await files.save(ignorePath, content, existingVersion);
      else await files.upload(ignorePath, new Blob([content], { type: 'text/plain; charset=utf-8' }));
    }, `已将 ${label} 添加到 .gitignore`);
    if (!gitOperationError.value) informedGitignorePaths.value = [...new Set([...informedGitignorePaths.value, key])];
  } catch (error) { ElMessage.error(message(error)); }
}
async function toggleChangeGroup(staged: boolean, confirmed = false) {
  if (!repository.value) return;
  const count = staged ? stagedChanges.value.length : unstagedChanges.value.length;
  if (!count) return;
  const affected = staged ? stagedChanges.value : unstagedChanges.value;
  if (affected.length > 1 && !confirmed) {
    const paths = affected.slice(0, 8).map(change => change.path).join('\n');
    try {
      await ElMessageBox.confirm(`即将${staged ? '取消暂存' : '暂存'} ${count} 个文件：\n${paths}${count > 8 ? `\n…另有 ${count - 8} 个文件` : ''}`, staged ? '批量取消暂存' : '批量暂存', { confirmButtonText: staged ? '取消暂存全部' : '暂存全部', cancelButtonText: '取消', closeOnClickModal: false });
      confirmed = true;
    } catch { return; }
  }
  await gitOperation(staged ? "unstage-all" : "stage-all", async () => {
    if (!staged) return git.stage(repository.value);
    const capabilities = await git.capabilities(repository.value).catch(() => undefined);
    return git.unstageFallback(repository.value, undefined, capabilities?.capabilities.restore !== false);
  }, staged ? `已取消暂存 ${count} 个文件` : `已暂存 ${count} 个文件`, confirmed);
}
async function gitChanged() {
    await refreshGit(false);
    await refreshCleanFiles();
    refreshTree();
    const doc = diffPreview.value;
    if (diffOpen.value && doc?.change && doc.group) {
      const change = gitStatus.value?.changes.find(change => change.path === doc.path);
      if (change) { doc.change = change; await loadDiff(doc); }
      else diffOpen.value = false;
    }
}
async function refreshCleanFiles() {
  const candidates = documents.value.filter((doc): doc is FileDocument => doc.kind === "file" && !isDirty(doc) && !doc.loading && !doc.saving && !doc.recovery);
  for (let start = 0; start < candidates.length; start += 200) {
    const batch = candidates.slice(start, start + 200);
    const response = await files.versions(batch.map(doc => doc.path), sessionId);
    const byPath = new Map(response.files.map(item => [item.path, item]));
    for (const doc of batch) {
      const latest = byPath.get(doc.path);
      if (!latest || latest.error) continue;
      if (!latest.exists) { doc.remoteMissing = true; continue; }
      doc.remoteMissing = false;
      if (!latest.version || latest.version === doc.statVersion) continue;
      try {
        const text = await files.read(doc.path, Boolean(doc.readOnly));
        if (!isDirty(doc) && !doc.saving) {
          doc.content = text.content; doc.saved = text.content; doc.version = text.version; doc.statVersion = text.statVersion || latest.version; doc.conflict = false; doc.remoteMissing = false;
        }
      } catch (error) { if (isRemoteFileMissing(error) && !isDirty(doc)) doc.remoteMissing = true; }
    }
  }
  remoteCheckLabel.value = `远程检查 ${new Date().toLocaleTimeString()}`;
}
async function checkRemoteChanges(force = false) {
  if (!force && Date.now() - lastRemoteVersionCheck < 5_000) return;
  lastRemoteVersionCheck = Date.now();
  const candidates = documents.value.filter((doc): doc is FileDocument => doc.kind === 'file' && !doc.loading && !doc.saving && isDirty(doc) && !doc.conflict);
  for (let start = 0; start < candidates.length; start += 200) {
    const batch = candidates.slice(start, start + 200);
    const response = await files.versions(batch.map(doc => doc.path), sessionId);
    const byPath = new Map(response.files.map(item => [item.path, item]));
    for (const doc of batch) {
      const latest = byPath.get(doc.path);
      if (!latest || latest.error) continue;
      if (!latest.exists) { doc.remoteMissing = true; continue; }
      doc.remoteMissing = false;
      if (latest.version && doc.statVersion && latest.version !== doc.statVersion) doc.remoteChanged = true;
    }
  }
}
function adoptRemote(doc: FileDocument) {
  void files.read(doc.path, Boolean(doc.readOnly)).then(remote => {
    doc.content = remote.content; doc.saved = remote.content; doc.version = remote.version; doc.statVersion = remote.statVersion; doc.conflict = false; doc.remoteChanged = false; doc.recovery = undefined;
  }).catch(error => ElMessage.error(message(error)));
}
function projectChanged(path?: string) {
  invalidateIndex();
  fileTree.value?.refresh();
  for (const doc of documents.value.filter((item): item is FileDocument => item.kind === 'file' && (!path || item.path === path))) {
    if (!isDirty(doc)) void reloadDocumentSilently(doc); else doc.remoteChanged = true;
  }
  if (repository.value) void refreshGit(false);
}
async function reloadDocumentSilently(doc: FileDocument) {
  try { const remote = await files.read(doc.path, Boolean(doc.readOnly)); doc.content = remote.content; doc.saved = remote.content; doc.version = remote.version; doc.statVersion = remote.statVersion; doc.conflict = false; doc.remoteChanged = false; doc.remoteMissing = false; }
  catch (error) { if (isRemoteFileMissing(error)) doc.remoteMissing = true; }
}
async function commit(action: CommitAction = "commit") {
  if (gitLoading.value && gitRefreshInFlight) await gitRefreshInFlight;
  if (props.locked || disposed) return;
  const text = commitMessage.value.trim();
  if (!text) return ElMessage.warning("请输入提交说明");
  if (conflicts.value.length) return ElMessage.warning("请先处理冲突");
  if (!commitCandidates.value.length) return ElMessage.warning(commitScope.value === 'staged' ? "暂存区没有可提交的更改" : "没有可提交的更改");
  if (action === "sync" && dirtyDocuments.value.length) return ElMessage.warning("请先保存或关闭未保存的文件，再同步代码");
  const success = action === "push" ? "提交已创建并推送" : action === "sync" ? "提交已创建并同步" : "提交已创建";
  let pulledLatest = false;
  await gitOperation(`commit-${action}`, async () => {
    if (gitStatus.value?.tracking) {
      gitProgress.value = "正在检查远程是否有更新…";
      const remote = gitStatus.value.tracking.split("/", 1)[0];
      await runGitTask("fetch", remote ? { remote } : {}, "正在检查远程是否有更新…");
      lastRemoteFetchAttempt = Date.now();
      const current = await git.status(repository.value);
      updateGitStatus(current);
      if (current.behind > 0) {
        try {
          await ElMessageBox.confirm(
            `远程分支“${current.tracking}”比本地新 ${current.behind} 个提交。先拉取最新代码吗？拉取后请检查变更，再重新提交。`,
            "远程代码有更新",
            { confirmButtonText: "拉取最新代码", cancelButtonText: "暂不拉取", type: "warning", closeOnClickModal: false },
          );
        } catch { return false; }
        if (dirtyDocuments.value.length) {
          ElMessage.warning("请先保存或关闭未保存的文件，再拉取远程更新");
          return false;
        }
        await runGitTask("pull", {}, "正在拉取最新代码…");
        pulledLatest = true;
        return false;
      }
    }
    gitProgress.value = "正在创建提交…";
    await runGitTask("commit", { message: text, stagedOnly: commitScope.value === "staged" }, "正在创建提交…");
    commitMessage.value = "";
    try {
      if (action === "sync") { gitProgress.value = "提交已创建，正在拉取…"; await runGitTask("pull", {}, "提交已创建，正在拉取…"); }
      if (action === "push" || action === "sync") { gitProgress.value = "提交已创建，正在推送…"; await runGitTask("push", pushTaskInput(), "提交已创建，正在推送…"); }
    } catch (error) { throw new Error(`提交已创建，后续同步未完成。请刷新状态后使用推送或拉取继续，无需重复提交。\n${message(error)}`); }
  }, success);
  if (pulledLatest) ElMessage.success("已拉取最新代码，请检查变更后重新提交");
}
const commitActionLabel = computed(() => commitPrimaryAction.value === "push" ? "提交并推送" : commitPrimaryAction.value === "sync" ? "提交并同步" : commitScope.value === 'staged' ? "提交暂存内容" : "提交全部");
const commitBusy = computed(() => gitBusy.value.startsWith("commit"));
const commitPrimaryLabel = computed(() => {
  if (!commitBusy.value) return commitActionLabel.value;
  const progress = gitProgress.value;
  if (progress.includes("推送")) return "推送中…";
  if (progress.includes("拉取")) return "拉取中…";
  if (progress.includes("检查远程")) return "检查中…";
  return "提交中…";
});
const commitPrimaryHint = computed(() => {
  if (gitStatus.value?.behind && commitPrimaryAction.value !== "commit") return "本地分支落后 " + gitStatus.value.behind + " 个提交，推送前需要合并远端更新";
  const scope = commitScope.value === 'staged' ? "提交 " + stagedChanges.value.length + " 个已暂存文件" : "暂存全部 " + changes.value.length + " 个更改并提交";
  if (!gitStatus.value?.tracking) return scope + (commitPrimaryAction.value === "commit" ? "；当前分支没有上游，可在下拉中选择“提交并推送”发布分支" : "，并自动发布到远程分支");
  return scope + (commitPrimaryAction.value === "push" ? "，完成后推送到上游" : commitPrimaryAction.value === "sync" ? "，完成后先拉取再推送" : "，仅创建提交");
});
const commitActionsDisabled = computed(() => !commitCandidates.value.length || !commitMessage.value.trim() || !!conflicts.value.length || !!gitBusy.value || !!fullGitBusy.value || !!fileMutationBusy.value || gitLoading.value);
function syncRemoteName() {
  const names = workspaceRemotes.value.map(remote => remote.name);
  return names.includes("origin") ? "origin" : names[0] || "origin";
}
function pushTaskInput(): Record<string, unknown> {
  const status = gitStatus.value;
  if (!status?.branch || status.branch === "HEAD" || status.tracking) return {};
  return { remote: syncRemoteName(), branch: status.branch };
}
function commitPrimary() {
  commitDropdown.value?.handleClose();
  void commit(commitPrimaryAction.value);
}
function commitMenuAction(action: CommitAction) {
  commitDropdown.value?.handleClose();
  if (action !== "commit" && action !== "push" && action !== "sync") return;
  setCommitPrimaryAction(action);
  void commit(action);
}
async function sync(direction: "pull" | "push") {
  let stashed = false, stashChangeCount = 0, restoreConflict = false;
  let stashMessage = '';
  if (direction === "pull" && dirtyDocuments.value.length) return ElMessage.warning("请先保存或关闭未保存的文件，再拉取更新");
  await gitOperation(direction, async () => {
    try {
      if (direction === "pull" && gitStatus.value?.changes.length) {
        stashChangeCount = gitStatus.value.changes.length;
        gitProgress.value = "正在暂存工作区修改…";
        stashMessage = `Jeex Terminal 编辑器：拉取 ${gitStatus.value.tracking || gitStatus.value.branch} 前自动暂存 ${new Date().toISOString()}`;
        await runGitTask("stash", { message: stashMessage }, "正在暂存工作区修改…");
        stashed = true;
        updateGitStatus(await git.status(repository.value));
      }
      if (direction === "pull" && gitStatus.value?.tracking) {
        const remote = gitStatus.value.tracking.split("/", 1)[0];
        await runGitTask("fetch", remote ? { remote } : {}, "正在检查远程更新…");
        lastRemoteFetchAttempt = Date.now();
        updateGitStatus(await git.status(repository.value));
      }
      await runGitTask(direction, direction === "push" ? pushTaskInput() : {}, direction === "pull" ? "正在拉取更新…" : "正在推送提交…");
      if (direction === "pull" && stashed) {
        gitProgress.value = "正在恢复暂存的工作区修改…";
        try {
          await runGitTask("stash-pop", {}, "正在恢复暂存的工作区修改…");
          stashed = false;
        } catch (popError) {
          updateGitStatus(await git.status(repository.value));
          // `git stash pop` keeps the stash entry when applying it conflicts.
          // The change count tells us whether the conflict came from tracked
          // files; the UI must keep the recovery entry visible either way.
          if (gitStatus.value?.changes.length) pendingGitConflict = gitStatus.value.changes.find(isConflict);
          // Keep the accurate message below from being rewrapped by the outer
          // handler. The stash entry remains in Git because a conflicted pop
          // never removes it from the stash list.
          restoreConflict = true;
          throw new Error(`拉取已完成，但恢复本地修改时发生冲突。Git Stash“${stashMessage}”仍保留，修改没有丢失；请在三栏合并中处理冲突。\n${message(popError)}`);
        }
      }
    } catch (error) {
      if (restoreConflict) throw error;
      if (direction === "pull" && stashed) {
        try {
          updateGitStatus(await git.status(repository.value));
          if (conflicts.value.length) {
            pendingGitConflict = conflicts.value[0];
            throw new Error(`拉取或恢复本地修改时产生 ${conflicts.value.length} 个冲突。修改仍保存在最近的 Git Stash“${stashMessage}”中，处理冲突后再决定是否恢复。\n${message(error)}`);
          }
        } catch (statusError) {
          if (statusError instanceof Error && statusError.message.includes('修改仍保存在最近')) throw statusError;
        }
        throw new Error(`拉取未完成，本地修改已保存在最近的 Git Stash“${stashMessage}”中。请刷新状态后重试，或在终端使用 git stash list 查看。\n${message(error)}`);
      }
      throw error;
    }
  }, direction === "pull" ? stashChangeCount ? "已拉取更新并恢复本地修改" : "已拉取更新" : "已推送提交");
}
async function syncAll() {
  const status = gitStatus.value;
  if (!status) return;
  if (status.behind) { await sync("pull"); return; }
  if (status.ahead || (!status.tracking && status.branch && status.branch !== "HEAD")) { await sync("push"); return; }
  if (!status.tracking) return ElMessage.warning("当前分支没有上游分支，请先发布分支或在 Git 管理中设置远程仓库");
  await gitOperation("fetch", () => runGitTask("fetch", {}, "正在获取远程更新…"), "已获取远程更新");
}
function toggleGitChangeView() {
  gitChangeView.value = gitChangeView.value === "tree" ? "list" : "tree";
}
async function loadBranches() {
  if (!repository.value || branchLoading.value) return;
  branchLoading.value = true; branchError.value = "";
  try {
    const [branches, remotes, overview] = await Promise.all([git.branches(repository.value), git.remotes(repository.value), git.branchOverview(repository.value).catch(() => undefined)]);
    workspaceBranches.value = branches;
    workspaceRemotes.value = remotes;
    workspaceBranchOverview.value = overview;
    branchesLoaded.value = true;
    const currentBranch = branches.find(item => item.current && !item.remote)?.name || gitStatus.value?.branch;
    if (currentBranch) rememberWorkspaceBranch(currentBranch);
  }
  catch (error) { branchError.value = message(error); }
  finally { branchLoading.value = false; }
}
async function branchMergePreview(item: GitBranchInfo) {
  if (!repository.value) throw new Error("当前目录不是 Git 仓库");
  const snapshot = await git.branchOverview(repository.value, undefined, item.name);
  workspaceBranchOverview.value = snapshot;
  if (!snapshot.preview) throw new Error("无法读取来源分支相对当前分支的差异");
  return snapshot.preview;
}
const autoFetchedRemoteRepositories = new Set<string>();
async function fetchWorkspaceBranches() {
  if (!repository.value || branchFetching.value || gitBusy.value) return;
  if (!workspaceRemotes.value.length) {
    ElMessage.warning("当前仓库还没有配置远程仓库，请先在 Git 管理中添加远程。");
    return;
  }
  branchFetching.value = true;
  try {
    await runGitTask("fetch", {}, "正在获取远程分支…");
    await loadBranches();
    ElMessage.success("已获取远程分支");
  } catch (error) {
    ElMessage.error(message(error));
  } finally {
    branchFetching.value = false;
  }
}
async function toggleBranchPopover() {
  if (branchPopoverOpen.value) { branchPopoverOpen.value = false; return; }
  await loadBranches();
  if (!branchesLoaded.value && branchError.value) {
    ElMessage.error(branchError.value);
    return;
  }
  // 刚添加的远程在本地还没有任何远程跟踪引用，首次打开分支面板时自动抓取一次。
  const repo = repository.value;
  if (repo && workspaceRemotes.value.length && !workspaceBranches.value.some(item => item.remote) && !autoFetchedRemoteRepositories.has(repo)) {
    autoFetchedRemoteRepositories.add(repo);
    void fetchWorkspaceBranches();
  }
  branchPopoverOpen.value = true;
}
async function switchWorkspaceBranch(item: GitBranchInfo, mode: "sync" | "plain" = "sync") {
  if (item.current || gitBusy.value || fullGitBusy.value || fileMutationBusy.value) return;
  if (dirtyDocuments.value.length) { ElMessage.warning("请先保存或关闭未保存的文件，再切换分支"); return; }
  const localName = item.remote ? item.name.slice(item.name.indexOf("/") + 1) : item.name;
  const existing = item.remote ? localBranches.value.find(branch => branch.name === localName || branch.upstream === item.name) : undefined;
  const targetName = existing?.name || localName;
  const changeCount = mode === "sync" ? (gitStatus.value?.changes.length || 0) : 0;
  if (changeCount) {
    try {
      await ElMessageBox.confirm(
        "工作区有 " + changeCount + " 个未提交修改。切换前会自动暂存，更新目标分支后再恢复；恢复冲突时暂存记录会保留。",
        "切换并同步 " + targetName,
        { confirmButtonText: "暂存并切换", cancelButtonText: "取消", closeOnClickModal: false },
      );
    } catch { return; }
  }
  branchPopoverOpen.value = false;
  let stashMessage = "";
  let switched = false;
  await gitOperation(
    "switch-branch",
    async () => {
      const root = repository.value;
      if (!root) return false;
      const capabilities = await git.capabilities(root).catch(() => undefined);
      const fallback = capabilities?.capabilities.switch === false;
      try {
        if (changeCount) {
          stashMessage = "Jeex Terminal 编辑器：切换到 " + targetName + " 前自动暂存 " + new Date().toISOString();
          gitProgress.value = "正在暂存工作区修改…";
          await runGitTask("stash", { message: stashMessage }, "正在暂存工作区修改…");
        }
        await runGitTask(fallback ? "checkout" : "switch", item.remote && !existing ? { branch: item.name, track: true } : { branch: existing?.name || item.name }, "正在切换到 " + targetName + "…");
        switched = true;
        if (mode !== "sync") return;
        updateGitStatus(await git.status(root));
        if (!workspaceRemotes.value.length) return;
        gitProgress.value = "正在获取 " + targetName + " 的远程更新…";
        try { await runGitTask("fetch", {}, "正在获取 " + targetName + " 的远程更新…"); }
        catch { return; }
        const current = await git.status(root);
        updateGitStatus(current);
        if (current.tracking && current.behind > 0) await runGitTask("pull", {}, "正在更新 " + targetName + "…");
      } catch (error) {
        if (stashMessage) throw new Error("切换分支未完成，本地修改已保存在 Git Stash“" + stashMessage + "”中，可在终端使用 git stash list 查看。\n" + message(error));
        throw error;
      }
    },
    mode === "sync" ? "已切换到 " + targetName + " 并同步最新代码" : "已切换到 " + targetName,
  );
  if (switched && stashMessage) {
    if (conflicts.value.length) {
      ElMessage.warning("已切换分支，但工作区存在冲突。本地修改保留在 Git Stash“" + stashMessage + "”中。");
    } else {
      gitProgress.value = "正在恢复暂存的工作区修改…";
      try { await runGitTask("stash-pop", {}, "正在恢复暂存的工作区修改…"); }
      catch (popError) {
        updateGitStatus(await git.status(repository.value));
        pendingGitConflict = conflicts.value[0];
        ElMessage.error("已切换分支，但恢复本地修改时发生冲突。Git Stash“" + stashMessage + "”仍保留，修改没有丢失。\n" + message(popError));
      }
    }
  }
  await loadBranches();
}

function rememberWorkspaceBranch(name: string) {
  if (!repository.value || name === "HEAD" || name.startsWith("(") || name === lastRecordedWorkspaceBranch) return;
  lastRecordedWorkspaceBranch = name;
  const next = rememberRecentBranch(recentWorkspaceBranches.value, name);
  recentWorkspaceBranches.value = writeRecentBranches(localStorage, useAuthStore().user?.id || "local", host.id, repository.value, next);
}
function loadRecentWorkspaceBranches(force = false) {
  if (!repository.value || (!force && recentWorkspaceRepository === repository.value)) return;
  const repositoryChanged = recentWorkspaceRepository !== repository.value;
  recentWorkspaceRepository = repository.value;
  if (repositoryChanged) lastRecordedWorkspaceBranch = "";
  recentWorkspaceBranches.value = readRecentBranches(localStorage, useAuthStore().user?.id || "local", host.id, repository.value);
}
function branchOverviewFor(name: string, remote = false) {
  return (remote ? workspaceBranchOverview.value?.remote : workspaceBranchOverview.value?.local)?.find(item => item.name === name);
}
async function createWorkspaceBranch(item?: GitBranchInfo) {
  const source = item?.name || gitStatus.value?.branch || "HEAD";
  let name: string;
  try {
    const result = await ElMessageBox.prompt(`将基于“${source}”创建并切换到新分支。`, "新建分支", { confirmButtonText: "创建并切换", cancelButtonText: "取消", inputPlaceholder: "例如 feature/search", inputValidator: value => Boolean(value?.trim()) || "请输入分支名称", closeOnClickModal: false });
    name = result.value.trim();
  } catch { return; }
  branchPopoverOpen.value = false;
  await gitOperation("create-branch", () => runGitTask("create-branch", { branch: name, from: source }, `正在从 ${source} 创建 ${name}…`), `已从 ${source} 创建并切换到 ${name}`);
  await loadBranches();
}
async function showBranchMenu(event: MouseEvent, item: GitBranchInfo) {
  event.preventDefault(); event.stopPropagation();
  closeTabMenu();
  branchMenu.value = { item, x: event.clientX, y: event.clientY };
  await nextTick();
  if (branchMenu.value && branchMenuElement.value) {
    const position = contextMenuPosition(branchMenu.value, branchMenuElement.value);
    branchMenu.value = { ...branchMenu.value, ...position };
    branchMenuElement.value.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus({ preventScroll: true });
  }
}
async function runBranchMenu(action: 'switch' | 'switch-sync' | 'create' | 'merge' | 'delete') {
  const item = branchMenu.value?.item;
  branchMenu.value = undefined;
  if (!item) return;
  if (action === 'switch') { await switchWorkspaceBranch(item, 'plain'); return; }
  if (action === 'switch-sync') { await switchWorkspaceBranch(item, 'sync'); return; }
  if (action === 'create') { await createWorkspaceBranch(item); return; }
  branchPopoverOpen.value = false;
  if (dirtyDocuments.value.length) { ElMessage.warning('请先保存或关闭未保存的文件，再执行分支操作'); return; }
  if (action === 'merge') {
    const current = gitStatus.value?.branch;
    if (!current || item.current) return;
    if (gitBusy.value || fullGitBusy.value || fileMutationBusy.value) { ElMessage.info('请等待当前操作完成后重试'); return; }
    let preview;
    try { preview = await branchMergePreview(item); }
    catch (error) { ElMessage.error(error instanceof Error ? error.message : "无法读取分支差异"); return; }
    pendingMergePreview.value = { item, current, preview };
    return;
  }
  if (item.remote) {
    const parts = gitRemoteBranchParts(item.name, workspaceRemotes.value);
    if (!parts) { ElMessage.error('无法识别该远程分支所属的远程仓库，请刷新分支后重试'); return; }
    const { remote: remoteName, branch: remoteBranch } = parts;
    try {
      await ElMessageBox.confirm(`从远程仓库“${remoteName}”永久删除分支“${remoteBranch}”？此操作会删除远端引用。`, '删除远程分支', { confirmButtonText: '删除远程分支', cancelButtonText: '取消', type: 'error', closeOnClickModal: false });
    } catch { return; }
    await gitOperation('delete-remote-branch', async () => { await runGitTask('push', { remote: remoteName, branch: remoteBranch, delete: true }, `正在删除远程分支 ${item.name}…`); }, '远程分支已删除');
    await loadBranches();
    return;
  }
  if (item.current) { ElMessage.warning('当前分支不能删除'); return; }
  try {
    await ElMessageBox.confirm(`删除本地分支“${item.name}”？只允许删除已合并提交；未合并分支会被 Git 拒绝并保留。`, '删除本地分支', { confirmButtonText: '删除分支', cancelButtonText: '取消', type: 'warning', closeOnClickModal: false });
  } catch { return; }
  await gitOperation('delete-branch', () => runGitTask('delete-branch', { branch: item.name }, `正在删除 ${item.name}…`), `已删除 ${item.name}`);
  await loadBranches();
}
async function branchMenuAction(action: 'switch' | 'switch-sync' | 'create' | 'merge' | 'delete') {
  await runBranchMenu(action);
  closeBranchMenu();
}
const mergeDialogOpen = ref(false);
const pendingMergePreview = ref<{ item: GitBranchInfo; current: string; preview: GitBranchMergePreview } | null>(null);
function closeMergePreview() { pendingMergePreview.value = null; }
async function confirmPendingMerge() {
  const pending = pendingMergePreview.value;
  pendingMergePreview.value = null;
  if (!pending) return;
  if (gitBusy.value || fullGitBusy.value || fileMutationBusy.value) { ElMessage.info('请等待当前操作完成后重试'); return; }
  const { item, current } = pending;
  await gitOperation('merge-branch', () => runGitTask('merge', { branch: item.name }, '正在合并 ' + item.name + ' 到 ' + current + '…'), '已将 ' + item.name + ' 合并到 ' + current);
}
async function openMergeBranchDialog() {
  if (!repository.value) return ElMessage.warning("当前目录不是 Git 仓库");
  if (dirtyDocuments.value.length) return ElMessage.warning("请先保存或关闭未保存的文件，再合并分支");
  if (conflicts.value.length) return ElMessage.warning("请先处理当前的合并冲突");
  if (gitBusy.value || fullGitBusy.value || fileMutationBusy.value) return ElMessage.info("请等待当前操作完成后重试");
  await loadBranches();
  mergeDialogOpen.value = true;
}
async function localBranchExists(name: string) {
  if (!repository.value) return false;
  try { await git.rootCommand(repository.value, `rev-parse --verify --quiet ${shellQuote(`refs/heads/${name}`)}`); return true; }
  catch { return false; }
}
async function branchUpstream(name: string) {
  if (!repository.value) return "";
  try { return (await git.rootCommand(repository.value, `rev-parse --abbrev-ref --symbolic-full-name ${shellQuote(`${name}@{upstream}`)}`)).trim(); }
  catch { return ""; }
}
async function remoteBranchRef(name: string, preferred = "") {
  if (!repository.value) return "";
  const rank = (remote: string) => (remote === preferred ? 0 : remote === "origin" ? 1 : 2);
  const candidates = [...workspaceRemotes.value].sort((left, right) => rank(left.name) - rank(right.name));
  for (const item of candidates) {
    try {
      await git.rootCommand(repository.value, `rev-parse --verify --quiet ${shellQuote(`refs/remotes/${item.name}/${name}`)}`);
      return `${item.name}/${name}`;
    } catch { /* try the next remote */ }
  }
  return "";
}
async function switchBranchForMerge(root: string, name: string, progress: string) {
  const capabilities = await git.capabilities(root).catch(() => undefined);
  const fallback = capabilities?.capabilities.switch === false;
  await runGitTask(fallback ? "checkout" : "switch", { branch: name }, progress);
}
async function mergeIntoBranch(payload: { target: string; remote: boolean; push: boolean }) {
  if (props.locked || disposed) return;
  const source = gitStatus.value?.branch;
  if (!source || source === "HEAD") return ElMessage.warning("当前不在任何分支上，无法合并");
  if (gitBusy.value || fullGitBusy.value || fileMutationBusy.value) return ElMessage.info("请等待当前操作完成后重试");
  if (dirtyDocuments.value.length) return ElMessage.warning("请先保存或关闭未保存的文件，再合并分支");
  if (conflicts.value.length) return ElMessage.warning("请先处理当前的合并冲突");
  const trackedChanges = (gitStatus.value?.changes || []).filter(change => change.index !== "?" || change.worktree !== "?");
  if (trackedChanges.length) return ElMessage.warning("工作区有未提交的修改，请先提交或暂存后再合并分支");
  const parts = payload.remote ? gitRemoteBranchParts(payload.target, workspaceRemotes.value) : undefined;
  if (payload.remote && !parts) return ElMessage.error("无法识别该远程分支所属的远程仓库，请刷新分支后重试");
  const target = parts?.branch || payload.target;
  if (target === source) return ElMessage.info("来源分支和目标分支相同，无需合并");
  await gitOperation("merge-into", async () => {
    if (!repository.value) throw new Error("当前目录不是 Git 仓库");
    const root = repository.value;
    if (payload.remote && !(await localBranchExists(target))) {
      gitProgress.value = `正在创建本地跟踪分支 ${target}…`;
      await git.rootCommand(root, `branch --track ${shellQuote(target)} ${shellQuote(`refs/remotes/${payload.target}`)}`);
    }
    gitProgress.value = `正在切换到 ${target}…`;
    await switchBranchForMerge(root, target, `正在切换到 ${target}…`);
    const switched = await git.status(root);
    updateGitStatus(switched);
    try {
      let upstream = switched.tracking;
      if (!upstream && workspaceRemotes.value.length) {
        gitProgress.value = "正在获取远程分支信息…";
        await runGitTask("fetch", {}, "正在获取远程分支信息…");
        upstream = await remoteBranchRef(target, parts?.remote);
        if (upstream) await git.rootCommand(root, `branch --set-upstream-to=${shellQuote(upstream)} ${shellQuote(target)}`);
      }
      if (upstream) {
        gitProgress.value = `正在拉取 ${upstream} 的最新代码…`;
        await runGitTask("pull", {}, `正在拉取 ${upstream} 的最新代码…`);
        updateGitStatus(await git.status(root));
      }
    } catch (error) {
      // Nothing has been merged yet, so return to the original branch.
      try { await switchBranchForMerge(root, source, `已切回 ${source}…`); } catch { /* stay on the target branch */ }
      throw new Error(`拉取目标分支最新代码失败，已停止合并。\n${message(error)}`);
    }
    gitProgress.value = `正在把 ${source} 合并到 ${target}…`;
    await runGitTask("merge", { branch: source }, `正在把 ${source} 合并到 ${target}…`);
    updateGitStatus(await git.status(root));
    if (payload.push) {
      gitProgress.value = `正在推送 ${target}…`;
      const tracking = await branchUpstream(target);
      try {
        if (tracking) await runGitTask("push", {}, `正在推送 ${target}…`);
        else {
          const remote = workspaceRemotes.value.some(item => item.name === "origin") ? "origin" : workspaceRemotes.value[0]?.name;
          if (!remote) throw new Error("没有可用于推送的远程仓库");
          await runGitTask("push", { remote, branch: target }, `正在推送 ${target} 到 ${remote}…`);
        }
      } catch (error) {
        throw new Error(`已把 ${source} 合并到 ${target}，但推送失败。\n${message(error)}`);
      }
    }
    // The target branch was only checked out for the merge; bring the editor
    // back to the branch the user was working on.
    try { await switchBranchForMerge(root, source, `合并完成，正在切回 ${source}…`); }
    catch { ElMessage.warning(`合并已完成，但未能切回 ${source}，当前停留在 ${target}`); }
  }, `已将 ${source} 合并到 ${target}${payload.push ? " 并推送" : ""}`);
  await loadBranches();
}
async function beforeFullGitOperation() {
  if (gitBusy.value || fileMutationBusy.value) return false;
  if (dirtyDocuments.value.length) { ElMessage.warning("请先保存或关闭未保存的文件，再进行仓库操作"); return false; }
  return true;
}
async function openGitManager(tab: "status" | "history" | "branches" = "status", conflict?: GitChange) {
  gitConflict.value = conflict;
  gitTab.value = tab;
  gitDialogOpen.value = true;
  await nextTick();
  fullGitRef.value?.selectTab(tab);
}
async function generateCommitMessage() {
  if (!repository.value || gitBusy.value || fullGitBusy.value || fileMutationBusy.value || gitLoading.value) return;
  if (conflicts.value.length) { ElMessage.warning("请先处理合并冲突，再生成提交说明"); return; }
  if (!changes.value.length) { ElMessage.warning("没有可分析的代码变更"); return; }
  aiCommitLoading.value = true; gitBusy.value = "ai-commit";
  const controller = new AbortController();
  aiCommitController = controller; aiCommitMetrics.value = undefined;
  try {
    if (!(await git.connect()).aiConfigured) { ElMessage.warning("请先在设置中配置 AI 模型"); return; }
    controller.signal.throwIfAborted();
    const result = await git.generateCommitMessage(repository.value, controller.signal);
    controller.signal.throwIfAborted();
    commitMessage.value = result.message;
    aiCommitMetrics.value = result.metrics;
    ElMessage.success("已生成提交说明，可编辑后提交");
  } catch (error) { if (!controller.signal.aborted) ElMessage.error(message(error)); }
  finally { aiCommitController = undefined; aiCommitLoading.value = false; gitBusy.value = ""; }
}
async function loadProjectSymbols(force = false) {
  if (projectSymbolsLoading.value) return;
  if (!force && projectSymbolResult && !repository.value) return;
  symbolController?.abort();
  symbolController = new AbortController();
  const signal = symbolController.signal;
  projectSymbolsLoading.value = true; projectSymbolsError.value = ""; projectSymbolsLimited.value = false;
  try {
    if (!repository.value) {
      if (!indexDone.value || !indexedFiles.value.length) await indexFiles();
      if (signal.aborted) return;
      const candidates = indexedFiles.value.filter(entry => {
      const language = codeLanguageId(entry.path);
      return language !== "plaintext" && !["yaml", "toml", "properties"].includes(language);
      }).slice(0, 250);
      projectSymbolsLimited.value = indexedFiles.value.length > candidates.length;
      const results: ProjectSymbolResult[] = [];
      let cursor = 0;
      const worker = async () => {
        while (!signal.aborted) {
          const index = cursor++;
          if (index >= candidates.length) return;
          const entry = candidates[index]!;
          try {
            const text = await files.read(entry.path);
            if (text.truncated || text.content.length > 256 * 1024) { projectSymbolsLimited.value = true; return; }
            const symbols = extractCodeSymbols(text.content, codeLanguageId(entry.path));
            results.push(...symbols.slice(0, 120).map(symbol => ({ ...symbol, path: entry.path })));
          } catch { /* A removed or unreadable file does not stop project symbols. */ }
        }
      };
      await Promise.all(Array.from({ length: Math.min(6, candidates.length) }, worker));
      if (signal.aborted) return;
      projectSymbolResult = results.sort((left, right) => left.path.localeCompare(right.path) || left.line - right.line).slice(0, 3000);
      projectSymbolsLimited.value ||= results.length > projectSymbolResult.length;
      projectSymbols.value = projectSymbolResult;
      return;
    }
    const query = projectSymbolQuery.value.trim();
    const response = await api<{ root: string; version: string; symbols: ProjectSymbolResult[]; limited: boolean; total: number }>(`/api/sftp/${encodeURIComponent(host.id)}/symbols?${new URLSearchParams({ root: repository.value, session: sessionId, query, ...(force ? { refresh: '1' } : {}) })}`, { signal });
    if (signal.aborted) return;
    projectSymbolResult = response.symbols;
    projectSymbolVersion = response.version;
    projectSymbolsLimited.value = response.limited;
    projectSymbols.value = response.symbols;
  } catch (error) {
    if (!signal.aborted) projectSymbolsError.value = message(error);
  } finally { if (symbolController?.signal === signal) { projectSymbolsLoading.value = false; symbolController = undefined; } }
}
function selectSymbolScope(scope: 'file' | 'project') {
  symbolScope.value = scope;
  if (scope === 'project') void loadProjectSymbols();
}
function openProjectSymbol(symbol: ProjectSymbolResult) { void openFile(symbol.path, undefined, { line: symbol.line, column: symbol.column }); }
const diffRequests = new WeakMap<DiffDocument, number>();
async function loadDiff(doc: DiffDocument, force = false) {
  if (!doc.change || !doc.group) return;
  const request = (diffRequests.get(doc) || 0) + 1;
  diffRequests.set(doc, request);
  if (force) doc.largeAccepted = true;
  doc.loading = true; doc.error = "";
  try {
    const change = doc.change;
    const leftRevision = doc.group === "worktree" ? "0" : "HEAD";
    const leftPath = doc.group === "worktree" ? change.path : change.originalPath || change.path;
    const remotePath = joinRemotePath(repository.value, change.path);
    const deleted = change.worktree === "D" || (change.index === "D" && change.worktree === " ");
    const [leftInfo, rightInfo] = await Promise.all([
      change.index === "?" ? emptyDiffFile() : git.fileInfo(repository.value, leftPath, leftRevision),
      doc.group === "staged" ? git.fileInfo(repository.value, change.path, "0") : deleted ? emptyDiffFile() : files.info(remotePath),
    ]);
    if (request !== diffRequests.get(doc)) return;
    const preview = { left: { ...leftInfo, imageURL: git.imageURL(repository.value, leftPath, leftRevision) },
      right: { ...rightInfo, imageURL: doc.group === "staged" ? git.imageURL(repository.value, change.path, "0") : files.imageURL(remotePath),
        ...(doc.group !== "staged" ? { downloadURL: files.downloadURL(remotePath) } : {}) } };
    if (needsDiffPreview(preview) && (!doc.largeAccepted || !canLoadDiff(preview))) { doc.preview = preview; return; }
    doc.preview = undefined;
    if (doc.group === "staged") {
      const [left, right] = await Promise.all([
        git.blob(repository.value, change.originalPath || change.path, "HEAD"),
        git.blob(repository.value, change.path, "0"),
      ]);
      if (request !== diffRequests.get(doc)) return;
      doc.left = left.content; doc.right = right.content; doc.leftExists = left.exists; doc.rightExists = right.exists; doc.version = undefined;
    } else if (doc.group === "worktree") {
      const [left, right] = await Promise.all([
        change.index === "?" ? Promise.resolve({ content: "", exists: false }) : git.blob(repository.value, change.path, "0"),
        change.worktree === "D" ? Promise.resolve({ content: "", version: "" }) : files.read(joinRemotePath(repository.value, change.path)),
      ]);
      if (request !== diffRequests.get(doc)) return;
      doc.left = left.content; doc.right = right.content; doc.leftExists = left.exists; doc.rightExists = change.worktree !== "D"; doc.version = right.version;
    } else {
      const deleted = change.worktree === "D" || (change.index === "D" && change.worktree === " ");
      const [left, right] = await Promise.all([
        change.index === "?" ? Promise.resolve({ content: "", exists: false }) : git.blob(repository.value, change.originalPath || change.path, "HEAD"),
        deleted ? Promise.resolve({ content: "", version: "" }) : files.read(joinRemotePath(repository.value, change.path)),
      ]);
      if (request !== diffRequests.get(doc)) return;
      doc.left = left.content; doc.right = right.content; doc.leftExists = left.exists; doc.rightExists = !deleted; doc.version = right.version;
    }
  } catch (error) { if (request === diffRequests.get(doc)) doc.error = message(error); }
  finally { if (request === diffRequests.get(doc)) doc.loading = false; }
}
async function openDiff(change: GitChange, group: "staged" | "worktree" | "changes" = "changes") {
  const doc = reactive<DiffDocument>({ id: `diff:${group}:${change.path}`, kind: "diff", path: change.path, group, change,
    left: "", right: "", leftLabel: group === "staged" || group === "changes" ? "HEAD · 提交版本" : "Index · 暂存区",
    rightLabel: group === "staged" ? "Index · 已暂存" : "Working Tree · 远程文件", loading: true, error: "" });
  diffPreview.value = doc; diffOpen.value = true;
  await loadDiff(doc);
}
async function compareRemote(doc: FileDocument) {
  try {
    const remote = await files.read(doc.path);
    diffPreview.value = { id: `remote:${doc.path}`, kind: "diff", path: doc.path, left: remote.content, right: doc.content,
      leftLabel: "当前远程版本", rightLabel: "编辑器未保存内容", loading: false, error: "" };
    diffOpen.value = true;
  } catch (error) { ElMessage.error(message(error)); }
}
function editComparedFile() {
  const doc = diffPreview.value;
  if (!doc) return;
  diffOpen.value = false;
  void openFile(doc.group ? joinRemotePath(repository.value, doc.path) : doc.path);
}
async function indexFiles(force = false) {
  if (indexing.value || (indexDone.value && !force)) return;
  indexController?.abort();
  indexController = new AbortController();
  const signal = indexController.signal;
  indexing.value = true; indexError.value = ""; indexLimited.value = false;
  indexProgress.value = { directories: 0, files: 0, mode: force ? "正在重新建立索引" : "正在读取 Git 文件清单", ignored: ".git、node_modules、build、dist、缓存目录" };
  const cached = force ? undefined : await loadWorkspaceFileIndex(stateKey).catch(() => undefined);
  if (cached?.entries.length) {
    indexedFiles.value = cached.entries;
    indexLimited.value = cached.limited;
    indexProgress.value = { ...indexProgress.value, files: cached.entries.length, mode: cached.stale ? "正在后台更新缓存索引" : "已从本地缓存恢复 Git 索引" };
    indexDone.value = !cached.stale;
    if (!cached.stale) { indexing.value = false; return; }
  } else indexedFiles.value = [];
  try {
    try {
      const listing = await git.files(props.rootPath, 20000, signal);
      if (signal.aborted) return;
      indexedFiles.value = listing.files.map(path => ({ name: fileName(path), path: joinRemotePath(props.rootPath, path), size: 0, mode: "100644", directory: false, symlink: false, modifiedAt: "" }));
      indexLimited.value = listing.limited;
      indexProgress.value = { ...indexProgress.value, files: listing.files.length, mode: listing.limited ? "Git 文件数量达到上限" : "Git 索引已完成" };
      indexDone.value = true;
      void addWorkspaceFileIndex(stateKey, props.rootPath, indexedFiles.value.map(entry => ({ ...entry })), listing.limited);
      return;
    } catch (error) {
      if (signal.aborted) return;
      if (!(error instanceof ApiError && error.body.code === "not_git_repository")) indexError.value = "Git 索引不可用，正在改用目录扫描";
    }
    const queue = [props.rootPath];
    const ignored = new Set([".git", "node_modules", "vendor", ".venv", "__pycache__", "dist", "build", ".next", "target"]);
    let visited = 0;
    while (queue.length && visited < 150 && indexedFiles.value.length < 5000 && !signal.aborted) {
      const batch = queue.splice(0, Math.min(4, 150 - visited)); visited += batch.length;
      indexProgress.value = { ...indexProgress.value, directories: visited, files: indexedFiles.value.length, mode: "正在扫描当前目录" };
      const listings = await Promise.allSettled(batch.map(path => files.list(path, signal)));
      for (const listing of listings) {
        if (signal.aborted) return;
        if (listing.status === "rejected") { indexError.value = "部分目录无法读取，搜索结果可能不完整"; continue; }
        for (const entry of listing.value.entries) {
          if (entry.symlink) continue;
          if (entry.directory) { if (!ignored.has(entry.name)) queue.push(entry.path); }
          else if (indexedFiles.value.length < 5000) indexedFiles.value.push(entry);
          else indexLimited.value = true;
        }
      }
    }
    indexProgress.value = { ...indexProgress.value, directories: visited, files: indexedFiles.value.length, mode: queue.length ? "扫描达到上限，已有结果仍可搜索" : "目录索引已完成" };
    indexLimited.value ||= queue.length > 0;
    indexDone.value = true;
    void addWorkspaceFileIndex(stateKey, props.rootPath, indexedFiles.value.map(entry => ({ ...entry })), indexLimited.value);
  } finally {
    if (!signal.aborted) indexing.value = false;
  }
}
const hunkAllowed = computed(() => { const change = diffPreview.value?.change; return !!change && !change.originalPath && !isConflict(change) && !["R", "C"].includes(change.index) && !["R", "C"].includes(change.worktree); });
async function applyHunk(hunk: CodeHunk, action: "stage" | "unstage" | "discard") {
  const doc = diffPreview.value;
  if (!doc?.change || !doc.group || !hunkAllowed.value) return;
  const path = joinRemotePath(repository.value, doc.path);
  if (action === "discard" && dirtyDocuments.value.some(file => file.path === path)) { ElMessage.warning("请先保存或关闭该文件的未保存内容，再丢弃远程修改"); return; }
  if (action === "discard") {
    try { await ElMessageBox.confirm(`丢弃“${doc.path}”第 ${hunk.index + 1} 块修改？只恢复此块，其余修改保留。`, "丢弃修改块", { confirmButtonText: "丢弃此块", cancelButtonText: "取消", type: "warning", closeOnClickModal: false }); } catch { return; }
  }
  await gitOperation(`hunk-${action}`, async () => {
    // Never apply coordinates to a changed source snapshot.
    if (action === "unstage") {
      const head = await git.blob(repository.value, doc.change!.originalPath || doc.path, "HEAD");
      if (head.content !== doc.left || head.exists !== doc.leftExists) throw new Error(`第 ${hunk.index + 1}/${hunk.total} 块无法取消暂存：提交版本已变化，请刷新对比后重试`);
      const content = replaceCodeHunk(doc.left, doc.right, hunk, true);
      await git.editIndex(repository.value, doc.path, doc.right, !!doc.rightExists, content, !doc.leftExists && content === "");
    } else {
      const current = doc.rightExists ? await files.read(path) : undefined;
      if ((current?.content || "") !== doc.right || (doc.version && current?.version !== doc.version)) throw new Error(`第 ${hunk.index + 1}/${hunk.total} 块无法${action === 'stage' ? '暂存' : '丢弃'}：远程文件已变化，请刷新对比后重试`);
      if (action === "stage") {
        const content = replaceCodeHunk(doc.left, doc.right, hunk);
        await git.editIndex(repository.value, doc.path, doc.left, !!doc.leftExists, content, !doc.rightExists && content === "");
      } else {
        const base = doc.group === "changes"
          ? await git.blob(repository.value, doc.change!.originalPath || doc.path, "HEAD")
          : await git.blob(repository.value, doc.path, "0");
        if (base.content !== doc.left || base.exists !== doc.leftExists) throw new Error(`第 ${hunk.index + 1}/${hunk.total} 块无法丢弃：${doc.group === "changes" ? "提交" : "暂存"}版本已变化，请刷新对比后重试`);
        const content = replaceCodeHunk(doc.left, doc.right, hunk, true);
        if (!current) await files.upload(path, new Blob([content], { type: "text/plain; charset=utf-8" }));
        else await files.save(path, content, current.version, !content);
      }
    }
  }, action === "stage" ? `已暂存文件“${doc.path}”第 ${hunk.index + 1}/${hunk.total} 块` : action === "unstage" ? `已取消暂存文件“${doc.path}”第 ${hunk.index + 1}/${hunk.total} 块` : `已丢弃文件“${doc.path}”第 ${hunk.index + 1}/${hunk.total} 块`);
  if (gitOperationError.value) reportProblem('Git', path, `${action === 'stage' ? '暂存' : action === 'unstage' ? '取消暂存' : '丢弃'}第 ${hunk.index + 1}/${hunk.total} 块失败：${gitOperationError.value}`, 'error', 1, 1, `git-hunk:${doc.path}:${hunk.index}:${action}`);
}
function recoverDrafts() {
  for (const doc of recoveryDocuments.value) {
    const draft = doc.recovery!;
    const changed = doc.version !== draft.version;
    doc.content = draft.draft!; doc.saved = draft.saved ?? doc.saved;
    doc.version = draft.version || doc.version; doc.conflict = changed || !!doc.error; doc.error = ""; doc.recovery = undefined;
  }
  persistWorkspace();
}
async function saveMissingAsNew(doc: FileDocument) {
  const destination = await ElMessageBox.prompt("远程文件已不存在。请输入新的远程文件路径。", "另存为新文件", {
    confirmButtonText: "另存为", cancelButtonText: "取消", inputValue: doc.path, inputPattern: /^\/.*\/[^/]+$/, inputErrorMessage: "请输入以 / 开头且包含文件名的绝对路径",
  }).catch(() => undefined);
  if (!destination) return;
  const path = destination.value.trim();
  if (path === doc.path) { ElMessage.warning("新路径不能与原路径相同"); return; }
  const content = doc.content;
  try {
    await files.create(path);
    await files.upload(path, new Blob([content], { type: "text/plain; charset=utf-8" }));
    ElMessage.success("当前内容已另存为新文件");
    doc.path = path; doc.saved = content; doc.conflict = false; doc.remoteChanged = false; doc.remoteMissing = false; doc.saveError = "";
    await loadDocument(doc);
    invalidateIndex(); fileTree.value?.refresh();
  } catch (error) { ElMessage.error(message(error)); }
}
async function restoreMissingHistory() {
  const doc = activeDocument.value;
  if (!doc?.remoteMissing) return;
  historyOpen.value = true;
  await refreshStorageUsage();
}
async function discardDrafts() {
  try { await ElMessageBox.confirm(`丢弃 ${recoveryDocuments.value.length} 份本地草稿？远程文件保持原样。`, "丢弃恢复草稿", { confirmButtonText: "丢弃草稿", cancelButtonText: "取消", closeOnClickModal: false }); } catch { return; }
  for (const doc of recoveryDocuments.value) doc.recovery = undefined;
  persistWorkspace();
}
function persistWorkspace() {
  if (restoring.value) return;
  const drafts: StoredWorkspaceDraft[] = documents.value.filter((doc): doc is FileDocument => doc.kind === 'file' && (isDirty(doc) || Boolean(doc.recovery))).map(doc => ({
    workspace: stateKey, path: doc.path,
    draft: doc.recovery?.draft ?? doc.content,
    saved: doc.recovery?.saved ?? doc.saved,
    version: doc.recovery?.version ?? doc.version,
    updatedAt: Date.now(),
  }));
  void saveWorkspaceDrafts(stateKey, drafts).then(() => { if (storageError.value === 'IndexedDB 草稿备份失败，请保存远程文件。') storageError.value = ''; }).catch(() => { storageError.value = 'IndexedDB 草稿备份失败，请保存远程文件。'; });
  try {
    saveWorkspaceState(stateKey, { documents: documents.value.map(doc => ({ path: doc.path, line: doc.line, column: doc.column, scroll: doc.scroll, language: doc.language, indent: doc.indent, markdownPreview: doc.markdownPreview })), activePath: activeDocument.value?.path || "", panel: panel.value, panelOpen: panelOpen.value, width: panelWidth.value, gitView: gitChangeView.value, expanded: expandedPaths.value, terminalOpen: terminalOpen.value, terminalHeight: terminalBounds.value.height, terminalBounds: terminalBounds.value, commitMessage: commitMessage.value });
  } catch { storageError.value = "浏览器工作区元数据存储空间不足；草稿备份仍在尝试写入 IndexedDB。"; }
}
function schedulePersist() { window.clearTimeout(persistenceTimer); if (!restoring.value) persistenceTimer = window.setTimeout(persistWorkspace, 400); }
async function restoreWorkspace() {
  try {
    const indexedDrafts = await listWorkspaceDrafts(stateKey).catch(() => []);
    const legacyDrafts: StoredWorkspaceDraft[] = [];
    for (const saved of remembered.documents || []) {
      if (!withinRemotePath(props.rootPath, saved.path)) continue;
      await openFile(saved.path);
      const doc = documents.value.find(doc => doc.path === saved.path);
      if (!doc) continue;
      doc.line = saved.line || 1; doc.column = saved.column || 1; doc.scroll = saved.scroll || 0; doc.language = saved.language; doc.indent = saved.indent || doc.indent; doc.markdownPreview = saved.markdownPreview;
      if (typeof saved.draft === "string") { doc.recovery = saved; legacyDrafts.push({ workspace: stateKey, path: saved.path, draft: saved.draft, saved: saved.saved || '', version: saved.version || '', updatedAt: Date.now() }); }
      const indexed = indexedDrafts.find(draft => draft.path === saved.path);
      const recovered = indexed || legacyDrafts.find(draft => draft.path === saved.path);
      if (recovered) doc.recovery = { path: recovered.path, line: saved.line || 1, column: saved.column || 1, scroll: saved.scroll || 0, draft: recovered.draft, saved: recovered.saved, version: recovered.version };
      await nextTick(); editorRefs.get(doc.id)?.restorePosition(doc.line, doc.column, doc.scroll);
    }
    const active = documents.value.find(doc => doc.path === remembered.activePath);
    if (active) activateDocument(active);
    if (props.initialPath && props.initialPath.startsWith('/') && withinRemotePath(props.rootPath, props.initialPath)) {
      await openFile(props.initialPath);
    }
    if (legacyDrafts.length) {
      const merged = new Map(indexedDrafts.map(draft => [draft.path, draft]));
      for (const draft of legacyDrafts) merged.set(draft.path, draft);
      saveWorkspaceDrafts(stateKey, [...merged.values()]).then(() => { if (!restoring.value) persistWorkspace(); }).catch(() => { storageError.value = '旧草稿迁移到 IndexedDB 失败，请先保存远程文件。'; });
    }
  } finally { restoring.value = false; }
}
function scheduleNextRefresh() {
  if (autoRefreshTimer) window.clearTimeout(autoRefreshTimer);
  autoRefreshTimer = undefined;
  if (disposed) return;
  const delay = nextRefreshDelay({ online, visible: document.visibilityState !== 'hidden', failures: refreshFailures, idleMilliseconds: Date.now() - lastEditorActivityAt });
  refreshNotice.value = refreshStatusLabel(online, refreshFailures, gitError.value);
  if (Number.isFinite(delay)) autoRefreshTimer = window.setTimeout(async () => {
    if (!online) return scheduleNextRefresh();
    await autoRefresh();
    scheduleNextRefresh();
  }, delay);
}
async function autoRefresh() {
  if (!online) { scheduleNextRefresh(); return; }
  if (autoRefreshing) { autoRefreshQueued = true; return; }
  if (gitLoading.value) {
    autoRefreshQueued = true;
    window.setTimeout(() => {
      if (!autoRefreshQueued) return;
      autoRefreshQueued = false;
      void autoRefresh();
    }, 100);
    return;
  }
  if (disposed || !props.visible || props.locked || document.visibilityState === "hidden" || gitBusy.value || fullGitBusy.value || fullGitDirty.value || fileMutationBusy.value) return;
  autoRefreshing = true;
  try {
  lastEditorActivityAt = Date.now();
  const previous = JSON.stringify(gitStatus.value);
  const fetchRemote = !gitDialogOpen.value && Date.now() - lastRemoteFetchAttempt >= REMOTE_FETCH_INTERVAL;
  if (repository.value || panel.value === "git") await refreshGit(false, true, fetchRemote);
  if (disposed || gitBusy.value || fullGitBusy.value || fileMutationBusy.value) return;
  await refreshCleanFiles();
  await checkRemoteChanges();
  refreshFailures = 0;
  if (previous !== JSON.stringify(gitStatus.value)) {
    fileTree.value?.refresh();
    const doc = diffPreview.value;
    if (diffOpen.value && doc?.group) {
      const change = gitStatus.value?.changes.find(item => item.path === doc.path);
      if (change) { doc.change = change; await loadDiff(doc); } else diffOpen.value = false;
    }
    if (gitDialogOpen.value) void fullGitRef.value?.refresh(true);
  }
  } catch (error) {
    refreshFailures++;
    if (isNetworkFailure(error)) online = navigator.onLine;
    gitError.value = message(error);
  } finally {
    autoRefreshing = false;
    if (autoRefreshQueued && !disposed && props.visible && !props.locked) {
      autoRefreshQueued = false;
      window.setTimeout(() => { void autoRefresh(); }, 0);
    }
  }
}
function toggleTerminal() { terminalOpen.value = !terminalOpen.value; }
function showQuickOpen(recentOnly = false) {
  if (recentOnly && !recentFiles.value.length) { ElMessage.info('还没有最近打开的文件'); return; }
  quickOpen.value = true; quickOpenRecentOnly.value = recentOnly; quickQuery.value = "";
  void indexFiles();
  nextTick(() => quickInput.value?.focus());
}
async function updateEditorSettings(settings: EditorSettings) {
  editorSettings.value = settings;
  try { saveEditorSettings(settings); } catch { ElMessage.warning('无法保存编辑器偏好'); }
  if (settings.autoSave) {
    for (const doc of documents.value) scheduleAutoSave(doc);
  } else {
    for (const timer of autoSaveTimers.values()) window.clearTimeout(timer);
    autoSaveTimers.clear();
  }
  await refreshStorageUsage();
}
function scheduleAutoSave(doc: Document) {
  const timer = autoSaveTimers.get(doc.id); if (timer) window.clearTimeout(timer);
  if (!editorSettings.value.autoSave || doc.kind !== 'file' || !isDirty(doc) || doc.loading || doc.readOnly || doc.conflict || doc.remoteMissing) return;
  autoSaveTimers.set(doc.id, window.setTimeout(() => { autoSaveTimers.delete(doc.id); if (editorSettings.value.autoSave && isDirty(doc)) void saveDocument(doc); }, 1500));
}
function onEditorChange(doc: FileDocument, content: string) {
  doc.content = content;
  if (doc.remoteChanged && content === doc.saved) doc.remoteChanged = false;
  scheduleAutoSave(doc);
}
async function refreshStorageUsage() {
  try { editorUsage.value = await workspaceStorageUsage(stateKey); } catch { editorUsage.value = undefined; }
}
async function clearSnapshots() {
  try { await ElMessageBox.confirm('清理当前项目的所有本地文件快照？未保存草稿不受影响。', '清理文件快照', { confirmButtonText: '清理快照', cancelButtonText: '取消', type: 'warning' }); } catch { return; }
  await clearWorkspaceSnapshots(stateKey); await refreshStorageUsage(); ElMessage.success('已清理当前项目的文件快照');
}
async function formatActive() {
  const doc = activeDocument.value;
  if (!doc || doc.loading || doc.readOnly) { ElMessage.warning('当前文件不能格式化'); return; }
  const targetLanguage = doc.language || codeLanguageId(doc.path);
  const state = formatterState(targetLanguage, doc.indent);
  if (!formatterAvailable(targetLanguage)) {
    const problem: CodeProblem = { id: `format:${doc.id}`, path: doc.path, line: doc.line, column: doc.column, severity: 'warning', source: '格式化', message: state.reason || '当前文件类型暂不支持安全格式化' };
    replaceReportedProblems(item => item.id === problem.id, [problem]);
    ElMessage.warning(problem.message); return;
  }
  formatBusy.value = true;
  try {
    const editor = editorRefs.get(doc.id), range = editor?.selectedRange(), selected = editor?.selectedText() || '';
    const source = selected || doc.content;
    const formatted = await formatCode(source, doc.path, targetLanguage, doc.indent);
    if (formatted === source) { ElMessage.info('内容已经格式化'); return; }
    const requestLanguage = languageForFormat(targetLanguage);
    formatContext.value = { documentID: doc.id, path: doc.path, version: doc.version, originalContent: doc.content, from: range?.from || 0, to: range?.to || doc.content.length, selected, formatterName: state.displayName, parser: requestLanguage, scope: selected ? 'selection' : 'file' };
    formatBefore.value = source; formatAfter.value = formatted; formatOpen.value = true;
  } catch (error) {
    const detail = message(error);
    reportProblem('格式化', doc.path, detail, 'error', doc.line, doc.column);
    ElMessage.error(detail);
  }
  finally { formatBusy.value = false; }
}
function languageForFormat(language: CodeLanguageId) { return language === 'typescript' ? 'typescript' : language === 'javascript' ? 'babel-ts' : language === 'xml' ? 'html' : language === 'sass' ? 'scss' : language; }
function applyFormat() {
  const doc = activeDocument.value; if (!doc) return;
  if (doc.readOnly) { formatOpen.value = false; ElMessage.warning('只读预览不能应用格式化结果'); return; }
  const context = formatContext.value, editor = editorRefs.get(doc.id);
  if (!context || context.documentID !== doc.id || context.path !== doc.path || context.version !== doc.version || context.originalContent !== doc.content) {
    formatOpen.value = false;
    reportProblem('格式化', doc.path, '文件或内容已在预览后变化，未应用格式化结果。', 'warning', doc.line, doc.column);
    ElMessage.warning('文件或内容已在预览后变化，请重新格式化'); return;
  }
  const currentRange = editor?.selectedRange();
  const currentSelection = editor?.selectionText() || '';
  if (context.scope === 'selection' && (!currentRange || currentRange.from !== context.from || currentRange.to !== context.to || currentSelection !== context.selected)) {
    formatOpen.value = false;
    reportProblem('格式化', doc.path, '选区已在预览后变化，未应用格式化结果。', 'warning', doc.line, doc.column);
    ElMessage.warning('选区已变化，请重新选择并格式化'); return;
  }
  const applied = editor?.applyRange({ from: context.from, to: context.to }, formatAfter.value) || false;
  if (!applied) { reportProblem('格式化', doc.path, '编辑器状态已变化，未应用格式化结果。', 'warning', doc.line, doc.column); ElMessage.warning('编辑器状态已变化，请重新格式化'); return; }
  clearReportedSource(doc.path, '格式化');
  formatOpen.value = false; formatContext.value = undefined; ElMessage.success('格式化结果已应用到未保存内容');
}
function openHistory() { if (activeDocument.value && !activeDocument.value.readOnly) { historyOpen.value = true; void refreshStorageUsage(); } }
function openGitTrace() { if (activeDocument.value) gitTraceOpen.value = true; }
function restoreHistory(content: string, _version: string) {
  const doc = activeDocument.value; if (!doc) return;
  doc.content = content; doc.conflict = false; doc.remoteChanged = true; historyOpen.value = false;
  ElMessage.success('历史版本已恢复到未保存缓冲区，保存时会继续检查远程版本');
}
function openOutlineSymbol(symbol: CodeSymbol) { const doc = activeDocument.value; if (doc) editorRefs.get(doc.id)?.goTo(symbol.line, symbol.column); }
function openBreadcrumb(segment: string) {
  const doc = activeDocument.value;
  if (!doc) return;
  const root = props.rootPath.replace(/\/$/, '');
  const relative = relativeRemotePath(props.rootPath, doc.path).split('/');
  const position = relative.indexOf(segment);
  if (position >= 0 && position < relative.length - 1) {
    panel.value = 'files'; panelOpen.value = true;
    void fileTree.value?.reveal(`${root}/${relative.slice(0, position + 1).join('/')}`);
  } else if (segment === relative.at(-1)) void openFile(doc.path);
  else if (currentSymbol.value) openOutlineSymbol(currentSymbol.value);
}
const keyHint = (action: Parameters<typeof shortcutFor>[0]) => shortcutFor(action, editorSettings.value.keymap);
const paletteItems = computed<PaletteItem[]>(() => [
  { id: 'editor-save', group: '编辑器', title: '保存当前文件', hint: keyHint('save'), run: () => activeDocument.value && void saveDocument(activeDocument.value) },
  { id: 'editor-save-all', group: '编辑器', title: '保存全部', hint: keyHint('save-all'), run: () => void saveAll() },
  { id: 'editor-format', group: '编辑器', title: '格式化当前文件或选区', hint: keyHint('format'), run: () => void formatActive() },
  { id: 'editor-outline', group: '编辑器', title: '显示文件大纲', hint: keyHint('outline'), run: () => showPanel('outline') },
  { id: 'editor-history', group: '编辑器', title: '查看当前文件快照', run: openHistory },
  { id: 'editor-git-trace', group: '编辑器', title: '查看当前行 Git 追溯', hint: 'Git', run: openGitTrace },
  { id: 'editor-search', group: '编辑器', title: '项目全文搜索', hint: keyHint('project-search'), run: () => showPanel('search') },
  { id: 'editor-quick-open', group: '编辑器', title: '快速打开文件', hint: keyHint('quick-open'), run: () => showQuickOpen() },
  { id: 'editor-quick-recent', group: '编辑器', title: '最近打开的文件', hint: keyHint('recent-files'), run: () => showQuickOpen(true) },
  { id: 'editor-git', group: '编辑器', title: '源代码管理', hint: keyHint('git-panel'), run: () => showPanel('git') },
  { id: 'editor-build', group: '编辑器', title: '构建与发布', hint: keyHint('build-panel'), run: () => showPanel('build') },
  { id: 'editor-terminal', group: '编辑器', title: terminalOpen.value ? '关闭悬浮终端' : '打开悬浮终端', hint: keyHint('terminal'), run: toggleTerminal },
  { id: 'editor-analyze', group: '编辑器', title: 'AI 分析当前文件', run: () => activeDocument.value && analyzeFile(activeDocument.value) },
  { id: 'editor-problems', group: '编辑器', title: '显示问题面板', hint: keyHint('problems-panel'), run: () => showPanel('problems') },
  { id: 'editor-definition', group: '编辑器', title: '转到光标处定义', hint: keyHint('definition'), run: () => activeDocument.value && void navigateSymbol('definition', editorRefs.get(activeDocument.value.id)?.currentWord() || '') },
  { id: 'editor-import', group: '编辑器', title: '打开光标处导入', run: () => void openImportAtCursor() },
  { id: 'editor-references', group: '编辑器', title: '查找光标处引用', hint: keyHint('references'), run: () => activeDocument.value && void findReferences(editorRefs.get(activeDocument.value.id)?.currentWord() || '') },
  { id: 'editor-reopen', group: '编辑器', title: '重新打开刚关闭的文件', hint: keyHint('reopen-tab'), run: reopenClosedDocument },
]);
function openSearchResult(entry: RemoteFileEntry) { quickOpen.value = false; void openFile(entry.path, entry.size); }
const buildRemoteURL = ref("");
const buildCommit = ref("");
const buildRepoRoot = ref("");
let buildContextRoot = "";
let buildContextBusy = false;
async function loadBuildContext() {
  if (buildContextBusy || buildContextRoot === props.rootPath) return;
  buildContextBusy = true;
  const root = props.rootPath;
  const [remote, head, repo] = await Promise.allSettled([
    git.rootCommand(root, "remote get-url origin"),
    git.rootCommand(root, "rev-parse --short HEAD"),
    git.root(root),
  ]);
  buildContextBusy = false;
  if (root !== props.rootPath) return;
  buildRemoteURL.value = remote.status === "fulfilled" ? remote.value.trim() : "";
  buildCommit.value = head.status === "fulfilled" ? head.value.trim() : "";
  buildRepoRoot.value = repo.status === "fulfilled" ? repo.value.trim() : "";
  buildContextRoot = root;
}
function resolveBuildPath(path: string) {
  const value = path.startsWith("/") ? path : props.rootPath.replace(/\/+$/, "") + "/" + path;
  const parts: string[] = [];
  for (const part of value.split("/")) {
    if (!part || part === ".") continue;
    if (part === "..") { parts.pop(); continue; }
    parts.push(part);
  }
  return "/" + parts.join("/");
}
function openBuildLocation(path: string, line: number, column: number) {
  void openFile(resolveBuildPath(path), undefined, { line, column });
}
function showPanel(next: typeof panel.value) {
  panelOpen.value = panel.value === next ? !panelOpen.value : true;
  panel.value = next;
  if (next === "git" && !gitStatus.value && !gitLoading.value) void refreshGit(true, false, true);
  if (next === "build") void loadBuildContext();
  if (next === "search") nextTick(() => projectSearch.value?.focus());
  if (next === "outline") void refreshStorageUsage();
  if (next === "problems" && !problems.value.length) ElMessage.info('当前没有发现可定位的问题');
}
function stepProblem(direction: -1 | 1) {
  if (!problems.value.length) { ElMessage.info('当前没有发现可定位的问题'); return; }
  const path = activeDocument.value?.kind === 'file' ? activeDocument.value.path : '';
  const line = activeDocument.value?.kind === 'file' ? activeDocument.value.line : 0;
  const ordered = problems.value;
  let index = -1;
  if (direction > 0) index = ordered.findIndex(problem => problem.path === path && problem.line > line);
  else for (let i = ordered.length - 1; i >= 0; i--) { const problem = ordered[i]!; if (problem.path === path && problem.line < line) { index = i; break; } }
  if (index < 0) index = direction > 0 ? 0 : ordered.length - 1;
  const problem = ordered[index];
  if (problem) openProblem(problem);
}
function handleKeyboard(event: KeyboardEvent) {
  const target = event.target;
  if (!props.visible || props.locked || !(target instanceof Element) || !target.closest(".code-workspace")) return;
  const mod = event.ctrlKey || event.metaKey;
  if (target.closest(".code-terminal-mount") && !(mod && event.code === "Backquote")) return;
  if (shortcutChordPrefix) {
    const chordAction = editorShortcutChordAction(event, editorSettings.value.keymap, shortcutChordPrefix);
    window.clearTimeout(shortcutChordTimer); shortcutChordPrefix = "";
    if (chordAction) {
      event.preventDefault(); event.stopPropagation(); shortcutChordTimer = undefined;
      if (chordAction === 'save-all') void saveAll();
      return;
    }
  }
  const action = editorShortcutAction(event, editorSettings.value.keymap);
  if (action) {
    event.preventDefault(); event.stopPropagation();
    if (action === 'save' && activeDocument.value?.kind === 'file') void saveDocument(activeDocument.value);
    else if (action === 'save-all') void saveAll();
    else if (action === 'format') void formatActive();
    else if (action === 'command-palette') commandPaletteOpen.value = true;
    else if (action === 'quick-open') showQuickOpen();
    else if (action === 'recent-files') showQuickOpen(true);
    else if (action === 'definition' && activeDocument.value) void navigateSymbol('definition', editorRefs.get(activeDocument.value.id)?.currentWord() || '');
    else if (action === 'references' && activeDocument.value) void findReferences(editorRefs.get(activeDocument.value.id)?.currentWord() || '');
    else if (action === 'outline') showPanel('outline');
    else if (action === 'files-panel') showPanel('files');
    else if (action === 'problems-panel') showPanel('problems');
    else if (action === 'git-panel') showPanel('git');
    else if (action === 'build-panel') showPanel('build');
    else if (action === 'project-search') { panel.value = 'search'; panelOpen.value = true; nextTick(() => projectSearch.value?.focus()); }
    else if (action === 'terminal') toggleTerminal();
    else if (action === 'next-tab') cycleDocument(1);
    else if (action === 'previous-tab') cycleDocument(-1);
    else if (action === 'close-tab' && activeDocument.value) void closeDocument(activeDocument.value);
    else if (action === 'reopen-tab') reopenClosedDocument();
    else if (action === 'markdown-preview' && activeDocument.value && markdownDocument.value) toggleMarkdownPreview(activeDocument.value);
    else if (action === 'next-problem') stepProblem(1);
    else if (action === 'previous-problem') stepProblem(-1);
    return;
  }
  const chordPrefix = editorShortcutPrefix(event, editorSettings.value.keymap);
  if (chordPrefix) {
    event.preventDefault(); event.stopPropagation();
    shortcutChordPrefix = chordPrefix;
    window.clearTimeout(shortcutChordTimer);
    shortcutChordTimer = window.setTimeout(() => { shortcutChordPrefix = ""; shortcutChordTimer = undefined; }, 1200);
    ElMessage.info(`已按下 ${shortcutFor('save-all', editorSettings.value.keymap).split(' ')[0]}，请继续按 S`);
    return;
  }
  if (mod && event.altKey && event.code === 'ArrowLeft') {
    event.preventDefault(); event.stopPropagation(); void navigateHistory(-1);
  } else if (mod && event.altKey && event.code === 'ArrowRight') {
    event.preventDefault(); event.stopPropagation(); void navigateHistory(1);
  } else if (event.altKey && !mod && event.code === "ArrowLeft") {
    event.preventDefault(); event.stopPropagation(); void navigateHistory(-1);
  } else if (event.altKey && !mod && event.code === "ArrowRight") {
    event.preventDefault(); event.stopPropagation(); void navigateHistory(1);
  } else if (event.key === "Escape" && quickOpen.value) {
    event.preventDefault(); event.stopPropagation(); quickOpen.value = false;
    focusEditor();
  }
}
let fontSizePersistTimer: number | undefined, fontSizeToastTimer: number | undefined, lastFontZoomAt = 0;
const fontSizeToast = ref('');
function persistEditorFontZoom() {
  if (!fontSizePersistTimer) return;
  window.clearTimeout(fontSizePersistTimer); fontSizePersistTimer = undefined;
  try { saveEditorSettings(editorSettings.value); } catch { ElMessage.warning('无法保存编辑器偏好'); }
}
function updateZoomSetting(area: 'editor' | 'tree', direction: -1 | 1) {
  const key = area === 'tree' ? 'treeFontSize' : 'fontSize' as const;
  const maximum = area === 'tree' ? 20 : 24;
  const current = editorSettings.value[key];
  const next = Math.max(10, Math.min(maximum, current + direction));
  if (next === current) return;
  editorSettings.value = { ...editorSettings.value, [key]: next };
  fontSizeToast.value = `${area === 'tree' ? '目录' : '代码'}字号 ${next}px`;
  window.clearTimeout(fontSizeToastTimer);
  fontSizeToastTimer = window.setTimeout(() => { fontSizeToast.value = ''; }, 900);
  window.clearTimeout(fontSizePersistTimer);
  fontSizePersistTimer = window.setTimeout(persistEditorFontZoom, 180);
}
function handleWorkspaceWheel(event: WheelEvent) {
  if (!event.ctrlKey || event.shiftKey || event.altKey || props.locked || !props.visible || !event.deltaY) return;
  const target = event.target;
  if (!(target instanceof Element)) return;
  const tree = target.closest('.code-file-panel-host');
  const editorArea = target.closest('.code-editor-area');
  if (!tree && !editorArea) return;
  event.preventDefault(); event.stopPropagation();
  const now = performance.now();
  if (now - lastFontZoomAt < 70) return;
  lastFontZoomAt = now;
  updateZoomSetting(tree ? 'tree' : 'editor', event.deltaY < 0 ? 1 : -1);
}
function beforeUnload(event: BeforeUnloadEvent) {
  persistWorkspace();
  persistEditorFontZoom();
  if (dirtyDocuments.value.length || fullGitDirty.value) { event.preventDefault(); event.returnValue = ""; }
}
function scheduleAutoRefresh() {
  if (document.visibilityState === 'hidden') persistWorkspace();
  scheduleNextRefresh();
}
function markEditorActive() { lastEditorActivityAt = Date.now(); }
function connectionChanged() {
  online = navigator.onLine;
  if (online) refreshFailures = 0;
  scheduleAutoRefresh();
  if (online && props.visible && !props.locked) void autoRefresh().finally(scheduleAutoRefresh);
}
function updateKeyboardInset() {
  const viewport = window.visualViewport;
  if (!viewport || window.innerWidth > 640) { keyboardInset.value = 0; return; }
  keyboardInset.value = Math.max(0, Math.round(window.innerHeight - viewport.height - viewport.offsetTop));
}
watch(() => dirtyDocuments.value.length > 0 || fullGitDirty.value, dirty => emit("dirty", dirty));
watch(() => [fileSaveStatus.value, dirtyDocuments.value.length, documents.value.some(doc => doc.saving), activeDocument.value?.path] as const,
  () => emit('editor-state', { status: fileSaveStatus.value || '已保存', dirty: Boolean(dirtyDocuments.value.length), saving: documents.value.some(doc => doc.saving), path: activeDocument.value?.path || '' }), { immediate: true });
watch(() => props.locked, locked => { if (locked) { quickOpen.value = false; gitDialogOpen.value = false; diffOpen.value = false; analysisOpen.value = false; indexController?.abort(); symbolController?.abort(); } });
watch(() => activeDocument.value?.path, (path, previous) => { if (path !== previous) gitTraceOpen.value = false; });
onMounted(() => {
  window.addEventListener("beforeunload", beforeUnload);
  window.addEventListener("pagehide", persistWorkspace);
  window.addEventListener('online', connectionChanged);
  window.addEventListener('offline', connectionChanged);
  workspaceElement.value?.addEventListener('input', markEditorActive, true);
  workspaceElement.value?.addEventListener('pointerdown', markEditorActive, true);
  workspaceElement.value?.addEventListener('keydown', markEditorActive, true);
  window.addEventListener("pointerdown", closeTabMenu);
  window.addEventListener("pointerdown", closeBranchMenu);
  workspaceElement.value?.addEventListener('wheel', handleWorkspaceWheel, { capture: true, passive: false });
  window.visualViewport?.addEventListener('resize', updateKeyboardInset);
  window.visualViewport?.addEventListener('scroll', updateKeyboardInset);
  updateKeyboardInset();
  scheduleAutoRefresh();
  document.addEventListener('visibilitychange', scheduleAutoRefresh);
  void restoreWorkspace();
  workspaceObserver = new ResizeObserver(() => { if (window.innerWidth > 640) resizePanel(panelWidth.value, false); });
  if (workspaceElement.value) workspaceObserver.observe(workspaceElement.value);
  if (props.visible) nextTick(focus);
  if (hostHasSavedAuth(props.host)) void refreshGit(true, false, true);
});
watch([documents, activeID, panel, panelOpen, panelWidth, gitChangeView, expandedPaths, terminalOpen, terminalBounds, commitMessage], schedulePersist, { deep: true });
watch(() => props.visible, visible => { if (visible) void autoRefresh(); });
watch(() => [activeID.value, documents.value.length, editorSettings.value.retainedEditors], () => { const doc = activeDocument.value; if (doc) rememberRendered(doc); });
watch([terminalOpen, dockElement, terminalResizing, () => props.visible, () => props.locked], () => { emit("dock", terminalOpen.value && props.visible && !props.locked ? dockElement.value : undefined, terminalResizing.value); }, { flush: "post" });
onBeforeUnmount(() => { persistWorkspace(); persistEditorFontZoom(); window.clearTimeout(persistenceTimer); window.clearTimeout(fontSizeToastTimer); window.clearTimeout(autoRefreshTimer); window.clearTimeout(shortcutChordTimer); emit("dock", undefined, false); window.removeEventListener("pagehide", persistWorkspace); window.removeEventListener('online', connectionChanged); window.removeEventListener('offline', connectionChanged); document.removeEventListener("visibilitychange", scheduleAutoRefresh); window.removeEventListener("pointerdown", closeTabMenu); window.removeEventListener("pointerdown", closeBranchMenu); workspaceElement.value?.removeEventListener('input', markEditorActive, true); workspaceElement.value?.removeEventListener('pointerdown', markEditorActive, true); workspaceElement.value?.removeEventListener('keydown', markEditorActive, true); workspaceElement.value?.removeEventListener('wheel', handleWorkspaceWheel, true); window.visualViewport?.removeEventListener('resize', updateKeyboardInset); window.visualViewport?.removeEventListener('scroll', updateKeyboardInset); referenceController?.abort(); stopPanelDrag(); workspaceObserver?.disconnect(); disposed = true; gitRequest++; indexController?.abort(); symbolController?.abort(); window.removeEventListener("beforeunload", beforeUnload); });
</script>

<template>
  <section ref="workspaceElement" class="code-workspace" :class="`editor-theme-${editorSettings.colorTheme}`" :data-editor-theme="editorSettings.colorTheme" :style="{ ...editorAppearanceStyle, '--code-sidebar-width': `${panelWidth}px`, '--code-keyboard-inset': `${keyboardInset}px` }" aria-label="代码编辑器" tabindex="-1" @keydown.capture="handleKeyboard">
    <div v-if="fontSizeToast" class="editor-size-toast" role="status" aria-live="polite">{{ fontSizeToast }}</div>
    <header class="code-project-bar">
      <div class="code-project-identity"><CodeXml :size="16" /><strong>{{ rootName }}</strong><span>{{ host.name }}</span><small :title="rootPath">{{ rootPath }}</small></div>
      <div class="code-project-actions">
        <button title="SFTP 文件管理" aria-label="SFTP 文件管理" @click="emit('files', rootPath)"><FolderOpen :size="16" /></button>
        <button v-if="databaseEnabled" title="数据库管理" aria-label="数据库管理" @click="emit('database', host.id)"><Database :size="16" /></button>
        <button title="快速打开文件 (Ctrl+Shift+N)" aria-label="快速打开文件" @click="showQuickOpen()"><Search :size="15" /><kbd>Ctrl Shift N</kbd></button>
        <button class="code-action-compact-hide" title="最近打开的文件 (Ctrl+E)" aria-label="最近打开的文件" @click="showQuickOpen(true)"><History :size="15" /></button>
        <button title="命令面板 (Ctrl+Shift+A)" aria-label="命令面板" @click="commandPaletteOpen = true"><Settings2 :size="15" /></button>
        <button class="code-action-compact-hide" title="保存全部 (Ctrl+Shift+S)" aria-label="保存全部" :disabled="!dirtyDocuments.length && !fullGitDirty" @click="saveAll"><Save :size="15" /></button>
        <button title="切换悬浮终端 (Ctrl+`)" aria-label="切换悬浮终端" :aria-pressed="terminalOpen" @click="toggleTerminal"><TerminalSquare :size="16" /></button>
        <button title="返回终端" aria-label="返回终端" @click="emit('terminal')"><TerminalSquare :size="16" /></button>
      </div>
    </header>
    <div v-if="recoveryDocuments.length" class="code-recovery-banner"><span>发现 {{ recoveryDocuments.length }} 份未保存草稿，已读取远程版本。恢复后如有版本差异，会提示比较。</span><button @click="recoverDrafts">恢复草稿</button><button @click="discardDrafts">丢弃草稿</button></div>
    <div v-if="refreshNotice" class="code-refresh-notice" role="status" aria-live="polite"><CircleAlert :size="14" /><span>{{ refreshNotice }}</span><button :disabled="gitLoading" @click="refreshGit(true, false, true)">立即重试</button></div>
    <div v-if="storageError" class="code-inline-error">{{ storageError }}</div>
    <div class="code-workbench-body">
      <nav class="code-activity-bar" aria-label="编辑器侧栏">
        <button :class="{ active: panel === 'files' && panelOpen }" title="资源管理器 (Alt+1)" aria-label="文件" @click="showPanel('files')"><Files :size="20" /></button>
        <button :class="{ active: panel === 'search' && panelOpen }" title="项目全文搜索 (Ctrl+Shift+F)" aria-label="项目全文搜索" @click="showPanel('search')"><Search :size="20" /></button>
        <button :class="{ active: panel === 'git' && panelOpen }" title="源代码管理 (Alt+9)" aria-label="源代码管理" @click="showPanel('git')"><GitBranch :size="20" /><i v-if="gitStatus?.changes.length">{{ gitStatus.changes.length }}</i></button>
        <button :class="{ active: panel === 'build' && panelOpen }" title="构建与发布 (Ctrl+Shift+B)" aria-label="构建与发布" @click="showPanel('build')"><Hammer :size="20" /></button>
        <button :class="{ active: panel === 'outline' && panelOpen }" title="文件结构 (Ctrl+F12)" aria-label="文件大纲" @click="showPanel('outline')"><ListTree :size="20" /><i v-if="activeDocument?.symbols.length">{{ activeDocument.symbols.length }}</i></button>
        <button :class="{ active: panel === 'problems' && panelOpen }" title="问题 (Alt+6)" aria-label="问题" @click="showPanel('problems')"><CircleAlert :size="20" /><i v-if="problems.length">{{ problems.length }}</i></button>
        <button v-if="referenceWord" :class="{ active: panel === 'references' && panelOpen }" title="符号引用" aria-label="符号引用" @click="showPanel('references')"><Search :size="20" /></button>
        <button class="code-focus-toggle" :class="{ active: focusMode }" :title="focusMode ? '退出专注模式' : '进入专注模式'" :aria-label="focusMode ? '退出专注模式' : '进入专注模式'" :aria-pressed="focusMode" :data-label="focusMode ? '退出专注模式' : '进入专注模式'" @click="emit('focus-mode', !focusMode)"><Minimize2 v-if="focusMode" :size="19" /><Maximize2 v-else :size="19" /></button>
      </nav>
      <aside v-show="panelOpen" class="code-side-panel">
        <header class="code-panel-title"><strong>{{ panel === 'files' ? '资源管理器' : panel === 'search' ? '文件搜索' : panel === 'build' ? '构建与发布' : panel === 'outline' ? '文件大纲' : panel === 'problems' ? '问题' : panel === 'references' ? '符号引用' : '源代码管理' }}</strong>
          <template v-if="panel === 'files'"><button aria-label="全部折叠目录" title="全部折叠目录" :disabled="treeLoading || !expandedPaths.length" @click="fileTree?.collapseAll()"><ChevronsDownUp :size="14" /></button><button aria-label="刷新目录" title="刷新目录" :disabled="treeLoading" @click="refreshTree"><RefreshCw :size="14" /></button></template>
          <template v-else-if="panel === 'git'"><button aria-label="刷新 Git" title="刷新 Git" :disabled="gitLoading || (!!gitBusy || fullGitBusy || fileMutationBusy)" @click="refreshGit(true, false, true)"><RefreshCw :size="14" /></button><button aria-label="同步远程" :title="gitStatus?.behind ? '拉取 ' + gitStatus.behind + ' 个提交' : gitStatus?.ahead ? '推送 ' + gitStatus.ahead + ' 个提交' : !gitStatus?.tracking ? '发布当前分支到远程' : '抓取远程更新'" :disabled="!repository || gitLoading || !!gitBusy || fullGitBusy || fileMutationBusy" @click="syncAll"><RefreshCw :size="15" /></button><button aria-label="合并分支" title="把当前分支合并到其他分支" :disabled="!repository || gitLoading || !!gitBusy || fullGitBusy || fileMutationBusy || !gitStatus?.branch || gitStatus.branch === 'HEAD' || !!conflicts.length" @click="openMergeBranchDialog"><GitMerge :size="15" /></button><button aria-label="打开 Git 管理" title="打开 Git 管理" :disabled="fullGitBusy || fileMutationBusy" @click="openGitManager('status')"><Settings2 :size="15" /></button></template>
        </header>
        <div v-show="panel === 'files'" class="code-file-panel-host"><RemoteFileTree ref="fileTree" :hostID="host.id" :sessionID="sessionId" :root-path="rootPath" :active-path="activeDocument?.path" :visible="visible && panelOpen && panel === 'files'" :locked="locked" :badge="badge" :before-mutation="beforeFileMutation" :delete-warning="deleteWarning" :expanded-paths="expandedPaths" @expanded="expandedPaths = $event" @open="selectFile" @changed="filesChanged" @loading="treeLoading = $event" @busy="fileMutationBusy = $event" /></div>
        <CodeProjectSearch v-show="panel === 'search'" ref="projectSearch" :hostID="host.id" :sessionID="sessionId" :root-path="rootPath" :state-key="stateKey" :locked="locked" @open="(path, line, column, length, search) => openFile(path, undefined, { line, column, length, search })" @changed="projectChanged" />
        <CodeOutline v-show="panel === 'outline'" :symbols="symbolScope === 'file' ? activeDocument?.symbols || [] : projectSymbols" :line="activeDocument?.line || 1" :scope="symbolScope" :loading="projectSymbolsLoading" :limited="symbolScope === 'project' && projectSymbolsLimited" :error="projectSymbolsError" :query="projectSymbolQuery" @update:query="projectSymbolQuery = $event" @scope="selectSymbolScope" @refresh="loadProjectSymbols(true)" @open="symbolScope === 'file' ? openOutlineSymbol($event) : openProjectSymbol($event as ProjectSymbolResult)" />
        <CodeProblems v-show="panel === 'problems'" :problems="renderedProblems" :current-path="activeDocument?.path" :root-path="rootPath" :syntax-label="activeDiagnosticCoverage ? `${activeDiagnosticCoverage.label} · ${activeDiagnosticCoverage.supported ? '语法检查已启用' : '未执行语法检查'}` : undefined" :syntax-detail="activeDiagnosticCoverage?.detail" :syntax-checked="activeDiagnosticCoverage?.supported" @open="openProblem" @clear-file="clearFileProblems" />
        <CodeReferences v-show="panel === 'references'" :word="referenceWord" :items="referenceItems" :loading="referencesLoading" :error="referencesError" :partial="referencesPartial" @open="openReference" @definition="navigateSymbol('definition', referenceWord)" @refresh="findReferences(referenceWord)" @close="closeReferences" />
        <div v-show="panel === 'git'" class="code-git-panel" :aria-busy="gitLoading || (!!gitBusy || fullGitBusy || fileMutationBusy)">
          <div v-if="gitLoading && !gitStatus" class="code-panel-empty">正在读取仓库…</div>
          <div v-if="gitError" class="code-inline-error">{{ gitError }}<button :disabled="gitLoading" @click="refreshGit(true, false, true)">重新连接</button><button @click="openGitManager('status')">仓库设置 / 初始化</button></div>
          <template v-if="gitStatus">
            <div class="code-scm-repository" :title="repository"><button :aria-label="gitRepositoryOpen ? '折叠仓库' : '展开仓库'" :aria-expanded="gitRepositoryOpen" @click="gitRepositoryOpen = !gitRepositoryOpen"><ChevronDown :size="14" :class="{ closed: !gitRepositoryOpen }" /></button><strong @click="gitRepositoryOpen = !gitRepositoryOpen">{{ gitStatus.branch || rootName }}</strong><span>{{ gitStatus.changes.length }}</span><small v-if="gitStatus.ahead || gitStatus.behind">↑{{ gitStatus.ahead }} ↓{{ gitStatus.behind }}</small><div class="code-scm-sync" role="group" aria-label="Git 同步"><button v-if="gitStatus.behind" aria-label="拉取 Git 更新" title="拉取最新代码" :disabled="gitLoading || !!gitBusy || fullGitBusy || fileMutationBusy" @click.stop="sync('pull')"><CloudDownload :size="14" /><span>拉取 {{ gitStatus.behind }}</span></button><button v-if="gitStatus.ahead || (!gitStatus.tracking && gitStatus.branch && gitStatus.branch !== 'HEAD')" aria-label="推送 Git 提交" :title="gitStatus.tracking ? '推送提交' : '发布当前分支并自动设置上游'" :disabled="gitLoading || !!gitBusy || fullGitBusy || fileMutationBusy" @click.stop="sync('push')"><Upload :size="14" /><span>{{ gitStatus.ahead ? '推送 ' + gitStatus.ahead : '发布分支' }}</span></button><button v-if="gitStatus.tracking && !gitStatus.ahead && !gitStatus.behind" class="code-scm-synced" aria-label="抓取远程更新" title="分支已同步，点击抓取远程更新" :disabled="gitLoading || !!gitBusy || fullGitBusy || fileMutationBusy" @click.stop="syncAll"><Check :size="12" /><span>已同步</span></button></div></div>
            <div v-if="gitRepositoryOpen" class="code-scm-repository-body">
            <div class="code-scm-fixed">
            <div class="code-commit-scope" role="group" aria-label="提交范围"><button :aria-pressed="commitScope === 'staged'" title="只提交已暂存文件" @click="commitScope = 'staged'">暂存内容 {{ stagedChanges.length }}</button><button :aria-pressed="commitScope === 'all'" title="暂存并提交全部更改" @click="commitScope = 'all'">全部 {{ changes.length }}</button></div>
            <div class="code-commit-composer"><textarea v-model="commitMessage" aria-label="提交说明" :placeholder="`消息 (Ctrl+Enter) 在“${gitStatus.branch}”上${commitScope === 'staged' ? '提交暂存内容' : '提交全部更改'}`" rows="2" :disabled="aiCommitLoading" @keydown.ctrl.enter.prevent="commit()" @keydown.meta.enter.prevent="commit()" /><button aria-label="AI 生成提交说明" :disabled="!!gitBusy || fullGitBusy || fileMutationBusy || gitLoading" :title="conflicts.length ? '请先处理合并冲突' : !changes.length ? '没有可分析的代码变更' : '根据全部代码变更生成提交说明'" @click="generateCommitMessage"><Sparkles :size="14" /><span>{{ aiCommitLoading ? '生成中' : 'AI' }}</span></button></div>
            <GitAIStatus :loading="aiCommitLoading" :metrics="aiCommitMetrics" @cancel="aiCommitController?.abort()" />
            <OperationFeedback :pending="gitBusy && gitBusy !== 'ai-commit' && !commitBusy ? gitProgress || operationLabel(gitBusy) : undefined" :error="gitOperationError" retry-label="刷新 Git 状态" @retry="refreshGit(true, false, true)" @dismiss="gitOperationError = ''" />
            <p v-if="dirtyDocuments.length" class="code-git-note">{{ dirtyDocuments.length }} 个文件尚未保存，Git 操作使用远程已保存的内容。</p>
            <div class="code-commit-actions"><button class="code-commit-button" :class="{ 'is-busy': commitBusy }" :aria-label="commitPrimaryLabel" :aria-busy="commitBusy" :title="commitBusy ? commitPrimaryLabel : commitPrimaryHint" :disabled="commitActionsDisabled" @click="commitPrimary"><Check :size="14" />{{ commitPrimaryLabel }}</button><el-dropdown ref="commitDropdown" trigger="click" placement="bottom-end" :disabled="commitActionsDisabled" @command="commitMenuAction"><button class="code-commit-menu-button" aria-label="更多提交操作" title="更多提交操作" :disabled="commitActionsDisabled"><ChevronDown :size="14" /></button><template #dropdown><el-dropdown-menu class="code-commit-menu"><el-dropdown-item command="commit" :disabled="!commitCandidates.length">{{ commitPrimaryAction === 'commit' ? '✓ ' : '' }}提交{{ commitScope === 'staged' ? '暂存内容' : '全部' }}</el-dropdown-item><el-dropdown-item command="push" :disabled="!commitCandidates.length">{{ commitPrimaryAction === 'push' ? '✓ ' : '' }}提交并推送</el-dropdown-item><el-dropdown-item command="sync" :disabled="!commitCandidates.length">{{ commitPrimaryAction === 'sync' ? '✓ ' : '' }}提交并同步</el-dropdown-item><el-dropdown-item divided disabled>选择后会记住默认操作</el-dropdown-item></el-dropdown-menu></template></el-dropdown></div>
            </div>
            <div class="code-change-groups">
            <section v-if="conflicts.length" class="code-conflict-focus"><header><span><CircleAlert :size="14" />合并冲突</span><small>{{ conflicts.length }} 个待处理</small></header><button v-for="change in conflicts" :key="change.path" class="code-conflict-file" @click="openGitManager('status', change)"><FileDiff :size="14" /><span>{{ change.path }}</span><ChevronRight :size="13" /></button><button class="code-inline-link" @click="openGitManager('status')">打开冲突专注模式</button></section>
            <CodeGitChanges :storage-key="`${stateKey}:git:unstaged`" group="worktree" :repository="repository" :changes="unstagedChanges" :tree="gitChangeView === 'tree'" :busy="gitLoading || !!gitBusy || fullGitBusy || fileMutationBusy" :ignored-paths="ignoredGitPaths" @compare="change => openDiff(change, 'worktree')" @edit="change => openFile(joinRemotePath(repository, change.path))" @toggle="change => setChangeStaged(change, true)" @discard="discardGitChange" @ignore="addToGitignore" @directory-toggle="(path, selected) => setDirectoryStaged(path, selected, true)" @directory-discard="discardDirectoryChanges" @directory-ignore="ignoreGitDirectory" @reveal="revealGitPath" @open-directory="path => emit('files', joinRemotePath(repository, path))" @refresh="refreshGit(false)" @toggle-all="toggleChangeGroup(false)" @toggle-view="toggleGitChangeView" />
            <CodeGitChanges :storage-key="`${stateKey}:git:staged`" group="staged" :repository="repository" :changes="stagedChanges" :tree="gitChangeView === 'tree'" :busy="gitLoading || !!gitBusy || fullGitBusy || fileMutationBusy" :ignored-paths="ignoredGitPaths" @compare="change => openDiff(change, 'staged')" @edit="change => openFile(joinRemotePath(repository, change.path))" @toggle="change => setChangeStaged(change, false)" @discard="discardGitChange" @ignore="addToGitignore" @directory-toggle="(path, selected) => setDirectoryStaged(path, selected, false)" @directory-discard="discardDirectoryChanges" @directory-ignore="ignoreGitDirectory" @reveal="revealGitPath" @open-directory="path => emit('files', joinRemotePath(repository, path))" @refresh="refreshGit(false)" @toggle-all="toggleChangeGroup(true)" @toggle-view="toggleGitChangeView" />
            </div>
            </div>
          </template>
        </div>
        <CodeBuildPanel v-show="panel === 'build'" ref="buildPanel" :hostID="host.id" :sessionID="sessionId" :root-path="rootPath" :repo-root="buildRepoRoot" :branch="gitStatus?.branch || ''" :remoteURL="buildRemoteURL" :commit="buildCommit" :visible="visible && panelOpen && panel === 'build'" :locked="locked" @open="openBuildLocation" />
      </aside>
      <div v-show="panelOpen" class="code-panel-separator" :class="{ resizing: resizingPanel }" role="separator" tabindex="0" aria-label="调整侧栏宽度" aria-orientation="vertical" :aria-valuenow="panelWidth" :aria-valuemin="180" :aria-valuemax="panelMaximum()" @pointerdown="startPanelDrag" @keydown="panelResizeKey" @dblclick="resizePanel(260)" />
      <main class="code-editor-area">
        <nav class="code-document-tabs" aria-label="打开的文件">
          <div v-for="doc in documents" :key="doc.id" class="code-document-tab" :class="{ active: activeID === doc.id, pinned: pinnedDocuments.includes(doc.path) }" :title="doc.path" @click="activateDocument(doc)" @contextmenu="showTabMenu($event, doc)">
            <FileTypeIcon :path="doc.path" :size="14" />
            <span class="code-tab-label">{{ fileName(doc.path) }}</span>
            <span v-if="pinnedDocuments.includes(doc.path)" class="code-tab-pin" aria-label="已固定" title="已固定"><Pin :size="11" /></span>
            <i v-if="isDirty(doc)" class="code-tab-dirty" aria-label="未保存" />
            <button class="code-tab-close" :aria-label="`关闭 ${fileName(doc.path)}`" @click.stop="closeDocument(doc)"><X :size="13" /></button>
          </div>
        </nav>
        <template v-if="activeDocument">
          <div class="code-breadcrumb"><span :title="activeDocument.path"><button v-for="(segment, index) in relativeRemotePath(rootPath, activeDocument.path).split('/')" :key="`${segment}:${index}`" @click="openBreadcrumb(segment)">{{ segment }}</button><button v-if="currentSymbol" class="symbol" @click="currentSymbol && openOutlineSymbol(currentSymbol)">{{ currentSymbol.name }}</button></span><div><button v-if="markdownDocument" class="code-markdown-preview-toggle" :aria-label="markdownSplitVisible ? '关闭 Markdown 预览' : '打开 Markdown 预览'" :aria-pressed="markdownSplitVisible" :title="markdownSplitVisible ? '关闭预览 (Ctrl+Shift+V)' : '编辑与预览两栏 (Ctrl+Shift+V)'" @click="toggleMarkdownPreview(activeDocument)"><EyeOff v-if="markdownSplitVisible" :size="14" /><Eye v-else :size="14" /><span>预览</span></button><button title="格式化当前文件或选区，并先预览差异" aria-label="格式化当前文件或选区" :disabled="activeDocument.loading || !!activeDocument.error || activeDocument.saving || activeDocument.readOnly || fileMutationBusy" @click="formatActive"><WandSparkles :size="14" /></button><button title="查看自动保存的文件快照" aria-label="查看文件历史" :disabled="activeDocument.loading || !!activeDocument.error || activeDocument.readOnly" @click="openHistory"><History :size="14" /></button><button title="查看当前行 Git 追溯" aria-label="查看当前行 Git 追溯" :disabled="activeDocument.loading || !!activeDocument.error || !repository" @click="openGitTrace"><GitCommitHorizontal :size="14" /></button><button title="分析当前文件的错误和潜在问题" aria-label="AI 分析当前文件" :disabled="activeDocument.loading || !!activeDocument.error" @click="analyzeFile(activeDocument)"><Sparkles :size="14" /><span class="code-analysis-label">AI 分析</span></button><button title="文件内查找" aria-label="文件内查找" @click="editorRefs.get(activeID)?.search()"><Search :size="14" /></button><button title="重新加载文件" aria-label="重新加载文件" :disabled="activeDocument.loading || activeDocument.saving || fileMutationBusy" @click="reloadDocument(activeDocument)"><RefreshCw :size="14" /></button><button :disabled="activeDocument.readOnly || !isDirty(activeDocument) || activeDocument.saving || fileMutationBusy" aria-label="保存文件" @click="saveDocument(activeDocument)"><Save :size="14" />{{ activeDocument.saving ? '保存中' : '保存' }}</button></div></div>
          <OperationFeedback v-if="activeDocument.saveError && !activeDocument.conflict && !activeDocument.remoteMissing" :error="activeDocument.saveError" hint="修改仍保留在编辑器中，请检查连接后重试保存。" retry-label="重试保存" @retry="saveDocument(activeDocument)" @dismiss="activeDocument.saveError = ''" />
          <div v-if="activeDocument.remoteMissing" class="code-conflict-banner code-remote-missing"><span>远程文件已删除。当前缓冲区仍保留，可恢复本地历史快照或另存为新文件。</span><button @click="restoreMissingHistory">恢复历史快照</button><button @click="saveMissingAsNew(activeDocument)">另存为新文件</button><button @click="closeDocument(activeDocument)">关闭</button></div>
          <div v-if="activeDocument.conflict || activeDocument.remoteChanged" class="code-conflict-banner"><span>{{ activeDocument.conflict ? '远程版本已变化，当前修改尚未保存。' : '远程文件在你编辑期间已更新，保存前会再次校验。' }}</span><button @click="compareRemote(activeDocument)">比较远程版本</button><button @click="adoptRemote(activeDocument)">采用远程版本</button><button @click="reloadDocument(activeDocument)">重新加载</button></div>
          <div v-if="activeDocument.readOnly" class="code-conflict-banner"><span>这是超大文件的只读预览，最多显示前 2 MiB。可在终端或 SFTP 中处理完整文件。</span><button @click="openHistory">查看本地快照</button></div>
        </template>
        <div v-if="!documents.length" class="code-editor-empty"><CodeXml :size="38" /><h2>{{ rootName }}</h2><p>从左侧选择文件，或查看 Git 更改</p><button @click="showQuickOpen()">快速打开文件<kbd>Ctrl Shift N</kbd></button><button @click="showPanel('git')">源代码管理<GitBranch :size="14" /></button></div>
        <div v-for="doc in documents.filter(item => renderedDocumentIDs.includes(item.id) || item.id === activeID)" v-show="doc.id === activeID" :key="doc.id" class="code-document-surface" :class="{ 'is-markdown-split': doc.id === activeID && markdownSplitVisible }" :style="{ '--markdown-editor-ratio': markdownEditorRatio, '--markdown-preview-ratio': 1 - markdownEditorRatio }" v-loading="doc.loading">
          <div v-if="doc.error" class="code-document-error"><File :size="26" /><p>{{ doc.error }}</p><button @click="loadDocument(doc)">重新读取</button></div>
          <div v-else-if="!doc.loading" class="code-document-editor-pane"><RemoteCodeEditor :ref="value => setEditorRef(doc.id, value)" :path="doc.path" :content="doc.content" :saved-content="doc.saved" :language-i-d="doc.language" :indent="doc.indent" :settings="editorSettings" :visible="visible && !locked && doc.id === activeID" :initial-line="doc.line" :initial-column="doc.column" :initial-scroll="doc.scroll" :read-only="doc.readOnly" @save="saveDocument(doc)" @analyze="analyzeFile(doc)" @scroll="doc.scroll = $event" @change="onEditorChange(doc, $event)" @symbols="doc.symbols = $event" @diagnostics="editorDiagnosticsChanged(doc, $event)" @navigation="(action, word) => navigateSymbol(action, word)" @position="(line, column) => { doc.line = line; doc.column = column; }" /></div>
          <MarkdownSplitResizer v-if="!doc.loading && !doc.error && doc.id === activeID && markdownSplitVisible" v-model="markdownEditorRatio" />
          <MarkdownPreview v-if="!doc.loading && !doc.error && doc.id === activeID && markdownSplitVisible" :content="doc.content" :path="doc.path" split />
        </div>
        <FloatingTerminalPanel v-model="terminalOpen" v-model:bounds="terminalBounds" :host-name="host.name" :active="visible && !locked" @resizing="terminalResizing = $event"><div ref="dockElement" class="code-terminal-mount" /></FloatingTerminalPanel>
      </main>
    </div>
    <footer class="code-status-bar"><div class="code-status-nav" role="group" aria-label="项目导航"><button aria-label="后退到上一个位置" title="后退 (Alt+←)" :disabled="!canNavigateBack" @click="navigateHistory(-1)"><ArrowLeft :size="12" /></button><button aria-label="前进到下一个位置" title="前进 (Alt+→)" :disabled="!canNavigateForward" @click="navigateHistory(1)"><ArrowRight :size="12" /></button></div><el-popover v-model:visible="branchPopoverOpen" placement="top-start" trigger="manual" :width="290" popper-class="code-branch-popper"><template #reference><button aria-label="切换 Git 分支" :disabled="!repository || branchLoading" @click="toggleBranchPopover"><GitBranch :size="12" />{{ gitStatus?.branch || 'Git' }}<span v-if="gitStatus">{{ gitStatus.changes.length }} 个更改</span></button></template><section class="code-branch-picker" role="dialog" aria-label="切换分支"><header><strong>切换分支</strong><button class="code-branch-picker-new" aria-label="新建分支" title="从当前分支新建" :disabled="!repository || !!gitBusy" @click="createWorkspaceBranch()"><CirclePlus :size="13" />新建</button><button aria-label="获取远程分支" title="抓取远程分支和标签" :disabled="!repository || branchLoading || branchFetching || !!gitBusy" @click="fetchWorkspaceBranches"><CloudDownload :size="13" /></button><button aria-label="刷新分支" title="刷新分支" :disabled="branchLoading" @click="loadBranches"><RefreshCw :size="13" /></button></header><label class="code-branch-search"><Search :size="12" /><input v-model="branchFilter" aria-label="筛选分支" placeholder="筛选本地和远程分支" /><span>{{ filteredLocalBranches.length + filteredRemoteBranches.length }}</span></label><p v-if="branchError" class="error">{{ branchError }}<button :disabled="branchLoading" @click="loadBranches">重试</button></p><p v-else-if="branchLoading && !branchesLoaded">正在读取分支…</p><div v-else class="code-branch-groups"><section v-for="group in sidebarBranchGroups" :key="group.key" class="code-branch-group" role="group" :aria-label="group.label"><h4><span>{{ group.label }}</span><small>{{ group.items.length }}</small></h4><button v-for="item in group.items" :key="item.name" :class="{ current: item.current, recent: recentWorkspaceBranches.includes(item.name) }" :disabled="!!gitBusy" :title="item.current ? '当前分支；右键可从此分支新建' : '单击切换，右键打开分支操作'" @click="switchWorkspaceBranch(item)" @contextmenu="showBranchMenu($event, item)"><GitBranch :size="13" /><span>{{ item.name }}</span><em v-if="item.current">当前</em><Check v-else-if="recentWorkspaceBranches.includes(item.name)" :size="12" /></button><p v-if="!group.items.length" class="empty">没有匹配分支</p></section><section class="code-branch-group" role="group" aria-label="远程分支"><h4><span>远程分支</span><small>{{ filteredRemoteBranches.length }}</small></h4><button v-for="item in filteredRemoteBranches" :key="item.name" :disabled="!!gitBusy" :title="'单击创建/切换本地分支，右键打开分支操作'" @click="switchWorkspaceBranch(item)" @contextmenu="showBranchMenu($event, item)"><GitPullRequest :size="13" /><span>{{ item.name }}</span><em v-if="branchOverviewFor(item.name, true)?.default" class="default">默认</em></button><p v-if="!filteredRemoteBranches.length" class="empty">暂无匹配的远程分支<button v-if="workspaceRemotes.length" :disabled="branchLoading || branchFetching || !!gitBusy" @click="fetchWorkspaceBranches">{{ branchFetching ? '正在抓取…' : '获取远程分支' }}</button></p></section></div></section></el-popover><span v-if="failedSaveCount" class="code-save-status error" role="status" :title="`${failedSaveCount} 个文件需要处理保存冲突或远程缺失`">{{ failedSaveCount }} 个文件待处理</span><span class="code-status-host">{{ host.username }}@{{ host.address }}</span><span v-if="fileSaveStatus" class="code-save-status" :class="{ error: activeDocument?.saveError || activeDocument?.conflict || activeDocument?.remoteChanged || activeDocument?.remoteMissing, pending: activeDocument?.saving }" role="status" aria-live="polite" :title="activeDocument?.savedAt ? `上次保存 ${new Date(activeDocument.savedAt).toLocaleTimeString()}` : ''">{{ fileSaveStatus }}</span><span v-if="activeDocument?.metadataWarning" class="code-save-status warning" :title="activeDocument.metadataWarning">权限/时间未完整保留</span><span v-if="remoteCheckLabel" class="code-remote-check">{{ remoteCheckLabel }}</span><EditorStatusControls v-if="activeDocument && !activeDocument.loading && !activeDocument.error" :path="activeDocument.path" :content="activeDocument.content" :line="activeDocument.line" :column="activeDocument.column" :language="activeDocument.language" :indent="activeDocument.indent || '4'" :disabled="activeDocument.saving || fileMutationBusy || locked" @language="activeDocument.language = $event" @indent="activeDocument.indent = $event" @ending="activeDocument.content = withLineEnding(activeDocument.content, $event)" @goto="editorRefs.get(activeID)?.promptGoTo()" /><button title="切换文件大纲 (Alt+O)" aria-label="切换文件大纲" @click="showPanel('outline')"><ListTree :size="12" />大纲</button><EditorPreferencesPopover :settings="editorSettings" :usage="editorUsage" :disabled="locked" @change="updateEditorSettings" @clear-snapshots="clearSnapshots" /></footer>
    <nav v-if="activeDocument" class="code-mobile-actions" aria-label="编辑器移动操作"><button aria-label="保存文件" :disabled="activeDocument.readOnly || !isDirty(activeDocument) || activeDocument.saving" @click="saveDocument(activeDocument)"><Save :size="15" />保存</button><button aria-label="查找文件" @click="editorRefs.get(activeID)?.search()"><Search :size="15" />查找</button><button aria-label="格式化当前文件或选区" :disabled="activeDocument.readOnly" @click="formatActive"><WandSparkles :size="15" />格式化</button><button aria-label="文件大纲" @click="showPanel('outline')"><ListTree :size="15" />大纲</button><button aria-label="AI 分析当前文件" @click="analyzeFile(activeDocument)"><Sparkles :size="15" />分析</button><button aria-label="查看问题" @click="showPanel('problems')"><CircleAlert :size="15" />问题<i v-if="problems.length" class="code-mobile-problem-count">{{ problems.length }}</i></button></nav>
    <Teleport to="body">
      <nav v-if="branchMenu" ref="branchMenuElement" class="code-tab-context-menu code-branch-context-menu" role="menu" :aria-label="`分支操作 · ${branchMenu.item.name}`" :style="{ left: `${branchMenu.x}px`, top: `${branchMenu.y}px` }" @pointerdown.stop @contextmenu.prevent @keydown="branchMenuKey">
        <header class="code-tab-menu-heading">
          <GitBranch :size="16" />
          <span><strong>{{ branchMenu.item.name }}</strong><small>{{ branchMenu.item.remote ? '远程分支' : branchMenu.item.current ? '当前分支' : '本地分支' }} · {{ branchMenu.item.hash }}</small></span>
        </header>
                <button role="menuitem" :disabled="branchMenu.item.current || !!gitBusy || fullGitBusy || fileMutationBusy" @click="branchMenuAction('switch')"><GitBranch :size="14" /><span>仅切换到此分支</span></button>
                <button role="menuitem" :disabled="branchMenu.item.current || !!gitBusy || fullGitBusy || fileMutationBusy" @click="branchMenuAction('switch-sync')"><CloudDownload :size="14" /><span>切换并同步最新代码</span></button>
                <button role="menuitem" :disabled="branchMenu.item.current || !!gitBusy || fullGitBusy || fileMutationBusy" @click="branchMenuAction('create')"><CirclePlus :size="14" /><span>从此分支新建…</span></button>
                <button role="menuitem" :disabled="branchMenu.item.current || !!gitBusy || fullGitBusy || fileMutationBusy" @click="branchMenuAction('merge')"><GitMerge :size="14" /><span>合并到当前分支…</span></button>
        <hr />
                <button role="menuitem" class="danger" :disabled="branchMenu.item.current || !!gitBusy || fullGitBusy || fileMutationBusy" @click="branchMenuAction('delete')"><Trash2 :size="14" /><span>{{ branchMenu.item.remote ? '删除远程分支…' : '删除本地分支…' }}</span></button>
      </nav>
      <nav v-if="tabMenu" ref="tabMenuElement" class="code-tab-context-menu" role="menu" aria-label="文件标签页操作" :style="{ left: `${tabMenu.x}px`, top: `${tabMenu.y}px` }" @pointerdown.stop @contextmenu.prevent @keydown="tabMenuKey">
        <header class="code-tab-menu-heading">
          <FileTypeIcon :path="tabMenu.doc.path" :size="16" />
          <span><strong>{{ fileName(tabMenu.doc.path) }}</strong><small>{{ relativeRemotePath(props.rootPath, tabMenu.doc.path) }}</small></span>
        </header>
        <button role="menuitem" @click="runTabMenu('close')"><X :size="14" /><span>关闭</span><kbd>Ctrl W</kbd></button>
        <button role="menuitem" :disabled="!documents.some(doc => doc.id !== tabMenu?.doc.id && !pinnedDocuments.includes(doc.path))" @click="runTabMenu('others')"><Files :size="14" /><span>关闭其他未固定标签页</span></button>
        <button role="menuitem" :disabled="!documents.slice(0, Math.max(0, documents.findIndex(doc => doc.id === tabMenu?.doc.id))).some(doc => !pinnedDocuments.includes(doc.path))" @click="runTabMenu('left')"><Columns2 :size="14" /><span>关闭左侧标签页</span></button>
        <button role="menuitem" :disabled="!documents.slice(documents.findIndex(doc => doc.id === tabMenu?.doc.id) + 1).some(doc => !pinnedDocuments.includes(doc.path))" @click="runTabMenu('right')"><Columns2 :size="14" /><span>关闭右侧标签页</span></button>
        <button role="menuitem" :disabled="!documents.some(doc => !pinnedDocuments.includes(doc.path))" @click="runTabMenu('all')"><ChevronsDownUp :size="14" /><span>关闭全部未固定标签页</span></button>
        <hr />
        <button role="menuitem" @click="runTabMenu('pin')"><PinOff v-if="pinnedDocuments.includes(tabMenu.doc.path)" :size="14" /><Pin v-else :size="14" /><span>{{ pinnedDocuments.includes(tabMenu.doc.path) ? '取消固定' : '固定标签页' }}</span></button>
        <button role="menuitem" @click="runTabMenu('copy-path')"><Copy :size="14" /><span>复制路径</span></button>
        <button role="menuitem" @click="runTabMenu('copy-relative')"><Copy :size="14" /><span>复制相对路径</span></button>
        <hr />
        <button role="menuitem" :disabled="!recentlyClosed.length" @click="runTabMenu('reopen')"><History :size="14" /><span>重新打开刚关闭的文件</span><kbd>Ctrl Shift T</kbd></button>
        <button role="menuitem" :disabled="tabMenu.doc.loading || tabMenu.doc.saving || fileMutationBusy" @click="runTabMenu('reload')"><RefreshCw :size="14" /><span>重新加载当前文件</span></button>
        <button role="menuitem" @click="runTabMenu('reveal')"><FolderTree :size="14" /><span>在资源管理器中定位</span></button>
      </nav>
    </Teleport>
<CodeDiffDialog v-if="diffPreview && !locked" v-model="diffOpen" :path="diffPreview.path" :state-key="`${stateKey}:${diffPreview.id}`" :preview="diffPreview.preview" :left="diffPreview.left" :right="diffPreview.right" :left-label="diffPreview.leftLabel" :right-label="diffPreview.rightLabel" :loading="diffPreview.loading" :error="diffPreview.error" :refreshable="!!diffPreview.group" :can-edit="!!diffPreview.group && diffPreview.change?.worktree !== 'D' && !(diffPreview.change?.index === 'D' && diffPreview.change?.worktree === ' ')" :group="diffPreview.group" :hunk-allowed="hunkAllowed" :busy="!!gitBusy || fullGitBusy || fileMutationBusy || gitLoading" :hunk-hint="!hunkAllowed && diffPreview.group ? '重命名、复制及冲突文件请按文件操作' : undefined" @apply-hunk="applyHunk" @refresh="loadDiff(diffPreview)" @load="loadDiff(diffPreview, true)" @edit="editComparedFile" />
    <GitDialog v-if="!locked" ref="fullGitRef" v-model="gitDialogOpen" :host="host" :session-id="sessionId" :initial-path="repository || rootPath" :initial-tab="gitTab" :initial-conflict="gitConflict" :before-operation="beforeFullGitOperation" @changed="gitChanged" @dirty="fullGitDirty = $event" @busy="fullGitBusy = $event" />
    <CodeFileAnalysis v-if="analysisDocument && !locked" v-model="analysisOpen" :path="analysisDocument.path" :content="analysisDocument.content" :dirty="isDirty(analysisDocument)" @locate="locateAnalysis" @diagnostics="(path, content, diagnostics, summary) => receiveAnalysis(analysisDocument!, content, diagnostics, summary)" />
    <CodeFormatPreviewDialog v-if="!locked" v-model="formatOpen" :path="activeDocument?.path || ''" :before="formatBefore" :after="formatAfter" :busy="formatBusy" :formatter-name="formatContext?.formatterName" :parser="formatContext?.parser" :scope="formatContext?.scope" @apply="applyFormat" />
    <CodeHistoryDialog v-if="activeDocument && !locked" v-model="historyOpen" :workspace="stateKey" :path="activeDocument.path" :current="activeDocument.content" :locked="locked" @restore="restoreHistory" />
    <CodeGitTraceDialog v-if="activeDocument && !locked" v-model="gitTraceOpen" :host-i-d="host.id" :repository="repository || ''" :path="relativeRemotePath(repository, activeDocument.path)" :line="activeDocument.line" :dirty="isDirty(activeDocument)" />
    <CodeMergeBranchDialog v-if="!locked" v-model="mergeDialogOpen" :host-id="host.id" :repository="repository || ''" :current="gitStatus?.branch || ''" :busy="!!gitBusy || fullGitBusy || !!fileMutationBusy" @confirm="mergeIntoBranch" />
    <CommandPalette v-if="!locked" v-model="commandPaletteOpen" :items="paletteItems" />
    <div v-if="quickOpen" class="code-quick-overlay" @click.self="quickOpen = false"><section ref="quickDialog" class="code-quick-open" role="dialog" :aria-label="quickOpenRecentOnly ? '最近打开的文件' : '快速打开文件'" aria-modal="true" tabindex="-1"><header><History v-if="quickOpenRecentOnly" :size="16" /><Search v-else :size="16" /><input ref="quickInput" v-model="quickQuery" role="combobox" :aria-label="quickOpenRecentOnly ? '搜索最近打开的文件' : '快速搜索文件'" aria-controls="code-quick-results" aria-expanded="true" :aria-activedescendant="searchResults.length ? `code-quick-result-${quickSelected}` : undefined" :placeholder="quickOpenRecentOnly ? '最近打开的文件；输入可继续筛选' : '按文件名或路径查找'" @keydown="quickNavigate" /><button aria-label="关闭快速打开" @click="quickOpen = false"><X :size="15" /></button></header><div class="code-quick-heading"><span>文件</span><span>所在目录</span></div><div id="code-quick-results" class="code-search-results" role="listbox" aria-label="文件搜索结果"><button v-for="(entry, index) in searchResults" :id="`code-quick-result-${index}`" :key="entry.path" class="code-quick-result" :class="{ active: quickSelected === index }" role="option" :aria-selected="quickSelected === index" :title="relativeRemotePath(rootPath, entry.path)" @pointermove="quickSelected = index" @click="openSearchResult(entry)"><FileTypeIcon :path="entry.path" :size="14" /><span>{{ fileName(entry.path) }}</span><small>{{ directoryLabel(entry.path) }}</small></button><p v-if="!searchResults.length" class="code-panel-empty">{{ indexing ? '正在查找文件…' : '没有匹配的文件' }}</p></div><footer><div class="code-index-summary" role="status" aria-live="polite"><span>{{ indexing ? `${indexProgress.mode} · ${indexProgress.directories} 个目录 · ${indexProgress.files} 个文件` : `${indexedFiles.length} 个文件 · ${indexProgress.mode}` }}{{ indexLimited ? ' · 已达到索引上限，已有结果仍可使用' : '' }}<span v-if="indexError"> · {{ indexError }}</span></span><small>排除 {{ indexProgress.ignored }}<button type="button" :disabled="indexing" @click="indexFiles(true)">重建索引</button></small></div><span>↑ ↓ 选择 · Enter 打开 · Esc 关闭</span></footer></section></div>
    <CodeBranchMergePreviewDialog v-if="!locked" :model-value="Boolean(pendingMergePreview)" :preview="pendingMergePreview?.preview" @update:model-value="value => { if (!value) closeMergePreview() }" @confirm="confirmPendingMerge" />
  </section>
</template>

<style src="../styles-code-workspace.css" />
