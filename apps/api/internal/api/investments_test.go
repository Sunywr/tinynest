package api

import (
	"context"
	"net/url"
	"strings"
	"testing"
)

func TestInvestmentOverviewTotalsAndIsolation(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	ctx := context.Background()

	var householdID string
	if err := database.QueryRowContext(ctx, `SELECT id FROM households LIMIT 1`).Scan(&householdID); err != nil {
		t.Fatal(err)
	}
	memberID := newID("mem")
	if _, err := database.ExecContext(ctx,
		`INSERT INTO household_members(id,household_id,name) VALUES(?,?,?)`, memberID, householdID, "爸爸"); err != nil {
		t.Fatal(err)
	}

	secID := newID("inv")
	wealthID := newID("inv")
	if _, err := database.ExecContext(ctx, `INSERT INTO investment_accounts
		(id,household_id,kind,name,institution,owner_member_id,cash_minor,dividends_minor)
		VALUES(?,?,?,?,?,?,?,?)`,
		secID, householdID, "security", "证券账户", "测试证券", memberID, 500000, 10000); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `INSERT INTO investment_accounts
		(id,household_id,kind,name,institution,owner_member_id,cash_minor,dividends_minor)
		VALUES(?,?,?,?,?,?,?,?)`,
		wealthID, householdID, "wealth", "理财账户", "", memberID, 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `INSERT INTO investment_holdings
		(id,household_id,account_id,symbol,name,asset_class,asset_label,quantity_micros,price_micros,
		 cost_minor,market_value_minor,unrealized_pnl_minor,dividends_minor,last_trade_on,
		 last_trade_pnl_minor,last_trade_return_bp)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		newID("hold"), householdID, secID, "600900", "长江电力", "stock", "股票", 1000000, 120000,
		100000, 120000, 20000, 5000, "2026-11-01", 1000, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `INSERT INTO investment_holdings
		(id,household_id,account_id,symbol,name,asset_class,asset_label,quantity_micros,price_micros,
		 cost_minor,market_value_minor,unrealized_pnl_minor,dividends_minor)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		"wealth-test", householdID, wealthID, "133042A", "招银理财", "wealth", "理财", 0, 0,
		50000, 40000, -10000, 0); err != nil {
		t.Fatal(err)
	}

	if _, err := database.ExecContext(ctx, `INSERT INTO investment_annual_returns
		(holding_id,observed_on,annual_return_bp) VALUES ('wealth-test','2026-11-21',-85),
		('wealth-test','2026-11-20',140), ('wealth-test','2026-01-01',900)`); err != nil {
		t.Fatal(err)
	}

	// A different household must never leak into the projection.
	otherHousehold := newID("hh")
	if _, err := database.ExecContext(ctx, `INSERT INTO households(id,name) VALUES(?,?)`, otherHousehold, "其他家庭"); err != nil {
		t.Fatal(err)
	}
	otherAccount := newID("inv")
	if _, err := database.ExecContext(ctx, `INSERT INTO investment_accounts
		(id,household_id,kind,name,cash_minor) VALUES(?,?,?,?,?)`,
		otherAccount, otherHousehold, "security", "别人的证券", 999999); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `INSERT INTO investment_holdings
		(id,household_id,account_id,symbol,name,asset_class,asset_label,cost_minor,market_value_minor)
		VALUES(?,?,?,?,?,?,?,?,?)`,
		newID("hold"), otherHousehold, otherAccount, "000001", "别人持仓", "stock", "股票", 1, 999999); err != nil {
		t.Fatal(err)
	}

	body := c.mustOK("GET", "/api/v1/accounts?include=investments", nil)
	inv, ok := body["investments"].(map[string]any)
	if !ok {
		t.Fatalf("missing investments projection: %v", body)
	}
	if got := number(inv["account_count"]); got != 2 {
		t.Fatalf("account_count = %d, want 2", got)
	}
	if got := number(inv["holding_count"]); got != 2 {
		t.Fatalf("holding_count = %d, want 2", got)
	}
	if got := number(inv["total_cash_minor"]); got != 500000 {
		t.Fatalf("total_cash_minor = %d, want 500000", got)
	}
	if got := number(inv["total_holdings_value_minor"]); got != 160000 {
		t.Fatalf("total_holdings_value_minor = %d, want 160000", got)
	}
	if got := number(inv["total_market_value_minor"]); got != 660000 {
		t.Fatalf("total_market_value_minor = %d, want 660000", got)
	}
	if got := number(inv["total_cost_minor"]); got != 150000 {
		t.Fatalf("total_cost_minor = %d, want 150000", got)
	}
	if got := number(inv["total_unrealized_pnl_minor"]); got != 10000 {
		t.Fatalf("total_unrealized_pnl_minor = %d, want 10000", got)
	}
	if got := number(inv["total_dividends_minor"]); got != 10000 {
		t.Fatalf("total_dividends_minor = %d, want 10000", got)
	}
	if got := number(inv["total_return_minor"]); got != 20000 {
		t.Fatalf("total_return_minor = %d, want 20000", got)
	}
	if got := number(inv["total_return_bp"]); got != 1333 {
		t.Fatalf("total_return_bp = %d, want 1333", got)
	}
	if got := number(inv["total_dividend_yield_bp"]); got != 666 {
		t.Fatalf("total_dividend_yield_bp = %d, want 666", got)
	}
	if got := number(inv["total_market_value_minor"]); got == 999999+660000 {
		t.Fatal("other household leaked into the totals")
	}

	accounts, _ := inv["accounts"].([]any)
	if len(accounts) != 2 {
		t.Fatalf("accounts = %v, want 2", accounts)
	}
	sec := accounts[0].(map[string]any)
	if sec["name"] != "证券账户" {
		t.Fatalf("accounts[0] = %v, want security account first", sec)
	}
	if got := number(sec["market_value_minor"]); got != 620000 {
		t.Fatalf("security market value = %d, want 620000", got)
	}
	if got := number(sec["return_bp"]); got != 3000 {
		t.Fatalf("security return_bp = %d, want 3000", got)
	}
	if got := number(sec["dividend_yield_bp"]); got != 1000 {
		t.Fatalf("security dividend yield = %d, want 1000", got)
	}
	holdings, _ := sec["holdings"].([]any)
	if len(holdings) != 1 {
		t.Fatalf("security holdings = %v, want 1", holdings)
	}
	holding := holdings[0].(map[string]any)
	if got := number(holding["total_return_minor"]); got != 25000 {
		t.Fatalf("holding total return = %d, want 25000", got)
	}
	if got := number(holding["total_return_bp"]); got != 2500 {
		t.Fatalf("holding total return bp = %d, want 2500", got)
	}
	if holding["last_trade_on"] != "2026-11-01" {
		t.Fatalf("last_trade_on = %v", holding["last_trade_on"])
	}

	if _, present := holding["annual_returns"]; present {
		t.Fatal("security holding should not have annual returns")
	}
	wealth := accounts[1].(map[string]any)["holdings"].([]any)[0].(map[string]any)
	points := wealth["annual_returns"].([]any)
	if len(points) != 2 || points[0].(map[string]any)["on"] != "2026-11-20" ||
		number(points[1].(map[string]any)["bp"]) != -85 {
		t.Fatalf("unexpected annual trend: %v", points)
	}

	byKind, _ := inv["by_kind"].([]any)
	if len(byKind) != 2 {
		t.Fatalf("by_kind = %v, want 2", byKind)
	}
	top, _ := inv["top_holdings"].([]any)
	if len(top) != 2 {
		t.Fatalf("top_holdings = %v, want 2", top)
	}
	if top[0].(map[string]any)["symbol"] != "600900" {
		t.Fatalf("top holding order = %v, want 600900 first", top)
	}

	// Combined projections stay backward compatible.
	combined := c.mustOK("GET", "/api/v1/accounts?include=credit_debt,investments", nil)
	if _, ok := combined["credit_debt"]; !ok {
		t.Fatalf("combined include missing credit_debt: %v", combined)
	}
	if _, ok := combined["investments"]; !ok {
		t.Fatalf("combined include missing investments: %v", combined)
	}
	code, out := c.do("GET", "/api/v1/accounts?include=unknown", nil)
	if code != 400 {
		t.Fatalf("unknown include => %d %v, want 400", code, out)
	}
}

func TestInvestmentOverviewUsesHoldingDividendsForMissingAccountTotal(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	ctx := context.Background()
	if _, err := database.ExecContext(ctx, `INSERT INTO investment_accounts(id,household_id,kind,name)
		SELECT 'div-account',id,'security','证券' FROM households`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `INSERT INTO investment_holdings
		(id,household_id,account_id,symbol,name,asset_class,dividends_minor)
		SELECT 'div-holding',household_id,id,'600900','长江电力','stock',12345 FROM investment_accounts`); err != nil {
		t.Fatal(err)
	}
	body := c.mustOK("GET", "/api/v1/accounts?include=investments", nil)
	inv := body["investments"].(map[string]any)
	if got := number(inv["total_dividends_minor"]); got != 12345 {
		t.Fatalf("total_dividends_minor = %d, want 12345", got)
	}
	if _, err := database.ExecContext(ctx, `INSERT INTO investment_history
		(household_id,source_id,account_id,occurred_on,kind,amount_minor,note,dividend_holding_id)
		SELECT household_id,1,account_id,'2026-01-21','dividend',20000,'[股息差别税:10.00]',id
		FROM investment_holdings WHERE id='div-holding'`); err != nil {
		t.Fatal(err)
	}
	body = c.mustOK("GET", "/api/v1/accounts?include=investments", nil)
	inv = body["investments"].(map[string]any)
	if got := number(inv["total_dividends_minor"]); got != 19000 {
		t.Fatalf("total_dividends_minor with linked PFM history = %d, want 19000", got)
	}
}

func TestInvestmentOverviewPaginate(t *testing.T) {
	for _, ascending := range []bool{false, true} {
		for page := 1; page <= 2; page++ {
			overview := investmentOverviewDTO{HoldingCount: 7, TotalDividendsMinor: 123}
			account := investmentAccountDTO{ID: "account"}
			for rate := int64(-3); rate <= 3; rate++ {
				account.Holdings = append(account.Holdings, investmentHoldingDTO{TotalReturnBP: rate})
			}
			overview.Accounts = []investmentAccountDTO{account}
			order := "desc"
			if ascending {
				order = "asc"
			}
			overview.paginate(page, order)
			items := *overview.PageItems
			wantCount := 5
			if page == 2 {
				wantCount = 2
			}
			if len(items) != wantCount || overview.Page != page || len(overview.Accounts[0].Holdings) != 0 ||
				overview.HoldingCount != 7 || overview.TotalDividendsMinor != 123 {
				t.Fatalf("unexpected page, count or totals: %+v", overview)
			}
			for index, item := range items {
				want := int64(3 - (page-1)*5 - index)
				if ascending {
					want = -want
				}
				if item.Holding.TotalReturnBP != want || item.AccountID != "account" {
					t.Fatalf("page %d ascending %t item %d = %+v, want rate %d", page, ascending, index, item, want)
				}
			}
		}
	}
}

func TestInvestmentDividendReminderPersistsUntilConfirmation(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	ctx := context.Background()
	for _, query := range []string{
		`INSERT INTO investment_accounts(id,household_id,kind,name) SELECT 'div-a',id,'security','证券' FROM households`,
		`INSERT INTO investment_holdings(id,household_id,account_id,symbol,name,status)
		 SELECT 'div-h',household_id,id,'601939','建设银行','closed' FROM investment_accounts`,
		`INSERT INTO investment_dividend_reminders(household_id,id,account_id,holding_id,record_on,payable_on,expected_minor)
		 SELECT household_id,'pfm-dividend-123',account_id,id,'2026-11-01','2026-11-02',500 FROM investment_holdings`,
	} {
		if _, err := database.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	path := "/api/v1/accounts?include=investments&investment_page=1"
	for i := 0; i < 2; i++ {
		inv := c.mustOK("GET", path, nil)["investments"].(map[string]any)
		if len(inv["dividend_reminders"].([]any)) != 1 {
			t.Fatalf("missing reminder: %v", inv)
		}
	}
	for i := 0; i < 2; i++ {
		c.mustOK("POST", "/api/v1/investment-operations", investmentOperationInput{
			ID: "pfm-dividend-123", AccountID: "div-a", HoldingID: "div-h", Action: "dividend", On: "2026-11-02", Amount: 450, DividendReminder: true,
		})
	}
	inv := c.mustOK("GET", path, nil)["investments"].(map[string]any)
	if inv["dividend_reminders"] != nil || number(inv["total_dividends_minor"]) != 450 {
		t.Fatalf("unexpected projection: %v", inv)
	}
}

func TestManualDividendYieldDoesNotReplaceRecordedYield(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	for _, query := range []string{
		`INSERT INTO investment_accounts(id,household_id,kind,name) SELECT 'yield-a',id,'security','证券' FROM households`,
		`INSERT INTO investment_holdings(id,household_id,account_id,symbol,name,cost_minor,dividends_minor)
		  SELECT 'yield-h',household_id,id,'600900','长江电力',10000,321 FROM investment_accounts`,
	} {
		if _, err := database.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	path := "/api/v1/investment-holdings/yield-h/dividend-yield"
	for _, manual := range []any{325, 0, nil} {
		c.mustOK("PUT", path, map[string]any{"yield_bp": manual})
		projected := c.mustOK("GET", "/api/v1/accounts?include=investments&investment_page=1", nil)["investments"].(map[string]any)
		holding := projected["page_items"].([]any)[0].(map[string]any)["holding"].(map[string]any)
		if number(holding["dividend_yield_bp"]) != 321 || (manual == nil) != (holding["manual_dividend_yield_bp"] == nil) {
			t.Fatalf("unexpected rates: %+v", holding)
		}
		if expected, ok := manual.(int); ok && number(holding["manual_dividend_yield_bp"]) != int64(expected) {
			t.Fatalf("manual yield mismatch: %+v", holding)
		}
	}
}

func TestInvestmentOverviewSortByDividendYield(t *testing.T) {
	low, high := int64(150), int64(300)
	overview := investmentOverviewDTO{HoldingCount: 3, Accounts: []investmentAccountDTO{{Holdings: []investmentHoldingDTO{
		{ID: "missing", TotalReturnBP: 900},
		{ID: "low", TotalReturnBP: 800, RecordedDividendYieldBP: &low},
		{ID: "high", TotalReturnBP: 100, RecordedDividendYieldBP: &high},
	}}}}
	overview.paginate(1, "dividend_desc")
	items := *overview.PageItems
	if items[0].Holding.ID != "high" || items[1].Holding.ID != "low" || items[2].Holding.ID != "missing" {
		t.Fatalf("unexpected dividend order: %+v", items)
	}
}

func TestInvestmentOverviewSearchFilter(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	for _, query := range []string{
		`INSERT INTO investment_accounts(id,household_id,kind,name) SELECT 'search-sec',id,'security','证券账户' FROM households`,
		`INSERT INTO investment_accounts(id,household_id,kind,name) SELECT 'search-wealth',id,'wealth','理财账户' FROM households`,
		`INSERT INTO investment_holdings(id,household_id,account_id,symbol,name,asset_class,asset_label,quantity_micros,price_micros,cost_minor,market_value_minor,unrealized_pnl_minor)
		 SELECT 'search-h1',id,'search-sec','600900','长江电力','stock','股票',1000000,100000,100000,100000,0 FROM households`,
		`INSERT INTO investment_holdings(id,household_id,account_id,symbol,name,asset_class,asset_label,quantity_micros,price_micros,cost_minor,market_value_minor,unrealized_pnl_minor)
		 SELECT 'search-h2',id,'search-wealth','133042A','招银理财','wealth','理财',0,0,50000,50000,0 FROM households`,
	} {
		if _, err := database.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	overview := func(search string) map[string]any {
		return c.mustOK("GET", "/api/v1/accounts?include=investments&investment_page=1&investment_q="+url.QueryEscape(search), nil)["investments"].(map[string]any)
	}
	for _, search := range []string{"长江", "6009"} {
		inv := overview(search)
		items := inv["page_items"].([]any)
		if len(items) != 1 || number(inv["holding_count"]) != 1 ||
			items[0].(map[string]any)["holding"].(map[string]any)["id"] != "search-h1" {
			t.Fatalf("search %q => %v", search, inv)
		}
	}
	inv := overview("理财")
	if len(inv["accounts"].([]any)) != 1 || len(inv["page_items"].([]any)) != 1 {
		t.Fatalf("account/holding name search => %v", inv)
	}
	if code, _ := c.do("GET", "/api/v1/accounts?include=investments&investment_q="+url.QueryEscape("不存在"), nil); code != 200 {
		t.Fatalf("empty search failed: %d", code)
	}
	code, out := c.do("GET", "/api/v1/accounts?include=investments&investment_q="+url.QueryEscape(strings.Repeat("长", 51)), nil)
	if code != 400 || out["error"].(map[string]any)["message"] != "投资搜索词过长" {
		t.Fatalf("long search => %d %v", code, out)
	}
}
