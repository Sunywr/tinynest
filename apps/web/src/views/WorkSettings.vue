<script setup lang="ts">
import { computed, ref } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { request } from '../services/api'
import { formatMinor, parseMinor, today } from '../services/format'
import { amount, copy, duration, guardDraft, modes, net, rate, weekDays, type Rule } from '../services/work'
import WorkShift from '../components/WorkShift.vue'
import './work.css'
const route = useRoute(),
  router = useRouter()
const original = String(route.query.month || '')
const items = ref<Rule[]>([]),
  busy = ref(false),
  error = ref(''),
  salary = ref('')
const rule = ref<Rule>()
const back = computed(() => ({ path: '/work/hourly', query: { month: original || rule.value?.month } }))
const { clean, leave } = guardDraft(() => [rule.value, salary.value], busy)
const cents = computed(() => parseMinor(salary.value) || 0)
const valid = computed(
  () =>
    rule.value &&
    cents.value > 0 &&
    cents.value <= 9999999999 &&
    rule.value.month >= '1900-01' &&
    rule.value.month.length === 7 &&
    weekDays(rule.value) &&
    net(rule.value.shift) &&
    (rule.value.mode !== 'alternate' || new Date(rule.value.anchor).getUTCDay() === 1),
)
const preview = computed(() =>
  valid.value ? rate({ ...rule.value!, salary_minor: cents.value }) : undefined,
)
const until = computed(() => items.value.filter((x) => x.month > rule.value!.month).at(-1)?.month)
function load(s: Rule) {
  rule.value = copy(s)
  rule.value.shift.breaks ??= []
  salary.value = amount(s.salary_minor)
  error.value = ''
  clean()
}
async function init() {
  busy.value = true
  try {
    const data = await request<{ items: Rule[]; today: string }>('/work/settings')
    items.value = data.items
    const month = /^\d{4}-\d{2}$/.test(original) ? original : data.today.slice(0, 7)
    const monday = new Date(data.today || today())
    monday.setUTCDate(monday.getUTCDate() - ((monday.getUTCDay() + 6) % 7))
    const s = items.value.find((x) => x.month <= month)
    load(
      s
        ? { ...s, month: month }
        : {
            month: month,
            salary_minor: 0,
            revision: 0,
            mode: 'five',
            mask: 31,
            before_tax: false,
            anchor: monday.toISOString().slice(0, 10),
            long: true,
            shift: {
              start: 540,
              end: 1080,
              next: false,
              breaks: [
                [720, 780],
                [1080, 1110],
              ],
            },
          },
    )
    if (!s) {
      salary.value = ''
      clean()
    }
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
async function save() {
  if (!valid.value || busy.value || !rule.value) return
  const s = rule.value
  const rev = items.value.find((x) => x.month === s.month)?.revision || 0
  if (rev && !confirm('替换 ' + s.month + ' 配置？手动工时保留，默认工时和统计会重新计算。')) return
  busy.value = true
  try {
    await request('/work/settings/' + s.month, {
      method: 'PUT',
      body: JSON.stringify({ ...s, revision: rev, salary_minor: cents.value }),
    })
    clean()
    busy.value = false
    await router.replace({ path: '/work/hourly', query: { month: s.month } })
  } catch (e) {
    error.value = (e as Error).message
  } finally {
    busy.value = false
  }
}
init()
</script>
<template>
  <div class="work-page">
    <header>
      <h2>工作设置</h2>
      <router-link :to="back">返回时薪计算器</router-link>
    </header>
    <p v-if="error" role="alert">{{ error }}</p>
    <fieldset v-if="rule" class="layout" :disabled="busy">
      <div>
        <section>
          <h3>薪资与生效时间</h3>
          <div class="pair">
            <label>月薪（元）<input v-model="salary" inputmode="decimal" placeholder="请输入月薪" /></label>
            <label
              >薪资口径<select v-model="rule.before_tax">
                <option :value="false">税后</option>
                <option :value="true">税前</option>
              </select></label
            >
          </div>
          <label>生效月份<input type="month" min="1900-01" v-model="rule.month" /></label>
          <small>从该月起生效{{ until ? '，至 ' + until + ' 前' : '' }}，此前月份不变。</small>
        </section>
        <section>
          <h3>每周工作安排</h3>
          <div class="options">
            <button
              v-for="(label, key) in modes"
              :key="key"
              :aria-pressed="rule.mode === key"
              @click="rule.mode = String(key)"
            >
              {{ label }}
            </button>
          </div>
          <div class="options" v-if="rule.mode === 'custom'">
            <button
              v-for="(label, i) in '一二三四五六日'"
              :key="i"
              :aria-pressed="!!(rule.mask & (1 << i))"
              @click="rule.mask ^= 1 << i"
            >
              周{{ label }}
            </button>
          </div>
          <div v-if="rule.mode === 'alternate'" class="pair">
            <label>参考周的周一<input type="date" v-model="rule.anchor" /></label>
            <label
              >参考周<select v-model="rule.long">
                <option :value="true">大周（6 天）</option>
                <option :value="false">小周（5 天）</option>
              </select></label
            >
          </div>
          <small
            >{{ rule.mode === 'five' ? '周一至周五 · ' : rule.mode === 'six' ? '周一至周六 · ' : '' }}平均每周
            {{ weekDays(rule) / 2 }} 天</small
          >
        </section>
        <section>
          <h3>标准作息</h3>
          <WorkShift v-model="rule.shift" />
        </section>
      </div>
      <div>
        <section class="tint" aria-live="polite">
          {{ rule.before_tax ? '税前' : '税后' }}静态时薪 <strong>{{ formatMinor(preview) }}</strong
          ><small>元 / 小时 · 全年按 52 周折算</small>
          <div class="line">
            每日净工时<b>{{ duration(net(rule.shift)) }}</b>
          </div>
          <div v-if="valid" class="line">
            扣除休息<b>{{
              duration(rule.shift.end - rule.shift.start + (rule.shift.next ? 1440 : 0) - net(rule.shift))
            }}</b>
          </div>
          <div class="line">
            月均工时<b>{{ ((net(rule.shift) * weekDays(rule) * 26) / 720).toFixed(2) }} 小时</b>
          </div>
          <p v-if="!valid">请填写有效月薪、月份、工作日及班次。大小周参考日须为周一。</p>
        </section>
        <section v-if="items.length">
          <h3>配置历史</h3>
          <button class="version" v-for="item in items" :key="item.month" @click="leave() && load(item)">
            {{ item.month }} · {{ formatMinor(item.salary_minor) }} · {{ modes[item.mode] }}
          </button>
        </section>
        <p v-if="error" role="alert">{{ error }}</p>
        <button class="save" :data-repeat-click="error ? '' : undefined" :disabled="!valid || busy" @click="save">
          {{ busy ? '保存中…' : '保存设置' }}
        </button>
      </div>
    </fieldset>
    <p v-else-if="busy">正在读取设置…</p>
  </div>
</template>
