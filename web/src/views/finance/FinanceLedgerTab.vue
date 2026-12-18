<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue';
import AppButton from '@/components/base/AppButton.vue';
import AppDialog from '@/components/base/AppDialog.vue';
import AppEmptyState from '@/components/base/AppEmptyState.vue';
import AppIcon from '@/components/base/AppIcon.vue';
import { downloadCsvFile, financeApi, formatYuan, type FinanceEntry, type FinanceMeta } from '@/api/finance';
import { useToastStore } from '@/stores/toast';
import { entryLabel, settleLabel, showFinanceError } from './shared';

const props = defineProps<{
  meta: FinanceMeta | null;
  refreshKey: number;
  highlightEntryId?: number | null;
  initialFilters?: { tag?: string; keyword?: string; from?: string; to?: string; festival?: string };
}>();
const emit = defineEmits<{ openEntry: [id: number]; create: [] }>();

const toast = useToastStore();

const filters = reactive({
  book: 'all',
  domain: 'family',
  direction: '',
  from: props.initialFilters?.from ?? '',
  to: props.initialFilters?.to ?? '',
  keyword: props.initialFilters?.keyword ?? '',
  memberId: '',
  tag: props.initialFilters?.tag ?? '',
  festival: props.initialFilters?.festival ?? '',
});
const entries = ref<FinanceEntry[]>([]);
const nextCursor = ref('');
const entriesLoading = ref(false);
const exporting = ref(false);
const exportOpen = ref(false);
const exportIncludeTransfer = ref(true);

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

const ledgerTags = computed(() => props.meta?.tags ?? []);

async function loadEntries(reset = true): Promise<void> {
  if (entriesLoading.value) return;
  entriesLoading.value = true;
  try {
    const res = await financeApi.entries({ ...ledgerQuery.value, cursor: reset ? undefined : nextCursor.value, limit: 30 });
    entries.value = reset ? res.items : [...entries.value, ...res.items];
    nextCursor.value = res.nextCursor;
  } catch (err) {
    showFinanceError(toast, err, '账目加载失败');
  } finally {
    entriesLoading.value = false;
  }
}

async function exportCsv(): Promise<void> {
  exporting.value = true;
  try {
    const query = { ...ledgerQuery.value };
    if (!exportIncludeTransfer.value) query.excludeTransfer = 1;
    await downloadCsvFile(financeApi.exportEntriesUrl(query), '账目导出.csv');
    toast.push('导出已开始', 'success');
    exportOpen.value = false;
  } catch (err) {
    showFinanceError(toast, err, '导出失败');
  } finally {
    exporting.value = false;
  }
}

onMounted(() => {
  void loadEntries(true);
});

watch(() => props.refreshKey, () => {
  void loadEntries(true);
});
</script>

<template>
  <div class="finance__panel">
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
      <select v-if="ledgerTags.length" v-model="filters.tag" aria-label="标签" @change="loadEntries(true)">
        <option value="">全部标签</option>
        <option v-for="t in ledgerTags" :key="t.tag" :value="t.tag">#{{ t.tag }}（{{ t.count }}）</option>
      </select>
      <select v-if="filters.domain === 'family' && (meta?.festivals?.length ?? 0) > 0" v-model="filters.festival" aria-label="节日" @change="loadEntries(true)">
        <option value="">全部节日</option>
        <option v-for="f in meta?.festivals ?? []" :key="f.festivalKey" :value="f.festivalKey">{{ f.name }}</option>
      </select>
      <input v-model="filters.keyword" type="search" aria-label="搜索商家、备注、标签或对象" placeholder="搜索商家/备注/标签/对象" @keyup.enter="loadEntries(true)" />
      <AppButton variant="outline" size="sm" type="button" @click="loadEntries(true)">筛选</AppButton>
      <AppButton variant="ghost" size="sm" type="button" @click="exportOpen = true">
        <AppIcon name="download" :size="16" /> 导出 CSV
      </AppButton>
    </div>

    <div v-if="entries.length" class="fin-list">
      <button v-for="e in entries" :key="e.id" type="button" class="fin-row" :class="{ 'is-highlight': e.id === props.highlightEntryId }" @click="emit('openEntry', e.id)">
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
    <AppEmptyState v-else title="还没有账目" description="点右上角「记一笔」开始记录家庭收支" icon="wallet">
      <AppButton size="sm" type="button" @click="emit('create')">记一笔</AppButton>
    </AppEmptyState>

    <AppDialog v-model="exportOpen" title="导出账目 CSV" size="sm">
      <div class="at-stack">
        <p class="fin-hint">导出当前筛选条件下的家庭账目，借还与往来记录请用往来页导出。</p>
        <label class="fin-check">
          <input v-model="exportIncludeTransfer" type="checkbox" />
          包含内部转账（在「资金方向」列标注）
        </label>
      </div>
      <template #footer>
        <AppButton variant="ghost" @click="exportOpen = false">取消</AppButton>
        <AppButton :loading="exporting" @click="exportCsv">导出</AppButton>
      </template>
    </AppDialog>
  </div>
</template>
