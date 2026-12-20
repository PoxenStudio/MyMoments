<script setup lang="ts">
import { computed } from 'vue';
import { useFamilyStore } from '@/stores/family';
import { defaultAvatarUrl } from '@/utils/avatar';

const props = withDefaults(defineProps<{
  name: string;
  size?: number;
  src?: string | null;
  relation?: string | null;
  gender?: string | null;
}>(), {
  size: 36,
  src: null,
  relation: null,
  gender: null,
});

const family = useFamilyStore();
const matchedMember = computed(() => family.members.find((member) => member.displayName === props.name) ?? null);
const resolvedSrc = computed(() => {
  if (props.src) return props.src;
  const relation = props.relation ?? matchedMember.value?.relation ?? null;
  const gender = props.gender ?? matchedMember.value?.gender ?? null;
  const isMember = Boolean(matchedMember.value || props.relation || props.gender);
  return defaultAvatarUrl(props.name, relation, gender, isMember);
});

const palette = [
  'var(--at-card-sky)',
  'var(--at-card-sand)',
  'var(--at-card-mint)',
  'var(--at-card-lavender)',
  'var(--at-card-peach)',
  'var(--at-bg-surface-strong)',
];
const color = computed(() => {
  let hash = 0;
  for (const ch of props.name) hash = (hash * 31 + ch.charCodeAt(0)) % 997;
  return palette[hash % palette.length];
});
const initial = computed(() => (props.name || '?').trim().charAt(0));
</script>

<template>
  <span
    class="at-avatar"
    :style="{ width: `${size}px`, height: `${size}px`, background: resolvedSrc ? undefined : color, fontSize: `${Math.max(12, size * 0.4)}px` }"
    :aria-label="name"
    role="img"
  >
    <img v-if="resolvedSrc" :src="resolvedSrc" :alt="name" class="at-avatar__img" />
    <template v-else>{{ initial }}</template>
  </span>
</template>

<style scoped>
.at-avatar {
  display: inline-grid;
  place-items: center;
  flex: none;
  border-radius: 50%;
  color: var(--at-color-body-strong);
  font-weight: 500;
  overflow: hidden;
  border: 1px solid var(--at-color-hairline);
}

.at-avatar__img {
  width: 100%;
  height: 100%;
  object-fit: cover;
}
</style>
