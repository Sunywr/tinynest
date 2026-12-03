<script setup lang="ts">
import { computed } from 'vue'
import type { MarketDetail } from '../services/stockMarket'

const props = defineProps<{ detail?: MarketDetail }>()
const points = computed(() => (props.detail?.chartReturns ?? props.detail?.dailyReturns ?? []).slice(-30)
  .filter(([period, change]) => /^\d{4}-\d{2}-\d{2}\/\d{4}-\d{2}-\d{2}$/.test(period) && Number.isFinite(change) && change > -1)
  .map(([period, change]) => ({ from: period.slice(0, 10), on: period.slice(11), change })))
const latest = computed(() => points.value.at(-1))
const scale = computed(() => Math.max(0.001, ...points.value.map(point => Math.abs(point.change))))
const return20 = computed(() => {
  const window = points.value.slice(-20)
  if (window.length !== 20 || window.some((point, index) => index > 0 && point.from !== window[index - 1].on))
    return null
  return window.reduce((factor, point) => factor * (1 + point.change), 1) - 1
})
const percentage = new Intl.NumberFormat('zh-CN', {
  style: 'percent', signDisplay: 'always', minimumFractionDigits: 2, maximumFractionDigits: 2,
})
const format = (change: number) => percentage.format(Math.abs(change) < 0.00005 ? 0 : change)
</script>

<template>
  <figure class="stock-price-trend">
    <figcaption class="trend-head">
      <strong>日涨跌幅</strong>
      <span v-if="return20 !== null">近 20 个交易日
        <b :class="{ up: return20 >= 0, down: return20 < 0 }">{{ format(return20) }}</b>
      </span>
    </figcaption>
    <template v-if="latest">
      <div class="trend-bars" role="img"
        :aria-label="`近 ${points.length} 个交易日涨跌幅，${points[0].on} 至 ${latest.on}，最近一日 ${format(latest.change)}`">
        <span v-for="point in points" :key="point.on" :title="`${point.on} · ${format(point.change)}`"
          :class="{ up: point.change > 0, down: point.change < 0 }"
          :style="{ '--bar-size': `${Math.abs(point.change) / scale * 50}%` }" />
      </div>
      <div class="trend-dates"><span>{{ points[0].on }}</span><span>{{ latest.on }}</span></div>
      <p>最近一日 {{ format(latest.change) }} · 未复权收盘价 · 含除权除息造成的价格变动<span v-if="detail?.technicalCached"> · 缓存日线</span></p>
    </template>
    <p v-else>{{ detail ? '暂无可用日线' : '等待日线行情' }}</p>
  </figure>
</template>

<style scoped>
.stock-price-trend { min-width: 0; margin: 4px 0; padding: 10px 0; color: var(--muted); font-size: 11px; }
.trend-head, .trend-dates { display: flex; justify-content: space-between; flex-wrap: wrap; gap: 4px 8px; }
.trend-head > strong { color: var(--ink); font-size: 12px; }
.trend-head b { font-variant-numeric: tabular-nums; }
.up { color: #a04e43; }
.down { color: #47705a; }
.trend-bars {
  display: flex; gap: 1px; height: 54px; margin: 6px 0 3px;
  background: linear-gradient(transparent calc(50% - .5px), var(--border) calc(50% - .5px), var(--border) calc(50% + .5px), transparent calc(50% + .5px));
}
.trend-bars > span { position: relative; flex: 1 1 0; min-width: 0; }
.trend-bars > span::before { content: ''; position: absolute; inset-inline: 0; bottom: 50%; height: max(1px, var(--bar-size)); background: currentColor; }
.trend-bars > .down::before { top: 50%; bottom: auto; }
p { margin: 4px 0 0; }
@media (max-width: 700px) {
  .stock-price-trend { font-size: 12px; }
  .trend-head > strong { font-size: 13px; }
}
</style>
