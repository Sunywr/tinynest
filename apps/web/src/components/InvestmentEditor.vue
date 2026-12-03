<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, useId } from 'vue'
import { formatMinor } from '../services/format'
import { idempotencyKey, request, type Account, type DividendReminder, type InvestmentHolding, type InvestmentOverview } from '../services/api'
import { suggestSecurities, type SecuritySuggestion } from '../services/stockMarket'

const props = defineProps<{ cashAccounts: Account[]; accounts?: InvestmentOverview['accounts'] }>()
const emit = defineEmits<{ saved: [] }>()
const titleId = useId()
const editor = ref<HTMLDialogElement>()
const busy = ref(false)
const issue = ref('')
const editingHolding = ref<InvestmentHolding>()
function selectAction(action: string) {
  form.action = action
  form.cash = ''
  form.amount = ''
  form.quantity = ''
}
const form = reactive({ account: '', holding: '', kind: '', action: 'open', id: '', symbol: '', name: '', quantity: '', amount: '', breakEven: '', cash: '', date: '' })
const actions: Record<string, string> = { break_even: '修改保本价', buy: '加仓', sell: '减仓', close: '清仓', dividend: '分红', dividend_tax: '分红差别税' }
const needsQuantity = computed(() => ['open', 'buy', 'sell'].includes(form.action))
const chooseAccount = ref(false)
const dividendReminder = ref(false)
const kind = computed(() => chooseAccount.value ? props.accounts?.find(account => account.id === form.account)?.kind : form.kind)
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

onBeforeUnmount(clearSuggestions)

function edit(account?: InvestmentOverview['accounts'][number], holding?: InvestmentHolding) {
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
}

function recordDividend(reminder: DividendReminder) {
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

function scaled(text: string, places: number): number {
  if (!/^-?\d+(\.\d+)?$/.test(text)) throw new Error('请输入有效数字')
  const [whole, fraction = ''] = text.replace(/^-/, '').split('.')
  if (fraction.length > places) throw new Error('小数位数过多')
  const amount = Number((text.startsWith('-') ? '-' : '') + whole + fraction.padEnd(places, '0'))
  if (!Number.isSafeInteger(amount)) throw new Error('数值超出范围')
  return amount
}

const chargesFee = computed(() => ['open', 'buy', 'sell'].includes(form.action))
const tradeFee = computed(() => {
  try {
    const amount = scaled(form.amount, 2)
    if (amount <= 0) return null
    const cents = Math.max(500, Math.floor(amount / 10000) * 3 + Math.floor((amount % 10000 * 3 + 5000) / 10000))
    return (cents / 100).toFixed(2)
  } catch {
    return null
  }
})

async function save() {
  if (busy.value) return
  issue.value = ''
  busy.value = true
  try {
    await request('/investment-operations', { method: 'POST', body: JSON.stringify({
      id: form.id, dividend_reminder: dividendReminder.value, account_id: form.account, holding_id: form.holding,
      action: form.action, symbol: form.symbol, name: form.name, occurred_on: form.date,
      amount_minor: needsAmount.value ? scaled(form.amount, 2) : 0,
      quantity_micros: needsQuantity.value ? scaled(form.quantity, 6) : 0,
      break_even_micros: needsAmount.value ? 0 : scaled(form.breakEven, 6),
      cash_account_id: needsAmount.value ? form.cash : '',
    }) })
    editor.value?.close()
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
  <dialog ref="editor" :aria-labelledby="titleId" class="investment-editor" @cancel="busy && $event.preventDefault()">
    <form @submit.prevent="save">
      <header class="sheet-header"><h2 :id="titleId" class="sheet-title">{{ form.holding ? `编辑 ${form.name}` : '建仓' }}</h2></header>
      <div class="investment-fields">
      <div v-if="editingHolding && !dividendReminder" class="investment-shortcuts">
        <button type="button" class="btn-quiet" @click="selectAction('break_even')">修改保本价</button>
        <button type="button" class="btn-quiet" @click="selectAction('dividend')">添加分红</button>
        <button type="button" class="btn-quiet" @click="selectAction('buy')">添加交易</button>
      </div>
      <label class="field-label" v-if="chooseAccount">投资账户<select v-model="form.account" required @change="form.cash = ''">
        <option value="" disabled>请选择投资账户</option>
        <option v-for="account in accounts" :key="account.id" :value="account.id">{{ account.name }}</option>
      </select></label>
      <template v-if="!form.holding">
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
      </template>
      <label class="field-label" v-else>操作<select v-model="form.action" :disabled="dividendReminder" @change="form.cash = ''; form.amount = ''; form.quantity = ''">
        <option v-for="(label, action) in actions" :key="action" :value="action">{{ label }}</option>
      </select></label>
      <label class="field-label">日期<input v-model="form.date" type="date" required></label>
      <label class="field-label" v-if="needsQuantity">份额<input v-model="form.quantity" inputmode="decimal" required></label>
      <label class="field-label" v-if="needsAmount">{{ chargesFee ? '成交金额（元，不含手续费）' : '实收或实付金额（元）' }}<input v-model="form.amount" inputmode="decimal" required></label>
      <label class="field-label" v-else>保本价（元）<input v-model="form.breakEven" inputmode="decimal" required></label>
      <p v-if="chargesFee" class="form-hint">交易手续费按万分之三计算，最低 ¥5.00。<span v-if="tradeFee">本笔 ¥{{ tradeFee }}</span></p>
      <label class="field-label" v-if="needsAmount && kind === 'wealth'">家庭账本<select v-model="form.cash">
        <option value="">不联动</option>
        <option v-for="cash in cashAccounts" :key="cash.id" :value="cash.id">{{ cash.name }}</option>
      </select></label>
      <p v-if="needsAmount && kind === 'security'">以证券账户现金结算。</p>
      <details v-if="editingHolding?.recent_operations?.length">
        <summary>最近记录（最多 12 笔）</summary>
        <ul class="operation-history">
          <li v-for="item in editingHolding.recent_operations" :key="item.id">
            <span>{{ item.on }} · {{ actions[item.action] || '建仓' }}</span>
            <strong v-if="item.cash_minor">{{ formatMinor(item.cash_minor) }}</strong>
          </li>
        </ul>
      </details>
      <p v-if="issue" class="inline-error" role="alert">{{ issue }}</p>
      <div class="investment-actions">
      <button type="button" class="btn-quiet" data-repeat-click :disabled="busy" @click="editor?.close()">取消</button>
      <button type="submit" class="btn-primary" :disabled="busy">{{ busy ? '保存中' : '保存' }}</button>
      </div>
      </div>
    </form>
  </dialog>
</template>

<style scoped>
.investment-editor { width: min(360px, calc(100% - 24px)); border: 1px solid var(--border); border-radius: 18px; background: var(--card); color: var(--ink); padding: 0; }
.investment-fields { display: grid; gap: 12px; padding: 16px; }
.investment-actions { display: grid; grid-template-columns: 1fr 1fr; gap: 8px; }
.investment-shortcuts { display: flex; flex-wrap: wrap; gap: 6px; }
.operation-history { list-style: none; padding: 0; }
.operation-history li { display: flex; justify-content: space-between; gap: 8px; padding: 5px 0; }
.investment-editor label { display: grid; gap: 6px; }
.investment-editor input, .investment-editor select, .investment-editor button { min-height: var(--touch-min); }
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
