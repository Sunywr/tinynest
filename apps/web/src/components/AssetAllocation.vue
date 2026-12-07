<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { api, type Account, type InvestmentOverview, type ClosedHolding } from '../services/api'
import { formatMinor } from '../services/format'

const props = defineProps<{ scope: string; accounts: Account[]; revision: number }>()
const groups = [
  { name: '存款、国债、低风险固收及现金', target: 50, children: ['存款', '国债', '低风险固收', '现金（备用）'] },
  { name: '股票、权益类基金', target: 40, children: ['股票', '权益类基金'] },
  { name: '黄金', target: 5, children: ['黄金'] },
  { name: '现金', target: 5, children: ['日常现金'] },
]
const categories = groups.flatMap(group => group.children)
type Other = { name: string; category: string; minor: number }
type Settings = {
  targets: number[]
  weights: (number | null)[][]
  threshold: number
  assigned: Record<string, string>
  other: Other[]
}
const defaults = (): Settings => ({
  targets: groups.map(group => group.target),
  weights: groups.map(group => group.children.map(() => null)),
  threshold: 5,
  assigned: {},
  other: [],
})
const settings = ref(defaults())
const draft = ref(defaults())
const dialog = ref<HTMLDialogElement>()
const showSold = ref(false)
const selected = ref<string[]>([])
const category = ref('')
const saveError = ref('')
const overview = ref<InvestmentOverview>()
const closed = ref<ClosedHolding[]>([])
const status = ref<'loading' | 'error' | 'ready'>('loading')
const storageKey = computed(() => 'tinynest.asset-allocation.v1.' + props.scope)

watch(storageKey, key => {
  dialog.value?.close()
  showSold.value = false
  try {
    const saved = localStorage.getItem(key)
    settings.value = saved ? JSON.parse(saved) : defaults()
  } catch {
    settings.value = defaults()
  }
}, { immediate: true })

watch(() => [props.scope, props.revision], async (_, __, onCleanup) => {
  let canceled = false
  onCleanup(() => { canceled = true })
  status.value = 'loading'
  try {
    const result = await api.allocationInvestments()
    if (canceled) return
    overview.value = result.investments
    closed.value = result.closed_holdings
    status.value = 'ready'
  } catch {
    if (!canceled) status.value = 'error'
  }
}, { immediate: true })

function inferredCategory(kind: string, label: string) {
  const text = kind + ' ' + label
  if (/黄金|gold/i.test(text)) return '黄金'
  if (/国债|treasury/i.test(text)) return '国债'
  if (/存款|deposit/i.test(text)) return '存款'
  if (/债|固收|理财|货币|bond|wealth/i.test(text)) return '低风险固收'
  if (/基金|fund|etf/i.test(text)) return '权益类基金'
  if (/股票|stock|equity/i.test(text)) return '股票'
  return '待分类'
}

const rows = computed(() => [
  ...closed.value.map(holding => ({
    id: 'holding:' + holding.id, name: holding.name + ' · ' + holding.account_name, value: 0,
    sold: true, fallback: inferredCategory(holding.asset_class, holding.asset_label),
  })),
  ...props.accounts.map(account => ({
    id: 'bank:' + account.id, name: account.name, value: account.balance_minor, sold: false, fallback: '日常现金',
  })),
  ...(overview.value?.accounts ?? []).flatMap(account => [
    { id: 'broker:' + account.id, name: account.name + ' · 现金', value: account.cash_minor, sold: false, fallback: '日常现金' },
    ...account.holdings.map(holding => ({
      id: 'holding:' + holding.id, name: holding.name + ' · ' + account.name, value: holding.market_value_minor,
      sold: holding.quantity_micros === 0 && holding.market_value_minor === 0,
      fallback: inferredCategory(holding.asset_class, holding.asset_label),
    })),
  ]),
])
const visibleRows = computed(() => rows.value.filter(row => showSold.value || !row.sold))
const total = computed(() => rows.value.reduce((sum, row) => sum + Math.max(0, row.value), 0))
const bucket = (name: string) => rows.value.filter(row => (settings.value.assigned[row.id] ?? row.fallback) === name)
const valueOf = (name: string) => bucket(name).reduce((sum, row) => sum + Math.max(0, row.value), 0)
const percent = (value: number, base: number) => base > 0 ? value / base * 100 : 0
const display = (value: number) => value.toLocaleString('zh-CN', { maximumFractionDigits: 2 }) + '%'
const cards = computed(() => groups.map((group, index) => {
  const value = group.children.reduce((sum, child) => sum + valueOf(child), 0)
  const actual = percent(value, total.value)
  return { ...group, value, actual, target: settings.value.targets[index], weights: settings.value.weights[index] }
}))

function deviation(actual: number, target: number, base: number) {
  if (base <= 0 || Math.abs(actual - target) <= settings.value.threshold + 1e-8) return ''
  return actual > target ? '高配' : '低配'
}

function configure() {
  draft.value = JSON.parse(JSON.stringify(settings.value))
  selected.value = []
  category.value = ''
  saveError.value = ''
  dialog.value?.showModal()
}

function assign() {
  if (!category.value) return
  for (const id of selected.value) draft.value.assigned[id] = category.value
  selected.value = []
}

function validTargets(values: number[]) {
  return values.every(value => typeof value === 'number' && value >= 0 && value <= 100) &&
    Math.abs(values.reduce((sum, value) => sum + value, 0) - 100) < 1e-8
}

function save() {
  if (selected.value.length) {
    saveError.value = '请先应用批量分类，或取消勾选。'
    return
  }
  if (!validTargets(draft.value.targets) || draft.value.weights.some(weights =>
    !weights.every(value => value === null || typeof value === 'string') && !validTargets(weights.map(value => value ?? NaN)))) {
    saveError.value = '大类目标合计须为 100%。每组细类请全部留空以均分，或填写合计 100%。'
    return
  }
  draft.value.weights = draft.value.weights.map(weights => weights.map(value => typeof value === 'number' ? value : null))
  if (typeof draft.value.threshold !== 'number' || draft.value.threshold < 0 || draft.value.threshold > 100 ||
      draft.value.other.some(item => !item.name.trim() || !item.category.trim() || !Number.isSafeInteger(item.minor) || item.minor < 0)) {
    saveError.value = '请检查偏离阈值和其他资产的名称、分类及金额。'
    return
  }
  try {
    localStorage.setItem(storageKey.value, JSON.stringify(draft.value))
    settings.value = draft.value
    dialog.value?.close()
  } catch {
    saveError.value = '浏览器存储不可用，未保存。'
  }
}

function setOtherAmount(item: Other, event: Event) {
  const raw = (event.target as HTMLInputElement).value
  item.minor = /^\d+(\.\d{1,2})?$/.test(raw) ? Number(raw.split('.')[0]) * 100 + Number((raw.split('.')[1] ?? '').padEnd(2, '0')) : NaN
}
</script>

<template>
  <section class="allocation" aria-label="家庭资产配置">
    <header class="allocation-head">
      <h2 class="section-title">家庭资产配置</h2>
      <button type="button" class="btn-secondary" @click="configure">配置</button>
    </header>
    <p v-if="status !== 'ready'" role="status">{{ status === 'loading' ? '正在读取资产…' : '资产读取失败，请刷新重试。' }}</p>
    <template v-else>
      <label class="toggle"><input v-model="showSold" type="checkbox" /> 显示已清仓</label>
      <div class="allocation-grid">
        <article v-for="card in cards" :key="card.name" class="card allocation-card">
          <h3>{{ card.name }}</h3>
          <strong>{{ formatMinor(card.value) }}</strong>
          <p class="mix-caption">实际 {{ total ? display(card.actual) : '—' }} · 目标 {{ display(card.target) }}
            <b v-if="deviation(card.actual, card.target, total)">{{ deviation(card.actual, card.target, total) }}</b>
          </p>
          <details>
            <summary>分类明细</summary>
            <div v-for="(child, index) in card.children" :key="child" class="detail">
              <div class="line"><strong>{{ child }}</strong><span>{{ formatMinor(valueOf(child)) }}</span></div>
              <small>实际 {{ card.value ? display(percent(valueOf(child), card.value)) : '—' }} · 目标
                {{ display(card.weights[index] ?? 100 / card.children.length) }}
                {{ deviation(percent(valueOf(child), card.value), card.weights[index] ?? 100 / card.children.length, card.value) }}
              </small>
              <div v-for="row in bucket(child).filter(row => showSold || !row.sold)" :key="row.id" class="line">
                <span>{{ row.name }}</span><span>{{ row.sold ? '已清仓' : formatMinor(row.value) }}</span>
              </div>
            </div>
          </details>
        </article>
      </div>
      <details v-if="bucket('待分类').length" class="card allocation-card">
        <summary>待分类 · {{ formatMinor(valueOf('待分类')) }}</summary>
        <div v-for="row in bucket('待分类').filter(row => showSold || !row.sold)" :key="row.id" class="line">
          <span>{{ row.name }}</span><span>{{ row.sold ? '已清仓' : formatMinor(row.value) }}</span>
        </div>
      </details>
    </template>
    <section class="card allocation-card">
      <h3>其他资产</h3>
      <p v-if="!settings.other.length" class="mix-caption">暂无其他资产</p>
      <div v-for="(item, index) in settings.other" :key="index" class="line">
        <span>{{ item.category }} · {{ item.name }}</span><strong>{{ formatMinor(item.minor) }}</strong>
      </div>
    </section>

    <dialog ref="dialog" class="card allocation-dialog">
      <form class="allocation" @submit.prevent="save">
        <header class="allocation-head"><h2 class="section-title">配置家庭资产</h2></header>
        <small>配置保存在当前浏览器。其他资产单独列示，四类仓位按可配置资产计算。</small>
        <label class="line">偏离提醒（百分点）<input v-model.number="draft.threshold" type="number" min="0" max="100" step="0.01" required /></label>
        <fieldset v-for="(group, index) in groups" :key="group.name">
          <legend>{{ group.name }}</legend>
          <label class="line">大类目标（%）<input v-model.number="draft.targets[index]" type="number" min="0" max="100" step="0.01" required /></label>
          <label v-for="(child, childIndex) in group.children" :key="child" class="line">{{ child }}（%）
            <input v-model.number="draft.weights[index][childIndex]" type="number" min="0" max="100" step="0.01" :placeholder="display(100 / group.children.length)" />
          </label>
        </fieldset>
        <fieldset v-if="status === 'ready'">
          <legend>批量分类</legend>
          <label class="toggle"><input v-model="showSold" type="checkbox" /> 显示已清仓</label>
          <div class="batch-list">
            <label v-for="row in visibleRows" :key="row.id" class="toggle">
              <input v-model="selected" type="checkbox" :value="row.id" />
              <span>{{ row.name }} · {{ draft.assigned[row.id] ?? row.fallback }}{{ row.sold ? ' · 已清仓' : '' }}</span>
            </label>
          </div>
          <div class="line">
            <select v-model="category" aria-label="批量分类目标">
              <option value="">选择分类</option>
              <option v-for="item in [...categories, '待分类']" :key="item">{{ item }}</option>
            </select>
            <button type="button" class="btn-secondary" :disabled="!selected.length || !category" @click="assign">应用分类</button>
          </div>
        </fieldset>
        <fieldset>
          <legend>其他资产</legend>
          <div v-for="(item, index) in draft.other" :key="index" class="other-edit">
            <input v-model.trim="item.category" aria-label="自定义分类" placeholder="分类，如保险" maxlength="40" required />
            <input v-model.trim="item.name" aria-label="资产名称" placeholder="资产名称" maxlength="80" required />
            <input :value="Number.isFinite(item.minor) ? item.minor / 100 : undefined" type="number" step="0.01" min="0" aria-label="估值（元）" required @change="setOtherAmount(item, $event)" />
            <button type="button" class="btn-secondary" @click="draft.other.splice(index, 1)">移除</button>
          </div>
          <button type="button" class="btn-secondary" @click="draft.other.push({ name: '', category: '', minor: 0 })">添加其他资产</button>
        </fieldset>
        <p v-if="saveError" role="alert">{{ saveError }}</p>
        <footer class="allocation-head">
          <button type="button" class="btn-secondary" @click="dialog?.close()">取消</button>
          <button class="btn-primary" type="submit">保存配置</button>
        </footer>
      </form>
    </dialog>
  </section>
</template>

<style scoped>
.allocation, .allocation-card { display: grid; gap: 12px; min-width: 0; }
.allocation-head, .line { display: flex; justify-content: space-between; align-items: baseline; gap: 12px; }
.allocation-grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 240px), 1fr)); gap: 12px; }
.allocation-card { padding: 16px; align-content: start; }
h3, p { margin: 0; }
h3 { font-size: 1rem; }
.mix-caption, small { color: var(--text-muted, #6d5d55); }
.mix-caption b, [role="alert"] { color: #9a4326; }
summary { cursor: pointer; }
.detail, .other-edit { display: grid; gap: 8px; padding-block: 8px; }
.line > :first-child, .toggle span { overflow-wrap: anywhere; }
.line > :last-child { flex-shrink: 0; }
.toggle { display: flex; align-items: flex-start; gap: 8px; }
.allocation-dialog { width: min(560px, calc(100% - 32px)); max-height: 86dvh; margin: auto; padding: 20px; overflow: auto; }
.allocation-dialog::backdrop { background: rgb(40 26 20 / 35%); }
fieldset { min-width: 0; display: grid; gap: 8px; border: 1px solid var(--border, #eadcd1); border-radius: 12px; padding: 12px; }
input:not([type="checkbox"]), select { min-width: 0; padding: 6px 8px; font: inherit; border: 1px solid var(--border, #dbcbbf); border-radius: 8px; }
.line input { width: 88px; }
.batch-list { max-height: 220px; overflow: auto; display: grid; gap: 8px; }
</style>
