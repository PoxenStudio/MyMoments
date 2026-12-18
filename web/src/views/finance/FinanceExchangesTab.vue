<script setup lang="ts">
import { onMounted, reactive, ref, watch } from 'vue';
import AppButton from '@/components/base/AppButton.vue';
import AppConfirmDialog from '@/components/base/AppConfirmDialog.vue';
import AppDialog from '@/components/base/AppDialog.vue';
import AppEmptyState from '@/components/base/AppEmptyState.vue';
import AppIcon from '@/components/base/AppIcon.vue';
import { downloadCsvFile, financeApi, formatYuan, type FinanceEntry, type PartySummary } from '@/api/finance';
import { useToastStore } from '@/stores/toast';
import { settleLabel, showFinanceError } from './shared';

const props = defineProps<{ refreshKey: number }>();

const toast = useToastStore();

const exFilters = reactive({ domain: '', status: 'all', objectType: '', objectId: 0 });
const exData = ref<{ items: PartySummary[]; total: Record<string, number>; loanYearStats: Record<string, number>; year: number } | null>(null);
const exExpanded = ref<number | null>(null);
const settleDialogOpen = ref(false);
const settleTarget = ref<FinanceEntry | null>(null);
const settleSources = ref<FinanceEntry[]>([]);
const settleSelected = ref<number[]>([]);
const manualTarget = ref<FinanceEntry | null>(null);
const manualSettling = ref(false);
const clearTarget = ref<FinanceEntry | null>(null);
const clearing = ref(false);

async function loadExchanges(): Promise<void> {
  try {
    exData.value = await financeApi.exchangeSummary({
      domain: exFilters.domain || undefined,
      status: exFilters.status === 'all' ? undefined : exFilters.status,
      objectType: exFilters.objectType || undefined,
      objectId: exFilters.objectId || undefined,
    });
  } catch (err) {
    showFinanceError(toast, err, '往来台账加载失败');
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
    showFinanceError(toast, err);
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
    showFinanceError(toast, err, '勾清失败');
  }
}

async function confirmManualSettle(): Promise<void> {
  if (!manualTarget.value) return;
  manualSettling.value = true;
  try {
    await financeApi.settleExchange({ targetEntryId: manualTarget.value.id, manual: true });
    toast.push('已单边勾清', 'success');
    manualTarget.value = null;
    await loadExchanges();
  } catch (err) {
    showFinanceError(toast, err);
  } finally {
    manualSettling.value = false;
  }
}

async function confirmClearExchange(): Promise<void> {
  if (!clearTarget.value) return;
  clearing.value = true;
  try {
    await financeApi.clearExchange(clearTarget.value.id);
    toast.push('已清除勾清', 'success');
    clearTarget.value = null;
    await loadExchanges();
  } catch (err) {
    showFinanceError(toast, err);
  } finally {
    clearing.value = false;
  }
}

async function exportCsv(): Promise<void> {
  try {
    await downloadCsvFile(financeApi.exchangeExportUrl({ domain: exFilters.domain || undefined, status: exFilters.status === 'all' ? undefined : exFilters.status }), '往来台账.csv');
  } catch (err) {
    showFinanceError(toast, err, '导出失败');
  }
}

onMounted(() => {
  void loadExchanges();
});

watch(() => props.refreshKey, () => {
  void loadExchanges();
});
</script>

<template>
  <div class="finance__panel">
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
      <AppButton variant="ghost" size="sm" type="button" @click="exportCsv">
        <AppIcon name="download" :size="16" /> 导出 CSV
      </AppButton>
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
                <AppButton variant="ghost" size="sm" type="button" @click="manualTarget = rec">单边勾清</AppButton>
              </template>
              <AppButton v-if="rec.exchangeState === 'settled' || rec.exchangeState === 'partial'" variant="ghost" size="sm" type="button" @click="clearTarget = rec">清除勾清</AppButton>
            </span>
          </div>
        </div>
      </div>
    </div>
    <AppEmptyState v-else title="没有往来记录" description="在「记一笔」中选择借还或人情往来" icon="wallet" />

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

    <AppConfirmDialog
      :model-value="manualTarget !== null"
      title="单边勾清"
      :message="`将「${manualTarget?.objectName ?? ''}」的这笔记录整体标记为已勾清（单边）？`"
      confirm-text="单边勾清"
      :loading="manualSettling"
      @update:model-value="manualTarget = null"
      @confirm="confirmManualSettle"
    />

    <AppConfirmDialog
      :model-value="clearTarget !== null"
      title="清除勾清"
      message="清除勾清将恢复未勾清并释放对方记录，确定？"
      confirm-text="清除"
      danger
      :loading="clearing"
      @update:model-value="clearTarget = null"
      @confirm="confirmClearExchange"
    />
  </div>
</template>
