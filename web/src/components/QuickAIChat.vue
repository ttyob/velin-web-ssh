<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue';
import { ArrowUp, ChevronDown, CodeXml, Copy, Expand, ImagePlus, MessageSquare, MoreHorizontal, PanelLeft, PanelLeftClose, Pencil, Plus, RefreshCw, Search, Settings, Square, SquarePen, TerminalSquare, Trash2, X } from '@lucide/vue';
import { ElMessageBox } from 'element-plus';
import BrandLogo from './BrandLogo.vue';
import QuickChatMarkdown from './QuickChatMarkdown.vue';
import { api, json } from '../api';
import { useAuthStore } from '../stores/auth';
import { modelCompactLabel, streamQuickChat, type ChatImage, type QuickChatList, type QuickChatState, type QuickChatSummary, type QuickConversation, type QuickMessage } from '../quickChat';
import type { AgentModel } from '../types';

const props = defineProps<{ fullscreen?: boolean }>();
const emit = defineEmits<{ close: []; settings: [] }>();
const auth = useAuthStore();
interface ChatView {
  chat: QuickConversation; input: string; images: ChatImage[]; editID: string;
  sending: boolean; uploading: boolean; remoteBusy: boolean; loaded: boolean; error: string;
  scrollTop: number; following: boolean;
}
const blankChat = (model = ''): QuickConversation => ({ id: '', title: '新对话', revision: 0, model, reasoningEffort: '', messages: [], createdAt: '', updatedAt: '' });
const makeView = (chat = blankChat(), loaded = true): ChatView => ({ chat, input: '', images: [], editID: '', sending: false, uploading: false, remoteBusy: false, loaded, error: '', scrollTop: 0, following: true });
const views = reactive<Record<string, ChatView>>({});
const draft = ref<ChatView>(makeView());
const activeID = ref(''), summaries = ref<QuickChatSummary[]>([]), configured = ref(false), listLoaded = ref(false), defaultModel = ref('');
const sidebarOpen = ref(true), mobileOpen = ref(false), searchOpen = ref(false), search = ref(''), listError = ref('');
const models = ref<(AgentModel & { reasoningEfforts?: string[] })[]>([]);
const scroller = ref<HTMLElement>(), picker = ref<HTMLInputElement>(), textarea = ref<HTMLTextAreaElement>(), searchInput = ref<HTMLInputElement>();
const modelEcho = ref<HTMLElement>();
const modelScrolling = ref(false);
const controllers = new Map<string, AbortController>();
let poll: ReturnType<typeof setInterval> | undefined, disposed = false;
const storageKey = `jeex-ai-chat:${auth.user?.id || 'user'}`;
const view = computed(() => activeID.value ? views[activeID.value] : draft.value);
const busy = computed(() => view.value.sending || view.value.uploading || view.value.remoteBusy);
const isEmpty = computed(() => !view.value.chat.messages.length);
const efforts = computed(() => models.value.find(m => m.id === view.value.chat.model)?.reasoningEfforts || []);
const currentSummary = computed<QuickChatSummary>(() => summaries.value.find(s => s.id === activeID.value) || {
  id: view.value.chat.id, title: view.value.chat.title, revision: view.value.chat.revision, model: view.value.chat.model,
  messageCount: view.value.chat.messages.length, createdAt: view.value.chat.createdAt, updatedAt: view.value.chat.updatedAt,
});
const imageURL = (id: string) => `/api/ai/chat/images/${encodeURIComponent(id)}`;
const chatURL = (id: string) => `/api/ai/chats/${encodeURIComponent(id)}`;
const modelLabel = (id: string) => modelCompactLabel(id);
let echoObserver: ResizeObserver | undefined;
function measureModelEcho() {
  const el = modelEcho.value, track = el?.firstElementChild as HTMLElement | null | undefined;
  modelScrolling.value = !!el && !!track && track.scrollWidth > el.clientWidth + 1;
}
watch(() => view.value.chat.model, async () => {
  modelScrolling.value = false;
  await nextTick();
  measureModelEcho();
});
const groups = computed(() => {
  const today = new Date(); today.setHours(0, 0, 0, 0);
  const yesterday = new Date(today); yesterday.setDate(yesterday.getDate() - 1);
  const groups = [{ title: '今天', chats: [] as QuickChatSummary[] }, { title: '昨天', chats: [] as QuickChatSummary[] }, { title: '更早', chats: [] as QuickChatSummary[] }];
  for (const item of summaries.value) {
    if (search.value && !item.title.toLowerCase().includes(search.value.toLowerCase())) continue;
    const date = new Date(item.updatedAt).getTime();
    groups[date >= +today ? 0 : date >= +yesterday ? 1 : 2].chats.push(item);
  }
  return groups.filter(g => g.chats.length);
});
function rememberSelection() { try { if (activeID.value) localStorage.setItem(storageKey, activeID.value); else localStorage.removeItem(storageKey); } catch {} }
function updateSummary(chat: QuickConversation) {
  if (!chat.id) return;
  const summary: QuickChatSummary = { id: chat.id, title: chat.title, model: chat.model, revision: chat.revision, messageCount: chat.messages.length, createdAt: chat.createdAt, updatedAt: chat.updatedAt };
  summaries.value = [summary, ...summaries.value.filter(s => s.id !== chat.id)].sort((a, b) => b.updatedAt.localeCompare(a.updatedAt));
}
async function resizeInput() {
  await nextTick(); const el = textarea.value;
  if (el) { el.style.height = 'auto'; el.style.height = `${Math.min(180, el.scrollHeight)}px`; }
}
async function scroll(target: ChatView) {
  if (view.value !== target || !target.following) return;
  await nextTick(); if (view.value === target && scroller.value) scroller.value.scrollTop = scroller.value.scrollHeight;
}
function onScroll() {
  const el = scroller.value; if (!el) return;
  view.value.scrollTop = el.scrollTop;
  view.value.following = el.scrollHeight - el.scrollTop - el.clientHeight < 100;
}
async function loadChat(id: string, quiet = false) {
  if (!views[id]) views[id] = makeView({ ...blankChat(defaultModel.value), id }, false);
  const target = views[id];
  try {
    const result = await api<QuickChatState>(chatURL(id));
    if (disposed || target.sending || !views[id]) return;
    if (!target.loaded || target.chat.revision !== result.chat.revision || target.remoteBusy !== result.busy) target.chat = result.chat;
    target.remoteBusy = result.busy; target.loaded = true; configured.value = result.configured;
    await scroll(target);
  } catch (e) { if (!quiet) target.error = (e as Error).message; }
}
async function loadList(initial = false) {
  const result = await api<QuickChatList>('/api/ai/chats');
  if (disposed) return;
  summaries.value = result.chats; configured.value = result.configured; defaultModel.value = result.defaultModel; listLoaded.value = true; listError.value = '';
  draft.value.chat.model ||= result.defaultModel;
  if (initial) {
    let saved = ''; try { saved = localStorage.getItem(storageKey) || ''; sidebarOpen.value = localStorage.getItem(`${storageKey}:sidebar`) !== 'closed'; } catch {}
    if (saved && summaries.value.some(s => s.id === saved)) await selectChat(saved);
  } else if (activeID.value && !summaries.value.some(s => s.id === activeID.value) && !view.value.sending) {
    newChat();
  }
}
async function refresh() {
  try { await loadList(); if (activeID.value) await loadChat(activeID.value); }
  catch (e) { listError.value = (e as Error).message; }
}
async function selectChat(id: string) {
  if (!views[id]) views[id] = makeView({ ...blankChat(defaultModel.value), id }, false);
  activeID.value = id; mobileOpen.value = false; rememberSelection();
  await loadChat(id);
  await nextTick();
  if (activeID.value === id && scroller.value && !views[id].following) scroller.value.scrollTop = views[id].scrollTop;
  await scroll(views[id]);
  await resizeInput();
}
function newChat() {
  activeID.value = ''; mobileOpen.value = false; rememberSelection();
  void nextTick(() => { void resizeInput(); textarea.value?.focus(); });
}
function toggleSidebar() {
  if (window.matchMedia('(max-width: 760px)').matches) { mobileOpen.value = !mobileOpen.value; return; }
  sidebarOpen.value = !sidebarOpen.value;
  try { localStorage.setItem(`${storageKey}:sidebar`, sidebarOpen.value ? 'open' : 'closed'); } catch {}
}
async function openSearch() {
  sidebarOpen.value = true; searchOpen.value = !searchOpen.value;
  if (!searchOpen.value) search.value = '';
  await nextTick(); searchInput.value?.focus();
}
onMounted(async () => {
  echoObserver = new ResizeObserver(() => measureModelEcho());
  if (modelEcho.value) {
    echoObserver.observe(modelEcho.value);
    if (modelEcho.value.firstElementChild) echoObserver.observe(modelEcho.value.firstElementChild);
  }
  try { await loadList(true); } catch (e) { listError.value = (e as Error).message; }
  if (configured.value) void api<{ models: (AgentModel & { reasoningEfforts?: string[] })[] }>('/api/agent/models').then(result => { if (!disposed) models.value = result.models; }).catch(() => {});
  poll = setInterval(() => {
    void loadList().catch(() => {});
    if (activeID.value && !view.value.sending && !view.value.uploading) void loadChat(activeID.value, true);
  }, 4000);
});
onBeforeUnmount(() => { disposed = true; controllers.forEach(c => c.abort()); clearInterval(poll); echoObserver?.disconnect(); });
async function upload(files: File[]) {
  const target = view.value;
  if (busy.value || !files.length) return;
  if (target.images.length + files.length > 4) { target.error = '每条消息最多 4 张图片'; return; }
  target.uploading = true; target.error = '';
  try {
    for (const file of files) {
      if (!['image/png', 'image/jpeg', 'image/gif'].includes(file.type) || file.size > 8 * 1024 * 1024) throw new Error('请选择 8 MB 以内的 PNG、JPEG 或 GIF 图片');
      const body = new FormData(); body.append('image', file);
      target.images.push(await api<ChatImage>('/api/ai/chat/images', { method: 'POST', body }));
    }
  } catch (e) { target.error = (e as Error).message; } finally { target.uploading = false; }
}
function paste(event: ClipboardEvent) { const files = Array.from(event.clipboardData?.files || []); if (files.length) { event.preventDefault(); void upload(files); } }
function drop(event: DragEvent) { event.preventDefault(); void upload(Array.from(event.dataTransfer?.files || [])); }
async function send(retry = false) {
  const target = view.value;
  if (busy.value || !listLoaded.value || !target.loaded || (!retry && !target.input.trim() && !target.images.length)) return;
  target.sending = true; target.error = ''; target.following = true;
  let accepted = false, controller: AbortController | undefined;
  try {
    if (!target.chat.id) {
      const created = await api<QuickConversation>('/api/ai/chats', { method: 'POST', body: json({}) });
      created.model = target.chat.model || created.model; created.reasoningEffort = target.chat.reasoningEffort;
      const stillSelected = view.value === target;
      target.chat = created; views[created.id] = target; draft.value = makeView(blankChat(created.model));
      if (stillSelected) { activeID.value = created.id; rememberSelection(); }
      updateSummary(created);
    }
    controller = new AbortController(); controllers.set(target.chat.id, controller);
    await streamQuickChat(target.chat.id, { revision: target.chat.revision, model: target.chat.model, reasoningEffort: target.chat.reasoningEffort,
      content: target.input, imageIDs: target.images.map(i => i.id), retry, editID: retry ? '' : target.editID }, controller.signal, (name, value) => {
      if (name === 'state') {
        accepted = true; target.chat = value; updateSummary(value);
        if (!retry) { target.input = ''; target.images = []; target.editID = ''; void resizeInput(); }
      } else if (name === 'delta') {
        const last = target.chat.messages.at(-1);
        if (last) { last.content += value.content || ''; last.reasoning += value.reasoning || ''; if (value.totalTokens) last.totalTokens = value.totalTokens; }
      } else if (name === 'error') target.error = value.message;
      else if (name === 'done') { target.chat = value; updateSummary(value); }
      void scroll(target);
    });
  } catch (e) { if ((e as Error).name !== 'AbortError') target.error = (e as Error).message; }
  finally {
    target.sending = false; controllers.delete(target.chat.id);
    if (accepted && !disposed) { await loadChat(target.chat.id, true); void loadList().catch(() => {}); }
  }
}
async function rename(item: QuickChatSummary) {
  try {
    const result = await ElMessageBox.prompt('为这条会话设置一个名称', '重命名会话', { inputValue: item.title, inputValidator: value => Boolean(value?.trim()) && value.trim().length <= 80 || '请输入 1–80 个字符', confirmButtonText: '保存', cancelButtonText: '取消' });
    const state = await api<QuickChatState>(chatURL(item.id));
    const chat = await api<QuickConversation>(chatURL(item.id), { method: 'PATCH', body: json({ title: result.value.trim(), revision: state.chat.revision }) });
    if (views[item.id]) views[item.id].chat = chat;
    updateSummary(chat);
  } catch (e) { if (e instanceof Error) listError.value = e.message; }
}
async function remove(item: QuickChatSummary) {
  try {
    await ElMessageBox.confirm(`删除「${item.title}」？此操作无法撤销。`, '删除会话', { confirmButtonText: '删除', cancelButtonText: '取消', type: 'warning' });
    const state = await api<QuickChatState>(chatURL(item.id));
    await api(chatURL(item.id), { method: 'DELETE', body: json({ revision: state.chat.revision }) });
    summaries.value = summaries.value.filter(s => s.id !== item.id); delete views[item.id];
    if (activeID.value === item.id) { if (summaries.value.length) await selectChat(summaries.value[0].id); else newChat(); }
  } catch (e) { if (e instanceof Error) listError.value = e.message; }
}
function edit(message: QuickMessage) { view.value.input = message.content; view.value.images = [...message.images]; view.value.editID = message.id; void resizeInput(); textarea.value?.focus(); }
async function copy(text: string) { try { await navigator.clipboard.writeText(text); } catch { view.value.error = '复制失败，请手动选择文字复制'; } }
function keydown(event: KeyboardEvent) { if (event.key === 'Enter' && !event.shiftKey && !event.isComposing) { event.preventDefault(); void send(); } }
function suggestion(text: string) { view.value.input = text; void resizeInput(); textarea.value?.focus(); }
</script>

<template>
  <section class="quick-ai" :class="{ 'qa-sidebar-collapsed': !sidebarOpen, 'qa-mobile-open': mobileOpen }" @dragover.prevent @drop="drop" @keydown.esc="mobileOpen = false">
    <button v-if="mobileOpen" class="qa-backdrop" aria-label="关闭会话侧栏" @click="mobileOpen = false" />
    <aside class="qa-sidebar" aria-label="AI 会话侧栏">
      <div class="qa-sidebar-brand">
        <button class="qa-brand" :title="sidebarOpen ? 'Jeex AI' : '展开侧栏'" @click="!sidebarOpen && toggleSidebar()"><BrandLogo :size="25" /><strong>Jeex AI</strong></button>
        <button class="qa-icon qa-collapse" title="收起侧栏" aria-label="收起侧栏" @click="toggleSidebar"><PanelLeftClose :size="18" /></button>
      </div>
      <div class="qa-sidebar-tools">
        <button class="qa-new-chat" title="新建会话" aria-label="新建会话" @click="newChat"><SquarePen :size="18" /><span>新建会话</span><kbd>＋</kbd></button>
        <button class="qa-search-toggle" title="搜索会话" aria-label="搜索会话" @click="openSearch"><Search :size="18" /><span>搜索会话</span></button>
      </div>
      <div v-if="searchOpen" class="qa-search-field"><Search :size="15" /><input ref="searchInput" v-model="search" placeholder="搜索历史会话" aria-label="搜索历史会话" /><button class="qa-icon" aria-label="取消搜索" @click="search = ''; searchOpen = false"><X :size="14" /></button></div>
      <nav class="qa-history" aria-label="会话列表">
        <template v-for="group in groups" :key="group.title">
          <h3>{{ group.title }}</h3>
          <div v-for="item in group.chats" :key="item.id" class="qa-history-row" :class="{ active: activeID === item.id }">
            <button class="qa-history-select" :title="item.title" :aria-current="activeID === item.id ? 'page' : undefined" @click="selectChat(item.id)"><span v-if="views[item.id]?.sending" class="qa-running-dot" /><span>{{ item.title }}</span></button>
            <el-dropdown trigger="click" placement="bottom-start" popper-class="qa-history-menu">
              <button class="qa-history-more" :aria-label="`会话操作：${item.title}`" :disabled="views[item.id]?.sending"><MoreHorizontal :size="17" /></button>
              <template #dropdown><el-dropdown-menu><el-dropdown-item :icon="Pencil" @click="rename(item)">重命名</el-dropdown-item><el-dropdown-item :icon="Trash2" class="qa-delete-item" @click="remove(item)">删除会话</el-dropdown-item></el-dropdown-menu></template>
            </el-dropdown>
          </div>
        </template>
        <div v-if="!listLoaded && !listError" class="qa-sidebar-empty">正在读取会话…</div>
        <div v-else-if="!groups.length" class="qa-sidebar-empty">{{ search ? '没有找到相关会话' : '你的对话会显示在这里' }}</div>
      </nav>
      <div class="qa-sidebar-footer"><span class="qa-avatar">{{ auth.user?.username.slice(0, 1).toUpperCase() || 'J' }}</span><span class="qa-account"><strong>{{ auth.user?.username || '我的空间' }}</strong><small>Jeex Terminal</small></span><button class="qa-icon" title="AI 设置" aria-label="AI 设置" @click="emit('settings')"><Settings :size="17" /></button></div>
    </aside>
    <main class="qa-main" :inert="mobileOpen || undefined">
      <header class="qa-header">
        <button class="qa-icon qa-expand-sidebar" title="展开侧栏" aria-label="展开侧栏" @click="toggleSidebar"><PanelLeft :size="19" /></button>
        <el-dropdown v-if="activeID && view.loaded" trigger="click" placement="bottom-start">
          <button class="qa-header-title">{{ view.chat.title }}<ChevronDown :size="14" /></button>
          <template #dropdown><el-dropdown-menu><el-dropdown-item :disabled="busy" :icon="Pencil" @click="rename(currentSummary)">重命名</el-dropdown-item><el-dropdown-item :disabled="busy" :icon="Trash2" @click="remove(currentSummary)">删除会话</el-dropdown-item></el-dropdown-menu></template>
        </el-dropdown>
        <span v-else class="qa-header-title qa-header-new">新对话</span>
        <span class="qa-header-spacer" />
        <button class="qa-icon" title="刷新会话" aria-label="刷新会话" :disabled="busy" @click="refresh"><RefreshCw :size="17" /></button>
        <router-link v-if="fullscreen" class="qa-workspace-link" to="/workspace" title="返回工作区"><TerminalSquare :size="17" /><span>工作区</span></router-link>
        <a v-else class="qa-icon" href="/ai" target="_blank" rel="noopener" title="全屏打开" aria-label="全屏打开"><Expand :size="17" /></a>
        <button v-if="!fullscreen" class="qa-icon" title="关闭" aria-label="关闭" @click="emit('close')"><X :size="19" /></button>
      </header>
      <div class="qa-content" :class="{ 'is-empty': isEmpty }">
        <div v-if="!view.loaded" class="qa-chat-loading">正在读取对话…</div>
        <div v-else-if="isEmpty" class="qa-welcome"><h1>有什么想聊的？</h1></div>
        <div v-else ref="scroller" class="qa-message-scroll" @scroll="onScroll">
          <div class="qa-messages" aria-live="polite" aria-relevant="additions text">
            <article v-for="message in view.chat.messages" :key="message.id" class="quick-ai-message" :class="message.role">
              <div v-if="message.images?.length" class="qa-images"><a v-for="image in message.images" :key="image.id" :href="imageURL(image.id)" target="_blank" rel="noopener"><img :src="imageURL(image.id)" :alt="image.name" /></a></div>
              <details v-if="message.reasoning" class="qa-reasoning"><summary>思考过程</summary><div>{{ message.reasoning }}</div></details>
              <div v-if="message.role === 'user'" class="qa-user-text">{{ message.content }}</div>
              <QuickChatMarkdown v-else :content="message.content" @copy="copy" />
              <span v-if="message.status === 'streaming' && !message.content && !message.reasoning" class="qa-typing" aria-label="正在生成"><i /><i /><i /></span>
              <span v-else-if="message.status === 'interrupted'" class="qa-interrupted">生成已停止</span>
              <div class="qa-message-actions"><button title="复制消息" aria-label="复制消息" @click="copy(message.content)"><Copy :size="15" /></button><button v-if="message.role === 'user'" title="编辑并重发" aria-label="编辑并重发" :disabled="busy" @click="edit(message)"><Pencil :size="15" /></button><button v-if="message.role === 'assistant' && message.id === view.chat.messages.at(-1)?.id" title="重新生成" aria-label="重新生成" :disabled="busy" @click="send(true)"><RefreshCw :size="15" /></button><small v-if="message.totalTokens">{{ message.totalTokens.toLocaleString() }} tokens</small></div>
            </article>
          </div>
        </div>
        <footer class="qa-composer-area">
          <p v-if="view.error || listError" class="qa-error" role="alert">{{ view.error || listError }}<button aria-label="关闭提示" @click="view.error = ''; listError = ''"><X :size="13" /></button></p>
          <p v-if="view.remoteBusy && !view.sending" class="qa-notice">此会话正在另一个窗口生成，回复会自动同步。</p>
          <p v-if="!configured && listLoaded" class="qa-notice"><button @click="emit('settings')">配置 AI 模型服务</button>，开始你的第一段对话。</p>
          <div class="qa-composer" :class="{ 'has-images': view.images.length > 0 }">
            <div v-if="view.editID" class="qa-editing">正在编辑提问 · 重发会替换后续消息<button @click="view.editID = ''; view.input = ''; view.images = []; resizeInput()">取消</button></div>
            <div v-if="view.images.length" class="qa-images pending"><div v-for="(image, index) in view.images" :key="image.id"><img :src="imageURL(image.id)" :alt="image.name" /><button :disabled="busy" :aria-label="`移除 ${image.name}`" @click="view.images.splice(index, 1)"><X :size="13" /></button></div></div>
            <div class="qa-input-row">
              <input ref="picker" type="file" accept="image/png,image/jpeg,image/gif" multiple hidden @change="upload(Array.from(picker?.files || [])); picker && (picker.value = '')" />
              <button class="qa-attach" :disabled="busy || !listLoaded" title="添加图片" aria-label="添加图片" @click="picker?.click()"><Plus :size="22" /></button>
              <textarea ref="textarea" v-model="view.input" rows="1" maxlength="64000" aria-label="输入问题" placeholder="有什么问题，尽管问…" :disabled="!view.loaded || view.sending || view.remoteBusy" @input="resizeInput" @paste="paste" @keydown="keydown" />
              <div class="qa-input-options">
                <label class="qa-model-picker" :title="view.chat.model || '选择模型'">
                  <select v-model="view.chat.model" :disabled="busy" aria-label="模型" @change="view.chat.reasoningEffort = ''"><option v-if="!models.some(m => m.id === view.chat.model)" :value="view.chat.model">{{ modelLabel(view.chat.model) || '选择模型' }}</option><option v-for="model in models" :key="model.id" :value="model.id">{{ modelLabel(model.id) }}</option></select>
                  <span ref="modelEcho" class="qa-model-echo" :class="{ scrolling: modelScrolling }" aria-hidden="true"><span class="qa-model-echo-track">{{ modelLabel(view.chat.model) || '选择模型' }}</span></span>
                  <ChevronDown class="qa-model-chevron" :size="12" aria-hidden="true" />
                </label>
                <select v-if="efforts.length" v-model="view.chat.reasoningEffort" :disabled="busy" aria-label="推理强度"><option value="">默认思考</option><option v-for="effort in efforts" :key="effort" :value="effort">{{ effort }}</option></select>
                <button v-if="view.sending" class="qa-send qa-stop" title="停止生成" aria-label="停止生成" @click="controllers.get(activeID)?.abort()"><Square :size="16" /></button>
                <button v-else class="qa-send" :disabled="busy || !listLoaded || !view.loaded || !configured || (!view.input.trim() && !view.images.length)" title="发送" aria-label="发送" @click="send()"><ArrowUp :size="20" /></button>
              </div>
            </div>
          </div>
          <div v-if="isEmpty" class="qa-suggestions"><button @click="suggestion('帮我解释这段代码：\n')"><CodeXml :size="17" />解释一段代码</button><button @click="suggestion('帮我整理一下思路：\n')"><MessageSquare :size="17" />帮我整理思路</button><button :disabled="busy" @click="picker?.click()"><ImagePlus :size="17" />分析一张图片</button></div>
          <small v-else class="qa-footnote">{{ view.uploading ? '正在上传图片…' : 'AI 的回答可能存在错误，请核实重要信息。' }}</small>
        </footer>
      </div>
    </main>
  </section>
</template>
<style src="../styles-quick-ai.css"></style>
