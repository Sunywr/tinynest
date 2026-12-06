<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { Account, CreditDebtPlan } from '../services/api'
import { formatMinor } from '../services/format'

const props = defineProps<{
  trend: NonNullable<CreditDebtPlan['cash_flow']>
  today: string
  accounts: Account[]
  unconfigured: number
  memberId?: string
  preferenceScope: string
}>()

const preferredAccountId = ref('')
const selectedDay = ref('')
const allMembers = ref(true)
const includeUnbilled = ref(true)
const visibleAccounts = computed(() => props.accounts.filter(item =>
  allMembers.value || item.owner_member_id === props.memberId))
const storageKey = computed(() => props.preferenceScope && `tinynest:cash-flow-account:${props.preferenceScope}`)
watch(storageKey, key => {
  try {
    preferredAccountId.value = key ? localStorage.getItem(key) ?? '' : ''
  } catch {
    preferredAccountId.value = ''
  }
}, { immediate: true })
const account = computed(() => visibleAccounts.value.find(item => item.id === preferredAccountId.value))
const accountId = computed({
  get: () => account.value?.id ?? '',
  set(id: string) {
    preferredAccountId.value = id
    selectedDay.value = ''
    try {
      if (storageKey.value) localStorage.setItem(storageKey.value, id)
    } catch {
      // The selection still works for the current page without storage.
    }
  },
})
const visibleAccountIds = computed(() => new Set(visibleAccounts.value.map(item => item.id)))
const dues = computed(() => props.trend.dues.filter(due =>
  (allMembers.value || due.kind === 'mortgage' || due.owner_member_id === props.memberId) &&
  (includeUnbilled.value || !due.unbilled)).sort((a, b) => a.on.localeCompare(b.on)))
const points = computed(() => {
  const changes = new Map<string, number>()
  for (const entry of props.trend.history) {
    if (!visibleAccountIds.value.has(entry.account_id) || (account.value && entry.account_id !== account.value.id)) continue
    changes.set(entry.on, (changes.get(entry.on) ?? 0) + entry.change_minor)
  }
  for (const due of dues.value) {
    const on = due.on
    changes.set(on, (changes.get(on) ?? 0) - due.amount_minor)
  }

  let balance = 0
  const end = props.trend.end_on
  const result: { on: string; balance: number }[] = []
  for (let day = Date.parse(props.trend.start_on); day <= Date.parse(end); day += 86_400_000) {
    const on = new Date(day).toISOString().slice(0, 10)
    balance += changes.get(on) ?? 0
    result.push({ on, balance })
  }
  return result
})

const todayIndex = computed(() => points.value.findIndex(point => point.on === props.today))
const selectedIndex = computed(() => {
  const index = points.value.findIndex(point => point.on === selectedDay.value)
  return index < 0 ? todayIndex.value : index
})
const focus = computed(() => points.value[selectedIndex.value])
const upcomingPaydays = computed(() => (props.trend.paydays ?? []).filter(on => on >= props.today).slice(0, 2))
const paydayMarkers = computed(() => upcomingPaydays.value
  .map(on => ({ on, index: points.value.findIndex(point => point.on === on) }))
  .filter(marker => marker.index >= 0))
const summaries = computed(() => {
  const forecast = points.value.slice(todayIndex.value)
  const paydays = upcomingPaydays.value
  return (paydays.length ? paydays : [props.trend.end_on]).map(on => ({
    on,
    payday: paydays.length > 0,
    lowest: forecast.reduce<(typeof forecast)[number] | undefined>((low, point) =>
      point.on <= on && (!low || point.balance < low.balance) ? point : low, undefined),
  }))
})
const min = computed(() => Math.min(0, ...points.value.map(point => point.balance)))
const max = computed(() => Math.max(0, ...points.value.map(point => point.balance)))
const x = (index: number) => 4 + 592 * index / Math.max(1, points.value.length - 1)
const y = (balance: number) => 12 + 156 * (max.value - balance) / Math.max(1, max.value - min.value)
const line = (from: number, to: number) => points.value.slice(from, to)
  .map((point, index) => `${x(from + index)},${y(point.balance)}`).join(' ')

function selectPoint(event: PointerEvent) {
  const bounds = (event.currentTarget as SVGSVGElement).getBoundingClientRect()
  const position = ((event.clientX - bounds.left) / bounds.width * 600 - 4) / 592
  const index = Math.max(0, Math.min(points.value.length - 1, Math.round(position * (points.value.length - 1))))
  selectedDay.value = points.value[index].on
}
</script>

<template>
  <section class="card cash-trend" aria-label="现金流趋势">
    <header>
      <h2>现金流趋势</h2>
      <select v-model="accountId" aria-label="现金账户">
        <option value="">全部现金账户</option>
        <option v-for="item in visibleAccounts" :key="item.id" :value="item.id">{{ item.name }}</option>
      </select>
    </header>
    <div class="trend-filters">
      <label v-if="memberId"><input v-model="allMembers" type="checkbox" @change="selectedDay = ''"> 所有人</label>
      <label><input v-model="includeUnbilled" type="checkbox"> 计入最新未出账单</label>
    </div>
    <p class="trend-note">预测至 {{ trend.end_on }} · 信用卡、房贷实付、现金保费</p>
    <p v-if="unconfigured" class="trend-note">{{ unconfigured }} 张卡未配置还款计划</p>
    <template v-for="summary in summaries" :key="summary.on">
      <p v-if="summary.lowest" class="minimum" :class="{ deficit: summary.lowest.balance < 0 }">
        截至 {{ summary.on }}{{ summary.payday ? ' 发薪日' : '' }} ·
        最低预计余额 <strong>{{ formatMinor(summary.lowest.balance) }}</strong> · {{ summary.lowest.on }}
        <span v-if="summary.lowest.balance < 0"> · 资金缺口</span>
        <span v-else> · 无预计缺口</span>
      </p>
    </template>

    <svg v-if="focus" viewBox="0 0 600 180" preserveAspectRatio="none" aria-hidden="true"
      @pointermove="selectPoint" @pointerdown="selectPoint">
      <line x1="4" x2="596" :y1="y(0)" :y2="y(0)" class="zero" />
      <line v-for="marker in paydayMarkers" :key="marker.on" :data-payday="marker.on"
        :x1="x(marker.index)" :x2="x(marker.index)" y1="4" y2="176" class="payday-line" />
      <polyline :points="line(0, todayIndex + 1)" class="actual" />
      <polyline :points="line(todayIndex, points.length)" class="forecast" />
      <circle :cx="x(selectedIndex)" :cy="y(focus.balance)" r="4" />
    </svg>
    <div v-if="focus" class="timeline">
      <span>{{ trend.start_on.slice(5) }}</span>
      <span>今天 {{ today.slice(5) }}</span>
      <span>{{ trend.end_on.slice(5) }}</span>
    </div>
    <label v-if="focus" class="day-picker">
      <span>{{ focus.on }} · {{ focus.on >= today ? '预计余额' : '记账余额' }} <strong>{{ formatMinor(focus.balance) }}</strong></span>
      <input :value="selectedIndex" type="range" min="0" :max="points.length - 1" aria-label="查看每日余额"
        :aria-valuetext="`${focus.on} ${formatMinor(focus.balance)}`"
        @input="selectedDay = points[Number(($event.target as HTMLInputElement).value)].on">
    </label>
    <p class="trend-note legend">
      <span>实线 记账余额</span><span>虚线 预计余额</span><span>横虚线 零余额</span>
      <span v-if="paydayMarkers.length">纵虚线 发薪日 {{ paydayMarkers.map(marker => marker.on.slice(5)).join('、') }}</span>
    </p>
    <details v-if="dues.length">
      <summary>查看还款明细</summary>
      <ul>
        <li v-for="(due, index) in dues" :key="index">
          <span>{{ due.on }} · {{ due.name }}<template v-if="due.unbilled"> · 未出账预计</template></span>
          <strong>{{ formatMinor(due.amount_minor) }}</strong>
        </li>
      </ul>
    </details>
  </section>
</template>

<style scoped>
.cash-trend { padding: 1rem; display: grid; gap: .75rem; min-width: 0; }
header, .legend, .timeline, li { display: flex; justify-content: space-between; gap: .5rem; }
header { align-items: center; flex-wrap: wrap; }
h2, p { margin: 0; }
h2 { font-size: 1.1rem; }
select { max-width: 100%; min-height: 44px; font: inherit; }
.trend-note, .timeline { font-size: .82rem; color: var(--text-muted, #625654); }
.legend { flex-wrap: wrap; justify-content: flex-start; column-gap: 1rem; }
.minimum { font-size: .9rem; }
.minimum strong { font-size: 1.1rem; }
.deficit { color: #a93f38; }
svg { width: 100%; height: clamp(120px, 26vw, 240px); color: #50746a; }
polyline, line { fill: none; vector-effect: non-scaling-stroke; stroke: currentColor; }
polyline { stroke-width: 2.5; stroke-linejoin: round; }
circle { fill: currentColor; }
.forecast, .payday-line, .zero { stroke-dasharray: 5 4; }
.payday-line { opacity: .65; }
.zero { stroke: #a96258; }
.day-picker { display: grid; gap: .25rem; font-size: .9rem; }
.trend-filters { display: flex; flex-wrap: wrap; gap: .5rem 1rem; }
.trend-filters label { display: flex; align-items: center; min-height: 36px; font-size: .85rem; }
input { accent-color: #50746a; }
.day-picker input { width: 100%; min-height: 30px; }
summary { cursor: pointer; padding-block: .4rem; }
ul { list-style: none; padding: 0; margin: 0; font-size: .85rem; }
li { padding-block: .35rem; align-items: baseline; }
li strong { white-space: nowrap; }
</style>
