<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { X } from 'lucide-vue-next'
import { api, ApiError, idempotencyKey, type Account } from '../services/api'
import { formatMinor, parseMinor } from '../services/format'
import { useToast } from '../composables/useToast'

const props = defineProps<{ account: Account }>()
const emit = defineEmits<{ close: []; saved: [balance: number] }>()
const panel = ref<HTMLDialogElement>()
const amount = ref('')
const note = ref('')
const current = ref(props.account.balance_minor)
const busy = ref(false)
const stale = ref(false)
const error = ref('')
const key = ref(idempotencyKey())
const { toast } = useToast()
const target = computed(() => {
  const value = parseMinor(amount.value)
  return Number.isSafeInteger(value) ? value : null
})
const difference = computed(() => target.value === null ? null : target.value - current.value)
const canSave = computed(() => !busy.value && !stale.value && difference.value !== null && difference.value !== 0)
watch([amount, note, current], () => { key.value = idempotencyKey() }, { flush: 'sync' })

async function refresh() {
  busy.value = true
  try {
    current.value = (await api.account(props.account.id)).balance_minor
    stale.value = false
    error.value = ''
  } catch (e) {
    error.value = e instanceof Error ? e.message : '余额读取失败'
  } finally {
    busy.value = false
  }
}

async function save() {
  if (!canSave.value || target.value === null) return
  busy.value = true
  error.value = ''
  try {
    const result = await api.adjustCashBalance(props.account.id, {
      expected_minor: current.value, balance_minor: target.value, note: note.value.trim(),
    }, key.value)
    toast('余额已调整')
    emit('saved', result.balance_minor)
    panel.value?.close()
  } catch (e) {
    stale.value = e instanceof ApiError && e.code === 'balance_changed'
    error.value = e instanceof Error ? e.message : '余额调整失败'
  } finally {
    busy.value = false
  }
}

onMounted(() => panel.value?.showModal())
</script>

<template>
  <dialog ref="panel" class="balance-dialog" aria-labelledby="balance-title"
    @close="emit('close')" @cancel="busy && $event.preventDefault()">
    <form class="balance-form" @submit.prevent="save">
      <header>
        <h2 id="balance-title">调整余额</h2>
        <button type="button" class="icon-btn" aria-label="关闭余额调整" :disabled="busy" @click="panel?.close()"><X :size="20" /></button>
      </header>
      <p>{{ account.name }} · 当前余额 <strong>{{ formatMinor(current) }}</strong></p>
      <label class="field-label">实际余额（元）
        <input v-model="amount" inputmode="decimal" placeholder="输入实际余额" :disabled="busy" />
      </label>
      <p v-if="difference !== null">调整差额 <strong>{{ difference > 0 ? '+' : '' }}{{ formatMinor(difference) }}</strong></p>
      <label class="field-label">备注（可选）
        <input v-model="note" maxlength="120" placeholder="例如：核对银行余额" :disabled="busy" />
      </label>
      <p class="balance-hint">差额记入账户流水。</p>
      <p v-if="error" class="inline-error" role="alert">{{ error }}
        <button v-if="stale" type="button" class="btn-quiet" :disabled="busy" @click="refresh">刷新余额</button>
      </p>
      <div class="form-actions">
        <button type="button" class="btn-quiet" :disabled="busy" @click="panel?.close()">取消</button>
        <button type="submit" class="btn-primary" :disabled="!canSave">{{ busy ? '保存中…' : '确认调整' }}</button>
      </div>
    </form>
  </dialog>
</template>

<style scoped>
.balance-dialog { width: min(420px, calc(100vw - 24px)); border: 1px solid var(--border); border-radius: 16px; padding: 0; color: var(--text); background: var(--card); }
.balance-dialog::backdrop { background: rgb(40 29 20 / 32%); }
.balance-form { display: grid; gap: 12px; padding: 16px; }
header { display: flex; align-items: center; justify-content: space-between; }
h2, p { margin: 0; }
h2 { font-size: 18px; }
.balance-hint { color: var(--muted); font-size: 13px; }
</style>
