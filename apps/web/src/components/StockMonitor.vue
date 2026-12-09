<script setup lang="ts">
import SurfaceTransition from "./SurfaceTransition.vue"
import { computed, ref, watch } from 'vue'
import StockPriceTrend from './StockPriceTrend.vue'
import { ChevronDown } from 'lucide-vue-next'
import { isStockCode, marketDate, type Position, type Preferences, type ResearchRow } from '../services/stockMarket'
import { positionCategories, positionFrom, useStockMonitor } from '../composables/useStockMonitor'
import type { InvestmentOverview } from '../services/api'
import { cyclical, strategyDefaults, strategyFields, strategyIds, strategyKeys, strategyLabels } from '../services/longTermStrategy'
import { portfolioFit, type PortfolioHolding } from '../services/opportunityPortfolio'

const props = defineProps<{ overview: InvestmentOverview; scope: string; active: boolean; detailsActive: boolean }>()
const money = new Intl.NumberFormat('zh-CN', { style: 'currency', currency: 'CNY' })
const quantity = new Intl.NumberFormat('zh-CN', { maximumFractionDigits: 4 })
const amount = (value: number | null) => value === null ? '—' : money.format(value)
const percent = (value: number | null) => value === null ? '—' : `${value.toFixed(2)}%`
const price = (value: number, code: string) => value.toFixed(monitor.isETF(code) ? 3 : 2)
const marketTime = (ts: string | null) => ts ? new Date(ts).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false }) : '时间待核验'

function snapshotCode(symbol: string) {
  const match = /^(?:(?:SH|SZ)[.:-]?)?(\d{6})(?:[.:-]?(?:SH|SZ))?$/i.exec(symbol.trim())
  return match && isStockCode(match[1]) ? match[1] : null
}

const snapshot = computed(() => {
  const grouped = new Map<string, { qty: number; totalCost: number; name: string }>()
  const holdings = props.overview.stock_positions ?? props.overview.accounts
    .filter(account => account.kind === 'security').flatMap(account => account.holdings)
  for (const holding of holdings) {
    const code = snapshotCode(holding.symbol)
    if (!code || holding.quantity_micros <= 0) continue
    const value = grouped.get(code) ?? { qty: 0, totalCost: 0, name: holding.name }
    value.qty += holding.quantity_micros / 1e6
    value.totalCost += holding.cost_minor / 100
    grouped.set(code, value)
  }
  return [...grouped].map(([code, value]) => positionFrom({
    code, name: value.name, qty: value.qty, cost: value.totalCost / value.qty,
  })!).filter(Boolean)
})
const snapshotCodes = computed(() => new Set(snapshot.value.map(row => row.code)))
const monitor = useStockMonitor(props.scope, () => snapshot.value, () => props.active, () => props.detailsActive)
const {
  positions, prefs, study, quoteMap, indexRows, details, quoteBusy, quoteNotice, storageNotice,
  scanBusy, scanNotice, scanProgress, signalClock, rules, allPositions, savePositions, savePreferences, addWatch,
  refresh, scanOpportunities, inspectOpportunity, markRead, trackedValuations, refreshTrackedValuation,
} = monitor
defineExpose({ details })

const manualRefreshing = ref(false)
const showRefreshProgress = computed(() =>
  manualRefreshing.value || (quoteBusy.value && !indexRows.value.length && !Object.keys(quoteMap.value).length),
)
async function refreshNow() {
  manualRefreshing.value = true
  try {
    await refresh()
  } finally {
    manualRefreshing.value = false
  }
}

const mode = ref('monitor')
const search = ref('')
const alertsOnly = ref(false)
const sortBy = ref('yield')
const warning = ref('')
const editor = ref<Position | null>(null)
const editingCode = ref('')
const confirmClear = ref(false)
const positionsAfterClear = computed(() => positions.value.filter(p => p.qty > 0 || snapshotCodes.value.has(p.code)))
const strategyDraft = ref(structuredClone(strategyDefaults))
const prefsDraft = ref({ ...prefs.value })
const selectedWatch = ref<string[]>([])
const pendingWatchRemoval = ref<string[]>([])
const removableWatch = computed(() => new Set(positions.value.filter(row => row.qty === 0 && !snapshotCodes.value.has(row.code)).map(row => row.code)))
const selectedCount = computed(() => selectedWatch.value.filter(code => removableWatch.value.has(code)).length)

function removeWatchSelection() {
  const codes = new Set(pendingWatchRemoval.value.filter(code => removableWatch.value.has(code)))
  if (!savePositions(positions.value.filter(row => !codes.has(row.code)))) return
  selectedWatch.value = selectedWatch.value.filter(code => !codes.has(code))
  pendingWatchRemoval.value = []
}

function openSettings() {
  prefsDraft.value = { ...prefs.value }
  for (const id of strategyIds) strategyDraft.value[id] = { ...strategyDefaults[id], ...prefs.value.long?.[id] }
}
const bulkDraft = ref('')
const researchKind = ref('all')
const expandedResearch = ref(false)
const fullResearch = ref(false)
const lookupCode = ref('')
const lookupBusy = ref(false)
const lookupError = ref('')
const lookupRow = ref<ResearchRow | null>(null)
watch(prefs, () => { lookupRow.value = null })

async function lookupResearch() {
  if (lookupBusy.value) return
  lookupError.value = ''
  lookupRow.value = null
  const code = lookupCode.value.trim()
  if (!isStockCode(code)) {
    lookupError.value = '请输入有效的沪深股票或 ETF 六位代码。'
    return
  }
  lookupBusy.value = true
  try {
    lookupRow.value = await inspectOpportunity(code)
  } catch {
    lookupError.value = '该标的行情暂不可用，请核对代码后重试。'
  } finally {
    lookupBusy.value = false
  }
}
const researchTabs = [
  { label: '全部', value: 'all' }, { label: '股票', value: 'stocks' }, { label: '长期核心', value: 'core' }, { label: '周期红利', value: 'cycle' },
  { label: '宽基 ETF', value: 'broad' }, { label: '行业 ETF', value: 'sector' },
]
const settings = [
  ['yieldMin', '股息率下限 %'], ['roeMin', 'ROE 下限 %'], ['peMax', 'PE 上限'], ['pbMax', 'PB 上限'],
  ['capMin', '市值下限（亿元）'], ['amountMin', '日均成交额下限（亿元）'], ['discount', '安全折扣 %'],
  ['fee', '佣金 %'], ['minFee', '最低佣金 ¥'], ['stamp', '卖出印花税 %'], ['transfer', '过户费 %'],
] as const satisfies readonly [Exclude<keyof Preferences, 'hideTop' | 'long'>, string][]

const series = computed(() => {
  // Re-evaluate stale labels even when the latest polling attempt fails.
  const now = signalClock.value
  return allPositions.value.map(p => {
  const q = quoteMap.value[p.code]
  const d = details.value[p.code] ?? {}
  const valuation = trackedValuations.value[p.code] ?? null
  return {
    p, q, d, valuation, range: rules.value.rangeOf(p, q ?? {}, d, valuation),
    status: rules.value.statusOf(p, q ?? {}, d, now, valuation),
    dividend: rules.value.annualDividend(p, d), yield: rules.value.yieldOf(p, q ?? {}, d),
    ttmYield: rules.value.ttmYieldOf(q ?? {}, d), breakeven: rules.value.breakeven(p),
    pnl: rules.value.pnl(p, q ?? {}),
  }
  })
})

const filtered = computed(() => {
  const term = search.value.trim().toLowerCase()
  return series.value.filter(({ p, q, status }) => {
    const byCategory = mode.value === 'monitor' || mode.value === 'holdings' && p.qty > 0
      || mode.value === 'watch' && !p.qty || mode.value === 'base' && p.base > 0
      || mode.value === 'dynamic' && p.qty > p.base
    return byCategory && (!alertsOnly.value || rules.value.isAlert(status))
      && `${p.code} ${p.name} ${q?.name ?? ''}`.toLowerCase().includes(term)
  }).sort((a, b) => rules.value.signalPriority(a.status) - rules.value.signalPriority(b.status)
    || (sortBy.value === 'pnl' ? (b.pnl.r ?? -Infinity) - (a.pnl.r ?? -Infinity)
      : sortBy.value === 'dividend' ? (b.dividend ?? -1) - (a.dividend ?? -1) : (b.yield ?? -1) - (a.yield ?? -1))
    || a.p.code.localeCompare(b.p.code))
})
const summary = computed(() => {
  const held = series.value.filter(row => row.p.qty > 0)
  const valued = held.filter(row => row.q)
  const dividendRows = held.filter(row => row.dividend !== null)
  const yieldRows = valued.filter(row => row.dividend !== null)
  const pnlRows = valued.filter(row => row.pnl.p !== null)
  const sum = <T,>(rows: T[], pick: (row: T) => number) => rows.reduce((total, row) => total + pick(row), 0)
  const yieldValue = sum(yieldRows, row => row.q!.price * row.p.qty)
  return [
    ['行情市值', amount(valued.length ? sum(valued, row => row.q!.price * row.p.qty) : null)],
    ['估计盈亏', amount(pnlRows.length ? sum(pnlRows, row => row.pnl.p!) : null)],
    ['参考年分红', amount(dividendRows.length ? sum(dividendRows, row => row.dividend!) : null)],
    ['组合股息率', percent(yieldValue ? sum(yieldRows, row => row.dividend!) / yieldValue * 100 : null)],
  ]
})

const allResearch = computed(() => [...study.value.stocks, ...(study.value.etf?.results ?? [])])
const held = computed(() => new Set(allPositions.value.filter(position => position.qty > 0).map(position => position.code)))
const tracked = computed(() => new Set(allPositions.value.map(row => row.code)))

const failedWatchRows = computed(() => {
  void signalClock.value
  if (scanBusy.value) return []
  const watched = new Set(positions.value.filter(position => position.qty === 0 && !held.value.has(position.code))
    .map(position => position.code))
  return allResearch.value.filter(row => watched.has(row.code) && row.gate && row.checked &&
    !row.eligible && isCurrent(row.type))
})

function researchState(row: ResearchRow, fit: boolean): { label: string; rank: number; risk?: boolean } {
  if (row.gate === 'REJECTED') return { label: held.value.has(row.code) ? '持仓风险拦截' : '风险拦截', rank: 0, risk: true }
  if (row.gate === 'WARNING') return { label: held.value.has(row.code) ? '持仓基本面复核' : '风险待复核', rank: 1, risk: true }
  if (!row.gate || !isCurrent(row.type) || scanBusy.value ||
    (row.type === 'stocks' && !row.longModels && !(row.industry && cyclical(row.industry))))
    return { label: '待复核', rank: 7 }
  if (!row.eligible) return row.checked
    ? { label: '不符合策略', rank: 8 }
    : { label: '资料待核验', rank: 7 }
  if (row.type !== 'stocks') {
    const current = quoteMap.value[row.code] ?? row.q
    if (!current || !row.range || rules.value.quoteUsable(current, 15 * 60000))
      return { label: 'ETF 技术位置待核验', rank: 7 }
    if (current.price < row.range.low) return { label: 'ETF 跌破技术区间 · 复核风险', rank: 6 }
    return { label: current.price <= row.range.high ? 'ETF 技术区间内 · 观察' : 'ETF 技术区间上方', rank: 6 }
  }
  const current = quoteMap.value[row.code] ?? row.q
  if (!current || rules.value.quoteUsable(current, 15 * 60000) || !row.range)
    return { label: row.longModels ? '长期观察 · 买入估值未通过或待核验' : '区间待复核', rank: 7 }
  if (current.price < row.range.low) return { label: '跌破区间 · 复核风险', rank: 6 }
  if (current.price <= row.range.high) {
    if (row.timingReasons?.length) return { label: '进入区间 · 时机待复核', rank: 4 }
    if (row.longModels && !fit) return { label: '长期观察 · 组合未通过或待核验', rank: 5 }
    const margin = row.financialPassed === true && row.dataVerified && row.range.high > row.range.low && current.price <= (row.range.low + row.range.high) / 2
    return { label: margin ? '高安全边际 · 区间内' : held.value.has(row.code) ? '增持观察' : '建仓观察', rank: margin ? 2 : 3 }
  }
  return current.price <= row.range.high * 1.05
    ? { label: '接近区间', rank: 5 }
    : { label: '等待进入区间', rank: 6 }
}

function priceSignal(row: ResearchRow & { lookup?: boolean }) {
  const q = row.lookup ? row.q : quoteMap.value[row.code] ?? row.q
  if (!q || rules.value.quoteUsable(q, 15 * 60000)) return '行情待核验'
  if (!row.range) return '参考区间待核验'
  if (q.price < row.range.low) return '跌破区间，复核风险'
  if (q.price > row.range.high) return '区间上方'
  return '区间内'
}

const portfolioHoldings = computed<PortfolioHolding[]>(() => {
  const byCode = new Map(allResearch.value.map(row => [row.code, row]))
  const values = new Map<string, number>()
  for (const account of props.overview.accounts) {
    if (account.kind !== 'security') continue
    for (const holding of account.holdings) {
      const code = snapshotCode(holding.symbol)
      if (code && holding.quantity_micros > 0 && holding.market_value_minor > 0)
        values.set(code, (values.get(code) ?? 0) + holding.market_value_minor / 100)
    }
  }
  return allPositions.value.filter(position => position.qty > 0).map(position => {
    const row = byCode.get(position.code)
    const q = quoteMap.value[position.code] ?? row?.q
    return {
      code: position.code,
      value: q && !rules.value.quoteUsable(q, 15 * 60000) ? q.price * position.qty : values.get(position.code) ?? null,
      industry: row?.industry ?? study.value.industries?.[position.code],
      returns: details.value[position.code]?.dailyReturns ?? row?.dailyReturns,
      exchange: monitor.isETF(position.code) ? undefined : position.code.startsWith('6') ? '沪' : '深',
    }
  })
})
const securityCash = computed(() => {
  const accounts = props.overview.accounts.filter(account => account.kind === 'security')
  return accounts.length && accounts.every(account => Number.isFinite(account.cash_minor))
    ? accounts.reduce((sum, account) => sum + account.cash_minor, 0) / 100 : null
})
const rankedResearch = computed(() => {
  void signalClock.value
  const rows = allResearch.value.map(row => {
    const fit = portfolioFit(row, portfolioHoldings.value, securityCash.value)
    return { ...row, state: researchState(row, fit.pass), validScreen: !!row.gate && !scanBusy.value && isCurrent(row.type),
      fit, industryRank: 0, lookup: false }
  }).sort((a, b) => a.state.rank - b.state.rank ||
    Number(b.financialPassed ?? b.eligible) - Number(a.financialPassed ?? a.eligible) ||
    Math.max(0, ...(b.longModels ?? []).filter(m => m.qualified).map(m => m.priorityScore ?? 0)) -
    Math.max(0, ...(a.longModels ?? []).filter(m => m.qualified).map(m => m.priorityScore ?? 0)) ||
    (b.dividendGrowth ?? -100) - (a.dividendGrowth ?? -100) ||
    Number(b.fit.pass) - Number(a.fit.pass) ||
    (b.fit.score ?? -1) - (a.fit.score ?? -1) ||
    (b.referenceYield ?? 0) - (a.referenceYield ?? 0) || a.code.localeCompare(b.code))
  const counts = new Map<string, number>()
  for (const row of rows) {
    if (!row.validScreen || !row.eligible || !row.industry) continue
    const group = (row.type === 'stocks' ? '股票/' : 'ETF/') + row.industry
    row.industryRank = (counts.get(group) ?? 0) + 1
    counts.set(group, row.industryRank)
  }
  return rows
})
const research = computed(() => rankedResearch.value.filter(row => researchKind.value === 'all' || researchKind.value === row.type ||
  (researchKind.value === 'core' && !!row.longModels) || (researchKind.value === 'cycle' && row.type === 'stocks' && !!row.industry && cyclical(row.industry))))
const visibleResearch = computed(() => fullResearch.value ? research.value : research.value.filter(row => row.industryRank <= 3))
const shownResearch = computed(() => {
  const rows = expandedResearch.value ? visibleResearch.value : visibleResearch.value.slice(0, 12)
  const row = lookupRow.value
  if (!row) return rows
  return [{ ...row, validScreen: false, state: { rank: 0, label: row.eligible ? '符合策略' : row.gate === 'REVIEW_REQUIRED' ? '待核验' : '未通过' },
    industryRank: 0, fit: portfolioFit(row, portfolioHoldings.value, securityCash.value), lookup: true },
  ...rows]
})
const scanStats = computed(() => {
  const rows = rankedResearch.value.filter(row => row.validScreen)
  const coverage = isCurrent('stocks') ? study.value.marketCoverage : null
  const distribution = new Map<string, number>()
  for (const row of rows) {
    if (!row.eligible) continue
    const name = row.type === 'stocks' ? row.industry ?? '行业待核验' : 'ETF · ' + (row.industry ?? '主题待核验')
    distribution.set(name, (distribution.get(name) ?? 0) + 1)
  }
  return {
    coverage, distribution: [...distribution],
    financial: rows.filter(row => row.financialPassed).length,
    valuation: rows.filter(row => row.valuationPassed).length,
    fit: rows.filter(row => row.eligible && row.fit.pass).length,
    final: rows.filter(row => row.type === 'stocks' && row.industryRank > 0 && row.eligible && row.fit.pass && row.state.rank <= 3 && row.financialPassed === true && !!row.longModels).length,
  }
})
const available = computed(() => visibleResearch.value.filter(row => !tracked.value.has(row.code)
  && !row.state.risk && (row.eligible || !row.checked || !isCurrent(row.type))))
const qualified = computed(() => available.value.filter(row => row.gate === 'PASS' && row.eligible && isCurrent(row.type)))
const unread = computed(() => Object.values(study.value.changes).filter(change => change.unread).length)

function isCurrent(type: string) {
  const ts = type === 'stocks' ? study.value.stockAt : study.value.etf?.fetchedAt
  return !!ts && marketDate(new Date(ts)) === marketDate()
}

function startEdit(position?: Position) {
  warning.value = ''
  editingCode.value = position?.code ?? ''
  editor.value = position ? { ...position } : {
    code: '', name: '', qty: 0, base: 0, category: '观察', cost: null, costKind: 'cost',
    dps: null, manualLow: null, manualHigh: null,
  }
}

function saveEdit() {
  if (!editor.value) return
  const input = { ...editor.value, code: editor.value.code.trim(), name: editor.value.name.trim() }
  if (input.manualLow || input.manualHigh) {
    if (!input.manualLow || !input.manualHigh || input.manualHigh < input.manualLow) {
      warning.value = '请输入完整且有效的价格区间。'
      return
    }
  }
  const item = positionFrom({ ...input, name: input.name || quoteMap.value[input.code]?.name || input.code })
  if (!item) {
    warning.value = '请输入支持的六位沪深证券代码及有效份额。'
    return
  }
  if (!editingCode.value && tracked.value.has(item.code)) {
    warning.value = '记录已存在，请在对应标的下编辑。'
    return
  }
  if (savePositions([...positions.value.filter(row => row.code !== item.code), item])) editor.value = null
}

function removeEdit() {
  if (savePositions(positions.value.filter(row => row.code !== editingCode.value))) editor.value = null
}

function saveSettings() {
  const next = prefsDraft.value
  if (settings.some(([key]) => !Number.isFinite(next[key]) || next[key] < 0)
    || !next.yieldMin || !next.peMax || !next.pbMax || next.discount >= 100
    || next.fee + next.stamp + next.transfer >= 100) {
    warning.value = '请检查筛选门槛、折扣和费率。'
    return
  }
  const invalid = strategyIds.some(id => {
    const p = strategyDraft.value[id]
    return strategyKeys.some(key => !Number.isFinite(p[key])) || p.discount < 0 || p.discount >= 100 ||
      p.percentile < 0 || p.percentile > 100 || p.pe <= 0 || p.profitYears < 1 || p.profitYears > 15 ||
      !Number.isInteger(p.profitYears) || p.payoutMin > p.payoutMax ||
      strategyKeys.some(key => !['revenue', 'eps', 'dps', 'fcf'].includes(key) && p[key] < 0)
  })
  if (invalid) {
    warning.value = '请检查两套长期策略的参数范围。'
    return
  }
  if (savePreferences({ ...next, long: Object.fromEntries(strategyIds.map(id => [id, { ...strategyDraft.value[id] }])) as typeof strategyDraft.value, hideTop: prefs.value.hideTop })) warning.value = '设置已保存，可重新扫描。'
}

function mergePositions(rows: unknown[]) {
  if (!rows.length || rows.length > 1000) return false
  const incoming = rows.map(positionFrom)
  if (incoming.some(row => !row)) return false
  const merged = new Map(positions.value.map(row => [row.code, row]))
  for (const row of incoming) if (row && !merged.has(row.code)) merged.set(row.code, row)
  const added = merged.size - positions.value.length
  if (savePositions([...merged.values()])) warning.value = `已新增 ${added} 条记录，保留已有记录。`
  return true
}

function importBulk() {
  const rows = bulkDraft.value.trim().split(/\r?\n/).filter(line => line.trim()).map(line => {
    const [code, qty = '0', cost, extra] = line.trim().split(/[\s,，]+/)
    return { code, qty: extra ? NaN : Number(qty), cost: cost === undefined ? null : Number(cost) }
  })
  if (rows.some(row => row.cost !== null && (!Number.isFinite(row.cost) || row.cost <= 0)) || !mergePositions(rows)) {
    warning.value = '批量格式有误。每行输入六位代码、份额和可选成本。'
    return
  }
  if (!storageNotice.value) bulkDraft.value = ''
}

async function importPositions(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file) return
  try {
    if (file.size > 1_000_000) throw new Error()
    const data = JSON.parse(await file.text())
    const rows: unknown = Array.isArray(data) ? data : data?.positions ?? data?.core?.positions
    if (!Array.isArray(rows) || !mergePositions(rows)) throw new Error()
  } catch {
    warning.value = '无法导入，请使用静观或 TinyNest 导出的持仓 JSON。'
  }
}

function exportPositions(csv = false) {
  const quoteCell = (value: unknown) => {
    const cell = String(value ?? '')
    return '"' + (/^[=+\-@\t\r]/.test(cell) ? "'" + cell : cell).replaceAll('"', '""') + '"'
  }
  const content = csv
    ? '\uFEFF代码,名称,份额,底仓,分类,成本,年度每股分红,区间下限,区间上限\r\n' + allPositions.value.map(row =>
      [row.code, row.name, row.qty, row.base, row.category, row.cost, row.dps, row.manualLow, row.manualHigh]
        .map(quoteCell).join(',')).join('\r\n')
    : JSON.stringify({ version: 1, positions: allPositions.value, exportedAt: new Date().toISOString() }, null, 2)
  const url = URL.createObjectURL(new Blob([content], { type: csv ? 'text/csv;charset=utf-8' : 'application/json' }))
  const anchor = document.createElement('a')
  anchor.href = url
  anchor.download = csv ? 'TinyNest-股票.csv' : 'TinyNest-股票.json'
  anchor.click()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}
</script>

<template>
  <section class="stocks card" aria-label="股票">
    <header class="stock-head">
      <h2 class="section-title">股票</h2>
      <div class="stock-actions">
        <button class="btn-quiet" type="button" :aria-pressed="prefs.hideTop" @click="savePreferences({ ...prefs, hideTop: !prefs.hideTop })">
          {{ prefs.hideTop ? '显示汇总' : '隐藏汇总' }}
        </button>
        <button class="btn-quiet" type="button" :disabled="quoteBusy" :aria-busy="quoteBusy" @click="refreshNow">{{ showRefreshProgress ? '刷新中' : '刷新行情' }}</button>
      </div>
    </header>
    <div v-if="indexRows.length" class="stock-grid stock-indices">
      <div v-for="index in indexRows" :key="index.symbol">
        <small>{{ index.name }}</small><strong>{{ prefs.hideTop ? '••••' : price(index.price, '') }}</strong>
        <small v-if="!prefs.hideTop">{{ percent(index.change) }} · {{ marketTime(index.ts) }}</small>
      </div>
    </div>
    <div class="stock-grid">
      <div v-for="[label, value] in summary" :key="label"><small>{{ label }}</small><strong>{{ prefs.hideTop ? '••••' : value }}</strong></div>
    </div>
    <p v-if="quoteNotice" class="stock-note" role="status">{{ quoteNotice }}</p>
    <div v-if="failedWatchRows.length" class="stock-watch-reminder" role="status">
      <strong>观察池有 {{ failedWatchRows.length }} 只未通过筛选，建议从观察池删除</strong>
      <ul class="stock-reasons">
        <li v-for="row in failedWatchRows" :key="row.type + row.code">
          {{ row.name || row.code }}<template v-if="row.name && row.name !== row.code">（{{ row.code }}）</template>
          · {{ row.reasons.join('；') }}
        </li>
      </ul>
      <p class="stock-note">展开标的可单个移出，切换到「观察仓」可勾选并批量删除。</p>
    </div>
    <div class="stock-filters">
      <select v-model="mode" aria-label="持仓分类">
        <option value="monitor">全部盯盘</option><option value="holdings">持仓</option>
        <option value="base">底仓</option><option value="dynamic">动仓</option><option value="watch">观察仓</option>
      </select>
      <input v-model="search" type="search" placeholder="代码或名称" aria-label="筛选标的">
      <select v-model="sortBy" aria-label="排序">
        <option value="yield">股息率</option><option value="pnl">盈亏率</option><option value="dividend">年分红</option>
      </select>
      <label class="stock-toggle"><input v-model="alertsOnly" type="checkbox"> 只看提醒</label>
      <button class="btn-quiet" type="button" :disabled="positionsAfterClear.length === positions.length" :aria-expanded="confirmClear" data-repeat-click @click="confirmClear = true">清空观察池</button>
      <button v-if="mode === 'watch'" class="btn-quiet" type="button" :disabled="!selectedCount" @click="pendingWatchRemoval = [...selectedWatch].filter(code => removableWatch.has(code))">删除选中（{{ selectedCount }}）</button>
      <button class="btn-primary" type="button" @click="startEdit()">添加</button>
    </div>
    <div v-if="confirmClear" class="stock-form" role="group" aria-label="确认清空观察池">
      <p>清空全部 {{ positions.length - positionsAfterClear.length }} 条观察仓记录？实际持仓会保留。</p>
      <div class="stock-actions">
        <button type="button" class="btn-quiet" @click="confirmClear = false">取消清空</button>
        <button type="button" class="btn-quiet" @click="confirmClear = !savePositions(positionsAfterClear)">确认清空</button>
      </div>
      <p v-if="storageNotice" class="stock-note" role="status">{{ storageNotice }}</p>
    </div>
    <div v-if="pendingWatchRemoval.length" class="stock-form" role="group" aria-label="确认删除观察标的">
      <p>确认从观察池移除 {{ pendingWatchRemoval.join('、') }}？</p>
      <div class="stock-actions">
        <button class="btn-quiet" type="button" @click="pendingWatchRemoval = []">取消删除</button>
        <button class="btn-quiet" type="button" @click="removeWatchSelection">确认删除观察标的</button>
      </div>
      <p v-if="storageNotice" class="stock-note" role="status">{{ storageNotice }}</p>
    </div>
    <p class="stock-note">显示 {{ filtered.length }} / {{ allPositions.length }} 项 · 估值与分红数据供研究核验</p>
    <p v-if="!filtered.length" class="stock-note">{{ alertsOnly ? '当前无有效提醒，可取消筛选查看全部。' : '暂无符合条件的标的。' }}</p>
    <div v-for="row in filtered" :key="row.p.code" class="stock-row">
      <label v-if="mode === 'watch' && removableWatch.has(row.p.code)" class="stock-toggle">
        <input v-model="selectedWatch" type="checkbox" :value="row.p.code" :aria-label="'选择 ' + row.p.code">选择 {{ row.p.code }}
      </label>
      <details @toggle="event => { if ((event.target as HTMLDetailsElement).open) void refreshTrackedValuation(row.p.code).catch(() => {}) }">
        <summary>
          <span><strong>{{ row.q?.name || row.p.name }}</strong><small>{{ row.p.code }} · {{ row.p.category }}</small></span>
          <span><strong>{{ row.q ? price(row.q.price, row.p.code) : '—' }}</strong><small>{{ percent(row.q?.change ?? null) }}</small></span>
          <span class="stock-status" :class="{ verified: row.status === '进入区间', review: rules.isAlert(row.status) }">{{ row.status }}</span>
          <ChevronDown class="stock-chevron" :size="16" aria-hidden="true" />
        </summary>
        <StockPriceTrend :detail="details[row.p.code]" />
        <table class="record-table" :aria-label="`${row.p.name}指标`"><tbody>
          <tr><th scope="row">份额（底 / 动）</th><td>{{ quantity.format(row.p.qty) }}（{{ quantity.format(row.p.base) }} / {{ quantity.format(row.p.qty - row.p.base) }}）</td></tr>
          <tr><th scope="row">成本 / 保本价</th><td>{{ amount(row.p.cost) }} / {{ amount(row.breakeven) }}</td></tr>
          <tr><th scope="row">估计盈亏</th><td>{{ amount(row.pnl.p) }} · {{ percent(row.pnl.r) }}</td></tr>
          <tr><th scope="row">常态 / TTM 股息率</th><td>{{ percent(row.yield) }} / {{ percent(row.ttmYield) }}</td></tr>
          <tr><th scope="row">参考年分红</th><td>{{ amount(row.dividend) }} · {{ rules.dividendBasisLabel(row.p, row.d) }}</td></tr>
          <tr><th scope="row">估值或观察区间</th><td>{{ row.range ? `${price(row.range.low, row.p.code)} – ${price(row.range.high, row.p.code)}` : '待核验' }}</td></tr>
        </tbody></table>
        <p v-if="row.q" class="stock-note">{{ row.q.source }} · {{ marketTime(row.q.ts) }}</p>
        <p v-if="row.range" class="stock-note">{{ row.range.label }} · {{ row.range.basis }}</p>
        <p v-else-if="row.valuation?.gate === 'WARNING' || row.valuation?.gate === 'REJECTED'" class="stock-note">风险待复核 · {{ row.valuation.riskReasons?.join('；') }}</p>
        <p v-if="(!row.range || row.range.observationOnly) && row.valuation?.missing?.length && row.valuation.gate !== 'WARNING' && row.valuation.gate !== 'REJECTED'" class="stock-note">估值待核验 · {{ row.valuation.missing.join('；') }}</p>
        <p v-else-if="(!row.range || row.range.observationOnly) && row.valuation && !row.valuation.eligible && row.valuation.gate !== 'WARNING' && row.valuation.gate !== 'REJECTED'" class="stock-note">长期策略资格未通过，未生成自动估值区间。</p>
        <p v-if="row.valuation?.longModels && row.valuation.reportPeriod" class="stock-note">
          财报期 {{ row.valuation.reportPeriod }} · {{ row.valuation.longEvidence?.find(line => line.startsWith('估值样本')) || '历史估值样本待核验' }}
        </p>
        <ul v-if="row.range?.reasons.length || row.d.errors?.length" class="stock-reasons">
          <li v-for="reason in [...new Set([...(row.range?.reasons ?? []), ...(row.d.errors ?? [])])]" :key="reason">{{ reason }}</li>
        </ul>
        <div class="stock-actions">
          <button class="btn-quiet" type="button" @click="startEdit(row.p)">编辑 {{ row.p.code }}</button>
          <button v-if="removableWatch.has(row.p.code)" class="btn-quiet" type="button" @click="pendingWatchRemoval = [row.p.code]">移出观察池 {{ row.p.code }}</button>
        </div>
      </details>
    </div>

    <SurfaceTransition name="flow">
      <form v-if="editor" class="stock-form" @submit.prevent="saveEdit">
        <div class="stock-head"><strong>{{ editingCode ? '编辑股票记录' : '添加股票或观察仓' }}</strong><button class="btn-quiet" type="button" @click="editor = null">取消</button></div>
        <div class="stock-fields">
          <label>代码<input v-model="editor.code" required inputmode="numeric" maxlength="6" :readonly="!!editingCode"></label>
          <label>名称<input v-model="editor.name" maxlength="80" placeholder="可由行情补全" :readonly="snapshotCodes.has(editingCode)"></label>
          <label>份额（0 为观察）<input v-model.number="editor.qty" type="number" min="0" max="1000000000" step="any" required :readonly="snapshotCodes.has(editingCode)"></label>
          <label>分类<select v-model="editor.category"><option v-for="category in positionCategories" :key="category">{{ category }}</option></select></label>
          <label>底仓份额<input v-model.number="editor.base" type="number" min="0" :max="editor.qty" step="any" :readonly="editor.category !== '长线'"></label>
          <label>成本口径<select v-model="editor.costKind" :disabled="snapshotCodes.has(editingCode)"><option value="cost">每股成本</option><option value="break">已含费保本价</option></select></label>
          <label>成本 / 保本价<input v-model.number="editor.cost" type="number" min="0" step="any" :readonly="snapshotCodes.has(editingCode)"></label>
          <label>手动年度 DPS<input v-model.number="editor.dps" type="number" min="0" step="any"></label>
          <label>区间下限<input v-model.number="editor.manualLow" type="number" min="0" step="any"></label>
          <label>区间上限<input v-model.number="editor.manualHigh" type="number" min="0" step="any"></label>
        </div>
        <p v-if="snapshotCodes.has(editingCode)" class="stock-note">持仓份额与成本来自只读快照。分类及区间保存在本浏览器。</p>
        <div class="stock-actions">
          <button class="btn-quiet" v-if="positions.some(p => p.code === editingCode)" type="button" @click="removeEdit">删除本地记录</button>
          <button class="btn-primary" type="submit">保存</button>
        </div>
      </form>
    </SurfaceTransition>

    <details class="stock-fold" @toggle="event => { if ((event.target as HTMLDetailsElement).open && unread) markRead() }">
      <summary><span>研究机会 <small v-if="unread">· {{ unread }} 条未读</small></span><ChevronDown class="stock-chevron" :size="16" aria-hidden="true" /></summary>
      <div class="stock-actions">
        <select v-model="researchKind" aria-label="研究类别" @change="expandedResearch = false">
          <option v-for="tab in researchTabs" :key="tab.value" :value="tab.value">{{ tab.label }}</option>
        </select>
        <button class="btn-quiet" type="button" :disabled="scanBusy" @click="scanOpportunities(true)">扫描机会</button>
        <label class="stock-toggle"><input v-model="fullResearch" type="checkbox" @change="expandedResearch = false"> 完整候选池</label>
        <button class="btn-quiet" type="button" :disabled="!available.length || scanBusy" @click="addWatch(available)">加入全部（{{ available.length }}）</button>
        <button class="btn-quiet" type="button" :disabled="!qualified.length || scanBusy" @click="addWatch(qualified)">加入通过项（{{ qualified.length }}）</button>
      </div>
      <p v-if="scanProgress || scanNotice" class="stock-note" role="status">{{ scanProgress || scanNotice }}</p>
      <p v-if="study.coverage" class="stock-note">{{ study.coverage }} · {{ marketTime(study.stockAt) }}</p>
      <p v-if="study.etf" class="stock-note">ETF 固定候选池 16 只 · {{ marketTime(study.etf.fetchedAt) }}</p>
      <form class="stock-actions" @submit.prevent="lookupResearch">
        <input v-model="lookupCode" aria-label="查询证券代码" inputmode="numeric" maxlength="6" :disabled="lookupBusy" placeholder="股票或 ETF 代码">
        <button class="btn-quiet" type="submit" :disabled="lookupBusy">{{ lookupBusy ? '核验中' : '查询筛选条件' }}</button>
        <button v-if="lookupRow" class="btn-quiet" type="button" @click="lookupRow = null">清除查询</button>
      </form>
      <p v-if="lookupError" class="stock-note" role="status">{{ lookupError }}</p>
      <details v-if="scanStats.coverage || study.etf" class="stock-opportunity">
        <summary>扫描质量</summary>
        <p v-if="scanStats.coverage" class="stock-note">
          计划扫描 {{ scanStats.coverage.codes }} 只 · 行情取得 {{ scanStats.coverage.quoted }} 只 ·
          基础筛选通过 {{ scanStats.coverage.preliminary }} 只 ·
          {{ scanStats.coverage.universeSize == null ? '市场名录暂不可用，已使用部分候选池' : '沪深名录 ' + scanStats.coverage.universeSize + ' 只' }}
        </p>
        <p v-if="study.etf" class="stock-note">ETF 候选 {{ study.etf.results.length }} · ETF 行情取得 {{ study.etf.results.filter(row => row.q).length }}</p>
        <p class="stock-note">财务核验通过 {{ scanStats.financial }} · 买入估值通过 {{ scanStats.valuation }} · 组合适配通过 {{ scanStats.fit }} · 最终有效机会 {{ scanStats.final }}</p>
        <p v-if="scanStats.distribution.length" class="stock-note">通过策略的行业分布 · {{ scanStats.distribution.map(([name, count]) => name + ' ' + count).join('、') }}</p>
      </details>
      <p v-if="!shownResearch.length && !scanBusy" class="stock-note">暂无可显示的扫描结果。</p>
      <details v-for="row in shownResearch" :key="(row.lookup ? 'lookup-' : '') + row.type + row.code" class="stock-opportunity" :open="row.lookup || undefined">
        <summary><span>{{ row.lookup ? '查询 · ' : '' }}{{ row.name }} <small>{{ row.code }}<template v-if="row.industry"> · {{ row.industry }}<template v-if="row.industryRank"> 第 {{ row.industryRank }} 名</template></template></small></span><strong v-if="row.state.risk" class="stock-risk">{{ row.state.label }}</strong><small v-else>{{ row.state.label }}</small></summary>
        <p class="stock-note">价格信号 {{ priceSignal(row) }} ·
          基本面 {{ row.type !== 'stocks' ? 'ETF 指数与主题模型' : row.financialPassed === true ? '通过' : row.financialPassed === false ? '未通过' : '待核验' }} ·
          数据核验 {{ row.dataVerified ? '资料齐备' : '待核验' }} · 风险门控 {{ row.gate ?? '待重扫' }} · 组合适配 {{ row.fit.score === null ? '待核验' : row.fit.score + ' 分' }}
          （{{ row.fit.verified }}/{{ row.fit.total }} 项有结论）</p>
        <div v-if="row.longModels">
          <strong v-if="row.eligible && row.longModels.filter(model => model.qualified).length === 2">DUAL_QUALITY · 成长红利双优</strong>
          <details v-for="model in row.longModels" :key="model.id" class="stock-opportunity">
            <summary>{{ model.id }} · {{ strategyLabels[model.id] }} · {{ model.qualified ? '质量条件达标' : model.quality == null ? '待核验' : '未达标' }}</summary>
            <p class="stock-note">长期质量 {{ model.quality ?? '待核验' }} · 优先项通过 {{ model.priorityScore ?? '待核验' }} · 估值性价比 {{ model.valuationScore ?? '待核验' }} · 历史分位 {{ percent(model.percentile) }}</p>
            <p class="stock-note">质量分 = 达标硬条件数 ÷ 适用硬条件数 × 100；估值分 = 100 − 历史分位。</p>
            <ul class="stock-reasons">
              <li v-for="(c, index) in [...model.checks, ...model.priorities, ...model.valuationChecks]" :key="index">
                {{ index >= model.checks.length + model.priorities.length ? '买入估值 · ' : index >= model.checks.length ? '优先项 · ' : '' }}{{ c.label }} {{ c.value?.toFixed(2) ?? '待核验' }}
                · {{ c.direction === 'max' ? '上限' : '下限' }} {{ c.threshold }}
                <template v-if="c.value !== null"> · {{ (c.direction === 'max' ? c.value <= c.threshold : c.label.includes('严格大于') ? c.value > c.threshold : c.value >= c.threshold) ? '达标' : '未达标' }}，距阈值 {{ Math.abs(c.value - c.threshold).toFixed(2) }}</template>
              </li>
            </ul>
          </details>
          <ul class="stock-reasons"><li v-for="line in row.longEvidence" :key="line">{{ line }}</li></ul>
        </div>
        <p v-if="row.eligible" class="stock-note">{{ row.longModels ? '入选依据：至少一套长期策略质量通过；买入仍取决于估值、时机与组合。' : row.type === 'stocks' ? (row.industry && cyclical(row.industry) ? '周期专题：沿用周期红利观察规则。' : '历史研究结果，重扫后应用长期策略。') : '入选依据：流动性、指数估值、技术样本与政策线索满足 ETF 观察条件。' }}</p>
        <p v-if="row.type === 'stocks'" class="stock-note">财报及分红来源：东方财富数据中心。行业来源：东方财富行情。股息率 = 每股分红 ÷ 股价；估算派息率 = 常态股息率 × PE。</p>
        <p v-if="row.range" class="stock-note">{{ row.range.basis }}</p>
        <p v-if="row.annualPeriod" class="stock-note">最新完整年报期 {{ row.annualPeriod }}</p>
        <p v-if="row.missing?.length" class="stock-note">未完成核验 · {{ row.missing.join('；') }}</p>
        <p v-if="row.riskReasons?.length" class="stock-risk">风险证据 · {{ row.riskReasons.join('；') }}</p>
        <ul v-if="row.checks?.length" class="stock-reasons">
          <li v-for="check in row.checks" :key="check.label">
            {{ check.label }} {{ check.value?.toFixed(2) ?? '待核验' }} · {{ check.direction === 'min' ? '下限' : '上限' }} {{ check.threshold }}
            <template v-if="check.value !== null"> · {{ (check.direction === 'min' ? check.value >= check.threshold : check.value <= check.threshold) ? '通过' : '未通过' }}，差距 {{ Math.abs(check.value - check.threshold).toFixed(2) }}</template>
          </li>
        </ul>
        <details class="stock-opportunity">
          <summary>组合适配依据</summary>
          <p v-if="row.longModels" class="stock-note">增配一手预计新增年度分红 {{ amount(row.annualDividendAdded ?? null) }}（常态每股分红 × 一手股数，税前）；历史5年每股分红增长 {{ percent(row.dividendGrowth ?? null) }}，未来增长待核验。</p>
          <p class="stock-note">得分 = 通过项数 ÷ 适用项数 × 100。持仓取同日可用行情或实际快照。ETF 主题为分组口径。<template v-if="row.returnSource">日收益来源 {{ row.returnSource }}。</template></p>
          <ul class="stock-reasons"><li v-for="factor in row.fit.factors" :key="factor.label">{{ factor.label }} · {{ factor.pass === null ? '待核验或不适用' : factor.pass ? '通过' : '未通过' }} · {{ factor.basis }}</li></ul>
        </details>
        <p v-if="row.q" class="stock-note">扫描行情 {{ marketTime(row.q.ts) }} · {{ row.q.source }}</p>
        <p v-if="row.dividendBasis" class="stock-note">常态股息率 {{ percent(row.referenceYield ?? null) }} · TTM 实际股息率 {{ percent(row.ttmYield ?? null) }} · {{ row.dividendBasis }}<template v-if="row.dividendYears != null"> · 已核验普通派息财年 {{ row.dividendYears }} 个（最多近五个）</template></p>
        <p v-if="row.reportPeriod" class="stock-note">财报期 {{ row.reportPeriod }} · 近 3 年加权 ROE 中位数 {{ percent(row.medianRoe ?? null) }}</p>
        <p v-if="row.range" class="stock-note">参考区间 ¥{{ price(row.range.low, row.code) }}–{{ price(row.range.high, row.code) }} · {{ row.range.label }}</p>
        <p v-if="row.timingReasons?.length" class="stock-note">时机复核 · {{ row.timingReasons.join('；') }}</p>
        <p v-if="row.valuation" class="stock-note"><a :href="row.valuation.url" target="_blank" rel="noopener noreferrer">滚动 PE 分位 {{ percent(row.valuation.percentile) }}</a> · {{ row.valuation.samples }} 日样本 · 截至 {{ row.valuation.date }}</p>
        <ul v-if="row.reasons.length" class="stock-reasons"><li v-for="reason in row.reasons" :key="reason">{{ reason }}</li></ul>
        <ul v-if="row.evidence?.length" class="stock-reasons">
          <li v-for="item in row.evidence" :key="item.url">
            <a :href="item.url" target="_blank" rel="noopener noreferrer">{{ item.title }}</a> · {{ item.source }} · {{ item.date }} · {{ item.direction }} · {{ item.horizon }}
          </li>
        </ul>
        <button v-if="!row.lookup && !row.state.risk && (row.eligible || !row.checked || !isCurrent(row.type))" type="button" class="btn-quiet" :disabled="scanBusy || tracked.has(row.code)" @click="addWatch([row])">{{ tracked.has(row.code) ? '已在盯盘' : '加入观察仓' }}</button>
      </details>
      <button v-if="!expandedResearch && visibleResearch.length > 12" type="button" class="btn-quiet" @click="expandedResearch = true">展开其余 {{ visibleResearch.length - 12 }} 项</button>
      <details v-if="study.etf?.sources.length" class="stock-opportunity">
        <summary>ETF 数据来源</summary>
        <ul class="stock-reasons"><li v-for="source in study.etf.sources" :key="source.url">
          <a :href="source.url" target="_blank" rel="noopener noreferrer">{{ source.name }}</a> · {{ source.count ? `${source.count} 条` : source.error || '暂无' }}
        </li></ul>
      </details>
      <details v-if="Object.keys(study.changes).length" class="stock-opportunity"><summary>通过名单变动</summary>
        <button v-if="unread" type="button" class="btn-quiet" @click="markRead">标记已读</button>
        <ul class="stock-reasons"><li v-for="(change, code) in study.changes" :key="code">{{ change.text }}</li></ul>
      </details>
    </details>

    <details class="stock-fold" @toggle="event => { if ((event.target as HTMLDetailsElement).open) openSettings() }">
      <summary>设置与导入导出 <ChevronDown class="stock-chevron" :size="16" aria-hidden="true" /></summary>
      <p class="stock-note">手工记录和设置保存在本浏览器。扫描在股票页打开时运行，上海时间 09:35、13:05、15:15。</p>
      <form class="stock-form" @submit.prevent="saveSettings">
        <p class="stock-note">下方通用门槛沿用于周期红利和原有盯盘规则。长期核心参数按策略单独保存。</p>
        <div class="stock-fields">
          <label v-for="[key, label] in settings" :key="key">{{ label }}<input v-model.number="prefsDraft[key]" type="number" required min="0" step="any"></label>
        </div>
        <details v-for="id in strategyIds" :key="id" class="stock-opportunity">
          <summary>{{ strategyLabels[id] }}</summary>
          <div class="stock-fields">
            <label v-for="key in strategyKeys" :key="key">{{ strategyFields[key] }}<input v-model.number="strategyDraft[id][key]" type="number" required step="any"></label>
          </div>
          <button class="btn-quiet" type="button" @click="strategyDraft[id] = { ...strategyDefaults[id] }">恢复{{ strategyLabels[id] }}默认值</button>
        </details>
        <button class="btn-quiet" type="submit">保存设置</button>
      </form>
      <div class="stock-actions">
        <label class="stock-import">导入静观 JSON<input type="file" accept=".json,application/json" @change="importPositions"></label>
        <button class="btn-quiet" type="button" @click="exportPositions()">导出 JSON</button>
        <button class="btn-quiet" type="button" @click="exportPositions(true)">导出 CSV</button>
      </div>
      <details class="stock-opportunity">
        <summary>批量添加</summary>
        <form class="stock-form" @submit.prevent="importBulk">
          <label class="stock-import">每行一条，依次输入代码、份额和可选的每股成本
            <textarea v-model="bulkDraft" rows="3" maxlength="60000" required></textarea>
          </label>
          <button class="btn-quiet" type="submit">添加记录</button>
        </form>
      </details>
    </details>
    <p v-if="warning || (storageNotice && !confirmClear)" class="stock-note" role="status">{{ storageNotice || warning }}</p>
  </section>
</template>

<style scoped>
.stock-watch-reminder {
  padding: 10px 12px;
  border: 1px solid var(--border);
  border-radius: 12px;
  background: var(--soft);
  color: var(--primary-deep);
  font-size: 13px;
  overflow-wrap: anywhere;
}
.stock-risk { color: var(--danger, #a23432); font-size: .8rem; }
.stocks { padding: clamp(12px, 2.5vw, 16px); display: grid; gap: 12px; min-width: 0; }
.stock-head, .stock-actions, .stock-filters { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.stock-head { justify-content: space-between; }
.stock-head .section-title { margin: 0; }
.stock-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(105px, 1fr)); gap: 8px; }
.stock-grid div { background: var(--soft); border-radius: 12px; padding: 8px; display: grid; gap: 2px; overflow-wrap: anywhere; }
.stock-grid strong, .stock-row strong { font-variant-numeric: tabular-nums; }
.stock-grid small, .stock-row small, .stock-opportunity small, .stock-note, .stock-metrics dt { color: var(--muted); font-size: 12px; }
.stock-note { margin: 0; line-height: 1.5; }
.stock-row, .stock-fold, .stock-opportunity { border-top: 1px solid var(--border); min-width: 0; }
.stocks summary {
  min-height: var(--touch-min);
  padding: 6px 0;
  cursor: pointer;
}
.stock-row summary, .stock-fold > summary { list-style: none; }
.stock-row summary::-webkit-details-marker, .stock-fold > summary::-webkit-details-marker { display: none; }
.stock-chevron { color: var(--muted); justify-self: end; }
details[open] > summary > .stock-chevron { transform: rotate(180deg); }
.stock-row summary { display: grid; grid-template-columns: minmax(0, 1.4fr) minmax(44px, .65fr) minmax(66px, .85fr) 16px; align-items: center; gap: 6px; font-size: 13px; }
.stock-row summary > span { display: grid; overflow-wrap: anywhere; }
.stock-row summary > .stock-status {
  display: block;
  justify-self: end;
  padding: 3px 7px;
  border-radius: 12px;
  background: var(--bg);
  color: var(--muted);
  font-size: 11px;
  line-height: 1.35;
  text-align: center;
}
.stock-row summary > .review { color: var(--primary-deep); background: var(--soft); }
.stock-row summary > .verified { color: var(--cat-3-ink); background: var(--cat-3); }
.stock-metrics, .stock-fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(125px, 1fr)); gap: 8px; margin: 8px 0; }
.stock-metrics dd { margin: 2px 0 0; font-size: 12px; }
.stock-fold > summary {
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-weight: 700;
  color: var(--primary-deep);
}
.stock-fold > summary small { color: var(--muted); font-weight: 500; }
.stock-opportunity summary { display: flex; justify-content: space-between; align-items: center; gap: 8px; }
.stock-opportunity, .stock-row details[open] { padding-bottom: 8px; }
.stock-reasons { font-size: 12px; padding-left: 18px; overflow-wrap: anywhere; }
.stock-form { padding: 10px; border-radius: 12px; background: var(--soft); margin: 8px 0; }
.stock-fields label, .stock-import { display: grid; gap: 3px; color: var(--muted); font-size: 12px; min-width: 0; }
.stocks input:not([type=checkbox]), .stocks select { max-width: 100%; min-width: 0; }
.stock-fields input, .stock-fields select { width: 100%; }
.stock-filters input[type=search] { flex: 1 1 112px; width: 112px; }
.stock-filters :is(select, input[type=search]) { min-height: var(--touch-min); }
.stock-toggle {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  min-height: var(--touch-min);
  padding: 0 10px;
  border: 1px solid var(--border);
  border-radius: 14px;
  background: var(--card);
  color: var(--text);
  white-space: nowrap;
  font-size: 13px;
  cursor: pointer;
}
.stock-toggle input { margin: 0; accent-color: var(--primary-deep); }
.stock-import input[type=file]::file-selector-button {
  min-height: var(--touch-min);
  margin-right: 8px;
  padding: 0 12px;
  border: 1px solid var(--border);
  border-radius: 14px;
  background: var(--soft);
  color: var(--primary-deep);
  font: inherit;
  cursor: pointer;
}
@media (max-width: 700px) {
  .stock-grid small, .stock-row small, .stock-opportunity small, .stock-note, .stock-metrics dt { font-size: 13px; }
  .stock-row summary { font-size: 14px; }
  .stock-row summary > .stock-status { font-size: 12px; }
  .stock-metrics dd { font-size: 13px; }
  .stock-reasons { font-size: 13px; }
  .stock-fields label, .stock-import { font-size: 13px; }
  .stock-watch-reminder { font-size: 14px; }
}
@media (max-width: 520px) {
  .stock-grid:not(.stock-indices) { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .stock-indices { grid-template-columns: repeat(3, minmax(0, 1fr)); }
  .stock-filters input[type=search] { order: -1; flex-basis: 100%; }
  .stock-actions :is(.btn-primary, .btn-quiet, .btn-danger) { padding-inline: 12px; }
}
</style>
