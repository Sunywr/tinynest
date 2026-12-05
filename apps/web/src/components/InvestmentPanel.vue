<script setup lang="ts">
import { computed, ref } from 'vue'
import { Search, X } from 'lucide-vue-next'
import { formatBasisPoints, formatMinor } from '../services/format'
import AnnualReturnTrend from './AnnualReturnTrend.vue'
import StockPriceTrend from './StockPriceTrend.vue'
import type { MarketDetail } from '../services/stockMarket'
import InvestmentEditor from './InvestmentEditor.vue'
import InvestmentAccountSettings from './InvestmentAccountSettings.vue'
import { prefetchHoldingOperations, type Account, type InvestmentHolding, type InvestmentOverview } from '../services/api'

const props = defineProps<{ overview: InvestmentOverview; canWrite: boolean; cashAccounts: Account[]; stockDetails?: Record<string, MarketDetail> }>()
const emit = defineEmits<{ saved: []; detail: [id: string] }>()
const editor = ref<InstanceType<typeof InvestmentEditor>>()
const settings = ref<InstanceType<typeof InvestmentAccountSettings>>()
const query = ref('')

const hasHoldings = computed(() => props.overview.holding_count > 0)
const visibleAccounts = computed(() => {
  const needle = query.value.trim().toLowerCase()
  if (!needle) return props.overview.accounts
  return props.overview.accounts.flatMap(account => {
    if (account.name.toLowerCase().includes(needle)) return [account]
    const holdings = account.holdings.filter(holding =>
      holding.name.toLowerCase().includes(needle) || holding.symbol.toLowerCase().includes(needle))
    return holdings.length ? [{ ...account, holdings, holding_count: holdings.length }] : []
  })
})

function orderedHoldings(holdings: InvestmentHolding[]) {
  return [...holdings].sort((a, b) => b.total_return_bp - a.total_return_bp || b.total_return_minor - a.total_return_minor)
}

function warmExpandedHoldings(event: Event, holdings: InvestmentHolding[]) {
  if ((event.currentTarget as HTMLElement).closest<HTMLDetailsElement>('details')?.open) return
  for (const holding of orderedHoldings(holdings).slice(0, 2)) prefetchHoldingOperations(holding.id)
}

function marketCode(symbol: string): string {
  return /^(?:(?:SH|SZ)[.:-]?)?(\d{6})(?:[.:-]?(?:SH|SZ))?$/i.exec(symbol.trim())?.[1] ?? ''
}

function signedMinor(value: number): string {
  return `${value >= 0 ? '+' : '-'}${formatMinor(Math.abs(value))}`
}

function signedBasisPoints(value: number): string {
  return `${value >= 0 ? '+' : ''}${formatBasisPoints(value)}`
}

function formatQuantity(micros: number): string {
  return (micros / 1_000_000).toLocaleString('zh-CN', { maximumFractionDigits: 4 })
}

function formatPrice(micros: number): string {
  if (!micros) return '—'
  return (micros / 1_000_000).toLocaleString('zh-CN', { minimumFractionDigits: 2, maximumFractionDigits: 4 })
}

function tone(value: number): string {
  if (value > 0) return 'positive'
  if (value < 0) return 'negative'
  return 'flat'
}
</script>

<template>
  <section class="card investment-panel" aria-label="证券与理财资产">
    <header class="investment-head">
      <div>
        <h2 class="section-title">投资资产</h2>

      </div>
      <span class="investment-total">{{ formatMinor(overview.total_market_value_minor) }}</span>
    </header>

    <div class="investment-search-row">
      <label class="investment-search">
        <Search :size="16" aria-hidden="true" />
        <input v-model="query" type="search" maxlength="50" placeholder="搜索名称或代码" aria-label="搜索持仓名称或代码" />
      </label>
      <button v-if="query" type="button" class="icon-btn investment-search-clear" aria-label="清除持仓搜索" @click="query = ''">
        <X :size="16" aria-hidden="true" />
      </button>
    </div>

    <div class="investment-summary">
      <div>
        <span>持仓市值</span>
        <strong>{{ formatMinor(overview.total_holdings_value_minor) }}</strong>
      </div>
      <div>
        <span>历史成本</span>
        <strong>{{ formatMinor(overview.total_cost_minor) }}</strong>
      </div>
      <div>
        <span>累计收益</span>
        <strong :class="tone(overview.total_return_minor)">{{ signedMinor(overview.total_return_minor) }}</strong>
        <small :class="tone(overview.total_return_bp)">{{ signedBasisPoints(overview.total_return_bp) }}</small>
      </div>
      <div>
        <span>股息</span>
        <strong>{{ formatMinor(overview.total_dividends_minor) }}</strong>
        <small>{{ formatBasisPoints(overview.total_dividend_yield_bp) }}</small>
      </div>
    </div>

    <div v-if="visibleAccounts.length" class="investment-accounts">
      <article v-for="account in visibleAccounts" :key="account.id" class="investment-account">
        <header class="investment-account-head">
          <div class="investment-account-title">
            <span class="investment-kind" :class="account.kind">{{ account.kind === 'security' ? '证券' : '理财' }}</span>
            <strong>{{ account.name }}</strong>
          </div>
          <span class="investment-account-owner">{{ account.owner_name || '未分配' }}</span>
        </header>

        <div class="investment-account-value">
          <strong>{{ formatMinor(account.market_value_minor) }}</strong>
          <span :class="tone(account.return_minor)">
            {{ signedMinor(account.return_minor) }} · {{ signedBasisPoints(account.return_bp) }}
          </span>
        </div>

        <dl class="investment-account-meta">
          <div><dt>持仓市值</dt><dd>{{ formatMinor(account.holdings_value_minor) }}</dd></div>
          <div><dt>现金</dt><dd>{{ formatMinor(account.cash_minor) }}</dd></div>
          <div><dt>成本</dt><dd>{{ formatMinor(account.cost_minor) }}</dd></div>
          <div><dt>股息率</dt><dd>{{ formatBasisPoints(account.dividend_yield_bp) }}</dd></div>
        </dl>

        <section v-if="account.dividend_targets_minor?.length" class="dividend-plan" aria-label="股息分阶段计划">
          <h3>股息分阶段计划</h3>
          <p>近 12 个月实收净股息 <strong>{{ formatMinor(account.trailing_dividends_minor ?? 0) }}</strong></p>
          <ul>
            <li v-for="target in account.dividend_targets_minor" :key="target">
              <strong>{{ formatMinor(target) }}/年</strong>
              <span v-if="(account.trailing_dividends_minor ?? 0) >= target" class="dividend-achieved">已达成</span>
              <span v-else>还差 {{ formatMinor(target - (account.trailing_dividends_minor ?? 0)) }}</span>
            </li>
          </ul>
        </section>
        <div v-if="canWrite" class="investment-account-actions">
          <button type="button" class="btn-quiet" @click="editor?.edit(account)">新建投资</button>
          <button type="button" class="btn-quiet" :aria-label="`设置 ${account.name} 投资账户`" @click="settings?.open(account)">账户设置</button>
        </div>
        <details v-if="account.holdings.length" class="investment-holdings" :open="query.trim() ? true : undefined">
          <summary @click="warmExpandedHoldings($event, account.holdings)">持仓 {{ account.holding_count }} 项 <span class="holdings-expand">展开明细</span><span class="holdings-collapse">收起明细</span></summary>
          <ul class="holding-list">
            <li v-for="holding in orderedHoldings(account.holdings)" :key="holding.id" class="holding-row">
              <div class="holding-main">
                <button type="button" class="holding-name" :aria-label="`查看 ${holding.name} 交易记录`" @pointerenter="prefetchHoldingOperations(holding.id)" @focus="prefetchHoldingOperations(holding.id)" @click="emit('detail', holding.id)">{{ holding.name }}</button>
                <span class="holding-symbol">{{ holding.symbol }} · {{ holding.asset_label }}</span>
                <button type="button" class="btn-quiet holding-edit"
                  :aria-label="`${canWrite ? '修改' : '查看交易记录'} ${holding.name} ${holding.symbol}`" @pointerenter="prefetchHoldingOperations(holding.id)" @focus="prefetchHoldingOperations(holding.id)" @click="editor?.edit(account, holding)">{{ canWrite ? '修改' : '交易记录' }}</button>
              </div>
              <div class="holding-value">
                <strong>{{ formatMinor(holding.market_value_minor) }}</strong>
                <span :class="tone(holding.total_return_minor)">
                  {{ signedMinor(holding.total_return_minor) }} · {{ signedBasisPoints(holding.total_return_bp) }}
                </span>
              </div>
              <div class="holding-meta">
                <span>成本 {{ formatMinor(holding.cost_minor) }}</span>
                <span v-if="holding.quantity_micros">保本价 {{ formatPrice(Math.round((holding.net_cost_minor ?? holding.cost_minor) * 10000000000 / holding.quantity_micros)) }}</span>
                <span>股息 {{ formatMinor(holding.dividends_minor) }} · {{ formatBasisPoints(holding.dividend_yield_bp) }}</span>
                <span>份额 {{ formatQuantity(holding.quantity_micros) }} · 现价 {{ formatPrice(holding.price_micros) }}</span>
                <span v-if="holding.last_trade_on">
                  上次交易快照 {{ holding.last_trade_on }} · {{ signedBasisPoints(holding.last_trade_return_bp) }}
                </span>
              </div>
              <AnnualReturnTrend v-if="account.kind === 'wealth'" :points="holding.annual_returns ?? []" />
              <StockPriceTrend v-else-if="['stock', 'etf'].includes(holding.asset_class) && marketCode(holding.symbol)"
                :detail="stockDetails?.[marketCode(holding.symbol)]" />
            </li>
          </ul>
        </details>
        <p v-else class="investment-empty">还没有持仓</p>
      </article>
    </div>
    <p v-else class="investment-empty">{{ query.trim() ? `没有匹配「${query.trim()}」的持仓。` : '还没有证券或理财账户。' }}</p>

    <p v-if="!hasHoldings" class="investment-empty">暂无持仓。</p>
    <InvestmentEditor ref="editor" :cash-accounts="cashAccounts" :can-write="canWrite" @saved="emit('saved')" />
    <InvestmentAccountSettings v-if="canWrite" ref="settings" @saved="emit('saved')" />
  </section>
</template>

<style scoped>

.investment-panel { padding: 16px; display: grid; gap: 14px; }
.investment-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; }
.investment-head .section-title { margin: 0; }
.investment-sub { margin: 3px 0 0; color: var(--muted); font-size: 11px; }
.investment-total { font-size: 20px; font-weight: 820; letter-spacing: -.5px; font-variant-numeric: tabular-nums; color: var(--primary-deep); white-space: nowrap; }
.investment-summary { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 8px; padding: 10px; border-radius: 14px; background: var(--soft); }
.investment-summary div { display: grid; gap: 2px; min-width: 0; }
.investment-summary span { color: var(--muted); font-size: 10px; }
.investment-summary strong { font-size: 14px; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; }
.investment-summary small { color: var(--muted); font-size: 10px; font-variant-numeric: tabular-nums; }
.positive { color: #a04e43; }
.negative { color: #47705a; }
.flat { color: var(--muted); }
.investment-accounts { display: grid; gap: 12px; }
.investment-account { min-width: 0; padding: 12px; border: 1px solid var(--border); border-radius: 14px; background: var(--card); display: grid; gap: 9px; }
.investment-account-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 8px; }
.investment-account-title { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; min-width: 0; }
.investment-account-title strong { font-size: 13px; overflow-wrap: anywhere; }
.investment-kind { flex: none; padding: 2px 6px; border-radius: 999px; background: var(--soft); color: var(--muted); font-size: 10px; font-weight: 750; }
.investment-kind.security { background: #e9eef8; color: #4b5f8a; }
.investment-kind.wealth { background: #f4ead8; color: #7c6035; }
.investment-account-owner { flex: none; color: var(--muted); font-size: 10px; }
.investment-account-value { display: flex; flex-wrap: wrap; align-items: baseline; gap: 8px; }
.investment-account-value strong { font-size: 20px; font-weight: 800; letter-spacing: -.4px; font-variant-numeric: tabular-nums; }
.investment-account-value span { font-size: 11px; font-weight: 650; font-variant-numeric: tabular-nums; }
.investment-account-meta { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 5px 10px; margin: 0; }
.investment-account-meta div { display: flex; justify-content: space-between; gap: 6px; min-width: 0; }
.investment-account-meta dt { color: var(--muted); font-size: 10px; }
.investment-account-meta dd { margin: 0; font-size: 11px; font-variant-numeric: tabular-nums; overflow-wrap: anywhere; text-align: right; }
.investment-holdings { border-top: 1px solid var(--border); padding-top: 8px; }
.investment-holdings summary { min-height: 32px; display: flex; align-items: center; justify-content: space-between; gap: 8px; color: var(--primary-deep); font-size: 11px; font-weight: 700; cursor: pointer; }
.investment-holdings summary span { color: var(--muted); font-weight: 500; }
.investment-account-actions { display: flex; flex-wrap: wrap; gap: 8px; }
.dividend-plan { display: grid; gap: 6px; padding: 10px; border-radius: 12px; background: var(--soft); font-size: .875rem; }
.dividend-plan h3, .dividend-plan p { margin: 0; font-size: inherit; }
.dividend-plan ul { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(100%, 145px), 1fr)); gap: 6px; margin: 0; padding: 0; list-style: none; }
.dividend-plan li { display: grid; gap: 2px; border: 1px solid var(--border); border-radius: 8px; padding: 6px 8px; overflow-wrap: anywhere; }
.dividend-plan li span { color: var(--muted); }
.dividend-plan li .dividend-achieved { color: #47705a; }
.holdings-collapse, .investment-holdings[open] .holdings-expand { display: none; }
.investment-holdings[open] .holdings-collapse { display: inline; }
.holding-list { list-style: none; margin: 4px 0 0; padding: 0; display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px 16px; }
.holding-row { display: grid; min-width: 0; align-content: start; gap: 5px; padding: 10px 0; border-top: 1px solid var(--border); }
.holding-main { display: flex; align-items: center; flex-wrap: wrap; gap: 4px 8px; }
.holding-edit { margin-inline-start: auto; min-height: 44px; padding: 4px 10px; }
.holding-name { padding: 0; border: 0; background: transparent; color: inherit; font-size: 12px; font-weight: 700; text-align: start; overflow-wrap: anywhere; text-decoration: underline; text-decoration-color: var(--border); text-underline-offset: 3px; }
.holding-name:hover { text-decoration-color: var(--primary); }
.investment-search-row { display: flex; align-items: center; gap: 4px; }
.investment-search { flex: 1; min-width: 0; display: flex; align-items: center; gap: 6px; padding: 4px 10px; border: 1px solid var(--border); border-radius: 12px; background: var(--card); color: var(--muted); }
.investment-search input { flex: 1; min-width: 0; min-height: 38px; padding: 4px 0; border: 0; background: transparent; }
.investment-search input:focus-visible { outline: none; }
.investment-search-clear { flex: none; }
.holding-symbol { color: var(--muted); font-size: 10px; white-space: nowrap; }
.holding-value { display: flex; align-items: baseline; justify-content: space-between; gap: 8px; }
.holding-value strong { font-size: 12px; font-variant-numeric: tabular-nums; }
.holding-value span { font-size: 10px; font-variant-numeric: tabular-nums; }
.holding-meta { display: flex; flex-wrap: wrap; gap: 3px 10px; color: var(--muted); font-size: 10px; line-height: 1.5; }
.investment-empty { margin: 0; padding: 10px 2px; color: var(--muted); font-size: 12px; }
.investment-footnote { margin: 0; color: var(--muted); font-size: 10px; line-height: 1.6; }
@media (max-width: 700px) {
  .investment-summary { grid-template-columns: repeat(2, minmax(0, 1fr)); }
  .holding-list { grid-template-columns: minmax(0, 1fr); }
  .investment-summary span, .investment-summary small { font-size: 12px; }
  .investment-summary strong { font-size: 15px; }
  .investment-kind, .investment-account-owner { font-size: 11px; }
  .investment-account-title strong { font-size: 14px; }
  .investment-account-value span { font-size: 12px; }
  .investment-account-meta dt { font-size: 12px; }
  .investment-account-meta dd { font-size: 13px; }
  .investment-holdings summary { font-size: 13px; }
  .holding-name { font-size: 15px; }
  .holding-symbol { font-size: 12px; }
  .holding-value strong { font-size: 15px; }
  .holding-value span { font-size: 12px; }
  .holding-meta { font-size: 12px; }
  .investment-empty { font-size: 13px; }
  .investment-search input { font-size: 16px; }
}

@media (max-width: 700px) {
  .investment-head { flex-wrap: wrap; }
  .investment-total, .investment-account-value strong {
    font-size: 26px;
    white-space: normal;
    overflow-wrap: anywhere;
  }
  .investment-summary strong, .holding-value strong { font-size: 18px; }
  .investment-account-title strong, .holding-name { font-size: 16px; }
  .investment-summary span, .investment-account-meta dt, .investment-account-meta dd,
  .investment-holdings summary, .holding-meta { font-size: 14px; }
}
</style>
