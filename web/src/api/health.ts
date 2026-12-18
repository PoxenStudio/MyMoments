import { api } from '@/api/client';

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
};
