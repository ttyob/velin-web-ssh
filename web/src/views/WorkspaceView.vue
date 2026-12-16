<script setup lang="ts">
import BrandLogo from '../components/BrandLogo.vue';
import {
  computed,
  defineAsyncComponent,
  nextTick,
  onBeforeUnmount,
  onMounted,
  reactive,
  ref,
  shallowReactive,
  watch,
} from "vue";
import { useRoute, useRouter } from "vue-router";
import { contextMenuPosition, contextMenuKey } from "../contextMenu";
import { sessionLinkQuery } from "../sessionLink";
import { hostHasSavedAuth } from "../hostAuth";
import { ElMessage, ElMessageBox } from "element-plus";
import {
  Activity,
  Archive,
  BellRing,
  Box,
  Bot,
  BrushCleaning,
  ChevronDown,
  ChevronRight,
  ClipboardPaste,
  CircleCheck,
  CircleHelp,
  CircleStop,
  CodeXml,
  Columns2,
  Copy,
  Database,
  FolderOpen,
  GitBranch,
  Globe2,
  Keyboard,
  KeyboardOff,
  LockKeyhole,
  LogOut,
  Menu,
  Monitor,
  MoreHorizontal,
  PanelLeftClose,
  Pencil,
  Plus,
  Rows2,
  Search,
  Server,
  Settings,
  Share2,
  TerminalSquare,
  Trash2,
  TriangleAlert,
  X,
} from "@lucide/vue";
import { ApiError, api, json } from "../api";
import { useAuthStore } from "../stores/auth";
import type {
  Credential,
  Host,
  PaneNode,
  Preferences,
  TerminalSession,
  WebService,
  WorkspaceLayout,
} from "../types";
import SplitPaneNode from "../components/SplitPaneNode.vue";
import HostDialog from "../components/HostDialog.vue";
import CommandPalette, {
  type PaletteItem,
} from "../components/CommandPalette.vue";
import HostResourceList from "../components/HostResourceList.vue";
import type { HostDropTarget } from "../components/HostGroupNode.vue";
import TmuxInstallDialog from "../components/TmuxInstallDialog.vue";
import ConnectionProgressPane from "../features/connections/ConnectionProgressPane.vue";
import type { PendingConnection } from "../features/connections/types";
import { databaseAPI } from "../features/database-workspace/api";
import type { DatabaseWorkspaceConnection, DatabaseWorkspaceTarget } from "../features/database-workspace/types";
import WebServiceList from "../components/WebServiceList.vue";
import WorkspaceLock from "../components/WorkspaceLock.vue";
import { useWorkspaceLock } from "../composables/useWorkspaceLock";
import { launchNativeRDP, nativeRDPAvailable } from "../rdp";
import {
  applyAccent,
  applyInterfaceTheme,
  findAccent,
  findInterfaceTheme,
  findTerminalTheme,
} from "../themePresets";
import {
  nextSessionAttention,
  resolveTabAttention,
  shouldFlashInactiveTab,
  type TabAttention,
  type TabAttentionKind,
  type TerminalAttentionEvent,
  type TerminalAttentionInput,
  type TerminalAttentionNotice,
} from "../terminalAttention";

const SettingsDrawer = defineAsyncComponent(
  () => import("../components/SettingsDrawer.vue"),
);
const FileManagerDialog = defineAsyncComponent(
  () => import("../components/FileManagerDialog.vue"),
);
const WebProxyDialog = defineAsyncComponent(
  () => import("../components/WebProxyDialog.vue"),
);
const quickChatEntryEnabled = false;
const quickChatOpen = ref(false);
const QuickAIChat = defineAsyncComponent(() => import('../components/QuickAIChat.vue'));
const AgentDialog = defineAsyncComponent(
  () => import("../components/AgentDialog.vue"),
);
const SessionShareDialog = defineAsyncComponent(
  () => import("../components/SessionShareDialog.vue"),
);
const HostMonitorDialog = defineAsyncComponent(
  () => import("../components/HostMonitorDialog.vue"),
);
const DockerDialog = defineAsyncComponent(
  () => import("../components/DockerDialog.vue"),
);
const GitDialog = defineAsyncComponent(
  () => import("../components/GitDialog.vue"),
);
const DatabaseWorkspace = defineAsyncComponent(
  () => import("../features/database-workspace/DatabaseWorkspace.vue"),
);
const DatabaseMainWorkspace = defineAsyncComponent(
  () => import("../features/database-workspace/DatabaseMainWorkspace.vue"),
);
const CodeWorkspace = defineAsyncComponent(
  () => import("../components/CodeWorkspace.vue"),
);
const RemoteDesktopPane = defineAsyncComponent(
  () => import("../components/RemoteDesktopPane.vue"),
);

const router = useRouter(),
  auth = useAuthStore();
const route = useRoute();
const hosts = ref<Host[]>([]),
  credentials = ref<Credential[]>([]),
  sessions = ref<TerminalSession[]>([]),
  webServices = ref<WebService[]>([]),
  databaseConnectionCount = ref(0),
  databaseInitialHostID = ref("");
const databaseMainTarget = ref<DatabaseWorkspaceTarget>();
const databaseManagementEntryEnabled = false;
const pendingConnections = reactive<Record<string, PendingConnection>>({});
const connectionControllers = new Map<string, AbortController>();
const desktopTabs = reactive<
  Record<
    string,
    {
      host: Host;
      status: "connecting" | "connected" | "disconnected" | "error";
    }
  >
>({});
const search = ref(""),
  sessionSearch = ref(""),
  sidebarOpen = ref(true),
  mobileSidebar = ref(false);
const codeFocusMode = ref(false);
const defaultSidebarWidth = 288;
const sidebarWidth = ref(defaultSidebarWidth);
let sidebarResizeCleanup: (() => void) | undefined;
const defaultWebServiceHeight = 168;
const webServiceHeight = ref(defaultWebServiceHeight);
let webServiceResizeCleanup: (() => void) | undefined;
const sessionStatusFilter = ref(""),
  sessionHostFilter = ref(""),
  restoringBackground = ref(false),
  cleaningSessions = ref(false);
const hostDialog = ref(false),
  settingsOpen = ref(false),
  helpOpen = ref(false),
  sessionsDialog = ref(false),
  newTabDialog = ref(false),
  newTabMode = ref<"choice" | "hosts">("choice"),
  newTabHostID = ref(""),
  fileManagerOpen = ref(false),
  fileManagerHost = ref<Host>(),
  fileManagerSessionID = ref(""),
  fileManagerPath = ref("."),
  webProxyOpen = ref(false),
  webProxyHost = ref<Host>(),
  agentOpen = ref(false),
  agentHost = ref<Host>(),
  agentTabID = ref(""),
  agentQuotedText = ref(""),
  agentQuoteSeq = ref(0),
  settingsInitialTab = ref(""),
  sessionShareOpen = ref(false),
  sessionShareSession = ref<TerminalSession>(),
  hostMonitorOpen = ref(false),
  hostMonitorHost = ref<Host>(),
  dockerOpen = ref(false),
  dockerHost = ref<Host>(),
  dockerSessionID = ref(""),
  gitOpen = ref(false),
  gitHost = ref<Host>(),
  gitSessionID = ref(""),
  gitPath = ref(""),
  tmuxInstallOpen = ref(false),
  tmuxInstallHost = ref<Host>(),
  editingWebService = ref<WebService>(),
  editingHost = ref<Host>();
let tmuxInstallRetry: (() => Promise<void>) | undefined;
let tmuxNormalFallback: (() => Promise<void>) | undefined;
const sessionDirectories = reactive<Record<string, string>>({});
const terminalTitles = reactive<Record<string, string>>({});
const codeTabs = reactive<Record<string, { host: Host; sessionID: string; path: string; terminalTabID: string; dirty: boolean }>>({});
const codeTabOrder = ref<string[]>([]);
const activeCodeTabID = ref("");
const openingCode = ref(false);
type CodeWorkspaceHandle = { confirmClose: () => Promise<boolean>; focus: () => void; refresh: () => Promise<void> };
const codeWorkspaceRefs = new Map<string, CodeWorkspaceHandle>();
const codeFileManagerTabID = ref("");
const codeTerminalTargets = shallowReactive<Record<string, HTMLElement | undefined>>({});
const codeTerminalResizing = shallowReactive<Record<string, boolean>>({});
const activeCodeTerminal = computed(() => {
  const id = activeCodeTabID.value, project = codeTabs[id], target = codeTerminalTargets[id];
  return project && target && !locked.value ? { sessionID: project.sessionID, target, resizing: codeTerminalResizing[id] || false } : undefined;
});
const conversationSessions = reactive<Record<string, boolean>>({});
const sessionAttention = reactive<Record<string, TerminalAttentionNotice>>({});
const agentTabAttention = reactive<Record<string, TerminalAttentionNotice>>({});
const unseenEndedTabs = reactive<Record<string, boolean>>({});
const pendingTerminalCommands = reactive<Record<string, string>>({});
const connecting = ref<string>(),
  testing = ref<string>(),
  openingWebService = ref<string>(),
  workspaceVersion = ref(0),
  saveTimer = ref<number>();
const paneTreeRefs = new Map<string, any>();
let savedInterfaceTheme = "dark";
let savedAccentColor = "#5b8cff";
try {
  savedInterfaceTheme = localStorage.getItem("velin-interface-theme") || "dark";
  savedAccentColor =
    findAccent(localStorage.getItem("velin-accent-color") || savedAccentColor).value;
} catch {}
const preferences = reactive<Preferences>({
  theme: findInterfaceTheme(savedInterfaceTheme).id,
  accentColor: savedAccentColor,
  terminalTheme: "velin",
  fontSize: 14,
  lineHeight: 1.25,
  fontWeight: 400,
  letterSpacing: 0,
  foreground: "#d8deea",
  background: "#111318",
  cursorColor: "#8eafff",
  cursorStyle: "block",
  cursorBlink: true,
  pasteGuard: true,
  visualBell: true,
  soundBell: false,
  lockEnabled: false,
  autoLockMinutes: 15,
  lockOnShortcut: true,
});
watch(() => preferences.accentColor, applyAccent, { immediate: true });
watch(() => preferences.theme, applyInterfaceTheme, { immediate: true });
watch(settingsOpen, (open) => {
  if (!open) {
    settingsInitialTab.value = "";
  }
});
const sidebarStyle = computed(() => ({
  "--sidebar-width": `${sidebarWidth.value}px`,
  "--web-service-height": `${webServiceHeight.value}px`,
}));
const layout = reactive<WorkspaceLayout>({
  tabs: [],
  trees: {},
  focused: {},
  maximized: {},
});
const pinnedSessionIDs = ref<string[]>([]);
const mobileCtrl = ref(false),
  mobileAlt = ref(false);
const contextMenu = reactive({ open: false, x: 0, y: 0, leafID: "" });
const tabContextMenu = reactive({
  open: false,
  x: 0,
  y: 0,
  tabID: "",
  kind: "terminal" as "terminal" | "code",
});
const tabContextSession = computed(() =>
  tabContextMenu.kind === "terminal" ? tabSession(tabContextMenu.tabID) : undefined,
);
const tabContextHost = computed(() =>
  tabContextMenu.kind === "terminal"
    ? tabHost(tabContextMenu.tabID)
    : codeTabs[tabContextMenu.tabID]?.host,
);
const editingTabID = ref("");
const editingTabName = ref("");
const editingTabSaving = ref(false);
const tabRenameInput = ref<HTMLInputElement[] | HTMLInputElement | null>(null);
const tabsScrollEl = ref<HTMLElement | null>(null);
const tabsScrollState = reactive({ left: false, right: false, overflow: false });
const tabsOverviewOpen = ref(false);
const dragTab = reactive({
  kind: "" as "" | "terminal" | "code",
  id: "",
  overID: "",
  position: "before" as "before" | "after",
});
let tabsResizeObserver: ResizeObserver | null = null;
const dockerContext = reactive({
  sessionID: "",
  checking: false,
  conversation: false,
  installed: undefined as boolean | undefined,
});
let dockerContextRequest = 0;
const gitMenuDisabled = computed(
  () => dockerContext.checking,
);
const dockerMenuDisabled = computed(
  () =>
    dockerContext.checking ||
    dockerContext.installed === false,
);
const splitDialog = reactive({
  open: false,
  direction: "horizontal" as "horizontal" | "vertical",
  tabID: "",
  leafID: "",
  hostID: "",
});
const splitHosts = computed(() =>
  hosts.value.filter((host) => !host.protocol || host.protocol === "ssh"),
);

const visibleHosts = computed(() => {
  const q = search.value.toLowerCase();
  return hosts.value.filter(
    (h) =>
      !q ||
      `${h.name} ${h.address} ${h.groupName} ${h.tags}`
        .toLowerCase()
        .includes(q),
  );
});
const visibleSessions = computed(() => {
  const q = sessionSearch.value.toLowerCase();
  return sessions.value
    .filter((s) => {
      const host = sessionHost(s);
      return (
        (!q ||
          `${s.name} ${s.status} ${host?.name || ""} ${host?.address || ""}`
            .toLowerCase()
            .includes(q)) &&
        (!sessionStatusFilter.value ||
          s.status === sessionStatusFilter.value) &&
        (!sessionHostFilter.value || s.hostID === sessionHostFilter.value)
      );
    })
    .sort(
      (a, b) =>
        Number(pinnedSessionIDs.value.includes(b.id)) -
          Number(pinnedSessionIDs.value.includes(a.id)) ||
        b.updatedAt.localeCompare(a.updatedAt),
    );
});
const activeTree = computed<PaneNode | undefined>(() =>
  layout.active ? layout.trees?.[layout.active] : undefined,
);
const activePaneSessions = computed(() => {
  const tree = activeTree.value;
  if (!tree) return [];
  return collectSessionIDs(tree)
    .map((id) => sessions.value.find((session) => session.id === id))
    .filter((session): session is TerminalSession => Boolean(session));
});
const visibleSessionIDs = computed(() => {
  const ids = Object.values(layout.trees || {}).flatMap((tree) =>
    collectSessionIDs(tree),
  );
  return new Set(ids);
});
const currentSessionIDs = computed(
  () =>
    new Set(
      Object.values(layout.trees || {}).flatMap((tree) =>
        collectSessionIDs(tree),
      ),
    ),
);
const backgroundSessions = computed(() =>
  sessions.value.filter(
    (s) => !visibleSessionIDs.value.has(s.id) && s.status !== "ended",
  ),
);
const tabIndicators = computed<Record<string, TabAttention>>(() => {
  const indicators: Record<string, TabAttention> = {};
  for (const tabID of layout.tabs) {
    const items: TerminalAttentionInput[] = [];
    const pending = pendingConnections[tabID];
    if (pending?.stage === "failed") {
      items.push({ name: pending.name, status: "unreachable" });
    }
    const tree = layout.trees?.[tabID];
    if (tree) {
      for (const id of collectSessionIDs(tree)) {
        const session = sessions.value.find((item) => item.id === id);
        if (!session) continue;
        items.push({
          name: session.name,
          status: session.status,
          notice: sessionAttention[session.id],
        });
      }
    }
    if (agentOpen.value && agentTabID.value === tabID && agentTabAttention[tabID]) {
      items.push({
        name: tabTitle(tabID),
        status: "attached",
        notice: agentTabAttention[tabID],
        source: "agent",
      });
    }
    const indicator = resolveTabAttention(items);
    if (indicator) indicators[tabID] = indicator;
  }
  return indicators;
});
const tabAlertPriority: Record<TabAttentionKind, number> = {
  required: 4,
  bell: 3,
  ended: 2,
  settled: 1,
};
const tabFlashKinds = computed<Record<string, TabAttentionKind>>(() => {
  const result: Record<string, TabAttentionKind> = {};
  for (const tabID of layout.tabs) {
    if (!activeCodeTabID.value && layout.active === tabID) continue;
    const kind = shouldFlashInactiveTab(tabIndicators.value[tabID], {
      endedUnseen: Boolean(unseenEndedTabs[tabID]),
    });
    if (kind) result[tabID] = kind;
  }
  return result;
});
const overviewAlertKind = computed<TabAttentionKind | undefined>(() => {
  let best: TabAttentionKind | undefined;
  for (const kind of Object.values(tabFlashKinds.value)) {
    if (!best || tabAlertPriority[kind] > tabAlertPriority[best]) best = kind;
  }
  return best;
});
const activeWorkspaceSessions = computed(
  () =>
    [...new Set(Object.values(layout.trees || {}).flatMap(collectSessionIDs))]
      .map((id) => sessions.value.find((item) => item.id === id))
      .filter(Boolean) as TerminalSession[],
);
const activeSidebarHostID = computed(() => {
  if (activeCodeTabID.value && codeTabs[activeCodeTabID.value]) {
    return codeTabs[activeCodeTabID.value].host.id;
  }
  return layout.active ? tabHost(layout.active)?.id || "" : "";
});
const connectedHostIDs = computed(() => {
  const ids = new Set<string>();
  for (const session of sessions.value) {
    if (session.hostID && session.status === "attached") {
      ids.add(session.hostID);
    }
  }
  for (const desktop of Object.values(desktopTabs)) {
    if (desktop.host?.id && desktop.status === "connected") {
      ids.add(desktop.host.id);
    }
  }
  return ids;
});

function nodeID() {
  return (
    globalThis.crypto?.randomUUID?.() ||
    `pane-${Date.now()}-${Math.random().toString(16).slice(2)}`
  );
}
function leaf(sessionID: string): PaneNode {
  return { type: "leaf", id: nodeID(), sessionID };
}
function collectSessionIDs(node: PaneNode): string[] {
  return node.type === "leaf"
    ? [node.sessionID]
    : [...collectSessionIDs(node.first), ...collectSessionIDs(node.second)];
}
function collectLeafIDs(node: PaneNode): string[] {
  return node.type === "leaf"
    ? [node.id]
    : [...collectLeafIDs(node.first), ...collectLeafIDs(node.second)];
}
function firstLeafID(node: PaneNode) {
  return collectLeafIDs(node)[0];
}
function leafForSession(node: PaneNode, sessionID: string): string | undefined {
  if (node.type === "leaf")
    return node.sessionID === sessionID ? node.id : undefined;
  return (
    leafForSession(node.first, sessionID) ||
    leafForSession(node.second, sessionID)
  );
}
function tabForSession(sessionID: string) {
  return layout.tabs.find(
    (tab) =>
      layout.trees?.[tab] &&
      collectSessionIDs(layout.trees[tab]).includes(sessionID),
  );
}
function tabSession(tabID: string) {
  const tree = layout.trees?.[tabID];
  return tree
    ? sessions.value.find(
        (session) => session.id === collectSessionIDs(tree)[0],
      )
    : undefined;
}
function tabHost(tabID: string) {
  const pending = pendingConnections[tabID]?.host;
  if (pending) return pending;
  const desktop = desktopTabs[tabID]?.host;
  if (desktop) return desktop;
  const session = tabSession(tabID);
  return session ? sessionHost(session) : undefined;
}
function tabKind(tabID: string): "ssh" | "vnc" | "rdp" {
  const protocol = tabHost(tabID)?.protocol;
  if (protocol === "vnc" || protocol === "rdp") return protocol;
  return "ssh";
}
function tabPaneCount(tabID: string) {
  const tree = layout.trees?.[tabID];
  return tree ? collectSessionIDs(tree).length : 0;
}
const allOpenTabs = computed<Array<{ kind: "terminal" | "code"; id: string }>>(() => [
  ...layout.tabs.map((id) => ({ kind: "terminal" as const, id })),
  ...codeTabOrder.value.map((id) => ({ kind: "code" as const, id })),
]);
const totalTabCount = computed(() => allOpenTabs.value.length);
const tabContextIndex = computed(() =>
  allOpenTabs.value.findIndex(
    (item) => item.kind === tabContextMenu.kind && item.id === tabContextMenu.tabID,
  ),
);
const tabContextOtherTabs = computed(() =>
  allOpenTabs.value.filter(
    (item) => !(item.kind === tabContextMenu.kind && item.id === tabContextMenu.tabID),
  ),
);
const tabContextRightTabs = computed(() =>
  tabContextIndex.value >= 0 ? allOpenTabs.value.slice(tabContextIndex.value + 1) : [],
);
const tabContextTitle = computed(() => {
  if (tabContextMenu.kind === "code") {
    const tab = codeTabs[tabContextMenu.tabID];
    return tab ? tab.path.split("/").at(-1) || "/" : "代码编辑器";
  }
  return tabTitle(tabContextMenu.tabID);
});
const tabContextSubtitle = computed(() => {
  if (tabContextMenu.kind === "code") {
    const tab = codeTabs[tabContextMenu.tabID];
    return tab ? `${tab.host.name} · ${tab.path}` : "";
  }
  const host = tabContextHost.value;
  if (!host) return "";
  return host.username ? `${host.username}@${host.address}` : host.address;
});
function tabTitle(tabID: string) {
  return pendingConnections[tabID]?.name || desktopTabs[tabID]?.host.name || tabSession(tabID)?.name || "已结束会话";
}
function tabDescription(tabID: string) {
  const session = tabSession(tabID);
  if (!session) return tabTitle(tabID);
  const host = sessionHost(session);
  return [session.name, host && `${host.name} · ${host.username}@${host.address}`, terminalTitles[session.id], "双击名称或右键重命名"]
    .filter(Boolean).join("\n");
}
function fitWorkspaceMenu(state: { x: number; y: number; open: boolean }, selector: string) {
  if (!state.open) return;
  const element = document.querySelector<HTMLElement>(selector);
  if (!element) return;
  Object.assign(state, contextMenuPosition(state, element));
  element.querySelector<HTMLButtonElement>('button:not(:disabled)')?.focus({ preventScroll: true });
}
function workspaceMenuKey(event: KeyboardEvent) { contextMenuKey(event, event.currentTarget as HTMLElement, () => { closeContextMenus(); activePaneTree()?.focus?.(); }); }
function closeContextMenus() {
  contextMenu.open = false;
  tabContextMenu.open = false;
  tabsOverviewOpen.value = false;
}
function openTabContext(
  event: MouseEvent,
  tabID: string,
  kind: "terminal" | "code" = "terminal",
) {
  closeContextMenus();
  tabContextMenu.kind = kind;
  tabContextMenu.tabID = tabID;
  tabContextMenu.x = event.clientX; tabContextMenu.y = event.clientY;
  tabContextMenu.open = true;
  void nextTick(() => fitWorkspaceMenu(tabContextMenu, '.tab-context-menu'));
}
function focusTabRenameInput() {
  const target = Array.isArray(tabRenameInput.value)
    ? tabRenameInput.value[0]
    : tabRenameInput.value;
  if (!target) return;
  target.focus();
  target.select();
}
function renameTabSession(tabID: string) {
  const session = tabSession(tabID);
  closeContextMenus();
  if (!session) return;
  editingTabID.value = tabID;
  editingTabName.value = session.name;
  editingTabSaving.value = false;
  void nextTick(focusTabRenameInput);
}
function cancelInlineTabRename() {
  editingTabID.value = "";
  editingTabName.value = "";
  editingTabSaving.value = false;
}
async function commitInlineTabRename(tabID: string, fromBlur = false) {
  if (editingTabID.value !== tabID || editingTabSaving.value) return;
  const session = tabSession(tabID);
  if (!session) {
    cancelInlineTabRename();
    return;
  }
  const name = editingTabName.value.trim();
  if (!name || [...name].length > 80) {
    ElMessage.warning("会话名称需为 1 到 80 个字符");
    if (fromBlur) cancelInlineTabRename();
    else void nextTick(focusTabRenameInput);
    return;
  }
  if (name === session.name) {
    cancelInlineTabRename();
    return;
  }
  editingTabSaving.value = true;
  try {
    const saved = await api<TerminalSession>(`/api/sessions/${session.id}`, {
      method: "PATCH",
      body: json({ name }),
    });
    const current = sessions.value.find((item) => item.id === session.id);
    if (current) {
      current.name = saved.name;
      current.updatedAt = saved.updatedAt;
    }
    ElMessage.success("会话名称已更新");
  } catch (error) {
    ElMessage.error(
      error instanceof Error ? error.message : "保存会话名称失败，请重试",
    );
  } finally {
    cancelInlineTabRename();
  }
}
function onTabAuxClick(event: MouseEvent, tabID: string) {
  if (event.button !== 1) return;
  void closeTab(tabID);
}
function onCodeTabAuxClick(event: MouseEvent, id: string) {
  if (event.button !== 1) return;
  void closeCodeTab(id);
}
function onTabDragStart(
  event: DragEvent,
  kind: "terminal" | "code",
  id: string,
) {
  if (editingTabID.value === id) {
    event.preventDefault();
    return;
  }
  closeContextMenus();
  dragTab.kind = kind;
  dragTab.id = id;
  dragTab.overID = "";
  if (event.dataTransfer) {
    event.dataTransfer.effectAllowed = "move";
    event.dataTransfer.setData("text/plain", `${kind}:${id}`);
  }
}
function onTabDragOver(
  event: DragEvent,
  kind: "terminal" | "code",
  id: string,
) {
  if (dragTab.kind !== kind || !dragTab.id || dragTab.id === id) return;
  event.preventDefault();
  if (event.dataTransfer) event.dataTransfer.dropEffect = "move";
  const rect = (event.currentTarget as HTMLElement).getBoundingClientRect();
  dragTab.overID = id;
  dragTab.position =
    event.clientX - rect.left < rect.width / 2 ? "before" : "after";
}
function onTabDrop(event: DragEvent, kind: "terminal" | "code", id: string) {
  if (dragTab.kind !== kind || !dragTab.id || dragTab.id === id) {
    clearTabDrag();
    return;
  }
  event.preventDefault();
  const list = kind === "terminal" ? [...layout.tabs] : [...codeTabOrder.value];
  const fromIndex = list.indexOf(dragTab.id);
  const targetIndex = list.indexOf(id);
  if (fromIndex >= 0 && targetIndex >= 0 && fromIndex !== targetIndex) {
    const [moved] = list.splice(fromIndex, 1);
    const nextTarget = list.indexOf(id);
    const insertAt = dragTab.position === "after" ? nextTarget + 1 : nextTarget;
    list.splice(insertAt, 0, moved);
    if (kind === "terminal") {
      layout.tabs = list;
      scheduleSave();
    } else {
      codeTabOrder.value = list;
    }
  }
  clearTabDrag();
}
function clearTabDrag() {
  dragTab.kind = "";
  dragTab.id = "";
  dragTab.overID = "";
}
function updateTabsScrollState() {
  const el = tabsScrollEl.value;
  if (!el) return;
  const overflow = el.scrollWidth > el.clientWidth + 2;
  tabsScrollState.overflow = overflow;
  tabsScrollState.left = overflow && el.scrollLeft > 2;
  tabsScrollState.right =
    overflow && el.scrollLeft + el.clientWidth < el.scrollWidth - 2;
}
function onTabsWheel(event: WheelEvent) {
  const el = tabsScrollEl.value;
  if (!el || el.scrollWidth <= el.clientWidth + 1) return;
  if (Math.abs(event.deltaY) > Math.abs(event.deltaX)) {
    event.preventDefault();
    el.scrollLeft += event.deltaY;
    updateTabsScrollState();
  }
}
function scrollActiveTabIntoView() {
  const el = tabsScrollEl.value;
  if (!el) return;
  const active = el.querySelector<HTMLElement>(".terminal-tab.active");
  active?.scrollIntoView({ block: "nearest", inline: "nearest" });
  updateTabsScrollState();
}
function toggleTabsOverview() {
  const next = !tabsOverviewOpen.value;
  closeContextMenus();
  tabsOverviewOpen.value = next;
}
function duplicateContextTab() {
  const host = tabContextHost.value;
  closeContextMenus();
  if (!host) return;
  void connect(host);
}
function backgroundContextTab() {
  const tabID = tabContextMenu.tabID;
  closeContextMenus();
  if (!tabID) return;
  moveBackground(tabID);
  ElMessage.info("会话已移到后台");
}
function returnContextCodeToTerminal() {
  const id = tabContextMenu.tabID;
  closeContextMenus();
  if (id) returnToCodeTerminal(id);
}
async function closeTabsBatch(
  items: Array<{ kind: "terminal" | "code"; id: string }>,
) {
  if (!items.length) return;
  const terminalIDs = items
    .filter((item) => item.kind === "terminal")
    .map((item) => item.id);
  const codeIDs = items
    .filter((item) => item.kind === "code")
    .map((item) => item.id);
  if (terminalIDs.length === 1 && !codeIDs.length) {
    await closeTab(terminalIDs[0]);
    return;
  }
  const runningMap = new Map<string, TerminalSession>();
  for (const tabID of terminalIDs) {
    if (desktopTabs[tabID]) continue;
    const tree = layout.trees?.[tabID];
    if (!tree) continue;
    for (const sid of collectSessionIDs(tree)) {
      const session = sessions.value.find((item) => item.id === sid);
      if (session && session.status !== "ended") runningMap.set(sid, session);
    }
  }
  const running = [...runningMap.values()];
  if (running.length) {
    try {
      await ElMessageBox.confirm(
        `将关闭 ${terminalIDs.length} 个标签，终止将结束其中 ${running.length} 个运行中的远程会话及任务。`,
        "批量关闭终端标签",
        {
          confirmButtonText: "全部终止并关闭",
          cancelButtonText: "全部移到后台",
          distinguishCancelAndClose: true,
          type: "warning",
        },
      );
      for (const tabID of terminalIDs) moveBackground(tabID);
      await terminateClosedSessions(running);
    } catch (action) {
      if (action === "cancel") {
        for (const tabID of terminalIDs) moveBackground(tabID);
        ElMessage.info("已将相关会话移到后台");
      } else {
        return;
      }
    }
  } else {
    for (const tabID of terminalIDs) moveBackground(tabID);
  }
  for (const id of codeIDs) {
    await closeCodeTab(id);
  }
}
function renamePaneSession() {
  const tree = activeTree.value;
  const session = tree && sessionForLeaf(tree, contextMenu.leafID);
  closeContextMenus();
  if (session) void renameSession(session);
}
function closeContextTab() {
  const tabID = tabContextMenu.tabID;
  const kind = tabContextMenu.kind;
  closeContextMenus();
  if (kind === "code") void closeCodeTab(tabID);
  else void closeTab(tabID);
}
function closeOtherContextTabs() {
  const targets = [...tabContextOtherTabs.value];
  closeContextMenus();
  void closeTabsBatch(targets);
}
function closeRightContextTabs() {
  const targets = [...tabContextRightTabs.value];
  closeContextMenus();
  void closeTabsBatch(targets);
}
function closeAllContextTabs() {
  const targets = [...allOpenTabs.value];
  closeContextMenus();
  void closeTabsBatch(targets);
}
function tabStatus(tabID: string) {
  return pendingConnections[tabID] ? (pendingConnections[tabID].stage === "failed" ? "unreachable" : "creating") : desktopTabs[tabID]?.status || tabSession(tabID)?.status || "ended";
}
function cleanTree(
  node: unknown,
  valid: Set<string>,
  used: Set<string>,
): PaneNode | null {
  if (!node || typeof node !== "object") return null;
  const value = node as any;
  if (
    value.type === "leaf" &&
    typeof value.sessionID === "string" &&
    valid.has(value.sessionID) &&
    !used.has(value.sessionID)
  ) {
    used.add(value.sessionID);
    return {
      type: "leaf",
      id: typeof value.id === "string" ? value.id : nodeID(),
      sessionID: value.sessionID,
    };
  }
  if (
    value.type === "split" &&
    (value.direction === "horizontal" || value.direction === "vertical")
  ) {
    const first = cleanTree(value.first, valid, used),
      second = cleanTree(value.second, valid, used);
    if (!first) return second;
    if (!second) return first;
    return {
      type: "split",
      id: typeof value.id === "string" ? value.id : nodeID(),
      direction: value.direction,
      ratio: Math.min(0.82, Math.max(0.18, Number(value.ratio) || 0.5)),
      first,
      second,
    };
  }
  return null;
}
function splitTree(
  node: PaneNode,
  target: string,
  direction: "horizontal" | "vertical",
  sessionID: string,
): PaneNode {
  if (node.type === "leaf")
    return node.id === target
      ? {
          type: "split",
          id: nodeID(),
          direction,
          ratio: 0.5,
          first: node,
          second: leaf(sessionID),
        }
      : node;
  return {
    ...node,
    first: splitTree(node.first, target, direction, sessionID),
    second: splitTree(node.second, target, direction, sessionID),
  };
}
function removeLeaf(node: PaneNode, target: string): PaneNode | null {
  if (node.type === "leaf") return node.id === target ? null : node;
  const first = removeLeaf(node.first, target),
    second = removeLeaf(node.second, target);
  return first && second ? { ...node, first, second } : first || second;
}
function removeSession(node: PaneNode, sessionID: string): PaneNode | null {
  if (node.type === "leaf") return node.sessionID === sessionID ? null : node;
  const first = removeSession(node.first, sessionID),
    second = removeSession(node.second, sessionID);
  return first && second ? { ...node, first, second } : first || second;
}
function setRatio(
  node: PaneNode,
  nodeIDValue: string,
  ratio: number,
): PaneNode {
  if (node.type === "leaf") return node;
  if (node.id === nodeIDValue) return { ...node, ratio };
  return {
    ...node,
    first: setRatio(node.first, nodeIDValue, ratio),
    second: setRatio(node.second, nodeIDValue, ratio),
  };
}
function copyLayout(value: WorkspaceLayout): WorkspaceLayout {
  return JSON.parse(JSON.stringify(value));
}
function captureLayout(): WorkspaceLayout {
  const tabs = layout.tabs.filter((id) => !desktopTabs[id] && !pendingConnections[id]);
  const trees = Object.fromEntries(
    tabs.flatMap((id) => (layout.trees?.[id] ? [[id, layout.trees[id]]] : [])),
  );
  const focused = Object.fromEntries(
    tabs.flatMap((id) => (layout.focused?.[id] ? [[id, layout.focused[id]]] : [])),
  );
  return copyLayout({
    tabs,
    active: tabs.includes(layout.active || "") ? layout.active : tabs[0],
    trees,
    focused,
    maximized: {},
    pinnedSessionIDs: pinnedSessionIDs.value,
  });
}
function normalizeLayout(
  saved: WorkspaceLayout,
  valid: Set<string>,
): WorkspaceLayout {
  const normalized: WorkspaceLayout = {
      tabs: [],
      trees: {},
      focused: {},
      maximized: {},
    },
    used = new Set<string>();
  for (const id of Array.isArray(saved.tabs) ? saved.tabs : []) {
    const restored =
      cleanTree(saved.trees?.[id], valid, used) ||
      (valid.has(id) && !used.has(id) ? leaf(id) : null);
    if (!restored) continue;
    for (const sessionID of collectSessionIDs(restored)) used.add(sessionID);
    normalized.tabs.push(id);
    normalized.trees![id] = restored;
    const leaves = collectLeafIDs(restored),
      savedFocus = saved.focused?.[id];
    normalized.focused![id] =
      savedFocus && leaves.includes(savedFocus) ? savedFocus : leaves[0];
  }
  normalized.active = normalized.tabs.includes(saved.active || "")
    ? saved.active
    : normalized.tabs[0];
  return normalized;
}
function applyLayout(value: WorkspaceLayout) {
  layout.tabs = [...value.tabs];
  layout.active = value.active;
  layout.trees = copyLayout(value).trees || {};
  layout.focused = { ...(value.focused || {}) };
  layout.maximized = {};
}
function setSidebarWidth(value: number, persist = false) {
  const max = Math.max(280, Math.min(480, window.innerWidth - 360));
  sidebarWidth.value = Math.round(Math.min(max, Math.max(220, value)));
  if (persist) {
    try {
      localStorage.setItem("velin-sidebar-width", String(sidebarWidth.value));
    } catch {}
  }
}
function startSidebarResize(event: PointerEvent) {
  if (!sidebarOpen.value || window.innerWidth <= 760) return;
  event.preventDefault();
  webServiceResizeCleanup?.();
  document.body.classList.add("is-resizing-sidebar");
  // Track pointer movement relative to where the drag began. The sidebar no
  // longer starts at x=0 (the activity rail sits to its left), so the pointer's
  // absolute X is not its width.
  const startX = event.clientX;
  const startWidth = sidebarWidth.value;
  const handle = event.currentTarget as HTMLElement | null;
  try {
    handle?.setPointerCapture(event.pointerId);
  } catch {}
  const move = (next: PointerEvent) =>
    setSidebarWidth(startWidth + (next.clientX - startX));
  const stop = () => {
    setSidebarWidth(sidebarWidth.value, true);
    try {
      handle?.releasePointerCapture(event.pointerId);
    } catch {}
    document.body.classList.remove("is-resizing-sidebar");
    window.removeEventListener("pointermove", move);
    window.removeEventListener("pointerup", stop);
    window.removeEventListener("pointercancel", stop);
    window.removeEventListener("blur", stop);
    sidebarResizeCleanup = undefined;
  };
  sidebarResizeCleanup?.();
  sidebarResizeCleanup = stop;
  window.addEventListener("pointermove", move);
  window.addEventListener("pointerup", stop);
  window.addEventListener("pointercancel", stop);
  window.addEventListener("blur", stop);
}
function resizeSidebarByKeyboard(event: KeyboardEvent) {
  if (event.key !== "ArrowLeft" && event.key !== "ArrowRight") return;
  event.preventDefault();
  setSidebarWidth(
    sidebarWidth.value + (event.key === "ArrowRight" ? 12 : -12),
    true,
  );
}
function resetSidebarWidth() {
  setSidebarWidth(defaultSidebarWidth, true);
}
function setWebServiceHeight(value: number, persist = false) {
  const sidebar = document.querySelector<HTMLElement>(".sidebar");
  const availableHeight = sidebar?.clientHeight || window.innerHeight;
  const max = Math.max(82, availableHeight - 276);
  webServiceHeight.value = Math.round(Math.min(max, Math.max(82, value)));
  if (persist) {
    try {
      localStorage.setItem(
        "velin-web-service-height",
        String(webServiceHeight.value),
      );
    } catch {}
  }
}
function startWebServiceResize(event: PointerEvent) {
  if (!sidebarOpen.value || window.innerWidth <= 760) return;
  event.preventDefault();
  event.stopPropagation();
  sidebarResizeCleanup?.();
  webServiceResizeCleanup?.();
  document.body.classList.add("is-resizing-web-service");
  // Delta-based: dragging up grows the panel. Independent of where the sidebar
  // footer is (it is hidden on desktop now that settings live on the rail).
  const startY = event.clientY;
  const startHeight = webServiceHeight.value;
  const handle = event.currentTarget as HTMLElement | null;
  try {
    handle?.setPointerCapture(event.pointerId);
  } catch {}
  const move = (next: PointerEvent) =>
    setWebServiceHeight(startHeight + (startY - next.clientY));
  const stop = () => {
    setWebServiceHeight(webServiceHeight.value, true);
    try {
      handle?.releasePointerCapture(event.pointerId);
    } catch {}
    document.body.classList.remove("is-resizing-web-service");
    window.removeEventListener("pointermove", move);
    window.removeEventListener("pointerup", stop);
    window.removeEventListener("pointercancel", stop);
    window.removeEventListener("blur", stop);
    webServiceResizeCleanup = undefined;
  };
  webServiceResizeCleanup = stop;
  window.addEventListener("pointermove", move);
  window.addEventListener("pointerup", stop);
  window.addEventListener("pointercancel", stop);
  window.addEventListener("blur", stop);
}
function resizeWebServiceByKeyboard(event: KeyboardEvent) {
  if (event.key !== "ArrowUp" && event.key !== "ArrowDown") return;
  event.preventDefault();
  setWebServiceHeight(
    webServiceHeight.value + (event.key === "ArrowUp" ? 12 : -12),
    true,
  );
}
function resetWebServiceHeight() {
  setWebServiceHeight(defaultWebServiceHeight, true);
}
async function load() {
  try {
    const [h, c, s, w, p, web, lockPINStatus] = await Promise.all([
      api<Host[]>("/api/hosts"),
      api<Credential[]>("/api/credentials"),
      api<TerminalSession[]>("/api/sessions", { cache: "no-store" }),
      api<{ layout: WorkspaceLayout; version: number }>("/api/workspace"),
      api<Partial<Preferences>>("/api/preferences"),
      api<WebService[]>("/api/web-services"),
      api<{ configured: boolean }>("/api/auth/lock-pin"),
    ]);
    hosts.value = h;
    credentials.value = c;
    sessions.value = s;
    webServices.value = web;
    if (databaseManagementEntryEnabled) {
      void databaseAPI<DatabaseWorkspaceConnection[]>("/api/databases/v1/connections")
        .then(values => { databaseConnectionCount.value = values.length })
        .catch(() => { databaseConnectionCount.value = 0 });
    }
    workspaceVersion.value = w.version;
    Object.assign(preferences, p);
    preferences.accentColor = findAccent(preferences.accentColor).value;
    if (preferences.terminalTheme === "velin") {
      const terminalPreset = findTerminalTheme("velin");
      preferences.background = terminalPreset.background;
      preferences.foreground = terminalPreset.foreground;
      preferences.cursorColor = terminalPreset.cursor;
    }
    delete (preferences as Preferences & { lockOnHidden?: boolean })
      .lockOnHidden;
    preferences.lockEnabled &&= lockPINStatus.configured;
    delete (preferences as Preferences & { fontFamily?: string }).fontFamily;
    const valid = new Set(s.map((item) => item.id)),
      saved = (w.layout || {}) as unknown;
    const isDocument = (
      value: unknown,
    ): value is {
      activeWorkspaceID: string;
      workspaces: Array<{ id: string; layout: WorkspaceLayout }>;
      pinnedSessionIDs?: string[];
    } =>
      Boolean(
        value &&
        typeof value === "object" &&
        (value as any).schema === 2 &&
        Array.isArray((value as any).workspaces),
      );
    if (isDocument(saved)) {
      const document = saved;
      pinnedSessionIDs.value = (document.pinnedSessionIDs || []).filter((id) =>
        valid.has(id),
      );
      const selected =
        document.workspaces.find(
          (item) => item.id === document.activeWorkspaceID,
        ) || document.workspaces[0];
      applyLayout(normalizeLayout(selected?.layout || { tabs: [] }, valid));
    } else {
      const savedLayout = (saved || {}) as WorkspaceLayout;
      pinnedSessionIDs.value = (savedLayout.pinnedSessionIDs || []).filter(
        (id) => valid.has(id),
      );
      applyLayout(normalizeLayout(savedLayout, valid));
    }
    const targetID = sessionLinkQuery(route.query.session).session;
    if (targetID) {
      const target = s.find((item) => item.id === targetID);
      if (target) openSession(target);
      else ElMessage.warning("该会话不存在或当前账号无权访问");
      const query = { ...route.query }; delete query.session;
      await router.replace({ path:route.path, query });
    }
  } catch (e) {
    ElMessage.error(e instanceof Error ? e.message : "加载工作区失败");
  }
}
async function refreshHosts() {
  try {
    hosts.value = await api<Host[]>("/api/hosts");
  } catch (e) {
    ElMessage.error(e instanceof Error ? e.message : "刷新主机失败");
  }
}

function isTmuxMissing(error: unknown) {
  return (
    (error instanceof ApiError && error.body.code === "tmux_missing") ||
    (error instanceof Error &&
      error.message.toLowerCase().includes("tmux is required"))
  );
}

async function showTmuxInstallGuide(
  host: Host,
  retry: () => Promise<void>,
  fallback: () => Promise<void>,
) {
  await refreshHosts();
  tmuxInstallHost.value =
    hosts.value.find((item) => item.id === host.id) || host;
  tmuxInstallRetry = retry;
  tmuxNormalFallback = fallback;
  tmuxInstallOpen.value = true;
}

function setTmuxInstallOpen(value: boolean) {
  tmuxInstallOpen.value = value;
  if (!value) {
    tmuxInstallHost.value = undefined;
    tmuxInstallRetry = undefined;
    tmuxNormalFallback = undefined;
  }
}

async function retryAfterTmuxInstall() {
  const retry = tmuxInstallRetry;
  setTmuxInstallOpen(false);
  await retry?.();
}

async function fallbackToNormalSession() {
  const fallback = tmuxNormalFallback;
  setTmuxInstallOpen(false);
  await fallback?.();
}

async function connect(
  host: Host,
  trustFingerprint = "",
  temporary?: { secret: string; passphrase: string },
  placement?: { tabID: string; leafID: string; direction: "horizontal" | "vertical" },
  sessionMode?: Host["sessionMode"],
  initialCommand = "",
  sessionName = "",
  attemptID = "",
) {
  if ((host.protocol || "ssh") !== "ssh") {
    if (placement) { ElMessage.warning("远程桌面只能在独立标签中打开，不能加入分屏"); return; }
    if (host.protocol === "rdp" && host.rdpMode === "native") { await openNativeRDP(host); return; }
    openDesktop(host); return;
  }
  const isSplitPlacement = Boolean(placement && layout.trees?.[placement.tabID]);
  if (!attemptID) {
    attemptID = `connecting-${nodeID()}`;
    pendingConnections[attemptID] = { host, name: sessionName || host.name, stage: "connecting", messages: [], error: "", retry: () => {} };
    // Avoid flashing a temporary top-level tab when opening a split pane in an
    // existing tab. Only surface the connection tab if interactive input is needed.
    if (!isSplitPlacement) {
      layout.tabs.push(attemptID);
      activate(attemptID);
    }
  }
  const attempt = pendingConnections[attemptID];
  if (!attempt) return;
  const controller = new AbortController();
  connectionControllers.get(attemptID)?.abort();
  connectionControllers.set(attemptID, controller);
  const active = () => Boolean(pendingConnections[attemptID]) && connectionControllers.get(attemptID) === controller && !controller.signal.aborted;
  const resume = (trust = trustFingerprint, credentials = temporary, mode = sessionMode) => {
    if (active()) void connect(host, trust, credentials, placement, mode, initialCommand, sessionName, attemptID);
  };
  attempt.stage = "connecting"; attempt.error = "";
  attempt.messages.push(`正在连接 ${host.address}:${host.port}，验证 SSH 认证与主机指纹…`);
  attempt.retry = () => resume();
  connecting.value = host.id;
  await nextTick();
  try {
    const body = { hostID: host.id, credentialID: host.credentialID, secret: temporary?.secret || "", passphrase: temporary?.passphrase || "", trustFingerprint, name: sessionName || host.name, sessionMode: sessionMode || "" };
    try {
      await api(`/api/hosts/${host.id}/test`, { method: "POST", body: json(body), signal: controller.signal });
    } catch (error) {
      if ((sessionMode || host.sessionMode) !== "normal" || !isTmuxMissing(error)) throw error;
    }
    if (!active()) return;
    attempt.messages.push("SSH 验证成功，正在创建终端会话…");
    // Do not abort creation after the server may have committed it. A tab closed
    // during this request is handled by explicitly terminating the returned ID.
    const session = await api<TerminalSession>("/api/sessions", { method: "POST", body: json(body) });
    if (!active()) {
      void api(`/api/sessions/${session.id}`, { method: "DELETE", body: json({}), signal: AbortSignal.timeout(10_000) }).catch(() => {});
      return;
    }
    if (initialCommand) pendingTerminalCommands[session.id] = initialCommand;
    sessions.value.unshift(session);
    void refreshHosts();
    delete pendingConnections[attemptID]; connectionControllers.delete(attemptID);
    if (placement && layout.trees?.[placement.tabID]) {
      if (layout.tabs.includes(attemptID)) moveBackground(attemptID);
      addSplitSession(placement.tabID, placement.leafID, placement.direction, session.id);
      if (layout.active !== placement.tabID) activate(placement.tabID);
    } else {
      if (!layout.tabs.includes(attemptID)) {
        layout.tabs.push(attemptID);
        activate(attemptID);
      }
      const tree = leaf(session.id);
      layout.trees![attemptID] = tree;
      layout.focused![attemptID] = tree.id;
      scheduleSave();
    }
  } catch (error) {
    if (!active()) return;
    if (!layout.tabs.includes(attemptID)) {
      layout.tabs.push(attemptID);
      activate(attemptID);
    }
    if (error instanceof ApiError && (error.body.code === "unknown_host_key" || error.body.code === "host_key_changed")) {
      attempt.stage = "trust"; attempt.fingerprint = error.body.fingerprint || "";
      attempt.changedKey = error.body.code === "host_key_changed";
      attempt.messages.push(attempt.changedKey ? "主机指纹发生变化，等待确认。" : "已获取主机指纹，等待首次信任确认。");
      attempt.trust = () => resume(error.body.fingerprint || "");
    } else if (isTmuxMissing(error)) {
      attempt.stage = "tmux"; attempt.messages.push("SSH 验证成功，远端未安装 tmux。");
      attempt.retry = () => resume(trustFingerprint, temporary, "tmux");
      attempt.normal = () => resume(trustFingerprint, temporary, "normal");
      void refreshHosts();
    } else if (error instanceof Error && error.message.toLowerCase().includes("credential required")) {
      attempt.stage = "credentials"; attempt.messages.push("需要输入 SSH 临时凭据。");
      attempt.credentials = (secret, passphrase) => resume(trustFingerprint, { secret, passphrase });
    } else {
      attempt.stage = "failed"; attempt.error = error instanceof Error ? error.message : "连接失败";
      attempt.messages.push("连接未成功，请查看以下原因并重试。");
    }
  } finally { if (connecting.value === host.id) connecting.value = undefined; }
}
async function openNativeRDP(host: Host) {
  if (host.jumpHostID) {
    ElMessage.warning("本地 RDP 客户端不支持 SSH 跳板机，请改用浏览器内连接");
    return;
  }
  try {
    const result = await startNativeRDP(host);
    if (result === "launched") ElMessage.success("已启动本地远程桌面");
    else ElMessage.info("RDP 配置文件已下载，请用远程桌面连接打开");
  } catch (error) {
    if (error instanceof ApiError && error.body.code === "credential_required") {
      try {
        const { value } = await ElMessageBox.prompt(
          `输入 ${host.name} 的 RDP 密码`,
          "临时凭据",
          {
            inputType: "password",
            confirmButtonText: "连接",
            cancelButtonText: "取消",
            inputValidator: (input) => Boolean(input) || "请输入密码",
          },
        );
        const result = await startNativeRDP(host, value);
        if (result === "launched") ElMessage.success("已启动本地远程桌面");
        else ElMessage.info("RDP 配置文件已下载，请用远程桌面连接打开");
      } catch (promptError) {
        if (promptError !== "cancel" && promptError !== "close")
          ElMessage.error(
            promptError instanceof Error ? promptError.message : "无法启动本地远程桌面",
          );
      }
      return;
    }
    ElMessage.error(error instanceof Error ? error.message : "无法启动本地远程桌面");
  }
}
async function startNativeRDP(host: Host, secret = "") {
  if (!nativeRDPAvailable()) return launchNativeRDP(host);
  const session = await api<{ password?: string }>("/api/desktop/sessions", {
    method: "POST",
    body: json({ hostID: host.id, native: true, secret }),
  });
  return launchNativeRDP(host, session.password || "");
}
function openDesktop(host: Host) {
  activeCodeTabID.value = "";
  const tabID = `desktop-${nodeID()}`;
  desktopTabs[tabID] = { host: { ...host }, status: "connecting" };
  layout.tabs.push(tabID);
  layout.trees![tabID] = leaf(tabID);
  layout.focused![tabID] = firstLeafID(layout.trees![tabID]);
  layout.active = tabID;
  mobileSidebar.value = false;
  scheduleSave();
}
function updateDesktopStatus(
  tabID: string,
  status: "connecting" | "connected" | "disconnected" | "error",
) {
  if (desktopTabs[tabID]) desktopTabs[tabID].status = status;
}

function openSession(session: TerminalSession) {
  activeCodeTabID.value = "";
  const existing = tabForSession(session.id);
  if (existing) return activate(existing);
  const tabID = layout.tabs.includes(session.id)
    ? `tab-${nodeID()}`
    : session.id;
  layout.tabs.push(tabID);
  layout.trees![tabID] = leaf(session.id);
  layout.focused![tabID] = firstLeafID(layout.trees![tabID]);
  layout.active = tabID;
  mobileSidebar.value = false;
  scheduleSave();
}
function setPaneTreeRef(id: string, value: any) {
  if (value) paneTreeRefs.set(id, value);
  else paneTreeRefs.delete(id);
}
function activePaneTree() {
  return layout.active ? paneTreeRefs.get(layout.active) : undefined;
}
function activate(id: string) {
  activeCodeTabID.value = "";
  codeFocusMode.value = false;
  layout.active = id;
  clearTabAttention(id);
  mobileSidebar.value = false;
  nextTick(() => {
    activePaneTree()?.resize();
    activePaneTree()?.focusLeaf(layout.focused?.[id]);
  });
  scheduleSave();
}
function addSplitSession(
  tabID: string,
  leafID: string,
  direction: "horizontal" | "vertical",
  sessionID: string,
) {
  const tree = layout.trees?.[tabID];
  if (!tree || visibleSessionIDs.value.has(sessionID)) return;
  const next = splitTree(tree, leafID, direction, sessionID);
  layout.trees![tabID] = next;
  layout.focused![tabID] = leafForSession(next, sessionID) || leafID;
  delete layout.maximized?.[tabID];
  nextTick(() => {
    paneTreeRefs.get(tabID)?.resize();
    paneTreeRefs.get(tabID)?.focusLeaf(layout.focused?.[tabID]);
  });
  scheduleSave();
}
function focusPane(leafID: string) {
  if (activeCodeTabID.value && codeTabs[activeCodeTabID.value]) layout.active = codeTabs[activeCodeTabID.value].terminalTabID;
  if (!layout.active) return;
  layout.focused![layout.active] = leafID;
  const tree = layout.trees?.[layout.active];
  const session = tree && sessionForLeaf(tree, leafID);
  if (session) delete sessionAttention[session.id];
  nextTick(() => activePaneTree()?.focusLeaf(leafID));
  scheduleSave();
}
function openContext(event: MouseEvent, leafID: string) {
  closeContextMenus();
  focusPane(leafID);
  contextMenu.open = true;
  contextMenu.leafID = leafID;
  const tree = layout.active ? layout.trees?.[layout.active] : undefined;
  const session = tree && sessionForLeaf(tree, leafID);
  dockerContext.sessionID = session?.id || "";
  dockerContext.conversation = Boolean(session && conversationSessions[session.id]);
  dockerContext.installed = undefined;
  dockerContext.checking = Boolean(session);
  contextMenu.x = event.clientX; contextMenu.y = event.clientY;
  void nextTick(() => fitWorkspaceMenu(contextMenu, '.pane-context-menu'));
  const request = ++dockerContextRequest;
  if (!session) {
    dockerContext.checking = false;
    return;
  }
  const checks: Promise<unknown>[] = [
    api<{ installed: boolean }>(`/api/sessions/${session.id}/docker/status`)
      .then((result) => {
        if (request === dockerContextRequest && dockerContext.sessionID === session.id)
          dockerContext.installed = result.installed;
      })
      .catch(() => {}),
  ];
  if (session.sessionMode === "tmux") {
    checks.push(
      api<{ command: string }>(`/api/sessions/${session.id}/foreground`)
        .then((result) => {
          if (request !== dockerContextRequest || dockerContext.sessionID !== session.id) return;
          dockerContext.conversation = isConversationCommand(result.command);
        })
        .catch(() => {}),
    );
  }
  void Promise.all(checks).finally(() => {
    if (request === dockerContextRequest) dockerContext.checking = false;
  });
}
function isConversationCommand(command: string) {
  return /(?:^|[\s/])(codex|claude|aider|gemini|opencode|goose|cursor-agent)(?:$|\s)/i.test(
    command.trim(),
  );
}
function updateConversation(id: string, active: boolean) {
  conversationSessions[id] = active;
  if (dockerContext.sessionID === id && !dockerContext.checking)
    dockerContext.conversation = active;
}
function requestSplit(direction: "horizontal" | "vertical" = "horizontal") {
  const tabID = layout.active;
  const tree = tabID && layout.trees?.[tabID];
  if (!tabID || !tree) return;
  splitDialog.direction = direction;
  splitDialog.tabID = tabID;
  splitDialog.leafID = contextMenu.open
    ? contextMenu.leafID
    : layout.focused?.[tabID] || collectLeafIDs(tree)[0];
  splitDialog.hostID = "";
  splitDialog.open = true;
  contextMenu.open = false;
}
async function confirmSplit() {
  const host = splitHosts.value.find((item) => item.id === splitDialog.hostID);
  const tree = layout.trees?.[splitDialog.tabID];
  if (!host || !tree || !collectLeafIDs(tree).includes(splitDialog.leafID)) return;
  const placement = {
    tabID: splitDialog.tabID,
    leafID: splitDialog.leafID,
    direction: splitDialog.direction,
  };
  splitDialog.open = false;
  await connect(host, "", undefined, placement);
}
function sessionForLeaf(
  node: PaneNode,
  leafID: string,
): TerminalSession | undefined {
  if (node.type === "leaf")
    return node.id === leafID
      ? sessions.value.find((session) => session.id === node.sessionID)
      : undefined;
  return (
    sessionForLeaf(node.first, leafID) || sessionForLeaf(node.second, leafID)
  );
}
function removePane(tabID: string, leafID: string) {
  const tree = layout.trees?.[tabID];
  if (!tree) return;
  const next = removeLeaf(tree, leafID);
  if (!next) {
    moveBackground(tabID);
    return;
  }
  layout.trees![tabID] = next;
  const leaves = collectLeafIDs(next);
  if (!leaves.includes(layout.focused?.[tabID] || ""))
    layout.focused![tabID] = leaves[0];
  if (!leaves.includes(layout.maximized?.[tabID] || ""))
    delete layout.maximized?.[tabID];
  nextTick(() => paneTreeRefs.get(tabID)?.resize());
  scheduleSave();
}
async function terminateSession(session: TerminalSession, interactive = true) {
  if (session.status === "ended") {
    removeLocal(session.id);
    return true;
  }
  let result: { remoteTerminated?: boolean; warning?: string } = {};
  try {
    result = await api(`/api/sessions/${session.id}`, {
      method: "DELETE",
      body: json({}),
      signal: interactive ? undefined : AbortSignal.timeout(10_000),
    });
  } catch (e: any) {
    if (!interactive) return false;
    if (
      e instanceof Error &&
      e.message.toLowerCase().includes("credential required")
    ) {
      try {
        const { value } = await ElMessageBox.prompt(
          "请输入创建该远程会话时使用的 SSH 密码。",
          "认证后终止",
          {
            confirmButtonText: "终止并关闭",
            cancelButtonText: "取消",
            inputType: "password",
            inputValidator: (v) => Boolean(v) || "请输入密码",
          },
        );
        result = await api(`/api/sessions/${session.id}`, {
          method: "DELETE",
          body: json({ secret: value }),
        });
      } catch (inner: any) {
        if (inner !== "cancel" && inner !== "close")
          ElMessage.error(inner instanceof Error ? inner.message : "终止失败");
        return false;
      }
    } else {
      ElMessage.error(e instanceof Error ? e.message : "终止失败");
      return false;
    }
  }
  session.status = "ended";
  session.lastError = result.warning || "";
  removeLocal(session.id);
  if (result.remoteTerminated === false) {
    if (interactive) ElMessage.warning(result.warning || "本地会话已关闭，但无法确认远程任务已终止。");
    return "local";
  }
  return true;
}
async function terminateClosedSessions(targets: TerminalSession[]) {
  // Closing the UI must not depend on remote reachability or credentials.
  const results = await Promise.all(
    targets.map((session) => terminateSession(session, false)),
  );
  const failed = results.filter((result) => result === false).length;
  const localOnly = results.filter((result) => result === "local").length;
  if (failed)
    ElMessage.warning(
      `标签已关闭，但有 ${failed} 个会话未能保存终止状态，请检查服务连接后重试。`,
    );
  else if (localOnly)
    ElMessage.warning(`会话已关闭，其中 ${localOnly} 个远程会话无法确认任务已终止。`);
  else ElMessage.success("远程会话已终止");
}
async function terminatePane(leafID: string) {
  if (!layout.active) return;
  const tabID = layout.active,
    tree = layout.trees?.[tabID];
  if (!tree) return;
  contextMenu.open = false;
  const session = sessionForLeaf(tree, leafID);
  if (!session || session.status === "ended") {
    removePane(tabID, leafID);
    return;
  }
  try {
    await ElMessageBox.confirm(
      `终止将结束 ${session.name} 的${session.hostID === "local" ? "本地终端进程" : session.sessionMode === "normal" ? "普通 SSH 会话" : "远程 tmux 会话"}及其中任务。`,
      "关闭分屏",
      {
        confirmButtonText: "终止并关闭",
        cancelButtonText: "移到后台",
        distinguishCancelAndClose: true,
        type: "warning",
      },
    );
    removePane(tabID, leafID);
    await terminateClosedSessions([session]);
  } catch (action) {
    if (action === "cancel") {
      removePane(tabID, leafID);
      ElMessage.info("会话已移到后台");
    }
  }
}
function copyPaneSelection() {
  activePaneTree()?.copySelection?.(contextMenu.leafID);
  contextMenu.open = false;
}
function pasteIntoPane() {
  activePaneTree()?.pasteClipboard?.(contextMenu.leafID);
  contextMenu.open = false;
}
const contextPaneIsController = computed(() =>
  contextMenu.open ? Boolean(activePaneTree()?.isController?.(contextMenu.leafID)) : false,
);
function togglePaneSearch() {
  activePaneTree()?.toggleSearch?.(contextMenu.leafID);
  contextMenu.open = false;
}
function togglePaneControl() {
  activePaneTree()?.toggleControl?.(contextMenu.leafID);
  contextMenu.open = false;
}
function updateSessionDirectory(sessionID: string, path: string) {
  if (path.startsWith("/")) sessionDirectories[sessionID] = path;
}
async function resolvePaneDirectory(session: TerminalSession): Promise<string> {
  let path = "";
  let queryError = "";
  try {
    const result = await api<{ path: string }>(`/api/sessions/${encodeURIComponent(session.id)}/directory`);
    path = result.path;
  } catch (error) {
    queryError = error instanceof Error ? error.message : "";
    const leafID = contextMenu.leafID;
	    const activeTab = layout.active;
    path = (leafID && activeTab ? paneTreeRefs.get(activeTab)?.currentDirectory?.(leafID) : "") || "";
  }
  if (path.startsWith("/") && queryError && session.sessionMode === "normal") {
    ElMessage.info(`已使用终端最近上报的目录：${path}`);
    return path.replace(/\/+$/, "") || "/";
  }
  if (!path.startsWith("/")) {
    const detail = queryError && !queryError.includes("无法读取终端当前目录") ? `（${queryError}）` : "";
    throw new Error(`无法读取终端当前目录。请先连接终端并在 Shell 中进入项目目录，或等待 tmux/普通 SSH 目录上报可用后重试${detail}`);
  }
  path = path.replace(/\/+$/, "") || "/";
  sessionDirectories[session.id] = path;
  return path;
}
async function openPaneFiles() {
  codeFileManagerTabID.value = "";
  if (!layout.active) return;
  const tree = layout.trees?.[layout.active];
  const session = tree && sessionForLeaf(tree, contextMenu.leafID);
  const host =
    session && hosts.value.find((item) => item.id === session.hostID);
  contextMenu.open = false;
  if (!session || !host) return ElMessage.warning("当前终端没有可用的主机信息");
  fileManagerHost.value = host;
  fileManagerSessionID.value = session.id;
  let current = "";
  try { current = await resolvePaneDirectory(session); }
  catch (error) { return ElMessage.error(error instanceof Error ? error.message : "无法读取终端当前目录"); }
  fileManagerPath.value = current;
  fileManagerOpen.value = true;
}
async function openHostFiles(host: Host) {
  if ((host.protocol || "ssh") !== "ssh")
    return ElMessage.warning("SFTP 仅支持 SSH 主机");
  if (!hostHasSavedAuth(host))
    return ElMessage.warning("请先为这台主机保存密码、凭据或选择 Jeex Terminal 免密认证");

  const session = sessions.value.find(
    (item) => item.hostID === host.id && item.status !== "ended",
  );
  let current = session ? sessionDirectories[session.id] : "";
  if (session && !current) {
    try {
      current = (await api<{ path: string }>(
        `/api/sessions/${session.id}/directory`,
      )).path;
      if (current.startsWith("/")) sessionDirectories[session.id] = current;
    } catch {}
  }
  fileManagerHost.value = host;
  fileManagerSessionID.value = session?.id || "";
  fileManagerPath.value =
    current?.startsWith("/") ? current : host.initialDirectory || ".";
  fileManagerOpen.value = true;
}
function setCodeWorkspaceRef(id: string, value: unknown) {
  if (value) codeWorkspaceRefs.set(id, value as CodeWorkspaceHandle);
  else codeWorkspaceRefs.delete(id);
}
function openCodeFiles(id: string, path: string) {
  const project = codeTabs[id];
  if (!project) return;
  codeFileManagerTabID.value = id;
  fileManagerHost.value = project.host;
  fileManagerSessionID.value = project.sessionID;
  fileManagerPath.value = path;
  fileManagerOpen.value = true;
}
function refreshCodeFiles(open: boolean) {
  if (!open && codeFileManagerTabID.value) {
    void codeWorkspaceRefs.get(codeFileManagerTabID.value)?.refresh();
    codeFileManagerTabID.value = "";
  }
}
function activateCodeTab(id: string) {
  closeContextMenus();
  activeCodeTabID.value = id;
  mobileSidebar.value = false;
  nextTick(() => codeWorkspaceRefs.get(id)?.focus());
}
async function closeCodeTab(id: string) {
  const workbench = codeWorkspaceRefs.get(id);
  if (workbench && !(await workbench.confirmClose())) return;
  const source = codeTabs[id]?.terminalTabID;
  delete codeTerminalTargets[id];
  delete codeTerminalResizing[id];
  await nextTick();
  delete codeTabs[id];
  codeTabOrder.value = codeTabOrder.value.filter(tab => tab !== id);
  if (activeCodeTabID.value === id) {
    activeCodeTabID.value = "";
    codeFocusMode.value = false;
    if (source && layout.tabs.includes(source)) activate(source);
    else if (codeTabOrder.value.length) activateCodeTab(codeTabOrder.value.at(-1)!);
    else if (layout.active) activate(layout.active);
  }
}
function returnToCodeTerminal(id: string) {
  const source = codeTabs[id]?.terminalTabID;
  if (source && layout.tabs.includes(source)) activate(source);
  else if (layout.active) activate(layout.active);
  else ElMessage.info("原终端标签已关闭，可以从主机列表重新连接");
}
function setCodeFocusMode(value: boolean) {
  codeFocusMode.value = Boolean(value && activeCodeTabID.value);
}
function openDatabaseManager(hostID: string) {
  if (!databaseManagementEntryEnabled) return;
  databaseInitialHostID.value = hostID;
  sidePanel.value = "database";
  sidebarOpen.value = true;
  if (window.innerWidth <= 760) mobileSidebar.value = true;
}
async function openPaneCode() {
  if (openingCode.value || !layout.active) return;
  const terminalTabID = layout.active;
  const tree = layout.trees?.[terminalTabID];
  const session = tree && sessionForLeaf(tree, contextMenu.leafID);
  const host = session && hosts.value.find(item => item.id === session.hostID);
  closeContextMenus();
  if (!session || !host) return ElMessage.warning("当前终端没有可用的主机信息");
  openingCode.value = true;
  try {
    // Query the clicked pane first. OSC 7/last known state is a compatibility
    // fallback for hosts where background process inspection is unavailable.
    const path = await resolvePaneDirectory(session);
    sessionDirectories[session.id] = path;
    const existing = codeTabOrder.value.find(id => codeTabs[id].host.id === host.id && codeTabs[id].sessionID === session.id && codeTabs[id].path === path);
    if (existing) { activateCodeTab(existing); return; }
    const id = `code-${nodeID()}`;
    codeTabs[id] = { host: { ...host }, sessionID: session.id, path, terminalTabID, dirty: false };
    codeTabOrder.value.push(id);
    activateCodeTab(id);
  } catch (error) { ElMessage.error(error instanceof Error ? error.message : "无法打开代码编辑器"); }
  finally { openingCode.value = false; }
}
function openPaneAgent() {
  if (!layout.active) return;
  const tree = layout.trees?.[layout.active];
  const session = tree && sessionForLeaf(tree, contextMenu.leafID);
  const host =
    session && hosts.value.find((item) => item.id === session.hostID);
  const selected = activePaneTree()?.selectedText?.(contextMenu.leafID)?.trim() || "";
  contextMenu.open = false;
  if (!session || !host)
    return ElMessage.warning("当前终端没有可用的主机信息");
  if (!hostHasSavedAuth(host))
    return ElMessage.warning("请先为当前主机保存密码、凭据或选择 Jeex Terminal 免密认证");
  agentQuotedText.value = selected;
  if (selected) agentQuoteSeq.value++;
  agentHost.value = host;
  agentTabID.value = layout.active;
  agentOpen.value = true;
}
function openPaneShare() {
  if (!layout.active) return;
  const tree = layout.trees?.[layout.active];
  const session = tree && sessionForLeaf(tree, contextMenu.leafID);
  contextMenu.open = false;
  if (!session)
    return ElMessage.warning("当前终端会话不可用");
  if (session.status !== "attached")
    return ElMessage.warning("只能分享当前已连接的终端会话");
  sessionShareSession.value = session;
  sessionShareOpen.value = true;
}
function openPaneMonitor() {
  if (!layout.active) return;
  const tree = layout.trees?.[layout.active];
  const session = tree && sessionForLeaf(tree, contextMenu.leafID);
  const host =
    session && hosts.value.find((item) => item.id === session.hostID);
  contextMenu.open = false;
  if (!session || !host)
    return ElMessage.warning("当前终端没有可用的主机信息");
  if (!hostHasSavedAuth(host))
    return ElMessage.warning("请先为当前主机保存密码、凭据或选择 Jeex Terminal 免密认证");
  hostMonitorHost.value = host;
  hostMonitorOpen.value = true;
}
function openPaneDocker() {
  if (dockerMenuDisabled.value || !layout.active) return;
  const tree = layout.trees?.[layout.active];
  const session = tree && sessionForLeaf(tree, contextMenu.leafID);
  const host =
    session && hosts.value.find((item) => item.id === session.hostID);
  contextMenu.open = false;
  if (!session || !host)
    return ElMessage.warning("当前终端没有可用的主机信息");
  if (dockerContext.installed === false)
    return ElMessage.warning("当前主机未安装 Docker");
  if (!hostHasSavedAuth(host))
    return ElMessage.warning("请先为当前主机保存密码、凭据或选择 Jeex Terminal 免密认证");
  dockerHost.value = host;
  dockerSessionID.value = session.id;
  dockerOpen.value = true;
}
async function openPaneGit() {
  if (dockerMenuDisabled.value || !layout.active) return;
  const tree = layout.trees?.[layout.active];
  const session = tree && sessionForLeaf(tree, contextMenu.leafID);
  const host =
    session && hosts.value.find((item) => item.id === session.hostID);
  contextMenu.open = false;
  if (!session || !host)
    return ElMessage.warning("当前终端没有可用的主机信息");
  if (!hostHasSavedAuth(host))
    return ElMessage.warning("请先为当前主机保存密码、凭据或选择 Jeex Terminal 免密认证");
  let current = sessionDirectories[session.id];
  if (!current) {
    try {
      const result = await api<{ path: string }>(
        `/api/sessions/${session.id}/directory`,
      );
      current = result.path;
      sessionDirectories[session.id] = current;
    } catch {}
  }
  gitHost.value = host;
  gitSessionID.value = session.id;
  gitPath.value = current || host.initialDirectory || ".";
  gitOpen.value = true;
}
function sendSnippet(text: string, execute = false) {
  if (!layout.active) return;
  const target = layout.focused?.[layout.active];
  if (!target) return ElMessage.warning("请先选择一个终端分屏");
  activePaneTree()?.sendText?.(target, text + (execute ? "\r" : ""));
  settingsOpen.value = false;
}
function shellQuote(value: string) {
  return `'${value.replace(/'/g, `'\\''`)}'`;
}
async function openDockerTerminal(target: { id: string; name: string }) {
  const host = dockerHost.value;
  if (!host) return ElMessage.warning("当前终端没有可用的主机信息");
  dockerOpen.value = false;
  await connect(
    host,
    "",
    undefined,
    undefined,
    undefined,
    `docker exec -it ${shellQuote(target.id)} sh\r`,
    `${host.name} · ${target.name}`,
  );
}
function sendBatchSnippet(text: string, sessionIDs: string[]) {
  let sent = 0;
  for (const sessionID of sessionIDs) {
    for (const tab of layout.tabs) {
      const tree = layout.trees?.[tab],
        target = tree && leafForSession(tree, sessionID);
      if (target) {
        paneTreeRefs.get(tab)?.sendText?.(target, text + "\r");
        sent++;
        break;
      }
    }
  }
  settingsOpen.value = false;
  ElMessage.info(`已向 ${sent} 个终端发送命令`);
}
function updateRatio(nodeIDValue: string, ratio: number) {
  if (!layout.active) return;
  const tree = layout.trees?.[layout.active];
  if (tree) layout.trees![layout.active] = setRatio(tree, nodeIDValue, ratio);
  scheduleSave();
}
function moveBackground(id: string) {
  connectionControllers.get(id)?.abort();
  connectionControllers.delete(id);
  delete pendingConnections[id];
  delete desktopTabs[id];
  if (agentTabID.value === id) {
    agentOpen.value = false;
    agentHost.value = undefined;
    agentTabID.value = "";
  }
  clearTabAttention(id);
  layout.tabs = layout.tabs.filter((item) => item !== id);
  delete layout.trees?.[id];
  delete layout.focused?.[id];
  delete layout.maximized?.[id];
  if (layout.active === id) layout.active = layout.tabs[0];
  scheduleSave();
}
async function closeTab(tabID: string) {
  if (desktopTabs[tabID]) {
    moveBackground(tabID);
    return;
  }
  const tree = layout.trees?.[tabID];
  if (!tree) {
    moveBackground(tabID);
    return;
  }
  const targets = [...new Set(collectSessionIDs(tree))]
    .map((id) => sessions.value.find((session) => session.id === id))
    .filter(Boolean) as TerminalSession[];
  const running = targets.filter((session) => session.status !== "ended");
  if (!running.length) {
    moveBackground(tabID);
    return;
  }
  try {
    const detail =
      running.length === 1
        ? `${running[0].name} 的${running[0].hostID === "local" ? "本地终端进程" : running[0].sessionMode === "normal" ? "普通 SSH 会话" : "远程 tmux 会话"}及其中任务`
        : `该标签内 ${running.length} 个终端会话及其中任务`;
    await ElMessageBox.confirm(`终止将结束${detail}。`, "关闭终端标签", {
      confirmButtonText: "全部终止并关闭",
      cancelButtonText: "全部移到后台",
      distinguishCancelAndClose: true,
      type: "warning",
    });
    moveBackground(tabID);
    await terminateClosedSessions(running);
  } catch (action) {
    if (action === "cancel") {
      moveBackground(tabID);
      ElMessage.info("标签内会话已移到后台");
    }
  }
}
function removeLocal(id: string) {
  delete sessionAttention[id];
  delete conversationSessions[id];
  delete terminalTitles[id];
  for (const tab of [...layout.tabs]) {
    if (!layout.trees?.[tab]) continue;
    const next = removeSession(layout.trees![tab], id);
    if (next) {
      layout.trees![tab] = next;
      const leaves = collectLeafIDs(next);
      if (!leaves.includes(layout.focused?.[tab] || ""))
        layout.focused![tab] = leaves[0];
      if (!leaves.includes(layout.maximized?.[tab] || ""))
        delete layout.maximized?.[tab];
    } else moveBackground(tab);
  }
  scheduleSave();
}
function cycleTab(offset: number) {
  const tabs = [...layout.tabs, ...codeTabOrder.value];
  if (tabs.length < 2) return;
  const index = Math.max(0, tabs.indexOf(activeCodeTabID.value || layout.active || ""));
  const id = tabs[(index + offset + tabs.length) % tabs.length];
  if (codeTabs[id]) activateCodeTab(id);
  else activate(id);
}
function cyclePane(offset: number) {
  if (!layout.active || !activeTree.value) return;
  const leaves = collectLeafIDs(activeTree.value),
    current = layout.focused?.[layout.active] || leaves[0],
    index = Math.max(0, leaves.indexOf(current)),
    next = leaves[(index + offset + leaves.length) % leaves.length];
  focusPane(next);
  nextTick(() => activePaneTree()?.focusLeaf(next));
}
function switchMobilePane(sessionID: string) {
  const tree = activeTree.value;
  if (!tree) return;
  const leafID = leafForSession(tree, sessionID);
  if (!leafID) return;
  focusPane(leafID);
  nextTick(() => activePaneTree()?.focusLeaf(leafID));
}
function clearMobileModifiers() {
  mobileCtrl.value = false;
  mobileAlt.value = false;
}
function sendMobileKey(key: string, modified = false) {
  if (modified) activePaneTree()?.sendModifiedKey?.(key);
  else activePaneTree()?.sendKey?.(key);
}
function updateStatus(id: string, status: string, message?: string) {
  const session = sessions.value.find((item) => item.id === id);
  const previousStatus = session?.status;
  if (session) {
    session.status = status as any;
    session.lastError = message || "";
  }
  if (status === "ended" && previousStatus && previousStatus !== "ended") {
    const tabID = tabIDForSession(id);
    if (tabID && (activeCodeTabID.value || layout.active !== tabID)) {
      unseenEndedTabs[tabID] = true;
    }
  }
  const command = pendingTerminalCommands[id];
  if (status === "attached" && command) {
    void nextTick(() => {
      for (const tabID of layout.tabs) {
        const tree = layout.trees?.[tabID];
        const leafID = tree && leafForSession(tree, id);
        const paneTree = leafID ? paneTreeRefs.get(tabID) : undefined;
        if (!leafID || !paneTree) continue;
        delete pendingTerminalCommands[id];
        paneTree.sendText?.(leafID, command, { confirmPaste: false });
        paneTree.focusLeaf?.(leafID);
        return;
      }
    });
  }
}
function tabIDForSession(sessionID: string) {
  for (const tabID of layout.tabs) {
    const tree = layout.trees?.[tabID];
    if (tree && collectSessionIDs(tree).includes(sessionID)) return tabID;
  }
  return "";
}
function isTerminalTabActive(tabID: string) {
  return Boolean(tabID && !activeCodeTabID.value && layout.active === tabID);
}
function updateAttention(id: string, event: TerminalAttentionEvent) {
  if (event === "settled") for (const [tabID, project] of Object.entries(codeTabs)) if (project.sessionID === id) void codeWorkspaceRefs.get(tabID)?.refresh();
  if (event !== "clear") {
    const tabID = tabIDForSession(id);
    if (tabID && isTerminalTabActive(tabID)) {
      delete sessionAttention[id];
      return;
    }
  }
  const next = nextSessionAttention(sessionAttention[id], event);
  if (next) sessionAttention[id] = next;
  else delete sessionAttention[id];
}
function updateAgentAttention(event: TerminalAttentionEvent) {
  const tabID = agentTabID.value;
  if (!tabID) return;
  if (event === "clear" || isTerminalTabActive(tabID)) {
    delete agentTabAttention[tabID];
    return;
  }
  const next = nextSessionAttention(agentTabAttention[tabID], event);
  if (next) agentTabAttention[tabID] = next;
  else delete agentTabAttention[tabID];
}
function clearTabAttention(tabID: string) {
  delete agentTabAttention[tabID];
  delete unseenEndedTabs[tabID];
  const tree = layout.trees?.[tabID];
  if (!tree) return;
  for (const id of collectSessionIDs(tree)) delete sessionAttention[id];
}
function tabAttentionIcon(kind: TabAttentionKind) {
  return {
    required: TriangleAlert,
    bell: BellRing,
    ended: CircleStop,
    settled: CircleCheck,
  }[kind];
}
function updateTitle(id: string, title: string) {
  // OSC titles describe the running program; the saved session name belongs
  // to the user and must survive shell prompts, CLI updates and reconnects.
  if (title) terminalTitles[id] = title;
  else delete terminalTitles[id];
}
function scheduleSave() {
  clearTimeout(saveTimer.value);
  saveTimer.value = window.setTimeout(saveWorkspace, 500);
}
async function saveWorkspace() {
  const document = captureLayout();
  try {
    const result = await api<{ version: number }>("/api/workspace", {
      method: "PUT",
      body: json({ layout: document, version: workspaceVersion.value }),
    });
    workspaceVersion.value = result.version;
  } catch (e) {
    if (e instanceof ApiError && e.body.code === "workspace_conflict") {
      const w = await api<{ version: number }>("/api/workspace");
      workspaceVersion.value = w.version;
      scheduleSave();
    } else ElMessage.error(e instanceof Error ? e.message : "保存工作区失败");
  }
}
function editHost(host?: Host) {
  editingHost.value = host ? { ...host } : undefined;
  hostDialog.value = true;
}
function openWebProxy(host: Host) {
  webProxyHost.value = host;
  editingWebService.value = undefined;
  webProxyOpen.value = true;
}
function addWebService() {
  webProxyHost.value = undefined;
  editingWebService.value = undefined;
  webProxyOpen.value = true;
}
function editWebService(service: WebService) {
  webProxyHost.value = hosts.value.find((host) => host.id === service.hostID);
  editingWebService.value = { ...service };
  webProxyOpen.value = true;
}
function webServiceSaved(service: WebService) {
  const index = webServices.value.findIndex((item) => item.id === service.id);
  if (index >= 0) webServices.value[index] = service;
  else webServices.value.push(service);
  webServices.value.sort((a, b) => a.name.localeCompare(b.name));
}
async function openSavedWebService(
  service: WebService,
  existingPopup?: Window | null,
) {
  if (openingWebService.value) return;
  const popup = existingPopup ?? window.open("about:blank", "_blank");
  if (!popup)
    return ElMessage.warning("浏览器阻止了新标签，请允许弹出窗口后重试");
  popup.opener = null;
  openingWebService.value = service.id;
  try {
    const result = await api<{ url: string }>(
      `/api/web-services/${service.id}/open`,
      { method: "POST" },
    );
    popup.location.replace(result.url);
    mobileSidebar.value = false;
  } catch (error) {
    popup.close();
    ElMessage.error(
      error instanceof Error ? error.message : "内网 Web 打开失败",
    );
  } finally {
    openingWebService.value = undefined;
  }
}
async function deleteWebService(service: WebService) {
  try {
    await ElMessageBox.confirm(
      `删除内网 Web“${service.name}”？`,
      "删除内网 Web",
      {
        confirmButtonText: "删除",
        cancelButtonText: "取消",
        type: "warning",
      },
    );
    await api(`/api/web-services/${service.id}`, { method: "DELETE" });
    webServices.value = webServices.value.filter(
      (item) => item.id !== service.id,
    );
  } catch (error: any) {
    if (error !== "cancel" && error !== "close")
      ElMessage.error(error instanceof Error ? error.message : "删除失败");
  }
}
async function quickConnect() {
  try {
    const { value } = await ElMessageBox.prompt(
      "输入 user@host:port，端口省略时使用 22。",
      "快速连接",
      {
        confirmButtonText: "继续",
        cancelButtonText: "取消",
        inputPlaceholder: "root@server.example.com:22",
        inputPattern: /^[^@\s]+@(?:\[[^\]]+\]|[^:\s]+)(?::\d{1,5})?$/,
        inputErrorMessage: "格式应为 user@host:port",
      },
    );
    const match = value
      .trim()
      .match(/^([^@\s]+)@(?:\[([^\]]+)\]|([^:\s]+))(?::(\d+))?$/);
    if (!match) return;
    const address = match[2] || match[3],
      port = Number(match[4] || 22);
    if (port < 1 || port > 65535)
      return ElMessage.warning("端口范围应为 1 到 65535");
    const host = await api<Host>("/api/hosts", {
      method: "POST",
      body: json({
        name: address,
        address,
        port,
        username: match[1],
        credentialID: "",
        groupName: "快速连接",
        tags: "",
        notes: "",
        initialDirectory: "",
        connectTimeout: 12,
        keepaliveInterval: 30,
        maxRetries: 5,
        terminalType: "xterm-256color",
      }),
    });
    hostSaved(host);
    await connect(host);
  } catch {}
}
function duplicateHost(host: Host) {
  editingHost.value = {
    ...host,
    id: "",
    name: `${host.name} 副本`,
    lastStatus: "",
    lastLatencyMs: 0,
    lastConnectedAt: undefined,
    createdAt: undefined,
    updatedAt: undefined,
  };
  hostDialog.value = true;
}
async function testHost(
  host: Host,
  trustFingerprint = "",
  temporary?: { secret: string; passphrase: string },
) {
  testing.value = host.id;
  try {
    const result = await api<{
      latencyMs: number;
      tmuxVersion: string;
      sessionMode: Host["sessionMode"];
      platform?: Host["platform"];
      distribution?: string;
    }>(
      `/api/hosts/${host.id}/test`,
      {
        method: "POST",
        body: json({
          credentialID: host.credentialID,
          secret: temporary?.secret || "",
          passphrase: temporary?.passphrase || "",
          trustFingerprint,
        }),
      },
    );
    host.lastStatus = "online";
    host.lastLatencyMs = result.latencyMs;
    host.lastConnectedAt = new Date().toISOString();
    if (result.platform) host.platform = result.platform;
    if (result.distribution) host.distribution = result.distribution;
    ElMessage.success(
      (host.protocol || "ssh") === "ssh"
        ? `连接正常 · ${result.latencyMs} ms · ${result.sessionMode === "normal" ? "普通 SSH" : result.tmuxVersion}`
        : `${host.protocol.toUpperCase()} 端口可达 · ${result.latencyMs} ms`,
    );
  } catch (e) {
    host.lastStatus = "offline";
    if (
      e instanceof ApiError &&
      (e.body.code === "unknown_host_key" || e.body.code === "host_key_changed")
    ) {
      try {
        await ElMessageBox.confirm(
          `${e.body.code === "host_key_changed" ? "主机指纹发生变化" : "首次连接需要信任主机指纹"}${e.body.hostName ? `\n主机：${e.body.hostName}${e.body.hostAddress ? `（${e.body.hostAddress}）` : ""}` : ""}\n指纹：${e.body.fingerprint}`,
          "确认主机指纹",
          {
            confirmButtonText: "信任并测试",
            cancelButtonText: "取消",
            type: "warning",
          },
        );
        await testHost(host, e.body.fingerprint || "", temporary);
      } catch {}
    } else if (isTmuxMissing(e)) {
      await showTmuxInstallGuide(
        host,
        () => testHost(host, trustFingerprint, temporary),
        () => connect(host, trustFingerprint, temporary, undefined, "normal"),
      );
    } else if (
      e instanceof Error &&
      e.message.toLowerCase().includes("credential required")
    ) {
      try {
        const protocol = host.protocol || "ssh";
        const { value } = await ElMessageBox.prompt(
          protocol === "ssh"
            ? `输入 ${host.username}@${host.address} 的 SSH 密码`
            : `输入 ${host.name} 的 ${protocol.toUpperCase()} 密码`,
          "测试连接",
          {
            confirmButtonText: "测试",
            cancelButtonText: "取消",
            inputType: "password",
            inputValidator: (v) => Boolean(v) || "请输入密码",
          },
        );
        await testHost(host, "", { secret: value, passphrase: "" });
      } catch {}
    } else
      ElMessage.error(
        e instanceof ApiError
          ? {
              authentication_failed: "认证失败，请检查用户名和凭据",
              dns_failed: "域名解析失败",
              network_timeout: "连接超时",
              connection_refused: "目标端口拒绝连接",
              tmux_missing: "SSH 可用，但远程主机未安装 tmux",
            }[e.body.code] || e.message
          : e instanceof Error
            ? e.message
            : "测试失败",
      );
  } finally {
    testing.value = undefined;
  }
}
async function deleteHost(host: Host) {
  try {
    const active = await api<TerminalSession[]>(
      `/api/hosts/${host.id}/sessions`,
    );
    if (active.length) {
      await ElMessageBox.alert(
        `该主机仍有关联的活动会话：\n${active.map((item) => `• ${item.name}`).join("\n")}\n\n请先明确终止这些会话后再删除主机。`,
        "无法删除主机",
        { confirmButtonText: "知道了", type: "warning" },
      );
      return;
    }
    await ElMessageBox.confirm(
      `删除主机“${host.name}”？已保存的凭据不会被删除。`,
      "删除主机",
      { confirmButtonText: "删除", cancelButtonText: "取消", type: "warning" },
    );
    await api(`/api/hosts/${host.id}`, { method: "DELETE" });
    hosts.value = hosts.value.filter((item) => item.id !== host.id);
    webServices.value = webServices.value.filter(
      (item) => item.hostID !== host.id,
    );
  } catch (e: any) {
    if (e !== "cancel" && e !== "close")
      ElMessage.error(e instanceof Error ? e.message : "删除失败");
  }
}
function hostSaved(host: Host) {
  const i = hosts.value.findIndex((item) => item.id === host.id);
  if (i >= 0) hosts.value[i] = host;
  else hosts.value.push(host);
  api<Credential[]>("/api/credentials")
    .then((items) => (credentials.value = items))
    .catch(() => {});
}
function hostSavedAndConnect(host: Host) {
  connect(host);
}
function credentialCreated(credential: Credential) {
  if (!credentials.value.some((item) => item.id === credential.id)) {
    credentials.value.push(credential);
  }
}
function normalizeHostGroup(value: string) {
  return value
    .split("/")
    .map((part) => part.trim())
    .filter(Boolean)
    .join("/");
}
function compareHostOrder(a: Host, b: Host) {
  return (
    Number(a.sortOrder ?? 0) - Number(b.sortOrder ?? 0) ||
    a.name.localeCompare(b.name)
  );
}
async function reorderHost(payload: {
  hostID: string;
  target: HostDropTarget;
}) {
  const moved = hosts.value.find((host) => host.id === payload.hostID);
  if (!moved) return;
  if (payload.target.kind === "host" && payload.target.hostID === moved.id)
    return;

  const sourceGroup = normalizeHostGroup(moved.groupName);
  const targetGroup = normalizeHostGroup(
    payload.target.groupPath === "__ungrouped__"
      ? ""
      : payload.target.groupPath,
  );
  const sourceHosts = hosts.value
    .filter((host) => normalizeHostGroup(host.groupName) === sourceGroup)
    .sort(compareHostOrder)
    .filter((host) => host.id !== moved.id);
  const targetHosts =
    sourceGroup === targetGroup
      ? sourceHosts
      : hosts.value
          .filter((host) => normalizeHostGroup(host.groupName) === targetGroup)
          .sort(compareHostOrder);
  let insertAt = targetHosts.length;
  const target = payload.target;
  if (target.kind === "host") {
    const targetIndex = targetHosts.findIndex(
      (host) => host.id === target.hostID,
    );
    if (targetIndex >= 0)
      insertAt = targetIndex + (target.after ? 1 : 0);
  }
  targetHosts.splice(insertAt, 0, moved);

  const updates = new Map<string, { groupName: string; sortOrder: number }>();
  for (const [index, host] of sourceHosts.entries())
    updates.set(host.id, { groupName: sourceGroup, sortOrder: index + 1 });
  for (const [index, host] of targetHosts.entries())
    updates.set(host.id, { groupName: targetGroup, sortOrder: index + 1 });

  const previous = new Map<string, { groupName: string; sortOrder?: number }>();
  for (const [id, update] of updates) {
    const host = hosts.value.find((item) => item.id === id);
    if (!host) continue;
    previous.set(id, { groupName: host.groupName, sortOrder: host.sortOrder });
    host.groupName = update.groupName;
    host.sortOrder = update.sortOrder;
  }
  try {
    await api("/api/hosts/reorder", {
      method: "POST",
      body: json({
        items: [...updates].map(([id, update]) => ({ id, ...update })),
      }),
    });
    ElMessage.success(
      sourceGroup === targetGroup ? "主机顺序已更新" : "主机已移动到目标分组",
    );
  } catch (e) {
    for (const [id, value] of previous) {
      const host = hosts.value.find((item) => item.id === id);
      if (host) Object.assign(host, value);
    }
    ElMessage.error(e instanceof Error ? e.message : "主机移动失败");
  }
}
function credentialSaved(credential: Credential) {
  const index = credentials.value.findIndex(
    (item) => item.id === credential.id,
  );
  if (index >= 0) credentials.value[index] = credential;
  else credentials.value.push(credential);
  credentials.value.sort((a, b) => a.name.localeCompare(b.name));
}
function credentialDeleted(id: string) {
  credentials.value = credentials.value.filter((item) => item.id !== id);
}
const localTerminalInfo = ref<{ available: boolean; platform: string; shell: string; container: boolean; reason?: string }>();
const creatingLocalTerminal = ref(false);
async function createLocalTerminal() {
  if (creatingLocalTerminal.value) return;
  creatingLocalTerminal.value = true;
  try {
    const session = await api<TerminalSession>("/api/local-terminal", { method: "POST", body: json({}) });
    sessions.value.unshift(session);
    const tree = leaf(session.id);
    layout.trees![session.id] = tree;
    layout.focused![session.id] = tree.id;
    layout.tabs.push(session.id);
    activate(session.id);
    newTabDialog.value = false;
    scheduleSave();
  } catch (error) { ElMessage.error(error instanceof Error ? error.message : "创建本地终端失败"); }
  finally { creatingLocalTerminal.value = false; }
}
function openNewTabDialog() {
  newTabMode.value = "choice";
  newTabHostID.value = "";
  newTabDialog.value = true;
  localTerminalInfo.value = undefined;
  if (auth.user?.role === "admin") {
    void api<typeof localTerminalInfo.value>("/api/local-terminal").then(info => { localTerminalInfo.value = info; }).catch(() => {});
  }
}
function chooseQuickConnect() {
  newTabDialog.value = false;
  quickConnect();
}
function connectSelectedHost() {
  const host = hosts.value.find((item) => item.id === newTabHostID.value);
  if (!host) return ElMessage.warning("请选择一台主机");
  newTabDialog.value = false;
  connect(host);
}
function sessionHost(session: TerminalSession) {
  return hosts.value.find((host) => host.id === session.hostID);
}
async function renameSession(session: TerminalSession) {
  try {
    const { value } = await ElMessageBox.prompt(
      "输入新的会话名称",
      "重命名会话",
      {
        confirmButtonText: "保存",
        cancelButtonText: "取消",
        inputValue: session.name,
        inputPlaceholder: "例如：前端开发、接口调试",
        inputValidator: (value) => {
          const name = value.trim();
          return Boolean(name) && [...name].length <= 80 || "会话名称需为 1 到 80 个字符";
        },
      },
    );
    const name = value.trim();
    if (name === session.name) return;
    const saved = await api<TerminalSession>(`/api/sessions/${session.id}`, {
      method: "PATCH",
      body: json({ name }),
    });
    const current = sessions.value.find((item) => item.id === session.id);
    if (current) {
      current.name = saved.name;
      current.updatedAt = saved.updatedAt;
    }
    ElMessage.success("会话已重命名");
  } catch (error) {
    if (error !== "cancel" && error !== "close")
      ElMessage.error(error instanceof Error ? error.message : "重命名失败，请重试");
  }
}
async function duplicateSession(session: TerminalSession) {
  const host = sessionHost(session);
  if (host) await connect(host, "", undefined, undefined, session.sessionMode);
}
function togglePin(session: TerminalSession) {
  pinnedSessionIDs.value = pinnedSessionIDs.value.includes(session.id)
    ? pinnedSessionIDs.value.filter((id) => id !== session.id)
    : [...pinnedSessionIDs.value, session.id];
  scheduleSave();
}
// Inactive = finished ("ended"). Background / attached / unreachable sessions may
// still be alive on the remote host, so cleanup never touches them.
const inactiveSessions = computed(() =>
  sessions.value.filter((session) => session.status === "ended"),
);
async function cleanupInactiveSessions() {
  const targets = inactiveSessions.value;
  if (!targets.length) return ElMessage.info("没有可清理的非活跃会话");
  try {
    await ElMessageBox.confirm(
      `将永久删除 ${targets.length} 个已结束的会话记录。运行中、后台和待认证的会话不会受影响。`,
      "清理非活跃会话",
      { confirmButtonText: "清理", cancelButtonText: "取消", type: "warning" },
    );
  } catch {
    return;
  }
  cleaningSessions.value = true;
  try {
    const result = await api<{ removed: number }>("/api/sessions/cleanup", {
      method: "POST",
      body: json({}),
    });
    // An ended session can still sit in an open tab; drop it from the layout first.
    for (const session of targets)
      if (visibleSessionIDs.value.has(session.id)) removeLocal(session.id);
    sessions.value = sessions.value.filter((item) => item.status !== "ended");
    pinnedSessionIDs.value = pinnedSessionIDs.value.filter((id) =>
      sessions.value.some((item) => item.id === id),
    );
    ElMessage.success(`已清理 ${result.removed} 个非活跃会话`);
  } catch (e) {
    ElMessage.error(
      e instanceof ApiError && (e.status === 404 || e.status === 405)
        ? "当前服务端版本不支持清理，请先更新后端"
        : e instanceof Error
          ? e.message
          : "清理失败",
    );
  } finally {
    cleaningSessions.value = false;
  }
}
async function restoreBackgroundSessions() {
  const targets = visibleSessions.value
    .filter(
      (session) =>
        !visibleSessionIDs.value.has(session.id) && session.status !== "ended",
    )
    .slice(0, 30);
  if (!targets.length)
    return ElMessage.info("当前筛选范围没有可恢复的后台会话");
  try {
    await ElMessageBox.confirm(
      `将以最多 3 个并发恢复 ${targets.length} 个后台会话。需要临时凭据的会话会保留等待认证状态。`,
      "批量恢复后台会话",
      { confirmButtonText: "开始恢复", cancelButtonText: "取消" },
    );
    restoringBackground.value = true;
    let cursor = 0,
      succeeded = 0,
      failed = 0;
    const worker = async () => {
      while (cursor < targets.length) {
        const session = targets[cursor++];
        try {
          await api(`/api/sessions/${session.id}/restore`, {
            method: "POST",
            body: json({}),
          });
          session.status = "attached";
          openSession(session);
          succeeded++;
        } catch (e) {
          session.status =
            e instanceof Error &&
            e.message.toLowerCase().includes("credential required")
              ? "auth_required"
              : "unreachable";
          session.lastError = e instanceof Error ? e.message : "恢复失败";
          failed++;
        }
      }
    };
    await Promise.all(
      Array.from({ length: Math.min(3, targets.length) }, worker),
    );
    ElMessage.success(`后台恢复完成：成功 ${succeeded}，失败 ${failed}`);
  } catch {
  } finally {
    restoringBackground.value = false;
  }
}
function statusColor(status: string) {
  return status === "attached" || status === "connected"
    ? "online"
    : status === "background"
      ? "idle"
      : status === "ended" || status === "disconnected"
        ? "off"
        : "warning";
}
function openManagedSession(session: TerminalSession) {
  sessionsDialog.value = false;
  openSession(session);
}
async function logout() {
  try {
    await auth.logout();
  } finally {
    clearStoredLock();
    router.replace("/login");
  }
}
function closeWorkspaceOverlays() {
  for (const id of Object.keys(pendingConnections)) moveBackground(id);
  settingsOpen.value = false;
  sessionsDialog.value = false;
  newTabDialog.value = false;
  hostDialog.value = false;
  fileManagerOpen.value = false;
  webProxyOpen.value = false;
  agentOpen.value = false;
  agentHost.value = undefined;
  agentTabID.value = "";
  sessionShareOpen.value = false;
  sessionShareSession.value = undefined;
  dockerOpen.value = false;
  dockerHost.value = undefined;
  dockerSessionID.value = "";
  setTmuxInstallOpen(false);
  closeContextMenus();
  splitDialog.open = false;
  mobileSidebar.value = false;
  mobileCtrl.value = false;
  mobileAlt.value = false;
}
const {
  locked,
  unlocking,
  lockError,
  lockWorkspace,
  unlockWorkspace,
  clearStoredLock,
} = useWorkspaceLock({
  preferences,
  auth,
  closeOverlays: closeWorkspaceOverlays,
  reload: load,
  logout,
});
const lockCover = ref<InstanceType<typeof WorkspaceLock>>();
async function unlockFromCover(pin: string) {
  if (!(await unlockWorkspace(pin))) lockCover.value?.resetPIN();
}
async function confirmLogout() {
  try {
    await ElMessageBox.confirm("退出账号不会终止正在运行的远程终端任务。", "退出登录", {
      confirmButtonText: "退出",
      cancelButtonText: "取消",
      type: "warning",
    });
    await logout();
  } catch {}
}
const sidePanelStateKey = "jeex-workspace-side-panel-v1";
const savedSidePanel = typeof window === "undefined" ? "" : sessionStorage.getItem(sidePanelStateKey);
const sidePanel = ref<"hosts" | "web" | "database">(
  savedSidePanel === "web" ? savedSidePanel : "hosts",
);
watch(sidePanel, value => {
  try { sessionStorage.setItem(sidePanelStateKey, value); } catch {}
});
// Rail buttons: selecting the active panel again collapses the sidebar.
function showPanel(panel: "hosts" | "web" | "database") {
  if (panel === "database" && !databaseManagementEntryEnabled) return;
  if (sidebarOpen.value && sidePanel.value === panel) {
    sidebarOpen.value = false;
    return;
  }
  sidePanel.value = panel;
  sidebarOpen.value = true;
}
const paletteOpen = ref(false);
const paletteItems = computed<PaletteItem[]>(() => {
  const items: PaletteItem[] = [];
  for (const id of layout.tabs || [])
    items.push({
      id: `tab-${id}`,
      group: "标签页",
      title: tabTitle(id) || "未命名",
      hint: id === layout.active ? "当前" : undefined,
      run: () => activate(id),
    });
  for (const host of hosts.value)
    items.push({
      id: `host-${host.id}`,
      group: "连接主机",
      title: host.name,
      hint: `${(host.protocol || "ssh").toUpperCase()} · ${host.address}`,
      keywords: `${host.groupName} ${host.tags} ${host.username}`,
      run: () => (host.protocol && host.protocol !== "ssh" ? openDesktop(host) : connect(host)),
    });
  for (const service of webServices.value)
    items.push({
      id: `web-${service.id}`,
      group: "内网 Web",
      title: service.name,
      hint: service.targetURL,
      run: () => openSavedWebService(service),
    });
  if (quickChatEntryEnabled) {
    items.push({ id: "act-quick-ai", group: "操作", title: "AI 聊天", run: () => (quickChatOpen.value = true) });
  }
  items.push(
    { id: "act-new-host", group: "操作", title: "新增主机", run: () => editHost() },
    { id: "act-web-panel", group: "操作", title: "打开内网 Web 面板", run: () => showPanel("web") },
    { id: "act-settings", group: "操作", title: "打开设置", run: () => (settingsOpen.value = true) },
    { id: "act-help", group: "操作", title: "快捷键与使用帮助", run: () => (helpOpen.value = true) },
    { id: "act-sessions", group: "操作", title: "会话管理", run: () => (sessionsDialog.value = true) },
    { id: "act-sidebar", group: "操作", title: sidebarOpen.value ? "收起侧栏" : "展开侧栏", run: () => (sidebarOpen.value = !sidebarOpen.value) },
    { id: "act-split-h", group: "操作", title: "左右分屏", hint: "当前终端", run: () => requestSplit("horizontal") },
    { id: "act-split-v", group: "操作", title: "上下分屏", hint: "当前终端", run: () => requestSplit("vertical") },
  );
  if (preferences.lockEnabled)
    items.push({ id: "act-lock", group: "操作", title: "锁定工作区", run: () => lockWorkspace("manual") });
  items.push({ id: "act-logout", group: "操作", title: "退出登录", run: () => confirmLogout() });
  return items;
});
function handleKeyboard(event: KeyboardEvent) {
  if (locked.value) return;
  // Ctrl+K is bash "kill line", so Ctrl needs Shift; bare Cmd+K is safe on macOS.
  const mod = event.ctrlKey || event.metaKey;
  const target = event.target;
  if (activeCodeTabID.value && target instanceof Element && target.closest(".code-workspace") && event.code === "KeyP" && mod && event.shiftKey) return;
  if (
    (event.code === "KeyP" && mod && event.shiftKey) ||
    (event.code === "KeyK" && event.metaKey && !event.ctrlKey && !event.shiftKey)
  ) {
    event.preventDefault();
    event.stopPropagation();
    paletteOpen.value = !paletteOpen.value;
    return;
  }
  if (event.key === "Escape") {
    closeContextMenus();
    splitDialog.open = false;
    return;
  }
  if (!(event.ctrlKey || event.metaKey) || !event.shiftKey) return;
  if (event.code === "BracketLeft" || event.code === "BracketRight") {
    event.preventDefault();
    event.stopPropagation();
    cycleTab(event.code === "BracketRight" ? 1 : -1);
  } else if (
    event.code === "ArrowLeft" ||
    event.code === "ArrowUp" ||
    event.code === "ArrowRight" ||
    event.code === "ArrowDown"
  ) {
    if (activeCodeTabID.value) return;
    event.preventDefault();
    event.stopPropagation();
    cyclePane(
      event.code === "ArrowRight" || event.code === "ArrowDown" ? 1 : -1,
    );
  }
}
watch(
  [
    () => layout.tabs.length,
    () => codeTabOrder.value.length,
    () => layout.active,
    () => activeCodeTabID.value,
    sidebarWidth,
    sidebarOpen,
  ],
  () => {
    void nextTick(scrollActiveTabIntoView);
  },
);
watch(
  [activeCodeTabID, locked],
  ([id, isLocked]) => {
    if (!id || isLocked) codeFocusMode.value = false;
  },
);
onMounted(() => {
  if (route.query.settings === "ai") settingsOpen.value = true;
  try {
    const savedWidth = Number(localStorage.getItem("velin-sidebar-width"));
    if (Number.isFinite(savedWidth) && savedWidth > 0)
      setSidebarWidth(savedWidth < 280 ? defaultSidebarWidth : savedWidth);
    const savedWebServiceHeight = Number(
      localStorage.getItem("velin-web-service-height"),
    );
    if (Number.isFinite(savedWebServiceHeight) && savedWebServiceHeight > 0)
      setWebServiceHeight(savedWebServiceHeight);
  } catch {}
  if (!locked.value) load();
  window.addEventListener("keydown", handleKeyboard, true);
  if (typeof ResizeObserver !== "undefined" && tabsScrollEl.value) {
    tabsResizeObserver = new ResizeObserver(updateTabsScrollState);
    tabsResizeObserver.observe(tabsScrollEl.value);
  }
  void nextTick(updateTabsScrollState);
});
onBeforeUnmount(() => {
  for (const controller of connectionControllers.values()) controller.abort();
  connectionControllers.clear();
  sidebarResizeCleanup?.();
  webServiceResizeCleanup?.();
  tabsResizeObserver?.disconnect();
  tabsResizeObserver = null;
  clearTimeout(saveTimer.value);
  window.removeEventListener("keydown", handleKeyboard, true);
});
</script>

<template>
  <main
    class="workspace-shell"
    :class="{ 'code-focus-mode': codeFocusMode }"
    @click="closeContextMenus"
  >
    <nav
      :inert="locked || undefined"
      class="app-rail desktop-only"
      aria-label="主导航"
    >
      <button
        class="rail-brand"
        title="Jeex Terminal"
        aria-label="切换主机面板"
        @click="sidebarOpen = !sidebarOpen"
      >
        <BrandLogo :size="26" />
      </button>
      <div class="rail-group">
        <button
          class="rail-btn"
          :class="{ active: sidebarOpen && sidePanel === 'hosts' }"
          title="主机"
          aria-label="主机面板"
          :aria-pressed="sidebarOpen && sidePanel === 'hosts'"
          @click="showPanel('hosts')"
        >
          <Server :size="18" />
        </button>
        <button
          v-if="databaseManagementEntryEnabled"
          class="rail-btn"
          :class="{ active: sidebarOpen && sidePanel === 'database' }"
          title="数据库"
          aria-label="数据库连接"
          :aria-pressed="sidebarOpen && sidePanel === 'database'"
          @click="showPanel('database')"
        >
          <Database :size="18" />
          <span v-if="databaseConnectionCount" class="rail-badge muted">{{ databaseConnectionCount }}</span>
        </button>
        <button
          class="rail-btn"
          :class="{ active: sidebarOpen && sidePanel === 'web' }"
          title="内网 Web（反向代理）"
          aria-label="内网 Web 面板"
          :aria-pressed="sidebarOpen && sidePanel === 'web'"
          @click="showPanel('web')"
        >
          <Globe2 :size="18" />
          <span v-if="webServices.length" class="rail-badge muted">{{ webServices.length }}</span>
        </button>
        <button
          v-if="quickChatEntryEnabled"
          class="rail-btn"
          title="AI 聊天"
          aria-label="AI 聊天"
          @click="quickChatOpen = true"
        >
          <Bot :size="18" />
        </button>
        <button
          class="rail-btn"
          title="命令面板 (Ctrl+Shift+P)"
          aria-label="命令面板"
          @click="paletteOpen = true"
        >
          <Search :size="18" />
        </button>
        <button
          class="rail-btn"
          title="会话管理"
          aria-label="会话管理"
          @click="sessionsDialog = true"
        >
          <Monitor :size="18" />
          <span v-if="backgroundSessions.length" class="rail-badge">{{
            backgroundSessions.length
          }}</span>
        </button>
      </div>
      <div class="rail-group rail-bottom">
        <button
          v-if="preferences.lockEnabled"
          class="rail-btn"
          title="锁定工作区"
          aria-label="锁定工作区"
          @click="lockWorkspace('manual')"
        >
          <LockKeyhole :size="18" />
        </button>
        <button
          class="rail-btn"
          :class="{ active: helpOpen }"
          title="快捷键与帮助"
          aria-label="快捷键与帮助"
          @click="helpOpen = true"
        >
          <CircleHelp :size="18" />
        </button>
        <button
          class="rail-btn"
          title="设置"
          aria-label="设置"
          @click="settingsOpen = true"
        >
          <Settings :size="18" />
        </button>
        <el-dropdown trigger="click" placement="right-end">
          <button class="user-avatar" :title="auth.user?.username">
            {{ auth.user?.username.slice(0, 1).toUpperCase() }}
          </button>
          <template #dropdown>
            <el-dropdown-menu>
              <el-dropdown-item disabled>
                {{ auth.user?.username }}
              </el-dropdown-item>
              <el-dropdown-item divided :icon="LogOut" @click="confirmLogout">
                退出登录
              </el-dropdown-item>
            </el-dropdown-menu>
          </template>
        </el-dropdown>
      </div>
    </nav>
    <aside
      :inert="locked || undefined"
      class="sidebar"
      :class="{
        collapsed: !sidebarOpen,
        'mobile-open': mobileSidebar,
        'panel-web': sidePanel === 'web',
        'panel-database': sidePanel === 'database',
      }"
      :style="sidebarStyle"
    >
      <header class="sidebar-header">
        <div class="brand-mini">
          <span class="brand-mark"><BrandLogo :size="24" /></span
          ><strong class="mobile-only">Jeex Terminal</strong
          ><strong class="desktop-only">{{
            sidePanel === "hosts" ? "主机" : sidePanel === "database" ? "数据库" : "内网 Web"
          }}</strong>
        </div>
        <button
          class="icon-btn desktop-only"
          title="收起侧栏"
          @click="sidebarOpen = !sidebarOpen"
        >
          <PanelLeftClose :size="18" /></button
        ><button
          class="icon-btn mobile-only"
          title="关闭侧栏"
          @click="mobileSidebar = false"
        >
          <X :size="18" />
        </button>
      </header>
      <div v-if="mobileSidebar" class="panel-tabs mobile-only" role="tablist">
        <button
          role="tab"
          :class="{ active: sidePanel === 'hosts' }"
          :aria-selected="sidePanel === 'hosts'"
          @click="sidePanel = 'hosts'"
        >
          <Server :size="14" />主机
        </button>
        <button
          role="tab"
          :class="{ active: sidePanel === 'web' }"
          :aria-selected="sidePanel === 'web'"
          @click="sidePanel = 'web'"
        >
          <Globe2 :size="14" />内网 Web
        </button>
        <button
          v-if="databaseManagementEntryEnabled"
          role="tab"
          :class="{ active: sidePanel === 'database' }"
          :aria-selected="sidePanel === 'database'"
          @click="sidePanel = 'database'"
        >
          <Database :size="14" />数据库
        </button>
      </div>
      <template v-if="sidebarOpen || mobileSidebar">
        <div v-if="sidePanel === 'hosts'" class="sidebar-search host-only-search">
          <Search :size="15" /><input
            v-model="search"
            placeholder="搜索主机、分组或标签"
          /><button
            type="button"
            class="palette-trigger"
            title="命令面板 (Ctrl+Shift+P)"
            aria-label="打开命令面板"
            @click="paletteOpen = true"
          >
            <kbd>⇧⌘P</kbd>
          </button>
        </div>
        <HostResourceList
          v-if="sidePanel === 'hosts'"
          :hosts="visibleHosts"
          :testing="testing"
          :active-host-id="activeSidebarHostID"
          :connected-host-ids="connectedHostIDs"
          @connect="connect"
          @files="openHostFiles"
          @test="testHost"
          @edit="editHost"
          @duplicate="duplicateHost"
          @delete="deleteHost"
          @add="editHost()"
          @refresh="refreshHosts"
          @reorder="reorderHost"
        />
        <DatabaseWorkspace
          v-if="databaseManagementEntryEnabled"
          v-show="sidePanel === 'database'"
          :hosts="hosts"
          :initial-host-id="databaseInitialHostID || activeSidebarHostID"
          :active-target="databaseMainTarget"
          open-in-workspace
          @count="databaseConnectionCount = $event"
          @workspace="databaseMainTarget = $event"
        />
        <WebServiceList
          v-if="sidePanel === 'web'"
          :services="webServices"
          :hosts="hosts"
          :opening="openingWebService"
          @add="addWebService"
          @open="openSavedWebService"
          @edit="editWebService"
          @delete="deleteWebService"
        />
        <footer class="sidebar-footer">
          <button @click="settingsOpen = true">
            <Settings :size="16" /><span>设置</span></button
          ><el-dropdown trigger="hover" placement="top-end">
            <button class="user-avatar" :title="auth.user?.username">
              {{ auth.user?.username.slice(0, 1).toUpperCase() }}
            </button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item disabled>
                  {{ auth.user?.username }}
                </el-dropdown-item>
                <el-dropdown-item
                  :icon="Monitor"
                  @click="sessionsDialog = true"
                >
                  会话管理
                  <span v-if="backgroundSessions.length" class="menu-count">{{
                    backgroundSessions.length
                  }}</span>
                </el-dropdown-item>
                <el-dropdown-item
                  v-if="preferences.lockEnabled"
                  :icon="LockKeyhole"
                  @click="lockWorkspace('manual')"
                >
                  锁定工作区
                </el-dropdown-item>
                <el-dropdown-item divided :icon="LogOut" @click="confirmLogout">
                  退出登录
                </el-dropdown-item>
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </footer></template
      ><button
        v-else
        class="collapsed-open"
        title="展开侧栏"
        @click="sidebarOpen = true"
      >
        <ChevronRight :size="18" />
      </button>
      <button
        v-if="sidebarOpen"
        class="sidebar-resizer desktop-only"
        title="拖动调整侧栏宽度，双击恢复默认"
        aria-label="调整侧栏宽度"
        @pointerdown="startSidebarResize"
        @dblclick="resetSidebarWidth"
        @keydown="resizeSidebarByKeyboard"
      >
        <span></span>
      </button>
    </aside>
    <section class="workspace-main" :inert="locked || undefined">
      <DatabaseMainWorkspace
        v-if="databaseManagementEntryEnabled && databaseMainTarget"
        v-show="!locked && sidePanel === 'database'"
        :target="databaseMainTarget"
        @activate="databaseMainTarget = $event"
        @close="databaseMainTarget = undefined"
      />
      <header class="tabbar">
        <button
          class="icon-btn mobile-only"
          title="打开侧栏"
          @click="mobileSidebar = true"
        >
          <Menu :size="18" />
        </button>
        <div
          class="tabs-strip"
          :class="{
            'fade-left': tabsScrollState.left,
            'fade-right': tabsScrollState.right,
          }"
        >
          <div
            ref="tabsScrollEl"
            class="tabs-scroll"
            @scroll="updateTabsScrollState"
            @wheel="onTabsWheel"
          >
            <transition-group name="tab"
              ><div
                v-for="id in layout.tabs"
                :key="id"
                class="terminal-tab"
                :class="{
                  active: !activeCodeTabID && layout.active === id,
                  editing: editingTabID === id,
                  'tab-alert': Boolean(tabFlashKinds[id]),
                  'tab-alert-required': tabFlashKinds[id] === 'required',
                  'tab-alert-bell': tabFlashKinds[id] === 'bell',
                  'tab-alert-settled': tabFlashKinds[id] === 'settled',
                  'tab-alert-ended': tabFlashKinds[id] === 'ended',
                  'is-dragging': dragTab.kind === 'terminal' && dragTab.id === id,
                  'drag-over-before':
                    dragTab.kind === 'terminal' &&
                    dragTab.overID === id &&
                    dragTab.position === 'before',
                  'drag-over-after':
                    dragTab.kind === 'terminal' &&
                    dragTab.overID === id &&
                    dragTab.position === 'after',
                }"
                :draggable="editingTabID !== id"
                @click="activate(id)"
                @mousedown.middle.prevent
                @auxclick.prevent="onTabAuxClick($event, id)"
                @contextmenu.prevent.stop="openTabContext($event, id, 'terminal')"
                @dragstart="onTabDragStart($event, 'terminal', id)"
                @dragover="onTabDragOver($event, 'terminal', id)"
                @drop="onTabDrop($event, 'terminal', id)"
                @dragend="clearTabDrag"
              >
                <span
                  v-if="tabFlashKinds[id]"
                  class="tab-flash-bg"
                  aria-hidden="true"
                ></span>
                <span
                  class="tab-kind-icon"
                  :class="`kind-${tabKind(id)}`"
                >
                  <TerminalSquare v-if="tabKind(id) === 'ssh'" :size="13" />
                  <Monitor v-else :size="13" />
                  <span
                    class="status-dot"
                    :class="statusColor(tabStatus(id))"
                  ></span>
                </span>
                <input
                  v-if="editingTabID === id"
                  ref="tabRenameInput"
                  v-model="editingTabName"
                  class="tab-rename-input"
                  type="text"
                  aria-label="重命名标签"
                  @click.stop
                  @dblclick.stop
                  @mousedown.stop
                  @keydown.enter.prevent.stop="commitInlineTabRename(id)"
                  @keydown.esc.prevent.stop="cancelInlineTabRename"
                  @blur="commitInlineTabRename(id, true)"
                />
                <span
                  v-else
                  class="tab-title"
                  :title="tabDescription(id)"
                  @dblclick.stop="renameTabSession(id)"
                >{{ tabTitle(id) }}</span>
                <span
                  v-if="editingTabID !== id && tabPaneCount(id) > 1"
                  class="tab-pane-badge"
                  :title="`包含 ${tabPaneCount(id)} 个分屏窗格`"
                >{{ tabPaneCount(id) }}</span>
                <el-tooltip
                  v-if="editingTabID !== id && tabIndicators[id]"
                  :content="tabIndicators[id].label"
                  placement="bottom"
                >
                  <span
                    class="tab-attention"
                    :class="tabIndicators[id].kind"
                    :aria-label="tabIndicators[id].label"
                  >
                    <component
                      :is="tabAttentionIcon(tabIndicators[id].kind)"
                      :size="13"
                    />
                  </span>
                </el-tooltip>
                <button
                  class="tab-close"
                  :title="desktopTabs[id] ? '关闭远程桌面标签' : '关闭终端标签'"
                  @click.stop="closeTab(id)"
                >
                  <X :size="13" />
                </button></div></transition-group>
            <div
              v-for="id in codeTabOrder"
              :key="id"
              class="terminal-tab code-workspace-tab"
              :class="{
                active: activeCodeTabID === id,
                'is-dragging': dragTab.kind === 'code' && dragTab.id === id,
                'drag-over-before':
                  dragTab.kind === 'code' &&
                  dragTab.overID === id &&
                  dragTab.position === 'before',
                'drag-over-after':
                  dragTab.kind === 'code' &&
                  dragTab.overID === id &&
                  dragTab.position === 'after',
              }"
              :title="`${codeTabs[id].host.name} · ${codeTabs[id].path}`"
              draggable="true"
              @click="activateCodeTab(id)"
              @mousedown.middle.prevent
              @auxclick.prevent="onCodeTabAuxClick($event, id)"
              @contextmenu.prevent.stop="openTabContext($event, id, 'code')"
              @dragstart="onTabDragStart($event, 'code', id)"
              @dragover="onTabDragOver($event, 'code', id)"
              @drop="onTabDrop($event, 'code', id)"
              @dragend="clearTabDrag"
            >
              <span class="tab-kind-icon kind-code">
                <CodeXml :size="13" />
              </span>
              <span class="tab-title">{{ codeTabs[id].path.split('/').at(-1) || '/' }}</span>
              <span class="tab-close-slot" :class="{ dirty: codeTabs[id].dirty }">
                <span
                  v-if="codeTabs[id].dirty"
                  class="code-tab-dirty"
                  aria-label="存在未保存文件"
                ></span>
                <button
                  class="tab-close"
                  title="关闭代码编辑器"
                  aria-label="关闭代码编辑器"
                  @click.stop="closeCodeTab(id)"
                >
                  <X :size="13" />
                </button>
              </span>
            </div>
          </div>
        </div>
        <button class="new-tab" title="新建终端" aria-label="新建终端" @click="openNewTabDialog">
          <Plus :size="15" />
        </button>
        <button
          class="mobile-session-switch mobile-only"
          title="切换终端会话"
          aria-label="切换终端会话"
          @click="sessionsDialog = true"
        >
          <Monitor :size="15" /><span>{{ layout.tabs.length }}</span>
        </button>
        <div class="workspace-actions">
          <div
            v-if="tabsScrollState.overflow || totalTabCount >= 4"
            class="tabs-overview-anchor desktop-only"
            @click.stop
          >
            <button
              class="tabs-overview-btn"
              :class="{
                active: tabsOverviewOpen,
                'has-alert': Boolean(overviewAlertKind),
              }"
              title="全部打开的标签"
              aria-label="全部打开的标签"
              :aria-expanded="tabsOverviewOpen"
              @click="toggleTabsOverview"
            >
              <span
                v-if="overviewAlertKind"
                class="tabs-overview-alert-dot"
                :class="overviewAlertKind"
                aria-hidden="true"
              ></span>
              <span>{{ totalTabCount }}</span>
              <ChevronDown :size="13" />
            </button>
            <Transition name="context">
              <nav
                v-if="tabsOverviewOpen"
                class="host-context-menu tabs-overview-menu"
                role="menu"
                aria-label="全部标签"
              >
                <div class="host-context-heading">
                  <strong>已打开标签（{{ totalTabCount }}）</strong>
                </div>
                <div
                  v-for="id in layout.tabs"
                  :key="`ov-t-${id}`"
                  class="tabs-overview-item"
                  :class="{
                    active: !activeCodeTabID && layout.active === id,
                    'tab-alert': Boolean(tabFlashKinds[id]),
                    'tab-alert-required': tabFlashKinds[id] === 'required',
                    'tab-alert-bell': tabFlashKinds[id] === 'bell',
                    'tab-alert-settled': tabFlashKinds[id] === 'settled',
                    'tab-alert-ended': tabFlashKinds[id] === 'ended',
                  }"
                  role="menuitem"
                  @click="activate(id); tabsOverviewOpen = false"
                >
                  <span class="tab-kind-icon" :class="`kind-${tabKind(id)}`">
                    <TerminalSquare v-if="tabKind(id) === 'ssh'" :size="13" />
                    <Monitor v-else :size="13" />
                    <span class="status-dot" :class="statusColor(tabStatus(id))"></span>
                  </span>
                  <span class="tabs-overview-name">{{ tabTitle(id) }}</span>
                  <span
                    v-if="tabIndicators[id]"
                    class="tab-attention"
                    :class="tabIndicators[id].kind"
                    :title="tabIndicators[id].label"
                    :aria-label="tabIndicators[id].label"
                  >
                    <component :is="tabAttentionIcon(tabIndicators[id].kind)" :size="12" />
                  </span>
                  <span v-if="tabPaneCount(id) > 1" class="tab-pane-badge">{{ tabPaneCount(id) }}</span>
                  <button
                    class="tabs-overview-close"
                    title="关闭标签"
                    aria-label="关闭标签"
                    @click.stop="closeTab(id)"
                  >
                    <X :size="12" />
                  </button>
                </div>
                <div
                  v-for="id in codeTabOrder"
                  :key="`ov-c-${id}`"
                  class="tabs-overview-item"
                  :class="{ active: activeCodeTabID === id }"
                  role="menuitem"
                  @click="activateCodeTab(id); tabsOverviewOpen = false"
                >
                  <span class="tab-kind-icon kind-code">
                    <CodeXml :size="13" />
                  </span>
                  <span class="tabs-overview-name">{{ codeTabs[id].path.split('/').at(-1) || '/' }}</span>
                  <span v-if="codeTabs[id].dirty" class="code-tab-dirty" aria-label="存在未保存文件"></span>
                  <button
                    class="tabs-overview-close"
                    title="关闭代码编辑器"
                    aria-label="关闭代码编辑器"
                    @click.stop="closeCodeTab(id)"
                  >
                    <X :size="12" />
                  </button>
                </div>
              </nav>
            </Transition>
          </div>
          <button
            v-if="preferences.lockEnabled"
            class="icon-btn workspace-lock-button"
            title="手动锁屏"
            aria-label="手动锁屏"
            @click="lockWorkspace('manual')"
          >
            <LockKeyhole :size="16" />
          </button>
        </div>
      </header>
      <template v-if="!locked && layout.tabs.length"
        ><nav
          v-if="!activeCodeTabID && activePaneSessions.length > 1"
          class="mobile-pane-switcher"
          aria-label="切换当前标签内的终端"
        >
          <button
            v-for="session in activePaneSessions"
            :key="session.id"
            class="mobile-pane-tab"
            :class="{
              active:
                layout.focused?.[layout.active || ''] ===
                leafForSession(activeTree!, session.id),
            }"
            :title="session.name"
            @click="switchMobilePane(session.id)"
          >
            <span class="status-dot" :class="statusColor(session.status)"></span>
            <span>{{ session.name }}</span>
          </button>
        </nav
        ><div
          v-for="id in layout.tabs"
          v-show="!activeCodeTabID && layout.active === id"
          :key="id"
          class="terminal-workspace"
        >
          <ConnectionProgressPane
            v-if="pendingConnections[id]"
            :attempt="pendingConnections[id]"
            @close="moveBackground(id)"
          />
          <RemoteDesktopPane
            v-else-if="desktopTabs[id]"
            :host="desktopTabs[id].host"
            :visible="!activeCodeTabID && layout.active === id"
            @status="updateDesktopStatus(id, $event)"
          />
          <SplitPaneNode
            v-else
            :ref="(value) => setPaneTreeRef(id, value)"
            :node="layout.trees![id]"
            :sessions="sessions"
            :preferences="preferences"
            :root="layout.trees![id].type === 'leaf'"
            :visible="!activeCodeTabID && layout.active === id"
            :focused-leaf-id="layout.focused?.[id]"
            :maximized-leaf-id="layout.maximized?.[id]"
            :mobile-ctrl="mobileCtrl"
            :mobile-alt="mobileAlt"
            :dock-sessionID="activeCodeTerminal?.sessionID"
            :dock-target="activeCodeTerminal?.target"
            :dock-resizing="activeCodeTerminal?.resizing"
            @focus="focusPane"
            @context="openContext"
            @close="terminatePane"
            @status="updateStatus"
            @title="updateTitle"
            @directory="updateSessionDirectory"
            @conversation="updateConversation"
            @attention="updateAttention"
            @ratio="updateRatio"
            @modifiers-used="clearMobileModifiers"
          /></div
      ></template>
      <div v-else-if="!locked && !codeTabOrder.length" class="workspace-empty">
        <div class="empty-terminal-mark"><TerminalSquare :size="34" /></div>
        <h2>没有打开的终端</h2>
        <p>从左侧主机列表双击连接，或新建一台主机。</p>
        <el-button type="primary" :icon="Plus" @click="editHost()"
          >新增主机</el-button
        >
      </div>
      <CodeWorkspace v-for="id in codeTabOrder" v-show="!locked && activeCodeTabID === id" :key="id" :ref="value => setCodeWorkspaceRef(id, value)" :host="codeTabs[id].host" :session-id="codeTabs[id].sessionID" :root-path="codeTabs[id].path" :visible="activeCodeTabID === id" :locked="locked" :focus-mode="codeFocusMode" :database-enabled="databaseManagementEntryEnabled" @dirty="codeTabs[id].dirty = $event" @terminal="returnToCodeTerminal(id)" @files="openCodeFiles(id, $event)" @database="openDatabaseManager" @focus-mode="setCodeFocusMode" @dock="(target, resizing) => { codeTerminalTargets[id] = target; codeTerminalResizing[id] = resizing; }" />
      <div
        v-if="!locked && !activeCodeTabID && activeTree && !desktopTabs[layout.active || '']"
        class="mobile-keybar"
      >
        <button
          class="modifier"
          :class="{ active: mobileCtrl }"
          @click="mobileCtrl = !mobileCtrl"
        >
          Ctrl</button
        ><button
          class="modifier"
          :class="{ active: mobileAlt }"
          @click="mobileAlt = !mobileAlt"
        >
          Alt</button
        ><button @click="sendMobileKey('\x1b')">Esc</button
        ><button @click="sendMobileKey('\t')">Tab</button
        ><button @click="sendMobileKey('c', true)">C</button
        ><button @click="sendMobileKey('d', true)">D</button
        ><button @click="sendMobileKey('|', true)">|</button
        ><button @click="sendMobileKey('~', true)">~</button
        ><button @click="sendMobileKey('\x1b[H', true)">Home</button
        ><button @click="sendMobileKey('\x1b[F', true)">End</button
        ><button @click="sendMobileKey('\x1b[5~')">PgUp</button
        ><button @click="sendMobileKey('\x1b[6~')">PgDn</button
        ><button aria-label="向上" @click="sendMobileKey('\x1b[A', true)">
          ↑</button
        ><button aria-label="向下" @click="sendMobileKey('\x1b[B', true)">
          ↓</button
        ><button aria-label="向左" @click="sendMobileKey('\x1b[D', true)">
          ←</button
        ><button aria-label="向右" @click="sendMobileKey('\x1b[C', true)">
          →
        </button>
      </div>
    </section>
    <Transition name="context">
      <nav
        v-if="tabContextMenu.open"
        class="host-context-menu tab-context-menu"
        role="menu" @keydown="workspaceMenuKey"
        aria-label="标签操作"
        :style="{ left: `${tabContextMenu.x}px`, top: `${tabContextMenu.y}px` }"
        @click.stop
      >
        <div class="host-context-heading">
          <strong>{{ tabContextTitle }}</strong>
          <small v-if="tabContextSubtitle">{{ tabContextSubtitle }}</small>
        </div>
        <template v-if="tabContextMenu.kind === 'terminal'">
          <button
            v-if="tabContextSession"
            @click="renameTabSession(tabContextMenu.tabID)"
          >
            <Pencil :size="14" /><span>重命名</span>
          </button>
          <button
            v-if="tabContextHost"
            @click="duplicateContextTab"
          >
            <Copy :size="14" /><span>复制标签</span>
          </button>
          <button
            v-if="tabContextSession && tabContextSession.status !== 'ended'"
            @click="backgroundContextTab"
          >
            <Archive :size="14" /><span>移到后台</span>
          </button>
        </template>
        <template v-else>
          <button @click="returnContextCodeToTerminal">
            <TerminalSquare :size="14" /><span>返回终端</span>
          </button>
        </template>
        <div class="host-context-separator" role="separator" />
        <button @click="closeContextTab">
          <X :size="14" /><span>关闭标签</span>
        </button>
        <button
          :disabled="!tabContextOtherTabs.length"
          @click="closeOtherContextTabs"
        >
          <X :size="14" /><span>关闭其他标签</span>
        </button>
        <button
          :disabled="!tabContextRightTabs.length"
          @click="closeRightContextTabs"
        >
          <X :size="14" /><span>关闭右侧标签</span>
        </button>
        <div class="host-context-separator" role="separator" />
        <button class="danger" @click="closeAllContextTabs">
          <X :size="14" /><span>关闭全部标签</span>
        </button>
      </nav>
    </Transition>
    <transition name="context"
      ><nav
        v-if="contextMenu.open"
        class="pane-context-menu"
        role="menu" @keydown="workspaceMenuKey"
        aria-label="终端操作"
        :style="{ left: `${contextMenu.x}px`, top: `${contextMenu.y}px` }"
        @click.stop
      >
        <span class="context-label">常用</span>
        <button @click="renamePaneSession">
          <Pencil :size="16" /><span>重命名</span>
        </button>
        <button @click="copyPaneSelection">
          <Copy :size="16" /><span>复制</span></button
        ><button @click="pasteIntoPane">
          <ClipboardPaste :size="16" /><span>粘贴</span></button
        ><button @click="togglePaneSearch">
          <Search :size="16" /><span>搜索终端</span></button
        ><button @click="togglePaneControl">
          <component :is="contextPaneIsController ? KeyboardOff : Keyboard" :size="16" /><span>{{ contextPaneIsController ? '释放控制权' : '请求控制权' }}</span></button
        ><span class="context-separator" /><span class="context-label">工具</span
        ><button @click="openPaneFiles">
          <FolderOpen :size="16" /><span>SFTP</span></button
        ><button :disabled="openingCode" @click="openPaneCode">
          <CodeXml :size="16" /><span>代码编辑器</span></button
        ><button @click="openPaneAgent">
          <Bot :size="16" /><span>Agent</span></button
        ><button
          :disabled="gitMenuDisabled"
          :title="
            dockerContext.checking
              ? '正在确认当前终端状态'
              : 'Git 管理'
          "
          @click="openPaneGit"
        >
          <GitBranch :size="16" /><span>Git管理</span></button
        ><button
          :disabled="dockerMenuDisabled"
          :title="
            dockerContext.checking
              ? '正在确认当前终端状态'
              : dockerContext.installed === false
                ? '当前主机未安装 Docker'
                : 'Docker 管理'
          "
          @click="openPaneDocker"
        >
          <Box :size="16" /><span>Docker</span></button
        ><button @click="openPaneMonitor">
          <Activity :size="16" /><span>主机监控</span></button
        ><span class="context-separator" /><span class="context-label">其它</span
        ><button @click="requestSplit()">
          <Columns2 :size="16" /><span>分屏操作</span></button
        ><button @click="openPaneShare">
          <Share2 :size="16" /><span>分享会话</span>
        </button>
      </nav></transition
    >
    <div
      v-if="mobileSidebar"
      class="mobile-overlay"
      @click="mobileSidebar = false"
    ></div>
    <el-dialog
      v-model="splitDialog.open"
      class="split-dialog"
      title="分屏操作"
      width="min(480px, calc(100vw - 28px))"
      append-to-body
    >
      <el-form label-position="top" class="split-form">
        <el-form-item label="方向">
          <el-radio-group v-model="splitDialog.direction" aria-label="分屏方向" class="split-directions">
            <el-radio-button value="horizontal">
              <Columns2 :size="16" /><span>左右分屏</span>
            </el-radio-button>
            <el-radio-button value="vertical">
              <Rows2 :size="16" /><span>上下分屏</span>
            </el-radio-button>
          </el-radio-group>
        </el-form-item>
        <el-form-item label="选择主机">
          <el-select
            v-model="splitDialog.hostID"
            filterable
            clearable
            placeholder="搜索并选择主机"
            no-data-text="暂无可用的 SSH 主机"
          >
            <el-option
              v-for="host in splitHosts"
              :key="host.id"
              :label="`${host.groupName ? `${host.groupName} / ` : ''}${host.name} · ${host.username}@${host.address}:${host.port}`"
              :value="host.id"
            />
          </el-select>
          <button
            v-if="!splitHosts.length"
            type="button"
            class="dialog-empty-action"
            @click="
              splitDialog.open = false;
              editHost();
            "
          >
            <Plus :size="15" />新增主机
          </button>
        </el-form-item>
      </el-form>
      <template #footer
        ><el-button @click="splitDialog.open = false">取消</el-button
        ><el-button
          type="primary"
          :disabled="!splitDialog.hostID"
          :loading="Boolean(connecting)"
          @click="confirmSplit"
          >打开分屏</el-button
        ></template
      >
    </el-dialog>
    <el-dialog
      v-model="newTabDialog"
      class="new-tab-dialog"
      title="新建终端"
      width="min(540px, calc(100vw - 28px))"
      append-to-body
    >
      <div v-if="newTabMode === 'choice'" class="new-tab-choices">
        <button v-if="localTerminalInfo?.available" :disabled="creatingLocalTerminal" @click="createLocalTerminal">
          <TerminalSquare :size="22" />
          <span><strong>{{ creatingLocalTerminal ? '正在创建…' : '本地终端' }}</strong><small>{{ localTerminalInfo.container ? 'Jeex 容器内' : 'Jeex 所在机器' }} · {{ localTerminalInfo.platform }} · {{ localTerminalInfo.shell }}</small></span>
          <ChevronRight :size="16" />
        </button>
        <button @click="chooseQuickConnect">
          <TerminalSquare :size="22" />
          <span><strong>快速连接</strong><small>输入新的 SSH 地址</small></span>
          <ChevronRight :size="16" />
        </button>
        <button @click="newTabMode = 'hosts'">
          <Server :size="22" />
          <span
            ><strong>从主机列表选择</strong><small>打开已保存主机</small></span
          >
          <ChevronRight :size="16" />
        </button>
      </div>
      <template v-else>
        <el-select
          v-model="newTabHostID"
          class="new-tab-host-select"
          filterable
          placeholder="搜索并选择主机"
        >
          <el-option
            v-for="host in hosts"
            :key="host.id"
            :label="`${host.groupName ? `${host.groupName} / ` : ''}${host.name}`"
            :value="host.id"
          />
        </el-select>
        <div class="new-tab-dialog-actions">
          <el-button @click="newTabMode = 'choice'">返回</el-button>
          <el-button
            type="primary"
            :disabled="!newTabHostID"
            @click="connectSelectedHost"
            >打开终端</el-button
          >
        </div>
      </template>
    </el-dialog>
    <el-dialog
      v-model="sessionsDialog"
      class="sessions-dialog"
      title="会话管理"
      width="min(820px, calc(100vw - 28px))"
      append-to-body
    >
      <div class="session-dialog-toolbar">
        <el-input
          v-model="sessionSearch"
          clearable
          placeholder="搜索会话、主机或状态"
          :prefix-icon="Search"
        />
        <el-select
          v-model="sessionStatusFilter"
          clearable
          placeholder="全部状态"
        >
          <el-option label="已连接" value="attached" />
          <el-option label="后台运行" value="background" />
          <el-option label="等待认证" value="auth_required" />
          <el-option label="不可达" value="unreachable" />
          <el-option label="已结束" value="ended" />
        </el-select>
        <el-select
          v-model="sessionHostFilter"
          clearable
          filterable
          placeholder="全部主机"
        >
          <el-option
            v-for="host in hosts"
            :key="host.id"
            :label="host.name"
            :value="host.id"
          />
        </el-select>
        <el-button
          :loading="restoringBackground"
          :disabled="!backgroundSessions.length"
          @click="restoreBackgroundSessions"
          >批量恢复</el-button
        >
        <el-button
          :icon="BrushCleaning"
          :loading="cleaningSessions"
          :disabled="!inactiveSessions.length"
          :title="
            inactiveSessions.length
              ? `清理 ${inactiveSessions.length} 个已结束的会话`
              : '没有已结束的会话'
          "
          @click="cleanupInactiveSessions"
          >清理<template v-if="inactiveSessions.length">
            ({{ inactiveSessions.length }})</template
          ></el-button
        >
      </div>
      <div v-if="visibleSessions.length" class="session-dialog-list">
        <article
          v-for="session in visibleSessions"
          :key="session.id"
          class="session-row"
          @click="openManagedSession(session)"
        >
          <span class="status-dot" :class="statusColor(session.status)"></span>
          <div class="host-copy">
            <strong>{{ session.name }}</strong
            ><small
              >{{ session.status }} ·
              {{ session.hostID === "local" ? "本地" : session.sessionMode === "normal" ? "普通 SSH" : "tmux"
              }}<template v-if="sessionHost(session)">
                · {{ sessionHost(session)?.name }} ·
                {{ sessionHost(session)?.address }}</template
              >
              · {{ new Date(session.updatedAt).toLocaleString() }}</small
            >
          </div>
          <Archive
            v-if="
              !visibleSessionIDs.has(session.id) && session.status !== 'ended'
            "
            :size="14"
          />
          <el-dropdown trigger="click" @click.stop>
            <button
              class="icon-btn row-menu"
              aria-label="会话操作"
              @click.stop
            >
              <MoreHorizontal :size="16" />
            </button>
            <template #dropdown>
              <el-dropdown-menu>
                <el-dropdown-item @click="openManagedSession(session)"
                  >打开</el-dropdown-item
                ><el-dropdown-item @click="renameSession(session)"
                  >重命名</el-dropdown-item
                ><el-dropdown-item @click="duplicateSession(session)"
                  >复制新开</el-dropdown-item
                >
                <el-dropdown-item @click="togglePin(session)">
                  {{
                    pinnedSessionIDs.includes(session.id)
                      ? "取消置顶"
                      : "置顶会话"
                  }}
                </el-dropdown-item>
                <el-dropdown-item
                  v-if="currentSessionIDs.has(session.id)"
                  @click="moveBackground(tabForSession(session.id)!)"
                  >移到后台</el-dropdown-item
                ><el-dropdown-item divided @click="terminateSession(session)"
                  >终止会话</el-dropdown-item
                >
              </el-dropdown-menu>
            </template>
          </el-dropdown>
        </article>
      </div>
      <div v-else class="empty-small">
        <Monitor :size="28" /><span>没有符合条件的会话</span>
      </div>
    </el-dialog>
    <CommandPalette v-if="!locked" v-model="paletteOpen" :items="paletteItems" />
    <HostDialog
      v-model="hostDialog"
      :host="editingHost"
      :hosts="hosts"
      :credentials="credentials"
      :testing="Boolean(editingHost && testing === editingHost.id)"
      @saved="hostSaved"
      @save-and-connect="hostSavedAndConnect"
      @credential-created="credentialCreated"
      @test="testHost"
    />
    <TmuxInstallDialog
      :model-value="tmuxInstallOpen"
      :host="tmuxInstallHost"
      @update:model-value="setTmuxInstallOpen"
      @retry="retryAfterTmuxInstall"
      @fallback="fallbackToNormalSession"
    />
    <SettingsDrawer
      v-if="!locked"
      v-model="settingsOpen"
      :initial-tab="settingsInitialTab"
      :preferences="preferences"
      :hosts="hosts"
      :credentials="credentials"
      :sessions="activeWorkspaceSessions"
      @preferences="Object.assign(preferences, $event)"
      @logout="logout"
      @insert="sendSnippet($event, false)"
      @execute="sendSnippet($event, true)"
      @batch-execute="sendBatchSnippet"
      @credential-saved="credentialSaved"
      @credential-deleted="credentialDeleted"
    />
    <FileManagerDialog
      v-model="fileManagerOpen"
      :host="fileManagerHost"
      :session-id="fileManagerSessionID"
      :initial-path="fileManagerPath"
      @update:model-value="refreshCodeFiles"
    />
    <WebProxyDialog
      v-model="webProxyOpen"
      :hosts="hosts"
      :host="webProxyHost"
      :service="editingWebService"
      @saved="webServiceSaved"
      @save-and-open="openSavedWebService"
    />
    <el-dialog
      v-model="helpOpen"
      class="shortcuts-help-dialog"
      title="快捷键与操作指南"
      width="min(560px, calc(100vw - 28px))"
      append-to-body
    >
      <div class="shortcuts-help-body">
        <section class="shortcuts-group">
          <h4>工作区与分屏</h4>
          <div class="shortcut-row">
            <span>打开命令面板</span>
            <span class="shortcut-keys"><kbd>Ctrl</kbd>+<kbd>Shift</kbd>+<kbd>P</kbd> / <kbd>⌘</kbd>+<kbd>K</kbd></span>
          </div>
          <div class="shortcut-row">
            <span>切换上 / 下一个标签页</span>
            <span class="shortcut-keys"><kbd>Ctrl</kbd>+<kbd>Shift</kbd>+<kbd>[</kbd> / <kbd>]</kbd></span>
          </div>
          <div class="shortcut-row">
            <span>分屏窗格间切换焦点</span>
            <span class="shortcut-keys"><kbd>Ctrl</kbd>+<kbd>Shift</kbd>+<kbd>↑</kbd><kbd>↓</kbd><kbd>←</kbd><kbd>→</kbd></span>
          </div>
          <div class="shortcut-row">
            <span>关闭菜单或弹窗</span>
            <span class="shortcut-keys"><kbd>Esc</kbd></span>
          </div>
        </section>
        <section class="shortcuts-group">
          <h4>终端滚动与历史浏览</h4>
          <div class="shortcut-row">
            <span>上下平滑滚动 5 行（终端 / tmux / TUI）</span>
            <span class="shortcut-keys"><kbd>Ctrl</kbd>+<kbd>↑</kbd> / <kbd>↓</kbd></span>
          </div>
          <div class="shortcut-row">
            <span>上下翻一整页</span>
            <span class="shortcut-keys"><kbd>Ctrl</kbd> 或 <kbd>Shift</kbd> + <kbd>PgUp</kbd> / <kbd>PgDn</kbd></span>
          </div>
          <div class="shortcut-row">
            <span>快速跳到顶部 / 底部</span>
            <span class="shortcut-keys"><kbd>Ctrl</kbd>+<kbd>Home</kbd> / <kbd>End</kbd></span>
          </div>
          <div class="shortcut-row">
            <span>右侧滚动条拖动</span>
            <span class="shortcut-note">普通/tmux 按真实历史比例；无高度 TUI 自动切换弹簧拖杆</span>
          </div>
        </section>
        <section class="shortcuts-group">
          <h4>终端编辑、选中与右键工具</h4>
          <div class="shortcut-row">
            <span>复制选中文本（兼容 Codex 等 TUI）</span>
            <span class="shortcut-keys"><kbd>Ctrl</kbd>+<kbd>C</kbd> / 右键复制</span>
          </div>
          <div class="shortcut-row">
            <span>粘贴文本或剪贴板图片</span>
            <span class="shortcut-keys"><kbd>Ctrl</kbd>+<kbd>Shift</kbd>+<kbd>V</kbd> / 右键粘贴</span>
          </div>
          <div class="shortcut-row">
            <span>命令行内换行（不立即提交）</span>
            <span class="shortcut-keys"><kbd>Ctrl</kbd>+<kbd>Enter</kbd></span>
          </div>
          <div class="shortcut-row">
            <span>选中文本直接引用到 Agent</span>
            <span class="shortcut-note">选中终端内容后右键点击「Agent」自动带入引用</span>
          </div>
          <div class="shortcut-row">
            <span>搜索终端 / 切换控制权</span>
            <span class="shortcut-note">终端区域右键菜单内一键触发</span>
          </div>
        </section>
      </div>
    </el-dialog>
    <el-dialog v-model="quickChatOpen" title="AI 聊天" width="min(1380px, 96vw)" top="4vh" :show-close="false" :close-on-click-modal="false" destroy-on-close class="quick-ai-dialog" :class="{ 'is-suspended': locked }">
      <QuickAIChat v-if="quickChatOpen && !locked" @close="quickChatOpen = false" @settings="quickChatOpen = false; settingsOpen = true" />
    </el-dialog>
    <AgentDialog
      v-model="agentOpen"
      :host="agentHost"
      :quoted-text="agentQuotedText"
      :quote-seq="agentQuoteSeq"
      :suspended="Boolean(activeCodeTabID || (agentTabID && agentTabID !== layout.active))"
      @attention="updateAgentAttention"
    />
    <SessionShareDialog
      v-model="sessionShareOpen"
      :session="sessionShareSession"
    />
    <HostMonitorDialog
      v-model="hostMonitorOpen"
      :host="hostMonitorHost"
    />
    <DockerDialog
      v-model="dockerOpen"
      :host="dockerHost"
      :session-id="dockerSessionID"
      @terminal="openDockerTerminal"
    />
    <GitDialog
      v-model="gitOpen"
      :host="gitHost"
      :session-id="gitSessionID"
      :initial-path="gitPath"
    />
    <Transition name="system-lock">
      <WorkspaceLock v-if="locked" ref="lockCover"
        :busy="unlocking" :error="lockError" @unlock="unlockFromCover" @logout="logout"
        @clear-error="lockError = ''" />
    </Transition>
  </main>
</template>

<style>
.quick-ai-dialog .el-dialog__header{display:none}.quick-ai-dialog .el-dialog__body{height:86dvh;padding:0;overflow:hidden}.quick-ai-dialog{padding:0!important;overflow:hidden;border-radius:16px!important}
</style>
