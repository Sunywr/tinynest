package api

import (
	"context"
	"testing"
)

func TestStatsPassiveIncomeUsesPeriodValuationsAndSignedCashFlows(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	ctx := context.Background()
	var household string
	if err := database.QueryRowContext(ctx, "SELECT id FROM households LIMIT 1").Scan(&household); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := database.ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO households(id,name) VALUES('other-passive','other')")
	exec(`INSERT INTO investment_accounts(id,household_id,name,kind,source_ref) VALUES
 ('sec',?,'stock','security','pfm-security-1'),('wealth',?,'wealth','wealth','pfm-wealth-1'),
 ('other-sec','other-passive','stock','security','pfm-security-2')`, household, household)
	exec(`INSERT INTO investment_month_end VALUES
 (?, 'sec','2026-11-10',10000),(?, 'sec','2026-11-19',15000),(?, 'sec','2026-11-22',99999),
 ('other-passive','other-sec','2026-11-10',1),('other-passive','other-sec','2026-11-19',9999)`, household, household, household)
	exec(`INSERT INTO investment_history(household_id,source_id,account_id,occurred_on,kind,amount_minor,note) VALUES
 (?,1,'sec','2026-11-12','transfer',-3000,''),(?,2,'sec','2026-11-18','security',800,'')`, household, household)
	exec(`INSERT INTO investment_wealth_values VALUES
 (?,'wealth',1,'2026-11-10',-300),(?,'wealth',1,'2026-11-18',500),
 (?,'wealth',2,'2026-11-10',0),(?,'wealth',2,'2026-11-19',NULL)`, household, household, household, household)
	body := c.mustOK("GET", "/api/v1/stats/summary?from=2026-11-11&to=2026-11-19&include=passive_income", nil)
	result := body["passive_income"].(map[string]any)
	if number(result["profit_minor"]) != 2800 || number(result["covered"]) != 2 || number(result["total"]) != 3 {
		t.Fatalf("unexpected passive income: %v", result)
	}

	partial := c.mustOK("GET", "/api/v1/stats/summary?from=2026-11-01&to=2026-11-19&include=passive_income", nil)["passive_income"].(map[string]any)
	if number(partial["profit_minor"]) != 2500 || number(partial["partial"]) != 1 || number(partial["covered"]) != 2 {
		t.Fatalf("unexpected partial-period passive income: %v", partial)
	}

	exec(`INSERT INTO investment_return_estimates VALUES (?, 'sec','2026-11-01','2026-11-10',10000,1000)`, household)
	estimated := c.mustOK("GET", "/api/v1/stats/summary?from=2026-11-01&to=2026-11-19&include=passive_income", nil)["passive_income"].(map[string]any)
	if number(estimated["profit_minor"]) != 3500 || number(estimated["estimated"]) != 1 || number(estimated["partial"]) != 0 {
		t.Fatalf("unexpected estimated passive income: %v", estimated)
	}
}
