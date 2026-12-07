package api

import (
	"net/http"
	"testing"
	"time"
)

func TestSpendingStructure(t *testing.T) {
	fixture := newStatementSyncFixture(t)
	statement := fixture.postedStatement(t, "2026-11-01", "2026-11-25", 120000)
	status, placeholder := fixture.placeholder(statement["id"])
	if status != http.StatusCreated {
		t.Fatalf("placeholder = %d %v", status, placeholder)
	}
	fixture.expense(20000, "2025-11-05")
	fixture.expense(30000, "2026-11-06")
	path := "/api/v1/stats/spending-structure?month=2026-11"
	read := func(wantPlaceholder int64, wantGroup string) string {
		t.Helper()
		report := fixture.client.mustOK("GET", path, nil)
		if number(report["current_placeholder_minor"]) != wantPlaceholder {
			t.Fatalf("placeholder amount: %v", report)
		}
		for _, item := range v012Rows(t, report) {
			if number(item["current_minor"]) == 30000 && number(item["prior_minor"]) == 20000 && item["group"] == wantGroup {
				return item["id"].(string)
			}
		}
		t.Fatalf("missing expected expense category: %v", report)
		return ""
	}
	id := read(120000, "essential")
	fixture.client.mustOK("PUT", "/api/v1/stats/spending-structure/categories/"+id, map[string]any{"group": "lifestyle"})
	read(120000, "lifestyle")
	fixture.client.mustOK("DELETE", "/api/v1/transactions/"+placeholder["transaction_id"].(string), map[string]any{})
	read(0, "lifestyle")
}

func TestSpendingPeriodsClampsPriorLeapDay(t *testing.T) {
	today := time.Date(2028, 2, 29, 12, 0, 0, 0, time.UTC)
	current, prior, ok := spendingPeriods("", "2028", today)
	if !ok || current != (spendingPeriod{"2028-01-01", "2028-02-29"}) || prior != (spendingPeriod{"2027-01-01", "2027-02-28"}) {
		t.Fatalf("year periods: %+v %+v %v", current, prior, ok)
	}
	current, prior, ok = spendingPeriods("2028-02", "", today.AddDate(0, 0, -2))
	if !ok || current.To != "2028-02-27" || prior.To != "2027-02-27" {
		t.Fatalf("month periods: %+v %+v %v", current, prior, ok)
	}
	current, prior, ok = spendingPeriods("2029-02", "", time.Date(2029, 2, 28, 12, 0, 0, 0, time.UTC))
	if !ok || current.To != "2029-02-28" || prior.To != "2028-02-28" {
		t.Fatalf("current month ends on prior leap year: %+v %+v %v", current, prior, ok)
	}
}

func TestSpendingStructureExcludesSpecialExpenseWithoutDroppingSameCategory(t *testing.T) {
	f := newStatementSyncFixture(t)
	record := func(on, note string, amount int64) string {
		t.Helper()
		row := f.client.mustOK("POST", "/api/v1/transactions", map[string]any{
			"type": "expense", "amount_minor": amount, "occurred_on": on,
			"category_id": f.category, "account_id": f.cardID, "note": note,
		})
		return row["id"].(string)
	}
	record("2026-11-02", "日常开销", 8620)
	record("2025-11-02", "日常开销", 29139)
	mortgage := record("2026-11-03", "提前还贷 · 住宅 · 商贷", 30000000)
	record("2026-11-04", "缴纳购房契税", 800000)
	record("2025-11-04", "理财产品买入", 100000)
	record("2026-11-05", "股票卖出", 200000)
	record("2026-11-05", "投资交易手续费", 3000)
	read := func(wantCurrent, wantPrior int) {
		t.Helper()
		report := f.client.mustOK("GET", "/api/v1/stats/spending-structure?month=2026-11", nil)
		for _, item := range v012Rows(t, report) {
			if item["id"] == f.category {
				if number(item["current_minor"]) != int64(wantCurrent) || number(item["prior_minor"]) != int64(wantPrior) {
					t.Fatalf("ordinary consumption = %v, want %d / %d", item, wantCurrent, wantPrior)
				}
				return
			}
		}
		t.Fatalf("category missing from %v", report)
	}
	read(8620, 29139)
	f.client.mustOK("DELETE", "/api/v1/transactions/"+mortgage, map[string]any{})
	read(8620, 29139)
	f.client.mustOK("PUT", "/api/v1/stats/spending-structure/categories/"+f.category, map[string]any{"group": "excluded"})
	read(0, 0)
}
