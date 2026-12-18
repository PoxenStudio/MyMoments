<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { RouterLink } from 'vue-router';
import type { FinanceCategory, FinanceEntry } from '@/api/finance';
import { financeApi, formatYuan } from '@/api/finance';
import AppEmptyState from '@/components/base/AppEmptyState.vue';
import AppIcon from '@/components/base/AppIcon.vue';
import { useAuthStore } from '@/stores/auth';

const auth = useAuthStore();
const quickCategories = ref<FinanceCategory[]>([]);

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

function recentIds(): number[] {
  try {
    const parsed = JSON.parse(localStorage.getItem(`finance.recentCategoryIds.${auth.user?.id ?? 0}`) || '[]') as unknown[];
    return Array.isArray(parsed) ? parsed.filter((v): v is number => typeof v === 'number' && Number.isInteger(v) && v > 0) : [];
  } catch {
    return [];
  }
}

onMounted(async () => {
  try {
    const meta = await financeApi.meta();
    const familyCats: FinanceCategory[] = [];
    for (const c of meta.categories ?? []) {
      if (c.isDisabled) continue;
      if (c.appliesTo === 'expense' || c.appliesTo === 'income') familyCats.push(c);
      for (const child of c.children ?? []) {
        if (!child.isDisabled && (child.appliesTo === 'expense' || child.appliesTo === 'income')) familyCats.push(child);
      }
    }
    const byId = new Map(familyCats.map((c) => [c.id, c]));
    const ids: number[] = [];
    for (const id of [...recentIds(), ...(meta.pinnedCategoryIds ?? [])]) {
      if (byId.has(id) && !ids.includes(id)) ids.push(id);
    }
    quickCategories.value = ids.slice(0, 6).map((id) => byId.get(id) as FinanceCategory);
  } catch {
    quickCategories.value = [];
  }
});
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
      <div class="fin-card__bar" role="progressbar" aria-label="家庭预算使用进度" :aria-valuenow="budget.usedPercent ?? 0" :aria-valuetext="`已用 ${budget.usedPercent ?? 0}%`" aria-valuemin="0" aria-valuemax="100">
        <span class="fin-card__bar-fill" :class="{ 'is-over': budget.overspent }" :style="{ width: `${Math.min(100, budget.usedPercent ?? 0)}%` }" />
      </div>
      <div class="fin-card__budget-foot">
        <span>已花 {{ formatYuan(budget.totalSpentCents ?? 0) }} / {{ formatYuan(budget.totalBudgetCents ?? 0) }}</span>
        <span v-if="(budget.remainingCents ?? 0) >= 0">剩余 {{ formatYuan(budget.remainingCents ?? 0) }}</span>
        <span v-else class="is-over">超支 {{ formatYuan(-(budget.remainingCents ?? 0)) }}</span>
      </div>
    </div>
    <div v-if="quickCategories.length" class="fin-card__quick">
      <span class="fin-card__quick-title">快速记一笔</span>
      <div class="fin-card__quick-list" role="group" aria-label="常用归类快捷记账">
        <RouterLink
          v-for="c in quickCategories"
          :key="c.id"
          :to="{ name: 'finance', query: { new: '1', categoryId: String(c.id) } }"
          class="fin-card__quick-chip"
        >
          {{ c.name }}
        </RouterLink>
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
.fin-card__stat { display: flex; flex-direction: column; gap: var(--at-space-1); }
.fin-card__label { font-size: var(--at-text-caption); color: var(--at-color-muted); }
.fin-card__value { font-size: var(--at-text-title-sm); font-variant-numeric: tabular-nums; }
.fin-card__budget { display: flex; flex-direction: column; gap: var(--at-space-1); padding: var(--at-space-2); border-radius: var(--at-radius-md); background: var(--at-bg-canvas-soft); }
.fin-card__budget-head, .fin-card__budget-foot { display: flex; justify-content: space-between; font-size: var(--at-text-caption); color: var(--at-color-muted); }
.fin-card__bar { height: 6px; border-radius: var(--at-radius-pill); background: var(--at-color-hairline); overflow: hidden; }
.fin-card__bar-fill { display: block; height: 100%; border-radius: var(--at-radius-pill); background: var(--at-color-primary); }
.fin-card__bar-fill.is-over, .is-over { color: var(--at-color-danger); }
.fin-card__bar-fill.is-over { background: var(--at-color-danger); }
.fin-card__quick { display: flex; flex-direction: column; gap: var(--at-space-1); }
.fin-card__quick-title { font-size: var(--at-text-caption); color: var(--at-color-muted); }
.fin-card__quick-list { display: flex; flex-wrap: wrap; gap: var(--at-space-2); }
.fin-card__quick-chip { display: inline-flex; align-items: center; min-height: var(--at-touch-min); padding: 0 var(--at-space-3); border-radius: var(--at-radius-pill); border: 1px solid var(--at-color-hairline); background: var(--at-bg-surface); color: inherit; font-size: var(--at-text-body-sm); text-decoration: none; }
.fin-card__quick-chip:hover { border-color: var(--at-color-primary); color: var(--at-color-primary); }
.fin-card__quick-chip:focus-visible { outline: 2px solid var(--at-color-ink); outline-offset: 2px; }
.fin-card__recent { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; }
.fin-card__row { display: flex; justify-content: space-between; align-items: center; gap: var(--at-space-2); min-height: var(--at-touch-min); padding: var(--at-space-2) 0; color: inherit; border-bottom: 1px solid var(--at-color-hairline); }
.fin-card__recent li:last-child .fin-card__row { border-bottom: 0; }
.fin-card__row-main { display: flex; flex-direction: column; min-width: 0; }
.fin-card__row-title { font-size: var(--at-text-body-sm); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fin-card__row-date { font-size: var(--at-text-caption); color: var(--at-color-muted); }
.fin-card__row-amount { font-variant-numeric: tabular-nums; font-size: var(--at-text-body-sm); }
.fin-card__empty { display: inline-flex; align-items: center; min-height: var(--at-touch-min); padding: var(--at-space-2) 0; color: var(--at-color-muted); font-size: var(--at-text-body-sm); }
.fin-card__link { display: inline-flex; align-items: center; gap: var(--at-space-1); min-height: var(--at-touch-min); font-size: var(--at-text-caption); color: var(--at-color-primary); }
</style>
