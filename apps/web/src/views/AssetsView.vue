<script setup lang="ts">
import PageControls from "../components/PageControls.vue"
import SurfaceTransition from "../components/SurfaceTransition.vue"
import { computed, defineAsyncComponent, nextTick, onActivated, onDeactivated, onMounted, ref, watch } from 'vue'
import { ArrowLeftRight, ArrowDownWideNarrow, ArrowUpNarrowWide, ChevronRight, Plus, Search, X } from 'lucide-vue-next'
import AssetAllocation from '../components/AssetAllocation.vue'
import AccountForm from '../components/AccountForm.vue'
import AccountRow from '../components/AccountRow.vue'
import AppSkeleton from '../components/AppSkeleton.vue'
import CashBalanceAdjustment from '../components/CashBalanceAdjustment.vue'
import CashFlowTrend from '../components/CashFlowTrend.vue'
import ConfirmSheet from '../components/ConfirmSheet.vue'
import CreditDebtPanel from '../components/CreditDebtPanel.vue'
import EmptyState from '../components/EmptyState.vue'
import DividendYieldDialog from '../components/DividendYieldDialog.vue'
import { useEntrySheet } from '../composables/useEntrySheet'
import HoldingDetailDialog from '../components/HoldingDetailDialog.vue'
import InvestmentTransfer from '../components/InvestmentTransfer.vue'
import InvestmentEditor from '../components/InvestmentEditor.vue'
import WealthScreen from '../components/WealthScreen.vue'
import InvestmentPanel from '../components/InvestmentPanel.vue'
import PropertyPanel from '../components/PropertyPanel.vue'
import StatementReconciliation from '../components/StatementReconciliation.vue'
import StatementDetailImport from '../components/StatementDetailImport.vue'
import TransferForm from '../components/TransferForm.vue'
import { api, prefetchHoldingOperations, type Account, type CardStatement, type CreditDebtCard, type CreditDebtPlan, type CreditRepaymentBill, type InvestmentOverview } from '../services/api'
import { formatBasisPoints, formatCompactQuantity, formatDividendYield, formatMinor, dateLabel } from '../services/format'
import { useRoute, useRouter } from 'vue-router'
import { useSession } from '../composables/useSession'
import { useToast } from '../composables/useToast'

type JournalRow = { id: string; occurred_on: string; kind?: string; change_minor?: number; amount_minor?: number; note?: string | null; reversal_of?: string | null }

const route = useRoute()
const router = useRouter()
const allocationGroup = ref('')
const dividendSection = ref<HTMLElement>()
const session = useSession()
const { toast, error: toastError } = useToast()
const accounts = ref<Account[]>([])
const plan = ref<CreditDebtPlan | null>(null)
const statements = ref<CardStatement[]>([])
const statementsFailed = ref(false)
const investments = ref<InvestmentOverview | null>(null)
const loading = ref(true)
const error = ref('')
const formOpen = ref(false)
const formAccount = ref<Account | null>(null)
const transferOpen = ref(false)
const repayment = ref<{ card: Account; bills: CreditRepaymentBill[] }>()
const placeholderFor = ref<CardStatement | null>(null)
const placeholderBusy = ref(false)
const yieldDialog = ref<InstanceType<typeof DividendYieldDialog>>()
const investmentTransfer = ref<InstanceType<typeof InvestmentTransfer>>()
const investmentEditor = ref<InstanceType<typeof InvestmentEditor>>()
const investmentDialog = ref<HTMLDialogElement | null>(null)
const StockMonitor = defineAsyncComponent(() => import('../components/StockMonitor.vue'))
const stockMonitor = ref<InstanceType<typeof StockMonitor>>()
const investmentTab = ref<'overview' | 'stocks' | 'wealth'>('overview')
const investmentOpen = ref(false)
const stockVisited = ref(false)
const assetsActive = ref(true)
const investmentDetails = ref<InvestmentOverview | null>(null)
const investmentHistoryBusy = ref(false)
const investmentHistoryError = ref('')
const investmentHistoryLabel = { transfer: '银证划转', security: '证券交易', wealth: '理财交易', dividend: '股息' }
const investmentPage = ref(1)
const investmentSize = ref(5)
const investmentHistorySize = ref(20)
const investmentOrder = ref<'asc' | 'desc' | 'dividend_desc'>('desc')
const investmentQuery = ref('')
const holdingDialog = ref<InstanceType<typeof HoldingDetailDialog>>()
let investmentSearchTimer: number | undefined
let loadSeq = 0
const allocationRevision = ref(0)
const stockScope = computed(() => JSON.stringify([session.me.value?.household_id, session.me.value?.user_id]))
const cashFlowScope = computed(() => session.me.value?.household_id && session.me.value.user_id ? stockScope.value : '')
const debtDialog = ref<HTMLDialogElement | null>(null)
const reconcileAccount = ref<Account>()
const focusedStatement = ref<string>()
const reconcilePeriod = ref<string>()
const detailCard = ref<{ id: string; name: string; statementId?: string } | null>(null)
const journalDialog = ref<HTMLDialogElement>()
const journalScroll = ref<HTMLElement>()
const journalPages = ref<number>()
let journalRequest = 0
const journalFor = ref<Account | null>(null)
const balanceAccount = ref<Account>()
const journal = ref<JournalRow[]>([])
const journalLoading = ref(false)
const journalError = ref('')
const journalPage = ref(1)
const journalSize = ref(20)
let journalRetryPage = 1
let journalRetrySize = 20
const disableConfirm = ref(false)
const disableBusy = ref(false)
const disableError = ref('')

const canWrite = computed(() => session.canWrite.value)
const active = computed(() => accounts.value.filter(a => a.status === 'active'))
const cashAccounts = computed(() => active.value.filter(a => a.kind === 'cash'))
const creditAccounts = computed(() => accounts.value.filter(a => a.kind === 'credit'))
const visibleCreditAccounts = computed(() => creditAccounts.value.filter(account => account.status === 'active'))
const cashTotal = computed(() => cashAccounts.value.reduce((sum, a) => sum + a.balance_minor, 0))
const investmentTotal = computed(() => investments.value?.total_market_value_minor ?? 0)
const assetsTotal = computed(() => cashTotal.value + investmentTotal.value)
const liabilitiesTotal = computed(() => creditAccounts.value.reduce((sum, a) => sum + Math.max(-a.balance_minor, 0), 0))
const netWorth = computed(() => assetsTotal.value - liabilitiesTotal.value)
const investmentAccounts = computed(() => investments.value?.accounts ?? [])
const investmentPages = computed(() => Math.max(1, Math.ceil((investments.value?.holding_count ?? 0) / investmentSize.value)))
const investmentHoldings = computed(() => {
  const items = investments.value?.page_items
  if (!items) return investmentAccounts.value.flatMap(account => account.holdings.map(holding =>
    ({ key: holding.id, holding, account, wealth: account.kind === 'wealth' }))).slice(0, 5)
  return items.flatMap(({ account_id, holding }) => {
    const account = investmentAccounts.value.find(item => item.id === account_id)
    return account ? [{ key: holding.id, holding, account, wealth: account.kind === 'wealth' }] : []
  })
})
function repaymentDeadline(card: CreditDebtCard) {
  return card.bills
    ? card.bills[0]?.due_on ?? '9999-12-31'
    : card.oldest_overdue_on ?? card.next_due_on ?? '9999-12-31'
}
const repaymentCards = computed(() => (plan.value?.cards ?? []).filter(card => card.status !== 'disabled').sort((a, b) =>
  repaymentDeadline(a).localeCompare(repaymentDeadline(b))))
const returnTone = (value: number) => value > 0 ? 'return-positive' : value < 0 ? 'return-negative' : undefined
const nextDueTotal = computed(() => plan.value?.cards.reduce((total, card) =>
  total + (card.next_due_on ? card.next_due_minor : 0), 0) ?? 0)
const hasAnyAsset = computed(() => active.value.length > 0 || creditAccounts.value.length > 0 || investmentAccounts.value.length > 0)
const empty = computed(() => !loading.value && !error.value && !hasAnyAsset.value)
const cashShare = computed(() => assetsTotal.value > 0 ? Math.round((cashTotal.value / assetsTotal.value) * 100) : 0)
const investmentShare = computed(() => assetsTotal.value > 0 ? Math.round((investmentTotal.value / assetsTotal.value) * 100) : 0)

async function loadStatements(hasCards: boolean) {
  if (!hasCards) {
    statements.value = []
    statementsFailed.value = false
    return
  }
  try {
    statements.value = (await api.cardStatements()).items
    statementsFailed.value = false
  } catch {
    statements.value = []
    statementsFailed.value = true
  }
}

async function load(page = investmentPage.value, order = investmentOrder.value, query = investmentQuery.value, size = investmentSize.value, silent = false) {
  const seq = ++loadSeq
  if (!silent) loading.value = true
  error.value = ''
  try {
    const statementsPromise = api.cardStatements()
      .then(res => ({ ok: true as const, items: res.items }))
      .catch(() => ({ ok: false as const, items: [] as CardStatement[] }))
    const body = await api.accountsOverview(page, order, query, size)
    if (seq !== loadSeq) return
    accounts.value = body.items
    allocationRevision.value++
    plan.value = body.credit_debt
    investments.value = body.investments
    investmentSize.value = size
    investmentPage.value = body.investments.page ?? 1
    investmentOrder.value = order
    if (investmentOpen.value && body.investments.page_items) void loadInvestmentDetails()
    if (body.credit_debt.cards.length > 0) {
      const stmt = await statementsPromise
      if (seq !== loadSeq) return
      statements.value = stmt.items
      statementsFailed.value = !stmt.ok
    } else {
      statements.value = []
      statementsFailed.value = false
    }
  } catch (e) {
    if (seq === loadSeq && !silent) error.value = e instanceof Error ? e.message : '账户加载失败'
  } finally {
    if (seq === loadSeq) loading.value = false
  }
}

function onInvestmentSearch() {
  window.clearTimeout(investmentSearchTimer)
  investmentSearchTimer = window.setTimeout(() => void load(1), 300)
}

function openCreate() {
  formAccount.value = null
  formOpen.value = true
}

async function loadInvestmentDetails(page = investmentDetails.value?.history_page ?? 1, size = investmentHistorySize.value) {
  if (investmentHistoryBusy.value) return
  investmentHistoryBusy.value = true
  investmentHistoryError.value = ''
  try {
    investmentDetails.value = (await api.investments(page, investmentQuery.value, size)).investments
    investmentHistorySize.value = size
  } catch (e) {
    investmentHistoryError.value = e instanceof Error ? e.message : '投资详情加载失败'
  } finally {
    investmentHistoryBusy.value = false
  }
}

function openInvestments(tab: typeof investmentTab.value = investmentAccounts.value.length ? 'overview' : 'stocks') {
  investmentTab.value = tab
  investmentDialog.value?.showModal()
  investmentOpen.value = true
  if (investments.value?.page_items) void loadInvestmentDetails()
}

function openConfigure(accountId: string) {
  const account = accounts.value.find(item => item.id === accountId)
  if (!account) {
    void load()
    return
  }
  debtDialog.value?.close()
  formAccount.value = account
  formOpen.value = true
}

function closeForm() {
  formOpen.value = false
  formAccount.value = null
}

function askPlaceholder(accountId: string, statementId: string) {
  const statement = statements.value.find(item => item.id === statementId && item.account_id === accountId)
  if (!statement) {
    toastError('银行账单已变化，正在重新读取')
    void loadStatements(creditAccounts.value.length > 0)
    return
  }
  debtDialog.value?.close()
  placeholderFor.value = statement
}

// The detail sheet stays open after a confirmed import so the household reads
// the server's own per-line verdict; only the numbers underneath refresh.
const detailStatements = computed(() => {
  const id = detailCard.value?.id
  return id ? statements.value.filter(item => item.account_id === id) : []
})

function openRepayment(card: CreditDebtCard) {
  const account = creditAccounts.value.find(item => item.id === card.account_id)
  if (!canWrite.value || !account || !cashAccounts.value.length) return
  if (!card.bills?.length) return
  debtDialog.value?.close()
  repayment.value = { card: account, bills: card.bills }
}

function openReconciliation(accountId: string, periodEnd?: string) {
  const account = accounts.value.find(item => item.id === accountId && item.kind === 'credit')
  if (!account) return
  debtDialog.value?.close()
  reconcilePeriod.value = periodEnd
  reconcileAccount.value = account
}

function openDetails(accountId: string, statementId?: string) {
  const account = accounts.value.find(item => item.id === accountId && item.kind === 'credit')
  const card = plan.value?.cards.find(item => item.account_id === accountId)
  if (!account && !card) {
    void load()
    return
  }
  debtDialog.value?.close()
  detailCard.value = { id: accountId, name: card?.name ?? account?.name ?? '信用卡', statementId }
}

const placeholderMessage = computed(() => {
  const statement = placeholderFor.value
  if (!statement) return ''
  return `将按「${statement.account_name}」${dateLabel(statement.period_end_on)} 这期账单，记一笔 ${formatMinor(statement.amount_due_minor)} 的待补明细支出。`
})
const placeholderDetail = computed(() => {
  const statement = placeholderFor.value
  if (!statement) return ''
  const card = plan.value?.cards.find(item => item.account_id === statement.account_id)
  const due = statement.due_on ? dateLabel(statement.due_on)
    : card?.due_day ? `按每月 ${card.due_day} 日还款日推算` : '该卡还没设置还款日，服务器会拒绝并说明原因'
  return `金额与账期取银行报出的汇总，不是手填；支出日期记在还款截止 ${due}，以便提前占住现金。补录真实明细后删除这笔流水即可冲正。`
})

async function confirmPlaceholder() {
  const statement = placeholderFor.value
  if (!statement || placeholderBusy.value) return
  placeholderBusy.value = true
  try {
    const created = await api.createStatementPlaceholder(statement.account_id, statement.id)
    toast(`已生成待补明细流水 ${formatMinor(created.amount_minor)} · ${created.occurred_on}`)
    placeholderFor.value = null
    await load()
  } catch (e) {
    toastError(e instanceof Error ? e.message : '生成待补明细流水失败，请重试')
  } finally {
    placeholderBusy.value = false
  }
}

async function onInvestmentTransferSaved() {
  toast('转账已记录')
  await load()
  const account = cashAccounts.value.find(item => item.id === journalFor.value?.id)
  if (account && journalDialog.value?.open) openJournal(account)
}

function onBalanceAdjusted(balance: number) {
  const account = balanceAccount.value
  if (!account) return
  void openJournal({ ...account, balance_minor: balance })
  void load()
}

function openJournal(account: Account) {
  journalFor.value = account
  journal.value = []
  journalPage.value = 1
  journalPages.value = undefined
  disableConfirm.value = false
  disableError.value = ''
  if (journalDialog.value && !journalDialog.value.open) journalDialog.value.showModal()
  void loadJournalPage(1)
}

async function loadJournalPage(number: number, size = journalSize.value) {
  journalRetryPage = number
  journalRetrySize = size
  const account = journalFor.value
  if (!account) return
  const request = ++journalRequest
  journalLoading.value = true
  journalError.value = ''
  try {
    const page = await api.accountJournal(account.id, number, size)
    if (request === journalRequest) {
      journal.value = page.items
      journalPages.value = page.total_pages
      if (journalScroll.value) journalScroll.value.scrollTop = 0
      journalPage.value = Math.min(number, Math.max(1, page.total_pages ?? number))
      journalSize.value = size
    }
  } catch (e) {
    if (request === journalRequest) journalError.value = e instanceof Error ? e.message : '账户流水加载失败'
  } finally {
    if (request === journalRequest) journalLoading.value = false
  }
}

function journalLabel(row: JournalRow) {
  if (row.kind === 'cash_balance_adjustment') return '余额调整'
  if (row.kind === 'credit_history_adjustment') return '历史账目平账'
  if (row.reversal_of) return '冲正'
  if (row.kind === 'investment_transfer') return '投资转账'
  return ({ expense: '支出', income: '收入', transfer: '转账', credit_repayment: '信用卡还款',
    opening_cash: '期初余额', opening_liability: '期初欠款' } as Record<string, string>)[row.kind ?? ''] ?? '账户变动'
}

async function disableAccount() {
  const account = journalFor.value
  if (!account || disableBusy.value) return
  disableBusy.value = true
  disableError.value = ''
  try {
    await api.updateAccount(account.id, { status: 'disabled' })
    const local = accounts.value.find(item => item.id === account.id)
    if (local) local.status = 'disabled'
    journalDialog.value?.close()
    toast('账户已停用')
    void load()
  } catch (e) {
    disableError.value = e instanceof Error ? e.message : '停用失败'
  } finally {
    disableBusy.value = false
  }
}

function clearJournal() {
  if (journalDialog.value?.open) return
  journalRequest++
  journalFor.value = null
  journal.value = []
  journalLoading.value = false
}

function openTransfer() {
  if (active.value.length < 2) {
    error.value = '至少需要两个账户才能转账，请先新增账户'
    return
  }
  transferOpen.value = true
}

watch([() => route.query.reminder, () => route.query.statement, loading], async ([target, statementId, busy]) => {
  if (busy || error.value) return
  if (target === 'stocks' && investmentDialog.value) {
    allocationGroup.value = 'equity'
    openInvestments('stocks')
  } else if (target === 'credit' && debtDialog.value) {
    if (typeof statementId === 'string' && !statements.value.some(row => row.id === statementId)) {
      await loadStatements(true)
      if (route.name !== 'assets' || route.query.statement !== statementId) return
    }
    const selected = statements.value.find(row => row.id === statementId)
    focusedStatement.value = selected?.id
    if (!debtDialog.value.open) debtDialog.value.showModal()
    if (selected) {
      await nextTick()
      const row = Array.from(debtDialog.value?.querySelectorAll<HTMLElement>('[data-bank-statement]') ?? [])
        .find(row => row.dataset.bankStatement === selected.id)
      row?.scrollIntoView({ block: 'center' })
    }
  } else if (target === 'dividend' && investments.value?.dividend_reminders?.length) {
    allocationGroup.value = 'equity'
    await nextTick()
    if (!dividendSection.value) return
    dividendSection.value.scrollIntoView({ block: 'center' })
    dividendSection.value.focus({ preventScroll: true })
  } else return
  const query = { ...route.query }
  delete query.reminder
  if (target === 'credit') delete query.statement
  void router.replace({ query })
}, { flush: 'post' })
watch(useEntrySheet().savedTick, () => {
  if (assetsActive.value) void load(investmentPage.value, investmentOrder.value, investmentQuery.value, investmentSize.value, true)
})
let deactivated = false
onMounted(() => {
  void load()
})
watch([investmentOpen, investmentTab], ([open, tab]) => {
  if (open && tab === 'stocks') stockVisited.value = true
})
onDeactivated(() => {
  assetsActive.value = false
  investmentDialog.value?.close()
  deactivated = true
})
onActivated(() => {
  assetsActive.value = true
  if (!deactivated) return
  deactivated = false
  void load(investmentPage.value, investmentOrder.value, investmentQuery.value, investmentSize.value, true)
})
</script>

<template>
  <section class="page assets-page">
    <header class="page-head">
      <div>
        <h1 class="page-title">资产</h1>
      </div>
      <button v-if="canWrite" type="button" class="btn-primary add-account" @click="openCreate">
        <Plus :size="17" aria-hidden="true" /> 新增账户
      </button>
    </header>

    <section class="card networth-card" aria-label="净资产">
      <p class="networth-label">净资产 <span class="networth-label-note">含投资市值</span></p>
      <p class="networth-amount" data-testid="net-worth">{{ formatMinor(netWorth) }}</p>
      <div class="asset-mix" aria-hidden="true" v-if="assetsTotal > 0">
        <span class="asset-mix-cash" :style="{ width: `${cashShare}%` }"></span>
        <span class="asset-mix-invest" :style="{ width: `${investmentShare}%` }"></span>
      </div>
      <div class="networth-split">
        <div><span>现金</span><strong>{{ formatMinor(cashTotal) }}</strong></div>
        <div><span>投资</span><strong>{{ formatMinor(investmentTotal) }}</strong></div>
        <div><span>负债</span><strong>{{ formatMinor(liabilitiesTotal) }}</strong></div>
      </div>
      <p class="networth-note">投资是导入的估值快照，不是复式账余额。</p>
    </section>

    <AssetAllocation v-if="session.me.value?.household_id && investments && !error"
      v-model:active-group="allocationGroup" :scope="String(session.me.value.household_id)"
      :accounts="cashAccounts" :revision="allocationRevision" @holding="holdingDialog?.open($event)">
      <template #fixed-actions>
        <button type="button" class="btn-quiet" aria-haspopup="dialog" @click="openInvestments('wealth')">
          稳健理财筛选 <ChevronRight :size="16" aria-hidden="true" />
        </button>
      </template>
      <template #fixed>
        <PropertyPanel :can-write="canWrite" @booked="load()" />
      </template>
      <template #equity>
      <section class="card asset-detail-trigger">
        <button type="button" class="investment-summary-trigger" aria-haspopup="dialog"
        aria-label="查看投资详情" data-repeat-click @click="openInvestments()">
        <span class="asset-detail-heading">投资资产 <ChevronRight :size="18" aria-hidden="true" /></span>
        <span v-if="investments.account_count" class="asset-detail-metrics">
          <span><span>总市值</span><strong>{{ formatMinor(investmentTotal) }}</strong></span>
          <span><span>累计收益 · <b :class="returnTone(investments.total_return_minor)">{{ formatBasisPoints(investments.total_return_bp) }}</b></span>
            <strong :class="returnTone(investments.total_return_minor)">{{ formatMinor(investments.total_return_minor) }}</strong></span>
          <span><span>股息</span><strong>{{ formatMinor(investments.total_dividends_minor) }}</strong></span>
        </span>
        </button>
        <button v-if="investmentAccounts.length" type="button" class="btn-quiet investment-open"
          @click="investmentEditor?.edit()">＋ 建仓</button>
        <button v-if="canWrite && cashAccounts.length && investmentAccounts.some(a => a.status === 'active')"
          type="button" class="btn-quiet" aria-haspopup="dialog" @click="investmentTransfer?.open()">投资转账</button>
        <div class="investment-search-row">
          <label class="investment-search">
            <Search :size="16" aria-hidden="true" />
            <input v-model="investmentQuery" type="search" maxlength="50" placeholder="按名称或代码搜索"
              aria-label="按名称或代码搜索投资" @input="onInvestmentSearch" @search="onInvestmentSearch" />
          </label>
          <span v-if="investmentQuery" class="investment-search-count" role="status">{{ investments.holding_count }} 项匹配</span>
          <button v-if="investmentQuery" type="button" class="icon-btn" aria-label="清除投资搜索"
            @click="investmentQuery = ''; load(1)"><X :size="16" aria-hidden="true" /></button>
        </div>
        <div v-if="investments.dividend_reminders?.length" ref="dividendSection" class="dividend-reminders" tabindex="-1">
          <strong>待确认分红</strong>
          <div class="record-table-scroll"><table class="record-table" aria-label="待确认分红">
            <thead><tr><th>标的</th><th>登记日</th><th>预计税前</th><th v-if="canWrite">操作</th></tr></thead>
            <tbody><tr v-for="reminder in investments.dividend_reminders" :key="reminder.id">
              <th data-label="标的" scope="row">{{ reminder.name }} · {{ reminder.symbol }}</th>
              <td data-label="登记日">{{ reminder.record_on }}</td><td data-label="预计税前" class="record-number">{{ formatMinor(reminder.expected_minor) }}</td>
              <td data-label="操作" v-if="canWrite"><button type="button" class="btn-quiet" @click="investmentEditor?.recordDividend(reminder)">记录分红</button></td>
            </tr></tbody>
          </table></div>
        </div>
        <div v-if="investments.page_items"
          class="investment-list-controls">
          <div class="investment-sort-actions">
            <button type="button" class="btn-quiet investment-sort" :disabled="loading"
              :aria-pressed="investmentOrder !== 'dividend_desc'"
              @click="load(1, investmentOrder === 'desc' ? 'asc' : 'desc')">
              <component :is="investmentOrder === 'asc' ? ArrowUpNarrowWide : ArrowDownWideNarrow" :size="17" aria-hidden="true" />
              {{ investmentOrder === 'asc' ? '收益率从低到高' : '收益率从高到低' }}
            </button>
            <button type="button" class="btn-quiet investment-sort" :disabled="loading"
              :aria-pressed="investmentOrder === 'dividend_desc'" @click="load(1, 'dividend_desc')">
              <ArrowDownWideNarrow :size="17" aria-hidden="true" /> 股息率从高到低
            </button>
          </div>
          <PageControls :page="investmentPage" :size="investmentSize" :pages="investmentPages" :busy="loading" @change="(page, size) => load(page, investmentOrder, investmentQuery, size)" />
        </div>
        <p v-if="investmentQuery && !investmentHoldings.length && investments.page_items && !loading" class="group-empty">
          没有匹配「{{ investmentQuery }}」的持仓。</p>
        <div v-if="investmentHoldings.length" class="record-table-scroll">
          <table class="record-table" aria-label="投资持仓明细">
            <thead><tr><th>标的</th><th>市值 / 净值</th><th>收益</th><th>数量</th><th>分红 / 股息率</th><th v-if="canWrite">操作</th></tr></thead>
            <tbody><tr v-for="{ key, holding, account, wealth } in investmentHoldings" :key="key" class="investment-holding">
              <th data-label="标的" scope="row"><button type="button" class="record-link holding-detail-link"
                :aria-label="`查看 ${holding.name} 交易记录`" @pointerenter="prefetchHoldingOperations(holding.id)" @focus="prefetchHoldingOperations(holding.id)" @click="holdingDialog?.open(holding.id)">{{ holding.name }}</button><small>{{ holding.symbol }}</small></th>
              <td data-label="市值 / 净值" class="record-number">{{ formatMinor(holding.market_value_minor) }}</td>
              <td data-label="收益" class="record-number" :class="returnTone(holding.total_return_minor)">
                {{ formatMinor(holding.total_return_minor) }}<small>{{ formatBasisPoints(holding.total_return_bp) }}</small>
                <small v-if="wealth">30 日年化 {{ formatBasisPoints(holding.annual_returns?.at(-1)?.bp) }}</small>
              </td>
              <td data-label="数量" class="holding-quantity"><small>{{ wealth ? '份额' : '股数' }}</small><strong>{{ formatCompactQuantity(holding.quantity_micros) }}</strong></td>
              <td data-label="分红 / 股息率"><button type="button" class="holding-yield" aria-haspopup="dialog" :aria-label="`查看 ${holding.name} 股息率`"
              @click="yieldDialog?.open(holding)">
              <small class="holding-yield-label">累计分红 · 总股息率</small>
              <strong class="holding-yield-desktop">{{ formatMinor(holding.observed_dividends_minor ?? holding.dividends_minor) }} · {{ formatDividendYield(holding.recorded_dividend_yield_bp) }}</strong>
              <small v-if="holding.dividend_years?.length"><span class="holding-yield-label">{{ holding.dividend_years[0].year }} 年 </span>{{ formatMinor(holding.dividend_years[0].dividends_minor) }} · {{ formatDividendYield(holding.dividend_years[0].yield_bp) }}</small>
              <small v-if="holding.manual_dividend_yield_bp != null" class="holding-yield-desktop"><span>手动 </span>{{ formatDividendYield(holding.manual_dividend_yield_bp) }}</small>
              <small v-if="!holding.dividend_years?.length" class="holding-yield-unavailable">—</small>
            </button></td>
              <td data-label="操作" v-if="canWrite"><button v-if="canWrite" type="button" class="btn-quiet holding-edit" aria-haspopup="dialog"
              :aria-label="`编辑 ${holding.name} ${holding.symbol} · ${account.name}`"
              @pointerenter="prefetchHoldingOperations(holding.id)" @focus="prefetchHoldingOperations(holding.id)" @click="investmentEditor?.edit(account, holding)">编辑</button></td>
            </tr></tbody>
          </table>
        </div>
      </section>
      </template>
      <template #cash>
        <section class="card assets-group" aria-label="现金账户">
          <header class="group-head"><h2>现金账户</h2><span>{{ cashAccounts.length }} 个</span></header>
          <div v-if="cashAccounts.length" class="asset-account-icons">
            <AccountRow v-for="account in cashAccounts" :key="account.id" :account="account"
              data-repeat-click aria-haspopup="dialog" @select="openJournal(account)" />
          </div>
          <p v-if="!cashAccounts.length" class="group-empty">还没有现金账户</p>
        </section>

      </template>
    </AssetAllocation>

    <CashFlowTrend v-if="plan?.cash_flow && cashAccounts.length && !error" :trend="plan.cash_flow" :preference-scope="cashFlowScope"
      :today="plan.today" :accounts="cashAccounts" :unconfigured="plan.unconfigured_cards" :member-id="session.me.value?.member_id" />

    <template v-if="investments && !error">
      <DividendYieldDialog ref="yieldDialog" :can-write="canWrite" @saved="load()" />
      <InvestmentTransfer ref="investmentTransfer" :accounts="investmentAccounts" :cash-accounts="cashAccounts"
        @saved="onInvestmentTransferSaved" />
      <InvestmentEditor ref="investmentEditor" :accounts="investmentAccounts" :cash-accounts="cashAccounts" @saved="load" />
      <HoldingDetailDialog ref="holdingDialog" :can-write="canWrite" :cash-accounts="cashAccounts" @saved="load" />
      <dialog ref="investmentDialog" class="asset-detail-dialog" aria-label="投资详情" @close="investmentOpen = investmentDialog?.open ?? false">
        <header class="investment-dialog-head">
          <h2 class="section-title">投资详情</h2>
          <div v-sliding-highlight="'.segmented-btn'" class="segmented investment-tabs" role="group" aria-label="投资视图" data-repeat-click>
            <button type="button" class="segmented-btn" :class="{ active: investmentTab === 'overview' }"
              :aria-pressed="investmentTab === 'overview'" @click="investmentTab = 'overview'">总览</button>
            <button type="button" class="segmented-btn" :class="{ active: investmentTab === 'stocks' }"
              :aria-pressed="investmentTab === 'stocks'" @click="investmentTab = 'stocks'">股票</button>
            <button type="button" class="segmented-btn" :class="{ active: investmentTab === 'wealth' }"
              :aria-pressed="investmentTab === 'wealth'" @click="investmentTab = 'wealth'">稳健理财</button>
          </div>
          <button v-if="canWrite && cashAccounts.length && investmentAccounts.some(a => a.status === 'active')"
            type="button" class="btn-quiet" aria-haspopup="dialog"
            @click="investmentTransfer?.open(undefined, investmentTab === 'stocks')">投资转账</button>
          <form method="dialog">
            <button type="submit" class="icon-btn" aria-label="关闭投资详情"><X :size="20" aria-hidden="true" /></button>
          </form>
        </header>
        <WealthScreen v-show="investmentTab === 'wealth'" :active="investmentOpen && investmentTab === 'wealth'" :scope="stockScope" :key="stockScope" />
        <InvestmentPanel v-if="investmentTab === 'overview'" :overview="investmentDetails ?? investments" :can-write="canWrite" :cash-accounts="cashAccounts" :stock-details="stockMonitor?.details" @saved="load" @detail="holdingDialog?.open($event)" />
        <section v-if="investmentTab === 'overview' && investments.page_items" class="investment-history" aria-label="投资流水">
          <h3 class="section-title">投资流水</h3>
          <p v-if="investmentHistoryError" role="alert">{{ investmentHistoryError }}
            <button type="button" class="btn-quiet" @click="loadInvestmentDetails()">重试</button>
          </p>
          <p v-else-if="investmentHistoryBusy" role="status">正在加载投资流水…</p>
          <p v-else-if="!investmentDetails?.history?.length">暂无投资流水。</p>
          <div v-else class="record-table-scroll"><table class="record-table" aria-label="投资流水明细">
            <thead><tr><th>日期</th><th>账户</th><th>类型</th><th>备注</th><th class="record-number">金额</th></tr></thead>
            <tbody><tr v-for="item in investmentDetails?.history" :key="item.id">
              <td data-label="日期">{{ item.on }}</td><td data-label="账户">{{ item.account }}</td><td data-label="类型">{{ investmentHistoryLabel[item.kind] }}</td>
              <td data-label="备注">{{ item.note || '—' }}</td>
              <td data-label="金额" class="record-number">{{ item.amount_minor > 0 ? '+' : '' }}{{ formatMinor(item.amount_minor) }}</td>
            </tr></tbody>
          </table></div>
          <PageControls v-if="investmentDetails" :page="investmentDetails.history_page ?? 1" :size="investmentHistorySize" :pages="investmentDetails.history_pages" :busy="investmentHistoryBusy" @change="loadInvestmentDetails" />
        </section>
        <StockMonitor v-if="stockVisited" ref="stockMonitor" v-show="investmentTab === 'stocks'" :key="stockScope" :overview="investmentDetails ?? investments" :scope="stockScope"
          :active="assetsActive && investmentOpen && investmentTab === 'stocks'" :details-active="assetsActive && investmentOpen" />
      </dialog>
    </template>

    <section v-if="!empty && !error" aria-label="信用卡账户">
      <button type="button" class="card asset-detail-trigger credit-trigger" aria-haspopup="dialog"
        aria-label="查看信用卡债务详情" data-repeat-click @click="debtDialog?.showModal()">
        <span class="asset-detail-heading">信用卡</span>
        <span v-if="plan?.cards.length" class="credit-upcoming">
          <span>近期待还</span>
          <strong>{{ plan.cards.some(card => card.next_due_on || card.configured) ? formatMinor(nextDueTotal) : '—' }}</strong>
        </span>
      </button>
      <dialog ref="debtDialog" class="asset-detail-dialog" aria-label="信用卡债务详情" @close="focusedStatement = undefined">
        <form method="dialog" class="asset-detail-controls">
          <button type="submit" aria-label="关闭信用卡债务详情"><X :size="20" aria-hidden="true" /></button>
        </form>
        <section class="card credit-overview" aria-label="信用卡与债务概览">
          <h2 class="section-title">信用卡</h2>
          <div v-if="visibleCreditAccounts.length" class="asset-account-icons">
            <AccountRow v-for="account in visibleCreditAccounts" :key="account.id" :account="account"
              data-repeat-click aria-haspopup="dialog" @select="openJournal(account)" />
          </div>
          <p v-if="!visibleCreditAccounts.length" class="group-empty">还没有信用卡账户</p>
          <template v-if="plan?.cards.length">
            <div class="asset-detail-metrics">
              <span><span>各卡下次应还合计</span><strong>{{ formatMinor(nextDueTotal) }}</strong></span>
              <span><span>{{ plan.complete || plan.cash_needed_minor === null ? '发薪日前需准备' : '发薪日前已知需准备' }}</span>
                <strong>{{ formatMinor(plan.cash_needed_minor) }}</strong></span>
              <span><span>可用现金</span><strong>{{ formatMinor(plan.cash_available_minor) }}</strong></span>
            </div>
            <div class="asset-detail-items">
              <span v-for="card in repaymentCards" :key="card.account_id" class="asset-detail-item repayment-item"
                >
                <span><strong>{{ card.name }}</strong></span>
                <span v-if="card.overdue_minor > 0 || card.next_due_on || card.unverified_debt_minor" class="repayment-values">
                  <span v-if="card.overdue_minor > 0" class="repayment-overdue"><small>已逾期</small><strong>{{ formatMinor(card.overdue_minor) }}</strong></span>
                  <span v-if="card.next_due_on"><small>{{ card.next_due_on === plan.today ? '今日到期' : dateLabel(card.next_due_on) + ' 到期' }}</small>
                    <strong>{{ formatMinor(card.next_due_minor) }}</strong></span>
                  <span v-if="card.unverified_debt_minor"><small>历史账目待核对</small>
                    <strong>{{ formatMinor(card.unverified_debt_minor) }}</strong></span>
                </span>
                <small v-else>{{ card.configured ? '暂无未到期应还' : '未设置账单日或还款日' }}</small>
              </span>
            </div>
          </template>
        </section>
        <CreditDebtPanel v-if="plan?.cards.length" :plan="{ ...plan, cards: repaymentCards }" :can-write="canWrite"
          :statements="statements" :statements-failed="statementsFailed" :placeholder-busy="placeholderBusy" :focused-statement="focusedStatement"
          :can-repay="cashAccounts.length > 0" @repay="openRepayment"
          @configure="openConfigure" @placeholder="askPlaceholder" @details="openDetails" @reconcile="openReconciliation" />
      </dialog>
    </section>

    <div v-if="session.me.value?.household_id && investments && !error" id="other-assets-placement"></div>

    <p v-if="error" class="inline-error" role="alert">
      {{ error }}
      <button type="button" class="error-retry" @click="load()">重试</button>
    </p>
    <AppSkeleton v-if="loading" variant="cards" :rows="3" />

    <template v-if="!empty && !error">
      <button v-if="canWrite && active.length >= 2" type="button" class="transfer-entry" @click="openTransfer">
        <ArrowLeftRight :size="18" aria-hidden="true" /> 行内转账
      </button>
      <p v-else-if="canWrite" class="transfer-hint">新增两个现金/信用卡账户后即可在账户之间转账。</p>
    </template>

    <EmptyState v-if="empty" title="还没有资产账户" hint="先创建一个现金账户，或导入证券/理财账户。"
      :action-label="canWrite ? '新增账户' : ''" @action="openCreate" />

    <dialog ref="journalDialog" class="asset-detail-dialog journal-dialog" aria-label="账户流水" @close="clearJournal" @cancel="disableBusy && $event.preventDefault()">
      <div class="journal-heading">
        <header class="group-head">
          <div><h2>{{ journalFor?.name }}</h2>
            <small v-if="journalFor">{{ journalFor.kind === 'cash' ? '余额' : '账面余额' }} {{ formatMinor(journalFor.balance_minor) }}</small>
          </div>
          <div class="journal-actions">
            <button v-if="canWrite && journalFor?.kind === 'cash' && journalFor.status === 'active'" type="button"
              class="btn-quiet" :disabled="journalLoading || disableBusy" @click="balanceAccount = journalFor">调整余额</button>
            <button v-if="canWrite && journalFor?.kind === 'cash' && journalFor.status === 'active' && investmentAccounts.some(a => a.status === 'active')"
              type="button" class="btn-quiet" @click="investmentTransfer?.open(journalFor.id)">投资转账</button>
            <button v-if="canWrite && journalFor?.status === 'active'" type="button" class="btn-quiet"
              :disabled="disableBusy" @click="disableConfirm = !disableConfirm">停用</button>
            <button type="button" class="icon-btn" aria-label="关闭账户流水" :disabled="disableBusy" autofocus @click="journalDialog?.close()"><X :size="18" /></button>
          </div>
        </header>
        <div v-if="disableConfirm" class="journal-confirm">
          <span>停用后从账户列表隐藏，历史流水仍可查询。</span>
          <button type="button" class="btn-quiet" :disabled="disableBusy" @click="disableConfirm = false">取消</button>
          <button type="button" class="btn-primary" :disabled="disableBusy" @click="disableAccount">确认停用</button>
        </div>
        <p v-if="disableError" class="inline-error" role="alert">{{ disableError }}</p>
      </div>
      <div ref="journalScroll" class="journal-scroll">
        <p v-if="journalLoading" class="group-empty" role="status">正在加载流水…</p>
        <p v-else-if="journalError" class="inline-error" role="alert">{{ journalError }}
          <button type="button" class="btn-quiet" @click="loadJournalPage(journalRetryPage, journalRetrySize)">重试</button></p>
        <div v-else-if="journal.length"><table class="record-table" aria-label="账户流水明细">
          <thead><tr><th>日期</th><th>备注</th><th class="record-number">金额</th></tr></thead>
          <tbody><tr v-for="row in journal" :key="row.id">
            <td data-label="日期">{{ row.occurred_on }}</td>
            <td data-label="备注" class="journal-note"><strong>{{ journalLabel(row) }}</strong><small v-if="row.note">{{ row.note }}</small></td>
            <td data-label="金额" class="record-number">{{ formatMinor(row.change_minor ?? row.amount_minor ?? 0) }}</td>
          </tr></tbody>
        </table></div>
        <p v-else class="group-empty">暂无账户流水</p>
      </div>
      <PageControls class="journal-pagination" aria-label="流水分页" v-if="journalPages !== undefined" :page="journalPage" :size="journalSize" :pages="Math.max(1, journalPages)" :busy="journalLoading" @change="loadJournalPage" />
    </dialog>

    <CashBalanceAdjustment v-if="balanceAccount" :account="balanceAccount"
      @close="balanceAccount = undefined" @saved="onBalanceAdjusted" />
    <SurfaceTransition>
      <AccountForm v-if="formOpen" :account="formAccount" @close="closeForm" @saved="load" />
    </SurfaceTransition>
    <SurfaceTransition>
      <TransferForm v-if="repayment" :accounts="cashAccounts" :repayment="repayment" @close="repayment = undefined" @saved="load" />
      <TransferForm v-else-if="transferOpen" :accounts="active" @close="transferOpen = false" @saved="load" />
    </SurfaceTransition>
    <StatementReconciliation v-if="reconcileAccount && plan" :account="reconcileAccount"
      :today="plan.today" :initial-period-end="reconcilePeriod"
      :statements="statements.filter(item => item.account_id === reconcileAccount?.id)" :scope="stockScope"
      :can-write="canWrite" :statements-failed="statementsFailed" @close="reconcileAccount = undefined" @saved="load()" />
    <SurfaceTransition>
      <StatementDetailImport v-if="detailCard" :account-id="detailCard.id" :card-name="detailCard.name"
        :statements="detailStatements" :initial-statement-id="detailCard.statementId" @close="detailCard = null" @imported="loadStatements(creditAccounts.length > 0)" />
    </SurfaceTransition>

    <ConfirmSheet :open="!!placeholderFor" title="生成待补明细流水？" :message="placeholderMessage"
      :detail="placeholderDetail" confirm-label="生成占位流水" cancel-label="取消"
      :busy="placeholderBusy" @confirm="confirmPlaceholder" @cancel="placeholderFor = null" />
  </section>
</template>

<style scoped>
.journal-dialog[open] {
  display: grid;
  grid-template-rows: auto minmax(0, 1fr) auto;
  height: min(760px, calc(100dvh - 24px));
  padding: 0;
}
.journal-heading { padding: 12px clamp(16px, 4vw, 24px) 8px; }
.journal-scroll { min-height: 0; overflow: auto; margin-inline: clamp(16px, 4vw, 24px); }
.journal-scroll th { position: sticky; inset-block-start: 0; z-index: 1; }
.journal-dialog .group-head { margin: 0; gap: 8px; flex-wrap: wrap; }
.journal-dialog .group-head h2 { min-width: 0; overflow-wrap: anywhere; }
.journal-confirm, .journal-pagination { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; padding-block: 8px; }
.journal-pagination { justify-content: space-between; padding: 8px clamp(16px, 4vw, 24px); border-top: 1px solid var(--border); }
.journal-note small { display: block; color: var(--muted); white-space: normal; overflow-wrap: anywhere; }
.journal-dialog .record-table { min-width: 0; }
.journal-dialog .record-table td:first-child, .journal-dialog .record-number { white-space: nowrap; }
.journal-actions { flex-shrink: 0; display: flex; align-items: center; gap: 6px; }
.investment-dialog-head {
  position: sticky;
  inset-block-start: 0;
  z-index: 1;
  display: grid;
  grid-template-columns: 1fr auto 1fr;
  align-items: center;
  gap: 8px;
  padding: 8px 12px;
  border-bottom: 1px solid var(--border);
  background: var(--bg);
}
.investment-dialog-head form { justify-self: end; }
.investment-tabs .segmented-btn { min-height: var(--touch-min); }
.investment-dialog-head + :is(.investment-panel, .stocks) { margin: 10px; }

.asset-detail-trigger {
  width: 100%;
  display: grid;
  gap: 12px;
  padding: 14px 16px;
  font: inherit;
  color: inherit;
  text-align: left;
  cursor: pointer;
}
.credit-trigger { grid-template-columns: 1fr auto; align-items: center; }
.credit-upcoming { display: flex; align-items: baseline; gap: 8px; color: var(--muted); font-size: 0.875rem; }
.credit-upcoming strong { color: var(--primary-deep); font-size: 1rem; font-variant-numeric: tabular-nums; }
.credit-overview { display: grid; gap: 14px; padding: 16px; }
.asset-detail-heading {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-weight: 700;
}
.asset-detail-metrics {
  display: flex;
  flex-wrap: wrap;
  gap: 10px 18px;
}
.asset-detail-metrics > span { display: grid; flex: 1 1 90px; gap: 4px; }
.asset-detail-metrics > span > span { color: var(--muted); font-size: 12px; }
.asset-detail-metrics strong { font-size: 15px; font-variant-numeric: tabular-nums; }
.asset-detail-metrics > span:first-child strong { font-size: 18px; }
.investment-summary-trigger {
  display: grid;
  gap: 12px;
  width: 100%;
  padding: 0;
  color: inherit;
  background: transparent;
  border: 0;
  text-align: start;
}
.investment-holding small { display: block; }
.holding-yield {
  min-width: 0;
  min-height: var(--touch-min);
  display: grid;
  align-content: center;
  gap: 2px;
  background: var(--primary-pale);
  color: var(--text);
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: 4px 6px;
}
.holding-yield .holding-yield-unavailable { display: none; }
@media (max-width: 480px) {
  .holding-yield .holding-yield-label,
  .holding-yield .holding-yield-desktop { display: none; }
  .holding-yield .holding-yield-unavailable { display: block; }
}
.investment-open { justify-self: start; }
.investment-search-row { display: flex; align-items: center; gap: 4px; }
.investment-search { flex: 1; min-width: 0; display: flex; align-items: center; gap: 6px; padding: 4px 10px; border: 1px solid var(--border); border-radius: 12px; background: var(--card); color: var(--muted); }
.investment-search input { flex: 1; min-width: 0; min-height: 38px; padding: 4px 0; border: 0; background: transparent; }
.investment-search input:focus-visible { outline: none; }
.investment-search-count { flex: none; color: var(--muted); font-size: 12px; }
.holding-detail-link { font-weight: 650; }
.holding-edit { min-height: var(--touch-min); padding-inline: 6px; white-space: nowrap; }
.investment-history { padding: 12px; }
.investment-history-row {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  padding: 8px 0;
  border-bottom: 1px solid var(--border);
}
.investment-history-row small { display: block; }
.dividend-reminders {
  display: grid;
  gap: 8px;
  margin-block: 12px;
}
.dividend-reminder {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.dividend-reminder small { display: block; }
.investment-list-controls {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 8px 12px;
  margin-block: 10px;
}
.investment-sort-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.investment-sort[aria-pressed="true"] {
  border-color: var(--primary);
}
.investment-sort, .investment-pagination, .investment-page-count {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}
.investment-pagination {
  gap: 2px;
  margin-inline-start: auto;
  padding-inline: 2px;
  border: 1px solid var(--border);
  border-radius: 999px;
}
.investment-pagination .icon-btn {
  min-width: var(--touch-min);
  min-height: var(--touch-min);
  border: 0;
  border-radius: 50%;
}
.investment-pagination .icon-btn:disabled { opacity: .38; }
.investment-page-count {
  justify-content: center;
  min-width: 3.5em;
  font-variant-numeric: tabular-nums;
}
.asset-detail-items { display: grid; }
.asset-detail-item {
  display: grid;
  grid-template-columns: minmax(0, 1.2fr) repeat(2, minmax(0, 1fr));
  gap: 8px 12px;
  align-items: center;
  border-top: 1px solid var(--border);
  padding-block: 8px;
  font-size: 13px;
}
.asset-detail-item:last-child { padding-bottom: 0; }
.asset-detail-item > span { display: grid; gap: 2px; overflow-wrap: anywhere; }
.asset-detail-item > :not(:first-child) { text-align: end; }
.asset-detail-item small { color: var(--muted); font-size: 11px; }
.repayment-overdue { background: #fff0ed; color: #a13b32; border-radius: 6px; padding: 2px 6px; }
.repayment-overdue small { color: inherit; font-weight: 700; }
.asset-detail-item .repayment-values { display: grid; gap: 4px; }
.asset-detail-item.repayment-item { grid-template-columns: minmax(0, 1fr) auto; }
.return-positive { color: #a04e43; }
.return-negative { color: #47705a; }
.asset-account-icons { display: flex; flex-wrap: wrap; gap: 8px; padding-block: 4px; }
.asset-detail-dialog {
  width: min(680px, calc(100% - 24px));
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
.asset-detail-dialog .info-line { margin: 0; padding: 12px 16px; }
.asset-detail-dialog::backdrop { background: rgb(45 32 24 / 45%); }
@media (max-width: 700px) {
  .asset-detail-metrics > span > span { font-size: 13px; }
  .asset-detail-item { font-size: 14px; }
  .asset-detail-item small { font-size: 12px; }
  .investment-search-count { font-size: 13px; }
  .investment-search input { font-size: 16px; }
}
.asset-detail-controls {
  position: sticky;
  top: 0;
  z-index: 1;
  display: flex;
  justify-content: flex-end;
  background: inherit;
}
.asset-detail-controls button {
  display: grid;
  place-items: center;
  width: 44px;
  height: 44px;
  border: 0;
  color: inherit;
  background: transparent;
  cursor: pointer;
}
</style>
