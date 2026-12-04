package api

import (
	"context"
	"testing"
)

func TestInvestmentTransferMovesCashWithoutChangingNetWorth(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	ctx := context.Background()
	for _, kind := range []string{"security", "wealth"} {
		if _, err := database.ExecContext(ctx, `INSERT INTO investment_accounts(id,household_id,kind,name,cash_minor)
			SELECT ?, id, ?, ?, 10000 FROM households LIMIT 1`, kind, kind, kind); err != nil {
			t.Fatal(err)
		}
	}
	cash := c.mustOK("POST", "/api/v1/accounts", map[string]any{"name": "银行", "kind": "cash", "opening_minor": 20000})["id"].(string)
	path := "/api/v1/investment-transfers"
	in := investmentTransferInput{ID: "deposit-1", InvestmentID: "security", CashID: cash, Direction: "deposit", On: "2026-11-01", Amount: 1500}
	first := c.mustOK("POST", path, in)["id"]
	if c.mustOK("POST", path, in)["id"] != first {
		t.Fatal("replay returned a different journal ID")
	}
	in.Amount++
	if status, body := c.do("POST", path, in); status != 409 {
		t.Fatalf("changed replay: %d %s", status, body)
	}
	in.ID, in.InvestmentID, in.Direction, in.Amount = "withdraw-1", "wealth", "withdraw", 500
	c.mustOK("POST", path, in)
	if got := number(c.mustOK("GET", "/api/v1/accounts/"+cash, nil)["balance_minor"]); got != 19000 {
		t.Fatalf("cash = %d", got)
	}
	overview := c.mustOK("GET", "/api/v1/accounts?include=investments&investment_history_page=1", nil)["investments"].(map[string]any)
	if got := number(overview["total_cash_minor"]); got != 21000 {
		t.Fatalf("investment cash = %d", got)
	}
	if items := overview["history"].([]any); len(items) != 2 {
		t.Fatalf("investment history = %v", items)
	}
	var transfers, pnlLines int
	if err := database.QueryRowContext(ctx, `SELECT COUNT(*),COUNT(CASE WHEN l.account_code LIKE '4010:%' OR l.account_code LIKE '5010:%' THEN 1 END)
		FROM journal_lines l JOIN journal_entries e ON e.id=l.entry_id WHERE e.biz_type='investment_transfer'`).Scan(&transfers, &pnlLines); err != nil || transfers != 4 || pnlLines != 0 {
		t.Fatalf("transfer lines=%d income or expense lines=%d error=%v", transfers, pnlLines, err)
	}
	if _, err := database.ExecContext(ctx, "UPDATE investment_accounts SET status='disabled' WHERE id='wealth'"); err != nil {
		t.Fatal(err)
	}
	in.ID = "disabled-account"
	if status, body := c.do("POST", path, in); status != 404 {
		t.Fatalf("disabled account: %d %s", status, body)
	}
}
