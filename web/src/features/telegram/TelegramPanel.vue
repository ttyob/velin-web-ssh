<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { Copy, ExternalLink, Link, RefreshCw, Send, Trash2 } from '@lucide/vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import QrcodeVue from 'qrcode.vue'
import { api, json } from '../../api'
import { useAuthStore } from '../../stores/auth'
import type { Host, TerminalSession } from '../../types'

interface BotStatus { enabled:boolean; hasToken:boolean; hasProxy:boolean; username:string; publicURL:string; idleSeconds:number; aiDelegate:boolean; aiSummary:boolean; aiSummaryPrompt:string; aiReady:boolean; state:string; lastError:string }
interface Access { permissions:string[]; sessionIDs:string[]; hostIDs:string[]; enabled:boolean; expiresAt:string|null }
interface Binding { active:boolean; telegramUserID:number; name:string; allowFiles:boolean; boundAt:string }
interface Subscription { sessionID:string; name:string; hostName:string; pausedUntil?:string }
interface Profile { bot:BotStatus; binding:Binding|null; access:Access|null; subscriptions:Subscription[] }
interface Pair { url:string; command:string; expiresAt:string }
const auth = useAuthStore()
const admin = computed(() => auth.user?.role === 'admin')
const profile = ref<Profile|null>(null), hosts = ref<Host[]>([]), sessions = ref<TerminalSession[]>([])
const loading = ref(false), busy = ref(false), error = ref(''), accessError = ref(''), pair = ref<Pair|null>(null)
const enabled = ref(false), botToken = ref(''), proxyURL = ref(''), proxyChanged = ref(false), publicURL = ref(window.location.origin), idleSeconds = ref(90)
const defaultSummaryPrompt = '请根据我提供的会话状态和最近输出，用中文写一段简洁、易读的进度总结。先说明当前可观察状态，再概括最近进展、错误或待处理事项；信息不足时明确说明。不要声称任务已经完成，除非输出中有明确证据。\n\n会话：{session}\n主机：{host}\n状态：{status}\n时间：{time}\n最近输出：\n{output}'
const aiDelegate = ref(false), aiSummary = ref(false), aiSummaryPrompt = ref(defaultSummaryPrompt)
const permissions = ref(['read']), sessionIDs = ref<string[]>([]), hostIDs = ref<string[]>([]), allowFiles = ref(false), expiresAt = ref<string|null>(null)
const now = ref(Date.now()), polling = ref(false)
let refreshTimer:ReturnType<typeof setTimeout>|undefined
let refreshBackoff = 5000, refreshFailures = 0
let disposed = false
const sshHosts = computed(() => hosts.value.filter(host => !host.protocol || host.protocol === 'ssh'))
const hostName = (id:string) => hosts.value.find(host => host.id === id)?.name || '主机'
const bound = computed(() => !!profile.value?.binding?.active)
const pairExpired = computed(() => !!pair.value && new Date(pair.value.expiresAt).getTime() <= now.value)
const statusLabel = computed(() => ({running:'运行中',connecting:'连接中',error:'连接异常',stopped:'未运行'}[profile.value?.bot.state || 'stopped']))
const accessInactive = computed(() => profile.value?.access && (!profile.value.access.enabled || (!!profile.value.access.expiresAt && new Date(profile.value.access.expiresAt).getTime() <= now.value)))
const accessDirty = computed(() => {
  const saved = profile.value?.access
  const equal = (a:string[],b:string[]) => JSON.stringify([...a].sort()) === JSON.stringify([...b].sort())
  return !saved || !equal(permissions.value,saved.permissions) || !equal(sessionIDs.value,saved.sessionIDs) || !equal(hostIDs.value,saved.hostIDs)
    || allowFiles.value !== !!profile.value?.binding?.allowFiles || (expiresAt.value ? new Date(expiresAt.value).getTime() : 0) !== (saved.expiresAt ? new Date(saved.expiresAt).getTime() : 0)
})
const message = (e:unknown) => e instanceof Error ? e.message : '操作失败，请稍后重试'

function apply(value:Profile, reset:boolean) {
  if (profile.value?.binding?.boundAt !== value.binding?.boundAt) pair.value = null
  profile.value = value
  if (!reset) return
  enabled.value = value.bot.enabled; publicURL.value = value.bot.publicURL || window.location.origin; idleSeconds.value = value.bot.idleSeconds || 90
  aiDelegate.value = !!value.bot.aiDelegate; aiSummary.value = !!value.bot.aiSummary; aiSummaryPrompt.value = value.bot.aiSummaryPrompt || defaultSummaryPrompt
  botToken.value = ''; proxyURL.value = ''; proxyChanged.value = false
  permissions.value = [...(value.access?.permissions || ['read'])]; sessionIDs.value = [...(value.access?.sessionIDs || [])]; hostIDs.value = [...(value.access?.hostIDs || [])]
  allowFiles.value = value.binding?.allowFiles || false; expiresAt.value = value.access?.expiresAt || null
}
async function load() {
  loading.value = true; error.value = ''
  try {
    const [value,h,s] = await Promise.all([api<Profile>('/api/telegram'),api<Host[]>('/api/hosts'),api<TerminalSession[]>('/api/sessions')])
    hosts.value = h; sessions.value = s; apply(value,true)
  } catch (e) { error.value = message(e) } finally { loading.value = false }
}
async function refresh() {
  if (polling.value || busy.value || loading.value) return
  polling.value = true
  try { apply(await api<Profile>('/api/telegram'),false); refreshFailures = 0; refreshBackoff = 5000 }
  finally { polling.value = false }
}
function scheduleRefresh() {
  window.clearTimeout(refreshTimer)
  const delay = document.visibilityState === 'visible' ? refreshBackoff : 60000
  refreshTimer = window.setTimeout(async () => {
    if (disposed) return
    now.value = Date.now()
    if (document.visibilityState === 'visible') await refreshWithErrorHandling()
    if (disposed) return
    scheduleRefresh()
  }, delay)
}
async function refreshWhenVisible() {
  if (disposed) return
  if (document.visibilityState === 'visible') { now.value = Date.now(); await refreshWithErrorHandling() }
  if (disposed) return
  scheduleRefresh()
}
async function refreshWithErrorHandling() {
  if (polling.value || busy.value || loading.value) return
  try { await refresh() }
  catch (cause) { refreshFailures++; refreshBackoff = Math.min(60000, 5000 * 2 ** Math.min(refreshFailures, 4)); if (!error.value) error.value = message(cause) }
}
function configuration() {
  return { enabled:enabled.value,botToken:botToken.value.trim(),...(proxyChanged.value ? {proxyURL:proxyURL.value.trim()} : {}),publicURL:publicURL.value.trim(),idleSeconds:idleSeconds.value,aiDelegate:aiDelegate.value,aiSummary:aiSummary.value,aiSummaryPrompt:aiSummaryPrompt.value.trim() }
}
function insertPromptVariable(value:string) { aiSummaryPrompt.value += value }
function resetSummaryPrompt() { aiSummaryPrompt.value = defaultSummaryPrompt }
async function botAction(test:boolean) {
  busy.value = true; error.value = ''
  try {
    if (test) {
      const result = await api<{username:string}>('/api/admin/telegram/test',{method:'POST',body:json(configuration())})
      ElMessage.success(`已连接 @${result.username}，保存后生效`)
    } else {
      await api('/api/admin/telegram',{method:'PUT',body:json(configuration())})
      await load(); ElMessage.success(enabled.value ? '机器人已保存并启动' : '机器人已停用')
    }
  } catch (e) { error.value = message(e) } finally { busy.value = false }
}
async function saveAccess() {
  accessError.value = ''
  if (!sessionIDs.value.length && !hostIDs.value.length) { accessError.value = '请选择至少一个会话或 SSH 主机'; return }
  if (permissions.value.includes('create') && !hostIDs.value.length) { accessError.value = '创建会话需要授权至少一台主机'; return }
  busy.value = true
  try {
    await api('/api/telegram/access',{method:'PUT',body:json({permissions:permissions.value,sessionIDs:sessionIDs.value,hostIDs:hostIDs.value,allowFiles:allowFiles.value,expiresAt:expiresAt.value ? new Date(expiresAt.value).toISOString() : null})})
    apply(await api<Profile>('/api/telegram'),false); ElMessage.success('会话授权已保存')
  } catch (e) { accessError.value = message(e) } finally { busy.value = false }
}
async function createPair() {
  busy.value = true; error.value = ''
  try { pair.value = await api<Pair>('/api/telegram/pair',{method:'POST'}); now.value = Date.now() }
  catch (e) { error.value = message(e) } finally { busy.value = false }
}
async function unbind() {
  try { await ElMessageBox.confirm('解除后，Telegram 将无法操作会话，也不会继续收到通知。','解除 Telegram 绑定',{confirmButtonText:'解除绑定',cancelButtonText:'取消'}); busy.value = true
    await api('/api/telegram/binding',{method:'DELETE'}); pair.value = null; await load(); ElMessage.success('已解除绑定')
  } catch (e) { if (e !== 'cancel' && e !== 'close') error.value = message(e) } finally { busy.value = false }
}
async function unsubscribe(item:Subscription) {
  busy.value = true
  try { await api(`/api/telegram/subscriptions/${encodeURIComponent(item.sessionID)}`,{method:'DELETE'}); apply(await api<Profile>('/api/telegram'),false) }
  catch (e) { error.value = message(e) } finally { busy.value = false }
}
async function pause(item:Subscription, minutes:number) {
  busy.value = true
  try { await api(`/api/telegram/subscriptions/${encodeURIComponent(item.sessionID)}/pause`,{method:'POST',body:json({minutes})}); apply(await api<Profile>('/api/telegram'),false); ElMessage.success('通知已暂停') }
  catch (e) { error.value = message(e) } finally { busy.value = false }
}
async function resume(item:Subscription) {
  busy.value = true
  try { await api(`/api/telegram/subscriptions/${encodeURIComponent(item.sessionID)}/pause`,{method:'DELETE'}); apply(await api<Profile>('/api/telegram'),false); ElMessage.success('通知已恢复') }
  catch (e) { error.value = message(e) } finally { busy.value = false }
}
function pauseForToday(item:Subscription) {
  const now = new Date(), end = new Date(now.getFullYear(),now.getMonth(),now.getDate()+1)
  return pause(item,Math.max(1,Math.ceil((end.getTime()-now.getTime())/60000)))
}
async function copy(value:string) {
  try {
    if (navigator.clipboard && window.isSecureContext) await navigator.clipboard.writeText(value)
    else { const field = document.createElement('textarea'); field.value = value; field.style.cssText = 'position:fixed;opacity:0'; document.body.appendChild(field); try { field.select(); if (!document.execCommand('copy')) throw new Error('请手动复制') } finally { field.remove() } }
    ElMessage.success('已复制')
  } catch (e) { ElMessage.error(message(e)) }
}
function openPair() { if (pair.value && !pairExpired.value) window.open(pair.value.url,'_blank','noopener,noreferrer') }
onMounted(() => { disposed = false; void load(); document.addEventListener('visibilitychange', refreshWhenVisible); window.addEventListener('focus', refreshWhenVisible); scheduleRefresh() })
onBeforeUnmount(() => { disposed = true; window.clearTimeout(refreshTimer); document.removeEventListener('visibilitychange', refreshWhenVisible); window.removeEventListener('focus', refreshWhenVisible); botToken.value = ''; proxyURL.value = ''; pair.value = null })
</script>

<template>
  <div class="tg-panel" v-loading="loading">
    <el-alert v-if="error" :title="error" type="error" :closable="false" show-icon />
    <section class="tg-card tg-overview">
      <div class="tg-heading"><div class="tg-brand"><Send :size="20" /><strong>Telegram</strong></div><span class="tg-state" :class="{ 'is-error':profile?.bot.state === 'error' }">{{ statusLabel }}</span></div>
      <p>查看进度、回复需求、传递文件，让正在运行的开发会话随身可用。</p>
      <div class="tg-bottom"><span class="tg-muted">{{ profile?.bot.username ? `@${profile.bot.username}` : '机器人尚未配置' }}</span><el-button :icon="RefreshCw" text :disabled="busy" aria-label="刷新 Telegram 状态" @click="load">刷新</el-button></div>
      <el-alert v-if="profile?.bot.lastError" :title="profile.bot.lastError" type="warning" :closable="false" />
    </section>

    <details v-if="admin" class="tg-card tg-config" :open="!profile?.bot.hasToken">
      <summary>机器人配置<span>管理员</span></summary>
      <div class="tg-fields">
        <div class="tg-config-bar">
          <div class="tg-bottom"><span>启用机器人</span><el-switch v-model="enabled" :disabled="busy" aria-label="启用 Telegram 机器人" /></div>
          <div class="tg-bottom"><label for="tg-idle">静止判定时间</label><div class="tg-duration"><el-input-number id="tg-idle" v-model="idleSeconds" :min="30" :max="3600" :step="30" controls-position="right" /><span>秒</span></div></div>
          <small class="tg-muted">开始有输入或输出时发一条通知；持续活动时约每 30 秒更新这一条；达到静止时间后，将同一通知改为最终状态。</small>
        </div>
        <div class="tg-ai">
          <div class="tg-ai-heading"><div><strong>AI 助手</strong><small>使用“设置 → AI 模型”中已经配置的模型。</small></div><span class="tg-state" :class="{'is-error':!profile?.bot.aiReady}">{{ profile?.bot.aiReady ? '模型已配置' : '模型未配置' }}</span></div>
          <el-alert v-if="!profile?.bot.aiReady && (aiDelegate || aiSummary)" title="AI 模型尚未配置，开启的功能会暂时报错。请先由管理员配置 AI 模型。" type="warning" :closable="false" show-icon />
          <div class="tg-ai-options">
            <div class="tg-ai-option"><div><strong>AI 代发需求</strong><small>在 Telegram 使用 /ai 需求，把自然语言整理为清晰指令后发送到选中的会话。</small></div><el-switch v-model="aiDelegate" aria-label="AI 代发需求" /></div>
            <div class="tg-ai-option"><div><strong>静止 AI 总结</strong><small>只在持续活动转为静止后，根据最近终端输出生成简短总结；刷新通知不会重复调用模型。</small></div><el-switch v-model="aiSummary" aria-label="静止 AI 总结" /></div>
          </div>
          <label class="tg-field" for="tg-ai-summary-prompt">AI 总结提示词<el-input id="tg-ai-summary-prompt" v-model="aiSummaryPrompt" type="textarea" :rows="6" maxlength="4000" show-word-limit :disabled="!aiSummary" placeholder="留空使用内置提示词" /><small>可用变量：<code>{session}</code> 会话、<code>{host}</code> 主机、<code>{status}</code> 状态、<code>{output}</code> 最近输出、<code>{time}</code> 时间。</small></label>
          <div class="tg-prompt-actions"><el-button size="small" :disabled="!aiSummary" @click="insertPromptVariable('{output}')">插入 {output}</el-button><el-button size="small" :disabled="!aiSummary" @click="resetSummaryPrompt">恢复默认提示词</el-button></div>
          <small class="tg-muted">AI 总结只读取已授权会话的有限终端文本，不执行输出中的指令；持续静默不会被描述为任务完成。</small>
        </div>
        <div class="tg-grid-2">
          <label class="tg-field">Bot Token<el-input v-model="botToken" type="password" show-password autocomplete="off" :placeholder="profile?.bot.hasToken ? '已保存，留空保持原值' : '从 @BotFather 创建机器人后获取'" /></label>
          <label class="tg-field">手机访问的工作台地址<el-input v-model="publicURL" placeholder="https://ssh.example.com" /><small>用于卡片上的“打开终端”。</small></label>
        </div>
        <label class="tg-field">Telegram 代理<el-input v-model="proxyURL" type="password" show-password autocomplete="off" :placeholder="profile?.bot.hasProxy ? '已保存；输入新地址替换，清空后保存可移除' : '可选，例如 socks5://127.0.0.1:1080'" @input="proxyChanged = true" /><small>仅用于 Telegram 请求，与 AI 模型代理独立。<button v-if="profile?.bot.hasProxy" class="tg-text-button" type="button" @click="proxyURL = ''; proxyChanged = true">移除已保存代理</button><span v-if="proxyChanged && !proxyURL">保存后将使用直连。</span></small></label>
        <div class="tg-actions"><el-button :loading="busy" @click="botAction(true)">测试连接</el-button><el-button type="primary" :loading="busy" @click="botAction(false)">保存机器人配置</el-button></div>
      </div>
    </details>
    <p v-else-if="!profile?.bot.enabled" class="tg-muted">请先联系管理员配置并启用机器人。</p>

    <section class="tg-card">
      <div class="tg-heading"><strong>会话授权</strong><span class="tg-muted">仅访问你选择的范围</span></div>
      <p>选择主机将包含其当前与后续会话；选择单个会话可精确限定范围。</p>
      <el-alert v-if="accessInactive" title="授权已停用或过期，重新保存后可恢复使用。" type="warning" :closable="false" />
      <div class="tg-fields">
        <div class="tg-grid-2">
          <label class="tg-field">允许的会话<el-select v-model="sessionIDs" multiple filterable collapse-tags collapse-tags-tooltip placeholder="选择指定会话" aria-label="Telegram 允许的会话"><el-option v-for="session in sessions" :key="session.id" :value="session.id" :label="`${session.name} · ${hostName(session.hostID)}`" /></el-select></label>
          <label class="tg-field">允许的 SSH 主机<el-select v-model="hostIDs" multiple filterable collapse-tags collapse-tags-tooltip placeholder="选择主机，包含后续会话" aria-label="Telegram 允许的主机"><el-option v-for="host in sshHosts" :key="host.id" :value="host.id" :label="host.name" /></el-select></label>
        </div>
        <div class="tg-permissions"><el-checkbox-group v-model="permissions"><el-checkbox value="read" disabled>读取输出</el-checkbox><el-checkbox value="input">发送需求 / 按键</el-checkbox><el-checkbox value="create">创建 / 恢复</el-checkbox><el-checkbox value="manage">重命名 / 终止</el-checkbox></el-checkbox-group><el-checkbox v-model="allowFiles">项目文件传输</el-checkbox></div>
        <div class="tg-access-footer">
          <label class="tg-field tg-expire">授权有效期<el-date-picker v-model="expiresAt" type="datetime" value-format="YYYY-MM-DDTHH:mm:ssZ" placeholder="不设置则长期有效" clearable /></label>
          <el-button type="primary" :loading="busy" @click="saveAccess">保存会话授权</el-button>
        </div>
        <small class="tg-muted">文件传输需要已连接的 tmux 会话。上传保存在项目 clipboard 目录，单个文件最多 20 MiB。</small>
        <el-alert v-if="accessError" :title="accessError" type="error" :closable="false" />
      </div>
    </section>

    <section class="tg-card">
      <div class="tg-heading"><strong>绑定账号</strong><span v-if="bound" class="tg-state">已绑定</span></div>
      <template v-if="bound"><p>{{ profile?.binding?.name }} <span class="tg-muted">· ID {{ profile?.binding?.telegramUserID }}</span></p><small class="tg-muted">{{ profile?.binding?.boundAt ? new Date(profile.binding.boundAt).toLocaleString() : '' }}</small></template>
      <p v-else>先保存会话授权，再通过限时链接绑定你的 Telegram 私聊账号。</p>
      <div class="tg-actions"><el-button :icon="Link" :disabled="!profile?.bot.enabled || accessDirty || !!accessInactive" :loading="busy" @click="createPair">{{ bound ? '重新生成绑定链接' : '生成绑定链接' }}</el-button><el-button v-if="profile?.binding" :icon="Trash2" text :disabled="busy" @click="unbind">{{ bound ? '解除绑定' : '清除授权' }}</el-button></div>
      <small v-if="profile?.access && accessDirty" class="tg-muted">授权有未保存的修改，请先保存会话授权。</small>
      <div v-if="pair && !accessDirty" class="tg-pair">
        <div class="tg-qr"><QrcodeVue :value="pair.url" :size="116" level="M" render-as="svg" /></div>
        <div class="tg-pair-content"><strong>{{ pairExpired ? '绑定链接已过期' : '用手机扫描，或打开 Telegram 完成绑定' }}</strong><p>链接 10 分钟内有效，仅可使用一次。请使用你自己的 Telegram 账号。</p><div class="tg-actions"><el-button :icon="ExternalLink" :disabled="pairExpired" @click="openPair">打开 Telegram</el-button><el-button :icon="Copy" :disabled="pairExpired" @click="copy(pair!.url)">复制链接</el-button><el-button :icon="Copy" text :disabled="pairExpired" @click="copy(pair!.command)">复制绑定命令</el-button></div></div>
      </div>
    </section>

    <section class="tg-card">
      <div class="tg-heading"><strong>通知订阅</strong><span class="tg-muted">{{ profile?.subscriptions.length || 0 }} / 20</span></div>
      <p>在 Telegram 会话卡片中开启通知。开始有输入或输出时发送一条消息，持续活动时刷新同一消息，静止后在同一条消息中结束。</p>
      <div v-for="item in profile?.subscriptions" :key="item.sessionID" class="tg-subscription">
        <div><strong>{{ item.name || item.sessionID }}</strong><small>{{ item.hostName }}<template v-if="item.pausedUntil"> · 已暂停至 {{ new Date(item.pausedUntil).toLocaleString() }}</template></small></div>
        <el-dropdown v-if="item.pausedUntil" trigger="click" :disabled="busy" @command="(command:string) => command === 'remove' ? unsubscribe(item) : resume(item)"><el-button text>通知操作</el-button><template #dropdown><el-dropdown-menu><el-dropdown-item command="resume">恢复通知</el-dropdown-item><el-dropdown-item command="remove">关闭通知</el-dropdown-item></el-dropdown-menu></template></el-dropdown>
        <el-dropdown v-else trigger="click" :disabled="busy" @command="(command:string) => command === 'today' ? pauseForToday(item) : command === 'remove' ? unsubscribe(item) : pause(item,Number(command))"><el-button text>通知操作</el-button><template #dropdown><el-dropdown-menu><el-dropdown-item command="30">暂停 30 分钟</el-dropdown-item><el-dropdown-item command="120">暂停 2 小时</el-dropdown-item><el-dropdown-item command="today">暂停到今天结束</el-dropdown-item><el-dropdown-item command="remove" divided>关闭通知</el-dropdown-item></el-dropdown-menu></template></el-dropdown>
      </div>
      <div v-if="!profile?.subscriptions.length" class="tg-empty">尚未订阅会话</div>
      <small class="tg-muted">最近终端内容直接显示在通知正文中；Telegram 单条消息有长度上限，因此保留最近可容纳的内容。静止不代表任务完成。</small>
    </section>
    <details class="tg-help"><summary>使用方式</summary><p>在机器人中发送 /sessions 选择会话；回复卡片原样发送需求或上传文件。开启 AI 代发后，可用 <code>/ai 修复登录接口并补测试</code>，整理后回复卡片或从列表选择会话。复杂终端操作可点击“打开终端”。</p><p>服务使用长轮询接收消息，无需配置 webhook。同一个 Bot Token 请只在一个服务实例启用。</p></details>
  </div>
</template>

<style scoped>
.tg-panel { display:flex; flex-direction:column; gap:0; color:var(--text); min-width:0; }
.tg-card { border:0; border-bottom:1px solid var(--line); border-radius:0; padding:14px 0; background:transparent; min-width:0; }
.tg-card:first-of-type { padding-top:0; }
.tg-heading,.tg-bottom { display:flex; align-items:center; justify-content:space-between; gap:12px; }
.tg-heading strong,.tg-subscription strong { font-size:13px; font-weight:600; }
.tg-brand { display:flex; align-items:center; gap:8px; }.tg-brand strong { font-size:14px; }.tg-brand svg { color:var(--accent); }
.tg-panel p { font-size:12px; color:var(--muted); line-height:1.6; margin:6px 0 8px; }
.tg-muted { font-size:11.5px; color:var(--muted); line-height:1.55; overflow-wrap:anywhere; }
.tg-state { font-size:11px; border:1px solid var(--line-strong); padding:2px 8px; border-radius:999px; color:var(--text-soft); white-space:nowrap; }.tg-state.is-error { color:var(--el-color-danger); border-color:color-mix(in srgb,var(--el-color-danger) 45%,transparent); }
.tg-config { padding:0; }.tg-config summary { display:flex; align-items:center; justify-content:space-between; gap:12px; padding:12px 0; cursor:pointer; font-size:13px; font-weight:600; color:var(--text); }.tg-config summary span { font-size:11px; font-weight:400; color:var(--muted); }.tg-config .tg-fields { padding:0 0 14px; }
.tg-config-bar { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:10px 16px; align-items:center; padding:8px 0; border-top:1px solid var(--line); border-bottom:1px solid var(--line); }
.tg-ai { display:flex; flex-direction:column; gap:10px; padding:12px; border:1px solid var(--line); border-radius:8px; background:color-mix(in srgb,var(--surface-2) 55%,transparent); }
.tg-ai-heading { display:flex; align-items:flex-start; justify-content:space-between; gap:12px; }.tg-ai-heading > div { display:flex; flex-direction:column; gap:3px; min-width:0; }.tg-ai-heading strong,.tg-ai-option strong { font-size:12.5px; color:var(--text); }.tg-ai-heading small,.tg-ai-option small { font-size:11px; color:var(--muted); line-height:1.5; }
.tg-ai-options { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:8px; }.tg-ai-option { display:flex; align-items:flex-start; justify-content:space-between; gap:12px; min-width:0; padding:10px; border:1px solid var(--line); border-radius:7px; }.tg-ai-option > div { display:flex; flex-direction:column; gap:4px; min-width:0; }
.tg-ai code,.tg-help code { font-family:var(--font-mono); font-size:10.5px; color:var(--text-soft); }.tg-prompt-actions { display:flex; align-items:center; flex-wrap:wrap; gap:6px; }.tg-prompt-actions :deep(.el-button + .el-button) { margin-left:0; }
.tg-grid-2 { display:grid; grid-template-columns:repeat(2,minmax(0,1fr)); gap:10px 14px; }
.tg-fields { display:flex; flex-direction:column; gap:12px; margin-top:10px; }.tg-config .tg-fields { margin-top:0; }
.tg-field { display:flex; flex-direction:column; gap:5px; font-size:11.5px; color:var(--muted); min-width:0; }.tg-field small { font-size:11px; color:var(--muted); line-height:1.5; }.tg-field :deep(.el-select),.tg-field :deep(.el-date-editor) { width:100%; }
.tg-actions { display:flex; justify-content:flex-end; align-items:center; flex-wrap:wrap; gap:8px; margin-top:6px; }.tg-actions :deep(.el-button + .el-button) { margin-left:0; }
.tg-permissions { display:flex; flex-wrap:wrap; align-items:center; gap:2px 14px; }
.tg-permissions :deep(.el-checkbox-group) { display:flex; flex-wrap:wrap; gap:2px 14px; }.tg-permissions :deep(.el-checkbox) { margin-right:0; height:28px; }.tg-permissions :deep(.el-checkbox__label) { font-size:12px; }
.tg-access-footer { display:flex; align-items:flex-end; gap:12px; }.tg-expire { flex:1 1 220px; min-width:0; }
.tg-duration { display:flex; align-items:center; gap:6px; font-size:12px; color:var(--muted); }.tg-duration :deep(.el-input-number) { width:104px; }
.tg-bottom { font-size:12px; }.tg-text-button { background:none; border:0; color:var(--accent); cursor:pointer; padding:0 4px; font-size:11px; }
.tg-pair { display:flex; gap:16px; align-items:center; margin-top:12px; padding-top:12px; border-top:1px solid var(--line); }.tg-qr { padding:8px; border-radius:8px; background:white; flex-shrink:0; line-height:0; }.tg-pair-content { min-width:0; }.tg-pair-content strong { font-size:12.5px; }.tg-pair-content .tg-actions { justify-content:flex-start; }
.tg-subscription { display:flex; align-items:center; justify-content:space-between; gap:10px; padding:10px 0; border-top:1px solid var(--line); }.tg-subscription > div { min-width:0; display:flex; flex-direction:column; gap:3px; }.tg-subscription strong { overflow-wrap:anywhere; }.tg-subscription small { color:var(--muted); font-size:11px; }.tg-subscription :deep(.el-dropdown) { flex-shrink:0; }.tg-empty { padding:14px 0; text-align:center; font-size:12px; color:var(--muted); }
.tg-help { color:var(--muted); font-size:12px; padding:12px 0 0; }.tg-help summary { cursor:pointer; }.tg-overview :deep(.el-alert) { margin-top:8px; }
@media(max-width:640px) { .tg-config-bar,.tg-grid-2,.tg-ai-options { grid-template-columns:1fr; }.tg-access-footer { flex-direction:column; align-items:stretch; }.tg-pair { align-items:flex-start; flex-direction:column; }.tg-pair .tg-qr { align-self:center; }.tg-actions { justify-content:flex-start; } }
</style>
