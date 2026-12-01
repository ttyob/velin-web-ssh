<script setup lang="ts">
import BrandLogo from "../components/BrandLogo.vue";
import { computed, onMounted, ref } from "vue";
import { useRoute } from "vue-router";
import {
  Clock3,
  Download,
  FileText,
  LoaderCircle,
  LockKeyhole,
  ShieldCheck,
  WifiOff,
} from "@lucide/vue";
import { ElMessage } from "element-plus";
import { api, json } from "../api";
import type { FileShare } from "../types";

const route = useRoute();
const token = computed(() => String(route.params.token || ""));
const share = ref<FileShare>();
const displayName = ref("");
const password = ref("");
const loading = ref(true);
const joining = ref(false);
const endedMessage = ref("");
const accessOptionsError = ref("");

const accessRequired = computed(() => share.value?.active && !share.value.authorized);
const expiresText = computed(() => share.value ? formatDate(share.value.expiresAt) : "");

onMounted(loadShare);

async function loadShare() {
  loading.value = true;
  endedMessage.value = "";
  accessOptionsError.value = "";
  try {
    share.value = await api<FileShare>(`/api/public/file-shares/${encodeURIComponent(token.value)}`);
    if (!share.value.active) endedMessage.value = "分享已中止或过期";
  } catch (error) {
    endedMessage.value = error instanceof Error ? error.message : "分享链接不存在";
  } finally {
    loading.value = false;
  }
}

async function joinShare() {
  if (joining.value) return;
  joining.value = true;
  try {
    share.value = await api<FileShare>(`/api/public/file-shares/${encodeURIComponent(token.value)}/access`, {
      method: "POST",
      body: json({ displayName: displayName.value, password: password.value }),
    });
    password.value = "";
    accessOptionsError.value = "";
    ElMessage.success("验证成功，可以下载文件");
  } catch (error) {
    const message = error instanceof Error ? error.message : "访问分享失败";
    if (!share.value?.passwordRequired && /分享已中止|链接不存在/.test(message)) {
      accessOptionsError.value = message;
      endedMessage.value = message;
    } else {
      ElMessage.error(message);
    }
  } finally {
    joining.value = false;
  }
}

function download() {
  if (!share.value?.active) return;
  const link = document.createElement("a");
  link.href = `/api/file-shares/${encodeURIComponent(token.value)}/download`;
  link.download = share.value.fileName || "download";
  link.rel = "noopener";
  document.body.appendChild(link);
  link.click();
  link.remove();
  ElMessage.success("文件已开始下载");
}

function formatDate(value: string) {
  return new Date(value).toLocaleString("zh-CN", {
    year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false,
  });
}
</script>

<template>
  <main class="file-share-page">
    <header class="file-share-header">
      <div class="file-share-brand">
        <span class="file-share-brand-mark"><BrandLogo :size="23" /></span>
        <strong>Jeex Terminal</strong>
      </div>
      <div class="file-share-heading">
        <span>文件分享</span><span class="file-share-heading-divider">/</span><span>{{ share?.fileName || "安全下载" }}</span>
      </div>
      <div class="file-share-status" :class="{ ended: endedMessage, ready: share?.authorized && !endedMessage }">
        <span class="file-share-status-dot" />{{ endedMessage ? "链接已失效" : share?.authorized ? "可下载" : "等待验证" }}
      </div>
    </header>

    <section class="file-share-main">
      <div v-if="loading" class="file-share-state">
        <span class="file-share-state-icon"><LoaderCircle :size="25" class="file-share-spinner" /></span>
        <strong>正在载入分享</strong>
        <p>请稍候，正在检查链接状态。</p>
      </div>

      <div v-else-if="endedMessage" class="file-share-state">
        <span class="file-share-state-icon ended"><WifiOff :size="25" /></span>
        <span class="file-share-eyebrow">下载链接不可用</span>
        <h1>分享已结束</h1>
        <p>{{ endedMessage }}</p>
        <small>如需继续访问，请联系分享者重新创建链接。</small>
      </div>

      <form v-else-if="accessRequired" class="file-share-panel" @submit.prevent="joinShare">
        <span class="file-share-panel-icon"><component :is="share?.passwordRequired ? LockKeyhole : FileText" :size="25" /></span>
        <span class="file-share-eyebrow">文件已安全送达</span>
        <h1>{{ share?.fileName }}</h1>
        <p v-if="share?.passwordRequired">此分享受密码保护。请输入分享者提供的密码后下载。</p>
        <p v-else>填写你的名称即可访问并下载此文件。</p>
        <div class="file-share-fields">
          <label for="file-share-display-name">你的名称</label>
          <el-input id="file-share-display-name" v-model="displayName" maxlength="40" placeholder="输入你的名称（可选）" autocomplete="name" />
          <template v-if="share?.passwordRequired">
            <label for="file-share-password">访问密码</label>
            <el-input id="file-share-password" v-model="password" type="password" show-password maxlength="128" placeholder="输入分享者提供的密码" autocomplete="current-password" />
          </template>
          <el-button type="primary" native-type="submit" :loading="joining" :disabled="Boolean(accessOptionsError)">{{ share?.passwordRequired ? "验证并访问" : "访问文件" }}</el-button>
        </div>
        <span v-if="accessOptionsError" class="file-share-access-error">{{ accessOptionsError }}</span>
        <span class="file-share-safe"><ShieldCheck :size="14" />仅可下载，不会暴露远程目录或主机信息</span>
      </form>

      <article v-else-if="share" class="file-share-card">
        <div class="file-share-file-icon"><FileText :size="34" /><span>FILE</span></div>
        <span class="file-share-eyebrow">共享文件</span>
        <h1 :title="share.fileName">{{ share.fileName }}</h1>
        <p>文件由远程主机实时提供，下载时才开始传输。</p>
        <div class="file-share-card-meta">
          <span><LockKeyhole :size="13" />{{ share.passwordRequired ? "密码保护" : "公开链接" }}</span>
          <span><Clock3 :size="13" />有效至 {{ expiresText }}</span>
        </div>
        <el-button class="file-share-download" type="primary" size="large" :icon="Download" @click="download">下载文件</el-button>
        <span class="file-share-safe"><ShieldCheck :size="14" />单文件分享 · 链接失效后无法继续下载</span>
      </article>
    </section>

    <footer class="file-share-footer">
      <span><FileText :size="13" />Jeex Terminal 安全文件分享</span>
      <span v-if="share"><Clock3 :size="12" />有效至 {{ expiresText }}</span>
    </footer>
  </main>
</template>

<style scoped>
.file-share-page { display: grid; grid-template-rows: 50px minmax(0, 1fr) 34px; width: 100%; min-height: 100vh; min-height: 100dvh; color: var(--text); background: var(--workspace-bg); }
.file-share-header { display: flex; align-items: center; gap: 18px; min-width: 0; padding: 0 18px; border-bottom: 1px solid var(--line); background: var(--sidebar-bg); }
.file-share-brand { display: flex; flex: 0 0 auto; align-items: center; gap: 8px; }
.file-share-brand strong { font-size: 13px; font-weight: 650; letter-spacing: -.2px; }
.file-share-brand-mark { display: grid; place-items: center; width: 29px; height: 29px; border: 1px solid var(--line-strong); border-radius: var(--radius-sm); background: var(--surface-2); }
.file-share-heading { display: flex; flex: 1; align-items: center; gap: 10px; min-width: 0; color: var(--muted); font-size: 12px; }
.file-share-heading > span:first-child { flex: none; }
.file-share-heading > span:last-child { overflow: hidden; color: var(--text-soft); text-overflow: ellipsis; white-space: nowrap; }
.file-share-heading-divider { color: var(--line-strong); }
.file-share-status { display: inline-flex; flex: 0 0 auto; align-items: center; gap: 6px; color: var(--muted); font-size: 11px; }
.file-share-status-dot { width: 6px; height: 6px; border-radius: 50%; background: var(--warning); }
.file-share-status.ready .file-share-status-dot { background: #70c98d; }
.file-share-status.ended .file-share-status-dot { background: var(--danger); }
.file-share-main { display: grid; place-items: center; min-height: 0; overflow: auto; padding: 40px 20px; background-image: radial-gradient(circle at 50% 0%, var(--accent-surface), transparent 52%); }
.file-share-state, .file-share-panel, .file-share-card { display: flex; flex-direction: column; align-items: center; width: min(460px, 100%); text-align: center; }
.file-share-state { gap: 12px; color: var(--muted); }
.file-share-state > strong { color: var(--text-soft); font-size: 14px; }
.file-share-state h1, .file-share-panel h1, .file-share-card h1 { max-width: 100%; margin: 0; overflow-wrap: anywhere; color: var(--text); font-size: 22px; font-weight: 600; line-height: 1.4; letter-spacing: -.4px; }
.file-share-state p, .file-share-panel > p, .file-share-card > p { max-width: 100%; margin: 0; overflow-wrap: anywhere; font-size: 13px; line-height: 1.8; }
.file-share-state small { font-size: 11px; }
.file-share-state-icon, .file-share-panel-icon { display: grid; place-items: center; margin-bottom: 8px; color: var(--accent); border: 1px solid var(--accent-border); border-radius: 13px; background: var(--accent-surface); }
.file-share-state-icon { width: 58px; height: 58px; }
.file-share-state-icon.ended { color: var(--danger); border-color: var(--line-strong); background: var(--surface); }
.file-share-panel { align-items: flex-start; padding: 30px; text-align: left; border: 1px solid var(--line); border-radius: 12px; background: var(--surface); box-shadow: 0 18px 52px var(--theme-shadow); }
.file-share-panel-icon { width: 48px; height: 48px; margin-bottom: 22px; }
.file-share-eyebrow { margin-bottom: 7px; color: var(--muted); font-size: 11px; }
.file-share-panel h1 { margin-bottom: 8px; font-size: 20px; }
.file-share-panel > p { margin-bottom: 24px; color: var(--muted); font-size: 12px; }
.file-share-fields { display: grid; gap: 8px; width: 100%; }
.file-share-fields label { color: var(--text-soft); font-size: 12px; }
.file-share-fields label:not(:first-child) { margin-top: 8px; }
.file-share-fields .el-button { width: 100%; margin: 12px 0 0; }
.file-share-safe { display: inline-flex; align-items: center; gap: 6px; margin-top: 20px; color: var(--muted); font-size: 11px; line-height: 1.5; }
.file-share-safe svg { flex: 0 0 auto; color: var(--accent); }
.file-share-access-error { margin-top: 12px; color: var(--danger); font-size: 12px; line-height: 1.6; }
.file-share-card { position: relative; gap: 9px; padding: 34px 32px 30px; border: 1px solid var(--line); border-radius: 12px; background: var(--surface); box-shadow: 0 18px 52px var(--theme-shadow); }
.file-share-file-icon { display: flex; flex-direction: column; align-items: center; justify-content: center; width: 74px; height: 88px; margin-bottom: 13px; color: var(--accent); border: 1px solid var(--accent-border); border-radius: 9px; background: var(--accent-surface); }
.file-share-file-icon span { margin-top: 8px; font: 9px var(--font-mono); letter-spacing: 1px; }
.file-share-card h1 { font-size: 21px; }
.file-share-card > p { color: var(--muted); font-size: 12px; }
.file-share-card-meta { display: flex; flex-wrap: wrap; justify-content: center; gap: 8px 16px; margin: 12px 0 16px; color: var(--muted); font-size: 11px; }
.file-share-card-meta > span { display: inline-flex; align-items: center; gap: 5px; }
.file-share-download { width: min(260px, 100%); margin-top: 4px; }
.file-share-footer { display: flex; align-items: center; justify-content: space-between; gap: 16px; padding: 0 18px; border-top: 1px solid var(--line); color: var(--muted); background: var(--dialog-footer-bg); font-size: 10px; }
.file-share-footer > span { display: inline-flex; align-items: center; gap: 6px; min-width: 0; }
.file-share-footer > span:last-child { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.file-share-spinner { animation: file-share-spin 1s linear infinite; }
@keyframes file-share-spin { to { transform: rotate(360deg); } }
@media (max-width: 620px) {
  .file-share-page { grid-template-rows: auto minmax(0, 1fr) auto; }
  .file-share-header { flex-wrap: wrap; gap: 0 12px; padding: 9px 12px 0; }
  .file-share-brand { order: 0; }
  .file-share-status { order: 1; margin-left: auto; }
  .file-share-heading { order: 2; flex-basis: 100%; height: 34px; }
  .file-share-main { place-items: start center; padding: 24px 14px; }
  .file-share-state { align-self: center; }
  .file-share-panel, .file-share-card { padding: 24px 20px; }
  .file-share-panel-icon { display: none; }
  .file-share-panel > p { margin-bottom: 18px; }
  .file-share-footer { flex-wrap: wrap; gap: 5px 12px; padding: 7px 12px; }
}
@media (prefers-reduced-motion: reduce) { .file-share-spinner { animation: none; } }
</style>
