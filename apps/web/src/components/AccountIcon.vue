<script setup lang="ts">
import { computed } from 'vue'
import { CreditCard, Landmark, Music2, TrendingUp, Wallet } from 'lucide-vue-next'
import { accountBrand, accountBrandArtwork, accountBrandLabel } from '../services/accountBrand'

const props = defineProps<{ name: string; subtype?: string | null; kind?: string; markOnly?: boolean; logoKey?: string }>()
const brand = computed(() => props.logoKey || accountBrand(props.subtype, props.name, props.kind === 'huabei' ? 'alipay' : props.kind))
// Simplified bank marks on the same 24-unit canvas as the bookkeeping icons.
const brandPaths: Record<string, string> = {
  boc: 'M12 1a11 11 0 1 1 0 22 11 11 0 0 1 0-22Zm-1 2.6a8.5 8.5 0 0 0 0 16.8v-2.9H7v-11h4Zm2 0v2.9h4v11h-4v2.9a8.5 8.5 0 0 0 0-16.8ZM9.5 9v6h5V9Z',
  ceb: 'M5 2h7.3c4.1 0 6.5 2 6.5 5.2 0 2-1 3.4-2.4 4.1 2 .6 3.4 2.3 3.4 4.7 0 3.8-2.8 6-7.3 6H5Zm3.3 3.2v4.9h3.8c2 0 3.2-.9 3.2-2.5s-1.2-2.4-3.2-2.4Zm0 8v5.6h4.1c2.5 0 4-1 4-2.8s-1.5-2.8-4-2.8Z',
  citic: 'M8 2.5a11 11 0 0 1 8 0l-2.7 4V23h-2.6V6.5ZM6.4 4.2v15.6A10.5 10.5 0 0 1 2 13h2v-2H2a10.5 10.5 0 0 1 4.4-6.8ZM17.6 4.2A10.5 10.5 0 0 1 22 11h-2v2h2a10.5 10.5 0 0 1-4.4 6.8ZM8 6l1.4 2v14.6L8 22Zm8 0v16l-1.4.6V8Z',
  cmb: 'M12 1a11 11 0 1 1 0 22 11 11 0 0 1 0-22ZM5 16h14v1.6H5Zm1.2-1.4h11.6L16.5 8l-2.2 3.2L12 5l-2.3 6.2L7.5 8Zm-1 4.4h13.6a9 9 0 0 1-13.6 0Z',
  comm: 'M2 5.5 8 1v6.3c1.4-.9 3.1-1.4 5-1.4a9 9 0 0 1 5.5 16.2c.8-1.5 1.2-2.9 1.2-4.4A7.2 7.2 0 0 0 5.3 18c0 2 .9 3.9 2.5 5.3A9 9 0 0 1 2 15Zm11 8a4.3 4.3 0 1 1 0 8.6 4.3 4.3 0 0 1 0-8.6Z',
  gdb: 'M8.6 2h6.8l1.4 6.4 5.6 7.8c1.5 2.1.2 5.2-2.4 5.2h-3.4L12 20l-4.6 1.4H4c-2.6 0-3.9-3.1-2.4-5.2l5.6-7.8ZM12 9l-3.8 6.5h7.6Z',
  spdb: 'M1 21V8a5.8 5.8 0 0 1 10-4L8.5 7.2A2.4 2.4 0 0 0 5 9.3V23Zm22-18v13a5.8 5.8 0 0 1-10 4l2.5-3.2a2.4 2.4 0 0 0 3.5-2.1V1ZM6.5 14.8l7.1-9.2a4.5 4.5 0 0 1 4.1-1.7v4.2a2.5 2.5 0 0 0-2.5 1l-5 6.5a4.5 4.5 0 0 1-3.7 1.8Z',
}
const brandPath = computed(() => brandPaths[brand.value ?? ''])
const flatMarkSize = 28
const brandColors: Record<string, string> = {
  abc: '#087355',
  alipay: '#005cb0',
  boc: '#a42135',
  ccb: '#005493',
  ceb: '#805129',
  citic: '#ae2638',
  cmb: '#b4293e',
  comm: '#19569a',
  douyin: '#59317c',
  gdb: '#ac2338',
  icbc: '#ac2538',
  jd: '#b71f30',
  meituan: '#855500',
  psbc: '#167047',
  shrcb: '#19568c',
  spabank: '#a54616',
  spdb: '#164c82',
  wechat: '#237337',
}
const markColor = computed(() => brandColors[brand.value ?? ''] ?? '#426c70')
const flat = computed(() => props.kind === 'credit' || brand.value === 'jd')
const label = computed(() => accountBrandLabel(brand.value))
const artwork = computed(() => accountBrandArtwork(brand.value))
const fallbackIcon = computed(() => {
  if (props.kind === 'securities') return TrendingUp
  if (props.kind === 'wealth') return Wallet
  if (props.markOnly || /储蓄卡|借记卡|银行卡|工资卡/.test(props.name + (props.subtype ?? ''))) return CreditCard
  return Landmark
})
</script>

<template>
  <span v-if="flat" class="account-icon flat-mark" :style="{ color: markColor }" aria-hidden="true">
    <svg v-if="brandPath" viewBox="0 0 24 24" :width="flatMarkSize" :height="flatMarkSize" fill="currentColor">
      <path :d="brandPath" fill-rule="evenodd" />
    </svg>
    <Music2 v-else-if="brand === 'douyin'" :size="flatMarkSize" :stroke-width="1.8" />
    <span v-else-if="label" class="brand-label">{{ label }}</span>
    <CreditCard v-else :size="flatMarkSize" :stroke-width="1.8" />
  </span>
  <img v-else-if="artwork" class="account-icon" :class="{ 'card-mark': markOnly }" :src="`/account-brands/${artwork}.png`" :width="markOnly ? 48 : 24" :height="markOnly ? 48 : 24" alt="" />
  <span v-else class="account-icon fallback" :class="{ 'card-mark': markOnly }" aria-hidden="true"><component :is="fallbackIcon" :size="markOnly ? 24 : 16" /></span>
</template>

<style scoped>
.account-icon {
  display: inline-grid;
  width: 24px;
  height: 24px;
  border-radius: 5px;
  vertical-align: middle;
  object-fit: contain;
}
.flat-mark { width: 32px; height: 32px; place-items: center; }
.brand-label { font-size: 14px; font-weight: 700; line-height: 1; white-space: nowrap; }
.fallback { place-items: center; background: #f7eee3; color: #76503b; }
.fallback:has(.lucide-credit-card) { color: #426c70; }
.card-mark {
  flex: 0 0 48px;
  width: 48px;
  height: 48px;
  padding: 7px;
  margin: 0;
  border-radius: 12px;
  background: var(--soft);
}
</style>
