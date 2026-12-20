<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { request } from '../services/api'
import { formatMinor, parseMinor, shiftMonth, monthLabel } from '../services/format'
import {
  amount,
  copy,
  duration,
  guardDraft,
  net,
  rounded,
  weekDays,
  type Calendar,
  type Day,
  type Entry,
} from '../services/work'
import WorkShift from '../components/WorkShift.vue'
import './work.css'
const route = useRoute(),
  router = useRouter()
const data = ref<Calendar>(),
  day = ref<Day>(),
  entry = ref<Entry>(),
  pay = ref(''),
  error = ref(''),
  notice = ref(''),
  busy = ref(false),
  editor = ref<HTMLElement>()
const { leave, dirty, clean } = guardDraft(() => [entry.value, pay.value], busy)
const month = ref(String(route.query.month || ''))
const income = computed(() => (entry.value?.kind === 'rest' ? 0 : (parseMinor(pay.value || '0') ?? -1)))
const minutes = computed(() => (entry.value && entry.value.kind !== 'rest' ? net(entry.value.shift) : 0))
const valid = computed(
  () =>
    income.value >= 0 && income.value <= 9999999999 && (entry.value?.kind === 'rest' || minutes.value > 0),
)
function choose(d: Day) {
  const s = data.value!.rule!
  day.value = d
  entry.value = copy(
    d.record || { revision: 0, kind: d.planned ? 'work' : 'extra', pay_minor: 0, shift: s.shift },
  )
  if (entry.value!.kind === 'rest') entry.value!.shift = copy(s.shift)
  entry.value!.shift.breaks ??= []
  pay.value = amount(entry.value!.pay_minor)
  clean()
}
function select(d: Day) {
  if (!leave()) return
  notice.value = error.value = ''
  choose(d)
  if (window.innerWidth < 760) nextTick(() => editor.value?.scrollIntoView({ block: 'nearest' }))
}
function show(c: Calendar, date?: string) {
  data.value = c
  month.value = c.month
  day.value = undefined
  entry.value = undefined
  const d = c.days?.filter((x) => x.date <= c.today)
  if (d?.length) choose(d.find((x) => x.date === date) || d[d.length - 1])
  clean()
}
async function read(m: string) {
  if (!leave()) return
  busy.value = true
  error.value = notice.value = ''
  try {
    if (!m) m = (await request<{ today: string }>('/work/settings')).today.slice(0, 7)
    const result = await request<Calendar>('/work/calendar?month=' + encodeURIComponent(m))
    show(result)
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
async function save(remove = false) {
  const d = day.value,
    x = entry.value
  if (busy.value || !d || !x || (!valid.value && !remove)) return
  if (remove && !confirm('恢复当天默认排班并移除手动工时和加班收入？')) return
  busy.value = true
  error.value = notice.value = ''
  try {
    const c = await request<Calendar>(
      '/work/days/' + d.date + (remove ? '?revision=' + x.revision : ''),
      remove
        ? { method: 'DELETE' }
        : { method: 'PUT', body: JSON.stringify({ ...x, pay_minor: income.value }) },
    )
    show(c, d.date)
    notice.value = remove ? '已恢复默认排班' : '当日记录已保存'
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
const stats = computed(() => {
  const c = data.value,
    d = day.value,
    x = entry.value
  if (!c?.rule) return
  const preview = dirty.value && valid.value && x && d
  const delta = preview ? Number(x!.kind === 'work') - Number(d!.planned) : 0
  const planned = c.planned + delta,
    passed = c.passed + delta
  const used = c.minutes + (preview ? minutes.value - d!.minutes : 0)
  const extra = c.extra_minor + (preview ? income.value - (d!.record?.pay_minor || 0) : 0)
  const salary = BigInt(c.rule.salary_minor),
    bonus = BigInt(extra)
  const earned = (salary * BigInt(passed) + bonus * BigInt(planned)) * 60n
  const projected = (salary + bonus) * 60n
  const actual = rounded(earned, BigInt(planned * used))
  const forecast = planned ? rounded(projected, BigInt(used + c.left)) : undefined
  // Compare the two unrounded rational rates before displaying basis points.
  function comparison(n: bigint, den: number) {
    const baseline = salary * 1440n * BigInt(den)
    const diff = n * BigInt(52 * weekDays(c!.rule!) * net(c!.rule!.shift)) - baseline
    return (
      (diff < 0n ? '−' : diff > 0n ? '+' : '') +
      amount(rounded((diff < 0n ? -diff : diff) * 10000n, baseline) ?? 0) +
      '%'
    )
  }
  return {
    planned,
    used,
    extra,
    estimate: c.estimated - (preview && d!.planned && !d!.record ? 1 : 0),
    changes: ['', comparison(earned, planned * used), comparison(projected, used + c.left)],
    rates: [c.static_minor, preview ? actual : c.actual_minor, preview ? forecast : c.forecast_minor],
  }
})
function difference(n: number | undefined, i: number) {
  const base = data.value!.static_minor
  if (n == null || !base) return '暂无有效工时'
  const diff = n - base
  return (diff > 0 ? '+' : '') + formatMinor(diff) + ' · ' + stats.value!.changes[i]
}
read(/^\d{4}-(0[1-9]|1[0-2])$/.test(month.value) ? month.value : '')
</script>
<template>
  <div class="work-page">
    <header>
      <h2>时薪计算器</h2>
      <router-link :to="{ path: '/work/hourly/settings', query: { month } }">工作设置</router-link>
    </header>
    <div class="line" v-if="data">
      <button :disabled="busy || month === '1900-01'" @click="read(shiftMonth(month, -1))">上一月</button>
      <b>{{ monthLabel(month) }}</b
      ><button :disabled="busy || month === '9999-12'" @click="read(shiftMonth(month, 1))">下一月</button>
      <button v-if="month !== data.today.slice(0, 7)" @click="read('')">回到本月</button>
    </div>
    <p role="alert" v-if="error">{{ error }} <button @click="read(data?.month || '')">重新读取</button></p>
    <p role="status" v-if="busy">正在处理…</p>
    <section v-if="data && !data.rule">
      <h3>该月尚未设置工作安排</h3>
      <p>填写月薪和常规上下班时间，即可查看三项时薪。</p>
      <button class="save" @click="router.push({ path: '/work/hourly/settings', query: { month } })">
        设置工作安排
      </button>
    </section>
    <template v-if="data?.rule && stats">
      <small
        >{{ data.rule.before_tax ? '税前' : '税后' }} · 元 / 小时　{{
          dirty ? (valid ? '试算中，尚未保存' : '输入无效，显示已保存的结果') : '与静态时薪相比'
        }}</small
      >
      <div class="rates" aria-live="polite">
        <section v-for="(n, i) in stats.rates" :key="i" :class="{ tint: i === 1 }">
          {{ ['静态时薪', '实际时薪', '预计月末'][i] }}<strong>{{ formatMinor(n) }}</strong>
          <small
            >{{ i === 1 && stats.estimate ? '估算 · ' : ''
            }}{{ i ? difference(n, i) : '全年 52 周基准' }}</small
          >
        </section>
      </div>
      <div class="layout">
        <div>
          <section>
            <header>
              <h3>工作日历</h3>
              <b>计划 {{ stats.planned }} 天</b>
            </header>
            <small>{{
              data.fetched
                ? '节假日更新于 ' +
                  new Date(data.fetched * 1000).toLocaleDateString('zh-CN', { timeZone: 'Asia/Shanghai' })
                : '节假日缓存暂不可用，按常规排班估算'
            }}</small>
            <div class="days">
              <span v-for="t in '一二三四五六日'" :key="t">{{ t }}</span>
              <button
                v-for="(d, i) in data.days"
                :key="d.date"
                :style="i === 0 ? { gridColumnStart: ((new Date(d.date).getUTCDay() + 6) % 7) + 1 } : {}"
                :aria-pressed="day?.date === d.date"
                :aria-label="d.date + ' ' + d.label"
                :disabled="busy || d.date > data.today"
                :class="{ off: !d.planned, extra: d.record?.kind === 'extra' }"
                @click="select(d)"
              >
                {{ d.date === data.today ? '今' : i + 1
                }}<small>{{
                  d.record?.kind === 'extra'
                    ? '加班'
                    : !d.planned
                      ? '休'
                      : d.record
                        ? '实录'
                        : d.label
                          ? '补班'
                          : d.date > data.today
                            ? '班'
                            : '估'
                }}</small>
              </button>
            </div>
            <small v-for="d in data.days.filter((d) => d.label)" :key="d.date"
              >{{ d.date.slice(8) }} 日 {{ d.label }}　</small
            >
            <div class="line">
              累计 {{ duration(stats.used) }} <span>剩余 {{ duration(data.left) }}</span>
            </div>
            <progress :value="stats.used" :max="stats.used + data.left || 1"></progress>
            <small>{{ stats.estimate }} 天按标准工时估算 · 加班收入 {{ formatMinor(stats.extra) }}</small>
          </section>
        </div>
        <section v-if="entry && day" ref="editor">
          <fieldset :disabled="busy">
            <header>
              <h3>{{ day.date }} {{ day.label }}</h3>
              <button v-if="entry.revision" @click="save(true)">恢复排班</button>
            </header>
            <label
              >当天安排<select v-model="entry.kind">
                <option value="work">正常工作日</option>
                <option value="extra">休息日加班</option>
                <option value="rest">休息</option>
              </select></label
            >
            <template v-if="entry.kind !== 'rest'"
              ><WorkShift v-model="entry.shift" />
              <label>额外加班收入（元）<input v-model="pay" inputmode="decimal" /></label
            ></template>
            <p v-if="!valid" role="alert">请检查班次、休息时段和金额。</p>
            <div class="line">
              <b>净工时 {{ duration(minutes) }}</b
              ><button class="save" :data-repeat-click="error ? '' : undefined" :disabled="!valid || busy" @click="save()">保存记录</button>
            </div>
            <small role="status">{{ dirty ? '尚未保存' : notice }}</small>
            <p v-if="error" role="alert">{{ error }}</p>
          </fieldset>
        </section>
      </div>
    </template>
  </div>
</template>
