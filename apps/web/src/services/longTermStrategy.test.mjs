import test from 'node:test'
import assert from 'node:assert/strict'
import { longQuality, strategyDefaults } from './longTermStrategy.ts'

const asOf = '2026-07-01'
const reports = Array.from({ length: 11 }, (_, i) => ({
  SECURITY_CODE: '600001', REPORT_DATE: (2025-i)+'-12-31', NOTICE_DATE: (2026-i)+'-04-01',
  PARENTNETPROFIT: 1e10, KCFJCXSYJLR: 1e10, ROEJQ: 20, ROIC: 14, HXYJBCZL: 12,
  TOTALOPERATEREVE: 1e11 * 1.1 ** -i, EPSKCJB: 5 * 1.12 ** -i, EPSJB: 5,
}))
const dividends = Array.from({ length: 11 }, (_, i) => ({ year: String(2025-i), dps: 2 * 1.05 ** -i, actualDps: 2 * 1.05 ** -i }))
const data = { reports, profile: { LISTING_DATE: '2000-01-01' }, valuation: Array(500).fill(20) }
const q = { code: '600001', price: 40, cap: 1e11, pe: 12, pb: 1 }
const models = (q, data, industry, dps) => longQuality(data, q, industry, strategyDefaults, asOf, dividends, dps, 3e8).models

test('both models qualify and use their own valuation discount', () => {
  const [growth, dividend] = models(q, data, '食品', 2)
  assert.equal(growth.qualified && dividend.qualified, true)
  assert.equal(growth.buyRange.low, 56.67)
  assert.equal(dividend.buyRange.low, 45)
})
test('no compulsory dividends for value growth and high PE preserves quality', () => {
  const [growth, dividend] = models({ ...q, pe: 40 }, data, '食品', null)
  assert.equal(growth.qualified, true)
  assert.equal(growth.buyRange, null)
  assert.equal(dividend.qualified, false)
})
test('industry adaptation and missing published periods', () => {
  assert.equal(models(q, data, '煤炭', 2).some(m => m.qualified), false)
  const bank = { ...data, reports: reports.map(r => ({ ...r, ROIC: null })) }
  assert.equal(models(q, bank, '银行', 2)[0].qualified, true)
  assert.equal(models(q, { ...data, reports: reports.filter((_, i) => i !== 2) }, '食品', 2)[0].qualified, false)
})
