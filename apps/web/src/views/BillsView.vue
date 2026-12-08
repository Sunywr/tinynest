<script setup lang="ts">
import SurfaceTransition from "../components/SurfaceTransition.vue"
import { computed, nextTick, onActivated, onBeforeUnmount, onDeactivated, onMounted, ref, shallowRef, watch } from 'vue'
import { CalendarDays, ChevronLeft, ChevronRight, Search, X } from 'lucide-vue-next'
import BudgetBar from '../components/BudgetBar.vue'
import BudgetEditor from '../components/BudgetEditor.vue'
import ConfirmSheet from '../components/ConfirmSheet.vue'
import DayGroupList from '../components/DayGroupList.vue'
import AppSkeleton from '../components/AppSkeleton.vue'
import EmptyState from '../components/EmptyState.vue'
import MonthCalendar from '../components/MonthCalendar.vue'
import { api, type AccountsOverview, type Budget, type Category, type DailyStat, type Summary, type Transaction } from '../services/api'
import { formatMinor, monthKey, monthLabel, monthRange, shiftMonth } from '../services/format'
import { useEntrySheet } from '../composables/useEntrySheet'
import { useSession } from '../composables/useSession'
import { useToast } from '../composables/useToast'

const session = useSession()
const entry = useEntrySheet()
const { toast, error: toastError } = useToast()

type InvestmentEditorComponent = typeof import('../components/InvestmentEditor.vue')['default']
const InvestmentEditor = shallowRef<InvestmentEditorComponent>()
const investmentEditor = ref<InstanceType<InvestmentEditorComponent>>()
const investmentData = ref<AccountsOverview>()
const openingInvestment = ref(false)

async function openInvestment() {
  if (openingInvestment.value) return
  openingInvestment.value = true
  try {
    const [data, editor] = await Promise.all([api.accountsOverview(), import('../components/InvestmentEditor.vue')])
    investmentData.value = data
    if (!investmentData.value.investments.accounts.length) {
      toastError('请先在资产中准备投资账户')
      return
    }
    InvestmentEditor.value = editor.default
    await nextTick()
    investmentEditor.value?.edit()
  } catch (error) {
    toastError(error instanceof Error ? error.message : '投资账户加载失败')
  } finally {
    openingInvestment.value = false
  }
}

const month = ref(monthKey())
const selectedDay = ref('')
const query = ref('')
const appliedQuery = ref('')
const categoryId = ref('')
const appliedCategoryId = ref('')
const categories = ref<Category[]>([])
const categoryError = ref('')
const searchOpen = ref(false)
const searchInput = ref<HTMLInputElement | null>(null)
const calendarOpen = ref(false)
const calendarMonth = ref(monthKey())
const summary = ref<Summary | null>(null)
const budget = ref<Budget | null>(null)
const items = ref<Transaction[]>([])
const nextCursor = ref<string | null>(null)
const daily = ref<DailyStat[]>([])
const loading = ref(false)
const loadingMore = ref(false)
const error = ref('')
const deleteTarget = ref<Transaction | null>(null)
const deleting = ref(false)
const budgetEditor = ref(false)
const syncBillDialog = ref<HTMLDialogElement>()
const syncBillTarget = ref<Transaction>()
const syncBillID = ref('')
const syncBillBusy = ref(false)
const syncBillError = ref('')

let requestId = 0
let searchTimer = 0
let requested = { month: month.value, day: '' }
let dailyRequest = 0
let requestedCalendarMonth = calendarMonth.value
const calendarLoading = ref(false)
const calendarError = ref('')

const range = computed<[string, string]>(() => (selectedDay.value ? [selectedDay.value, selectedDay.value] : monthRange(month.value)))
const expense = computed(() => summary.value?.expense_minor ?? 0)
const income = computed(() => summary.value?.income_minor ?? 0)
const balance = computed(() => summary.value?.balance_minor ?? income.value - expense.value)
const empty = computed(() => !loading.value && !error.value && items.value.length === 0)
const canWrite = computed(() => session.canWrite.value)
const emptyTitle = computed(() => {
  if (query.value.trim() || categoryId.value) return '没有匹配的流水'
  if (selectedDay.value) return '这一天还没有流水'
  return '本月还没有流水'
})

function shortTitle(tx: Transaction): string {
  if (tx.type === 'transfer') return `${tx.account_name || '账户'} → ${tx.to_account_name || '账户'}`
  return tx.note?.trim() || tx.category_name || (tx.type === 'income' ? '收入' : '支出')
}

async function loadDaily(target = requestedCalendarMonth) {
  requestedCalendarMonth = target
  const token = ++dailyRequest
  calendarLoading.value = true
  calendarError.value = ''
  try {
    const result = await api.dailyStats(target)
    if (token !== dailyRequest) return
    daily.value = result.days
    calendarMonth.value = target
  } catch {
    if (token === dailyRequest) calendarError.value = '日历数据加载失败，请重试'
  } finally {
    if (token === dailyRequest) calendarLoading.value = false
  }
}

async function load(target = requested, silent = false) {
  requested = target
  const token = ++requestId
  if (!silent) loading.value = true
  error.value = ''
  try {
    const keyword = query.value.trim()
    const category = categoryId.value
    const [from, to] = keyword ? [undefined, undefined] : target.day ? [target.day, target.day] : monthRange(target.month)
    const [monthly, budgetValue, list] = await Promise.allSettled([
      api.summary(...monthRange(target.month)),
      api.budget(target.month),
      api.transactions({ from, to, status: 'posted', q: keyword || undefined, category_id: category || undefined, limit: 100 }),
    ])
    if (token !== requestId) return
    if (monthly.status === 'rejected') throw monthly.reason
    if (budgetValue.status === 'rejected') throw budgetValue.reason
    if (list.status === 'rejected') throw list.reason
    month.value = target.month
    selectedDay.value = target.day
    appliedQuery.value = keyword
    appliedCategoryId.value = category
    summary.value = monthly.value
    budget.value = budgetValue.value
    items.value = list.value.items
    nextCursor.value = list.value.next_cursor
  } catch (e) {
    if (token === requestId && !silent) error.value = e instanceof Error ? e.message : '流水加载失败'
  } finally {
    if (token === requestId) loading.value = false
  }
}

async function loadMore() {
  if (!nextCursor.value || loadingMore.value || loading.value || error.value) return
  const token = requestId
  loadingMore.value = true
  try {
    const list = await api.transactions({
      from: appliedQuery.value ? undefined : range.value[0],
      to: appliedQuery.value ? undefined : range.value[1],
      status: 'posted',
      q: appliedQuery.value || undefined,
      category_id: appliedCategoryId.value || undefined,
      limit: 100, cursor: nextCursor.value,
    })
    if (token !== requestId) return
    items.value = [...items.value, ...list.items]
    nextCursor.value = list.next_cursor
  } catch (e) {
    if (token === requestId) error.value = e instanceof Error ? e.message : '加载更多失败'
  } finally {
    loadingMore.value = false
  }
}

function goMonth(delta: number) {
  if (loading.value) return
  void load({ month: shiftMonth(requested.month, delta), day: '' })
}

function backToThisMonth() {
  if (loading.value) return
  void load({ month: monthKey(), day: '' })
}

function toggleSearch() {
  searchOpen.value = !searchOpen.value
  if (searchOpen.value) {
    void nextTick(() => searchInput.value?.focus())
  } else if (query.value) {
    query.value = ''
  }
}

function closeSearch() {
  searchOpen.value = false
  query.value = ''
}

function closeCalendar() {
  calendarOpen.value = false
  dailyRequest += 1
}

function openCalendar() {
  if (calendarOpen.value) return closeCalendar()
  calendarOpen.value = true
  void loadDaily(month.value)
}

function selectDay(day: string) {
  if (loading.value || calendarLoading.value) return
  closeCalendar()
  void load({ month: day.slice(0, 7), day })
}

function clearDay() {
  if (loading.value || calendarLoading.value) return
  void load({ month: requested.month, day: '' })
}

function openCreate() {
  if (!canWrite.value) return
  entry.openEntry()
}

function openEdit(transaction: Transaction) {
  if (!canWrite.value) return
  entry.openEntry(transaction)
}

function openCopy(transaction: Transaction) {
  if (canWrite.value) entry.copyEntry(transaction)
}

async function loadCategories() {
  categoryError.value = ''
  try {
    categories.value = (await api.categories()).items
  } catch {
    categoryError.value = '分类加载失败'
  }
}

async function openSyncBills(transaction: Transaction) {
  if (!canWrite.value || syncBillBusy.value) return
  syncBillBusy.value = true
  syncBillID.value = ''
  syncBillError.value = ''
  try {
    const fresh = await api.transaction(transaction.id)
    if (fresh.pfm_sync?.state !== 'bill_required') {
      await load()
      return
    }
    syncBillTarget.value = fresh
    syncBillDialog.value?.showModal()
  } catch (error) {
    toastError(error instanceof Error ? error.message : '同步账单加载失败')
  } finally {
    syncBillBusy.value = false
  }
}

async function chooseSyncBill() {
  const transaction = syncBillTarget.value
  if (!transaction || !syncBillID.value || syncBillBusy.value) return
  syncBillBusy.value = true
  syncBillError.value = ''
  try {
    await api.chooseSyncBill(transaction.id, syncBillID.value)
    syncBillDialog.value?.close()
    toast('已选择账单，等待同步')
    await load()
  } catch (error) {
    syncBillError.value = error instanceof Error ? error.message : '选择失败，请刷新后重试'
  } finally {
    syncBillBusy.value = false
  }
}

function requestDelete(transaction: Transaction) {
  if (!canWrite.value) return
  deleteTarget.value = transaction
}

async function confirmDelete() {
  const target = deleteTarget.value
  if (!target || deleting.value) return
  deleting.value = true
  try {
    await api.deleteTransaction(target.id)
    toast('已删除，并生成冲正流水')
    deleteTarget.value = null
    await load()
  } catch (e) {
    toastError(e instanceof Error ? e.message : '删除失败，请重试')
  } finally {
    deleting.value = false
  }
}

watch(query, () => {
  window.clearTimeout(searchTimer)
  searchTimer = window.setTimeout(() => {
    void load({ ...requested, day: '' })
  }, 300)
})
watch(categoryId, () => {
  window.clearTimeout(searchTimer)
  void load()
})
let deactivated = false
let lastSavedTick = entry.savedTick.value

watch(entry.savedTick, () => {
  if (entry.savedTick.value && entry.savedTick.value !== lastSavedTick) {
    lastSavedTick = entry.savedTick.value
    void load(requested, true)
  }
})

onMounted(() => {
  void load()
  void loadCategories()
})
onDeactivated(() => {
  deactivated = true
})
onActivated(() => {
  if (!deactivated) return
  deactivated = false
  if (entry.savedTick.value !== lastSavedTick) {
    lastSavedTick = entry.savedTick.value
  }
  void load(requested, true)
})
onBeforeUnmount(() => {
  window.clearTimeout(searchTimer)
  requestId += 1
  dailyRequest += 1
})
</script>

<template>
  <section class="page bills-page">
    <header class="bills-head" :aria-busy="loading">
      <button type="button" class="icon-btn" data-repeat-click :disabled="loading" aria-label="上个月" @click="goMonth(-1)"><ChevronLeft :size="20" /></button>
      <button type="button" class="month-switch period-value" data-repeat-click :disabled="loading" :aria-label="`当前月份 ${monthLabel(month)}，回到本月`" @click="backToThisMonth">
        {{ monthLabel(month) }}<span v-if="loading" class="spinner dark period-spinner" aria-hidden="true" />
      </button>
      <button type="button" class="icon-btn" data-repeat-click :disabled="loading" aria-label="下个月" @click="goMonth(1)"><ChevronRight :size="20" /></button>
      <div class="head-actions">
        <button type="button" class="icon-btn" aria-label="搜索" :aria-expanded="searchOpen" @click="toggleSearch">
          <Search :size="20" />
        </button>
        <button type="button" class="icon-btn" data-bills-calendar-trigger aria-label="选择日期" :aria-expanded="calendarOpen" @click="openCalendar">
          <CalendarDays :size="20" />
        </button>
      </div>
    </header>

    <SurfaceTransition name="flow">
      <div v-if="searchOpen" class="bills-search">
        <label class="sr-only" for="bills-search-input">搜索备注或分类及标签</label>
        <input id="bills-search-input" ref="searchInput" v-model="query" type="search" placeholder="搜索全部日期的备注、分类或标签" />
        <button type="button" class="icon-btn" aria-label="关闭搜索" @click="closeSearch"><X :size="18" /></button>
      </div>
    </SurfaceTransition>

    <section class="bills-summary card" aria-label="本月汇总">
      <p class="summary-label">本月支出</p>
      <p class="summary-amount" data-testid="bills-expense">{{ formatMinor(expense) }}</p>
      <p class="summary-sub">
        收入 <strong>{{ formatMinor(income) }}</strong>
        <span aria-hidden="true">·</span>
        结余 <strong>{{ formatMinor(balance) }}</strong>
      </p>
      <p v-if="summary?.statement_adjustment_minor" class="summary-sub">
        含银行账单消费调整 {{ formatMinor(summary.statement_adjustment_minor) }}
      </p>
      <BudgetBar :budget="budget" :spent-minor="summary?.booked_expense_minor ?? expense" :editable="canWrite" @edit="budgetEditor = true" />
    </section>

    <div class="bills-toolbar">
      <span v-if="selectedDay" class="toolbar-chip">已筛选 {{ selectedDay }}
        <button type="button" aria-label="清除日期筛选" :disabled="loading" @click="clearDay">×</button>
      </span>
      <span v-if="appliedQuery" class="toolbar-chip">全部日期 · 「{{ appliedQuery }}」
        <button type="button" aria-label="清除搜索" @click="closeSearch">×</button>
      </span>
      <select v-model="categoryId" class="category-filter" aria-label="按分类筛选">
        <option value="">全部分类</option>
        <optgroup v-for="kind in (['expense', 'income'] as const)" :key="kind" :label="kind === 'expense' ? '支出' : '收入'">
          <option v-for="category in categories.filter(item => item.kind === kind)" :key="category.id" :value="category.id">
            {{ category.name }}
          </option>
        </optgroup>
      </select>
      <button v-if="categoryError" type="button" class="btn-quiet" @click="loadCategories">分类加载失败，重试</button>
      <button v-if="canWrite" type="button" class="btn-quiet" :disabled="openingInvestment" @click="openInvestment">建仓</button>
      <component :is="InvestmentEditor" v-if="InvestmentEditor" ref="investmentEditor" :accounts="investmentData?.investments.accounts"
        :cash-accounts="investmentData?.items.filter(account => account.kind === 'cash' && account.status === 'active') ?? []"
        @saved="toast('建仓已保存')" />
      <button v-if="canWrite" type="button" class="quick-add" @click="openCreate">＋ 记一笔</button>
    </div>

    <SurfaceTransition name="popover">
      <MonthCalendar v-if="calendarOpen" :month="calendarMonth" :selected="selectedDay" :days="daily"
       :loading="calendarLoading" :selection-disabled="loading" :error="calendarError"
        @update:month="loadDaily" @select="selectDay" @clear="clearDay" @close="closeCalendar" />
    </SurfaceTransition>

    <p v-if="error" class="inline-error bills-error" role="alert">
      {{ error }}
      <button type="button" class="error-retry" @click="load()">重试</button>
    </p>

    <AppSkeleton v-if="loading && !items.length" :rows="4" />

    <DayGroupList v-if="items.length" :items="items" :can-write="canWrite"
      @edit="openEdit" @copy="openCopy" @remove="requestDelete" @choose-bill="openSyncBills" />

    <Teleport to="body">
      <dialog ref="syncBillDialog" class="sync-bill-dialog card" aria-labelledby="sync-bill-title"
        @cancel="syncBillBusy && $event.preventDefault()">
        <h2 id="sync-bill-title">选择同步账单</h2>
        <p v-if="syncBillTarget">还款 {{ formatMinor(syncBillTarget.amount_minor) }}</p>
        <label v-if="syncBillTarget?.pfm_sync?.bill_candidates?.length">
          待还账单
          <select v-model="syncBillID" :disabled="syncBillBusy">
            <option value="" disabled>请选择</option>
            <option v-for="bill in syncBillTarget.pfm_sync.bill_candidates" :key="bill.id" :value="bill.id">
              {{ bill.due_on || '到期日待补' }} · 待还 {{ formatMinor(bill.remaining_minor) }} · #{{ bill.id }}
            </option>
          </select>
        </label>
        <p v-else>暂没有可承接该笔金额的同步账单。</p>
        <p v-if="syncBillError" role="alert">{{ syncBillError }}</p>
        <div class="sync-bill-actions">
          <button type="button" class="btn-quiet" :disabled="syncBillBusy" @click="syncBillDialog?.close()">关闭</button>
          <button type="button" class="btn-primary" :disabled="!syncBillID || syncBillBusy" @click="chooseSyncBill">
            确认同步
          </button>
        </div>
      </dialog>
    </Teleport>

    <EmptyState v-if="empty" :title="emptyTitle"
      :hint="categoryId ? '选择其他分类，或切换到全部分类。' : query.trim() ? '换个关键词试试，或清除搜索查看全部流水。' : '记下今天的第一笔，让每一笔都有迹可循。'"
      :action-label="canWrite && !query.trim() && !categoryId ? '记一笔' : ''" @action="openCreate" />

    <button v-if="nextCursor" type="button" class="load-more" :disabled="loading || loadingMore" @click="loadMore">
      {{ loadingMore ? '加载中…' : '加载更多' }}
    </button>

    <ConfirmSheet :open="!!deleteTarget" title="删除这笔流水？"
      :message="deleteTarget ? `将删除「${shortTitle(deleteTarget)}」${formatMinor(deleteTarget.amount_minor)}。` : ''"
      detail="删除不会抹掉历史：系统会生成一笔冲正流水抵消原记录，账目仍可追溯。"
      confirm-label="删除并冲正" cancel-label="取消" danger :busy="deleting"
      @confirm="confirmDelete" @cancel="deleteTarget = null" />

    <SurfaceTransition>
      <BudgetEditor v-if="budgetEditor" :month="month" @close="budgetEditor = false" @saved="load()" />
    </SurfaceTransition>
  </section>
</template>

<style scoped>
.category-filter { min-height: var(--touch-min); max-width: 100%; padding: 0 10px; border: 1px solid var(--border); border-radius: 12px; background: var(--card); color: var(--text); }
.sync-bill-dialog { width: min(420px, calc(100% - 32px)); padding: 20px; }
.sync-bill-dialog::backdrop { background: rgb(44 35 35 / 45%); }
.sync-bill-dialog h2, .sync-bill-dialog p { margin: 0 0 12px; }
.sync-bill-dialog label { display: grid; gap: 8px; }
.sync-bill-dialog select { min-height: 44px; width: 100%; }
.sync-bill-actions { display: flex; justify-content: flex-end; gap: 10px; margin-top: 16px; }
</style>
