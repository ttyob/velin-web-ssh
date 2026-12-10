<script setup lang="ts">
import { reactive, onMounted, ref } from 'vue';
import { api } from '../api';
import QuickAIChat from '../components/QuickAIChat.vue';
import WorkspaceLock from '../components/WorkspaceLock.vue';
import { useWorkspaceLock } from '../composables/useWorkspaceLock';
import { useAuthStore } from '../stores/auth';
import { useRouter } from 'vue-router';
const router = useRouter();
const auth = useAuthStore();
const preferences = reactive({ lockEnabled: false, autoLockMinutes: 15, lockOnShortcut: true });
const reloadKey = ref(0);
const { locked, unlocking, lockError, unlockWorkspace } = useWorkspaceLock({
  preferences, auth, closeOverlays: () => {}, reload: async () => { reloadKey.value++; },
  logout: async () => { await auth.logout(); await router.push('/login'); },
});
onMounted(async () => { try { Object.assign(preferences, await api('/api/preferences')); } catch {} });
</script>
<template>
  <main class="ai-chat-page">
    <WorkspaceLock v-if="locked" :busy="unlocking" :error="lockError" @unlock="unlockWorkspace" @clear-error="lockError = ''" @logout="auth.logout().then(() => router.push('/login'))" />
    <QuickAIChat v-else :key="reloadKey" fullscreen @settings="router.push('/workspace?settings=ai')" />
  </main>
</template>
<style scoped>
.ai-chat-page{height:100dvh;display:flex;flex-direction:column;background:var(--bg);color:var(--text)}.ai-chat-page :deep(.quick-ai){flex:1}
</style>
