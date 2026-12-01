<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";
import { Copy, ExternalLink, FileText, LockKeyhole, QrCode, Square } from "@lucide/vue";
import { ElMessage, ElMessageBox } from "element-plus";
import QrcodeVue from "qrcode.vue";
import { api, json } from "../api";
import { fileShareBlockReason } from "../fileSharePolicy";
import type { FileShare, FileShareOwnerView, Host } from "../types";

type ShareFile = { name: string; path: string; directory?: boolean; symlink?: boolean };

const props = defineProps<{ modelValue: boolean; host?: Host; sessionId?: string; file?: ShareFile }>();
const emit = defineEmits<{ "update:modelValue": [boolean] }>();
const password = ref("");
const expiresInMinutes = ref(1440);
const activeTab = ref("create");
const shares = ref<FileShareOwnerView[]>([]);
const loading = ref(false);
const creating = ref(false);
const latest = ref<FileShareOwnerView>();
const blockReason = computed(() => props.file ? fileShareBlockReason(props.file.path) : "");
let refreshTimer: number | undefined;

const activeShares = computed(() => shares.value.filter((item) => item.active));
const previousShares = computed(() => shares.value.filter((item) => !item.active));
const shareURL = computed(() => latest.value ? absoluteURL(latest.value) : "");

watch(
  [() => props.modelValue, () => props.file?.path],
  ([open]) => {
    stopRefresh();
    latest.value = undefined;
    password.value = "";
    activeTab.value = "create";
    if (!open || !props.host) return;
    void loadShares();
    refreshTimer = window.setInterval(loadShares, 5000);
  },
);

onBeforeUnmount(stopRefresh);

function stopRefresh() {
  if (refreshTimer !== undefined) window.clearInterval(refreshTimer);
  refreshTimer = undefined;
}

async function loadShares() {
  if (!props.host) return;
  if (!shares.value.length) loading.value = true;
  try {
    const values = await api<FileShareOwnerView[]>("/api/file-shares");
    shares.value = values.filter((item) => item.hostID === props.host?.id);
  } catch (error) {
    if (!shares.value.length)
      ElMessage.error(error instanceof Error ? error.message : "读取分享失败");
  } finally {
    loading.value = false;
  }
}

async function createShare() {
  if (!props.host || !props.file || props.file.directory || props.file.symlink || blockReason.value || creating.value) return;
  creating.value = true;
  try {
    const query = props.sessionId ? `?session=${encodeURIComponent(props.sessionId)}` : "";
    const value = await api<FileShareOwnerView>(`/api/sftp/${encodeURIComponent(props.host.id)}/share${query}`, {
      method: "POST",
      body: json({
        path: props.file.path,
        password: password.value,
        expiresInMinutes: expiresInMinutes.value,
      }),
    });
    latest.value = value;
    shares.value = [value, ...shares.value.filter((item) => item.id !== value.id)];
    password.value = "";
    await copyURL(value);
    ElMessage.success("文件分享已创建，链接已复制");
  } catch (error) {
    ElMessage.error(error instanceof Error ? error.message : "创建文件分享失败");
  } finally {
    creating.value = false;
  }
}

function absoluteURL(item: FileShare) {
  return new URL(item.url || "", location.origin).href;
}

async function copyURL(item: FileShare) {
  const value = absoluteURL(item);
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
}

function preview(item: FileShare) {
  window.open(absoluteURL(item), "_blank", "noopener,noreferrer");
}

async function revoke(item: FileShareOwnerView) {
  try {
    await ElMessageBox.confirm(
      "中止后链接和二维码会立即失效，已打开的访客也无法继续下载。",
      "中止文件分享",
      { confirmButtonText: "立即中止", cancelButtonText: "取消", type: "warning" },
    );
    await api(`/api/file-shares/${encodeURIComponent(item.id)}`, { method: "DELETE" });
    if (latest.value?.id === item.id) latest.value = undefined;
    await loadShares();
    ElMessage.success("文件分享已中止");
  } catch (error) {
    if (error !== "cancel" && error !== "close")
      ElMessage.error(error instanceof Error ? error.message : "中止分享失败");
  }
}

function expiresLabel(value: string) {
  return new Date(value).toLocaleString("zh-CN", {
    year: "numeric", month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit", hour12: false,
  });
}

function fileName(item: FileShare) {
  return item.fileName || props.file?.name || "文件";
}
</script>

<template>
  <el-dialog
    :model-value="modelValue"
    title="分享文件"
    width="min(560px, calc(100vw - 24px))"
    class="file-share-dialog"
    append-to-body
    destroy-on-close
    @update:model-value="emit('update:modelValue', $event)"
  >
    <div class="file-share-dialog-content">
      <div class="file-share-heading">
        <span class="file-share-heading-icon"><FileText :size="21" /></span>
        <div>
          <strong :title="file?.path">{{ file?.name || "选择文件" }}</strong>
          <small>{{ host?.name }} · 下载时从远程主机实时读取</small>
        </div>
      </div>

      <el-tabs v-model="activeTab" class="file-share-tabs">
        <el-tab-pane name="create">
          <template #label><span class="file-share-tab-label">创建分享</span></template>
          <el-form label-position="top" class="file-share-form" @submit.prevent="createShare">
            <div class="file-share-form-grid">
              <el-form-item label="有效期">
                <el-select v-model="expiresInMinutes">
                  <el-option label="15 分钟" :value="15" />
                  <el-option label="1 小时" :value="60" />
                  <el-option label="8 小时" :value="480" />
                  <el-option label="24 小时" :value="1440" />
                  <el-option label="7 天" :value="10080" />
                  <el-option label="30 天" :value="43200" />
                </el-select>
              </el-form-item>
              <el-form-item label="保护密码">
                <el-input
                  v-model="password"
                  type="password"
                  maxlength="128"
                  show-password
                  autocomplete="new-password"
                  placeholder="可选，至少 4 个字符"
                />
              </el-form-item>
            </div>
            <el-alert v-if="blockReason" :title="blockReason" description="请先将文件移动到用户目录（例如 /home 或 /srv）后再创建分享。" type="warning" :closable="false" show-icon />
            <div v-else class="file-share-form-note"><LockKeyhole :size="13" /><span>访客通过链接或二维码访问；设置密码后需先验证才能下载。</span></div>
            <div class="file-share-create-actions">
              <el-button type="primary" native-type="submit" :disabled="!file || file.directory || file.symlink || Boolean(blockReason)" :loading="creating">创建分享</el-button>
            </div>
          </el-form>

          <section v-if="latest" class="file-share-result" aria-live="polite">
            <div class="file-share-qr">
              <div class="file-share-qr-image">
                <QrcodeVue :value="shareURL" :size="148" level="M" render-as="svg" background="#ffffff" foreground="#111817" />
              </div>
              <span class="file-share-qr-label"><QrCode :size="13" />扫码下载</span>
            </div>
            <div class="file-share-result-main">
              <span class="file-share-result-eyebrow">分享已就绪</span>
              <strong>{{ fileName(latest) }}</strong>
              <code>{{ shareURL }}</code>
              <div class="file-share-meta">
                <span><LockKeyhole :size="12" />{{ latest.passwordRequired ? "需要访问密码" : "无需密码" }}</span>
                <span>有效至 {{ expiresLabel(latest.expiresAt) }}</span>
              </div>
              <div class="file-share-result-actions">
                <el-button size="small" :icon="Copy" @click="copyURL(latest)">复制链接</el-button>
                <el-button size="small" :icon="ExternalLink" @click="preview(latest)">打开分享</el-button>
              </div>
            </div>
          </section>
        </el-tab-pane>

        <el-tab-pane name="active">
          <template #label>
            <span class="file-share-tab-label">有效分享<small>{{ activeShares.length }}</small></span>
          </template>
          <div class="file-share-list-title"><strong>此主机的有效分享</strong><small>{{ activeShares.length }} 个</small></div>
          <el-skeleton v-if="loading" :rows="2" animated />
          <div v-else-if="activeShares.length" class="file-share-list">
            <article v-for="item in activeShares" :key="item.id" class="file-share-row">
              <span class="file-share-row-icon"><FileText :size="16" /></span>
              <div class="file-share-row-main">
                <strong :title="fileName(item)">{{ fileName(item) }}</strong>
                <small>{{ item.passwordRequired ? "有密码" : "无密码" }} · 有效至 {{ expiresLabel(item.expiresAt) }}</small>
              </div>
              <div class="file-share-row-actions">
                <el-tooltip content="复制链接"><button type="button" @click="copyURL(item)"><Copy :size="16" /></button></el-tooltip>
                <el-tooltip content="打开分享"><button type="button" @click="preview(item)"><ExternalLink :size="16" /></button></el-tooltip>
                <el-tooltip content="中止分享"><button type="button" class="danger" @click="revoke(item)"><Square :size="15" /></button></el-tooltip>
              </div>
            </article>
          </div>
          <el-empty v-else :image-size="48" description="此主机暂无有效文件分享" />
        </el-tab-pane>

        <el-tab-pane name="history">
          <template #label>
            <span class="file-share-tab-label">分享历史<small>{{ previousShares.length }}</small></span>
          </template>
          <div class="file-share-list-title"><strong>已结束的分享</strong><small>{{ previousShares.length }} 个</small></div>
          <div v-if="previousShares.length" class="file-share-history-list">
            <article v-for="item in previousShares.slice(0, 12)" :key="item.id" class="file-share-history-row">
              <span class="file-share-row-icon"><FileText :size="16" /></span>
              <div class="file-share-row-main">
                <strong :title="fileName(item)">{{ fileName(item) }}</strong>
                <small>{{ item.revokedAt ? "已中止" : "已过期" }} · 创建于 {{ expiresLabel(item.createdAt) }}</small>
              </div>
            </article>
          </div>
          <el-empty v-else :image-size="48" description="暂无已结束的文件分享" />
        </el-tab-pane>
      </el-tabs>
    </div>
  </el-dialog>
</template>

<style scoped>
.file-share-dialog-content { width: 100%; min-width: 0; }
.file-share-heading { display: flex; gap: 11px; align-items: center; padding-bottom: 14px; border-bottom: 1px solid var(--line); }
.file-share-heading-icon, .file-share-row-icon { display: grid; flex: 0 0 auto; place-items: center; color: var(--accent); background: var(--accent-surface); border: 1px solid var(--accent-border); }
.file-share-heading-icon { width: 40px; height: 40px; border-radius: 8px; }
.file-share-heading > div, .file-share-row-main { display: grid; min-width: 0; gap: 3px; }
.file-share-heading strong, .file-share-row-main strong { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.file-share-heading small, .file-share-row small, .file-share-list-title small { color: var(--muted); }
.file-share-tabs { min-width: 0; }
.file-share-tabs :deep(> .el-tabs__header) { margin: 8px 0 0; }
.file-share-tabs :deep(.el-tabs__item) { height: 40px; padding: 0 18px; font-size: 12px; }
.file-share-tabs :deep(.el-tabs__item:first-child) { padding-left: 0; }
.file-share-tabs :deep(.el-tabs__content) { overflow: visible; }
.file-share-tab-label { display: inline-flex; align-items: center; gap: 6px; }
.file-share-tab-label small { display: grid; place-items: center; min-width: 17px; height: 17px; padding: 0 5px; border-radius: 9px; color: var(--muted); background: var(--surface-2); font-size: 10px; line-height: 1; }
.file-share-form { padding: 8px 0 18px; }
.file-share-form-grid { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; }
.file-share-form-note { display: flex; align-items: flex-start; gap: 6px; margin-top: -2px; color: var(--muted); font-size: 11px; line-height: 1.6; }
.file-share-form-note svg { flex: 0 0 auto; margin-top: 2px; }
.file-share-create-actions { display: flex; justify-content: flex-end; margin-top: 14px; }
.file-share-result { display: grid; grid-template-columns: 168px minmax(0, 1fr); gap: 16px; margin-top: 8px; padding: 16px; border: 1px solid var(--accent-border); border-radius: 8px; background: var(--accent-surface); }
.file-share-qr { display: grid; align-content: start; justify-items: center; min-width: 0; gap: 8px; }
.file-share-qr-image { display: grid; place-items: center; width: 168px; height: 168px; padding: 9px; overflow: hidden; border-radius: 6px; background: #fff; }
.file-share-qr-image :deep(svg) { display: block; width: 148px; max-width: 100%; height: 148px; }
.file-share-qr-label { display: inline-flex; align-items: center; gap: 5px; color: var(--muted); font-size: 11px; }
.file-share-qr-label :deep(svg) { flex: 0 0 auto; width: 13px; height: 13px; }
.file-share-result-main { display: flex; flex-direction: column; align-items: flex-start; min-width: 0; gap: 7px; }
.file-share-result-eyebrow { color: var(--accent); font-size: 11px; }
.file-share-result-main > strong { max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 14px; }
.file-share-result-main code { display: block; width: 100%; min-width: 0; padding: 7px 8px; overflow: hidden; border: 1px solid var(--line); border-radius: 4px; color: var(--text-soft); background: var(--surface); font: 10px/1.5 var(--font-mono); text-overflow: ellipsis; white-space: nowrap; user-select: all; }
.file-share-meta { display: grid; gap: 4px; color: var(--muted); font-size: 11px; }
.file-share-meta > span { display: inline-flex; align-items: center; gap: 5px; }
.file-share-result-actions { display: flex; flex-wrap: wrap; gap: 6px; margin-top: auto; padding-top: 4px; }
.file-share-result-actions :deep(.el-button + .el-button) { margin-left: 0; }
.file-share-list-title { display: flex; justify-content: space-between; margin: 8px 0 12px; }
.file-share-list { display: grid; gap: 8px; }
.file-share-row { display: flex; align-items: center; gap: 10px; padding: 11px 12px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface-2); }
.file-share-row-icon { width: 30px; height: 30px; border-radius: 5px; }
.file-share-row-main { flex: 1; }
.file-share-row-actions { display: flex; flex: none; gap: 3px; }
.file-share-row-actions button { display: grid; place-items: center; width: 30px; height: 30px; border: 0; border-radius: 4px; color: var(--text); background: transparent; cursor: pointer; }
.file-share-row-actions button:hover { background: var(--surface-hover); }
.file-share-row-actions .danger { color: var(--danger); }
.file-share-history-list { display: grid; gap: 8px; }
.file-share-history-row { display: flex; align-items: center; gap: 10px; min-height: 52px; padding: 9px 12px; border: 1px solid var(--line); border-radius: 6px; background: var(--surface-2); }
.file-share-history-row small { color: var(--muted); }
@media (max-width: 560px) {
  .file-share-tabs :deep(.el-tabs__item) { padding: 0 12px; }
  .file-share-tabs :deep(.el-tabs__item:first-child) { padding-left: 0; }
  .file-share-form-grid, .file-share-result { grid-template-columns: 1fr; gap: 4px; }
  .file-share-result { justify-items: center; gap: 14px; padding: 14px; }
  .file-share-result-main { align-items: center; width: 100%; text-align: center; }
  .file-share-meta { justify-items: center; }
  .file-share-result-actions { justify-content: center; }
  .file-share-create-actions .el-button { width: 100%; }
}
</style>
