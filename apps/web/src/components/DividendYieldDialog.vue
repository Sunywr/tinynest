<script setup lang="ts">
import { ref } from 'vue'
import { X } from 'lucide-vue-next'
import { api, type InvestmentHolding } from '../services/api'
import { formatDividendYield, formatMinor } from '../services/format'

const props = defineProps<{ canWrite: boolean }>()
const emit = defineEmits<{ saved: [] }>()
const dialog = ref<HTMLDialogElement>()
const holding = ref<InvestmentHolding>()
const rate = ref('')
const busy = ref(false)
const error = ref('')

function open(item: InvestmentHolding) {
  if (busy.value) return
  holding.value = item
  rate.value = item.manual_dividend_yield_bp == null ? '' : (item.manual_dividend_yield_bp / 100).toFixed(2)
  error.value = ''
  dialog.value?.showModal()
}

async function save(clear = false) {
  if (!holding.value || !props.canWrite || busy.value) return
  const input = rate.value.trim()
  if (!clear && (!/^\d+(\.\d{1,2})?$/.test(input) || Number(input) > 1000)) {
    error.value = '请输入 0 至 1000 的百分比，最多保留两位小数。'
    return
  }
  busy.value = true
  error.value = ''
  try {
    await api.setManualDividendYield(holding.value.id, clear ? null : Math.round(Number(input) * 100))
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
  <dialog ref="dialog" class="yield-dialog" aria-labelledby="manual-yield-title" @cancel="busy && $event.preventDefault()">
    <header class="yield-header">
      <h2 id="manual-yield-title" class="section-title">股息率</h2>
      <button class="icon-btn" type="button" aria-label="关闭股息率" :disabled="busy" @click="dialog?.close()"><X :size="20" /></button>
    </header>
    <template v-if="holding">
      <strong>{{ holding.name }} · {{ holding.symbol }}</strong>
      <dl>
        <div><dt>累计实收股息</dt><dd>{{ formatMinor(holding.dividends_minor) }}</dd></div>
        <div><dt>持仓投入</dt><dd>{{ formatMinor(holding.cost_minor) }}</dd></div>
        <div><dt>实收股息率</dt><dd>{{ holding.cost_minor > 0 ? formatDividendYield(holding.dividend_yield_bp) : '—' }}</dd></div>
        <div><dt>手动股息率</dt><dd>{{ holding.manual_dividend_yield_bp == null ? '未填报' : formatDividendYield(holding.manual_dividend_yield_bp) }}</dd></div>
      </dl>
      <form v-if="canWrite" class="yield-form" @submit.prevent="save()">
        <label>手动股息率（%）<input v-model="rate" inputmode="decimal" placeholder="例如 3.25" :disabled="busy" /></label>
        <p v-if="error" role="alert">{{ error }}</p>
        <div class="yield-actions">
          <button v-if="holding.manual_dividend_yield_bp != null" type="button" class="btn-quiet" :disabled="busy" @click="save(true)">清除</button>
          <button type="submit" class="btn-primary" :disabled="busy">保存</button>
        </div>
      </form>
    </template>
  </dialog>
</template>

<style scoped>
.yield-dialog { width: min(420px, calc(100% - 24px)); padding: 18px; border: 1px solid var(--border); border-radius: var(--radius-card); background: var(--card); color: var(--text); box-shadow: var(--shadow); }
.yield-dialog::backdrop { background: rgb(48 32 24 / .3); }
.yield-header, .yield-actions, dl > div { display: flex; align-items: center; justify-content: space-between; gap: 10px; }
dd { margin: 0; font-variant-numeric: tabular-nums; }
dl, .yield-form, label { display: grid; gap: 8px; }
.yield-actions { justify-content: flex-end; }
input { min-height: var(--touch-min); background: var(--bg); color: var(--text); border: 1px solid var(--border); border-radius: 12px; padding-inline: 10px; font: inherit; }
</style>
