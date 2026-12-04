<script setup lang="ts">
import { computed, onMounted, reactive, ref } from 'vue'
import { ChevronRight, X } from 'lucide-vue-next'
import { api, type Account, type Category, type PropertyInput, type PropertyPlan, type PropertyPrepayment, type PropertySummary } from '../services/api'
import { formatMinor } from '../services/format'

const props = defineProps<{ canWrite: boolean }>()
const emit = defineEmits<{ booked: [] }>()
const dialog = ref<HTMLDialogElement>()
const properties = ref<PropertySummary[]>([])
const summaryLoading = ref(true)
const summaryError = ref('')
const details = new Map<string, PropertyPlan>()
const detailRequests = new Map<string, Promise<PropertyPlan>>()
const selectedId = ref('')
const detailLoading = ref(false)
let detailVersion = 0
const selected = ref<PropertyPlan>()
const preview = ref<PropertyPlan>()
const confirmed = ref<(PropertyPrepayment & { loan: number; revision: number; commit: boolean })>()
const busy = ref(false)
const error = ref('')
const today = ref('')
const mode = ref<'create' | 'funds' | 'calibrate' | ''>('')
const notice = ref('')
const accounts = ref<Account[]>([])
const categories = ref<Category[]>([])
const booking = reactive({ account: '', category: '' })
const calibration = reactive({ loan: 0, on: '', principal: '', payment: '' })
const page = ref(1)
const draft = reactive<PropertyInput>({ name: '', fund_as_of: '', funds: [], loans: [] })
const prepayment = reactive({ loan: 0, on: '', amount: '', monthlyPayment: '', strategy: 'reduce_term' as Exclude<PropertyPrepayment['strategy'], 'calibrate'> })
const previewRows = computed(() => {
  const request = confirmed.value
  return request ? preview.value?.plan.filter(row => row.loan === request.loan) ?? [] : []
})
const plan = computed(() => {
  const request = confirmed.value
  return preview.value && request
    ? previewRows.value.filter(row => row.on >= request.on)
    : selected.value?.plan ?? []
})
const pageCount = computed(() => Math.max(1, Math.ceil(plan.value.length / 12)))
const pageRows = computed(() => plan.value.slice((page.value - 1) * 12, page.value * 12))
const previewSummary = computed(() => {
  const request = confirmed.value
  if (!request || !preview.value || !selected.value) return undefined
  const before = selected.value.plan.filter(row => row.loan === request.loan)
  const after = previewRows.value
  const next = before.find(row => row.on >= request.on)
  const principal = next ? next.principal_minor + next.remaining_minor : 0
  const remainingMonths = plan.value.length
  const years = Math.floor(remainingMonths / 12)
  const months = remainingMonths % 12
  const interestChange = preview.value.interest_saved_minor ?? 0
  const metrics = [
    { label: '提前还款前剩余本金', value: formatMinor(principal) },
    { label: '提前还款后剩余本金', value: formatMinor(principal - request.amount_minor) },
    { label: '试算前全周期总利息', value: formatMinor(before.reduce((total, row) => total + row.interest_minor, 0)) },
    { label: '试算后全周期总利息', value: formatMinor(after.reduce((total, row) => total + row.interest_minor, 0)) },
    { label: interestChange < 0 ? '预计增加利息' : '预计节省利息', value: formatMinor(Math.abs(interestChange)) },
  ]
  if (request.strategy !== 'reduce_payment') {
    const term = years ? `${years}年${months ? `${months}个月` : ''}（${remainingMonths}个月）` : `${months}个月`
    metrics.push({ label: '还需还', value: remainingMonths ? term : '已结清（0个月）' })
  }
  return { loanName: selected.value.property.loans[request.loan]?.name, metrics }
})
const loanOverview = computed(() => {
  const nextByLoan = new Map<number, PropertyPlan['plan'][number]>()
  for (const row of selected.value?.plan ?? []) {
    if (row.on >= today.value && !nextByLoan.has(row.loan)) nextByLoan.set(row.loan, row)
  }
  return (selected.value?.property.loans ?? []).map((loan, index) => {
    const row = nextByLoan.get(index)
    return { name: loan.name, on: row?.on, principal: row ? row.principal_minor + row.remaining_minor : 0, payment: row && row.principal_minor + row.interest_minor }
  })
})
const loanEvents = computed(() => (selected.value?.property.loans ?? []).flatMap((loan, index) =>
  (loan.prepayments ?? []).map((event, eventIndex) => ({
    key: index + ':' + eventIndex,
    loan: loan.name,
    event,
    action: {
      calibrate: '调整月供与本金',
      custom_payment: '自定义月供',
      reduce_term: '缩短期限',
      reduce_payment: '降低月供',
    }[event.strategy],
  }))).sort((left, right) => right.event.on.localeCompare(left.event.on)))
const firstCash = computed(() => {
  const first = plan.value.find(row => row.on >= today.value && row.cash_minor > 0)
  if (!first) return undefined
  return { on: first.on, cash_minor: plan.value.filter(row => row.on === first.on)
    .reduce((total, row) => total + row.cash_minor, 0) }
})

async function run(task: () => Promise<void>) {
  if (busy.value) return
  busy.value = true
  error.value = ''
  notice.value = ''
  try { await task() }
  catch (e) { error.value = e instanceof Error ? e.message : '操作失败' }
  finally { busy.value = false }
}

function clearPreview() {
  preview.value = undefined
  confirmed.value = undefined
  page.value = 1
}

function choose(data: PropertyPlan) {
  selected.value = data
  prepayment.loan = 0
  prepayment.on = today.value
  prepayment.amount = ''
  prepayment.monthlyPayment = ''
  mode.value = ''
  clearPreview()
}

let summaryRequest: Promise<void> | undefined

function loadSummaries() {
  if (summaryRequest) return summaryRequest
  summaryLoading.value = true
  summaryError.value = ''
  summaryRequest = api.properties().then(result => {
    properties.value = result.items
    today.value = result.today
  }).catch(e => {
    summaryError.value = e instanceof Error ? e.message : '房产摘要加载失败'
  }).finally(() => {
    summaryLoading.value = false
    summaryRequest = undefined
  })
  return summaryRequest
}

function warmDetails(id?: string) {
  const target = id || selectedId.value || properties.value[0]?.id
  if (target && !details.has(target)) void fetchDetails(target).catch(() => {})
}

function fetchDetails(id: string) {
  const existing = detailRequests.get(id)
  if (existing) return existing
  const current = api.property(id).then(result => {
    details.set(id, result)
    return result
  }).finally(() => detailRequests.delete(id))
  detailRequests.set(id, current)
  return current
}

async function showDetails(id: string) {
  const version = ++detailVersion
  selectedId.value = id
  error.value = ''
  notice.value = ''
  const cached = details.get(id)
  if (cached) choose(cached)
  else selected.value = undefined
  detailLoading.value = true
  try {
    const data = await fetchDetails(id)
    if (version === detailVersion) choose(data)
  } catch (e) {
    if (version === detailVersion) error.value = e instanceof Error ? e.message : '房产详情加载失败'
  } finally {
    if (version === detailVersion) detailLoading.value = false
  }
}

async function open(id?: string) {
  dialog.value?.showModal()
  if (summaryLoading.value || summaryError.value) await loadSummaries()
  const target = id ?? selectedId.value ?? properties.value[0]?.id
  const chosen = target || properties.value[0]?.id
  if (chosen) void showDetails(chosen)
}

function remember(data: PropertyPlan) {
  selectedId.value = data.property.id
  details.set(data.property.id, data)
  choose(data)
  void loadSummaries()
}

onMounted(loadSummaries)
function edit(next: 'create' | 'funds') {
  const item = next === 'funds' ? selected.value?.property : undefined
  Object.assign(draft, {
    name: item?.name ?? '', fund_as_of: item?.fund_as_of ?? today.value,
    funds: (item?.funds ?? []).map(fund => ({ ...fund })), loans: [],
  })
  clearPreview()
  mode.value = next
}

function addLoan() {
  draft.loans.push({
    name: '', principal_minor: 0, rate_bp: 300, months: 240,
    first_due: today.value, method: 'equal_payment',
  })
}

function save() {
  void run(async () => {
    const item = selected.value?.property
    if (mode.value === 'funds' && item) {
      remember(await api.updatePropertyFunds(item.id, {
        revision: item.revision, fund_as_of: draft.fund_as_of, funds: draft.funds,
      }))
      return
    }
    const created = await api.createProperty(draft)
    remember(await api.property(created.id))
  })
}

function editCalibration() {
  Object.assign(calibration, { loan: prepayment.loan, on: today.value, principal: '', payment: '' })
  clearPreview()
  mode.value = 'calibrate'
}

function saveCalibration() {
  const item = selected.value?.property
  if (!item) return
  void run(async () => {
    remember(await api.propertyPrepayment(item.id, {
      loan: calibration.loan,
      on: calibration.on,
      revision: item.revision,
      amount_minor: 0,
      strategy: 'calibrate',
      remaining_principal_minor: Math.round(Number(calibration.principal) * 100),
      monthly_payment_minor: Math.round(Number(calibration.payment) * 100),
      commit: true,
    }))
    notice.value = '已调整月供和剩余本金，还款计划已更新'
  })
}

async function loadBookingOptions() {
  const [accountResult, categoryResult] = await Promise.all([api.accounts(), api.categories()])
  accounts.value = accountResult.items.filter(account => account.kind === 'cash' && account.status === 'active')
  categories.value = categoryResult.items.filter(category => category.kind === 'expense' && Number(category.active) === 1)
  if (!accounts.value.some(account => account.id === booking.account)) booking.account = ''
  if (!categories.value.some(category => category.id === booking.category)) booking.category = ''
}

function simulate() {
  const item = selected.value?.property
  if (!item) return
  clearPreview()
  void run(async () => {
    const { loan, on, strategy, amount, monthlyPayment } = prepayment
    const version = detailVersion
    // The inputs accept up to two decimal places. The API receives integer cents.
    const amount_minor = Math.round(Number(amount) * 100)
    const monthly_payment_minor = strategy === 'custom_payment' ? Math.round(Number(monthlyPayment) * 100) : undefined
    const request = { loan, on, strategy, amount_minor, monthly_payment_minor, revision: item.revision, commit: false }
    const result = await api.propertyPrepayment(item.id, request)
    if (version === detailVersion && dialog.value?.open && request.on === prepayment.on && request.loan === prepayment.loan &&
        amount === prepayment.amount && monthlyPayment === prepayment.monthlyPayment && strategy === prepayment.strategy) {
      preview.value = result
      confirmed.value = request
      if (canBook(request.on)) await loadBookingOptions()
    }
  })
}

function canBook(on: string) {
  return props.canWrite && on <= today.value
}

function commit() {
  const id = selected.value?.property.id
  const request = confirmed.value
  if (!id || !request || !booking.account || !booking.category) return
  void run(async () => {
    remember(await api.propertyPrepayment(id, {
      ...request, commit: true, account_id: booking.account, category_id: booking.category,
    }))
    notice.value = '已记录提前还款、生成支出流水并更新还款计划'
    emit('booked')
  })
}
</script>

<template>
  <section class="card asset-detail-card">
    <button type="button" class="property-trigger" aria-haspopup="dialog" @click="open()" @pointerenter="warmDetails()" @focus="warmDetails()">
      <strong>房产</strong><ChevronRight :size="20" aria-hidden="true" />
    </button>
    <p v-if="summaryLoading && !properties.length" role="status">正在加载房产摘要…</p>
    <p v-else-if="summaryError" role="alert">{{ summaryError }} <button type="button" class="btn-quiet" @click="loadSummaries">重试</button></p>
    <div v-if="properties.length" class="record-table-scroll">
      <table class="record-table" aria-label="房产摘要">
        <thead><tr><th>房产</th><th>预计剩余本金</th><th>公积金账面余额</th><th>最早需补现金</th><th>下次月供</th></tr></thead>
        <tbody>
          <tr v-for="item in properties" :key="item.id">
            <th data-label="房产" scope="row"><button class="record-link" type="button" aria-haspopup="dialog" @click="open(item.id)"
              @pointerenter="warmDetails(item.id)" @focus="warmDetails(item.id)">{{ item.name }}</button></th>
            <td data-label="预计剩余本金">
              <dl v-if="item.loans?.length" class="property-balance-list">
                <template v-for="(loan, index) in item.loans" :key="index">
                  <dt>{{ loan.name }}</dt><dd>{{ formatMinor(loan.principal_minor) }}</dd>
                </template>
              </dl>
              <span v-else>{{ formatMinor(item.principal_minor) }}</span>
            </td>
            <td data-label="公积金账面余额">{{ formatMinor(item.fund_balance_minor) }}</td>
            <td data-label="最早需补现金"><template v-if="item.first_cash_due">{{ item.first_cash_due }}<br>{{ formatMinor(item.first_cash_minor) }}</template><span v-else>预计无需补款</span></td>
            <td data-label="下次月供">
              <dl v-if="item.loans?.length" class="property-payment-list">
                <div v-for="(loan, index) in item.loans" :key="index">
                  <dt>{{ loan.name }}</dt>
                  <dd v-if="loan.next_due"><time :datetime="loan.next_due">{{ loan.next_due }}</time><strong>{{ formatMinor(loan.next_payment_minor) }}</strong></dd>
                  <dd v-else>—</dd>
                </div>
              </dl>
              <template v-else-if="item.next_due">{{ item.next_due }}<br>{{ formatMinor(item.next_payment_minor) }}</template>
              <span v-else>—</span>
            </td>
          </tr>
        </tbody>
      </table>
    </div>
  </section>
  <dialog ref="dialog" class="asset-detail-dialog property-dialog" aria-label="房产管理">
    <header class="property-header">
      <h2 class="section-title">房产管理</h2>
      <form method="dialog"><button class="icon-btn" aria-label="关闭房产管理"><X :size="20" /></button></form>
    </header>
    <p v-if="error" role="alert">{{ error }}
      <button v-if="selectedId && !selected" class="btn-quiet" type="button" @click="showDetails(selectedId)">重试</button>
    </p>
    <p v-if="summaryLoading && !today" role="status">正在加载房产摘要…</p>
    <p v-if="detailLoading" role="status">{{ selected ? '正在更新房产详情…' : '正在加载房产详情…' }}</p>
    <p v-if="notice" role="status">{{ notice }}</p>
    <p v-if="busy" role="status">正在处理…</p>
    <div class="property-actions">
      <button v-for="item in properties" :key="item.id" class="btn-quiet" type="button" :disabled="busy"
        :aria-pressed="selectedId === item.id" @click="showDetails(item.id)">{{ item.name }}</button>
      <button v-if="canWrite" type="button" class="btn-quiet" :disabled="busy || detailLoading || !today" @click="edit('create')">＋ 添加房产</button>
    </div>
    <p v-if="!properties.length && !mode && !busy && !error">暂无房产</p>

    <form v-if="mode === 'calibrate' && selected" class="property-stack" @submit.prevent="saveCalibration">
      <h3>调整月供与剩余本金</h3>
      <div class="property-fields">
        <label>贷款<select v-model.number="calibration.loan">
          <option v-for="(loan, index) in selected.property.loans" :key="index" :value="index">{{ loan.name }}</option>
        </select></label>
        <label>生效日期<input v-model="calibration.on" type="date" :max="today" required /></label>
        <label>剩余应还本金（元）<input v-model="calibration.principal" type="number" min="0" step="0.01" required /></label>
        <label>实际月供（元，本息合计）<input v-model="calibration.payment" type="number" min="0" step="0.01" required /></label>
      </div>
      <p>填写生效日的银行剩余本金。系统从该日及之后的首期开始重算还款计划。</p>
      <div class="property-actions">
        <button class="btn-primary" :disabled="busy">保存调整</button>
        <button class="btn-quiet" type="button" :disabled="busy" @click="mode = ''">取消</button>
      </div>
    </form>

    <form v-else-if="mode" class="property-stack" @submit.prevent="save">
      <label v-if="mode === 'create'">房产名称<input v-model.trim="draft.name" required maxlength="100" /></label>
      <label>公积金余额日期<input v-model="draft.fund_as_of" type="date" :max="today" required /></label>
      <fieldset v-for="(fund, index) in draft.funds" :key="index" class="property-fields">
        <legend>公积金账户 {{ index + 1 }}</legend>
        <label>账户名称<input v-model.trim="fund.name" required placeholder="基本公积金 / 补充公积金" /></label>
        <label>余额（分）<input v-model.number="fund.balance_minor" type="number" min="0" required /></label>
        <label>月缴存（分）<input v-model.number="fund.monthly_minor" type="number" min="0" required /></label>
        <label>每月到账日<input v-model.number="fund.deposit_day" type="number" min="1" max="31" required /></label>
        <button class="btn-quiet" type="button" @click="draft.funds.splice(index, 1)">移除账户</button>
      </fieldset>
      <button v-if="draft.funds.length < 8" class="btn-quiet" type="button"
        @click="draft.funds.push({ name: '', balance_minor: 0, monthly_minor: 0, deposit_day: 1 })">添加公积金账户</button>
      <p v-if="draft.funds.length > 1">按添加顺序冲还，可先添加基本公积金，再添加补充公积金。</p>
      <template v-if="mode === 'create'">
        <fieldset v-for="(loan, index) in draft.loans" :key="index" class="property-fields">
          <legend>贷款 {{ index + 1 }}</legend>
          <label>贷款名称<input v-model.trim="loan.name" required placeholder="商贷 / 公积金贷" /></label>
          <label>剩余本金（分）<input v-model.number="loan.principal_minor" type="number" min="1" required /></label>
          <label>年利率（基点，300 = 3%）<input v-model.number="loan.rate_bp" type="number" min="0" max="3000" required /></label>
          <label>剩余期数<input v-model.number="loan.months" type="number" min="1" max="480" required /></label>
          <label>首期还款日<input v-model="loan.first_due" type="date" required /></label>
          <label>还款方式<select v-model="loan.method"><option value="equal_payment">等额本息</option><option value="equal_principal">等额本金</option></select></label>
          <button class="btn-quiet" type="button" @click="draft.loans.splice(index, 1)">移除贷款</button>
        </fieldset>
        <button v-if="draft.loans.length < 8" class="btn-quiet" type="button" @click="addLoan">添加贷款</button>
      </template>
      <div class="property-actions">
        <button class="btn-primary" :disabled="busy">保存</button>
        <button class="btn-quiet" type="button" :disabled="busy" @click="mode = ''">取消</button>
      </div>
    </form>

    <div v-else-if="selected" class="property-stack">
      <h3 class="section-title">{{ selected.property.name }}</h3>
      <table class="record-table property-key-values" aria-label="房产概况">
        <tbody>
          <tr v-if="selected.property.address"><th scope="row">地址</th><td>{{ selected.property.address }}</td></tr>
          <tr><th scope="row">公积金余额日期</th><td>{{ selected.property.fund_as_of }}</td></tr>
          <tr v-if="!preview"><th scope="row">首次预计现金补款</th><td>
            <template v-if="firstCash">{{ firstCash.on }} · {{ formatMinor(firstCash.cash_minor) }}</template>
            <span v-else>预计无需补款</span>
          </td></tr>
        </tbody>
      </table>
      <div v-if="loanOverview.length" class="record-table-scroll">
        <table class="record-table" aria-label="贷款概况">
          <thead><tr><th>贷款</th><th>预计剩余本金</th><th>下次还款日</th><th>下次月供</th></tr></thead>
          <tbody><tr v-for="(loan, index) in loanOverview" :key="index">
            <th data-label="贷款" scope="row">{{ loan.name }}</th><td data-label="预计剩余本金">{{ formatMinor(loan.principal) }}</td><td data-label="下次还款日">{{ loan.on || '—' }}</td><td data-label="下次月供">{{ loan.payment == null ? '—' : formatMinor(loan.payment) }}</td>
          </tr></tbody>
        </table>
      </div>
      <div class="property-actions">
        <h3>公积金账户</h3>
        <button v-if="canWrite" class="btn-quiet" type="button" :disabled="busy || detailLoading" @click="edit('funds')">编辑账户</button>
      </div>
      <div v-if="selected.property.funds?.length" class="record-table-scroll">
        <table class="record-table" aria-label="公积金账户">
          <thead><tr><th>账户</th><th>账面余额</th><th>每月到账日</th><th>月缴存</th></tr></thead>
          <tbody><tr v-for="(fund, index) in selected.property.funds" :key="index">
            <th data-label="账户" scope="row">{{ fund.name }}</th><td data-label="账面余额">{{ formatMinor(fund.balance_minor) }}</td>
            <td data-label="每月到账日">{{ fund.deposit_day }} 日</td><td data-label="月缴存">{{ formatMinor(fund.monthly_minor) }}</td>
          </tr></tbody>
        </table>
      </div>
      <p v-else>暂无公积金账户</p>
      <template v-if="selected.property.loans?.length">
        <div class="property-actions">
          <h3>提前还款</h3>
          <button v-if="canWrite" class="btn-quiet" type="button" :disabled="busy || detailLoading" @click="editCalibration">调整月供与剩余本金</button>
        </div>
        <div v-if="loanEvents.length" class="record-table-scroll">
          <table class="record-table" aria-label="提前还款与调整记录">
            <thead><tr><th>日期</th><th>贷款</th><th>操作</th><th>提前还本金</th><th>调整后本金</th><th>设定月供</th></tr></thead>
            <tbody><tr v-for="{ key, loan, event, action } in loanEvents" :key="key">
              <td data-label="日期">{{ event.on }}</td><th data-label="贷款" scope="row">{{ loan }}</th><td data-label="操作">{{ action }}</td>
              <td data-label="提前还本金">{{ event.strategy === 'calibrate' ? '—' : formatMinor(event.amount_minor) }}</td>
              <td data-label="调整后本金">{{ event.remaining_principal_minor == null ? '—' : formatMinor(event.remaining_principal_minor) }}</td>
              <td data-label="设定月供">{{ event.monthly_payment_minor == null ? '—' : formatMinor(event.monthly_payment_minor) }}</td>
            </tr></tbody>
          </table>
        </div>
        <div class="property-prepayment">
          <form class="property-fields property-prepayment-fields" @input="clearPreview" @submit.prevent="simulate">
            <label>贷款<select v-model.number="prepayment.loan">
              <option v-for="(loan, index) in selected.property.loans" :key="index" :value="index">{{ loan.name }}</option>
            </select></label>
            <label>日期<input v-model="prepayment.on" type="date" required /></label>
            <label>提前还本金（元）<input v-model="prepayment.amount" type="number" min="0.01" step="0.01" required /></label>
            <label>重算方式<select v-model="prepayment.strategy"><option value="reduce_term">缩短期限</option><option value="reduce_payment">降低月供</option><option value="custom_payment">自定义月供</option></select></label>
            <label v-if="prepayment.strategy === 'custom_payment'">新月供（元，本息合计）
              <input v-model="prepayment.monthlyPayment" type="number" min="0.01" step="0.01" required />
            </label>
            <button class="btn-quiet" :disabled="busy || detailLoading">试算</button>
          </form>
          <section v-if="previewSummary && confirmed" class="property-preview" aria-labelledby="property-preview-heading">
            <h4 id="property-preview-heading">{{ previewSummary.loanName }}试算结果</h4>
            <table class="record-table property-key-values" aria-labelledby="property-preview-heading">
              <tbody><tr v-for="metric in previewSummary.metrics" :key="metric.label">
                <th scope="row">{{ metric.label }}</th><td>{{ metric.value }}</td>
              </tr></tbody>
            </table>
            <div v-if="canBook(confirmed.on)" class="property-fields property-booking">
              <label>扣款账户<select v-model="booking.account" :disabled="busy">
                <option value="" disabled>请选择现金账户</option>
                <option v-for="account in accounts" :key="account.id" :value="account.id">{{ account.name }}</option>
              </select></label>
              <label>支出分类<select v-model="booking.category" :disabled="busy">
                <option value="" disabled>请选择已有支出分类</option>
                <option v-for="category in categories" :key="category.id" :value="category.id">{{ category.name }}</option>
              </select></label>
              <button v-if="!busy && (!accounts.length || !categories.length)" type="button" class="btn-quiet" @click="run(loadBookingOptions)">重新加载记账选项</button>
            </div>
            <div class="property-preview-actions">
              <button v-if="canBook(confirmed.on)" class="btn-primary" type="button" :disabled="busy || !booking.account || !booking.category" @click="commit">确认记录实际提前还款</button>
              <button class="btn-quiet" type="button" :disabled="busy" @click="clearPreview">清除试算</button>
            </div>
          </section>
        </div>
      </template>
      <h3 id="property-plan-heading">{{ previewSummary ? previewSummary.loanName + '提前还款后的逐期计划' : '贷款计划与每月冲还' }}</h3>
      <div v-if="plan.length" class="record-table-scroll">
        <table class="record-table" aria-labelledby="property-plan-heading">
          <thead><tr><th>还款日</th><th>贷款</th><th>本金</th><th>利息</th><th>现金补款</th><th>剩余本金</th><th>期初公积金</th><th>缴存</th><th>冲还</th><th>期末公积金</th></tr></thead>
          <tbody><tr v-for="row in pageRows" :key="row.on + ':' + row.loan">
            <td data-label="还款日">{{ row.on }}</td><td data-label="贷款">{{ selected.property.loans[row.loan]?.name }}</td>
            <td data-label="本金">{{ formatMinor(row.principal_minor) }}</td><td data-label="利息">{{ formatMinor(row.interest_minor) }}</td>
            <td data-label="现金补款">{{ formatMinor(row.cash_minor) }}</td><td data-label="剩余本金">{{ formatMinor(row.remaining_minor) }}</td>
            <td data-label="期初公积金">{{ formatMinor(row.fund_opening_minor) }}</td><td data-label="缴存">{{ formatMinor(row.fund_deposits_minor) }}</td>
            <td data-label="冲还">{{ formatMinor(row.fund_minor) }}</td><td data-label="期末公积金">{{ formatMinor(row.fund_closing_minor) }}</td>
          </tr></tbody>
        </table>
      </div>
      <p v-else>{{ preview ? '试算后暂无剩余月供' : '暂无月供计划' }}</p>
      <div v-if="pageCount > 1" class="property-actions">
        <button class="btn-quiet" :disabled="page === 1" @click="page--">上一页</button>
        <span>{{ page }} / {{ pageCount }}</span>
        <button class="btn-quiet" :disabled="page === pageCount" @click="page++">下一页</button>
      </div>
    </div>
  </dialog>
</template>

<style scoped>
.asset-detail-card { padding: 12px clamp(14px, 2vw, 20px); }
.property-balance-list { display: grid; grid-template-columns: auto auto; gap: 4px 10px; margin: 0; }
.property-balance-list dd { margin: 0; text-align: end; font-variant-numeric: tabular-nums; }
.property-payment-list { display: grid; gap: 5px; margin: 0; }
.property-payment-list > div, .property-payment-list dd { display: flex; justify-content: space-between; gap: 8px; }
.property-payment-list dd { margin: 0; }
.property-payment-list time { color: var(--muted); }
.property-key-values th { width: 46%; }
.property-key-values td { white-space: normal; overflow-wrap: anywhere; }
.property-trigger, .property-header, .property-actions { display: flex; align-items: center; gap: 10px; }
.property-trigger, .property-header { justify-content: space-between; }
.property-trigger { width: 100%; color: inherit; text-align: left; background: none; border: 0; padding: 0; min-height: var(--touch-min); }
.property-actions { flex-wrap: wrap; }
.property-dialog { color: var(--text); background: var(--card); border: 1px solid var(--border); border-radius: var(--radius-card); box-shadow: var(--shadow); width: min(760px, calc(100% - 24px)); max-height: 90dvh; overflow: auto; padding: 16px; }
.property-dialog::backdrop { background: rgb(45 32 24 / 45%); }
.property-stack { display: grid; grid-template-columns: minmax(0, 1fr); gap: 12px; margin-top: 16px; }
.property-fields { border: 1px solid var(--border); border-radius: var(--radius); padding: 12px; margin: 0; display: grid; grid-template-columns: repeat(auto-fit,minmax(min(180px, 100%),1fr)); gap: 10px; min-width: 0; }
.property-dialog label { display: grid; gap: 5px; }
.property-dialog input, .property-dialog select {
  min-width: 0;
  width: 100%;
  min-height: var(--touch-min);
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: 8px 10px;
  background: var(--bg);
  color: var(--text);
  font: inherit;
}
.property-dialog :focus-visible { outline: 2px solid var(--primary-deep); outline-offset: 2px; }
.property-actions [aria-pressed="true"] { background: var(--primary-pale); color: var(--text); border-color: var(--primary); }
.property-header h2, .property-stack h3 { margin: 0; }
.property-fields legend { color: var(--primary-deep); font-weight: 650; padding-inline: 4px; }
.property-prepayment {
  display: grid;
  gap: 14px;
  min-width: 0;
  padding: 14px;
  border: 1px solid var(--border);
  border-radius: var(--radius);
}
.property-prepayment-fields { padding: 0; border: 0; grid-template-columns: repeat(3, minmax(0, 1fr)); }
.property-prepayment-fields > button { align-self: end; }
.property-preview { display: grid; gap: 12px; min-width: 0; }
.property-preview h4 { margin: 0; }
.property-booking { border: 0; padding: 0; }
.property-preview-actions { display: grid; grid-template-columns: minmax(0, 2fr) minmax(0, 1fr); gap: 10px; }
.property-preview-actions > :only-child { grid-column: 1 / -1; }
@media (max-width: 560px) {
  .property-prepayment { padding: 10px; }
  .property-prepayment-fields { grid-template-columns: 1fr; }
  .property-preview-actions { grid-template-columns: 1fr; }
}
</style>
