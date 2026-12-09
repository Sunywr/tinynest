/** TinyNest V2 API client. Only same-origin relative /api/v1 paths are used.
 *  No host, credential, certificate or database path is ever present in browser code.
 *  All amounts are integer minor units (cents); formatting lives in format.ts. */

import { beginRequest } from './interactionFeedback'

const BASE = '/api/v1'
let csrfToken = ''
let readGeneration = 0
const pendingWrites = new Map<string, Promise<unknown>>()
const pendingReads = new Map<string, Promise<unknown>>()
const readCache = new Map<string, { value: unknown; expiresAt: number }>()
const warmedHoldingPages = new Map<string, { pending: Promise<HoldingOperations>; expiresAt: number }>()
const holdingWarmLifetime = 15_000
const holdingWarmLimit = 12

export function setCSRFToken(token: string) {
  if (token !== csrfToken) {
    warmedHoldingPages.clear()
    clearReadCache()
  }
  csrfToken = token
}
export function getCSRFToken() {
  return csrfToken
}

export function peekReadCache<T>(path: string): T | undefined {
  const entry = readCache.get(path)
  if (!entry) return undefined
  if (entry.expiresAt <= Date.now()) {
    readCache.delete(path)
    return undefined
  }
  return entry.value as T
}

export function clearReadCache(...prefixes: string[]) {
  readGeneration++
  pendingReads.clear()
  if (!prefixes.length) {
    readCache.clear()
    return
  }
  for (const key of readCache.keys()) {
    if (prefixes.some(prefix => key.startsWith(prefix))) readCache.delete(key)
  }
}

function invalidateAfterMutation(path: string) {
  if (path.startsWith('/categories')) clearReadCache('/categories')
  else if (path.startsWith('/project-budgets')) clearReadCache('/project-budgets')
  else if (path.startsWith('/accounts') || path.startsWith('/transactions') ||
      path.startsWith('/investment-') || path.startsWith('/properties') ||
      path.startsWith('/credit-statement')) {
    clearReadCache('/accounts', '/credit-statements', '/project-budgets')
  }
  pendingReads.clear()
  if (typeof window !== 'undefined' && !path.startsWith('/auth/')) {
    window.dispatchEvent(new CustomEvent('tinynest:data-mutated', { detail: { path } }))
  }
}

export type CaptchaProof = { id: string; answer: string }

export class ApiError extends Error {
  constructor(public code: string, message: string, public status = 0) {
    super(message)
    this.name = 'ApiError'
  }
}

export async function request<T = any>(path: string, init: RequestInit = {}): Promise<T> {
  const method = (init.method || 'GET').toUpperCase()
  if (method === 'GET' && Object.keys(init).length === 0 && path !== '/auth/captcha') {
    const readKey = `${csrfToken}:${path}`
    const inFlight = pendingReads.get(readKey)
    if (inFlight) return inFlight as Promise<T>
    const complete = beginRequest()
    const pending = performRequest<T>(path, init)
    pendingReads.set(readKey, pending)
    try {
      return await pending
    } finally {
      if (pendingReads.get(readKey) === pending) pendingReads.delete(readKey)
      complete()
    }
  }
  const key = method !== 'GET' && (init.body == null || typeof init.body === 'string')
    ? JSON.stringify([csrfToken, method, path, init.body ?? ''])
    : null
  const existing = key && pendingWrites.get(key)
  if (existing) return existing as Promise<T>
  const complete = beginRequest()
  const pending = performRequest<T>(path, init)
  if (key) pendingWrites.set(key, pending)
  try {
    return await pending
  } finally {
    if (key) pendingWrites.delete(key)
    complete()
  }
}

async function performRequest<T>(path: string, init: RequestInit): Promise<T> {
  const generation = readGeneration
  const requestToken = csrfToken
  const method = (init.method || 'GET').toUpperCase()
  const headers: Record<string, string> = { ...((init.headers as Record<string, string>) || {}) }
  if (init.body && !headers['Content-Type']) headers['Content-Type'] = 'application/json'
  if (csrfToken && method !== 'GET') headers['X-CSRF-Token'] = csrfToken
  let res: Response
  try {
    res = await fetch(BASE + path, {
      ...init,
      method,
      headers,
      credentials: 'same-origin',
      cache: 'no-store',
    })
  } catch {
    throw new ApiError('network_error', '网络不可用，未保存')
  }
  let data: any = {}
  try {
    data = await res.json()
  } catch {
    /* empty body */
  }
  if (!res.ok) {
    // A 401 on a protected endpoint means the session expired mid-flight.
    // Authentication endpoints are excluded so a failed login never triggers it.
    if (res.status === 401 && requestToken === csrfToken && (!path.startsWith('/auth/') || path === '/auth/me' || path.startsWith('/auth/me/'))) {
      window.dispatchEvent(new CustomEvent('tinynest:session-expired'))
    }
    const message = res.status === 504 && method === 'GET'
      ? '服务器响应超时，请重试'
      : `请求失败 (${res.status})`
    throw new ApiError(data?.error?.code || 'http_error', hideLegacyName(data?.error?.message || message), res.status)
  }
  if (method !== 'GET') {
    if (path.startsWith('/investment-operations') ||
        path.startsWith('/investment-holdings/') || path.startsWith('/investment-accounts/')) {
      warmedHoldingPages.clear()
    }
    invalidateAfterMutation(path)
  } else if (generation === readGeneration && (path === '/categories' || path === '/accounts' || path === '/project-budgets')) {
    readCache.set(path, { value: data, expiresAt: Date.now() + 60_000 })
  }
  return data as T
}

const get = <T = any>(p: string) => request<T>(p)
const post = <T = any>(p: string, body?: unknown, headers?: Record<string, string>) =>
  request<T>(p, { method: 'POST', body: body === undefined ? undefined : JSON.stringify(body), headers })
const patch = <T = any>(p: string, body?: unknown, headers?: Record<string, string>) =>
  request<T>(p, { method: 'PATCH', body: body === undefined ? undefined : JSON.stringify(body), headers })
const put = <T = any>(p: string, body?: unknown) =>
  request<T>(p, { method: 'PUT', body: body === undefined ? undefined : JSON.stringify(body) })
const del = <T = any>(p: string) => request<T>(p, { method: 'DELETE' })

function holdingOperationsPath(id: string, page?: number, size = 5) {
  return '/investment-holdings/' + encodeURIComponent(id) + '/operations' + (page ? query({ page, page_size: size === 5 ? undefined : size }) : '')
}

export function prefetchHoldingOperations(id: string, page = 1) {
  const path = holdingOperationsPath(id, page)
  const now = Date.now()
  for (const [key, entry] of warmedHoldingPages) {
    if (entry.expiresAt <= now) warmedHoldingPages.delete(key)
  }
  if (warmedHoldingPages.has(path) || warmedHoldingPages.size >= holdingWarmLimit) return
  // Speculative reads should not light up the global request indicator.
  const entry = { pending: performRequest<HoldingOperations>(path, {}), expiresAt: now + holdingWarmLifetime }
  warmedHoldingPages.set(path, entry)
  void entry.pending.catch(() => {
    if (warmedHoldingPages.get(path) === entry) warmedHoldingPages.delete(path)
  })
}

function readHoldingOperations(id: string, page?: number, size = 5) {
  const path = holdingOperationsPath(id, page, size)
  const entry = warmedHoldingPages.get(path)
  if (!entry) return get<HoldingOperations>(path)
  warmedHoldingPages.delete(path)
  // A failed speculative request must not stop an explicit read from retrying.
  return entry.expiresAt > Date.now()
    ? entry.pending.catch(() => get<HoldingOperations>(path))
    : get<HoldingOperations>(path)
}

/** Unique idempotency key for one user-intended write. */
export function idempotencyKey(): string {
  if (typeof crypto !== 'undefined' && 'randomUUID' in crypto) return crypto.randomUUID()
  return `idem-${Date.now()}-${Math.random().toString(16).slice(2)}`
}

// ---------------------------------------------------------------- types

export type Role = 'admin' | 'member' | 'viewer'

export type Me = {
  username: string
  member_id?: string
  member_name?: string
  avatar?: string
  email?: string
  email_verified?: boolean
  join_pending?: boolean
  role: Role
  csrf_token?: string
  [key: string]: unknown
}

export type UserProfile = {
  username: string
  member_name?: string
  avatar?: string
  birthday?: string
  payday?: number
  email?: string
}
export type ProfileUpdate = {
  name?: string
  avatar: string | null
  birthday: string | null
  payday: number | null
  email?: string | null
}
export type ManagedUser = UserProfile & { id: string; role: string; status: string }

export type Household = { id: string; name: string; currency: string; timezone: string }
export type Member = { id: string; name: string; status: string; bound?: boolean; user_id?: string; username?: string; role?: string; user_status?: string }
export type Category = { id: string; kind: 'expense' | 'income'; name: string; emoji: string; color?: string; sort: number; active: number | boolean }
export type Account = {
  id: string
  kind: 'cash' | 'credit'
  subtype?: string | null
  name: string
  owner_member_id?: string | null
  status: string
  note?: string | null
  statement_day?: number | null
  due_day?: number | null
  balance_minor: number
}
export type CreditDebtCycle = { start_on: string; end_on: string; due_on: string }
export type CreditRepaymentBill = { start_on: string; end_on: string; due_on: string; amount_minor: number }
export type CreditDebtCard = {
  bills?: CreditRepaymentBill[]
  oldest_overdue_on?: string | null
  unverified_debt_minor?: number
  account_id: string
  name: string
  status: string
  configured: boolean
  statement_day: number | null
  due_day: number | null
  total_debt_minor: number
  unbilled_minor: number
  overdue_minor: number
  credit_balance_minor: number
  cash_needed_minor: number | null
  next_due_on: string | null
  next_due_minor: number
  next_due_period_start_on: string | null
  next_due_period_end_on: string | null
  current_cycle: CreditDebtCycle | null
}
export type CreditDebtPlan = {
  cash_flow?: {
    start_on: string
    end_on: string
    paydays?: string[]
    history: { account_id: string; on: string; change_minor: number }[]
    dues: { kind?: 'mortgage' | 'insurance'; name: string; on: string; amount_minor: number; owner_member_id: string; unbilled: boolean }[]
  }
  today: string
  payday: number | null
  next_payday: string | null
  days_until_payday: number | null
  complete: boolean
  unconfigured_cards: number
  cash_available_minor: number
  cash_needed_minor: number | null
  cash_gap_minor: number | null
  total_debt_minor: number
  overdue_minor: number
  unbilled_minor: number
  cards: CreditDebtCard[]
}
export type AccountsWithDebt = { items: Account[]; credit_debt: CreditDebtPlan }

// What the bank reported for one closing period. Read-only reconciliation
// material: it never feeds balances or the repayment plan.
export type CardStatement = {
  id: string
  account_id: string
  account_name: string
  period_start_on: string | null
  period_end_on: string
  due_on: string | null
  currency: string
  amount_due_minor: number
  status: string
  review_reason: string
  source_count: number
  email_source?: boolean
  ledger_charge_minor: number | null
  difference_minor: number | null
  placeholder_transaction_id: string | null
  placeholder_state: string
}

// The 待补明细 placeholder: one expense carrying the bank's own 应还 amount,
// dated at the reported repayment deadline, so the repayment plan reserves cash
// before details are ever uploaded. Amount and dates are read back from the
// stored bank summary, so the client only ever sends the statement id.
export type StatementPlaceholder = {
  transaction_id: string
  statement_id: string
  account_id: string
  account_name: string
  amount_minor: number
  currency: string
  occurred_on: string
  due_on: string
  period_start_on: string | null
  period_end_on: string
  category_id: string
  category_name: string
}

// 账单明细补录: the browser hands the bank report's cells over and the server
// decides what each line means. Only 消费 becomes an expense, so the item list
// must show WHY a line was not booked instead of hiding it.
export type StatementDetailKind = 'charge' | 'refund' | 'payment' | 'fee' | 'review'
export type StatementDetailState = 'imported' | 'matched' | 'held' | 'missing'

export type StatementDetailItem = {
  row_no: number
  seq: number
  txn_on: string | null
  post_on: string | null
  description: string
  card_tail: string
  currency: string
  amount_minor: number
  kind: StatementDetailKind
  state: StatementDetailState
  reason: string
  already_imported: boolean
  transaction_id: string | null
}

export type StatementDetailCounts = {
  rows: number
  charges: number
  refunds: number
  payments: number
  fees: number
  review: number
  held: number
  matched: number
  missing: number
  skipped: number
}

export type StatementDetailSummary = {
  account_id: string
  statement_id: string | null
  counts: StatementDetailCounts
  items: StatementDetailItem[]
  charge_minor: number
  missing_minor: number
  unmatched_ledger?: { id: string; occurred_on: string; note: string; amount_minor: number }[] | null
  created?: number
  matched?: number
  held?: number
  skipped?: number
  amount_minor?: number
  transactions?: string[]
  replayed?: boolean
  placeholder?: {
    transaction_id: string
    statement_id: string
    amount_minor: number
    due_on: string | null
    period_end_on: string
  }
}

export type StatementDetailInput = {
  rows: (string | number | boolean | null)[][]
  card_tail: string
  statement_id?: string
}
export type InvestmentHolding = {
  dividend_invested_minor?: number
  observed_dividends_minor?: number
  recorded_dividend_yield_bp?: number | null
  dividend_years?: { year: string; dividends_minor: number; invested_minor: number; yield_bp: number | null }[]
  recent_operations?: { id: string; action: string; on: string; cash_minor: number }[]
  manual_dividend_yield_bp?: number | null
  annual_returns?: { on: string; bp: number }[]
  id: string
  symbol: string
  name: string
  asset_class: string
  asset_label: string
  quantity_micros: number
  price_micros: number
  net_cost_minor: number
  cost_minor: number
  market_value_minor: number
  unrealized_pnl_minor: number
  return_bp: number
  dividends_minor: number
  total_return_minor: number
  total_return_bp: number
  dividend_yield_bp: number
  last_trade_on?: string | null
  last_trade_pnl_minor: number
  last_trade_return_bp: number
  weight_bp: number
}
export type InvestmentAccount = {
  id: string
  kind: 'security' | 'wealth'
  status?: string
  name: string
  name_overridden?: boolean
  institution: string
  owner_member_id: string
  owner_name: string
  cash_minor: number
  holdings_value_minor: number
  market_value_minor: number
  cost_minor: number
  unrealized_pnl_minor: number
  dividends_minor: number
  return_minor: number
  return_bp: number
  dividend_yield_bp: number
  dividend_targets_minor?: number[]
  trailing_dividends_minor?: number
  holding_count: number
  holdings: InvestmentHolding[]
}
export type InvestmentOwnerStat = {
  owner_member_id: string
  owner_name: string
  market_value_minor: number
  cost_minor: number
  return_minor: number
  return_bp: number
  dividends_minor: number
  dividend_yield_bp: number
  holding_count: number
}
export type InvestmentKindStat = {
  kind: 'security' | 'wealth' | string
  label: string
  market_value_minor: number
  cost_minor: number
  return_minor: number
  return_bp: number
  dividends_minor: number
  dividend_yield_bp: number
  holding_count: number
}
export type InvestmentAssetClassStat = {
  asset_class: string
  label: string
  market_value_minor: number
  cost_minor: number
  return_minor: number
  return_bp: number
  dividends_minor: number
  dividend_yield_bp: number
  weight_bp: number
  holding_count: number
}
export type InvestmentTopHolding = {
  id: string
  symbol: string
  name: string
  account_id: string
  account_name: string
  owner_member_id: string
  owner_name: string
  market_value_minor: number
  total_return_minor: number
  total_return_bp: number
  dividend_yield_bp: number
}
export type HoldingOperationRecord = {
  valuation_price_micros?: number
  break_even_micros?: number
  trade_fee_rate_ppm?: number | null
  id: string
  action: string
  source: 'local' | 'pfm'
  note?: string
  editable: boolean
  trade_price_micros?: number
  trade_quantity_micros: number
  gross_amount_minor: number
  cash_account_id?: string
  occurred_on: string
  cash_minor: number
  quantity_micros: number
  net_cost_minor: number
  deletable: boolean
}
export type InvestmentHoldingDetail = {
  reconciled_valuation?: boolean
  trade_fee_rate_ppm?: number | null
  id: string
  account_id: string
  account_name: string
  account_kind: 'security' | 'wealth' | string
  symbol: string
  name: string
  status: string
  quantity_micros: number
  price_micros: number
  cost_minor: number
  net_cost_minor: number
  market_value_minor: number
  unrealized_pnl_minor: number
  dividends_minor: number
  last_trade_on?: string | null
}
export type HoldingOperations = { holding: InvestmentHoldingDetail; items: HoldingOperationRecord[]; has_more: boolean; page?: number; total_pages?: number }
export type PropertyFund = { name: string; balance_minor: number; monthly_minor: number; deposit_day: number }
export type PropertyPrepayment = { on: string; amount_minor: number; strategy: 'reduce_term' | 'reduce_payment' | 'custom_payment' | 'calibrate'; monthly_payment_minor?: number; remaining_principal_minor?: number }
export type PropertyLoan = {
  name: string; principal_minor: number; rate_bp: number; months: number; first_due: string
  method: 'equal_payment' | 'equal_principal'; prepayments?: PropertyPrepayment[] | null
}
export type PropertyInput = { address?: string; name: string; fund_as_of: string; funds: PropertyFund[]; loans: PropertyLoan[] }
export type PropertyRecord = PropertyInput & { id: string; revision: number }
export type PropertyInstallment = {
  on: string; loan: number; principal_minor: number; interest_minor: number
  remaining_minor: number; fund_minor: number; cash_minor: number
  fund_opening_minor: number; fund_deposits_minor: number; fund_closing_minor: number
}
export type PropertySummary = {
  id: string; name: string; address?: string; loan_count: number; principal_minor: number
  loans?: { name: string; principal_minor: number; next_due?: string; next_payment_minor: number }[]
  fund_balance_minor: number; next_due?: string; next_payment_minor: number
  first_cash_due?: string; first_cash_minor: number
}
export type PropertyPlan = { property: PropertyRecord; plan: PropertyInstallment[]; interest_saved_minor?: number; transaction_id?: string }

export type DividendReminder = {
  id: string; account_id: string; holding_id: string; name: string; symbol: string
  record_on: string; payable_on: string; expected_minor: number
}
export type InvestmentOverview = {
  history?: { id: number; account: string; on: string; kind: 'transfer' | 'security' | 'wealth' | 'dividend'; amount_minor: number; note: string }[]
  history_page?: number
  history_pages?: number
  monthly?: { month: string; as_of: string; profit_minor: number; covered_accounts: number; accounts: number }[]
  dividend_reminders?: DividendReminder[]
  page?: number
  stock_positions?: Pick<InvestmentHolding, 'symbol' | 'name' | 'quantity_micros' | 'cost_minor'>[]
  page_items?: { account_id: string; holding: InvestmentHolding }[]
  total_cost_minor: number
  total_holdings_value_minor: number
  total_cash_minor: number
  total_market_value_minor: number
  total_unrealized_pnl_minor: number
  total_dividends_minor: number
  total_return_minor: number
  total_return_bp: number
  total_dividend_yield_bp: number
  holding_count: number
  account_count: number
  accounts: InvestmentAccount[]
  by_owner: InvestmentOwnerStat[]
  by_kind: InvestmentKindStat[]
  by_asset_class: InvestmentAssetClassStat[]
  top_holdings: InvestmentTopHolding[]
}
export type AccountsOverview = {
  items: Account[]
  credit_debt: CreditDebtPlan
  investments: InvestmentOverview
}
export type ClosedHolding = { id: string; name: string; account_name: string; asset_class: string; asset_label: string }
export type AccountsWithInvestments = { items: Account[]; investments: InvestmentOverview }
export type TransactionType = 'expense' | 'income' | 'transfer'
export type Transaction = {
  pfm_sync?: { state: string; bill_candidates?: { id: string; due_on: string; remaining_minor: number }[] }
  source_metadata?: { labels: string[]; remarks: string[]; descriptions: string[] }
  budget_id?: string | null
  budget_name?: string | null
  to_account_id?: string | null
  id: string
  type: TransactionType
  amount_minor: number
  currency: string
  occurred_on: string
  category_id?: string | null
  category_name?: string | null
  category_emoji?: string | null
  category_color?: string | null
  account_id?: string | null
  account_name?: string | null
  to_account_name?: string | null
  member_id?: string | null
  note?: string | null
  status: 'posted' | 'reversed' | string
}
export type TransactionList = { items: Transaction[]; next_cursor: string | null }
export type TransactionInput = {
  budget_id?: string
  type: TransactionType
  amount_minor: number
  occurred_on: string
  category_id?: string | null
  account_id?: string | null
  to_account_id?: string | null
  member_id?: string | null
  note?: string | null
}
export type Summary = { passive_income?: { profit_minor: number; covered: number; total: number; partial?: number; estimated?: number }; from: string; to: string; income_minor: number; expense_minor: number; balance_minor: number; booked_expense_minor?: number; statement_adjustment_minor?: number }
export type CategoryStat = { category_id: string; name: string; emoji: string; color?: string; amount_minor: number; share_bp: number }
export type DailyStat = { day: string; expense_minor: number; income_minor: number }
export type MonthlyStat = { month: string; income_minor: number; expense_minor: number }
export type ProjectBudget = { id: string; name: string; amount_minor: number; spent_minor: number }
export type Budget = { month: string; amount_minor: number | null; spent_minor?: number }
export type Invitation = { id: string; member_name: string; target_username: string; expires_at: string }
export type JoinApplication = { id: string; username: string; member_name: string }
export type AuditLog = { id: number; actor: string; action: string; entity: string; entity_id: string; created_at: string }

export type TransactionQuery = {
  from?: string
  to?: string
  type?: string
  status?: string
  category_id?: string
  account_id?: string
  q?: string
  cursor?: string
  limit?: number
}

function query(params: Record<string, string | number | undefined | null>): string {
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== null && value !== '') search.set(key, String(value))
  }
  const s = search.toString()
  return s ? `?${s}` : ''
}

// ---------------------------------------------------------------- client

function hideLegacyName(text: string): string {
  return text.replace(/pfm\s*理财/gi, '投资理财').replace(/pfm\s*/gi, '').trim()
}

function normalizeInvestmentNames<T extends AccountsWithInvestments>(result: T): T {
  const overview = result.investments
  const customNames = new Set(overview?.accounts?.filter(account => account.name_overridden).map(account => account.name))
  for (const account of overview?.accounts ?? []) {
    if (!account.name_overridden) {
      account.name = hideLegacyName(account.name) || (account.kind === 'wealth' ? '理财账户' : '证券账户')
    }
    for (const holding of account.holdings ?? []) {
      holding.name = hideLegacyName(holding.name) || holding.symbol
    }
  }
  for (const item of overview?.page_items ?? []) {
    item.holding.name = hideLegacyName(item.holding.name) || item.holding.symbol
  }
  for (const item of overview?.top_holdings ?? []) {
    item.name = hideLegacyName(item.name) || item.symbol
    if (!customNames.has(item.account_name)) item.account_name = hideLegacyName(item.account_name)
  }
  for (const item of overview?.stock_positions ?? []) {
    item.name = hideLegacyName(item.name) || item.symbol
  }
  for (const item of overview?.dividend_reminders ?? []) {
    item.name = hideLegacyName(item.name) || item.symbol
  }
  for (const item of overview?.history ?? []) {
    if (!customNames.has(item.account)) item.account = hideLegacyName(item.account)
    item.note = hideLegacyName(item.note)
  }
  return result
}

export const api = {
  // Authentication and identity (unchanged V0.1 behaviour).
  login: async (username: string, password: string, captcha: CaptchaProof) => {
    const r = await post<{ csrf_token: string }>('/auth/session', { username, password, captcha })
    setCSRFToken(r.csrf_token)
    return r
  },
  me: () => get<Me>('/auth/me'),
  updateMyProfile: (body: ProfileUpdate) => patch('/auth/me/profile', body),
  changeMyPassword: (body: { current_password: string; new_password: string; proof: { challenge_id: string; code: string } }) =>
    post('/auth/me/password', body),
  logout: () => del('/auth/session'),

  captcha: () => get<{ id: string; image: string }>('/auth/captcha'),
  register: (username: string, password: string, captcha: CaptchaProof) =>
    post<{ csrf_token: string }>('/auth/register', { username, password, captcha }),
  applyInvite: (body: { username: string; password: string; code: string }) => post('/auth/join', body),
  mailChallenge: (body: { email: string; purpose: string }) => post<{ challenge_id: string }>('/auth/mail/challenge', body),
  mailReset: (body: unknown) => post('/auth/mail/reset', body),

  household: () => get<Household>('/household/current'),
  updateHousehold: (id: string, name: string) => patch<Pick<Household, 'id' | 'name'>>('/household/current', { id, name }),
  archiveHousehold: (id: string) => del(`/household/current?id=${encodeURIComponent(id)}`),
  members: () => get<{ items: Member[] }>('/household/members'),
  createMember: (name: string) => post<Member>('/household/members', { name }),
  deleteMember: (id: string) => del(`/household/members/${encodeURIComponent(id)}`),
  ensureCurrentMember: () => post<Member>('/household/members/current', {}),

  issueInvite: (body: { member_id?: string; member_name?: string; username?: string }) =>
    post<{ code: string }>('/household/invitations', body),
  bindMember: (body: { member_id: string; username: string }) =>
    post<{ status: string; member_id: string; username: string }>('/household/invitations', { ...body, bind_existing: true }),
  invitations: () => get<{ items: Invitation[] }>('/admin/invitations'),
  revokeInvitation: (id: string) => del(`/admin/invitations/${encodeURIComponent(id)}`),
  joinApplications: () => get<{ items: JoinApplication[] }>('/admin/join-applications'),
  decideApplication: (id: string, approve: boolean) =>
    post(`/admin/join-applications/${encodeURIComponent(id)}`, { approve }),
  users: () => get<{ items: ManagedUser[] }>('/admin/users'),
  updateUserProfile: (id: string, body: ProfileUpdate) => patch(`/admin/users/${encodeURIComponent(id)}/profile`, body),
  resetUserPassword: (id: string, new_password: string) => post(`/admin/users/${encodeURIComponent(id)}/password`, { new_password }),
  deleteUser: (id: string) => del(`/admin/users/${encodeURIComponent(id)}`),
  updateUserRole: (id: string, role: Role) => patch(`/admin/users/${encodeURIComponent(id)}/role`, { role }),
  disableUser: (id: string) => post(`/admin/users/${encodeURIComponent(id)}/disable`),
  auditLogs: (limit = 50) => get<{ items: AuditLog[] }>(`/admin/audit-logs${query({ limit })}`),

  // Bookkeeping module (V2).
  categories: () => get<{ items: Category[] }>('/categories'),
  createCategory: (body: { kind: string; name: string; emoji: string; color?: string; sort?: number }) => post<Category>('/categories', body),
  updateCategory: (id: string, body: { name?: string; emoji?: string; color?: string; sort?: number; active?: boolean }) =>
    patch<Category>(`/categories/${encodeURIComponent(id)}`, body),
  deleteCategory: (id: string) => del(`/categories/${encodeURIComponent(id)}`),

  accounts: () => get<{ items: Account[] }>('/accounts'),
  setManualDividendYield: (id: string, yieldBP: number | null) =>
    put<{ yield_bp: number | null }>('/investment-holdings/' + encodeURIComponent(id) + '/dividend-yield', { yield_bp: yieldBP }),
  properties: () => get<{ items: PropertySummary[]; today: string }>('/properties'),
  property: (id: string) => get<PropertyPlan>('/properties/' + encodeURIComponent(id)),
  createProperty: (body: PropertyInput) => post<PropertyRecord>('/properties', body),
  updatePropertyFunds: (id: string, body: Pick<PropertyRecord, 'revision' | 'fund_as_of' | 'funds'>) =>
    patch<PropertyPlan>('/properties/' + encodeURIComponent(id) + '/funds', body),
  propertyPrepayment: (id: string, body: PropertyPrepayment & { loan: number; revision: number; commit: boolean; account_id?: string; category_id?: string }) =>
    post<PropertyPlan>('/properties/' + encodeURIComponent(id) + '/prepayment', body),
  accountsWithDebt: () => get<AccountsWithDebt>('/accounts?include=credit_debt'),
  accountsOverview: (page?: number, order: 'asc' | 'desc' | 'dividend_desc' = 'desc', investmentQuery = '', size = 5) => get<AccountsOverview>(
    '/accounts?include=credit_debt,investments' + (page ? '&investment_page=' + page + '&investment_order=' + order + '&investment_page_size=' + size : '') +
    (investmentQuery ? '&investment_q=' + encodeURIComponent(investmentQuery) : '')).then(normalizeInvestmentNames),
  cardStatements: () => get<{ items: CardStatement[] }>('/credit-statements'),
  createStatementPlaceholder: (accountId: string, statementId: string) =>
    post<StatementPlaceholder>(`/accounts/${encodeURIComponent(accountId)}/credit-statement-placeholder`, { statement_id: statementId }),
  previewStatementDetails: (accountId: string, body: StatementDetailInput) =>
    post<StatementDetailSummary>(`/accounts/${encodeURIComponent(accountId)}/statement-detail-preview`, body),
  importStatementDetails: (accountId: string, body: StatementDetailInput) =>
    post<StatementDetailSummary>(`/accounts/${encodeURIComponent(accountId)}/statement-detail-import`, body),
  investments: (historyPage?: number, investmentQuery = '', size = 20) => get<AccountsWithInvestments>('/accounts?include=investments' +
    (historyPage ? '&investment_history_page=' + historyPage + '&investment_history_page_size=' + size : '') +
    (investmentQuery ? '&investment_q=' + encodeURIComponent(investmentQuery) : '')).then(normalizeInvestmentNames),
  allocationSettings: <T>() => get<{ settings: T | null; revision: number }>('/asset-allocation'),
  saveAllocationSettings: <T>(settings: T, revision: number) =>
    put<{ settings: T; revision: number }>('/asset-allocation', { settings, revision }),
  allocationInvestments: () => get<AccountsWithInvestments & { closed_holdings: ClosedHolding[] }>(
    '/accounts?include=investments&investment_closed=1').then(normalizeInvestmentNames),
  holdingOperations: readHoldingOperations,
  saveInvestmentAccountSettings: (id: string, name: string, dividendTargets: number[]) =>
    put<{ name: string; dividend_targets_minor: number[] }>(`/investment-accounts/${encodeURIComponent(id)}/settings`,
      { name, dividend_targets_minor: dividendTargets }),
  setHoldingTradeFee: (id: string, rate: number | null) => put<{ rate_ppm: number | null }>(
    `/investment-holdings/${encodeURIComponent(id)}/trade-fee`, { rate_ppm: rate }),
  deleteImportedInvestmentOperation: (holding: string, operation: string) => del<{ deleted: boolean }>(
    '/investment-holdings/' + encodeURIComponent(holding) + '/imported-operations/' + encodeURIComponent(operation)),
  investmentTransfer: (body: { id: string; cash_account_id: string; investment_account_id: string
    direction: 'deposit' | 'withdraw'; amount_minor: number; occurred_on: string; note: string }) =>
    post<{ id: string }>('/investment-transfers', body),
  deleteInvestmentOperation: (id: string) => del<{ deleted: boolean }>('/investment-operations/' + encodeURIComponent(id)),
  account: (id: string) => get<Account & { items?: unknown[] }>(`/accounts/${encodeURIComponent(id)}`),
  createAccount: (body: {
    kind: 'cash' | 'credit'
    name: string
    subtype?: string | null
    note?: string | null
    owner_member_id?: string | null
    statement_day?: number | null
    due_day?: number | null
  }) => post<Account>('/accounts', body),
  updateAccount: (id: string, body: {
    name?: string
    note?: string | null
    status?: string
    owner_member_id?: string | null
    statement_day?: number | null
    due_day?: number | null
  }) => patch<Account>(`/accounts/${encodeURIComponent(id)}`, body),
  deleteAccount: (id: string) => del(`/accounts/${encodeURIComponent(id)}`),
  adjustCashBalance: (id: string, body: { expected_minor: number; balance_minor: number; note?: string }, key: string) =>
    patch<{ balance_minor: number; change_minor: number }>(
      `/accounts/${encodeURIComponent(id)}`, { balance_adjustment: body }, { 'Idempotency-Key': key },
    ),
  accountJournal: (id: string, page = 1, limit = 20) =>
    get<{ items: { id: string; occurred_on: string; kind?: string; change_minor?: number; amount_minor?: number; note?: string | null; reversal_of?: string | null }[]; next_cursor: string | null; total_pages?: number }>(
      `/accounts/${encodeURIComponent(id)}/journal${query({ page, limit })}`,
    ),
  transfer: (body: { from_account_id: string; to_account_id: string; amount_minor: number; discount_minor?: number; bill_period_end_on?: string; occurred_on: string; note?: string | null }, key?: string) =>
    post('/accounts/transfers', body, key ? { 'Idempotency-Key': key } : undefined),

  transactions: (params: TransactionQuery = {}) => get<TransactionList>(`/transactions${query(params)}`),
  transaction: (id: string) => get<Transaction>(`/transactions/${encodeURIComponent(id)}`),
  chooseSyncBill: (id: string, billId: string) =>
    patch<{ id: string; state: string }>(`/transactions/${encodeURIComponent(id)}`, { pfm_bill_id: billId }),
  createTransaction: (body: TransactionInput, key: string) => post<Transaction>('/transactions', body, { 'Idempotency-Key': key }),
  correctTransaction: (id: string, body: Partial<TransactionInput>, key: string) =>
    patch<Transaction>(`/transactions/${encodeURIComponent(id)}`, body, { 'Idempotency-Key': key }),
  deleteTransaction: (id: string) => del<{ id: string; status: string }>(`/transactions/${encodeURIComponent(id)}`),

  summary: (from: string, to: string, include?: "passive_income") => get<Summary>(`/stats/summary${query({ from, to, include })}`),
  categoryStats: (from: string, to: string, kind: 'expense' | 'income') =>
    get<{ items: CategoryStat[] }>(`/stats/categories${query({ from, to, kind })}`),
  dailyStats: (month: string) => get<{ days: DailyStat[] }>(`/stats/daily${query({ month })}`),
  monthlyStats: (months = 6) => get<{ months: MonthlyStat[] }>(`/stats/monthly${query({ months })}`),

  projectBudgets: () => get<{ items: ProjectBudget[] }>('/project-budgets'),
  saveProjectBudget: (id: string, name: string, amountMinor: number) => {
    const body = { name, amount_minor: amountMinor }
    return id
      ? put<{ id: string }>(`/project-budgets/${encodeURIComponent(id)}`, body)
      : post<{ id: string }>('/project-budgets', body)
  },
  budget: (month: string) => get<Budget | null>(`/budgets/${encodeURIComponent(month)}`),
  setBudget: (month: string, amountMinor: number) => put<Budget>(`/budgets/${encodeURIComponent(month)}`, { amount_minor: amountMinor }),

  // Site mail configuration (unchanged V0.1 behaviour, used by MailSettings.vue).
  siteMail: () => get('/site/mail'),
  saveSiteMail: (body: unknown) => post('/site/mail', body),
}
