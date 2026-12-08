<script setup lang="ts">
import { computed } from 'vue'
import { CreditCard, Landmark, Music2, TrendingUp, Wallet } from 'lucide-vue-next'
import { accountBrand, accountBrandArtwork, accountBrandLabel } from '../services/accountBrand'

const props = defineProps<{ name: string; subtype?: string | null; kind?: string; markOnly?: boolean; logoKey?: string }>()
const brand = computed(() => props.logoKey || accountBrand(props.subtype, props.name, props.kind === 'huabei' ? 'alipay' : props.kind))
const transparentMarks = new Set(['boc', 'ceb', 'citic', 'cmb', 'comm', 'gdb', 'spdb'])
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
    <span v-if="brand && transparentMarks.has(brand)" class="brand-silhouette"
      :style="{ maskImage: `url(/account-brands/${artwork}.png)` }"></span>
    <Music2 v-else-if="brand === 'douyin'" :size="20" :stroke-width="1.8" />
    <span v-else-if="label" class="brand-label">{{ label }}</span>
    <CreditCard v-else :size="20" :stroke-width="1.8" />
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
.flat-mark { place-items: center; }
.brand-silhouette {
  width: 20px;
  height: 20px;
  background-color: currentColor;
  mask-size: contain;
  mask-repeat: no-repeat;
  mask-position: center;
}
.brand-label { font-size: 10px; font-weight: 700; line-height: 1; white-space: nowrap; }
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
