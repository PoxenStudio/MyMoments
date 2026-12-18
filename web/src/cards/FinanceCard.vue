<script setup lang="ts">
import { computed } from 'vue';
import { RouterLink } from 'vue-router';
import type { FinanceEntry } from '@/api/finance';
import { formatYuan } from '@/api/finance';
import AppEmptyState from '@/components/base/AppEmptyState.vue';
import AppIcon from '@/components/base/AppIcon.vue';

interface FinanceCardData {
  month: string;
  expenseCents: number;
  incomeCents: number;
  balanceCents: number;
  recent: FinanceEntry[];
  budget: { enabled: boolean; hasBudget: boolean; totalBudgetCents?: number; totalSpentCents?: number; remainingCents?: number; usedPercent?: number; overspent?: boolean };
  canViewHousehold: boolean;
}

const props = defineProps<{ data: unknown }>();
const d = computed(() => (props.data ?? null) as FinanceCardData | null);
const recent = computed(() => d.value?.recent ?? []);
const budget = computed(() => d.value?.budget ?? { enabled: false, hasBudget: false });

function entryLabel(e: FinanceEntry): string {
  if (e.parentCategoryName) return `${e.parentCategoryName}/${e.categoryName}`;
  return e.categoryName || e.objectName || e.favorReason || '账目';
}
</script>

<template>
  <div v-if="!d" class="fin-card">
    <AppEmptyState title="暂无记账数据" description="记下第一笔家庭收支" icon="wallet" />
  </div>
  <div v-else class="fin-card">
    <div class="fin-card__totals">
      <div class="fin-card__stat">
        <span class="fin-card__label">本月支出</span>
        <strong class="fin-card__value">{{ formatYuan(d.expenseCents) }}</strong>
      </div>
      <div class="fin-card__stat">
        <span class="fin-card__label">本月收入</span>
        <strong class="fin-card__value">{{ formatYuan(d.incomeCents) }}</strong>
      </div>
      <div class="fin-card__stat">
        <span class="fin-card__label">结余</span>
        <strong class="fin-card__value">{{ formatYuan(d.balanceCents) }}</strong>
      </div>
    </div>
    <div v-if="budget.enabled && budget.hasBudget" class="fin-card__budget">
      <div class="fin-card__budget-head">
        <span>家庭预算</span>
        <span :class="{ 'is-over': budget.overspent }">已用 {{ budget.usedPercent ?? 0 }}%</span>
      </div>
      <div class="fin-card__bar" role="progressbar" :aria-valuenow="budget.usedPercent ?? 0" aria-valuemin="0" aria-valuemax="100">
        <span class="fin-card__bar-fill" :class="{ 'is-over': budget.overspent }" :style="{ width: `${Math.min(100, budget.usedPercent ?? 0)}%` }" />
      </div>
      <div class="fin-card__budget-foot">
        <span>已花 {{ formatYuan(budget.totalSpentCents ?? 0) }} / {{ formatYuan(budget.totalBudgetCents ?? 0) }}</span>
        <span v-if="(budget.remainingCents ?? 0) >= 0">剩余 {{ formatYuan(budget.remainingCents ?? 0) }}</span>
        <span v-else class="is-over">超支 {{ formatYuan(-(budget.remainingCents ?? 0)) }}</span>
      </div>
    </div>
    <ul v-if="recent.length" class="fin-card__recent">
      <li v-for="item in recent.slice(0, 3)" :key="item.id">
        <RouterLink :to="{ name: 'finance', query: { open: String(item.id) } }" class="fin-card__row">
          <span class="fin-card__row-main">
            <span class="fin-card__row-title">{{ entryLabel(item) }}</span>
            <span class="fin-card__row-date">{{ item.entryDate }}</span>
          </span>
          <span class="fin-card__row-amount">{{ formatYuan(item.amountCents) }}</span>
        </RouterLink>
      </li>
    </ul>
    <RouterLink v-else to="/finance" class="fin-card__empty">还没有账目，去记一笔</RouterLink>
    <RouterLink v-if="d.canViewHousehold" :to="{ name: 'finance', query: { tab: 'stats', scope: 'household' } }" class="fin-card__link">
      <AppIcon name="chevron-right" :size="14" />
      查看家庭汇总
    </RouterLink>
  </div>
</template>

<style scoped>
.fin-card { display: flex; flex-direction: column; gap: var(--at-space-2); }
.fin-card__totals { display: grid; grid-template-columns: repeat(3, 1fr); gap: var(--at-space-2); }
.fin-card__stat { display: flex; flex-direction: column; gap: 2px; }
.fin-card__label { font-size: var(--at-text-caption); color: var(--at-color-muted); }
.fin-card__value { font-size: var(--at-text-title-sm); font-variant-numeric: tabular-nums; }
.fin-card__budget { display: flex; flex-direction: column; gap: 4px; padding: var(--at-space-2); border-radius: var(--at-radius-md); background: var(--at-bg-canvas-soft); }
.fin-card__budget-head, .fin-card__budget-foot { display: flex; justify-content: space-between; font-size: var(--at-text-caption); color: var(--at-color-muted); }
.fin-card__bar { height: 6px; border-radius: 999px; background: var(--at-color-hairline); overflow: hidden; }
.fin-card__bar-fill { display: block; height: 100%; border-radius: 999px; background: var(--at-color-primary); }
.fin-card__bar-fill.is-over, .is-over { color: var(--at-color-danger); }
.fin-card__bar-fill.is-over { background: var(--at-color-danger); }
.fin-card__recent { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; }
.fin-card__row { display: flex; justify-content: space-between; align-items: center; gap: var(--at-space-2); padding: 6px 0; color: inherit; border-bottom: 1px solid var(--at-color-hairline); }
.fin-card__recent li:last-child .fin-card__row { border-bottom: 0; }
.fin-card__row-main { display: flex; flex-direction: column; min-width: 0; }
.fin-card__row-title { font-size: var(--at-text-body-sm); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fin-card__row-date { font-size: var(--at-text-caption); color: var(--at-color-muted); }
.fin-card__row-amount { font-variant-numeric: tabular-nums; font-size: var(--at-text-body-sm); }
.fin-card__empty { padding: var(--at-space-2) 0; color: var(--at-color-muted); font-size: var(--at-text-body-sm); }
.fin-card__link { display: inline-flex; align-items: center; gap: 2px; font-size: var(--at-text-caption); color: var(--at-color-primary); }
</style>
