package api

import (
	"testing"
	"time"
)

func fixedBusinessClock() func() time.Time {
	fixed := time.Date(2026, 11, 22, 4, 0, 0, 0, time.UTC)
	return func() time.Time { return fixed }
}

func getCreditDebtPlan(t *testing.T, c *testClient) map[string]any {
	t.Helper()
	body := c.mustOK("GET", "/api/v1/accounts?include=credit_debt", nil)
	plan, ok := body["credit_debt"].(map[string]any)
	if !ok {
		t.Fatalf("missing credit_debt projection: %v", body)
	}
	return plan
}

func findCreditCard(t *testing.T, plan map[string]any, accountID string) map[string]any {
	t.Helper()
	raw, _ := plan["cards"].([]any)
	for _, item := range raw {
		row, _ := item.(map[string]any)
		if row["account_id"] == accountID {
			return row
		}
	}
	t.Fatalf("card %s not found in %v", accountID, plan["cards"])
	return nil
}

func mustSetPayday(t *testing.T, c *testClient, payday int) {
	t.Helper()
	c.mustOK("PATCH", "/api/v1/auth/me/profile", map[string]any{"payday": payday})
}

func TestCreditCycleForBoundaries(t *testing.T) {
	type want struct {
		start, end, due string
	}
	cases := []struct {
		name string
		on   string
		s, d int
		want want
	}{
		{"close day belongs to current statement", "2026-11-05", 5, 23, want{"2026-10-06", "2026-11-05", "2026-11-23"}},
		{"day after close opens next statement", "2026-11-06", 5, 23, want{"2026-11-06", "2026-12-05", "2026-12-23"}},
		{"february clamps statement day 31", "2026-02-28", 31, 20, want{"2026-02-01", "2026-02-28", "2026-03-20"}},
		{"march follows february close", "2026-03-01", 31, 20, want{"2026-03-01", "2026-03-31", "2026-04-20"}},
		{"statement day 30 clamps in february", "2026-02-28", 30, 30, want{"2026-01-31", "2026-02-28", "2026-03-30"}},
		{"leap day statement close", "2028-02-29", 31, 15, want{"2028-02-01", "2028-02-29", "2028-03-15"}},
		{"same due day rolls to next month", "2026-11-05", 5, 5, want{"2026-10-06", "2026-11-05", "2026-12-05"}},
		{"year boundary", "2026-12-20", 25, 13, want{"2026-11-26", "2026-12-25", "2027-01-13"}},
		{"statement day one spans year", "2027-01-01", 1, 20, want{"2026-12-02", "2027-01-01", "2027-01-20"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			on, err := time.Parse("2006-01-02", tc.on)
			if err != nil {
				t.Fatal(err)
			}
			got := cycleFor(on, tc.s, tc.d)
			if got.start.Format("2006-01-02") != tc.want.start ||
				got.end.Format("2006-01-02") != tc.want.end ||
				got.due.Format("2006-01-02") != tc.want.due {
				t.Fatalf("cycleFor(%s, %d, %d) = %s..%s due %s, want %v", tc.on, tc.s, tc.d,
					got.start.Format("2006-01-02"), got.end.Format("2006-01-02"), got.due.Format("2006-01-02"), tc.want)
			}
		})
	}
}

func TestNextPaydayAfterBoundaries(t *testing.T) {
	cases := []struct {
		today  string
		payday int
		want   string
	}{
		{"2026-11-22", 25, "2026-11-25"},
		{"2026-11-25", 25, "2026-12-25"},
		{"2026-02-27", 31, "2026-02-28"},
		{"2026-02-28", 31, "2026-03-31"},
		{"2026-04-29", 31, "2026-04-30"},
		{"2026-04-30", 31, "2026-05-31"},
		{"2026-12-31", 1, "2027-01-01"},
		{"2026-12-31", 31, "2027-01-31"},
	}
	for _, tc := range cases {
		today, err := time.Parse("2006-01-02", tc.today)
		if err != nil {
			t.Fatal(err)
		}
		if got := nextPaydayAfter(today, tc.payday).Format("2006-01-02"); got != tc.want {
			t.Errorf("nextPaydayAfter(%s, %d) = %s, want %s", tc.today, tc.payday, got, tc.want)
		}
	}
}

func TestCreditDebtPlanBeforePayday(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()

	mustSetPayday(t, c, 25)
	cash := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "cash", "name": "现金", "opening_minor": 50000,
	})
	card := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "credit", "name": "招行卡", "statement_day": 5, "due_day": 23,
	})
	cardID := card["id"].(string)
	category := c.firstCategory("expense")

	for _, tx := range []map[string]any{
		{"amount_minor": 30000, "occurred_on": "2026-09-20"},
		{"amount_minor": 100000, "occurred_on": "2026-10-20"},
		{"amount_minor": 50000, "occurred_on": "2026-11-10"},
	} {
		tx["type"] = "expense"
		tx["category_id"] = category
		tx["account_id"] = cardID
		c.mustOK("POST", "/api/v1/transactions", tx)
	}
	c.mustOK("POST", "/api/v1/accounts/transfers", map[string]any{
		"from_account_id": cash["id"], "to_account_id": cardID,
		"amount_minor": 40000, "occurred_on": "2026-11-01",
	})

	plan := getCreditDebtPlan(t, c)
	if number(plan["payday"]) != 25 || plan["next_payday"] != "2026-11-25" || number(plan["days_until_payday"]) != 3 {
		t.Fatalf("unexpected payday fields: %v", plan)
	}
	if number(plan["total_debt_minor"]) != 140000 || number(plan["unbilled_minor"]) != 50000 ||
		number(plan["overdue_minor"]) != 0 || number(plan["cash_needed_minor"]) != 90000 ||
		number(plan["cash_available_minor"]) != 10000 || number(plan["cash_gap_minor"]) != 80000 || plan["complete"] != true {
		t.Fatalf("unexpected aggregates: %v", plan)
	}
	trend := plan["cash_flow"].(map[string]any)
	if trend["start_on"] != "2026-10-23" || trend["end_on"] != "2026-12-25" {
		t.Fatalf("unexpected trend window: %v", trend)
	}
	var cashBalance int64
	for _, item := range trend["history"].([]any) {
		point := item.(map[string]any)
		if point["account_id"] != cash["id"] {
			t.Fatalf("non-cash account included in history: %v", point)
		}
		cashBalance += number(point["change_minor"])
	}
	if cashBalance != 10000 {
		t.Fatalf("cash history balance = %d, want 10000", cashBalance)
	}
	dues := trend["dues"].([]any)
	if len(dues) != 2 {
		t.Fatalf("expected both remaining repayment cycles: %v", dues)
	}
	first, second := dues[0].(map[string]any), dues[1].(map[string]any)
	if first["on"] != "2026-11-23" || number(first["amount_minor"]) != 90000 ||
		second["on"] != "2026-12-23" || second["unbilled"] != true || number(second["amount_minor"]) != 50000 {
		t.Fatalf("unexpected trend repayment dates or amounts: %v", dues)
	}

	row := findCreditCard(t, plan, cardID)
	if row["configured"] != true || number(row["total_debt_minor"]) != 140000 ||
		number(row["unbilled_minor"]) != 50000 || number(row["overdue_minor"]) != 0 ||
		number(row["cash_needed_minor"]) != 90000 || row["next_due_on"] != "2026-11-23" ||
		number(row["next_due_minor"]) != 90000 ||
		row["next_due_period_start_on"] != "2026-10-06" || row["next_due_period_end_on"] != "2026-11-05" {
		t.Fatalf("unexpected card row: %v", row)
	}
	cycle, _ := row["current_cycle"].(map[string]any)
	if cycle["start_on"] != "2026-11-06" || cycle["end_on"] != "2026-12-05" || cycle["due_on"] != "2026-12-23" {
		t.Fatalf("unexpected current cycle: %v", cycle)
	}

	items, _ := c.mustOK("GET", "/api/v1/accounts", nil)["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("default accounts response changed: %v", items)
	}
	body := c.mustOK("GET", "/api/v1/accounts", nil)
	if _, exists := body["credit_debt"]; exists {
		t.Fatalf("credit_debt must only appear when requested: %v", body)
	}
}

func TestCashFlowIncludesPostedFutureCashAndSameDayDue(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()

	cash := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "cash", "name": "现金", "opening_minor": 50000,
	})
	card := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "credit", "name": "信用卡", "statement_day": 5, "due_day": 22,
	})
	for _, on := range []string{"2026-10-03", "2026-11-03"} {
		c.mustOK("POST", "/api/v1/transactions", map[string]any{
			"type": "expense", "amount_minor": 10000, "occurred_on": on,
			"category_id": c.firstCategory("expense"), "account_id": card["id"],
		})
	}
	c.mustOK("POST", "/api/v1/transactions", map[string]any{
		"type": "income", "amount_minor": 20000, "occurred_on": "2026-12-01",
		"category_id": c.firstCategory("income"), "account_id": cash["id"],
	})

	trend := getCreditDebtPlan(t, c)["cash_flow"].(map[string]any)
	if trend["end_on"] != "2027-01-10" {
		t.Fatalf("expected PFM default payday horizon: %v", trend)
	}
	var futureIncome int64
	for _, item := range trend["history"].([]any) {
		point := item.(map[string]any)
		if point["on"] == "2026-12-01" {
			futureIncome += number(point["change_minor"])
		}
	}
	if futureIncome != 20000 {
		t.Fatalf("expected only the posted future income: %v", trend)
	}
	dues := trend["dues"].([]any)
	if len(dues) != 1 || dues[0].(map[string]any)["on"] != "2026-11-22" {
		t.Fatalf("expected today's due, without rescheduling the overdue amount: %v", dues)
	}
}

func TestCreditIncomeReducesCurrentBill(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()

	mustSetPayday(t, c, 25)
	card := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "credit", "name": "收入抵扣卡", "statement_day": 5, "due_day": 23,
	})
	cardID := card["id"].(string)
	expenseCategory := c.firstCategory("expense")
	incomeCategory := c.firstCategory("income")
	c.createExpense(30_000, "2026-10-20", expenseCategory, cardID) // billed due 2026-11-23
	c.createExpense(50_000, "2026-11-10", expenseCategory, cardID) // unbilled current cycle
	incomeID := c.createIncome(12_000, "2026-11-12", incomeCategory, cardID)

	plan := getCreditDebtPlan(t, c)
	if number(plan["total_debt_minor"]) != 68_000 || number(plan["unbilled_minor"]) != 50_000 ||
		number(plan["cash_needed_minor"]) != 18_000 {
		t.Fatalf("credit income did not reduce the plan: %v", plan)
	}
	row := findCreditCard(t, plan, cardID)
	if row["next_due_on"] != "2026-11-23" || number(row["next_due_minor"]) != 18_000 ||
		number(row["total_debt_minor"]) != 68_000 {
		t.Fatalf("unexpected card row after credit income: %v", row)
	}
	if got := c.accountBalance(cardID); got != -68_000 {
		t.Fatalf("credit balance = %d, want -68000", got)
	}
	journalBalanced(t, database)

	c.mustOK("DELETE", "/api/v1/transactions/"+incomeID, nil)
	plan = getCreditDebtPlan(t, c)
	row = findCreditCard(t, plan, cardID)
	if number(plan["total_debt_minor"]) != 80_000 || number(row["next_due_minor"]) != 30_000 {
		t.Fatalf("reversing credit income did not restore the bill: %v / %v", plan, row)
	}
}

func TestCreditIncomeAfterCloseReducesBankBill(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()

	mustSetPayday(t, c, 25)
	card := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "credit", "name": "账单后收入卡", "statement_day": 1, "due_day": 25,
	})
	cardID := card["id"].(string)
	expenseCategory := c.firstCategory("expense")
	incomeCategory := c.firstCategory("income")
	c.createExpense(120_000, "2026-10-15", expenseCategory, cardID)
	var householdID string
	if err := database.QueryRow(`SELECT id FROM households LIMIT 1`).Scan(&householdID); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO card_statements
		(id,household_id,account_id,period_start_on,period_end_on,due_on,currency,
		 amount_due_minor,status,review_reason,created_at,updated_at)
		VALUES('stmt_credit_income',?,?,'2026-10-02','2026-11-01','2026-11-25','CNY',120000,'pending_review','',
		 '2026-11-01T00:00:00Z','2026-11-01T00:00:00Z')`, householdID, cardID); err != nil {
		t.Fatal(err)
	}
	c.createIncome(30_000, "2026-11-15", incomeCategory, cardID) // after the statement closed

	plan := getCreditDebtPlan(t, c)
	row := findCreditCard(t, plan, cardID)
	if row["next_due_on"] != "2026-11-25" || number(row["next_due_minor"]) != 90_000 ||
		number(row["total_debt_minor"]) != 90_000 || number(plan["overdue_minor"]) != 0 {
		t.Fatalf("post-close credit income did not offset the bank amount: %v / %v", plan, row)
	}
}

func TestCreditDebtPlanMissingPaydayAndUnconfigured(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()

	card := c.mustOK("POST", "/api/v1/accounts", map[string]any{"kind": "credit", "name": "待配置卡"})
	cardID := card["id"].(string)
	c.mustOK("POST", "/api/v1/transactions", map[string]any{
		"type": "expense", "amount_minor": 10000, "occurred_on": "2026-10-20",
		"category_id": c.firstCategory("expense"), "account_id": cardID,
	})

	plan := getCreditDebtPlan(t, c)
	if plan["payday"] != nil || plan["next_payday"] != nil || plan["cash_needed_minor"] != nil ||
		plan["cash_gap_minor"] != nil || plan["complete"] != false ||
		number(plan["total_debt_minor"]) != 10000 || number(plan["unconfigured_cards"]) != 1 {
		t.Fatalf("unexpected missing-payday plan: %v", plan)
	}
	row := findCreditCard(t, plan, cardID)
	if row["configured"] != false || row["current_cycle"] != nil || row["cash_needed_minor"] != nil ||
		number(row["total_debt_minor"]) != 10000 {
		t.Fatalf("unexpected unconfigured card: %v", row)
	}

	mustSetPayday(t, c, 25)
	plan = getCreditDebtPlan(t, c)
	if plan["complete"] != false || number(plan["unconfigured_cards"]) != 1 ||
		plan["cash_needed_minor"] != nil {
		t.Fatalf("unconfigured cards must block completion: %v", plan)
	}

	c.mustOK("PATCH", "/api/v1/accounts/"+cardID, map[string]any{"statement_day": 5, "due_day": 23})
	plan = getCreditDebtPlan(t, c)
	if plan["complete"] != true || number(plan["unconfigured_cards"]) != 0 ||
		number(plan["cash_needed_minor"]) != 10000 {
		t.Fatalf("configured card was not counted: %v", plan)
	}
	row = findCreditCard(t, plan, cardID)
	if row["next_due_on"] != "2026-11-23" || number(row["next_due_minor"]) != 10000 {
		t.Fatalf("unexpected configured card: %v", row)
	}

	if code, _ := c.do("GET", "/api/v1/accounts?include=bogus", nil); code != 400 {
		t.Fatalf("invalid include returned %d, want 400", code)
	}
}

func TestCreditDebtPlanOpeningDebtIsAlreadyBilled(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()

	if code, _ := c.do("PATCH", "/api/v1/auth/me/profile", map[string]any{"payday": 25}); code != 200 {
		t.Fatalf("profile update returned %d", code)
	}
	card := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "credit", "name": "期初卡", "opening_minor": 5000,
		"statement_day": 5, "due_day": 23,
	})
	plan := getCreditDebtPlan(t, c)
	row := findCreditCard(t, plan, card["id"].(string))
	if number(plan["cash_needed_minor"]) != 5000 || row["next_due_on"] != "2026-11-23" {
		t.Fatalf("opening debt must be treated as already billed: plan=%v card=%v", plan, row)
	}
}

func TestCreditDebtPlanReflectsReversalAndCorrection(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()

	mustSetPayday(t, c, 25)
	cash := c.mustOK("POST", "/api/v1/accounts", map[string]any{"kind": "cash", "name": "现金"})
	card := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "credit", "name": "冲正卡", "statement_day": 5, "due_day": 23,
	})
	cardID := card["id"].(string)
	category := c.firstCategory("expense")
	createCharge := func(amount int64) map[string]any {
		return c.mustOK("POST", "/api/v1/transactions", map[string]any{
			"type": "expense", "amount_minor": amount, "occurred_on": "2026-10-20",
			"category_id": category, "account_id": cardID,
		})
	}

	deleted := createCharge(10000)
	if got := number(getCreditDebtPlan(t, c)["cash_needed_minor"]); got != 10000 {
		t.Fatalf("initial charge = %d, want 10000", got)
	}
	c.mustOK("DELETE", "/api/v1/transactions/"+deleted["id"].(string), nil)
	if got := number(getCreditDebtPlan(t, c)["cash_needed_minor"]); got != 0 {
		t.Fatalf("deleted charge still counted: %d", got)
	}

	corrected := createCharge(20000)
	if got := number(getCreditDebtPlan(t, c)["cash_needed_minor"]); got != 20000 {
		t.Fatalf("replacement charge = %d, want 20000", got)
	}
	c.mustOK("PATCH", "/api/v1/transactions/"+corrected["id"].(string), map[string]any{"amount_minor": 25000})
	if got := number(getCreditDebtPlan(t, c)["cash_needed_minor"]); got != 25000 {
		t.Fatalf("corrected charge = %d, want 25000", got)
	}

	repayment := c.mustOK("POST", "/api/v1/accounts/transfers", map[string]any{
		"from_account_id": cash["id"], "to_account_id": cardID,
		"amount_minor": 5000, "occurred_on": "2026-11-01",
	})
	if got := number(getCreditDebtPlan(t, c)["cash_needed_minor"]); got != 20000 {
		t.Fatalf("repayment not applied: %d", got)
	}
	c.mustOK("DELETE", "/api/v1/transactions/"+repayment["id"].(string), nil)
	if got := number(getCreditDebtPlan(t, c)["cash_needed_minor"]); got != 25000 {
		t.Fatalf("deleted repayment still reduced debt: %d", got)
	}
}

func TestCreditDebtPlanFutureAndOverpayment(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()

	mustSetPayday(t, c, 25)
	cash := c.mustOK("POST", "/api/v1/accounts", map[string]any{"kind": "cash", "name": "现金"})
	card := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "credit", "name": "未来卡", "statement_day": 5, "due_day": 23,
	})
	cardID := card["id"].(string)
	category := c.firstCategory("expense")

	// A future-dated charge is not debt as of today.
	c.mustOK("POST", "/api/v1/transactions", map[string]any{
		"type": "expense", "amount_minor": 10000, "occurred_on": "2026-12-10",
		"category_id": category, "account_id": cardID,
	})
	if got := number(getCreditDebtPlan(t, c)["total_debt_minor"]); got != 0 {
		t.Fatalf("future charge counted as today's debt: %d", got)
	}

	c.mustOK("POST", "/api/v1/transactions", map[string]any{
		"type": "expense", "amount_minor": 10000, "occurred_on": "2026-10-20",
		"category_id": category, "account_id": cardID,
	})
	c.mustOK("POST", "/api/v1/accounts/transfers", map[string]any{
		"from_account_id": cash["id"], "to_account_id": cardID,
		"amount_minor": 15000, "occurred_on": "2026-11-01",
	})
	plan := getCreditDebtPlan(t, c)
	row := findCreditCard(t, plan, cardID)
	if number(plan["total_debt_minor"]) != 0 || number(plan["cash_needed_minor"]) != 0 ||
		number(row["credit_balance_minor"]) != 5000 || row["next_due_on"] != nil {
		t.Fatalf("overpayment not reflected: plan=%v card=%v", plan, row)
	}
}

func TestCreditDebtPlanHouseholdIsolation(t *testing.T) {
	e := newRemEnv(t, Options{Clock: fixedBusinessClock(), SetupToken: testSetupToken})
	a := bootstrapHousehold(t, e, "credit_a")
	b := bootstrapHousehold(t, e, "credit_b")
	ca, cb := a.client(t, e.ts.URL), b.client(t, e.ts.URL)

	setup := func(c *remClient, cardName string, amount int64, statementDay, dueDay int) (string, map[string]any) {
		c.mustCall("PATCH", "/api/v1/auth/me/profile", map[string]any{"payday": 25})
		c.createAccount("cash", cardName+"现金", 50000)
		card := c.mustCall("POST", "/api/v1/accounts", map[string]any{
			"kind": "credit", "name": cardName, "statement_day": statementDay, "due_day": dueDay,
		}).Body["id"].(string)
		c.createExpense(amount, "2026-10-20", c.firstCategory("expense"), card)
		plan, _ := c.mustCall("GET", "/api/v1/accounts?include=credit_debt", nil).Body["credit_debt"].(map[string]any)
		return card, plan
	}

	cardA, planA := setup(ca, "A 卡", 10000, 5, 23)
	cardB, planB := setup(cb, "B 卡", 20000, 10, 20)
	if number(planA["total_debt_minor"]) != 10000 || number(planB["total_debt_minor"]) != 20000 {
		t.Fatalf("household debt leaked: A=%v B=%v", planA, planB)
	}
	rowA := findCreditCard(t, planA, cardA)
	rowB := findCreditCard(t, planB, cardB)
	if rowA["name"] != "A 卡" || rowB["name"] != "B 卡" {
		t.Fatalf("household cards leaked: A=%v B=%v", rowA, rowB)
	}
	if len(planA["cards"].([]any)) != 1 || len(planB["cards"].([]any)) != 1 {
		t.Fatalf("household card lists leaked: A=%v B=%v", planA["cards"], planB["cards"])
	}
}
func TestCreditDebtPlanUsesUpcomingBillsAndAvailableBalances(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()

	mustSetPayday(t, c, 25)
	c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "cash", "name": "Available", "opening_minor": 20000,
	})
	negative := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "cash", "name": "Negative",
	})
	card := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "credit", "name": "Card", "statement_day": 5, "due_day": 23,
	})
	category := c.firstCategory("expense")
	for _, tx := range []struct {
		account any
		on      string
		minor   int
	}{
		{negative["id"], "2026-11-01", 3000},
		{card["id"], "2026-09-20", 4000},
		{card["id"], "2026-10-20", 7000},
		{card["id"], "2026-11-10", 9000},
	} {
		c.mustOK("POST", "/api/v1/transactions", map[string]any{
			"type": "expense", "category_id": category, "account_id": tx.account,
			"occurred_on": tx.on, "amount_minor": tx.minor,
		})
	}
	plan := getCreditDebtPlan(t, c)
	if number(plan["cash_needed_minor"]) != 7000 || number(plan["cash_available_minor"]) != 20000 ||
		number(plan["overdue_minor"]) != 4000 || number(plan["total_debt_minor"]) != 20000 {
		t.Fatalf("unexpected aggregates: %v", plan)
	}
}

func TestCreditRepaymentCoupon(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	cash := c.createAccount("cash", "付款账户", 20000)
	card := c.createAccount("credit", "优惠信用卡", 10000)
	startDebt := c.accountBalance(card)
	req := map[string]any{"from_account_id": cash, "to_account_id": card,
		"amount_minor": 10000, "discount_minor": 1250, "occurred_on": "2026-11-01"}
	result := c.mustOK("POST", "/api/v1/accounts/transfers", req)
	if got := c.accountBalance(cash); got != 11250 {
		t.Fatalf("cash after coupon = %d, want 11250", got)
	}
	if got := c.accountBalance(card); got != startDebt+10000 {
		t.Fatalf("card balance after coupon = %d, want %d", got, startDebt+10000)
	}
	id := result["id"].(string)
	corrected := c.mustOK("PATCH", "/api/v1/transactions/"+id, map[string]any{"note": "优惠还款"})
	if got := c.accountBalance(cash); got != 11250 {
		t.Fatalf("correction changed cash balance to %d", got)
	}
	c.mustOK("DELETE", "/api/v1/transactions/"+corrected["id"].(string), nil)
	if c.accountBalance(cash) != 20000 || c.accountBalance(card) != startDebt {
		t.Fatal("reversal did not restore both balances")
	}
	journalBalanced(t, database)
}

func TestCreditDebtUsesBankDeadlineForOverdue(t *testing.T) {
	now := time.Date(2026, 11, 22, 15, 59, 0, 0, time.UTC)
	ts, c, database := newTestServerWithOptions(t, Options{Clock: func() time.Time { return now }})
	defer database.Close()
	defer ts.Close()

	card := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "credit", "name": "银行账单", "statement_day": 5, "due_day": 20,
	})["id"].(string)
	c.createExpense(10000, "2026-10-20", c.firstCategory("expense"), card)
	if _, err := database.Exec(`INSERT INTO card_statements
		(id,household_id,account_id,period_end_on,due_on,amount_due_minor,created_at,updated_at)
		SELECT 'deadline-boundary',household_id,id,'2026-11-05','2026-11-22',10000,CURRENT_TIMESTAMP,CURRENT_TIMESTAMP
		FROM accounts WHERE id=?`, card); err != nil {
		t.Fatal(err)
	}
	for _, want := range []struct {
		date    string
		overdue int64
		due     any
	}{
		{"2026-11-22", 0, "2026-11-22"},
		{"2026-11-23", 10000, nil},
	} {
		plan := getCreditDebtPlan(t, c)
		row := findCreditCard(t, plan, card)
		if plan["today"] != want.date || row["next_due_on"] != want.due ||
			number(row["overdue_minor"]) != want.overdue || number(plan["overdue_minor"]) != want.overdue {
			t.Fatalf("on %s: card due=%v overdue=%v, aggregate overdue=%v", want.date,
				row["next_due_on"], row["overdue_minor"], plan["overdue_minor"])
		}
		now = now.Add(time.Minute)
	}
}

func TestImportedCreditHistoryWithoutStatementIsNotOverdue(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	card := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "credit", "name": "导入信用卡", "statement_day": 5, "due_day": 20,
	})["id"].(string)
	category := c.firstCategory("expense")
	imported := c.createExpense(50000, "2026-08-20", category, card)
	if _, err := database.Exec(`UPDATE transactions SET created_by='pfm-sync' WHERE id=?`, imported); err != nil {
		t.Fatal(err)
	}
	c.createExpense(3000, "2026-10-20", category, card)
	row := findCreditCard(t, getCreditDebtPlan(t, c), card)
	if number(row["overdue_minor"]) != 3000 || number(row["unverified_debt_minor"]) != 50000 ||
		number(row["total_debt_minor"]) != 53000 {
		t.Fatalf("expected native overdue plus separately unverified imported history: %v", row)
	}
}

func TestCreditRepaymentAdvancesPastImportedHistory(t *testing.T) {
	now := time.Date(2026, 11, 22, 4, 0, 0, 0, time.UTC)
	ts, c, database := newTestServerWithOptions(t, Options{Clock: func() time.Time { return now }})
	defer database.Close()
	defer ts.Close()
	card := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "credit", "name": "有历史账目的卡", "statement_day": 5, "due_day": 22,
	})["id"].(string)
	cash := c.createAccount("cash", "付款账户", 50000)
	category := c.firstCategory("expense")
	old := c.createExpense(50000, "2026-08-20", category, card)
	if _, err := database.Exec(`UPDATE transactions SET created_by='pfm-sync' WHERE id=?`, old); err != nil {
		t.Fatal(err)
	}
	c.createExpense(10000, "2026-10-20", category, card)
	c.createExpense(7000, "2026-11-12", category, card)
	assertDue := func(date string, amount int64) {
		t.Helper()
		row := findCreditCard(t, getCreditDebtPlan(t, c), card)
		if row["next_due_on"] != date || number(row["next_due_minor"]) != amount ||
			number(row["unverified_debt_minor"]) != 50000 {
			t.Fatalf("want due %s / %d with historical difference unchanged: %v", date, amount, row)
		}
	}
	c.transfer(cash, card, 3000, "2026-11-22")
	assertDue("2026-11-22", 7000)
	payment := c.transfer(cash, card, 7000, "2026-11-22")
	assertDue("2026-12-22", 7000)
	now = now.Add(24 * time.Hour)
	assertDue("2026-12-22", 7000)
	c.mustOK("DELETE", "/api/v1/transactions/"+payment, nil)
	row := findCreditCard(t, getCreditDebtPlan(t, c), card)
	if number(row["overdue_minor"]) != 7000 {
		t.Fatalf("reversal should restore the overdue balance: %v", row)
	}
}

func TestPayDesignatedCreditBill(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	card := c.mustOK("POST", "/api/v1/accounts", map[string]any{
		"kind": "credit", "name": "指定账单", "statement_day": 5, "due_day": 23,
	})["id"].(string)
	cash := c.createAccount("cash", "还款现金", 30000)
	category := c.firstCategory("expense")
	c.createExpense(5000, "2026-09-20", category, card)
	c.createExpense(6000, "2026-10-20", category, card)
	c.createExpense(9000, "2026-11-20", category, card)
	row := func() map[string]any { return findCreditCard(t, getCreditDebtPlan(t, c), card) }
	before := row()["bills"].([]any)
	if len(before) != 2 || before[1].(map[string]any)["start_on"] != "2026-10-06" {
		t.Fatalf("expected two closed bills with dates: %v", before)
	}
	body := map[string]any{"from_account_id": cash, "to_account_id": card,
		"bill_period_end_on": "2026-11-05", "amount_minor": 6000, "occurred_on": "2026-11-22"}
	payment := c.mustOK("POST", "/api/v1/accounts/transfers", body)
	bills := row()["bills"].([]any)
	if len(bills) != 1 || bills[0].(map[string]any)["end_on"] != "2026-10-05" || c.accountBalance(cash) != 24000 {
		t.Fatalf("targeted payment must leave the older bill open: %v", bills)
	}
	if status, _ := c.do("POST", "/api/v1/accounts/transfers", body); status != 400 {
		t.Fatalf("closed bill accepted another payment: %d", status)
	}
	id := payment["id"].(string)
	corrected := c.mustOK("PATCH", "/api/v1/transactions/"+id, map[string]any{"note": "仍是同一期"})
	if bills := row()["bills"].([]any); len(bills) != 1 || bills[0].(map[string]any)["end_on"] != "2026-10-05" {
		t.Fatalf("correction lost the selected statement: %v", bills)
	}
	c.mustOK("DELETE", "/api/v1/transactions/"+corrected["id"].(string), nil)
	if len(row()["bills"].([]any)) != 2 || c.accountBalance(cash) != 30000 {
		t.Fatal("reversal must restore the original schedule and balance")
	}
	journalBalanced(t, database)
}
