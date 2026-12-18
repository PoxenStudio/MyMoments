<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue';
import AppButton from '@/components/base/AppButton.vue';
import {
  financeApi,
  formatYuan,
  parseYuanToCents,
  type CalendarDayResponse,
  type CalendarResponse,
  type FinanceCategory,
  type FinanceMeta,
} from '@/api/finance';
import { useToastStore } from '@/stores/toast';
import { entryLabel, periodLabel, settleLabel, showFinanceError } from './shared';

const props = defineProps<{ meta: FinanceMeta | null; refreshKey: number }>();
const emit = defineEmits<{
  openEntry: [id: number];
  create: [date?: string, presets?: { domain?: 'family' | 'loan' | 'favor'; direction?: string; categoryId?: number | null }];
}>();

const toast = useToastStore();

const CAL_FILTER_KEY = 'finance.calendar.filters.v1';
type DomainKey = 'family' | 'loan' | 'favor';

interface CalFilterState {
  domains: DomainKey[];
  direction: string;
  categoryIds: number[];
  memberId: string;
  memberBy: 'any' | 'creator' | 'beneficiary';
  book: 'all' | 'family' | 'mine';
  minYuan: string;
  maxYuan: string;
  keyword: string;
}

function defaultFilters(): CalFilterState {
  return {
    domains: ['family'], direction: '', categoryIds: [], memberId: '',
    memberBy: 'any', book: 'all', minYuan: '', maxYuan: '', keyword: '',
  };
}

function loadFilters(): CalFilterState {
  try {
    const raw = localStorage.getItem(CAL_FILTER_KEY);
    if (!raw) return defaultFilters();
    const parsed = JSON.parse(raw) as Partial<CalFilterState>;
    const base = defaultFilters();
    return {
      ...base,
      ...parsed,
      domains: Array.isArray(parsed.domains) && parsed.domains.length ? parsed.domains.filter((d) => d === 'family' || d === 'loan' || d === 'favor') : base.domains,
      categoryIds: Array.isArray(parsed.categoryIds) ? parsed.categoryIds.filter((n) => Number.isFinite(n)) : [],
    };
  } catch {
    return defaultFilters();
  }
}

const calMonth = ref((props.meta?.today ?? new Date().toISOString().slice(0, 10)).slice(0, 7));
const calData = ref<CalendarResponse | null>(null);
const calDayData = ref<CalendarDayResponse | null>(null);
const calLoading = ref(false);
const calFilterOpen = ref(false);
const calFilter = reactive<CalFilterState>(loadFilters());
const catPick = ref('');

const calFilterActive = computed(() => {
  const f = calFilter;
  return f.domains.join(',') !== 'family' || f.direction !== '' || f.categoryIds.length > 0
    || f.memberId !== '' || f.book !== 'all' || f.minYuan !== '' || f.maxYuan !== ''
    || f.keyword.trim() !== '';
});

const allCategories = computed<FinanceCategory[]>(() => {
  const flat: FinanceCategory[] = [];
  for (const c of props.meta?.categories ?? []) {
    flat.push(c);
    for (const child of c.children ?? []) flat.push(child);
  }
  return flat;
});

const catNameByID = computed(() => {
  const map = new Map<number, string>();
  for (const c of allCategories.value) map.set(c.id, c.name);
  return map;
});

const directionOptions = computed(() => {
  const set = new Set(calFilter.domains);
  const opts: { key: string; label: string }[] = [];
  if (set.has('family')) opts.push({ key: 'expense', label: '支出' }, { key: 'income', label: '收入' }, { key: 'transfer', label: '内部转账' });
  if (set.has('loan')) opts.push({ key: 'borrow', label: '借' }, { key: 'return', label: '还' });
  if (set.has('favor')) opts.push({ key: 'favor_in', label: '入' }, { key: 'favor_return', label: '还人情' });
  return opts;
});

const calChips = computed(() => {
  const chips: { key: string; label: string }[] = [];
  const domainLabels: Record<string, string> = { family: '家庭', loan: '借还', favor: '人情往来' };
  for (const d of calFilter.domains) chips.push({ key: `domain:${d}`, label: domainLabels[d] ?? d });
  if (calFilter.direction) {
    const opt = directionOptions.value.find((o) => o.key === calFilter.direction);
    chips.push({ key: 'direction', label: opt?.label ?? calFilter.direction });
  }
  for (const id of calFilter.categoryIds) chips.push({ key: `category:${id}`, label: catNameByID.value.get(id) ?? `归类 #${id}` });
  if (calFilter.memberId) {
    const m = (props.meta?.members ?? []).find((x) => String(x.id) === calFilter.memberId);
    const by = calFilter.memberBy === 'creator' ? '记账人' : calFilter.memberBy === 'beneficiary' ? '受益' : '相关';
    chips.push({ key: 'member', label: `${m?.displayName ?? '成员'}（${by}）` });
  }
  if (calFilter.book !== 'all') chips.push({ key: 'book', label: calFilter.book === 'family' ? '家庭账本' : '我的账本' });
  if (calFilter.minYuan || calFilter.maxYuan) chips.push({ key: 'amount', label: `金额 ${calFilter.minYuan || '0'}–${calFilter.maxYuan || '不限'} 元` });
  if (calFilter.keyword.trim()) chips.push({ key: 'keyword', label: `关键字：${calFilter.keyword.trim()}` });
  return chips;
});

const calEmptyAfterFilter = computed(() => {
  if (!calFilterActive.value || !calData.value) return false;
  return (calData.value.days ?? []).every((d) => d.expenseCents === 0 && d.incomeCents === 0)
    && (calData.value.exchanges ?? []).length === 0;
});

const calExchangeByDate = computed(() => {
  const map = new Map<string, { count: number; amountCents: number; loanCount: number; favorCount: number }>();
  for (const e of calData.value?.exchanges ?? []) {
    const item = map.get(e.entryDate) ?? { count: 0, amountCents: 0, loanCount: 0, favorCount: 0 };
    item.count += 1;
    item.amountCents += e.amountCents;
    if (e.domain === 'loan') item.loanCount += 1;
    else item.favorCount += 1;
    map.set(e.entryDate, item);
  }
  return map;
});

const calGrid = computed(() => {
  if (!calData.value) return [];
  const [y, m] = calData.value.month.split('-').map(Number);
  const first = new Date(y, m - 1, 1);
  const startOffset = first.getDay();
  const dayMap = new Map(calData.value.days.map((d) => [d.date, d]));
  const cells: { date: string; day: number; inMonth: boolean; expenseCents: number; incomeCents: number; count: number; savings: string[]; exchanges: { count: number; amountCents: number; loanCount: number; favorCount: number } | null }[] = [];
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
      exchanges: calExchangeByDate.value.get(date) ?? null,
    });
    if (i >= 34 && d.getMonth() !== m - 1) break;
  }
  return cells;
});

function exchangeSummaryLabel(info: { count: number; amountCents: number; loanCount: number; favorCount: number }): string {
  const parts: string[] = [];
  if (info.loanCount > 0) parts.push(`借还 ${info.loanCount} 笔`);
  if (info.favorCount > 0) parts.push(`人情往来 ${info.favorCount} 笔`);
  return `${parts.join('、')}，合计 ${formatYuan(info.amountCents)}`;
}

function calQuery(): Record<string, string | number | undefined> {
  const domains = calFilter.domains.length ? calFilter.domains : ['family'];
  const q: Record<string, string | number | undefined> = {
    month: calMonth.value,
    domain: domains.length >= 3 ? 'all' : domains.join(','),
    direction: calFilter.direction || undefined,
    categoryIds: calFilter.categoryIds.length ? calFilter.categoryIds.join(',') : undefined,
    memberId: calFilter.memberId || undefined,
    memberBy: calFilter.memberId ? calFilter.memberBy : undefined,
    book: calFilter.book === 'all' ? undefined : calFilter.book,
    minAmountCents: calFilter.minYuan ? parseYuanToCents(calFilter.minYuan) || undefined : undefined,
    maxAmountCents: calFilter.maxYuan ? parseYuanToCents(calFilter.maxYuan) || undefined : undefined,
    keyword: calFilter.keyword.trim() || undefined,
  };
  if (domains.includes('loan') || domains.includes('favor')) q.includeExchanges = 1;
  return q;
}

function persistFilters(): void {
  try {
    localStorage.setItem(CAL_FILTER_KEY, JSON.stringify(calFilter));
  } catch {
    // 本地存储不可用时忽略，仅影响下次进入的默认值
  }
}

async function loadCalendar(): Promise<void> {
  calLoading.value = true;
  try {
    calData.value = await financeApi.calendar(calQuery());
    calDayData.value = null;
  } catch (err) {
    showFinanceError(toast, err, '日历加载失败');
  } finally {
    calLoading.value = false;
  }
}

function applyFilters(): void {
  persistFilters();
  void loadCalendar();
}

function toggleDomain(key: DomainKey): void {
  const idx = calFilter.domains.indexOf(key);
  if (idx >= 0) {
    if (calFilter.domains.length === 1) {
      toast.push('至少保留一个记账类别', 'neutral');
      return;
    }
    calFilter.domains.splice(idx, 1);
  } else {
    calFilter.domains.push(key);
  }
  if (calFilter.direction && !directionOptions.value.some((o) => o.key === calFilter.direction)) calFilter.direction = '';
  if (!calFilter.domains.includes('family')) {
    calFilter.categoryIds = [];
    catPick.value = '';
  }
  applyFilters();
}

function addCategory(): void {
  const id = Number(catPick.value);
  if (!id || calFilter.categoryIds.includes(id)) return;
  calFilter.categoryIds.push(id);
  catPick.value = '';
  applyFilters();
}

function removeChip(key: string): void {
  if (key.startsWith('domain:')) {
    toggleDomain(key.slice(7) as DomainKey);
    return;
  }
  if (key.startsWith('category:')) {
    calFilter.categoryIds = calFilter.categoryIds.filter((id) => `category:${id}` !== key);
  } else if (key === 'direction') {
    calFilter.direction = '';
  } else if (key === 'member') {
    calFilter.memberId = '';
  } else if (key === 'book') {
    calFilter.book = 'all';
  } else if (key === 'amount') {
    calFilter.minYuan = '';
    calFilter.maxYuan = '';
  } else if (key === 'keyword') {
    calFilter.keyword = '';
  }
  applyFilters();
}

function clearFilters(): void {
  Object.assign(calFilter, defaultFilters());
  catPick.value = '';
  applyFilters();
}

async function openCalDay(date: string): Promise<void> {
  try {
    calDayData.value = await financeApi.calendarDay({ ...calQuery(), date });
  } catch (err) {
    showFinanceError(toast, err, '当日明细加载失败');
  }
}

function createFromFilter(date: string): void {
  const domains = calFilter.domains;
  const singleDomain = domains.length === 1 ? domains[0] : undefined;
  const presets: { domain?: 'family' | 'loan' | 'favor'; direction?: string; categoryId?: number | null } = {};
  if (singleDomain) {
    presets.domain = singleDomain;
    const validDirections = singleDomain === 'loan'
      ? ['borrow', 'return']
      : singleDomain === 'favor'
        ? ['favor_in', 'favor_return']
        : ['expense', 'income', 'transfer'];
    if (calFilter.direction && validDirections.includes(calFilter.direction)) presets.direction = calFilter.direction;
    if (singleDomain === 'family' && calFilter.categoryIds.length === 1) presets.categoryId = calFilter.categoryIds[0];
  }
  emit('create', date, presets);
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
        <span v-if="calFilterActive" class="fin-tag fin-tag--soft">筛选中</span>
      </div>
      <span class="fin-hint">{{ calData?.rangeLabel }}</span>
      <AppButton variant="outline" size="sm" type="button" :aria-expanded="calFilterOpen" @click="calFilterOpen = !calFilterOpen">
        筛选
      </AppButton>
    </div>

    <div v-if="calFilterOpen" class="fin-cal-filters">
      <div class="fin-cal-filters__row">
        <span class="fin-sub__title">记账类别</span>
        <div class="fin-form__chips">
          <button
            v-for="d in (['family', 'loan', 'favor'] as const)"
            :key="d"
            type="button"
            class="fin-form__chip"
            :class="{ 'is-active': calFilter.domains.includes(d) }"
            :aria-pressed="calFilter.domains.includes(d)"
            @click="toggleDomain(d)"
          >
            {{ d === 'family' ? '家庭' : d === 'loan' ? '借还' : '人情往来' }}
          </button>
        </div>
      </div>
      <div class="fin-filters">
        <select v-model="calFilter.direction" aria-label="资金方向" @change="applyFilters">
          <option value="">全部方向</option>
          <option v-for="o in directionOptions" :key="o.key" :value="o.key">{{ o.label }}</option>
        </select>
        <select v-model="calFilter.book" aria-label="账本" @change="applyFilters">
          <option value="all">全部可见账本</option>
          <option value="family">家庭账本</option>
          <option value="mine">我的账本</option>
        </select>
        <span class="fin-cal-filters__pair">
          <input v-model="calFilter.minYuan" inputmode="decimal" aria-label="最小金额（元）" placeholder="最小金额" />
          <span>–</span>
          <input v-model="calFilter.maxYuan" inputmode="decimal" aria-label="最大金额（元）" placeholder="最大金额" />
        </span>
      </div>
      <div v-if="calFilter.domains.includes('family')" class="fin-filters">
        <select v-model="catPick" aria-label="选择归类" @change="addCategory">
          <option value="">选择归类（可多选）</option>
          <option v-for="c in allCategories" :key="c.id" :value="String(c.id)">{{ c.parentId ? '· ' + c.name : c.name }}</option>
        </select>
        <select v-model="calFilter.memberId" aria-label="成员" @change="applyFilters">
          <option value="">全部成员</option>
          <option v-for="m in meta?.members ?? []" :key="m.id" :value="String(m.id)">{{ m.displayName }}</option>
        </select>
        <select v-if="calFilter.memberId" v-model="calFilter.memberBy" aria-label="成员口径" @change="applyFilters">
          <option value="any">相关成员</option>
          <option value="creator">记账人</option>
          <option value="beneficiary">受益成员</option>
        </select>
        <input v-model="calFilter.keyword" type="search" aria-label="关键字" placeholder="关键字（备注/商家）" @change="applyFilters" />
      </div>
      <div class="fin-cal-filters__actions">
        <AppButton variant="ghost" size="sm" type="button" @click="clearFilters">清除全部筛选</AppButton>
        <AppButton size="sm" type="button" @click="calFilterOpen = false; applyFilters()">应用</AppButton>
      </div>
    </div>

    <div v-if="calChips.length" class="fin-chips">
      条件：
      <button v-for="chip in calChips" :key="chip.key" type="button" class="fin-chip" @click="removeChip(chip.key)">
        {{ chip.label }} ×
      </button>
      <button type="button" class="fin-link-btn" @click="clearFilters">清除全部</button>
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
        <small v-if="calFilterActive" class="fin-hint">预算按全部家庭支出计算，不受筛选影响</small>
      </div>
    </div>
    <p v-if="calLoading" class="fin-hint">正在加载日历…</p>
    <p v-if="calEmptyAfterFilter" class="fin-empty-line">
      没有符合筛选条件的账目。
      <button type="button" class="fin-link-btn" @click="clearFilters">清除全部筛选</button>
    </p>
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
        <span
          v-if="cell.exchanges"
          class="fin-cal-exch"
          role="img"
          :aria-label="'往来：' + exchangeSummaryLabel(cell.exchanges)"
          :title="exchangeSummaryLabel(cell.exchanges)"
        >
          <span class="fin-cal-exch-dot" aria-hidden="true" />
          <span class="fin-cal-exch-val">{{ formatYuan(cell.exchanges.amountCents) }}</span>
        </span>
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
      <p v-if="!calDayData.entries.length && !(calDayData.exchanges?.length)" class="fin-empty-line">{{ calFilterActive ? '当天没有符合筛选条件的账目。' : '当天没有家庭账目。' }}</p>
      <div v-for="s in calDayData.savings" :key="s.periodKey" class="fin-hint">存钱：{{ s.goalName }} {{ s.periodKey }}（{{ periodLabel[s.status] ?? s.status }}，已存 {{ formatYuan(s.savedCents) }} / {{ formatYuan(s.targetCents) }}）</div>
      <div v-if="calDayData.exchanges?.length" class="fin-list">
        <div v-for="e in calDayData.exchanges" :key="e.id" class="fin-row fin-row--static">
          <span class="fin-row__main">
            <span class="fin-row__title">{{ e.objectName }} · {{ e.domain === 'loan' ? '借还' : '人情往来' }} · {{ settleLabel(e) }}</span>
            <span class="fin-row__meta">{{ e.favorReason || e.note || '' }}</span>
          </span>
          <span class="fin-row__amount fin-row__amount--exch">
            <span class="fin-cal-exch-dot" aria-hidden="true" />
            <span class="fin-cal-exch-val">{{ formatYuan(e.amountCents) }}</span>
          </span>
        </div>
      </div>
      <AppButton size="sm" type="button" @click="createFromFilter(calDayData.date)">在这天记一笔</AppButton>
    </div>
  </div>
</template>
