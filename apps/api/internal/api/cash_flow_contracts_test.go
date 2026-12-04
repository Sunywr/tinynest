package api

import "testing"

func TestCashFlowIncludesMortgageAfterFundAndRecurringCashInsurance(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	mustSetPayday(t, c, 25)
	loan := map[string]any{"name": "商贷", "principal_minor": 20000, "rate_bp": 0,
		"months": 2, "first_due": "2026-11-25", "method": "equal_principal"}
	c.mustOK("POST", "/api/v1/properties", map[string]any{
		"name": "测试住宅", "fund_as_of": "2026-11-22", "loans": []any{loan},
		"funds": []any{map[string]any{"name": "公积金", "balance_minor": 15000, "monthly_minor": 0, "deposit_day": 20}},
	})
	cash := c.createAccount("cash", "保险扣款", 100000)
	card := c.createAccount("credit", "招行信用卡", 0)
	category := c.mustOK("POST", "/api/v1/categories", map[string]any{"kind": "expense", "name": "保险"})["id"].(string)
	post := func(account, date, note string) {
		c.mustOK("POST", "/api/v1/transactions", map[string]any{"type": "expense", "account_id": account,
			"occurred_on": date, "category_id": category, "amount_minor": 68504, "note": note})
	}
	for _, policy := range []struct{ name, account string }{{"平安寿险", cash}, {"招商信诺", cash}, {"信用卡保险", card}} {
		post(policy.account, "2026-09-30", policy.name+" · 10/30")
		post(policy.account, "2026-10-31", policy.name+" · 11/30")
	}
	post(cash, "2026-12-31", "平安寿险 · 13/30")
	dues := getCreditDebtPlan(t, c)["cash_flow"].(map[string]any)["dues"].([]any)
	if len(dues) != 2 {
		t.Fatalf("expected one mortgage cash payment and one unposted cash premium: %v", dues)
	}
	insurance := dues[0].(map[string]any)
	mortgage := dues[1].(map[string]any)
	if insurance["name"] != "平安寿险" || insurance["on"] != "2026-11-30" || number(insurance["amount_minor"]) != 68504 ||
		mortgage["kind"] != "mortgage" || mortgage["on"] != "2026-12-25" || number(mortgage["amount_minor"]) != 5000 {
		t.Fatalf("unexpected cash obligations: %v", dues)
	}
	post(cash, "2026-11-30", "平安寿险 · 12/30")
	c.mustOK("POST", "/api/v1/transactions", map[string]any{"type": "expense", "account_id": cash,
		"occurred_on": "2026-12-25", "category_id": category, "amount_minor": 5000, "note": "房贷月供"})
	if dues := getCreditDebtPlan(t, c)["cash_flow"].(map[string]any)["dues"].([]any); len(dues) != 0 {
		t.Fatalf("booked cash obligations must not be deducted again: %v", dues)
	}
}
