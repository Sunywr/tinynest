const rateScale = 1_000_000

export function formatTradeRate(rate: number) {
  return String(rate / 10_000)
}

export function parseTradeRate(value: string): number | null {
  const text = value.trim()
  if (!text) return null
  if (!/^\d{1,3}(\.\d{1,4})?$/.test(text)) throw new Error('请输入 0 至 100，最多四位小数')
  const [whole, fraction = ''] = text.split('.')
  const rate = Number(whole + fraction.padEnd(4, '0'))
  if (rate > rateScale) throw new Error('交易费率须在 0% 至 100% 之间')
  return rate
}

export function investmentFeeCaption(action: string, rate: number | null | undefined, amountMinor: number) {
  if (!['open', 'buy', 'sell'].includes(action) && !(action === 'close' && rate != null)) return ''
  const label = rate == null ? '交易手续费 0.03%，最低 ¥5.00。' : `交易手续费 ${formatTradeRate(rate)}%，无最低手续费。`
  if (amountMinor <= 0) return label
  const scale = rate == null ? 10_000 : rateScale
  const multiplier = rate ?? 3
  const rounded = Math.floor(amountMinor / scale) * multiplier + Math.floor(((amountMinor % scale) * multiplier + scale / 2) / scale)
  const fee = rate == null ? Math.max(500, rounded) : rounded
  return `${label}本笔 ¥${(fee / 100).toFixed(2)}`
}
