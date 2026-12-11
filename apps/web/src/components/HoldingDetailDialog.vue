<script setup lang="ts">
import { isSecurityReceipt, matchesReceipt, recognizeReceipt, receiptGross, type InvestmentReceipt } from '../services/receipt'
import PageControls from "./PageControls.vue"
import { computed, reactive, ref, useId } from 'vue'
import { X } from 'lucide-vue-next'
import { api, idempotencyKey, request, type Account, type HoldingOperationRecord, type HoldingOperations } from '../services/api'
import { investmentFeeCaption } from '../services/investmentFee'
import { formatBasisPoints, formatMinor, today } from '../services/format'

const props = defineProps<{ canWrite: boolean; cashAccounts: Account[] }>()
const emit = defineEmits<{ saved: [] }>()
const titleId = useId()
const dialog = ref<HTMLDialogElement>()
const loading = ref(false)
const page = ref(1)
const size = ref(5)
let loadSequence = 0
const holdingID = ref('')
const busy = ref(false)
const deleting = ref(false)
const issue = ref('')
const detail = ref<HoldingOperations | null>(null)
const action = ref<'buy' | 'sell' | 'close' | 'dividend' | ''>('')
const confirmDelete = ref('')
const form = reactive({ id: '', date: today(), quantity: '', amount: '', cash: '' })
const receipt = ref<InvestmentReceipt>()
const receiptBusy = ref(false)
let receiptRequest: AbortController | undefined

function clearReceipt() {
  receiptRequest?.abort()
  receiptRequest = undefined
  receiptBusy.value = false
  receipt.value = undefined
}

async function readReceipt(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  const target = holding.value
  if (!file || !target || busy.value || receiptBusy.value) return
  if (file.size > 5 * 1024 * 1024) {
    issue.value = '请选择不超过 5 MB 的截图'
    return
  }
  const controller = new AbortController()
  receiptRequest = controller
  receiptBusy.value = true
  issue.value = ''
  try {
    const result = await recognizeReceipt(file, controller.signal)
    if (receiptRequest !== controller) return
    if (!supportsReceipt(result) || !matchesReceipt(result, target)) {
      throw new Error('截图中的产品与当前持仓不符，请从「图片记账」打开对应持仓')
    }
    prefillReceipt(result)
  } catch (error) {
    if (receiptRequest === controller) issue.value = error instanceof Error ? error.message : '截图识别失败'
  } finally {
    if (receiptRequest === controller) receiptBusy.value = false
  }
}

const actions: Record<string, string> = { buy: '加仓', sell: '减仓', close: '清仓', dividend: '分红' }
const actionLabels: Record<string, string> = {
  open: '建仓', buy: '加仓', sell: '减仓', close: '清仓', dividend: '分红', dividend_tax: '分红差别税', break_even: '修改保本价', reconcile: '校准持仓',
}

const holding = computed(() => detail.value?.holding)
const needsQuantity = computed(() => action.value === 'buy' || action.value === 'sell')
const wealth = computed(() => holding.value?.account_kind === 'wealth')
const active = computed(() => holding.value?.status === 'active')
const totalReturnMinor = computed(() => {
  const h = holding.value
  return h ? h.market_value_minor - h.net_cost_minor + (h.reconciled_valuation ? 0 : h.dividends_minor) : 0
})
const totalReturnBp = computed(() => {
  const h = holding.value
  if (!h?.cost_minor) return 0
  const basisPoints = totalReturnMinor.value * 10000 / h.cost_minor
  return h.reconciled_valuation ? Math.trunc(basisPoints) : Math.round(basisPoints)
})
const breakEvenMicros = computed(() => {
  const h = holding.value
  return h && h.quantity_micros ? Math.round(h.net_cost_minor * 10000000000 / h.quantity_micros) : 0
})
const tradeFee = computed(() => {
  if (receipt.value?.fee) return "截图手续费 ¥" + receipt.value.fee
  let amount = 0
  try { amount = scaled(form.amount, 2) } catch { /* Show the rate while the amount is incomplete. */ }
  return investmentFeeCaption(action.value, holding.value?.trade_fee_rate_ppm, amount)
})

function supportsReceipt(draft: InvestmentReceipt) {
  return isSecurityReceipt(draft) ? holding.value?.account_kind === 'security' && /上海证券/.test(holding.value.account_name) : wealth.value
}

function prefillReceipt(draft: InvestmentReceipt) {
  action.value = draft.action
  Object.assign(form, { id: draft.id, cash: '', date: draft.on, quantity: draft.quantity,
    amount: (receiptGross(draft, scaled) / 100).toFixed(2) })
  receipt.value = draft
}

async function open(id: string, draft?: InvestmentReceipt) {
  clearReceipt()
  detail.value = null
  holdingID.value = id
  page.value = 1
  issue.value = ''
  action.value = ''
  confirmDelete.value = ''
  dialog.value?.showModal()
  await reload(1)
  if (draft && dialog.value?.open && holdingID.value === id && holding.value) {
    if (active.value && supportsReceipt(draft) && matchesReceipt(draft, holding.value)) prefillReceipt(draft)
    else issue.value = '截图中的产品与当前持仓不符，或持仓已清仓'
  }
}

async function reload(nextPage = 1, pageSize = size.value) {
  const id = holdingID.value
  if (!id) return
  const sequence = ++loadSequence
  loading.value = true
  issue.value = ''
  confirmDelete.value = ''
  try {
    const result = await api.holdingOperations(id, nextPage, pageSize)
    if (sequence !== loadSequence) return
    detail.value = result
    size.value = pageSize
    page.value = result.page ?? nextPage
  } catch (e) {
    if (sequence === loadSequence) issue.value = e instanceof Error ? e.message : '持仓记录加载失败'
  } finally {
    if (sequence === loadSequence) loading.value = false
  }
}


function selectAction(next: string) {
  clearReceipt()
  const value = next as 'buy' | 'sell' | 'close' | 'dividend'
  action.value = action.value === value ? '' : value
  form.date = today()
  form.quantity = ''
  form.amount = ''
  form.cash = ''
  confirmDelete.value = ''
  issue.value = ''
}

function scaled(text: string, places: number): number {
  if (!/^-?\d+(\.\d+)?$/.test(text)) throw new Error('请输入有效数字')
  const [whole, fraction = ''] = text.replace(/^-/, '').split('.')
  if (fraction.length > places) throw new Error('小数位数过多')
  const amount = Number((text.startsWith('-') ? '-' : '') + whole + fraction.padEnd(places, '0'))
  if (!Number.isSafeInteger(amount)) throw new Error('数值超出范围')
  return amount
}

async function save() {
  const h = holding.value
  if (!h || !action.value || busy.value || receiptBusy.value) return
  issue.value = ''
  busy.value = true
  try {
    await request('/investment-operations', { method: 'POST', body: JSON.stringify({
      id: receipt.value ? form.id : idempotencyKey(), dividend_reminder: false, account_id: h.account_id, holding_id: h.id,
      action: action.value, symbol: h.symbol, name: h.name, occurred_on: form.date,
      amount_minor: scaled(form.amount, 2),
      quantity_micros: needsQuantity.value ? scaled(form.quantity, 6) : 0,
      break_even_micros: 0,
      actual_fee_minor: receipt.value && action.value === 'sell' ? scaled(receipt.value.fee, 2) : undefined,
      cash_account_id: wealth.value ? form.cash : '',
    }) })
    action.value = ''
    clearReceipt()
    await reload()
    emit('saved')
  } catch (e) {
    issue.value = e instanceof Error ? e.message : '保存失败'
  } finally {
    busy.value = false
  }
}

async function remove(item: HoldingOperationRecord) {
  if (deleting.value || loading.value) return
  if (confirmDelete.value !== item.id) {
    confirmDelete.value = item.id
    return
  }
  deleting.value = true
  issue.value = ''
  try {
    if (item.source === 'pfm' && detail.value) {
      await api.deleteImportedInvestmentOperation(detail.value.holding.id, item.id)
    } else {
      await api.deleteInvestmentOperation(item.id)
    }
    confirmDelete.value = ''
    await reload()
    emit('saved')
  } catch (e) {
    issue.value = e instanceof Error ? e.message : '删除失败'
  } finally {
    deleting.value = false
  }
}

function actionLabel(item: HoldingOperationRecord): string {
  if (item.action === 'fee') return '手续费'
  return actionLabels[item.action] ?? item.action
}

function signedMinor(value: number): string {
  return `${value >= 0 ? '+' : '-'}${formatMinor(Math.abs(value))}`
}

function signedBasisPoints(value: number): string {
  return `${value >= 0 ? '+' : '-'}${formatBasisPoints(Math.abs(value))}`
}

function formatQuantity(micros: number): string {
  return (micros / 1_000_000).toLocaleString('zh-CN', { maximumFractionDigits: 4 })
}

function formatPrice(micros: number): string {
  if (!micros) return '—'
  return (micros / 1_000_000).toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 4 })
}

function tone(value: number): string {
  if (value > 0) return 'positive'
  if (value < 0) return 'negative'
  return 'flat'
}

defineExpose({ open })
</script>

<template>
  <dialog ref="dialog" :aria-labelledby="titleId" class="holding-detail-dialog" @cancel="busy && $event.preventDefault()" @close="clearReceipt">
    <header class="sheet-header holding-detail-head">
      <div class="holding-detail-title">
        <h2 :id="titleId" class="sheet-title">{{ holding?.name ?? '持仓详情' }}</h2>
        <span v-if="holding" class="holding-detail-meta">
          {{ holding.symbol }} · {{ holding.account_name }} ·
          {{ holding.account_kind === 'wealth' ? '理财' : '证券' }}
        </span>
      </div>
      <form method="dialog">
        <button type="submit" class="icon-btn" aria-label="关闭持仓详情"><X :size="20" aria-hidden="true" /></button>
      </form>
    </header>
    <div class="holding-detail-body">
      <p v-if="loading && !detail" role="status">正在加载持仓记录…</p>
      <p v-else-if="issue && !detail" class="inline-error" role="alert">{{ issue }}</p>
      <template v-else-if="detail">
        <dl class="holding-detail-summary">
          <div><dt>市值</dt><dd>{{ formatMinor(holding!.market_value_minor) }}</dd></div>
          <div><dt>成本</dt><dd>{{ formatMinor(holding!.net_cost_minor) }}</dd></div>
          <div>
            <dt>总收益</dt>
            <dd :class="tone(totalReturnMinor)">{{ signedMinor(totalReturnMinor) }}</dd>
            <small :class="tone(totalReturnMinor)">{{ signedBasisPoints(totalReturnBp) }}</small>
          </div>
          <div><dt>累计分红</dt><dd>{{ formatMinor(holding!.dividends_minor) }}</dd></div>
          <div><dt>份额</dt><dd>{{ formatQuantity(holding!.quantity_micros) }}</dd></div>
          <div><dt>现价 / 保本价</dt><dd>{{ formatPrice(holding!.price_micros) }} / {{ formatPrice(breakEvenMicros) }}</dd></div>
        </dl>

        <div v-if="canWrite && active" class="holding-detail-actions" role="group" aria-label="新增交易或分红">
          <button v-for="(label, key) in actions" :key="key" type="button" class="btn-quiet"
            :class="{ active: action === key }" :aria-pressed="action === key" @click="selectAction(key)">{{ label }}</button>
        </div>
        <p v-else-if="!active" class="inline-notice">该持仓已清仓，仅保留历史记录。</p>

        <label v-if="canWrite && active" class="field-label">上传交易截图（证券买入与分红、理财赎回、基金分红）
          <input type="file" accept="image/jpeg,image/png" :disabled="receiptBusy || busy" @change="readReceipt">
        </label>
        <p v-if="receiptBusy" role="status">正在识别截图…</p>
        <p v-if="receipt" role="status">请核对截图成交金额 ¥{{ receipt.amount }}。{{ receipt.fee ? "截图手续费 ¥" + receipt.fee : "截图未列手续费，按账户现有规则计算。" }}</p>
        <form v-if="action" class="holding-detail-form" @submit.prevent="save">
          <p class="holding-detail-form-title">{{ actions[action] }}{{ holding!.name }}</p>
          <div class="holding-detail-form-grid">
            <label class="field-label">日期<input v-model="form.date" type="date" required></label>
            <label v-if="needsQuantity" class="field-label">份额<input v-model="form.quantity" inputmode="decimal" required></label>
            <label class="field-label">{{ action === 'dividend' ? '分红金额（元）' : '成交金额（元，不含手续费）' }}
              <input v-model="form.amount" inputmode="decimal" required></label>
            <label v-if="wealth" class="field-label">家庭账本<select v-model="form.cash" :required="!!receipt">
              <option value="">{{ receipt ? "请选择实际到账账户" : "不联动" }}</option>
              <option v-for="cash in cashAccounts" :key="cash.id" :value="cash.id">{{ cash.name }}</option>
            </select></label>
          </div>
          <p v-if="tradeFee" class="form-hint">{{ tradeFee }}</p>
          <p v-if="wealth" class="form-hint">选择家庭账本后，这笔金额会同时写入复式账；不选则只更新投资估值快照。</p>
          <p v-else class="form-hint">以证券账户现金结算。</p>
          <p v-if="issue" class="inline-error" role="alert">{{ issue }}</p>
          <div class="holding-detail-form-actions">
            <button type="button" class="btn-quiet" :disabled="busy" @click="action = ''">取消</button>
            <button type="submit" class="btn-primary" :disabled="busy">{{ busy ? '保存中' : '保存' }}</button>
          </div>
        </form>
        <p v-else-if="issue" class="inline-error" role="alert">{{ issue }}</p>

        <section class="holding-detail-history" aria-label="历史交易与分红">
          <h3 class="section-title">历史交易与分红</h3>
          <p v-if="!detail.items.length" class="group-empty">暂无记录。</p>
          <div v-else class="record-table-scroll">
            <table class="record-table" aria-label="持仓历史记录">
              <thead><tr><th>日期</th><th>类型</th><th class="record-number">金额</th><th class="record-number">份额</th><th>操作</th></tr></thead>
              <tbody><tr v-for="item in detail.items" :key="item.id">
                <td data-label="日期">{{ item.occurred_on }}</td>
                <td data-label="类型">{{ actionLabel(item) }}<small v-if="item.note"> · {{ item.note }}</small></td>
                <td data-label="金额" class="record-number">{{ item.cash_minor ? formatMinor(item.cash_minor) : '—' }}</td>
                <td data-label="份额" class="record-number">{{ item.quantity_micros ? formatQuantity(item.quantity_micros) : '—' }}</td>
                <td data-label="操作">
                  <template v-if="item.deletable && (canWrite || item.source === 'pfm')">
                    <button v-if="confirmDelete !== item.id" type="button" class="mini-btn danger" @click="confirmDelete = item.id">删除</button>
                    <template v-else>
                      <button type="button" class="mini-btn danger" :disabled="deleting" @click="remove(item)">{{ deleting ? '删除中' : '确认删除' }}</button>
                      <button type="button" class="mini-btn" @click="confirmDelete = ''">取消</button>
                    </template>
                  </template>
                  <span v-else class="holding-detail-locked">{{ item.source === 'pfm' ? 'pfm 导入' : '仅最新一条可删除' }}</span>
                </td>
              </tr></tbody>
            </table>
          </div>
          <PageControls v-if="detail" :page="page" :size="size" :pages="detail.total_pages" :more="detail.has_more" :busy="busy || loading || deleting" @change="reload" />
        </section>
      </template>
    </div>
  </dialog>
</template>

<style scoped>
.holding-detail-dialog {
  width: min(600px, calc(100% - 24px));
  max-height: calc(100dvh - 24px);
  box-sizing: border-box;
  margin: auto;
  padding: 0;
  border: 0;
  border-radius: 18px;
  color: inherit;
  background: var(--surface, #fffaf4);
  overflow: auto;
}
.holding-detail-dialog::backdrop { background: rgb(45 32 24 / 45%); }
.holding-detail-head { align-items: flex-start; }
.holding-detail-title { display: grid; gap: 2px; min-width: 0; }
.holding-detail-meta { color: var(--muted); font-size: 12px; overflow-wrap: anywhere; }
.holding-detail-body { display: grid; gap: 12px; padding: 12px 16px 16px; }
.holding-detail-summary {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
  margin: 0;
  padding: 10px;
  border-radius: 14px;
  background: var(--soft);
}
.holding-detail-summary div { display: grid; gap: 2px; min-width: 0; }
.holding-detail-summary dt { color: var(--muted); font-size: 11px; }
.holding-detail-summary dd { margin: 0; font-size: 14px; font-weight: 700; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.holding-detail-summary small { font-size: 11px; font-variant-numeric: tabular-nums; }
.holding-detail-summary .positive { color: #a04e43; }
.holding-detail-summary .negative { color: #47705a; }
.holding-detail-summary .flat { color: var(--muted); }
.holding-detail-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.holding-detail-actions .btn-quiet.active { border-color: var(--primary); background: var(--primary-pale); }
.holding-detail-form {
  display: grid;
  gap: 10px;
  padding: 12px;
  border: 1px solid var(--border);
  border-radius: 14px;
  background: var(--card);
}
.holding-detail-form-title { margin: 0; font-size: 14px; font-weight: 750; }
.holding-detail-form-grid { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 10px; }
.holding-detail-form-grid .field-label:first-child { grid-column: 1 / -1; }
.holding-detail-form-actions { display: flex; justify-content: flex-end; gap: 8px; }
.history-pages { display: flex; align-items: center; justify-content: space-between; }
.holding-detail-history { display: grid; gap: 8px; }
.holding-detail-history .section-title { margin: 0; }
.holding-detail-locked { color: var(--muted); font-size: 11px; }
@media (max-width: 700px) {
  .holding-detail-summary { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .holding-detail-summary dt { font-size: 12px; }
  .holding-detail-summary dd { font-size: 15px; }
  .holding-detail-summary small { font-size: 12px; }
  .holding-detail-form-grid { grid-template-columns: minmax(0, 1fr); }
  .holding-detail-meta { font-size: 13px; }
  .holding-detail-locked { font-size: 12px; }
}
</style>
