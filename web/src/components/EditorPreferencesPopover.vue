<script setup lang="ts">
import { computed, ref } from 'vue';
import { Minus, Plus, RotateCcw, Trash2 } from '@lucide/vue';
import { defaultEditorSettings, editorColorThemeOptions, type EditorSettings } from '../editorPreferences';
import { editorShortcutHelp } from '../editorKeymap';
import type { WorkspaceStorageUsage } from '../workspaceStorage';
const props = defineProps<{ settings: EditorSettings; usage?: WorkspaceStorageUsage; disabled?: boolean }>();
const emit = defineEmits<{ change: [settings: EditorSettings]; clearSnapshots: [] }>();
const open = ref(false);
function change(patch: Partial<EditorSettings>) { emit('change', { ...props.settings, ...patch }); }
const textColor = computed({ get: () => props.settings.treeTextColor || '#b4b4bd', set: value => change({ treeTextColor: value }) });
const activeColor = computed({ get: () => props.settings.treeActiveColor || '#17171b', set: value => change({ treeActiveColor: value }) });
const usageText = computed(() => {
  const value = props.usage;
  if (!value) return '正在读取浏览器存储…';
  if (!value.usage) return `${value.drafts} 份草稿 · ${value.snapshots} 个快照`;
  return `${formatBytes(value.usage)}${value.quota ? ` / ${formatBytes(value.quota)}` : ''} · ${value.drafts} 份草稿 · ${value.snapshots} 个快照`;
});
const shortcutHelp = computed(() => editorShortcutHelp(props.settings.keymap));
function formatBytes(bytes: number) { if (bytes < 1024) return `${bytes} B`; const units = ['KB', 'MB', 'GB']; let value = bytes / 1024, index = 0; while (value >= 1024 && index < units.length - 1) { value /= 1024; index++; } return `${value.toFixed(value >= 10 ? 0 : 1)} ${units[index]}`; }
</script>
<template>
  <el-popover v-model:visible="open" trigger="click" placement="top" :width="310" popper-class="editor-status-popper">
    <template #reference><button aria-label="编辑器偏好设置" title="编辑器偏好设置" :disabled="disabled">编辑偏好</button></template>
    <div class="editor-preference-panel">
      <div class="editor-preference-heading"><strong>编辑器外观</strong><span>Ctrl+滚轮按区域缩放</span></div>
      <section class="editor-preference-section" aria-label="代码字号"><header><strong>代码区</strong><button aria-label="代码字体恢复默认" title="恢复默认字号" :disabled="settings.fontSize === defaultEditorSettings.fontSize" @click="change({ fontSize: defaultEditorSettings.fontSize })"><RotateCcw :size="11" /></button></header><label><span>字号</span><span class="editor-preferences-stepper"><button aria-label="减小代码字号" :disabled="settings.fontSize <= 10" @click="change({ fontSize: Math.max(10, settings.fontSize - 1) })"><Minus :size="12" /></button><b>{{ settings.fontSize }} px</b><button aria-label="增大代码字号" :disabled="settings.fontSize >= 24" @click="change({ fontSize: Math.min(24, settings.fontSize + 1) })"><Plus :size="12" /></button></span></label></section>
      <section class="editor-preference-section" aria-label="编辑器配色方案"><header><strong>配色方案</strong><button aria-label="编辑器配色恢复默认" title="恢复跟随界面" :disabled="settings.colorTheme === defaultEditorSettings.colorTheme" @click="change({ colorTheme: defaultEditorSettings.colorTheme })"><RotateCcw :size="11" /></button></header><div class="editor-theme-options"><button v-for="theme in editorColorThemeOptions" :key="theme.id" :aria-pressed="settings.colorTheme === theme.id" :title="theme.detail" @click="change({ colorTheme: theme.id })"><i :data-theme="theme.id" /><span>{{ theme.name }}</span><small>{{ theme.detail }}</small></button></div></section>
      <section class="editor-preference-section" aria-label="目录栏外观"><header><strong>目录栏</strong><button aria-label="目录栏外观恢复默认" title="恢复默认目录栏外观" :disabled="settings.treeFontSize === defaultEditorSettings.treeFontSize && !settings.treeTextColor && !settings.treeActiveColor" @click="change({ treeFontSize: defaultEditorSettings.treeFontSize, treeTextColor: '', treeActiveColor: '' })"><RotateCcw :size="11" /></button></header><label><span>字号</span><span class="editor-preferences-stepper"><button aria-label="减小目录字号" :disabled="settings.treeFontSize <= 10" @click="change({ treeFontSize: Math.max(10, settings.treeFontSize - 1) })"><Minus :size="12" /></button><b>{{ settings.treeFontSize }} px</b><button aria-label="增大目录字号" :disabled="settings.treeFontSize >= 20" @click="change({ treeFontSize: Math.min(20, settings.treeFontSize + 1) })"><Plus :size="12" /></button></span></label><label class="editor-color-setting"><span>文字颜色</span><span><input v-model="textColor" type="color" aria-label="目录文字颜色" /><button v-if="settings.treeTextColor" aria-label="目录文字颜色恢复默认" title="恢复跟随界面" @click="change({ treeTextColor: '' })"><RotateCcw :size="11" /></button></span></label><label class="editor-color-setting"><span>当前项背景</span><span><input v-model="activeColor" type="color" aria-label="目录当前项背景颜色" /><button v-if="settings.treeActiveColor" aria-label="目录背景颜色恢复默认" title="恢复跟随界面" @click="change({ treeActiveColor: '' })"><RotateCcw :size="11" /></button></span></label></section>
      <section class="editor-preference-section" aria-label="编辑行为"><header><strong>编辑行为</strong></header>
      <button class="editor-preference-toggle" :aria-pressed="settings.wrap" @click="change({ wrap: !settings.wrap })"><span>自动换行</span><small>{{ settings.wrap ? '已开启' : '已关闭' }}</small></button>
      <button class="editor-preference-toggle" :aria-pressed="settings.whitespace" @click="change({ whitespace: !settings.whitespace })"><span>显示空格与制表符</span><small>{{ settings.whitespace ? '已开启' : '已关闭' }}</small></button>
      <button class="editor-preference-toggle" :aria-pressed="settings.foldGutter" @click="change({ foldGutter: !settings.foldGutter })"><span>代码折叠栏</span><small>{{ settings.foldGutter ? '已显示' : '已隐藏' }}</small></button>
      <button class="editor-preference-toggle" :aria-pressed="settings.activeLine" @click="change({ activeLine: !settings.activeLine })"><span>高亮活动行</span><small>{{ settings.activeLine ? '已开启' : '已关闭' }}</small></button>
      <button class="editor-preference-toggle" :aria-pressed="settings.scrollPastEnd" @click="change({ scrollPastEnd: !settings.scrollPastEnd })"><span>末尾滚动留白</span><small>{{ settings.scrollPastEnd ? '已开启' : '已关闭' }}</small></button>
      <button class="editor-preference-toggle" :aria-pressed="settings.autoSave" @click="change({ autoSave: !settings.autoSave })"><span>自动保存</span><small>{{ settings.autoSave ? '停止输入 1.5 秒后保存' : '仅手动保存' }}</small></button></section>
      <section class="editor-preference-section" aria-label="快捷键与编辑体验"><header><strong>快捷键与编辑体验</strong></header>
      <div class="editor-keymap-options" role="group" aria-label="快捷键方案"><button :aria-pressed="settings.keymap === 'phpstorm'" @click="change({ keymap: 'phpstorm' })">PhpStorm</button><button :aria-pressed="settings.keymap === 'vscode'" @click="change({ keymap: 'vscode' })">VS Code</button></div>
      <button class="editor-preference-toggle" :aria-pressed="settings.completion" @click="change({ completion: !settings.completion })"><span>本地智能补全</span><small>{{ settings.completion ? '语言片段与当前文件符号' : '已关闭' }}</small></button>
      <label class="editor-retained-setting"><span>保留标签编辑器</span><span class="editor-preferences-stepper"><button aria-label="减少保留编辑器" :disabled="settings.retainedEditors <= 4" @click="change({ retainedEditors: Math.max(4, settings.retainedEditors - 1) })"><Minus :size="12" /></button><b>{{ settings.retainedEditors }}</b><button aria-label="增加保留编辑器" :disabled="settings.retainedEditors >= 24" @click="change({ retainedEditors: Math.min(24, settings.retainedEditors + 1) })"><Plus :size="12" /></button></span></label>
      </section>
      <details class="editor-shortcuts"><summary>{{ settings.keymap === 'phpstorm' ? 'PhpStorm' : 'VS Code' }} 快捷键</summary><div><template v-for="item in shortcutHelp" :key="item.label"><span>{{ item.label }}</span><kbd>{{ item.keys }}</kbd></template><span>复制当前行</span><kbd>Ctrl D</kbd><span>注释 / 取消注释</span><kbd>Ctrl /</kbd><span>移动当前行</span><kbd>Alt ↑ / ↓</kbd><span>复制当前行到相邻位置</span><kbd>Shift Alt ↑ / ↓</kbd></div></details>
      <div class="editor-storage"><span>{{ usageText }}</span><button title="清理当前项目的文件快照" :disabled="!usage?.snapshots" @click="emit('clearSnapshots')"><Trash2 :size="12" />清理快照</button></div>
    </div>
  </el-popover>
</template>
<style>
.editor-preference-panel { display: grid; max-height: min(72vh, 670px); gap: 5px; overflow-y: auto; color: var(--text); font-size: 11px; scrollbar-width: thin; }
.editor-preference-heading { display: flex; align-items: baseline; justify-content: space-between; padding: 3px 5px 7px; }
.editor-preference-heading strong { font-size: 12px; }
.editor-preference-heading span, .editor-storage { color: var(--muted); font-size: 10px; }
.editor-preference-section { display: grid; gap: 2px; padding: 4px; border-top: 1px solid var(--line); }
.editor-preference-section > header { display: flex; align-items: center; justify-content: space-between; padding: 1px 3px 4px; }
.editor-preference-section > header strong { color: var(--text-soft); font-size: 10px; font-weight: 600; letter-spacing: .04em; }
.editor-preference-section > header button { display: grid; width: 23px; height: 23px; place-items: center; padding: 0; }
.editor-preference-panel > label, .editor-preference-toggle { display: flex; min-height: 32px; align-items: center; justify-content: space-between; gap: 12px; padding: 4px 6px; border: 0; border-radius: 3px; color: var(--text); background: transparent; font: inherit; text-align: left; }
.editor-preference-toggle:hover { background: var(--surface-2); }
.editor-preference-toggle small { color: var(--muted); font-size: 10px; }
.editor-preference-toggle[aria-pressed="true"] small { color: var(--accent); }
.editor-preferences-stepper { display: flex; align-items: center; gap: 3px; }
.editor-preferences-stepper button { display: grid; width: 24px; height: 24px; place-items: center; padding: 0; }
.editor-preferences-stepper b { min-width: 44px; text-align: center; font-weight: 500; }
.editor-theme-options { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 4px; }
.editor-theme-options button { display: grid; grid-template-columns: 28px minmax(0, 1fr); grid-template-rows: auto auto; align-items: center; gap: 1px 6px; padding: 6px; border: 1px solid var(--line); background: var(--surface); text-align: left; }
.editor-theme-options button[aria-pressed="true"] { border-color: var(--accent); background: var(--accent-surface); }
.editor-theme-options i { grid-row: 1 / 3; width: 28px; height: 27px; border: 1px solid var(--line-strong, var(--line)); border-radius: 3px; background: #111318; }
.editor-theme-options i[data-theme="phpstorm"] { background: linear-gradient(135deg, #2b2b2b 0 56%, #cc7832 57% 64%, #6a8759 65%); outline: 1px solid #4c5052; outline-offset: -3px; }
.editor-theme-options i[data-theme="inherit"] { background: linear-gradient(135deg, var(--bg) 0 48%, var(--accent) 49% 54%, var(--surface-2) 55%); }
.editor-theme-options i[data-theme="midnight"] { background: linear-gradient(135deg, #111a29, #334b6c); }
.editor-theme-options i[data-theme="graphite"] { background: linear-gradient(135deg, #1d2022, #555b60); }
.editor-theme-options i[data-theme="paper"] { background: linear-gradient(135deg, #fbfaf6, #c6d2dd); }
.editor-theme-options i[data-theme="high-contrast"] { background: linear-gradient(135deg, #000, #282c35); outline: 1px solid #6e8bc6; outline-offset: -3px; }
.editor-theme-options span { overflow: hidden; font-size: 10px; font-weight: 500; text-overflow: ellipsis; white-space: nowrap; }
.editor-theme-options small { overflow: hidden; color: var(--muted); font-size: 8px; text-overflow: ellipsis; white-space: nowrap; }
.editor-color-setting > span:last-child { display: flex; align-items: center; gap: 3px; }
.editor-color-setting input[type="color"] { width: 35px; height: 24px; padding: 2px; border: 1px solid var(--line); border-radius: 3px; background: var(--surface); cursor: pointer; }
.editor-color-setting button { display: grid; width: 23px; height: 23px; place-items: center; padding: 0; }
.editor-shortcuts { padding: 5px; border-top: 1px solid var(--line); }
.editor-shortcuts summary { padding: 4px 3px; color: var(--text-soft); cursor: pointer; font-size: 10px; font-weight: 600; letter-spacing: .04em; }
.editor-shortcuts > div { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 2px 8px; padding: 4px 3px 2px; }
.editor-shortcuts span { overflow: hidden; color: var(--muted); font-size: 10px; text-overflow: ellipsis; white-space: nowrap; }
.editor-shortcuts kbd { color: var(--text-soft); text-align: right; }
.editor-storage { display: grid; gap: 5px; padding: 7px 6px 2px; border-top: 1px solid var(--line); }
.editor-storage button { display: flex; width: fit-content; align-items: center; gap: 5px; padding: 4px 6px; border: 1px solid var(--line); }
</style>
