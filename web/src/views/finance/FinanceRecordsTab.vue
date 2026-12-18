<script setup lang="ts">
import { onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue';
import AppButton from '@/components/base/AppButton.vue';
import AppConfirmDialog from '@/components/base/AppConfirmDialog.vue';
import AppDialog from '@/components/base/AppDialog.vue';
import AppEmptyState from '@/components/base/AppEmptyState.vue';
import { financeApi, type FinanceMeta, type FinanceRecord } from '@/api/finance';
import { useToastStore } from '@/stores/toast';
import { showFinanceError } from './shared';

const props = defineProps<{ meta: FinanceMeta | null; refreshKey: number }>();

const toast = useToastStore();

const recFilters = reactive({ categoryKey: '', keyword: '', visibility: '' });
const records = ref<FinanceRecord[]>([]);
const recordCats = ref<{ key: string; name: string; isDisabled: boolean; sortOrder: number }[]>([]);
const recCanWrite = ref(false);
const recCanDelete = ref(false);
const recDialogOpen = ref(false);
const editingRecId = ref<number | null>(null);
const recForm = reactive({ categoryKey: '', name: '', content: '', note: '', visibility: 'finance' });
const revealed = reactive<Record<number, string>>({});
const revealTimers = new Map<number, number>();
const deleteRecordTarget = ref<FinanceRecord | null>(null);
const deletingRecord = ref(false);
const deleteAttachmentId = ref<number | null>(null);
const deletingAttachment = ref(false);

async function loadRecords(): Promise<void> {
  try {
    const [list, cats] = await Promise.all([
      financeApi.records({ categoryKey: recFilters.categoryKey || undefined, keyword: recFilters.keyword.trim() || undefined, visibility: recFilters.visibility || undefined }),
      financeApi.recordCategories(),
    ]);
    records.value = list.items;
    recCanWrite.value = list.canWrite;
    recCanDelete.value = list.canDelete;
    recordCats.value = cats.items;
    for (const key of Object.keys(revealed)) {
      const id = Number(key);
      if (!list.items.some((r) => r.id === id)) delete revealed[id];
    }
  } catch (err) {
    showFinanceError(toast, err, '账务档案加载失败');
  }
}

function recCategoryName(key: string): string {
  return recordCats.value.find((c) => c.key === key)?.name ?? key;
}

function openRecCreate(): void {
  editingRecId.value = null;
  Object.assign(recForm, { categoryKey: recordCats.value.find((c) => !c.isDisabled)?.key ?? '', name: '', content: '', note: '', visibility: 'finance' });
  recDialogOpen.value = true;
}

function openRecEdit(rec: FinanceRecord): void {
  editingRecId.value = rec.id;
  Object.assign(recForm, { categoryKey: rec.categoryKey, name: rec.name, content: revealed[rec.id] ?? '', note: rec.note ?? '', visibility: rec.visibility });
  recDialogOpen.value = true;
}

async function saveRecord(): Promise<void> {
  const body = { categoryKey: recForm.categoryKey, name: recForm.name.trim(), content: recForm.content.trim(), note: recForm.note.trim() || null, visibility: recForm.visibility };
  if (!body.name || !body.content) {
    toast.push('请填写名称与内容', 'danger');
    return;
  }
  try {
    if (editingRecId.value) {
      await financeApi.updateRecord(editingRecId.value, body);
      delete revealed[editingRecId.value];
    } else {
      await financeApi.createRecord(body);
    }
    toast.push('档案已保存', 'success');
    recDialogOpen.value = false;
    await loadRecords();
  } catch (err) {
    showFinanceError(toast, err, '档案保存失败');
  }
}

async function confirmDeleteRecord(): Promise<void> {
  if (!deleteRecordTarget.value) return;
  deletingRecord.value = true;
  try {
    await financeApi.deleteRecord(deleteRecordTarget.value.id);
    toast.push('档案已删除', 'success');
    deleteRecordTarget.value = null;
    await loadRecords();
  } catch (err) {
    showFinanceError(toast, err);
  } finally {
    deletingRecord.value = false;
  }
}

async function toggleReveal(rec: FinanceRecord): Promise<void> {
  if (revealed[rec.id]) {
    delete revealed[rec.id];
    const t = revealTimers.get(rec.id);
    if (t) window.clearTimeout(t);
    revealTimers.delete(rec.id);
    return;
  }
  try {
    const res = await financeApi.record(rec.id, true);
    revealed[rec.id] = res.record.content;
    const timer = window.setTimeout(() => {
      delete revealed[rec.id];
      revealTimers.delete(rec.id);
    }, 30000);
    revealTimers.set(rec.id, timer);
  } catch (err) {
    showFinanceError(toast, err, '查看完整内容失败');
  }
}

async function uploadRecAttachment(rec: FinanceRecord, event: Event): Promise<void> {
  const input = event.target as HTMLInputElement;
  const file = input.files?.[0];
  if (!file) return;
  try {
    await financeApi.uploadRecordAttachment(rec.id, file);
    toast.push('图片已上传', 'success');
    await loadRecords();
  } catch (err) {
    showFinanceError(toast, err, '图片上传失败');
  } finally {
    input.value = '';
  }
}

async function confirmRemoveAttachment(): Promise<void> {
  if (deleteAttachmentId.value === null) return;
  deletingAttachment.value = true;
  try {
    await financeApi.deleteRecordAttachment(deleteAttachmentId.value);
    deleteAttachmentId.value = null;
    await loadRecords();
  } catch (err) {
    showFinanceError(toast, err);
  } finally {
    deletingAttachment.value = false;
  }
}

onMounted(() => {
  void loadRecords();
});

watch(() => props.refreshKey, () => {
  void loadRecords();
});

onBeforeUnmount(() => {
  for (const timer of revealTimers.values()) window.clearTimeout(timer);
});
</script>

<template>
  <div class="finance__panel">
    <div class="fin-filters">
      <select v-model="recFilters.categoryKey" aria-label="档案类别" @change="loadRecords">
        <option value="">全部类别</option>
        <option v-for="c in recordCats" :key="c.key" :value="c.key">{{ c.name }}{{ c.isDisabled ? '（已停用）' : '' }}</option>
      </select>
      <input v-model="recFilters.keyword" type="search" aria-label="搜索档案名称或备注" placeholder="搜索名称或备注" @keyup.enter="loadRecords" />
      <select v-if="meta?.canViewHousehold" v-model="recFilters.visibility" aria-label="可见范围" @change="loadRecords">
        <option value="">全部可见范围</option>
        <option value="family">全家可见</option>
        <option value="finance">仅管理员/财务查看者</option>
      </select>
      <AppButton v-if="recCanWrite" size="sm" type="button" @click="openRecCreate">新增档案</AppButton>
    </div>
    <p class="fin-hint">内容默认掩码显示，点击「显示」后 30 秒自动恢复掩码；搜索仅匹配名称与备注。</p>
    <div v-if="records.length" class="fin-records">
      <article v-for="rec in records" :key="rec.id" class="fin-record">
        <header class="fin-record__head">
          <div>
            <strong>{{ rec.name }}</strong>
            <span class="fin-tag fin-tag--soft">{{ recCategoryName(rec.categoryKey) }}</span>
            <span class="fin-tag">{{ rec.visibility === 'family' ? '全家可见' : '仅管理/财务' }}</span>
          </div>
          <div class="fin-row__actions">
            <AppButton variant="ghost" size="sm" type="button" @click="toggleReveal(rec)">{{ revealed[rec.id] ? '隐藏' : '显示' }}</AppButton>
            <AppButton v-if="recCanWrite" variant="ghost" size="sm" type="button" @click="openRecEdit(rec)">编辑</AppButton>
            <AppButton v-if="recCanDelete" variant="ghost" size="sm" type="button" @click="deleteRecordTarget = rec">删除</AppButton>
          </div>
        </header>
        <p class="fin-record__content">{{ revealed[rec.id] ?? rec.content }}</p>
        <p v-if="rec.note" class="fin-hint">备注：{{ rec.note }}</p>
        <div v-if="rec.attachments?.length" class="fin-record__atts">
          <figure v-for="att in rec.attachments" :key="att.id">
            <img :src="`${att.url}?thumbnail=1`" :alt="att.originalName" loading="lazy" />
            <button v-if="recCanWrite" type="button" class="fin-link-btn" @click="deleteAttachmentId = att.id">删除</button>
          </figure>
        </div>
        <label v-if="recCanWrite" class="fin-link">
          添加图片（最多 3 张）
          <input type="file" accept="image/jpeg,image/png,image/webp,image/heic,image/heif" class="at-sr-only" @change="uploadRecAttachment(rec, $event)" />
        </label>
      </article>
    </div>
    <AppEmptyState v-else title="没有账务档案" description="卡号、保单、缴费提醒等敏感信息可放这里" icon="wallet" />

    <AppDialog v-model="recDialogOpen" :title="editingRecId ? '编辑档案' : '新增档案'" size="md">
      <form class="fin-dialog-form" @submit.prevent="saveRecord">
        <div class="fin-form-row">
          <label class="fin-field">
            <span>类别</span>
            <select v-model="recForm.categoryKey" required>
              <option value="" disabled>请选择类别</option>
              <option v-for="c in recordCats" :key="c.key" :value="c.key">{{ c.name }}</option>
            </select>
          </label>
          <label class="fin-field"><span>名称</span><input v-model="recForm.name" maxlength="30" required /></label>
        </div>
        <label class="fin-field">
          <span>内容（单行，默认掩码显示）</span>
          <input v-model="recForm.content" maxlength="120" :type="editingRecId ? 'text' : 'password'" autocomplete="off" required />
        </label>
        <label class="fin-field"><span>备注（选填）</span><input v-model="recForm.note" maxlength="500" /></label>
        <label class="fin-field">
          <span>可见范围</span>
          <select v-model="recForm.visibility"><option value="finance">仅管理员与财务查看者</option><option value="family">全家可见</option></select>
        </label>
        <div class="fin-actions">
          <AppButton variant="ghost" type="button" @click="recDialogOpen = false">取消</AppButton>
          <AppButton type="submit">保存</AppButton>
        </div>
      </form>
    </AppDialog>

    <AppConfirmDialog
      :model-value="deleteRecordTarget !== null"
      title="删除账务档案"
      :message="`确定删除档案「${deleteRecordTarget?.name ?? ''}」？关联图片会一并清理。`"
      confirm-text="删除"
      danger
      :loading="deletingRecord"
      @update:model-value="deleteRecordTarget = null"
      @confirm="confirmDeleteRecord"
    />

    <AppConfirmDialog
      :model-value="deleteAttachmentId !== null"
      title="删除图片"
      message="确定删除这张图片？"
      confirm-text="删除"
      danger
      :loading="deletingAttachment"
      @update:model-value="deleteAttachmentId = null"
      @confirm="confirmRemoveAttachment"
    />
  </div>
</template>
