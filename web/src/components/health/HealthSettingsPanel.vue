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
  type HealthConfig,
  type HealthConfigMetric,
  type HealthCustomMetric,
  type HealthPriorityPayload,
  type HealthPromptTemplate,
} from '@/api/health';
import { useHealthStore } from '@/stores/health';
import { useFamilyStore } from '@/stores/family';
import { useToastStore } from '@/stores/toast';

type SettingsTab = 'metrics' | 'order' | 'custom' | 'rules' | 'reminder';

interface BandDraft {
  level: string;
  direction: string;
  min: string;
  max: string;
  minInclusive: boolean;
  maxInclusive: boolean;
  readOnlyConditions: boolean;
}

interface RuleDraft {
  ruleId: number;
  metricKey: string;
  metricName: string;
  label: string;
  rangeText: string;
  bands: BandDraft[];
  readOnly: boolean;
}

interface CustomDraft {
  name: string;
  unit: string;
  decimals: number;
  normalMin: string;
  normalMax: string;
  lowPrompt: string;
  highPrompt: string;
  enabled: boolean;
}

const store = useHealthStore();
const family = useFamilyStore();
const toast = useToastStore();

const config = ref<HealthConfig | null>(null);
const loading = ref(false);
const loadError = ref('');
const tab = ref<SettingsTab>('metrics');
const savingKey = ref('');
const priorityDraft = ref<HealthPriorityPayload[]>([]);
const ruleDrafts = ref<RuleDraft[]>([]);
const reminderDraft = reactive({ enabled: false, recipientUserIds: [] as number[] });
const customDrafts = reactive<Record<number, CustomDraft>>({});
const deleteTarget = ref<HealthCustomMetric | null>(null);
const deleting = ref(false);
const newMetric = reactive<CustomDraft>({
  name: '',
  unit: '',
  decimals: 1,
  normalMin: '',
  normalMax: '',
  lowPrompt: '',
  highPrompt: '',
  enabled: true,
});

const open = computed({
  get: () => store.settingsOpen,
  set: (value: boolean) => {
    if (value) store.openSettings();
    else store.closeSettings();
  },
});

const groupLabels: Record<string, string> = {
  child: '儿童青少年',
  young: '中青年',
  middle_aged: '中老年',
  general: '通用',
};

const metricToggles = computed(() => config.value?.metrics.filter((metric) => metric.scope === 'builtin') ?? []);
const customMetrics = computed(() => (config.value?.customMetrics ?? []).slice().sort((a, b) => a.sortOrder - b.sortOrder));

watch(() => store.settingsOpen, (value) => {
  if (value) {
    tab.value = 'metrics';
    void family.load();
    void loadConfig();
  }
});

function messageOf(err: unknown): string {
  if (err instanceof ApiError) return err.message;
  if (err instanceof Error && err.message) return err.message;
  return '操作失败，请稍后重试';
}

async function loadConfig(): Promise<void> {
  loading.value = true;
  loadError.value = '';
  try {
    config.value = await healthApi.config();
    buildDrafts(config.value);
  } catch (err) {
    loadError.value = messageOf(err);
    config.value = null;
  } finally {
    loading.value = false;
  }
}

function buildDrafts(source: HealthConfig): void {
  reminderDraft.enabled = source.reminder.enabled;
  reminderDraft.recipientUserIds = [...source.reminder.recipientUserIds];
  priorityDraft.value = source.priorities.map((priority) => ({
    group: priority.group,
    orderedKeys: [...priority.orderedKeys],
    primaryCount: priority.primaryCount,
  }));
  ruleDrafts.value = [];
  for (const metric of source.metrics) {
    if (metric.scope !== 'builtin') continue;
    for (const rule of metric.rules) {
      if (!rule.editable) continue;
      const rawBands = Array.isArray(rule.currentParams.bands)
        ? rule.currentParams.bands as Record<string, unknown>[]
        : [];
      const bands: BandDraft[] = rawBands.map((band) => ({
        level: String(band.level ?? ''),
        direction: String(band.direction ?? ''),
        min: band.min == null ? '' : String(band.min),
        max: band.max == null ? '' : String(band.max),
        minInclusive: band.minInclusive !== false,
        maxInclusive: band.maxInclusive !== false,
        readOnlyConditions: Array.isArray(band.conditions) && band.conditions.length > 0,
      }));
      ruleDrafts.value.push({
        ruleId: rule.ruleId,
        metricKey: metric.key,
        metricName: metric.name,
        label: [rule.ageMin == null && rule.ageMax == null ? '全年龄' : `${rule.ageMin ?? 0}–${rule.ageMax ?? '不限'} 岁`, rule.sex === 'any' ? '全部性别' : rule.sex === 'male' ? '男' : '女'].join(' · '),
        rangeText: rule.rangeText,
        bands,
        readOnly: bands.some((band) => band.readOnlyConditions),
      });
    }
  }
  for (const metric of source.customMetrics) {
    customDrafts[metric.id] = {
      name: metric.name,
      unit: metric.unit,
      decimals: metric.decimals,
      normalMin: metric.normalMin ?? '',
      normalMax: metric.normalMax ?? '',
      lowPrompt: metric.lowPrompt,
      highPrompt: metric.highPrompt,
      enabled: metric.enabled,
    };
  }
}

async function refreshAll(): Promise<void> {
  await loadConfig();
  await store.loadMeta();
  void store.reload();
}

async function toggleBuiltin(metric: HealthConfigMetric): Promise<void> {
  if (metric.isCore) return;
  savingKey.value = metric.key;
  try {
    await healthApi.toggleMetric(metric.key, !metric.enabled);
    toast.push(`${metric.name}已${metric.enabled ? '停用' : '启用'}`);
    await refreshAll();
  } catch (err) {
    toast.error(messageOf(err));
  } finally {
    savingKey.value = '';
  }
}

function moveKeyInGroup(groupIndex: number, keyIndex: number, offset: number): void {
  const group = priorityDraft.value[groupIndex];
  if (!group) return;
  const target = keyIndex + offset;
  if (target < 0 || target >= group.orderedKeys.length) return;
  const keys = [...group.orderedKeys];
  [keys[keyIndex], keys[target]] = [keys[target], keys[keyIndex]];
  group.orderedKeys = keys;
}

async function savePriorities(): Promise<void> {
  savingKey.value = 'priority';
  try {
    await healthApi.savePriority(priorityDraft.value);
    toast.push('指标排序已保存');
    await refreshAll();
  } catch (err) {
    toast.error(messageOf(err));
  } finally {
    savingKey.value = '';
  }
}

async function restoreDefaults(scope: 'rules' | 'priority'): Promise<void> {
  savingKey.value = `restore-${scope}`;
  try {
    await healthApi.restoreDefaults(scope);
    toast.push(scope === 'rules' ? '默认阈值已恢复' : '默认排序已恢复');
    await refreshAll();
  } catch (err) {
    toast.error(messageOf(err));
  } finally {
    savingKey.value = '';
  }
}

function metricName(key: string): string {
  return config.value?.metrics.find((metric) => metric.key === key)?.name ?? key;
}

function toggleReminderRecipient(id: number): void {
  const index = reminderDraft.recipientUserIds.indexOf(id);
  if (index >= 0) {
    reminderDraft.recipientUserIds = reminderDraft.recipientUserIds.filter((item) => item !== id);
    return;
  }
  reminderDraft.recipientUserIds = [...reminderDraft.recipientUserIds, id];
}

async function saveReminder(): Promise<void> {
  if (reminderDraft.enabled && !reminderDraft.recipientUserIds.length) {
    toast.error('开启提醒时至少选择一位接收人');
    return;
  }
  savingKey.value = 'reminder';
  try {
    const result = await healthApi.saveReminder({
      enabled: reminderDraft.enabled,
      recipientUserIds: reminderDraft.recipientUserIds,
    });
    if (config.value) config.value.reminder = result.reminder;
    toast.push(reminderDraft.enabled ? '超范围提醒已开启' : '超范围提醒已关闭');
  } catch (err) {
    toast.error(messageOf(err));
  } finally {
    savingKey.value = '';
  }
}

async function saveRule(draft: RuleDraft): Promise<void> {
  savingKey.value = `rule-${draft.ruleId}`;
  try {
    const bands = draft.bands.map((band) => {
      const out: Record<string, unknown> = { level: band.level, direction: band.direction };
      if (band.min !== '') {
        out.min = Number(band.min);
        out.minInclusive = band.minInclusive;
      }
      if (band.max !== '') {
        out.max = Number(band.max);
        out.maxInclusive = band.maxInclusive;
      }
      return out;
    });
    await healthApi.saveRule(draft.ruleId, { bands });
    toast.push(`${draft.metricName}阈值已保存`);
    await refreshAll();
  } catch (err) {
    toast.error(messageOf(err));
  } finally {
    savingKey.value = '';
  }
}

async function createCustomMetric(): Promise<void> {
  savingKey.value = 'custom-new';
  try {
    await healthApi.createCustomMetric({ ...newMetric });
    toast.push('自定义指标已添加');
    newMetric.name = '';
    newMetric.unit = '';
    newMetric.normalMin = '';
    newMetric.normalMax = '';
    newMetric.lowPrompt = '';
    newMetric.highPrompt = '';
    await refreshAll();
  } catch (err) {
    toast.error(messageOf(err));
  } finally {
    savingKey.value = '';
  }
}

async function saveCustomMetric(metric: HealthCustomMetric): Promise<void> {
  const draft = customDrafts[metric.id];
  if (!draft) return;
  savingKey.value = `custom-${metric.id}`;
  try {
    await healthApi.updateCustomMetric(metric.id, { ...draft });
    toast.push(`${draft.name || metric.name}已保存`);
    await refreshAll();
  } catch (err) {
    toast.error(messageOf(err));
  } finally {
    savingKey.value = '';
  }
}

async function toggleCustomMetric(metric: HealthCustomMetric): Promise<void> {
  savingKey.value = `custom-${metric.id}`;
  try {
    await healthApi.updateCustomMetric(metric.id, { enabled: !metric.enabled });
    toast.push(`${metric.name}已${metric.enabled ? '停用' : '启用'}`);
    await refreshAll();
  } catch (err) {
    toast.error(messageOf(err));
  } finally {
    savingKey.value = '';
  }
}

async function moveCustomMetric(index: number, offset: number): Promise<void> {
  const list = customMetrics.value;
  const target = index + offset;
  if (target < 0 || target >= list.length) return;
  const ids = list.map((metric) => metric.id);
  [ids[index], ids[target]] = [ids[target], ids[index]];
  savingKey.value = 'custom-order';
  try {
    await healthApi.reorderCustomMetrics(ids);
    await refreshAll();
  } catch (err) {
    toast.error(messageOf(err));
  } finally {
    savingKey.value = '';
  }
}

async function removeCustomMetric(): Promise<void> {
  const target = deleteTarget.value;
  if (!target) return;
  deleting.value = true;
  try {
    await healthApi.deleteCustomMetric(target.id);
    toast.push(`${target.name}已删除`);
    deleteTarget.value = null;
    await refreshAll();
  } catch (err) {
    toast.error(messageOf(err));
  } finally {
    deleting.value = false;
  }
}

const decimalsOptions = [
  { value: '0', label: '整数' },
  { value: '1', label: '1 位小数' },
  { value: '2', label: '2 位小数' },
];

const primaryCountOptions = Array.from({ length: 6 }, (_, index) => ({
  value: String(index + 1),
  label: `${index + 1} 项`,
}));

function levelLabel(level: string): string {
  if (level === 'normal') return '正常';
  if (level === 'attention') return '需关注';
  if (level === 'recheck') return '建议复查';
  return level;
}

function levelTone(level: string): 'neutral' | 'success' | 'warning' | 'danger' {
  if (level === 'normal') return 'success';
  if (level === 'attention') return 'warning';
  if (level === 'recheck') return 'danger';
  return 'neutral';
}

function directionLabel(direction: string): string {
  if (direction === 'low') return '偏低';
  if (direction === 'high') return '偏高';
  return '区间';
}

function promptMeta(prompt: HealthPromptTemplate): string {
  return [
    groupLabels[prompt.ageGroup] ?? prompt.ageGroup,
    levelLabel(prompt.level),
    prompt.direction === 'none' ? '' : directionLabel(prompt.direction),
    prompt.metricKey ? metricName(prompt.metricKey) : '',
    prompt.condition === 'first' ? '首次' : prompt.condition === 'consecutive' ? '连续异常' : prompt.condition === 'improved' ? '好转' : '',
  ].filter((item) => item !== '').join(' · ');
}
</script>

<template>
  <AppDialog v-model="open" title="健康设置" size="lg" :close-on-backdrop="false">
    <AppLoading v-if="loading" :rows="6" label="正在加载健康配置" />
    <AppErrorState v-else-if="loadError" :description="loadError" @retry="loadConfig()" />
    <div v-else-if="config" class="settings">
      <div class="settings__tabs" role="group" aria-label="健康设置分类">
        <button type="button" :aria-pressed="tab === 'metrics'" :class="{ 'is-active': tab === 'metrics' }" @click="tab = 'metrics'">指标</button>
        <button type="button" :aria-pressed="tab === 'order'" :class="{ 'is-active': tab === 'order' }" @click="tab = 'order'">排序</button>
        <button type="button" :aria-pressed="tab === 'custom'" :class="{ 'is-active': tab === 'custom' }" @click="tab = 'custom'">自定义指标</button>
        <button type="button" :aria-pressed="tab === 'rules'" :class="{ 'is-active': tab === 'rules' }" @click="tab = 'rules'">标准范围</button>
        <button type="button" :aria-pressed="tab === 'reminder'" :class="{ 'is-active': tab === 'reminder' }" @click="tab = 'reminder'">提醒</button>
      </div>

      <section v-if="tab === 'metrics'" class="settings__section">
        <p class="settings__hint">身高、体重、视力固定启用；其余内置指标可随时停用，停用后不计入打卡与图表，历史值会保留。</p>
        <ul class="settings__list">
          <li v-for="metric in metricToggles" :key="metric.key" class="settings__row">
            <div>
              <strong>{{ metric.name }}</strong>
              <span class="settings__meta">{{ metric.unit || '无单位' }} · {{ metric.decimals }} 位小数</span>
            </div>
            <span v-if="metric.isCore" class="settings__fixed">固定启用</span>
            <AppButton
              v-else
              size="sm"
              :variant="metric.enabled ? 'outline' : 'primary'"
              :loading="savingKey === metric.key"
              @click="toggleBuiltin(metric)"
            >
              {{ metric.enabled ? '停用' : '启用' }}
            </AppButton>
          </li>
        </ul>
        <div class="settings__actions">
          <AppButton
            size="sm"
            variant="ghost"
            :loading="savingKey === 'restore-rules'"
            @click="restoreDefaults('rules')"
          >
            恢复默认阈值
          </AppButton>
          <AppButton
            size="sm"
            variant="ghost"
            :loading="savingKey === 'restore-priority'"
            @click="restoreDefaults('priority')"
          >
            恢复默认排序
          </AppButton>
        </div>
        <p class="settings__source">
          标准表 {{ config.standards.version }} · {{ config.standards.source }}（只读）；话术 {{ config.prompts.version }}（只读）
        </p>
        <details class="settings__prompts">
          <summary>话术预览（只读，{{ config.prompts.preview.length }} 条）</summary>
          <ul>
            <li v-for="(prompt, index) in config.prompts.preview" :key="index">
              <p class="settings__prompt-meta">{{ promptMeta(prompt) }}</p>
              <p class="settings__prompt-text">{{ prompt.template }}</p>
            </li>
          </ul>
        </details>
      </section>

      <section v-else-if="tab === 'order'" class="settings__section">
        <p class="settings__hint">按成员年龄选择分组，决定打卡字段和图表顺序；默认展开数量为图表与打卡前几项。</p>
        <div v-for="(group, groupIndex) in priorityDraft" :key="group.group" class="settings__group">
          <header class="settings__group-head">
            <strong>{{ groupLabels[group.group] ?? group.group }}</strong>
            <div class="settings__group-actions">
              <AppSelect
                :model-value="String(group.primaryCount)"
                :options="primaryCountOptions"
                aria-label="默认展开数量"
                @update:model-value="group.primaryCount = Number($event)"
              />
            </div>
          </header>
          <ol class="settings__order">
            <li v-for="(key, keyIndex) in group.orderedKeys" :key="key">
              <span>{{ metricName(key) }}</span>
              <span class="settings__order-actions">
                <button type="button" class="settings__icon-btn" aria-label="上移指标" @click="moveKeyInGroup(groupIndex, keyIndex, -1)">↑</button>
                <button type="button" class="settings__icon-btn" aria-label="下移指标" @click="moveKeyInGroup(groupIndex, keyIndex, 1)">↓</button>
              </span>
            </li>
          </ol>
        </div>
        <div class="settings__actions">
          <AppButton size="sm" :loading="savingKey === 'priority'" @click="savePriorities">保存排序</AppButton>
        </div>
      </section>

      <section v-else-if="tab === 'custom'" class="settings__section">
        <p class="settings__hint">自定义指标最多 20 个；产生历史值后单位锁定，且只能停用不能删除。</p>
        <ul class="settings__list">
          <li v-for="(metric, index) in customMetrics" :key="metric.id" class="settings__custom">
            <div class="settings__custom-head">
              <strong>{{ metric.name }}</strong>
              <span class="settings__meta">{{ metric.key }} · {{ metric.hasHistoryValues ? '已有历史值' : '暂无历史值' }}</span>
              <span class="settings__order-actions">
                <button type="button" class="settings__icon-btn" aria-label="上移指标" @click="moveCustomMetric(index, -1)">↑</button>
                <button type="button" class="settings__icon-btn" aria-label="下移指标" @click="moveCustomMetric(index, 1)">↓</button>
              </span>
            </div>
            <div v-if="customDrafts[metric.id]" class="settings__custom-grid">
              <AppField label="名称" :for-id="`custom-name-${metric.id}`">
                <AppInput :id="`custom-name-${metric.id}`" v-model="customDrafts[metric.id].name" />
              </AppField>
              <AppField label="单位" :for-id="`custom-unit-${metric.id}`" :hint="metric.unitLocked ? '已有历史值，单位不可修改' : ''">
                <AppInput :id="`custom-unit-${metric.id}`" v-model="customDrafts[metric.id].unit" :disabled="metric.unitLocked" />
              </AppField>
              <AppField label="小数位" :for-id="`custom-decimals-${metric.id}`">
                <AppSelect
                  :model-value="String(customDrafts[metric.id].decimals ?? 1)"
                  :options="decimalsOptions"
                  @update:model-value="customDrafts[metric.id].decimals = Number($event)"
                />
              </AppField>
              <AppField label="正常下限" :for-id="`custom-min-${metric.id}`">
                <AppInput :id="`custom-min-${metric.id}`" v-model="customDrafts[metric.id].normalMin" inputmode="decimal" />
              </AppField>
              <AppField label="正常上限" :for-id="`custom-max-${metric.id}`">
                <AppInput :id="`custom-max-${metric.id}`" v-model="customDrafts[metric.id].normalMax" inputmode="decimal" />
              </AppField>
              <AppField label="偏低补充句" :for-id="`custom-low-${metric.id}`">
                <AppInput :id="`custom-low-${metric.id}`" v-model="customDrafts[metric.id].lowPrompt" />
              </AppField>
              <AppField label="偏高补充句" :for-id="`custom-high-${metric.id}`">
                <AppInput :id="`custom-high-${metric.id}`" v-model="customDrafts[metric.id].highPrompt" />
              </AppField>
            </div>
            <div class="settings__custom-actions">
              <AppButton size="sm" variant="outline" :loading="savingKey === `custom-${metric.id}`" @click="toggleCustomMetric(metric)">
                {{ metric.enabled ? '停用' : '启用' }}
              </AppButton>
              <AppButton size="sm" :loading="savingKey === `custom-${metric.id}`" @click="saveCustomMetric(metric)">保存</AppButton>
              <AppButton
                size="sm"
                variant="ghost"
                :disabled="metric.hasHistoryValues"
                @click="deleteTarget = metric"
              >
                删除
              </AppButton>
            </div>
          </li>
        </ul>
        <p v-if="!customMetrics.length" class="settings__hint">还没有自定义指标。</p>

        <div class="settings__new">
          <h3>新增指标</h3>
          <div class="settings__custom-grid">
            <AppField label="名称" for-id="custom-new-name">
              <AppInput id="custom-new-name" v-model="newMetric.name" placeholder="如 腰围" />
            </AppField>
            <AppField label="单位" for-id="custom-new-unit" hint="最多 6 个字符，可留空">
              <AppInput id="custom-new-unit" v-model="newMetric.unit" placeholder="如 cm" />
            </AppField>
            <AppField label="小数位" for-id="custom-new-decimals">
              <AppSelect
                :model-value="String(newMetric.decimals ?? 1)"
                :options="decimalsOptions"
                @update:model-value="newMetric.decimals = Number($event)"
              />
            </AppField>
            <AppField label="正常下限" for-id="custom-new-min" hint="可只填一端">
              <AppInput id="custom-new-min" v-model="newMetric.normalMin" inputmode="decimal" />
            </AppField>
            <AppField label="正常上限" for-id="custom-new-max">
              <AppInput id="custom-new-max" v-model="newMetric.normalMax" inputmode="decimal" />
            </AppField>
            <AppField label="偏低补充句" for-id="custom-new-low">
              <AppInput id="custom-new-low" v-model="newMetric.lowPrompt" />
            </AppField>
            <AppField label="偏高补充句" for-id="custom-new-high">
              <AppInput id="custom-new-high" v-model="newMetric.highPrompt" />
            </AppField>
          </div>
          <div class="settings__actions">
            <AppButton size="sm" :loading="savingKey === 'custom-new'" @click="createCustomMetric">添加指标</AppButton>
          </div>
        </div>
      </section>

      <section v-else-if="tab === 'rules'" class="settings__section">
        <p class="settings__hint">只展示可调整的固定阈值；儿童青少年标准表与查表类规则只读。保存后立即影响新记录的判定。</p>
        <div v-for="draft in ruleDrafts" :key="draft.ruleId" class="settings__rule">
          <header class="settings__rule-head">
            <div>
              <strong>{{ draft.metricName }}</strong>
              <span class="settings__meta">{{ draft.label }} · {{ draft.rangeText }}</span>
            </div>
            <span v-if="draft.readOnly" class="settings__fixed">组合阈值只读</span>
            <AppButton
              v-else
              size="sm"
              :loading="savingKey === `rule-${draft.ruleId}`"
              @click="saveRule(draft)"
            >
              保存
            </AppButton>
          </header>
          <div v-if="draft.readOnly" class="settings__bands">
            <p v-for="(band, index) in draft.bands" :key="index" class="settings__band-readonly">
              {{ levelLabel(band.level) }} · {{ directionLabel(band.direction) }}（收缩压/舒张压组合）
            </p>
          </div>
          <div v-else class="settings__bands">
            <div v-for="(band, index) in draft.bands" :key="index" class="settings__band">
              <AppStatusTag :tone="levelTone(band.level)">{{ levelLabel(band.level) }}</AppStatusTag>
              <span class="settings__band-direction">{{ directionLabel(band.direction) }}</span>
              <AppInput v-model="band.min" inputmode="decimal" placeholder="下限" aria-label="下限" />
              <span class="settings__band-sep">–</span>
              <AppInput v-model="band.max" inputmode="decimal" placeholder="上限" aria-label="上限" />
            </div>
          </div>
        </div>
        <p v-if="!ruleDrafts.length" class="settings__hint">当前没有可调整的固定阈值。</p>
      </section>

      <section v-else class="settings__section">
        <p class="settings__hint">开启后，家人打卡出现超范围指标时，会向选中的家庭成员发送站内通知；操作者本人不会收到自己的提醒。同一位成员同一天只提醒一次。</p>
        <div class="settings__row">
          <div>
            <strong id="health-reminder-label">超范围提醒</strong>
            <span class="settings__meta">{{ reminderDraft.enabled ? '已开启' : '已关闭' }}</span>
          </div>
          <button
            type="button"
            role="switch"
            :aria-checked="reminderDraft.enabled"
            aria-labelledby="health-reminder-label"
            class="settings__switch"
            :class="{ 'is-on': reminderDraft.enabled }"
            @click="reminderDraft.enabled = !reminderDraft.enabled"
          >
            <span />
          </button>
        </div>
        <div class="settings__recipients">
          <p class="settings__field-label">接收成员</p>
          <label v-for="member in family.activeMembers" :key="member.id" class="settings__recipient">
            <input
              type="checkbox"
              :checked="reminderDraft.recipientUserIds.includes(member.id)"
              @change="toggleReminderRecipient(member.id)"
            />
            <span>{{ member.displayName }}</span>
            <span v-if="member.relation" class="settings__meta">{{ member.relation }}</span>
          </label>
          <p v-if="!family.activeMembers.length" class="settings__hint">还没有有效成员。</p>
        </div>
        <div class="settings__actions">
          <AppButton size="sm" :loading="savingKey === 'reminder'" @click="saveReminder">保存提醒设置</AppButton>
        </div>
        <p v-if="config.reminder.pausedNoRecipients" class="settings__warning">当前已开启但没有有效接收人，提醒处于暂停状态。</p>
      </section>
    </div>

    <template #footer>
      <div class="settings__footer">
        <span />
        <AppButton variant="ghost" @click="store.closeSettings()">关闭</AppButton>
      </div>
    </template>
  </AppDialog>

  <AppConfirmDialog
    :model-value="deleteTarget !== null"
    title="删除这个自定义指标？"
    :message="deleteTarget ? `${deleteTarget.name} 会从打卡与图表中消失；只有没有历史值的指标可以删除。` : ''"
    danger
    confirm-text="删除"
    :loading="deleting"
    @update:model-value="(value) => { if (!value) deleteTarget = null }"
    @confirm="removeCustomMetric"
  />
</template>

<style scoped>
.settings {
  display: flex;
  flex-direction: column;
  gap: var(--at-space-4);
}

.settings__tabs {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 4px;
  padding: 4px;
  border-radius: var(--at-radius-pill);
  background: var(--at-bg-surface-strong);
}

.settings__tabs button {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  min-height: var(--at-touch-min);
  padding: 0 4px;
  border-radius: var(--at-radius-pill);
  font-size: var(--at-text-caption);
  color: var(--at-color-muted);
  white-space: nowrap;
}

.settings__tabs button.is-active {
  background: var(--at-bg-surface);
  color: var(--at-color-ink);
  box-shadow: var(--at-shadow-xs);
}

.settings__section {
  display: flex;
  flex-direction: column;
  gap: var(--at-space-3);
}

.settings__hint {
  font-size: var(--at-text-caption);
  color: var(--at-color-muted);
  line-height: 1.6;
}

.settings__list {
  display: flex;
  flex-direction: column;
  gap: var(--at-space-2);
  margin: 0;
  padding: 0;
  list-style: none;
}

.settings__row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--at-space-3);
  padding: var(--at-space-2) 0;
  border-bottom: 1px solid var(--at-color-hairline);
}

.settings__row:last-child {
  border-bottom: 0;
}

.settings__row strong,
.settings__group-head strong,
.settings__custom-head strong,
.settings__rule-head strong {
  font-size: var(--at-text-body-sm);
  color: var(--at-color-ink);
}

.settings__meta {
  display: block;
  margin-top: 2px;
  font-size: var(--at-text-micro);
  color: var(--at-color-muted);
}

.settings__fixed {
  font-size: var(--at-text-micro);
  color: var(--at-color-muted);
}

.settings__actions {
  display: flex;
  justify-content: flex-end;
  gap: var(--at-space-2);
  flex-wrap: wrap;
}

.settings__source {
  font-size: var(--at-text-micro);
  color: var(--at-color-muted);
}

.settings__prompts {
  border-top: 1px solid var(--at-color-hairline);
  padding-top: var(--at-space-2);
}

.settings__prompts summary {
  cursor: pointer;
  font-size: var(--at-text-caption);
  color: var(--at-color-body);
}

.settings__prompts ul {
  display: flex;
  flex-direction: column;
  gap: var(--at-space-2);
  max-height: 220px;
  overflow-y: auto;
  margin: var(--at-space-2) 0 0;
  padding: 0;
  list-style: none;
}

.settings__prompts li {
  padding: var(--at-space-2);
  border-radius: var(--at-radius-sm);
  background: var(--at-bg-canvas-soft);
}

.settings__prompt-meta {
  font-size: var(--at-text-micro);
  color: var(--at-color-muted);
}

.settings__prompt-text {
  margin-top: 2px;
  font-size: var(--at-text-caption);
  color: var(--at-color-body);
  line-height: 1.55;
}

.settings__group {
  padding: var(--at-space-3);
  border: 1px solid var(--at-color-hairline);
  border-radius: var(--at-radius-md);
}

.settings__group-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--at-space-2);
}

.settings__group-actions {
  display: flex;
  align-items: center;
  gap: 4px;
}

.settings__icon-btn {
  width: var(--at-touch-min);
  height: var(--at-touch-min);
  border-radius: var(--at-radius-md);
  border: 1px solid var(--at-color-hairline);
  color: var(--at-color-muted);
  font-size: var(--at-text-micro);
}

.settings__icon-btn:hover {
  color: var(--at-color-ink);
  border-color: var(--at-color-hairline-strong);
}

.settings__order {
  display: flex;
  flex-direction: column;
  gap: 2px;
  margin: var(--at-space-2) 0 0;
  padding: 0;
  list-style: none;
}

.settings__order li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 4px 0;
  font-size: var(--at-text-caption);
  color: var(--at-color-body);
}

.settings__order-actions {
  display: inline-flex;
  gap: 2px;
}

.settings__custom {
  display: flex;
  flex-direction: column;
  gap: var(--at-space-2);
  padding: var(--at-space-3);
  border: 1px solid var(--at-color-hairline);
  border-radius: var(--at-radius-md);
}

.settings__custom-head {
  display: flex;
  align-items: center;
  gap: var(--at-space-2);
}

.settings__custom-head .settings__order-actions {
  margin-left: auto;
}

.settings__custom-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(150px, 1fr));
  gap: var(--at-space-2);
}

.settings__custom-actions {
  display: flex;
  justify-content: flex-end;
  gap: var(--at-space-2);
}

.settings__new {
  display: flex;
  flex-direction: column;
  gap: var(--at-space-2);
  padding: var(--at-space-3);
  border: 1px dashed var(--at-color-hairline-strong);
  border-radius: var(--at-radius-md);
}

.settings__new h3 {
  font-size: var(--at-text-body-sm);
  color: var(--at-color-ink);
}

.settings__rule {
  display: flex;
  flex-direction: column;
  gap: var(--at-space-2);
  padding: var(--at-space-3);
  border: 1px solid var(--at-color-hairline);
  border-radius: var(--at-radius-md);
}

.settings__rule-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: var(--at-space-2);
}

.settings__bands {
  display: flex;
  flex-direction: column;
  gap: var(--at-space-2);
}

.settings__band {
  display: grid;
  grid-template-columns: auto 40px minmax(0, 1fr) auto minmax(0, 1fr);
  align-items: center;
  gap: var(--at-space-2);
}

.settings__band-direction,
.settings__band-sep {
  font-size: var(--at-text-micro);
  color: var(--at-color-muted);
}

.settings__band-readonly {
  font-size: var(--at-text-caption);
  color: var(--at-color-muted);
}

.settings__footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
}

.settings__switch {
  position: relative;
  width: 40px;
  height: 22px;
  border-radius: var(--at-radius-pill);
  background: var(--at-color-hairline-strong);
  transition: background var(--at-duration-fast) var(--at-ease);
}

.settings__switch::before {
  content: '';
  position: absolute;
  inset: -11px -2px;
}

.settings__switch span {
  position: absolute;
  top: 3px;
  left: 3px;
  width: 16px;
  height: 16px;
  border-radius: 50%;
  background: var(--at-bg-surface);
  box-shadow: var(--at-shadow-xs);
  transition: transform var(--at-duration-fast) var(--at-ease);
}

.settings__switch.is-on {
  background: var(--at-color-primary);
}

.settings__switch.is-on span {
  transform: translateX(18px);
}

.settings__switch:focus-visible {
  outline: 2px solid var(--at-color-primary);
  outline-offset: 2px;
}

.settings__recipients {
  display: flex;
  flex-direction: column;
  gap: var(--at-space-2);
  padding: var(--at-space-3);
  border: 1px solid var(--at-color-hairline);
  border-radius: var(--at-radius-md);
}

.settings__field-label {
  font-size: var(--at-text-caption);
  color: var(--at-color-muted);
}

.settings__recipient {
  display: flex;
  align-items: center;
  gap: var(--at-space-2);
  font-size: var(--at-text-body-sm);
  color: var(--at-color-ink);
  cursor: pointer;
}

.settings__recipient input {
  width: 16px;
  height: 16px;
  accent-color: var(--at-color-primary);
}

.settings__warning {
  padding: var(--at-space-2) var(--at-space-3);
  border-radius: var(--at-radius-md);
  background: var(--at-color-warning-soft);
  color: var(--at-color-warning);
  font-size: var(--at-text-caption);
}

@media (max-width: 640px) {
  .settings__band {
    grid-template-columns: auto 1fr;
  }

  .settings__band-direction,
  .settings__band-sep {
    display: none;
  }
}
</style>
