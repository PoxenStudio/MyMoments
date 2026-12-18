import { ApiError } from '@/api/client';
import type { FinanceEntry } from '@/api/finance';
import type { useToastStore } from '@/stores/toast';

type Toast = ReturnType<typeof useToastStore>;

export function showFinanceError(toast: Toast, err: unknown, fallback = '操作失败，请稍后重试'): void {
  if (err instanceof ApiError) {
    toast.push(err.message, 'danger');
    return;
  }
  if (err instanceof Error && err.message) {
    toast.push(err.message, 'danger');
    return;
  }
  toast.push(fallback, 'danger');
}

export function entryLabel(e: FinanceEntry): string {
  if (e.parentCategoryName) return `${e.parentCategoryName}/${e.categoryName}`;
  return e.categoryName || e.objectName || e.favorReason || '账目';
}

export function settleLabel(e: FinanceEntry): string {
  if (e.exchangeState) {
    return e.exchangeState === 'settled' ? '已勾清' : e.exchangeState === 'partial' ? '部分勾清' : '未勾清';
  }
  if (e.settleState === 'settled') return '已结清';
  if (e.settleState === 'partial') return `部分结清 ${e.todoSettledCount ?? 0}/${e.todoTotalCount ?? 0}`;
  if (e.settleState === 'unsettled') return '待结清';
  return '';
}

export const periodLabel: Record<string, string> = {
  planned: '计划中',
  active: '进行中',
  achieved: '已达成',
  exceeded: '超额达成',
  missed: '未达成',
};
