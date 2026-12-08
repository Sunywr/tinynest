package db

import (
	"context"
	"database/sql"
	"testing"

	"tinynest/api/internal/ledger"
	"tinynest/api/internal/money"
)

func TestBalancesMatchesSingleAccountBalanceAndIsolatesHouseholds(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()
	if _, err := database.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `INSERT INTO households(id,name) VALUES('hh_1','家1'),('hh_2','家2')`); err != nil {
		t.Fatal(err)
	}

	err := database.WithTx(ctx, func(tx *sql.Tx) error {
		e1, err := ledger.OpeningCash(ledger.Context{EntryID: "je1", BizID: "a1", OccurredOn: "2026-11-01"}, "a1", 10000)
		if err != nil {
			return err
		}
		if err := SaveEntry(ctx, tx, e1, "hh_1", "", "u1"); err != nil {
			return err
		}
		e2, err := ledger.CashExpense(ledger.Context{EntryID: "je2", BizID: "t1", OccurredOn: "2026-11-02"}, "a1", []ledger.Split{{CategoryID: "food", Amount: 2500}}, 2500)
		if err != nil {
			return err
		}
		if err := SaveEntry(ctx, tx, e2, "hh_1", "", "u1"); err != nil {
			return err
		}
		e3, err := ledger.OpeningBalance(ledger.Context{EntryID: "je3", BizID: "c1", OccurredOn: "2026-11-01"}, ledger.CreditSubject("c1"), 3000)
		if err != nil {
			return err
		}
		if err := SaveEntry(ctx, tx, e3, "hh_1", "", "u1"); err != nil {
			return err
		}
		// Other household using same account IDs must stay isolated.
		e4, err := ledger.OpeningCash(ledger.Context{EntryID: "je4", BizID: "a1", OccurredOn: "2026-11-01"}, "a1", 99999)
		if err != nil {
			return err
		}
		return SaveEntry(ctx, tx, e4, "hh_2", "", "u2")
	})
	if err != nil {
		t.Fatal(err)
	}

	got, err := Balances(ctx, database, "hh_1", []string{ledger.CashSubject("a1"), ledger.CreditSubject("c1"), ledger.CashSubject("missing")})
	if err != nil {
		t.Fatal(err)
	}
	if got[ledger.CashSubject("a1")] != money.Minor(7500) {
		t.Fatalf("cash balance = %d, want 7500", got[ledger.CashSubject("a1")])
	}
	if got[ledger.CreditSubject("c1")] != money.Minor(-3000) {
		t.Fatalf("credit balance = %d, want -3000", got[ledger.CreditSubject("c1")])
	}
	if got[ledger.CashSubject("missing")] != 0 {
		t.Fatalf("missing balance = %d, want 0", got[ledger.CashSubject("missing")])
	}
}
