<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { Check, X } from 'lucide-vue-next'
import EntrySheet from './EntrySheet.vue'
import { api, type Account, type CardStatement, type Transaction } from '../services/api'
import { formatMinor, monthKey, monthRange, shiftMonth } from '../services/format'

const props = defineProps<{
  account: Account; statements: CardStatement[]; today: string;
  scope: string; canWrite: boolean; statementsFailed: boolean
  initialPeriodEnd?: string
}>()
const emit = defineEmits<{ close: []; saved: [] }>()
const panel = ref<HTMLDialogElement>()
type Period = { start: string; end: string; amount: number | null }
const selectedEnd = ref(props.initialPeriodEnd ?? '')
const months = ref(12)
const activePeriod = ref<Period>()
const statementDay = computed(() => props.account.statement_day ?? 0)
const hasCycle = computed(() => statementDay.value >= 1 && statementDay.value <= 31)
const recentMonth = computed(() => monthKey(props.today))

function closeOn(month: string) {
  const day = Math.min(statementDay.value, Number(monthRange(month)[1].slice(-2)))
  return `${month}-${String(day).padStart(2, '0')}`
}
function startFor(end: string) {
  const previous = closeOn(shiftMonth(monthKey(end), -1))
  return new Date(Date.parse(previous) + 86_400_000).toISOString().slice(0, 10)
}

const periods = computed(() => {
  const statements = props.statements.filter(bill => bill.currency === 'CNY' && bill.period_end_on <= props.today)
  const knownMonths = new Set<string>()
  const result: Period[] = []
  for (const bill of statements) {
    const start = bill.period_start_on ?? (hasCycle.value ? startFor(bill.period_end_on) : '')
    if (!start || start > bill.period_end_on) continue
    knownMonths.add(monthKey(bill.period_end_on))
    result.push({ start, end: bill.period_end_on, amount: bill.amount_due_minor })
  }
  if (hasCycle.value) {
    const nextMonth = closeOn(recentMonth.value) < props.today ? shiftMonth(recentMonth.value, 1) : recentMonth.value
    for (let offset = 0; offset < months.value; offset++) {
      const month = shiftMonth(nextMonth, -offset)
      if (knownMonths.has(month)) continue
      const end = closeOn(month)
      result.push({ start: startFor(end), end, amount: null })
    }
  }
  return result.sort((a, b) => b.end.localeCompare(a.end))
})
const selected = computed(() => periods.value.find(period => period.end === selectedEnd.value))
const statement = computed(() => props.statements.find(bill => bill.period_end_on === selectedEnd.value))
const reversedPlaceholderId = ref<string>()
const placeholder = computed(() => statement.value?.placeholder_state === 'awaiting_detail' &&
  statement.value.placeholder_transaction_id !== reversedPlaceholderId.value
  ? statement.value.placeholder_transaction_id : null)
const results = ref<Transaction[]>([])
const loading = ref(false)
const error = ref('')
const saveError = ref('')
const editor = ref<{ transaction: Transaction | null }>()
let request = 0

const storageKey = `tinynest:statement-reconciliation:${props.scope}:${props.account.id}`
type Progress = { checked: Record<string, string[]> }
function loadProgress(): Progress {
  try { return { checked: JSON.parse(localStorage.getItem(storageKey) ?? 'null')?.checked ?? {} } }
  catch { return { checked: {} } }
}
const progress = ref(loadProgress())
const periodKey = (start: string, end: string) => `${start}/${end}`
const activeKey = computed(() => activePeriod.value ? periodKey(activePeriod.value.start, activePeriod.value.end) : '')
const checked = computed(() => new Set(progress.value.checked[activeKey.value] ?? []))
const total = computed(() => results.value.reduce(
  (sum, row) => sum + (row.type === 'income' ? -row.amount_minor : row.amount_minor), 0))
const matched = computed(() => results.value.filter(row => checked.value.has(row.id)).length)
const difference = computed(() => activePeriod.value?.amount == null ? null : activePeriod.value.amount - total.value)
const aligned = computed(() => difference.value === 0 && !placeholder.value &&
  !statement.value?.review_reason && matched.value === results.value.length)
const lookupEnd = computed(() => activePeriod.value && (activePeriod.value.end > props.today ? props.today : activePeriod.value.end))
const supportsEditing = computed(() => props.canWrite && props.account.status === 'active')
const confirmReversal = ref(false)
const reversing = ref(false)
const reverseError = ref('')
const pendingDeleteId = ref<string>()
const deleting = ref(false)
const deleteError = ref('')
const notice = ref('')
watch(selectedEnd, () => {
  confirmReversal.value = false
  reverseError.value = ''
  pendingDeleteId.value = undefined
  deleteError.value = ''
  notice.value = ''
})

async function reversePlaceholder() {
  if (!placeholder.value || !supportsEditing.value || reversing.value) return
  const id = placeholder.value
  reversing.value = true
  reverseError.value = ''
  try {
    await api.deleteTransaction(id)
    reversedPlaceholderId.value = id
    confirmReversal.value = false
    emit('saved')
  } catch (e) {
    reverseError.value = e instanceof Error ? e.message : '占位冲正失败'
  } finally {
    reversing.value = false
  }
}
function store(next: Progress) {
  progress.value = next
  try {
    localStorage.setItem(storageKey, JSON.stringify(next))
    saveError.value = ''
  } catch {
    saveError.value = '浏览器无法保存核对记录，当前窗口仍可继续核对。'
  }
}

async function loadRows() {
  const period = activePeriod.value
  const end = lookupEnd.value
  if (!period || !end) return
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
        account_id: props.account.id, from: period.start, to: end, cursor, limit: 200,
      })
      if (sequence !== request) return
      rows.push(...page.items.filter(row => row.status === 'posted' &&
        (row.type === 'expense' || row.type === 'income') &&
        row.category_name !== '待补明细' && !placeholders.has(row.id)))
      cursor = page.next_cursor ?? undefined
    } while (cursor)
    results.value = rows
  } catch (e) {
    if (sequence === request) error.value = e instanceof Error ? e.message : '无法加载账期流水'
  } finally {
    if (sequence === request) loading.value = false
  }
}

function askDelete(row: Transaction) {
  if (deleting.value) return
  pendingDeleteId.value = row.id
  deleteError.value = ''
  notice.value = ''
}
function cancelDelete() {
  if (deleting.value) return
  pendingDeleteId.value = undefined
  deleteError.value = ''
}
async function confirmDelete(row: Transaction) {
  if (deleting.value || pendingDeleteId.value !== row.id) return
  deleting.value = true
  deleteError.value = ''
  try {
    await api.deleteTransaction(row.id)
    results.value = results.value.filter(item => item.id !== row.id)
    const current = progress.value.checked[activeKey.value] ?? []
    const remaining = current.filter(id => id !== row.id)
    if (remaining.length !== current.length) {
      store({ ...progress.value, checked: { ...progress.value.checked, [activeKey.value]: remaining } })
    }
    pendingDeleteId.value = undefined
    notice.value = '已删除，并生成冲正流水'
    emit('saved')
  } catch (e) {
    deleteError.value = e instanceof Error ? e.message : '删除流水失败，请重试'
  } finally {
    deleting.value = false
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
watch(periods, options => {
  if (!options.some(period => period.end === selectedEnd.value)) {
    selectedEnd.value = (options.find(period => period.end <= props.today) ?? options[0])?.end ?? ''
  }
}, { immediate: true })
watch(selected, period => {
  const previous = activePeriod.value
  activePeriod.value = period
  if (period && (!previous || previous.start !== period.start || previous.end !== period.end)) void loadRows()
}, { immediate: true })
onMounted(() => panel.value?.showModal())
</script>

<template>
  <dialog ref="panel" class="reconcile-dialog" aria-labelledby="reconcile-title"
    @close="emit('close')" @cancel="(editor || reversing || deleting) && $event.preventDefault()">
    <div class="reconcile-content" :inert="!!editor">
      <header>
        <div><h2 id="reconcile-title">信用卡账单对账</h2><p>{{ account.name }}</p></div>
        <button type="button" class="icon-btn" aria-label="关闭账单对账" :disabled="reversing || deleting" @click="panel?.close()"><X :size="20" /></button>
      </header>
      <div v-if="periods.length" class="period-fields">
        <label class="field-label">选择账期
          <select v-model="selectedEnd" :disabled="reversing || deleting">
            <option v-for="period in periods" :key="period.end" :value="period.end">
              {{ period.start }} 至 {{ period.end }}{{ period.end > today ? ' · 未出账' : '' }}
            </option>
          </select>
        </label>
        <button v-if="hasCycle" class="btn-quiet" type="button" :disabled="deleting" @click="months += 12">更早账期</button>
      </div>
      <p v-else class="info-line">请先设置信用卡账单日，或同步带完整账期的银行账单。</p>
      <p v-if="statementsFailed" class="info-line">银行账单暂不可用，账本消费仍可核对。</p>
      <p v-if="saveError" role="status" class="info-line">{{ saveError }}</p>
      <p v-if="notice" role="status" class="inline-notice">{{ notice }}</p>
      <p v-if="deleteError" role="alert" class="inline-error">{{ deleteError }}</p>
      <p v-if="error" class="inline-error" role="alert">
        {{ error }} <button type="button" class="btn-quiet" @click="loadRows">重试</button>
      </p>
      <p v-else-if="loading" role="status">正在读取账期流水…</p>
      <section v-else-if="activePeriod" aria-label="账期核对结果">
        <p v-if="activePeriod.end > today" class="period-caption">未出账 · 统计至 {{ today }}</p>
        <dl class="reconcile-totals">
          <div><dt>账本消费净额</dt><dd>{{ formatMinor(total) }}</dd></div>
          <div v-if="activePeriod.amount !== null"><dt>银行账单</dt><dd>{{ formatMinor(activePeriod.amount) }}</dd></div>
          <div v-if="difference !== null"><dt>差额</dt><dd>{{ formatMinor(difference) }}</dd></div>
        </dl>
        <p v-if="statement?.review_reason" role="status">{{ statement.review_reason }}</p>
        <p v-else-if="difference" role="status">金额有差异，请核对银行明细，再补记遗漏消费或更正已有流水。</p>
        <p v-else-if="difference === 0 && !aligned && !placeholder" role="status">银行应还与账本消费金额一致。</p>
        <div v-if="placeholder">
          <p>该账期有待补明细占位。请先冲正，再录入真实消费。</p>
          <button v-if="supportsEditing && !confirmReversal" type="button" class="btn-quiet" @click="confirmReversal = true">冲正占位</button>
          <div v-if="confirmReversal" class="reconcile-toolbar">
            <button type="button" class="btn-quiet" :disabled="reversing" @click="confirmReversal = false">取消</button>
            <button type="button" class="btn-primary" :disabled="reversing" @click="reversePlaceholder">确认冲正待补明细</button>
          </div>
          <p v-if="reverseError" role="alert">{{ reverseError }}</p>
        </div>
        <div class="reconcile-toolbar">
          <p role="status">{{ aligned ? '账单已对齐' : `已核对 ${matched} / ${results.length} 笔` }}</p>
          <button v-if="supportsEditing && !placeholder" type="button" class="btn-primary" :disabled="deleting" @click="editor = { transaction: null }">补记流水</button>
        </div>
        <ul v-if="results.length" class="reconcile-list">
          <li v-for="row in results" :key="row.id">
            <button type="button" class="ledger-row" :aria-pressed="checked.has(row.id)" :disabled="deleting" @click="toggle(row)">
              <span class="check" aria-hidden="true"><Check v-if="checked.has(row.id)" :size="16" /></span>
              <span><strong>{{ row.note || row.category_name || (row.type === 'income' ? '信用卡收入' : '信用卡消费') }}</strong>
                <small>{{ row.occurred_on }} · {{ row.type === 'income' ? '收入' : '支出' }} · {{ row.category_name || '未分类' }}</small></span>
              <strong :class="{ 'income-amount': row.type === 'income' }">{{ formatMinor(row.type === 'income' ? -row.amount_minor : row.amount_minor) }}</strong>
            </button>
            <template v-if="pendingDeleteId === row.id">
              <span class="delete-prompt">确认删除？将生成冲正分录</span>
              <button type="button" class="btn-quiet" :disabled="deleting" @click="cancelDelete">取消</button>
              <button type="button" class="btn-danger" :disabled="deleting" @click="confirmDelete(row)">
                {{ deleting ? '删除中…' : '确认删除' }}
              </button>
            </template>
            <template v-else-if="supportsEditing && !placeholder">
              <button v-if="row.type === 'expense'" type="button" class="btn-quiet" :disabled="deleting" @click="editor = { transaction: row }">更正</button>
              <button type="button" class="btn-quiet" :disabled="deleting" @click="askDelete(row)">删除</button>
            </template>
          </li>
        </ul>
        <p v-else>该账期暂无消费或收入流水。</p>
      </section>
    </div>
    <EntrySheet v-if="editor" :transaction="editor.transaction" preset-type="expense"
      :preset-account-id="account.id" :preset-date="lookupEnd" @close="editor = undefined" @saved="saved" />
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
.field-label select { width: 100%; }
.period-caption { color: var(--muted); }
.reconcile-totals { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 8px; }
.reconcile-totals div { padding: 8px; border: 1px solid var(--border); border-radius: 10px; }
dt { color: var(--muted); font-size: 12px; }
dd { margin: 4px 0 0; font-weight: 700; overflow-wrap: anywhere; }
.reconcile-list { list-style: none; margin: 0; padding: 0; }
.reconcile-list li { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; border-top: 1px solid var(--border); }
.ledger-row:disabled { opacity: .6; cursor: not-allowed; }
.income-amount { color: var(--primary-deep); }
.delete-prompt { flex: 1 1 130px; font-size: 13px; color: var(--muted); }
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
