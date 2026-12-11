import { request } from './api'

type ReceiptFields = { id: string; account_kind?: 'security' | 'wealth'; code: string; name: string; amount: string; quantity: string; fee: string; on: string }
export type InvestmentReceipt = ReceiptFields & { action: 'buy' | 'sell' | 'dividend' }

export function isSecurityReceipt(draft: Pick<InvestmentReceipt, 'action' | 'account_kind'>) {
  return draft.account_kind === 'security' || draft.action === 'buy'
}

export async function recognizeReceipt(file: File, signal: AbortSignal): Promise<InvestmentReceipt> {
  if (file.size > 5 * 1024 * 1024) throw new Error('请选择不超过 5 MB 的截图')
  const draft = await request<Omit<InvestmentReceipt, 'id'>>('/investment-operations', {
    method: 'POST', body: file, headers: { 'Content-Type': 'application/octet-stream' }, signal,
  })
  const hash = await crypto.subtle.digest('SHA-256', await file.arrayBuffer())
  const id = 'receipt-' + Array.from(new Uint8Array(hash), byte => byte.toString(16).padStart(2, '0')).join('')
  return { ...draft, id }
}

export function matchesReceipt(draft: InvestmentReceipt, holding: { symbol: string; name: string }) {
  const normalize = (value: string) => value.normalize('NFKC').replace(/\s+/g, '').toUpperCase()
  return draft.code ? normalize(holding.symbol) === normalize(draft.code) : normalize(holding.name) === normalize(draft.name)
}

export function receiptGross(draft: InvestmentReceipt, scale: (text: string, places: number) => number) {
  const amount = scale(draft.amount, 2)
  return draft.action === 'sell' ? amount + scale(draft.fee, 2) : amount
}
