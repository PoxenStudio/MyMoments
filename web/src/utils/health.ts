import type { HealthDirection, HealthLevel, HealthRangeKey } from '@/api/health';

export const healthLevelMeta: Record<HealthLevel, { label: string; tone: 'neutral' | 'success' | 'warning' | 'danger' }> = {
  normal: { label: '正常', tone: 'success' },
  attention: { label: '需关注', tone: 'warning' },
  recheck: { label: '建议复查', tone: 'danger' },
  unjudged: { label: '暂未判定', tone: 'neutral' },
};

export const healthDirectionLabel: Record<HealthDirection, string> = {
  low: '偏低',
  high: '偏高',
  none: '',
};

export const healthRangeOptions: { value: HealthRangeKey; label: string }[] = [
  { value: '12m', label: '近 1 年' },
  { value: '6m', label: '近 6 个月' },
  { value: '3m', label: '近 3 个月' },
  { value: 'month', label: '本月' },
  { value: 'year', label: '按年份' },
  { value: 'all', label: '全部' },
];

export function healthLevelLabel(level: HealthLevel, direction: HealthDirection): string {
  const meta = healthLevelMeta[level] ?? healthLevelMeta.unjudged;
  if (level === 'normal' && direction !== 'none') {
    return direction === 'high' ? '正常偏高' : '正常偏低';
  }
  return meta.label;
}

export function healthValueText(value: string, secondary?: string | null): string {
  return secondary ? `${value}/${secondary}` : value;
}

export function healthMetricText(value: { value: string; secondary?: string; unit: string }): string {
  return `${healthValueText(value.value, value.secondary)}${value.unit ? ` ${value.unit}` : ''}`;
}

export function healthAgeText(age: number | null): string {
  if (age == null) return '未填出生日期';
  return `${age} 岁`;
}

export function healthGenderText(gender: 'male' | 'female' | null | undefined): string {
  if (gender === 'male') return '男';
  if (gender === 'female') return '女';
  return '';
}
