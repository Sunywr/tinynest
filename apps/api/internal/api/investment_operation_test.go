package api

import (
	"context"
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
