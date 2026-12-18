<script setup lang="ts">
import { computed, ref } from 'vue';
import type { HealthChartPoint, HealthInputShape, HealthReferenceBand } from '@/api/health';
import { formatShortDate } from '@/utils/chrono';

const props = withDefaults(defineProps<{
  points: HealthChartPoint[];
  unit: string;
  decimals: number;
  inputShape: HealthInputShape;
  referenceBands?: HealthReferenceBand[] | null;
  label: string;
}>(), { referenceBands: null });

const WIDTH = 480;
const HEIGHT = 220;
const PAD_TOP = 16;
const PAD_RIGHT = 18;
const PAD_BOTTOM = 34;
const PAD_LEFT = 64;
const INNER_WIDTH = WIDTH - PAD_LEFT - PAD_RIGHT;
const INNER_HEIGHT = HEIGHT - PAD_TOP - PAD_BOTTOM;

const activeIndex = ref<number | null>(null);

interface ParsedPoint {
  recordDate: string;
  primary: number;
  secondary: number | null;
  level: string;
  direction: string;
}

interface PlotPoint {
  index: number;
  date: string;
  shortDate: string;
  x: number;
  primary: number;
  secondary: number | null;
  level: string;
  direction: string;
}

const parsed = computed<ParsedPoint[]>(() => props.points.map((point) => ({
  recordDate: point.recordDate,
  primary: Number(point.value),
  secondary: point.secondary != null && point.secondary !== '' ? Number(point.secondary) : null,
  level: point.level,
  direction: point.direction,
})));

const bounds = computed(() => {
  const values: number[] = [];
  for (const point of parsed.value) {
    if (Number.isFinite(point.primary)) values.push(point.primary);
    if (point.secondary != null && Number.isFinite(point.secondary)) values.push(point.secondary);
  }
  for (const band of props.referenceBands ?? []) {
    for (const raw of [band.min, band.max]) {
      if (raw == null || raw === '') continue;
      const value = Number(raw);
      if (Number.isFinite(value)) values.push(value);
    }
  }
  if (values.length === 0) return { min: 0, max: 1 };
  let min = Math.min(...values);
  let max = Math.max(...values);
  if (min === max) {
    min -= 1;
    max += 1;
  }
  const padding = (max - min) * 0.12;
  return { min: min - padding, max: max + padding };
});

const timeBounds = computed(() => {
  const times = parsed.value
    .map((point) => Date.parse(`${point.recordDate}T00:00:00`))
    .filter((time) => Number.isFinite(time));
  if (times.length === 0) return null;
  return { min: Math.min(...times), max: Math.max(...times) };
});

function xFor(date: string): number {
  const range = timeBounds.value;
  const time = Date.parse(`${date}T00:00:00`);
  if (!range || range.max === range.min) return PAD_LEFT + INNER_WIDTH / 2;
  return PAD_LEFT + ((time - range.min) / (range.max - range.min)) * INNER_WIDTH;
}

function yFor(value: number): number {
  const { min, max } = bounds.value;
  return PAD_TOP + INNER_HEIGHT - ((value - min) / (max - min)) * INNER_HEIGHT;
}

const plot = computed<PlotPoint[]>(() => parsed.value.map((point, index) => ({
  index,
  date: point.recordDate,
  shortDate: formatShortDate(point.recordDate),
  x: xFor(point.recordDate),
  primary: point.primary,
  secondary: point.secondary,
  level: point.level,
  direction: point.direction,
})));

function tickLabel(value: number): string {
  const digits = Math.abs(value) >= 100 ? 0 : Math.min(props.decimals, 2);
  return value.toFixed(digits);
}

const ticks = computed(() => {
  const { min, max } = bounds.value;
  return Array.from({ length: 4 }, (_, index) => {
    const value = min + ((max - min) * index) / 3;
    return { value, y: yFor(value), label: tickLabel(value) };
  });
});

const xTicks = computed(() => {
  if (plot.value.length === 0) return [];
  const indexes = new Set<number>([0, plot.value.length - 1]);
  if (plot.value.length >= 4) indexes.add(Math.floor((plot.value.length - 1) / 2));
  return [...indexes].map((index) => {
    const point = plot.value[index];
    const isFirst = index === 0;
    const isLast = index === plot.value.length - 1;
    const anchor = isFirst && !isLast ? 'start' : isLast && !isFirst ? 'end' : 'middle';
    const x = anchor === 'start' ? point.x - 4 : anchor === 'end' ? point.x + 4 : point.x;
    return { x, anchor, label: point.shortDate };
  });
});

const primaryPath = computed(() => plot.value
  .map((point, index) => `${index === 0 ? 'M' : 'L'}${point.x.toFixed(1)},${yFor(point.primary).toFixed(1)}`)
  .join(' '));

const secondaryPath = computed(() => {
  if (props.inputShape !== 'dual') return '';
  return plot.value
    .map((point, index) => {
      if (point.secondary == null) return '';
      return `${index === 0 ? 'M' : 'L'}${point.x.toFixed(1)},${yFor(point.secondary).toFixed(1)}`;
    })
    .filter(Boolean)
    .join(' ');
});

const bandRects = computed(() => {
  const bands = props.referenceBands ?? [];
  const visible = props.inputShape === 'dual' ? bands.filter((band) => band.series === 'primary') : bands;
  return visible
    .map((band) => {
      const min = band.min != null && band.min !== '' ? Number(band.min) : bounds.value.min;
      const max = band.max != null && band.max !== '' ? Number(band.max) : bounds.value.max;
      const top = yFor(Math.max(min, max));
      const bottom = yFor(Math.min(min, max));
      return { x: PAD_LEFT, y: top, width: INNER_WIDTH, height: Math.max(bottom - top, 0) };
    })
    .filter((rect) => rect.height > 0);
});

const activePoint = computed<PlotPoint | null>(() => {
  if (activeIndex.value == null) return null;
  return plot.value[activeIndex.value] ?? null;
});

const tooltip = computed(() => {
  const point = activePoint.value;
  if (!point) return null;
  const value = point.secondary != null ? `${point.primary}/${point.secondary}` : `${point.primary}`;
  const text = `${point.shortDate} ${value}${props.unit ? ` ${props.unit}` : ''}`;
  const width = Math.max(130, text.length * 12 + 26);
  const x = Math.min(Math.max(point.x, PAD_LEFT + width / 2), WIDTH - PAD_RIGHT - width / 2);
  return { x, y: Math.max(yFor(point.primary) - 48, 8), width, text };
});

const ariaLabel = computed(() => {
  if (plot.value.length === 0) return `${props.label}趋势，暂无数据`;
  const latest = plot.value[plot.value.length - 1];
  return `${props.label}趋势，共 ${plot.value.length} 条记录，最新 ${latest.date} 为 ${latest.primary}${props.unit}`;
});
</script>

<template>
  <div class="chart">
    <div v-if="inputShape === 'dual'" class="chart__legend">
      <span class="chart__legend-item"><span class="chart__swatch chart__swatch--solid" />收缩压</span>
      <span class="chart__legend-item"><span class="chart__swatch chart__swatch--dashed" />舒张压</span>
    </div>
    <svg
      class="chart__svg"
      :viewBox="`0 0 ${WIDTH} ${HEIGHT}`"
      role="img"
      :aria-label="ariaLabel"
      @mouseleave="activeIndex = null"
    >
      <rect
        v-for="(rect, index) in bandRects"
        :key="`band-${index}`"
        :x="rect.x"
        :y="rect.y"
        :width="rect.width"
        :height="rect.height"
        class="chart__band"
      />
      <line
        v-for="tick in ticks"
        :key="`grid-${tick.label}-${tick.y}`"
        :x1="PAD_LEFT"
        :x2="WIDTH - PAD_RIGHT"
        :y1="tick.y"
        :y2="tick.y"
        class="chart__grid"
      />
      <text
        v-for="tick in ticks"
        :key="`tick-${tick.label}-${tick.y}`"
        :x="PAD_LEFT - 8"
        :y="tick.y + 4"
        class="chart__axis"
        text-anchor="end"
      >{{ tick.label }}</text>
      <text
        v-for="tick in xTicks"
        :key="`xtick-${tick.x}`"
        :x="tick.x"
        :y="HEIGHT - 10"
        class="chart__axis"
        :text-anchor="tick.anchor"
      >{{ tick.label }}</text>
      <path v-if="secondaryPath" :d="secondaryPath" class="chart__line chart__line--secondary" />
      <path :d="primaryPath" class="chart__line" />
      <g v-for="point in plot" :key="point.date">
        <circle :cx="point.x" :cy="yFor(point.primary)" r="5" :class="['chart__dot', `chart__dot--${point.level}`]" />
        <circle
          :cx="point.x"
          :cy="yFor(point.primary)"
          r="26"
          class="chart__hit"
          tabindex="0"
          role="button"
          :aria-label="`${point.date} ${point.primary}${unit}`"
          @focus="activeIndex = point.index"
          @blur="activeIndex = null"
          @click="activeIndex = point.index"
        />
      </g>
      <g v-if="tooltip" class="chart__tooltip" aria-hidden="true">
        <rect :x="tooltip.x - tooltip.width / 2" :y="tooltip.y - 34" :width="tooltip.width" height="42" rx="8" />
        <text :x="tooltip.x" :y="tooltip.y - 8" text-anchor="middle">{{ tooltip.text }}</text>
      </g>
    </svg>
  </div>
</template>

<style scoped>
.chart {
  display: grid;
  gap: 6px;
}

.chart__legend {
  display: flex;
  gap: var(--at-space-4);
  font-size: var(--at-text-micro);
  color: var(--at-color-muted);
}

.chart__legend-item {
  display: inline-flex;
  align-items: center;
  gap: var(--at-space-2);
}

.chart__swatch {
  width: 18px;
  height: 2px;
  background: var(--at-color-brand);
}

.chart__swatch--dashed {
  background: repeating-linear-gradient(90deg, var(--at-color-brand) 0 4px, transparent 4px 7px);
}

.chart__svg {
  width: 100%;
  height: auto;
  display: block;
  overflow: visible;
}

.chart__band {
  fill: var(--at-color-success);
  opacity: 0.08;
}

.chart__grid {
  stroke: var(--at-color-hairline);
  stroke-width: 1;
}

.chart__axis {
  fill: var(--at-color-muted);
  font-size: var(--at-text-title-sm);
  font-family: inherit;
}

.chart__line {
  fill: none;
  stroke: var(--at-color-brand);
  stroke-width: 3;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.chart__line--secondary {
  stroke: var(--at-color-brand-soft-strong, var(--at-color-brand));
  stroke-dasharray: 5 4;
  opacity: 0.75;
}

.chart__dot {
  stroke: var(--at-bg-surface);
  stroke-width: 2;
}

.chart__dot--normal {
  fill: var(--at-color-success);
}

.chart__dot--attention {
  fill: var(--at-color-warning);
}

.chart__dot--recheck {
  fill: var(--at-color-danger);
}

.chart__dot--unjudged {
  fill: var(--at-color-muted);
}

.chart__hit {
  fill: transparent;
  cursor: pointer;
}

.chart__hit:focus-visible {
  outline: none;
  stroke: var(--at-color-brand);
  stroke-width: 1.5;
  stroke-dasharray: 3 3;
}

.chart__tooltip rect {
  fill: var(--at-color-ink);
  opacity: 0.92;
}

.chart__tooltip text {
  fill: var(--at-bg-surface);
  font-size: var(--at-text-title-md);
  font-family: inherit;
}

@media (max-width: 640px) {
  .chart__axis {
    font-size: var(--at-text-display-sm);
  }

  .chart__tooltip text {
    font-size: var(--at-text-display-sm);
  }
}
</style>
