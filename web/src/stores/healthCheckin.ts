import { defineStore } from 'pinia';
import { ref } from 'vue';
import { todayISO } from '@/utils/chrono';

export const useHealthCheckinStore = defineStore('healthCheckin', () => {
  const open = ref(false);
  const memberId = ref<number | null>(null);
  const date = ref(todayISO());
  const revision = ref(0);

  function openDialog(options: { memberId?: number | null; date?: string } = {}): void {
    memberId.value = options.memberId ?? null;
    date.value = options.date || todayISO();
    open.value = true;
  }

  function close(): void {
    open.value = false;
  }

  function notifySaved(): void {
    revision.value += 1;
  }

  return { open, memberId, date, revision, openDialog, close, notifySaved };
});
