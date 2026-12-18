import { defineStore } from 'pinia';
import { computed, reactive, ref } from 'vue';
import { ApiError } from '@/api/client';
import {
  healthApi,
  type HealthMeta,
  type HealthOverviewMember,
  type HealthRangeKey,
  type HealthRecordItem,
  type HealthSummary,
} from '@/api/health';

function messageOf(err: unknown): string {
  if (err instanceof ApiError) return err.message;
  if (err instanceof Error && err.message) return err.message;
  return '加载失败，请稍后重试';
}

const SELECTED_MEMBER_KEY = 'mymoments:health:selected-member';

function readSelectedMember(): number | null {
  if (typeof window === 'undefined') return null;
  const raw = window.localStorage.getItem(SELECTED_MEMBER_KEY);
  const value = raw ? Number(raw) : NaN;
  return Number.isInteger(value) && value > 0 ? value : null;
}

function writeSelectedMember(id: number | null): void {
  if (typeof window === 'undefined') return;
  if (id == null) {
    window.localStorage.removeItem(SELECTED_MEMBER_KEY);
    return;
  }
  window.localStorage.setItem(SELECTED_MEMBER_KEY, String(id));
}

export const useHealthStore = defineStore('health', () => {
  const meta = ref<HealthMeta | null>(null);
  const overview = ref<HealthOverviewMember[]>([]);
  const configVersion = ref('');
  const selectedMemberId = ref<number | null>(null);
  const range = ref<HealthRangeKey>('12m');
  const year = ref<number | null>(null);
  const summary = ref<HealthSummary | null>(null);
  const records = ref<HealthRecordItem[]>([]);
  const nextCursor = ref('');
  const settingsOpen = ref(false);

  const loading = reactive({ meta: false, overview: false, summary: false, records: false });
  const errors = reactive({ overview: '', summary: '', records: '' });

  const selectedMember = computed(
    () => overview.value.find((member) => member.id === selectedMemberId.value) ?? null,
  );
  const selfId = computed(() => meta.value?.self.id ?? null);

  let summaryToken = 0;
  let recordsToken = 0;

  async function loadMeta(): Promise<HealthMeta | null> {
    loading.meta = true;
    try {
      meta.value = await healthApi.meta();
      configVersion.value = meta.value.configVersion;
      return meta.value;
    } catch {
      return null;
    } finally {
      loading.meta = false;
    }
  }

  async function loadOverview(): Promise<void> {
    loading.overview = true;
    errors.overview = '';
    try {
      const response = await healthApi.overview();
      overview.value = response.members;
      configVersion.value = response.configVersion;
      const stillExists = overview.value.some((member) => member.id === selectedMemberId.value);
      if (!stillExists) {
        const stored = readSelectedMember();
        const restored = stored != null && overview.value.some((member) => member.id === stored) ? stored : null;
        selectedMemberId.value = restored ?? meta.value?.self.id ?? overview.value[0]?.id ?? null;
        writeSelectedMember(selectedMemberId.value);
      }
    } catch (err) {
      errors.overview = messageOf(err);
      overview.value = [];
    } finally {
      loading.overview = false;
    }
  }

  async function loadSummary(): Promise<void> {
    if (!selectedMemberId.value) {
      summary.value = null;
      return;
    }
    const token = (summaryToken += 1);
    loading.summary = true;
    errors.summary = '';
    try {
      const response = await healthApi.summary(selectedMemberId.value, range.value, year.value);
      if (token !== summaryToken) return;
      summary.value = response;
      if (response.configVersion) configVersion.value = response.configVersion;
    } catch (err) {
      if (token !== summaryToken) return;
      errors.summary = messageOf(err);
      summary.value = null;
    } finally {
      if (token === summaryToken) loading.summary = false;
    }
  }

  async function loadRecords(reset = true): Promise<void> {
    if (!selectedMemberId.value) return;
    const token = (recordsToken += 1);
    if (reset) {
      records.value = [];
      nextCursor.value = '';
    }
    loading.records = true;
    errors.records = '';
    try {
      const response = await healthApi.records(selectedMemberId.value, {
        range: range.value,
        year: year.value,
        cursor: reset ? '' : nextCursor.value,
        limit: 20,
      });
      if (token !== recordsToken) return;
      records.value = reset ? response.records : [...records.value, ...response.records];
      nextCursor.value = response.nextCursor;
    } catch (err) {
      if (token === recordsToken) errors.records = messageOf(err);
    } finally {
      if (token === recordsToken) loading.records = false;
    }
  }

  async function loadDetail(): Promise<void> {
    await Promise.all([loadSummary(), loadRecords()]);
  }

  async function selectMember(memberId: number): Promise<void> {
    if (selectedMemberId.value === memberId) return;
    selectedMemberId.value = memberId;
    writeSelectedMember(memberId);
    await loadDetail();
  }

  async function setRange(key: HealthRangeKey): Promise<void> {
    range.value = key;
    if (key === 'year' && year.value == null) {
      year.value = Number((meta.value?.today ?? '').slice(0, 4)) || new Date().getFullYear();
    }
    await loadDetail();
  }

  async function setYear(value: number): Promise<void> {
    year.value = value;
    range.value = 'year';
    await loadDetail();
  }

  async function initialize(): Promise<void> {
    await loadMeta();
    await loadOverview();
    await loadDetail();
  }

  async function reload(): Promise<void> {
    await loadOverview();
    await loadDetail();
  }

  function reset(): void {
    summaryToken += 1;
    recordsToken += 1;
    meta.value = null;
    overview.value = [];
    configVersion.value = '';
    selectedMemberId.value = null;
    summary.value = null;
    records.value = [];
    nextCursor.value = '';
    settingsOpen.value = false;
    errors.overview = '';
    errors.summary = '';
    errors.records = '';
    writeSelectedMember(null);
  }

  function openSettings(): void {
    settingsOpen.value = true;
  }

  function closeSettings(): void {
    settingsOpen.value = false;
  }

  return {
    meta,
    overview,
    configVersion,
    selectedMemberId,
    selectedMember,
    selfId,
    range,
    year,
    summary,
    records,
    nextCursor,
    settingsOpen,
    loading,
    errors,
    loadMeta,
    loadOverview,
    loadSummary,
    loadRecords,
    loadDetail,
    selectMember,
    setRange,
    setYear,
    initialize,
    reload,
    reset,
    openSettings,
    closeSettings,
  };
});
