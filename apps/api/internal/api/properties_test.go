package api

import (
	"encoding/json"
	"testing"
)

func TestPropertyPlanAndPrepayment(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	base := "/api/v1/properties"
	today := c.mustOK("GET", base, nil)["today"].(string)
	created := c.mustOK("POST", base, propertyInput{
		Name: "家", FundAsOf: "2026-10-01",
		Funds: []propertyFund{{Name: "基本", Balance: 1000, Monthly: 2000, DepositDay: 31}},
		Loans: []propertyLoan{{Name: "商贷", Principal: 9000, Months: 3, FirstDue: "2026-10-30", Method: "equal_payment"}},
	})
	path := base + "/" + created["id"].(string)
	rows := c.mustOK("GET", path, nil)["plan"].([]any)
	first := rows[0].(map[string]any)
	second := rows[1].(map[string]any)
	if len(rows) != 3 || number(first["fund_minor"]) != 1000 || number(first["cash_minor"]) != 2000 ||
		second["on"] != "2026-11-30" || number(second["fund_deposits_minor"]) != 4000 || number(second["fund_closing_minor"]) != 1000 {
		t.Fatalf("unexpected plan: %v", rows)
	}
	request := map[string]any{"revision": 1, "loan": 0, "on": "2026-10-15", "amount_minor": 3000, "strategy": "reduce_term"}
	simulated := c.mustOK("POST", path+"/prepayment", request)
	if len(simulated["plan"].([]any)) != 2 || len(c.mustOK("GET", path, nil)["plan"].([]any)) != 3 {
		t.Fatal("simulation must shorten the plan without saving")
	}
	request["commit"] = true
	accountID := c.mustOK("POST", "/api/v1/accounts", map[string]any{"name": "房贷扣款", "kind": "cash", "opening_minor": 10000})["id"]
	categoryID := c.firstCategory("expense")
	request["account_id"] = "missing"
	request["category_id"] = categoryID
	if code, _ := c.do("POST", path+"/prepayment", request); code != 400 {
		t.Fatalf("invalid payment account status = %d", code)
	}
	if current := c.mustOK("GET", path, nil); number(current["property"].(map[string]any)["revision"]) != 1 {
		t.Fatal("invalid expense did not roll back the loan update")
	}
	request["account_id"] = accountID
	if today < "2026-10-15" {
		t.Fatal("test clock too early")
	}
	actual := c.mustOK("POST", path+"/prepayment", request)
	if actual["transaction_id"] == nil {
		t.Fatal("confirmed prepayment must book an expense")
	}
	if code, _ := c.do("POST", path+"/prepayment", request); code != 409 {
		t.Fatalf("repeat commit status = %d", code)
	}
	var count int
	if err := database.QueryRow(`SELECT COUNT(*) FROM transactions WHERE type='expense' AND status='posted'
		AND amount_minor=3000 AND occurred_on='2026-10-15' AND category_id=? AND account_id=?`,
		categoryID, accountID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected exactly one expense, got %d (%v)", count, err)
	}
	accounts := v012Rows(t, c.mustOK("GET", "/api/v1/accounts", nil))
	if len(accounts) != 1 || number(accounts[0]["balance_minor"]) != 7000 {
		t.Fatalf("expected the cash balance to decrease by 3000: %v", accounts)
	}
	if number(actual["property"].(map[string]any)["revision"]) != 2 || len(c.mustOK("GET", path, nil)["plan"].([]any)) != 2 {
		t.Fatal("committed prepayment must persist and advance revision")
	}
}

func TestPropertyPaymentPrincipalConservation(t *testing.T) {
	for _, method := range []string{"equal_payment", "equal_principal"} {
		for _, strategy := range []string{"reduce_term", "reduce_payment"} {
			loan := propertyLoan{Name: "loan", Principal: 20000001, Rate: 385, Months: 360, FirstDue: "2026-01-31", Method: method,
				Prepayments: []propertyPrepayment{{On: "2027-02-12", Amount: 1500000, Strategy: strategy}}}
			rows, interest, ok := propertyLoanPlan(loan, 0)
			total := loan.Prepayments[0].Amount
			for _, row := range rows {
				total += row.Principal
			}
			if !ok || total != loan.Principal || interest <= 0 || rows[1].On != "2026-02-28" {
				t.Fatalf("%s/%s principal %d interest %d ok %t", method, strategy, total, interest, ok)
			}
		}
	}
}

func TestImportedPropertyPlanPreservesInstallmentsBeforePrepayment(t *testing.T) {
	loan := propertyLoan{Principal: 60000, Rate: 300, Months: 3, FirstDue: "2026-11-30", Method: "equal_payment",
		ImportedPlan: []propertyInstallment{
			{On: "2026-11-30", Principal: 20000, Interest: 151, Remaining: 40000},
			{On: "2026-12-31", Principal: 20000, Interest: 101, Remaining: 20000},
			{On: "2027-01-31", Principal: 20000, Interest: 51, Remaining: 0},
		}}
	rows, interest, ok := propertyLoanPlan(loan, 1)
	if !ok || len(rows) != 3 || rows[1].On != "2026-12-31" || rows[1].Loan != 1 || interest != 303 {
		t.Fatalf("unexpected imported plan: %+v, %d, %t", rows, interest, ok)
	}
	loan.Prepayments = []propertyPrepayment{{On: "2026-12-10", Amount: 10000, Strategy: "reduce_payment"}}
	updated, interest, ok := propertyLoanPlan(loan, 1)
	if !ok || len(updated) != 3 || updated[0] != rows[0] || updated[1].On != "2026-12-31" ||
		updated[1].Principal+updated[2].Principal != 30000 || interest >= 303 {
		t.Fatalf("unexpected adjusted plan: %+v, %d, %t", updated, interest, ok)
	}
}

func TestPropertySummaryAndDetailDoNotRepeatImportedPlan(t *testing.T) {
	item := propertyRecord{ID: "home", propertyInput: propertyInput{
		Name: "房产", FundAsOf: "2026-11-30", Funds: []propertyFund{{Balance: 100, DepositDay: 1}},
		Loans: []propertyLoan{{Principal: 1000, Months: 1, FirstDue: "2026-12-01",
			ImportedPlan: []propertyInstallment{{On: "2026-12-01", Principal: 1000, Interest: 30}}}},
	}}
	summary := summarizeProperty(item, "2026-11-30")
	if summary.Principal != 1000 || summary.NextPayment != 1030 || summary.NextDue != "2026-12-01" || summary.FundBalance != 100 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	view := propertyView(item, nil)
	if len(view["property"].(propertyRecord).Loans[0].ImportedPlan) != 0 ||
		len(view["plan"].([]propertyInstallment)) != 1 || len(item.Loans[0].ImportedPlan) != 1 {
		t.Fatalf("plan duplicated or changed: %+v", view)
	}
}

func TestPropertySummaryFirstCashShortfall(t *testing.T) {
	record := propertyRecord{propertyInput: propertyInput{
		FundAsOf: "2026-10-01",
		Funds:    []propertyFund{{Balance: 4000, DepositDay: 1}},
		Loans: []propertyLoan{
			{Principal: 6000, Months: 3, FirstDue: "2026-10-20", Method: "equal_principal"},
			{Principal: 3000, Months: 3, FirstDue: "2026-10-20", Method: "equal_principal"},
		},
	}}
	got := summarizeProperty(record, "2026-10-21")
	if got.FirstCashDue != "2026-11-20" || got.FirstCashAmount != 2000 {
		t.Fatalf("unexpected summary: %+v", got)
	}
}

func TestPropertyCustomMonthlyPayment(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()

	created := c.mustOK("POST", "/api/v1/properties", propertyInput{
		Name: "home", FundAsOf: "2026-10-01",
		Loans: []propertyLoan{{Name: "loan", Principal: 160_000_000, Rate: 360, Months: 360, FirstDue: "2026-10-30", Method: "equal_principal"}},
	})
	path := "/api/v1/properties/" + created["id"].(string)
	request := map[string]any{"revision": 1, "loan": 0, "on": "2026-10-15", "amount_minor": 30_000_000, "strategy": "custom_payment", "monthly_payment_minor": 1_000_000}
	result := c.mustOK("POST", path+"/prepayment", request)
	rows := result["plan"].([]any)
	first := rows[0].(map[string]any)
	last := rows[len(rows)-1].(map[string]any)
	if len(rows) != 166 || number(first["interest_minor"]) != 390_000 ||
		number(first["principal_minor"]) != 610_000 || number(last["remaining_minor"]) != 0 ||
		number(result["interest_saved_minor"]) != 51_627_411 {
		t.Fatalf("unexpected custom plan: %d rows, first %v, last %v", len(rows), first, last)
	}
	if len(c.mustOK("GET", path, nil)["plan"].([]any)) != 360 {
		t.Fatal("simulation modified the saved plan")
	}
	request["commit"] = true
	request["account_id"] = c.mustOK("POST", "/api/v1/accounts", map[string]any{"name": "房贷扣款", "kind": "cash"})["id"]
	request["category_id"] = c.mustOK("POST", "/api/v1/categories", map[string]any{"name": "房贷支出", "kind": "expense"})["id"]
	c.mustOK("POST", path+"/prepayment", request)
	if len(c.mustOK("GET", path, nil)["plan"].([]any)) != len(rows) {
		t.Fatal("saved plan differs from simulation")
	}
}

func TestPropertyCalibrationRebuildsFuturePayments(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	created := c.mustOK("POST", "/api/v1/properties", propertyInput{
		Name: "home", FundAsOf: "2026-09-01",
		Loans: []propertyLoan{{Name: "loan", Principal: 12000, Months: 4, FirstDue: "2026-09-30", Method: "equal_payment"}},
	})
	path := "/api/v1/properties/" + created["id"].(string)
	out := c.mustOK("POST", path+"/prepayment", map[string]any{
		"revision": 1, "loan": 0, "on": "2026-10-15", "strategy": "calibrate",
		"remaining_principal_minor": 8000, "monthly_payment_minor": 5000, "commit": true,
	})
	rows := out["plan"].([]any)
	if len(rows) != 3 || number(rows[0].(map[string]any)["principal_minor"]) != 3000 ||
		number(rows[1].(map[string]any)["principal_minor"]) != 5000 || number(rows[2].(map[string]any)["principal_minor"]) != 3000 ||
		out["transaction_id"] != nil {
		t.Fatalf("unexpected calibration: %v", out)
	}
	var count int
	if err := database.QueryRow("SELECT COUNT(*) FROM transactions").Scan(&count); err != nil || count != 0 {
		t.Fatalf("calibration posted a transaction: %d, %v", count, err)
	}
}

func TestPropertySummarySeparatesLoanPrincipalAndNextPayments(t *testing.T) {
	item := propertyRecord{propertyInput: propertyInput{FundAsOf: "2026-11-01", Loans: []propertyLoan{
		{Name: "商贷", Principal: 160000000, Months: 2, FirstDue: "2026-11-10", Method: "equal_payment"},
		{Name: "公积金贷", Principal: 80000000, Months: 2, FirstDue: "2026-12-20", Method: "equal_payment"},
		{Name: "已结清贷款", Principal: 10000, Months: 1, FirstDue: "2026-11-10", Method: "equal_payment"},
	}}}
	summary := summarizeProperty(item, "2026-12-03")
	payload, err := json.Marshal(summary)
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Loans []struct {
			Name        string `json:"name"`
			Principal   int64  `json:"principal_minor"`
			NextDue     string `json:"next_due"`
			NextPayment int64  `json:"next_payment_minor"`
		} `json:"loans"`
	}
	if err := json.Unmarshal(payload, &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Loans) != 3 || result.Loans[0].Name != "商贷" || result.Loans[1].Name != "公积金贷" ||
		result.Loans[0].Principal != 80000000 || result.Loans[1].Principal != 80000000 ||
		result.Loans[2].Principal != 0 || summary.Principal != 160000000 ||
		result.Loans[0].NextDue != "2026-12-10" || result.Loans[0].NextPayment != 80000000 ||
		result.Loans[1].NextDue != "2026-12-20" || result.Loans[1].NextPayment != 40000000 ||
		result.Loans[2].NextDue != "" || result.Loans[2].NextPayment != 0 || summary.NextPayment != 80000000 {
		t.Fatalf("unexpected property summary: %s", payload)
	}
}
