<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import AppButton from '@/components/base/AppButton.vue';
import AppConfirmDialog from '@/components/base/AppConfirmDialog.vue';
import AppDialog from '@/components/base/AppDialog.vue';
import AppErrorState from '@/components/base/AppErrorState.vue';
import AppField from '@/components/base/AppField.vue';
import AppInput from '@/components/base/AppInput.vue';
import AppLoading from '@/components/base/AppLoading.vue';
import AppSelect from '@/components/base/AppSelect.vue';
import AppStatusTag from '@/components/base/AppStatusTag.vue';
import { ApiError } from '@/api/client';
import {
  healthApi,
  type HealthAssessment,
  type HealthCheckinContext,
  type HealthConflictDetails,
  type HealthInputShape,
  type HealthRecordChange,
} from '@/api/health';
import { useHealthCheckinStore } from '@/stores/healthCheckin';
import { useHealthStore } from '@/stores/health';
import { useToastStore } from '@/stores/toast';
import { formatDateCN, todayISO } from '@/utils/chrono';
import { healthAgeText, healthGenderText, healthLevelLabel, healthLevelMeta } from '@/utils/health';

interface HealthFieldState {
  metricKey: string;
  name: string;
  unit: string;
  decimals: number;
  inputShape: HealthInputShape;
  subtypes: { key: string; label: string }[];
  value: string;
  secondary: string;
  subtype: string;
  initialValue: string;
  initialSecondary: string;
  initialSubtype: string;
}

interface FieldSnapshot {
  value: string;
  secondary: string;
  subtype: string;
}

const checkin = useHealthCheckinStore();
const health = useHealthStore();
const toast = useToastStore();

const loading = ref(false);
const loadError = ref('');
const context = ref<HealthCheckinContext | null>(null);
const fields = reactive<Record<string, HealthFieldState>>({});
const assessments = ref<Record<string, HealthAssessment>>({});
const serverFieldErrors = ref<Record<string, string>>({});
const assessing = ref(false);
const assessError = ref('');
const saving = ref(false);
const conflict = ref<HealthConflictDetails | null>(null);
const deleted = ref(false);
const emptyRecord = ref(false);
const confirmDelete = ref(false);
const deleting = ref(false);
const weightUnit = ref<'kg' | 'jin'>('kg');
const dateDraft = ref('');
const today = ref(todayISO());
const formError = ref('');

let assessTimer: number | undefined;
let assessController: AbortController | undefined;
let loadedKey = '';

const open = computed({
  get: () => checkin.open,
  set: (value: boolean) => {
    if (!value) checkin.close();
  },
});

const isEdit = computed(() => context.value?.source === 'existing' && context.value.recordId != null);
const member = computed(() => context.value?.member ?? null);
const title = computed(() => (isEdit.value ? '编辑健康记录' : '健康打卡'));
const orderFields = computed(() => (context.value?.order ?? [])
  .map((key) => fields[key])
  .filter((field): field is HealthFieldState => Boolean(field)));

const sourceHint = computed(() => {
  if (!context.value) return '';
  if (isEdit.value) return '这一天已有记录，修改后只覆盖你改动的指标。';
  if (context.value.source === 'previous' && context.value.sourceDate) {
    return `已带出 ${formatDateCN(context.value.sourceDate)} 的记录，按当天情况改一改即可。`;
  }
  return '只填一项也可以，未填的指标不会保存。';
});

watch(() => [checkin.open, checkin.memberId, checkin.date] as const, ([isOpen]) => {
  if (!isOpen) {
    loadedKey = '';
    clearAssessTimer();
    assessController?.abort();
    return;
  }
  const key = `${checkin.memberId ?? ''}|${checkin.date}`;
  if (key === loadedKey) return;
  loadedKey = key;
  resetState();
  void load();
});

function resetState(): void {
  context.value = null;
  Object.keys(fields).forEach((key) => delete fields[key]);
  assessments.value = {};
  serverFieldErrors.value = {};
  loadError.value = '';
  assessError.value = '';
  conflict.value = null;
  deleted.value = false;
  emptyRecord.value = false;
  formError.value = '';
  weightUnit.value = 'kg';
  dateDraft.value = checkin.date || todayISO();
}

function messageOf(err: unknown): string {
  if (err instanceof ApiError) return err.message;
  if (err instanceof Error && err.message) return err.message;
  return '加载失败，请稍后重试';
}

async function load(): Promise<void> {
  const targetMember = checkin.memberId ?? health.selfId ?? health.meta?.self.id ?? null;
  if (!targetMember) {
    loadError.value = '暂时无法确定要打卡的成员';
    return;
  }
  loading.value = true;
  loadError.value = '';
  conflict.value = null;
  deleted.value = false;
  emptyRecord.value = false;
  formError.value = '';
  serverFieldErrors.value = {};
  clearAssessTimer();
  assessController?.abort();
  try {
    if (!health.meta) await health.loadMeta();
    if (!health.meta) {
      loadError.value = '暂时无法加载健康配置，请稍后重试';
      return;
    }
    const requested = dateDraft.value || checkin.date || todayISO();
    const response = await healthApi.checkinContext(targetMember, requested);
    context.value = response;
    dateDraft.value = response.date;
    today.value = health.meta?.today ?? response.date;
    applyContext(response);
    scheduleAssess(0);
  } catch (err) {
    loadError.value = messageOf(err);
    context.value = null;
  } finally {
    loading.value = false;
  }
}

function metricFor(key: string) {
  return health.meta?.metrics.find((metric) => metric.key === key) ?? null;
}

function unitLabel(metricKey: string, unit: string): string {
  return metricKey === 'weight' && unit === 'kg' ? '公斤' : unit;
}

function applyContext(response: HealthCheckinContext, keep?: Record<string, FieldSnapshot>): void {
  const valueByKey = new Map(response.values.map((value) => [value.metricKey, value]));
  Object.keys(fields).forEach((key) => delete fields[key]);
  for (const key of response.order) {
    const metric = metricFor(key);
    if (!metric) continue;
    const value = valueByKey.get(key);
    const subtype = value?.subtype || (key === 'blood_glucose' ? response.lastGlucoseSubtype || 'fasting' : '');
    fields[key] = {
      metricKey: key,
      name: metric.name,
      unit: unitLabel(key, metric.unit),
      decimals: metric.decimals,
      inputShape: metric.inputShape,
      subtypes: metric.subtypes,
      value: value?.value ?? '',
      secondary: value?.secondary ?? '',
      subtype,
      initialValue: value?.value ?? '',
      initialSecondary: value?.secondary ?? '',
      initialSubtype: subtype,
    };
  }
  if (keep) {
    for (const [key, snapshot] of Object.entries(keep)) {
      const field = fields[key];
      if (!field) continue;
      field.value = snapshot.value;
      field.secondary = snapshot.secondary;
      field.subtype = snapshot.subtype;
    }
  }
}

function snapshotFields(): Record<string, FieldSnapshot> {
  const snapshot: Record<string, FieldSnapshot> = {};
  for (const field of orderFields.value) {
    snapshot[field.metricKey] = { value: field.value, secondary: field.secondary, subtype: field.subtype };
  }
  return snapshot;
}

function formatNumber(value: number, decimals: number): string {
  return value.toFixed(Math.min(Math.max(decimals, 0), 2));
}

function inputValue(field: HealthFieldState): string {
  if (field.metricKey === 'weight' && weightUnit.value === 'jin' && field.value.trim() !== '') {
    const value = Number(field.value);
    if (Number.isFinite(value)) return formatNumber(value * 2, field.decimals);
  }
  return field.value;
}

function setInputValue(field: HealthFieldState, raw: string): void {
  if (field.metricKey === 'weight' && weightUnit.value === 'jin') {
    const value = Number(raw);
    field.value = raw.trim() === '' || !Number.isFinite(value) ? '' : formatNumber(value / 2, field.decimals);
  } else {
    field.value = raw;
  }
  scheduleAssess();
}

function setSecondary(field: HealthFieldState, raw: string): void {
  field.secondary = raw;
  scheduleAssess();
}

function setSubtype(field: HealthFieldState, raw: string): void {
  field.subtype = raw;
  scheduleAssess();
}

function switchWeightUnit(unit: 'kg' | 'jin'): void {
  weightUnit.value = unit;
}

function placeholderFor(field: HealthFieldState): string {
  if (field.metricKey === 'height') return '如 130.5';
  if (field.metricKey === 'weight') return weightUnit.value === 'kg' ? '如 30.8' : '如 61.6';
  if (field.metricKey === 'vision') return '如 5.0';
  return field.decimals > 0 ? `如 12.${'0'.repeat(field.decimals)}` : '如 12';
}

function subtypeOptions(field: HealthFieldState): { value: string; label: string }[] {
  return field.subtypes.map((subtype) => ({ value: subtype.key, label: subtype.label }));
}

function isDirty(field: HealthFieldState): boolean {
  if (field.value.trim() === '') return field.initialValue.trim() !== '';
  if (field.value !== field.initialValue || field.secondary !== field.initialSecondary) return true;
  return field.inputShape === 'typed_single' && field.subtype !== field.initialSubtype;
}

function buildDrafts() {
  return orderFields.value
    .filter((field) => field.value.trim() !== '')
    .map((field) => ({
      metricKey: field.metricKey,
      value: field.value.trim(),
      secondary: field.inputShape === 'dual' ? field.secondary.trim() || undefined : undefined,
      subtype: field.inputShape === 'typed_single' ? field.subtype : undefined,
    }));
}

function scheduleAssess(delay = 300): void {
  clearAssessTimer();
  const drafts = buildDrafts();
  if (drafts.length === 0) {
    assessments.value = {};
    assessError.value = '';
    return;
  }
  assessTimer = window.setTimeout(() => {
    void runAssess(drafts);
  }, delay);
}

function clearAssessTimer(): void {
  if (assessTimer) {
    window.clearTimeout(assessTimer);
    assessTimer = undefined;
  }
}

async function runAssess(drafts: ReturnType<typeof buildDrafts>): Promise<void> {
  if (!context.value) return;
  assessController?.abort();
  const controller = new AbortController();
  assessController = controller;
  assessing.value = true;
  assessError.value = '';
  try {
    const response = await healthApi.assess(context.value.member.id, context.value.date, drafts, controller.signal);
    if (controller.signal.aborted) return;
    const map: Record<string, HealthAssessment> = {};
    for (const item of response.items) map[item.metricKey] = item;
    assessments.value = map;
  } catch (err) {
    if (err instanceof DOMException && err.name === 'AbortError') return;
    assessError.value = '暂时无法预览判定，保存后会显示结果。';
  } finally {
    if (assessController === controller) {
      assessing.value = false;
      assessController = undefined;
    }
  }
}

function assessmentFor(field: HealthFieldState): HealthAssessment | undefined {
  return assessments.value[field.metricKey];
}

function assessLevel(field: HealthFieldState) {
  return assessmentFor(field)?.level ?? 'unjudged';
}

function assessDirection(field: HealthFieldState) {
  return assessmentFor(field)?.direction ?? 'none';
}

function fieldError(field: HealthFieldState, name: 'value' | 'secondary' | 'subtype'): string {
  const server = serverFieldErrors.value[`${field.metricKey}.${name}`];
  if (server) return server;
  const assessment = assessmentFor(field);
  const issue = assessment?.fieldErrors.find((item) => item.field === name);
  return issue?.reason ?? '';
}

function metricName(key: string): string {
  return metricFor(key)?.name ?? key;
}

function metricNames(keys: string[]): string {
  return keys.map(metricName).join('、');
}

function buildChanges(): HealthRecordChange[] {
  const changes: HealthRecordChange[] = [];
  for (const field of orderFields.value) {
    if (isEdit.value && !isDirty(field)) continue;
    const value = field.value.trim();
    if (value === '') {
      if (isEdit.value && field.initialValue.trim() !== '') {
        changes.push({ metricKey: field.metricKey, action: 'clear' });
      }
      continue;
    }
    changes.push({
      metricKey: field.metricKey,
      action: 'set',
      value,
      secondary: field.inputShape === 'dual' ? field.secondary.trim() : undefined,
      subtype: field.inputShape === 'typed_single' ? field.subtype : undefined,
    });
  }
  return changes;
}

function changeDate(value: string): void {
  if (!value || value === dateDraft.value) return;
  dateDraft.value = value;
  checkin.date = value;
}

function applyFieldErrors(fieldsList: { field: string; reason: string }[]): void {
  const map: Record<string, string> = {};
  for (const issue of fieldsList) {
    map[issue.field] = issue.reason;
  }
  serverFieldErrors.value = map;
}

async function save(): Promise<void> {
  const current = context.value;
  if (!current || saving.value) return;
  formError.value = '';
  serverFieldErrors.value = {};
  const changes = buildChanges();
  if (changes.length === 0) {
    toast.push(isEdit.value ? '没有需要保存的改动' : '请至少填写一项');
    return;
  }
  saving.value = true;
  try {
    const payload = {
      recordDate: current.date,
      baseVersion: isEdit.value ? current.version : 0,
      baseValues: isEdit.value
        ? current.values.map((value) => ({
          metricKey: value.metricKey,
          value: value.value,
          secondary: value.secondary,
          subtype: value.subtype,
        }))
        : [],
      changes,
    };
    const response = isEdit.value && current.recordId != null
      ? await healthApi.updateRecord(current.member.id, current.recordId, payload)
      : await healthApi.createRecord(current.member.id, payload);
    toast.push(response.record.recordDate === today.value ? '今日健康记录已保存' : '健康记录已保存');
    checkin.notifySaved();
    checkin.close();
    void health.reload();
  } catch (err) {
    await handleSaveError(err);
  } finally {
    saving.value = false;
  }
}

async function handleSaveError(err: unknown): Promise<void> {
  if (err instanceof ApiError) {
    if (err.code === 'health.version_conflict') {
      const details = err.details as HealthConflictDetails | undefined;
      if (details && details.latestRecord) {
        conflict.value = details;
        return;
      }
    }
    if (err.code === 'health.record_deleted') {
      deleted.value = true;
      return;
    }
    if (err.code === 'health.empty_record_use_delete') {
      emptyRecord.value = true;
      return;
    }
    if (err.code === 'validation.invalid_field') {
      applyFieldErrors(err.fields);
      formError.value = err.message;
      return;
    }
    formError.value = err.message;
    return;
  }
  formError.value = err instanceof Error ? err.message : '保存失败，请重试';
}

async function applyLatest(keepMine: boolean): Promise<void> {
  const snapshot = keepMine ? snapshotFields() : undefined;
  conflict.value = null;
  await load();
  if (snapshot && context.value) {
    applyContext(context.value, snapshot);
    scheduleAssess(0);
  }
}

function recreate(): void {
  const current = context.value;
  if (!current) return;
  const snapshot = snapshotFields();
  context.value = {
    ...current,
    source: 'none',
    recordId: null,
    version: 0,
    values: [],
    canDelete: false,
  };
  applyContext(context.value, snapshot);
  deleted.value = false;
  emptyRecord.value = false;
  conflict.value = null;
  scheduleAssess(0);
}

async function remove(): Promise<void> {
  const current = context.value;
  if (!current?.recordId) return;
  deleting.value = true;
  try {
    await healthApi.deleteRecord(current.member.id, current.recordId, current.version);
    toast.push('健康记录已删除');
    checkin.notifySaved();
    checkin.close();
    void health.reload();
  } catch (err) {
    if (err instanceof ApiError && err.code === 'health.record_deleted') {
      toast.push('这条记录已被家人删除');
      checkin.notifySaved();
      checkin.close();
      void health.reload();
      return;
    }
    if (err instanceof ApiError && err.code === 'health.version_conflict') {
      toast.error('记录刚被家人更新，已为你刷新');
      await load();
      return;
    }
    toast.error(err instanceof Error ? err.message : '删除失败，请重试');
  } finally {
    deleting.value = false;
    confirmDelete.value = false;
  }
}
</script>

<template>
  <AppDialog v-model="open" :title="title" size="md" :close-on-backdrop="false">
    <AppLoading v-if="loading" :rows="5" label="正在加载打卡信息" />
    <AppErrorState v-else-if="loadError" :description="loadError" @retry="load()" />
    <form v-else-if="context" class="checkin" @submit.prevent="save">
      <header class="checkin__head">
        <div class="checkin__who">
          <p class="checkin__member">
            {{ member?.displayName }}
            <span>{{ [healthGenderText(member?.gender), healthAgeText(member?.ageYears ?? null)].filter(Boolean).join(' · ') }}</span>
          </p>
          <p class="checkin__hint">{{ sourceHint }}</p>
        </div>
        <AppField label="记录日期" for-id="health-checkin-date">
          <AppInput
            id="health-checkin-date"
            type="date"
            :model-value="dateDraft"
            :max="today"
            @update:model-value="changeDate"
          />
        </AppField>
      </header>

      <div v-if="deleted" class="checkin__alert" role="alert">
        <span>这条记录已被家人删除。</span>
        <AppButton size="sm" variant="outline" @click="recreate">按当前内容重新新建</AppButton>
      </div>

      <div v-if="conflict" class="checkin__conflict" role="alert">
        <h3>{{ conflict.reason === 'record_exists' ? '这一天已经有记录了' : '这条记录刚被家人更新过' }}</h3>
        <p v-if="conflict.otherChangedKeys.length">其他人改动了：{{ metricNames(conflict.otherChangedKeys) }}</p>
        <p v-if="conflict.overlapKeys.length" class="checkin__conflict-overlap">
          与你的修改重叠：{{ metricNames(conflict.overlapKeys) }}，继续前请确认。
        </p>
        <ul v-if="conflict.latestRecord" class="checkin__conflict-values">
          <li v-for="value in conflict.latestRecord.values" :key="value.metricKey">
            <span>{{ metricName(value.metricKey) }}</span>
            <span>{{ value.value }}{{ value.secondary ? `/${value.secondary}` : '' }} {{ unitLabel(value.metricKey, value.unit) }}</span>
          </li>
        </ul>
        <div class="checkin__conflict-actions">
          <AppButton size="sm" variant="outline" @click="applyLatest(false)">查看最新记录</AppButton>
          <AppButton size="sm" @click="applyLatest(true)">保留我的修改</AppButton>
        </div>
      </div>

      <div v-if="emptyRecord" class="checkin__alert" role="alert">
        <span>记录已清空，需要删除这条记录。</span>
        <AppButton size="sm" variant="danger" @click="confirmDelete = true">删除记录</AppButton>
      </div>

      <div class="checkin__fields">
        <div v-for="field in orderFields" :key="field.metricKey" class="checkin__field">
          <div class="checkin__field-label">
            <label
              v-if="field.inputShape !== 'dual'"
              :for="`checkin-field-${field.metricKey}`"
              class="checkin__field-name"
            >{{ field.name }}<span v-if="field.unit" class="checkin__unit">{{ field.unit }}</span></label>
            <span v-else class="checkin__field-name">{{ field.name }}<span v-if="field.unit" class="checkin__unit">{{ field.unit }}</span></span>
            <div v-if="field.metricKey === 'weight'" class="checkin__unit-toggle" role="group" aria-label="体重单位">
              <button type="button" :aria-pressed="weightUnit === 'kg'" :class="{ 'is-active': weightUnit === 'kg' }" @click="switchWeightUnit('kg')">公斤</button>
              <button type="button" :aria-pressed="weightUnit === 'jin'" :class="{ 'is-active': weightUnit === 'jin' }" @click="switchWeightUnit('jin')">斤</button>
            </div>
          </div>
          <div v-if="field.inputShape === 'dual'" class="checkin__dual">
            <AppInput
              :model-value="field.value"
              inputmode="decimal"
              placeholder="收缩压"
              :aria-label="`${field.name}收缩压`"
              :invalid="!!fieldError(field, 'value')"
              @update:model-value="setInputValue(field, $event)"
            />
            <span class="checkin__slash">/</span>
            <AppInput
              :model-value="field.secondary"
              inputmode="decimal"
              placeholder="舒张压"
              :aria-label="`${field.name}舒张压`"
              :invalid="!!fieldError(field, 'secondary')"
              @update:model-value="setSecondary(field, $event)"
            />
          </div>
          <div v-else class="checkin__single">
            <AppInput
              :id="`checkin-field-${field.metricKey}`"
              :model-value="inputValue(field)"
              inputmode="decimal"
              :placeholder="placeholderFor(field)"
              :invalid="!!fieldError(field, 'value')"
              @update:model-value="setInputValue(field, $event)"
            />
            <AppSelect
              v-if="field.inputShape === 'typed_single'"
              :model-value="field.subtype"
              :options="subtypeOptions(field)"
              :aria-label="`${field.name}测量条件`"
              @update:model-value="setSubtype(field, $event)"
            />
          </div>
          <p v-if="fieldError(field, 'value') || fieldError(field, 'secondary')" class="checkin__error">
            {{ fieldError(field, 'value') || fieldError(field, 'secondary') }}
          </p>
          <div v-else-if="assessmentFor(field)" class="checkin__assess">
            <AppStatusTag :tone="healthLevelMeta[assessLevel(field)].tone">
              {{ healthLevelLabel(assessLevel(field), assessDirection(field)) }}
            </AppStatusTag>
            <span v-if="assessmentFor(field)?.bmi" class="checkin__bmi">BMI {{ assessmentFor(field)?.bmi }}</span>
            <p v-if="assessmentFor(field)?.prompt" class="checkin__prompt">{{ assessmentFor(field)?.prompt }}</p>
          </div>
        </div>
      </div>
      <p v-if="assessError" class="checkin__assess-error">{{ assessError }}</p>
      <p v-if="formError" class="checkin__error" role="alert">{{ formError }}</p>
    </form>
    <template #footer>
      <div class="checkin__footer">
        <AppButton v-if="isEdit && context?.canDelete" variant="ghost" @click="confirmDelete = true">删除记录</AppButton>
        <span class="checkin__footer-spacer" />
        <AppButton variant="ghost" @click="checkin.close()">取消</AppButton>
        <AppButton :loading="saving" :disabled="loading || !context" @click="save">
          {{ isEdit ? '保存修改' : '保存打卡' }}
        </AppButton>
      </div>
    </template>
  </AppDialog>

  <AppConfirmDialog
    v-model="confirmDelete"
    title="删除这条记录？"
    message="删除后这一天的健康记录会消失，且不会撤回已发送的提醒。"
    danger
    confirm-text="删除"
    :loading="deleting"
    @confirm="remove"
  />
</template>

<style scoped>
.checkin {
  display: flex;
  flex-direction: column;
  gap: var(--at-space-4);
}

.checkin__head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--at-space-4);
  flex-wrap: wrap;
}

.checkin__who {
  flex: 1;
  min-width: 160px;
}

.checkin__member {
  font-size: var(--at-text-body-sm);
  color: var(--at-color-ink);
  font-weight: 500;
}

.checkin__member span {
  margin-left: 6px;
  font-size: var(--at-text-caption);
  font-weight: 400;
  color: var(--at-color-muted);
}

.checkin__hint {
  margin-top: 4px;
  font-size: var(--at-text-caption);
  color: var(--at-color-muted);
  line-height: 1.6;
}

.checkin__fields {
  display: grid;
  gap: var(--at-space-3);
}

.checkin__field {
  display: flex;
  flex-direction: column;
  gap: var(--at-space-2);
  padding: var(--at-space-3);
  border: 1px solid var(--at-color-hairline);
  border-radius: var(--at-radius-md);
  background: var(--at-bg-canvas-soft);
}

.checkin__field-label {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--at-space-2);
  font-size: var(--at-text-caption);
  font-weight: 500;
  color: var(--at-text-primary);
}

.checkin__unit {
  margin-left: 4px;
  font-weight: 400;
  color: var(--at-color-muted);
}

.checkin__unit-toggle {
  display: inline-flex;
  padding: var(--at-space-1);
  border-radius: var(--at-radius-pill);
  background: var(--at-bg-surface-strong);
}

.checkin__unit-toggle button {
  min-width: var(--at-touch-min);
  min-height: 36px;
  padding: var(--at-space-1) var(--at-space-3);
  border-radius: var(--at-radius-pill);
  font-size: var(--at-text-micro);
  color: var(--at-color-muted);
}

.checkin__unit-toggle button.is-active {
  background: var(--at-bg-surface);
  color: var(--at-color-ink);
  box-shadow: var(--at-shadow-xs);
}

.checkin__single {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(110px, 140px);
  gap: var(--at-space-2);
}

.checkin__single > :only-child {
  grid-column: 1 / -1;
}

.checkin__dual {
  display: flex;
  align-items: center;
  gap: var(--at-space-2);
}

.checkin__slash {
  color: var(--at-color-muted);
}

.checkin__assess {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: var(--at-space-2);
}

.checkin__bmi {
  font-size: var(--at-text-micro);
  color: var(--at-color-muted);
}

.checkin__prompt {
  flex-basis: 100%;
  font-size: var(--at-text-caption);
  color: var(--at-color-body);
  line-height: 1.6;
}

.checkin__error,
.checkin__assess-error {
  font-size: var(--at-text-caption);
  color: var(--at-color-danger);
}

.checkin__assess-error {
  color: var(--at-color-muted);
}

.checkin__alert,
.checkin__conflict {
  display: flex;
  flex-direction: column;
  gap: var(--at-space-2);
  padding: var(--at-space-3);
  border-radius: var(--at-radius-md);
  background: var(--at-color-warning-soft);
  font-size: var(--at-text-caption);
  color: var(--at-color-body);
}

.checkin__conflict h3 {
  font-size: var(--at-text-body-sm);
  color: var(--at-color-ink);
}

.checkin__conflict-overlap {
  color: var(--at-color-danger);
}

.checkin__conflict-values {
  display: grid;
  gap: 4px;
  margin: 0;
  padding: 0;
  list-style: none;
  font-variant-numeric: tabular-nums;
}

.checkin__conflict-values li {
  display: flex;
  justify-content: space-between;
  gap: var(--at-space-3);
}

.checkin__conflict-actions {
  display: flex;
  justify-content: flex-end;
  gap: var(--at-space-2);
}

.checkin__alert {
  flex-direction: row;
  align-items: center;
  justify-content: space-between;
}

.checkin__footer {
  display: flex;
  align-items: center;
  gap: var(--at-space-2);
  width: 100%;
}

.checkin__footer-spacer {
  flex: 1;
}

@media (max-width: 640px) {
  .checkin__head {
    flex-direction: column;
  }

  .checkin__head > :last-child {
    width: 100%;
  }

  .checkin__single {
    grid-template-columns: 1fr;
  }
}
</style>
