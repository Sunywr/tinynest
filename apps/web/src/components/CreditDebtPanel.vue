<script setup lang="ts">
import SurfaceTransition from "./SurfaceTransition.vue"
import { computed, ref } from 'vue'
import SmartSelect from './SmartSelect.vue'
import { useRouter } from 'vue-router'
import { formatMinor, dateLabel } from '../services/format'
import type { CardStatement, CreditDebtCard, CreditDebtPlan } from '../services/api'

const props = defineProps<{
  plan: CreditDebtPlan
  canWrite: boolean
  statements?: CardStatement[]
  statementsFailed?: boolean
  placeholderBusy?: boolean
  canRepay?: boolean
  focusedStatement?: string
}>()
const emit = defineEmits<{
  configure: [accountId: string]
  placeholder: [accountId: string, statementId: string]
  details: [accountId: string, statementId?: string]
  reconcile: [accountId: string, periodEnd?: string]
  repay: [card: CreditDebtCard]
}>()
const router = useRouter()

// Statements arrive newest period first, so the first row per card is the
// latest bank report. A reminder can select a specific older statement.
const cardRows = computed(() => {
  const latest = new Map<string, CardStatement>()
  for (const item of props.statements ?? []) {
    if (item.id === props.focusedStatement) {
      latest.set(item.account_id, item)
      continue
    }
    const card = props.plan.cards.find(card => card.account_id === item.account_id)
    if (item.status === 'reconciled' && item.due_on && item.due_on < props.plan.today && !card?.overdue_minor) continue
    if (!latest.has(item.account_id)) latest.set(item.account_id, item)
  }
  return props.plan.cards.map(card => ({ card, bank: latest.get(card.account_id) ?? null }))
})

const reconcileOpen = ref(false)
const reconcileCard = ref('')
const mainLabel = computed(() => props.plan.complete ? '发薪日前需准备' : '发薪日前已知需准备')

function reconcile() {
  if (!reconcileCard.value) return
  emit('reconcile', reconcileCard.value)
  reconcileOpen.value = false
}

// Only a closed period with a bank-reported amount can become a placeholder, and
// a statement carries at most one live row, so the panel mirrors those three
// facts instead of offering a button the server has to refuse.
function bankAction(row: CardStatement): 'awaiting' | 'reversed' | 'offer' | 'open' | 'unknown' | 'review' {
  if (row.placeholder_state === 'awaiting_detail') return 'awaiting'
  if (row.placeholder_state === 'reversed') return 'reversed'
  if (row.period_end_on > props.plan.today) return 'open'
  if (!(row.amount_due_minor > 0)) return 'unknown'
  if (row.review_reason || (row.ledger_charge_minor ?? 0) !== 0) return 'review'
  return 'offer'
}
function requestPlaceholder(card: CreditDebtCard, bank: CardStatement | null) {
  if (!bank || bankAction(bank) !== 'offer' || props.placeholderBusy) return
  emit('placeholder', card.account_id, bank.id)
}
</script>

<template>
  <section class="card credit-debt-card" role="region" aria-label="信用卡还款计划">
    <header class="credit-debt-head">
      <h2>信用卡还款计划</h2>
      <button type="button" class="btn-quiet" :aria-expanded="reconcileOpen" @click="reconcileOpen = !reconcileOpen">账单对账</button>
    </header>
    <SurfaceTransition name="flow">
      <form v-if="reconcileOpen" class="reconcile-pick" @submit.prevent="reconcile">
        <SmartSelect v-model="reconcileCard" placeholder="搜索卡名或尾号"
          :options="plan.cards.map(card => ({ id: card.account_id, name: card.name }))" />
        <button class="btn-primary" type="submit" :disabled="!reconcileCard">开始对账</button>
      </form>
    </SurfaceTransition>
    <div class="credit-debt-main">
      <p class="credit-debt-label">{{ mainLabel }}</p>
      <p class="credit-debt-amount" data-testid="credit-cash-needed">{{ formatMinor(plan.cash_needed_minor) }}</p>
      <p class="credit-debt-meta">可用现金 {{ formatMinor(plan.cash_available_minor) }}
        <template v-if="plan.next_payday"> · 发薪日 {{ dateLabel(plan.next_payday) }}</template>
      </p>
      <button v-if="!plan.next_payday" class="credit-debt-link" type="button" @click="router.push('/me/settings')">设置发薪日</button>
    </div>
    <p v-if="statementsFailed" class="credit-debt-bank-failed" data-testid="bank-statement-error" role="status">银行账单暂时无法读取</p>
    <ul class="credit-debt-list">
      <li v-for="row in cardRows" :key="row.card.account_id" class="credit-debt-row"
        :data-bank-statement="row.bank?.id">
        <div class="credit-debt-row-head">
          <strong class="credit-debt-name">{{ row.card.name }}</strong>
        </div>
        <p v-if="row.card.bills?.[0]" class="credit-debt-row-main">
          <strong :class="{ 'debt-alert': row.card.bills[0].due_on < plan.today }">
            {{ formatMinor(row.card.bills[0].amount_minor) }}
          </strong>
          · {{ dateLabel(row.card.bills[0].due_on) }} 到期
          <small>{{ row.card.bills[0].start_on }} 至 {{ row.card.bills[0].end_on }}</small>
        </p>
        <p v-else-if="row.card.bills === undefined && row.card.next_due_on" class="credit-debt-row-main">
          {{ formatMinor(row.card.next_due_minor) }} · {{ dateLabel(row.card.next_due_on) }} 到期
        </p>
        <p v-else class="credit-debt-row-main">{{ row.card.configured ? '暂无未还账单' : '未设置账单日/还款日' }}</p>

        <div class="credit-debt-actions">
          <button v-if="canWrite && canRepay && row.card.status === 'active' && row.card.bills?.length"
            type="button" class="btn-primary" @click="emit('repay', row.card)">还款</button>
          <button v-if="canWrite && !row.card.configured" type="button" class="btn-quiet" @click="emit('configure', row.card.account_id)">
            设置账单日
          </button>
        </div>
        <template v-if="row.bank">
          <p v-if="row.bank" class="credit-debt-bank" data-testid="bank-statement">
            银行账单 {{ dateLabel(row.bank.period_end_on) }} 期 ·
            应还 {{ formatMinor(row.bank.amount_due_minor) }}
            <template v-if="row.bank.ledger_charge_minor !== null">
              · 同账期账本 {{ formatMinor(row.bank.ledger_charge_minor) }}
              · 差额 {{ formatMinor(row.bank.difference_minor ?? 0) }}
            </template>
            <template v-else>· 未设置账单日，无法比对账本</template>
            · 来源 {{ row.bank.source_count }} 条
            <span class="credit-debt-bank-status">{{ row.bank.status === 'reconciled' ? '金额一致' : '待对账' }}</span>
          </p>
          <p v-if="row.bank?.review_reason" class="credit-debt-review" role="status">
            待核对：{{ row.bank.review_reason }}
          </p>
          <div class="credit-debt-actions">
            <button type="button" class="btn-quiet" @click="emit('reconcile', row.card.account_id, row.bank.period_end_on)">
              {{ canWrite && row.bank.status !== 'reconciled' && row.bank.difference_minor !== null ? '补录或更正流水' : '查看账期流水' }}
            </button>
          </div>
        </template>
        <details v-if="row.bank || canWrite" class="credit-debt-more"
          :open="(focusedStatement && row.bank?.id === focusedStatement) || undefined">
          <summary>更多</summary>

          <div v-if="row.bank" class="credit-debt-placeholder-block" data-testid="placeholder-block">
            <p v-if="bankAction(row.bank) === 'awaiting'" class="credit-debt-placeholder" data-testid="placeholder-awaiting">
              已按银行应还挂起 {{ formatMinor(row.bank.amount_due_minor) }} 的待补明细流水，记在还款截止日。请先冲正占位，再补录明细。
            </p>
            <p v-else-if="bankAction(row.bank) === 'reversed'" class="credit-debt-placeholder" data-testid="placeholder-reversed">
              这笔账单的待补明细流水已冲正，不再占用现金，请补录真实明细。
            </p>
            <button v-else-if="bankAction(row.bank) === 'offer'" type="button"
              class="btn-quiet credit-debt-placeholder-action" data-testid="placeholder-create"
              :disabled="!canWrite || placeholderBusy" @click="requestPlaceholder(row.card, row.bank)">
              {{ placeholderBusy ? '正在生成待补流水…' : '按银行应还生成待补流水' }}
            </button>
            <p v-else-if="bankAction(row.bank) === 'open'" class="credit-debt-placeholder">
              账期到 {{ dateLabel(row.bank.period_end_on) }} 才出账，尚未结束的账期不能生成待补流水。
            </p>
            <p v-else-if="bankAction(row.bank) === 'unknown'" class="credit-debt-placeholder">银行应还金额为零或未报出应还金额。</p>
          </div>

          <div v-if="canWrite" class="credit-debt-tools">
            <button type="button" class="btn-quiet" data-testid="detail-upload" @click="emit('details', row.card.account_id, row.bank?.id)">上传账单明细</button>
            <button v-if="row.card.configured" type="button" class="btn-quiet" @click="emit('configure', row.card.account_id)">调整账期</button>
          </div>
        </details>
      </li>
    </ul>

  </section>
</template>

<style scoped>
.debt-alert { justify-self: start; color: #a13b32; background: #fff0ed; border-radius: 6px; padding: 2px 6px; font-weight: 700; margin: 0; }
.credit-debt-row-main small { display: block; margin-top: 2px; color: var(--muted); }
.reconcile-pick { display: flex; gap: 8px; flex-wrap: wrap; }
.reconcile-pick :deep(.smart-select) { flex: 1 1 180px; min-width: 0; }
.credit-debt-card { display: grid; gap: 12px; padding: 16px; }
.credit-debt-head { display: flex; align-items: flex-start; justify-content: space-between; gap: 12px; }
.credit-debt-head h2 { margin: 0; font-size: 16px; }
.credit-debt-link { border: 0; padding: 0; background: transparent; color: var(--primary-deep); font: inherit; font-weight: 700; text-decoration: underline; }
.credit-debt-main { display: grid; gap: 3px; }
.credit-debt-label { margin: 0; color: var(--muted); font-size: 12px; font-weight: 650; }
.credit-debt-amount { margin: 0; font-size: 30px; font-weight: 800; line-height: 1.15; font-variant-numeric: tabular-nums; }
.credit-debt-meta { margin: 0; color: var(--muted); font-size: 12px; }
.credit-debt-list { list-style: none; margin: 0; padding: 0; display: grid; gap: 0; }
.credit-debt-row { display: grid; gap: 5px; padding: 11px 0; border-top: 1px solid var(--border); }
.credit-debt-row-head { display: flex; align-items: baseline; justify-content: space-between; gap: 10px; min-width: 0; }
.credit-debt-name { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 14px; }
.credit-debt-row-main { margin: 0; font-size: 13px; font-variant-numeric: tabular-nums; }
.credit-debt-bank { margin: 0; padding: 8px 10px; border-radius: 12px; background: var(--soft); color: var(--ink); font-size: 12px; line-height: 1.6; overflow-wrap: anywhere; font-variant-numeric: tabular-nums; }
.credit-debt-bank-status { margin-left: 6px; padding: 1px 7px; border-radius: 999px; background: var(--primary-pale); color: var(--primary-deep); font-weight: 650; }
.credit-debt-review { margin: 0; color: #8a5a4c; font-size: 11px; overflow-wrap: anywhere; }
.credit-debt-placeholder-block { display: grid; gap: 6px; justify-items: start; }
.credit-debt-placeholder { margin: 0; color: var(--muted); font-size: 11px; line-height: 1.55; }
.credit-debt-placeholder-action { margin: 0; }
.credit-debt-bank-failed { margin: 0; padding: 9px 11px; border-radius: 12px; background: var(--cat-1); color: #8a5a4c; font-size: 12px; }
.credit-debt-actions, .credit-debt-tools { display: flex; flex-wrap: wrap; gap: 6px; }
.credit-debt-more summary { cursor: pointer; width: fit-content; color: var(--primary-deep); min-height: 44px; line-height: 44px; }
.credit-debt-more[open] > :not(summary) { margin-bottom: 6px; }
@media (min-width: 560px) {
  .credit-debt-card { padding: 18px 20px; }
  .credit-debt-main { grid-template-columns: auto 1fr; align-items: baseline; column-gap: 14px; }
  .credit-debt-label { grid-column: 1; }
  .credit-debt-amount { grid-column: 1; }
  .credit-debt-meta { grid-column: 2; }
  .credit-debt-row { grid-template-columns: 1fr auto; align-items: start; }
  .credit-debt-row > :not(.credit-debt-actions) { grid-column: 1; }
  .credit-debt-actions { grid-column: 2; grid-row: 1 / span 3; align-self: center; }
}
</style>
