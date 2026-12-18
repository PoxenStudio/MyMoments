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
          <h3>拆分（{{ statsData.breakdown.dimension }}）</h3>
          <div v-if="statsData.breakdown.items.length">
            <div v-for="item in statsData.breakdown.items" :key="item.key" class="fin-bd">
              <div class="fin-bd__row">
                <span>{{ item.name }}</span>
                <span>{{ formatYuan(item.amountCents) }} · {{ Math.round(item.percent * 100) }}%</span>
              </div>
              <div class="fin-bar"><span class="fin-bar__fill" :style="{ width: Math.round(item.percent * 100) + '%' }" /></div>
              <div v-if="item.children?.length" class="fin-bd__children">
                <span v-for="c in item.children" :key="c.name">{{ c.name }} {{ formatYuan(c.amountCents) }}</span>
              </div>
            </div>
          </div>
          <p v-else class="fin-empty-line">该范围内没有数据。</p>
        </section>

        <section class="fin-card">
          <h3>趋势</h3>
          <div v-if="statsData.trend.length" class="fin-trend">
            <div v-for="t in statsData.trend" :key="t.key" class="fin-trend__row">
              <span class="fin-trend__label">{{ t.label }}</span>
              <div class="fin-trend__bars">
                <div class="fin-trend__bar fin-trend__bar--exp" :style="{ width: Math.round((t.expenseCents / statsTrendMax) * 100) + '%' }" :title="'支出 ' + formatYuan(t.expenseCents)" />
                <div class="fin-trend__bar fin-trend__bar--inc" :style="{ width: Math.round((t.incomeCents / statsTrendMax) * 100) + '%' }" :title="'收入 ' + formatYuan(t.incomeCents)" />
              </div>
              <span class="fin-trend__vals">{{ formatYuan(t.expenseCents) }} / {{ formatYuan(t.incomeCents) }}</span>
              <span v-if="t.prevExpenseCents !== undefined" class="fin-trend__prev">上期 {{ formatYuan(t.prevExpenseCents) }}</span>
            </div>
          </div>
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
