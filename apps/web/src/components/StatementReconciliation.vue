<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { Check, X } from 'lucide-vue-next'
import EntrySheet from './EntrySheet.vue'
import { api, type Account, type CardStatement, type CreditDebtCard, type Transaction } from '../services/api'
import { formatMinor, parseMinor } from '../services/format'

const props = defineProps<{
  account: Account; card?: CreditDebtCard; statements: CardStatement[]; today: string;
  scope: string; canWrite: boolean; statementsFailed: boolean
}>()
const emit = defineEmits<{ close: []; saved: [] }>()
const panel = ref<HTMLDialogElement>()
const statementId = ref(props.statements.find(item => item.currency === 'CNY')?.id ?? '')
const selected = computed(() => props.statements.find(item => item.id === statementId.value))
const draftStart = ref('')
const draftEnd = ref('')
const draftAmount = ref('')
const activePeriod = ref<{ start: string; end: string; amount: number | null }>()
const results = ref<Transaction[]>([])
const loading = ref(false)
const error = ref('')
const saveError = ref('')
const editor = ref<{ transaction: Transaction | null }>()
let request = 0

const storageKey = `tinynest:statement-reconciliation:${props.scope}:${props.account.id}`
type Progress = { manualAmounts: Record<string, number>; checked: Record<string, string[]> }
function loadProgress(): Progress {
  try { return JSON.parse(localStorage.getItem(storageKey) ?? 'null') ?? { manualAmounts: {}, checked: {} } }
  catch { return { manualAmounts: {}, checked: {} } }
}
const progress = ref(loadProgress())
const periodKey = (start: string, end: string) => `${start}/${end}`
const activeKey = computed(() => activePeriod.value ? periodKey(activePeriod.value.start, activePeriod.value.end) : '')
const checked = computed(() => new Set(progress.value.checked[activeKey.value] ?? []))
const total = computed(() => results.value.reduce((sum, row) => sum + row.amount_minor, 0))
const matched = computed(() => results.value.filter(row => checked.value.has(row.id)).length)
const difference = computed(() => activePeriod.value?.amount == null ? null : activePeriod.value.amount - total.value)
const aligned = computed(() => difference.value === 0 && matched.value === results.value.length)
const supportsEditing = computed(() => props.canWrite && props.account.status === 'active')
const validPeriod = computed(() => Boolean(draftStart.value && draftEnd.value && draftStart.value <= draftEnd.value &&
  draftEnd.value <= props.today && (!draftAmount.value.trim() || (parseMinor(draftAmount.value) ?? -1) >= 0)))

function store(next: Progress) {
  progress.value = next
  try {
    localStorage.setItem(storageKey, JSON.stringify(next))
    saveError.value = ''
  } catch {
    saveError.value = '浏览器无法保存核对记录，当前窗口仍可继续核对。'
  }
}

function chooseStatement() {
  const bill = selected.value
  draftEnd.value = bill?.period_end_on ?? props.card?.next_due_period_end_on ?? props.today
  if (draftEnd.value > props.today) draftEnd.value = props.today
  draftStart.value = bill?.period_start_on ?? (bill ? '' : props.card?.next_due_period_start_on ?? draftEnd.value.slice(0, 7) + '-01')
  if (draftStart.value > draftEnd.value) draftStart.value = draftEnd.value.slice(0, 7) + '-01'
  const amount = bill?.amount_due_minor ?? progress.value.manualAmounts[periodKey(draftStart.value, draftEnd.value)]
  draftAmount.value = amount == null ? '' : (amount / 100).toFixed(2)
  activePeriod.value = undefined
  results.value = []
  error.value = ''
  request++
  loading.value = false
  if (validPeriod.value) void applyPeriod()
}

function restoreManualAmount() {
  if (selected.value) return
  const amount = progress.value.manualAmounts[periodKey(draftStart.value, draftEnd.value)]
  draftAmount.value = amount == null ? '' : (amount / 100).toFixed(2)
}

async function applyPeriod() {
  if (!validPeriod.value) return
  const amount = selected.value?.amount_due_minor ?? (draftAmount.value.trim() ? parseMinor(draftAmount.value) : null)
  if (!selected.value && amount !== null) {
    const key = periodKey(draftStart.value, draftEnd.value)
    if (progress.value.manualAmounts[key] !== amount) {
      store({ ...progress.value, manualAmounts: { ...progress.value.manualAmounts, [key]: amount } })
    }
  }
  activePeriod.value = { start: draftStart.value, end: draftEnd.value, amount }
  await loadRows()
}

async function loadRows() {
  const period = activePeriod.value
  if (!period) return
  const sequence = ++request
  loading.value = true
  error.value = ''
  results.value = []
  const placeholders = new Set(props.statements.map(item => item.placeholder_transaction_id))
  try {
    let cursor: string | undefined
    const rows: Transaction[] = []
    do {
      const page = await api.transactions({
        account_id: props.account.id, type: 'expense', from: period.start, to: period.end, cursor, limit: 200,
      })
      if (sequence !== request) return
      rows.push(...page.items.filter(row => row.status === 'posted' && row.category_name !== '待补明细' && !placeholders.has(row.id)))
      cursor = page.next_cursor ?? undefined
    } while (cursor)
    results.value = rows
  } catch (e) {
    if (sequence === request) error.value = e instanceof Error ? e.message : '无法加载账期流水'
  } finally {
    if (sequence === request) loading.value = false
  }
}

function toggle(row: Transaction) {
  const next = new Set(checked.value)
  if (next.has(row.id)) next.delete(row.id)
  else next.add(row.id)
  store({ ...progress.value, checked: { ...progress.value.checked, [activeKey.value]: [...next] } })
}
function saved() {
  editor.value = undefined
  void loadRows()
  emit('saved')
}
watch(statementId, chooseStatement)
onMounted(() => {
  panel.value?.showModal()
  chooseStatement()
})
</script>

<template>
  <dialog ref="panel" class="reconcile-dialog" aria-labelledby="reconcile-title"
    @close="emit('close')" @cancel="editor && $event.preventDefault()">
    <div class="reconcile-content" :inert="!!editor">
      <header>
        <div><h2 id="reconcile-title">信用卡账单对账</h2><p>{{ account.name }}</p></div>
        <button type="button" class="icon-btn" aria-label="关闭账单对账" @click="panel?.close()"><X :size="20" /></button>
      </header>
      <form class="period-fields" @submit.prevent="applyPeriod">
        <label class="field-label statement-field">选择银行账单
          <select v-model="statementId">
            <option value="">手动填写账期</option>
            <option v-for="bill in statements.filter(item => item.currency === 'CNY')" :key="bill.id" :value="bill.id">
              {{ bill.period_end_on }} 出账 · {{ formatMinor(bill.amount_due_minor) }}
            </option>
          </select>
        </label>
        <label class="field-label">账期开始
          <input v-model="draftStart" type="date" :max="draftEnd || today" :disabled="!!selected?.period_start_on" @change="restoreManualAmount" />
        </label>
        <label class="field-label">账期结束
          <input v-model="draftEnd" type="date" :min="draftStart" :max="today" :disabled="!!selected" @change="restoreManualAmount" />
        </label>
        <label class="field-label">银行账单金额（元）
          <input v-model="draftAmount" inputmode="decimal" :disabled="!!selected" placeholder="选填，用于计算差额" />
        </label>
        <button class="btn-primary" type="submit" :disabled="!validPeriod">查看账期</button>
      </form>
      <p v-if="statementsFailed" class="info-line">银行账单暂不可用，可手动填写账期和金额。</p>
      <p v-if="saveError" role="status" class="info-line">{{ saveError }}</p>
      <p v-if="error" class="inline-error" role="alert">
        {{ error }} <button type="button" class="btn-quiet" @click="loadRows">重试</button>
      </p>
      <p v-else-if="loading" role="status">正在读取账期流水…</p>
      <section v-else-if="activePeriod" aria-label="账期核对结果">
        <p class="period-caption">{{ activePeriod.start }} 至 {{ activePeriod.end }}</p>
        <dl class="reconcile-totals">
          <div><dt>银行账单</dt><dd>{{ formatMinor(activePeriod.amount) }}</dd></div>
          <div><dt>账本消费合计</dt><dd>{{ formatMinor(total) }}</dd></div>
          <div><dt>差额</dt><dd>{{ formatMinor(difference) }}</dd></div>
        </dl>
        <p class="info-line">点流水行标记或取消核对。合计只含本期有效消费，银行应还若含上期欠款、退款或费用，请先核对银行明细。</p>
        <div class="reconcile-toolbar">
          <p role="status">{{ aligned ? '账单已对齐' : `已核对 ${matched} / ${results.length} 笔` }}</p>
          <button v-if="supportsEditing" type="button" class="btn-primary" @click="editor = { transaction: null }">补记流水</button>
        </div>
        <ul v-if="results.length" class="reconcile-list">
          <li v-for="row in results" :key="row.id">
            <button type="button" class="ledger-row" :aria-pressed="checked.has(row.id)" @click="toggle(row)">
              <span class="check" aria-hidden="true"><Check v-if="checked.has(row.id)" :size="16" /></span>
              <span><strong>{{ row.note || row.category_name || '信用卡消费' }}</strong>
                <small>{{ row.occurred_on }} · {{ row.category_name || '未分类' }}</small></span>
              <strong>{{ formatMinor(row.amount_minor) }}</strong>
            </button>
            <button v-if="supportsEditing" type="button" class="btn-quiet" @click="editor = { transaction: row }">更正</button>
          </li>
        </ul>
        <p v-else>该账期暂无消费流水。</p>
      </section>
    </div>
    <EntrySheet v-if="editor" :transaction="editor.transaction" preset-type="expense"
      :preset-account-id="account.id" :preset-date="activePeriod?.end" @close="editor = undefined" @saved="saved" />
  </dialog>
</template>

<style scoped>
.reconcile-dialog { width: min(760px, calc(100vw - 24px)); max-height: 90dvh; border: 1px solid var(--border); border-radius: 20px; padding: 0; color: var(--ink); background: var(--card); }
.reconcile-dialog::backdrop { background: rgb(40 29 20 / 32%); }
.reconcile-content { padding: 16px; }
header, .reconcile-toolbar { display: flex; justify-content: space-between; align-items: center; gap: 10px; }
h2, header p { margin: 0 0 4px; }
.period-fields { display: flex; flex-wrap: wrap; align-items: end; gap: 10px; margin-block: 14px; }
.period-fields > label { flex: 1 1 135px; min-width: 0; }
.period-fields .statement-field { flex-basis: 100%; }
.field-label select { width: 100%; }
.period-caption { color: var(--muted); }
.reconcile-totals { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; }
.reconcile-totals div { padding: 8px; border: 1px solid var(--border); border-radius: 10px; }
dt { color: var(--muted); font-size: 12px; }
dd { margin: 4px 0 0; font-weight: 700; overflow-wrap: anywhere; }
.reconcile-list { list-style: none; margin: 0; padding: 0; }
.reconcile-list li { display: flex; gap: 6px; align-items: center; border-top: 1px solid var(--border); }
.ledger-row { flex: 1; min-width: 0; display: grid; grid-template-columns: auto minmax(0, 1fr) auto; align-items: center; gap: 8px; text-align: start; padding: 8px 2px; min-height: 44px; border: 0; color: inherit; background: transparent; cursor: pointer; }
.ledger-row > span { overflow-wrap: anywhere; }
.ledger-row small { display: block; color: var(--muted); }
.check { display: grid; place-items: center; width: 22px; height: 22px; border: 1px solid var(--border); border-radius: 6px; }
.ledger-row[aria-pressed="true"] .check { color: var(--primary-deep); background: var(--bg); }
@media (max-width: 540px) {
  .reconcile-dialog { width: 100vw; max-width: none; height: 100dvh; max-height: none; margin: 0; border-radius: 0; }
  .reconcile-content { padding: max(14px, env(safe-area-inset-top)) 14px max(14px, env(safe-area-inset-bottom)); }
}
</style>
