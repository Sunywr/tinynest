<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref } from 'vue'
import { api, type Account, type InvestmentAccount, type InvestmentHolding } from '../services/api'
import { matchesReceipt, recognizeReceipt, type InvestmentReceipt } from '../services/receipt'
import HoldingDetailDialog from './HoldingDetailDialog.vue'

const emit = defineEmits<{ saved: [] }>()
const picker = ref<HTMLDialogElement>()
const holdingDialog = ref<InstanceType<typeof HoldingDetailDialog>>()
const draft = ref<InvestmentReceipt>()
const candidates = ref<{ account: InvestmentAccount; holding: InvestmentHolding }[]>([])
const cash = ref<Account[]>([])
const busy = ref(false)
const issue = ref('')
const label = computed(() => draft.value?.action === 'dividend' ? '基金现金分红' : '理财赎回')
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
    const accounts = result.investments.accounts.filter(account => account.kind === 'wealth' && account.status === 'active')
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
  <dialog ref="picker" class="receipt-picker" aria-label="图片记账" @close="reset">
    <header class="sheet-header"><h2 class="sheet-title">图片记账</h2></header>
    <label class="field-label">上传招商银行理财赎回或基金分红截图
      <input type="file" accept="image/jpeg,image/png" :disabled="busy" @change="upload">
    </label>
    <p v-if="busy" role="status">正在识别截图…</p>
    <p v-if="issue" class="inline-error" role="alert">{{ issue }}</p>
    <template v-if="draft">
      <p>{{ label }} · {{ draft.name || draft.code }} · {{ draft.on }} · ¥{{ draft.amount }}</p>
      <template v-if="candidates.length > 1">
        <p>请选择对应的持仓</p>
        <button v-for="{ account, holding } in candidates" :key="holding.id" class="btn-quiet" type="button"
          @click="openHolding(holding)">{{ account.name }} · {{ account.owner_name }} · {{ holding.name }}</button>
      </template>
    </template>
    <form method="dialog" class="receipt-actions"><button class="btn-quiet">关闭</button></form>
  </dialog>
  <HoldingDetailDialog ref="holdingDialog" :cash-accounts="cash" :can-write="true" @saved="emit('saved')" />
</template>

<style scoped>
.receipt-picker {
  width: min(460px, calc(100% - 32px));
  max-height: calc(100dvh - 32px);
  padding: 20px;
  border: 1px solid var(--border);
  border-radius: 20px;
  color: var(--ink);
  background: var(--card);
}
.receipt-picker::backdrop { background: rgb(40 26 20 / 45%); }
.receipt-picker input { width: 100%; }
.receipt-actions { display: flex; justify-content: flex-end; margin-top: 16px; }
</style>
