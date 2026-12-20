import { onBeforeRouteLeave } from 'vue-router'
import { computed, ref, type Ref } from 'vue'
import { formatMinor } from './format'

export type Shift = { start: number; end: number; next: boolean; breaks: number[][] }
export type Rule = {
  month: string
  revision: number
  salary_minor: number
  before_tax: boolean
  mode: string
  mask: number
  anchor: string
  long: boolean
  shift: Shift
}
export type Entry = { revision: number; kind: string; pay_minor: number; shift: Shift }
export type Day = { date: string; label: string; planned: boolean; minutes: number; record: Entry | null }
export type Calendar = {
  month: string
  today: string
  rule?: Rule
  days: Day[]
  fetched: number
  planned: number
  passed: number
  estimated: number
  minutes: number
  left: number
  extra_minor: number
  static_minor: number
  actual_minor?: number
  forecast_minor?: number
}
export const modes: Record<string, string> = {
  five: '双休',
  six: '单休',
  alternate: '大小周',
  custom: '自定义',
}
export const amount = (n: number) => formatMinor(n).slice(1).replaceAll(',', '')
export const duration = (n: number) => Math.floor(n / 60) + ' 小时' + (n % 60 ? ' ' + (n % 60) + ' 分' : '')
export const copy = <T>(x: T): T => JSON.parse(JSON.stringify(x))
// Count two full weeks so alternating schedules always use integer arithmetic.
export const weekDays = (s: Rule) =>
  (
    ({
      five: 10,
      six: 12,
      alternate: 11,
      custom: 2 * [...s.mask.toString(2)].filter((bit) => bit === '1').length,
    }) as Record<string, number>
  )[s.mode]
export function net(s: Shift) {
  const end = s.end + (s.next ? 1440 : 0)
  if (s.start < 0 || s.end < 0 || end <= s.start || end - s.start > 1440) return 0
  const rest = new Set<number>()
  for (const [a, b] of s.breaks || []) {
    if (a === b || Math.min(a, b) < 0 || Math.max(a, b) >= 1440) return 0
    for (let i = a; i !== b; i = (i + 1) % 1440) rest.add(i)
  }
  let minutes = 0
  for (let i = s.start; i < end; i++) if (!rest.has(i % 1440)) minutes++
  return minutes
}
export function rounded(n: bigint, d: bigint) {
  if (d <= 0n) return undefined
  return Number((n + d / 2n) / d)
}
export function rate(s: Rule) {
  return rounded(BigInt(s.salary_minor) * 1440n, BigInt(52 * weekDays(s) * net(s.shift)))
}
export function guardDraft(value: () => unknown, busy: Ref<boolean>) {
  const initial = ref('')
  const fingerprint = computed(() => JSON.stringify(value()))
  const clean = () => {
    initial.value = fingerprint.value
  }
  const dirty = computed(() => !!initial.value && initial.value !== fingerprint.value)
  const leave = () => !busy.value && (!dirty.value || window.confirm('放弃未保存的修改？'))
  onBeforeRouteLeave(() => leave())
  return { clean, dirty, leave }
}
