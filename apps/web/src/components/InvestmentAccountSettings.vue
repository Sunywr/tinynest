<script setup lang="ts">
import { ref } from 'vue'
import { X } from 'lucide-vue-next'
import { api, type InvestmentAccount } from '../services/api'
import { parseMinor } from '../services/format'

const emit = defineEmits<{ saved: [] }>()
const dialog = ref<HTMLDialogElement>()
const account = ref<InvestmentAccount>()
const name = ref('')
const targets = ref<string[]>([])
const error = ref('')
const busy = ref(false)
const maxTargets = 12

function open(item: InvestmentAccount) {
  if (busy.value) return
  account.value = item
  name.value = item.name
  targets.value = (item.dividend_targets_minor ?? []).map(amount =>
    `${Math.trunc(amount / 100)}.${String(amount % 100).padStart(2, '0')}`)
  error.value = ''
  dialog.value?.showModal()
}

async function save() {
  if (!account.value || busy.value) return
  const trimmed = name.value.trim()
  if (!trimmed || [...trimmed].length > 100) {
    error.value = '账户名需为 1 至 100 个字符。'
    return
  }
  const amounts: number[] = []
  for (const target of targets.value) {
    const amount = parseMinor(target)
    if (amount == null || !Number.isSafeInteger(amount) || amount <= 0 || amounts.includes(amount)) {
      error.value = '每个目标须为不同的正金额，最多保留两位小数。'
      return
    }
    amounts.push(amount)
  }
  busy.value = true
  error.value = ''
  try {
    await api.saveInvestmentAccountSettings(account.value.id, trimmed, amounts)
    dialog.value?.close()
    emit('saved')
  } catch (e) {
    error.value = e instanceof Error ? e.message : '保存失败'
  } finally {
    busy.value = false
  }
}

defineExpose({ open })
</script>

<template>
  <dialog ref="dialog" class="account-settings" aria-labelledby="investment-settings-title"
    @cancel="busy && $event.preventDefault()">
    <header>
      <h2 id="investment-settings-title" class="section-title">投资账户设置</h2>
      <button class="icon-btn" type="button" aria-label="关闭投资账户设置" :disabled="busy" @click="dialog?.close()">
        <X :size="20" aria-hidden="true" />
      </button>
    </header>
    <form v-if="account" @submit.prevent="save">
      <label>账户名<input v-model="name" autofocus required :disabled="busy" /></label>
      <fieldset v-if="account.kind === 'security'" :disabled="busy">
        <legend>股息分阶段计划</legend>
        <p>以最近 12 个月实收净股息衡量进度，目标按金额从低到高排列。</p>
        <div v-for="(_, index) in targets" :key="index" class="target">
          <label>阶段 {{ index + 1 }}（元/年）
            <input v-model="targets[index]" inputmode="decimal" required />
          </label>
          <button type="button" class="btn-quiet" :aria-label="`移除阶段 ${index + 1}`" @click="targets.splice(index, 1)">移除</button>
        </div>
        <div class="target-actions">
          <button type="button" class="btn-quiet" :disabled="targets.length >= maxTargets" @click="targets.push('')">添加阶段</button>
          <button v-if="!targets.length" type="button" class="btn-quiet" @click="targets = ['10000', '20000', '50000', '100000']">
            使用 1、2、5、10 万元目标
          </button>
        </div>
      </fieldset>
      <p v-if="error" role="alert">{{ error }}</p>
      <button class="btn-primary save-settings" type="submit" :disabled="busy">{{ busy ? '保存中…' : '保存' }}</button>
    </form>
  </dialog>
</template>

<style scoped>
.account-settings { width: min(460px, calc(100% - 24px)); max-height: 90dvh; overflow: auto; padding: 18px; border: 1px solid var(--border); border-radius: var(--radius-card); background: var(--card); color: var(--text); box-shadow: var(--shadow); }
.account-settings::backdrop { background: rgb(48 32 24 / .3); }
header, .target, .target-actions { display: flex; align-items: center; gap: 10px; }
header { justify-content: space-between; margin-bottom: 10px; }
h2, p { margin: 0; }
form, label, fieldset { display: grid; gap: 8px; }
form { gap: 14px; }
fieldset { min-width: 0; margin: 0; padding: 10px; border: 1px solid var(--border); border-radius: 12px; }
legend { font-weight: 700; }
fieldset p { color: var(--muted); font-size: .875rem; }
.target { align-items: end; }
.target label { flex: 1; min-width: 0; }
.target button { flex: none; }
.target-actions { flex-wrap: wrap; }
input { width: 100%; min-height: var(--touch-min); padding-inline: 10px; border: 1px solid var(--border); border-radius: 12px; background: var(--bg); color: var(--text); font: inherit; }
.save-settings { justify-self: end; }
</style>
