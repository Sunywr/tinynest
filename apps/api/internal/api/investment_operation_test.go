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
	if err := database.QueryRowContext(ctx, "SELECT cash_minor FROM investment_accounts WHERE id='inv-security'").Scan(&cashMinor); err != nil || cashMinor != 100_000 {
		t.Fatalf("broker cash %d: %v", cashMinor, err)
	}
	if err := database.QueryRowContext(ctx, "SELECT COUNT(*) FROM investment_operations").Scan(&count); err != nil || count != 2 {
		t.Fatalf("operations %d: %v", count, err)
	}
	if actual := number(c.mustOK("GET", "/api/v1/accounts/"+cash, nil)["balance_minor"]); actual != 100_000 {
		t.Fatalf("ledger cash %d", actual)
	}
}
