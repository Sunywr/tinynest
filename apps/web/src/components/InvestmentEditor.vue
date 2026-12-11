<script setup lang="ts">
import PageControls from "./PageControls.vue"
import { formatTradeRate, investmentFeeCaption, parseTradeRate } from '../services/investmentFee'
import { formatMinor } from '../services/format'
import { computed, nextTick, onBeforeUnmount, reactive, ref, useId, watch } from 'vue'
import { api, ApiError, idempotencyKey, request, type HoldingOperationRecord, type HoldingOperations, type Account, type DividendReminder, type InvestmentHolding, type InvestmentOverview } from '../services/api'
import { suggestSecurities, type SecuritySuggestion } from '../services/stockMarket'

const props = withDefaults(defineProps<{ cashAccounts: Account[]; accounts?: InvestmentOverview['accounts']; canWrite?: boolean }>(), { canWrite: true })
const emit = defineEmits<{ saved: [] }>()
const titleId = useId()
const editor = ref<HTMLDialogElement>()
const busy = ref(false)
const issue = ref('')
const editingHolding = ref<InvestmentHolding>()
const history = ref<HoldingOperations>()
const historyPage = ref(1)
const historySize = ref(5)
const historyBusy = ref(false)
const historyIssue = ref('')
const confirmDelete = ref('')
const replacement = ref('')
const replacementRate = ref<number | null>(null)
const feeRateInput = ref('')
const feeRateEditing = ref(false)
const feeRateNotice = ref('')
const tradePrice = ref('')
const importedTrade = computed(() => !!importedEdit.value && ['open', 'buy', 'sell', 'close'].includes(importedEdit.value.action))
const importedEdit = ref<HoldingOperationRecord>()
const importedNote = ref('')
const editorHeading = ref<HTMLElement>()
const editingOperation = computed(() => Boolean(importedEdit.value || replacement.value))
let historyRequest = 0
let listScrollTop = 0
type Receipt = { action: 'sell' | 'dividend'; account_kind?: 'security' | 'wealth'; code: string; name: string; amount: string; quantity: string; fee: string; on: string }
const receipt = ref<Receipt>()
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
  const holding = editingHolding.value
  if (!file || !holding || busy.value || receiptBusy.value) return
  if (file.size > 5 * 1024 * 1024) {
    issue.value = '请选择不超过 5 MB 的截图'
    return
  }
  const controller = new AbortController()
  receiptRequest = controller
  receiptBusy.value = true
  issue.value = ''
  try {
    const result = await request<Receipt>('/investment-operations', {
      method: 'POST', body: file, headers: { 'Content-Type': 'application/octet-stream' }, signal: controller.signal,
    })
    if ((result.action as string) === 'buy' || result.account_kind === 'security') throw new Error('请从「图片记账」录入上海证券交易或分红截图')
    const normalize = (value: string) => value.normalize('NFKC').replace(/\s+/g, '').toUpperCase()
    if (result.code ? normalize(holding.symbol) !== result.code : normalize(holding.name) !== normalize(result.name)) {
      throw new Error('截图中的产品与当前持仓不符，请核对后在对应持仓重新上传')
    }
    const gross = scaled(result.amount, 2) + scaled(result.fee, 2)
    const digest = await crypto.subtle.digest('SHA-256', await file.arrayBuffer())
    if (receiptRequest !== controller) return
    selectAction(result.action)
    Object.assign(form, { id: 'receipt-' + Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2, '0')).join(''),
      date: result.on, amount: (gross / 100).toFixed(2), quantity: result.quantity })
    receipt.value = result
  } catch (error) {
    if (receiptRequest === controller) issue.value = error instanceof Error ? error.message : '截图识别失败'
  } finally {
    if (receiptRequest === controller) receiptBusy.value = false
  }
}

let editTrigger: HTMLElement | null = null

function resetHistory() {
  clearReceipt()
  clearNAV()
  institution.value = ''
  openingFeeRate.value = ''
  replacement.value = ''
  editTrigger = null
  listScrollTop = 0
  feeRateEditing.value = false
  feeRateNotice.value = ''
  importedEdit.value = undefined
  historyRequest++
  history.value = undefined
  historyPage.value = 1
  historyBusy.value = false
  historyIssue.value = ''
  confirmDelete.value = ''
}

async function loadHistory(page: number, afterDelete = false, size = historySize.value) {
  const id = editingHolding.value?.id
  if (!id) return
  const requestId = ++historyRequest
  historyBusy.value = true
  historyIssue.value = ''
  confirmDelete.value = ''
  try {
    const result = await api.holdingOperations(id, page, size)
    if (requestId !== historyRequest) return
    history.value = result
    historySize.value = size
    historyPage.value = result.page ?? page
    if (afterDelete) {
      const holding = result.holding
      form.breakEven = holding.quantity_micros
        ? (holding.net_cost_minor * 10000 / holding.quantity_micros).toFixed(6) : ''
      if (!holding.quantity_micros) editor.value?.close()
    }
  } catch (error) {
    if (requestId !== historyRequest) return
    if (afterDelete && error instanceof ApiError && error.status === 404) {
      editor.value?.close()
      return
    }
    historyIssue.value = error instanceof Error ? error.message : '加载交易记录失败'
  } finally {
    if (requestId === historyRequest) historyBusy.value = false
  }
}


async function removeOperation(item: HoldingOperationRecord) {
  if (busy.value || historyBusy.value || !item.deletable) return
  if (confirmDelete.value !== item.id) {
    confirmDelete.value = item.id
    return
  }
  busy.value = true
  historyIssue.value = ''
  try {
    if (item.source === 'pfm') {
      await api.deleteImportedInvestmentOperation(form.holding, item.id)
      history.value = undefined
      historyPage.value = 1
      await loadHistory(1)
      return
    }
    await api.deleteInvestmentOperation(item.id)
    history.value = undefined
    historyPage.value = 1
    await loadHistory(1, true)
    emit('saved')
  } catch (error) {
    historyIssue.value = error instanceof Error ? error.message : '删除失败'
  } finally {
    confirmDelete.value = ''
    busy.value = false
  }
}

function selectAction(action: string) {
  if (receipt.value) form.id = idempotencyKey()
  receipt.value = undefined
  form.action = action
  form.cash = ''
  form.amount = ''
  form.quantity = ''
  if (action === 'reconcile' && history.value) {
    const holding = history.value.holding
    form.quantity = (holding.quantity_micros / 1000000).toFixed(6)
    form.amount = (holding.net_cost_minor / 100).toFixed(2)
    tradePrice.value = (holding.price_micros / 1000000).toFixed(6)
  }
}
const form = reactive({ account: '', holding: '', kind: '', action: 'open', id: '', symbol: '', name: '', quantity: '', amount: '', breakEven: '', cash: '', date: '' })
const actions: Record<string, string> = { reconcile: '校准持仓', break_even: '修改保本价', buy: '加仓', sell: '减仓', close: '清仓', dividend: '分红', dividend_tax: '分红差别税' }
const isReconciliation = computed(() => form.action === 'reconcile')
const needsQuantity = computed(() => ['open', 'buy', 'sell', 'reconcile'].includes(form.action))
const chooseAccount = ref(false)
const dividendReminder = ref(false)
const kind = computed(() => chooseAccount.value ? props.accounts?.find(account => account.id === form.account)?.kind : form.kind)
const openingWealth = computed(() => kind.value === 'wealth' && form.action === 'open' && !form.holding)
type WealthNAV = { price_micros: number; date: string; source: string }
const institution = ref('')
const openingFeeRate = ref('')
const nav = ref<WealthNAV>()
const navBusy = ref(false)
const navIssue = ref('')
let navTimer: number | undefined
let navRequest: AbortController | undefined

const navReady = computed(() => openingWealth.value && !!institution.value &&
  (institution.value === 'fund' ? /^\d{6}$/ : /^[a-z0-9][a-z0-9._-]{0,63}$/i).test(form.symbol.trim()))

function clearNAV() {
  window.clearTimeout(navTimer)
  navRequest?.abort()
  navRequest = undefined
  nav.value = undefined
  navIssue.value = ''
  navBusy.value = false
}

async function testNAV() {
  if (!navReady.value || navBusy.value) return
  clearNAV()
  const controller = new AbortController()
  navRequest = controller
  navBusy.value = true
  const query = new URLSearchParams({ institution: institution.value, code: form.symbol.trim() })
  try {
    const result = await request<WealthNAV>('/investment-wealth-nav?' + query, { signal: controller.signal })
    if (navRequest === controller) nav.value = result
  } catch (error) {
    if (navRequest === controller) navIssue.value = error instanceof Error ? error.message : '净值查询失败'
  } finally {
    if (navRequest === controller) navBusy.value = false
  }
}

watch([institution, () => form.symbol, () => form.account, openingWealth], () => {
  clearNAV()
  if (navReady.value && editor.value?.open) navTimer = window.setTimeout(testNAV, 450)
}, { flush: 'sync' })

const needsAmount = computed(() => form.action !== 'break_even')
const suggestions = ref<SecuritySuggestion[]>([])
const suggestBusy = ref(false)
let suggestTimer: number | undefined
let suggestSeq = 0

function clearSuggestions() {
  window.clearTimeout(suggestTimer)
  suggestSeq++
  suggestions.value = []
  suggestBusy.value = false
}

function queueSuggest(fromCode: boolean) {
  window.clearTimeout(suggestTimer)
  const keyword = (fromCode ? form.symbol : form.name).trim()
  if (!keyword || form.holding) {
    clearSuggestions()
    return
  }
  suggestTimer = window.setTimeout(async () => {
    const seq = ++suggestSeq
    suggestBusy.value = true
    try {
      const rows = await suggestSecurities(keyword)
      if (seq !== suggestSeq) return
      suggestions.value = rows
      if (fromCode && /^\d{6}$/.test(keyword) && !form.name.trim()) {
        const exact = rows.find(row => row.code === keyword)
        if (exact) form.name = exact.name
      }
    } catch {
      if (seq === suggestSeq) suggestions.value = []
    } finally {
      if (seq === suggestSeq) suggestBusy.value = false
    }
  }, 250)
}

function pickSuggestion(row: SecuritySuggestion) {
  form.symbol = row.code
  form.name = row.name
  clearSuggestions()
}

onBeforeUnmount(() => {
  clearSuggestions()
  clearNAV()
})

function edit(account?: InvestmentOverview['accounts'][number], holding?: InvestmentHolding) {
  resetHistory()
  editingHolding.value = holding
  chooseAccount.value = !account
  dividendReminder.value = false
  Object.assign(form, {
    account: account?.id ?? '', holding: holding?.id ?? '', kind: account?.kind ?? '',
    action: holding ? 'break_even' : 'open', id: idempotencyKey(), symbol: '', name: holding?.name ?? '',
    quantity: '', amount: '', cash: '',
    date: new Intl.DateTimeFormat('sv-SE', { timeZone: 'Asia/Shanghai' }).format(new Date()),
    breakEven: holding?.quantity_micros
      ? ((holding.net_cost_minor ?? holding.cost_minor) * 10000 / holding.quantity_micros).toFixed(6) : '',
  })
  issue.value = ''
  clearSuggestions()
  editor.value?.showModal()
  if (holding) void loadHistory(1)
}

function recordDividend(reminder: DividendReminder) {
  resetHistory()
  editingHolding.value = undefined
  chooseAccount.value = false
  dividendReminder.value = true
  Object.assign(form, {
    id: reminder.id, action: 'dividend', account: reminder.account_id, holding: reminder.holding_id,
    name: reminder.name, kind: 'security', symbol: '', amount: (reminder.expected_minor / 100).toFixed(2),
    quantity: '', breakEven: '', cash: '', date: reminder.payable_on,
  })
  issue.value = ''
  clearSuggestions()
  editor.value?.showModal()
}

function historyAction(item: HoldingOperationRecord) {
  if (item.action === 'fee') return '手续费'
  return item.action === 'open' ? '建仓' : actions[item.action] ?? item.action
}

async function modifyOperation(item: HoldingOperationRecord, event: MouseEvent) {
  if (busy.value || historyBusy.value || receiptBusy.value || !item.editable) return
  clearReceipt()
  confirmDelete.value = ''
  issue.value = ''
  tradePrice.value = ''
  listScrollTop = editor.value?.scrollTop ?? 0
  editTrigger = event.currentTarget as HTMLElement
  if (item.source === 'pfm') {
    replacement.value = ''
    importedEdit.value = item
    importedNote.value = item.note ?? ''
    form.quantity = item.trade_quantity_micros ? (item.trade_quantity_micros / 1000000).toFixed(6) : ''
    form.date = item.occurred_on
    form.amount = (item.cash_minor / 100).toFixed(2)
    await focusOperationEditor()
    return
  }
  importedEdit.value = undefined
  replacement.value = item.id
  replacementRate.value = item.trade_fee_rate_ppm ?? null
  Object.assign(form, {
    id: idempotencyKey(), action: item.action, date: item.occurred_on,
    amount: item.gross_amount_minor || item.action === 'close' ? (item.gross_amount_minor / 100).toFixed(2) : '',
    quantity: item.trade_quantity_micros ? (item.trade_quantity_micros / 1000000).toFixed(6) : '',
    breakEven: item.break_even_micros != null ? (item.break_even_micros / 1000000).toFixed(6) : item.quantity_micros ? (item.net_cost_minor * 10000 / item.quantity_micros).toFixed(6) : '',
    cash: item.cash_account_id ?? '',
  })
  if (item.action === 'reconcile') {
    form.quantity = (item.quantity_micros / 1000000).toFixed(6)
    form.amount = (item.net_cost_minor / 100).toFixed(2)
    tradePrice.value = (Number(item.valuation_price_micros ?? 0) / 1000000).toFixed(6)
  } else if (needsQuantity.value && item.trade_quantity_micros > 0 && item.gross_amount_minor > 0) {
    tradePrice.value = (item.gross_amount_minor * 10000 / item.trade_quantity_micros).toFixed(6)
  }
  await focusOperationEditor()
}

async function focusOperationEditor() {
  await nextTick()
  editorHeading.value?.focus({ preventScroll: true })
  editor.value?.scrollTo({ top: 0 })
}

async function returnToHistory() {
  importedEdit.value = undefined
  replacement.value = ''
  issue.value = ''
  selectAction('break_even')
  form.id = idempotencyKey()
  form.date = new Intl.DateTimeFormat('sv-SE', { timeZone: 'Asia/Shanghai' }).format(new Date())
  const holding = history.value?.holding
  form.breakEven = holding?.quantity_micros
    ? (holding.net_cost_minor * 10000 / holding.quantity_micros).toFixed(6) : ''
  await nextTick()
  const focusTarget = !busy.value && editTrigger?.isConnected ? editTrigger : editorHeading.value
  focusTarget?.focus({ preventScroll: true })
  editor.value?.scrollTo({ top: listScrollTop })
  editTrigger = null
}

function cancelEdit(event?: Event) {
  if (busy.value || editingOperation.value || feeRateEditing.value) event?.preventDefault()
  if (busy.value) return
  if (feeRateEditing.value) {
    feeRateEditing.value = false
    issue.value = ''
  } else if (editingOperation.value) void returnToHistory()
  else if (!event) editor.value?.close()
}

function updateTradeAmount() {
  try {
    const price = scaled(tradePrice.value, 6)
    const quantity = scaled(form.quantity, 6)
    if (price <= 0 || quantity <= 0) return
    const cents = (BigInt(price) * BigInt(quantity) + 5000000000n) / 10000000000n
    form.amount = (Number(cents) / 100).toFixed(2)
  } catch {
    // Allow incomplete input while the user is typing.
  }
}

function scaled(text: string, places: number): number {
  if (!/^-?\d+(\.\d+)?$/.test(text)) throw new Error('请输入有效数字')
  const [whole, fraction = ''] = text.replace(/^-/, '').split('.')
  if (fraction.length > places) throw new Error('小数位数过多')
  const amount = Number((text.startsWith('-') ? '-' : '') + whole + fraction.padEnd(places, '0'))
  if (!Number.isSafeInteger(amount)) throw new Error('数值超出范围')
  return amount
}

function editFeeRate() {
  const rate = history.value?.holding.trade_fee_rate_ppm
  issue.value = ''
  feeRateInput.value = rate == null ? '' : formatTradeRate(rate)
  feeRateNotice.value = ''
  feeRateEditing.value = true
}

async function saveFeeRate() {
  const holding = history.value?.holding
  if (!holding || busy.value || historyBusy.value) return
  issue.value = ''
  busy.value = true
  try {
    const saved = await api.setHoldingTradeFee(holding.id, parseTradeRate(feeRateInput.value))
    holding.trade_fee_rate_ppm = saved.rate_ppm
    feeRateEditing.value = false
    feeRateNotice.value = '交易费率已保存'
  } catch (error) {
    issue.value = error instanceof Error ? error.message : '交易费率保存失败'
  } finally {
    busy.value = false
  }
}

const chargesFee = computed(() => ['open', 'buy', 'sell'].includes(form.action))
const tradeFee = computed(() => {
  if (receipt.value?.action === form.action) return "截图手续费 ¥" + receipt.value.fee
  let rate = replacement.value ? replacementRate.value : history.value?.holding.trade_fee_rate_ppm
  if (openingWealth.value) {
    if (!openingFeeRate.value.trim()) return '留空时沿用持仓费率。新标的默认 0.03%，最低 ¥5.00。'
    try { rate = parseTradeRate(openingFeeRate.value) } catch { return '输入 0 至 100，最多四位小数。' }
  }
  let amount = 0
  try { amount = scaled(form.amount, 2) } catch { /* Show the rate while the amount is incomplete. */ }
  return investmentFeeCaption(form.action, rate, amount)
})

async function save() {
  if (feeRateEditing.value) {
    await saveFeeRate()
    return
  }
  if (busy.value || navBusy.value || receiptBusy.value || (!importedEdit.value && !props.canWrite)) return
  issue.value = ''
  busy.value = true
  try {
    if (importedEdit.value) {
      const holding = encodeURIComponent(form.holding)
      const id = encodeURIComponent(importedEdit.value.id)
      await request('/investment-holdings/' + holding + '/imported-operations/' + id, {
        method: 'PATCH', body: JSON.stringify({
          occurred_on: form.date, amount_minor: scaled(form.amount, 2), note: importedNote.value,
          trade_quantity_micros: importedTrade.value && form.quantity ? scaled(form.quantity, 6) : undefined,
        }),
      })
      await loadHistory(historyPage.value)
      await returnToHistory()
      return
    }
    if (openingWealth.value && !navReady.value) throw new Error('请选择机构并填写有效的产品代码')
    if (openingWealth.value && !nav.value && !navIssue.value) {
      const account = form.account
      const code = form.symbol
      const provider = institution.value
      await testNAV()
      if (account !== form.account || code !== form.symbol || provider !== institution.value) return
    }
    await request('/investment-operations', { method: 'POST', body: JSON.stringify({
      id: form.id, replaces_id: replacement.value, dividend_reminder: dividendReminder.value, account_id: form.account, holding_id: form.holding,
      action: form.action, symbol: form.symbol, name: form.name, occurred_on: form.date,
      amount_minor: needsAmount.value ? scaled(form.amount, 2) : 0,
      quantity_micros: needsQuantity.value ? scaled(form.quantity, 6) : 0,
      break_even_micros: needsAmount.value ? 0 : scaled(form.breakEven, 6),
      valuation_price_micros: isReconciliation.value ? scaled(tradePrice.value, 6) : openingWealth.value ? nav.value?.price_micros : undefined,
      trade_fee_rate_ppm: openingWealth.value ? parseTradeRate(openingFeeRate.value) : undefined,
      cash_account_id: needsAmount.value ? form.cash : '',
      actual_fee_minor: receipt.value?.action === 'sell' && form.action === 'sell' ? scaled(receipt.value.fee, 2) : undefined,
    }) })
    if (replacement.value) {
      await loadHistory(historyPage.value)
      await returnToHistory()
    } else {
      editor.value?.close()
    }
    emit('saved')
  } catch (error) {
    issue.value = error instanceof Error ? error.message : '保存失败'
  } finally {
    busy.value = false
  }
}

defineExpose({ edit, recordDividend })
</script>

<template>
  <dialog ref="editor" :aria-labelledby="titleId" class="investment-editor" @cancel="cancelEdit($event)" @close="resetHistory">
    <form @submit.prevent="save">
      <header class="sheet-header"><h2 :id="titleId" ref="editorHeading" tabindex="-1" class="sheet-title">{{ feeRateEditing ? '设置交易费率' : editingOperation ? '修改交易记录' : form.holding ? (canWrite ? `编辑 ${form.name}` : form.name) : '建仓' }}</h2></header>
      <div class="investment-fields">
      <template v-if="importedEdit">
        <label class="field-label">日期<input v-model="form.date" type="date" required></label>
        <label class="field-label">金额（元）<input v-model="form.amount" inputmode="decimal" required></label>
        <label v-if="importedTrade" class="field-label">成交数量<input v-model="form.quantity" inputmode="decimal"></label>
        <label class="field-label">备注<textarea v-model="importedNote" maxlength="2000" rows="3"></textarea></label>
        <p class="form-hint">修改适用于小家的交易历史。</p>
      </template>
      <template v-else-if="feeRateEditing">
        <label class="field-label">交易费率（%）<input v-model="feeRateInput" inputmode="decimal" :disabled="busy" @keydown.enter.prevent="saveFeeRate"></label>
        <p class="form-hint">填写 0 可免手续费。留空恢复默认规则。新费率用于后续交易。</p>
      </template>
      <template v-else-if="canWrite">
      <div v-if="editingHolding && !dividendReminder && !replacement" class="investment-shortcuts">
        <button type="button" class="btn-quiet" @click="selectAction('break_even')">修改保本价</button>
        <button type="button" class="btn-quiet" @click="selectAction('dividend')">添加分红</button>
        <button type="button" class="btn-quiet" @click="selectAction('buy')">添加交易</button>
        <button v-if="history" type="button" class="btn-quiet" data-repeat-click :disabled="busy || historyBusy" @click="editFeeRate">设置交易费率</button>
      </div>
      <label v-if="editingHolding && !replacement" class="field-label">上传交易截图（理财赎回、基金分红）
        <input type="file" accept="image/jpeg,image/png" :disabled="busy || receiptBusy" @change="readReceipt">
      </label>
      <p v-if="receiptBusy" class="form-hint" role="status">正在识别截图…</p>
      <p v-if="receipt" class="form-hint" role="status">请核对日期、份额与金额后保存。截图实收 ¥{{ receipt.amount }}，手续费 ¥{{ receipt.fee }}。</p>
      <p v-if="feeRateNotice" class="form-hint" role="status">{{ feeRateNotice }}</p>
      <label class="field-label" v-if="chooseAccount">投资账户<select v-model="form.account" required @change="form.cash = ''">
        <option value="" disabled>请选择投资账户</option>
        <option v-for="account in accounts" :key="account.id" :value="account.id">{{ account.name }}</option>
      </select></label>
      <template v-if="!form.holding">
        <label v-if="openingWealth" class="field-label">机构<select v-model="institution" required>
          <option value="" disabled>请选择机构</option>
          <option value="fund">公募基金</option>
          <option value="cmb">招商银行／招银理财</option>
          <option value="bocomm">交通银行／交银理财</option>
          <option value="other">其他机构（招商银行理财平台代销）</option>
        </select></label>
        <label class="field-label">代码<input v-model="form.symbol" maxlength="64" required @input="queueSuggest(true)"></label>
        <label class="field-label">名称<input v-model="form.name" maxlength="191" required @input="queueSuggest(false)"></label>
        <ul v-if="suggestBusy || suggestions.length" class="investment-suggest" aria-label="证券与理财搜索建议">
          <li v-if="suggestBusy && !suggestions.length" class="investment-suggest-empty">正在搜索…</li>
          <li v-for="row in suggestions" :key="row.code">
            <button type="button" @click="pickSuggestion(row)">
              <strong>{{ row.name }}</strong><span>{{ row.code }}</span>
            </button>
          </li>
        </ul>
        <template v-if="openingWealth">
          <button type="button" class="btn-quiet" data-repeat-click :disabled="!navReady || navBusy || busy" @click="testNAV">
            {{ navBusy ? '正在查询净值…' : '测试净值查询' }}
          </button>
          <p v-if="nav" class="form-hint" role="status">最新净值 ¥{{ nav.price_micros / 1000000 }} · {{ nav.date }} · {{ nav.source }}</p>
          <p v-else-if="navIssue" class="inline-error" role="status">{{ navIssue }}。仍可按成交价建仓。</p>
        </template>
      </template>
      <label class="field-label" v-else>操作<select v-model="form.action" :disabled="dividendReminder || !!replacement" @change="selectAction(form.action)">
        <option v-if="replacement && form.action === 'open'" value="open">建仓</option>
        <template v-for="(label, action) in actions" :key="action">
          <option v-if="action !== 'reconcile' || kind === 'wealth'" :value="action">{{ label }}</option>
        </template>
      </select></label>
      <label class="field-label">日期<input v-model="form.date" type="date" required></label>
      <label v-if="isReconciliation" class="field-label">最新净值（元）<input v-model="tradePrice" inputmode="decimal" required></label>
      <label class="field-label" v-else-if="replacement && needsQuantity">成交价（元）<input v-model="tradePrice" inputmode="decimal" @input="updateTradeAmount"></label>
      <label class="field-label" v-if="needsQuantity">份额<input v-model="form.quantity" inputmode="decimal" required @input="replacement && !isReconciliation && tradePrice && updateTradeAmount()"></label>
      <label class="field-label" v-if="needsAmount">{{ isReconciliation ? '总持仓成本（元）' : chargesFee ? '成交金额（元，不含手续费）' : '实收或实付金额（元）' }}<input v-model="form.amount" inputmode="decimal" required></label>
      <label class="field-label" v-else>保本价（元）<input v-model="form.breakEven" inputmode="decimal" required></label>
      <label v-if="openingWealth" class="field-label">交易费率（%）<input v-model="openingFeeRate" inputmode="decimal" placeholder="可选，填写 0 免手续费"></label>
      <p v-if="isReconciliation" class="form-hint">按对账结果更新持仓估值，不产生资金流水。</p>
      <p v-else-if="tradeFee" class="form-hint">{{ tradeFee }}</p>
      <label class="field-label" v-if="needsAmount && !isReconciliation && kind === 'wealth'">家庭账本<select v-model="form.cash" :required="!!receipt">
        <option value="">{{ receipt ? '请选择实际到账账户' : '不联动' }}</option>
        <option v-for="cash in cashAccounts" :key="cash.id" :value="cash.id">{{ cash.name }}</option>
      </select></label>
      <p v-if="needsAmount && kind === 'security'">以证券账户现金结算。</p>
      </template>
      <p v-if="issue" class="inline-error" role="alert">{{ issue }}</p>
      <div class="investment-actions">
      <button type="button" class="btn-quiet" data-repeat-click :disabled="busy" @click="cancelEdit()">{{ canWrite || importedEdit ? '取消' : '关闭' }}</button>
      <button v-if="feeRateEditing" type="button" class="btn-primary" data-repeat-click :disabled="busy" @click="saveFeeRate">{{ busy ? '保存中' : '保存费率' }}</button>
      <button v-else-if="canWrite || importedEdit" type="submit" class="btn-primary" :disabled="busy || navBusy || receiptBusy">{{ busy ? '保存中' : '保存' }}</button>
      </div>
      <section v-if="editingHolding" v-show="!editingOperation && !feeRateEditing" class="editor-history" aria-label="交易记录">
        <h3>交易记录</h3>
        <p v-if="historyBusy" role="status">正在加载交易记录…</p>
        <p v-if="historyIssue" class="inline-error" role="alert">{{ historyIssue }}</p>
        <button v-if="historyIssue && !history" type="button" class="btn-quiet" :disabled="busy || historyBusy" @click="loadHistory(historyPage)">重试</button>
        <p v-if="history && !history.items.length">暂无交易记录</p>
        <table v-if="history?.items.length" class="operation-history" aria-label="交易记录表">
          <thead><tr><th scope="col">时间</th><th scope="col">交易类型</th><th scope="col" class="history-amount">金额</th><th scope="col">操作</th></tr></thead>
          <tbody>
            <tr v-for="item in history.items" :key="item.source + ':' + item.id">
              <td><time :datetime="item.occurred_on">{{ item.occurred_on }}</time></td>
              <td>{{ historyAction(item) }}</td>
              <td class="history-amount">{{ item.action === 'break_even' ? '—' : formatMinor(item.cash_minor) }}</td>
              <td>
                <div v-if="item.editable || item.deletable" class="history-row-actions">
                  <button v-if="item.editable" type="button" class="btn-quiet" :disabled="busy || historyBusy" data-repeat-click @click="modifyOperation(item, $event)">修改</button>
                  <button v-if="item.deletable" type="button" class="btn-quiet" :disabled="busy || historyBusy || !!replacement || (!!importedEdit && item.source !== 'pfm')" @click="removeOperation(item)">
                    {{ confirmDelete === item.id ? '确认删除' : '删除' }}
                  </button>
                </div>
              </td>
            </tr>
          </tbody>
        </table>
        <PageControls v-if="history" :page="historyPage" :size="historySize" :pages="history.total_pages" :more="history.has_more" :busy="busy || historyBusy" @change="(page, size) => loadHistory(page, false, size)" />
      </section>
      </div>
    </form>
  </dialog>
</template>

<style scoped>
.investment-editor { width: min(360px, calc(100% - 24px)); border: 1px solid var(--border); border-radius: 18px; background: var(--card); color: var(--ink); padding: 0; }
.investment-fields { display: grid; gap: 12px; padding: 16px; }
.investment-actions { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.investment-shortcuts { display: flex; flex-wrap: wrap; gap: 6px; }
.editor-history { border-top: 1px solid var(--border); padding-top: 12px; }
.editor-history h3 { font-size: 15px; margin: 0; }
.history-pages { display: flex; align-items: center; justify-content: space-between; }
.operation-history { width: 100%; border-collapse: collapse; font-size: 13px; margin-block: 6px; }
.operation-history th, .operation-history td { text-align: left; padding: 5px 4px; border-bottom: 1px solid var(--border); }
.operation-history .history-amount { text-align: right; white-space: nowrap; font-variant-numeric: tabular-nums; }
.operation-history time { white-space: nowrap; font-variant-numeric: tabular-nums; }
.history-row-actions { display: flex; flex-wrap: wrap; gap: 4px; }
.history-row-actions button { padding-inline: 8px; font-size: inherit; }
.history-readonly { color: var(--muted); }
.investment-editor label { display: grid; gap: 6px; }
.investment-editor input, .investment-editor textarea, .investment-editor select, .investment-editor button { min-height: var(--touch-min); }
.investment-suggest { list-style: none; margin: -6px 0 0; padding: 0; display: grid; border: 1px solid var(--border); border-radius: 12px; overflow: hidden; }
.investment-suggest li + li { border-top: 1px solid var(--border); }
.investment-suggest button { display: flex; align-items: center; justify-content: space-between; gap: 10px; width: 100%; padding: 8px 12px; border: 0; background: var(--card); color: var(--text); font-size: 14px; text-align: start; }
.investment-suggest button strong { font-weight: 650; overflow-wrap: anywhere; }
.investment-suggest button span { flex: none; color: var(--muted); font-variant-numeric: tabular-nums; }
.investment-suggest-empty { padding: 8px 12px; color: var(--muted); font-size: 13px; }
@media (max-width: 700px) {
  .investment-suggest button { font-size: 15px; }
  .investment-suggest-empty { font-size: 14px; }
}
</style>
