<script setup lang="ts">
import { computed } from 'vue';
import { useTerminalResources } from '../terminalResources';

const props = defineProps<{
  hostID: string;
  sessionID: string;
  active: boolean;
}>();

const state = useTerminalResources(() => props.hostID, () => props.sessionID, () => props.active);
type ResourceLevel = 'healthy' | 'warning' | 'critical' | 'unavailable';

// Unique prefix per pane instance so SVG <clipPath>/<mask>/<linearGradient> IDs never collide across split panes.
const uid = `res-${Math.random().toString(36).slice(2, 8)}`;

function level(value: number | undefined, warning: number, critical: number): ResourceLevel {
  if (value === undefined || !Number.isFinite(value)) return 'unavailable';
  if (value >= critical) return 'critical';
  if (value >= warning) return 'warning';
  return 'healthy';
}

function percent(value?: number) {
  return value !== undefined && Number.isFinite(value)
    ? `${Math.max(0, Math.min(100, value)).toFixed(0)}%`
    : '--';
}

function ratio(value?: number) {
  if (value === undefined || !Number.isFinite(value)) return 0;
  return Math.max(0, Math.min(1, value / 100));
}

const metrics = computed(() => {
  const memVal = state.value?.snapshot?.memory?.usedPercent;
  const cpuVal = state.value?.cpu;
  const diskVal = state.value?.snapshot?.disk?.usedPercent;
  return [
    { key: 'mem', label: 'MEM', value: memVal, text: percent(memVal), fillWidth: ratio(memVal) * 80, level: level(memVal, 70, 90) },
    { key: 'cpu', label: 'CPU', value: cpuVal, text: percent(cpuVal), fillWidth: ratio(cpuVal) * 80, level: level(cpuVal, 70, 90) },
    { key: 'disk', label: 'DISK', value: diskVal, text: percent(diskVal), fillWidth: ratio(diskVal) * 80, level: level(diskVal, 80, 95) },
  ];
});

const levelLabel: Record<ResourceLevel, string> = { healthy: '正常', warning: '警告', critical: '报警', unavailable: '不可用' };
const description = computed(() =>
  metrics.value.map((m) => `${m.label} ${m.text} ${levelLabel[m.level]}`).join('，') +
  (state.value?.unavailable ? '，资源数据暂不可用' : '，磁盘为根分区'),
);
</script>
<template>
  <div class="terminal-resource-strip" role="group" aria-label="主机资源" :title="description">
    <svg class="res-defs" aria-hidden="true">
      <defs>
        <pattern :id="`${uid}-cells`" width="3.5" height="14" patternUnits="userSpaceOnUse">
          <rect x="0" y="0" width="2.2" height="14" fill="white" />
        </pattern>
        <mask :id="`${uid}-mask`">
          <rect x="0" y="0" width="82" height="14" :fill="`url(#${uid}-cells)`" />
        </mask>
        <clipPath :id="`${uid}-clip`">
          <rect x="1" y="1" width="80" height="12" rx="2" />
        </clipPath>
        <linearGradient :id="`${uid}-shimmer`" x1="0%" y1="0%" x2="100%" y2="0%">
          <stop offset="0%" stop-color="white" stop-opacity="0" />
          <stop offset="50%" stop-color="white" stop-opacity="0.32" />
          <stop offset="100%" stop-color="white" stop-opacity="0" />
        </linearGradient>
      </defs>
    </svg>
    <span
      v-for="metric in metrics"
      :key="metric.key"
      class="res-meter"
      :class="[`is-${metric.level}`, `res-${metric.key}`]"
    >
      <svg viewBox="0 0 82 14" width="82" height="14" class="res-svg" aria-hidden="true">
        <rect x="0.5" y="0.5" width="81" height="13" rx="2.5" class="res-track" />
        <g :clip-path="`url(#${uid}-clip)`" :mask="`url(#${uid}-mask)`">
          <rect x="1" y="1" width="80" height="12" class="res-cells-bg" />
          <rect
            x="1"
            y="1"
            :width="metric.fillWidth"
            height="12"
            class="res-cells-fill"
          />
          <svg
            v-if="metric.fillWidth > 2"
            x="1"
            y="1"
            :width="metric.fillWidth"
            height="12"
            overflow="hidden"
          >
            <rect
              x="-24"
              y="0"
              width="24"
              height="12"
              :fill="`url(#${uid}-shimmer)`"
            >
              <animateTransform
                attributeName="transform"
                type="translate"
                from="0 0"
                to="106 0"
                dur="3s"
                repeatCount="indefinite"
              />
            </rect>
          </svg>
        </g>
        <line
          v-if="metric.fillWidth > 1.5 && metric.fillWidth < 79"
          :x1="1 + metric.fillWidth"
          y1="2"
          :x2="1 + metric.fillWidth"
          y2="12"
          class="res-lead-edge"
        />
        <text x="5" y="10" class="res-svg-key">{{ metric.label }}</text>
        <text x="77" y="10" text-anchor="end" class="res-svg-val">{{ metric.text }}</text>
      </svg>
    </span>
  </div>
</template>
<style scoped>
.terminal-resource-strip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  white-space: nowrap;
  user-select: none;
}
.res-defs {
  position: absolute;
  width: 0;
  height: 0;
  overflow: hidden;
  pointer-events: none;
}
.res-meter {
  --res-tone: var(--icon-positive, #4cc38a);
  display: inline-flex;
  align-items: center;
}
.res-meter.is-warning { --res-tone: var(--icon-warm, #d9a648); }
.res-meter.is-critical { --res-tone: var(--icon-danger, #e46c63); }
.res-meter.is-unavailable { --res-tone: var(--muted); }
.res-svg {
  display: block;
}
.res-track {
  fill: color-mix(in srgb, var(--surface) 60%, #0a0d0e);
  stroke: color-mix(in srgb, var(--line) 65%, transparent);
  stroke-width: 0.9;
}
.res-cells-bg {
  fill: color-mix(in srgb, var(--res-tone) 10%, transparent);
}
.res-cells-fill {
  fill: color-mix(in srgb, var(--res-tone) 36%, transparent);
  transition: width 0.55s cubic-bezier(0.22, 1, 0.36, 1), fill 0.25s ease;
}
.res-lead-edge {
  stroke: color-mix(in srgb, var(--res-tone) 80%, white);
  stroke-width: 1;
  opacity: 0.7;
  transition: x1 0.55s cubic-bezier(0.22, 1, 0.36, 1), x2 0.55s cubic-bezier(0.22, 1, 0.36, 1);
}
.res-meter.is-unavailable .res-cells-fill {
  opacity: 0.18;
}
.res-svg-key {
  fill: color-mix(in srgb, var(--text) 74%, var(--muted));
  font: 600 8.5px/1 var(--font-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
  letter-spacing: 0.04em;
  paint-order: stroke;
  stroke: rgba(10, 13, 14, 0.8);
  stroke-width: 2px;
  stroke-linejoin: round;
}
.res-svg-val {
  fill: color-mix(in srgb, var(--text) 94%, var(--res-tone));
  font: 600 9.5px/1 var(--font-mono, ui-monospace, SFMono-Regular, Menlo, monospace);
  font-variant-numeric: tabular-nums;
  paint-order: stroke;
  stroke: rgba(10, 13, 14, 0.84);
  stroke-width: 2.2px;
  stroke-linejoin: round;
}
.res-meter.is-warning .res-svg-val,
.res-meter.is-critical .res-svg-val {
  fill: var(--res-tone);
}
.res-meter.is-unavailable .res-svg-val {
  fill: var(--muted);
}
@container terminal-bar (max-width: 520px) {
  .res-disk { display: none; }
}
@container terminal-bar (max-width: 360px) {
  .terminal-resource-strip { display: none; }
}
</style>
