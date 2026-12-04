<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { Bell, Trash2, X } from 'lucide-vue-next'
import { useRoute } from 'vue-router'
import { api, type AccountsOverview } from '../services/api'

const props = defineProps<{ scope: string }>()
const route = useRoute()
const dialog = ref<HTMLDialogElement>()
const data = ref<AccountsOverview>()
const loading = ref(false)
const failed = ref(false)
const studyKey = `tinynest:stocks:${props.scope}:study`
const readKey = `tinynest:notifications:${props.scope}:read`
const dismissedKey = `tinynest:notifications:${props.scope}:dismissed`
function stored<T>(key: string, fallback: T): T {
  try { return JSON.parse(localStorage.getItem(key) ?? 'null') ?? fallback }
  catch { return fallback }
}
type Change = { text: string; unread: boolean; at?: string }
type Notice = { id: string; title: string; detail: string; target: 'credit' | 'dividend' | 'stocks' }
const changes = ref<Record<string, Change>>({})
const read = ref(new Set(stored<string[]>(readKey, [])))
const dismissed = ref(new Set(stored<string[]>(dismissedKey, [])))
const money = new Intl.NumberFormat('zh-CN', { style: 'currency', currency: 'CNY' })
const amount = (minor: number) => money.format(minor / 100)
const notices = computed(() => {
  const items: Notice[] = []
  const plan = data.value?.credit_debt
  if (plan) {
    const last = new Date(Date.parse(plan.today) + 7 * 86400000).toISOString().slice(0, 10)
    for (const card of plan.cards) {
      if (card.overdue_minor > 0) items.push({
        id: `overdue:${card.account_id}:${card.overdue_minor}`, title: `${card.name} · 已逾期`,
        detail: `逾期未还 ${amount(card.overdue_minor)}`, target: 'credit',
      })
      if (card.next_due_on && card.next_due_on <= last && card.next_due_minor > 0) items.push({
        id: `due:${card.account_id}:${card.next_due_on}:${card.next_due_minor}`, title: `${card.name} · 待还款`,
        detail: `${card.next_due_on} 到期 · ${amount(card.next_due_minor)}`, target: 'credit',
      })
    }
  }
  for (const item of data.value?.investments.dividend_reminders ?? []) items.push({
    id: `dividend:${item.id}`, title: `${item.name} · 待确认分红`,
    detail: `${item.symbol} · 登记日 ${item.record_on} · 预计税前 ${amount(item.expected_minor)}`, target: 'dividend',
  })
  for (const [code, change] of Object.entries(changes.value)) {
    if (change.text.startsWith('新增通过 · ')) items.push({
      id: `stock:${code}:${change.at ?? 'previous'}`, title: '股票筛选通过',
      detail: change.text.slice('新增通过 · '.length), target: 'stocks',
    })
  }
  return items.filter(item => !dismissed.value.has(item.id))
})
const unread = computed(() => notices.value.filter(item => !read.value.has(item.id)).length)

const readNotices = computed(() => notices.value.filter(item => read.value.has(item.id)))

function syncStock() {
  changes.value = stored<{ changes?: Record<string, Change> }>(studyKey, {}).changes ?? {}
}
function syncStorage(event: StorageEvent) {
  if (!event.key || event.key === studyKey) syncStock()
  if (!event.key || event.key === readKey) read.value = new Set(stored<string[]>(readKey, []))
  if (!event.key || event.key === dismissedKey) dismissed.value = new Set(stored<string[]>(dismissedKey, []))
}
function markRead(items: Notice[]) {
  const next = new Set([...stored<string[]>(readKey, []), ...read.value, ...items.map(item => item.id)])
  read.value = next
  try { localStorage.setItem(readKey, JSON.stringify([...next].slice(-2000))) }
  catch { /* Keep the current session's read state. */ }
}
function dismiss(items: Notice[]) {
  const next = new Set([...stored<string[]>(dismissedKey, []), ...dismissed.value, ...items.map(item => item.id)])
  dismissed.value = next
  try { localStorage.setItem(dismissedKey, JSON.stringify([...next])) }
  catch { /* Keep the current session's cleared state. */ }
}
async function refresh() {
  syncStock()
  if (loading.value || document.hidden) return
  loading.value = true
  try { data.value = await api.accountsOverview(); failed.value = false }
  catch { failed.value = true }
  finally { loading.value = false }
}
function open() {
  dialog.value?.showModal()
  void refresh()
}
let timer: number
onMounted(() => {
  void refresh()
  timer = window.setInterval(refresh, 5 * 60 * 1000)
  document.addEventListener('visibilitychange', refresh)
  window.addEventListener('storage', syncStorage)
  window.addEventListener('tinynest:stock-study', syncStock)
})
onUnmounted(() => {
  window.clearInterval(timer)
  document.removeEventListener('visibilitychange', refresh)
  window.removeEventListener('storage', syncStorage)
  window.removeEventListener('tinynest:stock-study', syncStock)
})
watch(() => route.path, refresh)
</script>

<template>
  <button type="button" class="notification-button" :aria-label="unread ? `消息中心，${unread} 条未读` : '消息中心'"
    aria-haspopup="dialog" @click="open">
    <Bell :size="20" aria-hidden="true" />
    <span v-if="unread" class="badge" aria-hidden="true">{{ unread > 99 ? '99+' : unread }}</span>
  </button>
  <dialog ref="dialog" class="notification-panel" aria-labelledby="notification-title" @click.self="dialog?.close()">
    <div class="notification-content">
      <header>
        <h2 id="notification-title">消息中心</h2>
        <button v-if="unread" type="button" class="btn-quiet" @click="markRead(notices)">全部标为已读</button>
        <button type="button" class="icon-btn" aria-label="关闭消息中心" @click="dialog?.close()"><X :size="20" /></button>
      </header>
      <button v-if="readNotices.length" type="button" class="btn-quiet clear-read" @click="dismiss(readNotices)">清理已读</button>
      <p v-if="failed" role="status">还款和分红提醒更新失败。<button class="btn-quiet" @click="refresh">重试</button></p>
      <p v-else-if="loading && !data" role="status">正在更新提醒…</p>
      <p v-else-if="!notices.length">暂无提醒</p>
      <ul v-if="notices.length">
        <li v-for="item in notices" :key="item.id">
          <RouterLink :to="{ name: 'assets', query: { reminder: item.target } }" @click="markRead([item]); dialog?.close()">
            <strong>{{ item.title }}<span v-if="!read.has(item.id)" class="unread-dot" aria-label="未读" /></strong>
            <small>{{ item.detail }}</small>
          </RouterLink>
          <button type="button" class="icon-btn dismiss-button" aria-label="移除消息" @click="dismiss([item])">
            <Trash2 :size="16" aria-hidden="true" />
          </button>
        </li>
      </ul>
    </div>
  </dialog>
</template>

<style scoped>
.notification-button, .notification-panel {
  background: var(--card, #fffaf1);
  color: var(--ink, #33271e);
  border: 1px solid var(--border);
}
.notification-button {
  position: relative;
  width: var(--touch-min);
  height: var(--touch-min);
  display: grid;
  place-items: center;
  border-radius: 50%;
  cursor: pointer;
}
.badge { position: absolute; top: -4px; right: -5px; padding: 1px 5px; border-radius: 20px; background: #a34132; color: white; font-size: 11px; }
.notification-panel { position: fixed; inset-block-start: calc(env(safe-area-inset-top) + 8px); inset-inline-end: max(12px, env(safe-area-inset-right)); inset-block-end: auto; inset-inline-start: auto; margin: 0; padding: 0; width: min(400px, calc(100vw - 24px)); max-height: min(70dvh, 560px); border-radius: 18px; }
.notification-panel::backdrop { background: rgb(40 29 20 / 24%); }
.notification-content { padding: 14px; }
header { display: flex; align-items: center; gap: 6px; }
h2 { font-size: 18px; margin: 0 auto 0 0; }
ul { margin: 8px 0 0; padding: 0; list-style: none; }
.clear-read { margin-block-start: 6px; }
li { display: flex; align-items: center; gap: 4px; }
.dismiss-button { flex: 0 0 44px; min-height: 44px; }
li + li { border-top: 1px solid var(--border); }
a { flex: 1; min-width: 0; display: grid; gap: 3px; padding: 10px 4px; color: inherit; text-decoration: none; }
small { color: var(--muted); overflow-wrap: anywhere; }
.unread-dot { display: inline-block; width: 7px; height: 7px; margin-inline-start: 7px; border-radius: 50%; background: #a34132; }
</style>
