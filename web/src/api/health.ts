import { api, request } from '@/api/client';

export type HealthLevel = 'normal' | 'attention' | 'recheck' | 'unjudged';
export type HealthDirection = 'low' | 'high' | 'none';
export type HealthInputShape = 'single' | 'dual' | 'typed_single';
export type HealthRangeKey = 'month' | '3m' | '6m' | '12m' | 'year' | 'all';

export interface HealthSubtype {
  key: string;
  label: string;
}

export interface HealthMetricMeta {
  id: number;
  key: string;
  scope: 'builtin' | 'custom';
  name: string;
  unit: string;
  decimals: number;
  inputShape: HealthInputShape;
  subtypes: HealthSubtype[];
  isCore: boolean;
  enabled: boolean;
}

export interface HealthPriority {
  group: string;
  orderedKeys: string[];
  primaryCount: number;
}

export interface HealthAgeBand {
  key: string;
  minAge: number;
  maxAge: number | null;
}

export interface HealthSelf {
  id: number;
  displayName: string;
  role: string;
}

export interface HealthMeta {
  configVersion: string;
  today: string;
  self: HealthSelf;
  metrics: HealthMetricMeta[];
  priority: HealthPriority[];
  ageBands: HealthAgeBand[];
}

export interface HealthCurrentValue {
  value: string;
  unit: string;
  level: HealthLevel;
  direction: HealthDirection;
  recordDate: string;
  bmi?: string;
}

export interface HealthOverviewMember {
  id: number;
  displayName: string;
  avatarKey: string | null;
  relation: string | null;
  gender: 'male' | 'female' | null;
  birthDate: string | null;
  ageYears: number | null;
  profileComplete: boolean;
  latestRecordDate: string | null;
  current: {
    height: HealthCurrentValue | null;
    weight: HealthCurrentValue | null;
    vision: HealthCurrentValue | null;
  };
}

export interface HealthOverviewResponse {
  configVersion: string;
  members: HealthOverviewMember[];
}

export interface HealthRange {
  key: HealthRangeKey;
  from: string | null;
  to: string | null;
  label: string;
}

export interface HealthReferenceBand {
  series: string;
  min?: string;
  max?: string;
  label: string;
}

export interface HealthChartPoint {
  recordDate: string;
  value: string;
  secondary?: string;
  subtype?: string;
  bmi?: string;
  level: HealthLevel;
  direction: HealthDirection;
}

export interface HealthChartLatest {
  recordDate: string;
  value: string;
  secondary?: string;
  subtype?: string;
  bmi?: string;
  bmiLevel?: string;
  usedHeightDate?: string;
  level: HealthLevel;
  direction: HealthDirection;
  prompt: string;
}

export interface HealthChart {
  metricKey: string;
  metricId: number;
  name: string;
  unit: string;
  decimals: number;
  inputShape: HealthInputShape;
  bandNote: string | null;
  referenceBands: HealthReferenceBand[] | null;
  truncated: boolean;
  latest: HealthChartLatest;
  points: HealthChartPoint[];
}

export interface HealthSummaryMember {
  id: number;
  displayName: string;
  gender: 'male' | 'female' | null;
  birthDate: string | null;
  ageYears: number | null;
  profileComplete: boolean;
}

export interface HealthSummary {
  member: HealthSummaryMember;
  range: HealthRange;
  configVersion: string;
  hasAnyRecords: boolean;
  rangeHasData: boolean;
  truncated: boolean;
  charts: HealthChart[];
}

export interface HealthRecordValue {
  metricKey: string;
  name: string;
  value: string;
  secondary?: string;
  unit: string;
  subtype?: string;
  level: HealthLevel;
  direction: HealthDirection;
}

export interface HealthUserRef {
  id: number;
  displayName: string;
}

export interface HealthRecordItem {
  id: number;
  recordDate: string;
  version: number;
  updatedAt: number;
  createdBy: HealthUserRef;
  updatedBy: HealthUserRef;
  canEdit: boolean;
  canDelete: boolean;
  values: HealthRecordValue[];
}

export interface HealthRecordsResponse {
  range: HealthRange;
  records: HealthRecordItem[];
  nextCursor: string;
}

export interface HealthSelfToday {
  date: string;
  hasRecord: boolean;
}

export interface HealthCheckinMember {
  id: number;
  displayName: string;
  gender: 'male' | 'female' | null;
  birthDate: string | null;
  ageYears: number | null;
  status: string;
}

export interface HealthCheckinValue {
  metricKey: string;
  value: string;
  secondary?: string;
  subtype?: string;
}

export interface HealthCheckinContext {
  member: HealthCheckinMember;
  date: string;
  configVersion: string;
  group: string;
  order: string[];
  primaryCount: number;
  source: 'none' | 'previous' | 'existing';
  sourceDate: string | null;
  recordId: number | null;
  version: number;
  values: HealthCheckinValue[];
  lastGlucoseSubtype: string;
  canEdit: boolean;
  canDelete: boolean;
}

export interface HealthDraft {
  metricKey: string;
  value: string;
  secondary?: string;
  subtype?: string;
}

export interface HealthFieldError {
  field: string;
  reason: string;
}

export interface HealthAssessment {
  metricKey: string;
  valueValid: boolean;
  fieldErrors: HealthFieldError[];
  level: HealthLevel;
  direction: HealthDirection;
  unjudgedReason?: string;
  rangeText: string;
  prompt: string;
  bmi: string | null;
  bmiLevel: string | null;
  usedHeightDate: string | null;
}

export interface HealthAssessResponse {
  configVersion: string;
  stale: boolean;
  items: HealthAssessment[];
}

export interface HealthRecordChange {
  metricKey: string;
  action: 'set' | 'clear';
  value?: string;
  secondary?: string;
  subtype?: string;
}

export interface HealthRecordBaseValue {
  metricKey: string;
  value: string;
  secondary?: string;
  subtype?: string;
}

export interface HealthRecordWritePayload {
  recordDate: string;
  baseVersion: number;
  baseValues: HealthRecordBaseValue[];
  changes: HealthRecordChange[];
}

export interface HealthRecordWriteResponse {
  record: HealthRecordItem;
  evaluations: {
    metricKey: string;
    level: HealthLevel;
    direction: HealthDirection;
    prompt: string;
    rangeText: string;
    bmi: string | null;
    bmiLevel: string | null;
    usedHeightDate: string | null;
  }[];
  configVersion: string;
}

export interface HealthConflictDetails {
  reason: 'record_exists' | 'version_mismatch';
  latestVersion: number;
  myChangedKeys: string[];
  otherChangedKeys: string[];
  overlapKeys: string[];
  latestRecord: {
    id: number;
    recordDate: string;
    version: number;
    updatedBy: HealthUserRef;
    values: { metricKey: string; value: string; secondary?: string; unit: string; subtype?: string }[];
  } | null;
}

export interface HealthRecordDeletedDetails {
  memberId: number;
  recordDate: string;
}

export interface HealthRuleConfig {
  ruleId: number;
  ruleType: string;
  ageMin: number | null;
  ageMax: number | null;
  sex: string;
  subtype: string | null;
  editable: boolean;
  isOverride: boolean;
  rangeText: string;
  sourceNote: string;
  currentParams: Record<string, unknown>;
  defaultParams: Record<string, unknown>;
}

export interface HealthConfigMetric extends HealthMetricMeta {
  sortOrder: number;
  rules: HealthRuleConfig[];
}

export interface HealthPriorityConfig {
  group: string;
  orderedKeys: string[];
  primaryCount: number;
  defaultOrder: string[];
  defaultPrimaryCount: number;
  updatedAt: number;
}

export interface HealthCustomMetric {
  id: number;
  key: string;
  name: string;
  unit: string;
  decimals: number;
  enabled: boolean;
  sortOrder: number;
  normalMin: string | null;
  normalMax: string | null;
  lowPrompt: string;
  highPrompt: string;
  hasHistoryValues: boolean;
  unitLocked: boolean;
  createdAt: number;
  updatedAt: number;
}

export interface HealthReminderConfig {
  enabled: boolean;
  recipientUserIds: number[];
  recipients: { id: number; displayName: string; relation: string | null; active: boolean }[];
  pausedNoRecipients: boolean;
  updatedBy: { id: number; displayName: string; relation: string | null; active: boolean } | null;
  updatedAt: number;
}

export interface HealthPromptTemplate {
  ageGroup: string;
  level: string;
  direction: string;
  condition: string;
  metricKey?: string;
  template: string;
}

export interface HealthConfig {
  configVersion: string;
  metrics: HealthConfigMetric[];
  priorities: HealthPriorityConfig[];
  standards: { version: string; source: string; availableTables: string[]; readonly: boolean };
  prompts: { version: string; readonly: boolean; preview: HealthPromptTemplate[] };
  customMetrics: HealthCustomMetric[];
  reminder: HealthReminderConfig;
}

export interface HealthCustomMetricPayload {
  name?: string;
  unit?: string;
  decimals?: number;
  normalMin?: string;
  normalMax?: string;
  lowPrompt?: string;
  highPrompt?: string;
  enabled?: boolean;
  sortOrder?: number;
  clearNormalRange?: boolean;
}

export interface HealthReminderTarget {
  memberId: number;
  recordDate: string;
  memberName: string;
  memberActive: boolean;
}

export interface HealthPriorityPayload {
  group: string;
  orderedKeys: string[];
  primaryCount: number;
}

const memberPath = (memberId: number, suffix: string): string => `/health/members/${memberId}${suffix}`;

export const healthApi = {
  meta(signal?: AbortSignal): Promise<HealthMeta> {
    return api.get<HealthMeta>('/health/meta', undefined, signal);
  },
  overview(signal?: AbortSignal): Promise<HealthOverviewResponse> {
    return api.get<HealthOverviewResponse>('/health/overview', undefined, signal);
  },
  selfToday(signal?: AbortSignal): Promise<HealthSelfToday> {
    return api.get<HealthSelfToday>('/health/self/today', undefined, signal);
  },
  summary(memberId: number, range: HealthRangeKey, year: number | null, signal?: AbortSignal): Promise<HealthSummary> {
    return api.get<HealthSummary>(memberPath(memberId, '/summary'), { range, year }, signal);
  },
  records(
    memberId: number,
    params: { range: HealthRangeKey; year: number | null; cursor?: string; limit?: number },
    signal?: AbortSignal,
  ): Promise<HealthRecordsResponse> {
    return api.get<HealthRecordsResponse>(memberPath(memberId, '/records'), {
      range: params.range,
      year: params.year,
      cursor: params.cursor,
      limit: params.limit,
    }, signal);
  },
  checkinContext(memberId: number, date: string, signal?: AbortSignal): Promise<HealthCheckinContext> {
    return api.get<HealthCheckinContext>(memberPath(memberId, '/checkin-context'), { date }, signal);
  },
  assess(memberId: number, recordDate: string, drafts: HealthDraft[], signal?: AbortSignal): Promise<HealthAssessResponse> {
    return request<HealthAssessResponse>('/health/assess', {
      method: 'POST',
      body: { memberId, recordDate, draft: drafts },
      signal,
    });
  },
  createRecord(memberId: number, payload: HealthRecordWritePayload, idempotencyKey?: string): Promise<HealthRecordWriteResponse> {
    return api.post<HealthRecordWriteResponse>(memberPath(memberId, '/records'), payload, idempotencyKey);
  },
  updateRecord(memberId: number, recordId: number, payload: HealthRecordWritePayload, idempotencyKey?: string): Promise<HealthRecordWriteResponse> {
    return api.patch<HealthRecordWriteResponse>(`${memberPath(memberId, '/records')}/${recordId}`, payload, idempotencyKey);
  },
  deleteRecord(memberId: number, recordId: number, baseVersion: number): Promise<void> {
    return api.del<void>(`${memberPath(memberId, '/records')}/${recordId}`, { baseVersion });
  },
  config(signal?: AbortSignal): Promise<HealthConfig> {
    return api.get<HealthConfig>('/health/config', undefined, signal);
  },
  toggleMetric(key: string, enabled: boolean): Promise<{ configVersion: string }> {
    return api.patch<{ configVersion: string }>(`/health/config/metrics/${encodeURIComponent(key)}`, { enabled });
  },
  saveRule(ruleId: number, params: Record<string, unknown>): Promise<{ configVersion: string }> {
    return api.put<{ configVersion: string }>(`/health/config/standard-rules/${ruleId}`, { params });
  },
  restoreDefaults(scope: 'rules' | 'priority' | 'all'): Promise<{ configVersion: string }> {
    return api.post<{ configVersion: string }>('/health/config/restore-defaults', { scope });
  },
  savePriority(groups: HealthPriorityPayload[]): Promise<{ configVersion: string }> {
    return api.put<{ configVersion: string }>('/health/config/priority', { groups });
  },
  createCustomMetric(payload: HealthCustomMetricPayload): Promise<{ configVersion: string; metricId: number }> {
    return api.post<{ configVersion: string; metricId: number }>('/health/config/custom-metrics', payload);
  },
  updateCustomMetric(id: number, payload: HealthCustomMetricPayload): Promise<{ configVersion: string }> {
    return api.patch<{ configVersion: string }>(`/health/config/custom-metrics/${id}`, payload);
  },
  deleteCustomMetric(id: number): Promise<void> {
    return api.del<void>(`/health/config/custom-metrics/${id}`);
  },
  reorderCustomMetrics(metricIds: number[]): Promise<{ configVersion: string }> {
    return api.put<{ configVersion: string }>('/health/config/custom-metrics/order', { metricIds });
  },
  saveReminder(payload: { enabled: boolean; recipientUserIds: number[] }): Promise<{ reminder: HealthReminderConfig }> {
    return api.put<{ reminder: HealthReminderConfig }>('/health/config/reminder', payload);
  },
  reminderTarget(logId: number): Promise<HealthReminderTarget> {
    return api.get<HealthReminderTarget>(`/health/reminder-logs/${logId}/target`);
  },
};
