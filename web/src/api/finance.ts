import { ApiError, api, newKey, request } from '@/api/client';

export async function downloadCsvFile(url: string, fallbackName: string): Promise<void> {
  const res = await fetch(url, { credentials: 'same-origin' });
  if (!res.ok) {
    let message = '导出失败，请稍后重试';
    let code = 'finance_export_failed';
    try {
      const data = (await res.json()) as { error?: { code?: string; message?: string } };
      if (data?.error?.message) message = data.error.message;
      if (data?.error?.code) code = data.error.code;
    } catch {
      // 非 JSON 响应时沿用默认提示
    }
    throw new ApiError(res.status, code, message);
  }
  const disposition = res.headers.get('Content-Disposition') ?? '';
  const matched = disposition.match(/filename\*=UTF-8''([^;]+)/);
  const name = matched ? decodeURIComponent(matched[1]) : fallbackName;
  const blob = await res.blob();
  const href = URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = href;
  link.download = name;
  document.body.appendChild(link);
  link.click();
  link.remove();
  URL.revokeObjectURL(href);
}

export interface FinanceCategory {
  id: number;
  appliesTo: string;
  parentId: number | null;
  builtinKey?: string | null;
  name: string;
  icon?: string | null;
  color?: string | null;
  sortOrder: number;
  isBuiltin: boolean;
  isDisabled: boolean;
  pinned?: boolean;
  children?: FinanceCategory[];
}

export interface FinanceTag {
  tag: string;
  count: number;
}

export interface FinanceTodoLink {
  id: number;
  entryId: number;
  memberUserId: number;
  memberName: string;
  taskId: number;
  settledBy?: number | null;
  settledAt?: number | null;
  taskTitle?: string;
  taskStatus?: string;
}

export interface FinanceAttachment {
  id: number;
  entryId?: number | null;
  storageKey?: string;
  originalName: string;
  mimeType: string;
  sizeBytes: number;
  createdBy: number;
  createdAt: number;
  url?: string;
}

export interface FinanceEntry {
  id: number;
  bookType: 'personal' | 'family';
  ownerUserId?: number | null;
  ownerName?: string;
  createdBy: number;
  createdByName?: string;
  domain: 'family' | 'loan' | 'favor';
  direction: string;
  stance?: string | null;
  categoryId?: number | null;
  categoryName?: string;
  parentCategoryName?: string;
  amountCents: number;
  refundCents: number;
  refundDate?: string | null;
  entryDate: string;
  entryTime?: string | null;
  paymentMethod?: string | null;
  beneficiaryUserId?: number | null;
  beneficiaryName?: string;
  merchant?: string | null;
  note?: string | null;
  festivalKey?: string | null;
  objectType?: 'user' | 'contact' | null;
  objectId?: number | null;
  objectName?: string;
  objectStatus?: string;
  favorReason?: string | null;
  manualSettledAt?: number | null;
  manualSettledBy?: number | null;
  source: string;
  recurringTemplateId?: number | null;
  recurringPeriodKey?: string | null;
  createdAt: number;
  updatedAt: number;
  tags: string[];
  attachmentCount: number;
  todoLinks?: FinanceTodoLink[];
  attachments?: FinanceAttachment[];
  settleState?: string;
  todoTotalCount?: number;
  todoSettledCount?: number;
  settledCents?: number;
  outstandingCents?: number;
  exchangeState?: string;
}

export interface FinanceEntryInput {
  bookType?: string;
  domain?: string;
  direction?: string;
  stance?: string | null;
  categoryId?: number | null;
  amountCents: number;
  refundCents?: number;
  refundDate?: string | null;
  entryDate?: string;
  entryTime?: string | null;
  paymentMethod?: string | null;
  beneficiaryUserId?: number | null;
  merchant?: string | null;
  note?: string | null;
  festivalKey?: string | null;
  objectType?: string | null;
  objectId?: number | null;
  favorReason?: string | null;
  tags?: string[];
  todoMembers?: number[];
  todoTitle?: string | null;
  todoDueDate?: string | null;
  todoDueTime?: string | null;
  savingsAllocations?: { goalId: number; periodId?: number | null; amountCents: number }[];
  updateTemplateAmount?: boolean;
}

export interface FinanceMeta {
  month: string;
  today: string;
  range: { year: number; month: number };
  categories: FinanceCategory[];
  pinnedCategoryIds?: number[];
  tags: FinanceTag[];
  paymentMethods: { key: string; label: string }[];
  festivals: { festivalKey: string; name: string; enabled: boolean; amountCents: number }[];
  yearFestivals?: { festivalKey: string; name: string; enabled: boolean; amountCents: number; month: number }[];
  budgetEnabled: boolean;
  members: { id: number; displayName: string; relation?: string | null; status: string }[];
  canManageCategories: boolean;
  canDeleteCategories: boolean;
  canManageBudget: boolean;
  canViewHousehold: boolean;
  isAdmin: boolean;
}

export interface FinanceMember {
  id: number;
  displayName: string;
  relation?: string | null;
  status: string;
}

export interface SavingsGoal {
  id: number;
  ownerUserId: number;
  ownerName?: string;
  name: string;
  targetCents: number;
  savedCents: number;
  cycle: string;
  perPeriodCents: number;
  startDate: string;
  endType: string;
  endDate?: string | null;
  icon?: string | null;
  color?: string | null;
  visibility: string;
  note?: string | null;
  status: string;
  periods?: SavingsPeriod[];
  deposits?: SavingsDeposit[];
}

export interface SavingsPeriod {
  id: number;
  goalId: number;
  periodKey: string;
  periodStart: string;
  periodEnd: string;
  targetCents: number;
  savedCents: number;
  status: string;
  manualStatus?: string | null;
  lockedAt?: number | null;
}

export interface SavingsDeposit {
  id: number;
  goalId: number;
  periodId?: number | null;
  entryId: number;
  depositorUserId: number;
  depositorName: string;
  amountCents: number;
  entryDate?: string;
  categoryName?: string;
  createdAt: number;
}

export interface RecurringTemplate {
  id: number;
  name: string;
  bookType: string;
  ownerUserId?: number | null;
  createdBy: number;
  createdByName?: string;
  direction: string;
  categoryId: number;
  categoryName?: string;
  amountCents: number;
  paymentMethod?: string | null;
  beneficiaryUserId?: number | null;
  recurUnit: string;
  intervalN: number;
  weekday?: number | null;
  dayOfMonth?: number | null;
  monthOfYear?: number | null;
  startDate: string;
  endType: string;
  endDate?: string | null;
  maxOccurrences?: number | null;
  autoPost: boolean;
  reminderOffsetDays: number;
  note?: string | null;
  status: string;
  pausedAt?: number | null;
  resumeFloorDate?: string | null;
  lastError?: string | null;
}

export interface BudgetMonthFestival {
  festivalKey: string;
  name: string;
  enabled: boolean;
  amountCents: number;
  spentCents: number;
}

export interface BudgetMonth {
  year: number;
  month: number;
  baseCents: number;
  baseSpentCents: number;
  festivalBudgetCents: number;
  festivalSpentCents: number;
  totalBudgetCents: number;
  totalSpentCents: number;
  festivals: BudgetMonthFestival[];
  ignoredFestivalMarks: number;
  isPast: boolean;
  isFuture: boolean;
}

export interface BudgetSettings {
  baseBudgetCents: number;
  enabled: boolean;
  remindersEnabled: boolean;
  favorInStats: boolean;
  excludedCategoryIds: number[];
  festivals: { festivalKey: string; name: string; isLunar: boolean; enabled: boolean; defaultAmountCents: number }[];
}

export interface CalendarBudget {
  enabled: boolean;
  hasBudget: boolean;
  totalBudgetCents?: number;
  totalSpentCents?: number;
  usedPercent?: number;
  overspent?: boolean;
  baseCents?: number;
  festivalBudgetCents?: number;
  festivals?: { festivalKey: string; name: string; enabled: boolean; amountCents: number; spentCents: number }[];
}

export interface CalendarSavings {
  goalId: number;
  goalName: string;
  periodKey: string;
  periodStart: string;
  periodEnd: string;
  targetCents: number;
  savedCents: number;
  status: string;
  color?: string | null;
  isStart: boolean;
  isEnd: boolean;
  viewingOthers: boolean;
}

export interface CalendarResponse {
  month: string;
  from: string;
  to: string;
  today: string;
  rangeLabel: string;
  days: { date: string; expenseCents: number; incomeCents: number; count: number }[];
  summary: { expenseCents: number; incomeCents: number; balanceCents: number };
  budget: CalendarBudget;
  savings: CalendarSavings[];
  exchanges?: FinanceEntry[];
}

export interface CalendarDayResponse {
  date: string;
  entries: FinanceEntry[];
  expenseCents: number;
  incomeCents: number;
  balanceCents: number;
  savings: { goalName: string; periodKey: string; targetCents: number; savedCents: number; status: string }[];
  exchanges?: FinanceEntry[];
}

export interface FinanceRecord {
  id: number;
  categoryKey: string;
  name: string;
  content: string;
  contentMasked?: boolean;
  note?: string | null;
  visibility: 'finance' | 'family';
  sortOrder: number;
  createdBy: number;
  updatedBy: number;
  createdAt: number;
  updatedAt: number;
  attachments?: FinanceAttachment[];
}

export interface AuditLogItem {
  id: number;
  actorUserId: number | null;
  actorName?: string;
  action: string;
  targetType: string;
  targetId: number | null;
  summary: string;
  metadata?: string;
  requestId?: string;
  createdAt: number;
}

export interface PartySummary {
  objectType: string;
  objectId: number;
  objectName: string;
  objectStatus: string;
  hasRecords: boolean;
  pendingReceivableCents: number;
  pendingPayableCents: number;
  pendingFavorInCents: number;
  pendingFavorCount: number;
  settledCount: number;
  records: FinanceEntry[];
}

export const financeApi = {
  meta: (month?: string) => api.get<FinanceMeta>('/finance/meta', { month }),
  entries: (query: Record<string, string | number | undefined>) =>
    api.get<{ items: FinanceEntry[]; nextCursor: string }>('/finance/entries', query),
  entry: (id: number) =>
    api.get<{ entry: FinanceEntry; savingsDeposits: { id: number; goalName: string; amountCents: number }[]; viewingOtherPersonal: boolean }>(`/finance/entries/${id}`),
  createEntry: (body: FinanceEntryInput, key?: string) => api.post<{ entry: FinanceEntry; todoFailures: { memberId: number; message: string }[] }>('/finance/entries', body, key),
  updateEntry: (id: number, body: Record<string, unknown>) => api.patch<{ entry: FinanceEntry; warnings: string[] }>(`/finance/entries/${id}`, body),
  deleteEntry: (id: number, body?: { reasonCode?: string; reasonText?: string }) =>
    request<void>(`/finance/entries/${id}`, { method: 'DELETE', body }),
  categories: () => api.get<{ items: FinanceCategory[] }>('/finance/categories'),
  createCategory: (body: Record<string, unknown>) => api.post<{ category: FinanceCategory }>('/finance/categories', body),
  updateCategory: (id: number, body: Record<string, unknown>) => api.patch<{ category: FinanceCategory }>(`/finance/categories/${id}`, body),
  deleteCategory: (id: number, migrateTo?: number) =>
    request<{ deleted: boolean; migratedEntries: number }>(`/finance/categories/${id}`, { method: 'DELETE', query: { migrateTo } }),
  saveCategoryPrefs: (items: { categoryId: number; pinned: boolean; sortOrder: number }[]) =>
    api.put('/finance/category-prefs', { items }),
  retryTodo: (id: number, body: { todoMembers: number[]; todoTitle?: string }) =>
    api.post<{ entry: FinanceEntry; createdTaskIds: number[]; failures: { memberId: number; message: string }[] }>(`/finance/entries/${id}/todo-links/retry`, body),
  deleteTodoLink: (id: number) => api.del<void>(`/finance/entry-todo-links/${id}`),
  manualSettle: (id: number) => api.post<{ entry: FinanceEntry }>(`/finance/entries/${id}/manual-settle`),
  cancelManualSettle: (id: number) => api.del<{ entry: FinanceEntry }>(`/finance/entries/${id}/manual-settle`),
  uploadAttachment: (entryId: number, file: File, clientKey = newKey()) => {
    const form = new FormData();
    form.append('file', file);
    form.append('clientKey', clientKey);
    return api.upload<{ attachment: FinanceAttachment }>(`/finance/entries/${entryId}/attachments`, form);
  },
  deleteAttachment: (id: number) => api.del<void>(`/finance/attachments/${id}`),
  templates: () => api.get<{ items: RecurringTemplate[] }>('/finance/recurring-templates'),
  createTemplate: (body: Record<string, unknown>) => api.post<{ template: RecurringTemplate; generatedCount: number }>('/finance/recurring-templates', body),
  updateTemplate: (id: number, body: Record<string, unknown>) => api.patch<{ template: RecurringTemplate }>(`/finance/recurring-templates/${id}`, body),
  deleteTemplate: (id: number) => api.del<void>(`/finance/recurring-templates/${id}`),
  templateOccurrences: (id: number, from?: string, to?: string) =>
    api.get<{ items: { date: string; periodKey: string; status: string; entryId?: number }[] }>(`/finance/recurring-templates/${id}/occurrences`, { from, to }),
  skipTemplate: (id: number, periodKey: string) => api.post(`/finance/recurring-templates/${id}/skip`, { periodKey }),
  pauseTemplate: (id: number) => api.post(`/finance/recurring-templates/${id}/pause`),
  resumeTemplate: (id: number) => api.post(`/finance/recurring-templates/${id}/resume`),
  budgetSettings: () => api.get<BudgetSettings>('/finance/budget/settings'),
  saveBudgetSettings: (body: Record<string, unknown>) => api.put<BudgetSettings>('/finance/budget/settings', body),
  budgetYear: (year: number) => api.get<{ year: number; months: BudgetMonth[]; canManage: boolean }>('/finance/budget', { year }),
  budgetMonth: (year: number, month: number) => api.get<{ month: BudgetMonth; canManage: boolean }>(`/finance/budget/${year}/${month}`),
  updateBudgetMonth: (year: number, month: number, body: Record<string, unknown>) =>
    api.patch<{ month: BudgetMonth }>(`/finance/budget/${year}/${month}`, body),
  savingsGoals: () => api.get<{ items: SavingsGoal[] }>('/finance/savings-goals'),
  savingsGoal: (id: number) => api.get<{ goal: SavingsGoal; viewingOthers: boolean }>(`/finance/savings-goals/${id}`),
  createSavingsGoal: (body: Record<string, unknown>) => api.post<{ goal: SavingsGoal }>('/finance/savings-goals', body),
  updateSavingsGoal: (id: number, body: Record<string, unknown>) => api.patch<{ goal: SavingsGoal }>(`/finance/savings-goals/${id}`, body),
  endSavingsGoal: (id: number) => api.post<{ goal: SavingsGoal }>(`/finance/savings-goals/${id}/end`),
  reopenSavingsGoal: (id: number) => api.post<{ goal: SavingsGoal }>(`/finance/savings-goals/${id}/reopen`),
  deleteSavingsGoal: (id: number) => api.del<void>(`/finance/savings-goals/${id}`),
  markSavingsPeriod: (id: number, periodKey: string, status: string) =>
    api.post<{ goal: SavingsGoal }>(`/finance/savings-goals/${id}/manual-mark`, { periodKey, status }),
  savingsPeriods: (id: number, year?: number) =>
    api.get<{ items: SavingsPeriod[]; summary: Record<string, number> }>(`/finance/savings-goals/${id}/periods`, { year }),
  savingsExportUrl: (id: number, year: number) => `/api/v1/finance/savings-goals/${id}/export.csv?year=${year}`,
  deleteSavingsDeposit: (id: number) => api.del<void>(`/finance/savings-deposits/${id}`),
  exchangeSummary: (query: Record<string, string | number | undefined>) =>
    api.get<{ items: PartySummary[]; total: Record<string, number>; loanYearStats: Record<string, number>; year: number }>('/finance/exchanges', query),
  exchangeObjects: (q?: string) =>
    api.get<{ users: { type: string; id: number; name: string; detail?: string; sameNameContact?: boolean }[]; contacts: { type: string; id: number; name: string; detail?: string }[] }>('/finance/exchange-objects', { q }),
  settleExchange: (body: { targetEntryId: number; sourceEntryIds?: number[]; manual?: boolean }) =>
    api.post<{ target: FinanceEntry; warnings: string[] }>('/finance/exchanges/settle', body),
  clearExchange: (targetEntryId: number, sourceEntryIds?: number[]) =>
    request<{ target: FinanceEntry }>(`/finance/exchanges/${targetEntryId}/links`, { method: 'DELETE', body: sourceEntryIds?.length ? { sourceEntryIds } : undefined }),
  records: (query: Record<string, string | number | undefined>) =>
    api.get<{ items: FinanceRecord[]; canWrite: boolean; canDelete: boolean }>('/finance/records', query),
  record: (id: number, reveal = false) => api.get<{ record: FinanceRecord; revealed: boolean }>(`/finance/records/${id}`, { reveal: reveal ? 1 : undefined }),
  recordCategories: () => api.get<{ items: { key: string; name: string; isDisabled: boolean; sortOrder: number }[] }>('/finance/record-categories'),
  updateRecordCategory: (key: string, body: { name?: string; isDisabled?: boolean; sortOrder?: number }) =>
    api.patch<{ items: { key: string; name: string; isDisabled: boolean; sortOrder: number }[] }>(`/finance/record-categories/${key}`, body),
  createRecord: (body: Record<string, unknown>) => api.post<{ record: FinanceRecord }>('/finance/records', body),
  updateRecord: (id: number, body: Record<string, unknown>) => api.patch<{ record: FinanceRecord }>(`/finance/records/${id}`, body),
  deleteRecord: (id: number) => api.del<void>(`/finance/records/${id}`),
  uploadRecordAttachment: (recordId: number, file: File) => {
    const form = new FormData();
    form.append('file', file);
    return api.upload<{ attachment: FinanceAttachment }>(`/finance/records/${recordId}/attachments`, form);
  },
  deleteRecordAttachment: (id: number) => api.del<void>(`/finance/record-attachments/${id}`),
  calendar: (query: Record<string, string | number | undefined>) => api.get<CalendarResponse>('/finance/calendar', query),
  calendarDay: (query: Record<string, string | number | undefined>) => api.get<CalendarDayResponse>('/finance/calendar/day', query),
  stats: (query: Record<string, string | number | undefined>) =>
    api.get<{
      scope: string;
      from: string;
      to: string;
      rangeLabel: string;
      summary: { expenseCents: number; incomeCents: number; balanceCents: number; avgPerDayExpenseCents: number; days: number };
      breakdown: { dimension: string; direction?: string; total: number; items: { key: string; name: string; amountCents: number; count: number; percent: number; children?: { name: string; amountCents: number; percent: number }[] }[] };
      trend: { key: string; label: string; expenseCents: number; incomeCents: number; prevExpenseCents?: number }[];
      compare?: Record<string, unknown>;
      top10: { entryId: number; date: string; categoryName: string; amountCents: number; merchant: string }[];
      memberContribution: { byCreator: { name: string; amountCents: number; percent: number }[]; byBeneficiary: { name: string; amountCents: number; percent: number }[] };
      tags: { items: { name: string; amountCents: number; percent: number }[]; taggedExpenseCents: number; untaggedExpenseCents: number };
      fixedSharePercent: number;
      favorInStats: boolean;
    }>('/finance/stats', query),
  exportEntriesUrl: (query: Record<string, string | number | undefined>) => {
    const params = new URLSearchParams();
    for (const [k, v] of Object.entries(query)) {
      if (v !== undefined && v !== '') params.set(k, String(v));
    }
    return `/api/v1/finance/entries/export.csv?${params.toString()}`;
  },
  exchangeExportUrl: (query: Record<string, string | number | undefined>) => {
    const params = new URLSearchParams();
    for (const [k, v] of Object.entries(query)) {
      if (v !== undefined && v !== '') params.set(k, String(v));
    }
    return `/api/v1/finance/exchanges/export.csv?${params.toString()}`;
  },
  auditLogs: (query: Record<string, string | number | undefined>) => api.get<{ items: AuditLogItem[]; total: number }>('/audit-logs', query),
  partySummary: (type: 'user' | 'contact', id: number, query?: Record<string, string | number | undefined>) =>
    api.get<{ summary: PartySummary; hasRecords: boolean }>(`/finance/parties/${type}/${id}/finance`, query),
  setMemberFinancePermission: (id: number, viewHousehold: boolean) =>
    request<{ userId: number; financeViewHousehold: boolean }>(`/family/members/${id}/finance-permission`, { method: 'PATCH', body: { viewHousehold } }),
};

export function newKeySafe(): string {
  return newKey();
}

export function formatYuan(cents: number, sign = false): string {
  const negative = cents < 0;
  const abs = Math.abs(cents);
  const yuan = Math.floor(abs / 100).toLocaleString('zh-CN');
  const frac = String(abs % 100).padStart(2, '0');
  const prefix = negative ? '-' : sign ? '+' : '';
  return `${prefix}¥${yuan}.${frac}`;
}

export function parseYuanToCents(raw: string): number {
  const cleaned = raw.replace(/[¥,\s]/g, '');
  if (!/^\d+(\.\d{0,2})?$/.test(cleaned)) return NaN;
  const [intPart, fracPart = ''] = cleaned.split('.');
  return Number(intPart) * 100 + Number((fracPart + '00').slice(0, 2));
}

export function maskContent(content: string): string {
  const runes = Array.from(content);
  if (runes.length <= 4) return '****';
  return '****' + runes.slice(-4).join('');
}
