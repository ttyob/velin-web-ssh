<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { Copy, Download, KeyRound, Plus, RefreshCw, Trash2 } from "@lucide/vue";
import { ElMessage, ElMessageBox } from "element-plus";
import { api, json } from "../api";
import type { Credential } from "../types";
import { linuxAuthorizedKeysCommand, windowsAuthorizedKeysCommand, type SSHKeyInfo } from "../sshKeyCommands";
import CredentialDialog from "./CredentialDialog.vue";

const props = defineProps<{ credentials: Credential[] }>();
const emit = defineEmits<{
  saved: [Credential];
  deleted: [string];
}>();
const dialogOpen = ref(false);
const keyInfo = ref<SSHKeyInfo>({ available: false, publicKey: "", location: "" });
const keyLoading = ref(false);
const keyGenerating = ref(false);
const keyError = ref("");
const resultOpen = ref(false);
const windowsCommand = computed(() => windowsAuthorizedKeysCommand(keyInfo.value.publicKey));
const linuxCommand = computed(() => linuxAuthorizedKeysCommand(keyInfo.value.publicKey));

async function loadSSHKey() {
  keyLoading.value = true;
  keyError.value = "";
  try {
    keyInfo.value = await api<SSHKeyInfo>("/api/ssh-key");
  } catch (error) {
    keyError.value = error instanceof Error ? error.message : "读取专用 SSH 密钥状态失败";
  } finally {
    keyLoading.value = false;
  }
}

async function generateSSHKey() {
  if (keyInfo.value.available) {
    resultOpen.value = true;
    return;
  }
  keyGenerating.value = true;
  keyError.value = "";
  try {
    keyInfo.value = await api<SSHKeyInfo>("/api/ssh-key/generate", {
      method: "POST",
      body: json({}),
    });
    resultOpen.value = true;
    ElMessage.success("Jeex Terminal 专用 SSH 密钥已生成并保存");
  } catch (error) {
    keyError.value = error instanceof Error ? error.message : "生成专用 SSH 密钥失败";
    ElMessage.error(keyError.value);
  } finally {
    keyGenerating.value = false;
  }
}

async function copyText(value: string, label: string) {
  try {
    await navigator.clipboard.writeText(value);
    ElMessage.success(`${label}已复制`);
  } catch {
    ElMessage.error("复制失败，请手动选择并复制");
  }
}

function downloadPublicKey() {
  const blob = new Blob([`${keyInfo.value.publicKey}\n`], { type: "text/plain;charset=utf-8" });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = "jeex-terminal.pub";
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

async function remove(credential: Credential) {
  try {
    await ElMessageBox.confirm(
      `删除凭据“${credential.name}”？使用该凭据的主机需要先改用其他认证方式。`,
      "删除凭据",
      {
        confirmButtonText: "删除",
        cancelButtonText: "取消",
        type: "warning",
      },
    );
    await api(`/api/credentials/${credential.id}`, { method: "DELETE" });
    emit("deleted", credential.id);
    ElMessage.success("凭据已删除");
  } catch (error: any) {
    if (error !== "cancel" && error !== "close")
      ElMessage.error(error instanceof Error ? error.message : "凭据删除失败");
  }
}

onMounted(loadSSHKey);
</script>

<template>
  <section class="ssh-key-settings">
    <div class="ssh-key-settings-heading">
      <div>
        <strong><KeyRound :size="16" /> Jeex Terminal 专用 SSH 密钥</strong>
        <small>供主机认证中的「免密」选项使用；私钥保存在 Jeex Terminal 项目数据目录，不会下载到浏览器。</small>
      </div>
      <div class="credential-actions">
        <el-button
          v-if="keyInfo.available"
          :icon="RefreshCw"
          size="small"
          :loading="keyLoading"
          @click="loadSSHKey"
        >刷新</el-button>
        <el-button
          :icon="keyInfo.available ? Copy : KeyRound"
          :type="keyInfo.available ? 'default' : 'primary'"
          size="small"
          :loading="keyLoading || keyGenerating"
          :disabled="Boolean(keyError) && !keyInfo.available"
          @click="generateSSHKey"
        >{{ keyInfo.available ? "查看公钥和安装命令" : "生成专用密钥" }}</el-button>
      </div>
    </div>
    <p v-if="keyInfo.available" class="ssh-key-settings-status">
      已生成 · {{ keyInfo.location }} · Windows 和 Linux 主机可共用
    </p>
    <p v-else-if="keyError" class="ssh-key-settings-error">
      {{ keyError }}
      <el-button text size="small" @click="loadSSHKey">重试</el-button>
    </p>
    <p v-else class="ssh-key-settings-status">尚未生成。生成后可将公钥安装到 Windows 或 Linux 主机。</p>
  </section>

  <div class="tool-heading">
    <span>已保存凭据 · {{ credentials.length }}</span>
    <el-button :icon="Plus" type="primary" size="small" @click="dialogOpen = true">新增凭据</el-button>
  </div>
  <div v-if="credentials.length" class="list-stack">
    <div v-for="credential in credentials" :key="credential.id" class="data-row credential-row">
      <KeyRound :size="17" />
      <div>
        <strong>{{ credential.name }}</strong>
        <small>{{ credential.kind === "key" ? "SSH 私钥" : "密码" }} · {{ new Date(credential.createdAt || "").toLocaleString() }}</small>
      </div>
      <el-button :icon="Trash2" text type="danger" @click="remove(credential)" />
    </div>
  </div>
  <div v-else class="empty-small">
    <KeyRound :size="28" /><span>暂无已保存凭据</span>
  </div>
  <CredentialDialog v-model="dialogOpen" @saved="emit('saved', $event)" />

  <el-dialog
    v-model="resultOpen"
    class="ssh-key-result-dialog"
    title="专用 SSH 公钥安装命令"
    width="min(720px, calc(100vw - 28px))"
    append-to-body
  >
    <div class="ssh-key-result">
      <p>
        私钥保存在 <code>{{ keyInfo.location }}</code>，文件权限仅允许 Jeex Terminal 服务账户读取。将公钥安装到目标主机后，在主机认证方式中选择「免密（Jeex Terminal 专用密钥）」即可连接。
      </p>
      <section class="ssh-key-block">
        <header>
          <strong>公钥</strong>
          <div>
            <el-button :icon="Copy" size="small" @click="copyText(keyInfo.publicKey, '公钥')">复制</el-button>
            <el-button :icon="Download" size="small" @click="downloadPublicKey">下载 .pub</el-button>
          </div>
        </header>
        <code>{{ keyInfo.publicKey }}</code>
      </section>
      <section class="ssh-key-block">
        <header>
          <strong>Windows OpenSSH</strong>
          <el-button :icon="Copy" size="small" @click="copyText(windowsCommand, 'Windows 命令')">复制 Windows 命令</el-button>
        </header>
        <small>适用于管理员组账户；请在目标 Windows 主机的管理员 PowerShell 中执行。</small>
        <pre>{{ windowsCommand }}</pre>
      </section>
      <section class="ssh-key-block">
        <header>
          <strong>Linux OpenSSH</strong>
          <el-button :icon="Copy" size="small" @click="copyText(linuxCommand, 'Linux 命令')">复制 Linux 命令</el-button>
        </header>
        <small>请在目标 Linux 主机上以要登录的用户执行。</small>
        <pre>{{ linuxCommand }}</pre>
      </section>
    </div>
    <template #footer>
      <el-button type="primary" @click="resultOpen = false">完成</el-button>
    </template>
  </el-dialog>
</template>
