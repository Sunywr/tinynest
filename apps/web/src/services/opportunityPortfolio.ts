import type { DailyReturn, ResearchRow } from './stockMarket'

export type PortfolioHolding = { code: string; value: number | null; industry?: string; returns?: DailyReturn[]; exchange?: '沪' | '深' }
type Factor = { label: string; pass: boolean | null; basis: string }

export function correlation(a: DailyReturn[] = [], b: DailyReturn[] = []) {
  const right = new Map(b)
  const pairs = a.flatMap(([day, value]) => right.has(day) ? [[value, right.get(day)!]] : [])
  if (pairs.length < 30) return null
  const mean = (col: number) => pairs.reduce((sum, pair) => sum + pair[col], 0) / pairs.length
  const x = mean(0), y = mean(1)
  const xx = pairs.reduce((sum, p) => sum + (p[0] - x) ** 2, 0)
  const yy = pairs.reduce((sum, p) => sum + (p[1] - y) ** 2, 0)
  if (!(xx > 0 && yy > 0)) return null
  return pairs.reduce((sum, p) => sum + (p[0] - x) * (p[1] - y), 0) / Math.sqrt(xx * yy)
}

export function portfolioFit(row: ResearchRow, holdings: PortfolioHolding[], cash: number | null) {
  const price = row.q?.price ?? 0
  const lot = /^688/.test(row.code) ? 200 : 100
  const cost = price > 0 ? price * lot : null
  const fullValues = holdings.every(h => h.value !== null)
  const marketValue = holdings.reduce((sum, h) => sum + (h.value ?? 0), 0)
  const existing = holdings.find(h => h.code === row.code)
  const allocation = (value: number) => cost === null || !fullValues ? null : (value + cost) / (marketValue + cost)
  const single = allocation(existing?.value ?? 0)
  const industry = row.industry && holdings.every(h => h.industry)
    ? allocation(holdings.filter(h => h.industry === row.industry).reduce((sum, h) => sum + (h.value ?? 0), 0))
    : null
  const correlations = holdings.filter(h => h.code !== row.code).map(h => correlation(row.dailyReturns, h.returns))
  const highest = correlations.reduce<number | null>((max, r) => r === null ? max : Math.max(max ?? -1, r), null)
  const exchange = row.type === 'stocks' ? (row.code.startsWith('6') ? '沪' : '深') : null
  const exchangeValue = (side: string) => holdings.filter(h => h.exchange === side).reduce((sum, h) => sum + (h.value ?? 0), 0)
  const sh = exchangeValue('沪'), sz = exchangeValue('深')
  const after = exchange && cost !== null ? Math.abs(sh - sz + (exchange === '沪' ? cost : -cost)) : null
  const percent = (value: number | null) => value === null ? '待核验' : (value * 100).toFixed(1) + '%'
  const factors: Factor[] = [
    { label: '标的集中度', pass: single === null ? null : single <= 0.15, basis: '加一手后市值占比 ' + percent(single) + '，上限 15%' },
    { label: '行业集中度', pass: industry === null ? null : industry <= 0.30, basis: '加一手后同组市值占比 ' + percent(industry) + '，上限 30%' },
    { label: '资产相关性', pass: highest !== null && highest > 0.8 ? false : correlations.includes(null) ? null : true,
      basis: '与个别持仓的最高 Pearson 相关系数 ' + (highest?.toFixed(2) ?? '—') + '，上限 0.80；至少 30 个同区间未复权日收益' },
    { label: '沪深市值平衡', pass: exchange === null || !fullValues || after === null ? null : after <= Math.abs(sh - sz),
      basis: '当前普通 A 股市值 沪 ' + sh.toFixed(0) + ' 元 / 深 ' + sz.toFixed(0) + ' 元；加一手后差额不得扩大（打新平衡参考）' },
    { label: '证券账户现金', pass: cash === null || cost === null ? null : cash >= cost,
      basis: '快照现金 ' + (cash?.toFixed(0) ?? '待核验') + ' 元；一手参考金额 ' + (cost?.toFixed(0) ?? '待核验') + ' 元，未计费用' },
  ]
  const applicable = factors.filter(f => exchange !== null || f.label !== '沪深市值平衡')
  const verified = applicable.filter(f => f.pass !== null).length
  const score = verified === applicable.length
    ? Math.round(100 * applicable.filter(f => f.pass).length / applicable.length) : null
  return { factors, score, verified, total: applicable.length, pass: score !== null && score >= 80 && factors[4].pass === true && factors[0].pass === true && factors[1].pass === true }
}
