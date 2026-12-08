<script setup lang="ts">
import { computed, onActivated, onDeactivated, onMounted, ref } from 'vue'
import { ChevronLeft, ChevronRight } from 'lucide-vue-next'
import CategoryTile from '../components/CategoryTile.vue'
import DonutChart from '../components/DonutChart.vue'
import AppSkeleton from '../components/AppSkeleton.vue'
import EmptyState from '../components/EmptyState.vue'
import { api, type CategoryStat, type InvestmentOverview, type Summary } from '../services/api'
import { categoryInk } from '../services/categoryStyle'
import { formatBasisPoints, formatMinor, monthKey, monthLabel, monthRange, shiftMonth, yearRange } from '../services/format'

const kind = ref<'expense' | 'income'>('expense')
const investmentView = ref(false)
const period = ref<'month' | 'year' | 'range'>('month')
const month = ref(monthKey())
const year = ref(Number(monthKey().slice(0, 4)))
const summary = ref<Summary | null>(null)
const ranking = ref<CategoryStat[]>([])
const investments = ref<InvestmentOverview | null>(null)
const loading = ref(false)
const error = ref('')
const investmentLoading = ref(false)
const investmentError = ref('')
const switching = computed(() => loading.value || investmentLoading.value)
let requestId = 0
let investmentRequestId = 0
const rangeFrom = ref(monthRange(month.value)[0])
const rangeTo = ref(monthRange(month.value)[1])
const validRange = computed(() => !!rangeFrom.value && !!rangeTo.value && rangeFrom.value <= rangeTo.value)
let requested = { kind: kind.value, period: period.value, month: month.value, year: year.value, from: rangeFrom.value, to: rangeTo.value }

const periodLabel = computed(() => (period.value === 'month' ? monthLabel(month.value) : period.value === 'year' ? `${year.value}年` : summary.value ? `${summary.value.from} 至 ${summary.value.to}` : '所选期间'))
const total = computed(() => {
  if (summary.value) return kind.value === 'expense' ? summary.value.expense_minor : summary.value.income_minor
  return ranking.value.reduce((sum, item) => sum + item.amount_minor, 0)
})
const kindLabel = computed(() => (kind.value === 'expense' ? '支出' : '收入'))
const passiveLabel = computed(() => period.value === 'month' ? '本月被动收入' : period.value === 'year' ? '本年被动收入' : '期间被动收入')
const passiveCoverage = computed(() => {
  const data = summary.value
  if (!data?.passive_income?.covered || data.expense_minor <= 0) return null
  return Math.round(data.passive_income.profit_minor / data.expense_minor * 10000)
})
const centreLabel = computed(() => (period.value === 'month' ? `本月${kindLabel.value}` : period.value === 'year' ? `本年${kindLabel.value}` : `期间${kindLabel.value}`))
const empty = computed(() => !!summary.value && ranking.value.length === 0)
const investmentEmpty = computed(() => !!investments.value && investments.value.account_count === 0)
const investmentTotalMinor = computed(() => investments.value?.total_market_value_minor ?? 0)
const investmentDonut = computed<CategoryStat[]>(() => {
  const inv = investments.value
  if (!inv) return []
  const total = inv.total_market_value_minor
  return inv.by_kind.map(item => ({
    category_id: item.kind,
    name: item.label,
    emoji: '',
    amount_minor: item.market_value_minor,
    share_bp: total > 0 ? Math.round((item.market_value_minor / total) * 10000) : 0,
  }))
})
const maxAbsReturn = computed(() => {
  const values = investments.value?.top_holdings.map(item => Math.abs(item.total_return_minor)) ?? []
  return values.length ? Math.max(...values, 1) : 1
})
const shareOf = (item: CategoryStat) => {
  if (item.share_bp !== undefined && item.share_bp !== null) return Math.round(item.share_bp / 100)
  return total.value ? Math.round((item.amount_minor / total.value) * 100) : 0
}

function signedMinor(value: number): string {
  return `${value >= 0 ? '+' : '-'}${formatMinor(Math.abs(value))}`
}

function signedBasisPoints(value: number): string {
  return `${value >= 0 ? '+' : ''}${formatBasisPoints(value)}`
}

function tone(value: number): string {
  if (value > 0) return 'positive'
  if (value < 0) return 'negative'
  return 'flat'
}

function barWidth(value: number): string {
  return `${Math.max(2, Math.round((Math.abs(value) / maxAbsReturn.value) * 100))}%`
}

function kindShare(value: number): number {
  return investmentTotalMinor.value > 0 ? Math.round((value / investmentTotalMinor.value) * 10000) : 0
}

async function load(target = requested, silent = false) {
  if (investmentView.value) return
  requested = target
  const token = ++requestId
  if (!silent) loading.value = true
  error.value = ''
  try {
    const [from, to] = target.period === 'month' ? monthRange(target.month) : target.period === 'year' ? yearRange(target.year) : [target.from, target.to]
    const [summaryResult, rankingResult] = await Promise.all([
      api.summary(from, to, "passive_income"),
      api.categoryStats(from, to, target.kind),
    ])
    if (token !== requestId) return
    kind.value = target.kind
    period.value = target.period
    month.value = target.month
    year.value = target.year
    summary.value = summaryResult
    ranking.value = rankingResult.items
  } catch (e) {
    if (token === requestId && !silent) error.value = e instanceof Error ? e.message : '图表数据加载失败'
  } finally {
    if (token === requestId) loading.value = false
  }
}

async function loadInvestments(silent = false) {
  const token = ++investmentRequestId
  if (!silent) investmentLoading.value = true
  investmentError.value = ''
  try {
    const body = await api.investments(1)
    if (token !== investmentRequestId) return
    investments.value = body.investments
  } catch (e) {
    if (token === investmentRequestId && !silent) investmentError.value = e instanceof Error ? e.message : '投资收益加载失败'
  } finally {
    if (token === investmentRequestId) investmentLoading.value = false
  }
}

function showKind(next: 'expense' | 'income') {
  if (switching.value) return
  investmentView.value = false
  void load({ ...requested, kind: next })
}

function showInvestment() {
  if (switching.value) return
  investmentView.value = true
  void loadInvestments()
}

function shift(delta: number) {
  if (switching.value) return
  void load(requested.period === 'month'
    ? { ...requested, month: shiftMonth(requested.month, delta) }
    : { ...requested, year: requested.year + delta })
}

function setPeriod(next: 'month' | 'year' | 'range') {
  if (switching.value) return
  if (next === "range" && !validRange.value) return
  void load({ ...requested, period: next, from: rangeFrom.value, to: rangeTo.value })
}

let deactivated = false
onMounted(() => {
  void load()
})
onDeactivated(() => {
  deactivated = true
})
onActivated(() => {
  if (!deactivated) return
  deactivated = false
  if (investmentView.value) void loadInvestments(true)
  else void load(requested, true)
})
</script>

<template>
  <section class="page charts-page">
    <header class="page-head">
      <div>
        <h1 class="page-title">图表</h1>
      </div>
      <div v-if="!investmentView" class="chart-period">
        <div v-sliding-highlight="'.segmented-btn'" class="segmented small" role="group" aria-label="统计周期">
          <button type="button" class="segmented-btn" data-repeat-click :disabled="switching" :class="{ active: period === 'month' }" :aria-pressed="period === 'month'" @click="setPeriod('month')">月</button>
          <button type="button" class="segmented-btn" data-repeat-click :disabled="switching" :class="{ active: period === 'year' }" :aria-pressed="period === 'year'" @click="setPeriod('year')">年</button>
          <button type="button" class="segmented-btn" :disabled="switching || !validRange" :class="{ active: period === 'range' }" :aria-pressed="period === 'range'" @click="setPeriod('range')">自定义</button>
        </div>
      </div>
    </header>

    <div class="chart-controls">
      <div v-sliding-highlight="'.segmented-btn'" class="segmented" role="group" aria-label="统计类型">
        <button type="button" class="segmented-btn" data-repeat-click :disabled="switching" :class="{ active: !investmentView && kind === 'expense' }" :aria-pressed="!investmentView && kind === 'expense'" @click="showKind('expense')">支出</button>
        <button type="button" class="segmented-btn" data-repeat-click :disabled="switching" :class="{ active: !investmentView && kind === 'income' }" :aria-pressed="!investmentView && kind === 'income'" @click="showKind('income')">收入</button>
        <button type="button" class="segmented-btn" data-repeat-click :disabled="switching" :class="{ active: investmentView }" :aria-pressed="investmentView" @click="showInvestment">投资</button>
      </div>
      <div v-if="!investmentView && period !== 'range'" class="chart-nav" :aria-busy="loading">
        <button type="button" class="icon-btn" data-repeat-click :disabled="switching" :aria-label="period === 'month' ? '上个月' : '上一年'" @click="shift(-1)"><ChevronLeft :size="18" /></button>
        <span class="chart-period-label period-value" aria-live="polite">{{ periodLabel }}<span v-if="loading" class="spinner dark period-spinner" aria-hidden="true" /></span>
        <button type="button" class="icon-btn" data-repeat-click :disabled="switching" :aria-label="period === 'month' ? '下个月' : '下一年'" @click="shift(1)"><ChevronRight :size="18" /></button>
      </div>
    </div>

    <form v-if="!investmentView && period === 'range'" class="chart-controls" @submit.prevent="setPeriod('range')">
      <label>开始 <input v-model="rangeFrom" type="date" :max="rangeTo" required /></label>
      <label>结束 <input v-model="rangeTo" type="date" :min="rangeFrom" required /></label>
      <button type="submit" class="segmented-btn" :disabled="switching || !validRange">查询</button>
      <span aria-live="polite">{{ periodLabel }}</span>
    </form>

    <section v-if="!investmentView && summary?.passive_income" class="card passive-income-row" aria-label="被动收入">
      <span>{{ passiveLabel }} <strong>{{ summary.passive_income.covered ? signedMinor(summary.passive_income.profit_minor) : '—' }}</strong></span>
      <span>覆盖率 <strong>{{ passiveCoverage === null ? '—' : formatBasisPoints(passiveCoverage) }}</strong></span>
    </section>

    <p v-if="!investmentView && error" class="inline-error" role="alert">
      {{ error }}
      <button type="button" class="error-retry" @click="load()">重试</button>
    </p>
    <p v-if="investmentView && investmentError" class="inline-error" role="alert">
      {{ investmentError }}
      <button type="button" class="error-retry" @click="loadInvestments()">重试</button>
    </p>
    <AppSkeleton v-if="!investmentView && loading && !summary" variant="chart" />
    <AppSkeleton v-if="investmentView && investmentLoading" variant="chart" />

    <template v-if="!investmentView && summary && ranking.length">
      <section :key="kind + periodLabel" class="card chart-card flow-in" aria-label="分类占比环形图">
        <DonutChart :items="ranking" :total-minor="total" :center-label="centreLabel" />
      </section>

      <section :key="kind + periodLabel + '-ranking'" class="card chart-ranking flow-in" aria-label="分类排行">
        <h2 class="section-title">分类排行（{{ kindLabel }}）</h2>
        <div class="record-table-scroll"><table class="record-table" aria-label="分类排行明细">
          <thead><tr><th>排名</th><th>分类</th><th>金额</th><th>占比</th></tr></thead>
          <tbody><tr v-for="(item, index) in ranking" :key="item.category_id">
            <td data-label="排名">{{ index + 1 }}</td><th data-label="分类" scope="row"><span class="record-category">
              <CategoryTile :icon="item.emoji" :color="item.color" :index="index" :size="24" /> {{ item.name }}
            </span></th>
            <td data-label="金额" class="rank-amount record-number">{{ formatMinor(item.amount_minor) }}</td>
            <td data-label="占比"><span class="rank-bar-row">
              <span class="rank-track"><span class="rank-fill" :style="{ width: `${shareOf(item)}%`, background: categoryInk(item.color, index) }"></span></span>
              {{ formatBasisPoints(item.share_bp ?? shareOf(item) * 100) }}
            </span></td>
          </tr></tbody>
        </table></div>
      </section>
    </template>

    <EmptyState v-if="!investmentView && empty" :title="`${periodLabel}没有${kindLabel}数据`"
      hint="切换收入 / 支出，或换一个月份再看看。" />

    <template v-if="investmentView && !investmentLoading && !investmentError">
      <EmptyState v-if="investmentEmpty" title="还没有投资账户"
        hint="在资产页导入证券/理财账户和持仓后，这里会显示收益统计。" />

      <template v-if="investments && !investmentEmpty">
        <section class="card inv-monthly flow-in" aria-label="股票月度盈亏">
          <header class="inv-section-head"><h2 class="section-title">股票月度盈亏</h2></header>
          <p v-if="!investments.monthly?.length">暂缺连续估值，无法计算月度盈亏。</p>
          <div v-else class="record-table-scroll"><table class="record-table" aria-label="股票月度盈亏明细">
            <thead><tr><th>月份</th><th>估值截至</th><th>覆盖账户</th><th class="record-number">盈亏</th></tr></thead>
            <tbody><tr v-for="month in investments.monthly" :key="month.month">
              <th data-label="月份" scope="row">{{ month.month }}</th><td data-label="估值截至">{{ month.as_of }}</td>
              <td data-label="覆盖账户">{{ month.covered_accounts }}/{{ month.accounts }}</td>
              <td data-label="盈亏" class="record-number" :class="tone(month.profit_minor)">{{ signedMinor(month.profit_minor) }}</td>
            </tr></tbody>
          </table></div>
          <p class="inv-footnote">按证券账户权益变化扣除银证划转，包含清仓与仍持有标的。仅计入有连续估值的账户。</p>
        </section>
        <section class="card inv-summary flow-in" aria-label="投资收益总览">
          <header class="inv-summary-head">
            <div>
              <h2 class="section-title">投资收益</h2>
              <span>当前持仓累计 · 含已导入股息</span>
            </div>
            <strong class="inv-market">{{ formatMinor(investments.total_market_value_minor) }}</strong>
          </header>
          <div class="inv-metrics">
            <div><span>持仓市值</span><strong>{{ formatMinor(investments.total_holdings_value_minor) }}</strong></div>
            <div><span>历史成本</span><strong>{{ formatMinor(investments.total_cost_minor) }}</strong></div>
            <div><span>累计收益</span><strong :class="tone(investments.total_return_minor)">{{ signedMinor(investments.total_return_minor) }}</strong><small :class="tone(investments.total_return_bp)">{{ signedBasisPoints(investments.total_return_bp) }}</small></div>
            <div><span>股息</span><strong>{{ formatMinor(investments.total_dividends_minor) }}</strong><small>{{ formatBasisPoints(investments.total_dividend_yield_bp) }}</small></div>
          </div>
        </section>

        <div class="inv-chart-grid flow-in">
          <section class="card chart-card inv-donut-card" aria-label="证券与理财占比">
            <DonutChart :items="investmentDonut" :total-minor="investmentTotalMinor" center-label="投资市值" />
            <ul class="inv-legend">
              <li v-for="item in investments.by_kind" :key="item.kind">
                <span class="inv-legend-dot" :class="item.kind"></span>
                <span class="inv-legend-label">{{ item.label }}</span>
                <strong>{{ formatMinor(item.market_value_minor) }}</strong>
                <small>{{ formatBasisPoints(kindShare(item.market_value_minor)) }}</small>
              </li>
            </ul>
          </section>

          <section class="card inv-owners" aria-label="按成员收益">
            <header class="inv-section-head"><h2 class="section-title">按成员</h2><span>{{ investments.holding_count }} 项持仓</span></header>
            <div class="record-table-scroll"><table class="record-table" aria-label="按成员投资收益明细">
              <thead><tr><th>成员</th><th>持仓项</th><th>市值</th><th>累计收益</th><th>收益率</th><th>股息</th><th>股息率</th></tr></thead>
              <tbody><tr v-for="owner in investments.by_owner" :key="owner.owner_member_id">
                <th data-label="成员" scope="row">{{ owner.owner_name || '未分配' }}</th><td data-label="持仓项">{{ owner.holding_count }}</td>
                <td data-label="市值" class="record-number">{{ formatMinor(owner.market_value_minor) }}</td>
                <td data-label="累计收益" class="record-number" :class="tone(owner.return_minor)">{{ signedMinor(owner.return_minor) }}</td>
                <td data-label="收益率" class="record-number" :class="tone(owner.return_bp)">{{ signedBasisPoints(owner.return_bp) }}</td>
                <td data-label="股息" class="record-number">{{ formatMinor(owner.dividends_minor) }}</td>
                <td data-label="股息率" class="record-number">{{ formatBasisPoints(owner.dividend_yield_bp) }}</td>
              </tr></tbody>
            </table></div>
          </section>
        </div>

        <section class="card chart-ranking inv-ranking" aria-label="持仓收益排行">
          <header class="inv-section-head"><h2 class="section-title">持仓收益排行</h2><span>按累计收益（含股息）</span></header>
          <div class="record-table-scroll"><table class="record-table" aria-label="持仓收益排行明细">
            <thead><tr><th>排名</th><th>标的</th><th>账户</th><th>市值</th><th>累计收益</th><th>收益率</th><th>股息率</th></tr></thead>
            <tbody><tr v-for="(holding, index) in investments.top_holdings" :key="holding.id">
              <td data-label="排名">{{ index + 1 }}</td><th data-label="标的" scope="row">{{ holding.name }} · {{ holding.symbol }}</th><td data-label="账户">{{ holding.account_name }}</td>
              <td data-label="市值" class="record-number">{{ formatMinor(holding.market_value_minor) }}</td>
              <td data-label="累计收益" class="record-number" :class="tone(holding.total_return_minor)">{{ signedMinor(holding.total_return_minor) }}</td>
              <td data-label="收益率"><span class="rank-bar-row" :class="tone(holding.total_return_bp)">
                <span class="rank-track"><span class="rank-fill inv-rank-fill" :class="tone(holding.total_return_minor)" :style="{ width: barWidth(holding.total_return_minor) }"></span></span>
                {{ signedBasisPoints(holding.total_return_bp) }}
              </span></td>
              <td data-label="股息率" class="record-number">{{ formatBasisPoints(holding.dividend_yield_bp) }}</td>
            </tr></tbody>
          </table></div>
        </section>

        <p class="inv-footnote">收益口径：当前在持仓位的未实现收益 + 已导入股息；不含已卖出标的的历史已实现盈亏。投资市值为导入估值快照，不是复式账余额。</p>
      </template>
    </template>
  </section>
</template>

<style scoped>
.passive-income-row {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 4px 12px;
  flex-wrap: wrap;
  padding: 8px 14px;
  font-size: 0.875rem;
  font-variant-numeric: tabular-nums;
}
.passive-income-row > span { white-space: nowrap; }

.inv-summary { padding: 16px; display: grid; gap: 12px; }
.inv-summary-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; }
.inv-summary-head .section-title { margin: 0; }
.inv-summary-head span { display: block; margin-top: 3px; color: var(--muted); font-size: 11px; }
.inv-market { font-size: 20px; font-weight: 820; letter-spacing: -.4px; font-variant-numeric: tabular-nums; color: var(--primary-deep); white-space: nowrap; }
.inv-metrics { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; padding: 10px; border-radius: 14px; background: var(--soft); }
.inv-metrics div { display: grid; gap: 2px; min-width: 0; }
.inv-metrics span { color: var(--muted); font-size: 10px; }
.inv-metrics strong { font-size: 14px; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.inv-metrics small { color: var(--muted); font-size: 10px; font-variant-numeric: tabular-nums; }
.positive { color: #47705a; }
.negative { color: #a04e43; }
.flat { color: var(--muted); }
.inv-chart-grid { display: grid; grid-template-columns: minmax(0, .9fr) minmax(0, 1.1fr); gap: 12px; align-items: stretch; }
.inv-donut-card { display: grid; align-content: start; gap: 4px; }
.inv-legend { list-style: none; margin: 0; padding: 0 4px 4px; display: grid; gap: 6px; }
.inv-legend li { display: flex; align-items: center; gap: 6px; min-width: 0; font-size: 11px; }
.inv-legend-dot { flex: none; width: 8px; height: 8px; border-radius: 50%; background: var(--soft); }
.inv-legend-dot.security { background: #bed5da; }
.inv-legend-dot.wealth { background: #ecd5a8; }
.inv-legend-label { color: var(--muted); }
.inv-legend strong { margin-inline-start: auto; font-size: 11px; font-variant-numeric: tabular-nums; }
.inv-legend small { width: 42px; color: var(--muted); font-size: 10px; text-align: right; font-variant-numeric: tabular-nums; }
.inv-owners { padding: 16px; display: grid; align-content: start; gap: 10px; }
.inv-section-head { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; }
.inv-section-head .section-title { margin: 0; }
.inv-section-head span { color: var(--muted); font-size: 10px; }
.inv-owner-row { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 3px 10px; padding: 9px 0; border-top: 1px solid var(--border); }
.inv-owner-name { display: grid; gap: 2px; min-width: 0; }
.inv-owner-name strong { font-size: 13px; }
.inv-owner-name span { color: var(--muted); font-size: 10px; }
.inv-owner-return { display: grid; justify-items: end; gap: 2px; font-variant-numeric: tabular-nums; }
.inv-owner-return strong { font-size: 13px; }
.inv-owner-return span { font-size: 10px; }
.inv-owner-dividend { grid-column: 1 / -1; color: var(--muted); font-size: 10px; }
.inv-ranking { padding: 14px 16px 10px; }
.inv-rank-row { display: flex; gap: 10px; padding: 10px 0; border-bottom: 1px solid var(--border); }
.inv-rank-row:last-child { border-bottom: 0; }
.inv-rank-row .rank-name small { display: block; margin-top: 2px; color: var(--muted); font-size: 10px; font-weight: 500; }
.inv-rank-fill.positive { background: #88a98a; }
.inv-rank-fill.negative { background: #c58d82; }
.inv-rank-fill.flat { background: var(--soft); }
.inv-rank-meta { display: block; margin-top: 4px; color: var(--muted); font-size: 10px; }
.inv-footnote { margin: 0; color: var(--muted); font-size: 10px; line-height: 1.7; }
@media (max-width: 700px) {
  .inv-metrics { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .inv-chart-grid { grid-template-columns: minmax(0, 1fr); }
}
.inv-monthly { padding: 16px; }
.inv-month-list { list-style: none; padding: 0; margin: 0; }
.inv-month-list li { display: flex; justify-content: space-between; gap: 12px; padding: 8px 0; }
.inv-month-list small { display: block; }
@media (max-width: 700px) {
  .inv-summary-head span { font-size: 12px; }
  .inv-metrics span, .inv-metrics small { font-size: 12px; }
  .inv-metrics strong { font-size: 15px; }
  .inv-legend li, .inv-legend strong { font-size: 12px; }
  .inv-legend small { font-size: 11px; }
  .inv-section-head span { font-size: 11px; }
  .inv-owner-name span, .inv-owner-return span, .inv-owner-dividend { font-size: 11px; }
  .inv-rank-row .rank-name small, .inv-rank-meta, .inv-footnote { font-size: 11px; }
}

@media (max-width: 700px) {
  .inv-summary-head { flex-wrap: wrap; }
  .inv-market { font-size: 28px; white-space: normal; overflow-wrap: anywhere; }
  .inv-metrics strong, .inv-owner-return strong, .rank-amount { font-size: 18px; }
  .inv-metrics span, .inv-summary-head span { font-size: 14px; }
}
</style>
