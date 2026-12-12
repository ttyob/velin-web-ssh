<script setup lang="ts">
import { onMounted, ref } from "vue";
import { CheckCircle2, Database, LoaderCircle, RefreshCw, ShieldCheck, WifiOff } from "@lucide/vue";
import { databaseAPI } from "./api";
import type { DatabaseWorkspaceStatus } from "./types";

const status = ref<DatabaseWorkspaceStatus>();
const loading = ref(true);
const error = ref("");

onMounted(load);

async function load() {
  loading.value = true;
  error.value = "";
  try {
    status.value = await databaseAPI<DatabaseWorkspaceStatus>("/api/databases/v1/status", { cache: "no-store" });
  } catch (reason) {
    error.value = reason instanceof Error ? reason.message : "数据库组件状态读取失败";
  } finally {
    loading.value = false;
  }
}
</script>

<template>
  <section class="database-settings">
    <header>
      <div>
        <strong>原生数据库工作台</strong>
        <span>设置页只展示可选组件状态，连接和数据库操作在左侧“数据库”入口完成。</span>
      </div>
      <button type="button" title="刷新组件状态" aria-label="刷新组件状态" :disabled="loading" @click="load">
        <LoaderCircle v-if="loading" :size="15" class="database-settings-spin" />
        <RefreshCw v-else :size="15" />
      </button>
    </header>
    <div v-if="error" class="database-settings-error">{{ error }}</div>
    <div v-else-if="status" class="database-settings-card">
      <div class="database-settings-state" :class="{ available: status.available }">
        <CheckCircle2 v-if="status.available" :size="18" />
        <WifiOff v-else :size="18" />
        <div>
          <strong>{{ status.available ? "组件已启用" : "组件未安装" }}</strong>
          <span>{{ status.available ? "数据库 API 与驱动已编译进当前服务端。" : status.reason || "普通服务端不会链接数据库驱动。" }}</span>
        </div>
      </div>
      <dl>
        <div><dt>契约版本</dt><dd>v{{ status.contract_version }}</dd></div>
        <div><dt>构建标签</dt><dd>{{ status.build_tag }}</dd></div>
        <div><dt>组件版本</dt><dd>{{ status.version || "未启用" }}</dd></div>
        <div><dt>活动会话</dt><dd>{{ status.active_sessions }}</dd></div>
      </dl>
      <div class="database-settings-drivers">
        <div v-for="driver in status.drivers" :key="driver.name">
          <Database :size="15" /><span><strong>{{ driver.family }}</strong><small>{{ driver.name }} · adapter {{ driver.adapter_version }}</small></span>
        </div>
      </div>
      <p><ShieldCheck :size="14" />数据库密码使用现有 Vault 加密，连接通过 SSH 跳板主机建立；普通 <code>make server</code> 不包含驱动。</p>
    </div>
  </section>
</template>

<style scoped>
.database-settings { display: grid; gap: 12px; }
.database-settings > header { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; }
.database-settings > header > div { display: grid; gap: 4px; }
.database-settings > header strong { color: var(--text); font-size: 13px; }
.database-settings > header span { max-width: 520px; color: var(--text-muted); font-size: 11px; line-height: 1.55; }
.database-settings > header button { display: grid; width: 30px; height: 30px; place-items: center; border: 1px solid var(--line); border-radius: 5px; background: var(--surface-2); color: var(--text-muted); cursor: pointer; }
.database-settings-error { padding: 10px; border: 1px solid color-mix(in srgb, var(--danger) 35%, var(--line)); border-radius: 6px; color: var(--danger); font-size: 11px; }
.database-settings-card { display: grid; gap: 12px; padding: 14px; border: 1px solid var(--line); border-radius: 7px; background: var(--surface-2); }
.database-settings-state { display: flex; align-items: flex-start; gap: 9px; color: var(--text-muted); }
.database-settings-state.available { color: #72c99d; }
.database-settings-state > div { display: grid; gap: 3px; }
.database-settings-state strong { color: var(--text); font-size: 12px; }
.database-settings-state span { font-size: 10.5px; line-height: 1.5; }
.database-settings dl { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; margin: 0; }
.database-settings dl > div { padding: 8px; border: 1px solid var(--line); border-radius: 5px; background: var(--surface); }
.database-settings dt { color: var(--text-muted); font-size: 9.5px; }
.database-settings dd { margin: 3px 0 0; color: var(--text); font-size: 11px; font-weight: 650; }
.database-settings-drivers { display: grid; gap: 5px; }
.database-settings-drivers > div { display: flex; align-items: center; gap: 8px; padding: 7px 8px; border: 1px solid var(--line); border-radius: 5px; background: var(--surface); }
.database-settings-drivers span { display: flex; align-items: center; justify-content: space-between; gap: 10px; min-width: 0; flex: 1; }
.database-settings-drivers strong { color: var(--text); font-size: 10.5px; }
.database-settings-drivers small { color: var(--text-muted); font-size: 9px; }
.database-settings p { display: flex; align-items: flex-start; gap: 7px; margin: 0; color: var(--text-muted); font-size: 10px; line-height: 1.5; }
.database-settings code { padding: 1px 3px; border-radius: 3px; background: var(--surface); }
.database-settings-spin { animation: database-settings-spin .85s linear infinite; }
@keyframes database-settings-spin { to { transform: rotate(360deg); } }
@media (max-width: 760px) { .database-settings dl { grid-template-columns: repeat(2, minmax(0, 1fr)); } }
@media (prefers-reduced-motion: reduce) { .database-settings-spin { animation: none; } }
</style>
