<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { useRoute } from 'vue-router';
import CodeWorkspace from '../components/CodeWorkspace.vue';
import { api } from '../api';
import type { Host, TerminalSession } from '../types';

const route = useRoute();
const host = ref<Host>();
const session = ref<TerminalSession>();
const error = ref('');
const requestedPath = computed(() => typeof route.query.file === 'string' ? route.query.file : '');
const rootPath = computed(() => {
  const file = requestedPath.value;
  const slash = file.lastIndexOf('/');
  return slash > 0 ? file.slice(0, slash) : '/';
});

onMounted(async () => {
  const hostID = typeof route.query.host === 'string' ? route.query.host : '';
  const sessionID = typeof route.query.session === 'string' ? route.query.session : '';
  if (!hostID || !sessionID || !requestedPath.value.startsWith('/')) {
    error.value = '编辑器参数不完整，请从文件列表重新打开。';
    return;
  }
  try {
    const [hosts, sessions] = await Promise.all([api<Host[]>('/api/hosts'), api<TerminalSession[]>('/api/sessions')]);
    host.value = hosts.find(item => item.id === hostID);
    session.value = sessions.find(item => item.id === sessionID && item.hostID === hostID);
    if (!host.value || !session.value) throw new Error('主机或会话不存在，请返回文件列表重试。');
  } catch (reason) {
    error.value = reason instanceof Error ? reason.message : '编辑器上下文读取失败';
  }
});
</script>

<template>
  <main class="mobile-editor-shell">
    <CodeWorkspace v-if="host && session" :host="host" :session-id="session.id" :root-path="rootPath" :initial-path="requestedPath" :visible="true" :locked="false" />
    <div v-else-if="error" class="mobile-editor-error" role="alert"><strong>无法打开编辑器</strong><p>{{ error }}</p></div>
    <div v-else class="mobile-editor-loading" role="status">正在读取编辑器上下文…</div>
  </main>
</template>

<style scoped>
.mobile-editor-shell { width: 100vw; height: 100dvh; overflow: hidden; background: var(--workspace-bg); }
.mobile-editor-loading, .mobile-editor-error { display: grid; place-content: center; gap: 8px; height: 100%; padding: 24px; color: var(--text); text-align: center; }
.mobile-editor-error p { max-width: 520px; margin: 0; color: var(--muted); line-height: 1.6; }
</style>
