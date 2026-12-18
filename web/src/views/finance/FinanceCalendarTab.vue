<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import AppButton from '@/components/base/AppButton.vue';
import {
  financeApi,
  formatYuan,
  type CalendarDayResponse,
  type CalendarResponse,
  type FinanceMeta,
} from '@/api/finance';
import { useToastStore } from '@/stores/toast';
import { entryLabel, periodLabel, settleLabel, showFinanceError } from './shared';

const props = defineProps<{ meta: FinanceMeta | null; refreshKey: number }>();
const emit = defineEmits<{ openEntry: [id: number]; create: [date?: string] }>();

const toast = useToastStore();

const calMonth = ref((props.meta?.today ?? new Date().toISOString().slice(0, 10)).slice(0, 7));
const calIncludeExchanges = ref(false);
const calData = ref<CalendarResponse | null>(null);
const calDayData = ref<CalendarDayResponse | null>(null);
const calLoading = ref(false);

const calGrid = computed(() => {
  if (!calData.value) return [];
  const [y, m] = calData.value.month.split('-').map(Number);
  const first = new Date(y, m - 1, 1);
  const startOffset = first.getDay();
  const dayMap = new Map(calData.value.days.map((d) => [d.date, d]));
  const cells: { date: string; day: number; inMonth: boolean; expenseCents: number; incomeCents: number; count: number; savings: string[] }[] = [];
  const start = new Date(y, m - 1, 1 - startOffset);
  for (let i = 0; i < 42; i += 1) {
    const d = new Date(start.getFullYear(), start.getMonth(), start.getDate() + i);
    const date = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
    const info = dayMap.get(date);
    const markers = (calData.value.savings ?? []).filter((s) => date >= s.periodStart && date <= s.periodEnd).map((s) => s.goalId + ':' + s.goalName);
    cells.push({
      date, day: d.getDate(), inMonth: d.getMonth() === m - 1,
      expenseCents: info?.expenseCents ?? 0, incomeCents: info?.incomeCents ?? 0, count: info?.count ?? 0,
      savings: [...new Set(markers)],
    });
    if (i >= 34 && d.getMonth() !== m - 1) break;
  }
  return cells;
});

async function loadCalendar(): Promise<void> {
  calLoading.value = true;
  try {
    calData.value = await financeApi.calendar({ month: calMonth.value, includeExchanges: calIncludeExchanges.value ? 1 : undefined });
    calDayData.value = null;
  } catch (err) {
    showFinanceError(toast, err, '日历加载失败');
  } finally {
    calLoading.value = false;
  }
}

async function openCalDay(date: string): Promise<void> {
  try {
    calDayData.value = await financeApi.calendarDay({ date, includeExchanges: calIncludeExchanges.value ? 1 : undefined });
  } catch (err) {
    showFinanceError(toast, err, '当日明细加载失败');
  }
}

function shiftCalMonth(delta: number): void {
  const [y, m] = calMonth.value.split('-').map(Number);
  const d = new Date(y, m - 1 + delta, 1);
  calMonth.value = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`;
  void loadCalendar();
}

onMounted(() => {
  void loadCalendar();
});

watch(() => props.refreshKey, () => {
  void loadCalendar();
});

watch(calMonth, () => {
  void loadCalendar();
});
</script>

<template>
  <div class="finance__panel">
    <div class="fin-cal-bar">
      <div class="fin-cal-nav">
        <AppButton variant="ghost" size="sm" type="button" aria-label="上个月" @click="shiftCalMonth(-1)">‹</AppButton>
        <strong>{{ calData?.month ?? calMonth }}</strong>
        <AppButton variant="ghost" size="sm" type="button" aria-label="下个月" @click="shiftCalMonth(1)">›</AppButton>
      </div>
      <span class="fin-hint">{{ calData?.rangeLabel }}</span>
      <label class="fin-check"><input v-model="calIncludeExchanges" type="checkbox" @change="loadCalendar" /> 显示往来</label>
    </div>
    <div v-if="calData" class="fin-cal-summary">
      <div class="fin-stat">
        <span>本月支出</span>
        <strong>{{ formatYuan(calData.summary.expenseCents) }}</strong>
      </div>
      <div class="fin-stat">
        <span>本月收入</span>
        <strong>{{ formatYuan(calData.summary.incomeCents) }}</strong>
      </div>
      <div class="fin-stat">
        <span>本月结余</span>
        <strong>{{ formatYuan(calData.summary.balanceCents) }}</strong>
      </div>
      <div v-if="calData.budget?.enabled && calData.budget?.hasBudget" class="fin-stat fin-stat--wide">
        <span>预算进度（已用 {{ calData.budget.usedPercent ?? 0 }}%）</span>
        <strong :class="{ 'is-over': calData.budget.overspent }">
          {{ formatYuan(calData.budget.totalSpentCents ?? 0) }} / {{ formatYuan(calData.budget.totalBudgetCents ?? 0) }}
        </strong>
        <div class="fin-bar">
          <span class="fin-bar__fill" :class="{ 'is-over': calData.budget.overspent }" :style="{ width: Math.min(100, calData.budget.usedPercent ?? 0) + '%' }" />
        </div>
      </div>
    </div>
    <p v-if="calLoading" class="fin-hint">正在加载日历…</p>
    <div class="fin-cal-grid" role="group" aria-label="记账日历">
      <span v-for="w in ['日', '一', '二', '三', '四', '五', '六']" :key="w" class="fin-cal-week">{{ w }}</span>
      <button
        v-for="cell in calGrid"
        :key="cell.date"
        type="button"
        class="fin-cal-cell"
        :class="{ 'is-dim': !cell.inMonth, 'is-selected': calDayData?.date === cell.date, 'is-today': cell.date === calData?.today }"
        :aria-pressed="calDayData?.date === cell.date"
        @click="openCalDay(cell.date)"
      >
        <span class="fin-cal-day">{{ cell.day }}</span>
        <span v-if="cell.expenseCents > 0" class="fin-cal-exp">-{{ formatYuan(cell.expenseCents) }}</span>
        <span v-if="cell.incomeCents > 0" class="fin-cal-inc">+{{ formatYuan(cell.incomeCents) }}</span>
        <span v-if="cell.savings.length" class="fin-cal-dots" role="img" :aria-label="'存钱计划：' + cell.savings.join('、')" :title="cell.savings.join('、')">
          <span v-for="s in cell.savings.slice(0, 3)" :key="s" class="fin-cal-dot" />
        </span>
      </button>
    </div>
    <p v-if="calData?.savings?.length" class="fin-hint">
      存钱计划：<span v-for="s in calData.savings" :key="s.goalId + s.periodKey" class="fin-pill">{{ s.goalName }} {{ s.periodStart.slice(5) }}–{{ s.periodEnd.slice(5) }}</span>
    </p>
    <div v-if="calDayData" class="fin-cal-daypanel">
      <h3>{{ calDayData.date }} · 支出 {{ formatYuan(calDayData.expenseCents) }} · 收入 {{ formatYuan(calDayData.incomeCents) }}</h3>
      <div v-if="calDayData.entries.length" class="fin-list">
        <button v-for="e in calDayData.entries" :key="e.id" type="button" class="fin-row" @click="emit('openEntry', e.id)">
          <span class="fin-row__main">
            <span class="fin-row__title">{{ entryLabel(e) }} <span v-if="settleLabel(e)" class="fin-tag">{{ settleLabel(e) }}</span></span>
            <span class="fin-row__meta">{{ e.note || e.merchant || e.beneficiaryName || '' }}</span>
          </span>
          <span class="fin-row__amount">{{ formatYuan(e.amountCents) }}</span>
        </button>
      </div>
      <p v-else class="fin-empty-line">当天没有家庭账目。</p>
      <div v-for="s in calDayData.savings" :key="s.periodKey" class="fin-hint">存钱：{{ s.goalName }} {{ s.periodKey }}（{{ periodLabel[s.status] ?? s.status }}，已存 {{ formatYuan(s.savedCents) }} / {{ formatYuan(s.targetCents) }}）</div>
      <div v-if="calDayData.exchanges?.length" class="fin-list">
        <div v-for="e in calDayData.exchanges" :key="e.id" class="fin-row fin-row--static">
          <span class="fin-row__main">
            <span class="fin-row__title">{{ e.objectName }} · {{ e.domain === 'loan' ? '借还' : '人情往来' }} · {{ settleLabel(e) }}</span>
            <span class="fin-row__meta">{{ e.favorReason || e.note || '' }}</span>
          </span>
          <span class="fin-row__amount">{{ formatYuan(e.amountCents) }}</span>
        </div>
      </div>
      <AppButton size="sm" type="button" @click="emit('create', calDayData.date)">在这天记一笔</AppButton>
    </div>
  </div>
</template>
