import type { LongAssessment, LongData, StrategySettings } from './longTermStrategy'
export type Quote = {
  code: string
  name: string
  price: number
  change: number | null
  pe?: number | null
  pb?: number | null
  cap?: number | null
  ts: string | null
  fetchedAt?: string
  source: string
}

export type MarketIndex = Quote & { symbol: string }
export type DailyReturn = [string, number]
export type ScreenCheck = { label: string; value: number | null; threshold: number; direction: 'min' | 'max' }
export type MarketDetail = { avgAmount?: number; referenceDps?: number; dividendAsOf?: string; dividendWarnings?: string[]; dpsCachedAt?: string; dividendHistory?: { year: string; dps: number; actualDps: number }[]; dailyReturns?: DailyReturn[]; chartReturns?: DailyReturn[]; technicalCached?: boolean; code?: string; fetchedAt?: string; errors?: string[] }
export type Position = {
  code: string
  name: string
  qty: number
  base: number
  category: string
  cost: number | null
  costKind: 'cost' | 'break'
  dps: number | null
  manualLow: number | null
  manualHigh: number | null
}
export type Preferences = {
  yieldMin: number; roeMin: number; peMax: number; pbMax: number; capMin: number;
  amountMin: number; discount: number; fee: number; minFee: number; stamp: number;
  transfer: number; hideTop: boolean; long?: StrategySettings
}
export type ResearchAssessment = {
  gate: 'PASS' | 'REVIEW_REQUIRED' | 'WARNING' | 'REJECTED'
  eligible: boolean
  checked: boolean
  reasons: string[]
  range: ReferenceRange | null
  timingReasons: string[]
  referenceYield: number | null
  ttmYield: number | null
  dividendBasis: string | null
  reportPeriod: string | null
  medianRoe: number | null
  annualPeriod: string | null
  dividendYears: number | null
  dailyReturns?: DailyReturn[]
  financialPassed: boolean | null
  dataVerified: boolean
  returnSource: string | null
  valuationPassed: boolean
  missing: string[]
  riskReasons: string[]
  checks: ScreenCheck[]
}
export type ResearchRow = Partial<ResearchAssessment> & {
  code: string
  name: string
  type: 'stocks' | 'broad' | 'sector'
  eligible: boolean
  reasons: string[]
  checked: boolean
  q?: Quote | null
  industry?: string
  longModels?: LongAssessment[]
  longEvidence?: string[]
  dividendGrowth?: number | null
  annualDividendAdded?: number | null
  valuation?: { percentile: number | null; samples: number; date: string; url: string } | null
  evidence?: { url: string; title: string; date: string; source: string; direction: string; horizon: string }[]
}
export type ETFResult = {
  results: Omit<ResearchRow, 'checked'>[]
  sources: { name: string; scope: string; url: string; count: number; error?: string }[]
  fetchedAt: string
}
export type ReferenceRange = { low: number; high: number; label: string; basis: string; reasons: string[]; observationOnly?: boolean }
export type SecuritySuggestion = { code: string; name: string }
export function suggestSecurities(keyword: string): Promise<SecuritySuggestion[]>
export function isStockCode(code: string): boolean
export function isETF(code: string): boolean
export function marketDate(date?: Date): string
export function indices(): Promise<MarketIndex[]>
export function quotes(codes: string[]): Promise<Quote[]>
export function detail(code: string, quote?: Quote): Promise<MarketDetail>
export function retainDetail(previous: MarketDetail | undefined, incoming: MarketDetail): MarketDetail
export function longReports(code: string): Promise<LongData>
export function longValuation(code: string, usePB: boolean): Promise<Partial<LongData>>
export function industries(codes: string[]): Promise<Record<string, string>>
export function lookupETF(q: Quote): Promise<Omit<ResearchRow, 'checked'>>
export type ScanCoverage = { codes: number; quoted: number; preliminary: number; valuation?: number; universeSize?: number | null; marketError?: string }
export function scan(params: URLSearchParams): Promise<{ candidates: Quote[]; rejectedQuotes: Quote[]; coverage: ScanCoverage; fetchedAt: string }>
export function etfResearch(force?: boolean): Promise<ETFResult>
export function signalRules(prefs: Preferences, etf: () => ETFResult | null): {
  timingReasons(q: Quote, d: MarketDetail): string[]
  statusOf(p: Position, q: Partial<Quote>, d: MarketDetail, now?: number, research?: ResearchRow | null): string
  signalPriority(status: string): number
  isAlert(status: string): boolean
  rangeOf(p: Position, q: Partial<Quote>, d: MarketDetail, research?: ResearchRow | null): ReferenceRange | null
  dividendBasisLabel(p: Position, d: MarketDetail): string
  yieldOf(p: Position, q: Partial<Quote>, d: MarketDetail): number | null
  ttmYieldOf(q: Partial<Quote>, d: MarketDetail): number | null
  annualDividend(p: Position, d: MarketDetail): number | null
  breakeven(p: Position): number | null
  pnl(p: Position, q: Partial<Quote>): { p: number | null; r: number | null }
  scanQualified(q: Quote, d: MarketDetail, preliminary?: boolean): ResearchAssessment
  quoteUsable(q: Partial<Quote>, maxAge?: number): string | null
}
