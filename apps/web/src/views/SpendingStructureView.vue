<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { request } from '../services/api'
import { formatMinor } from '../services/format'

const groups = [
  ['essential', '必要消费'],
  ['lifestyle', '品质与享受'],
  ['growth', '成长与健康'],
  ['family', '人情与家庭支持'],
  ['unassigned', '待归类'],
] as const
const mappingGroups = [...groups, ['excluded', '不计入消费'] as const]
type Group = typeof mappingGroups[number][0]
type Amounts = { current_minor: number; prior_minor: number }
type Item = Amounts & { id: string; name: string; group: Group; tags?: { tag: string; count: number }[] }
type Period = { from: string; to: string }
type Report = {
  current: Period
  prior: Period
  items: Item[]
  current_placeholder_minor: number
  prior_placeholder_minor: number
}
const path = '/stats/spending-structure'
const currentMonth = new Intl.DateTimeFormat('sv-SE', {
  timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit',
}).format(new Date())
const currentYear = Number(currentMonth.slice(0, 4))
const mode = ref<'month' | 'year'>('month')
const month = ref(currentMonth)
const year = ref(currentYear)
const report = ref<Report>()
const loading = ref(false)
const loadError = ref('')
const saveError = ref('')
const saving = ref('')
const saved = ref('')
let sequence = 0

const delta = (item: Amounts) => item.current_minor - item.prior_minor
const summarize = (items: Item[]): Amounts => items.reduce((sum, item) => ({
  current_minor: sum.current_minor + item.current_minor,
  prior_minor: sum.prior_minor + item.prior_minor,
}), { current_minor: 0, prior_minor: 0 })
const hasAmounts = (item: Amounts) => item.current_minor !== 0 || item.prior_minor !== 0
const total = computed(() => summarize(report.value?.items ?? []))
const breakdown = computed(() => groups.map(([key, label]) => {
  const items = (report.value?.items ?? [])
    .filter(item => item.group === key && hasAmounts(item))
    .sort((a, b) => b.current_minor - a.current_minor || b.prior_minor - a.prior_minor || a.name.localeCompare(b.name))
  return { key, label, items, ...summarize(items) }
}))
const series = [
  { key: 'current_minor', label: '本期', color: 'current' },
  { key: 'prior_minor', label: '去年同期', color: 'prior' },
] as const
const chartAmountWidth = computed(() => Math.max(
  9, ...breakdown.value.flatMap(group => series.map(period => formatMinor(group[period.key]).length + 1)),
))
function chartPosition(group: Amounts, amount: number) {
  const min = Math.min(0, group.current_minor, group.prior_minor)
  const max = Math.max(0, group.current_minor, group.prior_minor)
  const span = max - min || 1
  return {
    insetInlineStart: `${(Math.min(0, amount) - min) / span * 100}%`,
    width: `${Math.abs(amount) / span * 100}%`,
  }
}
const increases = computed(() => (report.value?.items ?? [])
  .filter(item => delta(item) > 0)
  .sort((a, b) => delta(b) - delta(a) || a.name.localeCompare(b.name))
  .slice(0, 3))
const percent = new Intl.NumberFormat('zh-CN', { style: 'percent', maximumFractionDigits: 1, signDisplay: 'exceptZero' })
function yoy(item: Amounts) {
  if (item.prior_minor === 0) return item.current_minor > 0 ? '本期新增' : '—'
  return percent.format(delta(item) / item.prior_minor)
}
function signedMinor(amount: number) {
  return (amount > 0 ? '+' : amount < 0 ? '−' : '') + formatMinor(Math.abs(amount))
}

async function load(preserveReport = false) {
  const token = ++sequence
  const value = mode.value === 'month' ? month.value : String(year.value)
  if (!preserveReport) report.value = undefined
  loadError.value = ''
  loading.value = false
  if (mode.value === 'month' ? !/^\d{4}-\d{2}$/.test(value) || value > currentMonth : !Number.isInteger(year.value) || year.value < 2 || year.value > currentYear) {
    loadError.value = '请选择有效且已开始的月份或年份'
    return
  }
  loading.value = true
  try {
    const result = await request<Report>(`${path}?${mode.value}=${encodeURIComponent(value)}`)
    if (token === sequence) report.value = result
  } catch (error) {
    if (token === sequence) {
      report.value = undefined
      loadError.value = error instanceof Error ? error.message : '加载失败'
    }
  } finally {
    if (token === sequence) loading.value = false
  }
}
watch([mode, month, year], () => {
  saved.value = ''
  saveError.value = ''
  void load()
}, { immediate: true })

async function move(item: Item, event: Event) {
  const input = event.target as HTMLSelectElement
  const group = input.value as Group
  input.value = item.group
  if (saving.value || group === item.group) return
  saving.value = item.id
  saved.value = ''
  saveError.value = ''
  try {
    await request(`${path}/categories/${encodeURIComponent(item.id)}`, {
      method: 'PUT', body: JSON.stringify({ group }),
    })
    if (item.group === 'excluded' || group === 'excluded') await load(true)
    else item.group = group
    saved.value = `已保存「${item.name}」的归属`
  } catch (error) {
    saveError.value = error instanceof Error ? error.message : '归属保存失败'
  } finally {
    saving.value = ''
  }
}
</script>

<template>
  <section class="page spending-page">
    <header class="page-head">
      <div>
        <h1 class="page-title">消费结构</h1>
      </div>
      <div class="period-controls">
        <label>周期
          <select v-model="mode" :disabled="!!saving">
            <option value="month">按月</option>
            <option value="year">按年</option>
          </select>
        </label>
        <label v-if="mode === 'month'">月份
          <input v-model="month" type="month" min="0002-01" :max="currentMonth" :disabled="!!saving">
        </label>
        <label v-else>年份
          <input v-model.number="year" type="number" min="2" :max="currentYear" :disabled="!!saving">
        </label>
      </div>
    </header>
    <p v-if="loading" role="status">加载中…</p>
    <p v-else-if="loadError" role="alert">{{ loadError }} <button type="button" @click="load()">重试</button></p>
    <template v-if="report">
      <section class="card panel">
        <h2>支出同比</h2>
        <dl class="metrics">
          <div><dt>本期 · {{ report.current.from }} 至 {{ report.current.to }}</dt><dd>{{ formatMinor(total.current_minor) }}</dd></div>
          <div><dt>去年同期 · {{ report.prior.from }} 至 {{ report.prior.to }}</dt><dd>{{ formatMinor(total.prior_minor) }}</dd></div>
          <div><dt>同比增减</dt><dd>{{ signedMinor(delta(total)) }} · {{ yoy(total) }}</dd></div>
        </dl>
        <p v-if="report.current_placeholder_minor || report.prior_placeholder_minor">
          待补明细（同比外） · 本期 {{ formatMinor(report.current_placeholder_minor) }} · 去年同期 {{ formatMinor(report.prior_placeholder_minor) }}
        </p>
      </section>
      <section class="card panel comparison" aria-labelledby="spending-comparison">
        <h2 id="spending-comparison">消费分组同比</h2>
        <div v-if="!breakdown.some(hasAmounts)" class="comparison-empty" role="status">所选期间暂无消费记录</div>
        <template v-else>
          <p class="chart-caption">每组单独比较两期金额</p>
          <ul class="chart-legend">
            <li v-for="period in series" :key="period.key">
              <span class="swatch" :class="period.color"></span>{{ period.label }}
            </li>
          </ul>
          <details v-for="group in breakdown.filter(hasAmounts)" :key="group.key" class="chart-group">
            <summary>
              <span>{{ group.label }}</span>
              <span class="group-change">{{ signedMinor(delta(group)) }}<template v-if="yoy(group) !== '—'"> · {{ yoy(group) }}</template></span>
              <span class="chart-bars" :style="{ '--amount-width': chartAmountWidth + 'ch' }">
                <span v-for="period in series" :key="period.key" class="chart-bar-row">
                  <span class="chart-track" aria-hidden="true">
                    <span v-if="group.current_minor < 0 || group.prior_minor < 0" class="chart-zero" :style="{ insetInlineStart: chartPosition(group, 0).insetInlineStart }"></span>
                    <span class="chart-fill" :class="period.color" :style="chartPosition(group, group[period.key])"></span>
                  </span>
                  <span class="chart-amount"><span class="sr-only">{{ period.label }} </span>{{ formatMinor(group[period.key]) }}</span>
                </span>
              </span>
            </summary>
            <div class="category-table-scroll">
              <table class="category-table" :aria-label="`${group.label}分类明细`">
                <thead>
                  <tr>
                    <th scope="col">分类</th>
                    <th scope="col" aria-sort="descending">本期 ↓</th>
                    <th scope="col">去年同期</th>
                    <th scope="col">同比变化</th>
                  </tr>
                </thead>
                <tbody>
                  <tr v-for="item in group.items" :key="item.id">
                    <th scope="row">
                      <span class="category-name">{{ item.name }}</span>
                      <ul v-if="item.tags?.length" class="category-tags" aria-label="标签">
                        <li v-for="tag in item.tags" :key="tag.tag">#{{ tag.tag }} · {{ tag.count }} 次</li>
                      </ul>
                    </th>
                    <td>{{ formatMinor(item.current_minor) }}</td>
                    <td>{{ formatMinor(item.prior_minor) }}</td>
                    <td>{{ signedMinor(delta(item)) }}<span class="change-rate">{{ yoy(item) }}</span></td>
                  </tr>
                </tbody>
              </table>
            </div>
          </details>
        </template>
      </section>
      <section v-if="increases.length" class="card panel">
        <h2>增长最多的分类</h2>
        <details v-for="item in increases" :key="item.id">
          <summary>{{ item.name }} <strong>{{ signedMinor(delta(item)) }}</strong></summary>
          <p>本期 {{ formatMinor(item.current_minor) }} · 去年同期 {{ formatMinor(item.prior_minor) }} · {{ yoy(item) }}</p>
        </details>
      </section>
      <details class="card panel">
        <summary>调整分类归属</summary>
        <p>调整后两期会一起重算。专用于特殊支出的分类可设为「不计入消费」。</p>
        <p v-if="saving" role="status">正在保存…</p>
        <p v-if="saveError" role="alert">{{ saveError }}</p>
        <p v-if="saved" role="status">{{ saved }}</p>
        <label v-for="item in report.items" :key="item.id" class="mapping">
          {{ item.name }}
          <select :aria-label="item.name" :value="item.group" :disabled="!!saving" @change="move(item, $event)">
            <option v-for="[key, label] in mappingGroups" :key="key" :value="key">{{ label }}</option>
          </select>
        </label>
      </details>
    </template>
  </section>
</template>

<style scoped>
.spending-page { display: grid; gap: 1rem; }
.page-head, .period-controls, .mapping { display: flex; flex-wrap: wrap; gap: .75rem; align-items: center; }
.panel { padding: 1rem; }
h2 { margin: 0 0 .75rem; font-size: 1.1rem; }
.metrics { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 14rem), 1fr)); gap: 1rem; }
dt { font-size: .85rem; }
dd { margin: .25rem 0 0; font-weight: 700; }
details:not(.panel), .mapping { border-top: 1px solid var(--line, #ebe2d6); padding: .65rem 0; }
summary { cursor: pointer; }
summary strong { margin-inline-start: .5rem; }
.category-tags { display: flex; flex-wrap: wrap; gap: .2rem; margin: .25rem 0 0; padding: 0; list-style: none; font-size: .8em; font-weight: 400; }
.category-tags li { border-radius: .4rem; padding: .1rem .3rem; background: var(--bg); overflow-wrap: anywhere; min-width: 0; }
.category-table-scroll { margin-block: .75rem .25rem; overflow-x: auto; }
.category-table { width: 100%; border-collapse: collapse; font-size: .875rem; font-variant-numeric: tabular-nums; }
.category-table th, .category-table td { padding: .5rem .4rem; border-bottom: 1px solid var(--border); }
.category-table thead { background: var(--bg); }
.category-table th { text-align: left; }
.category-table td, .category-table th:not(:first-child) { text-align: right; white-space: nowrap; }
.category-table tbody tr:last-child > * { border-bottom: 0; }
.change-rate { display: block; font-size: .8em; }
@media (max-width: 450px) {
  .category-table { font-size: .75rem; }
  .category-table th, .category-table td { padding-inline: .25rem; }
}
.mapping { justify-content: space-between; }
.comparison { --spending-current: var(--primary-deep); --spending-prior: #e5c29a; }
.chart-caption { margin: 0 0 .5rem; color: var(--muted); font-size: .85rem; }
.chart-legend { display: flex; flex-wrap: wrap; gap: 1rem; padding: 0; margin: 0 0 .65rem; list-style: none; font-size: .85rem; }
.chart-legend li { display: flex; align-items: center; gap: .35rem; }
.swatch { width: .7rem; height: .7rem; border-radius: 50%; }
.current { background: var(--spending-current); }
.prior { background: var(--spending-prior); }
.chart-group summary { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: .5rem; align-items: baseline; font-weight: 700; }
.chart-group summary::after { content: '⌄'; grid-column: 2; grid-row: 2; justify-self: end; }
.chart-group[open] summary::after { transform: rotate(180deg); }
.group-change { text-align: end; font-size: .85rem; font-variant-numeric: tabular-nums; }
.chart-bars { display: grid; font-size: .85rem; font-variant-numeric: tabular-nums; grid-column: 1 / -1; grid-row: 2; gap: .25rem; padding-inline-end: 1rem; }
.chart-bar-row { display: grid; grid-template-columns: minmax(0, 1fr) var(--amount-width); gap: .5rem; align-items: center; }
.chart-track { display: block; position: relative; height: .65rem; border-radius: 999px; background: var(--bg); }
.chart-zero { position: absolute; inset-block: 0; border-inline-start: 1px solid var(--muted); }
.chart-fill { position: absolute; inset-block: 0; border-radius: inherit; }
.chart-amount { text-align: end; }
.comparison-empty { padding-block: .5rem; }
</style>
