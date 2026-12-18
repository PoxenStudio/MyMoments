<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue';
import { financeApi, formatYuan, type FinanceMeta } from '@/api/finance';
import { useToastStore } from '@/stores/toast';
import { showFinanceError } from './shared';

const props = defineProps<{ meta: FinanceMeta | null; refreshKey: number; initialScope?: string }>();

const toast = useToastStore();

const statsQuery = reactive({
  scope: props.initialScope === 'household' ? 'household' : 'personal',
  from: '',
  to: '',
  dimension: 'category',
  direction: 'expense',
  granularity: 'month',
  compare: 'none',
  memberId: '',
});
type StatsData = Awaited<ReturnType<typeof financeApi.stats>>;
const statsData = ref<StatsData | null>(null);
const statsLoading = ref(false);

async function loadStats(): Promise<void> {
  statsLoading.value = true;
  try {
    if (!statsQuery.from && props.meta) {
      statsQuery.from = `${props.meta.range.year}-${String(props.meta.range.month).padStart(2, '0')}-01`;
      const d = new Date(props.meta.range.year, props.meta.range.month, 0);
      statsQuery.to = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
    }
    statsData.value = await financeApi.stats({ ...statsQuery, memberId: statsQuery.memberId || undefined });
    breakdownFocus.value = 0;
    trendFocus.value = 0;
  } catch (err) {
    showFinanceError(toast, err, '统计加载失败');
  } finally {
    statsLoading.value = false;
  }
}

const statsTrendMax = computed(() => {
  const list = statsData.value?.trend ?? [];
  return Math.max(1, ...list.map((t) => Math.max(t.expenseCents, t.incomeCents)));
});

const breakdownView = ref<'chart' | 'table'>('chart');
const trendView = ref<'chart' | 'table'>('chart');
const breakdownFocus = ref(0);
const trendFocus = ref(0);

function nextChartIndex(event: KeyboardEvent, current: number, count: number): number | null {
  if (!count) return null;
  let next: number | null = null;
  if (event.key === 'ArrowRight' || event.key === 'ArrowDown') next = (current + 1) % count;
  else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') next = (current - 1 + count) % count;
  else if (event.key === 'Home') next = 0;
  else if (event.key === 'End') next = count - 1;
  if (next === null) return null;
  event.preventDefault();
  return next;
}

function focusChartSibling(event: KeyboardEvent, index: number): void {
  const sibling = (event.currentTarget as SVGElement).parentElement?.children[index] as SVGElement | undefined;
  sibling?.focus();
}

function onBreakdownKeydown(event: KeyboardEvent, idx: number): void {
  const next = nextChartIndex(event, idx, breakdownItems.value.length);
  if (next === null) return;
  breakdownFocus.value = next;
  focusChartSibling(event, next);
}

function onTrendKeydown(event: KeyboardEvent, idx: number): void {
  const next = nextChartIndex(event, idx, trendPoints.value.length);
  if (next === null) return;
  trendFocus.value = next;
  focusChartSibling(event, next);
}

const breakdownItems = computed(() => statsData.value?.breakdown.items ?? []);
const breakdownSvgHeight = computed(() => Math.max(40, breakdownItems.value.length * 30));
const trendPoints = computed(() => {
  const list = statsData.value?.trend ?? [];
  return list.map((t) => ({
    ...t,
    expenseRatio: Math.max(0, Math.min(1, t.expenseCents / statsTrendMax.value)),
    incomeRatio: Math.max(0, Math.min(1, t.incomeCents / statsTrendMax.value)),
  }));
});
const trendSvgWidth = computed(() => Math.max(300, trendPoints.value.length * 58));

function percentText(percent: number): string {
  return `${Math.round(percent * 100)}%`;
}

function shortLabel(name: string): string {
  return name.length > 8 ? `${name.slice(0, 8)}…` : name;
}

onMounted(() => {
  void loadStats();
});

watch(() => props.refreshKey, () => {
  void loadStats();
});
</script>

<template>
  <div class="finance__panel">
    <div class="fin-filters">
      <select v-model="statsQuery.scope" aria-label="统计范围" @change="loadStats">
        <option value="personal">我的可见账目</option>
        <option v-if="meta?.canViewHousehold" value="household">家庭汇总（含成员个人账本）</option>
      </select>
      <input v-model="statsQuery.from" type="date" aria-label="开始日期" @change="loadStats" />
      <input v-model="statsQuery.to" type="date" aria-label="结束日期" @change="loadStats" />
      <select v-model="statsQuery.dimension" aria-label="拆分维度" @change="loadStats">
        <option value="category">按归类</option>
        <option value="member">按成员</option>
        <option value="book">按账本</option>
        <option value="payment">按支付方式</option>
        <option value="tag">按标签</option>
        <option value="merchant">按商家/对方</option>
        <option value="domain">按记账类别</option>
      </select>
      <select v-model="statsQuery.direction" aria-label="方向" @change="loadStats">
        <option value="expense">支出</option>
        <option value="income">收入</option>
        <option value="all">全部</option>
      </select>
      <select v-model="statsQuery.granularity" aria-label="趋势粒度" @change="loadStats">
        <option value="day">按日</option>
        <option value="week">按周</option>
        <option value="month">按月</option>
        <option value="quarter">按季</option>
        <option value="year">按年</option>
      </select>
      <select v-model="statsQuery.compare" aria-label="对比" @change="loadStats">
        <option value="none">不对比</option>
        <option value="mom">环比</option>
        <option value="yoy">同比</option>
      </select>
    </div>
    <p v-if="statsLoading" class="fin-hint">正在统计…</p>
    <template v-if="statsData">
      <div class="fin-cal-summary">
        <div class="fin-stat"><span>总支出</span><strong>{{ formatYuan(statsData.summary.expenseCents) }}</strong></div>
        <div class="fin-stat"><span>总收入</span><strong>{{ formatYuan(statsData.summary.incomeCents) }}</strong></div>
        <div class="fin-stat"><span>结余</span><strong>{{ formatYuan(statsData.summary.balanceCents) }}</strong></div>
        <div class="fin-stat"><span>日均支出</span><strong>{{ formatYuan(statsData.summary.avgPerDayExpenseCents) }}</strong></div>
      </div>
      <p class="fin-hint">口径：{{ statsData.rangeLabel }}{{ statsData.favorInStats ? ' · 人情往来已计入收支' : '' }}</p>

      <div class="fin-grid-2">
        <section class="fin-card">
          <header class="fin-card__head">
            <h3>拆分（{{ statsData.breakdown.dimension }}）</h3>
            <div class="fin-view-toggle" role="group" aria-label="拆分的展示方式">
              <button type="button" :class="{ 'is-active': breakdownView === 'chart' }" :aria-pressed="breakdownView === 'chart'" @click="breakdownView = 'chart'">图表</button>
              <button type="button" :class="{ 'is-active': breakdownView === 'table' }" :aria-pressed="breakdownView === 'table'" @click="breakdownView = 'table'">表格</button>
            </div>
          </header>
          <template v-if="breakdownItems.length">
            <div v-if="breakdownView === 'chart'" class="fin-svg-wrap">
              <svg class="fin-svg" :viewBox="`0 0 320 ${breakdownSvgHeight}`" preserveAspectRatio="xMinYMin meet" role="group" aria-label="分类金额条形图">
                <g
                  v-for="(item, idx) in breakdownItems"
                  :key="item.key"
                  :tabindex="idx === breakdownFocus ? 0 : -1"
                  role="img"
                  :aria-label="`${item.name}，${formatYuan(item.amountCents)}，占 ${percentText(item.percent)}`"
                  @focus="breakdownFocus = idx"
                  @keydown="onBreakdownKeydown($event, idx)"
                >
                  <text x="0" :y="idx * 30 + 17" class="fin-svg__label">{{ shortLabel(item.name) }}</text>
                  <rect x="94" :y="idx * 30 + 6" width="180" height="14" rx="4" class="fin-svg__track" />
                  <rect x="94" :y="idx * 30 + 6" :width="Math.max(2, 180 * item.percent)" height="14" rx="4" class="fin-svg__bar" />
                  <text x="278" :y="idx * 30 + 17" class="fin-svg__val">{{ percentText(item.percent) }}</text>
                </g>
              </svg>
              <p class="fin-hint">数值：<span v-for="item in breakdownItems" :key="item.key">{{ item.name }} {{ formatYuan(item.amountCents) }}；</span></p>
            </div>
            <table v-else class="fin-table">
              <caption class="at-sr-only">分类金额明细</caption>
              <thead>
                <tr><th scope="col">项目</th><th scope="col">金额</th><th scope="col">占比</th></tr>
              </thead>
              <tbody>
                <tr v-for="item in breakdownItems" :key="item.key">
                  <td>{{ item.name }}</td>
                  <td>{{ formatYuan(item.amountCents) }}</td>
                  <td>{{ percentText(item.percent) }}</td>
                </tr>
              </tbody>
            </table>
            <div v-if="breakdownItems.some((i) => i.children?.length)" class="fin-bd__children">
              <span v-for="item in breakdownItems" :key="'c' + item.key">
                <template v-for="c in item.children ?? []" :key="c.name">{{ item.name }}/{{ c.name }} {{ formatYuan(c.amountCents) }} </template>
              </span>
            </div>
          </template>
          <p v-else class="fin-empty-line">该范围内没有数据。</p>
        </section>

        <section class="fin-card">
          <header class="fin-card__head">
            <h3>趋势</h3>
            <div class="fin-view-toggle" role="group" aria-label="趋势的展示方式">
              <button type="button" :class="{ 'is-active': trendView === 'chart' }" :aria-pressed="trendView === 'chart'" @click="trendView = 'chart'">图表</button>
              <button type="button" :class="{ 'is-active': trendView === 'table' }" :aria-pressed="trendView === 'table'" @click="trendView = 'table'">表格</button>
            </div>
          </header>
          <template v-if="trendPoints.length">
            <div v-if="trendView === 'chart'" class="fin-svg-wrap">
              <p class="fin-hint">图例：<span class="fin-svg__legend fin-svg__legend--exp">▮ 支出（-）</span> <span class="fin-svg__legend fin-svg__legend--inc">▮ 收入（+）</span></p>
              <svg class="fin-svg" :viewBox="`0 0 ${trendSvgWidth} 130`" preserveAspectRatio="xMinYMin meet" role="group" aria-label="收支趋势柱状图">
                <g
                  v-for="(t, idx) in trendPoints"
                  :key="t.key"
                  :tabindex="idx === trendFocus ? 0 : -1"
                  role="img"
                  :aria-label="`${t.label}，支出 ${formatYuan(t.expenseCents)}，收入 ${formatYuan(t.incomeCents)}`"
                  @focus="trendFocus = idx"
                  @keydown="onTrendKeydown($event, idx)"
                >
                  <rect :x="idx * 58 + 8" :y="112 - 92 * t.expenseRatio" width="16" :height="Math.max(1, 92 * t.expenseRatio)" rx="3" class="fin-svg__bar fin-svg__bar--exp" />
                  <rect :x="idx * 58 + 28" :y="112 - 92 * t.incomeRatio" width="16" :height="Math.max(1, 92 * t.incomeRatio)" rx="3" class="fin-svg__bar fin-svg__bar--inc" />
                  <text :x="idx * 58 + 26" y="126" class="fin-svg__axis" text-anchor="middle">{{ shortLabel(t.label) }}</text>
                </g>
              </svg>
            </div>
            <table v-else class="fin-table">
              <caption class="at-sr-only">收支趋势明细</caption>
              <thead>
                <tr><th scope="col">期间</th><th scope="col">支出</th><th scope="col">收入</th><th scope="col">上期支出</th></tr>
              </thead>
              <tbody>
                <tr v-for="t in trendPoints" :key="t.key">
                  <td>{{ t.label }}</td>
                  <td>{{ formatYuan(t.expenseCents) }}</td>
                  <td>{{ formatYuan(t.incomeCents) }}</td>
                  <td>{{ t.prevExpenseCents !== undefined ? formatYuan(t.prevExpenseCents) : '—' }}</td>
                </tr>
              </tbody>
            </table>
          </template>
          <p v-else class="fin-empty-line">没有趋势数据。</p>
          <p v-if="statsData.compare" class="fin-hint">
            对比：上期支出 {{ formatYuan(Number(statsData.compare.prevExpenseCents ?? 0)) }}，上期收入 {{ formatYuan(Number(statsData.compare.prevIncomeCents ?? 0)) }}
          </p>
        </section>
      </div>

      <div class="fin-grid-2">
        <section class="fin-card">
          <h3>支出 Top 10</h3>
          <ol v-if="statsData.top10.length" class="fin-plain-list">
            <li v-for="t in statsData.top10" :key="t.entryId">
              <span>{{ t.date }} · {{ t.categoryName || '未分类' }} {{ t.merchant ? '· ' + t.merchant : '' }}</span>
              <strong>{{ formatYuan(t.amountCents) }}</strong>
            </li>
          </ol>
          <p v-else class="fin-empty-line">暂无数据。</p>
        </section>
        <section class="fin-card">
          <h3>成员贡献</h3>
          <div class="fin-plain-list">
            <div v-for="m in statsData.memberContribution.byBeneficiary" :key="'b' + m.name" class="fin-plain-row">
              <span>受益：{{ m.name }}</span><strong>{{ formatYuan(m.amountCents) }} · {{ Math.round(m.percent * 100) }}%</strong>
            </div>
            <div v-for="m in statsData.memberContribution.byCreator" :key="'c' + m.name" class="fin-plain-row">
              <span>记账：{{ m.name }}</span><strong>{{ formatYuan(m.amountCents) }} · {{ Math.round(m.percent * 100) }}%</strong>
            </div>
          </div>
          <p v-if="statsData.tags.items.length" class="fin-hint">
            标签：<span v-for="t in statsData.tags.items.slice(0, 8)" :key="t.name" class="fin-pill">{{ t.name }} {{ formatYuan(t.amountCents) }}</span>
          </p>
          <p class="fin-hint">固定支出占比：{{ Math.round(statsData.fixedSharePercent * 100) }}%</p>
        </section>
      </div>
    </template>
  </div>
</template>
