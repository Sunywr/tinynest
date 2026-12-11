<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, useId } from 'vue'
import { ImagePlus, LoaderCircle, X } from 'lucide-vue-next'
import { api, type Account, type InvestmentAccount, type InvestmentHolding } from '../services/api'
import { isSecurityReceipt, matchesReceipt, recognizeReceipt, type InvestmentReceipt } from '../services/receipt'
import HoldingDetailDialog from './HoldingDetailDialog.vue'

const emit = defineEmits<{ saved: [] }>()
const titleId = useId()
const picker = ref<HTMLDialogElement>()
const holdingDialog = ref<InstanceType<typeof HoldingDetailDialog>>()
const draft = ref<InvestmentReceipt>()
const candidates = ref<{ account: InvestmentAccount; holding: InvestmentHolding }[]>([])
const cash = ref<Account[]>([])
const busy = ref(false)
const issue = ref('')
const label = computed(() => draft.value?.action === 'buy' ? '证券买入' : draft.value?.action === 'dividend' ? (isSecurityReceipt(draft.value) ? '证券分红' : '基金现金分红') : '理财赎回')
let pending: AbortController | undefined

function reset() {
  pending?.abort()
  pending = undefined
  busy.value = false
  issue.value = ''
  draft.value = undefined
  candidates.value = []
}
onBeforeUnmount(reset)

async function openHolding(holding: InvestmentHolding, item = draft.value) {
  if (!item) return
  picker.value?.close()
  await nextTick()
  await holdingDialog.value?.open(holding.id, item)
}

async function upload(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  reset()
  const controller = new AbortController()
  pending = controller
  busy.value = true
  try {
    const item = await recognizeReceipt(file, controller.signal)
    if (pending !== controller) return
    const result = await api.investments()
    if (pending !== controller) return
    cash.value = result.items.filter(account => account.kind === 'cash' && account.status === 'active')
    const accounts = result.investments.accounts.filter(account => (isSecurityReceipt(item) ? account.kind === 'security' && /上海证券/.test(account.name + account.institution) : account.kind === 'wealth') && account.status === 'active')
    candidates.value = accounts.flatMap(account => account.holdings
      .filter(holding => holding.quantity_micros > 0 && matchesReceipt(item, holding))
      .map(holding => ({ account, holding })))
    draft.value = item
    const matches = candidates.value
    if (matches.length === 1) await openHolding(matches[0].holding, item)
    else if (!matches.length) issue.value = '找不到匹配的有效持仓，请核对产品名称或代码'
  } catch (error) {
    if (pending === controller) issue.value = error instanceof Error ? error.message : '截图识别失败'
  } finally {
    if (pending === controller) busy.value = false
  }
}

function open() {
  reset()
  picker.value?.showModal()
}

defineExpose({ open })
</script>

<template>
  <dialog ref="picker" class="receipt-picker" :aria-labelledby="titleId" @close="reset">
    <header class="receipt-header">
      <h2 :id="titleId" class="sheet-title">图片记账</h2>
      <form method="dialog">
        <button type="submit" class="icon-btn" aria-label="关闭图片记账"><X :size="20" aria-hidden="true" /></button>
      </form>
    </header>
    <div class="receipt-body">
      <p class="receipt-description">支持上海证券已成交买入与分红、招商银行理财赎回和基金现金分红。</p>
      <label class="receipt-upload" :class="{ 'is-busy': busy }">
        <input type="file" accept="image/jpeg,image/png" aria-label="上传交易截图"
          :disabled="busy" @change="upload">
        <span class="receipt-icon">
          <LoaderCircle v-if="busy" :size="24" class="receipt-spinner" aria-hidden="true" />
          <ImagePlus v-else :size="24" aria-hidden="true" />
        </span>
        <strong>{{ busy ? '正在识别截图…' : '选择图片' }}</strong>
        <span class="receipt-format">JPG 或 PNG，最大 5 MB</span>
      </label>
      <p v-if="busy" class="sr-only" role="status">正在识别截图…</p>
      <p v-if="issue" class="inline-error receipt-error" role="alert">{{ issue }}</p>
      <div v-if="draft" class="receipt-result">
        <p>{{ label }} · {{ draft.name || draft.code }} · {{ draft.on }} · ¥{{ draft.amount }}</p>
        <template v-if="candidates.length > 1">
          <p>请选择对应的持仓</p>
          <button v-for="{ account, holding } in candidates" :key="holding.id" class="btn-quiet" type="button"
            @click="openHolding(holding)">{{ account.name }} · {{ account.owner_name }} · {{ holding.name }}</button>
        </template>
      </div>
    </div>
  </dialog>
  <HoldingDetailDialog ref="holdingDialog" :cash-accounts="cash" :can-write="true" @saved="emit('saved')" />
</template>

<style scoped>
.receipt-picker {
  inset: 0;
  margin: auto;
  width: min(420px, calc(100% - 32px));
  height: fit-content;
  max-height: calc(100dvh - 32px);
  overflow: auto;
  padding: 0;
  border: 1px solid var(--border);
  border-radius: var(--radius-card);
  color: var(--text);
  background: var(--card);
  box-shadow: var(--shadow);
}
.receipt-picker::backdrop { background: color-mix(in srgb, var(--text) 44%, transparent); }
.receipt-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 18px 12px 22px;
  border-bottom: 1px solid var(--border);
}
.receipt-header .icon-btn { min-width: var(--touch-min); min-height: var(--touch-min); }
.receipt-body { display: grid; gap: 14px; padding: 16px 22px 22px; }
.receipt-description, .receipt-result p, .receipt-error { margin: 0; }
.receipt-upload {
  position: relative;
  display: grid;
  justify-items: center;
  gap: 5px;
  padding: 20px 12px;
  border: 1px dashed var(--primary-deep);
  border-radius: var(--radius-card);
  background: var(--bg);
  color: var(--text);
  text-align: center;
  cursor: pointer;
}
.receipt-upload:hover, .receipt-upload:focus-within { background: var(--primary-pale); }
.receipt-upload:focus-within { outline: 2px solid var(--primary-deep); outline-offset: 3px; }
.receipt-upload input { position: absolute; inset: 0; width: 100%; height: 100%; opacity: 0; cursor: inherit; }
.receipt-upload.is-busy { cursor: progress; }
.receipt-icon {
  display: grid;
  place-items: center;
  width: 46px;
  height: 46px;
  margin-bottom: 3px;
  border-radius: 14px;
  background: var(--primary-pale);
  color: var(--text);
}
.receipt-format { font-size: 13px; }
.receipt-result {
  display: grid;
  gap: 8px;
  padding: 12px;
  border-radius: var(--radius-card);
  background: var(--bg);
  overflow-wrap: anywhere;
}
@media (prefers-reduced-motion: no-preference) {
  .receipt-spinner { animation: receipt-spin 1s linear infinite; }
}
@keyframes receipt-spin { to { transform: rotate(360deg); } }
@media (max-width: 600px) {
  .receipt-picker {
    inset: auto 0 0;
    margin: 0 auto;
    width: 100%;
    max-width: 100%;
    border-radius: var(--sheet-radius);
  }
  .receipt-body { padding-bottom: calc(22px + env(safe-area-inset-bottom)); }
}
</style>
