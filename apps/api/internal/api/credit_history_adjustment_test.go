package api

import (
	"context"
	"database/sql"
	"testing"

	"tinynest/api/internal/db"
	"tinynest/api/internal/ledger"
)

func TestCreditHistoryAdjustmentLeavesCurrentBillsAndCash(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	card := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "credit", "name": "证券联名卡", "statement_day": 5, "due_day": 22,
	})["id"].(string)
	cash := c.createAccount("cash", "银行现金", 70000)
	category := c.firstCategory("expense")
	old := c.createExpense(50000, "2026-08-20", category, card)
	if _, err := database.Exec("UPDATE transactions SET created_by='pfm-sync' WHERE id=?", old); err != nil {
		t.Fatal(err)
	}
	c.createExpense(10000, "2026-10-20", category, card)
	c.createExpense(7000, "2026-11-12", category, card)
	c.transfer(cash, card, 3000, "2026-11-22")
	var household string
	if err := database.QueryRow("SELECT household_id FROM accounts WHERE id=?", card).Scan(&household); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	entry, err := ledger.New("test-history-adjustment", ledger.BizCreditHistoryAdjustment, card, "2026-11-22",
		ledger.Line{Account: ledger.CreditSubject(card), Debit: 50000},
		ledger.Line{Account: ledger.SubjBalanceAdjustment, Credit: 50000})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.WithTx(ctx, func(tx *sql.Tx) error {
		return db.SaveEntry(ctx, tx, entry, household, "", "operator")
	}); err != nil {
		t.Fatal(err)
	}
	row := findCreditCard(t, getCreditDebtPlan(t, c), card)
	if number(row["unverified_debt_minor"]) != 0 || number(row["total_debt_minor"]) != 14000 ||
		number(row["next_due_minor"]) != 7000 || c.accountBalance(card) != -14000 || c.accountBalance(cash) != 67000 {
		t.Fatalf("unexpected balances after closing history: %v", row)
	}
	c.transfer(cash, card, 7000, "2026-11-23")
	row = findCreditCard(t, getCreditDebtPlan(t, c), card)
	if number(row["total_debt_minor"]) != 7000 || number(row["unverified_debt_minor"]) != 0 {
		t.Fatalf("subsequent repayment misapplied: %v", row)
	}
	reversal, err := entry.Reverse("test-history-reversal", entry.OccurredOn)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.WithTx(ctx, func(tx *sql.Tx) error {
		return db.SaveEntry(ctx, tx, reversal, household, "", "operator")
	}); err != nil {
		t.Fatal(err)
	}
	row = findCreditCard(t, getCreditDebtPlan(t, c), card)
	if number(row["unverified_debt_minor"]) != 50000 || number(row["total_debt_minor"]) != 57000 ||
		c.accountBalance(card) != -57000 {
		t.Fatalf("reversal did not restore history: %v", row)
	}
}
