<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from "vue";
import {
  Bot,
  ChevronRight,
  CircleUserRound,
  History as HistoryIcon,
  Plus,
  Play,
  PlugZap,
  RefreshCw,
  SendHorizontal,
  ShieldAlert,
  ShieldCheck,
  SquareTerminal,
  Trash2,
  Unplug,
  X,
} from "@lucide/vue";
import DOMPurify from "dompurify";
import { marked } from "marked";
import { ElMessage, ElMessageBox } from "element-plus";
import { api } from "../api";
import { hostHasSavedAuth } from "../hostAuth";
import type { TerminalAttentionEvent } from "../terminalAttention";
import type {
  AgentModel,
  AgentStatus,
  Host,
} from "../types";

const props = defineProps<{
  modelValue: boolean;
  host?: Host;
  suspended?: boolean;
  quotedText?: string;
  quoteSeq?: number;
}>();
const emit = defineEmits<{
  "update:modelValue": [boolean];
  attention: [event: TerminalAttentionEvent];
}>();

const status = ref<AgentStatus>();
const models = ref<AgentModel[]>([]);
const defaultContextWindow = ref(0);
const selectedModel = ref("");
const reasoningEffort = ref<"" | "low" | "medium" | "high">("");
type AgentPermissionLevel = "always" | "dangerous" | "all";
const permissionLevel = ref<AgentPermissionLevel>("dangerous");
const permissionOptions: Array<{
  value: AgentPermissionLevel;
  label: string;
  description: string;
}> = [
  { value: "always", label: "每次询问", description: "所有命令执行前都需要确认" },
  { value: "dangerous", label: "危险询问", description: "仅敏感、写入或危险命令需要确认" },
  { value: "all", label: "全部允许", description: "所有命令自动执行，不再显示确认" },
];
const modelsLoading = ref(false);
const modelsError = ref("");
const modelServiceAvailable = ref(false);
const fallbackAgentModelIDs = [
  "gpt-5.4",
  "gpt-5.4-mini",
  "gpt-5.5",
  "gpt-5.6-luna",
  "gpt-5.6-sol",
  "gpt-5.6-terra",
];
const lastUsage = ref<{
  promptTokens: number;
  completionTokens: number;
  totalTokens: number;
}>();
const busy = ref<"connect" | "disconnect">();
const chatInput = ref("");
const quotedSelection = ref("");
const chatInputRef = ref<{ focus?: () => void }>();
const chatting = ref(false);
const serverTaskActive = ref(false);
const taskState = ref("");
const taskMessage = ref("");
const currentTaskGoal = ref("");
let taskLoopSupported = false;
let activeRunRequestID = "";
type AgentTaskEvent = {
  type: string; state?: string; message?: string; delta?: string;
  command?: AgentCommandProposal; output?: string; success?: boolean;
  response?: { message: string; promptTokens?: number; completionTokens?: number; totalTokens?: number };
};
type AgentTaskResult = { state: string; message: string; verification?: string; history: AgentHistoryMessage[] };
const taskStateLabel = computed(() => ({
  running: "执行中", executing: "命令执行中", retrying: "正在重试模型请求",
  awaiting_approval: "等待确认", completed: "已完成", waiting_input: "等待补充信息",
  blocked: "无法继续", failed: "执行失败", needs_check: "需要核查执行结果",
  stopped: "已停止", interrupted: "连接已中断",
}[taskState.value] || taskState.value));
const quotedLineCount = computed(() =>
  quotedSelection.value ? quotedSelection.value.split(/\r?\n/).length : 0,
);
const executingIDs = ref<Set<string>>(new Set());
let aiRequestQueue: Promise<void> = Promise.resolve();
let commandFollowupTimer: number | undefined;
let agentSocket: WebSocket | undefined;
let agentSocketReady: Promise<WebSocket> | undefined;
let agentSocketHostID = "";
let rejectAgentSocketReady: ((reason?: unknown) => void) | undefined;
let activeChatRequestID = "";
const activeCommandRequestIDs = new Set<string>();
type AgentPendingRequest = {
  kind: "chat" | "command" | "run";
  onTaskEvent?: (event: AgentTaskEvent) => void;
  onDelta: (delta: string) => void;
  resolve: (value: any) => void;
  reject: (reason: unknown) => void;
  timer?: number;
  touch: () => void;
};
const agentPendingRequests = new Map<string, AgentPendingRequest>();
type AgentHistoryMessage = { role: "user" | "assistant"; content: string };
type AgentChatMessage = {
  id: string;
  role: "user" | "assistant" | "result";
  content: string;
  success?: boolean;
  reason?: string;
};
type AgentCommandProposal = {
  id: string;
  command: string;
  reason: string;
  requiresApproval: boolean;
};
type AgentConversation = {
  taskGoal?: string;
  taskState?: string;
  taskMessage?: string;
  id: string;
  title: string;
  updatedAt: string;
  messages: AgentChatMessage[];
  history: AgentHistoryMessage[];
  proposals: AgentCommandProposal[];
};
const maxAgentHistoryMessages = 40;
const maxAgentMessageBytes = 32000;
const agentTruncationMarker = "\n\n[内容过长，已截断]";
const agentTextEncoder = new TextEncoder();
const chatMessages = ref<AgentChatMessage[]>([]);
const chatHistory = ref<AgentHistoryMessage[]>([]);
const commandProposals = ref<AgentCommandProposal[]>([]);
const expandedResultIDs = ref<Set<string>>(new Set());
const chatLog = ref<HTMLElement>();
const conversations = ref<AgentConversation[]>([]);
const activeConversationID = ref("");
const historyOpen = ref(false);
const windowRect = reactive({ left: 24, top: 48, width: 760, height: 640 });
type ResizeEdge = "n" | "ne" | "e" | "se" | "s" | "sw" | "w" | "nw";
let pointerCleanup: (() => void) | undefined;
let chatScrollFrame: number | undefined;
let followChatOutput = true;
let agentWasBusy = false;

const windowStyle = computed(() => ({
  left: `${windowRect.left}px`,
  top: `${windowRect.top}px`,
  width: `${windowRect.width}px`,
  height: `${windowRect.height}px`,
  // The window is user-resizable, so inner sizing must follow the window, not
  // the browser viewport. These replace vw/vh in the styles below.
  "--aw": `${windowRect.width}px`,
  "--ah": `${windowRect.height}px`,
}));
const narrowWindow = computed(() => windowRect.width <= 720);

const connected = computed(() => status.value?.state === "connected");
const aiReady = computed(
  () => status.value?.aiConfigured === true || modelServiceAvailable.value,
);
const statusLabel = computed(
  () =>
    ({
      disconnected: "未连接",
      connecting: "连接中",
      connected: "已连接",
      error: "异常",
    })[status.value?.state || "disconnected"],
);
const modelOptions = computed(() => {
  const options = [...models.value];
  if (selectedModel.value && !options.some((item) => item.id === selectedModel.value))
    options.unshift({ id: selectedModel.value });
  return options;
});
const modelSyncLabel = computed(() => {
  if (modelsLoading.value) return "同步模型中";
  if (modelsError.value) return "模型同步失败";
  return "";
});
const selectedModelInfo = computed(() =>
  modelOptions.value.find((item) => item.id === selectedModel.value),
);
const contextSummary = computed(() => {
  const contextWindow = selectedModelInfo.value?.contextWindow || defaultContextWindow.value;
  const reportedUsed = lastUsage.value?.promptTokens || 0;
  const estimatedUsed = Math.ceil(
    chatHistory.value.reduce((total, item) => total + item.content.length, 0) / 2.5,
  );
  const used = reportedUsed || estimatedUsed;
  const usagePrefix = reportedUsed ? "上下文" : "上下文约";
  if (contextWindow && used)
    return `${usagePrefix} ${formatTokenCount(used)} / ${formatTokenCount(contextWindow)}`;
  if (contextWindow) return `上下文上限 ${formatTokenCount(contextWindow)}`;
  if (used) return `已用上下文 ${formatTokenCount(used)} · 上限未提供`;
  return modelsLoading.value ? "正在同步上下文" : "上下文用量 0 · 上限未提供";
});
const approvalProposal = computed(() => commandProposals.value[0]);
const selectedPermission = computed(
  () => permissionOptions.find((item) => item.value === permissionLevel.value) || permissionOptions[1],
);

watch(
  [() => props.modelValue, () => props.host?.id],
  async ([open]) => {
    stopPointerInteraction();
    clearCommandFollowupTimer();
    closeAgentSocket();
    if (!open || !props.host) {
      window.removeEventListener("keydown", handleWindowKeydown);
      return;
    }
    resetWindowRect();
    window.addEventListener("keydown", handleWindowKeydown);
    chatInput.value = "";
    quotedSelection.value = props.quotedText?.trim() || "";
    historyOpen.value = false;
    chatMessages.value = [];
    chatHistory.value = [];
    commandProposals.value = [];
    expandedResultIDs.value = new Set();
    models.value = [];
    defaultContextWindow.value = 0;
    modelsError.value = "";
    modelServiceAvailable.value = false;
    status.value = undefined;
    lastUsage.value = undefined;
    serverTaskActive.value = false;
    taskState.value = "";
    taskMessage.value = "";
    loadAgentPreferences();
    loadConversations();
    await loadStatus();
    const loadedStatus = status.value as AgentStatus | undefined;
    if (!selectedModel.value) selectedModel.value = loadedStatus?.model || "";
    void loadAgentModels();
    if (!connected.value && hostHasSavedAuth(props.host)) {
      await connect();
    } else if (connected.value) {
      maintainAgentSocket();
    }
    if (quotedSelection.value) {
      await nextTick();
      chatInputRef.value?.focus?.();
    }
  },
);

watch(
  () => props.quoteSeq,
  async () => {
    if (!props.modelValue) return;
    const text = props.quotedText?.trim() || "";
    if (!text) return;
    quotedSelection.value = text;
    await nextTick();
    chatInputRef.value?.focus?.();
  },
);

watch(
  () => props.suspended,
  async (suspended, previous) => {
    if (suspended || previous === undefined || !props.modelValue) return;
    const wasConnected =
      status.value?.state === "connected" || status.value?.state === "connecting";
    if (!wasConnected || !hostHasSavedAuth(props.host)) return;
    await loadStatus();
    if (status.value?.state !== "connected") await connect();
  },
);

watch(
  () =>
    [
      props.modelValue,
      Boolean(props.suspended),
      commandProposals.value.length,
      chatting.value,
      executingIDs.value.size,
    ] as const,
  ([open, suspended, proposalCount, isChatting, executingCount]) => {
    const isBusy = isChatting || executingCount > 0;
    if (!open || !suspended) {
      agentWasBusy = isBusy;
      emit("attention", "clear");
      return;
    }
    if (proposalCount > 0) {
      emit("attention", "bell");
    } else if (
      agentWasBusy &&
      !isBusy &&
      chatMessages.value.at(-1)?.role === "assistant"
    ) {
      emit("attention", "settled");
    }
    agentWasBusy = isBusy;
  },
);

watch(
  [chatMessages, commandProposals, chatting],
  () => scheduleChatScroll(),
  { deep: true, flush: "post" },
);

watch(historyOpen, () => scheduleChatScroll());

watch([selectedModel, reasoningEffort, permissionLevel], persistAgentPreferences);
watch(permissionLevel, applyPermissionLevelToPendingCommands);

onBeforeUnmount(() => {
  stopPointerInteraction();
  clearCommandFollowupTimer();
  closeAgentSocket();
  window.removeEventListener("keydown", handleWindowKeydown);
  if (chatScrollFrame !== undefined) cancelAnimationFrame(chatScrollFrame);
});

function resetWindowRect() {
  const width = Math.min(760, Math.max(minWindowWidth(), window.innerWidth - 24));
  const height = Math.min(640, Math.max(minWindowHeight(), window.innerHeight - 32));
  windowRect.width = width;
  windowRect.height = height;
  windowRect.left = Math.max(12, Math.round((window.innerWidth - width) / 2));
  windowRect.top = Math.max(12, Math.round((window.innerHeight - height) / 2));
}

function minWindowWidth() {
  return Math.min(320, Math.max(240, window.innerWidth - 24));
}

function minWindowHeight() {
  return Math.min(420, Math.max(240, window.innerHeight - 24));
}

function handleWindowKeydown(event: KeyboardEvent) {
  if (!props.modelValue || props.suspended || event.defaultPrevented) return;
  if (!(event.target instanceof Element) || !event.target.closest(".agent-window")) return;
  if (event.key !== "Escape") return;
  if (approvalProposal.value) {
    event.preventDefault();
    event.stopPropagation();
    return;
  }
  emit("update:modelValue", false);
}

function clampWindowRect() {
  const minWidth = minWindowWidth();
  const minHeight = minWindowHeight();
  const maxWidth = Math.max(minWidth, window.innerWidth - 24);
  const maxHeight = Math.max(minHeight, window.innerHeight - 24);
  windowRect.width = Math.min(Math.max(minWidth, windowRect.width), maxWidth);
  windowRect.height = Math.min(Math.max(minHeight, windowRect.height), maxHeight);
  windowRect.left = Math.min(
    Math.max(12, windowRect.left),
    Math.max(12, window.innerWidth - windowRect.width - 12),
  );
  windowRect.top = Math.min(
    Math.max(12, windowRect.top),
    Math.max(12, window.innerHeight - windowRect.height - 12),
  );
}

function startDrag(event: PointerEvent) {
  if (event.button !== 0) return;
  startPointerInteraction(event, undefined);
}

function startResize(event: PointerEvent, edge: ResizeEdge) {
  if (event.button !== 0) return;
  event.preventDefault();
  startPointerInteraction(event, edge);
}

function startPointerInteraction(event: PointerEvent, edge?: ResizeEdge) {
  stopPointerInteraction();
  const origin = {
    x: event.clientX,
    y: event.clientY,
    ...windowRect,
  };
  document.body.classList.add("is-agent-interacting");
  const move = (next: PointerEvent) => {
    const dx = next.clientX - origin.x;
    const dy = next.clientY - origin.y;
    if (!edge) {
      windowRect.left = origin.left + dx;
      windowRect.top = origin.top + dy;
      clampWindowRect();
      return;
    }
    const minWidth = minWindowWidth();
    const minHeight = minWindowHeight();
    if (edge.includes("e"))
      windowRect.width = Math.max(minWidth, origin.width + dx);
    if (edge.includes("s"))
      windowRect.height = Math.max(minHeight, origin.height + dy);
    if (edge.includes("w")) {
      windowRect.width = Math.max(minWidth, origin.width - dx);
      windowRect.left = origin.left + (origin.width - windowRect.width);
    }
    if (edge.includes("n")) {
      windowRect.height = Math.max(minHeight, origin.height - dy);
      windowRect.top = origin.top + (origin.height - windowRect.height);
    }
    clampWindowRect();
  };
  const stop = () => stopPointerInteraction();
  window.addEventListener("pointermove", move);
  window.addEventListener("pointerup", stop, { once: true });
  pointerCleanup = () => {
    window.removeEventListener("pointermove", move);
    window.removeEventListener("pointerup", stop);
    document.body.classList.remove("is-agent-interacting");
  };
}

function stopPointerInteraction() {
  pointerCleanup?.();
  pointerCleanup = undefined;
  document.body.classList.remove("is-agent-interacting");
}

async function loadStatus() {
  if (!props.host) return;
  try {
    status.value = await api<AgentStatus>(
      `/api/hosts/${props.host.id}/agent`,
    );
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "状态获取失败");
  }
}

function agentPreferencesStorageKey() {
  return props.host ? `velin-agent-preferences:${props.host.id}` : "";
}

function loadAgentPreferences() {
  selectedModel.value = "";
  reasoningEffort.value = "";
  permissionLevel.value = "dangerous";
  const key = agentPreferencesStorageKey();
  if (!key) return;
  try {
    const parsed = JSON.parse(localStorage.getItem(key) || "{}");
    if (parsed && typeof parsed.model === "string") selectedModel.value = parsed.model;
    if (["", "low", "medium", "high"].includes(parsed?.reasoningEffort))
      reasoningEffort.value = parsed.reasoningEffort;
    if (["always", "dangerous", "all"].includes(parsed?.permissionLevel))
      permissionLevel.value = parsed.permissionLevel;
  } catch {}
}

function persistAgentPreferences() {
  const key = agentPreferencesStorageKey();
  if (!key) return;
  try {
    localStorage.setItem(
      key,
      JSON.stringify({
        model: selectedModel.value,
        reasoningEffort: reasoningEffort.value,
        permissionLevel: permissionLevel.value,
      }),
    );
  } catch {}
}

async function loadAgentModels() {
  modelsLoading.value = true;
  modelsError.value = "";
  try {
    const result = await api<{
      defaultModel: string;
      models: AgentModel[];
      defaultContextWindow?: number;
      warning?: string;
    }>(
      "/api/agent/models",
    );
    models.value = Array.isArray(result.models) ? result.models : [];
    defaultContextWindow.value = result.defaultContextWindow || 0;
    if (result.warning) modelsError.value = result.warning;
    const defaultModel = result.defaultModel || status.value?.model || "";
    if (!selectedModel.value) selectedModel.value = defaultModel;
    if (!models.value.length)
      models.value = fallbackModels(defaultModel);
    modelServiceAvailable.value = true;
    if (status.value && !status.value.aiConfigured)
      status.value = { ...status.value, aiConfigured: true };
  } catch (error) {
    modelsError.value = error instanceof Error ? error.message : "模型同步失败";
    const fallbackModel = selectedModel.value || status.value?.model || "";
    if (!models.value.length) models.value = fallbackModels(fallbackModel);
  } finally {
    modelsLoading.value = false;
  }
}

function fallbackModels(defaultModel: string): AgentModel[] {
  const ids = defaultModel.startsWith("gpt-5")
    ? fallbackAgentModelIDs
    : defaultModel
      ? [defaultModel]
      : [];
  return ids.map((id) => ({ id }));
}

async function connect() {
  if (!props.host) return;
  busy.value = "connect";
  try {
    status.value = await api<AgentStatus>(
      `/api/hosts/${props.host.id}/agent/connect`,
      { method: "POST" },
    );
    maintainAgentSocket();
    ElMessage.success("Agent 已连接");
  } catch (error) {
    await loadStatus();
    ElMessage.error(error instanceof Error ? error.message : "连接失败");
  } finally {
    busy.value = undefined;
  }
}

async function disconnect() {
  if (!props.host) return;
  busy.value = "disconnect";
  try {
    status.value = await api<AgentStatus>(
      `/api/hosts/${props.host.id}/agent`,
      { method: "DELETE" },
    );
    closeAgentSocket();
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "断开失败");
  } finally {
    busy.value = undefined;
  }
}

async function sendChat() {
  const prompt = chatInput.value.trim();
  const quote = quotedSelection.value.trim();
  if ((!prompt && !quote) || !connected.value || !aiReady.value || chatting.value)
    return;
  const quotedBlock = quote ? `引用终端内容：\n\`\`\`text\n${quote}\n\`\`\`` : "";
  const content = quotedBlock && prompt
    ? `${quotedBlock}\n\n${prompt}`
    : quotedBlock || prompt;
  if (agentMessageByteLength(content) > maxAgentMessageBytes) {
    ElMessage.error("消息内容过长，请缩短输入或减少引用内容");
    return;
  }
  clearCommandFollowupTimer();
  currentTaskGoal.value = taskState.value === "waiting_input" && currentTaskGoal.value
    ? truncateAgentMessage(`${currentTaskGoal.value}\n\n用户补充信息：\n${content}`)
    : content;
  chatInput.value = "";
  quotedSelection.value = "";
  chatMessages.value.push({ id: messageID(), role: "user", content });
  chatHistory.value.push({ role: "user", content });
  scheduleChatScroll(true);
  persistCurrentConversation(content);
  chatting.value = true;
  await requestAI();
}

function requestAI() {
  const conversationID = activeConversationID.value;
  const next = aiRequestQueue.then(async () => {
    if (conversationID !== activeConversationID.value) return;
    try {
      await ensureAgentSocket();
      if (taskLoopSupported) await requestServerTask(conversationID);
      else await requestAIOnce(conversationID);
    } catch (error) {
      chatting.value = false;
      ElMessage.error(error instanceof Error ? error.message : "Agent 连接失败");
    }
  });
  aiRequestQueue = next.catch(() => undefined);
  return next;
}

async function requestAIOnce(conversationID: string) {
  if (!props.host || conversationID !== activeConversationID.value) return;
  chatting.value = true;
  let streamedMessage: AgentChatMessage | undefined;
  try {
    const history = normalizeAgentHistory(chatHistory.value);
    chatHistory.value = history;
    const response = await streamAgentChat<{
      message: string;
      commands: Array<{
        id: string;
        command: string;
        reason: string;
        requiresApproval?: boolean;
      }>;
      model: string;
      promptTokens?: number;
      completionTokens?: number;
      totalTokens?: number;
    }>({
      messages: history,
      model: selectedModel.value || undefined,
      reasoningEffort: reasoningEffort.value || undefined,
      backend: "native",
      conversationID,
    }, (delta) => {
      if (conversationID !== activeConversationID.value) return;
      let currentMessage = streamedMessage;
      if (!currentMessage) {
        currentMessage = reactive<AgentChatMessage>({
          id: messageID(),
          role: "assistant",
          content: "",
        });
        streamedMessage = currentMessage;
        chatMessages.value.push(currentMessage);
      }
      currentMessage.content += delta;
      scheduleChatScroll();
    });
    if (conversationID !== activeConversationID.value) return;
    lastUsage.value = {
      promptTokens: response.promptTokens || 0,
      completionTokens: response.completionTokens || 0,
      totalTokens: response.totalTokens || 0,
    };
    const streamedContent = streamedMessage?.content.trim() || "";
    const assistantContent =
      response.message ||
      streamedContent ||
      (response.commands.length
        ? `建议执行：${response.commands.map((item) => item.command).join("；")}`
        : "");
    if (response.message && streamedMessage)
      streamedMessage.content = response.message;
    else if (response.message)
      chatMessages.value.push({
        id: messageID(),
        role: "assistant",
        content: response.message,
      });
    if (assistantContent)
      chatHistory.value.push({ role: "assistant", content: assistantContent });
    const proposals = response.commands.map((item) => ({
      ...item,
      requiresApproval: item.requiresApproval !== false,
    }));
    commandProposals.value.push(
      ...proposals.filter(commandNeedsApproval),
    );
    persistCurrentConversation();
    await Promise.all(
      proposals
        .filter((item) => !commandNeedsApproval(item))
        .map((item) => executeProposal(item)),
    );
  } catch (error) {
    if (!(error instanceof DOMException && error.name === "AbortError"))
      ElMessage.error(error instanceof Error ? error.message : "Agent 请求失败");
  } finally {
    chatting.value = false;
  }
}

async function requestServerTask(conversationID: string) {
  if (!props.host || conversationID !== activeConversationID.value) return;
  const hostID = props.host.id;
  const requestID = messageID();
  activeRunRequestID = requestID;
  activeChatRequestID = requestID;
  serverTaskActive.value = true;
  chatting.value = true;
  taskState.value = "running";
  taskMessage.value = "";
  commandProposals.value = [];
  const commandMessages = new Map<string, AgentChatMessage>();
  let streamed: AgentChatMessage | undefined;
  const current = () => activeRunRequestID === requestID && conversationID === activeConversationID.value && hostID === props.host?.id;
  const commandMessage = (command: AgentCommandProposal) => {
    let message = commandMessages.get(command.id);
    if (!message) {
      message = reactive<AgentChatMessage>({ id: messageID(), role: "result", content: `$ ${command.command}\n`, reason: command.reason });
      commandMessages.set(command.id, message);
      chatMessages.value.push(message);
      expandedResultIDs.value = new Set(expandedResultIDs.value).add(message.id);
    }
    return message;
  };
  persistCurrentConversation();
  try {
    const result = await sendAgentRequest<AgentTaskResult>("run", requestID, {
      messages: normalizeAgentHistory(chatHistory.value), model: selectedModel.value || undefined,
      reasoningEffort: reasoningEffort.value || undefined, backend: "native", conversationID,
      permission: permissionLevel.value, goal: currentTaskGoal.value,
    }, () => {}, (event) => {
      if (!current()) return;
      if (event.state) taskState.value = event.state;
      if (event.type === "status") {
        taskMessage.value = event.message || "";
        if (streamed && event.state === "retrying") streamed.content += "\n\n（本次响应中断，正在重新请求）";
      } else if (event.type === "assistant_start") {
        streamed = undefined;
        taskMessage.value = "";
      } else if (event.type === "assistant_delta") {
        if (!streamed) {
          streamed = reactive<AgentChatMessage>({ id: messageID(), role: "assistant", content: "" });
          chatMessages.value.push(streamed);
        }
        streamed.content += event.delta || "";
      } else if (event.type === "assistant_end" && event.response) {
        const response = event.response;
        lastUsage.value = { promptTokens: response.promptTokens || 0, completionTokens: response.completionTokens || 0, totalTokens: response.totalTokens || 0 };
        if (response.message) {
          if (streamed) streamed.content = response.message;
          else chatMessages.value.push({ id: messageID(), role: "assistant", content: response.message });
          chatHistory.value.push({ role: "assistant", content: response.message });
        }
      } else if (event.type === "approval" && event.command) {
        commandProposals.value = [event.command];
        taskMessage.value = "确认后将继续执行";
      } else if (event.type === "command_start" && event.command) {
        commandProposals.value = [];
        taskMessage.value = event.command.reason;
        executingIDs.value = new Set(executingIDs.value).add(event.command.id);
        commandMessage(event.command);
      } else if (event.type === "command_delta" && event.command) {
        commandMessage(event.command).content += event.delta || "";
      } else if (event.type === "command_end" && event.command) {
        const message = commandMessage(event.command);
        message.content = `$ ${event.command.command}\n${event.output || "命令已完成，无输出"}`;
        message.success = event.success === true;
        const next = new Set(executingIDs.value); next.delete(event.command.id); executingIDs.value = next;
        commandProposals.value = [];
        chatHistory.value.push({ role: "user", content: `命令：${event.command.command}\n结果：${event.output || ""}` });
      }
      persistCurrentConversation();
      scheduleChatScroll();
    });
    if (!current()) return;
    if (!result || !result.state) throw new Error("服务端未返回有效的任务结果");
    taskState.value = result.state;
    taskMessage.value = result.message;
    chatHistory.value = normalizeAgentHistory(result.history);
    const content = result.message + (result.verification ? `\n\n验证：${result.verification}` : "");
    const last = chatMessages.value.at(-1);
    if (last?.role === "assistant" && last.content === result.message) last.content = content;
    else chatMessages.value.push({ id: messageID(), role: "assistant", content });
  } catch (error) {
    if (!current()) return;
    taskState.value = error instanceof DOMException && error.name === "AbortError" ? "stopped" : error instanceof Error && "code" in error ? "failed" : "interrupted";
    taskMessage.value = taskState.value === "stopped" ? "已停止后续执行；已运行的远端操作请核查结果。" : (error instanceof Error ? error.message : "连接中断，请核查远端执行状态后继续。");
    for (const message of commandMessages.values()) if (message.success === undefined) {
      message.success = false;
      message.content += "\n执行结果未确认，请先核查远端状态。";
    }
  } finally {
    if (current()) {
      serverTaskActive.value = false;
      chatting.value = false;
      commandProposals.value = [];
      executingIDs.value = new Set();
      activeRunRequestID = "";
      if (activeChatRequestID === requestID) activeChatRequestID = "";
      persistCurrentConversation();
    }
  }
}

function sendTaskApproval(proposal: AgentCommandProposal, approved: boolean) {
  if (!activeRunRequestID || agentSocket?.readyState !== WebSocket.OPEN) return;
  agentSocket.send(JSON.stringify({ type: "approve", requestID: activeRunRequestID, commandID: proposal.id, approved }));
  commandProposals.value = [];
  taskState.value = "running";
  taskMessage.value = "";
}

function stopServerTask() {
  if (activeRunRequestID) cancelAgentRequest(activeRunRequestID);
}

function streamAgentChat<T>(input: object, onDelta: (delta: string) => void): Promise<T> {
  cancelAgentChat();
  const requestID = messageID();
  activeChatRequestID = requestID;
  return sendAgentRequest<T>("chat", requestID, input, onDelta).finally(() => {
    if (activeChatRequestID === requestID) activeChatRequestID = "";
  });
}

function commandNeedsApproval(proposal: AgentCommandProposal) {
  if (permissionLevel.value === "always") return true;
  if (permissionLevel.value === "all") return false;
  return proposal.requiresApproval;
}

function applyPermissionLevelToPendingCommands() {
  const automatic = commandProposals.value.filter(
    (proposal) => !commandNeedsApproval(proposal),
  );
  if (serverTaskActive.value || !automatic.length) return;
  const automaticIDs = new Set(automatic.map((proposal) => proposal.id));
  commandProposals.value = commandProposals.value.filter(
    (proposal) => !automaticIDs.has(proposal.id),
  );
  persistCurrentConversation();
  void Promise.all(automatic.map((proposal) => executeProposal(proposal)));
}

function cancelAgentChat() {
  if (!activeChatRequestID) return;
  cancelAgentRequest(activeChatRequestID);
  activeChatRequestID = "";
}

async function executeProposal(proposal: AgentCommandProposal) {
  if (!props.host || executingIDs.value.has(proposal.id)) return;
  executingIDs.value = new Set(executingIDs.value).add(proposal.id);
  const resultMessage = reactive<AgentChatMessage>({
    id: messageID(),
    role: "result",
    content: `$ ${proposal.command}\n`,
    reason: proposal.reason,
  });
  chatMessages.value.push(resultMessage);
  expandedResultIDs.value = new Set(expandedResultIDs.value).add(resultMessage.id);
  scheduleChatScroll(true);
  let completed = false;
  try {
    const result = await streamAgentCommand(
      proposal.command,
      (delta) => {
        resultMessage.content += delta;
        scheduleChatScroll();
      },
    );
    const display = result.output.trim() || result.error || "命令已完成，无输出";
    resultMessage.content = `$ ${proposal.command}\n${display}`;
    resultMessage.success = result.success;
    commandProposals.value = commandProposals.value.filter(
      (item) => item.id !== proposal.id,
    );
    const modelOutput = display.slice(0, 24000);
    chatHistory.value.push({
      role: "user",
      content: `用户已确认并执行 SSH 命令：\n${proposal.command}\n\n执行结果（success=${result.success}）：\n${modelOutput}\n\n请根据结果继续处理用户任务。`,
    });
    completed = true;
    persistCurrentConversation();
  } catch (error) {
    if (error instanceof DOMException && error.name === "AbortError") {
      chatMessages.value = chatMessages.value.filter(
        (item) => item.id !== resultMessage.id,
      );
    } else {
      resultMessage.success = false;
      resultMessage.content += `\n${error instanceof Error ? error.message : "命令执行失败"}`;
      ElMessage.error(error instanceof Error ? error.message : "命令执行失败");
    }
  } finally {
    const next = new Set(executingIDs.value);
    next.delete(proposal.id);
    executingIDs.value = next;
    if (completed && executingIDs.value.size === 0 && commandProposals.value.length === 0)
      scheduleCommandFollowup();
  }
}

function streamAgentCommand(command: string, onDelta: (delta: string) => void) {
  const requestID = messageID();
  activeCommandRequestIDs.add(requestID);
  return sendAgentRequest<{ output: string; success: boolean; error?: string }>(
    "command",
    requestID,
    { command },
    onDelta,
  ).finally(() => activeCommandRequestIDs.delete(requestID));
}

function cancelAgentCommands() {
  for (const requestID of activeCommandRequestIDs) cancelAgentRequest(requestID);
  activeCommandRequestIDs.clear();
}

function clearAgentPendingTimer(pending: AgentPendingRequest) {
  if (pending.timer === undefined) return;
  window.clearTimeout(pending.timer);
  pending.timer = undefined;
}

function sendAgentRequest<T>(
  kind: "chat" | "command" | "run",
  requestID: string,
  payload: object,
  onDelta: (delta: string) => void,
  onTaskEvent?: (event: AgentTaskEvent) => void,
): Promise<T> {
  return ensureAgentSocket().then((socket) => new Promise<T>((resolve, reject) => {
    let pending: AgentPendingRequest;
    const timeout = kind === "run" ? 45_000 : kind === "chat" ? 3 * 60 * 1000 : 10 * 60 * 1000;
    const armTimeout = () => {
      if (pending.timer !== undefined) window.clearTimeout(pending.timer);
      pending.timer = window.setTimeout(() => {
        if (agentPendingRequests.get(requestID) !== pending) return;
        agentPendingRequests.delete(requestID);
        if (socket.readyState === WebSocket.OPEN) {
          try {
            socket.send(JSON.stringify({ type: "cancel", requestID }));
          } catch {}
        }
        pending.reject(new Error(kind === "run"
          ? "Agent 连接失去响应，任务已中断。请先核查远端命令状态。"
          : kind === "chat"
          ? "Agent 超过 3 分钟未返回数据，请重试"
          : "命令超过 10 分钟未返回数据，请重试"));
      }, timeout);
    };
    pending = {
      kind,
      onDelta,
      onTaskEvent,
      resolve: (value) => resolve(value as T),
      reject,
      touch: armTimeout,
    };
    agentPendingRequests.set(requestID, pending);
    armTimeout();
    try {
      socket.send(JSON.stringify({ type: kind, requestID, ...payload }));
    } catch (error) {
      clearAgentPendingTimer(pending);
      agentPendingRequests.delete(requestID);
      reject(error);
    }
  }));
}

function ensureAgentSocket(): Promise<WebSocket> {
  if (!props.host) return Promise.reject(new Error("未选择主机"));
  const hostID = props.host.id;
  if (agentSocket && agentSocketHostID !== hostID) closeAgentSocket();
  if (agentSocket?.readyState === WebSocket.OPEN && agentSocketReady)
    return agentSocketReady;
  if (agentSocket?.readyState === WebSocket.CONNECTING && agentSocketReady)
    return agentSocketReady;

  const protocol = location.protocol === "https:" ? "wss:" : "ws:";
  const socket = new WebSocket(
    `${protocol}//${location.host}/ws/hosts/${encodeURIComponent(hostID)}/agent`,
  );
  agentSocket = socket;
  agentSocketHostID = hostID;
  agentSocketReady = new Promise<WebSocket>((resolve, reject) => {
    rejectAgentSocketReady = reject;
    let ready = false;
    socket.onmessage = (event) => {
      let message: {
        type?: string;
        taskLoop?: boolean;
        task?: AgentTaskEvent;
        run?: AgentTaskResult;
        requestID?: string;
        delta?: string;
        message?: string;
        code?: string;
        response?: unknown;
        output?: string;
        success?: boolean;
        error?: string;
      };
      try {
        message = JSON.parse(String(event.data));
      } catch {
        closeAgentSocket(new Error("Agent 返回了无效的流式数据"));
        return;
      }
      if (message.type === "ready") {
        taskLoopSupported = message.taskLoop === true;
        ready = true;
        if (agentSocket === socket) rejectAgentSocketReady = undefined;
        resolve(socket);
        return;
      }
      if (message.type === "heartbeat" || message.type === "pong") {
        for (const pending of agentPendingRequests.values()) if (pending.kind === "run") pending.touch();
        return;
      }
      const requestID = message.requestID || "";
      const pending = agentPendingRequests.get(requestID);
      if (!pending) return;
      if (message.type === "task" && message.task) {
        pending.touch();
        pending.onTaskEvent?.(message.task);
      } else if (message.type === "delta" && message.delta) {
        pending.touch();
        pending.onDelta(message.delta);
      } else if (message.type === "done") {
        clearAgentPendingTimer(pending);
        agentPendingRequests.delete(requestID);
        pending.resolve(
          pending.kind === "run" ? message.run : pending.kind === "chat"
            ? message.response
            : {
                output: message.output || "",
                success: message.success === true,
                error: message.error,
              },
        );
      } else if (message.type === "error") {
        clearAgentPendingTimer(pending);
        agentPendingRequests.delete(requestID);
        pending.reject(Object.assign(new Error(message.message || "Agent 请求失败"), { code: message.code || "agent_error" }));
      }
    };
    socket.onerror = () => {
      if (!ready) reject(new Error("Agent WebSocket 连接失败"));
    };
    socket.onclose = () => {
      if (!ready) reject(new Error("Agent WebSocket 连接已断开"));
      if (agentSocket !== socket) return;
      agentSocket = undefined;
      agentSocketReady = undefined;
      agentSocketHostID = "";
      rejectAgentSocketReady = undefined;
      const error = new Error("Agent WebSocket 连接已断开");
      rejectAgentRequests(error);
    };
  });
  return agentSocketReady;
}

function maintainAgentSocket() {
  const hostID = props.host?.id;
  void ensureAgentSocket().catch((error) => {
    if (props.modelValue && connected.value && props.host?.id === hostID)
      ElMessage.error(error instanceof Error ? error.message : "Agent WebSocket 连接失败");
  });
}

function cancelAgentRequest(requestID: string) {
  const pending = agentPendingRequests.get(requestID);
  if (!pending) return;
  clearAgentPendingTimer(pending);
  agentPendingRequests.delete(requestID);
  if (agentSocket?.readyState === WebSocket.OPEN)
    agentSocket.send(JSON.stringify({ type: "cancel", requestID }));
  pending.reject(new DOMException("Agent 请求已取消", "AbortError"));
}

function rejectAgentRequests(error: unknown) {
  for (const pending of agentPendingRequests.values()) {
    clearAgentPendingTimer(pending);
    pending.reject(error);
  }
  agentPendingRequests.clear();
}

function closeAgentSocket(reason: unknown = new DOMException("Agent 请求已取消", "AbortError")) {
  rejectAgentRequests(reason);
  activeChatRequestID = "";
  activeCommandRequestIDs.clear();
  const socket = agentSocket;
  const rejectReady = rejectAgentSocketReady;
  taskLoopSupported = false;
  agentSocket = undefined;
  agentSocketReady = undefined;
  agentSocketHostID = "";
  rejectAgentSocketReady = undefined;
  rejectReady?.(reason);
  socket?.close();
}

function scheduleCommandFollowup() {
  if (
    commandFollowupTimer !== undefined ||
    executingIDs.value.size > 0 ||
    commandProposals.value.length > 0
  ) return;
  commandFollowupTimer = window.setTimeout(() => {
    commandFollowupTimer = undefined;
    if (executingIDs.value.size === 0 && commandProposals.value.length === 0)
      void requestAI();
  }, 250);
}

function clearCommandFollowupTimer() {
  if (commandFollowupTimer === undefined) return;
  window.clearTimeout(commandFollowupTimer);
  commandFollowupTimer = undefined;
}

function isExecuting(proposalID: string) {
  return executingIDs.value.has(proposalID);
}

function confirmApproval() {
  const proposal = approvalProposal.value;
  if (!proposal || !connected.value) return;
  if (serverTaskActive.value) { sendTaskApproval(proposal, true); return; }
  commandProposals.value = commandProposals.value.filter(
    (item) => item.id !== proposal.id,
  );
  persistCurrentConversation();
  void executeProposal(proposal);
}

function cancelProposal(proposal: AgentCommandProposal) {
  if (serverTaskActive.value) { sendTaskApproval(proposal, false); return; }
  commandProposals.value = commandProposals.value.filter(
    (item) => item.id !== proposal.id,
  );
  chatMessages.value.push({
    id: messageID(),
    role: "result",
    content: `已取消执行：\n\`\`\`sh\n${proposal.command}\n\`\`\``,
    success: false,
    reason: proposal.reason,
  });
  persistCurrentConversation();
}

function renderMarkdown(content: string) {
  const html = marked.parse(content, { gfm: true, breaks: true, async: false });
  return DOMPurify.sanitize(String(html));
}

function agentMessageByteLength(content: string) {
  return agentTextEncoder.encode(content).length;
}

function truncateAgentMessage(content: string) {
  const trimmed = content.trim();
  if (agentMessageByteLength(trimmed) <= maxAgentMessageBytes) return trimmed;
  const budget = maxAgentMessageBytes - agentMessageByteLength(agentTruncationMarker);
  const headBudget = Math.floor(budget * 0.75);
  const tailBudget = budget - headBudget;
  let head = "";
  let headBytes = 0;
  for (const character of trimmed) {
    const bytes = agentMessageByteLength(character);
    if (headBytes + bytes > headBudget) break;
    head += character;
    headBytes += bytes;
  }
  const characters = Array.from(trimmed);
  const tail: string[] = [];
  let tailBytes = 0;
  for (let index = characters.length - 1; index >= 0; index--) {
    const character = characters[index];
    const bytes = agentMessageByteLength(character);
    if (tailBytes + bytes > tailBudget) break;
    tail.unshift(character);
    tailBytes += bytes;
  }
  return head + agentTruncationMarker + tail.join("");
}

function normalizeAgentHistory(value: unknown): AgentHistoryMessage[] {
  if (!Array.isArray(value)) return [];
  const normalized: AgentHistoryMessage[] = [];
  for (const item of value) {
    if (!item || typeof item !== "object") continue;
    const role = String((item as { role?: unknown }).role || "").trim();
    const content = String((item as { content?: unknown }).content || "").trim();
    if ((role !== "user" && role !== "assistant") || !content) continue;
    const limited = truncateAgentMessage(content);
    if (normalized.at(-1)?.role === role) {
      normalized[normalized.length - 1].content = truncateAgentMessage(
        `${normalized[normalized.length - 1].content}\n\n${limited}`,
      );
    } else {
      normalized.push({ role, content: limited });
    }
  }
  while (normalized.length > maxAgentHistoryMessages) normalized.shift();
  while (normalized[0]?.role === "assistant") normalized.shift();
  return normalized;
}

function conversationStorageKey() {
  return props.host ? `velin-agent-conversations:${props.host.id}` : "";
}

function loadConversations() {
  conversations.value = [];
  const key = conversationStorageKey();
  if (key) {
    try {
      const parsed = JSON.parse(localStorage.getItem(key) || "[]");
      if (Array.isArray(parsed)) {
        conversations.value = parsed
          .filter((item) => item && typeof item.id === "string")
          .slice(0, 30)
          .map((item) => ({
            id: item.id,
            taskGoal: typeof item.taskGoal === "string" ? truncateAgentMessage(item.taskGoal) : "",
            taskState: typeof item.taskState === "string" ? item.taskState : "",
            taskMessage: typeof item.taskMessage === "string" ? item.taskMessage : "",
            title: String(item.title || "新会话").slice(0, 80),
            updatedAt: String(item.updatedAt || new Date().toISOString()),
            messages: Array.isArray(item.messages) ? item.messages.slice(-200) : [],
            history: normalizeAgentHistory(item.history),
            proposals: Array.isArray(item.proposals) ? item.proposals.slice(-20) : [],
          }));
      }
    } catch {}
  }
  const latest = conversations.value[0];
  if (latest) selectConversation(latest.id, false);
  else startConversation(false);
}

function startConversation(closeHistory = true) {
  if (chatting.value || executingIDs.value.size > 0) return;
  clearCommandFollowupTimer();
  cancelAgentChat();
  cancelAgentCommands();
  persistCurrentConversation();
  taskState.value = "";
  taskMessage.value = "";
  currentTaskGoal.value = "";
  const conversation: AgentConversation = {
    id: messageID(),
    title: "新会话",
    updatedAt: new Date().toISOString(),
    messages: [],
    history: [],
    proposals: [],
  };
  conversations.value.unshift(conversation);
  activeConversationID.value = conversation.id;
  chatMessages.value = [];
  chatHistory.value = [];
  commandProposals.value = [];
  expandedResultIDs.value = new Set();
  lastUsage.value = undefined;
  if (closeHistory) historyOpen.value = false;
  persistConversations();
  scheduleChatScroll(true);
}

function selectConversation(id: string, closeHistory = true) {
  if (chatting.value || executingIDs.value.size > 0) return;
  const conversation = conversations.value.find((item) => item.id === id);
  if (!conversation) return;
  clearCommandFollowupTimer();
  cancelAgentChat();
  cancelAgentCommands();
  if (activeConversationID.value !== id) persistCurrentConversation();
  activeConversationID.value = id;
  chatMessages.value = conversation.messages.map((item) => ({ ...item }));
  chatHistory.value = normalizeAgentHistory(conversation.history);
  const interrupted = ["running", "executing", "retrying", "awaiting_approval"].includes(conversation.taskState || "");
  currentTaskGoal.value = conversation.taskGoal || "";
  taskState.value = interrupted ? "interrupted" : conversation.taskState || "";
  taskMessage.value = interrupted ? "上次任务已中断。请先核查已执行的操作，再补充要求继续。" : conversation.taskMessage || "";
  commandProposals.value = interrupted ? [] : conversation.proposals.map((item) => ({ ...item }));
  expandedResultIDs.value = new Set();
  lastUsage.value = undefined;
  if (closeHistory) historyOpen.value = false;
  scheduleChatScroll(true);
}

async function deleteConversation(id: string) {
  const conversation = conversations.value.find((item) => item.id === id);
  if (!conversation) return;
  try {
    await ElMessageBox.confirm(
      `确定删除会话“${conversation.title}”？删除后无法恢复。`,
      "删除历史会话",
      {
        type: "warning",
        confirmButtonText: "删除",
        cancelButtonText: "取消",
        modalClass: "agent-delete-confirm-overlay",
      },
    );
  } catch {
    return;
  }
  const wasActive = activeConversationID.value === id;
  conversations.value = conversations.value.filter((item) => item.id !== id);
  if (wasActive) {
    const next = conversations.value[0];
    if (next) selectConversation(next.id, false);
    else startConversation(false);
  }
  persistConversations();
}

function persistCurrentConversation(firstMessage = "") {
  const conversation = conversations.value.find(
    (item) => item.id === activeConversationID.value,
  );
  if (!conversation) return;
  conversation.messages = chatMessages.value.slice(-200).map((item) => ({ ...item }));
  conversation.history = normalizeAgentHistory(chatHistory.value);
  conversation.taskGoal = currentTaskGoal.value;
  conversation.taskState = taskState.value;
  conversation.taskMessage = taskMessage.value;
  conversation.proposals = serverTaskActive.value ? [] : commandProposals.value.slice(-20).map((item) => ({ ...item }));
  if (firstMessage && conversation.title === "新会话")
    conversation.title = firstMessage.replace(/\s+/g, " ").slice(0, 80);
  conversation.updatedAt = new Date().toISOString();
  conversations.value.sort((a, b) => b.updatedAt.localeCompare(a.updatedAt));
  persistConversations();
}

function persistConversations() {
  const key = conversationStorageKey();
  if (!key) return;
  try {
    localStorage.setItem(key, JSON.stringify(conversations.value.slice(0, 30)));
  } catch {}
}

function handleChatKeydown(event: KeyboardEvent) {
  if (event.key === "Enter" && !event.shiftKey) {
    event.preventDefault();
    void sendChat();
  }
}

function handleChatScroll() {
  const element = chatLog.value;
  if (!element) return;
  followChatOutput =
    element.scrollHeight - element.scrollTop - element.clientHeight < 72;
}

function scheduleChatScroll(force = false) {
  if (force) followChatOutput = true;
  if (!followChatOutput) return;
  if (chatScrollFrame !== undefined) cancelAnimationFrame(chatScrollFrame);
  nextTick(() => {
    chatScrollFrame = requestAnimationFrame(() => {
      chatScrollFrame = undefined;
      const element = chatLog.value;
      if (element && followChatOutput)
        element.scrollTop = Math.max(0, element.scrollHeight - element.clientHeight);
    });
  });
}

function messageID() {
  return globalThis.crypto?.randomUUID?.() || `${Date.now()}-${Math.random()}`;
}

function formatTokenCount(value = 0) {
  if (value >= 1_000_000) return `${(value / 1_000_000).toFixed(1)}M`;
  if (value >= 1024) return `${Math.round(value / 1024)}K`;
  return String(value);
}

function isResultExpanded(messageID: string) {
  return expandedResultIDs.value.has(messageID);
}

function toggleResult(messageID: string) {
  const next = new Set(expandedResultIDs.value);
  if (next.has(messageID)) next.delete(messageID);
  else next.add(messageID);
  expandedResultIDs.value = next;
}

function resultCommand(content: string) {
  const firstLine = content.split(/\r?\n/, 1)[0]?.trim() || "SSH 命令结果";
  return firstLine.startsWith("$ ") ? firstLine.slice(2) : firstLine;
}

</script>

<template>
  <Teleport to="body">
    <div v-if="modelValue" v-show="!suspended" class="agent-floating-layer">
      <section
        class="agent-window"
        :class="{ 'is-narrow': narrowWindow }"
        role="dialog"
        aria-modal="false"
        :aria-label="`后台 Agent${host ? ` · ${host.name}` : ''}`"
        :style="windowStyle"
        @pointerdown.stop
      >
        <header class="agent-window-header" @pointerdown="startDrag">
          <span class="agent-window-title">
            <Bot :size="16" />后台 Agent<span v-if="host"> · {{ host.name }}</span>
            <i
              class="agent-header-status"
              :class="status?.state || 'disconnected'"
              :title="statusLabel"
              :aria-label="statusLabel"
            ></i>
          </span>
          <div class="agent-window-header-actions">
            <el-button
              text
              :icon="HistoryIcon"
              :type="historyOpen ? 'primary' : undefined"
              title="历史会话"
              aria-label="历史会话"
              @pointerdown.stop
              @click="historyOpen = !historyOpen"
            />
            <el-button
              text
              :icon="Plus"
              title="新建会话"
              aria-label="新建会话"
              @pointerdown.stop
              @click="startConversation()"
            />
            <el-button
              v-if="!connected"
              text
              :icon="PlugZap"
              :loading="busy === 'connect'"
              :disabled="Boolean(busy) || !hostHasSavedAuth(host)"
              title="连接 Agent"
              aria-label="连接 Agent"
              @pointerdown.stop
              @click="connect"
            />
            <el-button
              v-else
              text
              :icon="Unplug"
              :loading="busy === 'disconnect'"
              :disabled="Boolean(busy)"
              title="断开 Agent"
              aria-label="断开 Agent"
              @pointerdown.stop
              @click="disconnect"
            />
            <button
              class="agent-window-close"
              type="button"
              title="关闭 Agent"
              aria-label="关闭 Agent"
              @pointerdown.stop
              @click="emit('update:modelValue', false)"
            >
              <X :size="16" />
            </button>
          </div>
        </header>
        <div
          ref="chatLog"
          class="agent-window-body"
          @scroll="handleChatScroll"
        >
    <el-alert
      v-if="status?.lastError"
      class="agent-error"
      type="error"
      :closable="false"
      :title="status.lastError"
    />

          <el-alert
            v-if="status && !aiReady"
            type="warning"
            :closable="false"
            title="AI 模型服务尚未配置"
          />
          <div class="agent-chat-log">
            <div v-if="!chatMessages.length && !chatting" class="agent-empty agent-chat-empty">
              <Bot :size="30" />
              <span>{{ connected ? "开始一个任务" : "请先连接主机" }}</span>
            </div>
            <article
              v-for="message in chatMessages"
              :key="message.id"
              class="agent-chat-message"
              :class="[message.role, { failed: message.success === false }]"
            >
              <span class="agent-message-avatar" aria-hidden="true">
                <CircleUserRound v-if="message.role === 'user'" :size="17" />
                <SquareTerminal v-else-if="message.role === 'result'" :size="17" />
                <Bot v-else :size="17" />
              </span>
              <div class="agent-message-body">
                <span class="agent-message-author">{{ message.role === "user" ? "你" : message.role === "assistant" ? "Agent" : "SSH" }}</span>
                <template v-if="message.role === 'result'">
                  <button
                    type="button"
                    class="agent-result-summary"
                    :aria-expanded="isResultExpanded(message.id)"
                    @click="toggleResult(message.id)"
                  >
                    <ChevronRight
                      :size="15"
                      :class="{ expanded: isResultExpanded(message.id) }"
                    />
                    <span class="agent-result-summary-copy">
                      <span class="agent-result-purpose">{{ message.reason || "命令说明未提供" }}</span>
                      <span class="agent-result-command">$ {{ resultCommand(message.content) }}</span>
                    </span>
                    <small>{{ message.success === undefined ? "执行中" : message.success ? "已完成" : "失败" }}</small>
                  </button>
                  <pre
                    v-if="isResultExpanded(message.id)"
                    class="agent-result-output"
                  >{{ message.content }}</pre>
                </template>
                <div v-else class="agent-markdown" v-html="renderMarkdown(message.content)"></div>
              </div>
            </article>
            <div v-if="chatting && taskState !== 'awaiting_approval'" class="agent-thinking"><i></i><i></i><i></i></div>
          </div>
          <div class="agent-composer-dock">
            <div v-if="taskState" class="agent-task-status" role="status" :data-state="taskState">
              <span :title="taskMessage">{{ taskStateLabel }}<template v-if="taskMessage"> · {{ taskMessage }}</template></span>
              <el-button v-if="serverTaskActive" text size="small" aria-label="停止任务" @click="stopServerTask">停止</el-button>
            </div>
            <section
              v-if="approvalProposal"
              class="agent-command-approval"
              role="region"
              aria-labelledby="agent-command-approval-title"
              aria-live="polite"
            >
              <div class="agent-command-approval-header">
                <ShieldAlert :size="16" />
                <strong id="agent-command-approval-title">需要确认执行</strong>
                <span v-if="commandProposals.length > 1" class="agent-command-approval-count">
                  待确认 {{ commandProposals.length }} 条
                </span>
              </div>
              <div class="agent-command-approval-reason">
                {{ approvalProposal.reason || "请检查命令内容后决定是否执行" }}
              </div>
              <pre class="agent-command-approval-command">{{ approvalProposal.command }}</pre>
              <div class="agent-command-approval-actions">
                <button
                  type="button"
                  class="agent-command-approval-cancel"
                  @click="cancelProposal(approvalProposal)"
                >取消</button>
                <button
                  type="button"
                  class="agent-command-approval-confirm"
                  :disabled="!connected"
                  @click="confirmApproval"
                >
                  <Play :size="14" />确认执行
                </button>
              </div>
            </section>
            <div v-if="quotedSelection" class="agent-quote-bar">
              <div class="agent-quote-body">
                <span class="agent-quote-title">引用终端选中内容（{{ quotedLineCount }} 行）</span>
                <pre class="agent-quote-preview">{{ quotedSelection }}</pre>
              </div>
              <button
                type="button"
                class="agent-quote-clear"
                title="移除引用"
                aria-label="移除引用"
                @click="quotedSelection = ''"
              >
                <X :size="13" />
              </button>
            </div>
            <div class="agent-chat-input">
              <el-input
                ref="chatInputRef"
                v-model="chatInput"
                type="textarea"
                :autosize="{ minRows: 2, maxRows: 5 }"
                resize="none"
                :placeholder="quotedSelection ? '输入关于上述引用内容的问题或任务…' : '输入要在主机上完成的任务'"
                :disabled="!connected || !aiReady || chatting"
                @keydown="handleChatKeydown"
              />
              <el-button
                type="primary"
                :icon="SendHorizontal"
                :loading="chatting"
                :disabled="(!chatInput.trim() && !quotedSelection.trim()) || !connected || !aiReady"
                title="发送"
                aria-label="发送"
                @click="sendChat"
              />
            <div class="agent-ai-controls">
              <span class="agent-context-size" :title="modelsError || contextSummary">
                {{ contextSummary }}
              </span>
              <div
                class="agent-ai-control agent-permission-control"
                :class="`is-${permissionLevel}`"
                :title="selectedPermission.description"
              >
                <ShieldCheck :size="13" aria-hidden="true" />
                <el-select
                  v-model="permissionLevel"
                  size="small"
                  popper-class="agent-select-popper agent-permission-select-popper"
                  :disabled="chatting"
                  aria-label="命令权限等级"
                >
                  <el-option
                    v-for="option in permissionOptions"
                    :key="option.value"
                    :label="option.label"
                    :value="option.value"
                  >
                    <span class="agent-permission-option">
                      <span>{{ option.label }}</span>
                      <small>{{ option.description }}</small>
                    </span>
                  </el-option>
                </el-select>
              </div>
              <div class="agent-ai-control agent-model-control">
                <el-select
                  v-model="selectedModel"
                  size="small"
                  filterable
                  popper-class="agent-select-popper"
                  :loading="modelsLoading"
                  :disabled="!modelOptions.length || chatting"
                  placeholder="选择模型"
                  no-data-text="暂无可用模型"
                  aria-label="选择模型"
                >
                  <el-option
                    v-for="model in modelOptions"
                    :key="model.id"
                    :label="model.id"
                    :value="model.id"
                  >
                    <span class="agent-model-option">
                      <span>{{ model.id }}</span>
                      <small v-if="model.contextWindow">{{ formatTokenCount(model.contextWindow) }}</small>
                    </span>
                  </el-option>
                </el-select>
              </div>
              <div class="agent-ai-control agent-reasoning-control">
                <el-select
                  v-model="reasoningEffort"
                  size="small"
                  popper-class="agent-select-popper"
                  :disabled="chatting"
                  placeholder="默认"
                  aria-label="选择推理强度"
                >
                  <el-option label="默认" value="" />
                  <el-option label="低" value="low" />
                  <el-option label="中" value="medium" />
                  <el-option label="高" value="high" />
                </el-select>
              </div>
              <el-button
                class="agent-model-refresh"
                text
                :icon="RefreshCw"
                :loading="modelsLoading"
                :disabled="chatting"
                title="同步可用模型"
                aria-label="同步可用模型"
                @click="loadAgentModels"
              />
              <small
                v-if="modelSyncLabel"
                class="agent-model-sync-status"
                :title="modelsError"
              >{{ modelSyncLabel }}</small>
            </div>
            </div>
          </div>
        </div>
        <div
          v-if="historyOpen"
          class="agent-history-modal"
          @click="historyOpen = false"
        >
          <section
            class="agent-history-modal-card"
            role="dialog"
            aria-modal="true"
            aria-label="历史会话"
            @click.stop
          >
            <header class="agent-history-modal-header">
              <div>
                <strong>历史会话</strong>
                <small>{{ host?.name || "当前主机" }}</small>
              </div>
              <button
                type="button"
                class="agent-window-close"
                title="关闭历史会话"
                aria-label="关闭历史会话"
                @click="historyOpen = false"
              >
                <X :size="16" />
              </button>
            </header>
            <div class="agent-history-list">
              <div
                v-for="conversation in conversations"
                :key="conversation.id"
                class="agent-history-entry"
              >
                <button
                  type="button"
                  class="agent-history-item"
                  :class="{ active: conversation.id === activeConversationID }"
                  @click="selectConversation(conversation.id)"
                >
                  <strong>{{ conversation.title }}</strong>
                  <small>{{ new Date(conversation.updatedAt).toLocaleString() }}</small>
                </button>
                <button
                  type="button"
                  class="agent-history-delete"
                  title="删除会话"
                  aria-label="删除会话"
                  @click="deleteConversation(conversation.id)"
                >
                  <Trash2 :size="15" />
                </button>
              </div>
              <div v-if="!conversations.length" class="agent-history-empty">暂无历史会话</div>
            </div>
          </section>
        </div>
        <span class="agent-resize-handle agent-resize-n" @pointerdown.stop="startResize($event, 'n')"></span>
        <span class="agent-resize-handle agent-resize-ne" @pointerdown.stop="startResize($event, 'ne')"></span>
        <span class="agent-resize-handle agent-resize-e" @pointerdown.stop="startResize($event, 'e')"></span>
        <span class="agent-resize-handle agent-resize-se" @pointerdown.stop="startResize($event, 'se')"></span>
        <span class="agent-resize-handle agent-resize-s" @pointerdown.stop="startResize($event, 's')"></span>
        <span class="agent-resize-handle agent-resize-sw" @pointerdown.stop="startResize($event, 'sw')"></span>
        <span class="agent-resize-handle agent-resize-w" @pointerdown.stop="startResize($event, 'w')"></span>
        <span class="agent-resize-handle agent-resize-nw" @pointerdown.stop="startResize($event, 'nw')"></span>
      </section>
    </div>
  </Teleport>
</template>

<style scoped>
.agent-task-status { display: flex; align-items: center; gap: 8px; padding: 4px 8px; color: var(--text-muted); font-size: 12px; }
.agent-task-status > span { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.agent-task-status[data-state="failed"], .agent-task-status[data-state="needs_check"], .agent-task-status[data-state="interrupted"] { color: var(--el-color-danger); }

:global(.agent-delete-confirm-overlay) {
  z-index: 6000 !important;
}

:global(.agent-select-popper) {
  z-index: 5000 !important;
}

.agent-floating-layer {
  position: fixed;
  inset: 0;
  z-index: 3200;
  pointer-events: none;
}
.agent-window {
  position: fixed;
  display: flex;
  flex-direction: column;
  min-width: min(320px, calc(100vw - 24px));
  min-height: min(420px, calc(100vh - 24px));
  max-width: calc(100vw - 24px);
  max-height: calc(100vh - 24px);
  overflow: hidden;
  pointer-events: auto;
  border: 1px solid color-mix(in srgb, var(--line-strong, #4b5568) 88%, transparent);
  border-radius: 10px;
  background: var(--surface, #181b22);
  box-shadow: 0 24px 80px #05070bc7, 0 0 0 1px #ffffff05;
}
.agent-window-header {
  height: 44px;
  flex: 0 0 44px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 10px 0 15px;
  border-bottom: 1px solid var(--line, #303641);
  background: var(--sidebar-header-bg, #1b1f27);
  color: var(--text, #e3e7ee);
  cursor: move;
  user-select: none;
}
.agent-window-title {
  display: inline-flex;
  align-items: center;
  min-width: 0;
  gap: 8px;
  overflow: hidden;
  color: var(--text-soft, #bbc3d1);
  font-size: 13px;
  font-weight: 620;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.agent-window-title svg {
  flex: 0 0 auto;
  color: var(--accent-strong, #9bb7ff);
}
.agent-header-status {
  width: 7px;
  height: 7px;
  flex: 0 0 7px;
  margin-left: 2px;
  border-radius: 50%;
  background: #8a9490;
  box-shadow: 0 0 0 2px #8a949022;
}
.agent-header-status.connected { background: #5b8cff; box-shadow: 0 0 0 3px #5b8cff22; }
.agent-header-status.connecting { background: #d6a84d; box-shadow: 0 0 0 3px #d6a84d22; }
.agent-header-status.error { background: #df6a6a; box-shadow: 0 0 0 3px #df6a6a22; }
.agent-window-header-actions {
  display: flex;
  align-items: center;
  gap: 3px;
  flex: 0 0 auto;
}
.agent-window-header-actions :deep(.el-button) {
  width: 28px;
  height: 28px;
  min-height: 28px;
  margin: 0;
  padding: 0;
  color: var(--muted, #86938d);
}
.agent-window-header-actions :deep(.el-button:hover) {
  color: var(--accent-strong, #9bb7ff);
  background: var(--accent-surface, #5b8cff14);
}
.agent-window-close {
  width: 28px;
  height: 28px;
  flex: 0 0 28px;
  display: grid;
  place-items: center;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--muted, #86938d);
  cursor: pointer;
  font-size: 22px;
  line-height: 1;
}
.agent-window-close:hover {
  background: #3b2928;
  color: #f29a93;
}
.agent-window-body {
  display: flex;
  flex-direction: column;
  min-height: 0;
  flex: 1 1 auto;
  position: relative;
  overflow-x: hidden;
  overflow-y: auto;
  overscroll-behavior: contain;
  scrollbar-gutter: stable;
  padding: 16px 18px 18px;
}
.agent-resize-handle {
  position: absolute;
  z-index: 3;
  display: block;
}
.agent-resize-n,
.agent-resize-s {
  left: 10px;
  right: 10px;
  height: 7px;
}
.agent-resize-n { top: -3px; cursor: ns-resize; }
.agent-resize-s { bottom: -3px; cursor: ns-resize; }
.agent-resize-e,
.agent-resize-w {
  top: 10px;
  bottom: 10px;
  width: 7px;
}
.agent-resize-e { right: -3px; cursor: ew-resize; }
.agent-resize-w { left: -3px; cursor: ew-resize; }
.agent-resize-ne,
.agent-resize-se,
.agent-resize-sw,
.agent-resize-nw {
  width: 12px;
  height: 12px;
}
.agent-resize-ne { top: -4px; right: -4px; cursor: nesw-resize; }
.agent-resize-se { right: -4px; bottom: -4px; cursor: nwse-resize; }
.agent-resize-sw { bottom: -4px; left: -4px; cursor: nesw-resize; }
.agent-resize-nw { top: -4px; left: -4px; cursor: nwse-resize; }
.agent-error { flex: 0 0 auto; margin-top: 12px; }
.agent-ai-controls {
  display: flex;
  align-items: center;
  gap: 6px;
  min-height: 30px;
  flex: 0 0 auto;
  margin: 0;
  padding: 0;
  background: transparent;
}
.agent-ai-control {
  display: inline-flex;
  align-items: center;
  min-width: 0;
}
.agent-permission-control {
  flex: 0 0 auto;
  gap: 4px;
}
.agent-permission-control > svg {
  flex: 0 0 auto;
  color: var(--text-muted);
}
.agent-permission-control.is-always > svg { color: var(--accent, #5b8cff); }
.agent-permission-control.is-dangerous > svg { color: var(--warning, #dfb864); }
.agent-permission-control.is-all > svg { color: var(--danger, #df6a6a); }
.agent-permission-control :deep(.el-select) { width: 90px; }
.agent-model-control { flex: 0 1 auto; }
.agent-reasoning-control { flex: 0 0 auto; }
.agent-ai-controls :deep(.el-select) { min-width: 0; }
.agent-model-control :deep(.el-select) { width: min(230px, calc(var(--aw) * 0.3)); }
.agent-reasoning-control :deep(.el-select) { width: 72px; }
.agent-ai-controls :deep(.el-select__wrapper) {
  min-height: 28px;
  height: 28px;
  padding: 0 7px;
  border-radius: 4px !important;
  border-color: transparent !important;
  background: color-mix(in srgb, var(--surface-3, #2b303a) 76%, #151619) !important;
  box-shadow: none !important;
  font-size: 11px;
}
.agent-ai-controls :deep(.el-select__wrapper:hover),
.agent-ai-controls :deep(.el-select__wrapper.is-focused) {
  border-color: color-mix(in srgb, var(--line-strong, #4b5568) 76%, transparent) !important;
  background: var(--surface-3, #2b303a) !important;
  box-shadow: none !important;
}
.agent-model-option {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  width: 100%;
}
.agent-permission-option {
  display: grid;
  gap: 2px;
  padding: 2px 0;
}
.agent-permission-option span { font-size: 12px; }
.agent-permission-option small {
  color: var(--text-muted);
  font-size: 10px;
}
.agent-model-option span {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.agent-model-option small {
  flex: 0 0 auto;
  color: var(--text-muted);
  font-size: 10px;
}
.agent-model-refresh {
  width: 30px;
  height: 30px;
  flex: 0 0 30px;
  margin: 0;
  padding: 0;
}
.agent-model-sync-status {
  flex: 0 0 auto;
  max-width: 72px;
  overflow: hidden;
  color: var(--warning, #dfb864);
  font-size: 10px;
  line-height: 28px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.agent-context-size {
  flex: 0 1 auto;
  max-width: 210px;
  margin-right: auto;
  overflow: hidden;
  color: var(--text-soft);
  font-size: 10px;
  line-height: 28px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.agent-history-modal {
  position: absolute;
  inset: 44px 0 0;
  z-index: 10;
  display: grid;
  place-items: center;
  padding: 20px;
  background: #05070bb8;
}
.agent-history-modal-card {
  display: flex;
  flex-direction: column;
  width: min(520px, 100%);
  max-height: min(calc(var(--ah) * 0.7), 560px);
  overflow: hidden;
  border: 1px solid var(--line-strong);
  border-radius: 10px;
  background: var(--surface);
  box-shadow: 0 24px 70px #05070bc7;
}
.agent-history-modal-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  min-height: 52px;
  padding: 6px 10px 6px 16px;
  border-bottom: 1px solid var(--line);
  color: var(--text);
}
.agent-history-modal-header > div {
  display: grid;
  gap: 2px;
}
.agent-history-modal-header strong {
  font-size: 14px;
}
.agent-history-modal-header small {
  color: var(--text-muted);
  font-size: 10px;
}
.agent-history-list {
  display: grid;
  gap: 4px;
  min-height: 0;
  padding: 10px;
  overflow: auto;
}
.agent-history-entry {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 34px;
  gap: 4px;
  min-width: 0;
}
.agent-history-item {
  display: grid;
  gap: 3px;
  min-width: 0;
  padding: 9px 10px;
  border: 1px solid transparent;
  border-radius: 5px;
  background: transparent;
  color: var(--text-primary);
  cursor: pointer;
  text-align: left;
}
.agent-history-item:hover,
.agent-history-item.active {
  border-color: var(--accent-border);
  background: var(--accent-surface);
}
.agent-history-item strong {
  overflow: hidden;
  font-size: 12px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.agent-history-item small,
.agent-history-empty { color: var(--text-muted); font-size: 11px; }
.agent-history-empty { padding: 12px; text-align: center; }
.agent-history-delete {
  display: grid;
  place-items: center;
  min-width: 0;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 5px;
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
}
.agent-history-delete:hover,
.agent-history-delete:focus-visible {
  border-color: #df6a6a66;
  background: #3b2928;
  color: #f29a93;
}
.agent-window-body > .el-alert {
  box-sizing: border-box;
  flex: 0 0 auto;
  margin: 10px 10px 0;
  width: calc(100% - 20px);
}
.agent-chat-log {
  display: flex;
  flex-direction: column;
  gap: 20px;
  min-height: 0;
  flex: 0 0 auto;
  padding: 20px 16px 28px;
  overflow: visible;
}
.agent-chat-message {
  display: flex;
  align-items: flex-start;
  gap: 10px;
  width: 100%;
  align-self: flex-start;
}
.agent-chat-message.user { flex-direction: row-reverse; }
.agent-message-avatar {
  display: grid;
  place-items: center;
  width: 32px;
  height: 32px;
  flex: 0 0 32px;
  border: 1px solid var(--border-subtle);
  border-radius: 50%;
  background: var(--surface, #181b22);
  color: var(--text-soft);
}
.agent-chat-message.user .agent-message-avatar {
  border-color: color-mix(in srgb, var(--el-color-primary) 38%, var(--border-subtle));
  color: var(--el-color-primary);
}
.agent-chat-message.result .agent-message-avatar { color: #d6a84d; }
.agent-message-body {
  display: grid;
  gap: 6px;
  min-width: 0;
  max-width: min(78%, 680px);
}
.agent-chat-message.user .agent-message-body { justify-items: end; }
.agent-chat-message.result .agent-message-body {
  width: min(78%, 680px);
  max-width: min(78%, 680px);
}
.agent-result-summary {
  display: flex;
  align-items: flex-start;
  gap: 7px;
  width: 100%;
  min-height: 48px;
  padding: 7px 10px;
  border: 1px solid var(--border-subtle);
  border-radius: 6px;
  background: var(--surface-soft, #22262f);
  color: var(--text-soft);
  cursor: pointer;
  font: inherit;
  text-align: left;
}
.agent-result-summary:hover,
.agent-result-summary:focus-visible {
  border-color: var(--accent-border);
  background: var(--accent-surface);
}
.agent-result-summary svg {
  flex: 0 0 auto;
  margin-top: 2px;
  color: var(--accent-strong);
  transition: transform 0.16s ease;
}
.agent-result-summary svg.expanded {
  transform: rotate(90deg);
}
.agent-result-summary-copy {
  display: grid;
  min-width: 0;
  flex: 1 1 auto;
  gap: 2px;
}
.agent-result-purpose {
  min-width: 0;
  overflow: hidden;
  color: var(--text-soft);
  font-size: 11px;
  font-weight: 600;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.agent-result-command {
  min-width: 0;
  flex: 1 1 auto;
  overflow: hidden;
  color: var(--muted);
  font-family: var(--font-mono, monospace);
  font-size: 11px;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.agent-result-summary small {
  flex: 0 0 auto;
  align-self: center;
  color: var(--text-muted);
  font-size: 10px;
}
.agent-message-author {
  color: var(--text-muted);
  padding: 0 2px;
  font-size: 11px;
  font-weight: 600;
}
.agent-chat-message pre {
  width: 100%;
  box-sizing: border-box;
  margin: 0;
  padding: 11px 13px;
  color: var(--text-primary);
  border: 1px solid var(--border-subtle);
  border-radius: 4px 9px 9px 9px;
  background: var(--surface-soft, #22262f);
  font-family: inherit;
  font-size: 13px;
  line-height: 1.55;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.agent-markdown {
  padding: 11px 13px;
  color: var(--text-primary);
  border: 1px solid var(--border-subtle);
  border-radius: 4px 9px 9px 9px;
  background: var(--surface-soft, #22262f);
  font-size: 13px;
  line-height: 1.55;
  overflow-wrap: anywhere;
}
.agent-chat-message.user .agent-markdown {
  border-radius: 9px 4px 9px 9px;
  border-color: color-mix(in srgb, var(--el-color-primary) 34%, var(--border-subtle));
  background: color-mix(in srgb, var(--el-color-primary) 10%, var(--surface-soft));
}
.agent-markdown :deep(:first-child) { margin-top: 0; }
.agent-markdown :deep(:last-child) { margin-bottom: 0; }
.agent-markdown :deep(p) { margin: 0 0 8px; }
.agent-markdown :deep(ul),
.agent-markdown :deep(ol) { margin: 5px 0 8px; padding-left: 21px; }
.agent-markdown :deep(blockquote) {
  margin: 7px 0;
  padding-left: 10px;
  border-left: 3px solid var(--accent-border);
  color: var(--text-soft);
}
.agent-markdown :deep(code) {
  padding: 1px 4px;
  border-radius: 3px;
  background: var(--surface-deep, #0d1210);
  font-family: var(--font-mono, monospace);
  font-size: 12px;
}
.agent-markdown :deep(pre) {
  margin: 8px 0;
  padding: 9px;
  overflow: auto;
  border-radius: 4px;
  background: var(--surface-deep, #0d1210);
}
.agent-markdown :deep(pre code) { padding: 0; background: transparent; }
.agent-markdown :deep(a) { color: var(--accent-strong); }
.agent-chat-message.user pre {
  border-color: color-mix(in srgb, var(--el-color-primary) 34%, var(--border-subtle));
  background: color-mix(in srgb, var(--el-color-primary) 10%, var(--surface-soft));
}
.agent-result-output {
  max-height: min(320px, calc(var(--ah) * 0.42));
  overflow: auto;
  font-family: "JetBrains Mono", "Cascadia Mono", Menlo, Consolas, monospace;
  font-size: 12px;
  white-space: pre;
  overflow-wrap: normal;
  word-break: normal;
}
.agent-chat-message.result.failed pre { border-color: color-mix(in srgb, #df6a6a 55%, var(--border-subtle)); }
.agent-composer-dock {
  position: sticky;
  bottom: 10px;
  z-index: 4;
  flex: 0 0 auto;
  align-self: center;
  box-sizing: border-box;
  width: min(920px, 100%);
  margin: auto 0 2px;
  padding: 8px 10px 10px;
  border: 0;
  border-radius: 8px;
  background: transparent;
  box-shadow: none;
}
.agent-command-approval {
  position: absolute;
  right: 10px;
  bottom: calc(100% + 2px);
  left: 10px;
  z-index: 8;
  display: grid;
  grid-template-columns: minmax(0, 1fr) auto;
  align-items: center;
  gap: 7px 12px;
  max-height: min(240px, calc(var(--ah) - 180px));
  box-sizing: border-box;
  padding: 10px 12px;
  overflow: auto;
  color: var(--text);
  border: 1px solid color-mix(in srgb, var(--icon-warm, #9b8768) 46%, var(--line-strong));
  border-radius: 9px;
  background: var(--surface, #181b22);
  box-shadow: 0 8px 28px #05070b40;
}
.agent-command-approval-header {
  grid-column: 1;
  grid-row: 1;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  min-width: 0;
  gap: 6px;
}
.agent-command-approval-header svg { flex: 0 0 auto; }
.agent-command-approval-header strong { font-size: 12px; }
.agent-command-approval-count {
  color: var(--muted);
  font-size: 11px;
  white-space: nowrap;
}
.agent-command-approval-reason {
  grid-column: 1 / -1;
  grid-row: 2;
  color: var(--text-soft);
  font-size: 12px;
  line-height: 1.5;
  overflow-wrap: anywhere;
}
.agent-command-approval-command {
  grid-column: 1 / -1;
  grid-row: 3;
  min-width: 0;
  max-height: min(100px, calc(var(--ah) * 0.18));
  margin: 0;
  padding: 7px 9px;
  overflow: auto;
  color: var(--text);
  border: 1px solid var(--line);
  border-radius: 5px;
  background: var(--field-bg, #0e1117);
  font: 12px/1.5 "JetBrains Mono", "Cascadia Mono", Menlo, Consolas, monospace;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}
.agent-command-approval-actions {
  grid-column: 2;
  grid-row: 1;
  display: flex;
  justify-content: flex-end;
  gap: 6px;
}
.agent-command-approval-actions button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-height: 28px;
  gap: 5px;
  padding: 0 10px;
  border-radius: 5px;
  font: inherit;
  font-size: 12px;
  white-space: nowrap;
  cursor: pointer;
}
.agent-command-approval-cancel {
  border: 1px solid var(--line-strong);
  background: transparent;
  color: var(--text-soft);
}
.agent-command-approval-confirm {
  border: 1px solid var(--accent);
  background: var(--accent);
  color: var(--accent-contrast);
}
.agent-command-approval-confirm :deep(svg) { color: inherit !important; }
.agent-command-approval-confirm:focus-visible,
.agent-command-approval-cancel:focus-visible {
  outline: 2px solid var(--accent);
  outline-offset: 2px;
}
.agent-command-approval-confirm:disabled {
  cursor: not-allowed;
  opacity: .55;
}
.agent-quote-bar {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  margin-bottom: 6px;
  padding: 6px 8px 6px 10px;
  border: 1px solid color-mix(in srgb, var(--line-strong, #4b5568) 70%, transparent);
  border-left: 3px solid var(--accent, #5b8cff);
  border-radius: 8px;
  background: color-mix(in srgb, var(--surface-2, #22262f) 80%, #0d0e10);
}
.agent-quote-body {
  flex: 1 1 auto;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.agent-quote-title {
  font-size: 11px;
  font-weight: 500;
  color: var(--text-muted, #9aa5b1);
}
.agent-quote-preview {
  margin: 0;
  font: 11px/1.35 var(--font-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
  color: var(--text);
  white-space: pre-wrap;
  word-break: break-all;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
.agent-quote-clear {
  flex: none;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--text-muted, #9aa5b1);
  cursor: pointer;
}
.agent-quote-clear:hover {
  background: rgba(255, 255, 255, 0.08);
  color: var(--text);
}
.agent-chat-input {
  position: relative;
  display: grid;
  grid-template-columns: minmax(0, 1fr) 42px;
  grid-template-rows: minmax(44px, auto) 30px;
  align-items: end;
  gap: 0 6px;
  min-height: 82px;
  padding: 8px 9px 7px 11px;
  border: 1px solid color-mix(in srgb, var(--line-strong, #4b5568) 86%, transparent);
  border-radius: 13px;
  background: color-mix(in srgb, var(--surface-2, #22262f) 88%, #0d0e10);
  box-shadow: 0 8px 24px #05070b36, inset 0 1px 0 #ffffff08;
  transition: border-color 0.16s ease, box-shadow 0.16s ease;
}
.agent-chat-input:focus-within {
  border-color: color-mix(in srgb, var(--accent, #5b8cff) 72%, var(--line-strong, #4b5568));
  box-shadow: 0 8px 24px #05070b36, 0 0 0 2px color-mix(in srgb, var(--accent, #5b8cff) 16%, transparent);
}
.agent-chat-input > :deep(.el-textarea) {
  grid-column: 1 / -1;
  grid-row: 1;
  width: 100%;
  align-self: stretch;
}
.agent-chat-input :deep(.el-textarea__inner) {
  min-height: 42px !important;
  max-height: 140px;
  padding: 8px 2px 6px;
  border: 0 !important;
  border-radius: 6px;
  background: transparent !important;
  box-shadow: none !important;
  line-height: 1.45;
}
.agent-chat-input > .el-button {
  grid-column: 2;
  grid-row: 2;
  width: 34px;
  height: 34px;
  align-self: end;
  justify-self: end;
  margin: 0;
  padding: 0;
  border-radius: 50%;
  z-index: 1;
}
.agent-chat-input > .agent-ai-controls {
  grid-column: 1 / -1;
  grid-row: 2;
  min-width: 0;
  padding-right: 48px;
}
.agent-thinking {
  display: flex;
  align-items: center;
  gap: 4px;
  min-height: 30px;
  padding-left: 40px;
}
.agent-thinking i {
  width: 5px;
  height: 5px;
  border-radius: 50%;
  background: var(--text-muted);
  animation: agent-thinking 1s ease-in-out infinite;
}
.agent-thinking i:nth-child(2) { animation-delay: 0.15s; }
.agent-thinking i:nth-child(3) { animation-delay: 0.3s; }
@keyframes agent-thinking { 50% { opacity: 0.25; transform: translateY(-2px); } }
.agent-empty { display: grid; place-items: center; gap: 8px; min-height: 170px; color: var(--text-muted); }
.agent-chat-empty { flex: 1 1 auto; }
/* window-size driven (was @media on the viewport) */
.agent-window.is-narrow .agent-window-body { padding: 12px 12px 18px; }
.agent-window.is-narrow .agent-message-body { max-width: 84%; }
.agent-window.is-narrow .agent-chat-message.result .agent-message-body {
    width: calc(100% - 42px);
    max-width: calc(100% - 42px);
  }
.agent-window.is-narrow .agent-chat-log { padding: 16px 10px 24px; }
.agent-window.is-narrow .agent-composer-dock { margin-top: auto; padding: 8px 8px 9px; }
.agent-window.is-narrow .agent-quote-bar {
  display: flex;
  align-items: flex-start;
  gap: 8px;
  margin-bottom: 6px;
  padding: 6px 8px 6px 10px;
  border: 1px solid color-mix(in srgb, var(--line-strong, #4b5568) 70%, transparent);
  border-left: 3px solid var(--accent, #5b8cff);
  border-radius: 8px;
  background: color-mix(in srgb, var(--surface-2, #22262f) 80%, #0d0e10);
}
.agent-quote-body {
  flex: 1 1 auto;
  min-width: 0;
  display: flex;
  flex-direction: column;
  gap: 3px;
}
.agent-quote-title {
  font-size: 11px;
  font-weight: 500;
  color: var(--text-muted, #9aa5b1);
}
.agent-quote-preview {
  margin: 0;
  font: 11px/1.35 var(--font-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
  color: var(--text);
  white-space: pre-wrap;
  word-break: break-all;
  display: -webkit-box;
  -webkit-line-clamp: 2;
  -webkit-box-orient: vertical;
  overflow: hidden;
}
.agent-quote-clear {
  flex: none;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 20px;
  height: 20px;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: var(--text-muted, #9aa5b1);
  cursor: pointer;
}
.agent-quote-clear:hover {
  background: rgba(255, 255, 255, 0.08);
  color: var(--text);
}
.agent-chat-input { grid-template-rows: minmax(44px, auto) auto; min-height: 82px; }
.agent-window.is-narrow .agent-ai-controls { flex-wrap: wrap; gap: 6px; }
.agent-window.is-narrow .agent-model-control { flex: 1 1 auto; }
.agent-window.is-narrow .agent-model-control :deep(.el-select) { width: min(180px, calc(var(--aw) * 0.42)); }
.agent-window.is-narrow .agent-context-size { margin-left: 0; }
.agent-window.is-narrow .agent-command-approval { right: 8px; left: 8px; }
.agent-window.is-narrow .agent-command-approval-header { grid-column: 1 / -1; }
.agent-window.is-narrow .agent-command-approval-actions { grid-column: 1 / -1; grid-row: 4; }
</style>
