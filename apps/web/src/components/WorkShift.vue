<script setup lang="ts">
import type { Shift } from '../services/work'
const shift = defineModel<Shift>({ required: true })
function clock(n: number) {
  return n < 0 ? '' : String(Math.floor(n / 60)).padStart(2, '0') + ':' + String(n % 60).padStart(2, '0')
}
function minute(e: Event) {
  const v = (e.target as HTMLInputElement).value
  if (!v) return -1
  const [h, m] = v.split(':').map(Number)
  return h * 60 + m
}
</script>
<template>
  <div class="pair">
    <label>上班<input type="time" :value="clock(shift.start)" @input="shift.start = minute($event)" /></label>
    <label>下班<input type="time" :value="clock(shift.end)" @input="shift.end = minute($event)" /></label>
  </div>
  <label><input type="checkbox" v-model="shift.next" /> 次日下班</label>
  <div class="line">
    <b>休息时段</b
    ><button type="button" :disabled="shift.breaks.length >= 24" @click="shift.breaks.push([-1, -1])">
      ＋ 添加时段
    </button>
  </div>
  <div v-for="(b, i) in shift.breaks" :key="i" class="rest">
    <input aria-label="休息开始" type="time" :value="clock(b[0])" @input="b[0] = minute($event)" />
    <input aria-label="休息结束" type="time" :value="clock(b[1])" @input="b[1] = minute($event)" />
    <button type="button" aria-label="删除休息时段" @click="shift.breaks.splice(i, 1)">×</button>
  </div>
  <small>仅扣除班次内的休息时间，重叠部分只扣一次。</small>
</template>
