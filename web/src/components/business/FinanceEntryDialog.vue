<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue';
import AppButton from '@/components/base/AppButton.vue';
import AppDialog from '@/components/base/AppDialog.vue';
import { ApiError } from '@/api/client';
import {
  financeApi,
  formatYuan,
  newKeySafe,
  parseYuanToCents,
  type FinanceCategory,
  type FinanceEntry,
  type FinanceEntryInput,
  type FinanceMeta,
  type SavingsGoal,
} from '@/api/finance';
import { useAuthStore } from '@/stores/auth';
import { useToastStore } from '@/stores/toast';

const props = defineProps<{
  modelValue: boolean;
  meta: FinanceMeta | null;
  entry?: FinanceEntry | null;
  presetDate?: string;
  goals?: SavingsGoal[];
  presetDomain?: 'family' | 'loan' | 'favor';
  presetObject?: { type: 'user' | 'contact'; id: number; name: string };
  presetBookType?: 'personal' | 'family';
  presetPaymentMethod?: string;
  presetCategoryId?: number | null;
  presetDirection?: string;
}>();

const emit = defineEmits<{
  'update:modelValue': [value: boolean];
  saved: [entry: FinanceEntry];
  repeat: [preset: { bookType: 'personal' | 'family'; paymentMethod: string; date: string }];
}>();

const auth = useAuthStore();
const toast = useToastStore();

const domain = ref<'family' | 'loan' | 'favor'>('family');
const direction = ref('expense');
const bookType = ref<'personal' | 'family'>('personal');
const stance = ref<'receivable' | 'payable'>('receivable');
const amountText = ref('');
const categoryId = ref<number | null>(null);
const entryDate = ref('');
const entryTime = ref('');
const paymentMethod = ref('');
const beneficiaryUserId = ref<number | ''>('');
const merchant = ref('');
const note = ref('');
const tagText = ref('');
const festivalKey = ref('');
const remoteFestivals = ref<FinanceMeta['festivals']>([]);
const refundText = ref('');
const refundDate = ref('');
const favorReason = ref('');
const objectType = ref<'user' | 'contact' | ''>('');
const objectId = ref<number | null>(null);
const objectQuery = ref('');
const searchedQuery = ref('');
const objectUsers = ref<{ type: string; id: number; name: string; detail?: string; sameNameContact?: boolean }[]>([]);
const objectContacts = ref<{ type: string; id: number; name: string; detail?: string }[]>([]);
const todoMembers = ref<number[]>([]);
const todoTitle = ref('');
const allocs = ref<Record<number, string>>({});
const updateTemplateAmount = ref(false);
const saving = ref(false);
const error = ref('');
const fieldErrors = ref<Record<string, string>>({});
const idemKey = ref('');
const objectSelectionName = ref('');

const isEdit = computed(() => Boolean(props.entry));
const objectLocked = computed(() => !isEdit.value && Boolean(props.presetObject));
const members = computed(() => (props.meta?.members ?? []).filter((m) => m.status === 'active'));
const otherMembers = computed(() => members.value.filter((m) => m.id !== auth.user?.id));
const categoryTree = computed(() => {
  const want = domain.value === 'family'
    ? direction.value
    : domain.value === 'loan'
      ? ''
      : direction.value === 'favor_in' ? 'favor_in' : 'favor_out';
  const all = props.meta?.categories ?? [];
  return all
    .filter((c) => (want ? c.appliesTo === want : ['expense', 'income'].includes(c.appliesTo)))
    .map((c) => ({ ...c, children: (c.children ?? []).filter((child) => !child.isDisabled || child.id === categoryId.value) }));
});
const entryYearMonth = computed(() => {
  const matched = /^(\d{4})-(\d{2})/.exec(entryDate.value);
  if (!matched) return { year: 0, month: 0 };
  return { year: Number(matched[1]), month: Number(matched[2]) };
});
const festivalOptions = computed(() => {
  const { year, month } = entryYearMonth.value;
  const metaYear = props.meta?.range?.year ?? 0;
  if (year && metaYear && year !== metaYear) {
    return remoteFestivals.value.filter((f) => f.enabled);
  }
  if (props.meta?.yearFestivals?.length) {
    return props.meta.yearFestivals.filter((f) => f.enabled && f.month === month);
  }
  return (props.meta?.festivals ?? []).filter((f) => f.enabled);
});
const ownGoals = computed(() => (props.goals ?? []).filter((g) => g.status === 'active' && (g.ownerUserId === auth.user?.id || auth.user?.role === 'admin')));
const allocTotal = computed(() => Object.values(allocs.value).reduce((sum, raw) => sum + (parseYuanToCents(raw) || 0), 0));
const isLoan = computed(() => domain.value === 'loan');
const isFavor = computed(() => domain.value === 'favor');
const showRefund = computed(() => domain.value === 'family' && direction.value === 'expense');
const showFestival = computed(() => domain.value === 'family' && direction.value === 'expense' && bookType.value === 'family');
const showAllocations = computed(() => domain.value === 'family' && direction.value === 'income');

function directionOptions(): { key: string; label: string }[] {
  if (domain.value === 'loan') return [{ key: 'borrow', label: '借' }, { key: 'return', label: '还' }];
  if (domain.value === 'favor') return [{ key: 'favor_in', label: '入' }, { key: 'favor_return', label: '还' }];
  return [{ key: 'expense', label: '支出' }, { key: 'income', label: '收入' }, { key: 'transfer', label: '内部转账' }];
}

function resetFromEntry(): void {
  error.value = '';
  fieldErrors.value = {};
  idemKey.value = newKeySafe();
  const e = props.entry;
  if (e) {
    domain.value = e.domain;
    direction.value = e.direction;
    bookType.value = e.bookType;
    stance.value = (e.stance as 'receivable' | 'payable') || 'receivable';
    amountText.value = (e.amountCents / 100).toFixed(2);
    categoryId.value = e.categoryId ?? null;
    entryDate.value = e.entryDate;
    entryTime.value = e.entryTime ?? '';
    paymentMethod.value = e.paymentMethod ?? '';
    beneficiaryUserId.value = e.beneficiaryUserId ?? '';
    merchant.value = e.merchant ?? '';
    note.value = e.note ?? '';
    tagText.value = (e.tags ?? []).join(', ');
    festivalKey.value = e.festivalKey ?? '';
    refundText.value = e.refundCents > 0 ? (e.refundCents / 100).toFixed(2) : '';
    refundDate.value = e.refundDate ?? '';
    favorReason.value = e.favorReason ?? '';
    objectType.value = e.objectType ?? '';
    objectId.value = e.objectId ?? null;
    objectSelectionName.value = e.objectName ?? '';
    objectQuery.value = '';
    searchedQuery.value = '';
    updateTemplateAmount.value = false;
    return;
  }
  domain.value = props.presetDomain ?? 'family';
  direction.value = props.presetDomain === 'loan' ? 'borrow' : props.presetDomain === 'favor' ? 'favor_in' : 'expense';
  recentCategoryIds.value = readRecentCategoryIds();
  showAllPinned.value = false;
  const lastBook = readLocal(lastBookKey());
  bookType.value = props.presetDomain && props.presetDomain !== 'family'
    ? 'family'
    : (props.presetBookType ?? (lastBook === 'family' ? 'family' : 'personal'));
  stance.value = 'receivable';
  amountText.value = '';
  categoryId.value = null;
  entryDate.value = props.presetDate || props.meta?.today || '';
  entryTime.value = '';
  paymentMethod.value = props.presetPaymentMethod ?? readLocal(lastPaymentKey());
  beneficiaryUserId.value = auth.user?.id ?? '';
  merchant.value = '';
  note.value = '';
  tagText.value = '';
  festivalKey.value = '';
  refundText.value = '';
  refundDate.value = '';
  favorReason.value = '';
  objectType.value = props.presetObject?.type ?? '';
  objectId.value = props.presetObject?.id ?? null;
  objectSelectionName.value = props.presetObject?.name ?? '';
  objectQuery.value = '';
  searchedQuery.value = '';
  todoMembers.value = [];
  todoTitle.value = '';
  allocs.value = {};
  updateTemplateAmount.value = false;
}

watch(() => props.modelValue, (open) => {
  if (open) {
    resetFromEntry();
    if (!props.entry) {
      void searchObjects();
      const wantCategory = props.presetCategoryId;
      const wantDirection = props.presetDirection;
      if (wantCategory || wantDirection) {
        void nextTick(() => {
          if (!props.modelValue || props.entry) return;
          if (wantDirection && directionOptions().some((o) => o.key === wantDirection)) {
            direction.value = wantDirection;
          }
          if (wantCategory) {
            const cat = flatCategories.value.find((c) => c.id === wantCategory && !c.isDisabled);
            if (cat && (cat.appliesTo === 'expense' || cat.appliesTo === 'income' || cat.appliesTo === 'transfer')) {
              direction.value = cat.appliesTo;
              categoryId.value = cat.id;
            }
          }
        });
      }
    }
  }
});

watch(domain, () => {
  if (isEdit.value) return;
  if (domain.value !== 'family') {
    bookType.value = 'family';
    direction.value = domain.value === 'loan' ? 'borrow' : 'favor_in';
    if (domain.value === 'loan') stance.value = 'receivable';
    todoMembers.value = [];
    allocs.value = {};
  } else {
    direction.value = 'expense';
  }
  categoryId.value = null;
  festivalKey.value = '';
});

watch([direction, bookType], () => {
  if (isEdit.value) return;
  if (!showFestival.value) festivalKey.value = '';
});

let festivalFetchKey = '';
watch([() => entryYearMonth.value.year, () => entryYearMonth.value.month, showFestival], async ([year, month, show]) => {
  if (!show || !year || !month) {
    remoteFestivals.value = [];
    festivalFetchKey = '';
    return;
  }
  if (year === (props.meta?.range?.year ?? 0)) {
    remoteFestivals.value = [];
    festivalFetchKey = '';
    return;
  }
  const key = `${year}-${String(month).padStart(2, '0')}`;
  if (festivalFetchKey === key) return;
  festivalFetchKey = key;
  try {
    const res = await financeApi.meta(key);
    if (festivalFetchKey === key) remoteFestivals.value = res.festivals ?? [];
  } catch {
    if (festivalFetchKey === key) remoteFestivals.value = [];
  }
});

watch([festivalOptions, entryDate], () => {
  if (!festivalKey.value) return;
  const { year } = entryYearMonth.value;
  const metaYear = props.meta?.range?.year ?? 0;
  if (year && metaYear && year !== metaYear && remoteFestivals.value.length === 0) return;
  if (!festivalOptions.value.some((f) => f.festivalKey === festivalKey.value)) festivalKey.value = '';
});

async function searchObjects(): Promise<void> {
  try {
    const res = await financeApi.exchangeObjects(objectQuery.value);
    searchedQuery.value = objectQuery.value.trim();
    objectUsers.value = res.users;
    objectContacts.value = res.contacts;
  } catch {
    objectUsers.value = [];
    objectContacts.value = [];
  }
}

function pickObject(type: 'user' | 'contact', id: number, name: string): void {
  objectType.value = type;
  objectId.value = id;
  objectSelectionName.value = name;
}

function toggleTodo(memberId: number): void {
  const idx = todoMembers.value.indexOf(memberId);
  if (idx >= 0) {
    todoMembers.value.splice(idx, 1);
    return;
  }
  if (todoMembers.value.length >= 3) {
    toast.push('最多选择 3 位家人', 'danger');
    return;
  }
  todoMembers.value.push(memberId);
}

function buildCreatePayload(): FinanceEntryInput | null {
  const amountCents = parseYuanToCents(amountText.value);
  if (!Number.isFinite(amountCents) || amountCents <= 0) {
    fieldErrors.value = { amountCents: '请输入正确的金额' };
    return null;
  }
  const tags = tagText.value.split(/[,，\s]+/).map((t) => t.replace(/^#/, '').trim()).filter(Boolean);
  const payload: FinanceEntryInput = {
    bookType: domain.value === 'family' ? bookType.value : 'family',
    domain: domain.value,
    direction: direction.value,
    stance: isLoan.value ? stance.value : null,
    categoryId: isLoan.value ? null : categoryId.value,
    amountCents,
    entryDate: entryDate.value,
    entryTime: entryTime.value || null,
    paymentMethod: paymentMethod.value || null,
    beneficiaryUserId: beneficiaryUserId.value === '' ? null : Number(beneficiaryUserId.value),
    merchant: merchant.value.trim() || null,
    note: note.value.trim() || null,
    tags,
  };
  if (showRefund.value) {
    const refundCents = refundText.value ? parseYuanToCents(refundText.value) : 0;
    payload.refundCents = Number.isFinite(refundCents) ? refundCents : 0;
    payload.refundDate = payload.refundCents > 0 ? (refundDate.value || entryDate.value) : null;
  }
  if (showFestival.value && festivalKey.value) payload.festivalKey = festivalKey.value;
  if (isLoan.value || isFavor.value) {
    payload.objectType = objectType.value || null;
    payload.objectId = objectId.value;
    payload.favorReason = favorReason.value.trim() || null;
  }
  if (domain.value === 'family' && todoMembers.value.length > 0) {
    payload.todoMembers = [...todoMembers.value];
    payload.todoTitle = todoTitle.value.trim() || null;
  }
  if (showAllocations.value) {
    const list = Object.entries(allocs.value)
      .map(([goalId, raw]) => ({ goalId: Number(goalId), amountCents: parseYuanToCents(raw) || 0 }))
      .filter((a) => a.amountCents > 0);
    if (list.length > 0) {
      const sum = list.reduce((acc, a) => acc + a.amountCents, 0);
      if (sum > amountCents) {
        fieldErrors.value = { savingsAllocations: '存入合计不能超过收入金额' };
        return null;
      }
      payload.savingsAllocations = list;
    }
  }
  return payload;
}

function buildPatchPayload(): Record<string, unknown> {
  const amountCents = parseYuanToCents(amountText.value);
  const tags = tagText.value.split(/[,，\s]+/).map((t) => t.replace(/^#/, '').trim()).filter(Boolean);
  const payload: Record<string, unknown> = {
    amountCents,
    entryDate: entryDate.value,
    entryTime: entryTime.value || '',
    paymentMethod: paymentMethod.value || '',
    beneficiaryUserId: beneficiaryUserId.value === '' ? 0 : Number(beneficiaryUserId.value),
    merchant: merchant.value,
    note: note.value,
    tags,
    updateTemplateAmount: updateTemplateAmount.value,
  };
  if (!isLoan.value) payload.categoryId = categoryId.value;
  if (isLoan.value) payload.stance = stance.value;
  if (isFavor.value || isLoan.value) payload.favorReason = favorReason.value;
  if (isLoan.value || isFavor.value) {
    payload.objectType = objectType.value;
    payload.objectId = objectId.value ?? 0;
  }
  if (domain.value === 'family' && direction.value === 'expense') {
    const refundCents = refundText.value ? parseYuanToCents(refundText.value) : 0;
    payload.refundCents = Number.isFinite(refundCents) ? refundCents : 0;
    payload.refundDate = refundCents > 0 ? (refundDate.value || entryDate.value) : '';
  }
  if (domain.value === 'family' && direction.value === 'expense') {
    payload.festivalKey = showFestival.value ? festivalKey.value : '';
  }
  return payload;
}

async function submit(): Promise<void> {
  error.value = '';
  fieldErrors.value = {};
  if (isEdit.value && props.entry) {
    const payload = buildPatchPayload();
    if (!Number.isFinite(payload.amountCents as number) || (payload.amountCents as number) <= 0) {
      fieldErrors.value = { amountCents: '请输入正确的金额' };
      return;
    }
    saving.value = true;
    try {
      const res = await financeApi.updateEntry(props.entry.id, payload);
      toast.push('账目已更新', 'success');
      emit('saved', res.entry);
      emit('update:modelValue', false);
    } catch (err) {
      applyError(err);
    } finally {
      saving.value = false;
    }
    return;
  }
  const payload = buildCreatePayload();
  if (!payload) return;
  saving.value = true;
  try {
    const res = await financeApi.createEntry(payload, idemKey.value);
    const book = payload.bookType === 'family' ? 'family' : 'personal';
    writeLocal(lastBookKey(), book);
    writeLocal(lastPaymentKey(), payload.paymentMethod ?? '');
    if (payload.categoryId) recordRecentCategory(payload.categoryId);
    emit('repeat', { bookType: book, paymentMethod: payload.paymentMethod ?? '', date: entryDate.value });
    if (res.todoFailures.length > 0) {
      toast.push('账目已保存，部分家人待办创建失败，可在详情中重试', 'neutral');
    } else {
      toast.push('已记一笔', 'success');
    }
    emit('saved', res.entry);
    emit('update:modelValue', false);
  } catch (err) {
    applyError(err);
  } finally {
    saving.value = false;
  }
}

function applyError(err: unknown): void {
  if (err instanceof ApiError) {
    error.value = err.message;
    const map: Record<string, string> = {};
    for (const f of err.fields) map[f.field] = f.reason;
    fieldErrors.value = map;
  } else {
    error.value = '保存失败，请稍后重试';
  }
}

const allCategories = computed<FinanceCategory[]>(() => categoryTree.value);

const flatCategories = computed<FinanceCategory[]>(() => {
  const out: FinanceCategory[] = [];
  for (const c of props.meta?.categories ?? []) {
    out.push(c);
    for (const child of c.children ?? []) out.push(child);
  }
  return out;
});

const quickWant = computed(() => {
  if (domain.value === 'family') return direction.value;
  if (domain.value === 'favor') return direction.value === 'favor_in' ? 'favor_in' : 'favor_out';
  return '';
});

const recentCategoryIds = ref<number[]>([]);

const pinnedCategories = computed<FinanceCategory[]>(() => {
  const pool = flatCategories.value.filter((c) => !c.isDisabled && (quickWant.value ? c.appliesTo === quickWant.value : true));
  const byId = new Map(pool.map((c) => [c.id, c]));
  const pinnedIds = props.meta?.pinnedCategoryIds ?? pool.filter((c) => c.pinned).map((c) => c.id);
  const ordered: number[] = [];
  for (const id of [...recentCategoryIds.value, ...pinnedIds]) {
    if (byId.has(id) && !ordered.includes(id)) ordered.push(id);
  }
  return ordered.map((id) => byId.get(id) as FinanceCategory);
});

const showAllPinned = ref(false);
const quickCategories = computed(() => (showAllPinned.value ? pinnedCategories.value : pinnedCategories.value.slice(0, 6)));

function lastBookKey(): string {
  return `finance.lastBookType.${auth.user?.id ?? 0}`;
}

function lastPaymentKey(): string {
  return `finance.lastPaymentMethod.${auth.user?.id ?? 0}`;
}

function recentCategoryKey(): string {
  return `finance.recentCategoryIds.${auth.user?.id ?? 0}`;
}

function readRecentCategoryIds(): number[] {
  try {
    const parsed = JSON.parse(readLocal(recentCategoryKey()) || '[]') as unknown[];
    if (!Array.isArray(parsed)) return [];
    return parsed.filter((v): v is number => typeof v === 'number' && Number.isInteger(v) && v > 0).slice(0, 5);
  } catch {
    return [];
  }
}

function recordRecentCategory(id: number): void {
  const next = [id, ...recentCategoryIds.value.filter((x) => x !== id)].slice(0, 5);
  recentCategoryIds.value = next;
  try {
    localStorage.setItem(recentCategoryKey(), JSON.stringify(next));
  } catch {
    // 本地存储不可用时忽略，仅影响下次排序
  }
}

function readLocal(key: string): string {
  try {
    return localStorage.getItem(key) ?? '';
  } catch {
    return '';
  }
}

function writeLocal(key: string, value: string): void {
  try {
    if (value) localStorage.setItem(key, value);
  } catch {
    // 本地存储不可用时忽略，仅影响下次默认值
  }
}
</script>

<template>
  <AppDialog :model-value="modelValue" :title="isEdit ? '编辑账目' : '记一笔'" size="md" @update:model-value="emit('update:modelValue', $event)">
    <form class="fin-form" @submit.prevent="submit">
      <div v-if="!isEdit" class="fin-form__seg" role="group" aria-label="记账类别">
        <button type="button" :aria-pressed="domain === 'family'" :class="{ 'is-active': domain === 'family' }" @click="domain = 'family'">家庭</button>
        <button type="button" :aria-pressed="domain === 'loan'" :class="{ 'is-active': domain === 'loan' }" @click="domain = 'loan'">借还</button>
        <button type="button" :aria-pressed="domain === 'favor'" :class="{ 'is-active': domain === 'favor' }" @click="domain = 'favor'">人情往来</button>
      </div>

      <div class="fin-form__row fin-form__row--amount">
        <label class="fin-form__field">
          <span>资金方向</span>
          <select v-model="direction" :disabled="isEdit">
            <option v-for="opt in directionOptions()" :key="opt.key" :value="opt.key">{{ opt.label }}</option>
          </select>
        </label>
        <label class="fin-form__field">
          <span>金额（元）</span>
          <input v-model="amountText" inputmode="decimal" placeholder="0.00" required />
          <small v-if="fieldErrors.amountCents" class="fin-form__err">{{ fieldErrors.amountCents }}</small>
        </label>
      </div>

      <div v-if="domain === 'family' || isLoan" class="fin-form__row">
        <label v-if="domain === 'family'" class="fin-form__field">
          <span>账本</span>
          <select v-model="bookType" :disabled="isEdit">
            <option value="personal">我的账本（仅自己）</option>
            <option value="family">家庭账本（全家可见）</option>
          </select>
        </label>
        <label v-if="isLoan" class="fin-form__field">
          <span>立场</span>
          <select v-model="stance">
            <option value="receivable">应收（对方欠我）</option>
            <option value="payable">应付（我欠对方）</option>
          </select>
        </label>
      </div>

      <div v-if="!isEdit && !isLoan && pinnedCategories.length" class="fin-form__quick">
        <span class="fin-form__label">常用归类</span>
        <div class="fin-form__chips">
          <button
            v-for="c in quickCategories"
            :key="c.id"
            type="button"
            class="fin-form__chip"
            :class="{ 'is-active': categoryId === c.id }"
            :aria-pressed="categoryId === c.id"
            @click="categoryId = c.id"
          >
            {{ c.name }}
          </button>
          <button
            v-if="pinnedCategories.length > 6"
            type="button"
            class="fin-form__chip"
            :aria-expanded="showAllPinned"
            @click="showAllPinned = !showAllPinned"
          >
            {{ showAllPinned ? '收起' : '更多' }}
          </button>
        </div>
      </div>

      <label v-if="!isLoan" class="fin-form__field">
        <span>{{ isFavor ? '人情事由归类' : '归类' }}</span>
        <select v-model.number="categoryId" required>
          <option :value="null" disabled>请选择归类</option>
          <template v-for="cat in allCategories" :key="cat.id">
            <option v-if="!cat.children?.length" :value="cat.id">{{ cat.pinned ? '★ ' : '' }}{{ cat.name }}</option>
            <optgroup v-else :label="cat.name">
              <option :value="cat.id">{{ cat.name }}（大类）</option>
              <option v-for="child in cat.children" :key="child.id" :value="child.id">{{ cat.name }} / {{ child.name }}</option>
            </optgroup>
          </template>
        </select>
        <small v-if="fieldErrors.categoryId" class="fin-form__err">{{ fieldErrors.categoryId }}</small>
      </label>

      <div v-if="isLoan || isFavor" class="fin-form__object">
        <span class="fin-form__label">往来对象</span>
        <div v-if="objectId" class="fin-form__picked">
          已选：{{ objectSelectionName }}（{{ objectType === 'user' ? '家庭成员' : '联系人' }}）
          <button v-if="!objectLocked" type="button" class="fin-form__clear" @click="objectType = ''; objectId = null; objectSelectionName = ''">重选</button>
        </div>
        <template v-else>
          <div class="fin-form__search">
            <input v-model="objectQuery" type="search" aria-label="搜索成员或联系人" placeholder="搜索成员或联系人" @keyup.enter.prevent="searchObjects" />
            <AppButton variant="outline" size="sm" type="button" @click="searchObjects">搜索</AppButton>
          </div>
          <div class="fin-form__objects">
            <button v-for="u in objectUsers" :key="`u-${u.id}`" type="button" class="fin-form__obj" @click="pickObject('user', u.id, u.name)">
              成员 · {{ u.name }}<span v-if="u.sameNameContact" class="fin-form__hint">（有同名联系人，注意区分）</span>
            </button>
            <template v-if="searchedQuery">
              <button v-for="c in objectContacts" :key="`c-${c.id}`" type="button" class="fin-form__obj" @click="pickObject('contact', c.id, c.name)">
                联系人 · {{ c.name }}
              </button>
            </template>
            <p v-if="!objectUsers.length && (!searchedQuery || !objectContacts.length)" class="fin-form__hint">
              {{ searchedQuery ? '没有匹配的对象' : '输入关键字可搜索联系人' }}
            </p>
          </div>
          <small v-if="fieldErrors.objectId" class="fin-form__err">{{ fieldErrors.objectId }}</small>
        </template>
        <label class="fin-form__field">
          <span>{{ isFavor ? '事由（必填）' : '事由（选填）' }}</span>
          <input v-model="favorReason" maxlength="200" :placeholder="isFavor ? '例如：结婚礼金' : '可填写借款用途等'" />
          <small v-if="fieldErrors.favorReason" class="fin-form__err">{{ fieldErrors.favorReason }}</small>
        </label>
      </div>

      <div class="fin-form__row">
        <label class="fin-form__field">
          <span>日期</span>
          <input v-model="entryDate" type="date" required />
          <small v-if="fieldErrors.entryDate" class="fin-form__err">{{ fieldErrors.entryDate }}</small>
        </label>
        <label class="fin-form__field">
          <span>时间（选填）</span>
          <input v-model="entryTime" type="time" />
        </label>
        <label class="fin-form__field">
          <span>支付方式</span>
          <select v-model="paymentMethod">
            <option value="">未选择</option>
            <option v-for="pm in meta?.paymentMethods ?? []" :key="pm.key" :value="pm.key">{{ pm.label }}</option>
          </select>
        </label>
      </div>

      <label class="fin-form__field">
        <span>受益成员</span>
        <select v-model="beneficiaryUserId">
          <option value="">未指定</option>
          <option v-for="m in members" :key="m.id" :value="m.id">{{ m.displayName }}</option>
        </select>
      </label>

      <label v-if="showFestival" class="fin-form__field">
        <span>占用节日预算（选填）</span>
        <select v-model="festivalKey">
          <option value="">不占用</option>
          <option v-for="f in festivalOptions" :key="f.festivalKey" :value="f.festivalKey">{{ f.name }}</option>
        </select>
      </label>

      <div v-if="showRefund" class="fin-form__row">
        <label class="fin-form__field">
          <span>退款金额（元，选填）</span>
          <input v-model="refundText" inputmode="decimal" placeholder="0.00" />
          <small v-if="fieldErrors.refundCents" class="fin-form__err">{{ fieldErrors.refundCents }}</small>
        </label>
        <label class="fin-form__field">
          <span>退款日期</span>
          <input v-model="refundDate" type="date" />
        </label>
      </div>

      <div class="fin-form__row">
        <label class="fin-form__field">
          <span>商家/对方（选填）</span>
          <input v-model="merchant" maxlength="100" />
        </label>
        <label class="fin-form__field">
          <span>标签（逗号分隔，最多 5 个）</span>
          <input v-model="tagText" placeholder="例如：日常, 孩子" />
        </label>
      </div>

      <label class="fin-form__field">
        <span>备注（最多 200 字）</span>
        <textarea v-model="note" rows="2" maxlength="200" />
      </label>

      <div v-if="!isEdit && domain === 'family' && otherMembers.length > 0" class="fin-form__block">
        <span class="fin-form__label">需要家人处理（选填，最多 3 人）</span>
        <div class="fin-form__chips">
          <button
            v-for="m in otherMembers"
            :key="m.id"
            type="button"
            class="fin-form__chip"
            :class="{ 'is-active': todoMembers.includes(m.id) }"
            :aria-pressed="todoMembers.includes(m.id)"
            @click="toggleTodo(m.id)"
          >
            {{ m.displayName }}
          </button>
        </div>
        <input v-if="todoMembers.length > 0" v-model="todoTitle" class="fin-form__mt" maxlength="60" aria-label="自定义待办标题（选填）" placeholder="自定义待办标题（选填）" />
        <small v-if="fieldErrors.todoMembers" class="fin-form__err">{{ fieldErrors.todoMembers }}</small>
      </div>

      <div v-if="!isEdit && showAllocations && ownGoals.length > 0" class="fin-form__block">
        <span class="fin-form__label">存入存钱目标（选填，合计不超过收入）</span>
        <div v-for="g in ownGoals" :key="g.id" class="fin-form__alloc">
          <span>{{ g.name }} <small>（目标 {{ formatYuan(g.targetCents) }}）</small></span>
          <input v-model="allocs[g.id]" inputmode="decimal" :aria-label="`${g.name}存入金额`" placeholder="0.00" />
        </div>
        <small class="fin-form__hint">本次存入合计：{{ formatYuan(allocTotal) }}</small>
        <small v-if="fieldErrors.savingsAllocations" class="fin-form__err">{{ fieldErrors.savingsAllocations }}</small>
      </div>

      <label v-if="isEdit && entry?.source === 'recurring'" class="fin-form__check">
        <input v-model="updateTemplateAmount" type="checkbox" />
        同步修改该周期模板的金额（仅影响未来期次）
      </label>

      <p v-if="error" class="fin-form__err" role="alert">{{ error }}</p>

      <div class="fin-form__actions">
        <AppButton variant="ghost" type="button" @click="emit('update:modelValue', false)">取消</AppButton>
        <AppButton type="submit" :loading="saving">{{ isEdit ? '保存修改' : '保存' }}</AppButton>
      </div>
    </form>
  </AppDialog>
</template>

<style scoped>
.fin-form { display: flex; flex-direction: column; gap: var(--at-space-3); }
.fin-form__seg { display: inline-flex; gap: var(--at-space-1); padding: var(--at-space-1); border-radius: var(--at-radius-lg); background: var(--at-bg-canvas-soft); align-self: flex-start; }
.fin-form__seg button { min-height: var(--at-touch-min); border: 0; background: transparent; padding: 0 var(--at-space-4); border-radius: var(--at-radius-md); cursor: pointer; color: var(--at-color-muted); font-size: var(--at-text-caption); }
.fin-form__seg button.is-active { background: var(--at-bg-surface); color: var(--at-color-ink); box-shadow: var(--at-shadow-xs); font-weight: 500; }
.fin-form__row { display: grid; grid-template-columns: repeat(auto-fit, minmax(140px, 1fr)); gap: var(--at-space-3); }
.fin-form__row--amount { grid-template-columns: minmax(112px, 0.7fr) minmax(0, 1.3fr); align-items: start; }
.fin-form__field { display: flex; flex-direction: column; gap: var(--at-space-1); font-size: var(--at-text-caption); color: var(--at-color-muted); }
.fin-form__field input, .fin-form__field select, .fin-form__field textarea, .fin-form__search input, .fin-form__mt, .fin-form__alloc input {
  min-height: var(--at-touch-min);
  padding: 0 var(--at-space-4);
  border-radius: var(--at-radius-md);
  border: 1px solid var(--at-color-hairline-strong);
  background: var(--at-bg-surface);
  color: var(--at-text-primary);
  font-size: var(--at-text-body-sm);
  transition: border-color var(--at-duration-fast) var(--at-ease), box-shadow var(--at-duration-fast) var(--at-ease);
}
.fin-form__field textarea { padding: var(--at-space-3) var(--at-space-4); }
.fin-form__field input:focus, .fin-form__field select:focus, .fin-form__field textarea:focus, .fin-form__search input:focus, .fin-form__mt:focus, .fin-form__alloc input:focus {
  outline: none;
  border-color: var(--at-color-ink);
  box-shadow: 0 0 0 1px var(--at-color-ink);
}
.fin-form__label { font-size: var(--at-text-caption); color: var(--at-color-muted); display: block; margin-bottom: var(--at-space-1); }
.fin-form__quick { display: flex; flex-direction: column; gap: var(--at-space-1); }
.fin-form__object, .fin-form__block { display: flex; flex-direction: column; gap: var(--at-space-2); padding: var(--at-space-3); border-radius: var(--at-radius-lg); background: var(--at-bg-canvas-soft); }
.fin-form__search { display: flex; gap: var(--at-space-2); }
.fin-form__search input { flex: 1; }
.fin-form__objects { display: flex; flex-wrap: wrap; gap: var(--at-space-2); max-height: 180px; overflow-y: auto; }
.fin-form__obj { min-height: var(--at-touch-min); border: 1px solid var(--at-color-hairline); background: var(--at-bg-surface); color: inherit; border-radius: var(--at-radius-pill); padding: 0 var(--at-space-3); cursor: pointer; font-size: var(--at-text-caption); }
.fin-form__picked { font-size: var(--at-text-caption); display: flex; align-items: center; flex-wrap: wrap; gap: var(--at-space-2); }
.fin-form__clear { display: inline-flex; align-items: center; justify-content: center; min-height: var(--at-touch-min); min-width: var(--at-touch-min); border: 0; background: transparent; color: var(--at-color-primary); cursor: pointer; padding: 0 var(--at-space-2); border-radius: var(--at-radius-xs); font-size: var(--at-text-caption); }
.fin-form__mt { width: 100%; }
.fin-form__alloc { display: flex; justify-content: space-between; align-items: center; gap: var(--at-space-2); font-size: var(--at-text-caption); flex-wrap: wrap; }
.fin-form__alloc input { width: 110px; }
.fin-form__check { display: flex; align-items: center; gap: var(--at-space-2); min-height: var(--at-touch-min); font-size: var(--at-text-caption); }
.fin-form__hint { font-size: var(--at-text-micro); color: var(--at-color-muted); }
.fin-form__err { color: var(--at-color-danger); font-size: var(--at-text-micro); margin: 0; }
.fin-form__actions { display: flex; justify-content: flex-end; gap: var(--at-space-2); padding-top: var(--at-space-1); }
</style>
