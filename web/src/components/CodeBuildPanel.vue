<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from "vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { ChevronRight, Copy, ExternalLink, Hammer, Play, RefreshCw, Rocket, Square } from "@lucide/vue";
import {
  buildRunCommand, ciWebURL, detectPipeline, isReleaseJob, jobScript, parseGithubWorkflow,
  parseGitlabPipeline, parseLogLocation, parsePipelineConfig, remoteTriggerCommand, stageRank, stripAnsi,
  type Pipeline, type PipelineJob,
} from "../buildPipeline";
import { createRemoteFiles, isRemoteFileMissing, relativeRemotePath } from "../remoteFiles";

const props = defineProps<{
  hostID: string;
  sessionID: string;
  rootPath: string;
  repoRoot?: string;
  branch: string;
  remoteURL?: string;
  commit?: string;
  visible: boolean;
  locked?: boolean;
}>();
const emit = defineEmits<{ open: [path: string, line: number, column: number] }>();

type RunState = "idle" | "running" | "success" | "failure" | "canceled";
type JobRun = {
  state: RunState;
  lines: string[];
  partial: string;
  requestID: string;
  cancelCommand: string;
  startedAt: number;
  finishedAt?: number;
};
type AgentMessage = {
  type?: string;
  requestID?: string;
  delta?: string;
  message?: string;
  output?: string;
  success?: boolean;
  error?: string;
};

const pipelines = ref<Pipeline[]>([]);
const selectedID = ref("");
const pipelineProblems = ref<string[]>([]);
const loading = ref(false);
const loaded = ref(false);
const error = ref("");
const releaseOpen = ref(false);
const expanded = reactive<Record<string, boolean>>({});
const runs = reactive<Record<string, JobRun>>({});
const nowTick = ref(Date.now());
const logElements = new Map<string, HTMLElement>();
const pending = new Map<string, { run: JobRun; job: PipelineJob }>();
let loadToken = 0;
let timer: number | undefined;
let scrollFrame = 0;
let disposed = false;
let socket: WebSocket | undefined;
let socketReady: Promise<WebSocket> | undefined;
let socketHost = "";
let readyReject: ((cause: Error) => void) | undefined;

const pipelineRoot = computed(() => (props.repoRoot || props.rootPath || "/").replace(/\/+$/, "") || "/");
const activePipeline = computed(() => pipelines.value.find(item => item.id === selectedID.value) || pipelines.value[0]);
const stages = computed(() => {
  const pipeline = activePipeline.value;
  if (!pipeline) return [] as Array<{ name: string; jobs: PipelineJob[] }>;
  const grouped = new Map<string, PipelineJob[]>();
  for (const job of pipeline.jobs) {
    if (isReleaseJob(job)) continue;
    const list = grouped.get(job.stage) || [];
    list.push(job);
    grouped.set(job.stage, list);
  }
  return [...grouped.entries()]
    .map(([name, jobs]) => ({ name, jobs }))
    .sort((left, right) => stageRank(left.name) - stageRank(right.name));
});
const releaseJobs = computed(() => (activePipeline.value?.jobs || []).filter(isReleaseJob));
const remoteJob = computed(() => {
  const pipeline = activePipeline.value;
  if (!pipeline) return null;
  return remoteTriggerCommand(pipeline, props.branch, "remote");
});
const ciURL = computed(() => {
  const pipeline = activePipeline.value;
  if (!pipeline?.provider || !props.remoteURL) return "";
  return ciWebURL(props.remoteURL, pipeline.provider);
});
const remoteJobID = computed(() => remoteJob.value?.id || "");
const runningID = computed(() => Object.keys(runs).find(id => runs[id].state === "running") || "");

watch(() => props.visible, visible => { if (visible) void load(); }, { immediate: true });
watch(() => [props.rootPath, props.repoRoot], () => {
  pipelines.value = [];
  selectedID.value = "";
  loaded.value = false;
  if (props.visible) void load();
});
watch(runningID, id => {
  if (id && timer === undefined) {
    timer = window.setInterval(() => { nowTick.value = Date.now(); }, 1000);
  } else if (!id && timer !== undefined) {
    window.clearInterval(timer);
    timer = undefined;
  }
});
onBeforeUnmount(() => {
  disposed = true;
  if (timer !== undefined) window.clearInterval(timer);
  pending.clear();
  const current = socket;
  socket = undefined;
  socketReady = undefined;
  if (current) current.close();
});

function errorText(cause: unknown) {
  return cause instanceof Error ? cause.message : String(cause || "未知错误");
}

function sourceLabel(pipeline: Pipeline) {
  if (pipeline.source === "velin") return "仓库配置";
  if (pipeline.source === "detected") return "自动识别";
  const file = pipeline.file ? pipeline.file.split("/").pop() : "";
  return (pipeline.source === "github" ? "GitHub" : "GitLab") + (file ? " · " + file : "");
}

function commandPreview(job: PipelineJob) {
  return job.commands.map(command => command.run.split("\n")[0]).join(" · ");
}

async function load() {
  const token = ++loadToken;
  loading.value = true;
  error.value = "";
  const root = pipelineRoot.value;
  const api = createRemoteFiles(props.hostID, props.sessionID);
  const found: Pipeline[] = [];
  const problems: string[] = [];
  let names: string[] = [];
  try {
    names = (await api.list(root)).entries.map(entry => entry.name);
  } catch (cause) {
    if (token !== loadToken) return;
    error.value = "无法读取仓库目录：" + errorText(cause);
    loading.value = false;
    return;
  }
  const readOptional = async (path: string) => {
    try {
      return (await api.read(path)).content;
    } catch (cause) {
      if (!isRemoteFileMissing(cause)) problems.push(relativeRemotePath(root, path) + "：读取失败");
      return undefined;
    }
  };
  let customPath = ".jeex/pipeline.json";
  let customText = await readOptional(root + "/" + customPath);
  if (customText === undefined) {
    customPath = ".velin/pipeline.json";
    customText = await readOptional(root + "/" + customPath);
  }
  if (customText !== undefined) {
    const parsed = parsePipelineConfig(customText);
    if (parsed.pipeline) found.push(parsed.pipeline);
    else problems.push(customPath + "：" + parsed.error);
  }
  try {
    const directory = await api.list(root + "/.github/workflows");
    const entries = directory.entries
      .filter(entry => !entry.directory && /\.ya?ml$/i.test(entry.name))
      .slice(0, 12);
    const readings = await Promise.allSettled(entries.map(async entry => {
      const text = await api.read(entry.path);
      return { path: relativeRemotePath(root, entry.path), content: text.content };
    }));
    for (const reading of readings) {
      if (reading.status === "fulfilled") found.push(parseGithubWorkflow(reading.value.path, reading.value.content));
    }
  } catch {
    // 仓库没有 GitHub Actions 目录时保持静默。
  }
  for (const name of [".gitlab-ci.yml", ".gitlab-ci.yaml"]) {
    const text = await readOptional(root + "/" + name);
    if (text !== undefined) {
      found.push(parseGitlabPipeline(name, text));
      break;
    }
  }
  let packageText: string | undefined;
  if (names.includes("package.json")) packageText = await readOptional(root + "/package.json");
  const detected = detectPipeline(names, packageText);
  if (detected) found.push(detected);
  if (token !== loadToken) return;
  pipelines.value = found;
  const current = found.find(item => item.id === selectedID.value);
  selectedID.value = current ? current.id : found[0]?.id || "";
  pipelineProblems.value = problems;
  loaded.value = true;
  loading.value = false;
  if (!found.length) error.value = "未发现构建配置。可在仓库根目录添加 .jeex/pipeline.json，或提交 GitHub Actions / GitLab CI 配置。";
}

function stateOf(id: string): RunState {
  return runs[id]?.state || "idle";
}

function linesOf(id: string) {
  return runs[id]?.lines || [];
}

function durationOf(id: string) {
  const run = runs[id];
  if (!run || !run.startedAt) return "";
  const end = run.finishedAt || nowTick.value;
  const seconds = Math.max(0, Math.round((end - run.startedAt) / 1000));
  if (seconds < 60) return seconds + "s";
  return Math.floor(seconds / 60) + "m " + (seconds % 60) + "s";
}

function statusLabel(state: RunState) {
  return state === "running" ? "运行中" : state === "success" ? "成功" : state === "failure" ? "失败" : state === "canceled" ? "已取消" : "未运行";
}

function toggleLog(id: string) {
  expanded[id] = !expanded[id];
}

function lineLink(line: string) {
  return Boolean(parseLogLocation(line));
}

function isErrorLine(line: string) {
  if (/\b0 (errors?|warnings?)\b/i.test(line)) return false;
  return /\berror\b|失败|错误|fatal:|panic:|Traceback|✗/i.test(line);
}

function openLogLine(line: string) {
  const location = parseLogLocation(line);
  if (!location) return;
  const base = pipelineRoot.value.replace(/\/+$/, "");
  const path = location.path.startsWith("/") ? location.path : base + "/" + location.path;
  emit("open", path, location.line, location.column);
}

function bindLog(id: string, element: unknown) {
  if (element instanceof HTMLElement) logElements.set(id, element);
  else logElements.delete(id);
}

function scrollLog(id: string) {
  if (!expanded[id]) return;
  cancelAnimationFrame(scrollFrame);
  scrollFrame = requestAnimationFrame(() => {
    const element = logElements.get(id);
    if (element) element.scrollTop = element.scrollHeight;
  });
}

function ensureRun(id: string) {
  if (!runs[id]) runs[id] = { state: "idle", lines: [], partial: "", requestID: "", cancelCommand: "", startedAt: 0 };
  return runs[id];
}

function appendLine(run: JobRun, line: string) {
  run.lines.push(line);
  if (run.lines.length > 3000) run.lines.splice(0, run.lines.length - 3000);
}

function appendOutput(run: JobRun, id: string, chunk: string) {
  const text = stripAnsi(chunk).replace(/\r/g, "");
  if (!text) return;
  const parts = (run.partial + text).split("\n");
  run.partial = parts.pop() || "";
  for (const part of parts) appendLine(run, part);
  scrollLog(id);
}

function flushRun(run: JobRun) {
  if (!run.partial) return;
  appendLine(run, run.partial);
  run.partial = "";
}

function failRun(entry: { run: JobRun; job: PipelineJob }, message: string) {
  pending.delete(entry.run.requestID);
  if (entry.run.state !== "running") return;
  flushRun(entry.run);
  entry.run.state = "failure";
  entry.run.finishedAt = Date.now();
  appendLine(entry.run, message);
  expanded[entry.job.id] = true;
}

function closeSocket() {
  const current = socket;
  socket = undefined;
  socketReady = undefined;
  socketHost = "";
  readyReject = undefined;
  if (current) current.close();
}

function ensureSocket(): Promise<WebSocket> {
  if (socket && socketHost === props.hostID && socket.readyState === WebSocket.OPEN) return Promise.resolve(socket);
  if (socket && socketHost === props.hostID && socket.readyState === WebSocket.CONNECTING && socketReady) return socketReady;
  if (socket) closeSocket();
  const protocol = location.protocol === "https:" ? "wss:" : "ws:";
  const current = new WebSocket(protocol + "//" + location.host + "/ws/hosts/" + encodeURIComponent(props.hostID) + "/agent");
  socket = current;
  socketHost = props.hostID;
  const promise = new Promise<WebSocket>((resolve, reject) => {
    let ready = false;
    const fail = (cause: Error) => { if (!ready) reject(cause); };
    readyReject = fail;
    current.onmessage = event => {
      let message: AgentMessage;
      try {
        message = JSON.parse(String(event.data)) as AgentMessage;
      } catch {
        return;
      }
      if (message.type === "ready") {
        ready = true;
        readyReject = undefined;
        resolve(current);
        return;
      }
      if (message.type === "heartbeat" || message.type === "pong") return;
      const requestID = message.requestID || "";
      const entry = pending.get(requestID);
      if (!entry) return;
      if (message.type === "delta" && message.delta) {
        appendOutput(entry.run, entry.job.id, message.delta);
        return;
      }
      if (message.type === "done") {
        pending.delete(requestID);
        flushRun(entry.run);
        if (!entry.run.lines.length && message.output) appendOutput(entry.run, entry.job.id, message.output);
        entry.run.state = message.success === true ? "success" : "failure";
        entry.run.finishedAt = Date.now();
        if (message.success === true && isReleaseJob(entry.job) && !disposed) ElMessage.success(entry.job.name + " 已完成");
        if (message.success !== true) {
          if (message.error) appendLine(entry.run, message.error);
          if (!disposed && !entry.job.allowFailure) ElMessage.error(entry.job.name + " 运行失败");
        }
        return;
      }
      if (message.type === "error") {
        pending.delete(requestID);
        flushRun(entry.run);
        entry.run.state = "failure";
        entry.run.finishedAt = Date.now();
        appendLine(entry.run, "Agent 错误：" + (message.message || "请求失败"));
        if (!disposed) ElMessage.error(entry.job.name + "：" + (message.message || "Agent 请求失败"));
      }
    };
    current.onerror = () => fail(new Error("无法连接远端 Agent"));
    current.onclose = () => {
      fail(new Error("Agent 连接已断开"));
      if (socket !== current) return;
      socket = undefined;
      socketReady = undefined;
      socketHost = "";
      readyReject = undefined;
      for (const entry of [...pending.values()]) failRun(entry, "Agent 连接已断开");
      pending.clear();
    };
  });
  socketReady = promise;
  return promise;
}

async function start(job: PipelineJob) {
  if (props.locked) { ElMessage.warning("编辑器已锁定"); return; }
  if (!job.runnable) { ElMessage.warning(job.reason || "该作业无法在本地运行"); return; }
  if (runningID.value) { ElMessage.warning("已有作业在运行，请等待结束或先取消"); return; }
  if (!props.branch) { ElMessage.warning("未读取到当前分支"); return; }
  let live: WebSocket;
  try {
    live = await ensureSocket();
  } catch (cause) {
    ElMessage.error(errorText(cause));
    return;
  }
  const runID = (crypto.randomUUID ? crypto.randomUUID() : String(Date.now())).replace(/[^A-Za-z0-9_-]/g, "");
  const built = buildRunCommand(jobScript(job, pipelineRoot.value), runID);
  const run = ensureRun(job.id);
  run.state = "running";
  run.lines = [];
  run.partial = "";
  run.startedAt = Date.now();
  run.finishedAt = undefined;
  run.cancelCommand = built.cancel;
  run.requestID = "build-" + runID;
  expanded[job.id] = true;
  if (isReleaseJob(job)) releaseOpen.value = true;
  const entry = { run, job };
  pending.set(run.requestID, entry);
  try {
    live.send(JSON.stringify({ type: "command", requestID: run.requestID, command: built.command }));
  } catch (cause) {
    pending.delete(run.requestID);
    run.state = "failure";
    run.finishedAt = Date.now();
    appendLine(run, "发送命令失败：" + errorText(cause));
  }
}

function cancel(job: PipelineJob) {
  const run = runs[job.id];
  if (!run || run.state !== "running") return;
  pending.delete(run.requestID);
  run.state = "canceled";
  run.finishedAt = Date.now();
  flushRun(run);
  appendLine(run, "[已请求取消]");
  const live = socket;
  if (!live || live.readyState !== WebSocket.OPEN) return;
  try {
    live.send(JSON.stringify({ type: "cancel", requestID: run.requestID }));
    if (run.cancelCommand) live.send(JSON.stringify({ type: "command", requestID: "cancel-" + run.requestID, command: run.cancelCommand }));
  } catch {
    // 连接已断开时无需再发送取消。
  }
}

function toggleRun(job: PipelineJob) {
  if (stateOf(job.id) === "running") {
    cancel(job);
    return;
  }
  if (isReleaseJob(job)) {
    void confirmRelease(job);
    return;
  }
  void start(job);
}

async function confirmRelease(job: PipelineJob) {
  const pipeline = activePipeline.value;
  const target = "分支 " + (props.branch || "未知") + " · 提交 " + (props.commit || "未知") + " · " + (pipeline ? pipeline.title : "流水线");
  try {
    await ElMessageBox.confirm(target + "。确认后会直接在服务器执行该作业的命令。", "确认发布", {
      confirmButtonText: "运行发布",
      cancelButtonText: "取消",
      type: "warning",
    });
  } catch {
    return;
  }
  await start(job);
}

async function confirmRemote() {
  const job = remoteJob.value;
  if (!job) return;
  const tool = activePipeline.value?.provider === "github" ? "gh" : "glab";
  try {
    await ElMessageBox.confirm("将由远端主机调用 " + tool + " 触发 " + (props.branch || "当前分支") + " 的 CI。远端需要已安装并登录 " + tool + "。", "触发远端 CI", {
      confirmButtonText: "触发",
      cancelButtonText: "取消",
      type: "warning",
    });
  } catch {
    return;
  }
  await start(job);
}

async function copyLog(id: string) {
  const text = (runs[id]?.lines || []).join("\n");
  if (!text) return;
  try {
    await navigator.clipboard.writeText(text);
    ElMessage.success("日志已复制");
  } catch {
    ElMessage.warning("复制失败");
  }
}

defineExpose({ reload: load });
</script>

<template>
  <div class="code-build-panel">
    <div class="code-build-target">
      <Hammer :size="13" />
      <strong :title="commit ? '提交 ' + commit : undefined">{{ branch || "未选择分支" }}</strong>
      <select v-if="pipelines.length > 1" v-model="selectedID" aria-label="选择流水线" :title="activePipeline?.file">
        <option v-for="item in pipelines" :key="item.id" :value="item.id">{{ sourceLabel(item) }}</option>
      </select>
      <span v-else-if="activePipeline" class="code-build-source" :title="activePipeline.file">{{ sourceLabel(activePipeline) }}</span>
      <button class="code-build-icon" title="重新读取流水线" aria-label="重新读取流水线" :disabled="loading" @click="load">
        <RefreshCw :size="13" :class="{ spin: loading }" />
      </button>
      <a v-if="ciURL" class="code-build-icon" :href="ciURL" target="_blank" rel="noopener noreferrer" title="打开 CI 页面" aria-label="打开 CI 页面">
        <ExternalLink :size="13" />
      </a>
    </div>
    <div v-if="loading && !loaded" class="code-panel-empty">正在读取构建配置…</div>
    <div v-else-if="error" class="code-panel-empty">{{ error }}</div>
    <div v-else class="code-build-scroll">
      <template v-if="activePipeline">
        <p v-if="pipelineProblems.length || activePipeline.warnings.length" class="code-build-warning" :title="pipelineProblems.concat(activePipeline.warnings).join('\n')">
          {{ pipelineProblems.concat(activePipeline.warnings)[0] }}
        </p>
        <section v-for="stage in stages" :key="stage.name" class="code-build-stage" :aria-label="stage.name">
          <header><span>{{ stage.name }}</span><small>· {{ stage.jobs.length }}</small></header>
          <div v-for="job in stage.jobs" :key="job.id" class="code-build-job">
            <button class="code-build-job-main" :aria-expanded="!!expanded[job.id]" :title="job.name + (job.notes.length ? '\n' + job.notes.join('\n') : '')" @click="toggleLog(job.id)">
              <ChevronRight :size="12" class="code-build-chevron" :class="{ open: expanded[job.id] }" />
              <span class="code-build-dot" :data-state="stateOf(job.id)" />
              <strong>{{ job.name }}</strong>
              <small v-if="durationOf(job.id)">{{ durationOf(job.id) }}</small>
            </button>
            <button
              class="code-build-run"
              :class="{ danger: stateOf(job.id) === 'running' }"
              :disabled="locked || (!job.runnable && stateOf(job.id) !== 'running') || (!!runningID && stateOf(job.id) !== 'running')"
              :title="!job.runnable ? job.reason || '不可运行' : stateOf(job.id) === 'running' ? '取消' : '运行'"
              :aria-label="stateOf(job.id) === 'running' ? '取消作业' : '运行作业'"
              @click="toggleRun(job)"
            >
              <Square v-if="stateOf(job.id) === 'running'" :size="11" />
              <Play v-else :size="12" />
            </button>
            <p v-if="!job.runnable" class="code-build-reason">{{ job.reason }}</p>
            <div v-if="expanded[job.id]" class="code-build-log-wrap">
              <div class="code-build-log-head">
                <span>{{ statusLabel(stateOf(job.id)) }}</span>
                <button title="复制日志" aria-label="复制日志" :disabled="!linesOf(job.id).length" @click="copyLog(job.id)"><Copy :size="12" /></button>
              </div>
              <div :ref="element => bindLog(job.id, element)" class="code-build-log" role="log" aria-live="polite">
                <p v-if="!linesOf(job.id).length" class="code-build-log-empty">{{ stateOf(job.id) === 'running' ? '等待输出…' : '尚未运行' }}</p>
                <div v-for="(line, index) in linesOf(job.id)" :key="index" class="code-build-line" :class="{ error: isErrorLine(line), link: lineLink(line) }" @click="openLogLine(line)">{{ line || " " }}</div>
                <div v-if="stateOf(job.id) === 'running'" class="code-build-line muted">▍</div>
              </div>
            </div>
          </div>
        </section>
      </template>
      <section v-if="releaseJobs.length || remoteJob" class="code-build-release" aria-label="发布">
        <button class="code-build-release-head" :aria-expanded="releaseOpen" @click="releaseOpen = !releaseOpen">
          <strong>发布</strong>
          <small>{{ releaseJobs.length + (remoteJob ? 1 : 0) }}</small>
          <ChevronRight :size="12" class="code-build-chevron" :class="{ open: releaseOpen }" />
        </button>
        <template v-if="releaseOpen">
          <div v-for="job in releaseJobs" :key="job.id" class="code-build-release-item">
            <div class="code-build-release-row">
              <strong>{{ job.name }}</strong>
              <button class="code-build-confirm" :disabled="locked || !job.runnable || !!runningID" @click="confirmRelease(job)">
                <Rocket :size="12" /> 确认发布
              </button>
            </div>
            <small>{{ job.notes[0] || commandPreview(job) }}</small>
            <div v-if="stateOf(job.id) !== 'idle'" class="code-build-log-wrap release">
              <div class="code-build-log-head">
                <span>{{ statusLabel(stateOf(job.id)) }}</span>
                <button title="复制日志" aria-label="复制日志" :disabled="!linesOf(job.id).length" @click="copyLog(job.id)"><Copy :size="12" /></button>
              </div>
              <div :ref="element => bindLog(job.id, element)" class="code-build-log" role="log" aria-live="polite">
                <div v-for="(line, index) in linesOf(job.id)" :key="index" class="code-build-line" :class="{ error: isErrorLine(line), link: lineLink(line) }" @click="openLogLine(line)">{{ line || " " }}</div>
                <div v-if="stateOf(job.id) === 'running'" class="code-build-line muted">▍</div>
              </div>
            </div>
          </div>
          <div v-if="remoteJob" class="code-build-release-item">
            <div class="code-build-release-row">
              <strong>{{ remoteJob.name }}</strong>
              <button class="code-build-confirm" :disabled="locked || !!runningID || !branch" @click="confirmRemote">
                <ExternalLink :size="12" /> 触发远端 CI
              </button>
            </div>
            <small>{{ remoteJob.notes[0] }}</small>
            <div v-if="stateOf(remoteJobID) !== 'idle'" class="code-build-log-wrap release">
              <div class="code-build-log-head">
                <span>{{ statusLabel(stateOf(remoteJobID)) }}</span>
                <button title="复制日志" aria-label="复制日志" :disabled="!linesOf(remoteJobID).length" @click="copyLog(remoteJobID)"><Copy :size="12" /></button>
              </div>
              <div :ref="element => bindLog(remoteJobID, element)" class="code-build-log" role="log" aria-live="polite">
                <div v-for="(line, index) in linesOf(remoteJobID)" :key="index" class="code-build-line" :class="{ error: isErrorLine(line), link: lineLink(line) }" @click="openLogLine(line)">{{ line || " " }}</div>
                <div v-if="stateOf(remoteJobID) === 'running'" class="code-build-line muted">▍</div>
              </div>
            </div>
          </div>
        </template>
      </section>
    </div>
  </div>
</template>

<style scoped>
.code-build-panel { --build-rail: calc(8px + 12px + 5px + 7px + 5px); display: flex; min-height: 0; flex: 1; flex-direction: column; overflow: hidden; }
.code-build-target { display: flex; min-height: 30px; flex: 0 0 auto; align-items: center; gap: 6px; padding: 0 4px 0 10px; border-bottom: 1px solid var(--line); background: var(--surface); }
.code-build-target > svg { flex: none; color: var(--muted); }
.code-build-target > strong { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font: 11px var(--font-mono, monospace); color: var(--text-soft, var(--text)); }
.code-build-source { min-width: 0; margin-left: auto; overflow: hidden; color: var(--muted); font-size: 10px; text-overflow: ellipsis; white-space: nowrap; }
.code-build-target select { width: auto; max-width: 122px; height: 22px; margin-left: auto; padding: 0 2px; border: 0; background: transparent; color: var(--muted); font-size: 10px; }
.code-build-icon { display: inline-flex; width: 22px; height: 22px; flex: none; align-items: center; justify-content: center; padding: 0; border: 0; border-radius: 3px; background: transparent; color: var(--muted); cursor: pointer; }
.code-build-icon:hover:not(:disabled) { background: var(--surface-2); color: var(--text); }
.code-build-icon:disabled { opacity: .45; cursor: default; }
.code-build-scroll { min-height: 0; flex: 1; overflow: auto; padding-bottom: 16px; }
.code-build-warning { margin: 0; padding: 6px 10px; border-bottom: 1px solid var(--line); color: var(--muted); font-size: 10px; line-height: 1.5; }
.code-build-stage { padding-top: 4px; }
.code-build-stage + .code-build-stage { margin-top: 8px; border-top: 1px solid var(--line); }
.code-build-stage > header { display: flex; align-items: center; gap: 5px; padding: 5px 10px 2px; color: var(--muted); font-size: 10px; letter-spacing: .04em; }
.code-build-stage > header small { flex: none; font: 10px var(--font-mono, monospace); letter-spacing: 0; opacity: .55; }
.code-build-job { position: relative; padding: 0 4px; }
.code-build-job-main { display: flex; width: 100%; min-height: 27px; align-items: center; gap: 5px; padding: 2px 32px 2px 4px; border: 0; border-radius: 3px; background: transparent; color: var(--text-soft, var(--text)); text-align: left; cursor: pointer; }
.code-build-job-main:hover { background: var(--surface-2); }
.code-build-job-main strong { min-width: 0; overflow: hidden; font-size: 11.5px; font-weight: 500; text-overflow: ellipsis; white-space: nowrap; }
.code-build-job-main small { margin-left: auto; flex: none; color: var(--muted); font: 10px var(--font-mono, monospace); }
.code-build-chevron { flex: none; color: var(--muted); transition: transform .12s ease; }
.code-build-chevron.open { transform: rotate(90deg); }
.code-build-dot { box-sizing: border-box; width: 7px; height: 7px; flex: none; border: 1px solid var(--line-strong, #606466); border-radius: 50%; background: transparent; }
.code-build-dot[data-state="running"] { border-color: var(--accent); background: var(--accent); box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent) 20%, transparent); animation: code-build-pulse 1.4s ease-in-out infinite; }
.code-build-dot[data-state="success"] { border-color: var(--icon-positive); background: var(--icon-positive); }
.code-build-dot[data-state="failure"] { border-color: var(--icon-danger); background: var(--icon-danger); }
.code-build-dot[data-state="canceled"] { border-color: var(--icon-warm); background: var(--icon-warm); }
@keyframes code-build-pulse { 50% { opacity: .45; } }
.code-build-run { position: absolute; top: 3px; right: 4px; display: inline-flex; width: 22px; height: 21px; align-items: center; justify-content: center; padding: 0; border: 1px solid transparent; border-radius: 3px; background: transparent; color: var(--muted); cursor: pointer; }
.code-build-run:hover:not(:disabled) { border-color: var(--line); background: var(--bg); color: var(--text); }
.code-build-run.danger { color: var(--icon-danger); }
.code-build-run:disabled { opacity: .35; cursor: default; }
.code-build-reason { margin: 0 6px 6px calc(var(--build-rail) - 4px); color: var(--muted); font-size: 10px; line-height: 1.45; }
.code-build-log-wrap { margin: 2px 4px 8px calc(var(--build-rail) - 4px); overflow: hidden; border: 1px solid var(--line); border-radius: 4px; background: var(--bg); }
.code-build-log-wrap.release { margin: 6px 0 0; }
.code-build-log-head { display: flex; min-height: 22px; align-items: center; gap: 6px; padding: 0 3px 0 8px; border-bottom: 1px solid var(--line); background: var(--surface); color: var(--muted); font-size: 10px; }
.code-build-log-head > button { display: inline-flex; width: 20px; height: 20px; align-items: center; justify-content: center; margin-left: auto; padding: 0; border: 0; background: transparent; color: var(--muted); cursor: pointer; }
.code-build-log-head > button:hover:not(:disabled) { color: var(--text); }
.code-build-log-head > button:disabled { opacity: .4; cursor: default; }
.code-build-log { max-height: 260px; overflow: auto; padding: 6px 8px 7px; color: var(--text-soft, var(--text)); font: 10.5px/1.5 var(--font-mono, monospace); }
.code-build-log-empty { margin: 0; color: var(--muted); font-size: 10px; }
.code-build-line { min-height: 15px; white-space: pre-wrap; overflow-wrap: anywhere; }
.code-build-line.link { cursor: pointer; }
.code-build-line.link:hover { background: var(--surface-2); color: var(--text); }
.code-build-line.error { color: var(--icon-danger); }
.code-build-line.muted { color: var(--muted); }
.code-build-release { margin-top: 8px; padding-top: 2px; border-top: 1px solid var(--line); }
.code-build-release-head { display: flex; width: 100%; align-items: center; gap: 5px; padding: 5px 4px 2px 10px; border: 0; background: transparent; color: var(--muted); cursor: pointer; }
.code-build-release-head:hover { background: var(--surface-2); }
.code-build-release-head strong { color: var(--text-soft, var(--text)); font-size: 10px; font-weight: 500; letter-spacing: .04em; }
.code-build-release-head small { flex: none; font: 10px var(--font-mono, monospace); opacity: .55; }
.code-build-release-head .code-build-chevron { margin-left: auto; }
.code-build-release-item { padding: 4px 4px 8px var(--build-rail); }
.code-build-release-row { display: flex; min-width: 0; align-items: center; gap: 8px; }
.code-build-release-row > strong { min-width: 0; flex: 1; overflow: hidden; font-size: 11.5px; font-weight: 500; text-overflow: ellipsis; white-space: nowrap; }
.code-build-release-item > small { display: block; margin-top: 2px; overflow: hidden; color: var(--muted); font-size: 10px; line-height: 1.45; overflow-wrap: anywhere; }
.code-build-confirm { display: inline-flex; height: 22px; flex: none; align-items: center; gap: 4px; padding: 0 6px; border: 1px solid transparent; border-radius: 3px; background: transparent; color: var(--muted); font-size: 10px; cursor: pointer; }
.code-build-confirm > svg { color: var(--icon-warm, #b99b6b); opacity: .75; }
.code-build-confirm:hover:not(:disabled) { border-color: var(--line); background: var(--bg); color: var(--text); }
.code-build-confirm:hover:not(:disabled) > svg { opacity: 1; }
.code-build-confirm:disabled { opacity: .4; cursor: default; }
.spin { animation: code-build-spin 1s linear infinite; }
@keyframes code-build-spin { to { transform: rotate(360deg); } }
</style>

