package api

import (
	"database/sql"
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
