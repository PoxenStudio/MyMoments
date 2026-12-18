<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue';
import { useRoute } from 'vue-router';
import AppButton from '@/components/base/AppButton.vue';
import AppConfirmDialog from '@/components/base/AppConfirmDialog.vue';
import AppDialog from '@/components/base/AppDialog.vue';
import AppField from '@/components/base/AppField.vue';
import AppInput from '@/components/base/AppInput.vue';
import AppTabs, { type TabItem } from '@/components/base/AppTabs.vue';
import FinanceEntryDialog from '@/components/business/FinanceEntryDialog.vue';
import FinanceLedgerTab from './finance/FinanceLedgerTab.vue';
import FinanceCalendarTab from './finance/FinanceCalendarTab.vue';
import FinanceStatsTab from './finance/FinanceStatsTab.vue';
import FinanceBudgetTab from './finance/FinanceBudgetTab.vue';
import FinanceRecurringTab from './finance/FinanceRecurringTab.vue';
import FinanceSavingsTab from './finance/FinanceSavingsTab.vue';
import FinanceExchangesTab from './finance/FinanceExchangesTab.vue';
import FinanceRecordsTab from './finance/FinanceRecordsTab.vue';
import {
  financeApi,
  formatYuan,
  type FinanceEntry,
  type FinanceMeta,
  type SavingsGoal,
} from '@/api/finance';
import { useAuthStore } from '@/stores/auth';
import { useToastStore } from '@/stores/toast';
import { entryLabel, settleLabel, showFinanceError } from './finance/shared';

const route = useRoute();
const auth = useAuthStore();
const toast = useToastStore();

const tab = ref('ledger');
const meta = ref<FinanceMeta | null>(null);
const goals = ref<SavingsGoal[]>([]);
const refreshKey = ref(0);

const tabs = computed<TabItem[]>(() => [
  { key: 'ledger', label: '明细' },
  { key: 'calendar', label: '日历' },
  { key: 'stats', label: '统计' },
  { key: 'budget', label: '预算' },
  { key: 'recurring', label: '周期' },
  { key: 'savings', label: '存钱' },
  { key: 'exchanges', label: '往来' },
  { key: 'records', label: '档案' },
]);

const initialFilters = {
  tag: typeof route.query.tag === 'string' ? route.query.tag : undefined,
  keyword: typeof route.query.keyword === 'string' ? route.query.keyword : undefined,
  from: typeof route.query.from === 'string' ? route.query.from : undefined,
  to: typeof route.query.to === 'string' ? route.query.to : undefined,
  festival: typeof route.query.festival === 'string' ? route.query.festival : undefined,
};
const initialScope = typeof route.query.scope === 'string' ? route.query.scope : undefined;

const entryDialogOpen = ref(false);
const editingEntry = ref<FinanceEntry | null>(null);
const presetDate = ref('');
const presetDomain = ref<'family' | 'loan' | 'favor' | undefined>();
const presetObject = ref<{ type: 'user' | 'contact'; id: number; name: string } | undefined>();
const presetBookType = ref<'personal' | 'family' | undefined>();
const presetPaymentMethod = ref<string | undefined>();
const presetCategoryId = ref<number | null>(null);
const presetDirection = ref<string | undefined>();

type CreatePreset = {
  domain?: 'family' | 'loan' | 'favor';
  direction?: string;
  categoryId?: number | null;
  object?: { type: 'user' | 'contact'; id: number; name: string };
};
const highlightEntryId = ref<number | null>(null);
let highlightTimer: ReturnType<typeof setTimeout> | null = null;
const lastCreate = ref<{ bookType: 'personal' | 'family'; paymentMethod: string; date: string } | null>(null);

async function loadMeta(): Promise<void> {
  try {
    meta.value = await financeApi.meta();
  } catch (err) {
    showFinanceError(toast, err, '记账数据加载失败');
  }
}

async function loadGoals(): Promise<void> {
  try {
    const res = await financeApi.savingsGoals();
    goals.value = res.items;
  } catch {
    goals.value = [];
  }
}

function openCreate(date?: string, presets?: CreatePreset): void {
  editingEntry.value = null;
  presetDate.value = date ?? meta.value?.today ?? '';
  presetDomain.value = presets?.domain;
  presetDirection.value = presets?.direction;
  presetObject.value = presets?.object;
  presetBookType.value = undefined;
  presetPaymentMethod.value = undefined;
  presetCategoryId.value = presets?.categoryId ?? null;
  entryDialogOpen.value = true;
}

function repeatCreate(): void {
  if (!lastCreate.value) return;
  editingEntry.value = null;
  presetDate.value = lastCreate.value.date;
  presetDomain.value = undefined;
  presetDirection.value = undefined;
  presetObject.value = undefined;
  presetBookType.value = lastCreate.value.bookType;
  presetPaymentMethod.value = lastCreate.value.paymentMethod;
  presetCategoryId.value = null;
  entryDialogOpen.value = true;
}

function openEdit(entry: FinanceEntry): void {
  presetCategoryId.value = null;
  presetDirection.value = undefined;
  editingEntry.value = entry;
  entryDialogOpen.value = true;
}

function flashHighlight(id: number): void {
  highlightEntryId.value = id;
  if (highlightTimer) clearTimeout(highlightTimer);
  highlightTimer = setTimeout(() => {
    highlightEntryId.value = null;
    highlightTimer = null;
  }, 1000);
}

async function onEntrySaved(entry?: FinanceEntry): Promise<void> {
  if (entry && !editingEntry.value) {
    tab.value = 'ledger';
    flashHighlight(entry.id);
  }
  await loadMeta();
  await loadGoals();
  refreshKey.value += 1;
}

onBeforeUnmount(() => {
  if (highlightTimer) clearTimeout(highlightTimer);
});

// ---------------- 详情 ----------------
const detailOpen = ref(false);
const detail = ref<Awaited<ReturnType<typeof financeApi.entry>> | null>(null);
const uploadBusy = ref(false);

async function openEntry(id: number): Promise<void> {
  try {
    detail.value = await financeApi.entry(id);
    detailOpen.value = true;
  } catch (err) {
    showFinanceError(toast, err, '账目详情加载失败');
  }
}

async function refreshDetail(): Promise<void> {
  if (!detail.value) return;
  try {
    detail.value = await financeApi.entry(detail.value.entry.id);
  } catch {
    detailOpen.value = false;
  }
}

async function onUpload(event: Event): Promise<void> {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  if (!file || !detail.value) return;
  uploadBusy.value = true;
  try {
    await financeApi.uploadAttachment(detail.value.entry.id, file);
    await refreshDetail();
  } catch (err) {
    showFinanceError(toast, err, '图片上传失败');
  } finally {
    uploadBusy.value = false;
    input.value = '';
  }
}

const deleteEntryOpen = ref(false);
const deleteReason = ref('');
const deletingEntry = ref(false);
const deleteNeedsReason = computed(() => {
  if (!detail.value) return false;
  if (detail.value.viewingOtherPersonal) return true;
  const e = detail.value.entry;
  return e.bookType === 'personal' && e.ownerUserId !== auth.user?.id;
});

function askDeleteEntry(): void {
  deleteReason.value = '';
  deleteEntryOpen.value = true;
}

async function confirmDeleteEntry(): Promise<void> {
  if (!detail.value) return;
  if (deleteNeedsReason.value && !deleteReason.value.trim()) {
    toast.push('删除他人个人账目必须填写原因', 'danger');
    return;
  }
  deletingEntry.value = true;
  try {
    await financeApi.deleteEntry(detail.value.entry.id, deleteReason.value.trim() ? { reasonText: deleteReason.value.trim() } : undefined);
    toast.push('账目已删除', 'success');
    deleteEntryOpen.value = false;
    detailOpen.value = false;
    await onEntrySaved();
  } catch (err) {
    showFinanceError(toast, err, '删除失败');
  } finally {
    deletingEntry.value = false;
  }
}

async function manualSettle(settle: boolean): Promise<void> {
  if (!detail.value) return;
  try {
    const res = settle ? await financeApi.manualSettle(detail.value.entry.id) : await financeApi.cancelManualSettle(detail.value.entry.id);
    detail.value = { ...detail.value, entry: res.entry };
    toast.push(settle ? '已标记为结清' : '已撤销手动结清', 'success');
    refreshKey.value += 1;
  } catch (err) {
    showFinanceError(toast, err);
  }
}

async function retryTodo(): Promise<void> {
  if (!detail.value) return;
  const linked = new Set((detail.value.entry.todoLinks ?? []).map((l) => l.memberUserId));
  const missing = (meta.value?.members ?? []).filter((m) => m.status === 'active' && m.id !== auth.user?.id && !linked.has(m.id)).slice(0, 3 - linked.size).map((m) => m.id);
  if (missing.length === 0) {
    toast.push('没有可补建的家人待办', 'neutral');
    return;
  }
  try {
    const res = await financeApi.retryTodo(detail.value.entry.id, { todoMembers: missing });
    detail.value = { ...detail.value, entry: res.entry };
    toast.push(res.failures.length ? '部分待办创建失败，请稍后重试' : '已重新生成待办', res.failures.length ? 'neutral' : 'success');
  } catch (err) {
    showFinanceError(toast, err);
  }
}

const todoLinkTargetId = ref<number | null>(null);
const todoLinkLoading = ref(false);

async function confirmDeleteTodoLink(): Promise<void> {
  if (todoLinkTargetId.value === null) return;
  todoLinkLoading.value = true;
  try {
    await financeApi.deleteTodoLink(todoLinkTargetId.value);
    todoLinkTargetId.value = null;
    await refreshDetail();
    toast.push('已解除关联', 'success');
  } catch (err) {
    showFinanceError(toast, err);
  } finally {
    todoLinkLoading.value = false;
  }
}

const attachmentTargetId = ref<number | null>(null);
const attachmentLoading = ref(false);

async function confirmRemoveAttachment(): Promise<void> {
  if (attachmentTargetId.value === null) return;
  attachmentLoading.value = true;
  try {
    await financeApi.deleteAttachment(attachmentTargetId.value);
    attachmentTargetId.value = null;
    await refreshDetail();
  } catch (err) {
    showFinanceError(toast, err);
  } finally {
    attachmentLoading.value = false;
  }
}

function goSettleFromDetail(): void {
  if (!detail.value?.entry.objectId) return;
  detailOpen.value = false;
  tab.value = 'exchanges';
}

onMounted(async () => {
  await Promise.all([loadMeta(), loadGoals()]);
  const qtab = String(route.query.tab ?? '');
  if (tabs.value.some((t) => t.key === qtab)) tab.value = qtab;
  if (route.query.new === '1') {
    const domainRaw = String(route.query.domain ?? '');
    const objectType = String(route.query.objectType ?? '');
    const objectId = Number(route.query.objectId ?? 0);
    const categoryId = Number(route.query.categoryId ?? 0);
    openCreate(undefined, {
      domain: domainRaw === 'loan' || domainRaw === 'favor' ? domainRaw : undefined,
      categoryId: Number.isInteger(categoryId) && categoryId > 0 ? categoryId : null,
      object: (objectType === 'user' || objectType === 'contact') && objectId > 0
        ? { type: objectType, id: objectId, name: String(route.query.objectName ?? '') }
        : undefined,
    });
  }
  if (route.query.open) void openEntry(Number(route.query.open));
});
</script>

<template>
  <section class="finance at-page">
    <header class="finance__head at-page__header">
      <div>
        <h1 class="at-page__title">家庭记账</h1>
        <p class="at-page__subtitle">今天 {{ meta?.today ?? '—' }} · 记录每一笔，心里更有数</p>
      </div>
      <div class="finance__head-actions">
        <AppButton type="button" @click="openCreate()">记一笔</AppButton>
      </div>
    </header>

    <AppTabs v-model="tab" :tabs="tabs" aria-label="记账功能" />

    <div v-if="lastCreate && tab === 'ledger'" class="fin-repeat">
      <span>已记一笔，可以继续记</span>
      <AppButton size="sm" variant="outline" type="button" @click="repeatCreate">再记一笔</AppButton>
    </div>

    <FinanceLedgerTab
      v-if="tab === 'ledger'"
      :meta="meta"
      :refresh-key="refreshKey"
      :highlight-entry-id="highlightEntryId"
      :initial-filters="initialFilters"
      @open-entry="openEntry"
      @create="openCreate()"
    />
    <FinanceCalendarTab
      v-else-if="tab === 'calendar'"
      :meta="meta"
      :refresh-key="refreshKey"
      @open-entry="openEntry"
      @create="openCreate"
    />
    <FinanceStatsTab v-else-if="tab === 'stats'" :meta="meta" :refresh-key="refreshKey" :initial-scope="initialScope" />
    <FinanceBudgetTab v-else-if="tab === 'budget'" :meta="meta" :refresh-key="refreshKey" />
    <FinanceRecurringTab v-else-if="tab === 'recurring'" :meta="meta" :refresh-key="refreshKey" @open-entry="openEntry" />
    <FinanceSavingsTab v-else-if="tab === 'savings'" :meta="meta" :refresh-key="refreshKey" />
    <FinanceExchangesTab v-else-if="tab === 'exchanges'" :refresh-key="refreshKey" />
    <FinanceRecordsTab v-else-if="tab === 'records'" :meta="meta" :refresh-key="refreshKey" />

    <AppDialog v-model="detailOpen" :title="detail ? `账目详情 #${detail.entry.id}` : '账目详情'" size="md">
      <div v-if="detail" class="fin-detail">
        <div class="fin-detail__amount">{{ formatYuan(detail.entry.amountCents) }}</div>
        <p class="fin-hint">{{ detail.entry.entryDate }} {{ detail.entry.entryTime ?? '' }} · {{ detail.entry.bookType === 'family' ? '家庭账本' : '我的账本' }} · {{ detail.entry.createdByName }}</p>
        <p v-if="detail.viewingOtherPersonal" class="fin-warn">正在查看 {{ detail.entry.ownerName }} 的个人账目（管理员视图，已记录审计）</p>
        <dl class="fin-dl">
          <dt>归类</dt><dd>{{ entryLabel(detail.entry) }}</dd>
          <dt>受益成员</dt><dd>{{ detail.entry.beneficiaryName || '未指定' }}</dd>
          <dt>支付方式</dt><dd>{{ detail.entry.paymentMethod || '未选择' }}</dd>
          <dt>备注</dt><dd>{{ detail.entry.note || '—' }}</dd>
          <dt v-if="detail.entry.merchant">商家/对方</dt><dd v-if="detail.entry.merchant">{{ detail.entry.merchant }}</dd>
          <dt v-if="detail.entry.refundCents > 0">退款</dt><dd v-if="detail.entry.refundCents > 0">{{ formatYuan(detail.entry.refundCents) }}（{{ detail.entry.refundDate }}）</dd>
          <dt v-if="detail.entry.tags.length">标签</dt><dd v-if="detail.entry.tags.length">{{ detail.entry.tags.map((t) => '#' + t).join(' ') }}</dd>
          <dt v-if="detail.entry.festivalKey">节日</dt><dd v-if="detail.entry.festivalKey">{{ detail.entry.festivalKey }}</dd>
          <dt v-if="detail.entry.exchangeState">勾清</dt><dd v-if="detail.entry.exchangeState">{{ settleLabel(detail.entry) }} · 剩余 {{ formatYuan(detail.entry.outstandingCents ?? 0) }}</dd>
          <dt v-if="detail.savingsDeposits.length">存钱关联</dt><dd v-if="detail.savingsDeposits.length"><span v-for="d in detail.savingsDeposits" :key="d.id" class="fin-pill">{{ d.goalName }} {{ formatYuan(d.amountCents) }}</span></dd>
        </dl>

        <div class="fin-detail__section">
          <span class="fin-sub__title">待办处理（{{ detail.entry.todoSettledCount ?? 0 }}/{{ detail.entry.todoTotalCount ?? 0 }} 已结清）</span>
          <div v-for="link in detail.entry.todoLinks ?? []" :key="link.id" class="fin-todo-link">
            <span>{{ link.memberName }} · {{ link.taskTitle }} <span class="fin-tag">{{ link.settledAt ? '已结清' : (link.taskStatus === 'completed' ? '待办已完成' : '待处理') }}</span></span>
            <AppButton variant="ghost" size="sm" type="button" @click="todoLinkTargetId = link.id">解除</AppButton>
          </div>
          <p v-if="!(detail.entry.todoLinks ?? []).length" class="fin-hint">没有关联待办。</p>
        </div>

        <div class="fin-detail__section">
          <span class="fin-sub__title">图片（{{ detail.entry.attachments?.length ?? 0 }}/9）</span>
          <div class="fin-record__atts">
            <figure v-for="att in detail.entry.attachments ?? []" :key="att.id">
              <img :src="`${att.url}?thumbnail=1`" :alt="att.originalName" loading="lazy" />
              <button type="button" class="fin-link-btn" @click="attachmentTargetId = att.id">删除</button>
            </figure>
          </div>
          <label class="fin-link">
            {{ uploadBusy ? '上传中…' : '添加图片（JPEG/PNG/WebP/HEIC，≤10 MiB）' }}
            <input type="file" accept="image/jpeg,image/png,image/webp,image/heic,image/heif" class="at-sr-only" :disabled="uploadBusy" @change="onUpload" />
          </label>
        </div>

        <div class="fin-actions">
          <AppButton variant="outline" size="sm" type="button" @click="openEdit(detail.entry)">编辑</AppButton>
          <AppButton variant="outline" size="sm" type="button" @click="retryTodo">补建待办</AppButton>
          <AppButton v-if="detail.entry.settleState && (detail.entry.bookType !== 'personal' || detail.entry.ownerUserId === auth.user?.id)" variant="outline" size="sm" type="button" @click="manualSettle(detail.entry.manualSettledAt == null)">
            {{ detail.entry.manualSettledAt != null ? '撤销手动结清' : '手动整体结清' }}
          </AppButton>
          <AppButton v-if="detail.entry.exchangeState && detail.entry.exchangeState !== 'settled'" variant="outline" size="sm" type="button" @click="goSettleFromDetail">前往勾清</AppButton>
          <AppButton variant="danger" size="sm" type="button" @click="askDeleteEntry">删除</AppButton>
        </div>
      </div>
    </AppDialog>

    <AppDialog v-model="deleteEntryOpen" title="删除账目" size="sm">
      <div class="at-stack">
        <p class="fin-hint">关联的未完成待办会同步取消，删除操作会记入审计。</p>
        <AppField v-if="deleteNeedsReason" label="删除原因" for-id="delete-reason" hint="删除他人个人账目必须填写原因">
          <AppInput id="delete-reason" v-model="deleteReason" placeholder="例如：重复记账，经本人确认" />
        </AppField>
      </div>
      <template #footer>
        <AppButton variant="ghost" @click="deleteEntryOpen = false">取消</AppButton>
        <AppButton variant="danger" :loading="deletingEntry" @click="confirmDeleteEntry">删除</AppButton>
      </template>
    </AppDialog>

    <AppConfirmDialog
      :model-value="todoLinkTargetId !== null"
      title="解除待办关联"
      message="解除关联后待办保留但不再反映结清状态，确定解除？"
      confirm-text="解除"
      :loading="todoLinkLoading"
      @update:model-value="todoLinkTargetId = null"
      @confirm="confirmDeleteTodoLink"
    />

    <AppConfirmDialog
      :model-value="attachmentTargetId !== null"
      title="删除图片"
      message="确定删除这张图片？"
      confirm-text="删除"
      danger
      :loading="attachmentLoading"
      @update:model-value="attachmentTargetId = null"
      @confirm="confirmRemoveAttachment"
    />

    <FinanceEntryDialog
      v-model="entryDialogOpen"
      :meta="meta"
      :entry="editingEntry"
      :preset-date="presetDate"
      :goals="goals"
      :preset-domain="presetDomain"
      :preset-object="presetObject"
      :preset-book-type="presetBookType"
      :preset-payment-method="presetPaymentMethod"
      :preset-category-id="presetCategoryId"
      :preset-direction="presetDirection"
      @saved="onEntrySaved"
      @repeat="lastCreate = $event"
    />
  </section>
</template>

<style src="./finance/finance.css"></style>
