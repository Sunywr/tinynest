package api

import (
	"database/sql"
	"strings"
	"testing"
)

func TestHoldingDividendYieldsUseHistoricalInvestment(t *testing.T) {
	h := investmentHoldingDTO{CostMinor: 20, DividendsMinor: 700}
	ops := []holdingOperation{
		{Action: "break_even", On: "2025-01-31", opening: sql.NullInt64{Int64: 10000, Valid: true}},
		{Action: "dividend", On: "2025-08-01", Cash: 200},
		{Action: "buy", On: "2026-01-15", Cash: -10000},
		{Action: "dividend", On: "2026-08-01", Cash: 400},
		{Action: "dividend_tax", On: "2026-09-01", Cash: -100},
		{Action: "sell", On: "2026-10-01", Cash: 15000},
	}
	imported := []holdingOperation{{Action: "dividend", On: "2025-07-01", Cash: 500}}
	summarizeHoldingDividends(&h, ops, imported, "2026-11-30")
	if h.DividendInvestedMinor != 20000 || h.ObservedDividendsMinor != 1000 || *h.RecordedDividendYieldBP != 500 ||
		len(h.DividendYears) != 2 || *h.DividendYears[0].Yield != 150 || *h.DividendYears[1].Yield != 700 {
		t.Fatalf("unexpected yield projection: %+v", h)
	}
}

func TestPFMDividendTaxReducesSnapshotAndAnnualYield(t *testing.T) {
	h := investmentHoldingDTO{CostMinor: 1560000, DividendsMinor: 48000}
	imported := []holdingOperation{
		{Action: "dividend", On: "2026-06-26", Cash: 38000, importedTax: pfmDividendTax("note · [股息差别税:38.00]")},
		{Action: "dividend", On: "2026-11-27", Cash: 10000},
	}
	summarizeHoldingDividends(&h, nil, imported, "2026-11-30")
	if h.ObservedDividendsMinor != 44200 || h.DividendYears[0].Dividends != 44200 ||
		*h.RecordedDividendYieldBP != 283 || *h.DividendYears[0].Yield != 283 {
		t.Fatalf("unexpected net dividend projection: %+v", h)
	}
}

func TestInvestmentOverviewIncludesDividendsWithoutActiveHoldings(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()

	var household string
	if err := database.QueryRow("SELECT id FROM households LIMIT 1").Scan(&household); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO investment_accounts (id,household_id,kind,name,dividends_minor)
		 SELECT 'broker',id,'security','Broker',900 FROM households WHERE id=?`,
		`INSERT INTO investment_holdings (id,household_id,account_id,symbol,name,status,dividends_minor,cost_minor,market_value_minor)
		 SELECT 'held',id,'broker','111111','Held','active',500,10000,11000 FROM households WHERE id=?
		 UNION ALL SELECT 'sold',id,'broker','222222','Sold','closed',400,0,0 FROM households WHERE id=?`,
		`INSERT INTO investment_history (household_id,source_id,account_id,occurred_on,kind,amount_minor,note,dividend_holding_id)
		 SELECT id,1,'broker','2026-11-20','security',500,'','held' FROM households WHERE id=?
		 UNION ALL SELECT id,2,'broker','2026-11-20','security',400,'','sold' FROM households WHERE id=?
		 UNION ALL SELECT id,3,'broker','2026-11-20','security',1200,'[股息差别税:2.00]','pfm-holding-3' FROM households WHERE id=?
		 UNION ALL SELECT id,4,'broker','2026-11-20','security',9000,'ordinary sale',NULL FROM households WHERE id=?`,
	} {
		args := make([]any, strings.Count(statement, "?"))
		for i := range args {
			args[i] = household
		}
		if _, err := database.Exec(statement, args...); err != nil {
			t.Fatal(err)
		}
	}

	body := c.mustOK("GET", "/api/v1/accounts?include=investments&investment_history_page=1", nil)
	inv := body["investments"].(map[string]any)
	if got := number(inv["total_dividends_minor"]); got != 1900 {
		t.Errorf("total dividends = %d, want 1900", got)
	}
	if got := number(inv["holding_count"]); got != 1 {
		t.Errorf("holding count = %d, want 1", got)
	}
	if got := number(inv["total_market_value_minor"]); got != 11000 {
		t.Errorf("market value = %d, want 11000", got)
	}
	rows := inv["history"].([]any)
	if dividend := rows[1].(map[string]any); dividend["kind"] != "dividend" || number(dividend["amount_minor"]) != 1200 {
		t.Errorf("closed dividend history row = %v", dividend)
	}
}
