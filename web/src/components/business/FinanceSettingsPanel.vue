<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue';
import AppButton from '@/components/base/AppButton.vue';
import AppCheckbox from '@/components/base/AppCheckbox.vue';
import AppInput from '@/components/base/AppInput.vue';
import { api } from '@/api/client';
import { financeApi, type AuditLogItem, type FinanceCategory } from '@/api/finance';
import { useAuthStore } from '@/stores/auth';
import { useToastStore } from '@/stores/toast';
import type { User } from '@/types';

const auth = useAuthStore();
const toast = useToastStore();

const notif = reactive({ budget: true, festival: true, recurring: true, savings: true });
const notifSaving = ref(false);
const members = ref<User[]>([]);
const membersLoading = ref(false);
const savingMemberId = ref(0);
const auditItems = ref<AuditLogItem[]>([]);
const auditTotal = ref(0);
const auditLoading = ref(false);
const recordCats = ref<{ key: string; name: string; isDisabled: boolean; sortOrder: number }[]>([]);
const catSavingKey = ref('');
const prefCategories = ref<FinanceCategory[]>([]);
const prefSelected = ref<number[]>([]);
const prefPick = ref('');
const prefLoading = ref(false);
const prefSaving = ref(false);

const APPLIES_LABEL: Record<string, string> = {
  expense: '支出', income: '收入', transfer: '内部转账', favor_in: '人情入', favor_out: '人情还',
};

const prefOptions = computed<{ id: number; label: string }[]>(() => {
  const out: { id: number; label: string }[] = [];
  const walk = (c: FinanceCategory, parentName: string): void => {
    if (c.isDisabled) return;
    const dir = APPLIES_LABEL[c.appliesTo] ?? c.appliesTo;
    out.push({ id: c.id, label: parentName ? `${parentName} / ${c.name}（${dir}）` : `${c.name}（${dir}）` });
    for (const child of c.children ?? []) walk(child, c.name);
  };
  for (const c of prefCategories.value) walk(c, '');
  return out;
});

const availablePrefs = computed(() => {
  const selected = new Set(prefSelected.value);
  return prefOptions.value.filter((o) => !selected.has(o.id));
});

function prefLabel(id: number): string {
  return prefOptions.value.find((o) => o.id === id)?.label ?? `归类 #${id}`;
}

async function loadCategoryPrefs(): Promise<void> {
  prefLoading.value = true;
  try {
    const meta = await financeApi.meta();
    prefCategories.value = meta.categories ?? [];
    prefSelected.value = Array.isArray(meta.pinnedCategoryIds) ? meta.pinnedCategoryIds.slice(0, 8) : [];
  } catch {
    prefCategories.value = [];
    prefSelected.value = [];
  } finally {
    prefLoading.value = false;
  }
}

function addPref(): void {
  const id = Number(prefPick.value);
  if (!id || prefSelected.value.includes(id)) return;
  if (prefSelected.value.length >= 8) {
    toast.error('最多设置 8 个常用归类');
    return;
  }
  prefSelected.value.push(id);
  prefPick.value = '';
}

function movePref(index: number, delta: number): void {
  const target = index + delta;
  if (target < 0 || target >= prefSelected.value.length) return;
  const list = [...prefSelected.value];
  [list[index], list[target]] = [list[target], list[index]];
  prefSelected.value = list;
}

function removePref(id: number): void {
  prefSelected.value = prefSelected.value.filter((x) => x !== id);
}

async function saveQuickPrefs(): Promise<void> {
  prefSaving.value = true;
  try {
    await financeApi.saveCategoryPrefs(prefSelected.value.map((id, i) => ({ categoryId: id, pinned: true, sortOrder: i + 1 })));
    toast.success(prefSelected.value.length ? '常用归类已保存' : '已清空常用归类，将恢复默认 6 个');
    await loadCategoryPrefs();
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '保存失败');
  } finally {
    prefSaving.value = false;
  }
}

function parsePrefs(raw: string | null): void {
  try {
    const parsed = JSON.parse(raw || '{}') as { finance?: Record<string, boolean> };
    const finance = parsed.finance ?? {};
    notif.budget = finance.budget ?? true;
    notif.festival = finance.festival ?? true;
    notif.recurring = finance.recurring ?? true;
    notif.savings = finance.savings ?? true;
  } catch {
    notif.budget = notif.festival = notif.recurring = notif.savings = true;
  }
}

async function loadPrefs(): Promise<void> {
  try {
    const prefs = await auth.loadPreferences();
    parsePrefs(prefs.notificationPrefs);
  } catch {
    // 偏好读取失败时保留默认值
  }
}

async function savePrefs(): Promise<void> {
  notifSaving.value = true;
  try {
    const current = await auth.loadPreferences();
    let merged: Record<string, unknown> = {};
    try {
      merged = JSON.parse(current.notificationPrefs || '{}') as Record<string, unknown>;
    } catch {
      merged = {};
    }
    merged.finance = { budget: notif.budget, festival: notif.festival, recurring: notif.recurring, savings: notif.savings };
    await auth.savePreferences({ notificationPrefs: JSON.stringify(merged) });
    toast.success('记账通知偏好已保存');
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '保存失败');
  } finally {
    notifSaving.value = false;
  }
}

async function loadMembers(): Promise<void> {
  membersLoading.value = true;
  try {
    const res = await api.get<{ items: User[] }>('/family/members');
    members.value = res.items;
  } catch {
    members.value = [];
  } finally {
    membersLoading.value = false;
  }
}

async function toggleMemberPermission(member: User): Promise<void> {
  savingMemberId.value = member.id;
  const next = !member.financeViewHousehold;
  try {
    await financeApi.setMemberFinancePermission(member.id, next);
    member.financeViewHousehold = next;
    toast.success(next ? `已允许 ${member.displayName} 查看家庭账目` : `已收回 ${member.displayName} 的家庭账目权限`);
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '权限更新失败');
  } finally {
    savingMemberId.value = 0;
  }
}

async function loadAudit(): Promise<void> {
  auditLoading.value = true;
  try {
    const res = await financeApi.auditLogs({ limit: 20 });
    auditItems.value = res.items;
    auditTotal.value = res.total;
  } catch {
    auditItems.value = [];
    auditTotal.value = 0;
  } finally {
    auditLoading.value = false;
  }
}

async function loadRecordCategories(): Promise<void> {
  try {
    const res = await financeApi.recordCategories();
    recordCats.value = res.items;
  } catch {
    recordCats.value = [];
  }
}

async function renameCategory(key: string, name: string): Promise<void> {
  const next = name.trim();
  if (!next) {
    toast.error('类别名称不能为空');
    await loadRecordCategories();
    return;
  }
  catSavingKey.value = key;
  try {
    const res = await financeApi.updateRecordCategory(key, { name: next });
    recordCats.value = res.items;
    toast.success('档案类别已更新');
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '更新失败');
  } finally {
    catSavingKey.value = '';
  }
}

async function toggleCategory(key: string, isDisabled: boolean): Promise<void> {
  catSavingKey.value = key;
  try {
    const res = await financeApi.updateRecordCategory(key, { isDisabled });
    recordCats.value = res.items;
  } catch (err) {
    toast.error(err instanceof Error ? err.message : '更新失败');
  } finally {
    catSavingKey.value = '';
  }
}

function auditTime(ts: number): string {
  return new Date(ts * 1000).toLocaleString('zh-CN', { hour12: false });
}

onMounted(() => {
  void loadPrefs();
  void loadCategoryPrefs();
  if (auth.isAdmin) {
    void Promise.all([loadMembers(), loadAudit(), loadRecordCategories()]);
  }
});
</script>

<template>
  <div class="fin-settings">
    <section class="fin-settings__block">
      <h3 class="fin-settings__title">记账通知</h3>
      <p class="fin-settings__hint">预算阈值、节日预算、周期入账提醒与存钱期次通知可逐类关闭。</p>
      <div class="fin-settings__grid">
        <AppCheckbox v-model="notif.budget" label="预算提醒" description="达到阈值或超支时提醒" />
        <AppCheckbox v-model="notif.festival" label="节日预算提醒" description="节日预算达到 80% 时提醒" />
        <AppCheckbox v-model="notif.recurring" label="周期入账提醒" description="周期收支到期或未自动入账时提醒" />
        <AppCheckbox v-model="notif.savings" label="存钱期次提醒" description="期次达成、未达成与结束提醒" />
      </div>
      <div class="fin-settings__actions">
        <AppButton size="sm" :loading="notifSaving" type="button" @click="savePrefs">保存通知偏好</AppButton>
      </div>
    </section>

    <section class="fin-settings__block">
      <h3 class="fin-settings__title">我的常用归类</h3>
      <p class="fin-settings__hint">最多 8 个，顺序即「记一笔」快捷区与首页记账卡片快捷按钮的展示顺序；最近使用的 5 个归一会自动置顶。</p>
      <p v-if="prefLoading" class="fin-settings__hint">正在加载归类…</p>
      <template v-else>
        <ol v-if="prefSelected.length" class="fin-pref-list">
          <li v-for="(id, idx) in prefSelected" :key="id" class="fin-settings__row">
            <span>{{ idx + 1 }}. {{ prefLabel(id) }}</span>
            <span class="fin-settings__row-actions">
              <AppButton size="sm" variant="ghost" type="button" :disabled="idx === 0" :aria-label="`上移 ${prefLabel(id)}`" @click="movePref(idx, -1)">上移</AppButton>
              <AppButton size="sm" variant="ghost" type="button" :disabled="idx === prefSelected.length - 1" :aria-label="`下移 ${prefLabel(id)}`" @click="movePref(idx, 1)">下移</AppButton>
              <AppButton size="sm" variant="ghost" type="button" :aria-label="`移除 ${prefLabel(id)}`" @click="removePref(id)">移除</AppButton>
            </span>
          </li>
        </ol>
        <p v-else class="fin-settings__hint">未配置常用归类，将使用默认 6 个（餐饮、买菜/生鲜、交通、日用、红包、其他）。</p>
        <div class="fin-settings__row">
          <select v-model="prefPick" aria-label="选择要添加的常用归类" :disabled="prefSelected.length >= 8 || !availablePrefs.length">
            <option value="">选择归类添加（{{ prefSelected.length }}/8）</option>
            <option v-for="p in availablePrefs" :key="p.id" :value="String(p.id)">{{ p.label }}</option>
          </select>
          <AppButton size="sm" variant="outline" type="button" :disabled="!prefPick || prefSelected.length >= 8" @click="addPref">添加</AppButton>
        </div>
        <div class="fin-settings__actions">
          <AppButton size="sm" :loading="prefSaving" type="button" @click="saveQuickPrefs">保存常用归类</AppButton>
        </div>
      </template>
    </section>

    <template v-if="auth.isAdmin">
      <section class="fin-settings__block">
        <h3 class="fin-settings__title">成员财务授权</h3>
        <p class="fin-settings__hint">授予后该成员可查看家庭账本全部账目与预算，不含他人个人账目明细。</p>
        <p v-if="membersLoading" class="fin-settings__hint">正在加载成员…</p>
        <ul v-else class="fin-settings__list">
          <li v-for="m in members" :key="m.id" class="fin-settings__row">
            <span>{{ m.displayName }}<span v-if="m.id === auth.user?.id" class="fin-settings__muted">（这是你）</span></span>
            <span class="fin-settings__row-actions">
              <span class="fin-settings__muted">{{ m.role === 'admin' ? '管理员默认可见' : m.financeViewHousehold ? '已授权' : '未授权' }}</span>
              <AppButton
                v-if="m.role !== 'admin'"
                size="sm"
                variant="outline"
                :loading="savingMemberId === m.id"
                type="button"
                @click="toggleMemberPermission(m)"
              >
                {{ m.financeViewHousehold ? '收回' : '授权' }}
              </AppButton>
            </span>
          </li>
        </ul>
      </section>

      <section class="fin-settings__block">
        <h3 class="fin-settings__title">账务档案类别</h3>
        <p class="fin-settings__hint">可修改名称或停用不再使用的类别，停用后不影响历史档案。</p>
        <ul class="fin-settings__list">
          <li v-for="c in recordCats" :key="c.key" class="fin-settings__row">
            <AppInput v-model="c.name" :disabled="catSavingKey === c.key" aria-label="类别名称" @blur="renameCategory(c.key, c.name)" />
            <span class="fin-settings__row-actions">
              <AppButton size="sm" variant="ghost" :loading="catSavingKey === c.key" type="button" @click="toggleCategory(c.key, !c.isDisabled)">
                {{ c.isDisabled ? '启用' : '停用' }}
              </AppButton>
            </span>
          </li>
        </ul>
      </section>

      <section class="fin-settings__block">
        <div class="fin-settings__head">
          <h3 class="fin-settings__title">财务审计日志</h3>
          <AppButton size="sm" variant="ghost" :loading="auditLoading" type="button" @click="loadAudit">
            刷新
          </AppButton>
        </div>
        <p class="fin-settings__hint">最近 20 条，共 {{ auditTotal }} 条。</p>
        <ul v-if="auditItems.length" class="fin-settings__list">
          <li v-for="item in auditItems" :key="item.id" class="fin-settings__row fin-settings__row--audit">
            <span>{{ item.summary || item.action }}</span>
            <span class="fin-settings__muted">{{ item.actorName || '系统' }} · {{ auditTime(item.createdAt) }}</span>
          </li>
        </ul>
        <p v-else class="fin-settings__hint">暂无审计记录。</p>
      </section>
    </template>
  </div>
</template>

<style scoped>
.fin-settings { display: flex; flex-direction: column; gap: var(--at-space-4); }
.fin-settings__block { display: flex; flex-direction: column; gap: var(--at-space-2); padding: var(--at-space-3); border: 1px solid var(--at-color-hairline); border-radius: var(--at-radius-md); background: var(--at-bg-canvas-soft); }
.fin-settings__head { display: flex; justify-content: space-between; align-items: center; gap: var(--at-space-2); }
.fin-settings__title { margin: 0; font-size: var(--at-text-body-sm); font-weight: 500; }
.fin-settings__hint { margin: 0; font-size: var(--at-text-caption); color: var(--at-color-muted); }
.fin-settings__grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: var(--at-space-2); }
.fin-settings__actions { display: flex; justify-content: flex-end; }
.fin-settings__list { display: flex; flex-direction: column; gap: var(--at-space-2); margin: 0; padding: 0; list-style: none; }
.fin-settings__row { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: var(--at-space-2); font-size: var(--at-text-body-sm); }
.fin-settings__row--audit { align-items: flex-start; flex-direction: column; padding-bottom: var(--at-space-2); border-bottom: 1px solid var(--at-color-hairline); }
.fin-settings__row:last-child { border-bottom: 0; }
.fin-settings__row :deep(input) { max-width: 160px; }
.fin-settings__row select { min-height: var(--at-touch-min); padding: 0 var(--at-space-4); border-radius: var(--at-radius-md); border: 1px solid var(--at-color-hairline-strong); background: var(--at-bg-surface); color: var(--at-text-primary); font-size: var(--at-text-body-sm); max-width: 100%; }
.fin-settings__row select:focus { outline: none; border-color: var(--at-color-ink); box-shadow: 0 0 0 1px var(--at-color-ink); }
.fin-settings__row-actions { display: inline-flex; align-items: center; gap: var(--at-space-2); flex-wrap: wrap; }
.fin-settings__muted { font-size: var(--at-text-caption); color: var(--at-color-muted); }
.fin-pref-list { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--at-space-2); }
</style>
