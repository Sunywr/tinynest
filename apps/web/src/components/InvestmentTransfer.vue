<script setup lang="ts">
import { computed, reactive, ref, useId } from 'vue'
import { api, ApiError, idempotencyKey, type Account, type InvestmentAccount } from '../services/api'
import { formatMinor, parseMinor, today } from '../services/format'

const props = defineProps<{ accounts: InvestmentAccount[]; cashAccounts: Account[] }>()
const emit = defineEmits<{ saved: [] }>()
const title = useId()
const dialog = ref<HTMLDialogElement>()
const busy = ref(false)
const error = ref('')
const stocksOnly = ref(false)
const candidates = computed(() => props.accounts.filter(account => account.status === 'active' &&
  (!stocksOnly.value || account.kind === 'security')))
const form = reactive({
  cash: '', investment: '', direction: 'deposit' as 'deposit' | 'withdraw',
  amount: '', date: today(), note: '',
})
let request = { payload: '', id: '' }

function open(cashID?: string, stocks = false) {
  if (dialog.value?.open) return
  stocksOnly.value = stocks
  error.value = ''
  Object.assign(form, {
    cash: cashID ?? (props.cashAccounts.length === 1 ? props.cashAccounts[0].id : ''),
    investment: candidates.value.length === 1 ? candidates.value[0].id : '',
    direction: 'deposit', amount: '', date: today(), note: '',
  })
  dialog.value?.showModal()
}

async function save() {
  if (busy.value) return
  error.value = ''
  const amount = parseMinor(form.amount)
  if (!amount || amount < 0 || !Number.isSafeInteger(amount)) {
    error.value = '请输入大于零且最多两位小数的金额'
    return
  }
  const payload = {
    cash_account_id: form.cash, investment_account_id: form.investment, direction: form.direction,
    amount_minor: amount, occurred_on: form.date, note: form.note.trim(),
  }
  const identity = JSON.stringify(payload)
  if (identity !== request.payload) request = { payload: identity, id: idempotencyKey() }
  busy.value = true
  try {
    await api.investmentTransfer({ ...payload, id: request.id })
    request = { payload: '', id: '' }
    dialog.value?.close()
    emit('saved')
  } catch (err) {
    error.value = err instanceof ApiError ? err.message : '网络不可用，请重试'
  } finally {
    busy.value = false
  }
}

defineExpose({ open })
</script>

<template>
  <dialog ref="dialog" class="investment-transfer-dialog" :aria-labelledby="title" @cancel="busy && $event.preventDefault()">
    <form @submit.prevent="save">
      <h2 :id="title" class="sheet-title">投资转账</h2>
      <fieldset :disabled="busy">
        <label class="field-label">方向<select v-model="form.direction" autofocus>
          <option value="deposit">现金转入投资</option>
          <option value="withdraw">投资转出到现金</option>
        </select></label>
        <label class="field-label">现金账户<select v-model="form.cash" required>
          <option value="" disabled>选择现金账户</option>
          <option v-for="account in cashAccounts" :key="account.id" :value="account.id">{{ account.name }} · {{ formatMinor(account.balance_minor) }}</option>
        </select></label>
        <label class="field-label">{{ stocksOnly ? '股票账户' : '投资账户' }}<select v-model="form.investment" required>
          <option value="" disabled>选择投资账户</option>
          <option v-for="account in candidates" :key="account.id" :value="account.id">{{ account.name }} · {{ formatMinor(account.cash_minor) }}</option>
        </select></label>
        <label class="field-label">金额（元）<input v-model="form.amount" inputmode="decimal" required></label>
        <label class="field-label">日期<input v-model="form.date" type="date" :max="today()" required></label>
        <label class="field-label">备注<input v-model="form.note" maxlength="100"></label>
      </fieldset>
      <p v-if="error" class="inline-error" role="alert">{{ error }}</p>
      <footer>
        <button type="button" class="btn-quiet" :disabled="busy" @click="dialog?.close()">取消</button>
        <button type="submit" class="btn-primary" :disabled="busy || !candidates.length">{{ busy ? '保存中…' : '记录转账' }}</button>
      </footer>
    </form>
  </dialog>
</template>

<style scoped>
.investment-transfer-dialog { width: min(28rem, calc(100vw - 2rem)); }
form { padding: 1.25rem; display: grid; gap: 1rem; }
fieldset { margin: 0; padding: 0; border: 0; min-width: 0; display: grid; gap: .75rem; }
select { min-width: 0; width: 100%; }
footer { display: flex; justify-content: flex-end; gap: .5rem; }
</style>
