package api

import "testing"

func TestInvestmentMonthlyAdjustsBankTransfersAndMarksCoverage(t *testing.T) {
	accounts := map[string]map[string]investmentValuation{
		"covered": {
			"2026-10": {On: "2026-10-30", Total: 100000},
			"2026-11": {On: "2026-11-28", Total: 128000},
		},
		"missing": {
			"2026-09": {On: "2026-09-30", Total: 100000},
			"2026-11": {On: "2026-11-30", Total: 104000},
		},
	}
	cash := map[string][]investmentValuation{
		"covered": {
			{On: "2026-10-30", Total: -7000},
			{On: "2026-11-01", Total: -30000},
			{On: "2026-11-05", Total: 5000},
			{On: "2026-11-29", Total: -2000},
		},
	}
	got := adjacentInvestmentMonths(accounts, cash)
	if len(got) != 1 || got[0] != (investmentMonth{Month: "2026-11", AsOf: "2026-11-28", Profit: 3000, Covered: 1, Accounts: 2}) {
		t.Fatalf("unexpected months: %+v", got)
	}
}
