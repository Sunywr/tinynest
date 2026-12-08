package api

import "testing"

func TestAccountMaintenance(t *testing.T) {
	ts, c, database := newTestServer(t)
	defer database.Close()
	defer ts.Close()
	member := c.mustOK("POST", "/api/v1/household/members", map[string]string{"name": "成员"})
	account := c.mustOK("POST", "/api/v1/accounts", map[string]any{"name": "旧账户", "kind": "cash", "opening_minor": 12345})
	path := "/api/v1/accounts/" + account["id"].(string)
	if code, _ := c.do("PATCH", path, map[string]string{"owner_member_id": "missing"}); code != 400 {
		t.Fatalf("unknown owner returned %d", code)
	}
	c.mustOK("PATCH", path, map[string]any{"name": "新账户", "owner_member_id": member["id"], "note": "备用"})
	got := c.mustOK("GET", path, nil)
	if got["name"] != "新账户" || got["owner_member_id"] != member["id"] || number(got["balance_minor"]) != 12345 || got["ledger_code"] != account["ledger_code"] {
		t.Fatalf("unexpected account: %v", got)
	}
	c.mustOK("PATCH", path, map[string]string{"owner_member_id": ""})
	if got := c.mustOK("GET", path, nil); got["owner_member_id"] != nil || got["note"] != "备用" {
		t.Fatalf("unexpected account after clearing owner: %v", got)
	}
}

func TestDisabledAccountRetainsBalance(t *testing.T) {
	ts, c, database := newTestServer(t)
	defer database.Close()
	defer ts.Close()
	account := c.mustOK("POST", "/api/v1/accounts", map[string]any{"name": "停用测试", "kind": "cash", "opening_minor": 1200})
	id := account["id"].(string)
	path := "/api/v1/accounts/" + id
	c.mustOK("PATCH", path, map[string]string{"status": "disabled"})
	got := c.mustOK("GET", path, nil)
	if got["status"] != "disabled" || number(got["balance_minor"]) != 1200 {
		t.Fatalf("unexpected account: %v", got)
	}
	if status, _ := c.do("POST", "/api/v1/transactions", map[string]any{
		"type": "expense", "amount_minor": 100, "occurred_on": "2026-11-14",
		"account_id": id, "category_id": c.firstCategory("expense"),
	}); status != 400 {
		t.Fatalf("disabled account accepted new payment: %d", status)
	}
	if code, _ := c.do("GET", path+"/journal", nil); code != 200 {
		t.Fatalf("journal read returned %d", code)
	}
	c.mustOK("PATCH", path, map[string]string{"status": "active"})
	if got := c.mustOK("GET", path, nil); got["status"] != "active" {
		t.Fatalf("reactivation failed: %v", got)
	}
}

func TestDeleteAccountRetainsLedger(t *testing.T) {
	ts, c, database := newTestServer(t)
	defer database.Close()
	defer ts.Close()
	account := c.mustOK("POST", "/api/v1/accounts", map[string]any{"name": "待删除", "kind": "cash", "opening_minor": 5000})
	id := account["id"].(string)
	path := "/api/v1/accounts/" + id
	c.mustOK("DELETE", path, nil)
	c.mustOK("DELETE", path, nil) // idempotent soft delete
	got := c.mustOK("GET", path, nil)
	if got["status"] != "deleted" || number(got["balance_minor"]) != 5000 {
		t.Fatalf("deleted account lost its balance: %v", got)
	}
	for _, row := range v012Rows(t, c.mustOK("GET", "/api/v1/accounts", nil)) {
		if row["id"] == id {
			t.Fatalf("deleted account remained listed: %v", row)
		}
	}
	journal := c.mustOK("GET", path+"/journal", nil)["items"].([]any)
	if len(journal) != 1 || number(journal[0].(map[string]any)["change_minor"]) != 5000 {
		t.Fatalf("opening journal entry lost: %v", journal)
	}
}

// A credit account is a LIABILITY: its opening balance is booked against
// opening equity, so the derived balance is negative (= outstanding debt).
func TestCreditAccountOpeningIsLiability(t *testing.T) {
	ts, c, database := newTestServer(t)
	defer database.Close()
	defer ts.Close()
	credit := c.mustOK("POST", "/api/v1/accounts", map[string]any{"kind": "credit", "name": "信用卡", "opening_minor": 5000})
	got := c.mustOK("GET", "/api/v1/accounts/"+credit["id"].(string), nil)
	if number(got["balance_minor"]) != -5000 {
		t.Fatalf("credit balance = %v, want -5000 (liability)", got["balance_minor"])
	}
	// A cash receipt cannot be booked into a credit account.
	if status, _ := c.do("POST", "/api/v1/transactions", map[string]any{
		"type": "income", "amount_minor": 100, "occurred_on": "2026-11-14",
		"account_id": credit["id"], "category_id": c.firstCategory("income"),
	}); status != 400 {
		t.Fatalf("income into credit account returned %d", status)
	}
}

func TestAccountJournalListsOpeningBalance(t *testing.T) {
	ts, c, database := newTestServer(t)
	defer database.Close()
	defer ts.Close()
	account := c.mustOK("POST", "/api/v1/accounts", map[string]any{"name": "账户流水", "kind": "cash", "opening_minor": 12345})
	body := c.mustOK("GET", "/api/v1/accounts/"+account["id"].(string)+"/journal", nil)
	items := body["items"].([]any)
	if len(items) != 1 || number(items[0].(map[string]any)["change_minor"]) != 12345 {
		t.Fatalf("unexpected journal: %v", items)
	}
}

func TestCreditAccountCycleSettings(t *testing.T) {
	ts, c, database := newTestServer(t)
	defer database.Close()
	defer ts.Close()

	created := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "credit", "name": "账单卡", "statement_day": 5, "due_day": 23,
	})
	id := created["id"].(string)
	path := "/api/v1/accounts/" + id
	if number(created["statement_day"]) != 5 || number(created["due_day"]) != 23 {
		t.Fatalf("create did not return cycle: %v", created)
	}
	got := c.mustOK("GET", path, nil)
	if number(got["statement_day"]) != 5 || number(got["due_day"]) != 23 {
		t.Fatalf("get did not return cycle: %v", got)
	}

	// A partial update is merged with the stored pair; it must not clear the
	// other half accidentally.
	c.mustOK("PATCH", path, map[string]any{"due_day": 25})
	if got := c.mustOK("GET", path, nil); number(got["statement_day"]) != 5 || number(got["due_day"]) != 25 {
		t.Fatalf("partial cycle update did not merge: %v", got)
	}

	// Clearing one half of a configured pair is rejected.
	if code, _ := c.do("PATCH", path, map[string]any{"due_day": nil}); code != 400 {
		t.Fatalf("one-sided clear returned %d, want 400", code)
	}

	// Explicit null on both fields clears the configuration.
	c.mustOK("PATCH", path, map[string]any{"statement_day": nil, "due_day": nil})
	if got := c.mustOK("GET", path, nil); got["statement_day"] != nil || got["due_day"] != nil {
		t.Fatalf("clear cycle failed: %v", got)
	}

	for _, body := range []map[string]any{
		{"statement_day": 0, "due_day": 23},
		{"statement_day": 5, "due_day": 32},
		{"statement_day": 5.5, "due_day": 23},
	} {
		if code, _ := c.do("PATCH", path, body); code != 400 {
			t.Fatalf("invalid cycle %v returned %d, want 400", body, code)
		}
	}

	if code, _ := c.do("POST", "/api/v1/accounts", map[string]any{
		"kind": "credit", "name": "半边卡", "statement_day": 5,
	}); code != 400 {
		t.Fatalf("one-sided create returned %d, want 400", code)
	}
	if code, _ := c.do("POST", "/api/v1/accounts", map[string]any{
		"kind": "cash", "name": "现金卡", "statement_day": 5, "due_day": 23,
	}); code != 400 {
		t.Fatalf("cash cycle create returned %d, want 400", code)
	}

	cash := c.mustOK("POST", "/api/v1/accounts", map[string]any{"kind": "cash", "name": "现金账户"})
	if code, _ := c.do("PATCH", "/api/v1/accounts/"+cash["id"].(string), map[string]any{
		"statement_day": 5, "due_day": 23,
	}); code != 400 {
		t.Fatalf("cash cycle patch returned %d, want 400", code)
	}
}

func TestListAccountsBatchBalancesMatchSingleGets(t *testing.T) {
	ts, c, database := newTestServer(t)
	defer database.Close()
	defer ts.Close()

	cash1 := c.createAccount("cash", "现金一", 10000)
	cash2 := c.createAccount("cash", "现金二", 2500)
	credit1 := c.createAccount("credit", "信用卡一", 3000)
	expenseCat := c.firstCategory("expense")
	incomeCat := c.firstCategory("income")

	c.createIncome(4000, "2026-11-10", incomeCat, cash1)
	c.createExpense(1200, "2026-11-11", expenseCat, credit1)
	c.transfer(cash1, cash2, 1500, "2026-11-12")
	c.transfer(cash2, credit1, 1000, "2026-11-13")
	reversed := c.createExpense(999, "2026-11-14", expenseCat, cash1)
	c.mustOK("DELETE", "/api/v1/transactions/"+reversed, nil)

	list := v012Rows(t, c.mustOK("GET", "/api/v1/accounts", nil))
	if len(list) != 3 {
		t.Fatalf("expected 3 accounts, got %d", len(list))
	}
	for _, row := range list {
		id := row["id"].(string)
		want := c.accountBalance(id)
		got := number(row["balance_minor"])
		if got != want {
			t.Fatalf("account %s batch balance = %d, single get = %d", id, got, want)
		}
	}
}

func TestListTransactionsStatusFilter(t *testing.T) {
	ts, c, database := newTestServer(t)
	defer database.Close()
	defer ts.Close()

	cash := c.createAccount("cash", "现金", 5000)
	cat := c.firstCategory("expense")
	postedID := c.createExpense(100, "2026-11-10", cat, cash)
	reversedID := c.createExpense(200, "2026-11-11", cat, cash)
	c.mustOK("DELETE", "/api/v1/transactions/"+reversedID, nil)

	all := v012Rows(t, c.mustOK("GET", "/api/v1/transactions", nil))
	if len(all) != 2 {
		t.Fatalf("default list len = %d, want 2", len(all))
	}
	posted := v012Rows(t, c.mustOK("GET", "/api/v1/transactions?status=posted", nil))
	if len(posted) != 1 || posted[0]["id"] != postedID {
		t.Fatalf("posted filter = %v, want [%s]", posted, postedID)
	}
	reversed := v012Rows(t, c.mustOK("GET", "/api/v1/transactions?status=reversed", nil))
	if len(reversed) != 1 || reversed[0]["id"] != reversedID {
		t.Fatalf("reversed filter = %v, want [%s]", reversed, reversedID)
	}
	if code, _ := c.do("GET", "/api/v1/transactions?status=unknown", nil); code != 400 {
		t.Fatalf("invalid status returned %d, want 400", code)
	}
}
