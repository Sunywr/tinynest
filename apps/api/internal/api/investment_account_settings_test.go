package api

import "testing"

func TestInvestmentAccountSettingsAndDividendProgress(t *testing.T) {
	ts, c, database := newTestServerWithOptions(t, Options{Clock: fixedBusinessClock()})
	defer database.Close()
	defer ts.Close()

	for _, query := range []string{
		`INSERT INTO investment_accounts(id,household_id,kind,name,cash_minor)
		 SELECT 'broker',id,'security','PFM 账户',1000 FROM households
		 UNION ALL SELECT 'wealth',id,'wealth','理财',0 FROM households`,
		`INSERT INTO investment_operations(household_id,id,account_id,holding_id,action,occurred_on,cash_minor,quantity_micros,net_cost_minor,sequence_no)
		 SELECT id,'local-div','broker','closed-holding','dividend','2026-11-22',300000,0,0,1 FROM households
		 UNION ALL SELECT id,'local-tax','broker','closed-holding','dividend_tax','2026-11-22',-5000,0,0,2 FROM households
		 UNION ALL SELECT id,'old-div','broker','closed-holding','dividend','2025-11-22',900000,0,0,3 FROM households
		 UNION ALL SELECT id,'future-div','broker','closed-holding','dividend','2026-11-23',900000,0,0,4 FROM households`,
		`INSERT INTO investment_history(household_id,source_id,account_id,occurred_on,kind,amount_minor,note,dividend_holding_id)
		 SELECT id,1,'broker','2026-10-01','security',800000,'[股息差别税:50.00]','other-holding' FROM households
		 UNION ALL SELECT id,2,'broker','2026-10-01','security',600000,'','other-holding' FROM households
		 UNION ALL SELECT id,3,'broker','2026-10-01','security',800000,'sale',NULL FROM households`,
		`INSERT INTO investment_history_corrections(household_id,source_id,occurred_on,amount_minor,note,deleted)
		 SELECT id,2,'2026-10-01',600000,'',1 FROM households`,
	} {
		if _, err := database.Exec(query); err != nil {
			t.Fatal(err)
		}
	}
	path := "/api/v1/investment-accounts/"
	settings := map[string]any{"name": "  红利账户  ", "dividend_targets_minor": []int64{2000000, 1000000}}
	c.mustOK("PUT", path+"broker/settings", settings)
	if status, _ := c.do("PUT", path+"wealth/settings", settings); status != 400 {
		t.Fatalf("wealth target returned %d, want 400", status)
	}
	c.mustOK("PUT", path+"wealth/settings", map[string]any{"name": "备用理财", "dividend_targets_minor": []int64{}})
	if status, _ := c.do("PUT", path+"missing/settings", settings); status != 404 {
		t.Fatalf("missing account returned %d, want 404", status)
	}
	if _, err := database.Exec("INSERT INTO households(id,name) VALUES('another-home','另一家')"); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(`INSERT INTO investment_accounts(id,household_id,kind,name)
		VALUES('private-broker','another-home','security','其他账户')`); err != nil {
		t.Fatal(err)
	}
	if status, _ := c.do("PUT", path+"private-broker/settings", settings); status != 404 {
		t.Fatalf("cross-household account returned %d, want 404", status)
	}
	if status, _ := c.do("PUT", path+"broker/settings", map[string]any{
		"name": "改名不应生效", "dividend_targets_minor": []int64{1000000, 1000000},
	}); status != 400 {
		t.Fatalf("duplicate goals returned %d, want 400", status)
	}

	body := c.mustOK("GET", "/api/v1/accounts?include=investments&investment_q=红利", nil)
	accounts := body["investments"].(map[string]any)["accounts"].([]any)
	if len(accounts) != 1 {
		t.Fatalf("renamed account search: %v", accounts)
	}
	broker := accounts[0].(map[string]any)
	targets := broker["dividend_targets_minor"].([]any)
	if broker["name"] != "红利账户" || number(broker["cash_minor"]) != 1000 ||
		number(broker["trailing_dividends_minor"]) != 1090000 || len(targets) != 2 ||
		number(targets[0]) != 1000000 || number(targets[1]) != 2000000 {
		t.Fatalf("unexpected account: %v", broker)
	}
	var original string
	if err := database.QueryRow("SELECT name FROM investment_accounts WHERE id='broker'").Scan(&original); err != nil || original != "PFM 账户" {
		t.Fatalf("source name = %q, err = %v", original, err)
	}
	c.mustOK("PUT", path+"broker/settings", map[string]any{"name": "红利账户", "dividend_targets_minor": []int64{}})
	body = c.mustOK("GET", "/api/v1/accounts?include=investments", nil)
	if got := body["investments"].(map[string]any)["accounts"].([]any)[0].(map[string]any)["dividend_targets_minor"]; got != nil {
		t.Fatalf("cleared goals = %v", got)
	}
	if _, err := database.Exec("UPDATE users SET role='viewer'"); err != nil {
		t.Fatal(err)
	}
	if status, _ := c.do("PUT", path+"broker/settings", settings); status != 403 {
		t.Fatalf("viewer write returned %d, want 403", status)
	}
	var journalEntries int
	if err := database.QueryRow("SELECT COUNT(*) FROM journal_entries").Scan(&journalEntries); err != nil || journalEntries != 0 {
		t.Fatalf("journal entries = %d, err = %v", journalEntries, err)
	}
}
