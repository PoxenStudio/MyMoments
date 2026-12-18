<script setup lang="ts">
import { onMounted, onUpdated, ref, useId } from 'vue';

const props = withDefaults(defineProps<{
  label?: string;
  forId?: string;
  hint?: string;
  error?: string;
  required?: boolean;
}>(), {
  label: undefined,
  forId: undefined,
  hint: undefined,
  error: undefined,
  required: false,
});

const rootEl = ref<HTMLElement | null>(null);
const labelEl = ref<HTMLLabelElement | null>(null);
const autoId = `at-field-${useId().replace(/[^a-zA-Z0-9_-]/g, '')}`;
const labelId = `${autoId}-label`;

function syncAssociation(): void {
  const root = rootEl.value;
  const label = labelEl.value;
  if (!root || !label) return;
  if (props.forId) {
    root.removeAttribute('role');
    root.removeAttribute('aria-labelledby');
    return;
  }
  const controls = Array.from(
    root.querySelectorAll<HTMLElement>('input:not([type="hidden"]):not([type="file"]), select, textarea'),
  );
  if (controls.length === 1) {
    const control = controls[0];
    if (!control.id) control.id = autoId;
    label.htmlFor = control.id;
    root.removeAttribute('role');
    root.removeAttribute('aria-labelledby');
    return;
  }
  if (controls.length > 1) {
    label.removeAttribute('for');
    root.setAttribute('role', 'group');
    root.setAttribute('aria-labelledby', labelId);
    return;
  }
  root.removeAttribute('role');
  root.removeAttribute('aria-labelledby');
}

onMounted(syncAssociation);
onUpdated(syncAssociation);
</script>

<template>
  <div ref="rootEl" class="at-field">
    <label v-if="label" :id="labelId" ref="labelEl" class="at-field__label" :for="forId">
      {{ label }}
      <span v-if="required" class="at-field__required" aria-hidden="true">*</span>
    </label>
    <slot />
    <p v-if="error" class="at-field__error" role="alert">{{ error }}</p>
    <p v-else-if="hint" class="at-field__hint">{{ hint }}</p>
  </div>
</template>

<style scoped>
.at-field {
  display: flex;
  flex-direction: column;
  gap: var(--at-space-2);
  min-width: 0;
}

.at-field__label {
  font-size: var(--at-text-caption);
  font-weight: 500;
  color: var(--at-text-primary);
}

.at-field__required {
  color: var(--at-color-danger);
}

.at-field__hint {
  font-size: var(--at-text-micro);
  color: var(--at-color-muted);
}

.at-field__error {
  font-size: var(--at-text-micro);
  color: var(--at-color-danger);
}
</style>
