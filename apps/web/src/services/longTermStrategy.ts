import type { Quote, ScreenCheck } from './stockMarket'

export const strategyLabels = { VALUE_GROWTH: '价值成长股', STABLE_DIVIDEND: '稳定高息股' }
export type Strategy = keyof typeof strategyLabels
export const strategyFields = {
  cap: '市值（亿元）', amount: '20日均成交额（亿元）', listed: '上市年限',
  profitYears: '连续盈利年数', roe: '5年ROE中位数（%）', roic: '5年ROIC中位数（%）',
  revenue: '5年营收CAGR（%）', eps: '5年扣非EPS CAGR（%）', yield: '可持续股息率（%）',
  dividends: '连续现金派息年数', pe: '买入PE上限', percentile: '估值分位上限（%）', discount: '安全折扣（%）',
  bankCapital: '银行核心一级资本充足率（%）', solvency: '保险综合偿付能力（%）',
  interest: '公用事业5年利息保障倍数中位数', ocfRatio: '累计经营现金流/净利润优先线',
  fcf: '累计自由现金流优先线（亿元）', dividendPreference: '连续派息优先年数',
  dps: '5年股息CAGR优先线（%）', payoutMin: '派息率优先下限（%）', payoutMax: '派息率优先上限（%）',
  coverage: '累计自由现金流/现金分红优先线', deducted: '扣非归母净利润TTM下限（亿元，须高于）',
}
type Parameters = Record<keyof typeof strategyFields, number>
export type StrategySettings = Record<Strategy, Parameters>
const common = { cap: 500, amount: 2, listed: 5, profitYears: 5, bankCapital: 8, solvency: 120, interest: 2,
  ocfRatio: 1, fcf: 0, payoutMin: 30, payoutMax: 80, coverage: 1, deducted: 0 }
export const strategyDefaults: StrategySettings = {
  VALUE_GROWTH: { ...common, roe: 15, roic: 12, revenue: 5, eps: 8, yield: 0, dividends: 0, pe: 25, percentile: 40, discount: 15, dividendPreference: 3, dps: 5 },
  STABLE_DIVIDEND: { ...common, roe: 10, roic: 8, revenue: 0, eps: 0, yield: 4, dividends: 5, pe: 15, percentile: 35, discount: 10, dividendPreference: 10, dps: 2 },
}
export const strategyIds = Object.keys(strategyLabels) as Strategy[]
export const strategyKeys = Object.keys(strategyFields) as (keyof Parameters)[]
type Raw = Record<string, unknown>
export type LongData = { reports: Raw[]; profile?: Raw; valuation?: number[]; valuationFrom?: string; valuationTo?: string }
export type LongAssessment = {
  id: Strategy; checks: ScreenCheck[]; priorities: ScreenCheck[]; valuationChecks: ScreenCheck[]; quality: number | null; qualified: boolean;
  priorityScore: number | null; valuationScore: number | null; percentile: number | null; referenceRange: { low: number; high: number } | null; buyRange: { low: number; high: number } | null
}
const num = (v: unknown) => v == null || v === '' || !Number.isFinite(Number(v)) ? null : Number(v)
const date = (v: unknown) => typeof v === 'string' ? v.slice(0, 10) : ''
const median = (values: (number | null)[]) => values.length && values.every(v => v !== null)
  ? [...values as number[]].sort((a, b) => a - b)[Math.floor(values.length / 2)] : null
const cagr = (last: number | null, first: number | null, years: number) =>
  last != null && first != null && last > 0 && first > 0 ? 100 * ((last / first) ** (1 / years) - 1) : null
export const cyclical = (industry: string) => /煤炭|钢铁|有色|小金属|工业金属|能源金属|贵金属|水泥|油气|石油|航运/.test(industry)
export function sectorModel(industry: string) {
  if (/银行/.test(industry)) return '银行'
  if (/保险/.test(industry)) return '保险'
  if (/电力|水电|高速|电信|通信服务/.test(industry)) return '公用事业'
  return '通用'
}
export function longQuality(data: LongData, q: Quote, industry: string, settings: StrategySettings,
  asOf: string, dividends: { year: string; dps: number; actualDps: number }[], sustainable: number | null,
  amount: number | null): { models: LongAssessment[]; evidence: string[]; period: string; dividendGrowth: number | null } {
  const sector = sectorModel(industry), financial = sector === '银行' || sector === '保险'
  const byPeriod = new Map<string, Raw>()
  for (const row of data.reports) {
    const period = date(row.REPORT_DATE), notice = date(row.NOTICE_DATE)
    if (period && notice && notice <= asOf && period <= asOf && row.SECURITY_CODE === q.code &&
      (!byPeriod.has(period) || date(byPeriod.get(period)?.NOTICE_DATE) < notice)) byPeriod.set(period, row)
  }
  const periods = [...byPeriod.keys()].sort().reverse()
  const annual = periods.find(p => p.endsWith('-12-31')) ?? ''
  const year = Number(annual.slice(0, 4))
  const fiscal = (offset: number) => byPeriod.get((year - offset) + '-12-31')
  const metric = (offset: number, field: string) => num(fiscal(offset)?.[field])
  const years = (count: number, field: string) => Array.from({ length: count }, (_, i) => metric(i, field))
  const seriesTotal = (field: string) => {
    const values = years(5, field)
    return values.every(v => v != null) ? values.reduce<number>((sum, value) => sum + value!, 0) : null
  }
  const current = periods[0] ?? ''
  const deducted = (p: string) => num(byPeriod.get(p)?.KCFJCXSYJLR)
  const latest = deducted(current), previousYear = Number(current.slice(0, 4)) - 1
  const lastFull = deducted(previousYear + '-12-31'), lastSame = deducted(previousYear + current.slice(4))
  const ttm = current.endsWith('-12-31') ? latest
    : latest === null || lastFull === null || lastSame === null ? null : latest + lastFull - lastSame
  const list = date(data.profile?.LISTING_DATE)
  const anniversary = list ? asOf.slice(5) >= list.slice(5) : false
  const listYears = /^\d{4}-\d{2}-\d{2}$/.test(list) && list <= asOf
    ? Number(asOf.slice(0, 4)) - Number(list.slice(0, 4)) - Number(!anniversary) : null
  const dpsByYear = new Map(dividends.map(d => [Number(d.year), d]))
  const dividendYear = Math.max(...dpsByYear.keys())
  let paid = 0
  while ((dpsByYear.get(dividendYear - paid)?.dps ?? 0) > 0) paid++
  const dpsGrowth = cagr(dpsByYear.get(dividendYear)?.dps ?? null, dpsByYear.get(dividendYear - 5)?.dps ?? null, 5)
  const fcf = seriesTotal('FCFF_BACK'), ocf = seriesTotal('NETCASH_OPERATE_PK'), profit = seriesTotal('PARENTNETPROFIT')
  const shares = years(5, 'TOTAL_SHARE')
  const totalDividends = shares.every((v, i) => v !== null && dpsByYear.has(year - i))
    ? shares.reduce<number>((sum, v, i) => sum + v! * dpsByYear.get(year - i)!.actualDps, 0) : null
  const valuation = financial ? q.pb : q.pe
  const samples = data.valuation ?? []
  const percentile = valuation != null && valuation > 0 && samples.length >= 400
    ? 100 * samples.filter(v => v <= valuation).length / samples.length : null
  const yoy = current && date(byPeriod.get(current)?.NOTICE_DATE)
  const reportFresh = !!yoy && Date.parse(asOf) - Date.parse(current) <= 240 * 864e5 && !!annual &&
    Date.parse(asOf) - Date.parse(annual) <= 550 * 864e5
  const recordedProfits = years(10, 'PARENTNETPROFIT')
  const evidence = [
    '来源：东方财富公司资料、主要财务指标、历史估值与已实施现金分红。报告期 ' + (current || '待核验'),
    '扣非归母TTM = 本期累计 + 上年全年 − 上年同期；年报直接取全年。CAGR = (末值 ÷ 五年前值)^(1/5) − 1。',
    '5年/10年营收CAGR：' + [5, 10].map(n => cagr(metric(0, 'TOTALOPERATEREVE'), metric(n, 'TOTALOPERATEREVE'), n)?.toFixed(2) ?? '待核验').join(' / ') + '%',
    '5年/10年扣非EPS CAGR：' + [5, 10].map(n => cagr(metric(0, 'EPSKCJB'), metric(n, 'EPSKCJB'), n)?.toFixed(2) ?? '待核验').join(' / ') + '%',
    '近10年盈利报告覆盖 ' + recordedProfits.filter(v => v != null).length + '/10；盈利年份 ' + recordedProfits.filter(v => v != null && v > 0).length,
    '5年/10年每股普通现金分红 CAGR：' + [5, 10].map(n => cagr(dpsByYear.get(dividendYear)?.dps ?? null, dpsByYear.get(dividendYear - n)?.dps ?? null, n)?.toFixed(2) ?? '待核验').join(' / ') + '%',
    '5年/10年股本变化：' + [5, 10].map(n => {
      const last = metric(0, 'TOTAL_SHARE'), first = metric(n, 'TOTAL_SHARE')
      return last != null && first != null && first > 0 ? ((last / first - 1) * 100).toFixed(2) : '待核验'
    }).join(' / ') + '%；变动原因和稀释影响待核验。',
    '主营业务：' + (typeof data.profile?.MAIN_BUSINESS === 'string' ? data.profile.MAIN_BUSINESS.slice(0, 240) : '待核验'),
    '护城河、长期需求、资本配置判断、技术替代、治理及重大事项：待查阅年报与交易所公告，未纳入自动评分。',
    '行业适配：' + sector + (financial ? '；使用资本/偿付能力和 PB，免用通用ROIC与FCF。' : sector === '公用事业' ? '；用利息保障倍数代替通用ROIC。' : '；使用ROIC及PE。'),
    ...(data.valuationFrom && data.valuationTo ? ['估值样本 ' + data.valuationFrom + ' 至 ' + data.valuationTo + '，有效交易日 ' + samples.length + '；百分位 = 不高于当前倍数的样本 ÷ 有效样本。'] : []),
  ]
  const models = strategyIds.map(id => {
    const p = settings[id], checks: ScreenCheck[] = [], priorities: ScreenCheck[] = []
    const add = (label: string, value: number | null, threshold: number, direction: 'min' | 'max' = 'min') =>
      checks.push({ label, value, threshold, direction })
    const prefer = (label: string, value: number | null, threshold: number, direction: 'min' | 'max' = 'min') =>
      priorities.push({ label, value, threshold, direction })
    const profits = years(p.profitYears, 'PARENTNETPROFIT')
    add('市值（亿元）', q.cap == null ? null : q.cap / 1e8, p.cap)
    add('20日均成交额（亿元）', amount == null ? null : amount / 1e8, p.amount)
    add('上市年限', listYears, p.listed)
    add('连续盈利（核验窗口）', profits.every(x => x != null) ? profits.filter(v => v! > 0).length : null, p.profitYears)
    add('扣非归母TTM（亿元，严格大于）', reportFresh && ttm !== null ? ttm / 1e8 : null, p.deducted)
    add('5年ROE中位数（%）', median(years(5, 'ROEJQ')), p.roe)
    if (sector === '银行') add('报告期核心一级资本充足率（%）', num(byPeriod.get(current)?.HXYJBCZL), p.bankCapital)
    else if (sector === '保险') add('报告期综合偿付能力（%）', num(byPeriod.get(current)?.SOLVENCY_AR), p.solvency)
    else if (sector === '公用事业') add('5年利息保障倍数中位数', median(years(5, 'INTEREST_COVERAGE_RATIO')), p.interest)
    else add('5年ROIC中位数（%）', median(years(5, 'ROIC')), p.roic)
    add('5年营收CAGR（%）', cagr(metric(0, 'TOTALOPERATEREVE'), metric(5, 'TOTALOPERATEREVE'), 5), p.revenue)
    add('5年扣非EPS CAGR（%）', cagr(metric(0, 'EPSKCJB'), metric(5, 'EPSKCJB'), 5), p.eps)
    if (p.yield > 0) add('可持续股息率（%）', sustainable != null && q.price > 0 ? sustainable / q.price * 100 : null, p.yield)
    if (p.dividends > 0) add('连续现金派息年数', dividends.length && dividendYear >= Number(asOf.slice(0, 4)) - 2 ? paid : null, p.dividends)
    prefer('连续现金派息优先年数', dividends.length ? paid : null, p.dividendPreference)
    prefer('5年股息CAGR（%）', dpsGrowth, p.dps)
    if (id === 'VALUE_GROWTH' && !financial) {
      prefer('5年累计经营现金流/归母净利润', ocf != null && profit != null && profit > 0 ? ocf / profit : null, p.ocfRatio)
      prefer('5年累计自由现金流（亿元，严格大于）', fcf === null ? null : fcf / 1e8, p.fcf)
    }
    if (id === 'STABLE_DIVIDEND') {
      const eps = metric(0, 'EPSJB'), dps = dpsByYear.get(year)?.actualDps
      const payout = eps != null && eps > 0 && dps != null ? 100 * dps / eps : null
      prefer('年报派息率（%）', payout, p.payoutMin)
      prefer('年报派息率（%）', payout, p.payoutMax, 'max')
      if (!financial) prefer('5年累计FCF/现金股息估算', fcf != null && totalDividends != null && totalDividends > 0 ? fcf / totalDividends : null, p.coverage)
    }
    const passed = (c: ScreenCheck) => c.value !== null && (c.direction === 'max' ? c.value <= c.threshold
      : c.label.includes('严格大于') ? c.value > c.threshold : c.value >= c.threshold)
    const qualified = !!industry && !cyclical(industry) && reportFresh && checks.every(passed)
    const quality = checks.some(c => c.value === null) ? null : Math.round(100 * checks.filter(passed).length / checks.length)
    const limits = [...samples].sort((a, b) => a - b)
    const historical = percentile === null ? null : limits[Math.floor((limits.length - 1) * p.percentile / 100)]
    const ceiling = historical != null && valuation != null && valuation > 0
      ? q.price * Math.min(historical, financial ? Infinity : p.pe) / valuation : null
    const high = ceiling == null ? null : Math.floor(ceiling * 100) / 100
    const low = high == null ? null : Math.ceil(high * (1 - p.discount / 100) * 100) / 100
    const priorityScore = priorities.every(c => c.value === null) ? null : priorities.filter(passed).length
    const valuationChecks: ScreenCheck[] = [
      { label: '历史估值分位（%）', value: percentile, threshold: p.percentile, direction: 'max' },
      ...(!financial ? [{ label: '买入 PE', value: q.pe != null && q.pe > 0 ? q.pe : null, threshold: p.pe, direction: 'max' as const }] : []),
    ]
    const referenceRange = qualified && low != null && high != null && low > 0 && high >= low ? { low, high } : null
    return { id, checks, priorities, valuationChecks, quality, qualified, priorityScore, percentile, referenceRange, valuationScore: percentile === null ? null : Math.round(100 - percentile),
      buyRange: referenceRange && percentile! <= p.percentile &&
        (financial || (q.pe ?? Infinity) <= p.pe) ? referenceRange : null }
  })
  return { models, evidence, period: current, dividendGrowth: dpsGrowth }
}
