import test from 'node:test'
import assert from 'node:assert/strict'
import { scan, signalRules } from './stockMarket.js'

const rules = signalRules({ yieldMin: 4, roeMin: 10, peMax: 15, pbMax: 2.5, capMin: 500, amountMin: 2, discount: 10 }, () => null)
const quote = { code: '600000', name: '股票', price: 10, pe: 8, pb: 1, cap: 1e11 }

for (const [name, detail, expected] of [
  ['*ST股票', {}, 'REJECTED'],
  ['股票', { annualProfits: [-2, -1, 3] }, 'REJECTED'],
  ['股票', { annualProfits: [-2, null, -3] }, 'REVIEW_REQUIRED'],
  ['股票', { profitYoY: -25 }, 'WARNING'],
]) {
  test(JSON.stringify([name, detail]), () => {
    const result = rules.scanQualified({ ...quote, name }, detail)
    assert.equal(result.gate, expected)
    assert.equal(result.eligible, false)
  })
}

test('eligible reference range applies the configured discount once', () => {
  const now = new Date().toISOString()
  const date = new Intl.DateTimeFormat('en-CA', { timeZone: 'Asia/Shanghai', year: 'numeric', month: '2-digit', day: '2-digit' }).format(new Date())
  const result = rules.scanQualified({ ...quote, ts: now, fetchedAt: now }, {
    version: 4, fetchedAt: now, dividendAsOf: date, dpsBasis: 'fiscal-year',
    dpsYear: '2025', referenceDps: 0.5, ttmDps: 0.6, dividendWarnings: [],
    reportDate: date, latestReportDate: date, latestProfit: 100, profitYoY: 0,
    medianRoe: 12, annualProfits: [100, 95, 90], avgAmount: 3e8,
  })
  assert.equal(result.gate, 'PASS')
  assert.equal(result.eligible, true)
  assert.equal(result.referenceYield, 5)
  assert.equal(result.ttmYield, 6)
  assert.equal(result.range.high, 12.5)
  assert.equal(result.range.low, 11.25)
  assert.ok(result.timingReasons.length > 0)
})

test('research returns separate threshold measurements, risk and missing evidence', () => {
  const result = rules.scanQualified({ ...quote, pe: 30 }, { annualProfits: [-2, -1, 3] })
  assert.equal(result.checks.find(check => check.label === 'PE').value, 30)
  assert.equal(result.checks.find(check => check.label === 'PE').threshold, 15)
  assert.match(result.riskReasons.join(), /连续为负/)
  assert.ok(result.missing.length)
  assert.equal(result.range, null)
})

test('tracked ranges never fall back to a single unverified stock multiple', () => {
  assert.equal(rules.rangeOf({ code: quote.code }, quote, {}, null), null)
})

test('verified reference remains visible above the target and below range is review only', () => {
  const ts = new Date().toISOString()
  const current = { ...quote, ts, fetchedAt: ts }
  const evidence = { q: current, eligible: true, longModels: [{ id: 'VALUE_GROWTH', referenceRange: { low: 11, high: 12 }, buyRange: null }] }
  assert.equal(rules.rangeOf({ code: quote.code }, current, {}, evidence).high, 12)
  assert.equal(rules.statusOf({ code: quote.code }, current, {}, Date.now(), evidence), '低于参考下限·复核')
  assert.equal(rules.rangeOf({ code: quote.code }, current, {}, { ...evidence, gate: 'WARNING' }), null)
})

test('tracked stocks show a documented observation interval when valuation is incomplete', () => {
  const technical = {
    low20: 18, high20: 24, observations: 20,
    referenceDate: new Date(Date.now() - 86400000).toISOString().slice(0, 10), source: '东方财富日线',
  }
  const p = { code: '600989' }
  const evidence = { eligible: false, gate: 'REVIEW_REQUIRED', longModels: [] }
  const current = { ...quote, code: p.code, price: 19, ts: new Date().toISOString(), fetchedAt: new Date().toISOString() }
  const range = rules.rangeOf(p, current, { technical }, evidence)
  assert.equal(range?.low, 18)
  assert.equal(range.high, 20)
  assert.match(range.label, /观察/)
  assert.equal(rules.statusOf(p, current, { technical }, Date.now(), evidence), '技术观察')
  assert.equal(rules.isAlert('技术观察'), false)
  assert.equal(rules.rangeOf(p, current, { technical, technicalCached: true }, evidence), null)
  assert.equal(rules.rangeOf(p, current, { technical: { ...technical, referenceDate: '2020-01-01' } }, evidence), null)
  assert.equal(rules.rangeOf(p, current, { technical }, { gate: 'REJECTED' }), null)
  assert.equal(rules.rangeOf(p, current, { technical, profitYoY: -25 }, null), null)
})

test('stock scan continues with quotes when the market dividend report is malformed', async (t) => {
  t.mock.method(globalThis, 'fetch', async (url) => {
    const source = new URL(new URL(url, 'http://localhost').searchParams.get('source'))
    if (source.searchParams.get('reportName') === 'RPT_SHAREBONUS_DET')
      return Response.json({ success: true, result: { data: [null], pages: 1 } })
    if (source.host === 'push2.eastmoney.com' && source.searchParams.get('secids').includes('1.600900'))
      return Response.json({ data: { diff: [{ f12: '600900', f14: '长江电力', f2: 26, f20: 1e11 }] } })
    return new Response(null, { status: 502 })
  })

  const result = await scan(new URLSearchParams({ long: '1' }))
  assert.deepEqual(result.candidates.map(q => q.code), ['600900'])
  assert.equal(result.coverage.quoted, 1)
  assert.ok(result.coverage.marketError)
})
