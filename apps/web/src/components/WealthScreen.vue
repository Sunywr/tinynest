<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ApiError, request } from '../services/api'

const props = defineProps<{ active: boolean; scope: string }>()
const source = 'https://finprod.paas.cmbchina.com/'

interface ScoreBreakdown {
  return: number
  basis: number
  risk: number
  liquidity: number
  threshold: number
}

interface PeriodReturn {
  key: string
  label: string
  annual_bp: number
  start_date?: string
}

interface WeekPerformance {
  code: string
  week_return_bp: number | null
  week_days?: number
  from_date?: string
  to_date?: string
  latest_nav_micros?: number
}

interface WeekState {
  loading: boolean
  failed: boolean
  data?: WeekPerformance
}

interface CatalogProduct {
  code: string
  name: string
  orgName: string
  risk: string
  zbasPrf: string
  buynfq: string
  hold_days?: number
  year_return_bp?: number
  zprfDat?: string
  period_returns?: PeriodReturn[]
  score: number
  recommendation?: string
  score_breakdown?: ScoreBreakdown
  score_note?: string
}

interface CandidatePool {
  items: CatalogProduct[]
  checked_at?: string
  failed: boolean
  running: boolean
}

type Filters = {
  risk: '' | 'R1' | 'R2'
  holdMax: '' | '7' | '30' | '90' | '180'
}

const defaults: Filters = { risk: '', holdMax: '' }
const filtersKey = 'tinynest.wealth.filters.v2.' + props.scope

function loadFilters(): Filters {
  try {
    const raw = JSON.parse(localStorage.getItem(filtersKey) ?? '{}')
    const risk = raw.risk === 'R1' || raw.risk === 'R2' ? raw.risk : ''
    const holdMax = ['7', '30', '90', '180'].includes(String(raw.holdMax ?? '')) ? String(raw.holdMax) as Filters['holdMax'] : ''
    return { risk, holdMax }
  } catch {
    return { ...defaults }
  }
}

const filters = ref<Filters>(loadFilters())
const keyword = ref('')
const pool = ref<CandidatePool>()
const poolError = ref(false)
const scanError = ref('')
const scanBusy = ref(false)
const refresh = ref(0)
const resultLimit = ref(30)

watch(filters, value => {
  resultLimit.value = 30
  try {
    localStorage.setItem(filtersKey, JSON.stringify(value))
  } catch {
    // Ignore storage errors in restricted browser modes.
  }
}, { deep: true })

const poolCheckedAt = computed(() => pool.value?.checked_at
  ? new Date(pool.value.checked_at).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false })
  : '')

const poolQuery = computed(() => {
  const params = new URLSearchParams({
    view: 'pool',
    risk: filters.value.risk,
    basis_min_bp: '',
    basis_max_bp: '',
    hold_max_days: filters.value.holdMax,
  })
  return params.toString()
})

watch([() => props.active, poolQuery, refresh], ([active, query], _, onCleanup) => {
  if (!active) return
  const controller = new AbortController()
  let timeout: number | undefined
  async function refreshPool() {
    try {
      const result = await request<CandidatePool>('/investment-wealth-nav?' + query, { signal: controller.signal })
      if (controller.signal.aborted) return
      pool.value = result
      poolError.value = false
    } catch {
      if (!controller.signal.aborted) poolError.value = true
    } finally {
      if (!controller.signal.aborted) {
        timeout = window.setTimeout(refreshPool, pool.value?.running ? 4_000 : 60_000)
      }
    }
  }
  void refreshPool()
  onCleanup(() => {
    window.clearTimeout(timeout)
    controller.abort()
  })
}, { immediate: true })

async function startScan() {
  scanBusy.value = true
  scanError.value = ''
  try {
    await request('/investment-wealth-nav/scan', { method: 'POST' })
  } catch (error) {
    scanError.value = error instanceof ApiError ? error.message : '无法发起扫描，请稍后重试。'
  } finally {
    refresh.value++
    scanBusy.value = false
  }
}

const filteredItems = computed(() => {
  const items = pool.value?.items ?? []
  const q = keyword.value.trim().toLowerCase()
  if (!q) return items
  return items.filter(item =>
    item.name.toLowerCase().includes(q)
    || item.code.toLowerCase().includes(q)
    || item.orgName.toLowerCase().includes(q),
  )
})

const summaryCounts = computed(() => {
  let strong = 0
  let good = 0
  for (const item of filteredItems.value) {
    if (item.recommendation === '强烈推荐') strong++
    else if (item.recommendation === '推荐') good++
  }
  return { total: filteredItems.value.length, strong, good }
})

function recommendationTone(rec?: string) {
  switch (rec) {
    case '强烈推荐': return 'strong'
    case '推荐': return 'good'
    case '备选': return 'alt'
    default: return 'caution'
  }
}

function catalogDetails(item: CatalogProduct) {
  const params = new URLSearchParams({ code: item.code })
  return 'https://cfweb.paas.cmbchina.com/personal/productdetail?' + params
}

function formatMinimum(raw: string) {
  const value = raw.trim()
  return value ? `${value} 元起购` : '起购金额见说明书'
}

const expandedKey = ref<string | null>(null)
const weekPerf = ref<Record<string, WeekState>>({})

function itemKey(item: CatalogProduct) {
  return item.risk + ':' + item.code
}

async function loadWeekPerformance(code: string, force = false) {
  const existing = weekPerf.value[code]
  if (!force && existing && (existing.loading || existing.data)) return
  weekPerf.value = { ...weekPerf.value, [code]: { loading: true, failed: false } }
  try {
    const params = new URLSearchParams({ view: 'performance', code })
    const data = await request<WeekPerformance>('/investment-wealth-nav?' + params)
    weekPerf.value = { ...weekPerf.value, [code]: { loading: false, failed: false, data } }
  } catch {
    weekPerf.value = { ...weekPerf.value, [code]: { loading: false, failed: true } }
  }
}

function togglePeriods(item: CatalogProduct) {
  const key = itemKey(item)
  if (expandedKey.value === key) {
    expandedKey.value = null
    return
  }
  expandedKey.value = key
  void loadWeekPerformance(item.code)
}

function formatBP(bp: number) {
  return (bp / 100).toFixed(2) + '%'
}

function bpTone(bp: number) {
  if (bp > 0) return 'val-pos'
  if (bp < 0) return 'val-neg'
  return ''
}

function shortDateRange(from?: string, to?: string) {
  if (!from || !to) return ''
  return `${from.slice(5)}~${to.slice(5)}`
}
</script>

<template>
  <section class="card wealth-screen" aria-label="稳健理财">
    <div class="wealth-head">
      <div>
        <h3 class="section-title">稳健理财</h3>
        <p class="wealth-sub">招商银行 PR1–PR2 · 综合评分推荐</p>
      </div>
      <button type="button" class="btn-quiet" :disabled="scanBusy || pool?.running" @click="startScan">
        {{ scanBusy || pool?.running ? '扫描中…' : '立即扫描' }}
      </button>
    </div>

    <div class="wealth-filters">
      <label>风险等级
        <select v-model="filters.risk">
          <option value="">PR1 和 PR2</option>
          <option value="R1">仅 PR1</option>
          <option value="R2">仅 PR2</option>
        </select>
      </label>
      <label>最短持有期
        <select v-model="filters.holdMax">
          <option value="">不限</option>
          <option value="7">7 天内</option>
          <option value="30">30 天内</option>
          <option value="90">90 天内</option>
          <option value="180">180 天内</option>
        </select>
      </label>
      <label>关键词
        <input v-model="keyword" type="search" maxlength="60" placeholder="名称、代码或机构" />
      </label>
    </div>

    <details class="rules-box">
      <summary>评分规则说明（满分 100 分）</summary>
      <ul class="rules-list">
        <li>实际收益（35 分）：参考招行披露的近一年年化，3.50%–6.00% 满分；未披露给中性分 15 分；负收益 0 分并直接降为「谨慎」。</li>
        <li>业绩基准（20 分）：取固定数值基准区间中值，3.00%–4.00% 满分；区间跨度超过 1.50% 扣 2 分。</li>
        <li>风险等级（20 分）：PR1 得 20 分，PR2 得 15 分。</li>
        <li>流动性（20 分）：7 天内 20 分、14 天内 17 分、30 天内 14 分、90 天内 10 分、180 天内 6 分；未标注给中性分 10 分。</li>
        <li>起购门槛（5 分）：100 元及以下 5 分，1000 元及以下 4 分，1 万元及以下 2 分。</li>
        <li>推荐分档：≥80 强烈推荐，68–79 推荐，55–67 备选，&lt;55 或近一年负收益为谨慎。</li>
      </ul>
    </details>

    <div class="wealth-status">
      <p class="wealth-note">理财非存款，历史年化与业绩基准仅供参考，购买前请核对产品说明书及赎回到账规则。</p>
      <p v-if="scanError" role="alert" class="wealth-alert">{{ scanError }}</p>
      <p v-if="poolCheckedAt" class="wealth-meta">最近完整扫描 {{ poolCheckedAt }}（北京时间 · 每日 08:00 / 20:00 自动更新）</p>
      <p v-if="pool?.running" role="status" class="wealth-meta">正在扫描招行目录，完成后自动更新。</p>
      <p v-else-if="poolError || pool?.failed" role="alert" class="wealth-alert">
        {{ poolCheckedAt ? '扫描更新失败，暂显示上次完整结果。' : '暂未取得完整扫描结果，系统将重试。' }}
      </p>
      <p v-else-if="!poolCheckedAt" role="status" class="wealth-meta">等待首次完整扫描。</p>
      <p v-else-if="!filteredItems.length" role="status" class="wealth-meta">没有符合当前条件的开放产品。</p>
      <p v-else class="wealth-meta">
        共 {{ summaryCounts.total }} 款产品
        <template v-if="summaryCounts.strong || summaryCounts.good">
          （强烈推荐 {{ summaryCounts.strong }} 款 · 推荐 {{ summaryCounts.good }} 款）
        </template>
      </p>
    </div>

    <ul v-if="filteredItems.length" class="wealth-list" aria-label="推荐产品">
      <li v-for="item in filteredItems.slice(0, resultLimit)" :key="itemKey(item)" class="wealth-item">
        <div class="item-clickable" @click="togglePeriods(item)">
          <div class="item-top">
            <div class="item-title-wrap">
              <strong class="item-name">{{ item.name }}</strong>
              <div class="item-meta">{{ item.orgName }} · {{ item.code }} · P{{ item.risk }} · {{ formatMinimum(item.buynfq) }}</div>
            </div>
            <span class="score-badge" :class="'tone-' + recommendationTone(item.recommendation)">
              {{ item.recommendation || '待评' }} · {{ item.score }}分
            </span>
          </div>

          <div class="item-metrics">
            <div class="metric-cell">
              <span class="metric-label">近一年年化</span>
              <strong class="metric-value">
                {{ item.year_return_bp === undefined ? '未披露' : formatBP(item.year_return_bp) }}
              </strong>
              <span v-if="item.zprfDat" class="metric-sub">截至 {{ item.zprfDat }}</span>
            </div>
            <div class="metric-cell">
              <span class="metric-label">业绩比较基准</span>
              <strong class="metric-value">{{ item.zbasPrf || '未披露' }}</strong>
            </div>
            <div class="metric-cell">
              <span class="metric-label">最短持有期</span>
              <strong class="metric-value">{{ item.hold_days !== undefined ? item.hold_days + ' 天' : '见说明书' }}</strong>
            </div>
          </div>

          <div v-if="item.score_breakdown" class="score-breakdown">
            收益 {{ item.score_breakdown.return }}/35 ·
            基准 {{ item.score_breakdown.basis }}/20 ·
            风险 {{ item.score_breakdown.risk }}/20 ·
            流动性 {{ item.score_breakdown.liquidity }}/20 ·
            门槛 {{ item.score_breakdown.threshold }}/5
          </div>
        </div>

        <div v-if="expandedKey === itemKey(item)" class="period-panel" role="region" :aria-label="item.name + '各周期年化收益率'">
          <div class="period-head">
            <span class="period-title">各周期年化收益率</span>
            <span v-if="item.zprfDat" class="period-date">招行披露截至 {{ item.zprfDat }}</span>
          </div>
          <div class="period-grid">
            <div class="period-cell">
              <span class="period-label">近一周</span>
              <template v-if="weekPerf[item.code]?.loading">
                <span class="period-muted">计算中…</span>
              </template>
              <template v-else-if="weekPerf[item.code]?.failed">
                <span class="period-muted">获取失败</span>
                <button type="button" class="period-retry" @click.stop="loadWeekPerformance(item.code, true)">重试</button>
              </template>
              <template v-else-if="weekPerf[item.code]?.data && weekPerf[item.code]?.data?.week_return_bp !== null">
                <strong class="period-val" :class="bpTone(weekPerf[item.code]!.data!.week_return_bp!)">
                  {{ formatBP(weekPerf[item.code]!.data!.week_return_bp!) }}
                </strong>
                <span class="period-sub">{{ shortDateRange(weekPerf[item.code]!.data!.from_date, weekPerf[item.code]!.data!.to_date) }}</span>
              </template>
              <template v-else>
                <span class="period-muted">暂无数据</span>
              </template>
            </div>
            <div v-for="period in item.period_returns ?? []" :key="period.key" class="period-cell">
              <span class="period-label">{{ period.label }}</span>
              <strong class="period-val" :class="bpTone(period.annual_bp)">{{ formatBP(period.annual_bp) }}</strong>
              <span v-if="period.start_date" class="period-sub">{{ period.start_date }} 起</span>
            </div>
          </div>
          <p v-if="!(item.period_returns?.length)" class="period-empty">招行目录暂未披露该产品的其他周期历史年化。</p>
        </div>

        <div class="item-foot">
          <span v-if="item.score_note" class="item-note">{{ item.score_note }}</span>
          <div class="item-foot-actions">
            <button
              type="button"
              class="period-toggle"
              data-repeat-click
              :aria-expanded="expandedKey === itemKey(item)"
              @click="togglePeriods(item)"
            >
              {{ expandedKey === itemKey(item) ? '收起各周期收益' : '查看各周期收益' }}
            </button>
            <a :href="catalogDetails(item)" target="_blank" rel="noopener noreferrer" class="item-link">查看招行公告</a>
          </div>
        </div>
      </li>
    </ul>

    <div class="wealth-actions">
      <button v-if="filteredItems.length > resultLimit" type="button" class="btn-quiet" @click="resultLimit += 30">
        显示更多（{{ resultLimit }}/{{ filteredItems.length }}）
      </button>
      <a :href="source" target="_blank" rel="noopener noreferrer" class="source-link">招行理财官方目录</a>
    </div>
  </section>
</template>

<style scoped>
.wealth-screen {
  margin: 10px;
  padding: 1rem;
  display: grid;
  gap: .85rem;
  overflow-wrap: anywhere;
}

.wealth-screen p {
  margin: 0;
}

.wealth-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: .75rem;
}

.wealth-sub {
  margin-top: .2rem;
  font-size: .85rem;
  color: var(--muted);
}

.wealth-filters {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 10rem), 1fr));
  gap: .65rem;
}

.wealth-filters label {
  display: grid;
  gap: .25rem;
  font-size: .85rem;
  color: var(--muted);
}

.wealth-filters input,
.wealth-filters select {
  min-width: 0;
  width: 100%;
}

.rules-box {
  background: var(--bg);
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: .6rem .8rem;
  font-size: .85rem;
}

.rules-box summary {
  cursor: pointer;
  color: var(--text);
  font-weight: 600;
}

.rules-list {
  margin: .5rem 0 0;
  padding-left: 1.1rem;
  display: grid;
  gap: .3rem;
  color: var(--muted);
}

.wealth-status {
  display: grid;
  gap: .3rem;
}

.wealth-note,
.wealth-meta {
  font-size: .82rem;
  color: var(--muted);
}

.wealth-alert {
  font-size: .85rem;
  color: var(--cat-1-ink);
}

.wealth-list {
  margin: 0;
  padding: 0;
  list-style: none;
  display: grid;
  gap: .75rem;
}

.wealth-item {
  background: var(--bg);
  border: 1px solid var(--border);
  border-radius: 14px;
  padding: .85rem;
  display: grid;
  gap: .6rem;
}

.item-top {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: .6rem;
  flex-wrap: wrap;
}

.item-title-wrap {
  min-width: 0;
  flex: 1 1 12rem;
}

.item-name {
  display: block;
  font-size: .96rem;
  color: var(--text);
}

.item-meta {
  margin-top: .2rem;
  font-size: .8rem;
  color: var(--muted);
}

.score-badge {
  flex-shrink: 0;
  padding: .22rem .6rem;
  border-radius: 999px;
  font-size: .8rem;
  font-weight: 600;
  white-space: nowrap;
}

.tone-strong {
  background: var(--cat-3);
  color: var(--cat-3-ink);
}

.tone-good {
  background: var(--cat-4);
  color: var(--cat-4-ink);
}

.tone-alt {
  background: var(--cat-2);
  color: var(--cat-2-ink);
}

.tone-caution {
  background: var(--cat-1);
  color: var(--cat-1-ink);
}

.item-metrics {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 7.5rem), 1fr));
  gap: .5rem;
  padding: .55rem .65rem;
  background: var(--card);
  border-radius: 10px;
  border: 1px solid var(--border);
}

.metric-cell {
  display: grid;
  gap: .1rem;
}

.metric-label {
  font-size: .75rem;
  color: var(--muted);
}

.metric-value {
  font-size: .92rem;
  color: var(--text);
}

.metric-sub {
  font-size: .72rem;
  color: var(--muted);
}

.score-breakdown {
  font-size: .78rem;
  color: var(--muted);
}

.item-clickable {
  display: grid;
  gap: .6rem;
  cursor: pointer;
}

.period-panel {
  background: var(--card);
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: .7rem .75rem;
  display: grid;
  gap: .55rem;
}

.period-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: .5rem;
  flex-wrap: wrap;
}

.period-title {
  font-size: .82rem;
  font-weight: 600;
  color: var(--text);
}

.period-date,
.period-empty,
.period-sub,
.period-muted {
  font-size: .74rem;
  color: var(--muted);
}

.period-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 6.5rem), 1fr));
  gap: .45rem;
}

.period-cell {
  background: var(--bg);
  border: 1px solid var(--border);
  border-radius: 10px;
  padding: .45rem .55rem;
  display: grid;
  gap: .15rem;
  align-content: start;
}

.period-label {
  font-size: .74rem;
  color: var(--muted);
}

.period-val {
  font-size: .92rem;
  color: var(--text);
}

.val-pos {
  color: var(--cat-3-ink);
}

.val-neg {
  color: var(--cat-1-ink);
}

.period-retry {
  justify-self: start;
  padding: 0;
  border: 0;
  background: transparent;
  color: var(--primary-deep);
  font-size: .74rem;
  font-weight: 600;
}

.item-foot {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: .5rem;
  flex-wrap: wrap;
  font-size: .82rem;
}

.item-foot-actions {
  display: flex;
  align-items: center;
  gap: .75rem;
  flex-wrap: wrap;
}

.period-toggle {
  padding: .2rem .55rem;
  border-radius: 999px;
  border: 1px solid var(--border);
  background: var(--card);
  color: var(--text);
  font-size: .78rem;
  font-weight: 600;
}

.period-toggle:hover {
  border-color: var(--primary);
  color: var(--primary-deep);
}

.item-note {
  color: var(--text);
}

.item-link,
.source-link {
  color: var(--primary-deep);
  text-decoration: none;
  font-weight: 600;
}

.item-link:hover,
.source-link:hover {
  text-decoration: underline;
}

.wealth-actions {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: .75rem;
  flex-wrap: wrap;
}
</style>
