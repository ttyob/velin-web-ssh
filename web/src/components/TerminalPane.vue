<script setup lang="ts">
import {
  computed,
  h,
  nextTick,
  onBeforeUnmount,
  onMounted,
  ref,
  watch,
} from "vue";
import { Terminal } from "@xterm/xterm";
import "@xterm/xterm/css/xterm.css";
import { CanvasAddon } from "@xterm/addon-canvas";
import { FitAddon } from "@xterm/addon-fit";
import { SearchAddon } from "@xterm/addon-search";
import QrcodeVue from "qrcode.vue";
import {
  ArrowDown,
  Copy,
  ExternalLink,
  Search,
  Eye,
  Keyboard,
  KeyboardOff,
  X,
} from "@lucide/vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { ApiError, api, json } from "../api";
import { nativeTerminalText, terminalFontFamily } from "../terminalRendering";
import type { Preferences, TerminalSession } from "../types";
import { terminalXtermTheme } from "../themePresets";
import { reconnectDelay } from "../reconnect";
import { type TerminalAttentionEvent } from "../terminalAttention";
import { normalizeTerminalWheelDelta } from "../terminalWheel";
import { terminalClipboardFiles, terminalFileReference, terminalUploadName } from "../terminalClipboard";
import { handleTerminalKeyEvent, terminalNewlineInput } from "../terminalKeyboard";
import { normalizeTerminalSelection, attachScrollingSelection } from "../terminalSelection";
import { createTerminalLinkProvider } from "../terminalLinks";
import { detectTerminalImagePanel } from "../terminalImagePreview";
import ImagePreviewDialog from "./ImagePreviewDialog.vue";
import TerminalResourceStrip from "./TerminalResourceStrip.vue";

const props = withDefaults(
  defineProps<{
    session: TerminalSession;
    preferences: Preferences;
    visible: boolean;
    closable?: boolean;
    mobileCtrl?: boolean;
    mobileAlt?: boolean;
    floating?: boolean;
    resizeSuspended?: boolean;
  }>(),
  { closable: false, mobileCtrl: false, mobileAlt: false, floating: false, resizeSuspended: false },
);
const emit = defineEmits<{
  status: [id: string, status: string, message?: string];
  title: [id: string, title: string];
  directory: [id: string, path: string];
  conversation: [id: string, active: boolean];
  attention: [id: string, event: TerminalAttentionEvent];
  close: [];
  modifiersUsed: [];
}>();
const container = ref<HTMLElement>();
const status = ref(props.session.status);
const statusMessage = ref(props.session.lastError || "");
const networkOffline = ref(!navigator.onLine);
function networkLost() { networkOffline.value = true; clearTimeout(reconnectTimer); }
function networkRestored() { networkOffline.value = false; if (!connected.value && !["ended", "auth_required", "host_key_required"].includes(status.value)) void ensureAttached(); }
const connected = ref(false);
const terminalLatency = ref<number>();
const controller = ref(false);
const searchOpen = ref(false);
const searchText = ref("");
const bellActive = ref(false);
const hasNewOutput = ref(false);
const newOutputCount = ref(0);
const historyLocked = ref(false);
const remoteHistorySize = ref(0);
const remoteHistoryPosition = ref(0);
const linkPreviewOpen = ref(false);
const linkPreviewURL = ref("");
const imagePreviewOpen = ref(false);
const imagePreviewSource = ref("");
const imagePreviewFile = ref<{ name: string; path: string }>();
const inlineImagePreview = ref<{
  path: string;
  name: string;
  source: string;
  style: Record<string, string>;
}>();
const inlineImagePreviewLoaded = ref(false);
const linkPreviewHost = computed(() => {
  try {
    return new URL(linkPreviewURL.value).host;
  } catch {
    return "";
  }
});
let terminal: Terminal | undefined;
let fit: FitAddon | undefined;
let search: SearchAddon | undefined;
let socket: WebSocket | undefined;
let observer: ResizeObserver | undefined;
let reconnectTimer: number | undefined;
let reconnectAttempts = 0;
let heartbeatTimer: number | undefined;
let latencyPingAt = 0;
let disposed = false;
let clientID = "";
const reconnectKey = terminalReconnectKey();
const initialTerminalDimensions = storedTerminalDimensions();
let streamID = "";
let streamOffset = 0;
let replayTargetStreamID = "";
let replayTargetOffset = 0;
let replayPreviewedOffset = 0;
let terminalInitialized = false;
let replaying = false;
let replayResumesCurrentTerminal = false;
let replayResetApplied = false;
let replayWasTruncated = false;
let replayPreviewTerminal: Terminal | undefined;
let replayPreviewHost: HTMLElement | undefined;
let replayPreviewData: Uint8Array | undefined;
let previewSwapFrame: number | undefined;
let previewTailReconnect = false;
let forceTailReplayReset = false;
let seedReplayFromPreview = false;
let replaySeedPending = false;
let replayFinishPending: WebSocket | undefined;
let pageIsHiding = false;
let controlPromptOpen = false;
let controlRequestPending = false;
let pendingControlInput = "";
let pasting = false;
let terminalTextarea: HTMLTextAreaElement | undefined;
let currentDirectory = "";
let filePasteAbort: AbortController | undefined;
let terminalTitle = "";
let conversationMode = false;
const connectionRecoveryOpen = ref(false);
let attaching = false;
let lastConnectionNotice = "";
let resizeFrame: number | undefined;
let resizeSettleTimer: number | undefined;
let resizeSocketTimer: number | undefined;
let resizeApplyFrame: number | undefined;
let resizeReleaseFrame: number | undefined;
let resizeReleaseTimer: number | undefined;
let resizeSnapshot: HTMLElement | undefined;
let resizeSnapshotDeadline = 0;
let resizeFollowingBottom = false;
let resizeAwaitingRemoteOutput = false;
let resizeRemoteOutputSeen = false;
let remoteGeometryVersion = 0;
let floatingResize: {
  cols: number; rows: number; version: number;
  acknowledged: boolean; outputSeen: boolean; rendered: boolean; releaseScheduled: boolean;
} | undefined;
let pendingWrites = 0;
let pendingReplayWrites = 0;
let streamOutputFrame: number | undefined;
let streamOutputQueue: Array<{ data: Uint8Array; offset: number }> = [];
let selectingTerminalText = false;
let applicationClickStart: { x: number; y: number; row: number; column: number } | undefined;
let applicationHoverEvent: MouseEvent | undefined;
const applicationButtonHovered = ref(false);
let remoteSelectionText = "";
let scrollingSelection: ReturnType<typeof attachScrollingSelection> | undefined;
let terminalLinkProvider: { dispose(): void } | undefined;
let inlineImagePreviewFrame: number | undefined;
let inlineImagePreviewGeneration = 0;
let inlineImagePreviewFailedPath = "";
let inlineImageDirectoryPending = false;
let clipboardWarningShown = false;
let completedSelectionText = "";
let completedSelectionAt = 0;
let dragSelectionText = "";
let lastAutomaticCopyText = "";
let lastAutomaticCopyAt = 0;
let resizeAfterWrite = false;
let scrollFrame: number | undefined;
let smoothScrolling = false;
const remoteHistoryMode = ref(false);
const remoteAlternateScreen = ref(false);
const remoteMouseCapture = ref(false);
const localAlternateScreen = ref(false);
const applicationAlternateScreen = computed(() =>
  props.session.sessionMode === "tmux"
    ? remoteAlternateScreen.value
    : localAlternateScreen.value,
);
let historyTransitionSnapshot: HTMLElement | undefined;
let historyTransitionTimer: number | undefined;
let historyTransitionFrame: number | undefined;
let historyTransitionDeadline = 0;
let historyDragPointer: number | undefined;
let historyDragOffset = 12;
let historyPositionFrame: number | undefined;
let historySendTimer: number | undefined;
let historyAckTimer: number | undefined;
let historyRefreshTimer: number | undefined;
let pendingHistoryPosition = 0;
let historyRequestPosition = 0;
let historyRequestSequence = 0;
let historyRequestInFlight = 0;
let lastHistoryRequestAt = 0;
let lastHistoryErrorAt = 0;
let lastSentCols = 0;
let lastSentRows = 0;
let wheelRemainder = 0;
let lastWheelAt = 0;

const statusLabel = computed(
  () =>
    ({
      attached: "已连接",
      background: "后台运行",
      reconnecting: "重连中",
      auth_required: "等待认证",
      unreachable: "不可达",
      ended: "已结束",
      ownership_error: "所有权异常",
      creating: "连接中",
      host_key_required: "等待确认",
    })[status.value] || status.value,
);
const latencyTone = computed(() => {
  if (terminalLatency.value === undefined) return "";
  if (terminalLatency.value <= 80) return "good";
  if (terminalLatency.value <= 200) return "warn";
  return "bad";
});
const showRemoteHistoryScrollbar = computed(
  () => props.session.sessionMode === "tmux" && !remoteAlternateScreen.value && remoteHistorySize.value > 0,
);
const remoteHistoryThumbStyle = computed(() => {
	const positionRatio = remoteHistorySize.value
		? remoteHistoryPosition.value / remoteHistorySize.value
		: 1;
	const visibleRows = Math.max(1, terminal?.rows || 24);
	const visibleRatio = visibleRows / (remoteHistorySize.value + visibleRows);
	return {
		"--history-position-ratio": Math.max(0, Math.min(1, positionRatio)),
		"--history-visible-ratio": Math.max(0, Math.min(1, visibleRatio)),
	};
});

function bytesToBase64(data: string) {
  const bytes = new TextEncoder().encode(data);
  let binary = "";
  for (const b of bytes) binary += String.fromCharCode(b);
  return btoa(binary);
}

function terminalReconnectKey() {
  const storageKey = `velin-terminal-reconnect:${props.session.id}`;
  try {
    const existing = sessionStorage.getItem(storageKey);
    if (existing) return existing;
    const created = globalThis.crypto?.randomUUID?.() || "";
    if (created) sessionStorage.setItem(storageKey, created);
    return created;
  } catch {
    return "";
  }
}

function storedTerminalDimensions() {
  const fallback = { cols: 120, rows: 30 };
  try {
    const value = JSON.parse(
      sessionStorage.getItem(`velin-terminal-size:${props.session.id}`) || "null",
    );
    const cols = Number(value?.cols);
    const rows = Number(value?.rows);
    if (cols >= 2 && cols <= 1000 && rows >= 2 && rows <= 500)
      return { cols, rows };
  } catch {}
  return fallback;
}

function rememberTerminalDimensions(cols: number, rows: number) {
  if (cols < 2 || rows < 2) return;
  try {
    sessionStorage.setItem(
      `velin-terminal-size:${props.session.id}`,
      JSON.stringify({ cols, rows }),
    );
  } catch {}
}
function base64ToBytes(data: string) {
  const binary = atob(data);
  const out = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) out[i] = binary.charCodeAt(i);
  return out;
}

function isAtBottom() {
  if (!terminal) return true;
  const buffer = terminal.buffer.active;
  return buffer.baseY === buffer.viewportY;
}

function handleTerminalWheel(event: WheelEvent) {
	if (!terminal || event.deltaY === 0) return true;
	if (scrollingSelection?.dragging && scrollingSelection.wheel(terminalWheelLines(event))) {
		event.preventDefault();
		event.stopPropagation();
		return false;
	}
	scrollingSelection?.wheel(0);
	const buffer = terminal.buffer.active;
	const useRemoteHistory =
		props.session.sessionMode === "tmux" &&
		controller.value &&
		socket?.readyState === WebSocket.OPEN;
	// tmux's outer alternate buffer and mouse mode do not identify the pane's
	// buffer. Full-screen applications own their history; an inline application
	// or shell uses tmux history, even if it has enabled mouse reporting.
	if (!remoteHistoryMode.value) {
		if (applicationAlternateScreen.value) {
			if (hasApplicationMouseCapture() && terminal.modes.mouseTrackingMode !== "none") return true;
			// Page keys jump by a viewport and arrows edit the composer. Send
			// native wheel steps to the transcript even when capture is disabled.
			const lines = terminalWheelLines(event);
			if (lines !== 0) {
				sendApplicationMouse("scroll_application", {
					lines,
					row: Math.max(1, Math.floor(terminal.rows / 3)),
					column: Math.max(1, Math.floor(terminal.cols / 2)),
				});
			}
			event.preventDefault();
			event.stopPropagation();
			return false;
		}
	}
	const scrollingUp = event.deltaY < 0;
	const viewingHistory = buffer.viewportY < buffer.baseY;
  // Full-screen TUIs can enable mouse tracking and consume wheel events as
  // input. Keep local scrollback reachable while the user reviews history.
	if (
		scrollingUp ||
		viewingHistory ||
		remoteHistoryMode.value ||
		useRemoteHistory
	) {
		const lines = terminalWheelLines(event);
		if (lines !== 0) {
			// tmux redraws and copy-mode navigation also enter xterm's local
			// scrollback. Only tmux's own history contains the original lines.
			if (useRemoteHistory) {
				if (
					!remoteHistoryMode.value &&
					scrollingUp &&
					remoteHistorySize.value > 0
				) {
					captureHistoryTransitionSnapshot();
					remoteHistoryMode.value = true;
					historyLocked.value = false;
					terminal.scrollToBottom();
				}
				sendRemoteHistoryScroll(lines);
			} else {
				terminal.scrollLines(lines);
			}
		}
		event.preventDefault();
    event.stopPropagation();
    return false;
  }
	return true;
}

function terminalWheelLines(event: WheelEvent) {
	const now = performance.now();
	if (now - lastWheelAt > 180) wheelRemainder = 0;
	lastWheelAt = now;
	const normalized = normalizeTerminalWheelDelta(event.deltaY, event.deltaMode, wheelRemainder);
	wheelRemainder = normalized.remainder;
	return normalized.lines;
}

function hasApplicationMouseCapture() {
  if (!terminal) return false;
  if (props.session.sessionMode === "tmux") return remoteMouseCapture.value;
  return terminal.modes.mouseTrackingMode !== "none";
}

function isMouseReportInput(data: string) {
  return /^(?:\x1b\[<\d+;\d+;\d+[Mm]|\x1b\[M[\s\S]{3})+$/.test(data);
}

function canBridgeApplicationMouse() {
  return terminal && applicationAlternateScreen.value &&
    !hasApplicationMouseCapture() && !remoteHistoryMode.value &&
    !replaying && !pendingReplayWrites && controller.value &&
    socket?.readyState === WebSocket.OPEN;
}

function sendApplicationMouse(
  type: "scroll_application" | "click_application",
  position: { row: number; column: number; lines?: number },
) {
  if (!canBridgeApplicationMouse()) return;
  socket!.send(JSON.stringify({ type, ...position }));
}

function applicationMouseCell(event: MouseEvent) {
  const screen = terminal?.element?.querySelector(".xterm-screen");
  if (!terminal || !screen) return;
  const rect = screen.getBoundingClientRect();
  if (!rect.width || !rect.height || event.clientX < rect.left ||
      event.clientX >= rect.right || event.clientY < rect.top || event.clientY >= rect.bottom) return;
  return {
    row: Math.floor((event.clientY - rect.top) * terminal.rows / rect.height) + 1,
    column: Math.floor((event.clientX - rect.left) * terminal.cols / rect.width) + 1,
  };
}

function updateApplicationButtonHover(event?: MouseEvent) {
  if (event) applicationHoverEvent = event;
  applicationButtonHovered.value = false;
  const pointer = applicationHoverEvent;
  if (!terminal || !pointer || !applicationAlternateScreen.value ||
      !controller.value || !connected.value || !props.visible ||
      remoteHistoryMode.value || replaying || pointer.buttons ||
      pointer.shiftKey || pointer.ctrlKey || pointer.altKey || pointer.metaKey) return;
  const cell = applicationMouseCell(pointer);
  if (!cell) return;
  const buffer = terminal.buffer.active;
  const line = buffer.getLine(buffer.viewportY + cell.row - 1);
  if (!line) return;
  // This control is drawn into terminal cells, so it has no DOM button whose
  // cursor the browser can change. Match its standalone label, not prose.
  const text = line.translateToString(true);
  const button = /(?:↓\s*)?Back to bottom(?:\s*·\s*esc)?/.exec(text);
  if (!button || text.trim() !== button[0]) return;
  const offset = line.translateToString(false, 0, cell.column - 1).length;
  applicationButtonHovered.value = offset >= button.index &&
    offset < button.index + button[0].length;
}

function clearApplicationButtonHover() {
  applicationHoverEvent = undefined;
  applicationButtonHovered.value = false;
}

function updateRemoteHistoryState(message: Record<string, unknown>) {
	remoteAlternateScreen.value = Boolean(message.alternateScreen);
	remoteMouseCapture.value = Boolean(message.mouseCapture);
	if (remoteAlternateScreen.value && remoteHistoryMode.value) leaveRemoteHistoryMode();
	updateRemoteHistorySize(Number(message.historySize) || 0);
}

function sendRemoteHistoryScroll(lines: number) {
	if (socket?.readyState !== WebSocket.OPEN || !controller.value) return;
	const next = Math.max(
		0,
		Math.min(remoteHistorySize.value, remoteHistoryPosition.value + lines),
	);
	remoteHistoryPosition.value = next;
	remoteHistoryMode.value = next < remoteHistorySize.value;
	sendRemoteHistoryPosition(next, lines === 0);
}

function leaveRemoteHistoryMode() {
	if (!remoteHistoryMode.value) return;
	disposeHistoryTransitionSnapshot();
	remoteHistoryMode.value = false;
	remoteHistoryPosition.value = remoteHistorySize.value;
	sendRemoteHistoryScroll(0);
}

function updateRemoteHistorySize(size: number) {
  size = Math.max(0, size);
  const followedBottom =
    !remoteHistoryMode.value ||
    remoteHistoryPosition.value >= remoteHistorySize.value;
  remoteHistorySize.value = size;
  if (followedBottom) remoteHistoryPosition.value = size;
  else remoteHistoryPosition.value = Math.min(remoteHistoryPosition.value, size);
}

function scheduleHistoryStateRefresh() {
  if (historyRefreshTimer !== undefined) return;
  historyRefreshTimer = window.setTimeout(() => {
    historyRefreshTimer = undefined;
    if (socket?.readyState === WebSocket.OPEN)
      socket.send(JSON.stringify({ type: "history_state" }));
  }, 600);
}

function sendRemoteHistoryPosition(position: number, immediate = false) {
	pendingHistoryPosition = Math.round(position);
	const send = () => {
		historyPositionFrame = undefined;
		if (
			socket?.readyState !== WebSocket.OPEN ||
			!controller.value ||
			pendingHistoryPosition === historyRequestPosition
		)
			return;
		const elapsed = performance.now() - lastHistoryRequestAt;
		if (!immediate && elapsed < 32) {
			clearTimeout(historySendTimer);
			historySendTimer = window.setTimeout(
				() => sendRemoteHistoryPosition(pendingHistoryPosition),
				32 - elapsed,
			);
			return;
		}
		// Show the remote viewport for wheel, keyboard and scrollbar requests,
		// including when local search previously moved xterm into scrollback.
		terminal?.scrollToBottom();
		historyLocked.value = false;
		hasNewOutput.value = false;
		newOutputCount.value = 0;
		historyRequestPosition = pendingHistoryPosition;
		historyRequestSequence++;
		historyRequestInFlight = historyRequestSequence;
		lastHistoryRequestAt = performance.now();
		socket.send(
			JSON.stringify({
				type: "scroll_history_to",
				position: historyRequestPosition,
				historySize: remoteHistorySize.value,
				sequence: historyRequestSequence,
			}),
		);
		clearTimeout(historyAckTimer);
		const requestSequence = historyRequestSequence;
		historyAckTimer = window.setTimeout(() => {
			if (historyRequestInFlight !== requestSequence) return;
			historyRequestInFlight = 0;
			historyRequestPosition = -1;
			sendRemoteHistoryPosition(pendingHistoryPosition, true);
		}, 1500);
	};
	if (immediate) {
		clearTimeout(historySendTimer);
		if (historyPositionFrame !== undefined)
			cancelAnimationFrame(historyPositionFrame);
		historyPositionFrame = undefined;
		send();
	}
	else if (historyPositionFrame === undefined)
		historyPositionFrame = requestAnimationFrame(send);
}

function handleRemoteHistoryPosition(message: Record<string, unknown>) {
	const sequence = Number(message.sequence) || 0;
	if (sequence && sequence < historyRequestInFlight) return;
	clearTimeout(historyAckTimer);
	historyRequestInFlight = 0;
	const size = Number(message.historySize);
	if (Number.isFinite(size) && size >= 0) updateRemoteHistorySize(size);
	const actual = Math.max(
		0,
		Math.min(remoteHistorySize.value, Number(message.position) || 0),
	);
	if (message.error) {
		remoteHistoryPosition.value = actual;
		remoteHistoryMode.value = actual < remoteHistorySize.value;
		if (performance.now() - lastHistoryErrorAt > 3000) {
			lastHistoryErrorAt = performance.now();
			ElMessage.warning(`历史定位失败：${String(message.error)}`);
		}
		scheduleHistoryTransitionRelease(120);
	} else if (
		historyDragPointer === undefined &&
		pendingHistoryPosition === historyRequestPosition
	) {
		remoteHistoryPosition.value = actual;
		remoteHistoryMode.value = actual < remoteHistorySize.value;
		scheduleHistoryTransitionRelease(120);
	}
	if (pendingHistoryPosition !== historyRequestPosition)
		sendRemoteHistoryPosition(pendingHistoryPosition);
}

function remoteHistoryThumbHeight(track: HTMLElement) {
	return (
		track.querySelector<HTMLElement>(".terminal-history-scrollbar-thumb")
			?.offsetHeight || 24
	);
}

function updateRemoteHistoryFromPointer(
  event: PointerEvent,
  track: HTMLElement,
) {
	const rect = track.getBoundingClientRect();
	const thumbHeight = remoteHistoryThumbHeight(track);
	const available = Math.max(1, rect.height - thumbHeight);
  const offset = Math.max(
    0,
    Math.min(available, event.clientY - rect.top - historyDragOffset),
  );
  const position = Math.round(
    (offset / available) * remoteHistorySize.value,
  );
	remoteHistoryPosition.value = position;
	remoteHistoryMode.value = position < remoteHistorySize.value;
	historyLocked.value = false;
	sendRemoteHistoryPosition(position);
}

function startRemoteHistoryDrag(event: PointerEvent) {
  if (!controller.value) return requestControl();
  const track = event.currentTarget as HTMLElement;
	const rect = track.getBoundingClientRect();
	const thumbHeight = remoteHistoryThumbHeight(track);
	const available = Math.max(1, rect.height - thumbHeight);
  const thumbTop =
    available *
    (remoteHistorySize.value
      ? remoteHistoryPosition.value / remoteHistorySize.value
      : 1);
	const localY = event.clientY - rect.top;
	historyDragOffset =
		localY >= thumbTop && localY <= thumbTop + thumbHeight
			? localY - thumbTop
			: thumbHeight / 2;
  historyDragPointer = event.pointerId;
  track.setPointerCapture(event.pointerId);
  updateRemoteHistoryFromPointer(event, track);
  event.preventDefault();
}

function moveRemoteHistoryDrag(event: PointerEvent) {
  if (historyDragPointer !== event.pointerId) return;
  updateRemoteHistoryFromPointer(event, event.currentTarget as HTMLElement);
}

function finishRemoteHistoryDrag(event: PointerEvent) {
  if (historyDragPointer !== event.pointerId) return;
	const track = event.currentTarget as HTMLElement;
	updateRemoteHistoryFromPointer(event, track);
	sendRemoteHistoryPosition(remoteHistoryPosition.value, true);
  if (track.hasPointerCapture(event.pointerId))
    track.releasePointerCapture(event.pointerId);
  historyDragPointer = undefined;
}

function jumpRemoteHistory(position: number) {
  remoteHistoryPosition.value = Math.max(
    0,
    Math.min(remoteHistorySize.value, position),
  );
  remoteHistoryMode.value = remoteHistoryPosition.value < remoteHistorySize.value;
  historyLocked.value = false;
  sendRemoteHistoryPosition(remoteHistoryPosition.value, true);
}

function captureHistoryTransitionSnapshot() {
	if (historyTransitionSnapshot || !terminal?.element || !container.value) return;
	const snapshot = document.createElement("div");
	snapshot.className = "terminal-history-transition";
	snapshot.style.backgroundColor =
		terminalXtermTheme(props.preferences.terminalTheme).background ||
		props.preferences.background;
	const clone = terminal.element.cloneNode(true) as HTMLElement;
	clone.querySelectorAll("textarea").forEach((element) => element.remove());
	clone.removeAttribute("tabindex");
	clone.style.width = "100%";
	clone.style.height = "100%";
	// cloneNode does not copy canvas pixels, so copy xterm's rendered layers
	// before placing the snapshot above the live terminal.
	const sourceCanvases = terminal.element.querySelectorAll<HTMLCanvasElement>(
		"canvas",
	);
	const cloneCanvases = clone.querySelectorAll<HTMLCanvasElement>("canvas");
	sourceCanvases.forEach((sourceCanvas, index) => {
		const cloneCanvas = cloneCanvases[index];
		if (!cloneCanvas) return;
		cloneCanvas.width = sourceCanvas.width;
		cloneCanvas.height = sourceCanvas.height;
		cloneCanvas.getContext("2d")?.drawImage(sourceCanvas, 0, 0);
	});
	const sourceViewport = terminal.element.querySelector<HTMLElement>(
		".xterm-viewport",
	);
	const cloneViewport = clone.querySelector<HTMLElement>(".xterm-viewport");
	const scrollTop = sourceViewport?.scrollTop || 0;
	const scrollLeft = sourceViewport?.scrollLeft || 0;
	snapshot.appendChild(clone);
	container.value.appendChild(snapshot);
	if (cloneViewport) {
		cloneViewport.scrollTop = scrollTop;
		cloneViewport.scrollLeft = scrollLeft;
	}
	historyTransitionSnapshot = snapshot;
	historyTransitionDeadline = performance.now() + 900;
	scheduleHistoryTransitionRelease(900);
}

function disposeHistoryTransitionSnapshot() {
	if (historyTransitionFrame !== undefined)
		cancelAnimationFrame(historyTransitionFrame);
	clearTimeout(historyTransitionTimer);
	historyTransitionFrame = undefined;
	historyTransitionTimer = undefined;
	historyTransitionSnapshot?.remove();
	historyTransitionSnapshot = undefined;
	historyTransitionDeadline = 0;
}

function scheduleHistoryTransitionRelease(delay: number) {
	if (!historyTransitionSnapshot) return;
	clearTimeout(historyTransitionTimer);
	const remaining = Math.max(0, historyTransitionDeadline - performance.now());
	historyTransitionTimer = window.setTimeout(() => {
		historyTransitionTimer = undefined;
		historyTransitionFrame = requestAnimationFrame(() => {
			historyTransitionFrame = requestAnimationFrame(
				disposeHistoryTransitionSnapshot,
			);
		});
	}, Math.min(delay, remaining));
}

function resumeOutputFollow(smooth = false) {
	leaveRemoteHistoryMode();
	historyLocked.value = false;
  hasNewOutput.value = false;
        newOutputCount.value = 0;
  if (!smooth || !terminal) {
    terminal?.scrollToBottom();
    return;
  }
  if (scrollFrame !== undefined) cancelAnimationFrame(scrollFrame);
  const start = terminal.buffer.active.viewportY;
  const duration = 180;
  const started = performance.now();
  smoothScrolling = true;
  const step = (now: number) => {
    if (!terminal) return;
    const target = terminal.buffer.active.baseY;
    const progress = Math.min(1, (now - started) / duration);
    const eased = 1 - Math.pow(1 - progress, 3);
    terminal.scrollToLine(Math.round(start + (target - start) * eased));
    if (progress < 1 && terminal.buffer.active.viewportY < target) {
      scrollFrame = requestAnimationFrame(step);
      return;
    }
    terminal.scrollToBottom();
    scrollFrame = undefined;
    smoothScrolling = false;
  };
  scrollFrame = requestAnimationFrame(step);
}

function flushStreamOutput() {
  streamOutputFrame = undefined;
  if (!streamOutputQueue.length) return;
  const queue = streamOutputQueue;
  streamOutputQueue = [];
  const total = queue.reduce((size, item) => size + item.data.byteLength, 0);
  const data = new Uint8Array(total);
  let offset = 0;
  for (const item of queue) {
    data.set(item.data, offset);
    offset += item.data.byteLength;
  }
  const lastOffset = queue.at(-1)?.offset;
  writeTerminal(data, () => {
    if (Number.isFinite(lastOffset)) streamOffset = lastOffset!;
  });
}
function queueStreamOutput(data: Uint8Array, offset: number) {
  streamOutputQueue.push({ data, offset });
  if (streamOutputFrame === undefined)
    streamOutputFrame = window.setTimeout(flushStreamOutput, props.visible ? 16 : 100);
}
function writeTerminal(data: Uint8Array, callback?: () => void, isReplay = false) {
  if (!terminal) return callback?.();
  // A callback for bytes queued before the geometry ACK must not complete a
  // newer resize, even if xterm parses them after that ACK has arrived.
  const resizedOutput = !isReplay && floatingResize?.acknowledged ? floatingResize : undefined;
  const resizingAtBottom = Boolean(resizeSnapshot && resizeFollowingBottom);
  if (!resizingAtBottom && (historyLocked.value || !isAtBottom())) {
    historyLocked.value = true;
    hasNewOutput.value = true;
    newOutputCount.value = Math.min(999, newOutputCount.value + 1);
  }
  // xterm keeps ydisp aligned with ybase when already at the bottom and
  // preserves the viewport when the user has scrolled up.
  pendingWrites++;
  if (isReplay) pendingReplayWrites++;
  terminal.write(data, () => {
    updateConversationMode();
    scheduleInlineImagePreview();
    pendingWrites = Math.max(0, pendingWrites - 1);
    if (isReplay) pendingReplayWrites = Math.max(0, pendingReplayWrites - 1);
    callback?.();
    if (!pendingWrites) {
      scrollingSelection?.changed();
      // TUI repaints can clear the highlight canvas without touching the
      // selection range, which makes a live drag blink. Re-apply it.
      scrollingSelection?.refresh();
    }
    updateApplicationButtonHover();
    if (resizeSnapshot) {
      if (resizeFollowingBottom) {
        historyLocked.value = false;
        hasNewOutput.value = false;
        newOutputCount.value = 0;
        terminal?.scrollToBottom();
      }
      if (floatingResize) {
        if (resizedOutput === floatingResize) floatingResize.outputSeen = true;
        settleFloatingResize();
      } else if (resizeAwaitingRemoteOutput) {
        resizeAwaitingRemoteOutput = false;
        resizeRemoteOutputSeen = true;
      }
      if (!floatingResize && resizeRemoteOutputSeen) releaseResizeSnapshot(100);
    }
    if (!pendingWrites && resizeAfterWrite) {
      resizeAfterWrite = false;
      if (props.floating) {
        // Fit as soon as xterm drains its queue. Repeating the 90 ms debounce
        // can stay in phase with a streaming TUI and postpone resize forever.
        if (!props.resizeSuspended) nextTick(fitTerminal);
      } else resize();
    }
  });
}

function updateConversationMode() {
  if (!terminal) return;
  const titleMatch = /(?:^|[\s/])(codex|claude|aider|gemini|opencode|goose|cursor-agent)(?:$|\s)/i.test(
    terminalTitle.trim(),
  );
  const activeScreen =
    props.session.sessionMode !== "tmux" &&
    terminal.buffer.active.type === "alternate";
  const detected = titleMatch || activeScreen;
  if (detected === conversationMode) return;
  conversationMode = detected;
  emit("conversation", props.session.id, detected);
}

function conversationSelectionMode() {
  if (applicationAlternateScreen.value || conversationMode) return true;
  if (!terminal) return false;
  const buffer = terminal.buffer.active;
  return Array.from({ length: Math.min(terminal.rows, 12) }, (_, row) =>
    buffer.getLine(buffer.viewportY + row)?.translateToString(true) || "",
  ).some((line) => /(?:OpenAI Codex|Claude Code|Aider|Gemini CLI|OpenCode)/i.test(line));
}

function resetTerminalForReplay() {
  if (replayResetApplied || replayResumesCurrentTerminal) return;
  scrollingSelection?.clear();
  terminal?.reset();
  replayResetApplied = true;
}

function disposeReplayPreview() {
  if (previewSwapFrame !== undefined) cancelAnimationFrame(previewSwapFrame);
  previewSwapFrame = undefined;
  replayPreviewTerminal?.dispose();
  replayPreviewTerminal = undefined;
  replayPreviewHost?.remove();
  replayPreviewHost = undefined;
}

function showReplayPreview(data: Uint8Array) {
  if (!terminal || !container.value || replayResumesCurrentTerminal) return;
  disposeReplayPreview();
  replayPreviewData = data;
  const host = document.createElement("div");
  host.className = "terminal-replay-preview";
  host.style.backgroundColor = props.preferences.background;
  container.value.appendChild(host);
  const preview = new Terminal({
    cols: terminal.cols,
    rows: terminal.rows,
    cursorBlink: false,
    cursorStyle: props.preferences.cursorStyle,
    disableStdin: true,
    fontSize: props.preferences.fontSize,
    lineHeight: props.preferences.lineHeight,
    fontFamily: terminalFontFamily,
    fontWeight: props.preferences.fontWeight,
    letterSpacing: props.preferences.letterSpacing,
    theme: terminalXtermTheme(props.preferences.terminalTheme),
    scrollback: 0,
    smoothScrollDuration: 0,
  });
  replayPreviewHost = host;
  replayPreviewTerminal = preview;
  preview.open(host);
  preview.write(data, () => preview.scrollToBottom());
  // The opaque preview host is attached before the main terminal is reset, so
  // the browser never paints an empty main-buffer frame during full replay.
  resetTerminalForReplay();
}

function writeReplayPreviewOutput(data: Uint8Array) {
  if (!replaying || !replayPreviewTerminal) return;
  replayPreviewTerminal.write(data, () => replayPreviewTerminal?.scrollToBottom());
}

function isReplayProtocolResponse(data: string) {
  if (!replaying) return false;
  return (
    /^\x1b\[(?:\?1;2c|\?6c|>0;276;0c|>85;95;0c|>83;40003;0c|0n|\??\d+;\d+R|8;\d+;\d+t|\??\d+;\d+\$y)$/.test(
      data,
    ) || /^\x1bP[\s\S]*\x1b\\$/.test(data)
  );
}

function finishReplay(current: WebSocket) {
  if (socket !== current) return;
  replayFinishPending = undefined;
  replaySeedPending = false;
  seedReplayFromPreview = false;
  replayPreviewData = undefined;
  if (replayWasTruncated)
    terminal?.writeln("\r\n\x1b[33m[部分历史输出已省略]\x1b[0m");
  replaying = false;
  streamID = replayTargetStreamID;
  streamOffset = replayTargetOffset;
  if (!historyLocked.value) resumeOutputFollow();
  if (replayPreviewHost) {
    terminal?.refresh(0, Math.max(0, (terminal?.rows || 1) - 1));
    previewSwapFrame = requestAnimationFrame(() => {
      previewSwapFrame = requestAnimationFrame(disposeReplayPreview);
    });
  }
  resize();
}

async function ensureAttached() {
  if (disposed || attaching || connectionRecoveryOpen.value || networkOffline.value) return;
  attaching = true;
  clearTimeout(reconnectTimer);
  status.value = "reconnecting";
  statusMessage.value = "";
  try {
    await api(`/api/sessions/${props.session.id}/restore`, {
      method: "POST",
      body: json({}),
    });
    connectSocket();
  } catch (error) {
    if (disposed) return;
    const failureStatus = applyConnectionError(error);
    if (failureStatus === "auth_required" || failureStatus === "host_key_required")
      await recoverConnection(failureStatus, error instanceof ApiError ? { ...error.body } : {});
    else if (failureStatus === "unreachable") scheduleReconnect();
  } finally {
    attaching = false;
  }
}

function applyConnectionError(error: unknown) {
  const code = error instanceof ApiError ? error.body.code : "";
  statusMessage.value = error instanceof Error ? error.message : "恢复失败";
  if (code === "normal_session_ended") status.value = "ended";
  else if (code === "unknown_host_key" || code === "host_key_changed")
    status.value = "host_key_required";
  else if (statusMessage.value.toLowerCase().includes("credential required"))
    status.value = "auth_required";
  else status.value = "unreachable";
  emit("status", props.session.id, status.value, statusMessage.value);
  return status.value;
}

function scheduleReconnect() {
  if (disposed || networkOffline.value || connectionRecoveryOpen.value || ["ended", "auth_required", "host_key_required"].includes(status.value)) return;
  clearTimeout(reconnectTimer);
  const delay = reconnectDelay(reconnectAttempts);
  reconnectAttempts = Math.min(reconnectAttempts + 1, 5);
  reconnectTimer = window.setTimeout(ensureAttached, delay);
}

function handlePageHide() {
  pageIsHiding = true;
  clearTimeout(reconnectTimer);
  if (socket?.readyState === WebSocket.OPEN && controller.value)
    socket.send(JSON.stringify({ type: "release_control" }));
  if (
    socket?.readyState === WebSocket.OPEN ||
    socket?.readyState === WebSocket.CONNECTING
  )
    socket.close(1000, "page hidden");
}

function handlePageShow() {
  if (!pageIsHiding) return;
  pageIsHiding = false;
  if (!disposed && (!socket || socket.readyState === WebSocket.CLOSED))
    ensureAttached();
}

async function restoreWith(extra: {
  secret?: string;
  trustFingerprint?: string;
}) {
  if (disposed) return;
  await api(`/api/sessions/${props.session.id}/restore`, {
    method: "POST",
    body: json({
      secret: extra.secret || "",
      trustFingerprint: extra.trustFingerprint || "",
    }),
  });
}

function writeConnectionNotice(message: string, tone: "muted" | "error" = "muted") {
  const clean = message.replace(/[\u0000-\u001f\u007f]/g, " ").trim();
  if (!terminal || !clean || clean === lastConnectionNotice) return;
  lastConnectionNotice = clean;
  const color = tone === "error" ? "31" : "90";
  terminal.writeln(`\r\n\x1b[${color}m[Jeex Terminal] ${clean}\x1b[0m`);
}

async function recoverConnection(statusName: string, detail: Record<string, unknown> = {}) {
  if (disposed || connectionRecoveryOpen.value) return;
  if (statusName !== "auth_required" && statusName !== "host_key_required") return;
  clearTimeout(reconnectTimer);
  connectionRecoveryOpen.value = true;
  try {
    if (statusName === "auth_required") {
      const { value } = await ElMessageBox.prompt(
        "请输入该主机的 SSH 密码，密码只用于本次连接。",
        "等待 SSH 认证",
        {
          confirmButtonText: "连接",
          cancelButtonText: "稍后处理",
          inputType: "password",
          inputValidator: (v) => Boolean(v) || "请输入密码",
        },
      );
      if (disposed) return;
      await restoreWith({ secret: value });
      if (disposed) return;
      status.value = "reconnecting";
      statusMessage.value = "正在使用输入的密码重试连接";
      connectSocket();
      return;
    }
    if (statusName === "host_key_required" && detail.fingerprint) {
      await ElMessageBox.confirm(
        `远程主机${detail.hostName ? `“${detail.hostName}”` : ""}${detail.hostAddress ? `（${detail.hostAddress}）` : ""}指纹：\n${String(detail.fingerprint)}`,
        "确认主机指纹",
        {
          confirmButtonText: "信任并连接",
          cancelButtonText: "取消",
          type: "warning",
        },
      );
      if (disposed) return;
      await restoreWith({ trustFingerprint: String(detail.fingerprint) });
      if (disposed) return;
      status.value = "reconnecting";
      statusMessage.value = "正在使用已确认的主机指纹重试连接";
      connectSocket();
      return;
    }
  } catch (error) {
    if (!disposed && error !== "cancel" && error !== "close")
      applyConnectionError(error);
  }
  finally {
    connectionRecoveryOpen.value = false;
  }
}

function connectSocket() {
  if (disposed) return;
  clearTimeout(reconnectTimer);
  clearInterval(heartbeatTimer);
  socket?.close();
  const protocol = location.protocol === "https:" ? "wss:" : "ws:";
	const query = new URLSearchParams();
	if (streamID) {
		query.set("stream", streamID);
		query.set("offset", String(streamOffset));
	}
	if (reconnectKey) query.set("reconnect", reconnectKey);
	const resumeQuery = query.size ? `?${query}` : "";
	const current = new WebSocket(
		`${protocol}//${location.host}/ws/sessions/${props.session.id}${resumeQuery}`,
  );
  socket = current;
  current.onopen = () => {
    if (socket !== current) return;
    lastSentCols = 0;
    lastSentRows = 0;
    connected.value = true;
	terminalLatency.value = undefined;
	latencyPingAt = 0;
	reconnectAttempts = 0;
    const sendPing = () => {
      if (current.readyState !== WebSocket.OPEN || latencyPingAt) return;
      latencyPingAt = performance.now();
      current.send(JSON.stringify({ type: "ping" }));
    };
    sendPing();
    heartbeatTimer = window.setInterval(sendPing, 5_000);
  };
  current.onmessage = (event) => {
    if (socket !== current) return;
    const message = JSON.parse(event.data);
		if (message.type === "pong") {
      if (latencyPingAt) {
        terminalLatency.value = Math.max(
          0,
          Math.round(performance.now() - latencyPingAt),
        );
        latencyPingAt = 0;
      }
		} else if (message.type === "hello") {
      remoteGeometryVersion = Number(message.geometryVersion) || 0;
      clientID = message.clientID || "";
      controller.value = Boolean(clientID && message.controller === clientID);
			updateRemoteHistoryState(message);
			pendingHistoryPosition = remoteHistorySize.value;
			historyRequestPosition = remoteHistorySize.value;
			historyRequestInFlight = 0;
      replaying = true;
      const nextStreamID = String(message.streamID || "");
      replayResumesCurrentTerminal =
        !forceTailReplayReset &&
        terminalInitialized &&
        Boolean(nextStreamID) &&
        nextStreamID === streamID &&
        !message.truncated;
      forceTailReplayReset = false;
      replayWasTruncated = Boolean(message.truncated);
      replayResetApplied = replayResumesCurrentTerminal;
      replayTargetStreamID = nextStreamID;
      replayTargetOffset = Number(message.offset) || 0;
      replayPreviewedOffset = 0;
      previewTailReconnect =
        !terminalInitialized && Boolean(nextStreamID) && replayTargetOffset > 0;
      if (!replayResumesCurrentTerminal) {
        historyLocked.value = false;
        hasNewOutput.value = false;
        newOutputCount.value = 0;
      }
      terminalInitialized = true;
      status.value = message.status || "attached";
      statusMessage.value = message.message || "";
      emit("status", props.session.id, status.value, statusMessage.value);
      sendTerminalTheme();
      if (message.status === "creating")
        writeConnectionNotice("正在建立 SSH 连接，请稍候…");
      else if (message.status === "auth_required" || message.status === "host_key_required")
        void recoverConnection(message.status, message);
      if (controller.value) flushPendingInput();
      if (seedReplayFromPreview && replayPreviewData?.length) {
        const seed = replayPreviewData;
        seedReplayFromPreview = false;
        resetTerminalForReplay();
        replaySeedPending = true;
        writeTerminal(seed, () => {
          replaySeedPending = false;
          if (replayFinishPending === current) finishReplay(current);
        }, true);
      }
      // New servers stream replay chunks and finish with replay_end. Keep the
      // legacy inline-data path for older connections during a rolling update.
      if (message.data) {
        resetTerminalForReplay();
        writeTerminal(base64ToBytes(message.data), () => finishReplay(current), true);
      }
    } else if (message.type === "geometry") {
      const version = Number(message.geometryVersion) || 0;
      remoteGeometryVersion = Math.max(remoteGeometryVersion, version);
      if (floatingResize && version >= floatingResize.version &&
        message.cols === floatingResize.cols && message.rows === floatingResize.rows) {
        floatingResize.acknowledged = true;
      }
    } else if (message.type === "replay_preview" && message.data) {
      showReplayPreview(base64ToBytes(message.data));
			if (previewTailReconnect) {
				previewTailReconnect = false;
				streamID = replayTargetStreamID;
				streamOffset = replayTargetOffset;
				forceTailReplayReset = true;
				seedReplayFromPreview = true;
				connectSocket();
			}
		} else if (message.type === "replay" && message.data) {
			resetTerminalForReplay();
			writeTerminal(
				base64ToBytes(message.data),
				() => {
	          if (!historyLocked.value) terminal?.scrollToBottom();
					if (message.replayFinal) finishReplay(current);
				},
				true,
			);
    } else if (message.type === "replay_end") {
      resetTerminalForReplay();
      if (replaySeedPending) replayFinishPending = current;
      else finishReplay(current);
    } else if (message.type === "replay_live" && message.data) {
      const outputOffset = Number(message.offset);
      if (Number.isFinite(outputOffset))
        replayPreviewedOffset = Math.max(replayPreviewedOffset, outputOffset);
      writeReplayPreviewOutput(base64ToBytes(message.data));
    } else if (message.type === "output" && message.data) {
      const outputOffset = Number(message.offset);
      const output = base64ToBytes(message.data);
      const alreadyPreviewed =
        Number.isFinite(outputOffset) &&
        replayPreviewedOffset > 0 &&
        outputOffset <= replayPreviewedOffset;
      if (!alreadyPreviewed) writeReplayPreviewOutput(output);
      if (
        Number.isFinite(outputOffset) &&
        outputOffset >= replayPreviewedOffset
      )
        replayPreviewedOffset = 0;
      queueStreamOutput(output, outputOffset);
      emit("attention", props.session.id, "activity");
      scheduleHistoryStateRefresh();
		} else if (message.type === "history_state") {
			updateRemoteHistoryState(message);
			if (!remoteHistoryMode.value) {
				pendingHistoryPosition = remoteHistorySize.value;
				historyRequestPosition = remoteHistorySize.value;
			}
		} else if (message.type === "history_position") {
			handleRemoteHistoryPosition(message);
    } else if (message.type === "control_granted") {
      controller.value = true;
      controlRequestPending = false;
      sendTerminalTheme();
      flushPendingInput();
      ElMessage.success("已取得终端控制权");
      resize();
    } else if (message.type === "control_pending") {
      controlRequestPending = true;
      ElMessage.info("已向当前控制设备发送接管请求");
    } else if (message.type === "control_denied") {
      controller.value = false;
      controlRequestPending = false;
      pendingControlInput = "";
      ElMessage.warning("当前控制设备拒绝了接管请求");
    } else if (message.type === "controller") {
      controller.value = message.controller === clientID;
      if (controller.value) {
        controlRequestPending = false;
        flushPendingInput();
      }
    }
    else if (
      message.type === "control_request" &&
      message.requester &&
      !controlPromptOpen
    ) {
      controlPromptOpen = true;
      if (!props.visible) emit("attention", props.session.id, "bell");
      ElMessageBox.confirm(
        "另一台设备请求接管此终端。允许后，当前设备会立即变为只读。",
        "终端控制权",
        {
          confirmButtonText: "允许接管",
          cancelButtonText: "保持控制",
          distinguishCancelAndClose: true,
          type: "warning",
        },
      )
        .then(() =>
          current.send(
            JSON.stringify({
              type: "control_response",
              requester: message.requester,
              approved: true,
            }),
          ),
        )
        .catch(() =>
          current.send(
            JSON.stringify({
              type: "control_response",
              requester: message.requester,
              approved: false,
            }),
          ),
        )
        .finally(() => {
          controlPromptOpen = false;
          emit("attention", props.session.id, "clear");
        });
    } else if (message.type === "status") {
      status.value = message.status;
      statusMessage.value = message.message || "";
      emit("status", props.session.id, message.status, message.message);
      if (message.status === "attached") {
        // The initial hello can precede SSH PTY startup. Retry geometry and
        // theme once it is ready, even if this size was previously attempted.
        lastSentCols = 0;
        lastSentRows = 0;
        sendTerminalSize();
        sendTerminalTheme();
        resize();
      }
      else if (message.status === "creating")
        writeConnectionNotice("正在建立 SSH 连接，请稍候…");
      else if (message.status === "auth_required" || message.status === "host_key_required") {
        writeConnectionNotice(message.message || "等待确认后继续连接");
        void recoverConnection(message.status, message);
      }
      else {
        writeConnectionNotice(message.message || "SSH 连接失败", "error");
      }
    }
  };
	current.onclose = () => {
	    if (socket !== current) return;
	    if (props.floating || floatingResize) disposeResizeSnapshot();
		clearInterval(heartbeatTimer);
	replaying = false;
	disposeHistoryTransitionSnapshot();
	remoteHistoryMode.value = false;
		remoteHistoryPosition.value = remoteHistorySize.value;
		clearTimeout(historyAckTimer);
		historyRequestInFlight = 0;
	connected.value = false;
    terminalLatency.value = undefined;
    latencyPingAt = 0;
    controller.value = false;
    controlRequestPending = false;
    if (
      !disposed &&
      !pageIsHiding &&
      !["ended", "auth_required", "host_key_required", "unreachable"].includes(
        status.value,
      )
    ) {
      status.value = "reconnecting";
	  scheduleReconnect();
    }
  };
}

function sendTerminalSize() {
  if (
    !terminal || socket?.readyState !== WebSocket.OPEN ||
    !controller.value || status.value !== "attached"
  )
    return;
  if (terminal.cols === lastSentCols && terminal.rows === lastSentRows) return;
  socket.send(
    JSON.stringify({
      type: "resize",
      rows: terminal.rows,
      cols: terminal.cols,
    }),
  );
  lastSentCols = terminal.cols;
  lastSentRows = terminal.rows;
}
function sendTerminalTheme() {
  if (
    socket?.readyState !== WebSocket.OPEN ||
    !controller.value || status.value !== "attached"
  ) return;
  const theme = terminalXtermTheme(props.preferences.terminalTheme);
  socket.send(
    JSON.stringify({
      type: "terminal_theme",
      foreground: theme.foreground,
      background: theme.background,
    }),
  );
}

function captureResizeSnapshot() {
  if (
    resizeSnapshot ||
    replayPreviewHost ||
    !terminalInitialized ||
    !container.value ||
    !terminal?.element
  )
    return false;
  const sources = terminal.element.querySelectorAll<HTMLCanvasElement>(
    ".xterm-screen canvas",
  );
  const bounds = container.value.getBoundingClientRect();
  if (bounds.width < 1 || bounds.height < 1) return false;
  const snapshot = document.createElement("div");
  snapshot.className = "terminal-resize-snapshot";
  snapshot.style.width = `${bounds.width}px`;
  snapshot.style.height = `${bounds.height}px`;
  snapshot.style.backgroundColor =
    terminalXtermTheme(props.preferences.terminalTheme).background ||
    props.preferences.background;
  let clonedViewportScroll: { top: number; left: number } | undefined;

  if (sources.length) {
    const ratio = window.devicePixelRatio || 1;
    const canvas = document.createElement("canvas");
    canvas.width = Math.max(1, Math.round(bounds.width * ratio));
    canvas.height = Math.max(1, Math.round(bounds.height * ratio));
    canvas.style.width = `${bounds.width}px`;
    canvas.style.height = `${bounds.height}px`;
    const context = canvas.getContext("2d");
    if (!context) return false;
    context.scale(ratio, ratio);
    context.fillStyle = snapshot.style.backgroundColor;
    context.fillRect(0, 0, bounds.width, bounds.height);
    for (const source of sources) {
      const rect = source.getBoundingClientRect();
      context.drawImage(
        source,
        rect.left - bounds.left,
        rect.top - bounds.top,
        rect.width,
        rect.height,
      );
    }
    snapshot.appendChild(canvas);
  } else {
    // xterm 5 uses the DOM renderer by default. Cloning its visible rows keeps
    // the latest viewport opaque while the real buffer reflows in the back.
    const clone = terminal.element.cloneNode(true) as HTMLElement;
    clone.querySelectorAll("textarea").forEach((element) => element.remove());
    clone.removeAttribute("tabindex");
    clone.style.width = "100%";
    clone.style.height = "100%";
    const sourceViewport = terminal.element.querySelector<HTMLElement>(
      ".xterm-viewport",
    );
    const cloneViewport = clone.querySelector<HTMLElement>(".xterm-viewport");
    if (sourceViewport && cloneViewport) {
      clonedViewportScroll = {
        top: sourceViewport.scrollTop,
        left: sourceViewport.scrollLeft,
      };
    }
    snapshot.appendChild(clone);
  }
  resizeSnapshot = snapshot;
  container.value.appendChild(snapshot);
  if (clonedViewportScroll) {
    const viewport = snapshot.querySelector<HTMLElement>(".xterm-viewport");
    if (viewport) {
      viewport.scrollTop = clonedViewportScroll.top;
      viewport.scrollLeft = clonedViewportScroll.left;
    }
  }
  return true;
}

function disposeResizeSnapshot() {
  if (resizeApplyFrame !== undefined) cancelAnimationFrame(resizeApplyFrame);
  if (resizeReleaseFrame !== undefined)
    cancelAnimationFrame(resizeReleaseFrame);
  resizeApplyFrame = undefined;
  resizeReleaseFrame = undefined;
  clearTimeout(resizeReleaseTimer);
  resizeReleaseTimer = undefined;
  resizeSnapshot?.remove();
  resizeSnapshot = undefined;
  resizeSnapshotDeadline = 0;
  resizeFollowingBottom = false;
  resizeAwaitingRemoteOutput = false;
  resizeRemoteOutputSeen = false;
  floatingResize = undefined;
}

function settleFloatingResize() {
  if (floatingResize?.acknowledged && floatingResize.outputSeen &&
    floatingResize.rendered && !pendingWrites && !floatingResize.releaseScheduled) {
    floatingResize.releaseScheduled = true;
    releaseResizeSnapshot(100);
  }
}

function releaseResizeSnapshot(delay = 0) {
  if (!resizeSnapshot) return;
  clearTimeout(resizeReleaseTimer);
  const remaining = Math.max(0, resizeSnapshotDeadline - performance.now());
  resizeReleaseTimer = window.setTimeout(() => {
    resizeReleaseTimer = undefined;
    resizeReleaseFrame = requestAnimationFrame(() => {
      resizeReleaseFrame = requestAnimationFrame(() => {
        // Wait for queued writes and their renderer frame, with a finite
        // fallback for silent shells, old servers, and disconnected clients.
        if (floatingResize && performance.now() < resizeSnapshotDeadline &&
          (!floatingResize.acknowledged || !floatingResize.outputSeen ||
            !floatingResize.rendered || pendingWrites)) {
          releaseResizeSnapshot(50);
          return;
        }
        disposeResizeSnapshot();
      });
    });
  }, Math.min(delay, remaining));
}

function fitTerminal() {
  if (!props.visible || !fit || !terminal || !container.value) return;
  if (props.floating && props.resizeSuspended) return;
  if (pendingWrites) {
    resizeAfterWrite = true;
    return;
  }
  try {
    const dimensions = fit.proposeDimensions();
    if (!dimensions || dimensions.cols < 2 || dimensions.rows < 1) return;
    const keepBottom = !historyLocked.value && isAtBottom();
    if (
      dimensions.cols === terminal.cols &&
      dimensions.rows === terminal.rows
    ) {
      if (keepBottom) terminal.scrollToBottom();
      sendTerminalSize();
      if (props.floating && !floatingResize) disposeResizeSnapshot();
      return;
    }
    const applyResize = () => {
      resizeApplyFrame = undefined;
      if (!terminal) return disposeResizeSnapshot();
      if (props.floating && (!props.visible || props.resizeSuspended)) return disposeResizeSnapshot();
      if (pendingWrites) {
        resizeAfterWrite = true;
        return;
      }
      clearTimeout(resizeReleaseTimer);
      resizeReleaseTimer = undefined;
      if (resizeReleaseFrame !== undefined)
        cancelAnimationFrame(resizeReleaseFrame);
      resizeReleaseFrame = undefined;
      resizeFollowingBottom = Boolean(resizeSnapshot && keepBottom);
      resizeSnapshotDeadline = resizeSnapshot ? performance.now() + (props.floating ? 1000 : 700) : 0;
      resizeRemoteOutputSeen = false;
      floatingResize = props.floating && resizeSnapshot ? {
        cols: dimensions.cols, rows: dimensions.rows, version: remoteGeometryVersion + 1,
        acknowledged: false, outputSeen: false, rendered: false, releaseScheduled: false,
      } : undefined;
      terminal.resize(dimensions.cols, dimensions.rows);
      if (keepBottom) terminal.scrollToBottom();
      clearTimeout(resizeSocketTimer);
      if (props.floating) {
        // Keep the local grid change and PTY request in the same JS turn;
        // do not admit another old-width output event during an 80 ms gap.
        sendTerminalSize();
        releaseResizeSnapshot(1000);
      } else {
        resizeSocketTimer = window.setTimeout(() => {
          resizeAwaitingRemoteOutput = Boolean(resizeSnapshot);
          sendTerminalSize();
          releaseResizeSnapshot(320);
        }, 80);
      }
      terminal.refresh(0, Math.max(0, terminal.rows - 1));
    };
    if (captureResizeSnapshot())
      resizeApplyFrame = requestAnimationFrame(applyResize);
    else applyResize();
  } catch {}
}
function resize() {
  if (!props.visible || !fit || !terminal) return;
  if (props.floating && props.resizeSuspended) return;
  // Pane dragging and history replay can both trigger many layout changes.
  // Let the container move first and perform one terminal reflow afterward.
  if (document.body.classList.contains("is-resizing-panes") || replaying)
    return;
  clearTimeout(resizeSettleTimer);
  if (resizeFrame !== undefined) cancelAnimationFrame(resizeFrame);
  if (resizeApplyFrame !== undefined) cancelAnimationFrame(resizeApplyFrame);
  resizeSettleTimer = window.setTimeout(() => {
    nextTick(() => {
      resizeFrame = requestAnimationFrame(fitTerminal);
    });
  }, 90);
}
function requestControl() {
  if (socket?.readyState === WebSocket.OPEN && !controlRequestPending) {
    controlRequestPending = true;
    socket.send(JSON.stringify({ type: "request_control" }));
  }
}
function toggleControl() {
  if (socket?.readyState !== WebSocket.OPEN) return;
  socket.send(
    JSON.stringify({
      type: controller.value ? "release_control" : "request_control",
    }),
  );
}
function sendKey(key: string) {
  void sendInput(key);
}
function modifiedKey(data: string) {
  if (!props.mobileCtrl && !props.mobileAlt) return data;
  const arrows: Record<string, string> = {
    "\x1b[A": "A",
    "\x1b[B": "B",
    "\x1b[C": "C",
    "\x1b[D": "D",
    "\x1b[H": "H",
    "\x1b[F": "F",
  };
  const suffix = arrows[data];
  let output = data;
  if (suffix) {
    const modifier = 1 + (props.mobileAlt ? 2 : 0) + (props.mobileCtrl ? 4 : 0);
    output = `\x1b[1;${modifier}${suffix}`;
  } else {
    if (props.mobileCtrl && data.length === 1) {
      const code = data.toUpperCase().charCodeAt(0);
      if (code >= 64 && code <= 95) output = String.fromCharCode(code & 31);
      else if (data === "?") output = "\x7f";
      else if (data === " ") output = "\x00";
    }
    if (props.mobileAlt) output = "\x1b" + output;
  }
  emit("modifiersUsed");
  return output;
}
function sendModifiedKey(key: string) {
  sendKey(modifiedKey(key));
}
function findNext() {
  if (searchText.value) {
    scrollingSelection?.clear();
    search?.findNext(searchText.value, { caseSensitive: false });
  }
}
function focus() {
  terminal?.focus();
}
function restoreTerminalFocus() {
  nextTick(() => {
    requestAnimationFrame(() => {
      if (!disposed && props.visible && container.value?.isConnected) {
        terminal?.focus();
      }
    });
  });
}
function previewTerminalLink(event: MouseEvent, value: string) {
  event.preventDefault();
  try {
    const parsed = new URL(value);
    if (parsed.protocol !== "http:" && parsed.protocol !== "https:")
      throw new Error();
    linkPreviewURL.value = parsed.href;
    linkPreviewOpen.value = true;
  } catch {
    ElMessage.warning("无法识别此链接");
  }
}
function remoteImagePath(value: string) {
  const trimmed = value.trim().replace(/^['"`]|['"`]$/g, "");
  if (trimmed.startsWith("file://")) {
    try {
      return decodeURIComponent(new URL(trimmed).pathname);
    } catch {
      return "";
    }
  }
  if (trimmed.startsWith("/")) return trimmed;
  if (trimmed.startsWith("~/")) return trimmed;
  const base = currentDirectory.replace(/\/+$/, "");
  return base ? `${base}/${trimmed}` : trimmed;
}
function clearInlineImagePreview() {
  inlineImagePreview.value = undefined;
  inlineImagePreviewLoaded.value = false;
}
function updateInlineImagePreview() {
  inlineImagePreviewFrame = undefined;
  if (!terminal || !container.value || !props.visible) return clearInlineImagePreview();
  const panel = detectTerminalImagePanel(terminal);
  if (!panel) {
    inlineImagePreviewFailedPath = "";
    return clearInlineImagePreview();
  }
  if (!panel.path.startsWith("/") && !panel.path.startsWith("~/") &&
      !currentDirectory && !inlineImageDirectoryPending) {
    inlineImageDirectoryPending = true;
    api<{ path: string }>(`/api/sessions/${encodeURIComponent(props.session.id)}/directory`)
      .then((result) => { currentDirectory = result.path; })
      .catch(() => {})
      .finally(() => {
        inlineImageDirectoryPending = false;
        scheduleInlineImagePreview();
      });
  }
  const path = remoteImagePath(panel.path);
  if (!path || inlineImagePreviewFailedPath === path) return clearInlineImagePreview();
  const screen = terminal.element?.querySelector<HTMLElement>(".xterm-screen");
  if (!screen) return clearInlineImagePreview();
  const canvasBox = container.value.getBoundingClientRect();
  const screenBox = screen.getBoundingClientRect();
  if (!screenBox.width || !screenBox.height) return clearInlineImagePreview();
  const cellWidth = screenBox.width / terminal.cols;
  const cellHeight = screenBox.height / terminal.rows;
  const changed = inlineImagePreview.value?.path !== path;
  if (changed) {
    inlineImagePreviewGeneration++;
    inlineImagePreviewLoaded.value = false;
  }
  const source = changed
    ? `/api/sftp/${encodeURIComponent(props.session.hostID)}/preview-image?path=${encodeURIComponent(path)}&session=${encodeURIComponent(props.session.id)}&preview=${inlineImagePreviewGeneration}`
    : inlineImagePreview.value!.source;
  inlineImagePreview.value = {
    path,
    name: panel.name,
    source,
    style: {
      left: `${screenBox.left - canvasBox.left + panel.startColumn * cellWidth}px`,
      top: `${screenBox.top - canvasBox.top + panel.startRow * cellHeight}px`,
      width: `${Math.max(cellWidth, (panel.endColumn - panel.startColumn) * cellWidth)}px`,
      height: `${Math.max(cellHeight, (panel.endRow - panel.startRow) * cellHeight)}px`,
      "--inline-image-background": terminalXtermTheme(props.preferences.terminalTheme).background || props.preferences.background,
    },
  };
}
function scheduleInlineImagePreview() {
  if (inlineImagePreviewFrame !== undefined) return;
  inlineImagePreviewFrame = requestAnimationFrame(updateInlineImagePreview);
}
function handleInlineImageError() {
  if (inlineImagePreview.value) inlineImagePreviewFailedPath = inlineImagePreview.value.path;
  clearInlineImagePreview();
}
async function previewTerminalImage(event: MouseEvent, value: string) {
  event.preventDefault();
  if (!currentDirectory && props.session.sessionMode === "tmux") {
    try {
      const result = await api<{ path: string }>(
        `/api/sessions/${encodeURIComponent(props.session.id)}/directory`,
      );
      currentDirectory = result.path;
    } catch {}
  }
  const path = remoteImagePath(value);
  if (!path) return ElMessage.warning("无法识别图片路径");
  imagePreviewFile.value = { name: path.split("/").pop() || value, path };
  imagePreviewSource.value = `/api/sftp/${encodeURIComponent(props.session.hostID)}/preview-image?path=${encodeURIComponent(path)}&session=${encodeURIComponent(props.session.id)}`;
  imagePreviewOpen.value = true;
}
function activateTerminalLink(event: MouseEvent, value: string, kind: "url" | "image") {
  if (kind === "image") void previewTerminalImage(event, value);
  else previewTerminalLink(event, value);
}
async function copyTerminalLink() {
  try {
    await navigator.clipboard.writeText(linkPreviewURL.value);
    ElMessage.success("链接已复制");
  } catch {
    const input = document.createElement("textarea");
    input.value = linkPreviewURL.value;
    input.style.position = "fixed";
    input.style.opacity = "0";
    document.body.appendChild(input);
    input.select();
    const copied = document.execCommand("copy");
    input.remove();
    if (copied) ElMessage.success("链接已复制");
    else ElMessage.error("浏览器禁止访问剪贴板");
  }
}
function openTerminalLink() {
  const popup = window.open();
  if (!popup) return ElMessage.warning("浏览器阻止了新标签页");
  popup.opener = null;
  popup.location.href = linkPreviewURL.value;
}
async function sendInput(data: string, options: { confirmPaste?: boolean } = {}) {
  if (!data) return;
  if (
    options.confirmPaste !== false && props.preferences.pasteGuard &&
    (data.includes("\n") || data.includes("\r")) &&
    data.length > 2
  ) {
    try {
      await ElMessageBox.confirm(
        `即将向远程终端粘贴 ${data.split(/\r\n|\r|\n/).length} 行内容。`,
        "确认多行粘贴",
        {
          confirmButtonText: "发送",
          cancelButtonText: "取消",
          type: "warning",
        },
      );
    } catch {
      return;
    } finally {
      restoreTerminalFocus();
    }
  }
  if (!controller.value || socket?.readyState !== WebSocket.OPEN) {
    const wasEmpty = pendingControlInput.length === 0;
    pendingControlInput = (pendingControlInput + data).slice(0, 128 * 1024);
    if (!controller.value) {
      requestControl();
      if (wasEmpty) ElMessage.info("正在取得终端控制权，输入已暂存");
    }
    return;
  }
  sendInputNow(data);
}

function sendInputNow(data: string) {
  if (!data || socket?.readyState !== WebSocket.OPEN || !controller.value)
    return;
  // A TUI receives the complete mouse press/move/release sequence while the
  // user drags. Those reports are input, not output-follow intent, and must not
  // scroll a locally selected viewport to the bottom mid-gesture.
  if (!scrollingSelection?.dragging) {
    scrollingSelection?.clear();
    resumeOutputFollow();
  }
  emit("attention", props.session.id, "clear");
  socket.send(JSON.stringify({ type: "input", data: bytesToBase64(data) }));
}

function flushPendingInput() {
  if (!pendingControlInput || !controller.value) return;
  const data = pendingControlInput;
  pendingControlInput = "";
  sendInputNow(data);
}
function pasteThroughTerminal(text: string) {
  if (!terminal) return void sendInput(text);
  const multiline = /[\r\n]/.test(text);
  if (multiline && !terminal.modes.bracketedPasteMode) {
    // Some TUIs (including Codex) can be ready for bracketed paste before
    // xterm has observed their mode switch. Keep the whole paste atomic.
    void sendInput(bracketedPasteData(text));
    return;
  }
  // xterm normalizes line endings and adds bracketed-paste markers only when
  // the remote application has enabled that terminal mode (used by Codex).
  pasting = true;
  try {
    terminal.paste(text);
  } finally {
    pasting = false;
  }
}
function isBracketedPaste(data: string) {
  return data.startsWith("\x1b[200~") && data.endsWith("\x1b[201~");
}
function bracketedPasteData(text: string) {
  const normalized = text.replace(/\r\n?|\n/g, "\r");
  return `\x1b[200~${normalized}\x1b[201~`;
}
function handleTerminalPaste(event: ClipboardEvent) {
  const files = terminalClipboardFiles(event.clipboardData);
  if (files.length) {
    event.preventDefault();
    event.stopImmediatePropagation();
    void pasteTerminalFiles(files);
    return;
  }
  const text = event.clipboardData?.getData("text/plain");
  if (text == null) return;
  event.preventDefault();
  event.stopImmediatePropagation();
  pasteThroughTerminal(text);
}
async function pasteTerminalFiles(files: File[]) {
  if (!connected.value || !controller.value || !props.session.hostID) {
    ElMessage.warning("请先连接终端并取得控制权后再粘贴文件");
    return;
  }
  if (filePasteAbort) {
    ElMessage.info("文件正在上传，请稍候再粘贴");
    return;
  }
  const abort = new AbortController();
  filePasteAbort = abort;
  const originalSocket = socket;
  const uploaded: string[] = [];
  const uploadMessage = ref("正在准备上传文件…");
  const notice = ElMessage({ message: () => h("span", uploadMessage.value), duration: 0, type: "info" });
  try {
    let directory = currentDirectory;
    if (props.session.sessionMode === "tmux") {
      const result = await api<{ path: string }>(`/api/sessions/${encodeURIComponent(props.session.id)}/directory`, { signal: abort.signal });
      directory = result.path;
    }
    if (!directory.startsWith("/")) {
      // Ordinary SSH may not emit OSC 7. Ask for a real remote directory
      // instead of inserting a path relative to the SFTP login directory.
      const result = await ElMessageBox.prompt("无法获取当前项目目录，请填写远程项目目录，文件会保存到其中的 clipboard 文件夹。", "粘贴文件", {
        inputPlaceholder: "/path/to/project",
        confirmButtonText: "上传",
        cancelButtonText: "取消",
        inputValidator: value => /^\/[^\x00-\x1f\x7f]*$/.test(value) || "请输入远程绝对路径",
      });
      directory = result.value;
    }
    if (/[\x00-\x1f\x7f]/.test(directory)) throw new Error("远程目录包含无效字符");
    if (disposed || abort.signal.aborted) return;
    directory = `${directory.replace(/\/+$/, "")}/clipboard`;
    const sftpBase = `/api/sftp/${encodeURIComponent(props.session.hostID)}`;
    await api(`${sftpBase}/mkdir?session=${encodeURIComponent(props.session.id)}`, {
      method: "POST", body: json({ path: directory }), signal: abort.signal,
    });
    const base = `${sftpBase}/upload`;
    const chunkSize = 8 * 1024 * 1024;
    for (const file of files) {
      const path = `${directory.replace(/\/+$/, "")}/${terminalUploadName(file)}`;
      let offset = 0;
      // Empty files still need one request to create the remote file.
      do {
        if (disposed || abort.signal.aborted) return;
        uploadMessage.value = `正在上传 ${file.name}（${file.size ? Math.floor(offset / file.size * 100) : 0}%）`;
        const end = Math.min(file.size, offset + chunkSize);
        const query = new URLSearchParams({ path, offset: String(offset), session: props.session.id });
        const result = await api<{ offset: number }>(`${base}?${query}`, {
          method: "PUT", body: file.slice(offset, end), signal: abort.signal,
        });
        if (result.offset !== end) throw new Error("上传未完成，请重试");
        offset = end;
      } while (offset < file.size);
      uploaded.push(path);
    }
  } catch (error) {
    if (!disposed && !abort.signal.aborted && error !== "cancel" && error !== "close") {
      ElMessage.error(error instanceof Error ? error.message : "文件上传失败");
    }
  } finally {
    notice.close();
    if (filePasteAbort === abort) filePasteAbort = undefined;
    if (!disposed && !abort.signal.aborted && uploaded.length) {
      if (socket === originalSocket && socket?.readyState === WebSocket.OPEN && controller.value) {
        pasteThroughTerminal(uploaded.map(terminalFileReference).join(" ") + " ");
        ElMessage.success(`已上传 ${uploaded.length} 个文件，路径已填入终端`);
      } else {
        ElMessage({ message: `文件已上传，终端连接已变化，请手动使用路径：${uploaded.join("、")}`, duration: 0, showClose: true, type: "warning" });
      }
    }
    if (!disposed) restoreTerminalFocus();
  }
}
async function copySelection() {
  const selected = captureTerminalSelection() ||
    (Date.now() - completedSelectionAt < 1500 ? completedSelectionText : "");
  if (!selected) return ElMessage.info("请先选中终端内容");
  await copyTerminalText(selected);
}
async function copyTerminalText(selected: string, automatic = false) {
  const now = Date.now();
  if (automatic && selected === lastAutomaticCopyText &&
      now - lastAutomaticCopyAt < 150)
    return;
  if (automatic) {
    lastAutomaticCopyText = selected;
    lastAutomaticCopyAt = now;
  }
  // Keep the textarea fallback inside the click/selection gesture. A Clipboard
  // API promise may reject after the browser has already consumed the user
  // activation, so waiting for that rejection makes execCommand ineffective.
  let pending: Promise<void> | undefined;
  try { pending = navigator.clipboard?.writeText(selected); }
  catch {}
  const fallbackCopied = copyWithBrowserCommand(selected);
  let clipboardCopied = false;
  try {
    await pending;
    clipboardCopied = pending !== undefined;
  } catch {}
  if (!clipboardCopied && !fallbackCopied) {
    if (!automatic) ElMessage.error("浏览器禁止访问剪贴板");
    else if (!clipboardWarningShown) {
      clipboardWarningShown = true;
      ElMessage.warning("自动复制受限，请使用终端右键菜单中的复制");
    }
    return;
  }
  clipboardWarningShown = false;
  if (!automatic) ElMessage.success("已复制");
}
function copyWithBrowserCommand(selected: string) {
  const focused = document.activeElement as HTMLElement | null;
  const input = document.createElement("textarea");
  input.value = selected;
  input.setAttribute("aria-hidden", "true");
  input.style.cssText = "position:fixed;left:-9999px;top:0;opacity:0;pointer-events:none";
  document.body.appendChild(input);
  input.focus({ preventScroll: true });
  input.select();
  input.setSelectionRange(0, selected.length);
  let copied = false;
  try { copied = document.execCommand("copy"); }
  catch {}
  finally {
    input.remove();
    focused?.focus({ preventScroll: true });
  }
  return copied;
}
function startSelectionCopy(event: MouseEvent) {
  applicationClickStart = undefined;
  if (event.button !== 0) return;
  selectingTerminalText = true;
  dragSelectionText = "";
  completedSelectionText = "";
  completedSelectionAt = 0;
  remoteSelectionText = "";
  if (event.shiftKey || event.ctrlKey || event.altKey || event.metaKey ||
      event.detail > 1 || !canBridgeApplicationMouse()) return;
  const cell = applicationMouseCell(event);
  if (cell) applicationClickStart = { ...cell, x: event.clientX, y: event.clientY };
}
function trackApplicationClick(event: MouseEvent) {
  if (applicationClickStart && Math.hypot(
    event.clientX - applicationClickStart.x, event.clientY - applicationClickStart.y,
  ) > 3) applicationClickStart = undefined;
  if (selectingTerminalText && event.buttons === 1) {
    // move() already repainted this coordinate; repainting again here doubled
    // every selection write for the whole drag.
    const selected = captureTerminalSelection();
    if (selected) dragSelectionText = selected;
  }
}
function captureTerminalSelection(event?: MouseEvent) {
  const scrolling = event ? scrollingSelection?.textAnchoredAt(event.clientX, event.clientY) : scrollingSelection?.text();
  const native = terminal?.getSelection() || "";
  const selected = native ? normalizeTerminalSelection(
    terminal!,
    native,
    conversationSelectionMode(),
  ) : scrolling || remoteSelectionText;
  return selected || "";
}
function finishSelectionCopy(event: MouseEvent) {
  if (!selectingTerminalText || event.button !== 0) return;
  selectingTerminalText = false;
  trackApplicationClick(event);
  const click = applicationClickStart;
  applicationClickStart = undefined;
  // attachScrollingSelection has already copied a model at the exact release
  // coordinate. Do not copy the same gesture a second time from native state.
  if (scrollingSelection?.text() !== undefined) return;
  // Capture the completed selection at mouseup. opencode and other TUI apps
  // may repaint before the queued Clipboard API call reads xterm again.
  const captured = captureTerminalSelection(event);
  // xterm may not have committed its final native range when this document
  // listener runs, so retain the last drag frame instead of an older copy.
  const selected = captured || dragSelectionText;
  if (selected) {
    completedSelectionText = selected;
    completedSelectionAt = Date.now();
    void copyTerminalText(selected, true);
    return;
  }
  if (click && !event.shiftKey && !event.ctrlKey && !event.altKey && !event.metaKey) {
    queueMicrotask(() => {
      if (!disposed && props.visible) sendApplicationMouse("click_application", { row: click.row, column: click.column });
    });
  }
}
function handleTerminalCopy(event: ClipboardEvent) {
  if (!event.clipboardData || !terminal) return;
  const scrolling = scrollingSelection?.text();
  const native = terminal.getSelection();
  let selected = scrolling || (native ? normalizeTerminalSelection(
    terminal,
    native,
    conversationSelectionMode(),
  ) : "");
  if (!selected && Date.now() - completedSelectionAt < 1500)
    selected = completedSelectionText;
  if (!selected) return;
  event.clipboardData.setData("text/plain", selected);
  event.preventDefault();
  event.stopImmediatePropagation();
}
function handleTerminalClipboard(value: string) {
  // OSC 52 is used by Claude Code and tmux for their own highlighted selection.
  // History replay and clipboard queries must never read or change clipboard.
  if (disposed || !props.visible || replaying || pendingReplayWrites) return true;
  const separator = value.indexOf(";");
  const encoded = separator < 0 ? "" : value.slice(separator + 1);
  if (!encoded || encoded === "?" || encoded.length > 1_400_000) return true;
  try {
    const selected = new TextDecoder().decode(base64ToBytes(encoded));
    if (selected) {
      scrollingSelection?.clear();
      remoteSelectionText = selected;
      void copyTerminalText(selected, true);
    }
  } catch {}
  return true;
}
async function pasteClipboard() {
  try {
    let text = "";
    try {
      text = await navigator.clipboard.readText();
    } catch {
      try {
        const result = await ElMessageBox.prompt(
          "浏览器无法直接读取剪贴板，请在此粘贴内容。",
          "粘贴到终端",
          {
            confirmButtonText: "发送",
            cancelButtonText: "取消",
            inputType: "textarea",
          },
        );
        text = result.value;
      } catch {
        return;
      }
    }
    pasteThroughTerminal(text);
  } finally {
    restoreTerminalFocus();
  }
}
function selectAll() {
  scrollingSelection?.clear();
  terminal?.selectAll();
  terminal?.focus();
}
function clearTerminal() {
  scrollingSelection?.clear();
  terminal?.clear();
  terminal?.focus();
}
function downloadText() {
  if (!terminal) return;
  const lines: string[] = [];
  const buffer = terminal.buffer.active;
  for (let index = 0; index < buffer.length; index++)
    lines.push(buffer.getLine(index)?.translateToString(true) || "");
  const blob = new Blob([lines.join("\n")], {
    type: "text/plain;charset=utf-8",
  });
  const link = document.createElement("a");
  link.href = URL.createObjectURL(blob);
  link.download = `${props.session.name.replace(/[^a-zA-Z0-9._-]+/g, "_") || "terminal"}-${new Date().toISOString().replace(/[:.]/g, "-")}.txt`;
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(link.href), 0);
}
function ringBell() {
  if (replaying) return;
  if (!props.visible) {
    emit("attention", props.session.id, "bell");
  }
  if (props.preferences.visualBell) {
    bellActive.value = true;
    window.setTimeout(() => (bellActive.value = false), 220);
  }
  if (props.preferences.soundBell) {
    try {
      const AudioContextClass =
        window.AudioContext || (window as any).webkitAudioContext;
      const context = new AudioContextClass(),
        oscillator = context.createOscillator(),
        gain = context.createGain();
      oscillator.frequency.value = 740;
      gain.gain.value = 0.035;
      oscillator.connect(gain);
      gain.connect(context.destination);
      oscillator.start();
      gain.gain.exponentialRampToValueAtTime(0.001, context.currentTime + 0.1);
      oscillator.stop(context.currentTime + 0.11);
    } catch {}
  }
}
function notifyOscAttention() {
  if (replaying || props.visible) return;
  emit("attention", props.session.id, "bell");
}
onMounted(() => {
  window.addEventListener("offline", networkLost); window.addEventListener("online", networkRestored);
  terminal = new Terminal({
    cols: initialTerminalDimensions.cols,
    rows: initialTerminalDimensions.rows,
    cursorBlink: props.preferences.cursorBlink,
    cursorStyle: props.preferences.cursorStyle,
    fontSize: props.preferences.fontSize,
    lineHeight: props.preferences.lineHeight,
    fontFamily: terminalFontFamily,
    fontWeight: props.preferences.fontWeight,
    letterSpacing: props.preferences.letterSpacing,
    theme: terminalXtermTheme(props.preferences.terminalTheme),
    // Keep local history for ordinary SSH and read-only views. tmux
    // controllers browse the remote history to avoid redraw artifacts.
    scrollback: 100000,
    scrollOnUserInput: true,
    // Native mouse reporting already sends one report per wheel event. Lower
    // sensitivity can swallow reversed gestures through fractional carryover.
    scrollSensitivity: 1,
    // A short duration keeps normal output smooth without making fast TUI
    // updates visibly lag behind the remote session.
    // Streamed output should follow immediately; animated scrolling is
    // reserved for an explicit jump to the latest output.
    smoothScrollDuration: 0,
    allowProposedApi: false,
  });
  fit = new FitAddon();
  search = new SearchAddon();
  terminal.loadAddon(fit);
  if (!nativeTerminalText) terminal.loadAddon(new CanvasAddon());
  terminal.loadAddon(search);
  terminal.open(container.value!);
  terminalLinkProvider = terminal.registerLinkProvider(
    createTerminalLinkProvider(terminal, activateTerminalLink),
  );
  scrollingSelection = attachScrollingSelection(terminal, {
    selectable: () => connected.value && !replaying,
    canScroll: () => connected.value && !replaying &&
      socket?.readyState === WebSocket.OPEN &&
      (props.session.sessionMode === "normal" || controller.value),
    visible: () => props.visible && !disposed,
    tmuxHistory: () => props.session.sessionMode === "tmux" && remoteHistoryMode.value,
    applicationScreen: conversationSelectionMode,
    copy: (text) => {
      completedSelectionText = text;
      completedSelectionAt = Date.now();
      void copyTerminalText(text, true);
    },
    newline: nativeTerminalText ? "\r\n" : "\n",
    scroll: (lines) => {
      if (applicationAlternateScreen.value) {
        socket?.send(JSON.stringify({ type: "scroll_application", lines,
          row: Math.max(1, Math.floor(terminal!.rows / 3)),
          column: Math.max(1, Math.floor(terminal!.cols / 2)) }));
      } else if (props.session.sessionMode === "tmux") sendRemoteHistoryScroll(lines);
      else {
        terminal?.scrollLines(lines);
        return true;
      }
    },
  });
  terminal.attachCustomKeyEventHandler((event) => {
    const selected = scrollingSelection?.text();
    if (selected && (event.ctrlKey || event.metaKey) && event.key.toLowerCase() === "c") {
      event.preventDefault();
      if (event.type === "keydown") void copyTerminalText(selected);
      return false;
    }
    return handleTerminalKeyEvent(event, () => {
      void sendInput(terminalNewlineInput, { confirmPaste: false });
    });
  });
  // Honor scroll regions and screen switches so TUI redraws keep their
  // cursor positions. tmux history is reached through the remote scrollbar.
  fitTerminal();
  if (status.value === "creating")
    writeConnectionNotice("正在建立 SSH 连接，请稍候…");
  rememberTerminalDimensions(terminal.cols, terminal.rows);
	terminalTextarea = terminal.textarea || undefined;
	terminalTextarea?.addEventListener("paste", handleTerminalPaste, true);
  container.value?.addEventListener("mousedown", startSelectionCopy, true);
  container.value?.addEventListener("copy", handleTerminalCopy, true);
  container.value?.addEventListener("mousemove", updateApplicationButtonHover);
  container.value?.addEventListener("mouseleave", clearApplicationButtonHover);
  document.addEventListener("mouseup", finishSelectionCopy);
  document.addEventListener("mousemove", trackApplicationClick);
  terminal.parser.registerOscHandler(52, handleTerminalClipboard);
  terminal.parser.registerOscHandler(7, (value) => {
    try {
      const url = new URL(value);
      if (url.protocol !== "file:") return false;
      currentDirectory = decodeURIComponent(url.pathname);
      emit("directory", props.session.id, currentDirectory);
      return true;
    } catch {
      return false;
    }
  });
  terminal.parser.registerOscHandler(9, (value) => {
    if (!value || value.startsWith("4;")) return false;
    notifyOscAttention();
    return true;
  });
  terminal.parser.registerOscHandler(777, (value) => {
    if (!value.startsWith("notify;")) return false;
    notifyOscAttention();
    return true;
  });
  terminal.onScroll(() => {
    if (smoothScrolling) return;
    historyLocked.value = !isAtBottom();
    if (!historyLocked.value) hasNewOutput.value = false;
        newOutputCount.value = 0;
  });
  terminal.buffer.onBufferChange(buffer => {
    // Alternate-screen applications redraw the viewport before xterm invokes
    // terminal.write's completion callback. Keep a scrolling selection alive
    // until that callback has given it the complete new screen.
    if (!scrollingSelection?.dragging && !scrollingSelection?.waiting) scrollingSelection?.clear();
    localAlternateScreen.value = buffer.type === "alternate";
  });
  terminal.onResize(({ cols, rows }) => {
    scrollingSelection?.clear();
    rememberTerminalDimensions(cols, rows);
    scheduleInlineImagePreview();
  });
  terminal.onRender(() => {
    if (floatingResize?.outputSeen) {
      floatingResize.rendered = true;
      settleFloatingResize();
    }
  });
  terminal.attachCustomWheelEventHandler(handleTerminalWheel);
  terminal.onTitleChange((title) => {
    terminalTitle = title.replace(/[\u0000-\u001f\u007f]/g, "").slice(0, 80);
    emit("title", props.session.id, terminalTitle);
    updateConversationMode();
  });
	terminal.onBell(ringBell);
	terminal.onData(async (data) => {
		if (isReplayProtocolResponse(data)) return;
		if (props.session.sessionMode === "tmux" && !remoteMouseCapture.value && isMouseReportInput(data)) return;
		await sendInput(pasting || isBracketedPaste(data) ? data : modifiedKey(data));
	});
  observer = new ResizeObserver(resize);
  observer.observe(container.value!);
  window.addEventListener("pagehide", handlePageHide);
  window.addEventListener("pageshow", handlePageShow);
  ensureAttached();
});

watch(
  () => [props.floating, props.resizeSuspended, props.visible] as const,
  ([floating, suspended, visible], [wasFloating]) => {
    if (!floating && !wasFloating) return;
    clearTimeout(resizeSettleTimer);
    clearTimeout(resizeSocketTimer);
    if (resizeFrame !== undefined) cancelAnimationFrame(resizeFrame);
    disposeResizeSnapshot();
    if (visible && !(floating && suspended)) nextTick(resize);
  },
);

watch(
  [applicationAlternateScreen, remoteHistoryMode, controller, connected, () => props.visible],
  () => {
    if (!props.visible) clearApplicationButtonHover();
    else updateApplicationButtonHover();
    scheduleInlineImagePreview();
  },
);

watch(
  () => props.visible,
  (visible) => {
    if (visible) {
          emit("attention", props.session.id, "clear");
      resize();
    }
  },
);
watch(
  () => [
    props.preferences.fontSize,
    props.preferences.lineHeight,
    props.preferences.fontWeight,
    props.preferences.letterSpacing,
  ] as const,
  ([fontSize, lineHeight, fontWeight, letterSpacing]) => {
    if (terminal) {
      terminal.options.fontSize = fontSize;
      terminal.options.lineHeight = lineHeight;
      terminal.options.fontWeight = fontWeight;
      terminal.options.letterSpacing = letterSpacing;
      resize();
    }
  },
);
watch(
  () => [props.preferences.cursorStyle, props.preferences.cursorBlink] as const,
  ([cursorStyle, cursorBlink]) => {
    if (terminal) {
      terminal.options.cursorStyle = cursorStyle;
      terminal.options.cursorBlink = cursorBlink;
    }
  },
);
watch(
  () => props.preferences.terminalTheme,
  (id) => {
    const theme = terminalXtermTheme(id);
    // Repaint existing cells, including the preview shown during restoration.
    // A color change does not change terminal geometry or need a remote resize.
    for (const instance of [terminal, replayPreviewTerminal]) {
      if (!instance) continue;
      instance.options.theme = theme;
      instance.refresh(0, instance.rows - 1);
    }
    if (replayPreviewHost) replayPreviewHost.style.backgroundColor = theme.background;
    sendTerminalTheme();
    scheduleInlineImagePreview();
  },
);
onBeforeUnmount(() => {
  window.removeEventListener("offline", networkLost); window.removeEventListener("online", networkRestored);
  disposed = true;
  scrollingSelection?.dispose();
  filePasteAbort?.abort();
  container.value?.removeEventListener("mousedown", startSelectionCopy, true);
  container.value?.removeEventListener("copy", handleTerminalCopy, true);
  container.value?.removeEventListener("mousemove", updateApplicationButtonHover);
  container.value?.removeEventListener("mouseleave", clearApplicationButtonHover);
  clearApplicationButtonHover();
  document.removeEventListener("mouseup", finishSelectionCopy);
  document.removeEventListener("mousemove", trackApplicationClick);
  window.removeEventListener("pagehide", handlePageHide);
  window.removeEventListener("pageshow", handlePageShow);
  clearTimeout(reconnectTimer);
  clearTimeout(resizeSettleTimer);
	clearTimeout(resizeSocketTimer);
	clearTimeout(historySendTimer);
	clearTimeout(historyAckTimer);
	clearTimeout(historyRefreshTimer);
  clearInterval(heartbeatTimer);
	if (resizeFrame !== undefined) cancelAnimationFrame(resizeFrame);
	if (streamOutputFrame !== undefined) clearTimeout(streamOutputFrame);
	streamOutputFrame = undefined;
	streamOutputQueue = [];
	if (historyPositionFrame !== undefined)
		cancelAnimationFrame(historyPositionFrame);
	disposeHistoryTransitionSnapshot();
	disposeResizeSnapshot();
  if (scrollFrame !== undefined) cancelAnimationFrame(scrollFrame);
	if (inlineImagePreviewFrame !== undefined) cancelAnimationFrame(inlineImagePreviewFrame);
	observer?.disconnect();
	disposeReplayPreview();
	terminalTextarea?.removeEventListener("paste", handleTerminalPaste, true);
  terminalLinkProvider?.dispose();
  terminalLinkProvider = undefined;
	socket?.close();
  terminal?.dispose();
});
defineExpose({
  resize,
  focus,
  currentDirectory: () => currentDirectory,
  sendKey,
  sendModifiedKey,
  sendInput,
  copySelection,
  pasteClipboard,
  selectAll,
  clearTerminal,
  downloadText,
});
</script>

<template>
  <section
    class="terminal-pane"
    :class="{ inactive: !visible, 'terminal-bell': bellActive }"
    :style="{ backgroundColor: preferences.background }"
  >
    <div class="terminal-statusbar">
      <div class="status-left">
        <span class="status-dot" :class="status"></span
        ><strong>{{ session.name }}</strong
        ><span>{{ statusLabel }}</span
        ><span
          v-if="terminalLatency !== undefined && latencyTone !== 'good'"
          class="terminal-latency"
          :class="latencyTone"
          title="终端网络往返延迟"
          >{{ terminalLatency }} ms</span
        >
      </div>
      <div class="terminal-tools">
        <el-tooltip :content="controller ? '释放控制权' : '请求控制权'"
          ><button
            class="icon-btn terminal-control-button"
            :class="{ active: controller }"
            @click="toggleControl"
          >
            <component
              :is="controller ? KeyboardOff : Keyboard"
              :size="15"
            /></button
        ></el-tooltip>
        <el-tooltip content="搜索终端"
          ><button class="icon-btn terminal-search-button" aria-label="搜索终端" @click="searchOpen = !searchOpen">
            <Search :size="15" /></button
        ></el-tooltip>
        <el-tooltip v-if="closable" content="终止并关闭"
          ><button class="icon-btn pane-close" @click="emit('close')">
            <X :size="15" /></button
        ></el-tooltip>
      </div>
    </div>
    <div v-if="searchOpen" class="terminal-search">
      <el-input
        v-model="searchText"
        size="small"
        placeholder="搜索"
        @keyup.enter="findNext"
      /><el-button size="small" @click="findNext">下一个</el-button>
    </div>
    <div v-if="networkOffline || (!connected && status === 'reconnecting' && !connectionRecoveryOpen)" class="terminal-reconnect-strip" role="status" aria-live="polite"><span>{{ networkOffline ? '网络已断开，恢复后自动重连' : '正在恢复连接，终端内容已保留…' }}</span><button v-if="!networkOffline" type="button" @click="ensureAttached">重试连接</button></div>
    <div v-if="!controller && connected" class="readonly-banner">
      <Eye :size="14" /> 只读观看，点击键盘图标请求控制
    </div>
		<div class="terminal-stage">
      <TerminalResourceStrip :hostID="session.hostID" :sessionID="session.id" :active="visible && connected" />
			<div
				ref="container"
				class="terminal-canvas"
				:class="{
					'has-remote-history': showRemoteHistoryScrollbar,
					'has-application-history': applicationAlternateScreen,
					'application-button-hover': applicationButtonHovered,
					'is-browsing-history': remoteHistoryMode,
				}"
			></div>
			<div
				v-if="inlineImagePreview"
				class="terminal-inline-image-preview"
				:class="{ loaded: inlineImagePreviewLoaded }"
				:style="inlineImagePreview.style"
				aria-hidden="true"
			>
				<img
					:src="inlineImagePreview.source"
					:alt="inlineImagePreview.name"
					@load="inlineImagePreviewLoaded = true"
					@error="handleInlineImageError"
				/>
			</div>
			<div
				v-if="showRemoteHistoryScrollbar"
				class="terminal-history-scrollbar"
				role="scrollbar"
				aria-orientation="vertical"
				:aria-valuemin="0"
				:aria-valuemax="remoteHistorySize"
				:aria-valuenow="remoteHistoryPosition"
				tabindex="0"
				@pointerdown="startRemoteHistoryDrag"
				@pointermove="moveRemoteHistoryDrag"
				@pointerup="finishRemoteHistoryDrag"
				@pointercancel="finishRemoteHistoryDrag"
				@keydown.up.prevent="sendRemoteHistoryScroll(-3)"
				@keydown.down.prevent="sendRemoteHistoryScroll(3)"
				@keydown.page-up.prevent="sendRemoteHistoryScroll(-20)"
				@keydown.page-down.prevent="sendRemoteHistoryScroll(20)"
				@keydown.home.prevent="jumpRemoteHistory(0)"
				@keydown.end.prevent="jumpRemoteHistory(remoteHistorySize)"
			>
				<span
					class="terminal-history-scrollbar-thumb"
					:style="remoteHistoryThumbStyle"
				></span>
			</div>
		</div>
    <button
      v-if="historyLocked && hasNewOutput"
      class="terminal-new-output"
      title="跳转到最新输出"
      @click="resumeOutputFollow(true)"
    >
      <ArrowDown :size="14" />
      <span>{{ newOutputCount > 0 ? `有新输出（${newOutputCount}）` : '有新输出' }}</span>
    </button>
    <div v-if="!connected && statusMessage && !connectionRecoveryOpen" class="terminal-error">
      <strong>{{ statusLabel }}</strong
      ><span>{{ statusMessage }}</span
      ><el-button size="small" @click="ensureAttached">{{ status === 'host_key_required' ? '确认主机指纹' : status === 'auth_required' ? '输入凭据' : '重新连接' }}</el-button>
    </div>
    <el-dialog
      v-model="linkPreviewOpen"
      class="terminal-link-dialog"
      title="扫描二维码"
      width="min(420px, calc(100vw - 28px))"
      append-to-body
      destroy-on-close
      @closed="restoreTerminalFocus"
    >
      <div class="terminal-link-preview">
        <div class="terminal-link-qr">
          <QrcodeVue
            v-if="linkPreviewURL"
            :value="linkPreviewURL"
            :size="232"
            level="L"
            render-as="svg"
            background="#ffffff"
            foreground="#111318"
          />
        </div>
        <strong>{{ linkPreviewHost }}</strong>
        <code :title="linkPreviewURL">{{ linkPreviewURL }}</code>
      </div>
      <template #footer>
        <el-button :icon="Copy" @click="copyTerminalLink">复制链接</el-button>
        <el-button :icon="ExternalLink" @click="openTerminalLink"
          >浏览器打开</el-button
        >
      </template>
    </el-dialog>
    <ImagePreviewDialog
      v-model="imagePreviewOpen"
      :source="imagePreviewSource"
      :host-id="session.hostID"
      :session-id="session.id"
      :file="imagePreviewFile"
    />
  </section>
</template>

<style scoped>
.terminal-canvas.application-button-hover :deep(.xterm),
.terminal-canvas.application-button-hover :deep(.xterm-screen),
.terminal-canvas.application-button-hover :deep(.xterm-viewport) {
  cursor: pointer;
}
.terminal-inline-image-preview {
  position: absolute;
  z-index: 4;
  display: grid;
  place-items: center;
  overflow: hidden;
  pointer-events: none;
  background: transparent !important;
}
.terminal-inline-image-preview.loaded {
  background: var(--inline-image-background) !important;
}
.terminal-inline-image-preview img {
  display: block;
  width: 100%;
  height: 100%;
  object-fit: contain;
  opacity: 0;
}
.terminal-inline-image-preview.loaded img {
  opacity: 1;
}
</style>

<style scoped>
.terminal-reconnect-strip {
  position: absolute;
  top: 32px;
  left: 0;
  right: 0;
  z-index: 6;
  display: flex;
  align-items: center;
  gap: 8px;
  min-height: 27px;
  box-sizing: border-box;
  padding: 5px 10px;
  border-bottom: 1px solid var(--line);
  color: var(--muted);
  background: color-mix(in srgb, var(--surface) 94%, transparent);
  font-size: 11px;
}
.terminal-reconnect-strip > span { flex: 1; min-width: 0; }
.terminal-reconnect-strip button { border: 0; background: transparent; color: var(--accent); font: inherit; cursor: pointer; padding: 2px; }
</style>
