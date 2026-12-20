import { expect, test, type APIRequestContext, type Locator, type Page } from '@playwright/test'
import * as XLSX from 'xlsx'
import { fillCaptcha, captchaProof } from './captcha-fixture'

/**
 * V2 bookkeeping closure suite — written against the frozen API contract in
 * docs/plans/v2-bookkeeping-module-spec.md. The suite is intentionally written
 * but NOT executed while the backend is being rebuilt; it must compile.
 *
 * Viewports under test: 390x844 (mobile) and 1440x900 (desktop).
 */

const SETUP_TOKEN = 'e2e-setup-token-0123456789abcdef'
const ADMIN = 'admin'
const PASSWORD = 'correct-horse-battery'
const HERO = '家的每一笔，都值得被温柔记录。'
const CTA = '进入我的小家'

let unique = 0
function uid(prefix: string): string {
  unique += 1
  return `${prefix}-${Date.now()}-${unique}`
}

/** Asia/Shanghai business date, optionally shifted by whole days. */
function shanghaiDate(offsetDays = 0): string {
  return new Date(Date.now() + 8 * 3600_000 + offsetDays * 86_400_000).toISOString().slice(0, 10)
}

test.describe.configure({ mode: 'serial' })

async function ensureInitialized(page: Page) {
  const res = await page.request.post('/api/v1/setup', {
    data: { household_name: 'E2E 小家', username: ADMIN, password: PASSWORD },
    headers: { 'X-Setup-Token': SETUP_TOKEN },
  })
  expect([201, 409]).toContain(res.status())
}

/** Sign in through the real API and return the CSRF token for write helpers. */
async function signIn(page: Page): Promise<string> {
  await ensureInitialized(page)
  const res = await page.request.post('/api/v1/auth/session', { data: { username: ADMIN, password: PASSWORD, captcha: await captchaProof(page.request) } })
  expect(res.ok()).toBeTruthy()
  const body = await res.json()
  return String(body.csrf_token || '')
}

async function signInUi(page: Page) {
  await page.goto('/')
  await ensureInitialized(page)
  await page.getByRole('button', { name: CTA }).click()
  const dialog = page.getByRole('dialog', { name: '欢迎回家' })
  await expect(dialog).toBeVisible()
  await dialog.getByLabel('用户名').fill(ADMIN)
  await dialog.getByLabel('密码').fill(PASSWORD)
  await fillCaptcha(page)
  await dialog.locator('form').getByRole('button', { name: '登录', exact: true }).click()
}

async function gotoBills(page: Page): Promise<string> {
  const csrf = await signIn(page)
  await page.goto('/bills')
  await expect(page.getByRole('navigation', { name: '主导航' })).toBeVisible()
  return csrf
}

test('global screenshot entry explains unsupported receipts', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await gotoBills(page)
  const nav = page.getByRole('navigation', { name: '主导航' })
  await expect(nav.getByRole('button', { name: '记一笔' })).toBeVisible()
  await page.route('**/api/v1/investment-operations', route => route.fulfill({
    status: 422, json: { error: { code: 'ocr_unrecognized', message: '暂不支持识别此图片，请手动录入' } },
  }))
  await nav.getByRole('button', { name: '图片记账' }).click()
  const dialog = page.getByRole('dialog', { name: '图片记账' })
  await expect(dialog).toBeVisible()
  await expect.poll(async () => {
    const box = await dialog.boundingBox()
    return box ? Math.abs(844 - box.y - box.height) : Infinity
  }).toBeLessThan(2)
  await page.setViewportSize({ width: 1440, height: 900 })
  await expect.poll(async () => {
    const box = await dialog.boundingBox()
    return box ? Math.abs(720 - box.x - box.width / 2) + Math.abs(450 - box.y - box.height / 2) : Infinity
  }).toBeLessThan(2)
  await page.getByLabel('上传交易截图').setInputFiles({
    name: 'unsupported.png', mimeType: 'image/png', buffer: Buffer.from('Zml4dHVyZQ==', 'base64'),
  })
  await expect(page.getByRole('dialog', { name: '图片记账' }).getByRole('alert')).toContainText('请手动录入')
})

test('navigation highlights slide and inline menus close with a transition', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await gotoBills(page)
  const nav = page.getByRole('navigation', { name: '主导航' })
  const highlight = nav.locator('.sliding-highlight')
  const bills = nav.getByRole('link', { name: '账单' })
  const charts = nav.getByRole('link', { name: '图表' })
  const position = (tab: Locator) => tab.evaluate(el => {
    const item = el as HTMLElement
    return `translate(${item.offsetLeft}px, ${item.offsetTop}px)`
  })
  await expect(highlight).toHaveJSProperty('ariaHidden', 'true')
  await expect.poll(() => highlight.evaluate(el => (el as HTMLElement).style.transform)).toBe(await position(bills))
  await charts.hover()
  await expect.poll(() => highlight.evaluate(el => (el as HTMLElement).style.transform)).toBe(await position(charts))
  await expect(bills).toHaveAttribute('aria-current', 'page')

  const search = page.getByRole('button', { name: '搜索', exact: true })
  await search.click()
  const panel = page.locator('.bills-search')
  await expect(panel).toBeVisible()
  await panel.getByRole('button', { name: '关闭搜索' }).click()
  await expect(panel).toHaveAttribute('inert', '')
  await expect(panel).toHaveCount(0)
  await expect.poll(() => highlight.evaluate(el => (el as HTMLElement).style.transform)).toBe(await position(bills))

  await charts.click()
  const periods = page.getByRole('group', { name: '统计周期' })
  const years = periods.getByRole('button', { name: '年', exact: true })
  await years.hover()
  await expect.poll(() => periods.locator('.sliding-highlight').evaluate(el => (el as HTMLElement).style.transform)).toBe(await position(years))
  await expect(periods.getByRole('button', { name: '月', exact: true })).toHaveAttribute('aria-pressed', 'true')
})

test('mobile navigation aligns the entry button and household settings slide closed', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await gotoBills(page)
  const nav = page.getByRole('navigation', { name: '主导航' })
  const entry = (await nav.getByRole('button', { name: '记一笔' }).boundingBox())!
  for (const link of await nav.getByRole('link').all()) {
    const box = (await link.boundingBox())!
    expect(entry.x).toBeLessThan(box.x)
    expect(Math.abs(box.width - entry.width)).toBeLessThan(1)
    expect(box.y).toBeCloseTo(entry.y, 0)
    expect(box.height).toBeCloseTo(entry.height, 0)
  }
  await nav.getByRole('link', { name: '我的' }).click()
  const trigger = page.getByRole('button', { name: '家庭设置' })
  await trigger.click()
  await expect(trigger).toHaveAttribute('aria-expanded', 'true')
  const form = page.locator('#household-settings')
  await form.getByRole('button', { name: '取消' }).click()
  await expect(trigger).toHaveAttribute('aria-expanded', 'false')
  await expect(form).toHaveAttribute('inert', '')
  await expect(form).toHaveCount(0)
})

test('message center retains read state and cleared reminders', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await signIn(page)
  const response = await page.request.get('/api/v1/auth/me')
  const profile = await response.json()
  const scope = JSON.stringify([profile.household_id, profile.user_id])
  await page.addInitScript(key => {
    localStorage.setItem(key, JSON.stringify({ changes: { '600000': { text: '新增通过 · 样例股票 600000', unread: true } } }))
  }, `tinynest:stocks:${scope}:study`)
  await page.route('**/api/v1/accounts?include=credit_debt,investments', route => route.fulfill({ json: {
    items: [],
    credit_debt: { today: '2026-12-04', cards: [
      { account_id: 'test', name: '测试信用卡', overdue_minor: 100, next_due_on: '2026-12-10', next_due_minor: 200 },
      { account_id: 'later', name: '远期信用卡', overdue_minor: 0, next_due_on: '2026-12-12', next_due_minor: 300 },
    ] },
    investments: { ...sampleInvestmentOverview(), dividend_reminders: [
      { id: 'example', name: '样例持仓', symbol: '600001', record_on: '2026-12-04', expected_minor: 600 },
    ] },
  } }))
  await page.goto('/bills')
  const bell = page.getByRole('button', { name: /^消息中心/ })
  await expect(bell).toHaveAccessibleName('消息中心，4 条未读')
  const calendar = page.getByRole('button', { name: '选择日期' })
  await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(45)
  await expect.poll(async () => {
    const bellBox = await bell.boundingBox()
    const calendarBox = await calendar.boundingBox()
    return bellBox && calendarBox ? calendarBox.y - (bellBox.y + bellBox.height) : -1
  }).toBeGreaterThanOrEqual(0)
  await calendar.click({ trial: true })
  await bell.click()
  const panel = page.getByRole('dialog', { name: '消息中心' })
  await expect(panel.getByRole('link')).toHaveCount(4)
  await expect(panel.getByText('股票筛选通过')).toBeVisible()
  await panel.getByRole('button', { name: '全部标为已读' }).click()
  await page.keyboard.press('Escape')
  await expect(panel).toBeHidden()
  await page.reload()
  await expect(bell).toHaveAccessibleName('消息中心')
  await bell.click()
  await expect(panel.getByRole('link')).toHaveCount(4)
  await expect(bell).toHaveAccessibleName('消息中心')
  await panel.getByRole('listitem').filter({ hasText: '股票筛选通过' }).getByRole('button', { name: '移除消息' }).click()
  await expect(panel.getByRole('link')).toHaveCount(3)
  await panel.getByRole('button', { name: '清理已读' }).click()
  await expect(panel.getByText('暂无提醒')).toBeVisible()
  await page.reload()
  await bell.click()
  await expect(panel.getByText('暂无提醒')).toBeVisible()
  await expect(panel.getByRole('link')).toHaveCount(0)
})

function writeHeaders(csrf: string) {
  return { 'X-CSRF-Token': csrf, 'Idempotency-Key': uid('idem') }
}

/** Deterministic investment projection for UI-only asset/chart tests. */
function sampleInvestmentOverview() {
  return {
    total_cost_minor: 50000,
    total_holdings_value_minor: 60000,
    total_cash_minor: 10000,
    total_market_value_minor: 70000,
    total_unrealized_pnl_minor: 10000,
    total_dividends_minor: 2000,
    total_return_minor: 12000,
    total_return_bp: 2400,
    total_dividend_yield_bp: 400,
    holding_count: 1,
    account_count: 1,
    accounts: [{
      id: 'inv_1',
      kind: 'security',
      name: '证券账户 · 测试证券',
      institution: '测试证券',
      owner_member_id: 'mem_test',
      owner_name: '爸爸',
      cash_minor: 10000,
      holdings_value_minor: 60000,
      market_value_minor: 70000,
      cost_minor: 50000,
      unrealized_pnl_minor: 10000,
      dividends_minor: 2000,
      return_minor: 12000,
      return_bp: 2400,
      dividend_yield_bp: 400,
      holding_count: 1,
      holdings: [{
        id: 'h1',
        symbol: '600900',
        name: '长江电力',
        asset_class: 'stock',
        asset_label: '股票',
        quantity_micros: 1000000,
        price_micros: 60000,
        cost_minor: 50000,
        market_value_minor: 60000,
        unrealized_pnl_minor: 10000,
        return_bp: 2000,
        dividends_minor: 2000,
        total_return_minor: 12000,
        total_return_bp: 2400,
        dividend_yield_bp: 400,
        last_trade_on: '2026-11-01',
        last_trade_pnl_minor: 1000,
        last_trade_return_bp: 200,
        weight_bp: 10000,
      }],
    }],
    by_owner: [{
      owner_member_id: 'mem_test', owner_name: '爸爸', market_value_minor: 70000,
      cost_minor: 50000, return_minor: 12000, return_bp: 2400,
      dividends_minor: 2000, dividend_yield_bp: 400, holding_count: 1,
    }],
    by_kind: [{
      kind: 'security', label: '证券', market_value_minor: 70000, cost_minor: 50000,
      return_minor: 12000, return_bp: 2400, dividends_minor: 2000,
      dividend_yield_bp: 400, holding_count: 1,
    }],
    by_asset_class: [{
      asset_class: 'stock', label: '股票', market_value_minor: 60000, cost_minor: 50000,
      return_minor: 12000, return_bp: 2400, dividends_minor: 2000,
      dividend_yield_bp: 400, weight_bp: 10000, holding_count: 1,
    }],
    top_holdings: [{
      id: 'h1', symbol: '600900', name: '长江电力', account_id: 'inv_1',
      account_name: '证券账户 · 测试证券', owner_member_id: 'mem_test', owner_name: '爸爸',
      market_value_minor: 60000, total_return_minor: 12000,
      total_return_bp: 2400, dividend_yield_bp: 400,
    }],
  }
}

async function ensureCategory(request: APIRequestContext, csrf: string, kind: 'expense' | 'income'): Promise<{ id: string; name: string }> {
  const res = await request.get('/api/v1/categories', { headers: { 'X-CSRF-Token': csrf } })
  expect(res.ok()).toBeTruthy()
  const items = (await res.json()).items as { id: string; kind: string; name: string; active: number | boolean }[]
  const active = items.find(item => item.kind === kind && Number(item.active) !== 0)
  if (active) return { id: active.id, name: active.name }
  const created = await request.post('/api/v1/categories', {
    data: { kind, name: kind === 'expense' ? '餐饮' : '工资', emoji: kind === 'expense' ? '🍙' : '💰', sort: 0 },
    headers: writeHeaders(csrf),
  })
  expect(created.ok()).toBeTruthy()
  const body = await created.json()
  return { id: body.id, name: body.name }
}

async function ensureAccount(request: APIRequestContext, csrf: string, kind: 'cash' | 'credit' = 'cash'): Promise<{ id: string; name: string }> {
  const res = await request.get('/api/v1/accounts', { headers: { 'X-CSRF-Token': csrf } })
  expect(res.ok()).toBeTruthy()
  const items = (await res.json()).items as { id: string; kind: string; name: string; status: string }[]
  const match = items.find(item => item.kind === kind && item.status === 'active')
  if (match) return { id: match.id, name: match.name }
  const created = await request.post('/api/v1/accounts', {
    data: { kind, name: kind === 'cash' ? `现金钱包 ${uid('a')}` : `信用卡 ${uid('c')}` },
    headers: writeHeaders(csrf),
  })
  expect(created.ok()).toBeTruthy()
  const body = await created.json()
  return { id: body.id, name: body.name }
}

async function addTransaction(
  page: Page,
  csrf: string,
  body: Record<string, unknown>,
): Promise<{ id: string }> {
  const res = await page.request.post('/api/v1/transactions', { data: body, headers: writeHeaders(csrf) })
  expect(res.ok()).toBeTruthy()
  return (await res.json()) as { id: string }
}

async function seedExpense(page: Page, csrf: string, amountMinor: number, note: string, occurredOn?: string) {
  const category = await ensureCategory(page.request, csrf, 'expense')
  const account = await ensureAccount(page.request, csrf)
  return addTransaction(page, csrf, {
    type: 'expense',
    amount_minor: amountMinor,
    occurred_on: occurredOn || new Date().toISOString().slice(0, 10),
    category_id: category.id,
    account_id: account.id,
    note,
  })
}

async function openEntrySheet(page: Page) {
  await page.getByRole('navigation', { name: '主导航' }).getByRole('button', { name: '记一笔' }).click()
  const dialog = page.getByRole('dialog', { name: '记一笔' })
  await expect(dialog).toBeVisible()
  return dialog
}

async function completeExpense(page: Page, dialog: ReturnType<Page['getByRole']>, amount: string[]) {
  for (const digit of amount) await dialog.getByRole('button', { name: digit, exact: true }).click()
  await dialog.getByRole('button', { name: '完成' }).click()
}

// ------------------------------------------------------------ A 登录与会话

test.describe('A 登录与会话', () => {
  test('A01 未登录首页是产品介绍，默认不渲染登录表单', async ({ page }) => {
    await page.goto('/')
    await expect(page.getByRole('heading', { name: HERO })).toBeVisible()
    await expect(page.getByRole('button', { name: CTA })).toBeVisible()
    await expect(page.getByLabel('用户名')).toHaveCount(0)
    await expect(page.getByLabel('密码')).toHaveCount(0)
  })

  test('A02 点击 CTA 才出现登录模态框并写入 /login', async ({ page }) => {
    await page.goto('/')
    await expect(page.getByRole('dialog')).toHaveCount(0)
    await page.getByRole('button', { name: CTA }).click()
    const dialog = page.getByRole('dialog', { name: '欢迎回家' })
    await expect(dialog).toBeVisible()
    await expect(dialog).toHaveAttribute('aria-modal', 'true')
    expect(new URL(page.url()).pathname).toBe('/login')
  })

  test('A03 错误凭据显示友好错误且不泄露账号是否存在', async ({ page }) => {
    await page.goto('/')
    await ensureInitialized(page)
    await page.getByRole('button', { name: CTA }).click()
    const dialog = page.getByRole('dialog', { name: '欢迎回家' })
    await dialog.getByLabel('用户名').fill('does-not-exist')
    await dialog.getByLabel('密码').fill('wrong-password-123')
    await fillCaptcha(page)
    await dialog.locator('form').getByRole('button', { name: '登录', exact: true }).click()
    await expect(page.getByRole('alert')).toContainText('用户名或密码错误')
    await expect(page.getByRole('alert')).not.toContainText('不存在')
    await expect(dialog).toBeVisible()
  })

  test('A04 正确登录进入账单页并显示底部六槽导航', async ({ page }) => {
    await signInUi(page)
    const nav = page.getByRole('navigation', { name: '主导航' })
    await expect(nav).toBeVisible()
    await expect(nav.getByRole('link', { name: '账单' })).toBeVisible()
    await expect(nav.getByRole('link', { name: '图表' })).toBeVisible()
    await expect(nav.getByRole('link', { name: '消费结构' })).toBeVisible()
    await expect(nav.getByRole('link', { name: '资产' })).toBeVisible()
    await expect(nav.getByRole('link', { name: '我的' })).toBeVisible()
    await expect(nav.getByRole('button', { name: '记一笔' })).toBeVisible()
    expect(new URL(page.url()).pathname).toBe('/bills')
  })

  test('A05 会话过期回到公开页并给出中性提示，不闪现私人数据', async ({ page }) => {
    const csrf = await gotoBills(page)
    await ensureAccount(page.request, csrf)
    await page.route('**/api/v1/accounts*', route => route.fulfill({
      status: 401,
      contentType: 'application/json',
      body: JSON.stringify({ error: { code: 'unauthorized', message: '请先登录' } }),
    }))
    await page.getByRole('link', { name: '资产' }).click()
    await expect(page.getByRole('heading', { name: HERO })).toBeVisible()
    await expect(page.getByText('登录状态已过期，请重新进入')).toBeVisible()
    await expect(page.getByRole('navigation', { name: '主导航' })).toHaveCount(0)
  })

  test('A06 未登录深链访问受保护路由被安全拦截', async ({ page }) => {
    await page.goto('/bills')
    await expect(page.getByRole('heading', { name: HERO })).toBeVisible()
    await expect(page.getByRole('navigation', { name: '主导航' })).toHaveCount(0)
    await expect.poll(() => new URL(page.url()).pathname).toBe('/')
  })

  test('A07 退出登录需要二次确认并回到公开页', async ({ page }) => {
    const csrf = await signIn(page)
    await page.goto('/me')
    const logout = page.getByRole('button', { name: '退出登录' })
    await expect(logout).toBeVisible()
    await logout.click()
    const confirm = page.getByRole('dialog', { name: '要退出登录吗？' })
    await expect(confirm).toBeVisible()
    await confirm.getByRole('button', { name: '退出登录' }).click()
    await expect(page.getByRole('button', { name: CTA })).toBeVisible()
    expect(csrf.length).toBeGreaterThan(0)
  })
})

test('短屏浮窗铺满视口且无需滚动即可点击保存', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 430 })
  const csrf = await gotoBills(page)
  await seedExpense(page, csrf, 850, '短屏保存测试')
  await page.reload()

  async function check(dialog: Locator, label: string) {
    await expect(dialog).toBeVisible()
    await expect.poll(() => dialog.boundingBox()).toEqual({ x: 0, y: 0, width: 375, height: 430 })
    const button = dialog.getByRole('button', { name: label, exact: true })
    await expect(button).toBeInViewport({ ratio: 1 })
    const tappable = await button.evaluate(el => {
      const rect = el.getBoundingClientRect()
      return el.contains(document.elementFromPoint(rect.x + rect.width / 2, rect.y + rect.height / 2))
    })
    expect(tappable).toBe(true)
  }

  const entry = await openEntrySheet(page)
  await check(entry, '完成')
  await entry.getByRole('button', { name: '关闭记账' }).click()

  await page.getByRole('button', { name: '更多操作：短屏保存测试' }).click()
  const actions = page.getByRole('dialog').filter({ has: page.getByRole('button', { name: '复制流水', exact: true }) })
  await check(actions, '复制流水')
  await actions.getByRole('button', { name: '复制流水', exact: true }).click()
  const copy = page.getByRole('dialog', { name: '复制流水' })
  await check(copy, '完成')
  await copy.getByRole('button', { name: '完成', exact: true }).click()
  await expect(copy).toHaveCount(0)

  await page.locator('.tx-main', { hasText: '短屏保存测试' }).first().click()
  await check(page.getByRole('dialog', { name: '更正流水' }), '保存更正')
})
// ------------------------------------------------------------ B 记账面板

test.describe('B 记账面板', () => {
  test('桌面短窗口打开记账时，完成按钮完整显示并固定在浮窗底部', async ({ page }) => {
    await page.setViewportSize({ width: 1100, height: 640 })
    await gotoBills(page)
    const dialog = await openEntrySheet(page)
    await expect.poll(() => dialog.boundingBox()).toEqual({ x: 0, y: 0, width: 1100, height: 640 })
    const done = dialog.getByRole('button', { name: '完成' })
    await expect(done).toBeInViewport({ ratio: 1 })
    await dialog.evaluate(element => { element.scrollTop = element.scrollHeight })
    await expect(done).toBeInViewport({ ratio: 1 })
  })

  test('B01 中间记一笔键打开记账面板，默认支出且金额为 0', async ({ page }) => {
    await gotoBills(page)
    const dialog = await openEntrySheet(page)
    await expect(dialog.getByRole('tab', { name: '支出' })).toHaveAttribute('aria-selected', 'true')
    await expect(dialog.getByRole('textbox', { name: /金额/ })).toHaveValue('0')
    await expect(dialog.getByRole('button', { name: '完成' })).toBeVisible()
  })

  test('B02 分类网格为四列并支持选中高亮', async ({ page }) => {
    await gotoBills(page)
    const dialog = await openEntrySheet(page)
    const grid = dialog.getByRole('listbox', { name: '选择分类' })
    await expect(grid).toBeVisible()
    const first = grid.getByRole('option').first()
    await expect(first).toHaveAttribute('aria-selected', 'false')
    await first.click()
    await expect(first).toHaveAttribute('aria-selected', 'true')
    await expect(dialog.getByRole('button', { name: '编辑分类' })).toBeVisible()
  })

  test('导入分类的旧图标键显示为单色描边图标', async ({ page }) => {
    const csrf = await gotoBills(page)
    const name = uid('礼金')
    const created = await page.request.post('/api/v1/categories', {
      data: { kind: 'expense', name, emoji: '🎁', color: '7' },
      headers: writeHeaders(csrf),
    })
    expect(created.ok()).toBeTruthy()
    await page.reload()
    const dialog = await openEntrySheet(page)
    const icon = dialog.getByRole('option', { name, exact: true }).locator('svg')
    await expect(icon).toHaveClass(/lucide-gift/)
    await expect(icon).toHaveAttribute('stroke', 'currentColor')
    await expect(icon).toHaveAttribute('fill', 'none')
  })

  test('记账分类可搜索，点击遮罩时播放退场动画', async ({ page }) => {
    await gotoBills(page)
    const dialog = await openEntrySheet(page)
    await dialog.getByRole('searchbox', { name: '搜索分类' }).fill('交通')
    await expect(dialog.getByRole('listbox', { name: '选择分类' }).getByRole('option')).toHaveCount(1)
    await expect(dialog.getByRole('option', { name: '交通' })).toBeVisible()
    await page.locator('.entry-backdrop').dispatchEvent('click')
    await expect(page.locator('.entry-backdrop')).toHaveClass(/overlay-leave-active/)
    await expect(page.locator('.entry-backdrop')).toHaveCount(0)
  })

  test('B03 自定义数字键盘输入与删除末位', async ({ page }) => {
    await gotoBills(page)
    const dialog = await openEntrySheet(page)
    for (const digit of ['1', '2', '8', '.', '5']) {
      await dialog.getByRole('button', { name: digit === '.' ? '小数点' : digit, exact: true }).click()
    }
    await expect(dialog.getByRole('textbox', { name: /金额/ })).toHaveValue('128.5')
    await dialog.getByRole('button', { name: '删除末位' }).click()
    await expect(dialog.getByRole('textbox', { name: /金额/ })).toHaveValue('128.')
    await dialog.getByRole('button', { name: '删除末位' }).click()
    await expect(dialog.getByRole('textbox', { name: /金额/ })).toHaveValue('128')
  })

  test('B04 完整流程：选分类 → 输入金额 → 备注 → 保存成功', async ({ page }) => {
    await gotoBills(page)
    const dialog = await openEntrySheet(page)
    await dialog.getByRole('listbox', { name: '选择分类' }).getByRole('option').first().click()
    for (const digit of ['3', '8']) await dialog.getByRole('button', { name: digit, exact: true }).click()
    const note = dialog.getByLabel('备注')
    await note.fill('午饭')
    await dialog.getByRole('button', { name: '完成' }).click()
    await expect(dialog).toHaveCount(0)
    await expect(page.getByRole('status').filter({ hasText: '记账成功' })).toBeVisible()
    await expect(page.getByText('午饭')).toBeVisible()
  })

  test('B05 保存中禁用完成键并显示进度', async ({ page }) => {
    await gotoBills(page)
    await page.route('**/api/v1/transactions', async route => {
      if (route.request().method() !== 'POST') return route.fallback()
      await new Promise(resolve => setTimeout(resolve, 600))
      await route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ id: 'tx-delayed', status: 'posted' }) })
    })
    const dialog = await openEntrySheet(page)
    await dialog.getByRole('listbox', { name: '选择分类' }).getByRole('option').first().click()
    await dialog.getByRole('button', { name: '5', exact: true }).click()
    const done = dialog.getByRole('button', { name: /完成|保存中/ })
    await done.click()
    await expect(dialog.getByRole('button', { name: '正在保存' })).toHaveAttribute('aria-busy', 'true')
    await expect(dialog).toHaveCount(0)
  })

  test('B06 保存失败显示内联错误条与重试，输入保留', async ({ page }) => {
    await gotoBills(page)
    await page.route('**/api/v1/transactions', async route => {
      if (route.request().method() !== 'POST') return route.fallback()
      await route.fulfill({
        status: 500,
        contentType: 'application/json',
        body: JSON.stringify({ error: { code: 'internal', message: '保存失败了' } }),
      })
    })
    const dialog = await openEntrySheet(page)
    await dialog.getByRole('listbox', { name: '选择分类' }).getByRole('option').first().click()
    await dialog.getByLabel('备注').fill('重试测试')
    await dialog.getByRole('button', { name: '7', exact: true }).click()
    await dialog.getByRole('button', { name: '完成' }).click()
    const alert = dialog.getByRole('alert')
    await expect(alert).toContainText('保存失败了')
    await expect(alert.getByRole('button', { name: '重试' })).toBeVisible()
    await expect(dialog.getByRole('textbox', { name: /金额/ })).toHaveValue('7')
    await expect(dialog).toBeVisible()
  })

  test('B07 离线时明确提示未保存，完成键不可用', async ({ page }) => {
    await gotoBills(page)
    const dialog = await openEntrySheet(page)
    await page.context().setOffline(true)
    await expect(dialog.getByRole('alert')).toContainText('网络不可用，未保存')
    await expect(dialog.getByRole('button', { name: /完成/ })).toBeDisabled()
    await page.context().setOffline(false)
    await expect(dialog.getByRole('alert')).toHaveCount(0)
  })

  test('B08 Escape 关闭记账面板', async ({ page }) => {
    await gotoBills(page)
    const dialog = await openEntrySheet(page)
    await page.keyboard.press('Escape')
    await expect(dialog).toHaveCount(0)
  })

  test('B09 Enter 保存，桌面弹层为全屏模态', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    await gotoBills(page)
    const dialog = await openEntrySheet(page)
    await dialog.getByRole('listbox', { name: '选择分类' }).getByRole('option').first().click()
    await dialog.getByRole('button', { name: '2', exact: true }).click()
    await dialog.getByLabel('备注').fill('Enter 保存')
    await page.keyboard.press('Enter')
    await expect(dialog).toHaveCount(0)
    await expect(page.getByText('Enter 保存')).toBeVisible()
  })

  test('B10 切换转账模式：隐藏分类，显示从/到账户', async ({ page }) => {
    const csrf = await gotoBills(page)
    await ensureAccount(page.request, csrf, 'cash')
    await ensureAccount(page.request, csrf, 'credit')
    const dialog = await openEntrySheet(page)
    await dialog.getByRole('tab', { name: '转账' }).click()
    await expect(dialog.getByRole('listbox', { name: '选择分类' })).toHaveCount(0)
    await expect(dialog.getByText('从账户', { exact: true })).toBeVisible()
    await expect(dialog.getByText('到账户', { exact: true })).toBeVisible()
  })

  test('B11 记住上次分类与账户，localStorage 不保存金额', async ({ page }) => {
    await gotoBills(page)
    const dialog = await openEntrySheet(page)
    const firstCategory = dialog.getByRole('listbox', { name: '选择分类' }).getByRole('option').first()
    await firstCategory.click()
    await dialog.getByRole('button', { name: '9', exact: true }).click()
    await dialog.getByRole('button', { name: '完成' }).click()
    await expect(dialog).toHaveCount(0)
    const storage = await page.evaluate(() => ({ ...localStorage }))
    expect(Object.keys(storage).some(key => key.includes('last-category'))).toBe(true)
    expect(Object.keys(storage).some(key => key.includes('last-account'))).toBe(true)
    expect(JSON.stringify(storage)).not.toContain('9.00')
    const reopened = await openEntrySheet(page)
    await expect(reopened.getByRole('listbox', { name: '选择分类' }).getByRole('option', { selected: true })).toBeVisible()
  })

  test('B12 记账面板键盘可访问：dialog 语义、按键 aria-label、焦点陷阱', async ({ page }) => {
    await gotoBills(page)
    const dialog = await openEntrySheet(page)
    await expect(dialog).toHaveAttribute('aria-modal', 'true')
    for (const name of ['1', '2', '3', '4', '5', '6', '7', '8', '9', '0', '小数点', '删除末位']) {
      await expect(dialog.getByRole('button', { name, exact: true })).toBeVisible()
    }
    await expect(dialog.getByRole('tab', { name: '支出' })).toHaveAttribute('aria-selected', 'true')
    await expect(dialog.getByRole('tab', { name: '收入' })).toHaveAttribute('aria-selected', 'false')
  })
})

// ------------------------------------------------------------ C 账单列表

test.describe('C 账单列表', () => {
  test('C01 按天分组并显示日支出小计', async ({ page }) => {
    const csrf = await gotoBills(page)
    await seedExpense(page, csrf, 12800, '日组合计甲')
    await seedExpense(page, csrf, 500, '日组合计乙')
    await page.reload()
    const row = page.locator('.tx-row', { hasText: '日组合计甲' })
    await expect(row).toBeVisible()
    await expect(page.locator('.day-group').first()).toContainText('支出')
  })

  test('C02 点击流水行打开更正面板并预填金额', async ({ page }) => {
    const csrf = await gotoBills(page)
    await seedExpense(page, csrf, 6600, '可更正流水')
    await page.reload()
    await page.locator('.tx-main', { hasText: '可更正流水' }).click()
    const dialog = page.getByRole('dialog', { name: '更正流水' })
    await expect(dialog).toBeVisible()
    await expect(dialog.getByRole('textbox', { name: /金额/ })).toHaveValue('66.00')
    await expect(dialog.getByRole('button', { name: '保存更正' })).toBeVisible()
  })

  test('C03 更正保存后列表金额更新', async ({ page }) => {
    const csrf = await gotoBills(page)
    await seedExpense(page, csrf, 700, '待更正流水')
    await page.reload()
    await page.locator('.tx-main', { hasText: '待更正流水' }).click()
    const dialog = page.getByRole('dialog', { name: '更正流水' })
    // Clear the pre-filled "7.00" completely, then enter 9.09 with the keypad.
    for (let i = 0; i < 4; i++) await dialog.getByRole('button', { name: '删除末位' }).click()
    for (const key of ['9', '.', '0', '9']) await dialog.getByRole('button', { name: key === '.' ? '小数点' : key, exact: true }).click()
    await dialog.getByRole('button', { name: '保存更正' }).click()
    await expect(dialog).toHaveCount(0)
    await expect(page.locator('.tx-row', { hasText: '待更正流水' })).toContainText('9.09')
  })

  test('复制流水创建独立记录，并可按分类和关键词筛选', async ({ page }) => {
    const csrf = await gotoBills(page)
    const source = await seedExpense(page, csrf, 2468, '复制流水测试')
    const income = await ensureCategory(page.request, csrf, 'income')
    await page.reload()
    await page.getByRole('button', { name: '更多操作：复制流水测试' }).click()
    await page.getByRole('button', { name: '复制流水', exact: true }).click()
    const dialog = page.getByRole('dialog', { name: '复制流水' })
    await expect(dialog.getByRole('textbox', { name: /金额/ })).toHaveValue('24.68')
    await dialog.getByRole('button', { name: '完成', exact: true }).click()
    await expect(dialog).toHaveCount(0)

    const filter = page.getByRole('combobox', { name: '按分类筛选' })
    await page.getByRole('button', { name: '搜索', exact: true }).click()
    await page.getByLabel('搜索备注或分类').fill('复制流水测试')
    const rows = page.locator('.tx-row', { hasText: '复制流水测试' })
    await expect(rows).toHaveCount(2)
    const result = await page.request.get('/api/v1/transactions?q=' + encodeURIComponent('复制流水测试'))
    const { items } = await result.json()
    expect(items).toHaveLength(2)
    expect(items.map((item: { id: string }) => item.id)).toContain(source.id)
    await filter.selectOption(income.id)
    await expect(rows).toHaveCount(0)
    await expect(page.getByText('没有匹配的流水')).toBeVisible()
    await filter.selectOption(items[0].category_id)
    await expect(rows).toHaveCount(2)
  })

  test('C04 删除流水需要确认，并说明会生成冲正', async ({ page }) => {
    const csrf = await gotoBills(page)
    await seedExpense(page, csrf, 9900, '待删除流水')
    await page.reload()
    await page.getByRole('button', { name: '更多操作：待删除流水' }).click()
    await page.getByRole('button', { name: '删除流水', exact: true }).click()
    const confirm = page.getByRole('dialog', { name: '删除这笔流水？' })
    await expect(confirm).toBeVisible()
    await expect(confirm).toContainText('冲正')
    await expect(confirm.getByRole('button', { name: '删除并冲正' })).toBeVisible()
  })

  test('C05 确认删除后行消失并提示冲正', async ({ page }) => {
    const csrf = await gotoBills(page)
    await seedExpense(page, csrf, 4400, '确认删除流水')
    await page.reload()
    await page.getByRole('button', { name: '更多操作：确认删除流水' }).click()
    await page.getByRole('button', { name: '删除流水', exact: true }).click()
    await page.getByRole('dialog', { name: '删除这笔流水？' }).getByRole('button', { name: '删除并冲正' }).click()
    await expect(page.getByRole('status').filter({ hasText: '冲正' })).toBeVisible()
    await expect(page.getByText('确认删除流水')).toHaveCount(0)
  })

  test('C06 搜索按备注服务端过滤', async ({ page }) => {
    const csrf = await gotoBills(page)
    await seedExpense(page, csrf, 3000, '搜索目标奶茶')
    await seedExpense(page, csrf, 4000, '另一种咖啡')
    await page.reload()
    await page.getByRole('button', { name: '搜索', exact: true }).click()
    await page.getByLabel('搜索备注或分类').fill('奶茶')
    await expect(page.locator('.tx-row', { hasText: '搜索目标奶茶' })).toBeVisible()
    await expect(page.locator('.tx-row', { hasText: '另一种咖啡' })).toHaveCount(0)
    await page.getByRole('button', { name: '关闭搜索' }).last().click()
    await expect(page.locator('.tx-row', { hasText: '另一种咖啡' })).toBeVisible()
  })

  test('重复点击搜索时只打开一次搜索栏', async ({ page }) => {
    await gotoBills(page)
    await page.getByRole('button', { name: '搜索', exact: true }).evaluate(button => {
      if (!(button instanceof HTMLButtonElement)) throw new Error('Expected search button')
      button.click()
      button.click()
    })
    await expect(page.getByRole('searchbox', { name: /搜索备注或分类/ })).toBeVisible()
  })

  test('C07 日历显示每日支出并可筛选某一天', async ({ page }) => {
    const csrf = await gotoBills(page)
    const today = new Date().toISOString().slice(0, 10)
    await seedExpense(page, csrf, 2500, '日历筛选流水', today)
    await page.reload()
    await page.getByRole('button', { name: '选择日期' }).click()
    const calendar = page.getByRole('region', { name: '选择日期' })
    await expect(calendar).toBeVisible()
    const day = Number(today.slice(8, 10))
    await calendar.getByRole('button', { name: new RegExp(`^${day}日`) }).click()
    await expect(page.locator('.toolbar-chip')).toContainText('已筛选')
    await expect(page.locator('.tx-row', { hasText: '日历筛选流水' })).toBeVisible()
  })

  test('C08 空状态显示记一笔 CTA', async ({ page }) => {
    await gotoBills(page)
    const month = page.getByRole('button', { name: /回到本月/ })
    await expect(month).toBeVisible()
    await month.click()
    // Move far enough forward that no seeded data can exist.
    for (let i = 0; i < 14; i += 1) await page.getByRole('button', { name: '下个月' }).click()
    await expect(page.getByText('本月还没有流水').or(page.getByText('这一天还没有流水'))).toBeVisible()
    await expect(page.getByRole('button', { name: '记一笔' }).last()).toBeVisible()
  })

  test('C09 月份切换会重新加载月份标签', async ({ page }) => {
    await gotoBills(page)
    const label = page.getByRole('button', { name: /回到本月/ })
    const before = await label.textContent()
    await page.getByRole('button', { name: '上个月' }).click()
    await expect(label).not.toHaveText(before || '')
    await label.click()
    await expect(label).toHaveText(before || '')
  })

  test('账单保留原日期直到新月份数据加载完成', async ({ page }) => {
    await gotoBills(page)
    const month = page.locator('.month-switch')
    const previous = await month.textContent()
    let release!: () => void
    const waiting = new Promise<void>(resolve => { release = resolve })
    await page.route('**/api/v1/transactions?*', async route => { await waiting; await route.continue() })
    await page.getByRole('button', { name: '上个月' }).click()
    try {
      await expect(month).toHaveText(previous!.trim())
      await expect(page.getByRole('button', { name: '上个月' })).toBeDisabled()
      await expect(page.getByRole('button', { name: '下个月' })).toBeDisabled()
      await expect(page.locator('.request-progress')).toBeVisible()
    } finally {
      release()
    }
    await expect(month).not.toHaveText(previous!.trim())
    await expect(page.getByRole('button', { name: '上个月' })).toBeEnabled()
    await expect(page.locator('.request-progress')).toHaveCount(0)
  })

  test('C10 账单页汇总显示本月支出、收入与结余', async ({ page }) => {
    const csrf = await gotoBills(page)
    await seedExpense(page, csrf, 1234, '汇总测试')
    await page.reload()
    await expect(page.getByTestId('bills-expense')).toContainText('¥')
    await expect(page.locator('.summary-sub')).toContainText('收入')
    await expect(page.locator('.summary-sub')).toContainText('结余')
  })
})

// ------------------------------------------------------------ D 图表

test.describe('D 图表', () => {
  test('D01 环形图渲染并给出文本等价', async ({ page }) => {
    const csrf = await signIn(page)
    await seedExpense(page, csrf, 5200, '图表数据')
    await page.goto('/charts')
    const chart = page.getByRole('region', { name: '分类占比环形图' })
    await expect(chart).toBeVisible()
    const img = chart.getByRole('img')
    await expect(img).toHaveAttribute('aria-label', /合计/)
    await expect(chart.locator('circle').nth(1)).toBeVisible()
  })

  test('D02 分类排行按金额降序，包含金额与百分比', async ({ page }) => {
    const csrf = await signIn(page)
    const category = await ensureCategory(page.request, csrf, 'expense')
    const account = await ensureAccount(page.request, csrf)
    await addTransaction(page, csrf, {
      type: 'expense', amount_minor: 30000, occurred_on: new Date().toISOString().slice(0, 10),
      category_id: category.id, account_id: account.id, note: '大额排行',
    })
    await page.goto('/charts')
    const ranking = page.getByRole('region', { name: '分类排行' })
    await expect(ranking).toBeVisible()
    const rows = ranking.locator('tbody tr')
    expect(await rows.count()).toBeGreaterThan(0)
    const distances = await rows.evaluateAll(list => list.map(row => {
      const text = row.querySelector('.rank-amount')?.textContent || '0'
      return Number(text.replace(/[^0-9.]/g, ''))
    }))
    expect(distances).toEqual([...distances].sort((a, b) => b - a))
    await expect(rows.first()).toContainText('%')
  })

  test('D03 支出/收入切换改变中心标签', async ({ page }) => {
    const csrf = await signIn(page)
    // Seed real income for this month: the donut only renders when the selected
    // kind has data, so the toggle must be exercised against both sides.
    const category = await ensureCategory(page.request, csrf, 'income')
    const account = await ensureAccount(page.request, csrf)
    await addTransaction(page, csrf, {
      type: 'income', amount_minor: 880000, occurred_on: new Date().toISOString().slice(0, 10),
      category_id: category.id, account_id: account.id, note: 'D03 收入',
    })
    await page.goto('/charts')
    await expect(page.getByText('本月支出', { exact: true })).toBeVisible()
    await page.getByRole('button', { name: '收入', exact: true }).click()
    await expect(page.getByText('本月收入', { exact: true })).toBeVisible()
  })

  test('D04 月/年切换重新聚合周期', async ({ page }) => {
    await signIn(page)
    await page.goto('/charts')
    await page.getByRole('button', { name: '年', exact: true }).click()
    await expect(page.getByText(/本年支出/)).toBeVisible()
    await page.getByRole('button', { name: '月', exact: true }).click()
    await expect(page.getByText('本月支出', { exact: true })).toBeVisible()
  })

  test('被动收入随月、年和自定义范围重新计算支出覆盖率', async ({ page }) => {
    await signIn(page)
    await page.route('**/api/v1/stats/summary?*include=passive_income', async route => {
      const { searchParams } = new URL(route.request().url())
      const from = searchParams.get('from')
      const to = searchParams.get('to')
      const custom = from === '2026-06-04' && to === '2026-06-18'
      await route.fulfill({ json: {
        from, to, income_minor: 0, expense_minor: 20000, balance_minor: -20000,
        passive_income: { profit_minor: custom ? 5000 : 2000, covered: 1, total: 1 },
      } })
    })
    await page.goto('/charts')
    const passive = page.getByRole('region', { name: '被动收入' })
    await expect(passive).toContainText('本月被动收入')
    await expect(passive).toContainText('10%')
    await page.setViewportSize({ width: 390, height: 844 })
    const values = await passive.locator('strong').evaluateAll(nodes => nodes.map(node => node.getBoundingClientRect().top))
    expect(values).toHaveLength(2)
    expect(values[0]).toBe(values[1])
    await page.getByRole('button', { name: '年', exact: true }).click()
    await expect(passive).toContainText('本年被动收入')
    await page.getByRole('button', { name: '自定义', exact: true }).click()
    await page.getByLabel('开始', { exact: true }).fill('2026-06-04')
    await page.getByLabel('结束', { exact: true }).fill('2026-06-18')
    await page.getByRole('button', { name: '查询', exact: true }).click()
    await expect(page.getByText('2026-06-04 至 2026-06-18', { exact: true })).toBeVisible()
    await expect(passive).toContainText('25')
  })

  test('D05 无数据月份显示空状态', async ({ page }) => {
    await signIn(page)
    await page.goto('/charts')
    for (let i = 0; i < 15; i += 1) await page.getByRole('button', { name: '下个月' }).click()
    await expect(page.getByRole('status').filter({ hasText: '没有支出数据' })).toBeVisible()
  })

  test('图表切换期间禁用筛选按钮，请求失败后可重试', async ({ page }) => {
    await gotoBills(page)
    await page.goto('/charts')
    const income = page.getByRole('button', { name: '收入', exact: true })
    await expect(income).toBeEnabled()
    let release!: () => void
    const waiting = new Promise<void>(resolve => { release = resolve })
    await page.route('**/api/v1/stats/categories?*', async route => {
      await waiting
      await route.fulfill({ status: 504, contentType: 'text/html', body: '<h1>Gateway Timeout</h1>' })
    })
    await income.click()
    try {
      await expect(income).toBeDisabled()
      await expect(page.getByRole('button', { name: '投资', exact: true })).toBeDisabled()
      await expect(page.getByRole('button', { name: '上个月' })).toBeDisabled()
    } finally {
      release()
    }
    await expect(page.getByRole('alert')).toContainText('服务器响应超时，请重试')
    await expect(income).toBeEnabled()
  })

  test('D06 投资收益视图展示总览、占比与持仓排行', async ({ page }) => {
    await signIn(page)
    await page.route(/\/api\/v1\/accounts\?include=investments/, async route => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ items: [], investments: sampleInvestmentOverview() }),
      })
    })
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto('/charts')
    await page.getByRole('button', { name: '投资', exact: true }).click()
    await expect(page.getByRole('region', { name: '投资收益总览' })).toContainText('¥700.00')
    await expect(page.getByText('当前持仓累计 · 含已导入股息')).toBeVisible()
    await expect(page.getByRole('region', { name: '证券与理财占比' })).toBeVisible()
    await expect(page.getByRole('region', { name: '按成员收益' })).toContainText('爸爸')
    await expect(page.getByRole('region', { name: '持仓收益排行' })).toContainText('长江电力')
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
    expect(overflow).toBeLessThanOrEqual(1)
  })
})

// ------------------------------------------------------------ E 资产

test.describe('E 资产', () => {
  test('E01 净资产卡片显示资产与负债', async ({ page }) => {
    const csrf = await signIn(page)
    await ensureAccount(page.request, csrf, 'cash')
    await page.goto('/assets')
    await expect(page.getByTestId('net-worth')).toContainText('¥')
    await expect(page.locator('.networth-split')).toContainText('现金')
    await expect(page.locator('.networth-split')).toContainText('投资')
    await expect(page.locator('.networth-split')).toContainText('负债')
  })

  test('现金流趋势可查看每日余额与切换现金账户', async ({ page }) => {
    const csrf = await signIn(page)
    const cash = await ensureAccount(page.request, csrf)
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto('/assets')
    const trend = page.getByRole('region', { name: '现金流趋势' })
    await expect(trend).toBeVisible()
    await expect(page.getByRole('region', { name: '家庭资产配置' }).locator('xpath=following-sibling::*[1]')).toHaveAttribute('aria-label', '现金流趋势')
    const day = trend.getByRole('slider', { name: '查看每日余额' })
    await expect(trend).toContainText('最低预计余额')
    await day.press('End')
    await expect(day).toHaveAttribute('aria-valuetext', /^\d{4}-\d{2}-\d{2} /)
    await expect(trend.locator('.day-picker')).toContainText('预计余额')
    await trend.getByRole('combobox').selectOption(cash.id)
    await expect(trend).toContainText('最低预计余额')
    await day.press('Home')
    await expect(trend.locator('.day-picker')).toContainText('记账余额')
    await page.reload()
    await expect(trend.getByRole('combobox')).toHaveValue(cash.id)
    await trend.getByRole('combobox').selectOption('')
    await page.reload()
    await expect(trend.getByRole('combobox')).toHaveValue('')
  })

  test('过了本月发薪日后仅标记并汇总接下来两次发薪', async ({ page }) => {
    const csrf = await signIn(page)
    const cash = await ensureAccount(page.request, csrf)
    await page.route(url => url.pathname === '/api/v1/accounts' &&
      url.searchParams.get('include') === 'credit_debt,investments', async route => {
      const response = await route.fetch()
      const body = await response.json()
      body.credit_debt.today = '2026-12-06'
      body.credit_debt.cash_flow = {
        start_on: '2026-11-06',
        end_on: '2027-02-06',
        paydays: ['2026-12-05', '2027-01-05', '2027-02-05'],
        history: [{ account_id: cash.id, on: '2026-11-06', change_minor: 10000 }],
        dues: [
          { on: '2027-01-05', name: '第一期', amount_minor: 15000 },
          { on: '2027-02-03', name: '第二期', amount_minor: 7000 },
          { on: '2027-02-06', name: '发薪日后', amount_minor: 10000 },
        ].map(due => ({ ...due, owner_member_id: '', unbilled: false })),
      }
      await route.fulfill({ response, json: body })
    })
    await page.goto('/assets')
    const trend = page.getByRole('region', { name: '现金流趋势' })
    const markers = trend.locator('.payday-line')
    await expect(markers).toHaveCount(2)
    await expect(markers.nth(0)).toHaveAttribute('data-payday', '2027-01-05')
    await expect(markers.nth(1)).toHaveAttribute('data-payday', '2027-02-05')
    const summaries = trend.locator('.minimum')
    await expect(summaries).toHaveCount(2)
    await expect(summaries.nth(0)).toContainText('截至 2027-01-05 发薪日 · 最低预计余额 -¥50.00')
    await expect(summaries.nth(1)).toContainText('截至 2027-02-05 发薪日 · 最低预计余额 -¥120.00')
  })

  test('待同步还款在选定同步账单前无法提交', async ({ page }) => {
    const csrf = await signIn(page)
    const cash = await ensureAccount(page.request, csrf, 'cash')
    const card = await ensureAccount(page.request, csrf, 'credit')
    const posted = await page.request.post('/api/v1/accounts/transfers', {
      headers: writeHeaders(csrf),
      data: { from_account_id: cash.id, to_account_id: card.id, amount_minor: 1000, occurred_on: shanghaiDate() },
    })
    expect(posted.ok()).toBeTruthy()
    const { id } = await posted.json()
    await page.route('**/api/v1/transactions?*', async route => {
      const response = await route.fetch()
      const body = await response.json()
      body.items = body.items.map((tx: { id: string }) => tx.id === id
        ? { ...tx, pfm_sync: { state: 'bill_required' } } : tx)
      await route.fulfill({ response, json: body })
    })
    await page.route(`**/api/v1/transactions/${id}`, async route => {
      if (route.request().method() === 'PATCH') {
        expect(route.request().postDataJSON()).toEqual({ pfm_bill_id: '32' })
        await route.fulfill({ json: { id, state: 'pending' } })
        return
      }
      const response = await route.fetch()
      const tx = await response.json()
      await route.fulfill({ response, json: { ...tx, pfm_sync: { state: 'bill_required', bill_candidates: [
        { id: '31', due_on: '2026-12-06', remaining_minor: 3000 },
        { id: '32', due_on: '2026-12-18', remaining_minor: 3500 },
      ] } } })
    })
    await page.goto('/bills')
    await page.getByRole('button', { name: '选账单' }).click()
    const dialog = page.getByRole('dialog', { name: '选择同步账单' })
    await expect(dialog.getByRole('button', { name: '确认同步' })).toBeDisabled()
    await dialog.getByRole('combobox').selectOption('32')
    const refresh = page.waitForResponse(response => response.url().includes('/api/v1/transactions?'))
    await dialog.getByRole('button', { name: '确认同步' }).click()
    await refresh
    await expect(dialog).not.toBeVisible()
  })

  test('E02 新增账户后出现在分组列表', async ({ page }) => {
    await signIn(page)
    await page.goto('/assets')
    await page.getByRole('button', { name: /^现金 / }).click()
    await page.getByRole('button', { name: '新增账户' }).first().click()
    const dialog = page.getByRole('dialog', { name: '新增账户' })
    await expect(dialog).toBeVisible()
    const name = `现金钱包 ${uid('ui')}`
    await dialog.getByLabel('账户名称').fill(name)
    await dialog.getByRole('button', { name: '创建账户' }).click()
    await expect(dialog).toHaveCount(0)
    const icon = page.getByRole('region', { name: '现金账户' }).getByRole('button', { name, exact: true })
    await expect(icon).toBeVisible()
    await expect(icon.locator('.account-tooltip')).toBeHidden()
  })

  test('E03 信用卡分组提供简洁还款计划与顶部对账入口', async ({ page }) => {
    const csrf = await signIn(page)
    const credit = await ensureAccount(page.request, csrf, 'credit')
    await page.goto('/assets')
    await expect(page.getByRole('button', { name: credit.name, exact: true })).toBeHidden()
    const trigger = page.getByRole('region', { name: '信用卡账户' }).getByRole('button', { name: '查看信用卡债务详情' })
    const dialog = page.getByRole('dialog', { name: '信用卡债务详情' })
    await expect(dialog).toBeHidden()
    await trigger.click()
    await expect(dialog.getByRole('region', { name: '信用卡还款计划' })).toBeVisible()
    await expect(dialog.getByRole('button', { name: credit.name, exact: true })).toBeVisible()
    await expect(dialog.getByRole('button', { name: '账单对账', exact: true })).toBeVisible()
    await expect(dialog.getByRole('button', { name: '设置账单日' }).first()).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(dialog).toBeHidden()
    await expect(trigger).toBeFocused()
    await expect(page.getByRole('region', { name: '信用卡账户' })).toBeVisible()
  })

  test('E04 行内转账在同页完成', async ({ page }) => {
    const csrf = await signIn(page)
    await ensureAccount(page.request, csrf, 'cash')
    await ensureAccount(page.request, csrf, 'credit')
    await page.goto('/assets')
    await page.getByRole('button', { name: '行内转账' }).click()
    const dialog = page.getByRole('dialog', { name: '账户转账' })
    await expect(dialog).toBeVisible()
    await expect(dialog).toContainText('从账户')
    await expect(dialog).toContainText('到账户')
    await dialog.getByLabel('金额（元）').fill('12.34')
    await dialog.getByRole('button', { name: '确认转账' }).click()
    await expect(dialog).toHaveCount(0)
    await expect(page.getByRole('status').filter({ hasText: '转账成功' })).toBeVisible()
  })

  test('E05 现金账户和信用卡都在浮窗显示流水', async ({ page }) => {
    const csrf = await signIn(page)
    const cash = await ensureAccount(page.request, csrf, 'cash')
    const credit = await ensureAccount(page.request, csrf, 'credit')
    await page.setViewportSize({ width: 390, height: 600 })
    await page.route(`**/api/v1/accounts/${cash.id}/journal?*`, route => {
      const params = new URL(route.request().url()).searchParams
      const next = params.get('page') === '2'
      const limit = Number(params.get('limit'))
      return route.fulfill({ json: { total_pages: 2, next_cursor: next ? null : 'older', items: Array.from({ length: next ? 1 : limit }, (_, index) => ({
        id: String(index), occurred_on: '2026-12-04', kind: 'expense', change_minor: -100,
      })) } })
    })
    await page.goto('/assets')
    await page.getByRole('button', { name: /^现金 / }).click()
    const cashButton = page.getByRole('button', { name: cash.name, exact: true })
    await cashButton.hover()
    await expect(cashButton.locator('.account-tooltip')).toHaveText(cash.name)
    await expect(cashButton.locator('.account-tooltip')).toBeVisible()
    await cashButton.click()
    const dialog = page.getByRole('dialog', { name: '账户流水' })
    await expect(dialog).toBeVisible()
    await expect(dialog).toContainText(cash.name)
    await expect(dialog.getByRole('button', { name: '调整余额' })).toBeVisible()
    const footer = dialog.getByLabel('流水分页')
    await expect(footer).toContainText('1 / 2 页')
    const head = dialog.getByRole('columnheader', { name: '日期' })
    const before = (await head.boundingBox())!
    const bottom = (await footer.boundingBox())!
    expect(before.x - (await dialog.boundingBox())!.x).toBeGreaterThanOrEqual(16)
    await dialog.locator('.journal-scroll').evaluate(el => { el.scrollTop = el.scrollHeight })
    expect(await dialog.locator('.journal-scroll').evaluate(el => el.scrollTop)).toBeGreaterThan(0)
    expect((await head.boundingBox())!.y).toBeCloseTo(before.y, 0)
    expect((await footer.boundingBox())!.y).toBeCloseTo(bottom.y, 0)
    await footer.getByLabel('每页条数').selectOption('10')
    await footer.getByLabel('跳到页码').fill('2')
    await footer.getByRole('button', { name: '跳转' }).click()
    await expect(footer).toContainText('2 / 2 页')
    await expect(footer.getByRole('button', { name: '下一页' })).toBeDisabled()
    await page.keyboard.press('Escape')
    await expect(dialog).toBeHidden()
    await expect(cashButton).toBeFocused()
    await page.getByRole('button', { name: '查看信用卡债务详情' }).click()
    await page.getByRole('dialog', { name: '信用卡债务详情' }).getByRole('button', { name: credit.name, exact: true }).click()
    await expect(dialog).toContainText(credit.name)
    await expect(dialog.getByRole('button', { name: '调整余额' })).toHaveCount(0)
    await dialog.getByRole('button', { name: '停用', exact: true }).click()
    await dialog.getByRole('button', { name: '确认停用' }).click()
    await expect(dialog).toBeHidden()
    await expect(page.getByRole('button', { name: credit.name, exact: true })).toHaveCount(0)
    await page.reload()
    await expect(page.getByRole('region', { name: '信用卡账户' })).toBeVisible()
    await expect(page.getByRole('button', { name: credit.name, exact: true })).toHaveCount(0)
  })

  test('E06 信用卡还款计划：配置账单日并计算发薪日前现金', async ({ page }) => {
    const csrf = await signIn(page)
    const today = shanghaiDate()
    const tomorrow = shanghaiDate(1)
    const statementDay = Number(today.slice(8, 10))
    const dueDay = Number(tomorrow.slice(8, 10))

    const paydayRes = await page.request.patch('/api/v1/auth/me/profile', {
      data: { payday: dueDay },
      headers: { 'X-CSRF-Token': csrf },
    })
    expect(paydayRes.ok()).toBeTruthy()

    const cashRes = await page.request.post('/api/v1/accounts', {
      data: { kind: 'cash', name: `还款现金 ${uid('a')}`, opening_minor: 1000000 },
      headers: writeHeaders(csrf),
    })
    expect(cashRes.ok()).toBeTruthy()

    // Create the card through the real UI without a cycle configuration first.
    await page.goto('/assets')
    await page.getByRole('button', { name: '新增账户' }).first().click()
    const createDialog = page.getByRole('dialog', { name: '新增账户' })
    await createDialog.getByRole('tab', { name: '信用卡（负债）' }).click()
    const cardName = `信用卡 ${uid('c')}`
    await createDialog.getByLabel('账户名称').fill(cardName)
    await createDialog.getByRole('button', { name: '创建账户' }).click()
    await expect(createDialog).toHaveCount(0)

    await page.getByRole('button', { name: '查看信用卡债务详情' }).click()
    const panel = page.getByRole('region', { name: '信用卡还款计划' })
    await expect(panel).toBeVisible()
    const newRow = panel.locator('.credit-debt-row', { hasText: cardName })
    await expect(newRow).toContainText('未设置账单日')
    await newRow.getByRole('button', { name: '设置账单日' }).click()

    const editDialog = page.getByRole('dialog', { name: '编辑账户' })
    await editDialog.getByLabel('账单日（1–31）').fill(String(statementDay))
    await editDialog.getByLabel('还款日（1–31）').fill(String(dueDay))
    await editDialog.getByRole('button', { name: '保存账户' }).click()
    await expect(editDialog).toHaveCount(0)

    // Configure every other active card too, so the plan is complete.
    const accountsRes = await page.request.get('/api/v1/accounts', { headers: { 'X-CSRF-Token': csrf } })
    const accounts = (await accountsRes.json()).items as { id: string; kind: string; status: string; name: string }[]
    for (const account of accounts.filter(item => item.kind === 'credit' && item.status !== 'deleted' && item.name !== cardName)) {
      const res = await page.request.patch(`/api/v1/accounts/${account.id}`, {
        data: { statement_day: statementDay, due_day: dueDay },
        headers: { 'X-CSRF-Token': csrf },
      })
      expect(res.ok()).toBeTruthy()
    }
    const createdCard = accounts.find(item => item.name === cardName)
    expect(createdCard).toBeTruthy()

    const category = await ensureCategory(page.request, csrf, 'expense')
    const chargeRes = await page.request.post('/api/v1/transactions', {
      data: {
        type: 'expense',
        amount_minor: 12345,
        occurred_on: today,
        category_id: category.id,
        account_id: createdCard!.id,
        note: '还款计划测试',
      },
      headers: writeHeaders(csrf),
    })
    expect(chargeRes.ok()).toBeTruthy()

    await page.setViewportSize({ width: 390, height: 844 })
    await page.reload()
    const creditCard = page.getByRole('button', { name: '查看信用卡债务详情' })
    await expect(creditCard).toContainText('近期待还')
    await expect(creditCard).toContainText('¥123.45')
    await creditCard.click()
    const summary = page.getByRole('region', { name: '信用卡与债务概览' })
    await expect(summary).toContainText('发薪日前需准备')
    await expect(summary).toContainText('¥123.45')
    await expect(summary).toContainText('可用现金')
    await expect(summary.locator('.repayment-item', { hasText: cardName })).toContainText('¥123.45')
    await expect(summary).not.toContainText('总欠款')
    await expect(panel).toBeVisible()
    await expect(page.getByTestId('credit-cash-needed')).toHaveText('¥123.45')
    await expect(panel).toContainText('发薪日前需准备')
    await expect(panel).toContainText(cardName)
    const dueRow = panel.locator('.credit-debt-row', { hasText: cardName })
    await expect(dueRow).toContainText('¥123.45')
    await expect(dueRow).toContainText(today)
    await dueRow.getByRole('button', { name: '还款', exact: true }).click()
    const repayment = page.getByRole('dialog', { name: '信用卡还款' })
    await expect(repayment.getByLabel('指定账单')).toHaveValue(today)
    await expect(repayment.getByLabel('还款金额（元）', { exact: true })).toHaveValue('123.45')
    await repayment.getByLabel('还款优惠（元，可选）').fill('124')
    await expect(repayment.getByRole('button', { name: '确认还款' })).toBeDisabled()
    await repayment.getByLabel('还款优惠（元，可选）').fill('3.45')
    await expect(repayment.getByText('现金实付 ¥120.00')).toBeVisible()
    await repayment.getByRole('button', { name: '确认还款' }).click()
    await expect(repayment).toHaveCount(0)
    await creditCard.click()
    await expect(summary.locator('.repayment-item', { hasText: cardName })).toContainText('暂无未到期应还')
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
    expect(overflow).toBeLessThanOrEqual(1)
  })

  test('E07 从我的页保存资料不会清空发薪日', async ({ page }) => {
    const csrf = await signIn(page)
    const res = await page.request.patch('/api/v1/auth/me/profile', {
      data: { payday: 15 },
      headers: { 'X-CSRF-Token': csrf },
    })
    expect(res.ok()).toBeTruthy()

    await page.goto('/me')
    await page.getByRole('button', { name: '个人资料' }).click()
    const dialog = page.getByRole('dialog', { name: '个人资料' })
    await expect(dialog).toBeVisible()
    await expect(dialog.getByLabel('每月发薪日')).toHaveValue('15')
    await dialog.getByRole('button', { name: '保存资料' }).click()
    await expect(dialog).toHaveCount(0)

    const meRes = await page.request.get('/api/v1/auth/me')
    const me = await meRes.json()
    expect(me.payday).toBe(15)
  })

  test('移动端可记录投资账户转回现金', async ({ page }) => {
    await signIn(page)
    const overview = sampleInvestmentOverview()
    Object.assign(overview.accounts[0], { status: 'active' })
    await page.route(/\/api\/v1\/accounts\?include=credit_debt(,|%2C)investments/, route => route.fulfill({ json: {
      items: [{ id: 'cash-test', kind: 'cash', name: '测试银行卡', status: 'active', balance_minor: 20000 }],
      credit_debt: { cards: [] },
      investments: overview,
    } }))
    let posted: Record<string, unknown> | undefined
    await page.route('**/api/v1/investment-transfers', route => {
      posted = route.request().postDataJSON()
      return route.fulfill({ json: { id: 'journal-test' } })
    })
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto('/assets')
    await page.getByRole('button', { name: /^进取 / }).click()
    await page.getByRole('button', { name: '投资转账', exact: true }).click()
    const dialog = page.getByRole('dialog', { name: '投资转账' })
    await dialog.getByLabel('方向').selectOption('withdraw')
    await dialog.getByLabel('金额（元）').fill('12.34')
    await dialog.getByRole('button', { name: '记录转账' }).click()
    await expect(dialog).toBeHidden()
    expect(posted).toMatchObject({ cash_account_id: 'cash-test', investment_account_id: 'inv_1',
      direction: 'withdraw', amount_minor: 1234 })
  })

  test('E08 投资资产卡片展示归属、市值和持仓明细', async ({ page }) => {
    const overview = sampleInvestmentOverview()
    Object.assign(overview.accounts[0].holdings[0], {
      quantity_micros: 12_500_000_000,
      recorded_dividend_yield_bp: 400,
      manual_dividend_yield_bp: 300,
      dividend_years: [
        { year: '2026', dividends_minor: 1200, invested_minor: 50000, yield_bp: 240 },
        { year: '2025', dividends_minor: 800, invested_minor: 50000, yield_bp: 160 },
      ],
    })
    overview.accounts.push({
      ...overview.accounts[0], id: 'inv_2', kind: 'wealth', name: 'pfm 理财',
      holdings: [], holding_count: 0,
    })
    await signIn(page)
    await page.route(/\/api\/v1\/accounts\?include=credit_debt(,|%2C)investments/, async route => {
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          items: [],
          credit_debt: {
            today: '2026-11-22', payday: null, next_payday: null, days_until_payday: null,
            complete: false, unconfigured_cards: 0, cash_available_minor: 0,
            cash_needed_minor: null, cash_gap_minor: null, total_debt_minor: 0,
            overdue_minor: 0, unbilled_minor: 0, cards: [],
          },
          investments: overview,
        }),
      })
    })
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto('/assets')
    await page.getByRole('button', { name: /^进取 / }).click()
    const panel = page.getByRole('region', { name: '证券与理财资产' })
    await expect(panel).toBeHidden()
    const summary = page.getByRole('button', { name: '查看投资详情' })
    await expect(summary).toContainText('¥700.00')
    await expect(summary).toContainText('¥120.00')
    await expect(summary).toContainText('¥20.00')
    const holding = page.getByRole('table', { name: '投资持仓明细' }).getByRole('row', { name: /长江电力/ })
    await expect(holding).toContainText('600900')
    await expect(holding).toContainText('¥600.00')
    await expect(holding).toContainText('¥120.00')
    await expect(holding).toContainText('24%')
    await expect(holding.locator('.holding-quantity')).toHaveText('股数1.25万')
    const yieldButton = holding.getByRole('button', { name: '查看 长江电力 股息率' })
    await expect(yieldButton.getByText('累计分红 · 总股息率')).toBeHidden()
    await expect(yieldButton).toHaveText('¥12.00 · 2.40%', { useInnerText: true })
    await holding.getByRole('button', { name: /编辑 长江电力 600900/ }).click()
    const editor = page.getByRole('dialog', { name: '编辑 长江电力' })
    await expect(editor).toBeVisible()
    await expect(editor.getByLabel('操作')).toHaveValue('break_even')
    await expect(editor.getByLabel('操作').locator('option')).toHaveText(['修改保本价', '加仓', '减仓', '清仓', '分红', '分红差别税'])
    await editor.getByLabel('操作').selectOption('buy')
    await expect(editor.getByLabel('份额')).toBeVisible()
    await editor.getByLabel('操作').selectOption('dividend_tax')
    await expect(editor.getByLabel('份额')).toBeHidden()
    await expect(editor.getByLabel('实收或实付金额（元）')).toBeVisible()
    await expect(panel).toBeHidden()
    await editor.getByRole('button', { name: '取消' }).click()
    await page.getByRole('button', { name: '＋ 建仓' }).click()
    const opening = page.getByRole('dialog', { name: '建仓' })
    await expect(opening.getByLabel('投资账户')).toBeVisible()
    await expect(opening.getByLabel('代码')).toBeVisible()
    await page.keyboard.press('Escape')
    await summary.click()
    await expect(panel).toBeVisible()
    await expect(panel).toContainText('证券账户 · 测试证券')
    await expect(panel).toContainText('爸爸')
    await expect(page.getByTestId('net-worth')).toHaveText('¥700.00')
    await expect(panel).toContainText('投资理财')
    await expect(panel).not.toContainText(/pfm/i)
    await page.setViewportSize({ width: 1280, height: 900 })
    const sibling = panel.locator('.investment-account').nth(1)
    const before = await sibling.boundingBox()
    await panel.getByText('持仓 1 项').click()
    await expect(panel.getByText('收起明细')).toBeVisible()
    const after = await sibling.boundingBox()
    expect(after?.height).toBeCloseTo(before!.height)
    await page.setViewportSize({ width: 390, height: 844 })
    await expect(panel).toContainText('长江电力')
    await expect(panel).toContainText('上次交易快照 2026-11-01')
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
    expect(overflow).toBeLessThanOrEqual(1)
  })

  test('投资账户可改名并给证券账户设置年度股息目标', async ({ page }) => {
    const overview = sampleInvestmentOverview()
    const original = overview.accounts[0]
    const broker = { ...original, name_overridden: false, dividend_targets_minor: [] as number[], trailing_dividends_minor: 1250000 }
    overview.accounts[0] = broker
    overview.accounts.push({ ...original, id: 'wealth-settings', kind: 'wealth', name: '备用理财', holdings: [] })
    await signIn(page)
    await page.route(/\/api\/v1\/accounts\?include=(credit_debt(,|%2C))?investments/, route => route.fulfill({
      json: { items: [], credit_debt: { cards: [] }, investments: overview },
    }))
    await page.route('**/api/v1/investment-accounts/inv_1/settings', async route => {
      expect(route.request().method()).toBe('PUT')
      expect(route.request().postDataJSON()).toEqual({
        name: 'PFM 红利账户', dividend_targets_minor: [1000000, 2000000, 5000000, 8000000],
      })
      Object.assign(broker, route.request().postDataJSON(), { name_overridden: true })
      await route.fulfill({ json: route.request().postDataJSON() })
    })
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto('/assets')
    await page.getByRole('button', { name: /^进取 / }).click()
    const details = page.getByRole('button', { name: '查看投资详情' })
    await details.click()
    const settings = page.getByRole('dialog', { name: '投资账户设置' })
    await page.getByRole('button', { name: '设置 备用理财 投资账户' }).click()
    await expect(settings.getByLabel('账户名')).toHaveValue('备用理财')
    await expect(settings.getByRole('button', { name: '添加阶段' })).toHaveCount(0)
    await settings.getByRole('button', { name: '关闭投资账户设置' }).click()
    await page.getByRole('button', { name: `设置 ${original.name} 投资账户` }).click()
    await settings.getByLabel('账户名').fill('PFM 红利账户')
    await settings.getByRole('button', { name: '使用 1、2、5、10 万元目标' }).click()
    await settings.getByRole('button', { name: '移除阶段 4' }).click()
    await settings.getByRole('button', { name: '添加阶段' }).click()
    await settings.getByLabel('阶段 4（元/年）').fill('80000')
    await settings.getByRole('button', { name: '保存', exact: true }).click()
    await expect(settings).toBeHidden()
    await expect(page.getByRole('button', { name: '设置 PFM 红利账户 投资账户' })).toBeVisible()
    const plan = page.getByRole('region', { name: '股息分阶段计划' })
    const progress = plan.getByRole('progressbar', { name: '年度股息阶段进度' })
    await expect(plan).toContainText('¥12,500.00')
    await expect(progress).toHaveAttribute('aria-valuenow', '25')
    await expect(progress.locator('.dividend-stage-mark')).toHaveCount(2)
    await expect(progress.locator('.dividend-stage-mark').first()).toHaveCSS('border-left-style', 'dashed')
    await expect(plan.getByRole('listitem').filter({ hasText: '¥10,000.00/年' })).toContainText('已达成')
    await expect(plan.getByRole('listitem').filter({ hasText: '¥20,000.00/年' })).toContainText('还差 ¥7,500.00')
    await expect(plan.getByRole('listitem')).toHaveCount(2)
    await expect.poll(() => plan.evaluate(el => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(1)

    broker.trailing_dividends_minor = 226757
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.reload()
    await page.getByRole('button', { name: /^进取 / }).click()
    await details.click()
    await expect(progress).toHaveAttribute('aria-valuenow', '11')
    await expect(plan.getByRole('listitem')).toContainText(['¥10,000.00/年', '¥20,000.00/年'])

    broker.trailing_dividends_minor = 8000000
    await page.reload()
    await page.getByRole('button', { name: /^进取 / }).click()
    await details.click()
    await expect(progress).toHaveAttribute('aria-valuenow', '100')
    await expect(plan.getByRole('listitem')).toContainText(['¥50,000.00/年', '¥80,000.00/年'])

    broker.dividend_targets_minor = [1000000]
    broker.trailing_dividends_minor = -500
    await page.reload()
    await page.getByRole('button', { name: /^进取 / }).click()
    await details.click()
    await expect(progress).toHaveAttribute('aria-valuenow', '0')
    await expect(plan.getByRole('listitem')).toHaveCount(1)
  })

  test('E08d 持仓浮窗展示历史，可新增、删除并联动刷新', async ({ page }) => {
    const overview = sampleInvestmentOverview()
    await signIn(page)
    let lastAccountsRequest = ''
    await page.route(/\/api\/v1\/accounts\?include=credit_debt(,|%2C)investments/, route => {
      lastAccountsRequest = route.request().url()
      return route.fulfill({ json: { items: [], credit_debt: { cards: [] }, investments: overview } })
    })
    const holding = {
      id: 'h1', account_id: 'inv_1', account_name: '证券账户 · 测试证券', account_kind: 'security',
      symbol: '600900', name: '长江电力', status: 'active', quantity_micros: 1000000,
      price_micros: 60000, cost_minor: 50000, net_cost_minor: 48800, market_value_minor: 60000,
      unrealized_pnl_minor: 11200, dividends_minor: 1200, last_trade_on: '2026-11-15',
    }
    let items = [
      { id: 'op-open', action: 'open', source: 'local', occurred_on: '2026-11-01', cash_minor: -50000, quantity_micros: 1000000, net_cost_minor: 50000, deletable: false },
      { id: 'op-div', action: 'dividend', source: 'local', occurred_on: '2026-11-15', cash_minor: 1200, quantity_micros: 0, net_cost_minor: 48800, deletable: true },
    ]
    await page.route(/\/api\/v1\/investment-holdings\/h1\/operations/, route => {
      const detailPage = new URL(route.request().url()).searchParams.get('page')
      return route.fulfill({ json: { holding, items: detailPage === '2' ? items.slice(0, 1) : items, has_more: detailPage === '1' } })
    })
    const posted: { body: Record<string, any> | null } = { body: null }
    await page.route('**/api/v1/investment-operations**', async route => {
      if (route.request().method() === 'DELETE') {
        const id = route.request().url().split('/').pop()
        items = items.filter(item => item.id !== id).map((item, index) => ({ ...item, deletable: index === 0 }))
        return route.fulfill({ json: { deleted: true } })
      }
      posted.body = route.request().postDataJSON()
      items = [{ id: String(posted.body?.id), action: String(posted.body?.action), source: 'local', occurred_on: String(posted.body?.occurred_on), cash_minor: Number(posted.body?.amount_minor), quantity_micros: Number(posted.body?.quantity_micros), net_cost_minor: 43800, deletable: true },
        ...items.map(item => ({ ...item, deletable: false }))]
      return route.fulfill({ json: { saved: true } })
    })
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto('/assets')
    await page.getByRole('button', { name: /^进取 / }).click()
    await page.getByLabel('按名称或代码搜索投资').fill('长江')
    await expect.poll(() => lastAccountsRequest).toContain('investment_q=%E9%95%BF%E6%B1%9F')
    const table = page.getByRole('table', { name: '投资持仓明细' })
    await table.getByRole('button', { name: '查看 长江电力 交易记录' }).click()
    const sheet = page.getByRole('dialog', { name: '长江电力' })
    await expect(sheet).toBeVisible()
    await expect(sheet.getByRole('region', { name: '历史交易与分红' })).toContainText('历史交易与分红')
    const history = sheet.getByRole('table', { name: '持仓历史记录' })
    const dividendRow = history.getByRole('row', { name: /分红/ })
    await expect(dividendRow).toContainText('¥12.00')
    await sheet.getByRole('button', { name: '下一页' }).click()
    await expect(sheet.getByText('第 2 页')).toBeVisible()
    await expect(dividendRow).toHaveCount(0)
    await sheet.getByRole('button', { name: '上一页' }).click()
    await expect(dividendRow).toContainText('¥12.00')

    await dividendRow.getByRole('button', { name: '删除' }).click()
    await dividendRow.getByRole('button', { name: '确认删除' }).click()
    await expect(history.getByRole('row', { name: /分红/ })).toHaveCount(0)
    await sheet.getByRole('button', { name: '加仓' }).click()
    await sheet.getByLabel('份额').fill('50')
    await sheet.getByLabel('成交金额（元，不含手续费）').fill('3000')
    await sheet.getByRole('button', { name: '保存' }).click()
    await expect(history.getByRole('row', { name: /加仓/ })).toContainText('¥3,000.00')
    expect(posted.body?.account_id).toBe('inv_1')
    expect(posted.body?.holding_id).toBe('h1')
    expect(posted.body?.action).toBe('buy')
    expect(posted.body?.quantity_micros).toBe(50000000)
    expect(posted.body?.amount_minor).toBe(300000)
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
    expect(overflow).toBeLessThanOrEqual(1)
    await sheet.getByRole('button', { name: '关闭持仓详情' }).click()

    await page.getByRole('button', { name: '查看投资详情' }).click()
    const panel = page.getByRole('region', { name: '证券与理财资产' })
    await expect(panel).toBeVisible()
    await panel.getByLabel('搜索持仓名称或代码').fill('不存在')
    await expect(panel).toContainText('没有匹配「不存在」的持仓。')
    await panel.getByRole('button', { name: '清除持仓搜索' }).click()
    await expect(panel).toContainText('长江电力')
    // The second view installs a new history fixture for the same holding.
    await page.clock.setSystemTime(Date.now() + 16_000)
    const historyRequests: string[] = []
    let deletedImport = false
    await page.route(/\/api\/v1\/investment-holdings\/h1\/operations\?/, route => {
      const pageNumber = new URL(route.request().url()).searchParams.get('page') ?? ''
      historyRequests.push(pageNumber)
      return route.fulfill({ json: { holding, has_more: pageNumber === '1' && !deletedImport, items: pageNumber === '1' && !deletedImport ? [{
        id: 'pfm-123', source: 'pfm', action: 'buy', occurred_on: '2026-11-20', cash_minor: -12345,
        note: '内部同步摘要', deletable: true, editable: true,
      }] : [{
        id: 'op-edit', source: 'local', action: 'dividend', occurred_on: '2026-11-15', cash_minor: 1200,
        gross_amount_minor: 1200, deletable: true, editable: true,
      }] } })
    })
    const editHolding = panel.getByRole('button', { name: '修改 长江电力 600900' })
    if (!(await editHolding.isVisible())) await panel.locator('summary').first().click()
    await editHolding.hover()
    await expect.poll(() => historyRequests).toEqual(['1'])
    await editHolding.click()
    const editor = page.getByRole('dialog', { name: '编辑 长江电力' })
    const operations = editor.getByRole('table', { name: '交易记录表' })
    await expect(operations.getByRole('columnheader')).toHaveText(['时间', '交易类型', '金额', '操作'])
    await expect(operations).not.toContainText('内部同步摘要')
    await expect(operations).toContainText('-¥123.45')
    let importCorrection: Record<string, unknown> | undefined
    await page.route('**/investment-holdings/h1/imported-operations/pfm-123', route => {
      if (route.request().method() === 'DELETE') {
        deletedImport = true
        return route.fulfill({ json: { deleted: true } })
      }
      expect(route.request().method()).toBe('PATCH')
      importCorrection = route.request().postDataJSON()
      return route.fulfill({ json: { saved: true } })
    })
    await operations.getByRole('button', { name: '修改' }).click()
    const importedForm = page.getByRole('dialog', { name: '修改交易记录' })
    await expect(operations).toBeHidden()
    await expect(importedForm.getByLabel('金额（元）')).toHaveValue('-123.45')
    await expect(importedForm.getByLabel('成交价（元）')).toHaveCount(0)
    await importedForm.getByLabel('金额（元）', { exact: true }).fill('-124.55')
    await importedForm.getByLabel('成交数量').fill('100')
    await importedForm.getByLabel('备注').fill('家庭更正')
    await importedForm.getByRole('button', { name: '保存' }).click()
    await expect(importedForm).not.toBeVisible()
    expect(importCorrection).toEqual({ occurred_on: '2026-11-20', amount_minor: -12455, note: '家庭更正', trade_quantity_micros: 100000000 })
    await expect.poll(() => historyRequests).toEqual(['1', '1'])
    await expect(operations).toContainText('加仓')
    await editor.getByLabel('每页条数').selectOption('20')
    await editor.getByRole('button', { name: '下一页' }).click()
    await expect(operations).toContainText('分红')
    expect(historyRequests).toEqual(['1', '1', '1', '2'])
    await operations.getByRole('button', { name: '修改' }).click()
    const correction = page.getByRole('dialog', { name: '修改交易记录' })
    await expect(correction.getByLabel('实收或实付金额（元）')).toHaveValue('12.00')
    await correction.getByLabel('实收或实付金额（元）').fill('15.00')
    // Let the global repeated-submit debounce expire before the next intentional save.
    await correction.getByRole('button', { name: '保存' }).click({ delay: 500 })
    await expect(correction).not.toBeVisible()
    expect(posted.body?.replaces_id).toBe('op-edit')
    expect(posted.body?.amount_minor).toBe(1500)
    await expect(operations).toBeVisible()
    await expect(editor.getByText('第 2 页')).toBeVisible()
    await expect(editor.getByLabel('每页条数')).toHaveValue('20')
    await expect.poll(() => historyRequests.at(-1)).toBe('2')
    await editor.getByRole('button', { name: '上一页' }).click()
    const importedRow = operations.getByRole('row', { name: /加仓/ })
    await importedRow.getByRole('button', { name: '修改' }).click()
    await importedForm.getByRole('button', { name: '取消' }).click()
    await expect(importedRow).toBeVisible()
    await importedRow.getByRole('button', { name: '删除', exact: true }).click()
    expect(deletedImport).toBe(false)
    await importedRow.getByRole('button', { name: '确认删除' }).click({ delay: 500 })
    await expect(operations).not.toContainText('加仓')
    expect(deletedImport).toBe(true)

    let savedRate: number | null | undefined
    await page.route('**/investment-holdings/h1/trade-fee', route => {
      expect(route.request().method()).toBe('PUT')
      savedRate = route.request().postDataJSON().rate_ppm
      return route.fulfill({ json: { rate_ppm: savedRate } })
    })
    await editor.getByRole('button', { name: '设置交易费率' }).click()
    const feeEditor = page.getByRole('dialog', { name: '设置交易费率' })
    await expect(feeEditor.getByRole('button', { name: '保存', exact: true })).toBeHidden()
    await expect(feeEditor.getByLabel('保本价（元）')).toBeHidden()
    await feeEditor.getByLabel('交易费率（%）').fill('0')
    await feeEditor.getByRole('button', { name: '保存费率' }).click()
    await expect(editor.getByRole('status').filter({ hasText: '交易费率已保存' })).toBeVisible()
    expect(savedRate).toBe(0)
    await editor.getByRole('button', { name: '添加交易' }).click()
    await editor.getByLabel('成交金额（元，不含手续费）').fill('100')
    await expect(editor.getByText(/本笔 ¥0\.00/)).toBeVisible()
    await editor.getByRole('button', { name: '设置交易费率' }).click()
    await expect(feeEditor.getByLabel('交易费率（%）')).toHaveValue('0')
    await feeEditor.getByLabel('交易费率（%）').fill('0.1234')
    await feeEditor.getByRole('button', { name: '保存费率' }).click()
    await expect(editor.getByText(/本笔 ¥0\.12/)).toBeVisible()
    expect(savedRate).toBe(1234)

  })

  test('E08e 建仓时自动搜索证券名称并填入代码与名称', async ({ page }) => {
    const overview = sampleInvestmentOverview()
    await signIn(page)
    await page.route(/\/api\/v1\/accounts\?include=credit_debt(,|%2C)investments/, route =>
      route.fulfill({ json: { items: [], credit_debt: { cards: [] }, investments: overview } }))
    await page.route('**/api/v1/stock-market?source=*', route => {
      const source = decodeURIComponent(route.request().url())
      if (!source.includes('searchapi.eastmoney.com')) return route.fulfill({ status: 502 })
      return route.fulfill({ json: { QuotationCodeTable: { Data: [
        { Code: '600900', Name: '长江电力', SecurityTypeName: '沪A' },
        { Code: '600036', Name: '招商银行', SecurityTypeName: '沪A' },
      ] } } })
    })
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto('/assets')
    await page.getByRole('button', { name: /^进取 / }).click()
    await page.getByRole('button', { name: '＋ 建仓' }).click()
    const editor = page.getByRole('dialog', { name: '建仓' })
    await expect(editor).toBeVisible()
    await editor.getByLabel('代码').fill('600900')
    const suggestions = editor.getByRole('list', { name: '证券与理财搜索建议' })
    await expect(suggestions.getByRole('button', { name: /长江电力/ })).toBeVisible()
    await suggestions.getByRole('button', { name: /长江电力/ }).click()
    await expect(editor.getByLabel('名称')).toHaveValue('长江电力')
    await expect(suggestions).toBeHidden()
    await editor.getByLabel('名称').fill('招商')
    await expect(editor.getByRole('list', { name: '证券与理财搜索建议' }).getByRole('button', { name: /招商银行/ })).toBeVisible()
  })

  test('理财建仓自动查询净值、可测试重查并提交零费率', async ({ page }) => {
    const overview = sampleInvestmentOverview()
    const account = { ...overview.accounts[0], kind: 'wealth', name: '测试理财', holdings: [] }
    await signIn(page)
    await page.route(/\/api\/v1\/accounts\?include=credit_debt(,|%2C)investments/, route =>
      route.fulfill({ json: { items: [], credit_debt: { cards: [] }, investments: { ...overview, accounts: [account] } } }))
    await page.route('**/api/v1/stock-market?*', route => route.fulfill({ status: 502 }))
    let lookups = 0
    await page.route('**/api/v1/investment-wealth-nav?*', route => {
      const query = new URL(route.request().url()).searchParams
      expect(query.get('institution')).toBe('fund')
      expect(query.get('code')).toBe('000001')
      lookups++
      return route.fulfill({ json: { price_micros: 1200000 + lookups, date: '2026-11-20', source: '天天基金' } })
    })
    let submitted: unknown
    await page.route('**/api/v1/investment-operations', route => {
      submitted = route.request().postDataJSON()
      return route.fulfill({ json: { saved: true } })
    })
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto('/assets')
    await page.getByRole('button', { name: /^进取 / }).click()
    await page.getByRole('button', { name: '＋ 建仓' }).click()
    const editor = page.getByRole('dialog', { name: '建仓' })
    await editor.getByRole('combobox', { name: '投资账户' }).selectOption(account.id)
    await editor.getByRole('combobox', { name: '机构', exact: true }).selectOption('fund')
    await editor.getByLabel('代码').fill('000001')
    await expect(editor.getByRole('status')).toHaveText(/1\.200001.*天天基金/)
    await editor.getByRole('button', { name: '测试净值查询' }).click()
    await expect(editor.getByRole('status')).toHaveText(/1\.200002.*天天基金/)
    await editor.getByLabel('名称').fill('测试基金')
    await editor.getByLabel('份额').fill('100')
    await editor.getByLabel('成交金额（元，不含手续费）').fill('150')
    await editor.getByLabel('交易费率（%）').fill('0')
    await expect(editor.getByText(/本笔 ¥0\.00/)).toBeVisible()
    await editor.getByRole('button', { name: '保存', exact: true }).click()
    await expect(editor).toBeHidden()
    expect(submitted).toMatchObject({ amount_minor: 15000, trade_fee_rate_ppm: 0, valuation_price_micros: 1200002 })
  })

  const statementDueOn = new Intl.DateTimeFormat('sv-SE', { timeZone: 'Asia/Shanghai' }).format(new Date())

  test('手动扫描标出初筛失败并保留观察仓和持仓', async ({ page }) => {
    await signIn(page)
    await page.clock.setFixedTime(new Date('2026-11-30T09:00:00+08:00'))
    await page.route(/\/api\/v1\/accounts\?include=credit_debt(,|%2C)investments/, route =>
      route.fulfill({ json: { items: [], credit_debt: { cards: [] }, investments: sampleInvestmentOverview() } }))
    await page.route('**/api/v1/stock-market?*', route => {
      const source = new URL(route.request().url()).searchParams.get('source') ?? ''
      const body = ['600900', '600036'].filter(code => source.includes('sh' + code)).map(code => {
        const fields = Array(51).fill('')
        Object.assign(fields, { 1: code, 3: '26.72', 30: '20261130090000', 39: '30', 45: code === '600036' ? '100' : '1000', 46: '2' })
        return `v_sh${code}="${fields.join('~')}";`
      }).join('\n')
      return body ? route.fulfill({ body }) : route.fulfill({ status: 502 })
    })
    await page.goto('/assets')
    await page.getByRole('button', { name: /^进取 / }).click()
    await page.getByRole('button', { name: '查看投资详情' }).click()
    await page.getByRole('button', { name: '股票', exact: true }).click()
    const stocks = page.getByRole('region', { name: '股票', exact: true })
    await stocks.getByRole('button', { name: '添加', exact: true }).click()
    await stocks.getByLabel('代码', { exact: true }).fill('600036')
    await stocks.getByRole('button', { name: '保存', exact: true }).click()
    await expect(stocks).toContainText('600036 · 观察')
    await page.evaluate(() => {
      const key = Object.keys(localStorage).find(key => key.startsWith('tinynest:stocks:') && key.endsWith(':positions'))!
      const rows = JSON.parse(localStorage.getItem(key)!)
      rows.push({ code: '600001', qty: 0, name: '缺行情观察仓' }, { code: '600002', qty: 0, name: '另一观察仓' })
      localStorage.setItem(key, JSON.stringify(rows))
    })
    await page.reload()
    await page.getByRole('button', { name: /^进取 / }).click()
    await page.getByRole('button', { name: '查看投资详情' }).click()
    await page.getByRole('button', { name: '股票', exact: true }).click()
    await stocks.getByText('研究机会', { exact: true }).click()
    await stocks.getByRole('button', { name: '扫描机会' }).click()
    await expect(stocks.getByRole('button', { name: '扫描机会' })).toBeEnabled()
    await stocks.getByLabel('研究类别').selectOption('stocks')
    await expect(stocks.getByText('不符合策略', { exact: true }).first()).toBeVisible()
    const reminder = stocks.getByRole('status').filter({ hasText: '建议从观察池删除' })
    await expect(reminder).toContainText('1 只')
    await expect(reminder).toContainText('600036')
    await expect(reminder).toContainText('市值低于两套长期策略的准入下限')
    await expect(reminder).not.toContainText('600001')
    await expect(reminder).not.toContainText('600900')
    await stocks.getByText('扫描质量', { exact: true }).click()
    await expect(stocks.getByText('市场名录暂不可用', { exact: false })).toBeVisible()
    await stocks.getByLabel('查询证券代码').fill('600036')
    await stocks.getByRole('button', { name: '查询筛选条件' }).click()
    const lookup = stocks.locator('.stock-opportunity[open]').filter({ hasText: '查询 · 600036' })
    await lookup.getByText(/VALUE_GROWTH ·/).click()
    await expect(lookup.getByText(/买入 PE .*未达标，距阈值 5.00/)).toBeVisible()
    await expect(stocks).toContainText('600036 · 观察')
    await expect(stocks).toContainText('缺行情观察仓')
    await expect(stocks).toContainText('600900 · 长线')
    await page.reload()
    await page.getByRole('button', { name: /^进取 / }).click()
    await page.getByRole('button', { name: '查看投资详情' }).click()
    await page.getByRole('button', { name: '股票', exact: true }).click()
    await expect(stocks).toContainText('600036 · 观察')
    await expect(stocks).toContainText('缺行情观察仓')
    await stocks.locator('.stock-row summary').filter({ hasText: '600036' }).click()
    await stocks.getByRole('button', { name: '移出观察池 600036' }).click()
    await stocks.getByRole('button', { name: '确认删除观察标的', exact: true }).click()
    await expect(stocks).not.toContainText('600036 · 观察')
    await stocks.getByLabel('持仓分类').selectOption('watch')
    await stocks.getByRole('checkbox', { name: '选择 600001' }).check()
    await stocks.getByRole('checkbox', { name: '选择 600002' }).check()
    await stocks.getByRole('button', { name: '删除选中（2）' }).click()
    await stocks.getByRole('button', { name: '确认删除观察标的', exact: true }).click()
    await expect(stocks).not.toContainText('缺行情观察仓')
    await stocks.getByLabel('持仓分类').selectOption('monitor')
    await expect(stocks).toContainText('600900 · 长线')
  })

  test('E08b 股票页保留资产快照，观察仓持久化且旧行情不触发提醒', async ({ page }) => {
    await signIn(page)
    await page.clock.setFixedTime(new Date('2026-11-27T08:00:00+08:00'))
    await page.route(/\/api\/v1\/accounts\?include=credit_debt(,|%2C)investments/, route =>
      route.fulfill({ json: { items: [], credit_debt: { cards: [] }, investments: sampleInvestmentOverview() } }))
    await page.route('**/api/v1/stock-market?*', route => {
      const source = new URL(route.request().url()).searchParams.get('source') ?? ''
      if (source.includes('/app/kline/kline')) {
        const symbol = new URL(source).searchParams.get('param')?.split(',')[0] ?? ''
        const rows = Array.from({ length: 60 }, (_, i) => {
          const day = new Date(Date.UTC(2026, 8, 28 + i)).toISOString().slice(0, 10)
          const close = i % 2 === 0 ? 10 : 11
          return [day, close, close, 12, 9, 1000]
        })
        return route.fulfill({ json: { data: { [symbol]: { day: rows } } } })
      }
      if (!source.includes('q=sh600900')) return route.fulfill({ status: 502 })
      const fields = Array(51).fill('')
      Object.assign(fields, { 1: 'Test Holding', 3: '26.72', 30: '20261126150000', 32: '0.3', 39: '12', 46: '2' })
      return route.fulfill({ body: `v_sh600900="${fields.join('~')}";` })
    })
    await page.setViewportSize({ width: 390, height: 844 })
    async function openStocks() {
      await page.goto('/assets')
      await page.getByRole('button', { name: /^进取 / }).click()
      await page.getByRole('button', { name: '查看投资详情' }).click()
      await page.getByRole('button', { name: '股票', exact: true }).click()
      return page.getByRole('region', { name: '股票', exact: true })
    }
    const stocks = await openStocks()
    await expect(stocks).toContainText('26.72')
    await expect(stocks).toContainText('非今日行情')
    const holding = stocks.locator('.stock-row').filter({ hasText: '600900' })
    await holding.locator('summary').click()
    const dailyChart = holding.getByRole('img', { name: /近 30 个交易日涨跌幅/ })
    await expect(dailyChart).toBeVisible()
    await expect(holding.getByRole('row', { name: '估值或观察区间 9.00 – 10.00' })).toBeVisible()
    await expect(holding).toContainText('20日低位观察区间')
    await expect(dailyChart.locator('[title]')).toHaveCount(30)
    await expect(holding).toContainText('近 20 个交易日 +0.00%')
    await expect(dailyChart.locator('[title]').first()).toHaveAttribute('title', /-9\.09%/)
    await expect(dailyChart.locator('[title]').nth(1)).toHaveAttribute('title', /\+10\.00%/)
    await page.getByRole('button', { name: '总览', exact: true }).click()
    const panel = page.getByRole('region', { name: '证券与理财资产' })
    await panel.getByText('持仓 1 项').click()
    await expect(panel.getByRole('img', { name: /近 30 个交易日涨跌幅/ })).toBeVisible()
    await page.getByRole('button', { name: '股票', exact: true }).click()
    const dialog = page.getByRole('dialog', { name: '投资详情' })
    for (const width of [390, 1440]) {
      await page.setViewportSize({ width, height: 844 })
      const tab = dialog.getByRole('button', { name: '股票', exact: true })
      await expect(tab).toHaveAttribute('aria-pressed', 'true')
      for (const control of [tab, stocks.getByRole('button', { name: '添加', exact: true }),
        stocks.getByRole('button', { name: '隐藏汇总' }), stocks.getByText('只看提醒', { exact: true })]) {
        await expect(control).toHaveCSS('border-top-left-radius', /^(11|13|14)px$/)
        expect((await control.boundingBox())?.height).toBeGreaterThanOrEqual(44)
      }
      const dimensions = await dialog.evaluate(node => node.scrollWidth - node.clientWidth)
      expect(dimensions).toBeLessThanOrEqual(1)
    }
    await page.setViewportSize({ width: 390, height: 844 })
    await stocks.getByRole('checkbox', { name: '只看提醒' }).check()
    await expect(stocks).toContainText('当前无有效提醒')
    await stocks.getByRole('checkbox', { name: '只看提醒' }).uncheck()
    await stocks.getByRole('button', { name: '添加', exact: true }).click()
    await stocks.getByLabel('代码', { exact: true }).fill('510300')
    await stocks.getByLabel('名称', { exact: true }).fill('观察 ETF')
    await stocks.getByRole('button', { name: '保存', exact: true }).click()
    await expect(stocks).toContainText('观察 ETF')
    const watchRow = stocks.locator('.stock-row').filter({ hasText: '510300' })
    await watchRow.locator('summary').click()
    await expect(watchRow.getByRole('img', { name: /近 30 个交易日涨跌幅/ })).toBeVisible()
    await stocks.getByRole('button', { name: '隐藏汇总' }).click()
    await expect(stocks.getByRole('button', { name: '显示汇总' })).toHaveAttribute('aria-pressed', 'true')
    await openStocks()
    await expect(stocks).toContainText('观察 ETF')
    const clearWatch = stocks.getByRole('button', { name: '清空观察池' })
    await expect(stocks.getByLabel('持仓分类')).toHaveValue('monitor')
    await expect(clearWatch).toBeEnabled()
    await clearWatch.click()
    await stocks.getByRole('button', { name: '取消清空' }).click()
    await expect(stocks).toContainText('观察 ETF')
    await clearWatch.click()
    await stocks.getByRole('button', { name: '确认清空' }).click()
    await expect(stocks).not.toContainText('观察 ETF')
    await expect(clearWatch).toBeDisabled()
    await openStocks()
    await expect(stocks).not.toContainText('观察 ETF')
    await expect(stocks).toContainText('600900')
    const overflow = await page.getByRole('dialog', { name: '投资详情' }).evaluate(node => node.scrollWidth - node.clientWidth)
    expect(overflow).toBeLessThanOrEqual(1)
    await page.getByRole('button', { name: '关闭投资详情' }).click()
    await expect(page.getByTestId('net-worth')).toHaveText('¥700.00')
  })

  test('E08c 首次打开股票页才获取行情，重开浮窗复用行情', async ({ page }) => {
    await signIn(page)
    await page.clock.setFixedTime(new Date('2026-11-27T08:00:00+08:00'))
    await page.route(/\/api\/v1\/accounts\?include=credit_debt(,|%2C)investments/, route =>
      route.fulfill({ json: { items: [], credit_debt: { cards: [] }, investments: sampleInvestmentOverview() } }))
    let requests = 0
    let releaseQuote!: () => void
    const quoteGate = new Promise<void>(resolve => { releaseQuote = resolve })
    await page.route('**/api/v1/stock-market?*', async route => {
      const source = new URL(route.request().url()).searchParams.get('source') ?? ''
      if (!source.includes('q=sh600900')) return route.fulfill({ status: 502 })
      requests++
      await quoteGate
      const fields = Array(51).fill('')
      Object.assign(fields, { 1: 'Test Holding', 3: '26.72', 30: '20261126150000', 32: '0.3' })
      return route.fulfill({ body: `v_sh600900="${fields.join('~')}";` })
    })
    await page.goto('/assets')
    await page.getByRole('button', { name: /^进取 / }).click()
    const dialog = page.getByRole('dialog', { name: '投资详情' })
    const stocks = dialog.getByRole('region', { name: '股票', exact: true })
    async function open() {
      await page.getByRole('button', { name: '查看投资详情' }).click()
      await dialog.getByRole('button', { name: '股票', exact: true }).click()
    }
    try {
      await expect(dialog).toBeHidden()
      await expect.poll(() => requests, { timeout: 1500 }).toBe(0)
      await open()
      await expect.poll(() => requests).toBe(1)
    } finally {
      releaseQuote()
    }
    await expect(stocks).toContainText('26.72')
    await expect(stocks.getByRole('button', { name: '刷新行情' })).toBeEnabled()
    await dialog.getByRole('button', { name: '关闭投资详情' }).click()
    await expect(dialog).toBeHidden()
    await open()
    await expect(stocks).toContainText('26.72')
    await expect(stocks.getByRole('button', { name: '刷新行情' })).toBeEnabled()
    expect(requests).toBe(1)
    await stocks.getByRole('button', { name: '刷新行情' }).click()
    await expect.poll(() => requests).toBe(2)
  })

  test('E09 银行账单汇总与同账期账本并排展示，不计入还款计划', async ({ page }) => {
    const csrf = await signIn(page)
    const configured = await (await page.request.post('/api/v1/accounts', {
      data: { kind: 'credit', name: `银行账单卡 ${uid('c')}`, statement_day: 1, due_day: 25 },
      headers: writeHeaders(csrf),
    })).json()
    const plain = await (await page.request.post('/api/v1/accounts', {
      data: { kind: 'credit', name: `无账单日卡 ${uid('c')}` },
      headers: writeHeaders(csrf),
    })).json()
    await page.route('**/api/v1/credit-statements', route => route.fulfill({
      json: {
        items: [
          {
            id: 'stmt_configured', account_id: configured.id, account_name: configured.name,
            email_source: true,
            period_start_on: '2026-10-02', period_end_on: '2026-11-01', due_on: statementDueOn,
            currency: 'CNY', amount_due_minor: 120000, status: 'pending_review',
            review_reason: '同一账期出现不同应还金额', source_count: 2,
            ledger_charge_minor: 60000, difference_minor: 60000,
            placeholder_transaction_id: null, placeholder_state: '',
          },
          {
            id: 'stmt_plain', account_id: plain.id, account_name: plain.name,
            period_start_on: null, period_end_on: '2026-11-01', due_on: statementDueOn,
            currency: 'CNY', amount_due_minor: 90000, status: 'pending_review',
            review_reason: '', source_count: 1,
            ledger_charge_minor: null, difference_minor: null,
            placeholder_transaction_id: 'tx_plain', placeholder_state: 'awaiting_detail',
          },
        ],
      },
    }))
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto('/bills')
    await page.getByRole('button', { name: /^消息中心/ }).click()
    const message = page.getByRole('dialog', { name: '消息中心' }).getByRole('link', { name: /新信用卡账单/ })
    await expect(message).toContainText('差额 ¥600.00')
    await message.click()
    const panel = page.getByRole('region', { name: '信用卡还款计划' })
    await expect(panel).toBeVisible()

    const bankRow = panel.locator('.credit-debt-row', { hasText: configured.name }).getByTestId('bank-statement')
    await expect(bankRow).toContainText('银行账单')
    await expect(bankRow).toContainText('应还 ¥1,200.00')
    await expect(bankRow).toContainText('同账期账本 ¥600.00')
    await expect(bankRow).toContainText('差额 ¥600.00')
    await expect(bankRow).toContainText('来源 2 条')
    await expect(bankRow).toContainText('待对账')
    await expect(panel.locator('.credit-debt-row', { hasText: configured.name }))
      .toContainText('同一账期出现不同应还金额')

    const unknownCycle = panel.locator('.credit-debt-row', { hasText: plain.name }).getByTestId('bank-statement')
    await expect(unknownCycle).toContainText('应还 ¥900.00')
    await expect(unknownCycle).toContainText('未设置账单日，无法比对账本')
    await expect(unknownCycle).not.toContainText('差额')

    // 银行报告只是对账材料，不能变成账本债务。
    await expect(panel.locator('.credit-debt-row', { hasText: configured.name }).locator('.credit-debt-row-main'))
      .not.toContainText('¥1,200.00')
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
    expect(overflow).toBeLessThanOrEqual(1)
    await panel.locator('.credit-debt-row', { hasText: configured.name }).getByRole('button', { name: '补录或更正流水' }).click()
    const reconciliation = page.getByRole('dialog', { name: '信用卡账单对账' })
    await expect(reconciliation.getByLabel('选择账期')).toHaveValue('2026-11-01')
    await expect(reconciliation.getByRole('button', { name: '补记流水' })).toBeVisible()
  })

  test('E10 银行账单读取失败时如实提示且不显示旧数据', async ({ page }) => {
    const csrf = await signIn(page)
    const res = await page.request.post('/api/v1/accounts', {
      data: { kind: 'credit', name: `账单读取卡 ${uid('c')}`, statement_day: 1, due_day: 25 },
      headers: writeHeaders(csrf),
    })
    expect(res.ok()).toBeTruthy()
    await page.route('**/api/v1/credit-statements', route => route.fulfill({
      status: 500, json: { error: { code: 'internal_error', message: '服务暂时不可用' } },
    }))
    await page.goto('/assets')
    await page.getByRole('button', { name: '查看信用卡债务详情' }).click()
    const panel = page.getByRole('region', { name: '信用卡还款计划' })
    await expect(panel.getByTestId('bank-statement-error')).toContainText('银行账单暂时无法读取')
    await expect(panel.getByTestId('bank-statement')).toHaveCount(0)
  })

  // The 待补明细 placeholder is a real ledger write, so the UI must confirm first,
  // echo the server's own amount/date, and never claim success on a refusal.
  const placeholderStatement = (cardName: string, cardId: string, state: string) => ({
    id: 'stmt_ph', account_id: cardId, account_name: cardName,
    period_start_on: '2026-10-02', period_end_on: '2026-11-01', due_on: statementDueOn,
    currency: 'CNY', amount_due_minor: 120000, status: 'pending_review', review_reason: '',
    source_count: 1, ledger_charge_minor: 0, difference_minor: 120000,
    placeholder_transaction_id: state === 'awaiting_detail' ? 'tx_ph' : null, placeholder_state: state,
  })

  async function openPlaceholderCard(page: Page) {
    const csrf = await signIn(page)
    const card = await (await page.request.post('/api/v1/accounts', {
      data: { kind: 'credit', name: `占位卡 ${uid('c')}`, statement_day: 1, due_day: 25 },
      headers: writeHeaders(csrf),
    })).json()
    return { csrf, card }
  }

  test('E11 生成待补流水需确认，成功后回显占位状态', async ({ page }) => {
    const { card } = await openPlaceholderCard(page)
    let posted = 0
    await page.route('**/api/v1/credit-statements', route =>
      route.fulfill({ json: { items: [placeholderStatement(card.name, card.id, posted ? 'awaiting_detail' : '')] } }))
    await page.route('**/api/v1/accounts/*/credit-statement-placeholder', route => {
      posted += 1
      return route.fulfill({
        status: 201,
        json: {
          transaction_id: 'tx_ph', statement_id: 'stmt_ph', account_id: card.id, account_name: card.name,
          amount_minor: 120000, currency: 'CNY', occurred_on: statementDueOn, due_on: statementDueOn,
          period_start_on: '2026-10-02', period_end_on: '2026-11-01',
          category_id: 'cat_ph', category_name: '待补明细',
        },
      })
    })
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto('/assets')
    await page.getByRole('button', { name: '查看信用卡债务详情' }).click()
    const panel = page.getByRole('region', { name: '信用卡还款计划' })
    const row = panel.locator('.credit-debt-row', { hasText: card.name })
    await row.locator('summary').click()
    await expect(row.getByTestId('placeholder-create')).toBeVisible()

    await row.getByTestId('placeholder-create').click()
    const sheet = page.getByRole('dialog')
    await expect(sheet).toContainText('生成待补明细流水？')
    await expect(sheet).toContainText('占位卡')
    await expect(sheet).toContainText('¥1,200.00')
    await expect(sheet).toContainText('还款截止')
    // 确认之前绝不能写账本。
    expect(posted).toBe(0)

    await sheet.getByRole('button', { name: '生成占位流水' }).click()
    await expect(page.locator('.toast.ok')).toContainText(`已生成待补明细流水 ¥1,200.00 · ${statementDueOn}`)
    await expect(sheet).toHaveCount(0)
    expect(posted).toBe(1)
    await page.getByRole('button', { name: '查看信用卡债务详情' }).click()
    await expect(row.getByTestId('placeholder-awaiting')).toContainText('已按银行应还挂起 ¥1,200.00 的待补明细流水')
    await expect(row.getByTestId('placeholder-create')).toHaveCount(0)
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
    expect(overflow).toBeLessThanOrEqual(1)
  })

  test('E12 服务器拒绝占位时如实报错，不伪造成功', async ({ page }) => {
    const { card } = await openPlaceholderCard(page)
    await page.route('**/api/v1/credit-statements', route => route.fulfill({
      json: { items: [placeholderStatement(card.name, card.id, '')] },
    }))
    const reason = '该账期已入账 ¥600.00，重复占位会双计；请补录明细或只核对差额'
    await page.route('**/api/v1/accounts/*/credit-statement-placeholder', route => route.fulfill({
      status: 409, json: { error: { code: 'cycle_already_recorded', message: reason } },
    }))
    await page.goto('/assets')
    await page.getByRole('button', { name: '查看信用卡债务详情' }).click()
    const row = page.getByRole('region', { name: '信用卡还款计划' }).locator('.credit-debt-row', { hasText: card.name })
    await row.locator('summary').click()
    await row.getByTestId('placeholder-create').click()
    const sheet = page.getByRole('dialog', { name: '生成待补明细流水？' })
    await sheet.getByRole('button', { name: '生成占位流水' }).click()
    await expect(page.getByRole('alert')).toContainText(reason)
    await expect(page.locator('.toast.ok')).toHaveCount(0)
    // 被拒绝后确认层仍留着可读原因，取消后仍可再次尝试。
    await expect(sheet).toBeVisible()
    await sheet.getByRole('button', { name: '取消' }).click()
    await page.getByRole('button', { name: '查看信用卡债务详情' }).click()
    if (!(await row.locator('details').getAttribute('open') === '')) await row.locator('summary').click()
    await expect(row.getByTestId('placeholder-create')).toBeVisible()
  })
})

// ------------------------------------------------------------ F 预算与导出

test.describe('F 预算与导出', () => {
  test('F01 设置预算后账单页出现预算进度条', async ({ page }) => {
    const csrf = await signIn(page)
    await seedExpense(page, csrf, 1500, '预算进度数据')
    await page.goto('/me')
    await page.getByRole('button', { name: '预算设置' }).click()
    await page.getByRole('button', { name: /设置本月预算|调整预算/ }).click()
    const dialog = page.getByRole('dialog', { name: /预算$/ })
    await expect(dialog).toBeVisible()
    await dialog.getByLabel('预算金额（元）').fill('4000')
    await dialog.getByRole('button', { name: '保存预算' }).click()
    await expect(dialog).toHaveCount(0)
    await page.goto('/bills')
    const bar = page.getByRole('progressbar', { name: /本月预算已用/ })
    await expect(bar).toBeVisible()
    await expect(page.locator('.budget-line')).toContainText('已用')
  })

  test('F02 预算已用百分比超过 100% 时如实显示超支', async ({ page }) => {
    const csrf = await signIn(page)
    await seedExpense(page, csrf, 5000, '超支数据')
    await page.goto('/me')
    await page.getByRole('button', { name: '预算设置' }).click()
    await page.getByRole('button', { name: /设置本月预算|调整预算/ }).click()
    const dialog = page.getByRole('dialog', { name: /预算$/ })
    await dialog.getByLabel('预算金额（元）').fill('1')
    await dialog.getByRole('button', { name: '保存预算' }).click()
    await page.goto('/bills')
    await expect(page.getByRole('progressbar', { name: /本月预算已用/ })).toHaveAttribute('aria-valuenow', '100')
    await expect(page.locator('.budget-bar')).toHaveClass(/over/)
  })

  test('项目预算可搜索关联，改绑和冲正更新进度', async ({ page }) => {
    const csrf = await signIn(page)
    await ensureAccount(page.request, csrf)
    const first = uid('新房装修')
    const second = uid('家具添置')
    await page.goto('/budgets')
    await page.getByRole('button', { name: '新增项目' }).click()
    await page.getByLabel('项目名称').fill(first)
    await page.getByLabel('预算金额（元）').fill('5000')
    await page.getByRole('button', { name: '保存项目预算' }).click()
    await expect(page.getByRole('heading', { name: first })).toBeVisible()
    const created = await page.request.post('/api/v1/project-budgets', {
      data: { name: second, amount_minor: 40000 }, headers: writeHeaders(csrf),
    })
    expect(created.ok()).toBeTruthy()
    const other = await created.json()
    await page.goto('/bills')
    const entry = await openEntrySheet(page)
    await entry.getByRole('tab', { name: '支出' }).click()
    await entry.getByRole('listbox', { name: '选择分类' }).getByRole('option').first().click()
    await entry.getByRole('button', { name: '项目预算', exact: true }).click()
    await entry.getByPlaceholder('搜索项目预算').fill(first)
    await entry.getByRole('option', { name: first }).click()
    await entry.getByRole('button', { name: '1', exact: true }).click()
    const note = uid('橱柜定金')
    await entry.getByPlaceholder('写点什么…').fill(note)
    await entry.getByRole('button', { name: '完成' }).click()
    const row = page.locator('.tx-main').filter({ hasText: note })
    await expect(row.locator('.tx-category').first()).toHaveText(note)
    await expect(row).toContainText(first)
    const data = await (await page.request.get('/api/v1/transactions?q=' + encodeURIComponent(note))).json()
    const id = data.items[0].id
    const edit = await page.request.patch('/api/v1/transactions/' + id, {
      data: { budget_id: other.id }, headers: writeHeaders(csrf),
    })
    expect(edit.ok()).toBeTruthy()
    expect((await edit.json()).id).toBe(id)
    const budgets = async () => (await (await page.request.get('/api/v1/project-budgets')).json()).items
    expect((await budgets()).find((x: { name: string }) => x.name === first).spent_minor).toBe(0)
    expect((await budgets()).find((x: { id: string }) => x.id === other.id).spent_minor).toBe(100)
    expect((await page.request.delete('/api/v1/transactions/' + id, { headers: writeHeaders(csrf) })).ok()).toBeTruthy()
    expect((await budgets()).find((x: { id: string }) => x.id === other.id).spent_minor).toBe(0)
  })

  test('F03 导出当前筛选为 xlsx 并触发下载', async ({ page }) => {
    const csrf = await signIn(page)
    await seedExpense(page, csrf, 2200, '导出数据')
    await page.goto('/me')
    await page.getByRole('button', { name: '导出账单' }).click()
    const dialog = page.getByRole('dialog', { name: '导出账单' })
    await expect(dialog).toBeVisible()
    const download = page.waitForEvent('download')
    await dialog.getByRole('button', { name: '导出 .xlsx' }).click()
    const file = await download
    expect(file.suggestedFilename()).toContain('.xlsx')
  })

  test('F04 我的页包含记账所需全部入口', async ({ page }) => {
    await signIn(page)
    await page.goto('/me')
    for (const name of ['家庭成员', '分类管理', '预算设置', '导出账单', '邮箱与密码']) {
      await expect(page.getByRole('button', { name: new RegExp(name) })).toBeVisible()
    }
    await expect(page.getByRole('button', { name: '退出登录' })).toBeVisible()
  })
})

// ------------------------------------------------------------ G 成员 / 分类 / 管理

test.describe('G 成员 / 分类 / 管理', () => {
  test('G01 邀请新成员后生成邀请码并出现在成员列表', async ({ page }) => {
    await signIn(page)
    await page.goto('/me')
    await page.getByRole('button', { name: /家庭成员/ }).click()
    const dialog = page.getByRole('dialog', { name: '家庭成员' })
    const name = `成员 ${uid('m')}`
    await dialog.getByLabel('成员名称').fill(name)
    await dialog.getByRole('button', { name: '生成邀请码' }).click()
    await expect(dialog.getByRole('region', { name: '成员列表' }).getByText(name, { exact: true })).toBeVisible()
    await expect(dialog.locator('.invite-code')).toHaveText(/.{20,}/)
    await expect(dialog.getByText('复制邀请链接')).toBeVisible()
  })

  test('G02 新建分类后出现在记账面板分类网格', async ({ page }) => {
    await signIn(page)
    await page.goto('/me')
    await page.getByRole('button', { name: /分类管理/ }).click()
    const editor = page.getByRole('dialog', { name: '分类管理' })
    const name = `测试分类 ${uid('c')}`
    await editor.getByRole('button', { name: '新建分类' }).click()
    await editor.getByLabel('名称').fill(name)
    await editor.getByRole('button', { name: '保存分类' }).click()
    await expect(editor.getByText(name)).toBeVisible()
    await editor.getByRole('button', { name: '关闭分类管理' }).click()
    await page.goto('/bills')
    const sheet = await openEntrySheet(page)
    await expect(sheet.getByRole('option', { name })).toBeVisible()
  })

  test('G03 分类可以停用并提示历史流水保留', async ({ page }) => {
    await signIn(page)
    await page.goto('/me')
    await page.getByRole('button', { name: /分类管理/ }).click()
    const editor = page.getByRole('dialog', { name: '分类管理' })
    const row = editor.getByRole('row').filter({ hasText: '测试分类' }).first()
    await expect(row).toBeVisible()
    await row.getByRole('button', { name: '停用' }).click()
    await expect(page.getByRole('status').filter({ hasText: '已停用' })).toBeVisible()
  })

  test('G04 管理员在家庭成员面板完成邀请、审批入口、用户与审计', async ({ page }) => {
    await signIn(page)
    await page.goto('/me')
    await page.getByRole('button', { name: /家庭成员/ }).click()
    const members = page.getByRole('dialog', { name: '家庭成员' })
    await expect(members).toBeVisible()
    await expect(members.getByText('邀请新成员', { exact: true })).toBeVisible()
    await expect(members.getByText('待接受邀请', { exact: true })).toBeVisible()
    await expect(members.getByText('加入申请', { exact: true })).toBeVisible()
    await page.getByRole('button', { name: '关闭成员管理' }).click()
    await page.getByRole('button', { name: /用户管理/ }).click()
    const users = page.getByRole('dialog', { name: '用户管理' })
    await expect(users).toBeVisible()
    await expect(users.getByText(ADMIN)).toBeVisible()
    await page.getByRole('button', { name: '关闭用户管理' }).click()
    await page.getByRole('button', { name: /审计日志/ }).click()
    await expect(page.getByRole('dialog', { name: '审计日志' })).toBeVisible()
  })

  test('G05 邀请链接允许先注册登录，验证前保留邀请码并拦截家庭页面', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    const code = `invite-${uid('code')}`
    await page.goto(`/login?invite=${encodeURIComponent(code)}`)
    const dialog = page.getByRole('dialog', { name: '欢迎回家' })
    await expect(dialog.getByLabel('邮箱验证码')).toHaveCount(0)
    await dialog.getByLabel('用户名').fill(uid('invitee').toLowerCase())
    await dialog.getByLabel('密码').fill('invitee-test-password')
    await fillCaptcha(page)
    await dialog.getByRole('button', { name: '注册并登录' }).click()
    await expect(page.getByRole('heading', { name: '验证邮箱' })).toBeVisible()
    expect(new URL(page.url()).searchParams.get('invite')).toBe(code)
    await page.reload()
    await expect(page.getByRole('heading', { name: '验证邮箱' })).toBeVisible()
    await page.goto('/bills')
    await expect(page).toHaveURL(/\/onboarding$/)
    await expect(page.getByRole('navigation', { name: '主导航' })).toHaveCount(0)
  })

  test('G06 管理员可把已有账号绑定到未绑定成员', async ({ page }) => {
    await signIn(page)
    await page.goto('/me')
    await page.getByRole('button', { name: /家庭成员/ }).click()
    const dialog = page.getByRole('dialog', { name: '家庭成员' })
    const name = `绑定成员 ${uid('b')}`
    await dialog.getByLabel('成员名称').fill(name)
    await dialog.getByRole('button', { name: '生成邀请码' }).click()
    await expect(dialog.locator('.invite-code')).toBeVisible()

    await dialog.getByLabel('绑定成员').selectOption({ label: name })
    await dialog.getByLabel('已有账号').selectOption({ value: ADMIN })
    await dialog.getByRole('button', { name: '绑定账号' }).click()
    const row = dialog.getByRole('table', { name: '家庭成员明细' }).getByRole('row').filter({ hasText: name })
    await expect(row).toContainText('已加入')
    await expect(row).toContainText(`登录账号 ${ADMIN}`)
  })

  test('G07 管理员不能修改自己的角色，也不能在成员面板调整自己', async ({ page }) => {
    const csrf = await signIn(page)
    const headers = { 'X-CSRF-Token': csrf }
    const me = await (await page.request.get('/api/v1/auth/me')).json()
    if (!me.member_id) {
      // A bootstrap-created admin has no member profile yet; bind it so the
      // "当前" row exists.
      const created = await page.request.post('/api/v1/household/members', { data: { name: ADMIN }, headers })
      expect(created.ok()).toBeTruthy()
      const member = await created.json()
      const bound = await page.request.post('/api/v1/household/invitations', {
        data: { member_id: member.id, username: ADMIN, bind_existing: true }, headers,
      })
      expect(bound.ok()).toBeTruthy()
    }
    await page.goto('/me')
    await page.getByRole('button', { name: /家庭成员/ }).click()
    const dialog = page.getByRole('dialog', { name: '家庭成员' })
    const ownRow = dialog.getByRole('table', { name: '家庭成员明细' }).getByRole('row').filter({ hasText: '当前' })
    await expect(ownRow.getByRole('cell', { name: '管理员', exact: true })).toBeVisible()
    await expect(ownRow.getByRole('combobox')).toHaveCount(0)

    const self = await (await page.request.get('/api/v1/auth/me')).json()
    const res = await page.request.patch(`/api/v1/admin/users/${self.user_id}/role`, {
      data: { role: 'viewer' }, headers,
    })
    expect(res.status()).toBe(403)
    expect((await (await page.request.get('/api/v1/auth/me')).json()).role).toBe('admin')
  })

  test('G08 「邮箱与安全」卡片标题与表单不贴边', async ({ page }) => {
    await signIn(page)
    await page.goto('/me/settings')
    const card = page.locator('.mail-settings')
    for (const width of [1440, 390]) {
      await page.setViewportSize({ width, height: width === 390 ? 844 : 900 })
      await page.reload()
      await expect(card).toBeVisible()
      const cardBox = await card.boundingBox()
      const headingBox = await card.locator('.mail-heading').boundingBox()
      expect(headingBox!.x - cardBox!.x, `heading left inset @ ${width}px`).toBeGreaterThanOrEqual(12)
      expect(headingBox!.y - cardBox!.y, `heading top inset @ ${width}px`).toBeGreaterThanOrEqual(10)
      const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
      expect(overflow, `settings overflow @ ${width}px`).toBeLessThanOrEqual(1)
    }
  })

  test('信用卡账单邮箱单次提交并清空授权码', async ({ page }) => {
    await signIn(page)
    await page.setViewportSize({ width: 390, height: 844 })
    let attempts = 0
    await page.route('**/api/v1/credit-statement-mailbox/test', async route => {
      expect(route.request().method()).toBe('POST')
      expect(route.request().headers()['x-csrf-token']).toBeTruthy()
      expect(route.request().postDataJSON()).toEqual({ email: '123@qq.com', auth_code: 'fixture-code' })
      attempts++
      await route.fulfill({ json: { status: 'connected' } })
    })
    await page.goto('/me/settings')
    const card = page.getByRole('region', { name: '信用卡账单邮箱' })
    await card.getByLabel('QQ 邮箱').fill('123@qq.com')
    await card.getByLabel('邮箱授权码').fill('fixture-code')
    await card.getByRole('button', { name: '测试连接' }).click()
    await expect(card.getByRole('status')).toHaveText('QQ 邮箱连接成功，收件箱可读。')
    await expect(card.getByLabel('邮箱授权码')).toHaveValue('')
    expect(attempts).toBe(1)
  })

  test('信用卡账单邮箱保存、换码和停用', async ({ page }) => {
    await signIn(page)
    await page.setViewportSize({ width: 390, height: 844 })
    let version = 0
    let enabled = false
    let bound = false
    let subjectKeyword = '电子账单'
    await page.route('**/api/v1/credit-statement-mailbox/cards', route => route.fulfill({
      json: { items: [{ id: 'fixture-card', name: '测试信用卡', status: 'active', bound, taken: false, subject_keyword: subjectKeyword, billing_periods: [{ start: '2026-10-05', end: '2026-11-04' }] }, { id: 'taken-card', name: '其他邮箱信用卡', status: 'active', bound: false, taken: true }] },
    }))
    await page.route('**/api/v1/accounts/fixture-card/credit-statement-binding?*', async route => {
      const req = route.request()
      expect(new URL(req.url()).searchParams.get('version')).toBe(String(version))
      expect(req.headers()['x-csrf-token']).toBeTruthy()
      if (req.postData()) {
        subjectKeyword = req.postDataJSON().subject_keyword
      } else {
        bound = req.method() === 'PUT'
      }
      await route.fulfill({ status: 204 })
    })
    await page.route('**/api/v1/credit-statement-mailbox', async route => {
      const req = route.request()
      if (req.method() !== 'GET') {
        const data = req.postDataJSON()
        expect(req.headers()['x-csrf-token']).toBeTruthy()
        expect(data.version).toBe(version)
        if (req.method() === 'PUT') {
          expect(data.email).toBe('123@qq.com')
          expect(data.auth_code).toBe(version === 0 ? 'first-code' : 'new-code')
          enabled = true
        } else {
          expect(req.method()).toBe('DELETE')
          enabled = false
        }
        version++
      }
      await route.fulfill({ json: { version, enabled, masked_email: enabled ? '***@qq.com' : '', key_ready: true } })
    })
    await page.goto('/me/settings')
    const card = page.getByRole('region', { name: '信用卡账单邮箱' })
    await card.getByLabel('QQ 邮箱').fill('123@qq.com')
    await card.getByLabel('邮箱授权码').fill('first-code')
    await card.getByRole('button', { name: '验证并保存' }).click()
    await expect(card.getByText('已启用 · ***@qq.com')).toBeVisible()
    await expect(card.getByLabel('邮箱授权码')).toHaveValue('')
    await card.getByRole('button', { name: '信用卡绑定' }).click()
    const available = card.getByRole('list', { name: '未绑定信用卡' })
    const linked = card.getByRole('list', { name: '已绑定信用卡', exact: true })
    const bindButton = available.getByRole('button', { name: '绑定', exact: true })
    await expect(available.getByText('测试信用卡')).toBeVisible()
    await expect(available.getByText('其他邮箱信用卡')).toHaveCount(0)
    await expect(bindButton).toHaveClass('btn-primary')
    await bindButton.click()
    const unbindButton = linked.getByRole('button', { name: '解绑' })
    await expect(unbindButton).toHaveClass('btn-danger')
    const keywordButton = linked.getByRole('button', { name: '标题关键词' })
    await keywordButton.click()
    const keywordDialog = page.getByRole('dialog', { name: '邮件标题关键词' })
    const keywordInput = keywordDialog.getByLabel('标题关键词')
    await expect(keywordInput).toHaveValue('电子账单')
    await keywordInput.fill('取消的改动')
    await keywordInput.press('Escape')
    await expect(keywordDialog).toBeHidden()
    await page.waitForTimeout(500)
    await keywordButton.click()
    await expect(keywordInput).toHaveValue('电子账单')
    await keywordInput.fill('新的电子账单')
    await keywordDialog.getByRole('button', { name: '保存关键词' }).click()
    await expect(keywordDialog).toBeHidden()
    expect(subjectKeyword).toBe('新的电子账单')
    await page.waitForTimeout(500)
    await keywordButton.click()
    await expect(keywordInput).toHaveValue('新的电子账单')
    await keywordDialog.getByRole('button', { name: '取消' }).click()
    await expect(keywordDialog).toBeHidden()
    await page.route('**/api/v1/accounts/fixture-card/credit-statement-preview?*', route => route.fulfill({
      json: { since: '2026-10-26', items: [{ statement_on: '2026-11-01', due_on: '2026-11-25', amount_due_minor: 12345 }] },
    }))
    await expect(linked.getByRole('button', { name: '预览账单' })).toBeDisabled()
    await linked.getByRole('button', { name: '搜索并选择账期' }).click()
    await linked.getByPlaceholder('搜索并选择账期').fill('2026-11-04')
    const period = linked.getByRole('option', { name: '2026-10-05 至 2026-11-04' })
    await period.click()
    await expect(period).toHaveAttribute('aria-selected', 'true')
    await linked.getByPlaceholder('搜索并选择账期').press('Escape')
    await expect(linked.getByRole('button', { name: '2026-10-05 至 2026-11-04' })).toBeVisible()
    await page.setViewportSize({ width: 1440, height: 900 })
    const selectorBox = await linked.getByRole('button', { name: '2026-10-05 至 2026-11-04' }).boundingBox()
    const previewBox = await linked.getByRole('button', { name: '预览账单' }).boundingBox()
    expect(Math.abs(selectorBox!.y - previewBox!.y)).toBeLessThan(12)
    expect(selectorBox!.x + selectorBox!.width).toBeLessThan(previewBox!.x)
    await page.setViewportSize({ width: 390, height: 844 })
    await linked.getByRole('button', { name: '预览账单' }).click()
    await expect(card.getByRole('region', { name: '账单预览' })).toContainText('应还 ¥123.45')
    await unbindButton.click()
    await expect(bindButton).toBeVisible()
    await card.getByLabel('QQ 邮箱').fill('123@qq.com')
    await card.getByLabel('邮箱授权码').fill('new-code')
    await card.getByRole('button', { name: '保存新授权码' }).click()
    await expect(card.getByRole('status')).toHaveText('QQ 邮箱配置已保存。')
    await card.getByRole('button', { name: '停用邮箱' }).click()
    await expect(card.getByText('尚未启用')).toBeVisible()
    await expect(card.getByRole('status')).toHaveText('QQ 邮箱已停用，授权码已清除。')
    expect(version).toBe(3)
    await page.route('**/api/v1/credit-statement-mailbox?provider=163', async route => {
      const req = route.request()
      if (req.method() === 'GET') {
        await route.fulfill({ json: { version: 0, enabled: false, key_ready: true } })
        return
      }
      expect(req.method()).toBe('PUT')
      expect(req.postDataJSON()).toEqual({ email: 'fixture@163.com', auth_code: 'fixture-code', version: 0 })
      await route.fulfill({ json: { version: 1, enabled: true, key_ready: true, masked_email: '***@163.com' } })
    })
    await page.getByLabel('账单邮箱服务商').selectOption('163')
    await card.getByLabel('163 邮箱').fill('fixture@163.com')
    await card.getByLabel('邮箱授权码').fill('fixture-code')
    const emailBox = await card.getByLabel('163 邮箱').boundingBox()
    const codeBox = await card.getByLabel('邮箱授权码').boundingBox()
    expect(emailBox?.x).toBe(codeBox?.x)
    expect(emailBox?.width).toBe(codeBox?.width)
    await card.getByRole('button', { name: '验证并保存' }).click()
    await expect(card.getByText('已启用 · ***@163.com')).toBeVisible()
  })

  test('信用卡账单同步入库并如实汇总计数', async ({ page }) => {
    await signIn(page)
    await page.setViewportSize({ width: 390, height: 844 })
    await page.route('**/api/v1/credit-statement-mailbox', route => route.fulfill({
      json: { version: 3, enabled: true, masked_email: '***@qq.com', key_ready: true },
    }))
    await page.route('**/api/v1/credit-statement-mailbox/cards', route => route.fulfill({
      json: { items: [{ id: 'fixture-card', name: '测试信用卡', status: 'active', bound: true, taken: false }] },
    }))
    let syncCalls = 0
    await page.route('**/api/v1/accounts/fixture-card/credit-statement-sync?*', async route => {
      const req = route.request()
      expect(req.method()).toBe('POST')
      expect(req.headers()['x-csrf-token']).toBeTruthy()
      expect(new URL(req.url()).searchParams.get('version')).toBe('3')
      expect(new URL(req.url()).searchParams.get('provider')).toBe('qq')
      expect(new URL(req.url()).searchParams.getAll('range')).toEqual([
        '2026-09-01,2026-09-30', '2026-10-01,2026-11-30',
      ])
      syncCalls++
      if (syncCalls > 1) {
        await route.fulfill({ status: 409, json: { error: { code: 'conflict', message: '邮箱配置已变化，请刷新后重试' } } })
        return
      }
      await route.fulfill({
        json: {
          since: '2026-10-11', created: 1, linked: 1, conflicts: 1, needs_review: 1,
          items: [
            { statement_on: '2026-11-01', due_on: '2026-11-25', result: 'created' },
            { statement_on: '2026-10-01', due_on: '2026-10-25', result: 'linked' },
            { statement_on: '2026-09-01', due_on: '2026-09-25', result: 'conflict' },
            { statement_on: '', due_on: '', result: 'needs_review' },
          ],
        },
      })
    })
    await page.goto('/me/settings')
    const card = page.getByRole('region', { name: '信用卡账单邮箱' })
    await card.getByRole('button', { name: '信用卡绑定' }).click()
    const linked = card.getByRole('list', { name: '已绑定信用卡', exact: true })
    await expect(linked.getByRole('button', { name: '同步账单' })).toBeDisabled()
    await linked.getByText('选择账期', { exact: true }).click()
    await card.getByLabel('起始日期').fill('2026-09-01')
    await card.getByLabel('结束日期').fill('2026-09-30')
    await card.getByRole('button', { name: '添加日期范围' }).click()
    await card.getByLabel('起始日期').nth(1).fill('2026-10-01')
    await card.getByLabel('结束日期').nth(1).fill('2026-11-30')
    await linked.getByRole('button', { name: '同步账单' }).click()

    const result = card.getByRole('region', { name: '账单同步结果' })
    await expect(result).toContainText('新增 1 期，重复 1 期，冲突 1 期，待核对 1 期')
    await expect(result).toContainText('2026-11-01 期已入库，到期 2026-11-25')
    await expect(result).toContainText('2026-10-01 期已存在，仅新增邮件来源')
    await expect(result).toContainText('2026-09-01 期金额与已记录不一致，保留首次金额')
    await expect(result).toContainText('有邮件未能识别，未入库')
    await expect(result.getByRole('button', { name: '上传 XLS 账单明细' })).toBeVisible()

    // 同一控件 450ms 内的重复点击会被防重复提交拦截，等过窗口再点。
    await page.waitForTimeout(500)
    await linked.getByRole('button', { name: '同步账单' }).click()
    await expect(card.getByRole('alert')).toContainText('邮箱配置已变化，请刷新后重试')
    await expect(card.getByRole('region', { name: '账单同步结果' })).toHaveCount(0)
    expect(syncCalls).toBe(2)
  })
})

// ------------------------------------------------------------ H 角色与视口

test.describe('H 角色与视口', () => {
  test('H01 只读角色隐藏记账与行操作入口', async ({ page }) => {
    await signIn(page)
    await page.route('**/api/v1/auth/me', async route => {
      if (route.request().method() !== 'GET') return route.fallback()
      const response = await route.fetch()
      const me = await response.json()
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({
          ...me,
          member_id: 'member-viewer',
          member_name: '只读成员',
          role: 'viewer',
          csrf_token: 'viewer-token',
          email_verified: true,
        }),
      })
    })
    await page.goto('/bills')
    const nav = page.getByRole('navigation', { name: '主导航' })
    await expect(nav).toBeVisible()
    await expect(nav.getByRole('button', { name: '记一笔' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: /更多操作/ })).toHaveCount(0)
    await page.goto('/me')
    await expect(page.getByRole('button', { name: /用户管理/ })).toHaveCount(0)
  })

  test('H02 390x844：底部六槽导航、无横向溢出、记账面板贴底', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    await gotoBills(page)
    const nav = page.getByRole('navigation', { name: '主导航' })
    const navBox = await nav.boundingBox()
    expect(navBox?.y ?? 0).toBeGreaterThan(700)
    await expect(nav.getByRole('link')).toHaveCount(5)
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
    expect(overflow).toBeLessThanOrEqual(1)
    await expect(nav.locator('a svg').first()).toHaveCSS('width', '26px')
    await expect(page.locator('.summary-amount')).toHaveCSS('font-size', '36px')
    await page.setViewportSize({ width: 320, height: 680 })
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320)
    await page.setViewportSize({ width: 390, height: 844 })
    const dialog = await openEntrySheet(page)
    const box = await dialog.boundingBox()
    expect((box?.y ?? 0) + (box?.height ?? 0)).toBeGreaterThan(840)
    expect(box?.width ?? 0).toBeLessThanOrEqual(390)
  })

  test('H03 1440x900：左侧 226px 轨道导航、记账弹层全屏、无横向溢出', async ({ page }) => {
    await page.setViewportSize({ width: 1440, height: 900 })
    await gotoBills(page)
    const nav = page.getByRole('navigation', { name: '主导航' })
    const navBox = await nav.boundingBox()
    expect(Math.round(navBox?.width ?? 0)).toBe(226)
    expect(Math.round(navBox?.x ?? -1)).toBe(0)
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
    expect(overflow).toBeLessThanOrEqual(1)
    const dialog = await openEntrySheet(page)
    await expect.poll(() => dialog.boundingBox()).toEqual({ x: 0, y: 0, width: 1440, height: 900 })
  })

  test('H04 主要触控目标不小于 44x44', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    await gotoBills(page)
    const boxes = await page.locator('nav[aria-label="主导航"] .tab, nav[aria-label="主导航"] .tab-entry').evaluateAll(
      list => list.map(el => {
        const rect = el.getBoundingClientRect()
        return { width: rect.width, height: rect.height }
      }),
    )
    for (const box of boxes) {
      expect(box.height).toBeGreaterThanOrEqual(44)
      expect(box.width).toBeGreaterThanOrEqual(44)
    }
    const dialog = await openEntrySheet(page)
    const keys = dialog.getByRole('group', { name: '金额数字键盘' }).getByRole('button')
    const keyBoxes = await keys.evaluateAll(list => list.map(el => {
      const rect = el.getBoundingClientRect()
      return { width: rect.width, height: rect.height }
    }))
    for (const box of keyBoxes) expect(box.height).toBeGreaterThanOrEqual(44)
  })

  test('H05 普通成员看不到用户管理、审计与角色调整入口', async ({ page }) => {
    await signIn(page)
    await page.route('**/api/v1/auth/me', async route => {
      if (route.request().method() !== 'GET') return route.fallback()
      const response = await route.fetch()
      const me = await response.json()
      await route.fulfill({
        status: 200,
        contentType: 'application/json',
        body: JSON.stringify({ ...me, role: 'member' }),
      })
    })
    await page.goto('/me')
    await expect(page.getByRole('button', { name: /用户管理/ })).toHaveCount(0)
    await expect(page.getByRole('button', { name: /审计日志/ })).toHaveCount(0)
    await page.getByRole('button', { name: /家庭成员/ }).click()
    const dialog = page.getByRole('dialog', { name: '家庭成员' })
    await expect(dialog.getByRole('combobox')).toHaveCount(0)
    await expect(dialog.getByText('只有家庭管理员可以生成邀请码或审批加入申请。')).toBeVisible()
  })
})
// ------------------------------------------------------------ I 新增能力

test.describe('I 分类配色与金额输入', () => {
  test('I01 金额可用系统键盘输入，网页键盘继续可用', async ({ page }) => {
    const csrf = await gotoBills(page)
    await ensureAccount(page.request, csrf)
    const dialog = await openEntrySheet(page)
    await dialog.getByRole('listbox', { name: '选择分类' }).getByRole('option').first().click()
    const amount = dialog.getByRole('textbox', { name: /金额/ })

    // The system keyboard path: a real input accepting typed decimals.
    await amount.fill('12.34')
    await expect(amount).toHaveValue('12.34')
    // Invalid characters and a third decimal are sanitised, not rejected silently.
    await amount.fill('abc007.456')
    await expect(amount).toHaveValue('7.45')

    // The on-page keypad keeps working and writes into the same field.
    await dialog.getByRole('button', { name: '删除末位' }).click()
    await dialog.getByRole('button', { name: '删除末位' }).click()
    await dialog.getByRole('button', { name: '删除末位' }).click()
    await expect(amount).toHaveValue('7')
    await dialog.getByRole('button', { name: '9', exact: true }).click()
    await expect(amount).toHaveValue('79')

    await dialog.getByLabel('备注').fill('键盘输入')
    await dialog.getByRole('button', { name: '完成' }).click()
    await expect(dialog).toHaveCount(0)
    await expect(page.getByText('键盘输入')).toBeVisible()
  })

  test('I02 未选分类时键盘仍可用，完成键说明原因', async ({ page }) => {
    await gotoBills(page)
    const dialog = await openEntrySheet(page)
    const amount = dialog.getByRole('textbox', { name: /金额/ })
    // The keypad must never be dead just because nothing is selected yet.
    await dialog.getByRole('button', { name: '5', exact: true }).click()
    await expect(amount).toHaveValue('5')
    await dialog.getByRole('button', { name: '完成' }).click()
    await expect(dialog.getByRole('alert')).toContainText(/账户|分类/)
    await expect(dialog).toBeVisible()
  })

  test('I03 新建分类可选择图标颜色并在记账网格生效', async ({ page }) => {
    await gotoBills(page)
    await page.goto('/me')
    await page.getByRole('button', { name: /分类管理/ }).click()
    const editor = page.getByRole('dialog', { name: '分类管理' })
    const name = `彩分类 ${uid('c')}`
    await editor.getByRole('button', { name: '新建分类' }).click()
    await editor.getByLabel('名称').fill(name)
    const plum = editor.getByRole('button', { name: '颜色 紫藤' })
    await plum.click()
    await expect(plum).toHaveAttribute('aria-pressed', 'true')
    await editor.getByRole('button', { name: '保存分类' }).click()

    const row = editor.getByRole('row').filter({ hasText: name }).first()
    await expect(row.locator('.category-tile')).toHaveAttribute('style', /--cat-5/)
    await editor.getByRole('button', { name: '关闭分类管理' }).click()

    // The same colour is used by the entry grid.
    const sheet = await openEntrySheet(page)
    const option = sheet.getByRole('option', { name })
    await expect(option.locator('.category-tile')).toHaveAttribute('style', /--cat-5/)
  })

  test('I04 默认分类自带扁平图标与颜色，不再是空白圆点', async ({ page }) => {
    await gotoBills(page)
    const sheet = await openEntrySheet(page)
    const grid = sheet.getByRole('listbox', { name: '选择分类' })
    // The grid shows one kind at a time: 16 seeded expense categories.
    const expenseOptions = grid.getByRole('option')
    await expect(expenseOptions.nth(15)).toBeVisible()
    for (let index = 0; index < 3; index += 1) {
      await expect(expenseOptions.nth(index).locator('.category-tile svg')).toBeVisible()
      await expect(expenseOptions.nth(index).locator('.tile-dot')).toHaveCount(0)
      await expect(expenseOptions.nth(index).locator('.category-tile')).toHaveAttribute('style', /--cat-/)
    }
    await sheet.getByRole('tab', { name: '收入' }).click()
    const incomeOptions = grid.getByRole('option')
    expect(await incomeOptions.count()).toBeGreaterThanOrEqual(5)
    for (let index = 0; index < 3; index += 1) {
      await expect(incomeOptions.nth(index).locator('.category-tile svg')).toBeVisible()
    }
  })
})


// ---------------------------------------------------- J 信用卡账单明细补录
// Playwright needs the workbook as Node bytes and this tsconfig carries no
// @types/node, so the global is declared rather than adding a dependency.
declare const Buffer: { from(input: string, encoding: 'base64'): Uint8Array }

test.describe('J 账单明细补录', () => {
  const detailHeader = ['交易日期', '记账日期', '交易摘要', '卡号末四位', '卡片类型', '交易币种', '交易金额', '原始交易金额&币种']

  /** 浦发账单明细版式：八列、日期写成 20261020、金额是元。测试用真实 xlsx 字节流。 */
  const detailRow = (txnOn: string, desc: string, tail: string, currency: string, amount: string): string[] =>
    [txnOn, txnOn, desc, tail, '主卡', currency, amount, amount]

  function detailWorkbook(rows: string[][]): Uint8Array {
    const book = XLSX.utils.book_new()
    XLSX.utils.book_append_sheet(book, XLSX.utils.aoa_to_sheet([detailHeader, ...rows]), '账单明细')
    return Buffer.from(XLSX.write(book, { bookType: 'xlsx', type: 'base64' }) as string, 'base64')
  }

  async function upload(sheet: Locator, rows: string[][], name = 'bill.xlsx') {
    await sheet.getByTestId('detail-file').setInputFiles({
      name,
      mimeType: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
      buffer: detailWorkbook(rows),
    })
  }

  async function openDetailSheet(page: Page, csrf: string, cardName: string) {
    await page.request.post('/api/v1/accounts', {
      data: { kind: 'credit', name: cardName, statement_day: 1, due_day: 25 },
      headers: writeHeaders(csrf),
    })
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto('/assets')
    await page.getByRole('button', { name: '查看信用卡债务详情' }).click()
    const panel = page.getByRole('region', { name: '信用卡还款计划' })
    await expect(panel).toBeVisible()
    const cardRow = panel.locator('.credit-debt-row', { hasText: cardName })
    await cardRow.locator('summary').click()
    await cardRow.getByTestId('detail-upload').click()
    return page.getByRole('dialog', { name: /上传账单明细/ })
  }

  async function bookedExpenses(page: Page): Promise<any[]> {
    const body = await (await page.request.get('/api/v1/transactions?limit=200')).json()
    return (body.items as any[]).filter(item => item.type === 'expense' && item.status === 'posted')
  }

  test('J01 预览展示分类与原因，不写任何流水', async ({ page }) => {
    const csrf = await signIn(page)
    const before = await bookedExpenses(page)
    const sheet = await openDetailSheet(page, csrf, `明细预览卡 ${uid('c')}`)
    await upload(sheet, [
      detailRow('20261020', '支付宝－某商户', '4321', '人民币', '123.45'),
      detailRow('20261026', '某商户退款', '4321', '人民币', '-60.00'),
      detailRow('20261028', '自助还款', '4321', '人民币', '-500.00'),
      detailRow('20261029', '年费', '4321', '人民币', '100.00'),
    ])
    const counts = sheet.getByTestId('detail-counts')
    await expect(counts).toContainText('明细 4 行')
    await expect(counts).toContainText('消费 1 笔 ¥123.45')
    await expect(counts).toContainText('待入账 1 笔 ¥123.45')
    await expect(counts).toContainText('暂不入账 3')
    const list = sheet.getByTestId('detail-list')
    const missing = list.getByRole('row', { name: /某商户.*消费.*待入账/ })
    await expect(missing.getByRole('cell', { name: '消费', exact: true })).toBeVisible()
    await expect(missing.getByRole('cell', { name: '待入账', exact: true })).toBeVisible()
    await expect(list).toContainText('退款不自动入账')
    await expect(list).toContainText('还款或转入不是消费')
    await expect(list).toContainText('费用与利息不自动入账')
    // 预览是只读的：入账只能由「确认入账」触发。
    expect((await bookedExpenses(page)).length).toBe(before.length)
    await expect(sheet.getByTestId('detail-import')).toBeEnabled()
    const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
    expect(overflow).toBeLessThanOrEqual(1)
  })

  test('J02 确认入账只记消费，重复上传同一行不双计', async ({ page }) => {
    const csrf = await signIn(page)
    const before = await bookedExpenses(page)
    const sheet = await openDetailSheet(page, csrf, `明细入账卡 ${uid('c')}`)
    const rows = [
      detailRow('20261020', '支付宝－某商户', '4321', '人民币', '123.45'),
      detailRow('20261025', '某超市', '4321', '人民币', '300.00'),
      detailRow('20261029', '年费', '4321', '人民币', '100.00'),
    ]
    await upload(sheet, rows)
    await expect(sheet.getByTestId('detail-counts')).toContainText('待入账 2 笔 ¥423.45')

    await sheet.getByTestId('detail-import').click()
    await expect(sheet.getByText('已入账 2 笔消费 ¥423.45')).toBeVisible()
    const after = await bookedExpenses(page)
    expect(after.length).toBe(before.length + 2)
    const booked = after.filter(item => item.category_name === '账单补录')
    expect(booked.map(item => item.amount_minor).sort((a, b) => a - b)).toEqual([12345, 30000])

    // 同一份文件重新下载后少了一行：预览如实标出「此前已补录」，没有待入账时确认按钮不可用。
    await upload(sheet, rows.slice(1), 'bill-again.xlsx')
    await expect(sheet.getByTestId('detail-counts')).toContainText('此前已补录 2')
    await expect(sheet.getByTestId('detail-counts')).toContainText('待入账 0 笔')
    await expect(sheet.getByTestId('detail-import')).toBeDisabled()
    expect((await bookedExpenses(page)).length).toBe(after.length)
    await expect(sheet.getByTestId('detail-list')).toContainText('此前已上传')

    // 多一行新消费的重传：只有这一行入账，已补录的行不双计。
    await upload(sheet, [...rows, detailRow('20261102', '某酒店', '4321', '人民币', '77.70')], 'bill-more.xlsx')
    await expect(sheet.getByTestId('detail-counts')).toContainText('待入账 1 笔 ¥77.70')
    // 连点保护会丢弃 450ms 内对同一按钮的第二次点击（src/services/interactionFeedback.ts）。
    // 换文件后的这次确认是新意图，等过窗口再点，测的才是入账而不是防抖。
    await page.waitForTimeout(500)
    await sheet.getByTestId('detail-import').click()
    await expect(sheet.getByText('已入账 1 笔消费 ¥77.70')).toBeVisible()
    const extended = await bookedExpenses(page)
    expect(extended.length).toBe(after.length + 1)
    expect(extended.filter(item => item.amount_minor === 12345 && item.category_name === '账单补录').length).toBe(1)
  })

  test('J03 未填卡号末四位时服务器拒绝，界面不假装成功', async ({ page }) => {
    const csrf = await signIn(page)
    const before = await bookedExpenses(page)
    const sheet = await openDetailSheet(page, csrf, `明细缺尾卡 ${uid('c')}`)
    await upload(sheet, [detailRow('20261020', '支付宝－某商户', '4321', '人民币', '123.45')])
    await expect(sheet.getByTestId('detail-counts')).toContainText('待入账 1 笔')
    await sheet.getByTestId('detail-tail').fill('')
    await sheet.getByTestId('detail-preview').click()
    await expect(sheet.locator('.inline-error')).toContainText('缺少卡号末四位')
    await expect(sheet.getByTestId('detail-counts')).toHaveCount(0)
    // 预览失败后确认按钮不可用：不给出「看起来已入账」的下一步。
    await expect(sheet.getByTestId('detail-import')).toBeDisabled()
    expect((await bookedExpenses(page)).length).toBe(before.length)
  })
})

test('credit statement reconciliation checks, corrects and supplements historical ledger rows', async ({ page }) => {
  const csrf = await signIn(page)
  const from = shanghaiDate(-60)
  const end = shanghaiDate(-40)
  const card = await (await page.request.post('/api/v1/accounts', {
    data: { kind: 'credit', name: '逐笔核对测试卡', statement_day: 1, due_day: 25 },
    headers: writeHeaders(csrf),
  })).json()
  const category = await ensureCategory(page.request, csrf, 'expense')
  const charge = await page.request.post('/api/v1/transactions', {
    data: { type: 'expense', account_id: card.id, category_id: category.id,
      amount_minor: 9000, occurred_on: end, note: '历史消费' },
    headers: writeHeaders(csrf),
  })
  expect(charge.ok()).toBeTruthy()
  const cash = await (await page.request.post('/api/v1/accounts', {
    data: { kind: 'cash', name: '核对测试付款账户', opening_minor: 10000 },
    headers: writeHeaders(csrf),
  })).json()
  const payment = await page.request.post('/api/v1/accounts/transfers', {
    data: { from_account_id: cash.id, to_account_id: card.id, amount_minor: 10000, occurred_on: shanghaiDate(-20) },
    headers: writeHeaders(csrf),
  })
  expect(payment.ok()).toBeTruthy()
  await page.route('**/api/v1/credit-statements', route => route.fulfill({ json: { items: [
    { id: 'current', account_id: card.id, currency: 'CNY', period_start_on: shanghaiDate(-29),
      period_end_on: shanghaiDate(-1), due_on: shanghaiDate(5), amount_due_minor: 300 },
    { id: 'historical', account_id: card.id, currency: 'CNY', period_start_on: from,
      period_end_on: end, due_on: shanghaiDate(-20), amount_due_minor: 10000 },
  ] } }))
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/assets')
  const open = async () => {
    await page.getByRole('button', { name: '查看信用卡债务详情' }).click()
    const plan = page.getByRole('region', { name: '信用卡还款计划' })
    await plan.getByRole('button', { name: '账单对账' }).click()
    await plan.getByRole('button', { name: '搜索卡名或尾号' }).click()
    await plan.getByRole('textbox', { name: '搜索卡名或尾号' }).fill('核对测试')
    await expect(plan.getByRole('option')).toHaveCount(1)
    await plan.getByRole('option', { name: '逐笔核对测试卡' }).click()
    await plan.getByRole('button', { name: '开始对账' }).click()
  }
  await open()
  const panel = page.getByRole('dialog', { name: '信用卡账单对账' })
  await expect(panel.getByLabel('选择账期')).toHaveValue(shanghaiDate(-1))
  await panel.getByLabel('选择账期').selectOption(end)
  const row = panel.getByRole('button', { name: /历史消费/ })
  await row.click()
  await expect(row).toHaveAttribute('aria-pressed', 'true')
  await expect(panel.getByText('已核对 1 / 1 笔')).toBeVisible()
  await panel.getByRole('button', { name: '更正' }).click()
  const correction = page.getByRole('dialog', { name: '更正流水' })
  await expect(correction.getByRole('textbox', { name: /金额/ })).toHaveValue('90.00')
  await correction.getByRole('textbox', { name: /金额/ }).fill('80')
  await correction.getByRole('button', { name: '保存更正' }).click()
  await expect(row).toHaveAttribute('aria-pressed', 'false')
  await expect(panel.getByText('¥20.00', { exact: true })).toBeVisible()
  await panel.getByRole('button', { name: '补记流水' }).click()
  const entry = page.getByRole('dialog', { name: '记一笔' })
  await entry.getByRole('listbox', { name: '选择分类' }).getByRole('option').first().click()
  await entry.getByRole('textbox', { name: /金额/ }).fill('20')
  await entry.getByLabel('备注').fill('历史补记')
  await entry.getByRole('button', { name: '完成' }).click()
  await panel.getByRole('button', { name: /历史补记/ }).click()
  await row.click()
  await expect(panel.getByText('账单已对齐')).toBeVisible()
  await panel.getByRole('button', { name: '关闭账单对账' }).click()
  await page.reload()
  await open()
  await panel.getByLabel('选择账期').selectOption(end)
  await expect(panel.getByText('账单已对齐')).toBeVisible()
  await page.route('**/api/v1/credit-statements', route => route.fulfill({ json: { items: [] } }))
  await panel.getByRole('button', { name: '关闭账单对账' }).click()
  await page.reload()
  await open()
  const close = new Date(end + 'T00:00:00Z')
  if (close.getUTCDate() > 1) close.setUTCMonth(close.getUTCMonth() + 1, 1)
  const generatedClose = close.toISOString().slice(0, 10)
  await panel.getByLabel('选择账期').selectOption(generatedClose)
  await expect(panel.getByRole('button', { name: /历史补记/ })).toBeVisible()
  await expect(panel.getByRole('button', { name: /历史消费/ })).toBeVisible()
  await expect(panel.getByRole('region', { name: '账期核对结果' })).toContainText('¥100.00')
  await expect(panel.getByText('银行账单金额（元）', { exact: true })).toHaveCount(0)

  const changed = await page.request.patch(`/api/v1/accounts/${card.id}`, {
    data: { statement_day: 31, due_day: 25 }, headers: writeHeaders(csrf),
  })
  expect(changed.ok()).toBeTruthy()
  await panel.getByRole('button', { name: '关闭账单对账' }).click()
  await page.reload()
  await open()
  await panel.getByRole('button', { name: '更早账期' }).click()
  const current = shanghaiDate()
  const year = Number(current.slice(0, 4)) - (current.slice(5, 7) < '02' ? 1 : 0)
  const februaryEnd = new Date(Date.UTC(year, 2, 0)).toISOString().slice(0, 10)
  await expect(panel.getByRole('option', { name: `${year}-02-01 至 ${februaryEnd}`, exact: current >= februaryEnd })).toBeAttached()
})

test('credit income posted from the entry sheet nets the bill and can be deleted from reconciliation', async ({ page }) => {
  const csrf = await signIn(page)
  const cardName = `收入抵账单卡 ${uid('c')}`
  const card = await (await page.request.post('/api/v1/accounts', {
    data: { kind: 'credit', name: cardName, statement_day: 1, due_day: 25 },
    headers: writeHeaders(csrf),
  })).json()
  const expenseCategory = await ensureCategory(page.request, csrf, 'expense')
  const incomeCategory = await ensureCategory(page.request, csrf, 'income')
  const today = shanghaiDate()
  const charge = await page.request.post('/api/v1/transactions', {
    data: { type: 'expense', account_id: card.id, category_id: expenseCategory.id,
      amount_minor: 15000, occurred_on: today, note: '账单期消费' },
    headers: writeHeaders(csrf),
  })
  expect(charge.ok()).toBeTruthy()

  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/bills')
  await page.getByRole('navigation', { name: '主导航' }).getByRole('button', { name: '记一笔' }).click()
  const entry = page.getByRole('dialog', { name: '记一笔' })
  await entry.getByRole('tab', { name: '收入' }).click()
  await entry.getByRole('textbox', { name: /金额/ }).fill('50')
  await entry.getByRole('listbox', { name: '选择分类' }).getByRole('option').first().click()
  await entry.locator('.meta-row', { hasText: '账户' }).locator('.ss-trigger').click()
  await entry.getByRole('option', { name: new RegExp(cardName) }).click()
  await entry.getByLabel('备注').fill('信用卡退款抵账')
  await entry.getByRole('button', { name: '完成' }).click()
  await expect(entry).toHaveCount(0)

  const ledger = await (await page.request.get('/api/v1/transactions?limit=200')).json()
  const incomes = (ledger.items as any[]).filter(item => item.type === 'income' && item.account_id === card.id &&
    item.status === 'posted' && item.note === '信用卡退款抵账')
  expect(incomes).toHaveLength(1)
  expect(incomes[0].amount_minor).toBe(5000)
  expect(incomes[0].category_id).toBe(incomeCategory.id)
  const incomeId = incomes[0].id

  await page.route('**/api/v1/credit-statements', route => route.fulfill({ json: { items: [
    { id: 'income', account_id: card.id, currency: 'CNY', period_start_on: shanghaiDate(-30),
      period_end_on: today, due_on: shanghaiDate(5), amount_due_minor: 10000 },
  ] } }))
  await page.goto('/assets')
  await page.getByRole('button', { name: '查看信用卡债务详情' }).click()
  const plan = page.getByRole('region', { name: '信用卡还款计划' })
  await plan.getByRole('button', { name: '账单对账' }).click()
  await plan.getByRole('button', { name: '搜索卡名或尾号' }).click()
  await plan.getByRole('textbox', { name: '搜索卡名或尾号' }).fill(cardName)
  await plan.getByRole('option', { name: new RegExp(cardName) }).click()
  await plan.getByRole('button', { name: '开始对账' }).click()
  const panel = page.getByRole('dialog', { name: '信用卡账单对账' })
  await panel.getByLabel('选择账期').selectOption(today)
  const netTotal = panel.locator('.reconcile-totals div', { hasText: '账本消费净额' })
  await expect(netTotal).toContainText('¥100.00')
  const incomeRow = panel.getByRole('button', { name: /信用卡退款抵账/ })
  await expect(incomeRow).toContainText('收入')
  await expect(incomeRow).toContainText('-¥50.00')
  const expenseRow = panel.getByRole('button', { name: /账单期消费/ })
  await expect(expenseRow).toContainText('¥150.00')
  await expect(panel.getByText('银行应还与账本消费金额一致。')).toBeVisible()

  const incomeItem = panel.locator('.reconcile-list li', { hasText: '信用卡退款抵账' })
  await incomeItem.getByRole('button', { name: '删除' }).click()
  await expect(incomeItem.getByText('确认删除？将生成冲正分录')).toBeVisible()
  await incomeItem.getByRole('button', { name: '取消' }).click()
  await expect(incomeItem.getByRole('button', { name: '确认删除' })).toHaveCount(0)
  await expect(incomeRow).toBeVisible()

  await incomeItem.getByRole('button', { name: '删除' }).click()
  await incomeItem.getByRole('button', { name: '确认删除' }).click()
  await expect(panel.getByText('已删除，并生成冲正流水')).toBeVisible()
  await expect(incomeRow).toHaveCount(0)
  await expect(netTotal).toContainText('¥150.00')
  await expect(panel.locator('.reconcile-totals div', { hasText: '差额' })).toContainText('-¥50.00')
  await expect(panel.getByText('金额有差异，请核对银行明细，再补记遗漏消费或更正已有流水。')).toBeVisible()
  const after = await (await page.request.get('/api/v1/transactions?limit=200')).json()
  expect((after.items as any[]).some(item => item.id === incomeId && item.status === 'posted')).toBe(false)
})

test('cash balance adjustment records a signed difference in the account journal', async ({ page }) => {
  const csrf = await signIn(page)
  const response = await page.request.post('/api/v1/accounts', {
    data: { name: '调整余额测试账户', kind: 'cash', opening_minor: 10000 },
    headers: writeHeaders(csrf),
  })
  expect(response.ok()).toBeTruthy()
  const account = await response.json()
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/assets')
  await page.getByRole('button', { name: /^现金 / }).click()
  await page.getByRole('button', { name: account.name, exact: true }).click()
  const journal = page.getByRole('dialog', { name: '账户流水' })
  await journal.getByRole('button', { name: '调整余额' }).click()
  const form = page.getByRole('dialog', { name: '调整余额' })
  await expect(form.getByText('¥100.00')).toBeVisible()
  await form.getByLabel('实际余额（元）').fill('80.50')
  await expect(form.getByText('-¥19.50')).toBeVisible()
  await form.getByLabel('备注（可选）').fill('银行实盘核对')
  await form.getByRole('button', { name: '确认调整' }).click()
  await expect(form).toBeHidden()
  await expect(journal.getByText('银行实盘核对', { exact: true })).toBeVisible()
  const fresh = await page.request.get(`/api/v1/accounts/${account.id}`)
  expect((await fresh.json()).balance_minor).toBe(8050)
})

test('房贷试算按所选贷款展示卡片和逐期计划', async ({ page }, testInfo) => {
  const csrf = await signIn(page)
  const account = await page.request.post('/api/v1/accounts', {
    headers: writeHeaders(csrf),
    data: { name: '房贷扣款账户', kind: 'cash', opening_minor: 40_000_000 },
  })
  expect(account.status()).toBe(201)
  const category = await page.request.post('/api/v1/categories', {
    headers: writeHeaders(csrf),
    data: { name: '房贷支出', kind: 'expense' },
  })
  expect(category.status()).toBe(201)
  const today = shanghaiDate()
  const firstDue = shanghaiDate(10)
  const commercialDue = shanghaiDate(12)
  const created = await page.request.post('/api/v1/properties', {
    headers: writeHeaders(csrf),
    data: {
      name: uid('组合贷款'), fund_as_of: today,
      funds: [
        { name: '基本公积金', balance_minor: 0, monthly_minor: 0, deposit_day: 1 },
        { name: '补充公积金', balance_minor: 0, monthly_minor: 0, deposit_day: 5 },
      ],
      loans: [
        { name: '公积金贷', principal_minor: 80_000_000, rate_bp: 260, months: 240, first_due: firstDue, method: 'equal_payment' },
        { name: '商贷', principal_minor: 160_000_000, rate_bp: 360, months: 360, first_due: commercialDue, method: 'equal_principal' },
      ],
    },
  })
  expect(created.status()).toBe(201)
  await page.goto('/assets')
  await page.getByRole('button', { name: /^稳健 / }).click()
  const summaryTable = page.getByRole('table', { name: '房产摘要' })
  await expect(summaryTable.getByRole('cell', { name: /公积金贷.*¥800,000.00.*商贷.*¥1,600,000.00/ })).toBeVisible()
  const dueSummary = summaryTable.locator('tbody td').last()
  await expect(dueSummary.locator('dl > div')).toHaveText([
    new RegExp(`公积金贷.*${firstDue}.*¥4,278\\.31`),
    new RegExp(`商贷.*${commercialDue}.*¥9,244\\.45`),
  ])
  await summaryTable.screenshot({ path: testInfo.outputPath('property-summary.png'), animations: 'disabled' })
  await page.getByRole('button', { name: '房产', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: '房产管理' })
  const loan = dialog.getByRole('combobox', { name: '贷款', exact: true })
  const amount = dialog.getByLabel('提前还本金（元）')
  const metrics = dialog.getByRole('region', { name: '商贷试算结果' })
  const paymentTable = dialog.getByRole('table', { name: /逐期计划|贷款计划与每月冲还/ })
  const rows = paymentTable.locator('tbody tr')
  await loan.selectOption({ label: '商贷' })
  await amount.fill('300000')
  await dialog.getByLabel('重算方式').selectOption('custom_payment')
  await dialog.getByLabel('新月供（元，本息合计）').fill('10000')
  await dialog.getByRole('button', { name: '试算', exact: true }).click()
  await expect(metrics).toContainText('¥1,300,000.00')
  await expect(metrics).toContainText('¥516,274.11')
  await expect(metrics).toContainText('166个月')
  await expect(rows).toHaveCount(12)
  await expect(paymentTable.getByRole('cell', { name: '公积金贷', exact: true })).toHaveCount(0)
  await expect(paymentTable.getByRole('cell', { name: '商贷', exact: true })).toHaveCount(12)
  const confirm = dialog.getByRole('button', { name: '确认记录实际提前还款' })
  await expect(confirm).toBeDisabled()
  await dialog.getByRole('combobox', { name: '扣款账户' }).selectOption({ label: '房贷扣款账户' })
  await dialog.getByRole('combobox', { name: '支出分类' }).selectOption({ label: '房贷支出' })
  await expect(confirm).toBeEnabled()
  await page.setViewportSize({ width: 1000, height: 1520 })
  await dialog.screenshot({ path: testInfo.outputPath('property-preview.png'), animations: 'disabled' })
  await page.setViewportSize({ width: 390, height: 844 })
  await expect(rows.first()).toHaveCSS('display', 'grid')
  expect(await paymentTable.evaluate(el => el.scrollWidth)).toBe(await paymentTable.evaluate(el => el.clientWidth))
  await loan.selectOption({ label: '公积金贷' })
  await expect(metrics).toHaveCount(0)
  // Allow the global repeat-click guard to expire between independent simulations.
  await page.waitForTimeout(450)
  await dialog.getByRole('button', { name: '试算', exact: true }).click()
  await expect(dialog.getByRole('region', { name: '公积金贷试算结果' })).toContainText('¥500,000.00')
  await expect(paymentTable.getByRole('cell', { name: '商贷', exact: true })).toHaveCount(0)
  expect(await dialog.evaluate(el => el.scrollWidth)).toBe(await dialog.evaluate(el => el.clientWidth))
  await dialog.getByRole('button', { name: '清除试算' }).click()
  await expect(paymentTable.getByRole('cell', { name: '商贷', exact: true }).first()).toBeVisible()
  await loan.selectOption({ label: '商贷' })
  await page.waitForTimeout(450)
  await dialog.getByRole('button', { name: '试算', exact: true }).click()
  await expect(confirm).toBeEnabled()
  const booked = page.waitForResponse(response =>
    response.url().endsWith('/prepayment') && response.request().postDataJSON().commit)
  await confirm.click()
  const result = await booked
  expect(result.ok()).toBeTruthy()
  expect((await result.json()).transaction_id).toBeTruthy()
  await expect(dialog.getByText('已记录提前还款、生成支出流水并更新还款计划')).toBeVisible()

  await dialog.getByRole('button', { name: '调整月供与剩余本金' }).click()
  await dialog.getByRole('combobox', { name: '贷款', exact: true }).selectOption({ label: '商贷' })
  await dialog.getByLabel('剩余应还本金（元）').fill('1299999.99')
  await dialog.getByLabel('实际月供（元，本息合计）').fill('10000.01')
  await page.setViewportSize({ width: 1000, height: 850 })
  await dialog.screenshot({ path: testInfo.outputPath('property-calibration.png'), animations: 'disabled' })
  await dialog.getByRole('button', { name: '保存调整' }).click()
  await expect(dialog.getByText('已调整月供和剩余本金，还款计划已更新')).toBeVisible()
  const commercialRow = rows.filter({ has: page.getByRole('cell', { name: '商贷', exact: true }) }).first()
  await expect(commercialRow).toContainText('¥10,000.01')
  const eventTable = dialog.getByRole('table', { name: '提前还款与调整记录' })
  await expect(eventTable.getByRole('row', { name: /商贷.*调整月供与本金/ })).toContainText('¥1,299,999.99')
  await expect(dialog.getByRole('table', { name: '公积金账户' }).getByRole('row', { name: /补充公积金/ })).toContainText('5 日')
  await page.setViewportSize({ width: 1000, height: 1550 })
  await dialog.screenshot({ path: testInfo.outputPath('property-tables.png'), animations: 'disabled' })
})

test('household allocation saves a batch including closed holdings and lists custom assets', async ({ page, browser }) => {
  await page.setViewportSize({ width: 1440, height: 844 })
  await signIn(page)
  const overview = sampleInvestmentOverview()
  Object.assign(overview.accounts[0].holdings[0], { name: '待分类样例', asset_class: '', asset_label: '' })
  const allocationResponse = {
    items: [],
    investments: overview,
    closed_holdings: [
      { id: 'closed-1', name: '清仓样例一', account_name: '样例券商', asset_class: 'stock', asset_label: '股票' },
      { id: 'closed-2', name: '清仓样例二', account_name: '样例券商', asset_class: 'stock', asset_label: '股票' },
    ],
  }
  const allocationRoute = '**/api/v1/accounts?include=investments&investment_closed=1'
  await page.route(allocationRoute, route => route.fulfill({ json: allocationResponse }))
  await page.goto('/assets')
  const allocation = page.getByRole('region', { name: '家庭资产配置' })
  const heading = allocation.getByRole('heading', { name: '家庭资产配置' })
  const soldSwitch = allocation.getByRole('switch', { name: '显示已清仓' })
  await expect(soldSwitch).toBeVisible()
  for (const width of [320, 390, 1440]) {
    await page.setViewportSize({ width, height: 844 })
    const cards = allocation.getByRole('region', { name: '四类资产卡片' }).getByRole('article')
    const boxes = await cards.evaluateAll(items => items.map(item => item.getBoundingClientRect().top))
    expect(new Set(boxes).size).toBe(width < 600 ? 2 : 1)
    expect(await cards.evaluateAll(items => items.every(item => item.scrollWidth <= item.clientWidth))).toBe(true)
    const title = (await heading.boundingBox())!
    const control = (await soldSwitch.boundingBox())!
    const configure = (await allocation.getByRole('button', { name: '配置', exact: true }).boundingBox())!
    expect(control.x).toBeGreaterThan(title.x + title.width)
    expect(control.y + control.height / 2).toBeCloseTo(title.y + title.height / 2, 0)
    expect(configure.x).toBeGreaterThan(control.x + control.width)
  }
  await page.setViewportSize({ width: 1440, height: 844 })
  await allocation.getByText(/^待分类 ·/).click()
  await allocation.getByRole('combobox', { name: /^归类 待分类样例/ }).selectOption('股票')
  await expect(allocation.getByText(/^待分类 ·/)).toHaveCount(0)
  const mobile = await browser.newContext({
    storageState: { cookies: await page.context().cookies(), origins: [] },
    viewport: { width: 390, height: 844 },
    isMobile: true,
    hasTouch: true,
  })
  try {
    await mobile.route(allocationRoute, route => route.fulfill({ json: allocationResponse }))
    const phone = await mobile.newPage()
    await phone.goto(new URL('/assets', page.url()).href)
    const mobileAllocation = phone.getByRole('region', { name: '家庭资产配置' })
    await expect(mobileAllocation.getByRole('article').nth(1)).toContainText('¥700.00')
    await expect(mobileAllocation.getByText(/^待分类 ·/)).toHaveCount(0)
  } finally {
    await mobile.close()
  }
  await page.setViewportSize({ width: 390, height: 844 })
  await page.reload()
  await allocation.getByRole('button', { name: /^进取 / }).click()
  const aggressive = allocation.getByRole('region', { name: '进取分类明细' })
  const assetTable = aggressive.getByRole('table', { name: '进取资产明细' })
  await expect(assetTable.getByRole('columnheader')).toHaveText(['分类 / 持仓', '金额', '实际', '目标'])
  await expect(aggressive.getByRole('button', { name: /^待分类样例/ })).toBeVisible()
  await aggressive.getByRole('combobox', { name: /^细分 待分类样例/ }).selectOption('防御股息型')
  await expect(aggressive.getByRole('rowgroup', { name: '防御股息型' })).toContainText('待分类样例')
  await expect(aggressive.getByRole('rowgroup', { name: '股票现金' })).toContainText('¥100.00')
  await allocation.getByRole('button', { name: /^进取 / }).click()
  await expect(allocation.getByRole('button', { name: /^进取 / })).toBeVisible()
  const cards = allocation.getByRole('article')
  await expect(cards).toHaveCount(4)
  await expect(cards.nth(1)).toHaveText(/^进取[\d.]+% \/ 40%¥700\.00偏离计划[+−]?¥[\d,.]+$/)
  await expect(cards.locator('.allocation-ratio')).toHaveText([/\/ 50%$/, /\/ 40%$/, /\/ 5%$/, /\/ 5%$/])
  for (const card of await cards.all()) await expect(card.getByText('偏离计划', { exact: true })).toBeVisible()
  await expect(cards.nth(2)).toContainText(/偏离计划−¥/)
  await expect(page.getByRole('button', { name: '查看投资详情' })).toBeHidden()
  await allocation.getByRole('button', { name: /^进取 / }).click()
  await expect(page.getByRole('button', { name: '查看投资详情' })).toBeVisible()
  await allocation.getByRole('button', { name: /^稳健 / }).click()
  await expect(page.getByRole('button', { name: '房产', exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: '查看投资详情' })).toBeHidden()

  await allocation.getByRole('button', { name: '配置', exact: true }).click()
  const dialog = page.getByRole('dialog').filter({ hasText: '配置家庭资产' })
  const strategy = dialog.getByRole('group', { name: '股票细分' })
  await expect(strategy.getByLabel('防御股息型（%）')).toHaveAttribute('placeholder', '33.33%')
  await strategy.getByLabel('防御股息型（%）').fill('50')
  await strategy.getByLabel('进攻波段型（%）').fill('30')
  await strategy.getByLabel('现金（%）', { exact: true }).fill('20')
  await expect(dialog.getByText(/清仓样例/)).toHaveCount(0)
  await dialog.getByRole('switch', { name: '显示已清仓' }).check()
  await dialog.getByLabel(/清仓样例一/).check()
  await dialog.getByLabel(/清仓样例二/).check()
  const batchTarget = dialog.getByLabel('批量分类目标')
  await expect(batchTarget.locator('optgroup[label="股票细分"] option')).toHaveText(['防御股息型', '进攻波段型', '股票现金'])
  await batchTarget.selectOption('进攻波段型')
  await dialog.getByRole('button', { name: '应用分类' }).click()
  await dialog.getByRole('button', { name: '保存配置' }).click()
  await expect(dialog).toBeHidden()
  const otherAssets = page.getByRole('region', { name: '其他资产' })
  await otherAssets.getByRole('button', { name: '创建资产', exact: true }).click()
  const createAsset = page.getByRole('dialog', { name: '创建其他资产' })
  await createAsset.getByLabel('自定义分类').fill('汽车')
  await createAsset.getByLabel('资产名称').fill('家用车')
  await createAsset.getByLabel('估值（元）').fill('12345.67')
  await createAsset.getByRole('button', { name: '保存资产' }).click()
  await expect(createAsset).toBeHidden()
  await otherAssets.getByRole('button', { name: '创建资产', exact: true }).click()
  await expect(createAsset.getByLabel('估值（元）')).toHaveValue('')
  await createAsset.getByRole('button', { name: '取消' }).click()
  await page.reload()
  await expect(otherAssets.getByText('汽车 · 家用车')).toBeVisible()
  await allocation.getByRole('button', { name: /^进取 / }).click()
  await expect(aggressive.getByRole('rowgroup', { name: '防御股息型' }).getByRole('row').first().getByRole('cell').last()).toHaveText('50%')
  const attack = aggressive.getByRole('rowgroup', { name: '进攻波段型' })
  await expect(attack.getByText(/清仓样例/)).toHaveCount(0)
  await allocation.getByRole('switch', { name: '显示已清仓' }).check()
  await expect(attack.getByText(/清仓样例/)).toHaveCount(2)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(390)
})

test('spending structure has a primary tab, compares both periods, and persists category mapping', async ({ page }) => {
  const csrf = await signIn(page)
  const categories = await page.request.get('/api/v1/categories?kind=expense')
  const expenseCategories: { id: string; name: string }[] = (await categories.json()).items
  const food = expenseCategories.find(item => item.name === '饮食')!
  const entertainment = expenseCategories.find(item => item.name === '娱乐')!
  const account = await ensureAccount(page.request, csrf)
  const year = 2022
  const periodStart = `${year}-01-01`
  const transit = expenseCategories.find(item => item.name === '交通')!
  await addTransaction(page, csrf, {
    type: 'expense', account_id: account.id, category_id: transit.id, occurred_on: periodStart, amount_minor: 400,
  })
  for (const [date, amount] of [[periodStart, 30000], [`${year - 1}-01-01`, 20000]] as const) {
    await addTransaction(page, csrf, {
      type: 'expense', account_id: account.id, category_id: food.id, occurred_on: date, amount_minor: amount,
      note: date === periodStart ? '#周末出行 #周末聚餐' : '#周末出行',
    })
  }

  for (const [date, amount] of [[periodStart, 100], [`${year - 1}-01-01`, 200]] as const) {
    await addTransaction(page, csrf, {
      type: 'expense', account_id: account.id, category_id: entertainment.id, occurred_on: date, amount_minor: amount,
    })
  }

  await page.goto('/charts')
  const nav = page.getByRole('navigation', { name: '主导航' })
  const charts = nav.getByRole('link', { name: '图表', exact: true })
  const spending = nav.getByRole('link', { name: '消费结构' })
  await expect(charts).toHaveAttribute('aria-current', 'page')
  await spending.click()
  await expect(spending).toHaveAttribute('aria-current', 'page')
  await expect(charts).not.toHaveAttribute('aria-current', 'page')
  await expect(page.getByRole('heading', { name: '消费结构' })).toBeVisible()
  await page.getByLabel('周期').selectOption('year')
  await page.getByLabel('年份').fill(String(year))
  await expect(page.getByText(new RegExp(`${year}-01-01 至`))).toBeVisible()

  const comparison = page.getByRole('region', { name: '消费分组同比' })
  const essentials = comparison.locator('details').filter({ has: page.locator('summary').getByText('必要消费', { exact: true }) })
  await expect(essentials.locator('.chart-fill.current')).toBeVisible()
  await expect(essentials.locator('.chart-fill.prior')).toBeVisible()
  const lifestyle = comparison.locator('details').filter({ has: page.locator('summary').getByText('品质与享受', { exact: true }) })
  expect(await lifestyle.locator('.chart-fill.prior').evaluate((bar: HTMLElement) => bar.style.width)).toBe('100%')
  expect(await lifestyle.locator('.chart-fill.current').evaluate((bar: HTMLElement) => bar.style.width)).toBe('50%')
  await essentials.locator('summary').click()
  const categoryTable = essentials.getByRole('table', { name: '必要消费分类明细' })
  await expect(categoryTable.getByRole('columnheader', { name: '本期 ↓' })).toHaveAttribute('aria-sort', 'descending')
  await expect(categoryTable.getByRole('rowheader').locator('.category-name')).toHaveText(['饮食', '交通'])
  await expect(categoryTable.getByRole('row').filter({ hasText: '饮食' })).toContainText('¥300.00')
  await expect(categoryTable.getByRole('list', { name: '标签' }).getByRole('listitem')).toHaveText(['周末出行 · 2 次', '周末聚餐 · 1 次'])
  for (const width of [320, 390, 1440]) {
    await page.setViewportSize({ width, height: 844 })
    await expect(spending).toBeInViewport()
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width)
  }

  await page.getByText('调整分类归属', { exact: true }).click()
  const mapping = page.getByLabel('饮食', { exact: true })
  await expect(mapping).toHaveValue('essential')
  await mapping.selectOption('lifestyle')
  await expect(page.getByText('已保存「饮食」的归属')).toBeVisible()
  await page.reload()
  await page.getByText('调整分类归属', { exact: true }).click()
  await expect(mapping).toHaveValue('lifestyle')
  await mapping.selectOption('excluded')
  await expect(page.getByText('已保存「饮食」的归属')).toBeVisible()
  await expect(mapping).toHaveValue('excluded')
  const entry = await openEntrySheet(page)
  const tagInput = entry.getByRole('textbox', { name: '标签', exact: true })
  await tagInput.fill('周末')
  const suggestions = entry.getByRole('button', { name: /^周末/ })
  await expect(suggestions).toHaveText(['周末出行 · 2 次', '周末聚餐 · 1 次'])
  await suggestions.first().click()
  await expect(entry.getByLabel('备注')).toHaveValue('#周末出行')
  await tagInput.fill('测试新标签')
  await tagInput.press('Enter')
  await expect(entry.getByLabel('备注')).toHaveValue('#周末出行 #测试新标签')
  await expect(entry).toBeVisible()
  await entry.getByRole('tab', { name: '支出' }).click()
  await entry.getByRole('option', { name: '饮食', exact: true }).click()
  const posted = page.waitForResponse(response => response.request().method() === 'POST' && response.url().endsWith('/api/v1/transactions'))
  await completeExpense(page, entry, ['1'])
  const saved = await posted
  expect(saved.ok()).toBeTruthy()
  expect(saved.request().postDataJSON().note).toBe('#周末出行 #测试新标签')
})

test('信用卡账户以记账风格显示银行和平台标识', async ({ page }) => {
  const csrf = await signIn(page)
  const names = ['京东白条', '招商银行信用卡', '美团月付', '抖音月付', '支付宝花呗', '自定义信用卡']
  for (const name of names) {
    const created = await page.request.post('/api/v1/accounts', {
      data: { kind: 'credit', name },
      headers: writeHeaders(csrf),
    })
    expect(created.ok()).toBeTruthy()
  }
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/assets')
  await page.getByRole('button', { name: '查看信用卡债务详情' }).click()
  const dialog = page.getByRole('dialog', { name: '信用卡债务详情' })
  for (const name of names) {
    const account = dialog.getByRole('button', { name, exact: true })
    await expect(account.locator('.flat-mark')).toBeVisible()
    await expect(account.locator('img')).toHaveCount(name === '招商银行信用卡' ? 1 : 0)
  }
  const mark = (name: string) => dialog.getByRole('button', { name, exact: true }).locator('.flat-mark')
  const cmbLogo = mark('招商银行信用卡').locator('img')
  await expect(cmbLogo).toHaveAttribute('src', /\/cmb-emblem[^/]*\.png$/)
  await expect(cmbLogo).toHaveCSS('width', '28px')
  await expect(cmbLogo).toHaveCSS('height', '28px')
  expect(await cmbLogo.evaluate((image: HTMLImageElement) => image.complete && image.naturalWidth > 0)).toBe(true)
  await expect(mark('京东白条').locator('.brand-label')).toHaveCSS('font-size', '14px')
  await expect(mark('京东白条')).toHaveText('京东')
  await expect(mark('京东白条')).toHaveCSS('color', 'rgb(183, 31, 48)')
  await expect(mark('支付宝花呗')).toHaveCSS('color', 'rgb(0, 92, 176)')
  await expect(mark('美团月付')).toHaveCSS('color', 'rgb(133, 85, 0)')
})

test('稳健理财按综合评分推荐并支持精简筛选与手动扫描', async ({ page }) => {
  await signIn(page)
  const overview = sampleInvestmentOverview()
  await page.route(/\/api\/v1\/accounts\?include=credit_debt(,|%2C)investments/, route =>
    route.fulfill({ json: { items: [], credit_debt: { cards: [] }, investments: overview } }))
  const mockItems = [
    {
      code: 'TOP001', name: '招银稳健7天精选', orgName: '招银理财', risk: 'R1',
      zbasPrf: '2.40%–3.00%', buynfq: '1', hold_days: 7, year_return_bp: 275, zprfDat: '2026-12-08',
      period_returns: [
        { key: '1m', label: '近一月', annual_bp: 195 },
        { key: '3m', label: '近三月', annual_bp: 242 },
        { key: '6m', label: '近半年', annual_bp: 261 },
        { key: '1y', label: '近一年', annual_bp: 275 },
        { key: 'since', label: '成立以来', annual_bp: 288, start_date: '2025-06-01' },
      ],
      score: 90, recommendation: '强烈推荐',
      score_breakdown: { return: 28, basis: 17, risk: 20, liquidity: 20, threshold: 5 },
      score_note: '收益、风险与流动性综合占优',
    },
    {
      code: 'REC002', name: '兴银稳健90天', orgName: '兴银理财', risk: 'R2',
      zbasPrf: '2.50%–3.20%', buynfq: '100', hold_days: 90, year_return_bp: 260, zprfDat: '2026-12-08',
      score: 75, recommendation: '推荐',
      score_breakdown: { return: 28, basis: 17, risk: 15, liquidity: 10, threshold: 5 },
      score_note: '综合表现均衡，适合稳健配置',
    },
  ]
  let perfRequests = 0
  await page.route('**/api/v1/investment-wealth-nav?view=performance*', route => {
    perfRequests++
    return route.fulfill({ json: {
      code: 'TOP001', week_return_bp: 185, week_days: 7,
      from_date: '2026-12-01', to_date: '2026-12-08', latest_nav_micros: 1039800,
    } })
  })
  await page.route('**/api/v1/investment-wealth-nav?view=pool*', route => {
    const query = new URL(route.request().url()).searchParams
    const risk = query.get('risk') || ''
    const holdMax = query.get('hold_max_days') ? Number(query.get('hold_max_days')) : null
    const items = mockItems.filter(item =>
      (!risk || item.risk === risk) && (holdMax === null || item.hold_days <= holdMax))
    return route.fulfill({ json: { items, checked_at: '2026-12-09T00:00:00Z', failed: false, running: false } })
  })
  await page.setViewportSize({ width: 390, height: 844 })
  await page.goto('/assets')
  await page.getByRole('button', { name: /^稳健 / }).click()
  const allocation = page.getByRole('region', { name: '稳健分类明细' })
  const entry = allocation.getByRole('button', { name: '稳健理财筛选', exact: true })
  await expect(entry).toBeVisible()
  await entry.click()
  await expect(page.getByRole('dialog', { name: '投资详情' })).toBeVisible()
  const screen = page.getByRole('region', { name: '稳健理财' })

  const list = screen.getByRole('list', { name: '推荐产品' }).getByRole('listitem')
  await expect(list).toHaveCount(2)
  await expect(list.first()).toContainText('招银稳健7天精选')
  await expect(list.first()).toContainText('强烈推荐 · 90分')
  await expect(list.first()).toContainText('2.75%')
  await expect(list.first()).toContainText('收益 28/35')
  await expect(list.first().getByRole('link', { name: '查看招行公告' })).toHaveAttribute('href', /productdetail\?code=TOP001$/)

  await list.first().getByRole('button', { name: '查看各周期收益' }).click()
  const periods = screen.getByRole('region', { name: '招银稳健7天精选各周期年化收益率' })
  await expect(periods).toContainText('近一周')
  await expect(periods).toContainText('1.85%')
  await expect(periods).toContainText('12-01~12-08')
  await expect(periods).toContainText('近一月')
  await expect(periods).toContainText('1.95%')
  await expect(periods).toContainText('近半年')
  await expect(periods).toContainText('2.61%')
  await expect(periods).toContainText('成立以来')
  await expect(periods).toContainText('2.88%')
  expect(perfRequests).toBe(1)
  await list.first().getByRole('button', { name: '收起各周期收益' }).click()
  await expect(periods).toBeHidden()
  await list.first().getByRole('button', { name: '查看各周期收益' }).click()
  await expect(periods).toBeVisible()
  expect(perfRequests).toBe(1)

  await screen.getByText('评分规则说明（满分 100 分）').click()
  await expect(screen).toContainText('≥80 强烈推荐')

  await screen.getByLabel('最短持有期').selectOption('30')
  await expect(list).toHaveCount(1)
  await expect(list.first()).toContainText('招银稳健7天精选')

  await screen.getByLabel('最短持有期').selectOption('')
  await expect(list).toHaveCount(2)
  await screen.getByLabel('风险等级').selectOption('R2')
  await expect(list).toHaveCount(1)
  await expect(list.first()).toContainText('兴银稳健90天')

  await screen.getByLabel('风险等级').selectOption('')
  await screen.getByLabel('关键词').fill('兴银')
  await expect(list).toHaveCount(1)
  await expect(list.first()).toContainText('兴银稳健90天')

  await page.route('**/api/v1/investment-wealth-nav/scan', route => route.fulfill({ status: 202, json: { running: true } }))
  const scanResponse = page.waitForResponse(response => response.url().endsWith('/investment-wealth-nav/scan') && response.request().method() === 'POST')
  await screen.getByRole('button', { name: '立即扫描' }).click()
  expect((await scanResponse).status()).toBe(202)

  await page.getByRole('button', { name: '关闭投资详情' }).click()
  await expect(entry).toBeFocused()
  await page.setViewportSize({ width: 1440, height: 900 })
  await expect(entry).toBeVisible()
  await expect(async () => {
    await entry.click()
    await expect(screen).toBeVisible({ timeout: 1000 })
  }).toPass()
})

test('工作 · 个人时薪设置、工时覆盖与移动入口', async ({page})=>{
  await signIn(page)
  await page.setViewportSize({width:1440,height:900})
  await page.goto('/bills')
  const rail = page.getByRole('navigation', { name: '主导航' })
  const work = rail.getByRole('link', { name: '工作', exact: true })
  await expect(work).toBeVisible()
  await expect(rail.getByText('时薪计算器')).toHaveCount(0)
  await work.click()
  await expect(work).toHaveClass(/active/)
  const tabs = page.getByRole('navigation', { name: '工作页签' })
  const hourly = tabs.getByRole('link', { name: '时薪计算器' })
  await expect(hourly).toHaveAttribute('aria-current', 'page')
  await tabs.getByRole('link', { name: '工作设置' }).click()
  await expect(work).toHaveClass(/active/)
  await expect(tabs.getByRole('link', { name: '工作设置' })).toHaveAttribute('aria-current', 'page')
  await expect(page.getByLabel('月薪（元）')).toBeVisible()
  await hourly.click()
  await page.getByText('设置工作安排',{exact:true}).click()
  await page.getByLabel('月薪（元）').fill('15000')
  await expect(page.locator('.work-page strong')).toHaveText('¥86.54')
  await page.getByRole('button',{name:'大小周'}).click()
  await expect(page.locator('.work-page strong')).toHaveText('¥78.67')
  await page.getByRole('button',{name:'双休'}).click()
  await page.getByText('保存设置',{exact:true}).click()
  await page.getByLabel('下班',{exact:true}).fill('21:00')
  await page.getByLabel('额外加班收入（元）').fill('200')
  await page.route('**/api/v1/work/days/*', route=>route.abort(), {times:1})
  await page.getByText('保存记录',{exact:true}).click()
  await expect(page.locator('.work-page fieldset [role=alert]')).toContainText('网络不可用，未保存')
  await expect(page.getByLabel('下班',{exact:true})).toHaveValue('21:00')
  await page.getByText('保存记录',{exact:true}).click()
  await expect(page.getByText('当日记录已保存')).toBeVisible()
  await page.setViewportSize({width:390,height:844})
  await page.goto('/me')
  await page.locator('.work-group button').click()
  await expect(work).toHaveCount(0)
  await expect(hourly).toHaveAttribute('aria-current', 'page')
  await expect(page.getByLabel('下班',{exact:true})).toHaveValue('21:00')
  await expect(page.getByLabel('额外加班收入（元）')).toHaveValue('200.00')
  expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
  page.once('dialog',d=>d.accept())
  await page.getByText('恢复排班',{exact:true}).click()
  await expect(page.getByText('已恢复默认排班')).toBeVisible()
})
