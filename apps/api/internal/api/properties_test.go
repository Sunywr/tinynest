package api

import "testing"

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
	if today < "2026-10-15" {
		t.Fatal("test clock too early")
	}
	actual := c.mustOK("POST", path+"/prepayment", request)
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
