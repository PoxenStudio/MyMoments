<script setup lang="ts">
import { computed, onMounted, ref } from 'vue';
import { useRoute, useRouter } from 'vue-router';
import type { HealthChart, HealthCurrentValue, HealthRangeKey, HealthRecordItem } from '@/api/health';
import { healthApi } from '@/api/health';
import AppAvatar from '@/components/base/AppAvatar.vue';
import AppButton from '@/components/base/AppButton.vue';
import AppConfirmDialog from '@/components/base/AppConfirmDialog.vue';
import AppEmptyState from '@/components/base/AppEmptyState.vue';
import AppErrorState from '@/components/base/AppErrorState.vue';
import AppIcon from '@/components/base/AppIcon.vue';
import AppLoading from '@/components/base/AppLoading.vue';
import AppSelect from '@/components/base/AppSelect.vue';
import AppStatusTag from '@/components/base/AppStatusTag.vue';
import HealthTrendChart from '@/components/health/HealthTrendChart.vue';
import { useHealthStore } from '@/stores/health';
import { useHealthCheckinStore } from '@/stores/healthCheckin';
import { useAuthStore } from '@/stores/auth';
import { useToastStore } from '@/stores/toast';
import { avatarUrl } from '@/utils/avatar';
import { formatDateCN, formatShortDate, todayISO } from '@/utils/chrono';
import {
  healthAgeText,
  healthGenderText,
  healthLevelLabel,
  healthLevelMeta,
  healthMetricText,
  healthRangeOptions,
} from '@/utils/health';

const store = useHealthStore();
const checkin = useHealthCheckinStore();
const auth = useAuthStore();
const toast = useToastStore();
const route = useRoute();
const router = useRouter();

const deleteTarget = ref<HealthRecordItem | null>(null);
const deleting = ref(false);
const focusDate = ref('');

onMounted(async () => {
  await store.initialize();
  const memberParam = Number(route.query.member);
  if (Number.isInteger(memberParam) && memberParam > 0
    && store.overview.some((member) => member.id === memberParam)
    && store.selectedMemberId !== memberParam) {
    store.selectedMemberId = memberParam;
    await store.loadDetail();
  }
  const dateParam = typeof route.query.date === 'string' ? route.query.date : '';
  if (dateParam) {
    focusDate.value = dateParam;
    await store.setRange('all');
  }
  const checkinMember = Number(route.query.checkin);
  if (Number.isInteger(checkinMember) && checkinMember > 0) {
    checkin.openDialog({ memberId: checkinMember, date: dateParam || undefined });
  }
  if (Object.keys(route.query).length > 0) {
    void router.replace({ query: {} });
  }
});

function openCheckin(memberId: number, date?: string): void {
  checkin.openDialog({ memberId, date: date || todayISO() });
}

async function confirmDeleteRecord(): Promise<void> {
  const target = deleteTarget.value;
  const memberId = store.selectedMemberId;
  if (!target || !memberId) return;
  deleting.value = true;
  try {
    await healthApi.deleteRecord(memberId, target.id, target.version);
    toast.push('健康记录已删除');
    deleteTarget.value = null;
    await store.reload();
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '删除失败，请重试');
  } finally {
    deleting.value = false;
  }
}

const summary = computed(() => store.summary);
const selected = computed(() => store.selectedMember);

const rangeSelect = computed({
  get: () => store.range,
  set: (value: string) => {
    void store.setRange(value as HealthRangeKey);
  },
});

const yearOptions = computed(() => {
  const current = Number((store.meta?.today ?? '').slice(0, 4)) || new Date().getFullYear();
  return Array.from({ length: 6 }, (_, index) => ({ value: String(current - index), label: `${current - index} 年` }));
});

const yearSelect = computed({
  get: () => String(store.year ?? ''),
  set: (value: string) => {
    void store.setYear(Number(value));
  },
});

function currentRows(member: (typeof store.overview)[number]): { key: string; label: string; current: HealthCurrentValue }[] {
  const rows: { key: string; label: string; current: HealthCurrentValue }[] = [];
  const labels: Record<'height' | 'weight' | 'vision', string> = { height: '身高', weight: '体重', vision: '视力' };
  for (const key of ['height', 'weight', 'vision'] as const) {
    const current = member.current[key];
    if (current) rows.push({ key, label: labels[key], current });
  }
  return rows;
}

function currentText(current: HealthCurrentValue): string {
  return `${current.value}${current.unit ? ` ${current.unit}` : ''}`;
}

function chartSubtitle(chart: HealthChart): string {
  if (chart.latest.subtype) {
    const metric = store.meta?.metrics.find((item) => item.key === chart.metricKey);
    const subtype = metric?.subtypes.find((item) => item.key === chart.latest.subtype);
    if (subtype) return subtype.label;
  }
  return '';
}

function memberLevel(member: (typeof store.overview)[number]): { tone: 'neutral' | 'success' | 'warning' | 'danger'; label: string } {
  const levels = currentRows(member).map((row) => row.current.level);
  if (levels.includes('recheck')) return { tone: 'danger', label: '建议复查' };
  if (levels.includes('attention')) return { tone: 'warning', label: '需关注' };
  if (levels.length > 0) return { tone: 'success', label: '正常' };
  return { tone: 'neutral', label: '待记录' };
}
</script>

<template>
  <div class="at-page health">
    <header class="at-page__header">
      <div>
        <h1 class="at-page__title">健康</h1>
        <p class="at-page__subtitle">记录家人的身高、体重与日常指标，变化一眼看清。</p>
      </div>
      <div v-if="selected" class="at-page__actions">
        <AppButton v-if="auth.isAdmin" variant="ghost" @click="store.openSettings()">
          <AppIcon name="settings" :size="16" />健康设置
        </AppButton>
        <AppButton variant="outline" @click="openCheckin(selected.id)">
          <AppIcon name="shield" :size="16" />为{{ selected.displayName }}打卡
        </AppButton>
      </div>
    </header>

    <AppErrorState
      v-if="store.errors.overview"
      :description="store.errors.overview"
      @retry="store.reload()"
    />
    <AppLoading v-else-if="store.loading.overview && store.overview.length === 0" :rows="4" label="正在加载健康概览" />
    <div v-else class="health__members">
      <article
        v-for="member in store.overview"
        :key="member.id"
        class="at-card health__member"
        :class="{ 'is-selected': member.id === store.selectedMemberId }"
        role="button"
        tabindex="0"
        :aria-pressed="member.id === store.selectedMemberId"
        @click="store.selectMember(member.id)"
        @keydown.enter.prevent="store.selectMember(member.id)"
        @keydown.space.prevent="store.selectMember(member.id)"
      >
        <div class="health__member-head">
          <AppAvatar :name="member.displayName" :size="42" :src="avatarUrl(member.avatarKey)" :relation="member.relation" :gender="member.gender" />
          <div class="health__member-id">
            <strong>{{ member.displayName }}</strong>
            <span>{{ [member.relation, healthGenderText(member.gender), healthAgeText(member.ageYears)].filter(Boolean).join(' · ') }}</span>
          </div>
          <AppStatusTag :tone="memberLevel(member).tone">{{ memberLevel(member).label }}</AppStatusTag>
        </div>
        <dl v-if="currentRows(member).length" class="health__member-values">
          <div v-for="row in currentRows(member)" :key="row.key" class="health__member-value">
            <dt>{{ row.label }}</dt>
            <dd>
              {{ currentText(row.current) }}
              <span v-if="row.current.bmi" class="health__bmi">BMI {{ row.current.bmi }}</span>
            </dd>
          </div>
        </dl>
        <p v-else class="health__member-empty">还没有记录，先记下第一条吧。</p>
        <p class="health__member-foot">
          最近记录 {{ member.latestRecordDate ? formatShortDate(member.latestRecordDate) : '暂无' }}
          <span v-if="!member.profileComplete" class="health__profile-hint">资料未填全</span>
        </p>
      </article>
    </div>

    <section v-if="selected" class="health__detail">
      <div class="health__detail-head">
        <div>
          <h2 class="health__detail-title">{{ selected.displayName }}的变化</h2>
          <p class="health__detail-sub">
            {{ [healthGenderText(selected.gender), healthAgeText(selected.ageYears)].filter(Boolean).join(' · ') }}
            <span v-if="!selected.profileComplete" class="health__profile-hint">
              资料未填全，部分指标暂不判定，
              <RouterLink to="/family">去补全</RouterLink>
            </span>
          </p>
        </div>
        <div class="health__filters">
          <AppSelect v-model="rangeSelect" :options="healthRangeOptions" aria-label="时间范围" />
          <AppSelect v-if="store.range === 'year'" v-model="yearSelect" :options="yearOptions" aria-label="年份" />
        </div>
      </div>

      <AppErrorState
        v-if="store.errors.summary"
        :description="store.errors.summary"
        @retry="store.loadDetail()"
      />
      <AppLoading v-else-if="store.loading.summary && !summary" :rows="5" label="正在加载趋势" />
      <template v-else-if="summary">
        <AppEmptyState
          v-if="!summary.hasAnyRecords"
          title="还没有健康记录"
          description="记下第一条身高或体重，之后的变化会自动连成曲线。"
          icon="timeline"
        />
        <AppEmptyState
          v-else-if="!summary.rangeHasData"
          title="这个时间范围还没有记录"
          description="换一个时间范围，或者记录今天的数据。"
          icon="timeline"
        />
        <div v-else class="health__charts">
          <article v-for="chart in summary.charts" :key="chart.metricKey" class="at-card health__chart">
            <header class="health__chart-head">
              <div>
                <h3>{{ chart.name }}<span v-if="chartSubtitle(chart)" class="health__chart-sub">{{ chartSubtitle(chart) }}</span></h3>
                <p class="health__chart-value">{{ healthMetricText({ ...chart.latest, unit: chart.unit }) }}</p>
                <p class="health__chart-date">{{ formatDateCN(chart.latest.recordDate, { withYear: true }) }}</p>
              </div>
              <AppStatusTag :tone="healthLevelMeta[chart.latest.level].tone">
                {{ healthLevelLabel(chart.latest.level, chart.latest.direction) }}
              </AppStatusTag>
            </header>
            <p class="health__chart-note">{{ chart.latest.prompt }}</p>
            <HealthTrendChart
              :points="chart.points"
              :unit="chart.unit"
              :decimals="chart.decimals"
              :input-shape="chart.inputShape"
              :reference-bands="chart.referenceBands"
              :label="chart.name"
            />
            <p v-if="chart.bandNote" class="health__chart-band">{{ chart.bandNote }}</p>
            <p v-if="chart.truncated" class="health__chart-band">数据较多，图表只展示最近的点。</p>
          </article>
        </div>

        <section class="health__records">
          <header class="health__records-head">
            <h3>记录明细</h3>
            <span>{{ summary.range.label }}</span>
          </header>
          <AppErrorState
            v-if="store.errors.records"
            compact
            :description="store.errors.records"
            @retry="store.loadRecords(true)"
          />
          <ul v-else-if="store.records.length" class="health__record-list">
            <li v-for="record in store.records" :key="record.id" class="at-card health__record" :class="{ 'is-focus': focusDate === record.recordDate }">
              <header class="health__record-head">
                <strong>{{ formatDateCN(record.recordDate, { withYear: true }) }}</strong>
                <span v-if="record.createdBy.id !== selected.id">由 {{ record.createdBy.displayName }} 代记</span>
                <span class="health__record-actions">
                  <AppButton v-if="record.canEdit" size="sm" variant="ghost" @click="openCheckin(selected.id, record.recordDate)">编辑</AppButton>
                  <AppButton v-if="record.canDelete" size="sm" variant="ghost" @click="deleteTarget = record">删除</AppButton>
                </span>
              </header>
              <ul class="health__record-values">
                <li v-for="value in record.values" :key="value.metricKey">
                  <span class="health__record-name">{{ value.name }}</span>
                  <span class="health__record-value">{{ healthMetricText(value) }}</span>
                  <AppStatusTag :tone="healthLevelMeta[value.level].tone">
                    {{ healthLevelLabel(value.level, value.direction) }}
                  </AppStatusTag>
                </li>
              </ul>
            </li>
          </ul>
          <p v-else-if="!store.loading.records" class="health__records-empty">这个范围还没有记录。</p>
          <div v-if="store.nextCursor" class="health__records-more">
            <AppButton variant="outline" size="sm" :loading="store.loading.records" @click="store.loadRecords(false)">
              加载更多记录
            </AppButton>
          </div>
        </section>
      </template>
    </section>
  </div>

  <AppConfirmDialog
    :model-value="deleteTarget !== null"
    title="删除这条记录？"
    :message="deleteTarget ? `${formatDateCN(deleteTarget.recordDate, { withYear: true })} 的健康记录会被删除，且不会撤回已发送的提醒。` : ''"
    danger
    confirm-text="删除"
    :loading="deleting"
    @update:model-value="(value) => { if (!value) deleteTarget = null }"
    @confirm="confirmDeleteRecord"
  />
</template>

<style scoped>
.health {
  display: flex;
  flex-direction: column;
  gap: var(--at-space-5);
}

.health__members {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(260px, 1fr));
  gap: var(--at-space-3);
}

.health__member {
  display: flex;
  flex-direction: column;
  gap: var(--at-space-4);
  padding: var(--at-space-6);
  min-width: 0;
  text-align: left;
  font: inherit;
  color: inherit;
  cursor: pointer;
  transition: border-color var(--at-duration-fast) var(--at-ease), box-shadow var(--at-duration-fast) var(--at-ease);
}

.health__member:hover {
  border-color: var(--at-color-hairline-strong);
}

.health__member:focus-visible {
  outline: 2px solid var(--at-color-brand);
  outline-offset: 2px;
}

.health__member.is-selected {
  border-color: var(--at-color-brand);
  box-shadow: 0 0 0 2px var(--at-color-brand-soft);
}

.health__member-head {
  display: flex;
  align-items: center;
  gap: var(--at-space-3);
}

.health__member-head :deep(.at-avatar),
.health__member-head :deep(.at-tag) {
  flex-shrink: 0;
}

.health__member-id {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
  flex: 1;
}

.health__member-id strong {
  font-size: var(--at-text-body-sm);
  color: var(--at-color-ink);
}

.health__member-id span {
  font-size: var(--at-text-caption);
  color: var(--at-color-muted);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.health__member-values {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: var(--at-space-2);
  margin: 0;
}

.health__member-value dt {
  font-size: var(--at-text-micro);
  color: var(--at-color-muted);
  letter-spacing: 0.4px;
}

.health__member-value dd {
  margin: 2px 0 0;
  font-size: var(--at-text-body-sm);
  color: var(--at-color-body-strong);
  font-variant-numeric: tabular-nums;
}

.health__bmi {
  display: block;
  font-size: var(--at-text-micro);
  color: var(--at-color-muted);
}

.health__member-empty {
  font-size: var(--at-text-caption);
  color: var(--at-color-muted);
}

.health__member-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: var(--at-space-2);
  font-size: var(--at-text-caption);
  color: var(--at-color-muted);
}

.health__profile-hint {
  color: var(--at-color-warning);
  font-size: var(--at-text-caption);
}

.health__detail {
  display: flex;
  flex-direction: column;
  gap: var(--at-space-4);
}

.health__detail-head {
  display: flex;
  align-items: flex-end;
  justify-content: space-between;
  gap: var(--at-space-3);
  flex-wrap: wrap;
}

.health__detail-title {
  font-size: var(--at-text-title-sm);
  color: var(--at-color-ink);
}

.health__detail-sub {
  margin-top: 4px;
  font-size: var(--at-text-caption);
  color: var(--at-color-muted);
}

.health__detail-sub a {
  color: var(--at-color-brand);
}

.health__filters {
  display: flex;
  gap: var(--at-space-2);
}

.health__charts {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
  gap: var(--at-space-3);
}

.health__chart {
  display: flex;
  flex-direction: column;
  gap: var(--at-space-3);
  padding: var(--at-space-6);
  min-width: 0;
}

.health__chart-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--at-space-2);
}

.health__chart-head h3 {
  font-size: var(--at-text-body-sm);
  color: var(--at-color-ink);
}

.health__chart-sub {
  margin-left: 6px;
  font-size: var(--at-text-micro);
  font-weight: 400;
  color: var(--at-color-muted);
}

.health__chart-value {
  margin-top: 4px;
  font-size: var(--at-text-title-sm);
  color: var(--at-color-body-strong);
  font-variant-numeric: tabular-nums;
}

.health__chart-date {
  font-size: var(--at-text-micro);
  color: var(--at-color-muted);
}

.health__chart-note {
  font-size: var(--at-text-caption);
  color: var(--at-color-body);
  line-height: 1.6;
}

.health__chart-band {
  font-size: var(--at-text-micro);
  color: var(--at-color-muted);
}

.health__records {
  display: flex;
  flex-direction: column;
  gap: var(--at-space-3);
}

.health__records-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
}

.health__records-head h3 {
  font-size: var(--at-text-body-sm);
  color: var(--at-color-ink);
}

.health__records-head span {
  font-size: var(--at-text-caption);
  color: var(--at-color-muted);
}

.health__record-list {
  display: grid;
  gap: var(--at-space-2);
  list-style: none;
  margin: 0;
  padding: 0;
}

.health__record {
  display: flex;
  flex-direction: column;
  gap: var(--at-space-3);
  padding: var(--at-space-4) var(--at-space-6);
  min-width: 0;
}

.health__record.is-focus {
  box-shadow: inset 0 0 0 1px var(--at-color-primary);
}

.health__record-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: var(--at-space-2);
  font-size: var(--at-text-caption);
  color: var(--at-color-muted);
}

.health__record-head strong {
  font-size: var(--at-text-body-sm);
  color: var(--at-color-body-strong);
}

.health__record-actions {
  display: inline-flex;
  align-items: center;
  gap: 2px;
  margin-left: auto;
}

.health__record-values {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(180px, 1fr));
  gap: var(--at-space-2);
  list-style: none;
  margin: 0;
  padding: 0;
}

.health__record-values li {
  display: flex;
  align-items: center;
  gap: var(--at-space-2);
  font-size: var(--at-text-caption);
}

.health__record-name {
  color: var(--at-color-muted);
}

.health__record-value {
  color: var(--at-color-body-strong);
  font-variant-numeric: tabular-nums;
}

.health__records-empty {
  font-size: var(--at-text-caption);
  color: var(--at-color-muted);
}

.health__records-more {
  display: flex;
  justify-content: center;
}

@media (max-width: 640px) {
  .health__members {
    grid-template-columns: 1fr;
  }

  .health__charts {
    grid-template-columns: 1fr;
  }

  .health__filters {
    width: 100%;
  }

  .health__filters > * {
    flex: 1;
  }
}
</style>
