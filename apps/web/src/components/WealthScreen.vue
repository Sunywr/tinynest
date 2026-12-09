<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { request } from '../services/api'

const props = defineProps<{ active: boolean }>()
const source = 'https://finprod.paas.cmbchina.com/'
interface CatalogProduct {
  code: string
  name: string
  orgName: string
  risk: string
  zbasPrf: string
  buynfq: string
}

interface CandidatePool {
  items: CatalogProduct[]
  checked_at?: string
  failed: boolean
}

const pool = ref<CandidatePool>()
const poolError = ref(false)
const poolCheckedAt = computed(() => pool.value?.checked_at
  ? new Date(pool.value.checked_at).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai', hour12: false })
  : '')
watch(() => props.active, (active, _, onCleanup) => {
  if (!active) return
  const controller = new AbortController()
  async function refreshPool() {
    try {
      const result = await request<CandidatePool>('/investment-wealth-nav?view=pool', { signal: controller.signal })
      if (controller.signal.aborted) return
      pool.value = result
      poolError.value = false
    } catch {
      if (!controller.signal.aborted) poolError.value = true
    }
  }
  void refreshPool()
  const interval = window.setInterval(refreshPool, 60_000)
  onCleanup(() => {
    window.clearInterval(interval)
    controller.abort()
  })
}, { immediate: true })

const query = ref('')
const queryRisk = ref('R2')
const catalog = ref<{ items: CatalogProduct[]; partial: boolean }>()
const queryBusy = ref(false)
const queryFailed = ref(false)

async function searchCatalog() {
  const keyword = query.value.trim()
  if (!keyword || queryBusy.value) return
  queryBusy.value = true
  queryFailed.value = false
  catalog.value = undefined
  try {
    const params = new URLSearchParams({ view: 'catalog', q: keyword, risk: queryRisk.value })
    catalog.value = await request<{ items: CatalogProduct[]; partial: boolean }>('/investment-wealth-nav?' + params)
  } catch {
    queryFailed.value = true
  } finally {
    queryBusy.value = false
  }
}

const riskLimit = ref(0)
const needBy = ref('')
const amount = ref<number | ''>('')
const minimum = ref<number | ''>('')
const name = ref('')
const code = ref('')
const issuer = ref('')
const risk = ref(2)
const lower = ref<number | ''>('')
const upper = ref<number | ''>('')
const days = ref<number | ''>('')
const arrival = ref('')
const verified = ref(false)
const entry = ref<HTMLDetailsElement>()
const officialPage = ref('')

function catalogDetails(item: CatalogProduct) {
  const params = new URLSearchParams({ code: item.code })
  return 'https://cfweb.paas.cmbchina.com/personal/productdetail?' + params
}

function prepareVerification(item: CatalogProduct) {
  const basis = item.zbasPrf.trim().match(/^(\d+(?:\.\d{1,2})?)\s*%(?:\s*[-–~～]\s*(\d+(?:\.\d{1,2})?)\s*%)?$/)
  name.value = item.name
  code.value = item.code
  issuer.value = item.orgName
  risk.value = item.risk === 'R1' ? 1 : 2
  lower.value = basis ? Number(basis[1]) : ''
  upper.value = basis ? Number(basis[2] ?? basis[1]) : ''
  const rawMinimum = item.buynfq.trim()
  minimum.value = /^\d+(?:\.\d{1,2})?$/.test(rawMinimum) ? Number(rawMinimum) : ''
  days.value = ''
  arrival.value = ''
  verified.value = false
  error.value = ''
  officialPage.value = catalogDetails(item)
  if (entry.value) {
    entry.value.open = true
    entry.value.querySelector('summary')?.focus()
  }
}

interface Product {
  name: string
  code: string
  issuer: string
  risk: number
  lower: number
  upper: number
  days: number
  arrival: string
  minimumMinor: number
  officialPage: string
}

const products = ref<Product[]>([])
const error = ref('')
const candidates = computed(() => products.value
  .filter(product => product.risk <= riskLimit.value && product.lower >= 250 && product.upper <= 400
    && (amount.value === '' || product.minimumMinor <= Math.round(amount.value * 100))
    && (!needBy.value || product.arrival <= latestArrival(needBy.value)))
  .sort((a, b) => a.days - b.days || a.arrival.localeCompare(b.arrival)
    || a.risk - b.risk || b.lower - a.lower || a.code.localeCompare(b.code))
  .slice(0, 3))

function latestArrival(date: string) {
  const cutoff = new Date(date + 'T00:00:00Z')
  for (let weekdays = 0; weekdays < 3;) {
    cutoff.setUTCDate(cutoff.getUTCDate() - 1)
    if (cutoff.getUTCDay() !== 0 && cutoff.getUTCDay() !== 6) weekdays++
  }
  return cutoff.toISOString().slice(0, 10)
}

function score(term: number) {
  if (term <= 7) return 100
  if (term <= 14) return 75
  if (term <= 30) return 55
  if (term <= 90) return 30
  if (term <= 180) return 15
  return 5
}

function addProduct() {
  error.value = ''
  if (!verified.value || !name.value.trim() || !code.value.trim() || !issuer.value.trim()
    || lower.value === '' || upper.value === '' || days.value === '' || minimum.value === '' || minimum.value < 0 || !arrival.value
    || !Number.isInteger(days.value) || days.value < 0 || lower.value > upper.value) {
    error.value = '请核对销售状态，并填写完整、有效的产品条款。'
    return
  }

  const product = {
    name: name.value.trim(), code: code.value.trim(), issuer: issuer.value.trim(), risk: risk.value,
    lower: Math.round(lower.value * 100), upper: Math.round(upper.value * 100),
    days: days.value, arrival: arrival.value, minimumMinor: Math.round(minimum.value * 100),
    officialPage: officialPage.value,
  }
  products.value = [...products.value.filter(item => item.code !== product.code), product]
  verified.value = false
}
</script>

<template>
  <section class="card wealth-screen" aria-label="稳健理财">
    <h3 class="section-title">稳健理财</h3>
    <p>招商银行 · PR1–PR2 · 年化业绩比较基准 2.50%–4.00%</p>
    <p>按最短持有期排序。银行理财可能亏损本金，业绩比较基准仅供比较。</p>
    <div class="fields">
      <label>本人测评允许的最高风险
        <select v-model.number="riskLimit"><option :value="0">请选择测评等级</option><option :value="1">PR1</option><option :value="2">PR2</option></select>
      </label>
      <label>用钱日期 <input v-model="needBy" type="date" /></label>
      <label>计划购买金额（元） <input v-model.number="amount" type="number" min="0" step="0.01" /></label>
    </div>
    <p v-if="needBy">最晚预计到账日 {{ latestArrival(needBy) }}，留出三天周一至周五的缓冲。</p>
    <p v-if="!candidates.length" role="status">{{ !riskLimit ? '请选择招行测评允许的最高风险。' : products.length ? '没有符合当前条件的产品。' : '从招行查到产品后，添加到此处比较。' }}</p>
    <ul v-else class="results" aria-label="筛选结果">
      <li v-for="item in candidates" :key="item.code">
        <strong>{{ item.name }}</strong>
        <div>{{ item.issuer }} · {{ item.code }} · PR{{ item.risk }} · {{ (item.minimumMinor / 100).toFixed(2) }} 元起购</div>
        <div>{{ item.days }} 天持有 · 期限 {{ score(item.days) }} 分 · 普通赎回预计 {{ item.arrival }} 到账</div>
        <div>年化业绩比较基准 {{ (item.lower / 100).toFixed(2) }}%–{{ (item.upper / 100).toFixed(2) }}%</div>
        <a v-if="item.officialPage" :href="item.officialPage" target="_blank" rel="noopener noreferrer">查看产品公告</a>
      </li>
    </ul>
    <a :href="source" target="_blank" rel="noopener noreferrer">查询招行官方产品</a>
    <section class="pool" aria-label="自动候选池">
      <h4>自动候选池</h4>
      <p v-if="poolCheckedAt">最近完整筛选 {{ poolCheckedAt }}（北京时间）</p>
      <p v-if="poolError || pool?.failed" role="alert">
        {{ poolCheckedAt ? '自动筛选更新失败，暂显示上次完整结果。' : '暂未取得完整筛选结果，系统将重试。' }}
      </p>
      <p v-else-if="!poolCheckedAt" role="status">等待首次完整筛选。</p>
      <p v-else-if="!pool?.items.length" role="status">最近一次筛选没有符合条件的开放产品。</p>
      <ul v-if="pool?.items.length" class="results" aria-label="自动入池产品">
        <li v-for="item in pool.items" :key="item.risk + ':' + item.code">
          <strong>{{ item.name }}</strong>
          <div>{{ item.orgName }} · {{ item.code }} · P{{ item.risk }} · {{ item.buynfq }} 元起购</div>
          <div>业绩比较基准 {{ item.zbasPrf }} · 持有期和到账规则待核验</div>
          <button type="button" class="btn-quiet" @click="prepareVerification(item)">核验条款</button>
        </li>
      </ul>
    </section>
    <details>
      <summary>手动查询招行产品</summary>
    <form @submit.prevent="searchCatalog">
      <div class="fields">
        <label>招行产品名称或代码 <input v-model="query" required maxlength="80" :disabled="queryBusy" /></label>
        <label>查询风险等级
          <select v-model="queryRisk" :disabled="queryBusy"><option value="R1">PR1</option><option value="R2">PR2</option></select>
        </label>
      </div>
      <button type="submit" class="btn-quiet" :disabled="queryBusy">{{ queryBusy ? '查询中…' : '查询招行产品' }}</button>
      <p v-if="queryFailed" role="alert">招行产品查询失败，请稍后重试。</p>
      <template v-if="catalog">
        <p v-if="catalog.partial" role="status">仅已检查前 50 条，请缩小查询范围。</p>
        <p v-else-if="!catalog.items.length" role="status">本次查询没有符合风险和基准区间的开放产品。</p>
        <ul v-if="catalog.items.length" class="results" aria-label="待核验产品">
          <li v-for="item in catalog.items" :key="item.code">
            <strong>{{ item.name }}</strong>
            <div>{{ item.orgName }} · {{ item.code }} · P{{ item.risk }} · {{ item.buynfq }} 元起购</div>
            <div>业绩比较基准 {{ item.zbasPrf }} · 持有期和到账规则待核验</div>
            <button type="button" class="btn-quiet" @click="prepareVerification(item)">核验条款</button>
          </li>
        </ul>
      </template>
    </form>
    </details>
    <details ref="entry">
      <summary>录入已核验的产品</summary>
      <form @submit.prevent="addProduct">
        <p>仅在本次页面保留。根据普通赎回规则填写预计到账日，计入开放窗口、确认时滞及节假日。</p>
        <a v-if="officialPage" :href="officialPage" target="_blank" rel="noopener noreferrer">打开招行产品公告及说明书</a>
        <div class="fields">
          <label>产品名称 <input v-model="name" required maxlength="120" /></label>
          <label>产品代码 <input v-model="code" required maxlength="64" @input="officialPage = ''" /></label>
          <label>发行机构 <input v-model="issuer" required maxlength="80" /></label>
          <label>招行风险等级 <select v-model.number="risk"><option :value="1">PR1</option><option :value="2">PR2</option></select></label>
          <label>年化基准下限（%） <input v-model.number="lower" required type="number" step="0.01" /></label>
          <label>年化基准上限（%） <input v-model.number="upper" required type="number" step="0.01" /></label>
          <label>起购金额（元） <input v-model.number="minimum" required type="number" min="0" step="0.01" /></label>
          <label>最短持有天数 <input v-model.number="days" required type="number" min="0" step="1" /></label>
          <label>普通赎回预计到账日 <input v-model="arrival" required type="date" /></label>
        </div>
        <p><label><input v-model="verified" type="checkbox" required /> 已核验招行销售状态和产品条款</label></p>
        <p v-if="error" role="alert">{{ error }}</p>
        <button type="submit" class="btn-primary" data-repeat-click>加入筛选</button>
      </form>
    </details>
  </section>
</template>

<style scoped>
.wealth-screen { margin: 10px; padding: 1rem; display: grid; gap: .75rem; overflow-wrap: anywhere; }
.wealth-screen p, .pool h4 { margin: 0; }
.pool { display: grid; gap: .5rem; }
.fields { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 12rem), 1fr)); gap: .75rem; }
.fields label { display: grid; gap: .25rem; }
.fields input, .fields select { min-width: 0; width: 100%; }
.results { margin: 0; padding: 0; list-style: none; display: grid; gap: .75rem; }
.results li { border-block-end: 1px solid currentColor; padding-block-end: .5rem; }
form { margin-top: .75rem; display: grid; gap: .75rem; }
form button { justify-self: start; }
summary { cursor: pointer; }
</style>
