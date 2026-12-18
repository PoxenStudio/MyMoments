<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import { useRouter } from 'vue-router';
import AppButton from '@/components/base/AppButton.vue';
import AppConfirmDialog from '@/components/base/AppConfirmDialog.vue';
import AppDialog from '@/components/base/AppDialog.vue';
import AppEmptyState from '@/components/base/AppEmptyState.vue';
import { financeApi, formatYuan, type FinanceEntry, type PartySummary } from '@/api/finance';
import { useToastStore } from '@/stores/toast';
import { settleLabel, showFinanceError } from '@/views/finance/shared';

const props = defineProps<{
  partyType: 'user' | 'contact';
  partyId: number;
  partyName: string;
  partyStatus?: string;
}>();

const router = useRouter();
const toast = useToastStore();

const summary = ref<PartySummary | null>(null);
const loading = ref(false);
const domain = ref<'all' | 'loan' | 'favor'>('all');
const settleOpen = ref(false);
const settleTarget = ref<FinanceEntry | null>(null);
const settleSources = ref<FinanceEntry[]>([]);
const settleSelected = ref<number[]>([]);
const manualTarget = ref<FinanceEntry | null>(null);
const manualLoading = ref(false);
const clearTarget = ref<FinanceEntry | null>(null);
const clearLoading = ref(false);

const records = computed(() => {
  const list = summary.value?.records ?? [];
  const filtered = domain.value === 'all' ? list : list.filter((r) => r.domain === domain.value);
  return [...filtered].sort((a, b) => {
    const aSettled = a.exchangeState === 'settled' ? 1 : 0;
    const bSettled = b.exchangeState === 'settled' ? 1 : 0;
    if (aSettled !== bSettled) return aSettled - bSettled;
    return b.entryDate.localeCompare(a.entryDate);
  });
});

async function load(): Promise<void> {
  loading.value = true;
  try {
    const res = await financeApi.partySummary(props.partyType, props.partyId, domain.value === 'all' ? undefined : { domain: domain.value });
    summary.value = res.summary;
  } catch (err) {
    showFinanceError(toast, err, '往来记录加载失败');
  } finally {
    loading.value = false;
  }
}

function directionLabel(rec: FinanceEntry): string {
  if (rec.domain === 'loan') return rec.direction === 'borrow' ? '借' : '还';
  return rec.direction === 'favor_in' ? '入' : '还';
}

function goCreateExchange(): void {
  void router.push({
    path: '/finance',
    query: {
      tab: 'ledger',
      new: '1',
      domain: 'loan',
      objectType: props.partyType,
      objectId: String(props.partyId),
      objectName: props.partyName,
    },
  });
}

async function openSettle(rec: FinanceEntry): Promise<void> {
  settleTarget.value = rec;
  settleSelected.value = [];
  settleOpen.value = true;
  try {
    const returnDir = rec.domain === 'loan' ? 'return' : 'favor_return';
    const res = await financeApi.entries({ domain: rec.domain, direction: returnDir, objectType: rec.objectType ?? undefined, objectId: rec.objectId ?? undefined, limit: 100 });
    settleSources.value = res.items.filter((item) => item.exchangeState !== 'settled');
  } catch (err) {
    showFinanceError(toast, err);
    settleSources.value = [];
  }
}

function toggleSource(id: number): void {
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
    settleOpen.value = false;
    await load();
  } catch (err) {
    showFinanceError(toast, err, '勾清失败');
  }
}

async function confirmManualSettle(): Promise<void> {
  if (!manualTarget.value) return;
  manualLoading.value = true;
  try {
    await financeApi.settleExchange({ targetEntryId: manualTarget.value.id, manual: true });
    toast.push('已单边勾清', 'success');
    manualTarget.value = null;
    await load();
  } catch (err) {
    showFinanceError(toast, err);
  } finally {
    manualLoading.value = false;
  }
}

async function confirmClear(): Promise<void> {
  if (!clearTarget.value) return;
  clearLoading.value = true;
  try {
    await financeApi.clearExchange(clearTarget.value.id);
    toast.push('已清除勾清', 'success');
    clearTarget.value = null;
    await load();
  } catch (err) {
    showFinanceError(toast, err);
  } finally {
    clearLoading.value = false;
  }
}

onMounted(() => {
  void load();
});

watch(domain, () => {
  void load();
});
</script>

<template>
  <div class="party">
    <p v-if="partyStatus === 'disabled'" class="party__status">该成员已停用，历史往来仍可查看。</p>

    <div class="party__stats">
      <div class="party__stat"><span>待收回</span><strong>{{ formatYuan(summary?.pendingReceivableCents ?? 0) }}</strong></div>
      <div class="party__stat"><span>待归还</span><strong>{{ formatYuan(summary?.pendingPayableCents ?? 0) }}</strong></div>
      <div class="party__stat"><span>待还人情（{{ summary?.pendingFavorCount ?? 0 }} 笔）</span><strong>{{ formatYuan(summary?.pendingFavorInCents ?? 0) }}</strong></div>
      <div class="party__stat"><span>已勾清</span><strong>{{ summary?.settledCount ?? 0 }} 笔</strong></div>
    </div>

    <div class="party__bar">
      <div class="party__seg" role="group" aria-label="往来类型">
        <button type="button" :class="{ 'is-active': domain === 'all' }" :aria-pressed="domain === 'all'" @click="domain = 'all'">全部</button>
        <button type="button" :class="{ 'is-active': domain === 'loan' }" :aria-pressed="domain === 'loan'" @click="domain = 'loan'">借还</button>
        <button type="button" :class="{ 'is-active': domain === 'favor' }" :aria-pressed="domain === 'favor'" @click="domain = 'favor'">人情往来</button>
      </div>
      <AppButton size="sm" type="button" @click="goCreateExchange">记一笔往来</AppButton>
    </div>

    <p v-if="loading" class="party__hint">正在加载往来记录…</p>

    <div v-else-if="records.length" class="party__list">
      <div v-for="rec in records" :key="rec.id" class="party__row">
        <div class="party__main">
          <div class="party__title">
            <span class="party__dir">{{ directionLabel(rec) }}</span>
            <span>{{ rec.domain === 'loan' ? '借还' : '人情往来' }}</span>
            <span v-if="rec.domain === 'loan' && rec.stance" class="party__tag">{{ rec.stance === 'receivable' ? '应收' : '应付' }}</span>
            <span class="party__tag">{{ settleLabel(rec) }}</span>
          </div>
          <p class="party__meta">
            {{ rec.entryDate }} · {{ rec.favorReason || rec.note || '—' }}
            <span v-if="rec.exchangeState !== 'settled' && rec.outstandingCents !== undefined"> · 剩余 {{ formatYuan(rec.outstandingCents) }}</span>
          </p>
        </div>
        <div class="party__right">
          <strong>{{ formatYuan(rec.amountCents) }}</strong>
          <div class="party__actions">
            <template v-if="rec.exchangeState !== 'settled' && ((rec.domain === 'loan' && rec.direction === 'borrow') || (rec.domain === 'favor' && rec.direction === 'favor_in'))">
              <button type="button" class="party__link" @click="openSettle(rec)">勾清</button>
              <button type="button" class="party__link" @click="manualTarget = rec">单边勾清</button>
            </template>
            <button v-if="rec.exchangeState === 'settled' || rec.exchangeState === 'partial'" type="button" class="party__link" @click="clearTarget = rec">清除勾清</button>
          </div>
        </div>
      </div>
    </div>

    <AppEmptyState
      v-else
      icon="wallet"
      :title="`还没有和${partyName}的往来记录`"
      description="借还或人情往来会集中显示在这里。"
    >
      <AppButton size="sm" type="button" @click="goCreateExchange">记一笔往来</AppButton>
    </AppEmptyState>

    <AppDialog v-model="settleOpen" title="勾清往来" size="sm">
      <div v-if="settleTarget" class="party__settle">
        <p class="party__hint">目标：{{ settleTarget.objectName }} · {{ formatYuan(settleTarget.amountCents) }}，剩余 {{ formatYuan(settleTarget.outstandingCents ?? settleTarget.amountCents) }}</p>
        <div v-if="settleSources.length" class="party__list party__list--plain">
          <label v-for="s in settleSources" :key="s.id" class="party__check">
            <input type="checkbox" :checked="settleSelected.includes(s.id)" @change="toggleSource(s.id)" />
            <span>{{ s.entryDate }} · {{ formatYuan(s.amountCents) }} · {{ s.favorReason || s.note || '还记录' }}</span>
          </label>
        </div>
        <p v-else class="party__warn">没有可勾清的「还」记录，可先记一笔还，或使用单边勾清。</p>
        <div class="party__actions party__actions--end">
          <AppButton variant="ghost" type="button" @click="settleOpen = false">取消</AppButton>
          <AppButton type="button" :disabled="settleSelected.length === 0" @click="confirmSettle">确认勾清</AppButton>
        </div>
      </div>
    </AppDialog>

    <AppConfirmDialog
      :model-value="manualTarget !== null"
      title="单边勾清"
      :message="`将「${partyName}」的这笔记录整体标记为已勾清（单边）？`"
      confirm-text="单边勾清"
      :loading="manualLoading"
      @update:model-value="manualTarget = null"
      @confirm="confirmManualSettle"
    />

    <AppConfirmDialog
      :model-value="clearTarget !== null"
      title="清除勾清"
      message="清除勾清将恢复未勾清并释放对方记录，确定？"
      confirm-text="清除"
      danger
      :loading="clearLoading"
      @update:model-value="clearTarget = null"
      @confirm="confirmClear"
    />
  </div>
</template>

<style scoped>
.party { display: flex; flex-direction: column; gap: var(--at-space-3); }
.party__status { margin: 0; font-size: var(--at-text-caption); color: var(--at-color-muted); }
.party__stats { display: flex; flex-wrap: wrap; gap: var(--at-space-2); }
.party__stat { flex: 1; min-width: 132px; padding: var(--at-space-3); border-radius: var(--at-radius-md); background: var(--at-bg-canvas-soft); display: flex; flex-direction: column; gap: var(--at-space-1); }
.party__stat span { font-size: var(--at-text-caption); color: var(--at-color-muted); }
.party__stat strong { font-size: var(--at-text-body); font-variant-numeric: tabular-nums; }
.party__bar { display: flex; justify-content: space-between; align-items: center; gap: var(--at-space-2); flex-wrap: wrap; }
.party__seg { display: inline-flex; gap: var(--at-space-1); padding: var(--at-space-1); border-radius: var(--at-radius-pill); background: var(--at-bg-canvas-soft); }
.party__seg button { display: inline-flex; align-items: center; min-height: var(--at-touch-min); border: 0; background: transparent; padding: 0 var(--at-space-3); border-radius: var(--at-radius-pill); font-size: var(--at-text-caption); color: var(--at-color-muted); cursor: pointer; }
.party__seg button.is-active { background: var(--at-bg-surface); color: var(--at-color-ink); box-shadow: var(--at-shadow-xs); }
.party__hint { margin: 0; font-size: var(--at-text-caption); color: var(--at-color-muted); }
.party__warn { margin: 0; font-size: var(--at-text-caption); color: var(--at-color-danger); }
.party__list { display: flex; flex-direction: column; border: 1px solid var(--at-color-hairline); border-radius: var(--at-radius-md); overflow: hidden; background: var(--at-bg-surface); }
.party__list--plain { margin-top: var(--at-space-2); }
.party__row { display: flex; justify-content: space-between; gap: var(--at-space-3); padding: var(--at-space-3); border-bottom: 1px solid var(--at-color-hairline); }
.party__row:last-child { border-bottom: 0; }
.party__main { min-width: 0; display: flex; flex-direction: column; gap: var(--at-space-1); }
.party__title { display: flex; flex-wrap: wrap; align-items: center; gap: var(--at-space-2); font-size: var(--at-text-body-sm); }
.party__dir { display: inline-grid; place-items: center; width: 22px; height: 22px; border-radius: 50%; background: var(--at-bg-surface-strong); font-size: var(--at-text-micro); }
.party__tag { font-size: var(--at-text-micro); padding: 2px var(--at-space-2); border-radius: var(--at-radius-pill); border: 1px solid var(--at-color-hairline); color: var(--at-color-muted); }
.party__meta { margin: 0; font-size: var(--at-text-caption); color: var(--at-color-muted); }
.party__right { display: flex; flex-direction: column; align-items: flex-end; gap: var(--at-space-1); white-space: nowrap; }
.party__actions { display: flex; gap: var(--at-space-2); align-items: center; flex-wrap: wrap; }
.party__actions--end { justify-content: flex-end; }
.party__link { display: inline-flex; align-items: center; min-height: var(--at-touch-min); border: 0; background: transparent; padding: 0 var(--at-space-2); border-radius: var(--at-radius-xs); color: var(--at-color-primary); font-size: var(--at-text-caption); cursor: pointer; }
.party__check { display: flex; align-items: center; gap: var(--at-space-2); min-height: var(--at-touch-min); padding: var(--at-space-2); font-size: var(--at-text-caption); }
.party__settle { display: flex; flex-direction: column; gap: var(--at-space-2); }
@media (max-width: 640px) {
  .party__row { flex-wrap: wrap; }
  .party__right { align-items: flex-start; white-space: normal; }
}
</style>
