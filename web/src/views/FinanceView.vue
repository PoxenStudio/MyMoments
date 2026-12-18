<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue';
import { useRoute } from 'vue-router';
import AppButton from '@/components/base/AppButton.vue';
import AppDialog from '@/components/base/AppDialog.vue';
import AppIcon from '@/components/base/AppIcon.vue';
import AppTabs, { type TabItem } from '@/components/base/AppTabs.vue';
import AppEmptyState from '@/components/base/AppEmptyState.vue';
import FinanceEntryDialog from '@/components/business/FinanceEntryDialog.vue';
import { ApiError } from '@/api/client';
import {
  financeApi,
  formatYuan,
  parseYuanToCents,
  type BudgetMonth,
  type BudgetSettings,
  type CalendarDayResponse,
  type CalendarResponse,
  type FinanceEntry,
  type FinanceMeta,
  type FinanceRecord,
  type FinanceTag,
  type PartySummary,
  type RecurringTemplate,
  type SavingsGoal,
  type SavingsPeriod,
} from '@/api/finance';
import { useAuthStore } from '@/stores/auth';
import { useToastStore } from '@/stores/toast';

const route = useRoute();
const auth = useAuthStore();
const toast = useToastStore();

const tab = ref('ledger');
const meta = ref<FinanceMeta | null>(null);
const goals = ref<SavingsGoal[]>([]);
const loading = ref(false);

const tabs = computed<TabItem[]>(() => [
  { key: 'ledger', label: '明细' },
  { key: 'calendar', label: '日历' },
  { key: 'stats', label: '统计' },
  { key: 'budget', label: '预算' },
  { key: 'recurring', label: '周期' },
  { key: 'savings', label: '存钱' },
  { key: 'exchanges', label: '往来' },
  { key: 'records', label: '档案' },
]);

const entryDialogOpen = ref(false);
const editingEntry = ref<FinanceEntry | null>(null);
const presetDate = ref('');

function showError(err: unknown, fallback = '操作失败，请稍后重试'): void {
  if (err instanceof ApiError) {
    toast.push(err.message, 'danger');
  } else {
    toast.push(fallback, 'danger');
  }
}

async function loadMeta(): Promise<void> {
  try {
    meta.value = await financeApi.meta();
  } catch (err) {
    showError(err, '记账数据加载失败');
  }
}

async function loadGoals(): Promise<void> {
  try {
    const res = await financeApi.savingsGoals();
    goals.value = res.items;
  } catch {
    goals.value = [];
  }
}

function openCreate(date?: string): void {
  editingEntry.value = null;
  presetDate.value = date ?? meta.value?.today ?? '';
  entryDialogOpen.value = true;
}

function openEdit(entry: FinanceEntry): void {
  editingEntry.value = entry;
  entryDialogOpen.value = true;
}

async function onEntrySaved(): Promise<void> {
  await Promise.all([loadMeta(), loadGoals(), refreshCurrentTab()]);
}

async function refreshCurrentTab(): Promise<void> {
  if (tab.value === 'ledger') await loadEntries(true);
  else if (tab.value === 'calendar') await loadCalendar();
  else if (tab.value === 'stats') await loadStats();
  else if (tab.value === 'budget') await loadBudget();
  else if (tab.value === 'recurring') await loadTemplates();
  else if (tab.value === 'savings') await loadGoals();
  else if (tab.value === 'exchanges') await loadExchanges();
  else if (tab.value === 'records') await loadRecords();
}

// ---------------- 明细 ----------------
const filters = reactive({ book: 'all', domain: 'family', direction: '', from: '', to: '', keyword: '', memberId: '', tag: '', festival: '' });
const entries = ref<FinanceEntry[]>([]);
const nextCursor = ref('');
const entriesLoading = ref(false);

const ledgerQuery = computed<Record<string, string | number | undefined>>(() => ({
  book: filters.book || undefined,
  domain: filters.domain || 'family',
  direction: filters.direction || undefined,
  from: filters.from || undefined,
  to: filters.to || undefined,
  keyword: filters.keyword.trim() || undefined,
  memberId: filters.memberId || undefined,
  tag: filters.tag || undefined,
  festival: filters.festival || undefined,
}));

async function loadEntries(reset = true): Promise<void> {
  if (entriesLoading.value) return;
  entriesLoading.value = true;
  try {
    const res = await financeApi.entries({ ...ledgerQuery.value, cursor: reset ? undefined : nextCursor.value, limit: 30 });
    entries.value = reset ? res.items : [...entries.value, ...res.items];
    nextCursor.value = res.nextCursor;
  } catch (err) {
    showError(err, '账目加载失败');
  } finally {
    entriesLoading.value = false;
  }
}

function entryLabel(e: FinanceEntry): string {
  if (e.parentCategoryName) return `${e.parentCategoryName}/${e.categoryName}`;
  return e.categoryName || e.objectName || e.favorReason || '账目';
}

function settleLabel(e: FinanceEntry): string {
  if (e.exchangeState) {
    return e.exchangeState === 'settled' ? '已勾清' : e.exchangeState === 'partial' ? '部分勾清' : '未勾清';
  }
  if (e.settleState === 'settled') return '已结清';
  if (e.settleState === 'partial') return `部分结清 ${e.todoSettledCount ?? 0}/${e.todoTotalCount ?? 0}`;
  if (e.settleState === 'unsettled') return '待结清';
  return '';
}

const ledgerFish = computed<FinanceTag[]>(() => meta.value?.tags ?? []);

// 详情
const detailOpen = ref(false);
const detail = ref<Awaited<ReturnType<typeof financeApi.entry>> | null>(null);
const uploadBusy = ref(false);

async function openEntry(id: number): Promise<void> {
  try {
    const res = await financeApi.entry(id);
    detail.value = res;
    detailOpen.value = true;
    if (route.query.open !== String(id)) {
      // 保持地址栏可分享但不强制刷新
    }
  } catch (err) {
    showError(err, '账目详情加载失败');
  }
}

async function refreshDetail(): Promise<void> {
  if (!detail.value) return;
  try {
    detail.value = await financeApi.entry(detail.value.entry.id);
  } catch {
    detailOpen.value = false;
  }
}

async function deleteEntry(): Promise<void> {
  if (!detail.value) return;
  const e = detail.value.entry;
  if (!window.confirm('确定删除这笔账目吗？关联的未完成待办会同步取消，删除操作会记入审计。')) return;
  let reason = '';
  if (detail.value.viewingOtherPersonal || e.bookType === 'personal' && e.ownerUserId !== auth.user?.id) {
    reason = window.prompt('删除他人个人账目必须填写原因：') ?? '';
    if (!reason.trim()) return;
  }
  try {
    await financeApi.deleteEntry(e.id, reason ? { reasonText: reason.trim() } : undefined);
    toast.push('账目已删除', 'success');
    detailOpen.value = false;
    await onEntrySaved();
  } catch (err) {
    showError(err, '删除失败');
  }
}

async function manualSettle(settle: boolean): Promise<void> {
  if (!detail.value) return;
  try {
    const res = settle ? await financeApi.manualSettle(detail.value.entry.id) : await financeApi.cancelManualSettle(detail.value.entry.id);
    detail.value = { ...detail.value, entry: res.entry };
    toast.push(settle ? '已标记为结清' : '已撤销手动结清', 'success');
  } catch (err) {
    showError(err);
  }
}

async function retryTodo(): Promise<void> {
  if (!detail.value) return;
  const linked = new Set((detail.value.entry.todoLinks ?? []).map((l) => l.memberUserId));
  const missing = (meta.value?.members ?? []).filter((m) => m.status === 'active' && m.id !== auth.user?.id && !linked.has(m.id)).slice(0, 3 - linked.size).map((m) => m.id);
  if (missing.length === 0) {
    toast.push('没有可补建的家人待办', 'neutral');
    return;
  }
  try {
    const res = await financeApi.retryTodo(detail.value.entry.id, { todoMembers: missing });
    detail.value = { ...detail.value, entry: res.entry };
    toast.push(res.failures.length ? '部分待办创建失败，请稍后重试' : '已重新生成待办', res.failures.length ? 'neutral' : 'success');
  } catch (err) {
    showError(err);
  }
}

async function deleteTodoLink(linkId: number): Promise<void> {
  if (!window.confirm('解除关联后待办保留但不再反映结清状态，确定解除？')) return;
  try {
    await financeApi.deleteTodoLink(linkId);
    await refreshDetail();
    toast.push('已解除关联', 'success');
  } catch (err) {
    showError(err);
  }
}

async function onUpload(event: Event): Promise<void> {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  if (!file || !detail.value) return;
  if (file.size > 10 * 1024 * 1024) {
    toast.push('单张图片不能超过 10 MiB', 'danger');
    input.value = '';
    return;
  }
  uploadBusy.value = true;
  try {
    await financeApi.uploadAttachment(detail.value.entry.id, file);
    await refreshDetail();
    toast.push('图片已上传', 'success');
  } catch (err) {
    showError(err, '图片上传失败');
  } finally {
    uploadBusy.value = false;
    input.value = '';
  }
}

async function removeAttachment(id: number): Promise<void> {
  if (!window.confirm('确定删除这张图片？')) return;
  try {
    await financeApi.deleteAttachment(id);
    await refreshDetail();
  } catch (err) {
    showError(err);
  }
}

function goSettleFromDetail(): void {
  if (!detail.value?.entry.objectType || !detail.value.entry.objectId) return;
  exFilters.objectType = detail.value.entry.objectType;
  exFilters.objectId = detail.value.entry.objectId;
  exFilters.domain = detail.value.entry.domain;
  detailOpen.value = false;
  tab.value = 'exchanges';
}

// ---------------- 日历 ----------------
const calMonth = ref((meta.value?.today ?? new Date().toISOString().slice(0, 10)).slice(0, 7));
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
    showError(err, '日历加载失败');
  } finally {
    calLoading.value = false;
  }
}

async function openCalDay(date: string): Promise<void> {
  try {
    calDayData.value = await financeApi.calendarDay({ date, includeExchanges: calIncludeExchanges.value ? 1 : undefined });
  } catch (err) {
    showError(err, '当日明细加载失败');
  }
}

function shiftCalMonth(delta: number): void {
  const [y, m] = calMonth.value.split('-').map(Number);
  const d = new Date(y, m - 1 + delta, 1);
  calMonth.value = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}`;
  void loadCalendar();
}

// ---------------- 统计 ----------------
const statsQuery = reactive({ scope: 'personal', from: '', to: '', dimension: 'category', direction: 'expense', granularity: 'month', compare: 'none', memberId: '' });
type StatsData = Awaited<ReturnType<typeof financeApi.stats>>;
const statsData = ref<StatsData | null>(null);
const statsLoading = ref(false);

async function loadStats(): Promise<void> {
  statsLoading.value = true;
  try {
    if (!statsQuery.from && meta.value) {
      statsQuery.from = `${meta.value.range.year}-${String(meta.value.range.month).padStart(2, '0')}-01`;
      const d = new Date(meta.value.range.year, meta.value.range.month, 0);
      statsQuery.to = `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
    }
    statsData.value = await financeApi.stats({ ...statsQuery, memberId: statsQuery.memberId || undefined });
  } catch (err) {
    showError(err, '统计加载失败');
  } finally {
    statsLoading.value = false;
  }
}

const statsTrendMax = computed(() => {
  const list = statsData.value?.trend ?? [];
  return Math.max(1, ...list.map((t) => Math.max(t.expenseCents, t.incomeCents)));
});

// ---------------- 预算 ----------------
const budgetYear = ref(new Date().getFullYear());
const budgetMonths = ref<BudgetMonth[]>([]);
const budgetCanManage = ref(false);
const budgetSettings = ref<BudgetSettings | null>(null);
const budgetEdit = reactive({ baseText: '', festivalEdits: {} as Record<string, string>, scope: 'month' as 'month' | 'month_and_future' });
const selectedBudgetMonth = ref<number | null>(null);
const settingsOpen = ref(false);
const settingsEdit = reactive({ baseText: '', enabled: true, remindersEnabled: true, favorInStats: false, excluded: [] as number[], festivals: {} as Record<string, { enabled: boolean; amountText: string }> });

const flatExpenseCategories = computed(() => {
  const out: { id: number; label: string }[] = [];
  for (const c of meta.value?.categories ?? []) {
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
    showError(err, '预算加载失败');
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
    showError(err, '预算保存失败');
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
    showError(err, '复制失败');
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
    showError(err, '设置保存失败');
  }
}

// ---------------- 周期 ----------------
const templates = ref<RecurringTemplate[]>([]);
const tplDialogOpen = ref(false);
const editingTplId = ref<number | null>(null);
const tplForm = reactive({
  name: '', bookType: 'personal', direction: 'expense', categoryId: 0, amountText: '', paymentMethod: '',
  recurUnit: 'month', intervalN: 1, weekday: new Date().getDay(), dayOfMonth: 1, monthOfYear: 1,
  startDate: '', endType: 'never', endDate: '', maxOccurrences: 12, autoPost: true, reminderOffsetDays: 0, note: '', scope: 'future',
});
const tplCategories = computed(() => (meta.value?.categories ?? []).filter((c) => c.appliesTo === tplForm.direction));
const occDialogOpen = ref(false);
const occTpl = ref<RecurringTemplate | null>(null);
const occurrences = ref<{ date: string; periodKey: string; status: string; entryId?: number }[]>([]);

async function loadTemplates(): Promise<void> {
  try {
    const res = await financeApi.templates();
    templates.value = res.items;
  } catch (err) {
    showError(err, '周期列表加载失败');
  }
}

function openTplCreate(): void {
  editingTplId.value = null;
  Object.assign(tplForm, {
    name: '', bookType: 'personal', direction: 'expense', categoryId: 0, amountText: '', paymentMethod: '',
    recurUnit: 'month', intervalN: 1, weekday: new Date().getDay(), dayOfMonth: 1, monthOfYear: 1,
    startDate: meta.value?.today ?? '', endType: 'never', endDate: '', maxOccurrences: 12, autoPost: true, reminderOffsetDays: 0, note: '', scope: 'future',
  });
  tplDialogOpen.value = true;
}

function openTplEdit(t: RecurringTemplate): void {
  editingTplId.value = t.id;
  Object.assign(tplForm, {
    name: t.name, bookType: t.bookType, direction: t.direction, categoryId: t.categoryId,
    amountText: (t.amountCents / 100).toFixed(2), paymentMethod: t.paymentMethod ?? '',
    recurUnit: t.recurUnit, intervalN: t.intervalN, weekday: t.weekday ?? new Date().getDay(),
    dayOfMonth: t.dayOfMonth ?? 1, monthOfYear: t.monthOfYear ?? 1, startDate: t.startDate,
    endType: t.endType, endDate: t.endDate ?? '', maxOccurrences: t.maxOccurrences ?? 12,
    autoPost: t.autoPost, reminderOffsetDays: t.reminderOffsetDays, note: t.note ?? '', scope: 'future',
  });
  tplDialogOpen.value = true;
}

async function saveTemplate(): Promise<void> {
  const amountCents = parseYuanToCents(tplForm.amountText);
  if (!Number.isFinite(amountCents) || amountCents <= 0) {
    toast.push('请输入正确的金额', 'danger');
    return;
  }
  const body: Record<string, unknown> = {
    name: tplForm.name.trim(), bookType: tplForm.bookType, direction: tplForm.direction,
    categoryId: tplForm.categoryId || null, amountCents, paymentMethod: tplForm.paymentMethod || null,
    recurUnit: tplForm.recurUnit, intervalN: tplForm.intervalN, startDate: tplForm.startDate,
    endType: tplForm.endType, autoPost: tplForm.autoPost, reminderOffsetDays: tplForm.reminderOffsetDays,
    note: tplForm.note.trim() || null, scope: tplForm.scope,
  };
  if (tplForm.recurUnit === 'week') body.weekday = tplForm.weekday;
  if (['month', 'quarter', 'year'].includes(tplForm.recurUnit)) body.dayOfMonth = tplForm.dayOfMonth;
  if (tplForm.recurUnit === 'year') body.monthOfYear = tplForm.monthOfYear;
  if (tplForm.endType === 'until_date') body.endDate = tplForm.endDate;
  if (tplForm.endType === 'count') body.maxOccurrences = tplForm.maxOccurrences;
  try {
    if (editingTplId.value) {
      await financeApi.updateTemplate(editingTplId.value, body);
      toast.push('周期模板已更新', 'success');
    } else {
      const res = await financeApi.createTemplate(body);
      toast.push(res.generatedCount > 0 ? `已创建并立即补记 ${res.generatedCount} 笔` : '周期模板已创建', 'success');
    }
    tplDialogOpen.value = false;
    await Promise.all([loadTemplates(), refreshCurrentTab()]);
  } catch (err) {
    showError(err, '模板保存失败');
  }
}

async function tplAction(t: RecurringTemplate, action: 'pause' | 'resume' | 'delete'): Promise<void> {
  try {
    if (action === 'pause') await financeApi.pauseTemplate(t.id);
    else if (action === 'resume') await financeApi.resumeTemplate(t.id);
    else {
      if (!window.confirm(`确定删除周期模板「${t.name}」？已生成账目会保留。`)) return;
      await financeApi.deleteTemplate(t.id);
    }
    await loadTemplates();
  } catch (err) {
    showError(err);
  }
}

async function openOccurrences(t: RecurringTemplate): Promise<void> {
  occTpl.value = t;
  occDialogOpen.value = true;
  try {
    const res = await financeApi.templateOccurrences(t.id);
    occurrences.value = res.items;
  } catch (err) {
    showError(err);
    occurrences.value = [];
  }
}

async function skipOccurrence(periodKey: string): Promise<void> {
  if (!occTpl.value) return;
  try {
    await financeApi.skipTemplate(occTpl.value.id, periodKey);
    toast.push('已跳过本期', 'success');
    await openOccurrences(occTpl.value);
  } catch (err) {
    showError(err);
  }
}

// ---------------- 存钱 ----------------
const goalDialogOpen = ref(false);
const editingGoalId = ref<number | null>(null);
const goalForm = reactive({ ownerUserId: 0, name: '', targetText: '', cycle: 'monthly', perPeriodText: '', startDate: '', endType: 'target', endDate: '', visibility: 'private', note: '' });
const goalDetailOpen = ref(false);
const goalDetail = ref<{ goal: SavingsGoal; viewingOthers: boolean } | null>(null);
const goalPeriods = ref<SavingsPeriod[]>([]);
const goalSummary = ref<Record<string, number>>({});
const goalYear = ref(new Date().getFullYear());

function openGoalCreate(): void {
  editingGoalId.value = null;
  Object.assign(goalForm, { ownerUserId: auth.user?.id ?? 0, name: '', targetText: '', cycle: 'monthly', perPeriodText: '', startDate: meta.value?.today ?? '', endType: 'target', endDate: '', visibility: 'private', note: '' });
  goalDialogOpen.value = true;
}

function openGoalEdit(g: SavingsGoal): void {
  editingGoalId.value = g.id;
  Object.assign(goalForm, {
    ownerUserId: g.ownerUserId, name: g.name, targetText: (g.targetCents / 100).toFixed(2), cycle: g.cycle,
    perPeriodText: (g.perPeriodCents / 100).toFixed(2), startDate: g.startDate, endType: g.endType,
    endDate: g.endDate ?? '', visibility: g.visibility, note: g.note ?? '',
  });
  goalDialogOpen.value = true;
}

async function saveGoal(): Promise<void> {
  const targetCents = parseYuanToCents(goalForm.targetText);
  if (!Number.isFinite(targetCents) || targetCents <= 0) {
    toast.push('请输入正确的目标金额', 'danger');
    return;
  }
  const perPeriodCents = goalForm.cycle === 'once' ? targetCents : parseYuanToCents(goalForm.perPeriodText || '0');
  if (goalForm.cycle !== 'once' && (!Number.isFinite(perPeriodCents) || perPeriodCents <= 0)) {
    toast.push('请输入正确的每期目标金额', 'danger');
    return;
  }
  const body: Record<string, unknown> = {
    ownerUserId: goalForm.ownerUserId, name: goalForm.name.trim(), targetCents, cycle: goalForm.cycle,
    perPeriodCents, startDate: goalForm.startDate, endType: goalForm.endType,
    endDate: goalForm.endType === 'date' ? goalForm.endDate : null, visibility: goalForm.visibility, note: goalForm.note.trim() || null,
  };
  try {
    if (editingGoalId.value) {
      await financeApi.updateSavingsGoal(editingGoalId.value, body);
      toast.push('目标已更新（金额变更只影响未来期次）', 'success');
    } else {
      await financeApi.createSavingsGoal(body);
      toast.push('存钱目标已创建', 'success');
    }
    goalDialogOpen.value = false;
    await loadGoals();
  } catch (err) {
    showError(err, '目标保存失败');
  }
}

async function loadGoalDetail(id: number): Promise<void> {
  try {
    const [g, p] = await Promise.all([financeApi.savingsGoal(id), financeApi.savingsPeriods(id, goalYear.value)]);
    goalDetail.value = g;
    goalPeriods.value = p.items;
    goalSummary.value = p.summary;
  } catch (err) {
    showError(err, '目标详情加载失败');
  }
}

async function openGoalDetail(g: SavingsGoal): Promise<void> {
  goalDetailOpen.value = true;
  await loadGoalDetail(g.id);
}

async function goalAction(g: SavingsGoal, action: 'end' | 'reopen' | 'delete'): Promise<void> {
  try {
    if (action === 'end') await financeApi.endSavingsGoal(g.id);
    else if (action === 'reopen') await financeApi.reopenSavingsGoal(g.id);
    else {
      if (!window.confirm(`确定删除目标「${g.name}」？历史存入记录会保留可查。`)) return;
      await financeApi.deleteSavingsGoal(g.id);
    }
    goalDetailOpen.value = false;
    await loadGoals();
  } catch (err) {
    showError(err);
  }
}

async function markPeriod(periodKey: string, status: string): Promise<void> {
  if (!goalDetail.value) return;
  try {
    await financeApi.markSavingsPeriod(goalDetail.value.goal.id, periodKey, status);
    await loadGoalDetail(goalDetail.value.goal.id);
    await loadGoals();
  } catch (err) {
    showError(err);
  }
}

async function removeDeposit(id: number): Promise<void> {
  if (!window.confirm('确定删除这条存入关联？对应收入账目不受影响。')) return;
  if (!goalDetail.value) return;
  try {
    await financeApi.deleteSavingsDeposit(id);
    await loadGoalDetail(goalDetail.value.goal.id);
    await loadGoals();
  } catch (err) {
    showError(err);
  }
}

function goalProgress(g: SavingsGoal): number {
  if (g.targetCents <= 0) return 0;
  return Math.min(100, Math.round((g.savedCents / g.targetCents) * 100));
}

const periodLabel: Record<string, string> = { planned: '计划中', active: '进行中', achieved: '已达成', exceeded: '超额达成', missed: '未达成' };

// ---------------- 往来 ----------------
const exFilters = reactive({ domain: '', status: 'all', objectType: '', objectId: 0 });
const exData = ref<{ items: PartySummary[]; total: Record<string, number>; loanYearStats: Record<string, number>; year: number } | null>(null);
const exExpanded = ref<number | null>(null);
const settleDialogOpen = ref(false);
const settleTarget = ref<FinanceEntry | null>(null);
const settleSources = ref<FinanceEntry[]>([]);
const settleSelected = ref<number[]>([]);

async function loadExchanges(): Promise<void> {
  try {
    exData.value = await financeApi.exchangeSummary({
      domain: exFilters.domain || undefined,
      status: exFilters.status === 'all' ? undefined : exFilters.status,
      objectType: exFilters.objectType || undefined,
      objectId: exFilters.objectId || undefined,
    });
  } catch (err) {
    showError(err, '往来台账加载失败');
  }
}

function partyKey(p: PartySummary): number {
  return p.objectId * 10 + (p.objectType === 'contact' ? 1 : 0);
}

async function openSettle(entry: FinanceEntry): Promise<void> {
  settleTarget.value = entry;
  settleSelected.value = [];
  settleDialogOpen.value = true;
  try {
    const returnDir = entry.domain === 'loan' ? 'return' : 'favor_return';
    const res = await financeApi.entries({ domain: entry.domain, direction: returnDir, objectType: entry.objectType ?? undefined, objectId: entry.objectId ?? undefined, limit: 100 });
    settleSources.value = res.items.filter((r) => r.exchangeState !== 'settled');
  } catch (err) {
    showError(err);
    settleSources.value = [];
  }
}

function toggleSettleSource(id: number): void {
  const idx = settleSelected.value.indexOf(id);
  if (idx >= 0) settleSelected.value.splice(idx, 1);
  else settleSelected.value.push(id);
}

async function confirmSettle(): Promise<void> {
  if (!settleTarget.value || settleSelected.value.length === 0) {
    toast.push('请选择用于勾清的还记录', 'danger');
    return;
  }
  try {
    const res = await financeApi.settleExchange({ targetEntryId: settleTarget.value.id, sourceEntryIds: [...settleSelected.value] });
    if (res.warnings.length) toast.push(res.warnings[0], 'neutral');
    else toast.push('已勾清', 'success');
    settleDialogOpen.value = false;
    await loadExchanges();
  } catch (err) {
    showError(err, '勾清失败');
  }
}

async function manualSettleExchange(target: FinanceEntry): Promise<void> {
  if (!window.confirm('将这笔记录整体标记为已勾清（单边）？')) return;
  try {
    await financeApi.settleExchange({ targetEntryId: target.id, manual: true });
    toast.push('已单边勾清', 'success');
    await loadExchanges();
  } catch (err) {
    showError(err);
  }
}

async function clearExchange(target: FinanceEntry): Promise<void> {
  if (!window.confirm('清除勾清将恢复未勾清并释放对方记录，确定？')) return;
  try {
    await financeApi.clearExchange(target.id);
    toast.push('已清除勾清', 'success');
    await loadExchanges();
  } catch (err) {
    showError(err);
  }
}

// ---------------- 档案 ----------------
const recFilters = reactive({ categoryKey: '', keyword: '', visibility: '' });
const records = ref<FinanceRecord[]>([]);
const recordCats = ref<{ key: string; name: string; isDisabled: boolean; sortOrder: number }[]>([]);
const recCanWrite = ref(false);
const recCanDelete = ref(false);
const recDialogOpen = ref(false);
const editingRecId = ref<number | null>(null);
const recForm = reactive({ categoryKey: '', name: '', content: '', note: '', visibility: 'finance' });
const revealed = reactive<Record<number, string>>({});
const revealTimers = new Map<number, number>();

async function loadRecords(): Promise<void> {
  try {
    const [list, cats] = await Promise.all([
      financeApi.records({ categoryKey: recFilters.categoryKey || undefined, keyword: recFilters.keyword.trim() || undefined, visibility: recFilters.visibility || undefined }),
      financeApi.recordCategories(),
    ]);
    records.value = list.items;
    recCanWrite.value = list.canWrite;
    recCanDelete.value = list.canDelete;
    recordCats.value = cats.items;
    for (const key of Object.keys(revealed)) {
      const id = Number(key);
      if (!list.items.some((r) => r.id === id)) delete revealed[id];
    }
  } catch (err) {
    showError(err, '账务档案加载失败');
  }
}

function recCategoryName(key: string): string {
  return recordCats.value.find((c) => c.key === key)?.name ?? key;
}

function openRecCreate(): void {
  editingRecId.value = null;
  Object.assign(recForm, { categoryKey: recordCats.value.find((c) => !c.isDisabled)?.key ?? '', name: '', content: '', note: '', visibility: 'finance' });
  recDialogOpen.value = true;
}

function openRecEdit(rec: FinanceRecord): void {
  editingRecId.value = rec.id;
  Object.assign(recForm, { categoryKey: rec.categoryKey, name: rec.name, content: revealed[rec.id] ?? '', note: rec.note ?? '', visibility: rec.visibility });
  recDialogOpen.value = true;
}

async function saveRecord(): Promise<void> {
  const body = { categoryKey: recForm.categoryKey, name: recForm.name.trim(), content: recForm.content.trim(), note: recForm.note.trim() || null, visibility: recForm.visibility };
  if (!body.name || !body.content) {
    toast.push('请填写名称与内容', 'danger');
    return;
  }
  try {
    if (editingRecId.value) {
      await financeApi.updateRecord(editingRecId.value, body);
      delete revealed[editingRecId.value];
    } else {
      await financeApi.createRecord(body);
    }
    toast.push('档案已保存', 'success');
    recDialogOpen.value = false;
    await loadRecords();
  } catch (err) {
    showError(err, '档案保存失败');
  }
}

async function deleteRecord(rec: FinanceRecord): Promise<void> {
  if (!window.confirm(`确定删除档案「${rec.name}」？关联图片会一并清理。`)) return;
  try {
    await financeApi.deleteRecord(rec.id);
    toast.push('档案已删除', 'success');
    await loadRecords();
  } catch (err) {
    showError(err);
  }
}

async function toggleReveal(rec: FinanceRecord): Promise<void> {
  if (revealed[rec.id]) {
    delete revealed[rec.id];
    const t = revealTimers.get(rec.id);
    if (t) window.clearTimeout(t);
    revealTimers.delete(rec.id);
    return;
  }
  try {
    const res = await financeApi.record(rec.id, true);
    revealed[rec.id] = res.record.content;
    const timer = window.setTimeout(() => {
      delete revealed[rec.id];
      revealTimers.delete(rec.id);
    }, 30000);
    revealTimers.set(rec.id, timer);
  } catch (err) {
    showError(err, '查看完整内容失败');
  }
}

function recAttachKey(rec: FinanceRecord, idx: number): string {
  return `${rec.id}-${idx}`;
}

async function uploadRecAttachment(rec: FinanceRecord, event: Event): Promise<void> {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  if (!file) return;
  try {
    await financeApi.uploadRecordAttachment(rec.id, file);
    toast.push('图片已上传', 'success');
    await loadRecords();
  } catch (err) {
    showError(err, '图片上传失败');
  } finally {
    input.value = '';
  }
}

async function removeRecAttachment(id: number): Promise<void> {
  if (!window.confirm('确定删除这张图片？')) return;
  try {
    await financeApi.deleteRecordAttachment(id);
    await loadRecords();
  } catch (err) {
    showError(err);
  }
}

// ---------------- 生命周期 ----------------
async function onTabChange(next: string): Promise<void> {
  tab.value = next;
  loading.value = true;
  try {
    await refreshCurrentTab();
  } finally {
    loading.value = false;
  }
}

onMounted(async () => {
  await Promise.all([loadMeta(), loadGoals()]);
  const qtab = String(route.query.tab ?? '');
  if (tabs.value.some((t) => t.key === qtab)) tab.value = qtab;
  if (route.query.scope === 'household' && meta.value?.canViewHousehold) statsQuery.scope = 'household';
  if (route.query.tag) filters.tag = String(route.query.tag);
  if (route.query.keyword) filters.keyword = String(route.query.keyword);
  if (route.query.from) filters.from = String(route.query.from);
  if (route.query.to) filters.to = String(route.query.to);
  if (route.query.festival) filters.festival = String(route.query.festival);
  await refreshCurrentTab();
  if (route.query.new === '1') openCreate();
  if (route.query.open) void openEntry(Number(route.query.open));
  if (tab.value === 'calendar') calMonth.value = (meta.value?.today ?? calMonth.value).slice(0, 7);
});

watch(tab, () => {
  if (tab.value === 'calendar' && !calData.value) void loadCalendar();
  if (tab.value === 'stats' && !statsData.value) void loadStats();
  if (tab.value === 'budget' && !budgetMonths.value.length) void loadBudget();
  if (tab.value === 'recurring' && !templates.value.length) void loadTemplates();
  if (tab.value === 'exchanges' && !exData.value) void loadExchanges();
  if (tab.value === 'records' && !records.value.length) void loadRecords();
});

watch(calMonth, () => {
  if (tab.value === 'calendar') void loadCalendar();
});

onBeforeUnmount(() => {
  for (const timer of revealTimers.values()) window.clearTimeout(timer);
});
</script>

<template>
  <section class="finance">
    <header class="finance__head">
      <div>
        <h1 class="finance__title">家庭记账</h1>
        <p class="finance__sub">今天 {{ meta?.today ?? '—' }} · 记录每一笔，心里更有数</p>
      </div>
      <div class="finance__head-actions">
        <AppButton v-if="tab === 'ledger'" variant="outline" size="sm" type="button" @click="(filters.keyword = ''); loadEntries(true)">刷新</AppButton>
        <AppButton type="button" @click="openCreate(calDayData?.date)">记一笔</AppButton>
      </div>
    </header>

    <AppTabs :model-value="tab" :tabs="tabs" aria-label="记账功能" @update:model-value="onTabChange" />

    <!-- 明细 -->
    <div v-if="tab === 'ledger'" class="finance__panel">
      <div class="fin-filters">
        <select v-model="filters.book" aria-label="账本" @change="loadEntries(true)">
          <option value="all">全部可见账目</option>
          <option value="family">家庭账本</option>
          <option value="mine">我的账本</option>
        </select>
        <select v-model="filters.domain" aria-label="记账类别" @change="loadEntries(true)">
          <option value="family">家庭</option>
          <option value="loan">借还</option>
          <option value="favor">人情往来</option>
          <option value="all">全部类别</option>
        </select>
        <select v-if="filters.domain === 'family'" v-model="filters.direction" aria-label="方向" @change="loadEntries(true)">
          <option value="">全部方向</option>
          <option value="expense">支出</option>
          <option value="income">收入</option>
          <option value="transfer">内部转账</option>
        </select>
        <select v-model="filters.memberId" aria-label="成员" @change="loadEntries(true)">
          <option value="">全部成员</option>
          <option v-for="m in meta?.members ?? []" :key="m.id" :value="String(m.id)">{{ m.displayName }}</option>
        </select>
        <input v-model="filters.from" type="date" aria-label="开始日期" @change="loadEntries(true)" />
        <input v-model="filters.to" type="date" aria-label="结束日期" @change="loadEntries(true)" />
        <select v-if="ledgerFish.length" v-model="filters.tag" aria-label="标签" @change="loadEntries(true)">
          <option value="">全部标签</option>
          <option v-for="t in ledgerFish" :key="t.tag" :value="t.tag">#{{ t.tag }}（{{ t.count }}）</option>
        </select>
        <select v-if="filters.domain === 'family' && (meta?.festivals?.length ?? 0) > 0" v-model="filters.festival" aria-label="节日" @change="loadEntries(true)">
          <option value="">全部节日</option>
          <option v-for="f in meta?.festivals ?? []" :key="f.festivalKey" :value="f.festivalKey">{{ f.name }}</option>
        </select>
        <input v-model="filters.keyword" type="search" placeholder="搜索商家/备注/标签/对象" @keyup.enter="loadEntries(true)" />
        <AppButton variant="outline" size="sm" type="button" @click="loadEntries(true)">筛选</AppButton>
        <a class="fin-link" :href="financeApi.exportEntriesUrl(ledgerQuery)"><AppIcon name="download" :size="16" /> 导出 CSV</a>
      </div>

      <div v-if="entries.length" class="fin-list">
        <button v-for="e in entries" :key="e.id" type="button" class="fin-row" @click="openEntry(e.id)">
          <span class="fin-row__date">
            <strong>{{ e.entryDate.slice(5) }}</strong>
            <small>{{ e.entryTime || '' }}</small>
          </span>
          <span class="fin-row__main">
            <span class="fin-row__title">
              {{ entryLabel(e) }}
              <span v-if="e.bookType === 'family'" class="fin-tag fin-tag--soft">家庭</span>
              <span v-if="e.source === 'recurring'" class="fin-tag fin-tag--soft">周期</span>
              <span v-if="settleLabel(e)" class="fin-tag">{{ settleLabel(e) }}</span>
            </span>
            <span class="fin-row__meta">
              <span v-if="e.merchant">{{ e.merchant }}</span>
              <span v-if="e.note"> · {{ e.note }}</span>
              <span v-for="t in e.tags" :key="t" class="fin-row__tag">#{{ t }}</span>
              <span v-if="e.attachmentCount > 0"> · {{ e.attachmentCount }} 张图</span>
              <span v-if="e.createdByName"> · {{ e.createdByName }}</span>
            </span>
          </span>
          <span class="fin-row__amount">{{ formatYuan(e.amountCents) }}</span>
        </button>
        <div v-if="nextCursor" class="fin-more">
          <AppButton variant="ghost" size="sm" :loading="entriesLoading" type="button" @click="loadEntries(false)">加载更多</AppButton>
        </div>
      </div>
      <AppEmptyState v-else title="还没有账目" description="点右上角「记一笔」开始记录家庭收支" icon="wallet" />
    </div>

    <!-- 日历 -->
    <div v-else-if="tab === 'calendar'" class="finance__panel">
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
      <div class="fin-cal-grid" role="grid" aria-label="记账日历">
        <span v-for="w in ['日', '一', '二', '三', '四', '五', '六']" :key="w" class="fin-cal-week">{{ w }}</span>
        <button
          v-for="cell in calGrid"
          :key="cell.date"
          type="button"
          class="fin-cal-cell"
          :class="{ 'is-dim': !cell.inMonth, 'is-selected': calDayData?.date === cell.date, 'is-today': cell.date === calData?.today }"
          @click="openCalDay(cell.date)"
        >
          <span class="fin-cal-day">{{ cell.day }}</span>
          <span v-if="cell.expenseCents > 0" class="fin-cal-exp">-{{ formatYuan(cell.expenseCents) }}</span>
          <span v-if="cell.incomeCents > 0" class="fin-cal-inc">+{{ formatYuan(cell.incomeCents) }}</span>
          <span v-if="cell.savings.length" class="fin-cal-dots" :title="cell.savings.join('、')">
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
          <button v-for="e in calDayData.entries" :key="e.id" type="button" class="fin-row" @click="openEntry(e.id)">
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
        <AppButton size="sm" type="button" @click="openCreate(calDayData.date)">在这天记一笔</AppButton>
      </div>
    </div>

    <!-- 统计 -->
    <div v-else-if="tab === 'stats'" class="finance__panel">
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

    <!-- 预算 -->
    <div v-else-if="tab === 'budget'" class="finance__panel">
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
            <input v-model="settingsEdit.festivals[f.festivalKey].amountText" inputmode="decimal" aria-label="节日默认金额" />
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
          <div v-if="meta?.canManageBudget">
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
                <input v-model="budgetEdit.festivalEdits[f.festivalKey]" inputmode="decimal" aria-label="节日预算金额" />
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

    <!-- 周期 -->
    <div v-else-if="tab === 'recurring'" class="finance__panel">
      <div class="fin-toolbar">
        <span class="fin-hint">周期收支会按模板自动记账（每日最多补记最近 12 期）</span>
        <AppButton size="sm" type="button" @click="openTplCreate">新建周期</AppButton>
      </div>
      <div v-if="templates.length" class="fin-list">
        <div v-for="t in templates" :key="t.id" class="fin-row fin-row--static">
          <span class="fin-row__main">
            <span class="fin-row__title">
              {{ t.name }}
              <span class="fin-tag">{{ t.bookType === 'family' ? '家庭账本' : '我的账本' }}</span>
              <span class="fin-tag fin-tag--soft">{{ t.status === 'paused' ? '已暂停' : t.autoPost ? '自动入账' : '仅提醒' }}</span>
            </span>
            <span class="fin-row__meta">
              {{ t.categoryName }} · {{ t.startDate }} 起 · {{ t.endType === 'never' ? '长期' : t.endType === 'until_date' ? `至 ${t.endDate}` : `共 ${t.maxOccurrences} 期` }}
              <span v-if="t.lastError"> · 最近失败：{{ t.lastError }}</span>
            </span>
          </span>
          <span class="fin-row__amount">{{ formatYuan(t.amountCents) }}</span>
          <span class="fin-row__actions">
            <AppButton variant="ghost" size="sm" type="button" @click="openOccurrences(t)">期次</AppButton>
            <AppButton variant="ghost" size="sm" type="button" @click="openTplEdit(t)">编辑</AppButton>
            <AppButton v-if="t.status === 'active'" variant="ghost" size="sm" type="button" @click="tplAction(t, 'pause')">暂停</AppButton>
            <AppButton v-else variant="ghost" size="sm" type="button" @click="tplAction(t, 'resume')">恢复</AppButton>
            <AppButton variant="ghost" size="sm" type="button" @click="tplAction(t, 'delete')">删除</AppButton>
          </span>
        </div>
      </div>
      <AppEmptyState v-else title="还没有周期收支" description="房贷、房租、工资等可以设置周期模板自动记账" icon="wallet" />
    </div>

    <!-- 存钱 -->
    <div v-else-if="tab === 'savings'" class="finance__panel">
      <div class="fin-toolbar">
        <span class="fin-hint">存钱目标关联家庭收入账目，分手动/周期达成与未达成状态</span>
        <AppButton size="sm" type="button" @click="openGoalCreate">新建目标</AppButton>
      </div>
      <div v-if="goals.length" class="fin-goals">
        <button v-for="g in goals" :key="g.id" type="button" class="fin-goal" @click="openGoalDetail(g)">
          <span class="fin-goal__head">
            <strong>{{ g.name }}</strong>
            <span class="fin-tag fin-tag--soft">{{ g.status === 'ended' ? '已结束' : g.visibility === 'family' ? '全家可见' : '仅自己' }}</span>
          </span>
          <span class="fin-goal__meta">{{ g.ownerName }} · {{ g.cycle === 'once' ? '一次性' : g.cycle === 'weekly' ? '每周' : g.cycle === 'monthly' ? '每月' : '每年' }} · 每期 {{ formatYuan(g.perPeriodCents) }}</span>
          <div class="fin-bar"><span class="fin-bar__fill" :style="{ width: goalProgress(g) + '%' }" /></div>
          <span class="fin-goal__nums">{{ formatYuan(g.savedCents) }} / {{ formatYuan(g.targetCents) }}（{{ goalProgress(g) }}%）</span>
          <span v-if="g.periods?.length" class="fin-hint">本期 {{ periodLabel[g.periods[0]?.status ?? ''] ?? g.periods[0]?.status }} · {{ formatYuan(g.periods[0]?.savedCents ?? 0) }} / {{ formatYuan(g.periods[0]?.targetCents ?? 0) }}</span>
        </button>
      </div>
      <AppEmptyState v-else title="还没有存钱目标" description="为自己或孩子设一个有期限的小目标" icon="wallet" />
    </div>

    <!-- 往来 -->
    <div v-else-if="tab === 'exchanges'" class="finance__panel">
      <div class="fin-filters">
        <select v-model="exFilters.domain" aria-label="类别" @change="loadExchanges">
          <option value="">借还 + 人情</option>
          <option value="loan">借还</option>
          <option value="favor">人情往来</option>
        </select>
        <select v-model="exFilters.status" aria-label="状态" @change="loadExchanges">
          <option value="all">全部状态</option>
          <option value="unsettled">未结清</option>
          <option value="settled">已结清</option>
        </select>
        <a class="fin-link" :href="financeApi.exchangeExportUrl({ domain: exFilters.domain || undefined, status: exFilters.status === 'all' ? undefined : exFilters.status })"><AppIcon name="download" :size="16" /> 导出 CSV</a>
        <span v-if="exFilters.objectType" class="fin-pill">对象筛选：{{ exFilters.objectType === 'user' ? '成员' : '联系人' }} #{{ exFilters.objectId }} <button type="button" class="fin-link-btn" @click="exFilters.objectType = ''; exFilters.objectId = 0; loadExchanges()">清除</button></span>
      </div>
      <div v-if="exData" class="fin-cal-summary">
        <div class="fin-stat"><span>待收回</span><strong>{{ formatYuan(exData.total.pendingReceivableCents ?? 0) }}</strong></div>
        <div class="fin-stat"><span>待归还</span><strong>{{ formatYuan(exData.total.pendingPayableCents ?? 0) }}</strong></div>
        <div class="fin-stat"><span>待还人情（{{ exData.total.pendingFavorCount ?? 0 }} 笔）</span><strong>{{ formatYuan(exData.total.pendingFavorInCents ?? 0) }}</strong></div>
        <div class="fin-stat"><span>{{ exData.year }} 年借出 / 收回</span><strong>{{ formatYuan(exData.loanYearStats.lent ?? 0) }} / {{ formatYuan(exData.loanYearStats.collected ?? 0) }}</strong></div>
        <div class="fin-stat"><span>{{ exData.year }} 年借入 / 归还</span><strong>{{ formatYuan(exData.loanYearStats.borrowed ?? 0) }} / {{ formatYuan(exData.loanYearStats.repaid ?? 0) }}</strong></div>
      </div>
      <div v-if="exData?.items?.length" class="fin-list">
        <div v-for="p in exData.items" :key="partyKey(p)" class="fin-party">
          <button type="button" class="fin-row" @click="exExpanded = exExpanded === partyKey(p) ? null : partyKey(p)">
            <span class="fin-row__main">
              <span class="fin-row__title">
                {{ p.objectName }}
                <span class="fin-tag fin-tag--soft">{{ p.objectType === 'user' ? '家庭成员' : '联系人' }}</span>
                <span v-if="p.objectStatus === 'disabled'" class="fin-tag">成员已停用</span>
                <span v-if="p.objectStatus === 'deleted'" class="fin-tag">联系人已删除</span>
              </span>
              <span class="fin-row__meta">
                待收回 {{ formatYuan(p.pendingReceivableCents) }} · 待归还 {{ formatYuan(p.pendingPayableCents) }} · 待还人情 {{ formatYuan(p.pendingFavorInCents) }}（{{ p.pendingFavorCount }} 笔） · 已勾清 {{ p.settledCount }} 笔
              </span>
            </span>
            <AppIcon :name="exExpanded === partyKey(p) ? 'chevron-up' : 'chevron-down'" :size="16" />
          </button>
          <div v-if="exExpanded === partyKey(p)" class="fin-party__records">
            <div v-for="rec in p.records" :key="rec.id" class="fin-row fin-row--static">
              <span class="fin-row__main">
                <span class="fin-row__title">
                  {{ rec.domain === 'loan' ? '借还' : '人情往来' }} · {{ rec.direction === 'borrow' ? '借' : rec.direction === 'favor_in' ? '入' : '还' }}
                  <span v-if="rec.domain === 'loan' && rec.stance">{{ rec.stance === 'receivable' ? '（应收）' : '（应付）' }}</span>
                  <span class="fin-tag">{{ settleLabel(rec) }}</span>
                </span>
                <span class="fin-row__meta">{{ rec.entryDate }} · {{ rec.favorReason || rec.note || '' }}<span v-if="rec.outstandingCents !== undefined && rec.exchangeState !== 'settled'"> · 剩余 {{ formatYuan(rec.outstandingCents ?? 0) }}</span></span>
              </span>
              <span class="fin-row__amount">{{ formatYuan(rec.amountCents) }}</span>
              <span class="fin-row__actions">
                <template v-if="rec.exchangeState !== 'settled' && ((rec.domain === 'loan' && rec.direction === 'borrow') || (rec.domain === 'favor' && rec.direction === 'favor_in'))">
                  <AppButton variant="ghost" size="sm" type="button" @click="openSettle(rec)">勾清</AppButton>
                  <AppButton variant="ghost" size="sm" type="button" @click="manualSettleExchange(rec)">单边勾清</AppButton>
                </template>
                <AppButton v-if="rec.exchangeState === 'settled' || rec.exchangeState === 'partial'" variant="ghost" size="sm" type="button" @click="clearExchange(rec)">清除勾清</AppButton>
              </span>
            </div>
          </div>
        </div>
      </div>
      <AppEmptyState v-else title="没有往来记录" description="在「记一笔」中选择借还或人情往来" icon="wallet" />
    </div>

    <!-- 档案 -->
    <div v-else-if="tab === 'records'" class="finance__panel">
      <div class="fin-filters">
        <select v-model="recFilters.categoryKey" aria-label="档案类别" @change="loadRecords">
          <option value="">全部类别</option>
          <option v-for="c in recordCats" :key="c.key" :value="c.key">{{ c.name }}{{ c.isDisabled ? '（已停用）' : '' }}</option>
        </select>
        <input v-model="recFilters.keyword" type="search" placeholder="搜索名称或备注" @keyup.enter="loadRecords" />
        <select v-if="meta?.canViewHousehold" v-model="recFilters.visibility" aria-label="可见范围" @change="loadRecords">
          <option value="">全部可见范围</option>
          <option value="family">全家可见</option>
          <option value="finance">仅管理员/财务查看者</option>
        </select>
        <AppButton v-if="recCanWrite" size="sm" type="button" @click="openRecCreate">新增档案</AppButton>
      </div>
      <p class="fin-hint">内容默认掩码显示，点击「显示」后 30 秒自动恢复掩码；搜索仅匹配名称与备注。</p>
      <div v-if="records.length" class="fin-records">
        <article v-for="rec in records" :key="rec.id" class="fin-record">
          <header class="fin-record__head">
            <div>
              <strong>{{ rec.name }}</strong>
              <span class="fin-tag fin-tag--soft">{{ recCategoryName(rec.categoryKey) }}</span>
              <span class="fin-tag">{{ rec.visibility === 'family' ? '全家可见' : '仅管理/财务' }}</span>
            </div>
            <div class="fin-row__actions">
              <AppButton variant="ghost" size="sm" type="button" @click="toggleReveal(rec)">{{ revealed[rec.id] ? '隐藏' : '显示' }}</AppButton>
              <AppButton v-if="recCanWrite" variant="ghost" size="sm" type="button" @click="openRecEdit(rec)">编辑</AppButton>
              <AppButton v-if="recCanDelete" variant="ghost" size="sm" type="button" @click="deleteRecord(rec)">删除</AppButton>
            </div>
          </header>
          <p class="fin-record__content">{{ revealed[rec.id] ?? rec.content }}</p>
          <p v-if="rec.note" class="fin-hint">备注：{{ rec.note }}</p>
          <div v-if="rec.attachments?.length" class="fin-record__atts">
            <figure v-for="(att, idx) in rec.attachments" :key="att.id">
              <img :src="`${att.url}?thumbnail=1`" :alt="att.originalName" loading="lazy" />
              <button v-if="recCanWrite" type="button" class="fin-link-btn" @click="removeRecAttachment(att.id)">删除</button>
              <span class="fin-hint">{{ recAttachKey(rec, idx) }}</span>
            </figure>
          </div>
          <label v-if="recCanWrite" class="fin-link">
            添加图片（最多 3 张）
            <input type="file" accept="image/jpeg,image/png,image/webp,image/heic,image/heif" hidden @change="uploadRecAttachment(rec, $event)" />
          </label>
        </article>
      </div>
      <AppEmptyState v-else title="没有账务档案" description="卡号、保单、缴费提醒等敏感信息可放这里" icon="wallet" />
    </div>

    <!-- 弹窗：账目详情 -->
    <AppDialog v-model="detailOpen" :title="detail ? `账目详情 #${detail.entry.id}` : '账目详情'" size="md">
      <div v-if="detail" class="fin-detail">
        <div class="fin-detail__amount">{{ formatYuan(detail.entry.amountCents) }}</div>
        <p class="fin-hint">{{ detail.entry.entryDate }} {{ detail.entry.entryTime ?? '' }} · {{ detail.entry.bookType === 'family' ? '家庭账本' : '我的账本' }} · {{ detail.entry.createdByName }}</p>
        <p v-if="detail.viewingOtherPersonal" class="fin-warn">正在查看 {{ detail.entry.ownerName }} 的个人账目（管理员视图，已记录审计）</p>
        <dl class="fin-dl">
          <dt>归类</dt><dd>{{ entryLabel(detail.entry) }}</dd>
          <dt>受益成员</dt><dd>{{ detail.entry.beneficiaryName || '未指定' }}</dd>
          <dt>支付方式</dt><dd>{{ detail.entry.paymentMethod || '未选择' }}</dd>
          <dt>备注</dt><dd>{{ detail.entry.note || '—' }}</dd>
          <dt v-if="detail.entry.merchant">商家/对方</dt><dd v-if="detail.entry.merchant">{{ detail.entry.merchant }}</dd>
          <dt v-if="detail.entry.refundCents > 0">退款</dt><dd v-if="detail.entry.refundCents > 0">{{ formatYuan(detail.entry.refundCents) }}（{{ detail.entry.refundDate }}）</dd>
          <dt v-if="detail.entry.tags.length">标签</dt><dd v-if="detail.entry.tags.length">{{ detail.entry.tags.map((t) => '#' + t).join(' ') }}</dd>
          <dt v-if="detail.entry.festivalKey">节日</dt><dd v-if="detail.entry.festivalKey">{{ detail.entry.festivalKey }}</dd>
          <dt v-if="detail.entry.exchangeState">勾清</dt><dd v-if="detail.entry.exchangeState">{{ settleLabel(detail.entry) }} · 剩余 {{ formatYuan(detail.entry.outstandingCents ?? 0) }}</dd>
          <dt v-if="detail.savingsDeposits.length">存钱关联</dt><dd v-if="detail.savingsDeposits.length"><span v-for="d in detail.savingsDeposits" :key="d.id" class="fin-pill">{{ d.goalName }} {{ formatYuan(d.amountCents) }}</span></dd>
        </dl>

        <div class="fin-detail__section">
          <span class="fin-sub__title">待办处理（{{ detail.entry.todoSettledCount ?? 0 }}/{{ detail.entry.todoTotalCount ?? 0 }} 已结清）</span>
          <div v-for="link in detail.entry.todoLinks ?? []" :key="link.id" class="fin-todo-link">
            <span>{{ link.memberName }} · {{ link.taskTitle }} <span class="fin-tag">{{ link.settledAt ? '已结清' : (link.taskStatus === 'completed' ? '待办已完成' : '待处理') }}</span></span>
            <AppButton variant="ghost" size="sm" type="button" @click="deleteTodoLink(link.id)">解除</AppButton>
          </div>
          <p v-if="!(detail.entry.todoLinks ?? []).length" class="fin-hint">没有关联待办。</p>
        </div>

        <div class="fin-detail__section">
          <span class="fin-sub__title">图片（{{ detail.entry.attachments?.length ?? 0 }}/9）</span>
          <div class="fin-record__atts">
            <figure v-for="att in detail.entry.attachments ?? []" :key="att.id">
              <img :src="`${att.url}?thumbnail=1`" :alt="att.originalName" loading="lazy" />
              <button type="button" class="fin-link-btn" @click="removeAttachment(att.id)">删除</button>
            </figure>
          </div>
          <label class="fin-link">
            {{ uploadBusy ? '上传中…' : '添加图片（JPEG/PNG/WebP/HEIC，≤10 MiB）' }}
            <input type="file" accept="image/jpeg,image/png,image/webp,image/heic,image/heif" hidden :disabled="uploadBusy" @change="onUpload" />
          </label>
        </div>

        <div class="fin-actions">
          <AppButton variant="outline" size="sm" type="button" @click="openEdit(detail.entry)">编辑</AppButton>
          <AppButton variant="outline" size="sm" type="button" @click="retryTodo">补建待办</AppButton>
          <AppButton v-if="detail.entry.settleState" variant="outline" size="sm" type="button" @click="manualSettle(detail.entry.manualSettledAt == null)">
            {{ detail.entry.manualSettledAt != null ? '撤销手动结清' : '手动整体结清' }}
          </AppButton>
          <AppButton v-if="detail.entry.exchangeState && detail.entry.exchangeState !== 'settled'" variant="outline" size="sm" type="button" @click="goSettleFromDetail">前往勾清</AppButton>
          <AppButton variant="danger" size="sm" type="button" @click="deleteEntry">删除</AppButton>
        </div>
      </div>
    </AppDialog>

    <!-- 弹窗：周期模板 -->
    <AppDialog v-model="tplDialogOpen" :title="editingTplId ? '编辑周期模板' : '新建周期模板'" size="md">
      <form class="fin-dialog-form" @submit.prevent="saveTemplate">
        <div class="fin-form-row">
          <label class="fin-field"><span>名称</span><input v-model="tplForm.name" maxlength="30" required /></label>
          <label class="fin-field"><span>金额（元）</span><input v-model="tplForm.amountText" inputmode="decimal" required /></label>
        </div>
        <div class="fin-form-row">
          <label class="fin-field">
            <span>账本</span>
            <select v-model="tplForm.bookType"><option value="personal">我的账本</option><option value="family">家庭账本</option></select>
          </label>
          <label class="fin-field">
            <span>资金方向</span>
            <select v-model="tplForm.direction" @change="tplForm.categoryId = 0"><option value="expense">支出</option><option value="income">收入</option><option value="transfer">内部转账</option></select>
          </label>
          <label class="fin-field">
            <span>归类</span>
            <select v-model.number="tplForm.categoryId" required>
              <option :value="0" disabled>请选择归类</option>
              <option v-for="c in tplCategories" :key="c.id" :value="c.id">{{ c.name }}</option>
            </select>
          </label>
        </div>
        <div class="fin-form-row">
          <label class="fin-field">
            <span>重复周期</span>
            <select v-model="tplForm.recurUnit">
              <option value="day">每天</option><option value="week">每周</option><option value="month">每月</option>
              <option value="quarter">每季</option><option value="year">每年</option>
            </select>
          </label>
          <label class="fin-field"><span>每 N 次重复</span><input v-model.number="tplForm.intervalN" type="number" min="1" max="99" /></label>
          <label v-if="tplForm.recurUnit === 'week'" class="fin-field">
            <span>星期几</span>
            <select v-model.number="tplForm.weekday"><option :value="1">周一</option><option :value="2">周二</option><option :value="3">周三</option><option :value="4">周四</option><option :value="5">周五</option><option :value="6">周六</option><option :value="0">周日</option></select>
          </label>
          <label v-if="['month', 'quarter', 'year'].includes(tplForm.recurUnit)" class="fin-field">
            <span>每月第几天（0 表示月末）</span>
            <input v-model.number="tplForm.dayOfMonth" type="number" min="0" max="31" />
          </label>
          <label v-if="tplForm.recurUnit === 'year'" class="fin-field">
            <span>月份</span>
            <input v-model.number="tplForm.monthOfYear" type="number" min="1" max="12" />
          </label>
        </div>
        <div class="fin-form-row">
          <label class="fin-field"><span>开始日期</span><input v-model="tplForm.startDate" type="date" required /></label>
          <label class="fin-field">
            <span>结束条件</span>
            <select v-model="tplForm.endType">
              <option value="never">长期</option><option value="until_date">指定日期</option><option value="count">共 N 期</option>
            </select>
          </label>
          <label v-if="tplForm.endType === 'until_date'" class="fin-field"><span>结束日期</span><input v-model="tplForm.endDate" type="date" /></label>
          <label v-if="tplForm.endType === 'count'" class="fin-field"><span>共几期</span><input v-model.number="tplForm.maxOccurrences" type="number" min="1" max="600" /></label>
        </div>
        <div class="fin-form-row">
          <label class="fin-check"><input v-model="tplForm.autoPost" type="checkbox" /> 到期自动入账</label>
          <label class="fin-field">
            <span>提前提醒</span>
            <select v-model.number="tplForm.reminderOffsetDays">
              <option :value="0">关闭</option><option :value="1">提前 1 天</option><option :value="3">提前 3 天</option><option :value="7">提前 7 天</option>
            </select>
          </label>
          <label v-if="editingTplId" class="fin-field">
            <span>生效范围</span>
            <select v-model="tplForm.scope"><option value="future">仅未来期次</option><option value="current_and_future">本期及未来</option></select>
          </label>
        </div>
        <label class="fin-field"><span>备注（选填）</span><input v-model="tplForm.note" maxlength="200" /></label>
        <div class="fin-actions">
          <AppButton variant="ghost" type="button" @click="tplDialogOpen = false">取消</AppButton>
          <AppButton type="submit">保存</AppButton>
        </div>
      </form>
    </AppDialog>

    <!-- 弹窗：期次 -->
    <AppDialog v-model="occDialogOpen" :title="occTpl ? `期次 · ${occTpl.name}` : '期次'" size="md">
      <div class="fin-list">
        <div v-for="o in occurrences" :key="o.periodKey" class="fin-row fin-row--static">
          <span class="fin-row__main">
            <span class="fin-row__title">{{ o.date }} <span class="fin-tag">{{ o.periodKey }}</span></span>
            <span class="fin-row__meta">状态：{{ o.status === 'posted' ? '已入账' : o.status === 'skipped' ? '已跳过' : o.status === 'paused' ? '已暂停' : o.status === 'upcoming' ? '待发生' : '待入账' }}</span>
          </span>
          <span class="fin-row__actions">
            <AppButton v-if="o.status === 'upcoming' || o.status === 'due'" variant="ghost" size="sm" type="button" @click="skipOccurrence(o.periodKey)">跳过本期</AppButton>
            <AppButton v-if="o.status === 'posted' && o.entryId" variant="ghost" size="sm" type="button" @click="occDialogOpen = false; openEntry(o.entryId)">查看账目</AppButton>
          </span>
        </div>
        <p v-if="!occurrences.length" class="fin-empty-line">没有期次。</p>
      </div>
    </AppDialog>

    <!-- 弹窗：存钱目标表单 -->
    <AppDialog v-model="goalDialogOpen" :title="editingGoalId ? '编辑存钱目标' : '新建存钱目标'" size="md">
      <form class="fin-dialog-form" @submit.prevent="saveGoal">
        <div class="fin-form-row">
          <label v-if="meta?.isAdmin && !editingGoalId" class="fin-field">
            <span>归属成员</span>
            <select v-model.number="goalForm.ownerUserId">
              <option v-for="m in meta?.members ?? []" :key="m.id" :value="m.id" :disabled="m.status !== 'active'">{{ m.displayName }}{{ m.status !== 'active' ? '（已停用）' : '' }}</option>
            </select>
          </label>
          <label class="fin-field"><span>目标名称</span><input v-model="goalForm.name" maxlength="20" required /></label>
          <label class="fin-field"><span>目标金额（元）</span><input v-model="goalForm.targetText" inputmode="decimal" required /></label>
        </div>
        <div class="fin-form-row">
          <label class="fin-field">
            <span>存钱周期</span>
            <select v-model="goalForm.cycle">
              <option value="once">一次性</option><option value="weekly">每周</option><option value="monthly">每月</option><option value="yearly">每年</option>
            </select>
          </label>
          <label v-if="goalForm.cycle !== 'once'" class="fin-field"><span>每期目标（元）</span><input v-model="goalForm.perPeriodText" inputmode="decimal" required /></label>
          <label class="fin-field"><span>开始日期</span><input v-model="goalForm.startDate" type="date" required /></label>
        </div>
        <div class="fin-form-row">
          <label class="fin-field">
            <span>结束条件</span>
            <select v-model="goalForm.endType">
              <option value="target">达成目标金额自动结束</option><option value="date">到指定日期结束</option><option value="never">长期不结束</option>
            </select>
          </label>
          <label v-if="goalForm.endType === 'date'" class="fin-field"><span>结束日期</span><input v-model="goalForm.endDate" type="date" /></label>
          <label class="fin-field">
            <span>可见性</span>
            <select v-model="goalForm.visibility"><option value="private">仅自己与管理员</option><option value="family">全家可见</option></select>
          </label>
        </div>
        <label class="fin-field"><span>备注（选填）</span><input v-model="goalForm.note" maxlength="200" /></label>
        <div class="fin-actions">
          <AppButton variant="ghost" type="button" @click="goalDialogOpen = false">取消</AppButton>
          <AppButton type="submit">保存</AppButton>
        </div>
      </form>
    </AppDialog>

    <!-- 弹窗：存钱目标详情 -->
    <AppDialog v-model="goalDetailOpen" :title="goalDetail ? goalDetail.goal.name : '存钱目标'" size="md">
      <div v-if="goalDetail" class="fin-detail">
        <div class="fin-detail__amount">{{ formatYuan(goalDetail.goal.savedCents) }} <small>/ {{ formatYuan(goalDetail.goal.targetCents) }}</small></div>
        <p class="fin-hint">{{ goalDetail.goal.ownerName }} · {{ goalDetail.goal.visibility === 'family' ? '全家可见' : '仅自己与管理员' }} · 状态：{{ goalDetail.goal.status === 'ended' ? '已结束' : '进行中' }}<span v-if="goalDetail.viewingOthers">（他人目标）</span></p>
        <div class="fin-bar"><span class="fin-bar__fill" :style="{ width: goalProgress(goalDetail.goal) + '%' }" /></div>
        <div class="fin-actions">
          <AppButton v-if="goalDetail.goal.ownerUserId === auth.user?.id || meta?.isAdmin" variant="outline" size="sm" type="button" @click="goalDetailOpen = false; openGoalEdit(goalDetail.goal)">编辑</AppButton>
          <AppButton v-if="goalDetail.goal.status === 'active' && (goalDetail.goal.ownerUserId === auth.user?.id || meta?.isAdmin)" variant="outline" size="sm" type="button" @click="goalAction(goalDetail.goal, 'end')">结束目标</AppButton>
          <AppButton v-if="goalDetail.goal.status === 'ended' && (goalDetail.goal.ownerUserId === auth.user?.id || meta?.isAdmin)" variant="outline" size="sm" type="button" @click="goalAction(goalDetail.goal, 'reopen')">重新开启</AppButton>
          <AppButton v-if="goalDetail.goal.ownerUserId === auth.user?.id || meta?.isAdmin" variant="danger" size="sm" type="button" @click="goalAction(goalDetail.goal, 'delete')">删除（归档）</AppButton>
          <a class="fin-link" :href="financeApi.savingsExportUrl(goalDetail.goal.id, goalYear)"><AppIcon name="download" :size="16" /> 导出年度 CSV</a>
        </div>

        <div v-if="goalDetail.goal.cycle !== 'once'" class="fin-detail__section">
          <span class="fin-sub__title">期次与达成</span>
          <p v-if="goalSummary.periodsTotal !== undefined" class="fin-hint">
            {{ goalYear }} 年：达成 {{ goalSummary.achievedCount ?? 0 }}/{{ goalSummary.periodsTotal ?? 0 }}，达成率 {{ Math.round((goalSummary.achieveRate ?? 0) * 100) }}%，超额 {{ goalSummary.exceededCount ?? 0 }} 期，最长连续 {{ goalSummary.longestStreak ?? 0 }} 期
          </p>
          <div v-for="p in goalPeriods" :key="p.periodKey" class="fin-period">
            <div class="fin-period__head">
              <span>{{ p.periodKey }} · {{ p.periodStart }} ~ {{ p.periodEnd }}</span>
              <span class="fin-tag">{{ periodLabel[p.status] ?? p.status }}{{ p.manualStatus ? '（手动）' : '' }}</span>
            </div>
            <div class="fin-period__body">
              <span>{{ formatYuan(p.savedCents) }} / {{ formatYuan(p.targetCents) }}</span>
              <span v-if="(goalDetail.goal.ownerUserId === auth.user?.id || meta?.isAdmin) && p.status !== 'planned'" class="fin-row__actions">
                <button type="button" class="fin-link-btn" @click="markPeriod(p.periodKey, p.manualStatus === 'achieved' ? '' : 'achieved')">{{ p.manualStatus === 'achieved' ? '取消已达成' : '标记已达成' }}</button>
                <button type="button" class="fin-link-btn" @click="markPeriod(p.periodKey, p.manualStatus === 'missed' ? '' : 'missed')">{{ p.manualStatus === 'missed' ? '取消未达成' : '标记未达成' }}</button>
              </span>
            </div>
          </div>
        </div>

        <div v-if="goalDetail.goal.deposits?.length" class="fin-detail__section">
          <span class="fin-sub__title">存入明细</span>
          <div v-for="d in goalDetail.goal.deposits" :key="d.id" class="fin-period">
            <div class="fin-period__head">
              <span>{{ d.entryDate || '—' }} · {{ d.categoryName || '收入' }} · 存入人：{{ d.depositorName }}</span>
              <span class="fin-row__actions">
                <strong>{{ formatYuan(d.amountCents) }}</strong>
                <button v-if="d.depositorUserId === auth.user?.id || goalDetail.goal.ownerUserId === auth.user?.id" type="button" class="fin-link-btn" @click="removeDeposit(d.id)">删除</button>
              </span>
            </div>
          </div>
        </div>
        <p v-else class="fin-hint">暂无存入记录；在家庭收入的「记一笔」中勾选存入目标即可关联。</p>
      </div>
    </AppDialog>

    <!-- 弹窗：勾清 -->
    <AppDialog v-model="settleDialogOpen" title="勾清往来" size="sm">
      <div v-if="settleTarget" class="fin-detail">
        <p class="fin-hint">目标：{{ settleTarget.objectName }} · {{ formatYuan(settleTarget.amountCents) }}，剩余 {{ formatYuan(settleTarget.outstandingCents ?? settleTarget.amountCents) }}</p>
        <div v-if="settleSources.length" class="fin-list">
          <label v-for="s in settleSources" :key="s.id" class="fin-check fin-settle-row">
            <input type="checkbox" :checked="settleSelected.includes(s.id)" @change="toggleSettleSource(s.id)" />
            <span>{{ s.entryDate }} · {{ formatYuan(s.amountCents) }} · {{ s.favorReason || s.note || '还记录' }}</span>
          </label>
        </div>
        <p v-else class="fin-warn">没有可勾清的「还」记录，可先记一笔还，或使用单边勾清。</p>
        <div class="fin-actions">
          <AppButton variant="ghost" type="button" @click="settleDialogOpen = false">取消</AppButton>
          <AppButton type="button" :disabled="settleSelected.length === 0" @click="confirmSettle">确认勾清</AppButton>
        </div>
      </div>
    </AppDialog>

    <!-- 弹窗：档案表单 -->
    <AppDialog v-model="recDialogOpen" :title="editingRecId ? '编辑档案' : '新增档案'" size="md">
      <form class="fin-dialog-form" @submit.prevent="saveRecord">
        <div class="fin-form-row">
          <label class="fin-field">
            <span>类别</span>
            <select v-model="recForm.categoryKey" required>
              <option value="" disabled>请选择类别</option>
              <option v-for="c in recordCats" :key="c.key" :value="c.key">{{ c.name }}</option>
            </select>
          </label>
          <label class="fin-field"><span>名称</span><input v-model="recForm.name" maxlength="30" required /></label>
        </div>
        <label class="fin-field">
          <span>内容（单行，默认掩码显示）</span>
          <input v-model="recForm.content" maxlength="120" :type="editingRecId ? 'text' : 'password'" autocomplete="off" required />
        </label>
        <label class="fin-field"><span>备注（选填）</span><input v-model="recForm.note" maxlength="500" /></label>
        <label class="fin-field">
          <span>可见范围</span>
          <select v-model="recForm.visibility"><option value="finance">仅管理员与财务查看者</option><option value="family">全家可见</option></select>
        </label>
        <div class="fin-actions">
          <AppButton variant="ghost" type="button" @click="recDialogOpen = false">取消</AppButton>
          <AppButton type="submit">保存</AppButton>
        </div>
      </form>
    </AppDialog>

    <FinanceEntryDialog v-model="entryDialogOpen" :meta="meta" :entry="editingEntry" :preset-date="presetDate" :goals="goals" @saved="onEntrySaved" />
  </section>
</template>

<style scoped>
.finance { display: flex; flex-direction: column; gap: 14px; padding: var(--at-space-4, 16px); max-width: 1180px; margin: 0 auto; }
.finance__head { display: flex; justify-content: space-between; align-items: flex-start; gap: 12px; flex-wrap: wrap; }
.finance__title { margin: 0; font-size: 22px; }
.finance__sub { margin: 4px 0 0; color: var(--at-color-muted); font-size: 13px; }
.finance__head-actions { display: flex; gap: 8px; }
.finance__panel { display: flex; flex-direction: column; gap: 12px; }
.fin-filters { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.fin-filters input, .fin-filters select, .fin-field input, .fin-field select, .fin-field textarea, .fin-fest-row input {
  padding: 7px 10px; border-radius: 8px; border: 1px solid var(--at-color-hairline); background: var(--at-bg-surface); color: var(--at-color-ink); font-size: 13px;
}
.fin-link { display: inline-flex; align-items: center; gap: 4px; font-size: 13px; color: var(--at-color-primary); cursor: pointer; }
.fin-link-btn { border: 0; background: transparent; color: var(--at-color-primary); cursor: pointer; padding: 0 4px; font-size: 12px; }
.fin-hint { font-size: 12px; color: var(--at-color-muted); margin: 0; }
.fin-warn { font-size: 12px; color: var(--at-color-danger); margin: 0; }
.fin-empty-line { font-size: 13px; color: var(--at-color-muted); margin: 4px 0; }
.fin-list { display: flex; flex-direction: column; border: 1px solid var(--at-color-hairline); border-radius: 12px; overflow: hidden; background: var(--at-bg-surface); }
.fin-row { display: flex; align-items: center; gap: 12px; padding: 10px 12px; border: 0; border-bottom: 1px solid var(--at-color-hairline); background: transparent; color: inherit; text-align: left; cursor: pointer; width: 100%; }
.fin-row--static { cursor: default; }
.fin-row:last-child { border-bottom: 0; }
.fin-row:hover { background: var(--at-bg-canvas-soft); }
.fin-row__date { display: flex; flex-direction: column; align-items: center; min-width: 44px; font-variant-numeric: tabular-nums; font-size: 12px; color: var(--at-color-muted); }
.fin-row__date strong { font-size: 14px; color: var(--at-color-ink); }
.fin-row__main { display: flex; flex-direction: column; gap: 2px; flex: 1; min-width: 0; }
.fin-row__title { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; font-size: 14px; }
.fin-row__meta { font-size: 12px; color: var(--at-color-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fin-row__tag { color: var(--at-color-primary); margin-left: 4px; }
.fin-row__amount { font-variant-numeric: tabular-nums; font-weight: 600; white-space: nowrap; }
.fin-row__actions { display: flex; gap: 2px; flex-wrap: wrap; align-items: center; }
.fin-tag { font-size: 11px; padding: 1px 6px; border-radius: 999px; border: 1px solid var(--at-color-hairline); color: var(--at-color-muted); white-space: nowrap; }
.fin-tag--soft { background: var(--at-bg-surface-strong); border-color: transparent; }
.fin-more { padding: 8px; text-align: center; border-top: 1px solid var(--at-color-hairline); }
.fin-cal-bar { display: flex; flex-wrap: wrap; align-items: center; gap: 12px; justify-content: space-between; }
.fin-cal-nav, .fin-year-nav { display: flex; align-items: center; gap: 6px; }
.fin-check { display: inline-flex; align-items: center; gap: 6px; font-size: 13px; }
.fin-cal-summary { display: flex; flex-wrap: wrap; gap: 10px; }
.fin-stat { flex: 1; min-width: 140px; padding: 10px 12px; border-radius: 12px; background: var(--at-bg-canvas-soft); display: flex; flex-direction: column; gap: 4px; }
.fin-stat--wide { min-width: 240px; }
.fin-stat span { font-size: 12px; color: var(--at-color-muted); }
.fin-stat strong { font-size: 16px; font-variant-numeric: tabular-nums; }
.is-over { color: var(--at-color-danger); }
.fin-bar { height: 6px; border-radius: 999px; background: var(--at-color-hairline); overflow: hidden; }
.fin-bar__fill { display: block; height: 100%; border-radius: 999px; background: var(--at-color-primary); }
.fin-bar__fill.is-over { background: var(--at-color-danger); }
.fin-cal-grid { display: grid; grid-template-columns: repeat(7, minmax(0, 1fr)); gap: 4px; }
.fin-cal-week { text-align: center; font-size: 12px; color: var(--at-color-muted); padding: 4px 0; }
.fin-cal-cell { min-height: 74px; display: flex; flex-direction: column; align-items: flex-start; gap: 2px; padding: 6px; border-radius: 10px; border: 1px solid var(--at-color-hairline); background: var(--at-bg-surface); color: inherit; cursor: pointer; text-align: left; font-size: 11px; }
.fin-cal-cell.is-dim { opacity: .45; }
.fin-cal-cell.is-today { border-color: var(--at-color-primary); }
.fin-cal-cell.is-selected { background: var(--at-bg-surface-strong); }
.fin-cal-day { font-size: 13px; font-weight: 600; }
.fin-cal-exp { color: var(--at-color-danger); font-variant-numeric: tabular-nums; }
.fin-cal-inc { color: var(--at-color-success); font-variant-numeric: tabular-nums; }
.fin-cal-dots { display: inline-flex; gap: 3px; }
.fin-cal-dot { width: 6px; height: 6px; border-radius: 50%; background: var(--at-color-primary); }
.fin-cal-daypanel { display: flex; flex-direction: column; gap: 8px; padding: 12px; border-radius: 12px; background: var(--at-bg-canvas-soft); }
.fin-cal-daypanel h3 { margin: 0; font-size: 14px; }
.fin-pill { display: inline-flex; align-items: center; gap: 4px; padding: 2px 8px; border-radius: 999px; background: var(--at-bg-surface-strong); font-size: 12px; margin: 2px 4px 2px 0; }
.fin-grid-2 { display: grid; grid-template-columns: repeat(auto-fit, minmax(320px, 1fr)); gap: 12px; }
.fin-card { padding: 12px; border-radius: 12px; border: 1px solid var(--at-color-hairline); background: var(--at-bg-surface); display: flex; flex-direction: column; gap: 8px; }
.fin-card h3 { margin: 0; font-size: 14px; }
.fin-bd { display: flex; flex-direction: column; gap: 4px; margin-bottom: 8px; }
.fin-bd__row { display: flex; justify-content: space-between; font-size: 13px; }
.fin-bd__children { display: flex; flex-wrap: wrap; gap: 6px; font-size: 11px; color: var(--at-color-muted); }
.fin-trend { display: flex; flex-direction: column; gap: 6px; max-height: 320px; overflow-y: auto; }
.fin-trend__row { display: grid; grid-template-columns: 80px 1fr; gap: 6px; align-items: center; font-size: 12px; }
.fin-trend__bars { display: flex; flex-direction: column; gap: 2px; }
.fin-trend__bar { height: 6px; border-radius: 999px; min-width: 2px; }
.fin-trend__bar--exp { background: var(--at-color-danger); }
.fin-trend__bar--inc { background: var(--at-color-success); }
.fin-trend__vals, .fin-trend__prev { grid-column: 1 / -1; color: var(--at-color-muted); font-variant-numeric: tabular-nums; }
.fin-plain-list { display: flex; flex-direction: column; gap: 6px; margin: 0; padding: 0; list-style: none; font-size: 13px; }
.fin-plain-list li, .fin-plain-row { display: flex; justify-content: space-between; gap: 8px; }
.fin-months { display: grid; grid-template-columns: repeat(auto-fill, minmax(110px, 1fr)); gap: 8px; }
.fin-month { display: flex; flex-direction: column; gap: 4px; padding: 10px; border-radius: 10px; border: 1px solid var(--at-color-hairline); background: var(--at-bg-surface); color: inherit; cursor: pointer; text-align: left; font-size: 12px; }
.fin-month.is-selected { border-color: var(--at-color-primary); box-shadow: 0 0 0 1px var(--at-color-primary); }
.fin-month.is-past { opacity: .82; }
.fin-month__head { font-weight: 600; font-size: 13px; }
.fin-sub { display: flex; flex-direction: column; gap: 6px; }
.fin-sub__title { font-size: 13px; font-weight: 600; }
.fin-fest-row { display: flex; justify-content: space-between; align-items: center; gap: 8px; font-size: 13px; }
.fin-fest-row input { width: 110px; }
.fin-exclude { display: flex; flex-wrap: wrap; gap: 8px 14px; }
.fin-form-row { display: flex; flex-wrap: wrap; gap: 10px; align-items: flex-end; }
.fin-field { display: flex; flex-direction: column; gap: 4px; font-size: 12px; color: var(--at-color-muted); flex: 1; min-width: 140px; }
.fin-actions { display: flex; flex-wrap: wrap; gap: 8px; align-items: center; }
.fin-toolbar { display: flex; justify-content: space-between; align-items: center; gap: 10px; flex-wrap: wrap; }
.fin-goals { display: grid; grid-template-columns: repeat(auto-fill, minmax(240px, 1fr)); gap: 10px; }
.fin-goal { display: flex; flex-direction: column; gap: 6px; padding: 12px; border-radius: 12px; border: 1px solid var(--at-color-hairline); background: var(--at-bg-surface); color: inherit; text-align: left; cursor: pointer; }
.fin-goal__head { display: flex; justify-content: space-between; align-items: center; gap: 6px; }
.fin-goal__meta, .fin-goal__nums { font-size: 12px; color: var(--at-color-muted); }
.fin-party { border-bottom: 1px solid var(--at-color-hairline); }
.fin-party:last-child { border-bottom: 0; }
.fin-party .fin-row { border-bottom: 0; }
.fin-party__records { padding: 0 12px 8px; display: flex; flex-direction: column; }
.fin-records { display: flex; flex-direction: column; gap: 10px; }
.fin-record { padding: 12px; border-radius: 12px; border: 1px solid var(--at-color-hairline); background: var(--at-bg-surface); display: flex; flex-direction: column; gap: 6px; }
.fin-record__head { display: flex; justify-content: space-between; align-items: center; gap: 8px; flex-wrap: wrap; }
.fin-record__content { margin: 0; font-family: ui-monospace, SFMono-Regular, Menlo, monospace; font-size: 15px; letter-spacing: .02em; }
.fin-record__atts { display: flex; flex-wrap: wrap; gap: 8px; }
.fin-record__atts figure { margin: 0; display: flex; flex-direction: column; align-items: center; gap: 2px; }
.fin-record__atts img { width: 72px; height: 72px; object-fit: cover; border-radius: 8px; border: 1px solid var(--at-color-hairline); }
.fin-detail { display: flex; flex-direction: column; gap: 8px; max-height: 72vh; overflow-y: auto; }
.fin-detail__amount { font-size: 24px; font-weight: 700; font-variant-numeric: tabular-nums; }
.fin-detail__amount small { font-size: 13px; color: var(--at-color-muted); font-weight: 400; }
.fin-dl { display: grid; grid-template-columns: 80px 1fr; gap: 4px 10px; margin: 0; font-size: 13px; }
.fin-dl dt { color: var(--at-color-muted); }
.fin-dl dd { margin: 0; }
.fin-detail__section { display: flex; flex-direction: column; gap: 6px; padding-top: 8px; border-top: 1px solid var(--at-color-hairline); }
.fin-todo-link, .fin-period__head, .fin-period__body { display: flex; justify-content: space-between; align-items: center; gap: 8px; font-size: 13px; flex-wrap: wrap; }
.fin-period { display: flex; flex-direction: column; gap: 2px; padding: 6px 0; border-bottom: 1px solid var(--at-color-hairline); }
.fin-period:last-child { border-bottom: 0; }
.fin-period__body { font-size: 12px; color: var(--at-color-muted); }
.fin-dialog-form { display: flex; flex-direction: column; gap: 10px; max-height: 72vh; overflow-y: auto; }
.fin-settle-row { padding: 6px; border-radius: 8px; }
@media (max-width: 640px) {
  .finance { padding: 12px; }
  .fin-cal-cell { min-height: 58px; padding: 4px; font-size: 10px; }
  .fin-row { flex-wrap: wrap; }
  .fin-grid-2 { grid-template-columns: 1fr; }
}
</style>
