package api

import (
	"context"
	"os"
	"testing"
)

// This drill uses an empty TinyNest schema and the disposable PFM fixture on
// the same isolated MySQL server. It must never run against a live PFM schema.
func TestPFMMySQLBridge(t *testing.T) {
	if os.Getenv("TINYNEST_PFM_SYNC_FIXTURE") != "isolated" || os.Getenv("TINYNEST_TEST_MYSQL_DATABASE") != "tn_pfm_sync_test" {
		t.Skip("requires the isolated PFM bridge fixture")
	}
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	c.mustOK("POST", "/api/v1/household/members/current", map[string]any{})
	var household, member string
	if err := database.QueryRow(`SELECT u.household_id,m.member_id FROM users u
		JOIN household_user_members m ON m.user_id=u.id WHERE u.username='admin'`).Scan(&household, &member); err != nil {
		t.Fatal(err)
	}
	accountA := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "cash", "name": "测试现金A", "owner_member_id": member, "opening_minor": 100000,
	})["id"].(string)
	accountB := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "cash", "name": "测试现金B", "owner_member_id": member, "opening_minor": 100000,
	})["id"].(string)
	card := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "credit", "name": "测试信用卡", "owner_member_id": member,
	})["id"].(string)
	income, expense := c.firstCategory("income"), c.firstCategory("expense")
	if _, err := database.Exec(`INSERT INTO pfm_sync_households(household_id,enabled) VALUES(?,1)`, household); err != nil {
		t.Fatal(err)
	}
	for _, binding := range []struct {
		kind, local string
		remote      int64
	}{{"cash", accountA, 11}, {"cash", accountB, 12}, {"credit", card, 13}, {"member", member, 1},
		{"income_category", income, 21}, {"expense_category", expense, 22}} {
		if _, err := database.Exec(`INSERT INTO pfm_sync_bindings(household_id,kind,local_id,pfm_id) VALUES(?,?,?,?)`,
			household, binding.kind, binding.local, binding.remote); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := database.Exec(`INSERT INTO pfm.tinynest_sync_owners(owner_id) VALUES(1)`); err != nil {
		t.Fatal(err)
	}
	run := func() {
		t.Helper()
		if _, err := New(database).RunPFMSyncBatch(context.Background(), 30); err != nil {
			t.Fatal(err)
		}
		for _, query := range []string{
			`SELECT COALESCE(GROUP_CONCAT(error_code),'') FROM pfm_sync_outbox WHERE delivered_at IS NULL`,
			`SELECT COALESCE(GROUP_CONCAT(error_code),'') FROM pfm.tinynest_sync_outbox WHERE delivered_at IS NULL`,
		} {
			var failures string
			if err := database.QueryRow(query).Scan(&failures); err != nil || failures != "" {
				t.Fatalf("sync errors %q: %v", failures, err)
			}
		}
	}
	balance := func(id string, want int64) {
		t.Helper()
		out := c.mustOK("GET", "/api/v1/accounts/"+id, nil)
		if got := number(out["balance_minor"]); got != want {
			t.Fatalf("balance = %d, want %d", got, want)
		}
	}
	created := c.mustOK("POST", "/api/v1/transactions", map[string]any{
		"type": "income", "amount_minor": 1700, "occurred_on": "2026-11-22",
		"account_id": accountA, "category_id": income,
	})["id"].(string)
	run()
	var remoteID int64
	if err := database.QueryRow(`SELECT pfm_row_id FROM pfm_sync_links WHERE household_id=? AND transaction_id=?`,
		household, created).Scan(&remoteID); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`UPDATE pfm.account_account SET income=31.00 WHERE id=?`, remoteID); err != nil {
		t.Fatal(err)
	}
	run()
	run()
	balance(accountA, 103100)
	var corrected string
	if err := database.QueryRow(`SELECT transaction_id FROM pfm_sync_links WHERE household_id=? AND pfm_row_id=?`,
		household, remoteID).Scan(&corrected); err != nil {
		t.Fatal(err)
	}
	c.mustOK("DELETE", "/api/v1/transactions/"+corrected, nil)
	run()
	balance(accountA, 100000)
	var count int
	if err := database.QueryRow(`SELECT COUNT(*) FROM pfm.account_account WHERE id=?`, remoteID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("PFM reversal left a row: count=%d err=%v", count, err)
	}
	if _, err := database.Exec(`INSERT INTO pfm.account_account
		(account_date,account_type_id,expenditure,income,is_cash,owner_id_id,cash_account_id,transfer_id)
		VALUES('2026-11-22 12:00:00',23,3.00,NULL,1,1,11,'test-transfer'),
		      ('2026-11-22 12:00:00',23,NULL,3.00,1,1,12,'test-transfer')`); err != nil {
		t.Fatal(err)
	}
	run()
	run()
	balance(accountA, 99700)
	balance(accountB, 100300)

	if _, err := database.Exec(`INSERT INTO pfm.account_debt
		(id,owner_id_id,credit_card_id,status,debt_amount,debt_type_id) VALUES(31,1,13,0,30.00,1)`); err != nil {
		t.Fatal(err)
	}
	repaid := c.mustOK("POST", "/api/v1/accounts/transfers", map[string]any{
		"from_account_id": accountA, "to_account_id": card,
		"amount_minor": 1000, "occurred_on": "2026-11-22",
	})["id"].(string)
	run()
	var billAmount int
	if err := database.QueryRow(`SELECT CAST(debt_amount*100 AS SIGNED) FROM pfm.account_debt WHERE id=31`).
		Scan(&billAmount); err != nil || billAmount != 2000 {
		t.Fatalf("unexpected PFM balance after partial repayment: %d %v", billAmount, err)
	}
	c.mustOK("DELETE", "/api/v1/transactions/"+repaid, nil)
	run()
	if err := database.QueryRow(`SELECT CAST(debt_amount*100 AS SIGNED) FROM pfm.account_debt WHERE id=31`).
		Scan(&billAmount); err != nil || billAmount != 3000 {
		t.Fatalf("unexpected PFM balance after repayment reversal: %d %v", billAmount, err)
	}
	balance(accountA, 99700)
	balance(card, 0)

	if _, err := database.Exec(`INSERT INTO pfm.account_debt
		(id,owner_id_id,credit_card_id,status,debt_amount,debt_type_id) VALUES(32,1,13,0,35.00,1)`); err != nil {
		t.Fatal(err)
	}
	ambiguous := c.mustOK("POST", "/api/v1/accounts/transfers", map[string]any{
		"from_account_id": accountA, "to_account_id": card,
		"amount_minor": 1000, "occurred_on": "2026-11-22",
	})["id"].(string)
	if _, err := New(database).RunPFMSyncBatch(context.Background(), 30); err != nil {
		t.Fatal(err)
	}
	detail := c.mustOK("GET", "/api/v1/transactions/"+ambiguous, nil)
	sync := detail["pfm_sync"].(map[string]any)
	if sync["state"] != "bill_required" || len(sync["bill_candidates"].([]any)) != 2 {
		t.Fatalf("expected two bill candidates: %v", sync)
	}
	if code, _ := c.do("PATCH", "/api/v1/transactions/"+ambiguous, map[string]any{"pfm_bill_id": "99"}); code != 409 {
		t.Fatalf("invalid bill choice returned %d, want 409", code)
	}
	c.mustOK("PATCH", "/api/v1/transactions/"+ambiguous, map[string]any{"pfm_bill_id": "32"})
	run()
	if err := database.QueryRow(`SELECT CAST(debt_amount*100 AS SIGNED) FROM pfm.account_debt WHERE id=32`).
		Scan(&billAmount); err != nil || billAmount != 2500 {
		t.Fatalf("selected bill not applied: %d %v", billAmount, err)
	}
	if _, err := database.Exec(`INSERT INTO pfm.account_debt
		(id,owner_id_id,credit_card_id,status,debt_amount,debt_type_id) VALUES(33,1,13,0,12.00,1)`); err != nil {
		t.Fatal(err)
	}
	native, err := database.Exec(`INSERT INTO pfm.account_account
		(account_date,account_type_id,expenditure,is_cash,owner_id_id,cash_account_id,debt_id)
		VALUES('2026-11-22 12:00:00',24,12.00,1,1,11,33)`)
	if err != nil {
		t.Fatal(err)
	}
	nativeID, err := native.LastInsertId()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`UPDATE pfm.account_debt SET status=1 WHERE id=33`); err != nil {
		t.Fatal(err)
	}
	run()
	balance(card, 2200)
	if _, err := database.Exec(`DELETE FROM pfm.account_account WHERE id=?`, nativeID); err != nil {
		t.Fatal(err)
	}
	run()
	balance(card, 1000)
	var billStatus int
	if err := database.QueryRow(`SELECT status FROM pfm.account_debt WHERE id=33`).Scan(&billStatus); err != nil || billStatus != 0 {
		t.Fatalf("native reversal did not reopen the PFM bill: %d %v", billStatus, err)
	}
}
