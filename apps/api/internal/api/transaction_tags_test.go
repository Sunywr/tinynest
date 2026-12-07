package api

import "testing"

func TestTransactionTagsSearchAndSpendingCounts(t *testing.T) {
	f := newStatementSyncFixture(t)
	record := func(on, note string) string {
		t.Helper()
		row := f.client.mustOK("POST", "/api/v1/transactions", map[string]any{
			"type": "expense", "amount_minor": 100, "occurred_on": on, "category_id": f.category, "account_id": f.cardID, "note": note,
		})
		return row["id"].(string)
	}
	record("2026-11-05", "晚餐 #周末 #周末 #周末聚餐")
	record("2025-11-06", "午餐 ＃周末")
	record("2026-11-06", "缴纳购房契税 #周末")
	reversed := record("2026-11-07", "#周末聚餐")
	f.client.mustOK("DELETE", "/api/v1/transactions/"+reversed, map[string]any{})
	assertCounts := func(items any, want int64) {
		t.Helper()
		rows := v012Rows(t, map[string]any{"items": items})
		if len(rows) != 2 || rows[0]["tag"] != "周末" || number(rows[0]["count"]) != want ||
			rows[1]["tag"] != "周末聚餐" || number(rows[1]["count"]) != 1 {
			t.Fatalf("tags = %v, want 周末 %d, 周末聚餐 1", rows, want)
		}
	}
	suggestions := f.client.mustOK("GET", "/api/v1/transaction-tags?q=%E5%91%A8%E6%9C%AB", nil)
	assertCounts(suggestions["items"], 3)
	report := f.client.mustOK("GET", "/api/v1/stats/spending-structure?month=2026-11", nil)
	for _, item := range v012Rows(t, report) {
		if item["id"] == f.category {
			assertCounts(item["tags"], 2)
			return
		}
	}
	t.Fatal("spending category missing")
}
