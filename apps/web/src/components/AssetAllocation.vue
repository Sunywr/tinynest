<script setup lang="ts">
import SurfaceTransition from "./SurfaceTransition.vue"
import { Plus, Settings2 } from 'lucide-vue-next'
import { computed, ref, watch } from 'vue'
import { ApiError, api, type Account, type InvestmentOverview, type ClosedHolding } from '../services/api'
import { formatMinor } from '../services/format'
import { useToast } from '../composables/useToast'

const { toast, error: toastError } = useToast()
const props = defineProps<{ scope: string; accounts: Account[]; revision: number }>()
const activeGroup = defineModel<string>('activeGroup', { required: true })
const emit = defineEmits<{ holding: [id: string] }>()
const groups = [
  { key: 'fixed', name: '稳健', target: 50, children: ['存款', '国债', '低风险固收', '现金（备用）'] },
  { key: 'equity', name: '进取', target: 40, children: ['股票', '权益类基金'] },
  { key: 'gold', name: '黄金', target: 5, children: ['黄金'] },
  { key: 'cash', name: '现金', target: 5, children: ['日常现金'] },
]
const stockStrategies = [
  { key: '防御股息型', name: '防御股息型' },
  { key: '进攻波段型', name: '进攻波段型' },
  { key: '股票现金', name: '现金' },
]
const categories = [...groups.flatMap(group => group.children), ...stockStrategies.map(item => item.key)]
type Other = { name: string; category: string; minor: number }
type Settings = {
  targets: number[]
  weights: (number | null)[][]
  stockWeights: (number | null)[]
  threshold: number
  assigned: Record<string, string>
  other: Other[]
}
const defaults = (): Settings => ({
  targets: groups.map(group => group.target),
  weights: groups.map(group => group.children.map(() => null)),
  stockWeights: stockStrategies.map(() => null),
  threshold: 5,
  assigned: {},
  other: [],
})
const settings = ref(defaults())
const draft = ref(defaults())
const dialog = ref<HTMLDialogElement>()
const otherDialog = ref<HTMLDialogElement>()
const newAsset = ref<Other>({ name: '', category: '', minor: 0 })
const createError = ref('')
const showSold = ref(false)
const selected = ref<string[]>([])
const category = ref('')
const saveError = ref('')
const overview = ref<InvestmentOverview>()
const closed = ref<ClosedHolding[]>([])
const status = ref<'loading' | 'error' | 'ready'>('loading')
const storageKey = computed(() => 'tinynest.asset-allocation.v1.' + props.scope)

const settingsRevision = ref(0)
const saving = ref(false)

function legacySettings(key: string): Settings | null {
  try {
    const saved = localStorage.getItem(key)
    if (!saved) return null
    const value = { ...defaults(), ...JSON.parse(saved) }
    return JSON.stringify(value) === JSON.stringify(defaults()) ? null : value
  } catch {
    return null
  }
}

watch(storageKey, () => {
  dialog.value?.close()
  otherDialog.value?.close()
  showSold.value = false
  settings.value = defaults()
  settingsRevision.value = 0
})

watch(() => [props.scope, props.revision], async (_, __, onCleanup) => {
  let canceled = false
  onCleanup(() => { canceled = true })
  status.value = 'loading'
  try {
    const key = storageKey.value
    const [result, initial] = await Promise.all([api.allocationInvestments(), api.allocationSettings<Settings>()])
    if (canceled) return
    let config = initial
    const legacy = config.settings === null ? legacySettings(key) : null
    if (legacy) {
      try {
        config = await api.saveAllocationSettings(legacy, 0)
      } catch (err) {
        if (!(err instanceof ApiError)) throw err
        if (err.status === 409) config = await api.allocationSettings<Settings>()
        else if (err.status !== 403) throw err
        else config = { settings: legacy, revision: 0 }
      }
    }
    if (canceled) return
    settings.value = config.settings ?? defaults()
    settingsRevision.value = config.revision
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
    { id: 'broker:' + account.id, name: account.name + ' · 现金', value: account.cash_minor, sold: false, fallback: account.kind === 'security' ? '股票现金' : '日常现金' },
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
const unclassified = computed(() => bucket('待分类').filter(row => showSold.value || !row.sold))
const valueOf = (name: string) => bucket(name).reduce((sum, row) => sum + Math.max(0, row.value), 0)
const stockValue = computed(() => valueOf('股票') + stockStrategies.reduce((sum, item) => sum + valueOf(item.key), 0))
const percent = (value: number, base: number) => base > 0 ? value / base * 100 : 0
const display = (value: number) => value.toLocaleString('zh-CN', { maximumFractionDigits: 2 }) + '%'
const cards = computed(() => groups.map((group, index) => {
  const value = group.children.reduce((sum, child) => sum + (child === '股票' ? stockValue.value : valueOf(child)), 0)
  const actual = percent(value, total.value)
  const target = settings.value.targets[index]
  const targetBp = BigInt(Math.round(target * 100))
  const plannedMinor = Number((BigInt(total.value) * targetBp + 5_000n) / 10_000n)
  const difference = value - plannedMinor
  const details = group.children.flatMap((child, childIndex) => {
    const item = {
      key: child, name: child, value: child === '股票' ? stockValue.value : valueOf(child), base: value,
      target: settings.value.weights[index][childIndex] ?? 100 / group.children.length,
      strategy: false,
    }
    if (child !== '股票') return [item]
    return [item, ...stockStrategies.map((strategy, strategyIndex) => ({
      ...strategy, value: valueOf(strategy.key), base: stockValue.value,
      target: settings.value.stockWeights[strategyIndex] ?? 100 / stockStrategies.length,
      strategy: true,
    }))]
  })
  return { ...group, value, actual, target, difference, details }
}))

function formatDifference(minor: number) {
  const sign = minor > 0 ? '+' : minor < 0 ? '−' : ''
  return sign + formatMinor(Math.abs(minor))
}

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

function openOther() {
  newAsset.value = { name: '', category: '', minor: 0 }
  createError.value = ''
  otherDialog.value?.querySelector('form')?.reset()
  otherDialog.value?.showModal()
}

function validOther(item: Other) {
  return item.name.trim() && item.category.trim() && Number.isSafeInteger(item.minor) && item.minor >= 0
}

async function persist(next: Settings) {
  const key = storageKey.value
  saving.value = true
  try {
    const result = await api.saveAllocationSettings(next, settingsRevision.value)
    if (storageKey.value === key) {
      settings.value = result.settings
      settingsRevision.value = result.revision
    }
  } finally {
    saving.value = false
  }
}

function saveMessage(err: unknown) {
  if (err instanceof ApiError && err.status === 409) return '家庭资产配置已更新，请刷新后重试。'
  return '家庭资产配置保存失败，请重试。'
}

async function classifyRow(id: string, event: Event) {
  if (saving.value || status.value !== 'ready') return
  const select = event.currentTarget as HTMLSelectElement
  if (!categories.includes(select.value)) return
  try {
    await persist({ ...settings.value, assigned: { ...settings.value.assigned, [id]: select.value } })
    toast('分类已保存')
  } catch (err) {
    select.value = ''
    toastError(saveMessage(err))
  }
}

async function createOther() {
  if (saving.value || status.value !== 'ready') return
  if (!validOther(newAsset.value)) {
    createError.value = '请检查资产的名称、分类及金额。'
    return
  }
  try {
    await persist({ ...settings.value, other: [...settings.value.other, { ...newAsset.value }] })
    otherDialog.value?.close()
  } catch (err) {
    createError.value = saveMessage(err)
  }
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

async function save() {
  if (saving.value || status.value !== 'ready') return
  if (selected.value.length) {
    saveError.value = '请先应用批量分类，或取消勾选。'
    return
  }
  if (!validTargets(draft.value.targets) || [...draft.value.weights, draft.value.stockWeights].some(weights =>
    !weights.every(value => value === null || typeof value === 'string') && !validTargets(weights.map(value => value ?? NaN)))) {
    saveError.value = '大类目标合计须为 100%。每组细类请全部留空以均分，或填写合计 100%。'
    return
  }
  draft.value.weights = draft.value.weights.map(weights => weights.map(value => typeof value === 'number' ? value : null))
  draft.value.stockWeights = draft.value.stockWeights.map(value => typeof value === 'number' ? value : null)
  if (typeof draft.value.threshold !== 'number' || draft.value.threshold < 0 || draft.value.threshold > 100 ||
      draft.value.other.some(item => !validOther(item))) {
    saveError.value = '请检查偏离阈值和其他资产的名称、分类及金额。'
    return
  }
  try {
    await persist(draft.value)
    dialog.value?.close()
  } catch (err) {
    saveError.value = saveMessage(err)
  }
}

function setOtherAmount(item: Other, event: Event) {
  const raw = (event.target as HTMLInputElement).value
  item.minor = /^\d+(\.\d{1,2})?$/.test(raw) ? Number(raw.split('.')[0]) * 100 + Number((raw.split('.')[1] ?? '').padEnd(2, '0')) : NaN
}
</script>

<template>
  <section class="allocation" aria-label="家庭资产配置">
    <header class="allocation-head allocation-toolbar">
      <h2 class="section-title">家庭资产配置</h2>
      <label class="sold-switch">
        <span class="sold-switch-control">
          <input v-model="showSold" type="checkbox" role="switch" />
          <span class="sold-switch-track" aria-hidden="true"></span>
        </span>
        <span>显示已清仓</span>
      </label>
      <button type="button" class="btn-quiet" :disabled="status !== 'ready' || saving" @click="configure()"><Settings2 :size="16" aria-hidden="true" /> 配置</button>
    </header>
    <p v-if="status !== 'ready'" role="status">{{ status === 'loading' ? '正在读取资产…' : '资产读取失败，请刷新重试。' }}</p>
    <div class="allocation-grid" tabindex="0" role="region" aria-label="四类资产卡片">
      <article v-for="card in cards" :key="card.name" class="card allocation-card">
        <button type="button" class="allocation-trigger" data-repeat-click :class="{ 'is-active': activeGroup === card.key }"
          :aria-expanded="activeGroup === card.key" :aria-controls="'allocation-' + card.key"
          @click="activeGroup = activeGroup === card.key ? '' : card.key">
          <span class="allocation-name">{{ card.name }}</span>
          <strong class="allocation-ratio">{{ status === 'ready' && total ? display(card.actual) : '—' }}<span> / {{ display(card.target) }}</span></strong>
          <span class="allocation-amount">{{ status === 'ready' ? formatMinor(card.value) : '—' }}</span>
          <span class="allocation-difference" :class="{ 'is-outside-target': deviation(card.actual, card.target, total) }">
            <span>偏离计划</span><strong>{{ status === 'ready' ? formatDifference(card.difference) : '—' }}</strong>
          </span>
        </button>
      </article>
    </div>
    <SurfaceTransition v-for="card in cards" :key="card.key" name="flow">
      <section v-show="activeGroup === card.key" :id="'allocation-' + card.key"
        class="allocation-detail" :aria-label="card.name + '分类明细'">
        <div v-if="status === 'ready'" class="card allocation-card">
          <div class="line"><h3>{{ card.name }}</h3><strong>{{ formatMinor(card.value) }}</strong></div>
          <div class="allocation-detail-actions">
            <p class="mix-caption">实际 {{ total ? display(card.actual) : '—' }} · 目标 {{ display(card.target) }}
              <b v-if="deviation(card.actual, card.target, total)">{{ deviation(card.actual, card.target, total) }}</b>
            </p>
            <slot :name="card.key + '-actions'" />
          </div>
          <div class="allocation-table-scroll" role="region" :aria-label="card.name + '表格滚动区'" tabindex="0">
            <table class="allocation-table" :aria-label="card.name + '资产明细'">
              <thead>
                <tr><th scope="col">分类 / 持仓</th><th scope="col">金额</th><th scope="col">实际</th><th scope="col">目标</th></tr>
              </thead>
              <tbody v-for="item in card.details" :key="item.key" :aria-label="item.key">
                <tr class="allocation-subtotal" :class="{ 'stock-strategy': item.strategy }">
                  <th scope="row">{{ item.name }}</th>
                  <td>{{ formatMinor(item.value) }}</td>
                  <td>
                    {{ item.base ? display(percent(item.value, item.base)) : '—' }}
                    <small v-if="deviation(percent(item.value, item.base), item.target, item.base)" class="allocation-deviation">
                      {{ deviation(percent(item.value, item.base), item.target, item.base) }}
                    </small>
                  </td>
                  <td>{{ display(item.target) }}</td>
                </tr>
                <tr v-for="row in bucket(item.key).filter(row => showSold || !row.sold)" :key="row.id" class="allocation-holding">
                  <th scope="row">
                    <button v-if="row.id.startsWith('holding:')" type="button" class="btn-ghost holding-link"
                      @click="emit('holding', row.id.slice(8))">{{ row.name }}</button>
                    <span v-else>{{ row.name }}</span>
                    <select v-if="item.key === '股票'" class="pending-category" :aria-label="'细分 ' + row.name" :disabled="saving" @change="classifyRow(row.id, $event)">
                      <option value="" selected disabled>选择股票细分</option>
                      <option v-for="strategy in stockStrategies" :key="strategy.key" :value="strategy.key">{{ strategy.name }}</option>
                    </select>
                  </th>
                  <td>{{ row.sold ? '已清仓' : formatMinor(row.value) }}</td>
                  <td colspan="2"></td>
                </tr>
              </tbody>
            </table>
          </div>
        </div>
        <slot :name="card.key" />
      </section>
    </SurfaceTransition>
    <details v-if="status === 'ready' && unclassified.length" class="card allocation-card">
      <summary>待分类 · {{ formatMinor(valueOf('待分类')) }}</summary>
      <div v-for="row in unclassified" :key="row.id" class="pending-row">
        <div class="line"><span>{{ row.name }}</span><span>{{ row.sold ? '已清仓' : formatMinor(row.value) }}</span></div>
        <select class="pending-category" :aria-label="'归类 ' + row.name" :disabled="saving" @change="classifyRow(row.id, $event)">
          <option value="" selected disabled>选择分类</option>
          <optgroup v-for="group in groups" :key="group.key" :label="group.name">
            <option v-for="child in group.children" :key="child">{{ child }}</option>
          </optgroup>
          <optgroup label="进取 · 股票细分">
            <option v-for="item in stockStrategies" :key="item.key" :value="item.key">{{ item.name }}</option>
          </optgroup>
        </select>
      </div>
    </details>
    <Teleport defer to="#other-assets-placement">
      <section class="card allocation-card" aria-labelledby="other-assets-title">
        <header class="allocation-head">
          <h3 id="other-assets-title">其他资产</h3>
          <button type="button" class="btn-quiet" aria-haspopup="dialog" data-repeat-click :disabled="status !== 'ready' || saving" @click="openOther"><Plus :size="16" aria-hidden="true" /> 创建资产</button>
        </header>
        <p v-if="!settings.other.length" class="mix-caption">暂无其他资产</p>
        <div v-for="(item, index) in settings.other" :key="index" class="line">
          <span>{{ item.category }} · {{ item.name }}</span><strong>{{ formatMinor(item.minor) }}</strong>
        </div>
      </section>
    </Teleport>

    <dialog ref="dialog" class="card allocation-dialog" aria-labelledby="asset-allocation-dialog-title">
      <form class="allocation" @submit.prevent="save">
        <header class="allocation-head"><h2 id="asset-allocation-dialog-title" class="section-title">配置家庭资产</h2></header>
        <small>配置保存在当前浏览器。其他资产单独列示，四类仓位按可配置资产计算。</small>
        <label class="line">偏离提醒（百分点）<input v-model.number="draft.threshold" type="number" min="0" max="100" step="0.01" required /></label>
        <fieldset v-for="(group, index) in groups" :key="group.name">
          <legend>{{ group.name }}</legend>
          <label class="line">大类目标（%）<input v-model.number="draft.targets[index]" type="number" min="0" max="100" step="0.01" required /></label>
          <label v-for="(child, childIndex) in group.children" :key="child" class="line">{{ child }}（%）
            <input v-model.number="draft.weights[index][childIndex]" type="number" min="0" max="100" step="0.01" :placeholder="display(100 / group.children.length)" />
          </label>
          <fieldset v-if="group.key === 'equity'">
            <legend>股票细分</legend>
            <label v-for="(item, strategyIndex) in stockStrategies" :key="item.key" class="line">{{ item.name }}（%）
              <input v-model.number="draft.stockWeights[strategyIndex]" type="number" min="0" max="100" step="0.01"
                :placeholder="display(100 / stockStrategies.length)" />
            </label>
          </fieldset>
        </fieldset>
        <fieldset v-if="status === 'ready'">
          <legend>批量分类</legend>
          <label class="sold-switch">
            <span class="sold-switch-control">
              <input v-model="showSold" type="checkbox" role="switch" />
              <span class="sold-switch-track" aria-hidden="true"></span>
            </span>
            <span>显示已清仓</span>
          </label>
          <div class="batch-list">
            <label v-for="row in visibleRows" :key="row.id" class="toggle">
              <input v-model="selected" type="checkbox" :value="row.id" />
              <span>{{ row.name }} · {{ draft.assigned[row.id] ?? row.fallback }}{{ row.sold ? ' · 已清仓' : '' }}</span>
            </label>
          </div>
          <div class="line">
            <select v-model="category" aria-label="批量分类目标">
              <option value="">选择分类</option>
              <optgroup label="股票细分">
                <option v-for="item in stockStrategies" :key="item.key" :value="item.key">{{ item.key }}</option>
              </optgroup>
              <optgroup v-for="group in groups" :key="group.key" :label="group.name">
                <option v-for="child in group.children" :key="child">{{ child }}</option>
              </optgroup>
              <option>待分类</option>
            </select>
            <button type="button" class="btn-quiet" :disabled="!selected.length || !category" @click="assign">应用分类</button>
          </div>
        </fieldset>
        <fieldset>
          <legend>其他资产</legend>
          <div v-for="(item, index) in draft.other" :key="index" class="other-edit">
            <input v-model.trim="item.category" aria-label="自定义分类" placeholder="分类，如保险" maxlength="40" required />
            <input v-model.trim="item.name" aria-label="资产名称" placeholder="资产名称" maxlength="80" required />
            <input :value="Number.isFinite(item.minor) ? item.minor / 100 : undefined" type="number" step="0.01" min="0" aria-label="估值（元）" required @change="setOtherAmount(item, $event)" />
            <button type="button" class="btn-quiet" @click="draft.other.splice(index, 1)">移除</button>
          </div>
          <button type="button" class="btn-quiet" @click="draft.other.push({ name: '', category: '', minor: 0 })">添加其他资产</button>
        </fieldset>
        <p v-if="saveError" role="alert">{{ saveError }}</p>
        <footer class="allocation-head">
          <button type="button" class="btn-quiet" @click="dialog?.close()">取消</button>
          <button class="btn-primary" type="submit">保存配置</button>
        </footer>
      </form>
    </dialog>

    <dialog ref="otherDialog" class="card allocation-dialog" aria-labelledby="create-other-title">
      <form class="allocation" @submit.prevent="createOther">
        <h2 id="create-other-title" class="section-title">创建其他资产</h2>
        <label class="line">自定义分类<input v-model.trim="newAsset.category" maxlength="40" required /></label>
        <label class="line">资产名称<input v-model.trim="newAsset.name" maxlength="80" required /></label>
        <label class="line">估值（元）<input type="number" min="0" step="0.01" required @input="setOtherAmount(newAsset, $event)" /></label>
        <p v-if="createError" role="alert">{{ createError }}</p>
        <footer class="allocation-head">
          <button type="button" class="btn-quiet" @click="otherDialog?.close()">取消</button>
          <button type="submit" class="btn-primary">保存资产</button>
        </footer>
      </form>
    </dialog>
  </section>
</template>

<style scoped>
.allocation, .allocation-card { display: grid; gap: 12px; min-width: 0; }
.allocation-head, .line { display: flex; justify-content: space-between; align-items: baseline; gap: 12px; }
.allocation-toolbar { justify-content: flex-start; align-items: center; flex-wrap: wrap; }
.allocation-toolbar > .btn-quiet { margin-inline-start: auto; }
.allocation-toolbar .sold-switch { white-space: nowrap; }
@media (max-width: 420px) {
  .allocation-toolbar { gap: 8px; }
  .allocation-toolbar > .section-title { font-size: 0.875rem; }
  .allocation-toolbar > .sold-switch { font-size: 0.75rem; gap: 6px; }
  .allocation-toolbar > .btn-quiet { font-size: 0.875rem; padding-inline: 8px; }
}
.allocation-grid { display: grid; grid-template-columns: repeat(4, minmax(64px, 1fr)); gap: 12px; overflow-x: auto; padding: 2px 2px 8px; scroll-snap-type: x proximity; }
.allocation-grid article { min-width: 0; scroll-snap-align: start; }
@media (max-width: 599px) {
  .allocation-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); overflow: visible; }
  .allocation-grid article { padding: 0; }
  .allocation-grid .allocation-trigger { padding: 12px 8px; }
  .allocation-difference { flex-direction: column; }
}
.allocation-trigger { display: grid; grid-template-columns: minmax(0, 1fr); justify-items: center; gap: 6px; width: 100%; height: 100%; text-align: center; padding: 12px 4px; border: 1px solid transparent; border-radius: inherit; background: transparent; color: inherit; font: inherit; cursor: pointer; }
.allocation-trigger.is-active { border-color: var(--primary); background: var(--soft); }
.allocation-trigger:focus-visible { outline-offset: -3px; }
.allocation-name { font-weight: 700; }
.allocation-difference { display: flex; flex-wrap: wrap; justify-content: center; gap: 2px 5px; color: var(--muted); font-size: 0.75rem; min-width: 0; max-width: 100%; }
.allocation-difference strong { font-variant-numeric: tabular-nums; overflow-wrap: anywhere; min-width: 0; }
.allocation-difference.is-outside-target strong { color: var(--primary-deep); }
.allocation-ratio { font-variant-numeric: tabular-nums; }
.allocation-ratio span { color: var(--muted); font-weight: 500; }
@media (max-width: 420px) {
  .allocation-ratio { font-size: clamp(0.625rem, 2.8vw, 0.75rem); }
}
.allocation-amount { color: var(--muted); font-size: 0.75rem; font-variant-numeric: tabular-nums; min-width: 0; max-width: 100%; overflow-wrap: anywhere; }
.sold-switch { display: inline-flex; width: fit-content; min-height: 44px; align-items: center; gap: 9px; color: var(--text); font-weight: 600; cursor: pointer; }
.sold-switch-control { position: relative; display: grid; width: 38px; height: 22px; flex-shrink: 0; }
.sold-switch-control input { position: absolute; inset: 0; z-index: 1; width: 100%; height: 100%; margin: 0; opacity: 0; cursor: pointer; }
.sold-switch-track { display: grid; align-items: center; padding-inline: 2px; border: 1px solid var(--border); border-radius: 999px; background: var(--soft); transition: background-color 160ms; }
.sold-switch-track::before { content: ''; width: 16px; height: 16px; border-radius: 50%; background: var(--card); border: 1px solid var(--border); transition: transform 160ms; }
.sold-switch-control input:checked + .sold-switch-track { background: var(--primary); border-color: var(--primary); }
.sold-switch-control input:checked + .sold-switch-track::before { transform: translateX(16px); }
.sold-switch-control input:focus-visible + .sold-switch-track { outline: 2px solid var(--primary-deep); outline-offset: 3px; }
@media (prefers-reduced-motion: reduce) {
  .sold-switch-track, .sold-switch-track::before { transition: none; }
}
.allocation-detail { display: grid; gap: 12px; min-width: 0; }
.holding-link { text-align: start; justify-content: start; padding-inline: 0; }

.allocation-card { padding: 16px; align-content: start; }
h3, p { margin: 0; }
h3 { font-size: 1rem; }
.allocation-detail-actions { display: flex; align-items: center; justify-content: space-between; flex-wrap: wrap; gap: 8px 12px; }
.mix-caption, small { color: var(--text-muted, #6d5d55); }
.mix-caption b, [role="alert"] { color: #9a4326; }
summary { cursor: pointer; }
.allocation-table-scroll { overflow-x: auto; min-width: 0; }
.allocation-table { width: 100%; min-width: 280px; border-collapse: collapse; font-size: 0.875rem; }
.allocation-table th, .allocation-table td { padding: 7px 8px; border-bottom: 1px solid var(--border); vertical-align: middle; }
.allocation-table th { text-align: start; overflow-wrap: anywhere; }
.allocation-table td, .allocation-table thead th:not(:first-child) { text-align: end; font-variant-numeric: tabular-nums; }
.allocation-table thead { color: var(--muted); }
.allocation-subtotal { background: var(--soft); }
.allocation-subtotal th, .allocation-subtotal td { font-weight: 650; }
.stock-strategy th { padding-inline-start: 16px; }
.allocation-holding th { padding-inline-start: 20px; font-weight: 400; }
.allocation-holding .holding-link { min-height: 32px; padding-block: 4px; overflow-wrap: anywhere; }
.allocation-holding select { display: block; margin-block: 2px 4px; max-width: 100%; }
.allocation-deviation { display: block; color: var(--primary-deep); }
@media (pointer: coarse) {
  .allocation-holding .holding-link { min-height: var(--touch-min); }
}
.pending-row { display: grid; gap: 8px; padding-top: 10px; }
.pending-category { justify-self: end; min-height: var(--touch-min); color: var(--primary-deep); background: var(--soft); }
.other-edit { display: grid; gap: 8px; padding-block: 8px; }
.line > :first-child, .toggle span { overflow-wrap: anywhere; }
.line > :last-child { flex-shrink: 0; }
.toggle { display: flex; align-items: flex-start; gap: 8px; }
.allocation-dialog { width: min(560px, calc(100% - 32px)); max-height: 86dvh; margin: auto; padding: 20px; overflow: auto; }
.allocation-dialog::backdrop { background: rgb(40 26 20 / 35%); }
fieldset { min-width: 0; display: grid; gap: 8px; border: 1px solid var(--border, #eadcd1); border-radius: 12px; padding: 12px; }
input:not([type="checkbox"]), select { min-width: 0; padding: 6px 8px; font: inherit; border: 1px solid var(--border, #dbcbbf); border-radius: 8px; }
.line input { width: 88px; }
#create-other-title ~ .line input { width: min(58%, 240px); }
.batch-list { max-height: 220px; overflow: auto; display: grid; gap: 8px; }
</style>
