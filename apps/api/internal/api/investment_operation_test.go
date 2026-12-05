package api

import (
	"context"
	"database/sql"
	"testing"
)

func TestInvestmentOperationCashAndReplay(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	ctx := context.Background()
	var household string
	if err := database.QueryRowContext(ctx, "SELECT id FROM households").Scan(&household); err != nil {
		t.Fatal(err)
	}
	for id, kind := range map[string]string{"inv-security": "security", "inv-wealth": "wealth"} {
		if _, err := database.ExecContext(ctx, "INSERT INTO investment_accounts(id,household_id,kind,name,cash_minor) VALUES(?,?,?,?,?)", id, household, kind, id, 200_000); err != nil {
			t.Fatal(err)
		}
	}
	cash := c.mustOK("POST", "/api/v1/accounts", map[string]any{"name": "现金", "kind": "cash", "opening_minor": 200_000})["id"].(string)
	for _, kind := range []string{"security", "wealth"} {
		account := "inv-" + kind
		body := map[string]any{"id": "operation-" + kind, "account_id": account, "action": "open", "symbol": "TEST", "name": "测试", "occurred_on": "2026-11-01", "quantity_micros": 100_000_000, "amount_minor": 100_000}
		if kind == "wealth" {
			body["cash_account_id"] = cash
		}
		c.mustOK("POST", "/api/v1/investment-operations", body)
		c.mustOK("POST", "/api/v1/investment-operations", body)
	}
	var cashMinor, count int
	if err := database.QueryRowContext(ctx, "SELECT cash_minor FROM investment_accounts WHERE id='inv-security'").Scan(&cashMinor); err != nil || cashMinor != 99_500 {
		t.Fatalf("broker cash %d: %v", cashMinor, err)
	}
	if err := database.QueryRowContext(ctx, "SELECT COUNT(*) FROM investment_operations").Scan(&count); err != nil || count != 2 {
		t.Fatalf("operations %d: %v", count, err)
	}
	if actual := number(c.mustOK("GET", "/api/v1/accounts/"+cash, nil)["balance_minor"]); actual != 99_500 {
		t.Fatalf("ledger cash %d", actual)
	}
	if err := database.QueryRowContext(ctx, "SELECT COUNT(*) FROM transactions WHERE type='expense' AND amount_minor=500").Scan(&count); err != nil || count != 2 {
		t.Fatalf("fee transactions %d: %v", count, err)
	}
	if actual := investmentTradeFee("sell", 2_000_000); actual != 600 {
		t.Fatalf("sell fee %d, want 600", actual)
	}

}

func TestWealthOpeningTerms(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	if _, err := database.Exec("INSERT INTO investment_accounts(id,household_id,kind,name) SELECT 'wealth-open',id,'wealth','Wealth' FROM households"); err != nil {
		t.Fatal(err)
	}
	cash := c.mustOK("POST", "/api/v1/accounts", map[string]any{"name": "Cash", "kind": "cash", "opening_minor": 200000})["id"].(string)
	body := map[string]any{"id": "custom-open", "account_id": "wealth-open", "symbol": "FUND", "name": "Fund", "occurred_on": "2026-11-01", "quantity_micros": 100000000, "amount_minor": 10000, "action": "open", "cash_account_id": cash, "trade_fee_rate_ppm": 0, "valuation_price_micros": 1234567}
	path := "/api/v1/investment-operations"
	c.mustOK("POST", path, body)
	c.mustOK("POST", path, body)
	var holding string
	var rate sql.NullInt64
	var price, value int64
	if err := database.QueryRow("SELECT id,trade_fee_rate_ppm,price_micros,market_value_minor FROM investment_holdings WHERE account_id='wealth-open'").Scan(&holding, &rate, &price, &value); err != nil {
		t.Fatal(err)
	}
	if !rate.Valid || rate.Int64 != 0 || price != 1234567 || value != 12346 {
		t.Fatalf("opening rate=%v price=%d value=%d", rate, price, value)
	}
	if got := number(c.mustOK("GET", "/api/v1/accounts/"+cash, nil)["balance_minor"]); got != 190000 {
		t.Fatalf("balance after zero-fee opening: %d", got)
	}
	delete(body, "trade_fee_rate_ppm")
	delete(body, "valuation_price_micros")
	body["id"], body["holding_id"], body["replaces_id"], body["amount_minor"] = "correct-open", holding, "custom-open", 10100
	c.mustOK("POST", path, body)
	if err := database.QueryRow("SELECT price_micros FROM investment_holdings WHERE id=?", holding).Scan(&price); err != nil || price != 1234567 {
		t.Fatalf("opening correction changed the quote: %d, %v", price, err)
	}
}

func TestHoldingTradeFeeOverride(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	if _, err := database.Exec("INSERT INTO investment_accounts(id,household_id,kind,name) SELECT 'wealth-fees',id,'wealth','Wealth' FROM households"); err != nil {
		t.Fatal(err)
	}
	cash := c.mustOK("POST", "/api/v1/accounts", map[string]any{"name": "Cash", "kind": "cash", "opening_minor": 200000})["id"].(string)
	body := map[string]any{"id": "fee-open", "account_id": "wealth-fees", "symbol": "FUND", "name": "Fund", "occurred_on": "2026-11-01", "quantity_micros": 1000000, "amount_minor": 10000, "action": "open", "cash_account_id": cash}
	c.mustOK("POST", "/api/v1/investment-operations", body)
	var holding string
	if err := database.QueryRow("SELECT id FROM investment_holdings WHERE account_id='wealth-fees'").Scan(&holding); err != nil {
		t.Fatal(err)
	}
	prefix := "/api/v1/investment-holdings/" + holding
	c.mustOK("PUT", prefix+"/trade-fee", map[string]any{"rate_ppm": 1234})
	body["action"], body["holding_id"], body["id"] = "buy", holding, "fee-buy"
	c.mustOK("POST", "/api/v1/investment-operations", body)
	c.mustOK("PUT", prefix+"/trade-fee", map[string]any{"rate_ppm": 0})
	data := c.mustOK("GET", prefix+"/operations?page=1", nil)
	detail := data["holding"].(map[string]any)
	item := data["items"].([]any)[0].(map[string]any)
	if detail["trade_fee_rate_ppm"] != float64(0) || number(item["cash_minor"]) != -10012 || number(item["gross_amount_minor"]) != 10000 || item["trade_fee_rate_ppm"] != float64(1234) {
		t.Fatalf("fee and gross: %v %v", detail, item)
	}
	body["id"], body["replaces_id"], body["amount_minor"] = "fee-replace", "fee-buy", 20000
	c.mustOK("POST", "/api/v1/investment-operations", body)
	delete(body, "replaces_id")
	body["id"], body["amount_minor"] = "fee-zero", 10000
	c.mustOK("POST", "/api/v1/investment-operations", body)
	balance := func() int64 { return number(c.mustOK("GET", "/api/v1/accounts/"+cash, nil)["balance_minor"]) }
	if got := balance(); got != 159475 {
		t.Fatalf("balance after replacement and zero fee: %d", got)
	}
	c.mustOK("DELETE", "/api/v1/investment-operations/fee-zero", nil)
	if got := balance(); got != 169475 {
		t.Fatalf("balance after deleting zero-fee trade: %d", got)
	}
	c.mustOK("PUT", prefix+"/trade-fee", map[string]any{"rate_ppm": nil})
	if status, _ := c.do("PUT", prefix+"/trade-fee", map[string]any{"rate_ppm": -1}); status != 400 {
		t.Fatalf("negative rate status %d", status)
	}
}

func TestReplaceEarlierInvestmentTrade(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer ts.Close()
	defer database.Close()
	if _, err := database.Exec("INSERT INTO investment_accounts(id,household_id,kind,name) SELECT 'hist',id,'wealth','Fund' FROM households"); err != nil {
		t.Fatal(err)
	}
	cash := c.mustOK("POST", "/api/v1/accounts", map[string]any{"name": "Cash", "kind": "cash", "opening_minor": 100000})["id"].(string)
	trade := map[string]any{"id": "original", "account_id": "hist", "action": "open", "symbol": "007466", "name": "Fund", "occurred_on": "2026-11-01", "quantity_micros": 2000000, "amount_minor": 10000, "cash_account_id": cash}
	c.mustOK("POST", "/api/v1/investment-operations", trade)
	var id string
	if err := database.QueryRow("SELECT id FROM investment_holdings WHERE account_id='hist'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	c.mustOK("PUT", "/api/v1/investment-holdings/"+id+"/trade-fee", map[string]any{"rate_ppm": 0})
	c.mustOK("POST", "/api/v1/investment-operations", map[string]any{"id": "later", "account_id": "hist", "holding_id": id, "action": "buy", "occurred_on": "2026-11-02", "quantity_micros": 1000000, "amount_minor": 7000, "cash_account_id": cash})
	var laterEntry string
	if err := database.QueryRow("SELECT entry_id FROM investment_operations WHERE id='later'").Scan(&laterEntry); err != nil {
		t.Fatal(err)
	}
	trade["id"], trade["replaces_id"], trade["holding_id"], trade["quantity_micros"], trade["amount_minor"] = "corrected", "original", id, 3000000, 11000
	c.mustOK("POST", "/api/v1/investment-operations", trade)
	c.mustOK("POST", "/api/v1/investment-operations", trade)
	if got := number(c.mustOK("GET", "/api/v1/accounts/"+cash, nil)["balance_minor"]); got != 81500 {
		t.Fatalf("cash after historical correction = %d", got)
	}
	var settledEntry, entryStatus string
	if err := database.QueryRow(`SELECT o.entry_id,e.status FROM investment_operations o
        JOIN journal_entries e ON e.id=o.entry_id WHERE o.id='later'`).Scan(&settledEntry, &entryStatus); err != nil ||
		settledEntry != laterEntry || entryStatus != "posted" {
		t.Fatalf("later settlement changed: %s %s %v", settledEntry, entryStatus, err)
	}

	result := c.mustOK("GET", "/api/v1/investment-holdings/"+id+"/operations?page=1", nil)
	holding := result["holding"].(map[string]any)
	items := result["items"].([]any)
	if len(items) != 2 || number(holding["quantity_micros"]) != 4000000 || number(holding["net_cost_minor"]) != 18500 ||
		items[0].(map[string]any)["id"] != "later" || items[1].(map[string]any)["editable"] != true {
		t.Fatalf("incorrect replay: %v", result)
	}
}

func TestReplaceEarlierInvestmentDividend(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer ts.Close()
	defer database.Close()
	for _, statement := range []string{
		"INSERT INTO investment_accounts(id,household_id,kind,name) SELECT 'import-fund',id,'wealth','Fund' FROM households",
		"INSERT INTO investment_holdings(id,household_id,account_id,symbol,name,quantity_micros,cost_minor,price_micros,dividends_minor) SELECT 'fund-holding',id,'import-fund','007466','Fund',2000000,20000,100000000,300 FROM households",
	} {
		if _, err := database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	base := map[string]any{"account_id": "import-fund", "holding_id": "fund-holding", "action": "dividend", "id": "old-dividend", "occurred_on": "2026-11-01", "amount_minor": 500}
	c.mustOK("POST", "/api/v1/investment-operations", base)
	c.mustOK("POST", "/api/v1/investment-operations", map[string]any{"account_id": "import-fund", "holding_id": "fund-holding", "action": "buy", "id": "later-buy", "occurred_on": "2026-11-02", "amount_minor": 10000, "quantity_micros": 1000000})
	base["id"], base["replaces_id"], base["amount_minor"] = "new-dividend", "old-dividend", 600
	c.mustOK("POST", "/api/v1/investment-operations", base)
	h := c.mustOK("GET", "/api/v1/investment-holdings/fund-holding/operations", nil)["holding"].(map[string]any)
	if number(h["net_cost_minor"]) != 29600 || number(h["dividends_minor"]) != 900 {
		t.Fatalf("wrong imported position after historical dividend correction: %v", h)
	}
}

func TestReconcileWealthPositionWithoutCashMovement(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer ts.Close()
	defer database.Close()
	for _, statement := range []string{
		"INSERT INTO investment_accounts(id,household_id,kind,name) SELECT 'reconcile-fund',id,'wealth','Fund' FROM households",
		"INSERT INTO investment_holdings(id,household_id,account_id,symbol,name,quantity_micros,cost_minor,price_micros) SELECT 'reconcile-holding',id,'reconcile-fund','007466','Fund',4927172700,816579,1691800 FROM households",
		"INSERT INTO investment_history(household_id,source_id,account_id,occurred_on,kind,amount_minor,note,dividend_holding_id) SELECT id,1,'reconcile-fund','2026-11-05','wealth',555,'','reconcile-holding' FROM households",
	} {
		if _, err := database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	path := "/api/v1/investment-operations"
	body := map[string]any{"id": "reconcile-007466", "account_id": "reconcile-fund", "holding_id": "reconcile-holding", "action": "reconcile", "occurred_on": "2026-11-15", "quantity_micros": 5263610000, "valuation_price_micros": 1692500, "amount_minor": 872326}
	c.mustOK("POST", path, body)
	c.mustOK("POST", path, body)
	read := func() map[string]any {
		return c.mustOK("GET", "/api/v1/investment-holdings/reconcile-holding/operations", nil)
	}
	result := read()
	h := result["holding"].(map[string]any)
	if len(result["items"].([]any)) != 2 || number(h["quantity_micros"]) != 5263610000 || number(h["net_cost_minor"]) != 872326 || number(h["market_value_minor"]) != 890866 {
		t.Fatalf("incorrect reconciled valuation: %v", result)
	}
	overview := c.mustOK("GET", "/api/v1/accounts?include=investments&investment_page=1", nil)["investments"].(map[string]any)
	item := overview["page_items"].([]any)[0].(map[string]any)["holding"].(map[string]any)
	if number(item["total_return_minor"]) != 18540 || number(item["total_return_bp"]) != 212 {
		t.Fatalf("corrected cost basis and imported dividends were counted together: %v", item)
	}
	if _, err := database.Exec(`INSERT INTO investment_holdings(id,household_id,account_id,symbol,name,quantity_micros,market_value_minor)
        SELECT 'different-wealth',id,'reconcile-fund','OTHER','Other',1000000,999999 FROM households`); err != nil {
		t.Fatal(err)
	}
	filtered := c.mustOK("GET", "/api/v1/accounts?include=investments&investment_page=1&investment_q=007466", nil)["investments"].(map[string]any)
	filteredItem := filtered["page_items"].([]any)[0].(map[string]any)["holding"].(map[string]any)
	if number(filteredItem["total_return_minor"]) != 18540 || number(filteredItem["total_return_bp"]) != 212 {
		t.Fatalf("search lost reconciled cost basis: %v", filteredItem)
	}

	var entries int
	if err := database.QueryRow("SELECT COUNT(*) FROM journal_entries").Scan(&entries); err != nil || entries != 0 {
		t.Fatalf("reconciliation wrote journal entries: %d %v", entries, err)
	}
	c.mustOK("DELETE", path+"/reconcile-007466", nil)
	h = read()["holding"].(map[string]any)
	if number(h["quantity_micros"]) != 4927172700 || number(h["price_micros"]) != 1691800 || number(h["net_cost_minor"]) != 816579 {
		t.Fatalf("incorrect restored valuation: %v", h)
	}
}

func TestSellFullWealthPosition(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer ts.Close()
	defer database.Close()
	for _, statement := range []string{
		"INSERT INTO investment_accounts(id,household_id,kind,name) SELECT 'redeem-fund',id,'wealth','Fund' FROM households",
		"INSERT INTO investment_holdings(id,household_id,account_id,symbol,name,quantity_micros,cost_minor,price_micros) SELECT 'redeem-holding',id,'redeem-fund','XY040227','Fund',58391890000,6000000,1032040 FROM households",
	} {
		if _, err := database.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	path := "/api/v1/investment-operations"
	trade := map[string]any{"id": "full-redemption", "account_id": "redeem-fund", "holding_id": "redeem-holding", "action": "sell", "occurred_on": "2026-09-16", "quantity_micros": 58391890001, "amount_minor": 6010277}
	if status, _ := c.do("POST", path, trade); status != 400 {
		t.Fatalf("oversell returned %d", status)
	}
	trade["quantity_micros"] = 58391890000
	c.mustOK("POST", path, trade)
	c.mustOK("POST", path, trade)
	historyPath := "/api/v1/investment-holdings/redeem-holding/operations"
	data := c.mustOK("GET", historyPath, nil)
	h := data["holding"].(map[string]any)
	items := data["items"].([]any)
	if len(items) != 1 || h["status"] != "closed" || number(h["quantity_micros"]) != 0 ||
		number(items[0].(map[string]any)["cash_minor"]) != 6008474 {
		t.Fatalf("wrong full redemption result: %v", data)
	}
	c.mustOK("POST", path, map[string]any{"id": "reopen-after-sale", "account_id": "redeem-fund", "symbol": "XY040227", "name": "Fund", "action": "open", "occurred_on": "2026-09-17", "quantity_micros": 1000000, "amount_minor": 1000})
	c.mustOK("DELETE", path+"/reopen-after-sale", nil)
	if h := c.mustOK("GET", historyPath, nil)["holding"].(map[string]any); h["status"] != "closed" {
		t.Fatalf("full redemption status lost after reversing reopen: %v", h)
	}
	c.mustOK("DELETE", path+"/full-redemption", nil)
	h = c.mustOK("GET", historyPath, nil)["holding"].(map[string]any)
	if h["status"] != "active" || number(h["quantity_micros"]) != 58391890000 || number(h["net_cost_minor"]) != 6000000 {
		t.Fatalf("wrong position after undoing sale: %v", h)
	}
}
