import test from 'node:test'
import assert from 'node:assert/strict'
import { correlation, portfolioFit } from './opportunityPortfolio.ts'

const returns = Array.from({ length: 40 }, (_, i) => ['interval-' + i, Math.sin(i)])
const stock = { code: '600036', type: 'stocks', industry: '银行', q: { price: 20 }, dailyReturns: returns }
const holding = { code: '000333', industry: '家电', value: 20000, exchange: '深', returns: returns.map(([date, r]) => [date, -r]) }

test('same-period correlation requires at least 30 paired returns', () => {
  assert.equal(correlation(returns, returns.slice(0, 29)), null)
  assert.equal(correlation(returns, returns), 1)
  assert.equal(correlation(returns, holding.returns), -1)
})

test('fit incorporates cash, concentration, correlation and market balance', () => {
  assert.equal(portfolioFit(stock, [holding], 5000).score, 100)
  assert.equal(portfolioFit(stock, [holding], 500).pass, false)
  assert.equal(portfolioFit(stock, [{ ...holding, industry: '银行' }], 5000).pass, false)
  assert.equal(portfolioFit(stock, [{ ...holding, returns: undefined }], 5000).score, null)
})

test('ETF does not participate in the A-share IPO balance factor', () => {
  const result = portfolioFit({ ...stock, code: '510300', type: 'broad', industry: '宽基' }, [holding], 5000)
  assert.equal(result.total, 4)
  assert.equal(result.score, 100)
})
