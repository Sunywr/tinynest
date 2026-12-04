<script setup lang="ts">
import AccountIcon from './AccountIcon.vue'
import type { Account } from '../services/api'

defineProps<{ account: Account }>()
const emit = defineEmits<{ select: [] }>()
</script>

<template>
  <button type="button" class="account-row" :class="{ credit: account.kind === 'credit' }"
    :aria-label="account.name" @click="emit('select')">
    <AccountIcon :name="account.name" :subtype="account.subtype" :kind="account.kind" aria-hidden="true" />
    <span class="account-tooltip" aria-hidden="true">{{ account.name }}</span>
  </button>
</template>

<style scoped>
.account-row {
  position: relative;
  display: grid;
  place-items: center;
  width: var(--touch-min);
  height: var(--touch-min);
  padding: 0;
  border: 0;
  border-radius: 14px;
  background: var(--cat-3);
  color: #5e6b53;
  cursor: pointer;
}
.account-row.credit { background: var(--cat-1); color: #8a5a4c; }
.account-row:hover:not(:disabled) { box-shadow: inset 0 0 0 1px currentColor; }
.account-tooltip {
  display: none;
  position: absolute;
  z-index: 4;
  inset-block-end: calc(100% + 5px);
  inset-inline-start: 50%;
  transform: translateX(-50%);
  width: max-content;
  max-width: min(180px, 40vw);
  padding: 4px 8px;
  border-radius: 6px;
  background: var(--text);
  color: var(--card);
  font-size: 12px;
  overflow-wrap: anywhere;
  pointer-events: none;
}
.account-row:focus-visible .account-tooltip { display: block; }
@media (hover: hover) {
  .account-row:hover .account-tooltip { display: block; }
}
</style>
