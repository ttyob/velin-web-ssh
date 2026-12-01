<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";
import {
  Copy,
  Download,
  ExternalLink,
  FileText,
  KeyRound,
  Link2,
  LockKeyhole,
  QrCode,
  RefreshCw,
  Search,
  Server,
  ShieldCheck,
  Square,
  Trash2,
  UnlockKeyhole,
} from "@lucide/vue";
import { ElMessage, ElMessageBox } from "element-plus";
import QrcodeVue from "qrcode.vue";
import { api, json } from "../api";
import type { FileShare, FileShareOwnerView } from "../types";

type ShareFilter = "all" | "active" | "ended";

const props = defineProps<{ modelValue: boolean }>();
const emit = defineEmits<{ "update:modelValue": [boolean] }>();

const shares = ref<FileShareOwnerView[]>([]);
const loading = ref(false);
const refreshing = ref(false);
const error = ref("");
const query = ref("");
const filter = ref<ShareFilter>("all");
const selected = ref<FileShareOwnerView>();
const detailOpen = ref(false);
const passwordOpen = ref(false);
const passwordTarget = ref<FileShareOwnerView>();
const newPassword = ref("");
const confirmPassword = ref("");
const passwordSaving = ref(false);
const passwordError = ref("");
let refreshTimer: number | undefined;

const counts = computed(() => ({
  all: shares.value.length,
  active: shares.value.filter((item) => isActive(item)).length,
  ended: shares.value.filter((item) => !isActive(item)).length,
}));
const filteredShares = computed(() => {
  const needle = query.value.trim().toLocaleLowerCase();
  return shares.value.filter((item) => {
    if (filter.value === "active" && !isActive(item)) return false;
    if (filter.value === "ended" && isActive(item)) return false;
    if (!needle) return true;
    return [item.fileName, item.remotePath, item.hostName || ""]
      .some((value) => value.toLocaleLowerCase().includes(needle));
  });
});
const selectedURL = computed(() => selected.value ? absoluteURL(selected.value) : "");

watch(() => props.modelValue, (open) => {
  stopRefresh();
  if (!open) {
    detailOpen.value = false;
    passwordOpen.value = false;
    return;
  }
  query.value = "";
  filter.value = "all";
  void loadShares();
  refreshTimer = window.setInterval(() => void loadShares(true), 10000);
}, { immediate: true });

onBeforeUnmount(stopRefresh);

function stopRefresh() {
  if (refreshTimer !== undefined) window.clearInterval(refreshTimer);
  refreshTimer = undefined;
}

function isActive(item: FileShare) {
  return item.active && new Date(item.expiresAt).getTime() > Date.now();
}

async function loadShares(background = false) {
  if (background && (loading.value || refreshing.value)) return;
  if (background) refreshing.value = true;
  else loading.value = true;
  error.value = "";
  try {
    shares.value = await api<FileShareOwnerView[]>("/api/file-shares");
    if (selected.value) {
      selected.value = shares.value.find((item) => item.id === selected.value?.id);
      if (!selected.value) detailOpen.value = false;
    }
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : "读取分享记录失败";
    if (!background) ElMessage.error(error.value);
  } finally {
    loading.value = false;
    refreshing.value = false;
  }
}

function absoluteURL(item: FileShare) {
  if (!item.url) return "";
  return new URL(item.url, location.origin).href;
}

async function copyURL(item: FileShare) {
  const value = absoluteURL(item);
  if (!value) {
    ElMessage.error("分享链接不可用");
    return;
  }
  try {
    await navigator.clipboard.writeText(value);
  } catch {
    const input = document.createElement("textarea");
    input.value = value;
    input.style.position = "fixed";
    input.style.opacity = "0";
    document.body.appendChild(input);
    input.select();
    document.execCommand("copy");
    input.remove();
  }
  ElMessage.success("分享链接已复制");
}

function openDetail(item: FileShareOwnerView) {
  selected.value = item;
  detailOpen.value = true;
}

function openURL(item: FileShare) {
  const value = absoluteURL(item);
  if (value) window.open(value, "_blank", "noopener,noreferrer");
}

function openPassword(item: FileShareOwnerView) {
  passwordTarget.value = item;
  newPassword.value = "";
  confirmPassword.value = "";
  passwordError.value = "";
  passwordOpen.value = true;
}

async function savePassword() {
  if (!passwordTarget.value || passwordSaving.value) return;
  passwordError.value = "";
  if (newPassword.value && newPassword.value.length < 4) {
    passwordError.value = "新密码至少需要 4 个字符";
    return;
  }
  if (newPassword.value !== confirmPassword.value) {
    passwordError.value = "两次输入的密码不一致";
    return;
  }
  passwordSaving.value = true;
  try {
    const updated = await api<FileShareOwnerView>(
      `/api/file-shares/${encodeURIComponent(passwordTarget.value.id)}/password`,
      { method: "PUT", body: json({ password: newPassword.value }) },
    );
    shares.value = shares.value.map((item) => item.id === updated.id ? updated : item);
    if (selected.value?.id === updated.id) selected.value = updated;
    passwordOpen.value = false;
    ElMessage.success(newPassword.value ? "分享密码已更新" : "已取消分享密码保护");
  } catch (cause) {
    passwordError.value = cause instanceof Error ? cause.message : "更新分享密码失败";
  } finally {
    passwordSaving.value = false;
  }
}

async function revoke(item: FileShareOwnerView) {
  if (!isActive(item)) return;
  try {
    await ElMessageBox.confirm(
      "中止后访客将无法继续访问和下载。记录会保留在“已结束”中。",
      "中止文件分享",
      { confirmButtonText: "立即中止", cancelButtonText: "取消", type: "warning", closeOnClickModal: false },
    );
    await api(`/api/file-shares/${encodeURIComponent(item.id)}`, { method: "DELETE" });
    await loadShares(true);
    ElMessage.success("文件分享已中止");
  } catch (cause) {
    if (cause !== "cancel" && cause !== "close")
      ElMessage.error(cause instanceof Error ? cause.message : "中止分享失败");
  }
}

async function remove(item: FileShareOwnerView) {
  try {
    await ElMessageBox.confirm(
      `将彻底删除“${item.fileName}”的分享记录，链接会立即失效且无法恢复。远程原文件不会被删除。`,
      "删除分享记录",
      { confirmButtonText: "彻底删除", cancelButtonText: "取消", type: "warning", closeOnClickModal: false },
    );
    await api(`/api/file-shares/${encodeURIComponent(item.id)}/record`, { method: "DELETE" });
    shares.value = shares.value.filter((entry) => entry.id !== item.id);
    if (selected.value?.id === item.id) detailOpen.value = false;
    selected.value = undefined;
    ElMessage.success("分享记录已删除");
  } catch (cause) {
    if (cause !== "cancel" && cause !== "close")
      ElMessage.error(cause instanceof Error ? cause.message : "删除分享失败");
  }
}

function formatSize(value?: number) {
  if (!value || value < 0) return "—";
  if (value < 1024) return `${value} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let amount = value / 1024;
  let index = 0;
  while (amount >= 1024 && index < units.length - 1) {
    amount /= 1024;
    index++;
  }
  return `${amount >= 10 ? amount.toFixed(0) : amount.toFixed(1)} ${units[index]}`;
}

function formatDate(value?: string) {
  if (!value) return "—";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "—";
  return date.toLocaleString("zh-CN", {
    year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false,
  });
}

function statusLabel(item: FileShare) {
  if (isActive(item)) return "分享中";
  return new Date(item.expiresAt).getTime() <= Date.now() ? "已过期" : "已中止";
}
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    title="我的文件分享"
    width="min(1080px, calc(100vw - 24px))"
    class="my-file-shares-dialog"
    append-to-body
    destroy-on-close
    @update:model-value="emit('update:modelValue', $event)"
  >
    <template #header>
      <div class="my-shares-header">
        <span class="my-shares-header-icon"><Link2 :size="19" /></span>
        <div><strong>我的文件分享</strong><small>管理所有 SFTP 主机上的分享链接</small></div>
      </div>
    </template>

    <div class="my-shares-content">
      <div class="my-shares-toolbar">
        <div class="my-shares-tabs" role="tablist" aria-label="分享状态">
          <button v-for="option in [{ key: 'all', label: '全部' }, { key: 'active', label: '有效分享' }, { key: 'ended', label: '已结束' }]" :key="option.key" role="tab" :aria-selected="filter === option.key" :class="{ active: filter === option.key }" @click="filter = option.key as ShareFilter">{{ option.label }}<small>{{ counts[option.key as ShareFilter] }}</small></button>
        </div>
        <div class="my-shares-tools">
          <label class="my-shares-search"><Search :size="14" /><input v-model="query" aria-label="搜索分享" placeholder="搜索文件、路径或主机" /><button v-if="query" type="button" aria-label="清除搜索" @click="query = ''">×</button></label>
          <el-button :icon="RefreshCw" :loading="refreshing" aria-label="刷新分享列表" @click="loadShares(true)" />
        </div>
      </div>

      <div v-if="error" class="my-shares-error" role="alert"><span>{{ error }}</span><button type="button" @click="loadShares()">重新加载</button></div>
      <el-skeleton v-if="loading && !shares.length" :rows="7" animated class="my-shares-loading" />
      <el-empty v-else-if="!filteredShares.length" :image-size="52" :description="query ? '没有匹配的分享记录' : filter === 'active' ? '暂无有效分享' : filter === 'ended' ? '暂无已结束分享' : '还没有文件分享'" />

      <div v-else class="my-shares-table-wrap">
        <div class="my-shares-table" role="table" aria-label="文件分享列表">
          <div class="my-shares-table-head" role="row">
            <span role="columnheader">文件 / 主机</span><span role="columnheader">路径</span><span role="columnheader">大小</span><span role="columnheader">分享时间</span><span role="columnheader">下载次数</span><span role="columnheader">过期时间</span><span role="columnheader">密码 / 状态</span><span role="columnheader">操作</span>
          </div>
          <article v-for="item in filteredShares" :key="item.id" class="my-shares-row" role="row" :class="{ inactive: !isActive(item) }">
            <span class="my-shares-file" role="cell"><span class="my-shares-file-icon"><FileText :size="17" /></span><span><strong :title="item.fileName">{{ item.fileName }}</strong><small><Server :size="11" />{{ item.hostName || "未知主机" }}</small></span></span>
            <span class="my-shares-path" role="cell" :title="item.remotePath">{{ item.remotePath }}</span>
            <span class="my-shares-mobile-meta">{{ formatSize(item.fileSize) }} · {{ item.downloadCount || 0 }} 次下载 · {{ item.passwordRequired ? "有密码" : "无密码" }} · {{ statusLabel(item) }}<small>分享 {{ formatDate(item.createdAt) }} · 过期 {{ formatDate(item.expiresAt) }}</small></span>
            <span role="cell" class="my-shares-mono">{{ formatSize(item.fileSize) }}</span>
            <span role="cell" class="my-shares-date">{{ formatDate(item.createdAt) }}</span>
            <span role="cell" class="my-shares-downloads"><Download :size="12" />{{ item.downloadCount || 0 }}</span>
            <span role="cell" class="my-shares-date">{{ formatDate(item.expiresAt) }}</span>
            <span class="my-shares-state" role="cell"><span><LockKeyhole v-if="item.passwordRequired" :size="12" /><UnlockKeyhole v-else :size="12" />{{ item.passwordRequired ? "有密码" : "无密码" }}</span><small :class="isActive(item) ? 'active' : 'ended'">{{ statusLabel(item) }}</small></span>
            <span class="my-shares-actions" role="cell">
              <el-tooltip content="查看分享详情"><button type="button" aria-label="查看分享详情" @click="openDetail(item)"><QrCode :size="15" /></button></el-tooltip>
              <el-tooltip content="重置密码"><button type="button" aria-label="重置密码" :disabled="!isActive(item)" @click="openPassword(item)"><KeyRound :size="15" /></button></el-tooltip>
              <el-tooltip v-if="isActive(item)" content="中止分享"><button type="button" aria-label="中止分享" @click="revoke(item)"><Square :size="14" /></button></el-tooltip>
              <el-tooltip content="删除分享记录"><button type="button" class="danger" aria-label="删除分享记录" @click="remove(item)"><Trash2 :size="15" /></button></el-tooltip>
            </span>
          </article>
        </div>
      </div>
    </div>

    <el-dialog v-model="detailOpen" title="分享详情" width="min(640px, calc(100vw - 28px))" class="my-share-detail-dialog" append-to-body>
      <template #header><div class="my-share-detail-title"><QrCode :size="18" /><span>分享详情</span></div></template>
      <div v-if="selected" class="my-share-detail">
        <section class="my-share-detail-qr"><div><QrcodeVue v-if="selectedURL" :value="selectedURL" :size="164" level="M" render-as="svg" background="#ffffff" foreground="#111817" /></div><span><QrCode :size="13" />扫码访问或下载</span></section>
        <section class="my-share-detail-main">
          <span class="my-share-detail-eyebrow"><span :class="['my-share-dot', isActive(selected) ? 'active' : 'ended']" />{{ statusLabel(selected) }}</span>
          <h2>{{ selected.fileName }}</h2>
          <code :title="selectedURL">{{ selectedURL }}</code>
          <div class="my-share-detail-actions"><el-button size="small" :icon="Copy" @click="copyURL(selected)">复制链接</el-button><el-button size="small" :icon="ExternalLink" @click="openURL(selected)">打开分享</el-button></div>
        </section>
        <dl class="my-share-detail-meta">
          <div><dt>主机</dt><dd><Server :size="12" />{{ selected.hostName || "未知主机" }}</dd></div>
          <div><dt>路径</dt><dd class="mono" :title="selected.remotePath">{{ selected.remotePath }}</dd></div>
          <div><dt>文件大小</dt><dd>{{ formatSize(selected.fileSize) }}</dd></div>
          <div><dt>分享时间</dt><dd>{{ formatDate(selected.createdAt) }}</dd></div>
          <div><dt>下载次数</dt><dd><Download :size="12" />{{ selected.downloadCount || 0 }} 次</dd></div>
          <div><dt>过期时间</dt><dd>{{ formatDate(selected.expiresAt) }}</dd></div>
          <div><dt>保护密码</dt><dd><LockKeyhole :size="12" />{{ selected.passwordRequired ? "已设置（不可查看明文）" : "未设置" }}</dd></div>
          <div><dt>安全说明</dt><dd><ShieldCheck :size="12" />公开页不显示服务器路径</dd></div>
        </dl>
      </div>
      <template #footer><div class="my-share-detail-footer"><span v-if="selected && isActive(selected)"><el-button :icon="KeyRound" @click="openPassword(selected)">重置密码</el-button><el-button type="warning" plain :icon="Square" @click="revoke(selected)">中止分享</el-button></span><el-button @click="detailOpen = false">关闭</el-button></div></template>
    </el-dialog>

    <el-dialog v-model="passwordOpen" title="重置分享密码" width="min(420px, calc(100vw - 28px))" class="my-share-password-dialog" append-to-body :close-on-click-modal="false">
      <template #header><div class="my-share-detail-title"><KeyRound :size="18" /><span>重置分享密码</span></div></template>
      <form class="my-share-password-form" @submit.prevent="savePassword">
        <div class="my-share-password-file"><FileText :size="17" /><span><strong>{{ passwordTarget?.fileName }}</strong><small>留空并保存可取消密码保护</small></span></div>
        <label>新密码<el-input v-model="newPassword" type="password" show-password maxlength="128" autocomplete="new-password" placeholder="至少 4 个字符；留空取消密码" /></label>
        <label>确认新密码<el-input v-model="confirmPassword" type="password" show-password maxlength="128" autocomplete="new-password" placeholder="再次输入新密码" /></label>
        <span v-if="passwordError" class="my-share-password-error" role="alert">{{ passwordError }}</span>
        <div class="my-share-password-note"><ShieldCheck :size="14" /><span>密码只会以哈希形式保存。修改密码后，已建立的分享访问会话会失效。</span></div>
      </form>
      <template #footer><el-button @click="passwordOpen = false">取消</el-button><el-button type="primary" :loading="passwordSaving" @click="savePassword">保存密码</el-button></template>
    </el-dialog>
  </el-dialog>
</template>

<style scoped>
.my-shares-header, .my-share-detail-title { display: flex; align-items: center; gap: 9px; min-width: 0; }
.my-shares-header-icon { display: grid; place-items: center; width: 32px; height: 32px; color: var(--accent); border: 1px solid var(--accent-border); border-radius: 6px; background: var(--accent-surface); }
.my-shares-header > div { display: grid; gap: 2px; min-width: 0; }
.my-shares-header strong { font-size: 13px; font-weight: 600; }
.my-shares-header small { color: var(--muted); font-size: 11px; }
.my-shares-content { min-width: 0; }
.my-shares-toolbar { display: flex; align-items: center; justify-content: space-between; gap: 14px; margin-bottom: 14px; }
.my-shares-tabs { display: flex; align-items: center; gap: 2px; min-width: 0; border-bottom: 1px solid var(--line); }
.my-shares-tabs button { display: inline-flex; align-items: center; gap: 6px; height: 36px; margin-bottom: -1px; padding: 0 12px; color: var(--muted); border: 0; border-bottom: 2px solid transparent; background: transparent; font: inherit; font-size: 12px; cursor: pointer; }
.my-shares-tabs button:hover { color: var(--text); }
.my-shares-tabs button.active { color: var(--text); border-bottom-color: var(--accent); }
.my-shares-tabs small { display: grid; min-width: 17px; height: 17px; padding: 0 5px; place-items: center; color: var(--muted); border-radius: 9px; background: var(--surface-2); font-size: 10px; line-height: 1; }
.my-shares-tools { display: flex; align-items: center; gap: 6px; flex: none; }
.my-shares-search { display: flex; align-items: center; gap: 6px; width: 220px; height: 30px; padding: 0 8px; color: var(--muted); border: 1px solid var(--line); border-radius: 4px; background: var(--surface-2); }
.my-shares-search:focus-within { border-color: var(--accent); }
.my-shares-search input { width: 100%; min-width: 0; border: 0; outline: 0; background: transparent; color: var(--text); font: inherit; font-size: 12px; }
.my-shares-search button { padding: 0; color: inherit; border: 0; background: none; cursor: pointer; }
.my-shares-error { display: flex; justify-content: space-between; gap: 12px; margin-bottom: 10px; padding: 8px 10px; color: var(--danger); border: 1px solid color-mix(in srgb, var(--danger) 35%, var(--line)); border-radius: 4px; background: color-mix(in srgb, var(--danger) 8%, var(--surface)); font-size: 12px; }
.my-shares-error button { color: inherit; border: 0; background: none; cursor: pointer; }
.my-shares-loading { padding: 18px 0; }
.my-shares-table-wrap { overflow-x: auto; border: 1px solid var(--line); border-radius: 5px; }
.my-shares-table { min-width: 900px; }
.my-shares-table-head, .my-shares-row { display: grid; grid-template-columns: minmax(150px, 1.15fr) minmax(150px, 1.35fr) 72px 130px 74px 130px 105px 126px; column-gap: 10px; align-items: center; padding: 0 12px; }
.my-shares-table-head { min-height: 30px; color: var(--muted); border-bottom: 1px solid var(--line); background: var(--surface-2); font-size: 11px; }
.my-shares-row { min-height: 58px; border-bottom: 1px solid var(--line); font-size: 11px; }
.my-shares-row:last-child { border-bottom: 0; }
.my-shares-row:hover { background: var(--surface-2); }
.my-shares-row.inactive { opacity: .7; }
.my-shares-file { display: flex; align-items: center; gap: 8px; min-width: 0; }
.my-shares-file-icon { display: grid; flex: 0 0 auto; place-items: center; width: 28px; height: 28px; color: var(--accent); border: 1px solid var(--accent-border); border-radius: 4px; background: var(--accent-surface); }
.my-shares-file > span:last-child { display: grid; min-width: 0; gap: 2px; }
.my-shares-file strong, .my-shares-path { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.my-shares-file strong { color: var(--text); font-size: 12px; font-weight: 500; }
.my-shares-file small { display: flex; align-items: center; gap: 3px; color: var(--muted); font-size: 10px; }
.my-shares-path { color: var(--text-soft); font-family: var(--font-mono); font-size: 10px; }
.my-shares-mobile-meta { display: none; }
.my-shares-mono, .my-shares-date { color: var(--text-soft); white-space: nowrap; }
.my-shares-mono { font-family: var(--font-mono); }
.my-shares-downloads { display: inline-flex; align-items: center; gap: 4px; color: var(--text-soft); }
.my-shares-state { display: grid; justify-items: start; gap: 3px; }
.my-shares-state > span { display: inline-flex; align-items: center; gap: 4px; color: var(--text-soft); }
.my-shares-state small { display: inline-flex; align-items: center; gap: 4px; font-size: 10px; }
.my-shares-state small::before { width: 5px; height: 5px; border-radius: 50%; background: currentColor; content: ''; }
.my-shares-state small.active { color: #69bd8b; }
.my-shares-state small.ended { color: var(--muted); }
.my-shares-actions { display: flex; align-items: center; gap: 1px; }
.my-shares-actions button { display: grid; place-items: center; width: 27px; height: 27px; padding: 0; color: var(--text-soft); border: 0; border-radius: 3px; background: transparent; cursor: pointer; }
.my-shares-actions button:hover:not(:disabled) { color: var(--text); background: var(--surface-3); }
.my-shares-actions button:disabled { opacity: .3; cursor: default; }
.my-shares-actions button.danger:hover { color: var(--danger); }
.my-share-detail { display: grid; grid-template-columns: 194px minmax(0, 1fr); gap: 18px; }
.my-share-detail-qr { display: grid; align-content: start; justify-items: center; gap: 8px; }
.my-share-detail-qr > div { display: grid; place-items: center; flex: none; width: 184px; height: 184px; padding: 9px; overflow: hidden; background: #fff; border-radius: 5px; }
.my-share-detail-qr > div > :deep(svg) { display: block; width: 164px; height: 164px; }
.my-share-detail-qr > span { display: inline-flex; align-items: center; gap: 5px; height: 13px; color: var(--muted); font-size: 11px; line-height: 13px; }
.my-share-detail-qr > span > :deep(svg) { flex: 0 0 13px; width: 13px; height: 13px; }
.my-share-detail-main { display: flex; flex-direction: column; align-items: flex-start; min-width: 0; gap: 8px; }
.my-share-detail-eyebrow { display: inline-flex; align-items: center; gap: 5px; color: var(--muted); font-size: 11px; }
.my-share-dot { width: 6px; height: 6px; border-radius: 50%; background: currentColor; }
.my-share-dot.active { color: #69bd8b; }
.my-share-dot.ended { color: var(--muted); }
.my-share-detail-main h2 { width: 100%; margin: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 16px; font-weight: 600; }
.my-share-detail-main code { display: block; width: 100%; min-width: 0; padding: 7px 8px; overflow: hidden; color: var(--text-soft); border: 1px solid var(--line); border-radius: 4px; background: var(--surface-2); font: 10px/1.5 var(--font-mono); text-overflow: ellipsis; white-space: nowrap; user-select: all; }
.my-share-detail-actions { display: flex; flex-wrap: wrap; gap: 6px; }
.my-share-detail-meta { grid-column: 1 / -1; display: grid; grid-template-columns: 1fr 1fr; gap: 0; margin: 4px 0 0; border-top: 1px solid var(--line); }
.my-share-detail-meta > div { display: grid; grid-template-columns: 72px minmax(0, 1fr); gap: 8px; min-width: 0; padding: 9px 0; border-bottom: 1px solid var(--line); }
.my-share-detail-meta > div:nth-child(odd) { padding-right: 14px; }
.my-share-detail-meta > div:nth-child(even) { padding-left: 14px; border-left: 1px solid var(--line); }
.my-share-detail-meta dt { color: var(--muted); font-size: 11px; }
.my-share-detail-meta dd { display: flex; align-items: center; gap: 5px; min-width: 0; margin: 0; overflow-wrap: anywhere; color: var(--text-soft); font-size: 11px; }
.my-share-detail-meta dd.mono { font-family: var(--font-mono); font-size: 10px; }
.my-share-detail-footer { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.my-share-detail-footer > span { display: flex; gap: 6px; }
.my-share-password-form { display: grid; gap: 14px; }
.my-share-password-file { display: flex; align-items: center; gap: 8px; min-width: 0; padding-bottom: 12px; border-bottom: 1px solid var(--line); color: var(--accent); }
.my-share-password-file span { display: grid; min-width: 0; gap: 2px; }
.my-share-password-file strong { overflow: hidden; color: var(--text); font-size: 12px; text-overflow: ellipsis; white-space: nowrap; }
.my-share-password-file small { color: var(--muted); font-size: 11px; }
.my-share-password-form label { display: grid; gap: 6px; color: var(--text-soft); font-size: 11px; }
.my-share-password-error { color: var(--danger); font-size: 11px; }
.my-share-password-note { display: flex; align-items: flex-start; gap: 6px; color: var(--muted); font-size: 11px; line-height: 1.5; }
.my-share-password-note svg { flex: 0 0 auto; color: var(--accent); }
@media (max-width: 760px) {
  .my-shares-toolbar { align-items: stretch; flex-direction: column; gap: 8px; }
  .my-shares-tabs { overflow-x: auto; }
  .my-shares-tabs button { flex: 0 0 auto; }
  .my-shares-tools { width: 100%; }
  .my-shares-search { width: 100%; }
  .my-shares-table-wrap { overflow: visible; border: 0; }
  .my-shares-table { min-width: 0; }
  .my-shares-table-head { display: none; }
  .my-shares-row { grid-template-columns: minmax(0, 1fr) auto; gap: 7px 10px; align-items: start; margin-bottom: 8px; padding: 11px; border: 1px solid var(--line); border-radius: 5px; background: var(--surface-2); }
  .my-shares-row:hover { background: var(--surface-2); }
  .my-shares-file { grid-column: 1; }
  .my-shares-path { grid-column: 1 / -1; }
  .my-shares-mobile-meta { display: grid; grid-column: 1 / -1; gap: 3px; color: var(--text-soft); font-size: 10px; }
  .my-shares-mobile-meta small { color: var(--muted); }
  .my-shares-mono, .my-shares-date, .my-shares-downloads, .my-shares-state { display: none; }
  .my-shares-actions { grid-column: 2; grid-row: 1; }
  .my-share-detail { grid-template-columns: 1fr; justify-items: center; }
  .my-share-detail-main { align-items: center; width: 100%; text-align: center; }
  .my-share-detail-meta { width: 100%; grid-template-columns: 1fr; }
  .my-share-detail-meta > div:nth-child(odd), .my-share-detail-meta > div:nth-child(even) { padding-right: 0; padding-left: 0; border-left: 0; }
  .my-share-detail-footer { align-items: stretch; flex-direction: column; }
  .my-share-detail-footer > span { justify-content: flex-end; }
}
@media (max-width: 480px) {
  .my-shares-header small { display: none; }
  .my-shares-tabs button { padding: 0 9px; font-size: 11px; }
  .my-shares-actions button { width: 25px; }
  .my-share-detail-qr > div { width: 160px; height: 160px; }
  .my-share-detail-qr > div > :deep(svg) { width: 142px; height: 142px; }
  .my-share-detail-footer > span { flex-wrap: wrap; justify-content: flex-start; }
}
</style>
