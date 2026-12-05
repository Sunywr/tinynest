<script setup lang="ts">
import { computed } from 'vue'
import { formatMinor } from '../services/format'

const props = defineProps<{ targets: number[]; dividends: number }>()

const nextIndex = computed(() => props.targets.findIndex(target => target > props.dividends))
const stages = computed(() => {
  const first = Math.max(0, nextIndex.value < 0 ? props.targets.length - 2 : nextIndex.value - 1)
  return props.targets.slice(first, first + 2)
})
const start = computed(() => nextIndex.value === 0 || stages.value.length < 2 ? 0 : stages.value[0])
const end = computed(() => stages.value.at(-1) ?? 0)

function position(amount: number): number {
  const fraction = (amount - start.value) / Math.max(1, end.value - start.value)
  return Math.max(0, Math.min(100, fraction * 100))
}

const progress = computed(() => position(props.dividends))
</script>

<template>
  <section class="dividend-plan" aria-label="股息分阶段计划">
    <h3>股息分阶段计划</h3>
    <p>近 12 个月实收净股息 <strong>{{ formatMinor(dividends) }}</strong></p>
    <div class="dividend-track" role="progressbar" aria-label="年度股息阶段进度"
      aria-valuemin="0" aria-valuemax="100" :aria-valuenow="Math.round(progress)"
      :aria-valuetext="`实收净股息 ${formatMinor(dividends)}，显示区间 ${formatMinor(start)} 至 ${formatMinor(end)}`">
      <span class="dividend-fill" aria-hidden="true" :style="{ width: `${progress}%` }"></span>
      <span v-for="stage in stages" :key="stage" class="dividend-stage-mark" aria-hidden="true"
        :style="{ left: `${position(stage)}%` }"></span>
    </div>
    <ul>
      <li v-for="stage in stages" :key="stage">
        <strong>{{ formatMinor(stage) }}/年</strong>
        <span v-if="dividends >= stage" class="dividend-achieved">已达成</span>
        <span v-else>还差 {{ formatMinor(stage - dividends) }}</span>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.dividend-plan { display: grid; gap: 6px; padding: 10px; border-radius: 12px; background: var(--soft); font-size: .875rem; }
.dividend-plan h3, .dividend-plan p { margin: 0; font-size: inherit; }
.dividend-track { position: relative; height: 12px; margin: 5px 2px; border-radius: 999px; background: var(--card); }
.dividend-fill { display: block; height: 100%; border-radius: inherit; background: var(--primary); }
.dividend-stage-mark { position: absolute; top: -4px; bottom: -4px; width: 0; border-left: 2px dashed var(--primary-deep); transform: translateX(-1px); }
.dividend-plan ul { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; margin: 0; padding: 0; list-style: none; }
.dividend-plan li { display: grid; gap: 2px; overflow-wrap: anywhere; }
.dividend-plan li:last-child { text-align: right; }
.dividend-plan li:only-child { grid-column: 2; }
.dividend-plan li span { color: var(--muted); }
.dividend-plan li .dividend-achieved { color: #47705a; }
</style>
