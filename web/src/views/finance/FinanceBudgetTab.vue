<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue';
import AppButton from '@/components/base/AppButton.vue';
import {
  financeApi,
  formatYuan,
  parseYuanToCents,
  type BudgetMonth,
  type BudgetSettings,
  type FinanceMeta,
} from '@/api/finance';
import { useToastStore } from '@/stores/toast';
import { showFinanceError } from './shared';

const props = defineProps<{ meta: FinanceMeta | null; refreshKey: number }>();

const toast = useToastStore();

const budgetYear = ref(new Date().getFullYear());
const budgetMonths = ref<BudgetMonth[]>([]);
const budgetCanManage = ref(false);
const budgetSettings = ref<BudgetSettings | null>(null);
const budgetEdit = reactive({ baseText: '', festivalEdits: {} as Record<string, string>, scope: 'month' as 'month' | 'month_and_future' });
const selectedBudgetMonth = ref<number | null>(null);
const settingsOpen = ref(false);
const settingsEdit = reactive({
  baseText: '',
  enabled: true,
  remindersEnabled: true,
  favorInStats: false,
  excluded: [] as number[],
  festivals: {} as Record<string, { enabled: boolean; amountText: string }>,
});

const flatExpenseCategories = computed(() => {
  const out: { id: number; label: string }[] = [];
  for (const c of props.meta?.categories ?? []) {
    if (c.appliesTo !== 'expense') continue;
    out.push({ id: c.id, label: c.name });
    for (const child of c.children ?? []) out.push({ id: child.id, label: `${c.name} / ${child.name}` });
  }
  return out;
});

async function loadBudget(): Promise<void> {
  try {
    const [yearRes, settings] = await Promise.all([financeApi.budgetYear(budgetYear.value), financeApi.budgetSettings()]);
    budgetMonths.value = yearRes.months;
    budgetCanManage.value = yearRes.canManage;
    budgetSettings.value = settings;
    if (budgetSettings.value) {
      settingsEdit.baseText = (budgetSettings.value.baseBudgetCents / 100).toFixed(2);
      settingsEdit.enabled = budgetSettings.value.enabled;
      settingsEdit.remindersEnabled = budgetSettings.value.remindersEnabled;
      settingsEdit.favorInStats = budgetSettings.value.favorInStats;
      settingsEdit.excluded = [...budgetSettings.value.excludedCategoryIds];
      settingsEdit.festivals = Object.fromEntries(budgetSettings.value.festivals.map((f) => [f.festivalKey, { enabled: f.enabled, amountText: (f.defaultAmountCents / 100).toFixed(2) }]));
    }
    if (selectedBudgetMonth.value) pickBudgetMonth(selectedBudgetMonth.value);
  } catch (err) {
    showFinanceError(toast, err, '预算加载失败');
  }
}

function pickBudgetMonth(month: number): void {
  const bm = budgetMonths.value.find((m) => m.month === month);
  if (!bm) return;
  selectedBudgetMonth.value = month;
  budgetEdit.baseText = (bm.baseCents / 100).toFixed(2);
  budgetEdit.festivalEdits = Object.fromEntries(bm.festivals.map((f) => [f.festivalKey, (f.amountCents / 100).toFixed(2)]));
  budgetEdit.scope = 'month';
}

async function saveBudgetMonth(): Promise<void> {
  if (!selectedBudgetMonth.value) return;
  const baseCents = parseYuanToCents(budgetEdit.baseText || '0');
  if (!Number.isFinite(baseCents) || baseCents < 0) {
    toast.push('请输入正确的预算金额', 'danger');
    return;
  }
  const festivals = Object.entries(budgetEdit.festivalEdits).map(([key, text]) => ({ key, amountCents: Math.max(0, parseYuanToCents(text || '0') || 0) }));
  try {
    await financeApi.updateBudgetMonth(budgetYear.value, selectedBudgetMonth.value, { baseCents, festivals, scope: budgetEdit.scope });
    toast.push('预算已保存', 'success');
    await loadBudget();
  } catch (err) {
    showFinanceError(toast, err, '预算保存失败');
  }
}

async function copyPreviousMonth(): Promise<void> {
  if (!selectedBudgetMonth.value) return;
  try {
    await financeApi.updateBudgetMonth(budgetYear.value, selectedBudgetMonth.value, { copyPrevious: true, scope: budgetEdit.scope });
    toast.push('已复制上月预算', 'success');
    await loadBudget();
    pickBudgetMonth(selectedBudgetMonth.value);
  } catch (err) {
    showFinanceError(toast, err, '复制失败');
  }
}

async function saveBudgetSettings(): Promise<void> {
  const baseCents = parseYuanToCents(settingsEdit.baseText || '0');
  if (!Number.isFinite(baseCents) || baseCents < 0) {
    toast.push('请输入正确的基础预算金额', 'danger');
    return;
  }
  const festivals = Object.entries(settingsEdit.festivals).map(([key, v]) => ({
    key, enabled: v.enabled, defaultAmountCents: Math.max(0, parseYuanToCents(v.amountText || '0') || 0),
  }));
  try {
    await financeApi.saveBudgetSettings({
      baseBudgetCents: baseCents, enabled: settingsEdit.enabled, remindersEnabled: settingsEdit.remindersEnabled,
      favorInStats: settingsEdit.favorInStats, excludedCategoryIds: settingsEdit.excluded, festivals,
    });
    toast.push('预算设置已保存（仅影响当前及未来月份）', 'success');
    await loadBudget();
  } catch (err) {
    showFinanceError(toast, err, '设置保存失败');
  }
}

onMounted(() => {
  void loadBudget();
});

watch(() => props.refreshKey, () => {
  void loadBudget();
});
</script>

<template>
  <div class="finance__panel">
    <div class="fin-filters">
      <div class="fin-year-nav">
        <AppButton variant="ghost" size="sm" type="button" @click="(budgetYear -= 1); loadBudget()">‹</AppButton>
        <strong>{{ budgetYear }} 年</strong>
        <AppButton variant="ghost" size="sm" type="button" @click="(budgetYear += 1); loadBudget()">›</AppButton>
      </div>
      <AppButton v-if="meta?.canManageBudget" variant="outline" size="sm" type="button" @click="settingsOpen = !settingsOpen">{{ settingsOpen ? '收起设置' : '预算设置' }}</AppButton>
    </div>

    <section v-if="settingsOpen && meta?.canManageBudget" class="fin-card">
      <h3>预算设置（影响当前及未来月份）</h3>
      <div class="fin-form-row">
        <label class="fin-field"><span>基础月预算（元）</span><input v-model="settingsEdit.baseText" inputmode="decimal" /></label>
        <label class="fin-check"><input v-model="settingsEdit.enabled" type="checkbox" /> 启用家庭预算</label>
        <label class="fin-check"><input v-model="settingsEdit.remindersEnabled" type="checkbox" /> 开启预算提醒</label>
        <label class="fin-check"><input v-model="settingsEdit.favorInStats" type="checkbox" /> 人情往来计入收支</label>
      </div>
      <div class="fin-sub">
        <span class="fin-sub__title">节日默认预算</span>
        <div v-for="f in budgetSettings?.festivals ?? []" :key="f.festivalKey" class="fin-fest-row">
          <label class="fin-check"><input v-model="settingsEdit.festivals[f.festivalKey].enabled" type="checkbox" /> {{ f.name }}</label>
          <input v-model="settingsEdit.festivals[f.festivalKey].amountText" inputmode="decimal" :aria-label="f.name + ' 默认金额'" />
        </div>
      </div>
      <div class="fin-sub">
        <span class="fin-sub__title">不计入预算的归类</span>
        <div class="fin-exclude">
          <label v-for="c in flatExpenseCategories" :key="c.id" class="fin-check">
            <input v-model="settingsEdit.excluded" type="checkbox" :value="c.id" /> {{ c.label }}
          </label>
        </div>
      </div>
      <AppButton type="button" @click="saveBudgetSettings">保存设置</AppButton>
    </section>

    <div class="fin-months">
      <button
        v-for="m in budgetMonths"
        :key="m.month"
        type="button"
        class="fin-month"
        :class="{ 'is-selected': selectedBudgetMonth === m.month, 'is-past': m.isPast }"
        :aria-pressed="selectedBudgetMonth === m.month"
        @click="pickBudgetMonth(m.month)"
      >
        <span class="fin-month__head">{{ m.month }} 月</span>
        <strong>{{ formatYuan(m.totalSpentCents) }}</strong>
        <small>/ {{ formatYuan(m.totalBudgetCents) }}</small>
        <div class="fin-bar">
          <span class="fin-bar__fill" :class="{ 'is-over': m.totalSpentCents > m.totalBudgetCents }" :style="{ width: m.totalBudgetCents > 0 ? Math.min(100, Math.round((m.totalSpentCents / m.totalBudgetCents) * 100)) + '%' : '0%' }" />
        </div>
      </button>
    </div>

    <section v-if="selectedBudgetMonth" class="fin-card">
      <h3>{{ budgetYear }} 年 {{ selectedBudgetMonth }} 月预算</h3>
      <template v-for="bm in budgetMonths.filter((x) => x.month === selectedBudgetMonth)" :key="bm.month">
        <p class="fin-hint">
          基础 {{ formatYuan(bm.baseCents) }}（已花 {{ formatYuan(bm.baseSpentCents) }}） · 节日 {{ formatYuan(bm.festivalBudgetCents) }}（已花 {{ formatYuan(bm.festivalSpentCents) }}） · 合计已花 {{ formatYuan(bm.totalSpentCents) }} / {{ formatYuan(bm.totalBudgetCents) }}
          <span v-if="bm.ignoredFestivalMarks > 0"> · 有 {{ bm.ignoredFestivalMarks }} 笔标记节日未启用已计入基础</span>
        </p>
        <div v-if="budgetCanManage">
          <p v-if="bm.isPast" class="fin-warn">已过去的月份不可修改。</p>
          <template v-else>
            <div class="fin-form-row">
              <label class="fin-field"><span>基础预算（元）</span><input v-model="budgetEdit.baseText" inputmode="decimal" /></label>
              <label class="fin-field">
                <span>生效范围</span>
                <select v-model="budgetEdit.scope">
                  <option value="month">仅本月</option>
                  <option value="month_and_future">本月及之后</option>
                </select>
              </label>
            </div>
            <div v-for="f in bm.festivals" :key="f.festivalKey" class="fin-fest-row">
              <span>{{ f.name }}（已花 {{ formatYuan(f.spentCents) }}）</span>
              <input v-model="budgetEdit.festivalEdits[f.festivalKey]" inputmode="decimal" :aria-label="f.name + ' 预算金额'" />
            </div>
            <div class="fin-actions">
              <AppButton variant="outline" type="button" @click="copyPreviousMonth">复制上月</AppButton>
              <AppButton type="button" @click="saveBudgetMonth">保存本月</AppButton>
            </div>
          </template>
        </div>
        <div v-else class="fin-hint">只有管理员或财务查看者可以调整预算。</div>
      </template>
    </section>
  </div>
</template>
