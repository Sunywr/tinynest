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
        <div><dt>累计实收股息</dt><dd>{{ formatMinor(holding.observed_dividends_minor ?? holding.dividends_minor) }}</dd></div>
        <div><dt>累计投入</dt><dd>{{ formatMinor(holding.dividend_invested_minor ?? holding.cost_minor) }}</dd></div>
        <div><dt>总股息率</dt><dd>{{ formatDividendYield(holding.recorded_dividend_yield_bp) }}</dd></div>
        <div><dt>手动股息率</dt><dd>{{ holding.manual_dividend_yield_bp == null ? '未填报' : formatDividendYield(holding.manual_dividend_yield_bp) }}</dd></div>
      </dl>
      <section v-if="holding.dividend_years?.length" aria-label="年度股息率">
        <h3 class="section-title">年度股息率</h3>
        <div class="record-table-scroll"><table class="record-table" aria-label="年度股息率明细">
          <thead><tr><th>年份</th><th>实收股息</th><th>股息率</th></tr></thead>
          <tbody><tr v-for="year in holding.dividend_years" :key="year.year">
            <th data-label="年份" scope="row">{{ year.year }}年</th><td data-label="实收股息">{{ formatMinor(year.dividends_minor) }}</td><td data-label="股息率">{{ formatDividendYield(year.yield_bp) }}</td>
          </tr></tbody>
        </table></div>
        <p class="yield-note">当年净股息 ÷ 截至当年累计投入。无日期的历史股息只计入总额。</p>
      </section>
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
.yield-dialog { width: min(420px, calc(100% - 24px)); padding: 18px; max-height: 90dvh; overflow: auto; border: 1px solid var(--border); border-radius: var(--radius-card); background: var(--card); color: var(--text); box-shadow: var(--shadow); }
 .yield-note { color: var(--muted); font-size: .875rem; }
.yield-dialog::backdrop { background: rgb(48 32 24 / .3); }
.yield-header, .yield-actions, dl > div { display: flex; align-items: center; justify-content: space-between; gap: 10px; }
dd { margin: 0; font-variant-numeric: tabular-nums; }
dl, .yield-form, label { display: grid; gap: 8px; }
.yield-actions { justify-content: flex-end; }
input { min-height: var(--touch-min); background: var(--bg); color: var(--text); border: 1px solid var(--border); border-radius: 12px; padding-inline: 10px; font: inherit; }
</style>
