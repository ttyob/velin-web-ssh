<script setup lang="ts">
import { computed } from "vue";
import { fileTypeDefinition, folderTypeDefinition } from "../fileTypeIcons";

const props = withDefaults(defineProps<{
  path?: string;
  size?: number;
  tree?: boolean;
  directory?: boolean;
  expanded?: boolean;
}>(), { path: "", size: 15, tree: false, directory: false, expanded: false });

const definition = computed(() => props.directory ? folderTypeDefinition() : fileTypeDefinition(props.path));
const badgeSize = computed(() => definition.value.badge.length > 2 ? 4.1 : definition.value.badge.length > 1 ? 5 : 5.8);
</script>

<template>
  <!--
    Geometry follows the Apache-2.0 licensed IntelliJ file-type icon system:
    https://github.com/JetBrains/intellij-community/tree/master/platform/icons/src
    Types absent from the open-source set use the same 16x16 file and color-band geometry.
  -->
  <svg
    class="file-type-icon"
    :class="[`tone-${definition.tone}`, { 'is-tree': tree, 'is-folder': directory, expanded }]"
    :data-file-kind="definition.kind"
    :width="size"
    :height="size"
    viewBox="0 0 16 16"
    fill="none"
    aria-hidden="true"
  >
    <g v-if="directory">
      <template v-if="expanded">
        <path fill="#9AA7B0" fill-opacity=".55" fill-rule="evenodd" d="M1 13V2.05C1 2.02 1.02 2 1.05 2h3.93c.64.03 1.24.29 1.72.71L7.98 4H15v2H4.7L3.1 13H1Z"/>
        <path fill="#9AA7B0" fill-opacity=".9" fill-rule="evenodd" d="M4.7 6H16l-1.65 7H2.45L4.7 6Z"/>
      </template>
      <path v-else fill="#9AA7B0" fill-opacity=".8" fill-rule="evenodd" d="M1 13h14V4H7.98457L6.69633 2.71149A2.75 2.75 0 0 0 4.97888 2H1.05128A.05128.05128 0 0 0 1 2.05128V13Z"/>
    </g>
    <g v-else>
      <polygon fill="#9AA7B0" fill-opacity=".8" points="7 1 3 5 7 5" />
      <path fill="#9AA7B0" fill-opacity=".8" d="M8 1v5H3v9h10V1H8Z" />
      <path :fill="definition.accent" fill-opacity=".7" d="M1 9h15v7H1z" />
      <rect x="1" y="9" width="15" height=".8" :fill="definition.accent" fill-opacity=".95" />
      <text
        x="8"
        y="14.6"
        text-anchor="middle"
        fill="#231F20"
        fill-opacity=".82"
        font-family="JetBrains Mono, SFMono-Regular, Consolas, monospace"
        :font-size="definition.badge.length > 2 ? 3.8 : badgeSize"
        font-weight="700"
        letter-spacing="-.35"
      >{{ definition.badge }}</text>
    </g>
  </svg>
</template>

<style>
.file-type-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex: 0 0 auto;
  overflow: visible;
  color: var(--file-type-color, var(--icon-neutral));
  vertical-align: middle;
}
.file-type-icon.is-tree { width: 16px; height: 16px; }
.file-type-icon.is-folder { color: #9aa7b0; }
.tone-amber { --file-type-color: #c69a56; }
.tone-blue { --file-type-color: #6f9fc7; }
.tone-cyan { --file-type-color: #59a9b8; }
.tone-green { --file-type-color: #73a982; }
.tone-orange { --file-type-color: #be895c; }
.tone-pink { --file-type-color: #b985a5; }
.tone-purple { --file-type-color: #9a88c5; }
.tone-red { --file-type-color: #c07878; }
.tone-slate { --file-type-color: var(--icon-neutral); }
.tone-teal { --file-type-color: #5da792; }
.tone-violet { --file-type-color: #9c82cb; }
.tone-yellow { --file-type-color: #c1a653; }
html[data-interface-theme="light"] .file-type-icon.tone-amber { --file-type-color: #8b642d; }
html[data-interface-theme="light"] .file-type-icon.tone-blue { --file-type-color: #346f9f; }
html[data-interface-theme="light"] .file-type-icon.tone-cyan { --file-type-color: #237789; }
html[data-interface-theme="light"] .file-type-icon.tone-green { --file-type-color: #39784a; }
html[data-interface-theme="light"] .file-type-icon.tone-orange { --file-type-color: #985b2c; }
html[data-interface-theme="light"] .file-type-icon.tone-pink { --file-type-color: #94536f; }
html[data-interface-theme="light"] .file-type-icon.tone-purple { --file-type-color: #67529a; }
html[data-interface-theme="light"] .file-type-icon.tone-red { --file-type-color: #9a4f52; }
html[data-interface-theme="light"] .file-type-icon.tone-teal { --file-type-color: #317667; }
html[data-interface-theme="light"] .file-type-icon.tone-violet { --file-type-color: #704da1; }
html[data-interface-theme="light"] .file-type-icon.tone-yellow { --file-type-color: #846c21; }
</style>
