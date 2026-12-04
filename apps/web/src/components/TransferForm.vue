<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { ArrowRight, X } from 'lucide-vue-next'
import DatePicker from './DatePicker.vue'
import SmartSelect from './SmartSelect.vue'
import { api, idempotencyKey, type Account, type CreditRepaymentBill } from '../services/api'
import { formatMinor, parseMinor, today } from '../services/format'
import { useToast } from '../composables/useToast'

const props = defineProps<{ accounts: Account[]; repayment?: { card: Account; bills: CreditRepaymentBill[] } }>()
const emit = defineEmits<{ close: []; saved: [] }>()
const { toast } = useToast()

const busy = ref(false)
const error = ref('')
const form = reactive({
  from: '', to: '', amount: '', billEnd: props.repayment?.bills[0]?.end_on ?? '',
  discount: '', date: today(), note: '',
})
const key = ref(idempotencyKey())
watch(form, () => { key.value = idempotencyKey() }, { flush: 'sync' })
if (props.accounts.length) form.from = props.accounts[0].id
if (props.repayment) form.to = props.repayment.card.id
else if (props.accounts.length > 1) form.to = props.accounts[1].id

const accountOptions = computed(() =>
  props.accounts.map(a => ({ id: a.id, name: a.name, hint: a.kind === 'credit' ? '信用卡' : '现金' })),
)
const selectedBill = computed(() => props.repayment?.bills.find(bill => bill.end_on === form.billEnd))
watch(selectedBill, bill => {
  if (bill) form.amount = (bill.amount_minor / 100).toFixed(2)
}, { immediate: true })
const amountMinor = computed(() => parseMinor(form.amount))
const discountMinor = computed(() => form.discount.trim() ? parseMinor(form.discount.trim()) : 0)
const validDiscount = computed(() => discountMinor.value !== null && discountMinor.value >= 0 &&
  discountMinor.value <= (amountMinor.value ?? 0))
const sameAccount = computed(() => !!form.from && form.from === form.to)
const canSubmit = computed(() => !busy.value && !!form.from && !!form.to && !sameAccount.value
  && !!amountMinor.value && amountMinor.value > 0 && validDiscount.value
  && (!props.repayment || !!selectedBill.value && amountMinor.value <= selectedBill.value.amount_minor))

async function submit() {
  if (!canSubmit.value) return
  busy.value = true
  error.value = ''
  try {
    await api.transfer({
      from_account_id: form.from,
      to_account_id: form.to,
      amount_minor: amountMinor.value as number,
      discount_minor: props.repayment ? discountMinor.value ?? 0 : undefined,
      bill_period_end_on: selectedBill.value?.end_on,
      occurred_on: form.date,
      note: form.note.trim() || (props.repayment ? '信用卡还款' : null),
    }, key.value)
    toast(props.repayment ? '还款已记账' : '转账成功')
    emit('saved')
    emit('close')
  } catch (e) {
    error.value = e instanceof Error ? e.message : (props.repayment ? '还款记账失败，请重试' : '转账失败，请重试')
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="sheet-backdrop form-backdrop" @click.self="!busy && emit('close')">
    <section class="sheet form-sheet" role="dialog" aria-modal="true" aria-labelledby="transfer-title">
      <header class="sheet-header">
        <h2 id="transfer-title" class="sheet-title">{{ repayment ? '信用卡还款' : '账户转账' }}</h2>
        <button type="button" class="icon-btn" aria-label="关闭表单" :disabled="busy" @click="emit('close')"><X :size="20" /></button>
      </header>
      <div class="form-body">
        <div class="form-row">
          <span class="field-label">{{ repayment ? '付款账户' : '从账户' }}</span>
          <SmartSelect v-model="form.from" :options="accountOptions" placeholder="选择转出账户" :disabled="busy" />
        </div>
        <p class="transfer-arrow" aria-hidden="true"><ArrowRight :size="18" /></p>
        <div class="form-row">
          <span class="field-label">到账户</span>
          <strong v-if="repayment">{{ repayment.card.name }}</strong>
          <SmartSelect v-else v-model="form.to" :options="accountOptions" placeholder="选择转入账户" :disabled="busy" />
        </div>
        <label v-if="repayment" class="field-label">指定账单
          <select v-model="form.billEnd" :disabled="busy">
            <option v-for="bill in repayment.bills" :key="bill.end_on" :value="bill.end_on">
              {{ bill.start_on }} 至 {{ bill.end_on }} · {{ formatMinor(bill.amount_minor) }}
            </option>
          </select>
        </label>
        <p v-if="selectedBill" class="form-hint">{{ selectedBill.due_on }} 到期</p>
        <label class="field-label">{{ repayment ? '还款金额（元）' : '金额（元）' }}
          <input v-model="form.amount" inputmode="decimal" placeholder="0.00" :disabled="busy" />
        </label>
        <template v-if="repayment">
          <label class="field-label">还款优惠（元，可选）
            <input v-model="form.discount" inputmode="decimal" placeholder="0.00" :disabled="busy" />
          </label>
          <p v-if="form.discount && !validDiscount" class="inline-error" role="alert">优惠金额须在零与还款金额之间</p>
          <p v-if="validDiscount && amountMinor" class="form-hint">现金实付 {{ formatMinor(amountMinor - (discountMinor ?? 0)) }}</p>
        </template>
        <p v-if="form.amount && (!amountMinor || amountMinor <= 0)" class="inline-error" role="alert">请输入正确的金额</p>
        <p v-if="selectedBill && amountMinor && amountMinor > selectedBill.amount_minor" class="inline-error" role="alert">金额超过账单剩余应还</p>
        <p v-if="sameAccount" class="inline-error" role="alert">转出与转入账户不能相同</p>
        <div v-if="!repayment" class="form-row">
          <span class="field-label">日期</span>
          <DatePicker v-model="form.date" :max="today()" />
        </div>
        <label class="field-label">备注（可选）
          <input v-model="form.note" maxlength="200" placeholder="例如：还信用卡" :disabled="busy" />
        </label>
        <p v-if="error" class="inline-error" role="alert">{{ error }}</p>
        <div class="form-actions">
          <button type="button" class="btn-quiet" :disabled="busy" @click="emit('close')">取消</button>
          <button type="button" class="btn-primary" :disabled="!canSubmit" @click="submit">
            {{ repayment ? (busy ? '记账中…' : '确认还款') : (busy ? '转账中…' : '确认转账') }}
          </button>
        </div>

      </div>
    </section>
  </div>
</template>
