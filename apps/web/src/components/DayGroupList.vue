<script setup lang="ts">
import { computed, onBeforeUnmount, ref } from 'vue'
import { Ellipsis } from 'lucide-vue-next'
import CategoryTile from './CategoryTile.vue'
import { dateLabel, formatMinor, weekdayLabel } from '../services/format'
import { useSession } from '../composables/useSession'
import type { Transaction } from '../services/api'

const props = withDefaults(defineProps<{
  items: Transaction[]
  canWrite?: boolean
}>(), { canWrite: true })

const session = useSession()
const memberNames = computed(() => new Map(session.members.value.map(member => [member.id, member.name])))

const emit = defineEmits<{
  edit: [transaction: Transaction]
  copy: [transaction: Transaction]
  remove: [transaction: Transaction]
  chooseBill: [transaction: Transaction]
}>()

const actions = ref<HTMLDialogElement>()
const actionTarget = ref<Transaction | null>(null)

function openActions(tx: Transaction) {
  actionTarget.value = tx
  actions.value?.showModal()
}

function selectAction(action: 'copy' | 'remove') {
  const tx = actionTarget.value
  actions.value?.close()
  if (!tx) return
  if (action === 'copy') emit('copy', tx)
  else emit('remove', tx)
}

const syncLabels: Record<string, string> = {
  pending: '待同步', bill_required: '等待选择同步账单', unmapped: '等待账户或分类映射',
  conflict: '账单同步冲突', unsupported: '待核对同步流水',
  retry: '账单同步待重试',
}

type Group = {
  day: string
  expense: number
  income: number
  items: Transaction[]
}

const groups = computed<Group[]>(() => {
  const map = new Map<string, Group>()
  for (const tx of props.items) {
    if (tx.status === 'reversed') continue
    let group = map.get(tx.occurred_on)
    if (!group) {
      group = { day: tx.occurred_on, expense: 0, income: 0, items: [] }
      map.set(tx.occurred_on, group)
    }
    group.items.push(tx)
    if (tx.type === 'expense') group.expense += tx.amount_minor
    if (tx.type === 'income') group.income += tx.amount_minor
  }
  return [...map.values()].sort((a, b) => (a.day < b.day ? 1 : -1))
})


function title(tx: Transaction): string {
  if (tx.type === 'transfer') return `${tx.account_name || '账户'} → ${tx.to_account_name || '账户'}`
  return tx.category_name || (tx.type === 'income' ? '收入' : '支出')
}
function subtitle(tx: Transaction): string {
  const note = tx.note?.trim() || tx.source_metadata?.remarks.join(' · ') || tx.source_metadata?.descriptions.join(' · ') || ''
  const member = tx.member_id ? memberNames.value.get(tx.member_id) : undefined
  return [member, note === title(tx) ? '' : note].filter(Boolean).join(' · ')
}
function emoji(tx: Transaction): string {
  return tx.category_emoji || (tx.type === 'income' ? '💰' : tx.type === 'transfer' ? '🔁' : '📝')
}
// Stable fallback index for rows whose category has no colour yet (legacy data).
function txIndex(tx: Transaction): number {
  const key = tx.category_id || tx.type
  let hash = 0
  for (let i = 0; i < key.length; i += 1) hash = (hash + key.charCodeAt(i)) % 8
  return hash
}
function amountClass(tx: Transaction): string {
  return tx.type === 'income' ? 'income' : tx.type === 'transfer' ? 'transfer' : 'expense'
}
function amountText(tx: Transaction): string {
  if (tx.type === 'income') return `+${formatMinor(tx.amount_minor)}`
  if (tx.type === 'transfer') return formatMinor(tx.amount_minor)
  return `-${formatMinor(tx.amount_minor)}`
}
function rowLabel(tx: Transaction): string {
  return `${dateLabel(tx.occurred_on)} ${title(tx)}${subtitle(tx) ? `，${subtitle(tx)}` : ''}，${amountText(tx)}`
}

// Long-press deletion: touch/pointer users without a visible overflow button still
// get the same destructive action, and the overflow button is an equivalent entry.
const LONG_PRESS_MS = 550
let timer = 0
let pressed: Transaction | null = null
const suppressClickFor = ref('')

function startPress(tx: Transaction) {
  if (!props.canWrite) return
  pressed = tx
  window.clearTimeout(timer)
  timer = window.setTimeout(() => {
    if (pressed?.id !== tx.id) return
    suppressClickFor.value = tx.id
    emit('remove', tx)
  }, LONG_PRESS_MS)
}
function cancelPress() {
  window.clearTimeout(timer)
  pressed = null
}
function onEdit(tx: Transaction) {
  if (suppressClickFor.value === tx.id) {
    suppressClickFor.value = ''
    return
  }
  if (props.canWrite) emit('edit', tx)
}
onBeforeUnmount(cancelPress)
</script>

<template>
  <div class="day-groups">
    <section v-for="group in groups" :key="group.day" class="day-group" :aria-label="`${dateLabel(group.day)} ${weekdayLabel(group.day)}`">
      <header class="day-head">
        <h3 class="day-title">{{ dateLabel(group.day) }} <span class="weekday">{{ weekdayLabel(group.day) }}</span></h3>
        <span class="day-total">
          <template v-if="group.expense">支出 {{ formatMinor(group.expense) }}</template>
          <template v-else-if="group.income">收入 {{ formatMinor(group.income) }}</template>
        </span>
      </header>
      <div class="day-rows">
        <table class="record-table tx-table" aria-label="当日流水">
          <thead><tr><th>流水与金额</th><th v-if="canWrite">操作</th></tr></thead>
          <tbody>
        <tr v-for="(tx, rowIndex) in group.items" :key="tx.id" class="tx-row" :style="{ '--i': rowIndex }">
          <td data-label="流水与金额"><button type="button" class="tx-main" :aria-label="rowLabel(tx)"
            @click="onEdit(tx)" @pointerdown="startPress(tx)" @pointerup="cancelPress" @pointerleave="cancelPress" @pointercancel="cancelPress">
            <CategoryTile class="tx-glyph" :icon="emoji(tx)" :color="tx.category_color" :index="txIndex(tx)" :size="38" />
            <span class="tx-body">
              <span class="tx-name">{{ title(tx) }}</span>
                <span v-if="subtitle(tx)" class="tx-category" :title="subtitle(tx)">{{ subtitle(tx) }}</span>
                <span v-if="tx.budget_name" class="tx-category">{{ tx.budget_name }}</span>
                <span v-if="tx.pfm_sync && syncLabels[tx.pfm_sync.state]" class="tx-category">
                  {{ syncLabels[tx.pfm_sync.state] }}
                </span>
                <span v-if="tx.source_metadata?.labels.length" class="tx-tags" :title="tx.source_metadata.labels.join(' · ')">
                  <span v-for="label in tx.source_metadata.labels.slice(0, 3)" :key="label">{{ label }}</span>
                  <span v-if="tx.source_metadata.labels.length > 3">+{{ tx.source_metadata.labels.length - 3 }}</span>
                </span>
            </span>
            <span class="tx-amount" :class="amountClass(tx)">{{ amountText(tx) }}</span>
          </button></td>
          <td data-label="操作" v-if="canWrite"><div class="tx-row-actions">
          <button v-if="tx.pfm_sync?.state === 'bill_required'" type="button" class="btn-quiet"
            @click="emit('chooseBill', tx)">选账单</button>
          <button type="button" class="tx-more" :aria-label="`更多操作：${subtitle(tx) || title(tx)}`"
            aria-haspopup="dialog" @click.stop="openActions(tx)">
            <Ellipsis :size="18" aria-hidden="true" />
          </button>
          </div></td>
        </tr>
        </tbody></table>
      </div>
    </section>
    <Teleport to="body">
      <dialog ref="actions" class="tx-actions card" aria-labelledby="tx-actions-title">
        <h2 id="tx-actions-title">流水操作</h2>
        <button type="button" class="btn-quiet" @click="selectAction('copy')">复制流水</button>
        <button type="button" class="btn-quiet" @click="selectAction('remove')">删除流水</button>
        <button type="button" class="btn-quiet" autofocus @click="actions?.close()">取消</button>
      </dialog>
    </Teleport>
  </div>
</template>

<style scoped>
.tx-actions { width: min(320px, calc(100% - 32px)); padding: 20px; }
.tx-actions::backdrop { background: rgb(44 35 35 / 45%); }
.tx-actions h2 { margin: 0 0 12px; font-size: 18px; }
.tx-actions button { display: block; width: 100%; margin-top: 8px; }
.day-groups { display: grid; gap: 14px; }
.day-head { display: flex; align-items: baseline; justify-content: space-between; gap: 10px; padding: 0 2px 6px; }
.day-title { margin: 0; font-size: 13px; font-weight: 750; color: var(--text); }
.weekday { margin-inline-start: 4px; font-weight: 500; color: var(--muted); }
.day-total { font-size: 11px; color: var(--muted); font-variant-numeric: tabular-nums; }
.day-rows { list-style: none; margin: 0; padding: 0; background: var(--card); border: 1px solid var(--border); border-radius: var(--radius); box-shadow: var(--shadow); overflow: hidden; }
.tx-table { table-layout: fixed; }
.tx-table th:last-child:not(:first-child) { width: 90px; text-align: end; }
.tx-table td { padding: 0; }
.tx-row-actions { display: flex; flex-wrap: wrap; justify-content: end; align-items: center; }
.tx-row:last-child td { border-bottom: 0; }

@media (prefers-reduced-motion: no-preference) {
  .tx-row {
    animation: row-in var(--motion-base) var(--ease-soft) both;
    animation-delay: calc(min(var(--i, 0), 8) * 22ms);
  }
  @keyframes row-in {
    from { opacity: 0; transform: translateY(6px); }
    to { opacity: 1; transform: none; }
  }
}
.tx-main {
  width: 100%;
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 12px;
  min-height: 60px;
  padding: 8px 12px;
  border: 0;
  background: transparent;
  color: var(--text);
  text-align: left;
}
.tx-glyph { flex: none; display: grid; place-items: center; width: 40px; height: 40px; border-radius: 14px; }
.tx-emoji { font-size: 19px; line-height: 1; }
.tx-body { flex: 1; min-width: 0; display: grid; gap: 2px; }
.tx-name { font-size: 14px; font-weight: 650; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.tx-category { font-size: 11px; color: var(--muted); overflow: hidden; text-overflow: ellipsis; white-space: normal; overflow-wrap: anywhere; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; }
.tx-tags { display: flex; flex-wrap: wrap; gap: 4px; min-width: 0; }
.tx-tags > span { padding: 2px 6px; border-radius: 6px; background: var(--soft); color: var(--primary-deep); font-size: 11px; max-width: 100%; overflow-wrap: anywhere; }
.tx-amount { font-size: 14px; font-weight: 750; font-variant-numeric: tabular-nums; white-space: normal; overflow-wrap: anywhere; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; }
.tx-amount.income { color: #5d836c; }
.tx-amount.transfer { color: var(--muted); }
.tx-more { flex: none; width: var(--touch-min); height: var(--touch-min); display: grid; place-items: center; border: 0; border-radius: 12px; background: transparent; color: var(--muted); }
.tx-more:enabled:hover { background: var(--soft); }
@media (max-width: 700px) {
  .day-total { font-size: 12px; }
  .tx-category { font-size: 12px; }
  .tx-tags > span { font-size: 12px; }
}

@media (max-width: 700px) {
  .day-title, .tx-name { font-size: 16px; }
  .day-total, .tx-category { font-size: 14px; }
  .tx-name { white-space: normal; overflow-wrap: anywhere; }
  .tx-amount { display: block; font-size: 18px; }
}
</style>
