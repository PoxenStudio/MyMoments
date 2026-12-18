<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue';
import AppButton from '@/components/base/AppButton.vue';
import AppConfirmDialog from '@/components/base/AppConfirmDialog.vue';
import AppDialog from '@/components/base/AppDialog.vue';
import AppEmptyState from '@/components/base/AppEmptyState.vue';
import { financeApi, formatYuan, parseYuanToCents, type FinanceMeta, type RecurringTemplate } from '@/api/finance';
import { useToastStore } from '@/stores/toast';
import { showFinanceError } from './shared';

const props = defineProps<{ meta: FinanceMeta | null; refreshKey: number }>();
const emit = defineEmits<{ openEntry: [id: number] }>();

const toast = useToastStore();

const templates = ref<RecurringTemplate[]>([]);
const tplDialogOpen = ref(false);
const editingTplId = ref<number | null>(null);
const tplForm = reactive({
  name: '', bookType: 'personal', direction: 'expense', categoryId: 0, amountText: '', paymentMethod: '',
  recurUnit: 'month', intervalN: 1, weekday: new Date().getDay(), dayOfMonth: 1, monthOfYear: 1,
  startDate: '', endType: 'never', endDate: '', maxOccurrences: 12, autoPost: true, reminderOffsetDays: 0, note: '', scope: 'future',
});
const tplCategories = computed(() => (props.meta?.categories ?? []).filter((c) => c.appliesTo === tplForm.direction));
const occDialogOpen = ref(false);
const occTpl = ref<RecurringTemplate | null>(null);
const occurrences = ref<{ date: string; periodKey: string; status: string; entryId?: number }[]>([]);
const deleteTarget = ref<RecurringTemplate | null>(null);
const deleting = ref(false);

async function loadTemplates(): Promise<void> {
  try {
    const res = await financeApi.templates();
    templates.value = res.items;
  } catch (err) {
    showFinanceError(toast, err, '周期列表加载失败');
  }
}

function openTplCreate(): void {
  editingTplId.value = null;
  Object.assign(tplForm, {
    name: '', bookType: 'personal', direction: 'expense', categoryId: 0, amountText: '', paymentMethod: '',
    recurUnit: 'month', intervalN: 1, weekday: new Date().getDay(), dayOfMonth: 1, monthOfYear: 1,
    startDate: props.meta?.today ?? '', endType: 'never', endDate: '', maxOccurrences: 12, autoPost: true, reminderOffsetDays: 0, note: '', scope: 'future',
  });
  tplDialogOpen.value = true;
}

function openTplEdit(t: RecurringTemplate): void {
  editingTplId.value = t.id;
  Object.assign(tplForm, {
    name: t.name, bookType: t.bookType, direction: t.direction, categoryId: t.categoryId,
    amountText: (t.amountCents / 100).toFixed(2), paymentMethod: t.paymentMethod ?? '',
    recurUnit: t.recurUnit, intervalN: t.intervalN, weekday: t.weekday ?? new Date().getDay(),
    dayOfMonth: t.dayOfMonth ?? 1, monthOfYear: t.monthOfYear ?? 1, startDate: t.startDate,
    endType: t.endType, endDate: t.endDate ?? '', maxOccurrences: t.maxOccurrences ?? 12,
    autoPost: t.autoPost, reminderOffsetDays: t.reminderOffsetDays, note: t.note ?? '', scope: 'future',
  });
  tplDialogOpen.value = true;
}

async function saveTemplate(): Promise<void> {
  const amountCents = parseYuanToCents(tplForm.amountText);
  if (!Number.isFinite(amountCents) || amountCents <= 0) {
    toast.push('请输入正确的金额', 'danger');
    return;
  }
  const body: Record<string, unknown> = {
    name: tplForm.name.trim(), bookType: tplForm.bookType, direction: tplForm.direction,
    categoryId: tplForm.categoryId || null, amountCents, paymentMethod: tplForm.paymentMethod || null,
    recurUnit: tplForm.recurUnit, intervalN: tplForm.intervalN, startDate: tplForm.startDate,
    endType: tplForm.endType, autoPost: tplForm.autoPost, reminderOffsetDays: tplForm.reminderOffsetDays,
    note: tplForm.note.trim() || null, scope: tplForm.scope,
  };
  if (tplForm.recurUnit === 'week') body.weekday = tplForm.weekday;
  if (['month', 'quarter', 'year'].includes(tplForm.recurUnit)) body.dayOfMonth = tplForm.dayOfMonth;
  if (tplForm.recurUnit === 'year') body.monthOfYear = tplForm.monthOfYear;
  if (tplForm.endType === 'until_date') body.endDate = tplForm.endDate;
  if (tplForm.endType === 'count') body.maxOccurrences = tplForm.maxOccurrences;
  try {
    if (editingTplId.value) {
      await financeApi.updateTemplate(editingTplId.value, body);
      toast.push('周期模板已更新', 'success');
    } else {
      const res = await financeApi.createTemplate(body);
      toast.push(res.generatedCount > 0 ? `已创建并立即补记 ${res.generatedCount} 笔` : '周期模板已创建', 'success');
    }
    tplDialogOpen.value = false;
    await loadTemplates();
  } catch (err) {
    showFinanceError(toast, err, '模板保存失败');
  }
}

async function tplAction(t: RecurringTemplate, action: 'pause' | 'resume' | 'delete'): Promise<void> {
  if (action === 'delete') {
    deleteTarget.value = t;
    return;
  }
  try {
    if (action === 'pause') await financeApi.pauseTemplate(t.id);
    else await financeApi.resumeTemplate(t.id);
    await loadTemplates();
  } catch (err) {
    showFinanceError(toast, err);
  }
}

async function confirmDeleteTemplate(): Promise<void> {
  if (!deleteTarget.value) return;
  deleting.value = true;
  try {
    await financeApi.deleteTemplate(deleteTarget.value.id);
    toast.push('周期模板已删除', 'success');
    deleteTarget.value = null;
    await loadTemplates();
  } catch (err) {
    showFinanceError(toast, err);
  } finally {
    deleting.value = false;
  }
}

async function openOccurrences(t: RecurringTemplate): Promise<void> {
  occTpl.value = t;
  occDialogOpen.value = true;
  try {
    const res = await financeApi.templateOccurrences(t.id);
    occurrences.value = res.items;
  } catch (err) {
    showFinanceError(toast, err);
    occurrences.value = [];
  }
}

async function skipOccurrence(periodKey: string): Promise<void> {
  if (!occTpl.value) return;
  try {
    await financeApi.skipTemplate(occTpl.value.id, periodKey);
    toast.push('已跳过本期', 'success');
    await openOccurrences(occTpl.value);
  } catch (err) {
    showFinanceError(toast, err);
  }
}

function viewOccurrenceEntry(entryId: number): void {
  occDialogOpen.value = false;
  emit('openEntry', entryId);
}

onMounted(() => {
  void loadTemplates();
});

watch(() => props.refreshKey, () => {
  void loadTemplates();
});
</script>

<template>
  <div class="finance__panel">
    <div class="fin-toolbar">
      <span class="fin-hint">周期收支会按模板自动记账（每日最多补记最近 12 期）</span>
      <AppButton size="sm" type="button" @click="openTplCreate">新建周期</AppButton>
    </div>
    <div v-if="templates.length" class="fin-list">
      <div v-for="t in templates" :key="t.id" class="fin-row fin-row--static">
        <span class="fin-row__main">
          <span class="fin-row__title">
            {{ t.name }}
            <span class="fin-tag">{{ t.bookType === 'family' ? '家庭账本' : '我的账本' }}</span>
            <span class="fin-tag fin-tag--soft">{{ t.status === 'paused' ? '已暂停' : t.autoPost ? '自动入账' : '仅提醒' }}</span>
          </span>
          <span class="fin-row__meta">
            {{ t.categoryName }} · {{ t.startDate }} 起 · {{ t.endType === 'never' ? '长期' : t.endType === 'until_date' ? `至 ${t.endDate}` : `共 ${t.maxOccurrences} 期` }}
            <span v-if="t.lastError"> · 最近失败：{{ t.lastError }}</span>
          </span>
        </span>
        <span class="fin-row__amount">{{ formatYuan(t.amountCents) }}</span>
        <span class="fin-row__actions">
          <AppButton variant="ghost" size="sm" type="button" @click="openOccurrences(t)">期次</AppButton>
          <AppButton variant="ghost" size="sm" type="button" @click="openTplEdit(t)">编辑</AppButton>
          <AppButton v-if="t.status === 'active'" variant="ghost" size="sm" type="button" @click="tplAction(t, 'pause')">暂停</AppButton>
          <AppButton v-else variant="ghost" size="sm" type="button" @click="tplAction(t, 'resume')">恢复</AppButton>
          <AppButton variant="ghost" size="sm" type="button" @click="tplAction(t, 'delete')">删除</AppButton>
        </span>
      </div>
    </div>
    <AppEmptyState v-else title="还没有周期收支" description="房贷、房租、工资等可以设置周期模板自动记账" icon="wallet" />

    <AppDialog v-model="tplDialogOpen" :title="editingTplId ? '编辑周期模板' : '新建周期模板'" size="md">
      <form class="fin-dialog-form" @submit.prevent="saveTemplate">
        <div class="fin-form-row">
          <label class="fin-field"><span>名称</span><input v-model="tplForm.name" maxlength="30" required /></label>
          <label class="fin-field"><span>金额（元）</span><input v-model="tplForm.amountText" inputmode="decimal" required /></label>
        </div>
        <div class="fin-form-row">
          <label class="fin-field">
            <span>账本</span>
            <select v-model="tplForm.bookType"><option value="personal">我的账本</option><option value="family">家庭账本</option></select>
          </label>
          <label class="fin-field">
            <span>资金方向</span>
            <select v-model="tplForm.direction" @change="tplForm.categoryId = 0"><option value="expense">支出</option><option value="income">收入</option><option value="transfer">内部转账</option></select>
          </label>
          <label class="fin-field">
            <span>归类</span>
            <select v-model.number="tplForm.categoryId" required>
              <option :value="0" disabled>请选择归类</option>
              <option v-for="c in tplCategories" :key="c.id" :value="c.id">{{ c.name }}</option>
            </select>
          </label>
        </div>
        <div class="fin-form-row">
          <label class="fin-field">
            <span>重复周期</span>
            <select v-model="tplForm.recurUnit">
              <option value="day">每天</option><option value="week">每周</option><option value="month">每月</option>
              <option value="quarter">每季</option><option value="year">每年</option>
            </select>
          </label>
          <label class="fin-field"><span>每 N 次重复</span><input v-model.number="tplForm.intervalN" type="number" min="1" max="99" /></label>
          <label v-if="tplForm.recurUnit === 'week'" class="fin-field">
            <span>星期几</span>
            <select v-model.number="tplForm.weekday"><option :value="1">周一</option><option :value="2">周二</option><option :value="3">周三</option><option :value="4">周四</option><option :value="5">周五</option><option :value="6">周六</option><option :value="0">周日</option></select>
          </label>
          <label v-if="['month', 'quarter', 'year'].includes(tplForm.recurUnit)" class="fin-field">
            <span>每月第几天（0 表示月末）</span>
            <input v-model.number="tplForm.dayOfMonth" type="number" min="0" max="31" />
          </label>
          <label v-if="tplForm.recurUnit === 'year'" class="fin-field">
            <span>月份</span>
            <input v-model.number="tplForm.monthOfYear" type="number" min="1" max="12" />
          </label>
        </div>
        <div class="fin-form-row">
          <label class="fin-field"><span>开始日期</span><input v-model="tplForm.startDate" type="date" required /></label>
          <label class="fin-field">
            <span>结束条件</span>
            <select v-model="tplForm.endType">
              <option value="never">长期</option><option value="until_date">指定日期</option><option value="count">共 N 期</option>
            </select>
          </label>
          <label v-if="tplForm.endType === 'until_date'" class="fin-field"><span>结束日期</span><input v-model="tplForm.endDate" type="date" /></label>
          <label v-if="tplForm.endType === 'count'" class="fin-field"><span>共几期</span><input v-model.number="tplForm.maxOccurrences" type="number" min="1" max="600" /></label>
        </div>
        <div class="fin-form-row">
          <label class="fin-check"><input v-model="tplForm.autoPost" type="checkbox" /> 到期自动入账</label>
          <label class="fin-field">
            <span>提前提醒</span>
            <select v-model.number="tplForm.reminderOffsetDays">
              <option :value="0">关闭</option><option :value="1">提前 1 天</option><option :value="3">提前 3 天</option><option :value="7">提前 7 天</option>
            </select>
          </label>
          <label v-if="editingTplId" class="fin-field">
            <span>生效范围</span>
            <select v-model="tplForm.scope"><option value="future">仅未来期次</option><option value="current_and_future">本期及未来</option></select>
          </label>
        </div>
        <label class="fin-field"><span>备注（选填）</span><input v-model="tplForm.note" maxlength="200" /></label>
        <div class="fin-actions">
          <AppButton variant="ghost" type="button" @click="tplDialogOpen = false">取消</AppButton>
          <AppButton type="submit">保存</AppButton>
        </div>
      </form>
    </AppDialog>

    <AppDialog v-model="occDialogOpen" :title="occTpl ? `期次 · ${occTpl.name}` : '期次'" size="md">
      <div class="fin-list">
        <div v-for="o in occurrences" :key="o.periodKey" class="fin-row fin-row--static">
          <span class="fin-row__main">
            <span class="fin-row__title">{{ o.date }} <span class="fin-tag">{{ o.periodKey }}</span></span>
            <span class="fin-row__meta">状态：{{ o.status === 'posted' ? '已入账' : o.status === 'skipped' ? '已跳过' : o.status === 'paused' ? '已暂停' : o.status === 'upcoming' ? '待发生' : '待入账' }}</span>
          </span>
          <span class="fin-row__actions">
            <AppButton v-if="o.status === 'upcoming' || o.status === 'due'" variant="ghost" size="sm" type="button" @click="skipOccurrence(o.periodKey)">跳过本期</AppButton>
            <AppButton v-if="o.status === 'posted' && o.entryId" variant="ghost" size="sm" type="button" @click="viewOccurrenceEntry(o.entryId)">查看账目</AppButton>
          </span>
        </div>
        <p v-if="!occurrences.length" class="fin-empty-line">没有期次。</p>
      </div>
    </AppDialog>

    <AppConfirmDialog
      :model-value="deleteTarget !== null"
      title="删除周期模板"
      :message="`确定删除周期模板「${deleteTarget?.name ?? ''}」？已生成账目会保留。`"
      confirm-text="删除"
      danger
      :loading="deleting"
      @update:model-value="deleteTarget = null"
      @confirm="confirmDeleteTemplate"
    />
  </div>
</template>
