package api

import (
	"context"
	"strconv"
	"testing"
)

func TestInvestmentOperationHistoryAndDelete(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	ctx := context.Background()
	var household string
	if err := database.QueryRowContext(ctx, "SELECT id FROM households").Scan(&household); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx,
		"INSERT INTO investment_accounts(id,household_id,kind,name,cash_minor) VALUES('inv-security',?,?,?,?)",
		household, "security", "券商账户", 1_000_000); err != nil {
		t.Fatal(err)
	}
	c.mustOK("POST", "/api/v1/investment-operations", map[string]any{
		"id": "op-open", "account_id": "inv-security", "action": "open", "symbol": "600900", "name": "长江电力",
		"occurred_on": "2026-11-01", "quantity_micros": 1_000_000_000, "amount_minor": 100_000,
	})
	var holdingID string
	if err := database.QueryRowContext(ctx,
		"SELECT id FROM investment_holdings WHERE household_id=? AND symbol='600900'", household).Scan(&holdingID); err != nil {
		t.Fatal(err)
	}
	c.mustOK("POST", "/api/v1/investment-operations", map[string]any{
		"id": "op-buy", "account_id": "inv-security", "holding_id": holdingID, "action": "buy",
		"occurred_on": "2026-11-10", "quantity_micros": 500_000_000, "amount_minor": 60_000,
	})
	c.mustOK("POST", "/api/v1/investment-operations", map[string]any{
		"id": "op-dividend", "account_id": "inv-security", "holding_id": holdingID, "action": "dividend",
		"occurred_on": "2026-11-15", "amount_minor": 1_200,
	})

	history := c.mustOK("GET", "/api/v1/investment-holdings/"+holdingID+"/operations", nil)
	items, _ := history["items"].([]any)
	if len(items) != 3 {
		t.Fatalf("history items %d: %v", len(items), history)
	}
	for index, action := range []string{"dividend", "buy", "open"} {
		item, _ := items[index].(map[string]any)
		if item["action"] != action {
			t.Fatalf("item %d action %v, want %s", index, item["action"], action)
		}
		if deletable, _ := item["deletable"].(bool); deletable != (index == 0) {
			t.Fatalf("item %d deletable %v", index, item["deletable"])
		}
	}

	for page, want := range []string{"op-dividend", "op-buy", "op-open"} {
		history := c.mustOK("GET", "/api/v1/investment-holdings/"+holdingID+"/operations?page="+strconv.Itoa(page+1)+"&page_size=1", nil)
		items := history["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["id"] != want ||
			items[0].(map[string]any)["deletable"] != (page == 0) || history["has_more"] != (page < 2) {
			t.Fatalf("unexpected page %d: %v", page+1, history)
		}
	}

	if status, body := c.do("DELETE", "/api/v1/investment-operations/op-open", nil); status != 409 {
		t.Fatalf("delete non-latest = %d %v", status, body)
	}
	correction := map[string]any{
		"id": "op-corrected", "replaces_id": "op-dividend", "account_id": "inv-security",
		"holding_id": holdingID, "action": "dividend", "occurred_on": "2026-11-15", "amount_minor": 0,
	}
	if status, body := c.do("POST", "/api/v1/investment-operations", correction); status != 400 {
		t.Fatalf("invalid replacement = %d %v", status, body)
	}
	correction["amount_minor"] = 1400
	c.mustOK("POST", "/api/v1/investment-operations", correction)
	c.mustOK("POST", "/api/v1/investment-operations", correction)
	if status, _ := c.do("DELETE", "/api/v1/investment-operations/op-dividend", nil); status != 404 {
		t.Fatalf("original operation still exists: %d", status)
	}
	var correctedDividends int64
	if err := database.QueryRowContext(ctx, "SELECT dividends_minor FROM investment_holdings WHERE household_id=? AND id=?", household, holdingID).Scan(&correctedDividends); err != nil || correctedDividends != 1400 {
		t.Fatalf("corrected dividends = %d, err=%v", correctedDividends, err)
	}

	c.mustOK("DELETE", "/api/v1/investment-operations/op-corrected", nil)
	var dividends, cash int64
	if err := database.QueryRowContext(ctx,
		"SELECT dividends_minor FROM investment_holdings WHERE household_id=? AND id=?", household, holdingID).Scan(&dividends); err != nil || dividends != 0 {
		t.Fatalf("holding dividends %d: %v", dividends, err)
	}
	if err := database.QueryRowContext(ctx,
		"SELECT cash_minor FROM investment_accounts WHERE household_id=? AND id='inv-security'", household).Scan(&cash); err != nil || cash != 839_000 {
		t.Fatalf("broker cash after dividend delete %d: %v", cash, err)
	}

	c.mustOK("DELETE", "/api/v1/investment-operations/op-buy", nil)
	var quantity, cost int64
	if err := database.QueryRowContext(ctx,
		"SELECT quantity_micros,cost_minor FROM investment_holdings WHERE household_id=? AND id=?", household, holdingID).
		Scan(&quantity, &cost); err != nil || quantity != 1_000_000_000 || cost != 100_500 {
		t.Fatalf("holding after buy delete qty=%d cost=%d: %v", quantity, cost, err)
	}
	if err := database.QueryRowContext(ctx,
		"SELECT cash_minor FROM investment_accounts WHERE household_id=? AND id='inv-security'", household).Scan(&cash); err != nil || cash != 899_500 {
		t.Fatalf("broker cash after buy delete %d: %v", cash, err)
	}

	c.mustOK("DELETE", "/api/v1/investment-operations/op-open", nil)
	var holdings, operations, reversedFees int
	if err := database.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM investment_holdings WHERE household_id=? AND id=?", household, holdingID).Scan(&holdings); err != nil || holdings != 0 {
		t.Fatalf("holding rows after open delete %d: %v", holdings, err)
	}
	if err := database.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM investment_operations WHERE household_id=?", household).Scan(&operations); err != nil || operations != 0 {
		t.Fatalf("operation rows after open delete %d: %v", operations, err)
	}
	if err := database.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM transactions WHERE household_id=? AND type='expense' AND amount_minor=500 AND status='reversed'",
		household).Scan(&reversedFees); err != nil || reversedFees != 2 {
		t.Fatalf("reversed fee transactions %d: %v", reversedFees, err)
	}
	if err := database.QueryRowContext(ctx,
		"SELECT cash_minor FROM investment_accounts WHERE household_id=? AND id='inv-security'", household).Scan(&cash); err != nil || cash != 1_000_000 {
		t.Fatalf("broker cash after open delete %d: %v", cash, err)
	}
	var reversedEntries, reversalEntries int
	if err := database.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM journal_entries WHERE household_id=? AND biz_type='investment_fee' AND status='reversed'",
		household).Scan(&reversedEntries); err != nil || reversedEntries != 2 {
		t.Fatalf("reversed fee entries %d: %v", reversedEntries, err)
	}
	if err := database.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM journal_entries WHERE household_id=? AND biz_type='reversal' AND reversal_of IS NOT NULL",
		household).Scan(&reversalEntries); err != nil || reversalEntries != 2 {
		t.Fatalf("reversal entries %d: %v", reversalEntries, err)
	}
	if status, _ := c.do("GET", "/api/v1/investment-holdings/"+holdingID+"/operations", nil); status != 404 {
		t.Fatalf("history after delete = %d", status)
	}
	var audits int
	if err := database.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM audit_logs WHERE household_id=? AND action='investment_delete'", household).Scan(&audits); err != nil || audits != 3 {
		t.Fatalf("delete audits %d: %v", audits, err)
	}

	if _, err := database.ExecContext(ctx, "INSERT INTO households(id,name) VALUES('h-other','另一家')"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx,
		"INSERT INTO investment_accounts(id,household_id,kind,name) VALUES('inv-other','h-other','security','其他')"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx,
		"INSERT INTO investment_holdings(id,household_id,account_id,symbol,name) VALUES('ih-other','h-other','inv-other','X','其他')"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx,
		"INSERT INTO investment_operations(household_id,id,account_id,holding_id,action,occurred_on,cash_minor,quantity_micros,net_cost_minor,sequence_no) VALUES('h-other','op-other','inv-other','ih-other','open','2026-11-01',-100,1,100,1)"); err != nil {
		t.Fatal(err)
	}
	if status, _ := c.do("GET", "/api/v1/investment-holdings/ih-other/operations", nil); status != 404 {
		t.Fatalf("cross-household history = %d", status)
	}
	if status, _ := c.do("DELETE", "/api/v1/investment-operations/op-other", nil); status != 404 {
		t.Fatalf("cross-household delete = %d", status)
	}
}

func TestHoldingHistoryAllowsFamilyPFMCorrection(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	_, err := database.Exec(`INSERT INTO investment_accounts(id,household_id,kind,name)
		SELECT 'wealth',id,'wealth','Fund' FROM households`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = database.Exec(`INSERT INTO investment_holdings(id,household_id,account_id,symbol,name)
		SELECT 'pfm-holding-8',id,'wealth','000008','Fund' FROM households`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = database.Exec(`INSERT INTO investment_history(household_id,source_id,account_id,occurred_on,kind,amount_minor,note,wealth_holding_id,dividend_holding_id)
		SELECT id,1,'wealth','2026-11-01','wealth',-10000,'Buy','pfm-holding-8',NULL FROM households
		UNION ALL SELECT id,2,'wealth','2026-11-02','wealth',200,'Cash dividend','pfm-holding-8','pfm-holding-8' FROM households
		UNION ALL SELECT id,3,'wealth','2026-11-03','wealth',500,'Other fund','pfm-holding-9',NULL FROM households`)
	if err != nil {
		t.Fatal(err)
	}
	data := c.mustOK("GET", "/api/v1/investment-holdings/pfm-holding-8/operations?page=1", nil)
	items := data["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("unexpected history: %v", items)
	}
	for index, want := range []string{"dividend", "open"} {
		item := items[index].(map[string]any)
		if item["source"] != "pfm" || item["action"] != want || item["deletable"] != true || item["note"] == "" {
			t.Fatalf("unexpected imported record: %v", item)
		}
	}
	if _, err := database.Exec(`INSERT INTO investment_history(household_id,source_id,account_id,occurred_on,kind,amount_minor,note,wealth_holding_id,source_action)
		SELECT id,4,'wealth','2026-11-01','wealth',-150,'Recurring buy','pfm-holding-8',NULL FROM households
		UNION ALL SELECT id,5,'wealth','2026-11-02','wealth',40,'Partial redemption','pfm-holding-8',NULL FROM households
		UNION ALL SELECT id,6,'wealth','2026-11-02','wealth',300,'Full redemption','pfm-holding-8','close' FROM households`); err != nil {
		t.Fatal(err)
	}
	for page, want := range []string{"close", "sell", "dividend", "buy", "open"} {
		result := c.mustOK("GET", "/api/v1/investment-holdings/pfm-holding-8/operations?page="+strconv.Itoa(page+1)+"&page_size=1", nil)
		if got := result["items"].([]any)[0].(map[string]any)["action"]; got != want {
			t.Fatalf("page %d action = %v, want %s", page+1, got, want)
		}
	}

	if _, err := database.Exec("UPDATE users SET role='viewer'"); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/investment-holdings/pfm-holding-8/imported-operations/pfm-1"
	c.mustOK("PATCH", path, map[string]any{"occurred_on": "2026-11-03", "amount_minor": -10500, "note": "Corrected", "trade_price_micros": 1250000, "trade_quantity_micros": 84000000})
	if status, _ := c.do("PATCH", "/api/v1/investment-holdings/pfm-holding-8/imported-operations/pfm-3",
		map[string]any{"occurred_on": "2026-11-03", "amount_minor": -10500}); status != 404 {
		t.Fatalf("out-of-holding edit returned %d", status)
	}
	if status, _ := c.do("POST", "/api/v1/investment-operations", map[string]any{}); status != 403 {
		t.Fatalf("viewer ledger write returned %d", status)
	}
	// A refresh replaces raw source data. Corrections remain associated by source ID.
	if _, err := database.Exec(`DELETE FROM investment_history WHERE source_id=1`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO investment_history(household_id,source_id,account_id,occurred_on,kind,amount_minor,note,wealth_holding_id)
		SELECT id,1,'wealth','2026-11-01','wealth',-10000,'Refreshed','pfm-holding-8' FROM households`); err != nil {
		t.Fatal(err)
	}

	data = c.mustOK("GET", "/api/v1/investment-holdings/pfm-holding-8/operations?page=1", nil)
	first := data["items"].([]any)[0].(map[string]any)
	if first["id"] != "pfm-1" || first["cash_minor"] != float64(-10500) || first["trade_price_micros"] != float64(1250000) || first["trade_quantity_micros"] != float64(84000000) || first["note"] != "Corrected" || first["action"] != "open" || first["editable"] != true {
		t.Fatalf("missing correction: %v", first)
	}
	c.mustOK("DELETE", path, nil)
	c.mustOK("DELETE", path, nil)
	if status, _ := c.do("PATCH", path, map[string]any{"occurred_on": "2026-11-03", "amount_minor": -10500}); status != 404 {
		t.Fatalf("deleted import edit returned %d", status)
	}
	if status, _ := c.do("DELETE", "/api/v1/investment-holdings/pfm-holding-8/imported-operations/pfm-3", nil); status != 404 {
		t.Fatalf("out-of-holding delete returned %d", status)
	}
	if _, err := database.Exec(`DELETE FROM investment_history WHERE source_id=1`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO investment_history(household_id,source_id,account_id,occurred_on,kind,amount_minor,note,wealth_holding_id)
		SELECT id,1,'wealth','2026-11-01','wealth',-10000,'Refreshed again','pfm-holding-8' FROM households`); err != nil {
		t.Fatal(err)
	}
	data = c.mustOK("GET", "/api/v1/investment-holdings/pfm-holding-8/operations?page=1&page_size=4", nil)
	if len(data["items"].([]any)) != 4 || data["has_more"] != false {
		t.Fatalf("deleted import affected pagination: %v", data)
	}
	for _, row := range data["items"].([]any) {
		if row.(map[string]any)["id"] == "pfm-1" {
			t.Fatal("deleted import reappeared after refresh")
		}
	}

	var original, entries int
	if err := database.QueryRow("SELECT amount_minor, (SELECT COUNT(*) FROM journal_entries) FROM investment_history WHERE source_id=1").Scan(&original, &entries); err != nil || original != -10000 || entries != 0 {
		t.Fatalf("source or ledger changed: original=%d, entries=%d, err=%v", original, entries, err)
	}

}

func TestInvestmentOperationDeleteLegacyFirstTradeRefused(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()
	ctx := context.Background()
	var household string
	if err := database.QueryRowContext(ctx, "SELECT id FROM households").Scan(&household); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx,
		"INSERT INTO investment_accounts(id,household_id,kind,name) VALUES('inv-legacy',?,?,?)",
		household, "security", "旧券商"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx,
		"INSERT INTO investment_holdings(id,household_id,account_id,symbol,name,quantity_micros) VALUES('ih-legacy',?,'inv-legacy','000001','旧持仓',500000000)",
		household); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx,
		"INSERT INTO investment_operations(household_id,id,account_id,holding_id,action,occurred_on,cash_minor,quantity_micros,net_cost_minor,sequence_no) VALUES(?,'op-legacy','inv-legacy','ih-legacy','buy','2026-11-05',-50000,800000000,150000,1)",
		household); err != nil {
		t.Fatal(err)
	}
	if status, body := c.do("DELETE", "/api/v1/investment-operations/op-legacy", nil); status != 409 {
		t.Fatalf("legacy delete = %d %v", status, body)
	}
}
