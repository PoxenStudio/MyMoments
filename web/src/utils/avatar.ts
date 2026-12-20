import { api } from '@/api/client';

export function avatarUrl(key: string | null | undefined): string | undefined {
  return key ? `/api/v1/avatars/${key}` : undefined;
}

export type DefaultAvatarKind = 'dad' | 'mom' | 'brother' | 'sister' | 'grandpa' | 'grandma' | 'man' | 'woman' | 'member';

export function defaultAvatarKind(
  name?: string | null,
  relation?: string | null,
  gender?: string | null,
  isMember = false,
): DefaultAvatarKind | null {
  const text = `${relation ?? ''} ${name ?? ''}`.trim();
  if (/爷爷|外公|姥爷|祖父/.test(text)) return 'grandpa';
  if (/奶奶|外婆|姥姥|祖母/.test(text)) return 'grandma';
  if (/姑姑|姑妈|阿姨|姨妈|婶婶|舅妈/.test(text)) return 'woman';
  if (/叔叔|舅舅|伯伯|姑父|姨父/.test(text)) return 'man';
  if (/爸爸|父亲|爸/.test(text)) return 'dad';
  if (/妈妈|母亲|妈/.test(text)) return 'mom';
  if (/哥哥|弟弟|儿子|男孩|哥|弟/.test(text)) return 'brother';
  if (/姐姐|妹妹|女儿|女孩|姐|妹/.test(text)) return 'sister';
  if (gender === 'male') return 'man';
  if (gender === 'female') return 'woman';
  if (isMember) return 'member';
  return null;
}

export function defaultAvatarUrl(
  name?: string | null,
  relation?: string | null,
  gender?: string | null,
  isMember = false,
): string | undefined {
  const kind = defaultAvatarKind(name, relation, gender, isMember);
  return kind ? `/avatars/default/${kind}.svg` : undefined;
}

export async function uploadAvatar(file: File, memberId?: number): Promise<string> {
  const form = new FormData();
  form.append('file', file);
  const path = memberId ? `/family/members/${memberId}/avatar` : '/me/avatar';
  const result = await api.upload<{ avatarKey: string }>(path, form);
  return result.avatarKey;
}

export async function uploadContactAvatar(file: File): Promise<string> {
  const form = new FormData();
  form.append('file', file);
  const result = await api.upload<{ avatarKey: string }>('/contacts/avatar', form);
  return result.avatarKey;
}
