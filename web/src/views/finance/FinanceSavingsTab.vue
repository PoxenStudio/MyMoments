<script setup lang="ts">
import { onMounted, reactive, ref, watch } from 'vue';
import AppButton from '@/components/base/AppButton.vue';
import AppConfirmDialog from '@/components/base/AppConfirmDialog.vue';
import AppDialog from '@/components/base/AppDialog.vue';
import AppEmptyState from '@/components/base/AppEmptyState.vue';
import AppIcon from '@/components/base/AppIcon.vue';
import { downloadCsvFile, financeApi, formatYuan, parseYuanToCents, type FinanceMeta, type SavingsGoal, type SavingsPeriod } from '@/api/finance';
import { useAuthStore } from '@/stores/auth';
import { useToastStore } from '@/stores/toast';
import { periodLabel, showFinanceError } from './shared';

const props = defineProps<{ meta: FinanceMeta | null; refreshKey: number }>();

const auth = useAuthStore();
const toast = useToastStore();

const goals = ref<SavingsGoal[]>([]);
const goalDialogOpen = ref(false);
const editingGoalId = ref<number | null>(null);
const goalForm = reactive({ ownerUserId: 0, name: '', targetText: '', cycle: 'monthly', perPeriodText: '', startDate: '', endType: 'target', endDate: '', visibility: 'private', note: '' });
const goalDetailOpen = ref(false);
const goalDetail = ref<{ goal: SavingsGoal; viewingOthers: boolean } | null>(null);
const goalPeriods = ref<SavingsPeriod[]>([]);
const goalSummary = ref<Record<string, number>>({});
const goalYear = ref(new Date().getFullYear());
const deleteGoalTarget = ref<SavingsGoal | null>(null);
const deletingGoal = ref(false);
const deleteDepositId = ref<number | null>(null);
const deletingDeposit = ref(false);

async function loadGoals(): Promise<void> {
  try {
    const res = await financeApi.savingsGoals();
    goals.value = res.items;
  } catch (err) {
    showFinanceError(toast, err, '存钱目标加载失败');
  }
}

function openGoalCreate(): void {
  editingGoalId.value = null;
  Object.assign(goalForm, { ownerUserId: auth.user?.id ?? 0, name: '', targetText: '', cycle: 'monthly', perPeriodText: '', startDate: props.meta?.today ?? '', endType: 'target', endDate: '', visibility: 'private', note: '' });
  goalDialogOpen.value = true;
}

function openGoalEdit(g: SavingsGoal): void {
  editingGoalId.value = g.id;
  Object.assign(goalForm, {
    ownerUserId: g.ownerUserId, name: g.name, targetText: (g.targetCents / 100).toFixed(2), cycle: g.cycle,
    perPeriodText: (g.perPeriodCents / 100).toFixed(2), startDate: g.startDate, endType: g.endType,
    endDate: g.endDate ?? '', visibility: g.visibility, note: g.note ?? '',
  });
  goalDialogOpen.value = true;
}

async function saveGoal(): Promise<void> {
  const targetCents = parseYuanToCents(goalForm.targetText);
  if (!Number.isFinite(targetCents) || targetCents <= 0) {
    toast.push('请输入正确的目标金额', 'danger');
    return;
  }
  const perPeriodCents = goalForm.cycle === 'once' ? targetCents : parseYuanToCents(goalForm.perPeriodText || '0');
  if (goalForm.cycle !== 'once' && (!Number.isFinite(perPeriodCents) || perPeriodCents <= 0)) {
    toast.push('请输入正确的每期目标金额', 'danger');
    return;
  }
  const body: Record<string, unknown> = {
    ownerUserId: goalForm.ownerUserId, name: goalForm.name.trim(), targetCents, cycle: goalForm.cycle,
    perPeriodCents, startDate: goalForm.startDate, endType: goalForm.endType,
    endDate: goalForm.endType === 'date' ? goalForm.endDate : null, visibility: goalForm.visibility, note: goalForm.note.trim() || null,
  };
  try {
    if (editingGoalId.value) {
      await financeApi.updateSavingsGoal(editingGoalId.value, body);
      toast.push('目标已更新（金额变更只影响未来期次）', 'success');
    } else {
      await financeApi.createSavingsGoal(body);
      toast.push('存钱目标已创建', 'success');
    }
    goalDialogOpen.value = false;
    await loadGoals();
  } catch (err) {
    showFinanceError(toast, err, '目标保存失败');
  }
}

async function loadGoalDetail(id: number): Promise<void> {
  try {
    const g = await financeApi.savingsGoal(id);
    const p = await financeApi.savingsPeriods(id, goalYear.value);
    goalDetail.value = g;
    goalPeriods.value = p.items;
    goalSummary.value = p.summary;
  } catch (err) {
    showFinanceError(toast, err, '目标详情加载失败');
  }
}

async function openGoalDetail(g: SavingsGoal): Promise<void> {
  goalDetailOpen.value = true;
  await loadGoalDetail(g.id);
}

async function goalLifecycle(g: SavingsGoal, action: 'end' | 'reopen'): Promise<void> {
  try {
    if (action === 'end') await financeApi.endSavingsGoal(g.id);
    else await financeApi.reopenSavingsGoal(g.id);
    goalDetailOpen.value = false;
    await loadGoals();
  } catch (err) {
    showFinanceError(toast, err);
  }
}

async function confirmDeleteGoal(): Promise<void> {
  if (!deleteGoalTarget.value) return;
  deletingGoal.value = true;
  try {
    await financeApi.deleteSavingsGoal(deleteGoalTarget.value.id);
    toast.push('目标已归档', 'success');
    goalDetailOpen.value = false;
    deleteGoalTarget.value = null;
    await loadGoals();
  } catch (err) {
    showFinanceError(toast, err);
  } finally {
    deletingGoal.value = false;
  }
}

async function markPeriod(periodKey: string, status: string): Promise<void> {
  if (!goalDetail.value) return;
  try {
    await financeApi.markSavingsPeriod(goalDetail.value.goal.id, periodKey, status);
    await loadGoalDetail(goalDetail.value.goal.id);
    await loadGoals();
  } catch (err) {
    showFinanceError(toast, err);
  }
}

async function confirmRemoveDeposit(): Promise<void> {
  if (!goalDetail.value || deleteDepositId.value === null) return;
  deletingDeposit.value = true;
  try {
    await financeApi.deleteSavingsDeposit(deleteDepositId.value);
    deleteDepositId.value = null;
    await loadGoalDetail(goalDetail.value.goal.id);
    await loadGoals();
  } catch (err) {
    showFinanceError(toast, err);
  } finally {
    deletingDeposit.value = false;
  }
}

async function exportGoalCsv(): Promise<void> {
  if (!goalDetail.value) return;
  try {
    await downloadCsvFile(financeApi.savingsExportUrl(goalDetail.value.goal.id, goalYear.value), '存钱目标.csv');
  } catch (err) {
    showFinanceError(toast, err, '导出失败');
  }
}

function goalProgress(g: SavingsGoal): number {
  if (g.targetCents <= 0) return 0;
  return Math.min(100, Math.round((g.savedCents / g.targetCents) * 100));
}

onMounted(() => {
  void loadGoals();
});

watch(() => props.refreshKey, () => {
  void loadGoals();
});
</script>

<template>
  <div class="finance__panel">
    <div class="fin-toolbar">
      <span class="fin-hint">存钱目标关联家庭收入账目，分手动/周期达成与未达成状态</span>
      <AppButton size="sm" type="button" @click="openGoalCreate">新建目标</AppButton>
    </div>
    <div v-if="goals.length" class="fin-goals">
      <button v-for="g in goals" :key="g.id" type="button" class="fin-goal" @click="openGoalDetail(g)">
        <span class="fin-goal__head">
          <strong>{{ g.name }}</strong>
          <span class="fin-tag fin-tag--soft">{{ g.status === 'ended' ? '已结束' : g.visibility === 'family' ? '全家可见' : '仅自己' }}</span>
        </span>
        <span class="fin-goal__meta">{{ g.ownerName }} · {{ g.cycle === 'once' ? '一次性' : g.cycle === 'weekly' ? '每周' : g.cycle === 'monthly' ? '每月' : '每年' }} · 每期 {{ formatYuan(g.perPeriodCents) }}</span>
        <div class="fin-bar"><span class="fin-bar__fill" :style="{ width: goalProgress(g) + '%' }" /></div>
        <span class="fin-goal__nums">{{ formatYuan(g.savedCents) }} / {{ formatYuan(g.targetCents) }}（{{ goalProgress(g) }}%）</span>
        <span v-if="g.periods?.length" class="fin-hint">本期 {{ periodLabel[g.periods[0]?.status ?? ''] ?? g.periods[0]?.status }} · {{ formatYuan(g.periods[0]?.savedCents ?? 0) }} / {{ formatYuan(g.periods[0]?.targetCents ?? 0) }}</span>
      </button>
    </div>
    <AppEmptyState v-else title="还没有存钱目标" description="为自己或孩子设一个有期限的小目标" icon="wallet" />

    <AppDialog v-model="goalDialogOpen" :title="editingGoalId ? '编辑存钱目标' : '新建存钱目标'" size="md">
      <form class="fin-dialog-form" @submit.prevent="saveGoal">
        <div class="fin-form-row">
          <label v-if="meta?.isAdmin && !editingGoalId" class="fin-field">
            <span>归属成员</span>
            <select v-model.number="goalForm.ownerUserId">
              <option v-for="m in meta?.members ?? []" :key="m.id" :value="m.id" :disabled="m.status !== 'active'">{{ m.displayName }}{{ m.status !== 'active' ? '（已停用）' : '' }}</option>
            </select>
          </label>
          <label class="fin-field"><span>目标名称</span><input v-model="goalForm.name" maxlength="20" required /></label>
          <label class="fin-field"><span>目标金额（元）</span><input v-model="goalForm.targetText" inputmode="decimal" required /></label>
        </div>
        <div class="fin-form-row">
          <label class="fin-field">
            <span>存钱周期</span>
            <select v-model="goalForm.cycle">
              <option value="once">一次性</option><option value="weekly">每周</option><option value="monthly">每月</option><option value="yearly">每年</option>
            </select>
          </label>
          <label v-if="goalForm.cycle !== 'once'" class="fin-field"><span>每期目标（元）</span><input v-model="goalForm.perPeriodText" inputmode="decimal" required /></label>
          <label class="fin-field"><span>开始日期</span><input v-model="goalForm.startDate" type="date" required /></label>
        </div>
        <div class="fin-form-row">
          <label class="fin-field">
            <span>结束条件</span>
            <select v-model="goalForm.endType">
              <option value="target">达成目标金额自动结束</option><option value="date">到指定日期结束</option><option value="never">长期不结束</option>
            </select>
          </label>
          <label v-if="goalForm.endType === 'date'" class="fin-field"><span>结束日期</span><input v-model="goalForm.endDate" type="date" /></label>
          <label class="fin-field">
            <span>可见性</span>
            <select v-model="goalForm.visibility"><option value="private">仅自己与管理员</option><option value="family">全家可见</option></select>
          </label>
        </div>
        <label class="fin-field"><span>备注（选填）</span><input v-model="goalForm.note" maxlength="200" /></label>
        <div class="fin-actions">
          <AppButton variant="ghost" type="button" @click="goalDialogOpen = false">取消</AppButton>
          <AppButton type="submit">保存</AppButton>
        </div>
      </form>
    </AppDialog>

    <AppDialog v-model="goalDetailOpen" :title="goalDetail ? goalDetail.goal.name : '存钱目标'" size="md">
      <div v-if="goalDetail" class="fin-detail">
        <div class="fin-detail__amount">{{ formatYuan(goalDetail.goal.savedCents) }} <small>/ {{ formatYuan(goalDetail.goal.targetCents) }}</small></div>
        <p class="fin-hint">{{ goalDetail.goal.ownerName }} · {{ goalDetail.goal.visibility === 'family' ? '全家可见' : '仅自己与管理员' }} · 状态：{{ goalDetail.goal.status === 'ended' ? '已结束' : '进行中' }}<span v-if="goalDetail.viewingOthers">（他人目标）</span></p>
        <div class="fin-bar"><span class="fin-bar__fill" :style="{ width: goalProgress(goalDetail.goal) + '%' }" /></div>
        <div class="fin-actions">
          <AppButton v-if="goalDetail.goal.ownerUserId === auth.user?.id || meta?.isAdmin" variant="outline" size="sm" type="button" @click="goalDetailOpen = false; openGoalEdit(goalDetail.goal)">编辑</AppButton>
          <AppButton v-if="goalDetail.goal.status === 'active' && (goalDetail.goal.ownerUserId === auth.user?.id || meta?.isAdmin)" variant="outline" size="sm" type="button" @click="goalLifecycle(goalDetail.goal, 'end')">结束目标</AppButton>
          <AppButton v-if="goalDetail.goal.status === 'ended' && (goalDetail.goal.ownerUserId === auth.user?.id || meta?.isAdmin)" variant="outline" size="sm" type="button" @click="goalLifecycle(goalDetail.goal, 'reopen')">重新开启</AppButton>
          <AppButton v-if="goalDetail.goal.ownerUserId === auth.user?.id || meta?.isAdmin" variant="danger" size="sm" type="button" @click="deleteGoalTarget = goalDetail.goal">删除（归档）</AppButton>
          <AppButton variant="ghost" size="sm" type="button" @click="exportGoalCsv">
            <AppIcon name="download" :size="16" /> 导出年度 CSV
          </AppButton>
        </div>

        <div v-if="goalDetail.goal.cycle !== 'once'" class="fin-detail__section">
          <span class="fin-sub__title">期次与达成</span>
          <p v-if="goalSummary.periodsTotal !== undefined" class="fin-hint">
            {{ goalYear }} 年：达成 {{ goalSummary.achievedCount ?? 0 }}/{{ goalSummary.periodsTotal ?? 0 }}，达成率 {{ Math.round((goalSummary.achieveRate ?? 0) * 100) }}%，超额 {{ goalSummary.exceededCount ?? 0 }} 期，最长连续 {{ goalSummary.longestStreak ?? 0 }} 期
          </p>
          <div v-for="p in goalPeriods" :key="p.periodKey" class="fin-period">
            <div class="fin-period__head">
              <span>{{ p.periodKey }} · {{ p.periodStart }} ~ {{ p.periodEnd }}</span>
              <span class="fin-tag">{{ periodLabel[p.status] ?? p.status }}{{ p.manualStatus ? '（手动）' : '' }}</span>
            </div>
            <div class="fin-period__body">
              <span>{{ formatYuan(p.savedCents) }} / {{ formatYuan(p.targetCents) }}</span>
              <span v-if="(goalDetail.goal.ownerUserId === auth.user?.id || meta?.isAdmin) && p.status !== 'planned'" class="fin-row__actions">
                <button type="button" class="fin-link-btn" @click="markPeriod(p.periodKey, p.manualStatus === 'achieved' ? '' : 'achieved')">{{ p.manualStatus === 'achieved' ? '取消已达成' : '标记已达成' }}</button>
                <button type="button" class="fin-link-btn" @click="markPeriod(p.periodKey, p.manualStatus === 'missed' ? '' : 'missed')">{{ p.manualStatus === 'missed' ? '取消未达成' : '标记未达成' }}</button>
              </span>
            </div>
          </div>
        </div>

        <div v-if="goalDetail.goal.deposits?.length" class="fin-detail__section">
          <span class="fin-sub__title">存入明细</span>
          <div v-for="d in goalDetail.goal.deposits" :key="d.id" class="fin-period">
            <div class="fin-period__head">
              <span>{{ d.entryDate || '—' }} · {{ d.categoryName || '收入' }} · 存入人：{{ d.depositorName }}</span>
              <span class="fin-row__actions">
                <strong>{{ formatYuan(d.amountCents) }}</strong>
                <button v-if="d.depositorUserId === auth.user?.id || goalDetail.goal.ownerUserId === auth.user?.id" type="button" class="fin-link-btn" @click="deleteDepositId = d.id">删除</button>
              </span>
            </div>
          </div>
        </div>
        <p v-else class="fin-hint">暂无存入记录；在家庭收入的「记一笔」中勾选存入目标即可关联。</p>
      </div>
    </AppDialog>

    <AppConfirmDialog
      :model-value="deleteGoalTarget !== null"
      title="删除存钱目标"
      :message="`确定删除目标「${deleteGoalTarget?.name ?? ''}」？历史存入记录会保留可查。`"
      confirm-text="删除"
      danger
      :loading="deletingGoal"
      @update:model-value="deleteGoalTarget = null"
      @confirm="confirmDeleteGoal"
    />

    <AppConfirmDialog
      :model-value="deleteDepositId !== null"
      title="删除存入关联"
      message="确定删除这条存入关联？对应收入账目不受影响。"
      confirm-text="删除"
      danger
      :loading="deletingDeposit"
      @update:model-value="deleteDepositId = null"
      @confirm="confirmRemoveDeposit"
    />
  </div>
</template>
